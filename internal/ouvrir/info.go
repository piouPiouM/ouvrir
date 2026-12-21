package ouvrir

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"go.yaml.in/yaml/v3"
)

// Mime prints the MIME type of each file, as the rules match it. It reports the files
// without one, and fails after the others.
func Mime(files []string, o Options) error {
	if err := needMimeTool(); err != nil {
		return err
	}
	failed := false
	for i, mime := range mapParallel(files, mimeType) {
		if mime == "" {
			failed = true
			why := "no MIME type"
			if _, err := os.Stat(files[i]); err != nil {
				why = errors.Unwrap(err).Error()
			}
			if _, err := fmt.Fprintf(o.Err, "ouvrir: %s: %s\n", shown(files[i]), why); err != nil {
				return err
			}
			continue
		}
		if _, err := fmt.Fprintf(o.Out, "%s: %s\n", shown(files[i]), mime); err != nil {
			return err
		}
	}
	if failed {
		return &ExitError{Code: 1}
	}
	return nil
}

// AppKind prints the kind and value of the applications whose name contains name, or with
// exact, of the one called name, to copy into the configuration. Several get their name in
// a comment. It reports the options their desktop entries add.
func AppKind(name string, exact bool, o Options) error {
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
	lines, width := make([]string, len(apps)), 0
	for i, a := range apps {
		key := a.kind
		if key == "cmd" {
			key = a.name // the short form: name: command
		}
		line, err := yaml.Marshal(map[string]string{key: a.value})
		if err != nil {
			return err
		}
		lines[i] = strings.TrimSpace(string(line))
		width = max(width, lipgloss.Width(lines[i]))
	}
	for i, a := range apps {
		line := lines[i]
		if len(apps) > 1 {
			line = pad(line, width) + "  # " + shown(a.title)
		}
		if _, err := fmt.Fprintln(o.Out, line); err != nil {
			return err
		}
		if len(a.Args) == 0 && len(a.Env) == 0 && !a.Each {
			continue
		}
		full, err := marshalApps(map[string]App{a.name: a.App}, 2)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(o.Err, "With the options of its desktop entry:\n%s", full); err != nil {
			return err
		}
	}
	return nil
}

// Scan asks which applications of this machine to add to the configuration, and adds them.
func Scan(o Options) error {
	path, err := ConfigPath()
	if err != nil {
		return err
	}
	c, err := loadConfig(path)
	if err != nil {
		return err
	}
	found := c.scan()
	if len(found) == 0 {
		_, err := fmt.Fprintln(o.Out, "No application found.")
		return err
	}
	added, removed, err := pickApps(found)
	if err != nil {
		return err
	}
	if len(removed) > 0 && !c.Settings.Scan.RemoveWithoutConfirmation {
		what := "applications"
		if len(removed) == 1 {
			what = "application"
		}
		no := " No keeps them."
		if len(added) > 0 {
			no = fmt.Sprintf(" No keeps them, and still adds the %d selected.", len(added))
		}
		ok, err := confirm("scan", fmt.Sprintf("Remove %d %s from the configuration: %s?", len(removed), what, shownList(removed)),
			"Their rules lose them, and a rule left without any goes too. The current file is kept next to it, as a dated .bak file."+no)
		if errors.Is(err, huh.ErrUserAborted) {
			return errCancelled
		}
		if err != nil {
			return err
		}
		if !ok {
			removed = nil
		}
	}
	if len(added) == 0 && len(removed) == 0 {
		_, err := fmt.Fprintln(o.Out, "Nothing changed: the configuration is unchanged.")
		return err
	}
	e := c.removal(removed)
	e.apps = c.keyed(added)
	return saveScan(path, e, o)
}

// saveScan makes the change e of the scan to the configuration file at path, created if
// needed.
func saveScan(path string, e configEdit, o Options) error {
	backup, err := editFile(path, e)
	if err != nil {
		return err
	}
	msg := ""
	if len(e.apps) > 0 {
		msg += fmt.Sprintf("Added to %s: %s\n", path, shownList(slices.Sorted(maps.Keys(e.apps))))
	}
	if len(e.removed) > 0 {
		msg += fmt.Sprintf("Removed from %s: %s\n", path, shownList(e.removed))
	}
	if backup != "" {
		msg += fmt.Sprintf("The previous file is %s\n", backup)
	}
	if len(e.apps) > 0 {
		msg += "Name the new ones in the with list of a rule to open files with them.\n"
	}
	_, err = fmt.Fprint(o.Out, msg)
	return err
}

// shownList returns names as shown, separated by commas: they may come from file names.
func shownList(names []string) string {
	s := make([]string, len(names))
	for i, n := range names {
		s[i] = shown(n)
	}
	return strings.Join(s, ", ")
}
