// Package ouvrir opens files with the default application of their type, or with one
// picked in a list of the installed ones.
package ouvrir

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
)

// Options are what every command shares.
type Options struct {
	DryRun   bool         // print the commands or the configuration, change nothing
	Out      io.Writer    // data
	Err      io.Writer    // warnings and errors the command reports itself
	Terminal TerminalMode // where terminal applications run
}

// TerminalMode is where terminal applications run.
type TerminalMode string

// The terminal modes: TerminalAuto, the zero value, decides from how ouvrir runs.
const (
	TerminalAuto TerminalMode = ""     // here when ouvrir runs in the foreground of a terminal
	TerminalHere TerminalMode = "here" // in this terminal
	TerminalNew  TerminalMode = "new"  // in a new terminal
)

// here reports whether terminal applications run in this terminal.
func (m TerminalMode) here() bool {
	switch m {
	case TerminalHere:
		return true
	case TerminalNew:
		return false
	}
	return inTerminal()
}

// ExitError is a failure with its exit status. Err is nil when the failure is already
// reported, such as a terminal application that failed.
type ExitError struct {
	Code int
	Err  error
}

func (e *ExitError) Error() string {
	if e.Err == nil {
		return fmt.Sprintf("exit status %d", e.Code)
	}
	return e.Err.Error()
}

func (e *ExitError) Unwrap() error { return e.Err }

// errCancelled is a pick or a confirmation the user cancelled: nothing more to say.
var errCancelled = &ExitError{Code: 130}

// Open opens the files with the default application of their type, or with one picked
// for each group of files when pick is set. The files open all at once, after the last pick.
func Open(files []string, pick bool, o Options) error {
	c, err := load()
	if err != nil {
		return err
	}
	c.here = o.Terminal.here()
	var suggest func(mime string) []foundApp
	if pick && c.Settings.suggests() {
		suggest = c.suggestions
	}
	groups, err := c.group(files, pick, mimeType, suggest, o.Err)
	if err != nil {
		return err
	}
	if pick {
		var e configEdit
		// Each pick offers from the configuration as read: pickAll adds the picked ones to c.
		if groups, e, err = c.pickAll(groups, c.clone().pick); err != nil {
			return err
		}
		if err := save(e, o); err != nil {
			// The picked applications are in c: the files still open with them.
			if _, err := fmt.Fprintf(o.Err, "ouvrir: %v\n", err); err != nil {
				return err
			}
		}
	}
	return c.open(groups, o)
}

// OpenWith opens the files with the application called name, or with that alias, case
// aside, whatever their type.
func OpenWith(name string, files []string, o Options) error {
	c, err := load()
	if err != nil {
		return err
	}
	c.here = o.Terminal.here()
	if name, err = c.installedApp(name); err != nil {
		return err
	}
	for _, f := range files {
		warnMissing(f, o.Err)
	}
	return c.open([]*group{{names: []string{name}, files: files}}, o)
}

// installedApp returns the name of the application that has this name or alias, case aside.
// It fails when the configuration has none, or when it is not installed.
func (c *Config) installedApp(name string) (string, error) {
	key, ok := c.appNamed(name)
	if !ok {
		return "", fmt.Errorf("unknown app %q: ouvrir check lists them", name)
	}
	name = key
	if why := c.Apps[name].missing(c.here); why != "" {
		return "", fmt.Errorf("%s: %s", shown(name), why)
	}
	return name, nil
}

// open opens each group with the first of its names, all at once.
func (c *Config) open(groups []*group, o Options) error {
	// With stdout redirected, the runs stay here: a new terminal would keep their output.
	windows := o.Terminal == TerminalAuto && inForeground(os.Stdout.Fd()) && canOpenTerminal()
	return runAll(c.launchesAtOnce(groups, windows), o)
}

// choice is the application picked for files: one of the configuration, or another one.
// save adds another one to the configuration; first makes it the default of their type,
// and saves it.
type choice struct {
	app         foundApp
	save, first bool
}

// pickAll asks for the application of each group, and gathers the files of those that get
// the same one. Each group returned has one name. Another application joins c, and with
// save, the rules of the type of its files; first makes it their default. It returns the
// changes to save too, for the configuration file: nothing changes before the last pick.
func (c *Config) pickAll(groups []*group, pick func(*group) (choice, error)) ([]*group, configEdit, error) {
	e := configEdit{apps: map[string]App{}, rules: map[int]Rule{}, added: map[int][]Rule{}, base: slices.Clone(c.Rules)}
	from := make([]int, len(c.Rules)) // the index in e.base of each rule of c, -1 for a new one
	for i := range from {
		from[i] = i
	}
	var picked []*group
	for _, g := range groups {
		ch, err := pick(g)
		if err != nil {
			return nil, e, err
		}
		name := ch.app.name
		if !ch.app.configured {
			apps := e.apps
			if !ch.save && !ch.first {
				apps = nil // to open the files only
			}
			name = c.add(ch.app, apps)
		}
		first := ch.first && name != g.names[0] // the default already: nothing to change
		if (!ch.app.configured || ch.app.unruled) && ch.save || first {
			ruled := false
			for k, f := range g.files {
				n := len(c.Rules)
				i := c.adopt(g.mimes[k], filepath.Base(f), name, g.names[0], first)
				if i < 0 {
					e.untyped = append(e.untyped, f)
					continue
				}
				ruled = true
				if len(c.Rules) > n {
					from = slices.Insert(from, i, -1)
				}
			}
			if first && ruled {
				e.defaults = append(e.defaults, name)
			}
		}
		i := slices.IndexFunc(picked, func(p *group) bool { return p.names[0] == name })
		if i < 0 {
			picked = append(picked, &group{names: []string{name}, files: slices.Clone(g.files)})
			continue
		}
		picked[i].files = append(picked[i].files, g.files...)
	}
	for i, r := range c.Rules {
		switch j := from[i]; {
		case j < 0: // before the next rule of e.base: the last one, of ouvrir, is there
			next := i + slices.IndexFunc(from[i:], func(j int) bool { return j >= 0 })
			e.added[from[next]] = append(e.added[from[next]], r)
		case !slices.Equal(r.With, e.base[j].With):
			e.rules[j] = r
		}
	}
	return picked, e, nil
}

// add puts the application a in c under a key of its own, and in apps unless nil, and
// returns the key. One already added keeps its key.
func (c *Config) add(a foundApp, apps map[string]App) string {
	key := ""
	for k, b := range c.Apps { // a is not in the configuration: one there is an added one
		if reflect.DeepEqual(b, a.App) { // the arguments too: another entry may run the same program
			key = k
		}
	}
	if key == "" {
		for k := range c.keyed([]foundApp{a}) {
			key = k
		}
		// Its name was free before the earlier picks: one of them may have taken it since.
		for _, taken := c.appNamed(key); taken; _, taken = c.appNamed(key) {
			key += "-" + a.kind
		}
		c.Apps[key] = a.App
		c.names[strings.ToLower(key)] = key
	}
	if apps != nil {
		apps[key] = c.Apps[key]
	}
	return key
}

// save writes the change e to the configuration file, but in a dry run, and says so.
func save(e configEdit, o Options) error {
	for _, f := range e.untyped {
		if _, err := fmt.Fprintf(o.Err, "ouvrir: %s: no MIME type nor extension for a rule to match: no rule changed for it\n", shown(f)); err != nil {
			return err
		}
	}
	if len(e.apps)+len(e.rules)+len(e.added) == 0 {
		return nil
	}
	path, err := ConfigPath()
	if err != nil {
		return err
	}
	var what []string
	if len(e.apps) > 0 {
		keys := slices.Sorted(maps.Keys(e.apps))
		for i, k := range keys {
			keys[i] = shown(k)
		}
		what = append(what, "added "+strings.Join(keys, ", "))
	}
	for _, n := range slices.Compact(e.defaults) {
		what = append(what, shown(n)+" is the default")
	}
	if len(what) == 0 {
		what = append(what, "rules changed")
	}
	if o.DryRun {
		_, err := fmt.Fprintf(o.Err, "Without -n, would update %s: %s\n", path, strings.Join(what, "; "))
		return err
	}
	backup, err := editFile(path, e)
	if err != nil {
		return err
	}
	msg := fmt.Sprintf("Updated %s: %s\n", path, strings.Join(what, "; "))
	if backup != "" {
		msg += fmt.Sprintf("The previous file is %s\n", backup)
	}
	_, err = fmt.Fprint(o.Err, msg)
	return err
}

// launchesAtOnce returns the runs that open each group with the first of its names, those
// that ouvrir waits for last.
// This terminal holds one application at a time: with windows, the first one gets it and
// the others a new terminal each.
func (c *Config) launchesAtOnce(groups []*group, windows bool) []launch {
	var detached, waited []launch
	for _, g := range groups {
		app, name := c.Apps[g.names[0]], g.names[0]
		inWindows := app.launches(name, g.files, false)
		for i, l := range app.launches(name, g.files, c.here) {
			switch {
			case l.detach:
				detached = append(detached, l)
			case windows && len(waited) > 0 && !slices.ContainsFunc(g.files, isDescriptor):
				detached = append(detached, inWindows[i])
			default:
				waited = append(waited, l)
			}
		}
	}
	return slices.Concat(detached, waited)
}

// isDescriptor reports whether file names an open file of this process, as <(cmd) does in a
// shell: a new terminal, which may be another process tree, cannot open it.
func isDescriptor(file string) bool {
	return file == "/dev/stdin" || strings.HasPrefix(file, "/dev/fd/") || strings.HasPrefix(file, "/proc/self/fd/")
}

// runAll runs the launches in order, or prints them in a dry run.
func runAll(launches []launch, o Options) error {
	status := 0
	for _, l := range launches {
		if o.DryRun {
			if _, err := fmt.Fprintln(o.Out, l); err != nil {
				return err
			}
			continue
		}
		err := l.run()
		if err == nil {
			continue
		}
		status = exitStatus(err)
		if interrupted(err) {
			return &ExitError{Code: status} // the user quit: the other files do not open, as in a shell loop
		}
		if !errors.As(err, new(*exec.ExitError)) {
			_, _ = fmt.Fprintf(o.Err, "ouvrir: %s: %v\n", shown(l.name), err) // could not start: the others still open
		}
	}
	if status != 0 {
		return &ExitError{Code: status}
	}
	return nil
}

// load reads the configuration at its path.
func load() (*Config, error) {
	path, err := ConfigPath()
	if err != nil {
		return nil, err
	}
	return loadConfig(path)
}

// group is files that open with the same application, after the same pick.
type group struct {
	names     []string   // the installed applications, default first
	suggested []foundApp // the pick: installed applications for the type that no rule gives
	files     []string
	mimes     []string // the MIME type of each file
}

// group gathers the files by default application, or by list of applications when
// picking, in the order of the files. mimeOf gives the MIME type of a file; suggest, when
// not nil, the applications to suggest for a type; warn gets the warnings.
func (c *Config) group(files []string, byList bool, mimeOf func(string) string, suggest func(string) []foundApp, warn io.Writer) ([]*group, error) {
	mimes := mapParallel(files, mimeOf)
	var groups []*group
	byKey := map[string]*group{}
	suggested := map[string][]foundApp{} // by MIME type
	for i, f := range files {
		warnMissing(f, warn)
		names := c.candidates(mimes[i], filepath.Base(f), c.installed)
		if len(names) == 0 {
			return nil, fmt.Errorf("%s: no installed application, not even xdg-open", shown(f))
		}
		if _, ok := suggested[mimes[i]]; !ok && suggest != nil {
			suggested[mimes[i]] = suggest(mimes[i])
		}
		offered := without(suggested[mimes[i]], names) // the rules may differ within a type
		key := names[0]
		if byList {
			key = strings.Join(names, "\n") + "\n"
			for _, a := range offered {
				key += "\n" + a.name
			}
		}
		g := byKey[key]
		if g == nil {
			g = &group{names: names, suggested: offered}
			byKey[key] = g
			groups = append(groups, g)
		}
		g.files = append(g.files, f)
		g.mimes = append(g.mimes, mimes[i])
	}
	return groups, nil
}

// warnMissing warns when a file does not exist: detached applications hide their errors, and
// a sandboxed one cannot create it.
func warnMissing(file string, warn io.Writer) {
	if !fileExists(file) {
		_, _ = fmt.Fprintf(warn, "ouvrir: %s: no such file\n", shown(file))
	}
}

// exitStatus returns the exit status of a failed run: the application's, or 1 when it
// could not start.
func exitStatus(err error) int {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return 1
	}
	if ws, ok := exit.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal()) // as a shell reports it; ExitCode says -1
	}
	return exit.ExitCode()
}

// interrupted reports whether a terminal application was killed by ctrl+c or ctrl+\.
func interrupted(err error) bool {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return false
	}
	ws, ok := exit.Sys().(syscall.WaitStatus)
	return ok && ws.Signaled() && (ws.Signal() == syscall.SIGINT || ws.Signal() == syscall.SIGQUIT)
}
