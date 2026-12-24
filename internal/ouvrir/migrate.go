package ouvrir

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"reflect"
	"strings"
	"time"

	"charm.land/huh/v2"
	"go.yaml.in/yaml/v3"
)

// migration is one change of the format of the configuration.
type migration struct {
	// outdated returns what doc has of the format before, as the user knows it.
	outdated func(doc *yaml.Node) []string
	// apply returns data, whose document is doc, in the format after, and says what changed.
	// It also runs on a file of an older version that has nothing outdated for it.
	apply func(data []byte, doc *yaml.Node) (out []byte, changes []string, err error)
}

// migrations are the changes of the format, the oldest first: the first one goes from
// version 1 of the format, of ouvrir 1.1, to version 2, and so on. Each one takes what the
// one before leaves, so a configuration of any version gets to the current format at once.
//
// To change the format, add one at the end, set the version in config.schema.json and
// config.example.yaml, and never remove one. They read the file without the types of the
// current format: they have to work once ouvrir no longer reads the old one.
var migrations = []migration{shortKeys}

// currentVersion returns the version of the format that this ouvrir writes.
func currentVersion() int { return len(migrations) + 1 }

// formatVersion returns the version of the format of doc: 1 without the version key, which
// ouvrir 1.1 did not have.
func formatVersion(doc *yaml.Node) (int, error) {
	key, value, _ := rootKey(doc, "version")
	if key == nil {
		return 1, nil
	}
	v := 0
	if err := value.Decode(&v); err != nil || v < 1 {
		return 0, fmt.Errorf("line %d: version is the version of the format, a number: %d for this ouvrir", key.Line, currentVersion())
	}
	return v, nil
}

// checkVersion fails when this ouvrir is too old for the configuration data.
func checkVersion(data []byte) error {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return err
	}
	v, err := formatVersion(&doc)
	if err == nil && v > currentVersion() {
		err = fmt.Errorf("version %d of the format is of a newer ouvrir, this one reads up to %d: update ouvrir", v, currentVersion())
	}
	return err
}

// migrated returns the configuration data in the current format, and says what changed. It
// fails unless ouvrir reads the result.
func migrated(data []byte) (out []byte, changes []string, err error) {
	// A newer format may have what this one calls outdated: migrating would downgrade it.
	if err := checkVersion(data); err != nil {
		return nil, nil, err
	}
	if len(outdated(data)) > 0 {
		if out, changes, err = runMigrations(data); err != nil {
			return nil, nil, fmt.Errorf("cannot migrate the configuration, nothing written: %w", err)
		}
	} else {
		out = data
	}
	if _, err := parseConfig(bytes.NewReader(out)); err != nil {
		return nil, nil, err
	}
	return out, changes, nil
}

// runMigrations runs the migrations from the version of data on, and those of the versions
// before that data still needs, then sets its version.
func runMigrations(data []byte) (out []byte, changes []string, err error) {
	out = data
	for i, m := range migrations {
		var doc yaml.Node
		if err := yaml.Unmarshal(out, &doc); err != nil {
			return nil, nil, err
		}
		v, err := formatVersion(&doc)
		if err != nil {
			return nil, nil, err
		}
		if v > i+1 && len(m.outdated(&doc)) == 0 {
			continue
		}
		var changed []string
		if out, changed, err = m.apply(out, &doc); err != nil {
			return nil, nil, err
		}
		changes = append(changes, changed...)
	}
	v := currentVersion()
	stamped, err := setVersion(out, v)
	if err == nil && !bytes.Equal(stamped, out) {
		changes = append(changes, fmt.Sprintf("The format is now version %d", v))
	}
	return stamped, changes, err
}

// setVersion returns data with the version v of the format: on a line of its own after the
// comments that start the file, or before its first key.
func setVersion(data []byte, v int) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("unexpected layout")
	}
	root, line := doc.Content[0], fmt.Sprintf("version: %d", v)
	t := &textEdit{text: string(data)}
	insert := func(at int, text string) { t.changes = append(t.changes, change{at, at, text}) }
	switch _, value, _ := rootKey(&doc, "version"); {
	case value != nil:
		start, end := t.span(value)
		t.changes = append(t.changes, change{start, end, fmt.Sprint(v)})
	case len(root.Content) == 0: // {}
		insert(strings.Index(t.text, "{")+1, line)
	case root.Style&yaml.FlowStyle != 0:
		start, _ := t.span(root.Content[0])
		insert(start, line+", ")
	default:
		start, _ := t.span(root.Content[0])
		margin := strings.Repeat(" ", root.Content[0].Column-1) // the root may be indented
		if header := headerEnd(t.text[:start]); header > 0 {
			insert(header, margin+line+"\n\n")
		} else {
			insert(start, line+"\n"+margin)
		}
	}
	out, err := t.apply()
	if err != nil {
		return nil, err
	}
	var before, after map[string]any
	if err := errors.Join(yaml.Unmarshal(data, &before), yaml.Unmarshal(out, &after)); err != nil {
		return nil, err
	}
	if before == nil {
		before = map[string]any{}
	}
	before["version"] = v
	if !reflect.DeepEqual(before, after) {
		return nil, errors.New("unexpected layout")
	}
	return out, nil
}

// headerEnd returns the offset after the comments that start text, which comes before the
// first key, and the blank line that follows them; or 0 without such a line.
func headerEnd(text string) int {
	if strings.Contains("\n"+text, "\n---") { // the document starts later
		return 0
	}
	at := 0
	for line := range strings.Lines(text) {
		at += len(line)
		switch {
		case strings.TrimSpace(line) == "" && at > len(line):
			return at
		case !strings.HasPrefix(line, "#"):
			return 0
		}
	}
	return 0
}

// outdated returns what the configuration data has of older formats. An empty one has
// nothing.
func outdated(data []byte) []string {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil || len(doc.Content) == 0 {
		return nil // loading it says why
	}
	v, err := formatVersion(&doc)
	if err != nil {
		return nil
	}
	var what []string
	if v < currentVersion() {
		what = append(what, fmt.Sprintf("version %d of the format", v))
	}
	for _, m := range migrations {
		what = append(what, m.outdated(&doc)...)
	}
	return what
}

// migrates reports whether data, that ouvrir cannot read, is only outdated.
func migrates(data []byte) bool {
	_, _, err := migrated(data)
	return err == nil && len(outdated(data)) > 0
}

// WarnDeprecated says what is outdated in the configuration, and what updates it. One that
// does not load is left to the commands that need it.
func WarnDeprecated(o Options) error {
	path, err := ConfigPath()
	if err != nil {
		return nil
	}
	if _, err := loadConfig(path); err != nil {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil // no file: nothing outdated
	}
	if what := outdated(data); len(what) > 0 {
		_, err = fmt.Fprintf(o.Err, "ouvrir: deprecated in the configuration: %s. It still works, and ouvrir migrate updates it.\n", strings.Join(what, ", "))
	}
	return err
}

// Migrate updates the configuration, whatever its version, to the current format, after a
// confirmation unless yes. With DryRun, it prints the result instead.
func Migrate(yes bool, o Options) error {
	path, err := ConfigPath()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("no configuration to migrate: %s does not exist", path)
	}
	if err != nil {
		return err
	}
	out, changes, err := migrated(data)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if o.DryRun {
		_, err := o.Out.Write(out)
		return err
	}
	if bytes.Equal(out, data) {
		_, err := fmt.Fprintf(o.Out, "%s is in the current format already.\n", path)
		return err
	}
	for _, change := range changes {
		if _, err := fmt.Fprintln(o.Out, change); err != nil {
			return err
		}
	}
	if !yes {
		ok, err := confirm("migrate", fmt.Sprintf("Update %s?", path), "The current file is kept next to it, as a dated .bak file. Preview with ouvrir migrate -n.")
		if errors.Is(err, huh.ErrUserAborted) || err == nil && !ok {
			return errCancelled
		}
		if err != nil {
			return fmt.Errorf("%w (or pass --yes)", err)
		}
	}
	backup, err := writeConfig(path, out, time.Now())
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(o.Out, "Updated %s\nThe previous file is %s\n", path, backup)
	return err
}
