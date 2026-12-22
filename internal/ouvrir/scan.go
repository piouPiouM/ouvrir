package ouvrir

import (
	"bufio"
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/samber/lo"
	"github.com/samber/mo"
	"go.yaml.in/yaml/v3"
)

// mimeAppsFiles returns the mimeapps.list files, most important first, as the XDG MIME
// applications spec ranks them: desktop-specific files before the generic one, config
// directories before data directories.
func mimeAppsFiles() []string {
	desktops := lo.Compact(strings.Split(os.Getenv("XDG_CURRENT_DESKTOP"), ":"))
	names := lo.Map(desktops, func(desktop string, _ int) string { return strings.ToLower(desktop) + "-mimeapps.list" })
	names = append(names, "mimeapps.list")
	data := lo.Map(dataDirs(), func(dir string, _ int) string { return filepath.Join(dir, "applications") })
	return lo.FlatMap(slices.Concat(configDirs(), data), func(dir string, _ int) []string {
		return lo.Map(names, func(name string, _ int) string { return filepath.Join(dir, name) })
	})
}

// mimeApps is the content of a mimeapps.list file: desktop IDs by MIME type, by section.
type mimeApps map[string]map[string][]string

// scanMimeApps returns the desktop IDs, without .desktop, of each MIME type in the
// mimeapps.list files: defaults first, then added associations, in file order. removed holds
// those of the removed associations.
// shortcut: a removed association drops the app from every file, not only the less
// important ones; rank them per file if a setup needs it.
func scanMimeApps(files []string) (byMime, removed map[string][]string, err error) {
	lists, err := lo.MapErr(files, func(file string, _ int) (mimeApps, error) {
		list, err := readMimeApps(file)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return list, err
	})
	if err != nil {
		return nil, nil, err
	}
	byMime, removed = sectionOf(lists, "Default Applications"), sectionOf(lists, "Removed Associations")
	for mime, ids := range sectionOf(lists, "Added Associations") {
		byMime[mime] = append(byMime[mime], lo.Without(ids, removed[mime]...)...)
	}
	return byMime, removed, nil
}

// sectionOf returns the desktop IDs by MIME type in the section of all the lists, in their
// order.
func sectionOf(lists []mimeApps, section string) map[string][]string {
	byMime := map[string][]string{}
	for _, list := range lists {
		for mime, ids := range list[section] {
			byMime[mime] = append(byMime[mime], ids...)
		}
	}
	return byMime
}

// readMimeApps reads the mimeapps.list file at path.
func readMimeApps(path string) (mimeApps, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }() // read-only: a close error loses nothing
	sections := mimeApps{}
	section := ""
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if name, ok := strings.CutPrefix(line, "["); ok {
			section = strings.TrimSuffix(name, "]")
			continue
		}
		mime, ids := association(line)
		if len(ids) == 0 {
			continue
		}
		if sections[section] == nil {
			sections[section] = map[string][]string{}
		}
		sections[section][mime] = append(sections[section][mime], ids...)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return sections, nil
}

// association returns the MIME type and the desktop IDs, without .desktop, of a line of a
// mimeapps.list file: no ID for a line of another kind, such as a comment.
func association(line string) (mime string, ids []string) {
	mime, list, ok := strings.Cut(line, "=")
	if !ok || strings.HasPrefix(line, "#") {
		return "", nil
	}
	return strings.TrimSpace(mime), lo.FilterMap(strings.Split(list, ";"), func(id string, _ int) (string, bool) {
		id = strings.TrimSpace(id)
		return strings.TrimSuffix(id, ".desktop"), id != ""
	})
}

// Init writes the configuration made from the mimeapps.list files to the configuration
// path, after a confirmation unless yes. With DryRun, it prints it instead. With output,
// it saves that preview to the file output, and asks only to replace one.
func Init(yes bool, output string, opts Options) error {
	file, err := mo.Ok(initFile{output: output}).
		Map(initFile.locate).
		Map(initFile.generate).
		Get()
	if err != nil {
		return err
	}
	if opts.DryRun && output == "" {
		_, err := opts.Out.Write(file.config.data)
		return err
	}
	return mo.Ok(file).
		Map(tap(func(file initFile) error { return file.confirm(yes) })).
		Map(tap(func(file initFile) error { return file.write(opts.Out) })).
		Error()
}

// initFile is the file that init writes, as its steps fill it.
type initFile struct {
	output string // where the user wants the copy of the preview, or "" for the configuration
	path   string
	config generated
}

// locate finds where to write: output, the copy of the preview, or the configuration path.
func (f initFile) locate() (initFile, error) {
	if f.output == "" {
		path, err := ConfigPath()
		f.path = path
		return f, err
	}
	if info, err := os.Stat(f.output); err == nil && info.IsDir() {
		return f, fmt.Errorf("%s is a directory: give the file path, such as %s", f.output, filepath.Join(f.output, "config.yaml"))
	}
	f.path = f.output
	return f, nil
}

// generate makes the configuration from the mimeapps.list files.
func (f initFile) generate() (initFile, error) {
	byMime, _, err := scanMimeApps(mimeAppsFiles())
	if err != nil {
		return f, err
	}
	locale := menuLocale()
	f.config, err = generateConfig(byMime, func(id string) string {
		path, installed := desktopFile(id).Get()
		if !installed {
			return ""
		}
		return cmp.Or(desktopTitle(path, locale), id)
	})
	return f, err
}

// confirm asks before writing, unless yes: for a copy of the preview, only to replace a file.
func (f initFile) confirm(yes bool) error {
	exists := fileExists(f.path)
	if yes || f.output != "" && !exists {
		return nil
	}
	note := "No file there yet."
	if exists {
		note = "The current file is kept next to it, as a dated .bak file."
	}
	return confirmWrite("init", fmt.Sprintf("Write %d file types and %d applications to %s?", f.config.types, f.config.apps, f.path), note+" Preview with ouvrir init -n.")
}

// write writes the file, and says so.
func (f initFile) write(out io.Writer) error {
	write := writeConfig
	if f.output != "" && fileExists(filepath.Join(filepath.Dir(f.path), schemaFile)) {
		write = replaceFile // the schema there may be that of another configuration
	}
	backup, err := write(f.path, f.config.data, time.Now())
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "Wrote %d file types and %d applications to %s\n", f.config.types, f.config.apps, f.path); err != nil {
		return err
	}
	_, err = fmt.Fprint(out, previousFile(backup))
	return err
}

// generated is a configuration made from the mimeapps.list files.
type generated struct {
	data        []byte
	types, apps int
}

// initConfig is what init writes of a configuration, with the keys in this order.
type initConfig struct {
	Apps  map[string]initApp `yaml:"apps"`
	Rules []initRule         `yaml:"rules"`
}

type initApp struct {
	Title   string `yaml:"title"`
	Desktop string `yaml:"desktop"`
}

type initRule struct {
	Match []string `yaml:"match"`
	With  []string `yaml:"with"`
}

// openedType is a MIME type, with the desktop IDs of the applications that open it.
type openedType struct {
	mime string
	ids  []string
}

// generateConfig returns a configuration with one desktop app per installed desktop ID,
// and one rule per list of apps, with the MIME types that use it. title returns the full
// name of an application, or "" when it is not installed. URL schemes and volume contents
// are left out: ouvrir opens files.
func generateConfig(byMime map[string][]string, title func(id string) string) (generated, error) {
	mimes := lo.Reject(slices.Sorted(maps.Keys(byMime)), func(mime string, _ int) bool {
		return strings.HasPrefix(mime, "x-scheme-handler/") || strings.HasPrefix(mime, "x-content/")
	})
	ids := lo.Uniq(lo.FlatMap(mimes, func(mime string, _ int) []string { return byMime[mime] }))
	titles := lo.PickBy(lo.SliceToMap(ids, func(id string) (string, string) { return id, title(id) }), func(_, title string) bool { return title != "" })
	types := lo.FilterMap(mimes, func(mime string, _ int) (openedType, bool) {
		installed := lo.Filter(lo.Uniq(byMime[mime]), func(id string, _ int) bool { return lo.HasKey(titles, id) })
		return openedType{mime, installed}, len(installed) > 0
	})
	keys := appKeys(slices.Collect(maps.Keys(titles)))
	config := initConfig{
		Apps: lo.MapEntries(titles, func(id, title string) (string, initApp) {
			return keys[id], initApp{Title: title, Desktop: id}
		}),
		Rules: initRules(types, keys),
	}
	data, err := config.encode()
	if err != nil {
		return generated{}, err
	}
	if _, err := parseConfig(bytes.NewReader(data)); err != nil {
		return generated{}, fmt.Errorf("generated configuration: %w", err)
	}
	return generated{data: data, types: len(types), apps: len(config.Apps)}, nil
}

// initRules returns one rule per list of applications of types, that names them by their
// keys, by desktop ID.
func initRules(types []openedType, keys map[string]string) []initRule {
	sameApps := lo.PartitionBy(types, func(opened openedType) string { return strings.Join(opened.ids, ";") })
	return lo.Map(sameApps, func(types []openedType, _ int) initRule {
		return initRule{
			Match: lo.Map(types, func(opened openedType, _ int) string { return opened.mime }),
			With:  lo.Map(types[0].ids, func(id string, _ int) string { return keys[id] }),
		}
	})
}

// encode returns the text of the configuration, with its header and the default settings.
func (c initConfig) encode() ([]byte, error) {
	var text bytes.Buffer
	text.WriteString(modeline() + "# Generated by ouvrir init from the mimeapps.list files.\n\n" + fmt.Sprintf("version: %d\n\n", currentVersion()) + defaultSettings)
	encoder := yaml.NewEncoder(&text)
	encoder.SetIndent(2)
	if err := encoder.Encode(c); err != nil {
		return nil, err
	}
	err := encoder.Close()
	return text.Bytes(), err
}

// appKeys returns the key of each desktop ID in the configuration: its short ID, or the
// whole ID when several applications share the short one, in lowercase.
func appKeys(ids []string) map[string]string {
	count := lo.CountValuesBy(ids, shortKey)
	count["xdg-open"]++ // the application parseConfig adds
	keys, taken := map[string]string{}, map[string]bool{}
	for _, id := range slices.Sorted(slices.Values(ids)) {
		key := shortKey(id)
		if count[key] > 1 {
			key = machineName(id)
		}
		key = freeName(key, "-desktop", func(key string) bool { return taken[key] }) // the IDs may differ by case only
		keys[id], taken[key] = key, true
	}
	return keys
}

// defaultSettings is the settings block init writes first, with the default of each setting.
const defaultSettings = `# How the commands work, by command: every setting is optional.
settings:
  pick:
    suggestions: true # also offer installed applications that no rule gives
  scan:
    removeWithoutConfirmation: false # info scan asks before removing applications

`

// maxLine is the length above which a list of the generated configuration gets one item per
// line, as Prettier does: formatting the file later then changes nothing.
const maxLine = 80

// flowList is a line of a key and its list: indentation and dash, key, list.
var flowList = regexp.MustCompile(`^( *(?:- )?)(\w+:) (\[.*\])\n$`)

// foldLists puts each item of the lists on lines longer than maxLine on its own line: the
// YAML encoder never breaks them.
func foldLists(data []byte) ([]byte, error) {
	lines, err := lo.MapErr(slices.Collect(strings.Lines(string(data))), foldLine)
	return []byte(strings.Join(lines, "")), err
}

// foldLine is foldLists for one line.
func foldLine(line string, _ int) (string, error) {
	parts := flowList.FindStringSubmatch(line)
	if parts == nil || utf8.RuneCountInString(strings.TrimSuffix(line, "\n")) <= maxLine {
		return line, nil
	}
	margin, key, text := parts[1], parts[2], parts[3]
	list, err := yamlDocument([]byte(text))
	if err != nil {
		return "", err
	}
	indent := strings.Repeat(" ", len(margin)+2)
	items, err := lo.MapErr(list.Content[0].Content, func(item *yaml.Node, _ int) (string, error) {
		text, err := flowItem(item)
		return indent + "  " + text + ",\n", err
	})
	return margin + key + "\n" + indent + "[\n" + strings.Join(items, "") + indent + "]\n", err
}

// writeConfig writes data to path, through a link to a dotfiles repository. It returns the backup of the old file, or "" when there was none. Each run makes its own
// backup: a second run must not replace the backup of a hand-written file. When data starts
// with the modeline, the schema it names follows: see writeSchema.
func writeConfig(path string, data []byte, now time.Time) (string, error) {
	backup, err := replaceFile(path, data, now)
	if err == nil && bytes.HasPrefix(data, []byte(modeline())) {
		if err = writeSchema(path, data); err != nil {
			err = fmt.Errorf("wrote %s, but not its schema: %w", path, err)
		}
	}
	return backup, err
}

// writeSchema writes the schema of the configuration data next to path, where the editor
// that opens path finds it, so that it completes the current applications. A file there
// that is not a schema of ouvrir stays as it is.
func writeSchema(path string, data []byte) error {
	schemaPath := filepath.Join(filepath.Dir(path), schemaFile)
	if old, err := os.ReadFile(schemaPath); err == nil && !bytes.Contains(old, []byte(`"title": "ouvrir configuration"`)) {
		return nil
	}
	config, err := parseConfig(bytes.NewReader(data))
	if err != nil {
		return err
	}
	completed, err := completeSchema(config)
	if err != nil {
		return err
	}
	return os.WriteFile(schemaPath, completed, 0o600)
}

// replaceFile is writeConfig without the schema.
func replaceFile(path string, data []byte, now time.Time) (string, error) {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	temporary, err := writeTemporary(dir, data)
	defer func() { _ = os.Remove(temporary) }() // gone once renamed
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(path); err == nil {
		if err := os.Chmod(temporary, info.Mode().Perm()); err != nil {
			return "", err
		}
	}
	// A link, not a rename: the old file stays at path until the new one replaces it.
	backup := path + "." + now.Format("20060102-150405") + ".bak"
	if err := os.Link(path, backup); errors.Is(err, fs.ErrNotExist) {
		backup = ""
	} else if err != nil {
		return "", fmt.Errorf("backing up the configuration: %w", err)
	}
	if err := os.Rename(temporary, path); err != nil {
		return "", err
	}
	return backup, nil
}

// writeTemporary writes data to a new file in dir, and returns its path, even when it fails
// after creating it.
func writeTemporary(dir string, data []byte) (string, error) {
	file, err := os.CreateTemp(dir, ".config-*.yaml")
	if err != nil {
		return "", err
	}
	_, err = file.Write(data)
	return file.Name(), cmp.Or(err, file.Close())
}
