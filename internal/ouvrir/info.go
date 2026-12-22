package ouvrir

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"

	"charm.land/huh/v2"
	"github.com/samber/lo"
	"github.com/samber/mo"
	"go.yaml.in/yaml/v3"
)

// Mime prints the MIME type of each file, as the rules match it. It reports the files
// without one, and fails after the others.
func Mime(files []string, opts Options) error {
	if err := needMimeTool(); err != nil {
		return err
	}
	mimes := mapParallel(files, mimeType)
	for index, file := range files {
		if err := printMime(file, mimes[index], opts); err != nil {
			return err
		}
	}
	if slices.Contains(mimes, "") {
		return &ExitError{Code: 1}
	}
	return nil
}

// printMime prints the type mime of file, or reports why it has none.
func printMime(file, mime string, opts Options) error {
	if mime != "" {
		_, err := fmt.Fprintf(opts.Out, "%s: %s\n", shown(file), mime)
		return err
	}
	why := "no MIME type"
	if _, err := os.Stat(file); err != nil {
		why = errors.Unwrap(err).Error()
	}
	_, err := fmt.Fprintf(opts.Err, "ouvrir: %s: %s\n", shown(file), why)
	return err
}

// AppKind prints the kind and value of the applications whose name contains name, or with
// exact, of the one called name, to copy into the configuration. Several get their name in
// a comment. It reports the options their desktop entries add.
func AppKind(name string, exact bool, opts Options) error {
	name = strings.TrimSpace(name)
	short := appImageName(strings.TrimSuffix(name, ".desktop")) // when name is a file name
	if short == "" {
		return errors.New("the name of the application is empty")
	}
	find := search
	if exact {
		find = lookup
	}
	apps := find(name)
	if len(apps) == 0 && short != name {
		apps = find(short)
	}
	if len(apps) == 0 {
		return fmt.Errorf("no application %s: no desktop entry, program on PATH or AppImage has this name", shown(name))
	}
	lines, err := kindLines(apps)
	if err != nil {
		return err
	}
	for index, app := range apps {
		if _, err := fmt.Fprintln(opts.Out, lines[index]); err != nil {
			return err
		}
		if err := reportOptions(app, opts.Err); err != nil {
			return err
		}
	}
	return nil
}

// kindLines returns the line of each of apps to copy into the configuration, with its name
// in a comment when there are several.
func kindLines(apps []foundApp) ([]string, error) {
	lines, err := lo.MapErr(apps, func(app foundApp, _ int) (string, error) {
		key := app.kind
		if key == "cmd" {
			key = app.name // the short form: name: command
		}
		line, err := yaml.Marshal(map[string]string{key: app.value})
		return strings.TrimSpace(string(line)), err
	})
	if err != nil || len(apps) == 1 {
		return lines, err
	}
	width := widest(lines)
	return lo.Map(lines, func(line string, index int) string {
		return pad(line, width) + "  # " + shown(apps[index].title)
	}), nil
}

// reportOptions says which options the desktop entry of app adds to its command, if any.
func reportOptions(app foundApp, report io.Writer) error {
	if len(app.Args) == 0 && len(app.Env) == 0 && !app.Each {
		return nil
	}
	full, err := marshalApps(map[string]App{app.name: app.App}, 2)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(report, "With the options of its desktop entry:\n%s", full)
	return err
}

// Scan asks which applications of this machine to add to the configuration, and adds them.
func Scan(opts Options) error {
	scan, err := mo.Ok(configScan{}).
		Map(configScan.locate).
		Map(configScan.search).
		Get()
	if err != nil {
		return err
	}
	if len(scan.found) == 0 {
		_, err := fmt.Fprintln(opts.Out, "No application found.")
		return err
	}
	return mo.Ok(scan).
		Map(configScan.pick).
		Map(configScan.confirm).
		Map(tap(func(scan configScan) error { return scan.save(opts) })).
		Error()
}

// configScan is a scan of this machine for a configuration, as its steps fill it.
type configScan struct {
	path    string
	config  *Config
	found   []foundApp
	added   []foundApp // those to add
	removed []string   // the names of those to remove
}

// locate finds the path of the configuration file.
func (s configScan) locate() (configScan, error) {
	path, err := ConfigPath()
	s.path = path
	return s, err
}

// search reads the configuration, and finds the applications of this machine.
func (s configScan) search() (configScan, error) {
	config, err := loadConfig(s.path)
	if err != nil {
		return s, err
	}
	s.config, s.found = config, config.scan()
	return s, nil
}

// pick asks which applications the configuration is to have.
func (s configScan) pick() (configScan, error) {
	added, removed, err := pickApps(s.found)
	s.added, s.removed = added, removed
	return s, err
}

// confirm asks whether to remove the applications to remove, unless the settings say not to
// ask. A no keeps them.
func (s configScan) confirm() (configScan, error) {
	if len(s.removed) == 0 || s.config.Settings.Scan.RemoveWithoutConfirmation {
		return s, nil
	}
	what := "applications"
	if len(s.removed) == 1 {
		what = "application"
	}
	no := " No keeps them."
	if len(s.added) > 0 {
		no = fmt.Sprintf(" No keeps them, and still adds the %d selected.", len(s.added))
	}
	yes, err := confirm("scan", fmt.Sprintf("Remove %d %s from the configuration: %s?", len(s.removed), what, shownList(s.removed)),
		"Their rules lose them, and a rule left without any goes too. The current file is kept next to it, as a dated .bak file."+no)
	if errors.Is(err, huh.ErrUserAborted) {
		return s, errCancelled
	}
	if !yes {
		s.removed = nil
	}
	return s, err
}

// save makes the changes to the configuration, if any.
func (s configScan) save(opts Options) error {
	if len(s.added) == 0 && len(s.removed) == 0 {
		_, err := fmt.Fprintln(opts.Out, "Nothing changed: the configuration is unchanged.")
		return err
	}
	edit := s.config.removal(s.removed)
	edit.apps = s.config.keyed(s.added)
	return saveScan(s.path, edit, opts)
}

// saveScan makes the change edit of the scan to the configuration file at path, created if
// needed.
func saveScan(path string, edit configEdit, opts Options) error {
	backup, err := editFile(path, edit)
	if err != nil {
		return err
	}
	text := ""
	if len(edit.apps) > 0 {
		text += fmt.Sprintf("Added to %s: %s\n", path, shownList(slices.Sorted(maps.Keys(edit.apps))))
	}
	if len(edit.removed) > 0 {
		text += fmt.Sprintf("Removed from %s: %s\n", path, shownList(edit.removed))
	}
	text += previousFile(backup)
	if len(edit.apps) > 0 {
		text += "Name the new ones in the with list of a rule to open files with them.\n"
	}
	_, err = fmt.Fprint(opts.Out, text)
	return err
}

// shownList returns names as shown, separated by commas: they may come from file names.
func shownList(names []string) string {
	return strings.Join(lo.Map(names, func(name string, _ int) string { return shown(name) }), ", ")
}
