package ouvrir

import (
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"golang.org/x/sys/unix"
)

// launch is one run of an application.
type launch struct {
	name   string
	env    []string // KEY=value, added to the environment
	argv   []string
	detach bool // GUI: own session, no stdio, not waited for
}

// launches returns the runs that open files with app a: one, or one per file. here says
// whether a terminal application runs in this terminal.
func (a App) launches(name string, files []string, here bool) []launch {
	if !a.each() {
		return []launch{a.launch(name, files, here)}
	}
	ls := make([]launch, len(files))
	for i, f := range files {
		ls[i] = a.launch(name, []string{f}, here)
	}
	return ls
}

// each reports whether a opens one file per run. gio launch splits the runs itself.
func (a App) each() bool {
	if a.kind == "shell" {
		return a.Each || strings.Contains(a.value, "%f") || strings.Contains(a.value, "%u")
	}
	return a.Each && a.kind != "desktop"
}

func (a App) launch(name string, files []string, here bool) launch {
	l := launch{name: name, detach: a.kind != "cmd" && a.kind != "shell"}
	for _, k := range slices.Sorted(maps.Keys(a.Env)) {
		l.env = append(l.env, k+"="+a.Env[k])
	}
	// Outside a terminal, from a keybinding or a file manager, a terminal application gets a
	// terminal of its own, which may not share the working directory.
	window := !l.detach && !here
	local := notOptions(files)
	if window {
		local = notOptions(abs(files)) // abs keeps a file relative when the working directory is gone
	}
	switch a.kind {
	case "cmd":
		l.argv = slices.Concat(words(a.value), a.Args, local)
	case "gui":
		l.argv = slices.Concat(words(a.value), a.Args, abs(files))
	case "shell":
		l.argv = slices.Concat([]string{"sh", "-c", shellScript(a.value), name}, local)
	case "flatpak":
		l.argv = flatpakRun(a.value, a.Args, files)
	case "appimage":
		l.argv = slices.Concat([]string{expandHome(a.value)}, a.Args, abs(files))
	case "desktop":
		var env []string
		l.argv, env, _ = desktopRun(a.value, files)
		l.env = append(l.env, env...)
	}
	if window {
		term, _ := firstFound(terminals()...)
		l.argv, l.detach = slices.Concat(term, l.argv), true
	}
	return l
}

// desktopRun returns the run that opens files with the desktop entry id, the environment it
// adds, and why it cannot run, or "".
func desktopRun(id string, files []string) (argv, env []string, missing string) {
	p := desktopFile(id)
	switch {
	case desktopKey(p, "DBusActivatable") != "true":
		// gio launch runs it as a file manager does: Exec field codes, Terminal, one run per
		// file for %f. gtk-launch does the same with GLib's code, without gio or before 2.68.
		run, m := firstFound([]string{"gio", "launch", p}, []string{"gtk-launch", filepath.Base(p)})
		if dirs := dataDirs(); run[0] == "gtk-launch" && len(dirs) > 0 {
			// gtk-launch finds the entry by ID, and GLib keeps the relative XDG entries that
			// ouvrir drops (see xdgDirs): it gets the directories desktopFile searched.
			env = []string{"XDG_DATA_HOME=" + dirs[0], "XDG_DATA_DIRS=" + strings.Join(dirs[1:], ":")}
		}
		return slices.Concat(run, abs(files)), env, m
	case desktopKey(p, "X-Flatpak") != "":
		// Over D-Bus, the sandbox gets paths it cannot open.
		// shortcut: the default branch and command, not the Exec line's; read them if needed.
		return flatpakRun(desktopKey(p, "X-Flatpak"), nil, files), nil, notFound("flatpak")
	default:
		// gio launch exits before an application D-Bus starts answers, and the bus then
		// drops the files: gapplication waits for the answer.
		return slices.Concat([]string{"gapplication", "launch", desktopID(p)}, abs(files)), nil, notFound("gapplication")
	}
}

// terminals returns the commands that run a command in a new terminal: the user's default,
// $TERMINAL as window managers set it, Debian's, then those of GNOME, KDE, Xfce and MATE,
// and xterm, with the option GLib gives them. Each takes the command and its arguments as
// they are; $TERMINAL and x-terminal-emulator, which can be any terminal, only when known to.
func terminals() [][]string {
	ts := [][]string{{"xdg-terminal-exec"}}
	if t := os.Getenv("TERMINAL"); t != "" && !mayJoinArgs(t) {
		ts = append(ts, []string{t, "-e"})
	}
	if !mayJoinArgs("x-terminal-emulator") {
		ts = append(ts, []string{"x-terminal-emulator", "-e"})
	}
	return append(ts, []string{"gnome-terminal", "--"},
		[]string{"konsole", "-e"}, []string{"xfce4-terminal", "-x"}, []string{"mate-terminal", "-x"}, []string{"xterm", "-e"})
}

// canOpenTerminal reports whether a new terminal can show: one is installed, and there is a
// display, unlike on a VT or over SSH, where a detached terminal would fail unseen.
func canOpenTerminal() bool {
	if os.Getenv("WAYLAND_DISPLAY") == "" && os.Getenv("DISPLAY") == "" {
		return false
	}
	_, missing := firstFound(terminals()...)
	return missing == ""
}

// argvTerminals take the command and its arguments after -e as they are, as xterm does and
// Debian policy asks of x-terminal-emulator; the Debian wrappers of GNOME, MATE and Xfce
// turn -e into their own option. terminator, tilix or lxterminal may join them into one
// shell command line, where a file name such as $(cmd).md would run cmd.
// shortcut: add a terminal once its -e is known to keep the arguments.
var argvTerminals = []string{
	"alacritty", "foot", "ghostty", "gnome-terminal.wrapper", "kitty", "konsole", "lxterm",
	"mate-terminal.wrapper", "st", "urxvt", "uxterm", "xfce4-terminal.wrapper", "xterm",
}

// mayJoinArgs reports whether the terminal program is installed and, through its symlinks
// as x-terminal-emulator's alternative, is not one of argvTerminals. A missing one is kept,
// for check to name it.
func mayJoinArgs(program string) bool {
	p, err := exec.LookPath(program)
	if err != nil {
		return false
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		p = resolved
	}
	return !slices.Contains(argvTerminals, filepath.Base(p))
}

// inTerminal reports whether ouvrir runs in a terminal, where terminal applications run
// too. A variable: tests pin it.
var inTerminal = sync.OnceValue(func() bool {
	return inForeground(os.Stdin.Fd()) || inForeground(os.Stdout.Fd())
})

// inForeground reports whether fd is ouvrir's controlling terminal and ouvrir runs in its
// foreground. A compositor started from a VT login hands that tty to what a keybinding
// runs, in another session: there, a terminal application would draw on a hidden VT.
func inForeground(fd uintptr) bool {
	pgrp, err := unix.IoctlGetInt(int(fd), unix.TIOCGPGRP) // ENOTTY when not ours
	return err == nil && pgrp == unix.Getpgrp()
}

// firstFound returns the first of commands that can run, or the first one and why none
// can: "a, gio launch: not found".
func firstFound(commands ...[]string) (cmd []string, missing string) {
	names := make([]string, len(commands))
	for i, c := range commands {
		if found(c) {
			return c, ""
		}
		names[i] = c[0]
		if c[0] == "gio" {
			names[i] += " " + c[1]
		}
	}
	return commands[0], strings.Join(names, ", ") + ": not found"
}

// found reports whether the command c can run: its program is on PATH, and for gio, knows
// the subcommand c[1]. gio launch came with GLib 2.68.
func found(c []string) bool {
	if c[0] != "gio" {
		_, err := exec.LookPath(c[0])
		return err == nil
	}
	gioMu.Lock()
	defer gioMu.Unlock()
	key := os.Getenv("PATH") + " " + c[1]
	known, ok := gioKnows[key]
	if !ok {
		p, err := exec.LookPath("gio")
		known = err == nil && exec.Command(p, "help", c[1]).Run() == nil
		gioKnows[key] = known
	}
	return known
}

var (
	gioMu sync.Mutex
	// "PATH subcommand" → whether the gio there knows it. Without it, a discovery searches
	// every directory of PATH again for each desktop entry.
	gioKnows = map[string]bool{}
)

// flatpakRun returns the run of the flatpak app id. The files between @@ go through the
// document portal: the sandbox can open them.
func flatpakRun(id string, args, files []string) []string {
	return slices.Concat([]string{"flatpak", "run", "--file-forwarding", id}, args, []string{"@@"}, abs(files), []string{"@@"})
}

// shellScript turns the tokens of a shell command into its arguments: %F and %U all the
// files, %f and %u the one file. A command without tokens nor $ gets all the files.
// shortcut: no %% escape, a literal %f always becomes a file; add one if a command needs it.
func shellScript(s string) string {
	if !strings.Contains(s, "$") && !slices.ContainsFunc([]string{"%f", "%F", "%u", "%U"}, func(t string) bool { return strings.Contains(s, t) }) {
		s += " %F"
	}
	r := []string{}
	for t, arg := range map[string]string{"%F": `"$@"`, "%U": `"$@"`, "%f": `"$1"`, "%u": `"$1"`} {
		// Quoted tokens first: "%f" must not become ""$1"", split on spaces.
		r = append(r, `"`+t+`"`, arg, "'"+t+"'", arg, t, arg)
	}
	return strings.NewReplacer(r...).Replace(s)
}

// installed reports whether a can run; here as for missing.
func (a App) installed(here bool) bool {
	return a.missing(here) == ""
}

// missing returns why a cannot run, or "" when it can: its program is not found; for a
// terminal application that does not run here, in this terminal, no terminal is; for
// flatpak, its app ID is not installed; for desktop, its desktop entry does not exist, or
// the program that runs it.
func (a App) missing(here bool) string {
	switch a.kind {
	case "cmd", "gui", "shell":
		if m := notFound(words(a.value)[0]); m != "" || a.kind == "gui" || here {
			return m
		}
		_, m := firstFound(terminals()...)
		return m
	case "flatpak":
		if m := notFound("flatpak"); m != "" {
			return m
		}
		if !flatpaks()[a.value] {
			return "flatpak app not installed"
		}
		return ""
	case "appimage":
		info, err := os.Stat(expandHome(a.value))
		if err != nil {
			return "no such file"
		}
		if info.Mode()&0o111 == 0 {
			return "not executable"
		}
		return ""
	case "desktop":
		if desktopFile(a.value) == "" {
			return "no desktop entry"
		}
		_, _, m := desktopRun(a.value, nil)
		return m
	}
	return "unknown kind " + a.kind
}

// notFound returns "program: not found" when program is not on PATH, or "".
func notFound(program string) string {
	if program == "" {
		return "no usable $HOME for ~/" // see expandHome
	}
	if _, err := exec.LookPath(program); err != nil {
		return program + ": not found"
	}
	return ""
}

// flatpaks returns the installed flatpak app IDs, system and user.
var flatpaks = sync.OnceValue(func() map[string]bool {
	ids := map[string]bool{}
	out, err := exec.Command("flatpak", "list", "--app", "--columns=application").Output()
	if err == nil {
		for _, id := range strings.Fields(string(out)) {
			ids[id] = true
		}
	}
	return ids
})

// desktopKey returns the value of key in the desktop entry at path p, or "".
// shortcut: the first group holding key wins; the keys read here are only in [Desktop Entry].
func desktopKey(p, key string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	for line := range strings.Lines(string(b)) {
		if k, v, ok := strings.Cut(line, "="); ok && strings.TrimSpace(k) == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// desktopFile returns the path of the desktop entry id, as XDG_DATA_HOME and XDG_DATA_DIRS
// rank them, or "" when none exists. An ID may itself end in .desktop, as that of Telegram,
// org.telegram.desktop: else id is a file name.
// shortcut: IDs of entries in subdirectories (kde4-foo) are not resolved; add it if needed.
func desktopFile(id string) string {
	names := []string{id + ".desktop"}
	if strings.HasSuffix(id, ".desktop") {
		names = append(names, id)
	}
	for _, n := range names {
		for _, d := range dataDirs() {
			if p := filepath.Join(d, "applications", n); fileExists(p) {
				return p
			}
		}
	}
	return ""
}

// dataDirs returns XDG_DATA_HOME then XDG_DATA_DIRS, with their defaults.
func dataDirs() []string {
	return xdgDirs("XDG_DATA_HOME", ".local/share", "XDG_DATA_DIRS", "/usr/local/share:/usr/share")
}

// configDirs returns XDG_CONFIG_HOME then XDG_CONFIG_DIRS, with their defaults.
func configDirs() []string {
	return xdgDirs("XDG_CONFIG_HOME", ".config", "XDG_CONFIG_DIRS", "/etc/xdg")
}

// xdgDirs returns the base directory $homeEnv, ~/homeRel by default, then the list
// $dirsEnv, dirsDefault by default. As the XDG spec says, relative and empty entries are
// ignored: they would resolve in the working directory, where a cloned repository could
// plant a desktop entry that gio runs.
func xdgDirs(homeEnv, homeRel, dirsEnv, dirsDefault string) []string {
	first := os.Getenv(homeEnv)
	if !filepath.IsAbs(first) {
		first = ""
		if home := homeDir(); home != "" {
			first = filepath.Join(home, homeRel)
		}
	}
	dirs := os.Getenv(dirsEnv)
	if dirs == "" {
		dirs = dirsDefault
	}
	return slices.DeleteFunc(append([]string{first}, filepath.SplitList(dirs)...), func(d string) bool {
		return !filepath.IsAbs(d)
	})
}

// homeDir returns $HOME, or "" when it is unset or relative.
func homeDir() string {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return ""
	}
	return home
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// words splits a command on spaces, with ~ expanded in the program.
// shortcut: no quoting, an argument with spaces needs the shell kind.
func words(cmd string) []string {
	w := strings.Fields(cmd)
	w[0] = expandHome(w[0])
	return w
}

// expandHome expands a leading ~/ in p. Without a usable $HOME it returns "", which no
// lookup finds: the application counts as not installed, instead of running a relative
// path from the working directory.
func expandHome(p string) string {
	rest, ok := strings.CutPrefix(p, "~/")
	if !ok {
		return p
	}
	home := homeDir()
	if home == "" {
		return ""
	}
	return filepath.Join(home, rest)
}

// notOptions keeps the paths relative but prefixes ./ to those that start with - or +, so
// a file named -rf or +!cmd (nvim runs +cmd) is not read as an option.
func notOptions(files []string) []string {
	out := make([]string, len(files))
	for i, f := range files {
		if strings.HasPrefix(f, "-") || strings.HasPrefix(f, "+") {
			f = "./" + f
		}
		out[i] = f
	}
	return out
}

// abs makes the files absolute: a detached or sandboxed application may not share the
// working directory.
func abs(files []string) []string {
	out := make([]string, len(files))
	for i, f := range files {
		if p, err := filepath.Abs(f); err == nil {
			f = p
		}
		out[i] = f
	}
	return out
}

// run starts l: in this terminal and waits for it, or detached in its own session.
func (l launch) run() error {
	c := exec.Command(l.argv[0], l.argv[1:]...)
	c.Env = append(os.Environ(), l.env...)
	if l.detach {
		c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := c.Start(); err != nil {
			return err
		}
		return c.Process.Release()
	}
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	// The terminal sends ^C and ^\ to the application too: let it decide, and wait for it,
	// instead of exiting and leaving it on the terminal. Notify, unlike Ignore, does not
	// pass an ignored signal on to the application.
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGQUIT)
	defer signal.Stop(sigs)
	return c.Run()
}

// String returns l as a shell command line, for -n.
func (l launch) String() string {
	ws := slices.Concat(l.env, l.argv)
	for i, w := range ws {
		ws[i] = quote(w)
	}
	s := shown(l.name) + ": " + strings.Join(ws, " ")
	if l.detach {
		s += " &"
	}
	return s
}

func quote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_@%+=:,./-") == "" {
		return s
	}
	if q := shown(s); q != s {
		// $'' (bash, zsh) reads the Go escapes. ' as \047, not \': a shell without $'' then
		// reads one literal word instead of ending the quote early.
		return "$'" + strings.ReplaceAll(q[1:len(q)-1], "'", `\047`) + "'"
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// shown returns s, Go-quoted when it holds a rune that is not printable: a file name can
// carry escape sequences the terminal would run.
func shown(s string) string {
	if strings.IndexFunc(s, func(r rune) bool { return !strconv.IsPrint(r) }) < 0 {
		return s
	}
	return strconv.Quote(s)
}
