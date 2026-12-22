package ouvrir

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"reflect"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/samber/mo"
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
	entry, found := rootEntry(doc, "version").Get()
	if !found {
		return 1, nil
	}
	version := 0
	if err := entry.value.Decode(&version); err != nil || version < 1 {
		return 0, fmt.Errorf("line %d: version is the version of the format, a number: %d for this ouvrir", entry.key.Line, currentVersion())
	}
	return version, nil
}

// checkVersion fails when this ouvrir is too old for the configuration data.
func checkVersion(data []byte) error {
	doc, err := yamlDocument(data)
	if err != nil {
		return err
	}
	version, err := formatVersion(doc)
	if err == nil && version > currentVersion() {
		err = fmt.Errorf("version %d of the format is of a newer ouvrir, this one reads up to %d: update ouvrir", version, currentVersion())
	}
	return err
}

// draft is a configuration on its way to the current format, and what changed in it.
type draft struct {
	data    []byte
	changes []string
}

// migrated returns the configuration data in the current format, and says what changed. It
// fails unless ouvrir reads the result.
func migrated(data []byte) (out []byte, changes []string, err error) {
	result, err := mo.Ok(draft{data: data}).
		Map(draft.update).
		Map(tap(draft.check)).
		Get()
	return result.data, result.changes, err
}

// update runs the migrations on d if it has anything outdated.
func (d draft) update() (draft, error) {
	// A newer format may have what this one calls outdated: migrating would downgrade it.
	if err := checkVersion(d.data); err != nil {
		return draft{}, err
	}
	if len(outdated(d.data)) == 0 {
		return d, nil
	}
	return d.runMigrations().
		MapErr(func(err error) (draft, error) {
			return draft{}, fmt.Errorf("cannot migrate the configuration, nothing written: %w", err)
		}).
		Get()
}

// check fails unless ouvrir reads d.
func (d draft) check() error {
	_, err := parseConfig(bytes.NewReader(d.data))
	return err
}

// runMigrations runs the migrations from the version of d on, and those of the versions
// before that d still needs, then sets its version.
func (d draft) runMigrations() mo.Result[draft] {
	return lo.Reduce(migrations, func(result mo.Result[draft], step migration, index int) mo.Result[draft] {
		return result.Map(func(before draft) (draft, error) { return before.migrate(step, index+1) })
	}, mo.Ok(d)).
		Map(draft.stamp)
}

// migrate returns d after the migration step, from the version from of the format, if it
// needs it.
func (d draft) migrate(step migration, from int) (draft, error) {
	doc, err := yamlDocument(d.data)
	if err != nil {
		return draft{}, err
	}
	version, err := formatVersion(doc)
	if err != nil {
		return draft{}, err
	}
	if version > from && len(step.outdated(doc)) == 0 {
		return d, nil
	}
	data, changes, err := step.apply(d.data, doc)
	return draft{data: data, changes: append(d.changes, changes...)}, err
}

// stamp returns d with the current version.
func (d draft) stamp() (draft, error) {
	stamped, err := setVersion(d.data, currentVersion())
	if err != nil || bytes.Equal(stamped, d.data) {
		return d, err
	}
	return draft{data: stamped, changes: append(d.changes, fmt.Sprintf("The format is now version %d", currentVersion()))}, nil
}

// setVersion returns data with this version of the format: on a line of its own after the
// comments that start the file, or before its first key.
func setVersion(data []byte, version int) ([]byte, error) {
	doc, err := yamlDocument(data)
	if err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("unexpected layout")
	}
	edit := &textEdit{text: string(data)}
	edit.writeVersion(doc.Content[0], version)
	return mo.TupleToResult(edit.apply()).
		Map(tap(func(out []byte) error { return checkSetVersion(data, out, version) })).
		Get()
}

// writeVersion sets the version in the mapping root of the document.
func (t *textEdit) writeVersion(root *yaml.Node, version int) {
	line := fmt.Sprintf("version: %d", version)
	if current, found := entryNamed(root, "version").Get(); found {
		start, end := t.span(current.value)
		t.write(start, end, fmt.Sprint(version))
		return
	}
	if len(root.Content) == 0 { // {}
		t.insert(strings.Index(t.text, "{")+1, line)
		return
	}
	first := root.Content[0]
	start, margin := t.start(first), strings.Repeat(" ", first.Column-1) // the root may be indented
	if isFlow(root) {
		t.insert(start, line+", ")
		return
	}
	if header := headerEnd(t.text[:start]); header > 0 {
		t.insert(header, margin+line+"\n\n")
		return
	}
	t.insert(start, line+"\n"+margin)
}

// checkSetVersion fails unless out is data with this version, and nothing else.
func checkSetVersion(data, out []byte, version int) error {
	var before, after map[string]any
	if err := errors.Join(yaml.Unmarshal(data, &before), yaml.Unmarshal(out, &after)); err != nil {
		return err
	}
	if !reflect.DeepEqual(lo.Assign(before, map[string]any{"version": version}), after) {
		return errors.New("unexpected layout")
	}
	return nil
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
	doc, err := yamlDocument(data)
	if err != nil || len(doc.Content) == 0 {
		return nil // loading it says why
	}
	version, err := formatVersion(doc)
	if err != nil {
		return nil
	}
	what := lo.FlatMap(migrations, func(step migration, _ int) []string { return step.outdated(doc) })
	if version < currentVersion() {
		return append([]string{fmt.Sprintf("version %d of the format", version)}, what...)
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
func WarnDeprecated(opts Options) error {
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
	what := outdated(data)
	if len(what) == 0 {
		return nil
	}
	_, err = fmt.Fprintf(opts.Err, "ouvrir: deprecated in the configuration: %s. It still works, and ouvrir migrate updates it.\n", strings.Join(what, ", "))
	return err
}

// fileMigration is the migration of the configuration file, as its steps fill it.
type fileMigration struct {
	path    string
	current []byte // the text of the file
	updated draft
}

// Migrate updates the configuration, whatever its version, to the current format, after a
// confirmation unless yes. With DryRun, it prints the result instead.
func Migrate(yes bool, opts Options) error {
	file, err := mo.Ok(fileMigration{}).
		Map(fileMigration.locate).
		Map(fileMigration.read).
		Map(fileMigration.migrate).
		Get()
	switch {
	case err != nil:
		return err
	case opts.DryRun:
		_, err := opts.Out.Write(file.updated.data)
		return err
	case bytes.Equal(file.updated.data, file.current):
		_, err := fmt.Fprintf(opts.Out, "%s is in the current format already.\n", file.path)
		return err
	}
	return mo.Ok(file).
		Map(tap(func(file fileMigration) error { return file.printChanges(opts.Out) })).
		Map(tap(func(file fileMigration) error { return file.confirm(yes) })).
		Map(tap(func(file fileMigration) error { return file.write(opts.Out) })).
		Error()
}

// locate finds the path of the configuration file.
func (m fileMigration) locate() (fileMigration, error) {
	path, err := ConfigPath()
	m.path = path
	return m, err
}

// read reads the configuration file, which has to exist.
func (m fileMigration) read() (fileMigration, error) {
	data, err := os.ReadFile(m.path)
	if errors.Is(err, fs.ErrNotExist) {
		return m, fmt.Errorf("no configuration to migrate: %s does not exist", m.path)
	}
	m.current = data
	return m, err
}

// migrate brings the text of the file to the current format.
func (m fileMigration) migrate() (fileMigration, error) {
	data, changes, err := migrated(m.current)
	if err != nil {
		return m, fmt.Errorf("%s: %w", m.path, err)
	}
	m.updated = draft{data: data, changes: changes}
	return m, nil
}

// printChanges prints what the migration changes, one change per line.
func (m fileMigration) printChanges(out io.Writer) error {
	for _, change := range m.updated.changes {
		if _, err := fmt.Fprintln(out, change); err != nil {
			return err
		}
	}
	return nil
}

// confirm asks before the file changes, unless yes.
func (m fileMigration) confirm(yes bool) error {
	if yes {
		return nil
	}
	return confirmWrite("migrate", fmt.Sprintf("Update %s?", m.path), "The current file is kept next to it, as a dated .bak file. Preview with ouvrir migrate -n.")
}

// write writes the file in the current format, and says where the previous one is.
func (m fileMigration) write(out io.Writer) error {
	backup, err := writeConfig(m.path, m.updated.data, time.Now())
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Updated %s\nThe previous file is %s\n", m.path, backup)
	return err
}
