// Package ouvrir opens files with the default application of their type, or with one
// picked in a list of the installed ones.
package ouvrir

import (
	"cmp"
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

	"github.com/samber/lo"
	"github.com/samber/mo"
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
func Open(files []string, pick bool, opts Options) error {
	config, err := loadFor(opts)
	if err != nil {
		return err
	}
	var suggest func(mime string) []foundApp
	if pick && config.Settings.suggests() {
		suggest = config.suggestions
	}
	return mo.TupleToResult(config.group(files, pick, mimeType, suggest, opts.Err)).
		Map(func(groups []*group) ([]*group, error) {
			if !pick {
				return groups, nil
			}
			return config.pickAndSave(groups, opts)
		}).
		Map(tap(func(groups []*group) error { return config.open(groups, opts) })).
		Error()
}

// pickAndSave asks for the application of each group, and saves the choices to keep. It
// returns the groups to open: see pickAll.
func (c *Config) pickAndSave(groups []*group, opts Options) ([]*group, error) {
	// Each pick offers from the configuration as read: pickAll adds the picked ones to c.
	picked, edit, err := c.pickAll(groups, c.clone().pick)
	if err != nil {
		return nil, err
	}
	if err := save(edit, opts); err != nil {
		// The picked applications are in c: the files still open with them.
		if _, err := fmt.Fprintf(opts.Err, "ouvrir: %v\n", err); err != nil {
			return nil, err
		}
	}
	return picked, nil
}

// OpenWith opens the files with the application called name, or with that alias, case
// aside, whatever their type.
func OpenWith(name string, files []string, opts Options) error {
	config, err := loadFor(opts)
	if err != nil {
		return err
	}
	app, err := config.installedApp(name)
	if err != nil {
		return err
	}
	for _, file := range files {
		warnMissing(file, opts.Err)
	}
	return config.open([]*group{{names: []string{app}, files: files}}, opts)
}

// installedApp returns the name of the application that has this name or alias, case aside.
// It fails when the configuration has none, or when it is not installed.
func (c *Config) installedApp(name string) (string, error) {
	app, ok := c.appNamed(name).Get()
	if !ok {
		return "", fmt.Errorf("unknown app %q: ouvrir check lists them", name)
	}
	if why := c.Apps[app].missing(c.here); why != "" {
		return "", fmt.Errorf("%s: %s", shown(app), why)
	}
	return app, nil
}

// open opens each group with the first of its names, all at once.
func (c *Config) open(groups []*group, opts Options) error {
	// With stdout redirected, the runs stay here: a new terminal would keep their output.
	windows := opts.Terminal == TerminalAuto && inForeground(os.Stdout.Fd()) && canOpenTerminal()
	return runAll(c.launchesAtOnce(groups, windows), opts)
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
	picks := newPicks(c)
	for _, group := range groups {
		chosen, err := pick(group)
		if err != nil {
			return nil, configEdit{}, err
		}
		picks.add(group, chosen)
	}
	return picks.groups, picks.changes(), nil
}

// picks are the choices made so far, for the configuration they change.
type picks struct {
	config *Config
	groups []*group // the files to open, by application
	edit   configEdit
	origin []mo.Option[int] // the index in edit.base of each rule of config, none for a new one
}

func newPicks(config *Config) *picks {
	return &picks{
		config: config,
		edit:   configEdit{apps: map[string]App{}, rules: map[int]Rule{}, added: map[int][]Rule{}, base: slices.Clone(config.Rules)},
		origin: lo.Times(len(config.Rules), mo.Some[int]),
	}
}

// add takes the choice made for the files of picked.
func (p *picks) add(picked *group, chosen choice) {
	name := p.name(chosen)
	first := chosen.first && name != picked.names[0] // the default already: nothing to change
	unruled := !chosen.app.configured || chosen.app.unruled
	if chosen.save && unruled || first {
		p.adopt(picked, name, first)
	}
	p.open(name, picked.files)
}

// name returns the name of the application chosen in the configuration, which it joins if
// it is not there.
func (p *picks) name(chosen choice) string {
	switch {
	case chosen.app.configured:
		return chosen.app.name
	case chosen.save || chosen.first:
		return p.config.add(chosen.app, p.edit.apps)
	}
	return p.config.add(chosen.app, nil) // to open the files only
}

// adopt makes the rules offer the application name for the files of picked: see
// Config.adopt.
func (p *picks) adopt(picked *group, name string, first bool) {
	ruled := false
	for index, file := range picked.files {
		at, ok := p.config.adopt(picked.mimes[index], filepath.Base(file), name, picked.names[0], first).Get()
		if !ok {
			p.edit.untyped = append(p.edit.untyped, file)
			continue
		}
		ruled = true
		if len(p.config.Rules) > len(p.origin) {
			p.origin = slices.Insert(p.origin, at, mo.None[int]())
		}
	}
	if first && ruled {
		p.edit.defaults = append(p.edit.defaults, name)
	}
}

// open adds files to those that open with the application name.
func (p *picks) open(name string, files []string) {
	same, found := lo.Find(p.groups, func(group *group) bool { return group.names[0] == name })
	if !found {
		p.groups = append(p.groups, &group{names: []string{name}, files: slices.Clone(files)})
		return
	}
	same.files = append(same.files, files...)
}

// changes returns the changes to save, with those of the rules.
func (p *picks) changes() configEdit {
	for index, rule := range p.config.Rules {
		switch base, known := p.origin[index].Get(); {
		case !known: // before the next rule of base: the last one, of ouvrir, is there
			next := lo.FindOrElse(p.origin[index:], mo.None[int](), mo.Option[int].IsPresent).OrEmpty()
			p.edit.added[next] = append(p.edit.added[next], rule)
		case !slices.Equal(rule.With, p.edit.base[base].With):
			p.edit.rules[base] = rule
		}
	}
	return p.edit
}

// add puts the application app in c under a key of its own, and in added unless nil, and
// returns the key. One already added keeps its key.
func (c *Config) add(app foundApp, added map[string]App) string {
	app.Title = app.title // as keyed does
	// app is not in the configuration: one there is an added one. The arguments too: another
	// entry may run the same program.
	key, known := lo.FindKeyBy(c.Apps, func(_ string, other App) bool { return reflect.DeepEqual(other, app.App) })
	if !known {
		key = slices.Collect(maps.Keys(c.keyed([]foundApp{app})))[0]
		c.Apps[key] = app.App
		c.names[strings.ToLower(key)] = key
	}
	if added != nil {
		added[key] = c.Apps[key]
	}
	return key
}

// save writes the change edit to the configuration file, but in a dry run, and says so.
func save(edit configEdit, opts Options) error {
	for _, file := range edit.untyped {
		if _, err := fmt.Fprintf(opts.Err, "ouvrir: %s: no MIME type nor extension for a rule to match: no rule changed for it\n", shown(file)); err != nil {
			return err
		}
	}
	if len(edit.apps)+len(edit.rules)+len(edit.added) == 0 {
		return nil
	}
	path, err := ConfigPath()
	if err != nil {
		return err
	}
	if opts.DryRun {
		_, err := fmt.Fprintf(opts.Err, "Without -n, would update %s: %s\n", path, edit.summary())
		return err
	}
	backup, err := editFile(path, edit)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(opts.Err, "Updated %s: %s\n%s", path, edit.summary(), previousFile(backup))
	return err
}

// summary says what e changes.
func (e configEdit) summary() string {
	var what []string
	if len(e.apps) > 0 {
		what = append(what, "added "+shownList(slices.Sorted(maps.Keys(e.apps))))
	}
	for _, name := range slices.Compact(e.defaults) {
		what = append(what, shown(name)+" is the default")
	}
	if len(what) == 0 {
		return "rules changed"
	}
	return strings.Join(what, "; ")
}

// previousFile says where the previous configuration is, or nothing without a backup.
func previousFile(backup string) string {
	if backup == "" {
		return ""
	}
	return fmt.Sprintf("The previous file is %s\n", backup)
}

// terminalRun is a run that ouvrir can start here, or in a terminal of its own.
type terminalRun struct {
	here, window launch
	movable      bool // a new terminal can open its files
}

// launchesAtOnce returns the runs that open each group with the first of its names, those
// that ouvrir waits for last.
// This terminal holds one application at a time: with windows, the first one gets it and
// the others a new terminal each.
func (c *Config) launchesAtOnce(groups []*group, windows bool) []launch {
	var detached, waited []launch
	for _, run := range lo.FlatMap(groups, c.terminalRuns) {
		switch {
		case run.here.detach:
			detached = append(detached, run.here)
		case windows && len(waited) > 0 && run.movable:
			detached = append(detached, run.window)
		default:
			waited = append(waited, run.here)
		}
	}
	return slices.Concat(detached, waited)
}

// terminalRuns returns the runs that open opened with the first of its names.
func (c *Config) terminalRuns(opened *group, _ int) []terminalRun {
	app := c.Apps[opened.names[0]]
	name := cmp.Or(app.Title, opened.names[0])
	movable := !slices.ContainsFunc(opened.files, isDescriptor)
	return lo.ZipBy2(app.launches(name, opened.files, c.here), app.launches(name, opened.files, false), func(here, window launch) terminalRun {
		return terminalRun{here, window, movable}
	})
}

// isDescriptor reports whether file names an open file of this process, as <(cmd) does in a
// shell: a new terminal, which may be another process tree, cannot open it.
func isDescriptor(file string) bool {
	return file == "/dev/stdin" || strings.HasPrefix(file, "/dev/fd/") || strings.HasPrefix(file, "/proc/self/fd/")
}

// runAll runs the launches in order, or prints them in a dry run.
func runAll(launches []launch, opts Options) error {
	if opts.DryRun {
		return printAll(launches, opts.Out)
	}
	status := 0
	for _, launch := range launches {
		err := launch.run()
		if err == nil {
			continue
		}
		status = exitStatus(err)
		if interrupted(err) {
			break // the user quit: the other files do not open, as in a shell loop
		}
		if !errors.As(err, new(*exec.ExitError)) {
			_, _ = fmt.Fprintf(opts.Err, "ouvrir: %s: %v\n", shown(launch.name), err) // could not start: the others still open
		}
	}
	if status != 0 {
		return &ExitError{Code: status}
	}
	return nil
}

// printAll prints the launches, one per line.
func printAll(launches []launch, out io.Writer) error {
	for _, launch := range launches {
		if _, err := fmt.Fprintln(out, launch); err != nil {
			return err
		}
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

// loadFor is load for a command that opens files with opts.
func loadFor(opts Options) (*Config, error) {
	config, err := load()
	if err != nil {
		return nil, err
	}
	config.here = opts.Terminal.here()
	return config, nil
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
	suggested := oncePerType(suggest)
	var groups []*group
	byKey := map[string]*group{}
	for index, file := range files {
		warnMissing(file, warn)
		mime := mimes[index]
		names := c.candidates(mime, filepath.Base(file), c.installed)
		if len(names) == 0 {
			return nil, fmt.Errorf("%s: no installed application, not even xdg-open", shown(file))
		}
		offered := &group{names: names, suggested: without(suggested(mime), names)} // the rules may differ within a type
		key := offered.key(byList)
		if !lo.HasKey(byKey, key) {
			byKey[key] = offered
			groups = append(groups, offered)
		}
		same := byKey[key]
		same.files, same.mimes = append(same.files, file), append(same.mimes, mime)
	}
	return groups, nil
}

// oncePerType returns suggest, which then runs once per MIME type. A nil one suggests
// nothing.
func oncePerType(suggest func(string) []foundApp) func(string) []foundApp {
	if suggest == nil {
		return func(string) []foundApp { return nil }
	}
	known := map[string][]foundApp{}
	return func(mime string) []foundApp {
		if _, ok := known[mime]; !ok {
			known[mime] = suggest(mime)
		}
		return known[mime]
	}
}

// key identifies the files that open together with those of g: by its default application,
// or with byList, by all those it offers.
func (g *group) key(byList bool) string {
	if !byList {
		return g.names[0]
	}
	suggested := lo.Map(g.suggested, func(app foundApp, _ int) string { return app.name })
	return strings.Join(slices.Concat(g.names, []string{""}, suggested), "\n")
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
	if signal, ok := killedBy(err).Get(); ok {
		return 128 + int(signal) // as a shell reports it; ExitCode says -1
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	return 1
}

// interrupted reports whether a terminal application was killed by ctrl+c or ctrl+\.
func interrupted(err error) bool {
	signal := killedBy(err)
	return signal == mo.Some(syscall.SIGINT) || signal == mo.Some(syscall.SIGQUIT)
}

// killedBy returns the signal that killed the application of the failed run.
func killedBy(err error) mo.Option[syscall.Signal] {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return mo.None[syscall.Signal]()
	}
	status, ok := exit.Sys().(syscall.WaitStatus)
	return mo.TupleToOption(status.Signal(), ok && status.Signaled())
}
