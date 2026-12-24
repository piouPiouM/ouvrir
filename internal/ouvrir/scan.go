package ouvrir

import (
	"bufio"
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/huh/v2"
	"go.yaml.in/yaml/v3"
)

// mimeAppsFiles returns the mimeapps.list files, most important first, as the XDG MIME
// applications spec ranks them: desktop-specific files before the generic one, config
// directories before data directories.
func mimeAppsFiles() []string {
	var names []string
	for d := range strings.SplitSeq(os.Getenv("XDG_CURRENT_DESKTOP"), ":") {
		if d != "" {
			names = append(names, strings.ToLower(d)+"-mimeapps.list")
		}
	}
	names = append(names, "mimeapps.list")
	var dirs []string
	dirs = append(dirs, configDirs()...)
	for _, d := range dataDirs() {
		dirs = append(dirs, filepath.Join(d, "applications"))
	}
	var files []string
	for _, d := range dirs {
		for _, n := range names {
			files = append(files, filepath.Join(d, n))
		}
	}
	return files
}

// scanMimeApps returns the desktop IDs, without .desktop, of each MIME type in the
// mimeapps.list files: defaults first, then added associations, in file order. removed holds
// those of the removed associations.
// shortcut: a removed association drops the app from every file, not only the less
// important ones; rank them per file if a setup needs it.
func scanMimeApps(files []string) (byMime, removed map[string][]string, err error) {
	defaults, added := map[string][]string{}, map[string][]string{}
	removed = map[string][]string{}
	for _, f := range files {
		sections, err := readMimeApps(f)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		for mime, ids := range sections["Default Applications"] {
			defaults[mime] = append(defaults[mime], ids...)
		}
		for mime, ids := range sections["Added Associations"] {
			added[mime] = append(added[mime], ids...)
		}
		for mime, ids := range sections["Removed Associations"] {
			removed[mime] = append(removed[mime], ids...)
		}
	}
	byMime = map[string][]string{}
	for mime, ids := range defaults {
		byMime[mime] = ids
	}
	for mime, ids := range added {
		byMime[mime] = append(byMime[mime], slices.DeleteFunc(ids, func(id string) bool {
			return slices.Contains(removed[mime], id)
		})...)
	}
	return byMime, removed, nil
}

// readMimeApps reads a mimeapps.list file: desktop IDs by MIME type, by section.
func readMimeApps(path string) (map[string]map[string][]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }() // read-only: a close error loses nothing
	sections := map[string]map[string][]string{}
	section := ""
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if name, ok := strings.CutPrefix(line, "["); ok {
			section = strings.TrimSuffix(name, "]")
			continue
		}
		mime, value, ok := strings.Cut(line, "=")
		if !ok || strings.HasPrefix(line, "#") {
			continue
		}
		if sections[section] == nil {
			sections[section] = map[string][]string{}
		}
		mime = strings.TrimSpace(mime)
		for id := range strings.SplitSeq(value, ";") {
			if id = strings.TrimSpace(id); id != "" {
				sections[section][mime] = append(sections[section][mime], strings.TrimSuffix(id, ".desktop"))
			}
		}
	}
	if err := s.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return sections, nil
}

// Init writes the configuration made from the mimeapps.list files to the configuration
// path, after a confirmation unless yes. With DryRun, it prints it instead. With output,
// it saves that preview to the file output, and asks only to replace one.
func Init(yes bool, output string, o Options) error {
	path, err := initPath(output)
	if err != nil {
		return err
	}
	byMime, _, err := scanMimeApps(mimeAppsFiles())
	if err != nil {
		return err
	}
	locale := menuLocale()
	g, err := generateConfig(byMime, func(id string) string {
		p := desktopFile(id)
		if p == "" {
			return ""
		}
		return cmp.Or(desktopTitle(p, locale), id)
	})
	if err != nil {
		return err
	}
	if o.DryRun && output == "" {
		_, err := o.Out.Write(g.data)
		return err
	}
	if !yes && (output == "" || fileExists(path)) {
		note := "No file there yet."
		if fileExists(path) {
			note = "The current file is kept next to it, as a dated .bak file."
		}
		ok, err := confirm("init", fmt.Sprintf("Write %d file types and %d applications to %s?", g.types, g.apps, path), note+" Preview with ouvrir init -n.")
		if errors.Is(err, huh.ErrUserAborted) || err == nil && !ok {
			return errCancelled
		}
		if err != nil {
			return fmt.Errorf("%w (or pass --yes)", err)
		}
	}
	write := writeConfig
	if output != "" && fileExists(filepath.Join(filepath.Dir(path), schemaFile)) {
		write = replaceFile // the schema there may be that of another configuration
	}
	backup, err := write(path, g.data, time.Now())
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(o.Out, "Wrote %d file types and %d applications to %s\n", g.types, g.apps, path); err != nil {
		return err
	}
	if backup != "" {
		_, err = fmt.Fprintf(o.Out, "The previous file is %s\n", backup)
	}
	return err
}

// initPath returns where init writes: output, the copy of the preview, or the
// configuration path.
func initPath(output string) (string, error) {
	if output == "" {
		return ConfigPath()
	}
	if info, err := os.Stat(output); err == nil && info.IsDir() {
		return "", fmt.Errorf("%s is a directory: give the file path, such as %s", output, filepath.Join(output, "config.yaml"))
	}
	return output, nil
}

// generated is a configuration made from the mimeapps.list files.
type generated struct {
	data        []byte
	types, apps int
}

// generateConfig returns a configuration with one desktop app per installed desktop ID,
// and one rule per list of apps, with the MIME types that use it. title returns the name of
// an application, its key, or "" when it is not installed. URL schemes and volume contents
// are left out: ouvrir opens files.
func generateConfig(byMime map[string][]string, title func(id string) string) (generated, error) {
	type rule struct {
		Match []string `yaml:"match"`
		With  []string `yaml:"with"`
	}
	type app struct {
		Desktop string `yaml:"desktop"`
		Alias   string `yaml:"alias,omitempty"`
	}
	out := struct {
		Apps  map[string]app `yaml:"apps"`
		Rules []*rule        `yaml:"rules"`
	}{Apps: map[string]app{}}
	byList := map[string]*rule{}
	titles := map[string]string{} // by desktop ID
	types := 0
	for _, mime := range slices.Sorted(maps.Keys(byMime)) {
		if strings.HasPrefix(mime, "x-scheme-handler/") || strings.HasPrefix(mime, "x-content/") {
			continue
		}
		var ids []string
		for _, id := range byMime[mime] {
			if _, seen := titles[id]; !seen {
				titles[id] = title(id)
			}
			if !slices.Contains(ids, id) && titles[id] != "" {
				ids = append(ids, id)
			}
		}
		if len(ids) == 0 {
			continue
		}
		types++
		key := strings.Join(ids, ";")
		if byList[key] == nil {
			byList[key] = &rule{With: ids}
			out.Rules = append(out.Rules, byList[key])
		}
		byList[key].Match = append(byList[key].Match, mime)
	}
	keys := appKeys(titles)
	aliases := appAliases(titles, keys)
	for _, r := range out.Rules {
		for i, id := range r.With {
			r.With[i] = cmp.Or(aliases[id], keys[id])
			out.Apps[keys[id]] = app{Desktop: id, Alias: aliases[id]}
		}
	}
	var buf bytes.Buffer
	buf.WriteString(modeline() + "# Generated by ouvrir init from the mimeapps.list files.\n\n" + defaultSettings)
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(out); err != nil {
		return generated{}, err
	}
	if err := enc.Close(); err != nil {
		return generated{}, err
	}
	data := buf.Bytes()
	if _, err := parseConfig(bytes.NewReader(data)); err != nil {
		return generated{}, fmt.Errorf("generated configuration: %w", err)
	}
	return generated{data: data, types: types, apps: len(out.Apps)}, nil
}

// appKeys returns the key of each desktop ID in the configuration: its title, followed by
// the ID when several applications share that title, case aside.
func appKeys(titles map[string]string) map[string]string {
	count := map[string]int{}
	for _, t := range titles {
		count[strings.ToLower(t)]++
	}
	keys, taken := map[string]string{}, map[string]bool{}
	for _, id := range slices.Sorted(maps.Keys(titles)) {
		key := titles[id]
		if count[strings.ToLower(key)] > 1 {
			key += " (" + id + ")"
		}
		for taken[strings.ToLower(key)] { // the IDs may differ by case only
			key += "-desktop"
		}
		keys[id], taken[strings.ToLower(key)] = key, true
	}
	return keys
}

// appAliases returns a short lowercase alias of each desktop ID whose key is not its
// one-word title, which names ignoring case make short already: its short ID, else the
// whole ID. One that could also mean another application is skipped; without any left, the
// application has no alias.
func appAliases(titles, keys map[string]string) map[string]string {
	choices := map[string][]string{}
	count := map[string]int{"xdg-open": 1} // the application parseConfig adds
	for id, t := range titles {
		if t == "" {
			continue // not installed
		}
		key := strings.ToLower(keys[id])
		count[key]++
		if t != id && oneWord(t) && key == strings.ToLower(t) {
			continue
		}
		names := []string{strings.ToLower(shortID(id)), strings.ToLower(id)}
		choices[id] = slices.DeleteFunc(names, func(n string) bool { return n == key })
		for _, n := range slices.Compact(slices.Sorted(slices.Values(choices[id]))) {
			count[n]++
		}
	}
	aliases := map[string]string{}
	for id, names := range choices {
		if i := slices.IndexFunc(names, func(n string) bool { return count[n] == 1 }); i >= 0 {
			aliases[id] = names[i]
		}
	}
	return aliases
}

// oneWord reports whether title is one word. One in a script without spaces between words, as
// Japanese, never counts: nothing tells how many words it has.
func oneWord(title string) bool {
	spaceless := func(r rune) bool {
		return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar)
	}
	return len(strings.Fields(title)) == 1 && !strings.ContainsFunc(title, spaceless)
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
	var b bytes.Buffer
	for line := range strings.Lines(string(data)) {
		m := flowList.FindStringSubmatch(line)
		if m == nil || utf8.RuneCountInString(strings.TrimSuffix(line, "\n")) <= maxLine {
			b.WriteString(line)
			continue
		}
		var list yaml.Node
		if err := yaml.Unmarshal([]byte(m[3]), &list); err != nil {
			return nil, err
		}
		indent := strings.Repeat(" ", len(m[1])+2)
		b.WriteString(m[1] + m[2] + "\n" + indent + "[\n")
		for _, item := range list.Content[0].Content {
			// Encoded in a list of its own: an item may need quotes only there.
			one, err := yaml.Marshal(&yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle, Content: []*yaml.Node{item}})
			if err != nil {
				return nil, err
			}
			text := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(string(one)), "["), "]")
			b.WriteString(indent + "  " + text + ",\n")
		}
		b.WriteString(indent + "]\n")
	}
	return b.Bytes(), nil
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
	p := filepath.Join(filepath.Dir(path), schemaFile)
	if old, err := os.ReadFile(p); err == nil && !bytes.Contains(old, []byte(`"title": "ouvrir configuration"`)) {
		return nil
	}
	c, err := parseConfig(bytes.NewReader(data))
	if err != nil {
		return err
	}
	s, err := completeSchema(c)
	if err != nil {
		return err
	}
	return os.WriteFile(p, s, 0o600)
}

// replaceFile is writeConfig without the schema.
func replaceFile(path string, data []byte, now time.Time) (string, error) {
	if p, err := filepath.EvalSymlinks(path); err == nil {
		path = p
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, ".config-*.yaml")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // gone once renamed
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if info, err := os.Stat(path); err == nil {
		if err := os.Chmod(tmp.Name(), info.Mode().Perm()); err != nil {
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
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", err
	}
	return backup, nil
}
