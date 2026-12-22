package ouvrir

import (
	"bytes"
	"cmp"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/rkoesters/xdg/keyfile"
)

// foundApp is an application of this machine, as the configuration would name it.
type foundApp struct {
	App
	name       string // in the configuration: the desktop ID, or the file name of an AppImage
	id         string // the desktop ID, or the path of an AppImage without a desktop entry
	title      string // the name people know, as menus show it
	visible    bool   // in the menus
	opensFiles bool   // its command takes files
	configured bool   // the configuration has it
	other      bool   // the pick: its desktop entry does not open the type of the files
	unruled    bool   // the pick: the configuration has it, but no rule gives it for the files
	program    string // the path of what its command runs, when it adds no arguments
}

// desktopEntries returns the paths of the desktop entries, the first of each ID. They come
// from the XDG data directories only: desktopFile looks nowhere else.
func desktopEntries() []string {
	var paths []string
	seen := map[string]bool{}
	for _, d := range dataDirs() {
		dir := filepath.Join(d, "applications")
		files, _ := os.ReadDir(dir) // a missing directory has none
		for _, f := range files {
			n := f.Name()
			p := filepath.Join(dir, n)
			if strings.HasSuffix(n, ".desktop") && !seen[n] && fileExists(p) { // a broken link hides no other
				seen[n] = true
				paths = append(paths, p)
			}
		}
	}
	return paths
}

// desktopID returns the ID of the desktop entry at path p, without .desktop.
func desktopID(p string) string {
	return strings.TrimSuffix(filepath.Base(p), ".desktop")
}

// desktopApps returns the application of each of the desktop entries paths that can run
// here and whose ID and Name keep accepts: finding whether one can run costs more than reading it.
func desktopApps(paths []string, keep func(id, title string) bool) []foundApp {
	locale := menuLocale()
	found := mapParallel(paths, func(p string) foundApp { return desktopApp(p, locale, keep) })
	return slices.DeleteFunc(found, func(a foundApp) bool { return a.kind == "" })
}

// menuLocale returns the language of the menus. keyfile.DefaultLocale reads LANGUAGE, a list
// such as fr:en, as one language.
// shortcut: the first language only; try the others if entries lack it often.
func menuLocale() keyfile.Locale {
	first, _, _ := strings.Cut(cmp.Or(os.Getenv("LANGUAGE"), os.Getenv("LC_ALL"), os.Getenv("LC_MESSAGES"), os.Getenv("LANG")), ":")
	l, err := keyfile.ParseLocale(first)
	if err != nil {
		return keyfile.Locale{} // the names without translation
	}
	return l
}

// desktopTitle returns the Name of the desktop entry at path p, as the menus show it, or ""
// when it has none.
func desktopTitle(p string, locale keyfile.Locale) string {
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }() // read-only: a close error loses nothing
	e, err := keyfile.New(f)
	if err != nil {
		return ""
	}
	title, err := e.LocaleStringWithLocale("Desktop Entry", "Name", locale)
	if err != nil {
		return ""
	}
	return title
}

// desktopApp returns the application of the desktop entry at path p, or the zero value when
// the entry is invalid, deleted, not an application, not one to keep, or cannot run here.
func desktopApp(p string, locale keyfile.Locale, keep func(id, title string) bool) foundApp {
	f, err := os.Open(p)
	if err != nil {
		return foundApp{}
	}
	defer func() { _ = f.Close() }() // read-only: a close error loses nothing
	e, err := keyfile.New(f)
	if err != nil {
		return foundApp{}
	}
	// Only the keys in use, as the menus do: desktop.New rejects the entry for any other that is invalid.
	const group = "Desktop Entry"
	on := func(key string) bool {
		b, err := e.Bool(group, key)
		return err == nil && b
	}
	id, dbus := desktopID(p), on("DBusActivatable")
	title, titleErr := e.LocaleStringWithLocale(group, "Name", locale)
	line, lineErr := e.String(group, "Exec")
	tryExec, tryErr := e.String(group, "TryExec")
	if titleErr != nil || lineErr != nil || tryErr != nil || title == "" || e.Value(group, "Type") != "Application" ||
		on("Hidden") || !keep(id, title) || tryExec != "" && notFound(tryExec) != "" {
		return foundApp{}
	}
	opensFiles := slices.ContainsFunc(fileCodes, func(c string) bool { return strings.Contains(line, c) }) ||
		dbus && e.Value(group, "MimeType") != ""
	each := strings.Contains(line, "%f") || strings.Contains(line, "%u") // one file per run
	a := foundApp{name: id, id: id, title: title, visible: !on("NoDisplay"), opensFiles: opensFiles, App: App{Desktop: id}}
	// Flatpak exports the entry: the app is installed, no need for the slow flatpak list. An
	// entry with another ID is one more command of the same flatpak: it stays a desktop one.
	if desktopKey(p, "X-Flatpak") == id {
		a.App = App{Flatpak: id, Each: each}
		if a.check() != nil || notFound("flatpak") != "" {
			return foundApp{}
		}
		return a
	}
	if env, argv, ok := parseExec(line); ok {
		program, err := exec.LookPath(argv[0])
		if len(argv) == 1 {
			a.program = program
		}
		switch {
		case err != nil:
			if !dbus {
				return foundApp{}
			}
		case filepath.IsAbs(program) && isAppImage(program):
			a.App = App{AppImage: shortenHome(program), Args: argv[1:], Env: env, Each: each}
		case on("Terminal"):
			a.App = App{Cmd: argv[0], Args: argv[1:], Env: env, Each: each}
		}
	} else if !dbus && !mayRun(line) {
		return foundApp{}
	}
	if a.check() != nil || !a.installed(true) {
		return foundApp{}
	}
	return a
}

// mayRun reports whether the program of an Exec line is found. One with a quoted space or an
// escape, which parseExec does not read either, has the benefit of the doubt.
func mayRun(line string) bool {
	words := strings.Fields(line)
	return len(words) > 0 && (strings.ContainsAny(words[0], "\"\\") || notFound(words[0]) == "")
}

// fileCodes are the field codes of an Exec line that stand for the files.
var fileCodes = []string{"%f", "%F", "%u", "%U"}

// parseExec splits an Exec line into its environment, set by env, and its command without
// the field codes. It returns false for a line the configuration cannot express.
// shortcut: no escapes, no quoted spaces, no files before arguments; such an entry stays a
// desktop application, which runs the line itself.
func parseExec(line string) (env map[string]string, argv []string, ok bool) {
	files := false
	for _, w := range strings.Fields(line) {
		if len(w) > 1 && w[0] == '"' && w[len(w)-1] == '"' {
			w = w[1 : len(w)-1]
		}
		switch {
		case slices.Contains(fileCodes, w):
			files = true
			continue
		case w == "%i" || w == "%c" || w == "%k":
			continue
		case files || strings.ContainsAny(w, "\"\\%"):
			return nil, nil, false
		}
		argv = append(argv, w)
	}
	if len(argv) > 0 && filepath.Base(argv[0]) == "env" {
		argv = argv[1:]
		env = map[string]string{}
		for len(argv) > 0 {
			k, v, isVar := strings.Cut(argv[0], "=")
			if !isVar {
				break
			}
			env[k] = v
			argv = argv[1:]
		}
	}
	return env, argv, len(argv) > 0 && !strings.HasPrefix(argv[0], "-") // an option of env
}

// appImages returns the AppImages whose name keep accepts, found next to those of entries, on PATH, in the home
// directory and in its visible folders: no standard says where they go.
// shortcut: one level of folders; go deeper if people nest them, at the cost of the scan.
func appImages(entries []foundApp, keep func(name string) bool) []foundApp {
	var dirs []string
	for _, e := range entries {
		if e.kind == "appimage" {
			dirs = append(dirs, filepath.Dir(expandHome(e.value)))
		}
	}
	dirs = append(dirs, filepath.SplitList(os.Getenv("PATH"))...)
	if home := homeDir(); home != "" {
		dirs = append(dirs, home)
		children, _ := os.ReadDir(home) // unreadable: nothing to find there
		for _, c := range children {
			if !strings.HasPrefix(c.Name(), ".") {
				dirs = append(dirs, filepath.Join(home, c.Name()))
			}
		}
	}
	var paths []string
	seen := map[string]bool{}
	for _, d := range dirs {
		d = filepath.Clean(d)
		if !filepath.IsAbs(d) || seen[d] {
			continue
		}
		seen[d] = true
		files, _ := os.ReadDir(d) // a file, or a missing PATH entry, has none
		for _, f := range files {
			if !f.IsDir() && keep(appImageName(f.Name())) {
				paths = append(paths, filepath.Join(d, f.Name()))
			}
		}
	}
	found := mapParallel(paths, func(p string) foundApp {
		if !isAppImage(p) {
			return foundApp{}
		}
		name := appImageName(filepath.Base(p))
		a := foundApp{name: name, id: shortenHome(p), title: name, visible: true, opensFiles: true, App: App{AppImage: shortenHome(p)}}
		if a.check() != nil {
			return foundApp{}
		}
		return a
	})
	return slices.DeleteFunc(found, func(a foundApp) bool { return a.kind == "" })
}

// appImageName returns the name of the AppImage file, without its extension.
func appImageName(file string) string {
	if ext := filepath.Ext(file); strings.EqualFold(ext, ".appimage") {
		return strings.TrimSuffix(file, ext)
	}
	return file
}

// isAppImage reports whether p is an executable AppImage: by its extension, or by the
// magic bytes of the format, AI then 1 or 2, at offset 8 of the ELF header.
func isAppImage(p string) bool {
	info, err := os.Stat(p)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&0o111 == 0 {
		return false
	}
	if strings.EqualFold(filepath.Ext(p), ".appimage") {
		return true
	}
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }() // read-only: a close error loses nothing
	head := make([]byte, 11)
	if _, err := io.ReadFull(f, head); err != nil {
		return false
	}
	return bytes.HasPrefix(head, []byte("\x7fELF")) && (string(head[8:]) == "AI\x01" || string(head[8:]) == "AI\x02")
}

// shortenHome is the reverse of expandHome: the configuration then suits any $HOME.
func shortenHome(p string) string {
	if home := homeDir(); home != "" {
		if rest, ok := strings.CutPrefix(p, strings.TrimSuffix(home, "/")+"/"); ok {
			return "~/" + rest
		}
	}
	return p
}

// lookup returns the applications called name, ignoring case: the desktop entries with
// this ID, else with it as the last part of their ID (org.mozilla.firefox), else with this
// Name; else the program on PATH; else the AppImages with this file name, version aside.
func lookup(name string) []foundApp {
	paths := desktopEntries()
	// By ID first: the file names tell it, without reading the entries.
	for _, idOf := range []func(path string) string{desktopID, func(p string) string { return lastPart(desktopID(p)) }} {
		matching := slices.DeleteFunc(slices.Clone(paths), func(p string) bool { return !strings.EqualFold(idOf(p), name) })
		if apps := distinct(desktopApps(matching, anyApp)); len(apps) > 0 {
			return apps
		}
	}
	if apps := distinct(desktopApps(paths, func(_, title string) bool { return strings.EqualFold(title, name) })); len(apps) > 0 {
		return apps
	}
	if a, ok := onPath(name); ok {
		return []foundApp{a}
	}
	return distinct(appImages(desktopApps(paths, anyApp), func(file string) bool {
		rest, ok := strings.CutPrefix(strings.ToLower(file), strings.ToLower(name))
		return ok && (rest == "" || versionSuffix.MatchString(rest))
	}))
}

var versionSuffix = regexp.MustCompile(`^[-_. ]v?\d`)

// search returns the applications whose name, or ID, contains part, case aside: those
// called part first. The program part on PATH is one only when nothing else is called so.
// Entries hidden from the menus need their full name.
func search(part string) []foundApp {
	paths := desktopEntries()
	called := func(a foundApp) bool {
		return strings.EqualFold(a.id, part) || strings.EqualFold(lastPart(a.id), part) || strings.EqualFold(a.title, part)
	}
	apps := desktopApps(paths, func(id, title string) bool { return containsFold(id, part) || containsFold(title, part) })
	apps = slices.DeleteFunc(apps, func(a foundApp) bool { return !a.visible && !called(a) })
	if !slices.ContainsFunc(apps, called) {
		if a, ok := onPath(part); ok {
			apps = append(apps, a)
		}
	}
	near := apps // AppImages hide next to those of the entries: read them all only when nothing matched
	if len(apps) == 0 {
		near = desktopApps(paths, anyApp)
	}
	apps = append(apps, appImages(near, func(file string) bool { return containsFold(file, part) })...)
	slices.SortStableFunc(apps, func(a, b foundApp) int {
		if called(a) != called(b) {
			if called(a) {
				return -1
			}
			return 1
		}
		return cmp.Compare(strings.ToLower(a.title), strings.ToLower(b.title))
	})
	return distinct(apps)
}

// lastPart returns firefox for org.mozilla.firefox.
func lastPart(id string) string {
	return id[strings.LastIndex(id, ".")+1:]
}

// onPath returns the terminal application of the program name, if it is on PATH.
func onPath(name string) (foundApp, bool) {
	if strings.ContainsAny(name, "/ \t") {
		return foundApp{}, false
	}
	if p, err := exec.LookPath(name); err != nil || isAppImage(p) { // appImages finds these
		return foundApp{}, false
	}
	a := foundApp{name: name, id: name, title: name, App: App{Cmd: name}}
	return a, a.check() == nil
}

func anyApp(string, string) bool { return true }

// distinct returns apps, only the first of those that run the same thing.
func distinct(apps []foundApp) []foundApp {
	var out []foundApp
	seen := map[[2]string]bool{}
	for _, a := range apps {
		if k := a.key(); !seen[k] {
			seen[k] = true
			out = append(out, a)
		}
	}
	return out
}

// key identifies what a runs, whatever its name. An AppImage counts once through symlinks.
func (a App) key() [2]string {
	v := a.value
	if a.kind == "appimage" {
		v = expandHome(v)
		if p, err := filepath.EvalSymlinks(v); err == nil {
			v = p
		}
	}
	return [2]string{a.kind, v}
}

// genericParts are the parts of a desktop ID that do not tell which application it is:
// desktop environments, their toolkits, and words any application could use.
var genericParts = []string{
	"budgie", "cinnamon", "cosmic", "dde", "deepin", "enlightenment", "gnome", "hyprland", "kde", "lxde", "lxqt",
	"mate", "pantheon", "plasma", "sway", "unity", "xfce",
	"gtk", "qt",
	"app", "application", "client", "default", "desktop", "gui", "linux", "main",
}

// shortID returns the last part of a desktop ID that is not generic, version aside (gtk3):
// Maps for org.gnome.Maps, vpn for proton.vpn.app.gtk. The first part, a domain such as
// org, never counts: without another, it returns the whole ID. Nor does one that starts
// with a digit, part of a version: libreoffice24.8-writer stays whole.
func shortID(id string) string {
	parts := strings.Split(id, ".")
	for _, p := range slices.Backward(parts[1:]) {
		if p != "" && (p[0] < '0' || p[0] > '9') && !slices.Contains(genericParts, strings.TrimRight(strings.ToLower(p), "0123456789")) {
			return p
		}
	}
	return id
}

// shortKey returns the key of the application id in the configuration: its short ID, in
// lowercase and without spaces.
func shortKey(id string) string { return machineName(shortID(id)) }

func machineName(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), "-") }

// keyed returns apps, with their title, by their key in c: the short desktop ID, maps for
// org.gnome.Maps, or their full name when c, or another of apps, has that key.
func (c *Config) keyed(apps []foundApp) map[string]App {
	short := func(a foundApp) string {
		if strings.Contains(a.id, "/") { // an AppImage without a desktop entry: no ID
			return machineName(a.name)
		}
		return shortKey(a.id)
	}
	out := map[string]App{}
	for _, a := range apps {
		key, name := short(a), machineName(a.name)
		taken := c.appNamed(key).IsPresent()
		if taken || slices.ContainsFunc(apps, func(o foundApp) bool {
			return o.name != a.name && (machineName(o.name) == key || short(o) == key)
		}) {
			key = name
		}
		for {
			named := c.appNamed(key).IsPresent()
			if _, dup := out[key]; !named && !dup {
				break
			}
			key += "-" + a.kind
		}
		a.Title = a.title
		out[key] = a.App
	}
	return out
}

// scan returns the applications of this machine that the menus show, once each, and those
// of c whatever the menus say. The new ones get a name free in c. The xdg-open that the file
// does not have is not one of them: nothing there to remove.
func (c *Config) scan() []foundApp {
	entries := desktopApps(desktopEntries(), anyApp)
	apps := c.known(entries, appImages(entries, func(string) bool { return true }))
	return slices.DeleteFunc(apps, func(a foundApp) bool { return c.implicit && a.configured && a.name == "xdg-open" })
}

// suggestions returns the installed applications that open files of type mime, as their
// desktop entries and the mimeapps.list files say, those of c included.
// shortcut: the type itself, not its parents (text/plain for text/markdown); add them if
// the lists come out short.
func (c *Config) suggestions(mime string) []foundApp {
	if mime == "" {
		return nil
	}
	byMime, removed, _ := scanMimeApps(mimeAppsFiles()) // unreadable: the entries still tell
	paths := slices.DeleteFunc(desktopEntries(), func(p string) bool {
		id := desktopID(p)
		declared := slices.Contains(strings.Split(desktopKey(p, "MimeType"), ";"), mime) && !slices.Contains(removed[mime], id)
		return !declared && !slices.Contains(byMime[mime], id)
	})
	return c.openers(desktopApps(paths, anyApp))
}

// others returns the installed applications that open files, of any type, but those of c
// called names, that the pick has already, and those in suggested.
func (c *Config) others(names []string, suggested []foundApp) []foundApp {
	apps := slices.DeleteFunc(without(c.openers(desktopApps(desktopEntries(), anyApp)), names), func(a foundApp) bool {
		return slices.ContainsFunc(suggested, func(s foundApp) bool { return s.key() == a.key() })
	})
	for i := range apps {
		apps[i].other = true
	}
	return apps
}

// openers returns those of entries that open files, by title: those of c, once each and as c
// runs them, when they can run, and the others that the menus show.
func (c *Config) openers(entries []foundApp) []foundApp {
	var apps []foundApp
	seen := map[string]bool{} // several entries may run one application of c
	for _, a := range c.known(entries, nil) {
		if !a.opensFiles || seen[a.name] {
			continue
		}
		if a.configured {
			a.App, a.unruled = c.Apps[a.name], true
			a.title = cmp.Or(a.Title, a.name)
			if !a.installed(c.here) { // not c.installed: its cache is not for concurrent use
				continue
			}
		}
		seen[a.name] = true
		apps = append(apps, a)
	}
	slices.SortStableFunc(apps, func(a, b foundApp) int { return cmp.Compare(strings.ToLower(a.title), strings.ToLower(b.title)) })
	return apps
}

// without returns apps but those of the configuration called names.
func without(apps []foundApp, names []string) []foundApp {
	var out []foundApp
	for _, a := range apps {
		if !a.configured || !slices.Contains(names, a.name) {
			out = append(out, a)
		}
	}
	return out
}

// known returns entries then files, once each: those that c has under their name in c,
// marked configured, and the others that the menus show, under a name free in c.
func (c *Config) known(entries, files []foundApp) []foundApp {
	configured := map[[2]string]string{} // what it runs → its name in c
	mark := func(k [2]string, n string) {
		if configured[k] == "" {
			configured[k] = n
		}
	}
	// The scan removes by this name: nvim, not another one that runs nvim -R. So the shortest
	// commands come first, and what an application runs itself before the entries like it.
	length := func(n string) int { return len(strings.Fields(c.Apps[n].value)) + len(c.Apps[n].Args) }
	names := slices.SortedFunc(maps.Keys(c.Apps), func(a, b string) int {
		return cmp.Or(cmp.Compare(length(a), length(b)), cmp.Compare(a, b))
	})
	for _, n := range names {
		mark(c.Apps[n].key(), n)
	}
	for _, n := range names {
		a := c.Apps[n]
		var same func(e foundApp) bool
		switch a.kind {
		case "desktop": // its entry may run a flatpak or an AppImage
			id := desktopID(desktopFile(a.value))
			same = func(e foundApp) bool { return e.id == id }
		case "gui", "cmd": // its entry may run the same program
			program, err := exec.LookPath(words(a.value)[0])
			same = func(e foundApp) bool {
				return err == nil && e.program == program && (a.kind == "cmd") == (e.kind == "cmd")
			}
		default:
			same = func(foundApp) bool { return false }
		}
		for _, e := range entries {
			if same(e) {
				mark(e.key(), n)
			}
		}
	}
	taken := map[string]bool{} // by the new ones, in lowercase: names ignore case
	// Two entries may run one application: the one that takes files, and shows, wins.
	rank := func(a foundApp) int {
		switch {
		case a.visible && a.opensFiles:
			return 0
		case a.visible:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(entries, func(a, b foundApp) int { return cmp.Compare(rank(a), rank(b)) })
	var apps []foundApp
	// The files last: an AppImage with an entry is as its entry says.
	for _, a := range distinct(slices.Concat(entries, files)) {
		if n := configured[a.key()]; n != "" {
			a.name, a.configured = n, true
		} else {
			if !a.visible {
				continue
			}
			for {
				named := c.appNamed(a.name).IsPresent()
				if !named && !taken[strings.ToLower(a.name)] {
					break
				}
				a.name += "-" + a.kind
			}
			taken[strings.ToLower(a.name)] = true
		}
		apps = append(apps, a)
	}
	return apps
}
