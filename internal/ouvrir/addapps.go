package ouvrir

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// MarshalYAML writes a as people do: a plain string for a terminal command, else the keys
// in use, the title then the kind first.
func (a App) MarshalYAML() (any, error) {
	if a.kind == "cmd" && len(a.Args) == 0 && len(a.Env) == 0 && !a.Each && a.Alias == "" && a.Title == "" {
		return a.value, nil
	}
	n := &yaml.Node{}
	err := n.Encode(struct {
		Kind map[string]string `yaml:",inline"`
		Args []string          `yaml:"args,omitempty"`
		Env  map[string]string `yaml:"env,omitempty"`
		Each bool              `yaml:"each,omitempty"`

		Alias string `yaml:"alias,omitempty"`
	}{map[string]string{a.kind: a.value}, a.Args, a.Env, a.Each, a.Alias})
	if err != nil {
		return nil, err
	}
	last := len(n.Content) - 2 // the inline map comes last: people write the kind first
	n.Content = slices.Concat(n.Content[last:], n.Content[:last])
	if a.Title != "" {
		title := &yaml.Node{}
		if err := title.Encode(map[string]string{"title": a.Title}); err != nil {
			return nil, err
		}
		n.Content = slices.Concat(title.Content, n.Content)
	}
	return n, nil
}

// configEdit is a change to a configuration: apps to add or to remove, rules as they become,
// by index, one without with going, and new rules, by the index of the rule they go before:
// the last index, of the rule of ouvrir, for the end. Their with lists name the
// applications by name.
type configEdit struct {
	apps     map[string]App
	removed  []string // names of apps
	rules    map[int]Rule
	added    map[int][]Rule
	defaults []string // the applications made the default, to say so
	untyped  []string // the files without a type to match, that get no rule, to say so
	base     []Rule   // the rules the indexes count in, unless nil: the file must still have them
}

// editFile makes the change e to the configuration file at path, created if needed, and
// returns the backup of the old file, or "" when there was none.
func editFile(path string, e configEdit) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		data = fmt.Appendf(nil, "%s\nversion: %d\n\n", modeline(), currentVersion())
	} else if err != nil {
		return "", err
	}
	if data, err = editConfig(data, e); err != nil {
		return "", err
	}
	return writeConfig(path, data, time.Now())
}

// editConfig returns the configuration data with the change e: new apps at the end of its
// apps. It edits the text: encoding the document again would lose its blank lines and
// alignment. It fails, with what to write by hand, unless the result is the expected one.
func editConfig(data []byte, e configEdit) ([]byte, error) {
	old, err := parseConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	e.added = sortedMatches(e.added)
	if len(e.rules)+len(e.added) > 0 && e.base != nil && !reflect.DeepEqual(old.Rules, e.base) {
		// By index, the change would land on other rules.
		return nil, errors.New("the rules of the configuration changed since ouvrir read them: nothing written, run it again")
	}
	out, err := editText(data, old, e)
	if err == nil {
		var c *Config
		c, err = parseConfig(bytes.NewReader(out))
		if err == nil && !applies(c, old, e) {
			err = errors.New("unexpected layout")
		}
	}
	if err != nil {
		return nil, fmt.Errorf("cannot edit the configuration: %w.%s", err, byHand(old, e))
	}
	return out, nil
}

// sortedMatches returns added with the match list of each rule sorted. The with lists keep
// their order: the default comes first.
func sortedMatches(added map[int][]Rule) map[int][]Rule {
	sorted := make(map[int][]Rule, len(added))
	for i, rules := range added {
		for _, r := range rules {
			sorted[i] = append(sorted[i], Rule{Match: slices.Sorted(slices.Values(r.Match)), With: r.With})
		}
	}
	return sorted
}

// editText makes the change e to the text data of the configuration old: the with lists of
// its rules, its new rules, then its new apps.
func editText(data []byte, old *Config, e configEdit) ([]byte, error) {
	var err error
	indexes := slices.Sorted(maps.Keys(e.rules))
	indexes = slices.Compact(slices.Sorted(slices.Values(append(indexes, slices.Collect(maps.Keys(e.added))...))))
	for _, i := range slices.Backward(indexes) { // the last first: the rules before keep their index
		if r, ok := e.rules[i]; ok {
			if len(r.With) == 0 {
				data, err = removeRule(data, i)
			} else {
				data, err = setWith(data, i, old, r.With)
			}
			if err != nil {
				return nil, err
			}
		}
		if len(e.added[i]) > 0 {
			if data, err = addRules(data, i, e.added[i]); err != nil {
				return nil, err
			}
		}
	}
	for _, n := range e.removed {
		if data, err = removeApp(data, n); err != nil {
			return nil, err
		}
	}
	if len(e.apps) > 0 {
		return insertApps(data, e.apps)
	}
	return data, nil
}

// applies reports whether c is old with the change e, and nothing else.
func applies(c, old *Config, e configEdit) bool {
	apps := maps.Clone(old.Apps)
	for _, n := range e.removed {
		delete(apps, n)
	}
	for n := range e.apps {
		apps[n] = c.Apps[n]
	}
	rules := slices.Clone(old.Rules)
	for i, r := range e.rules {
		rules[i] = r
	}
	for _, i := range slices.Backward(slices.Sorted(maps.Keys(e.added))) {
		rules = slices.Insert(rules, i, e.added[i]...)
	}
	rules = slices.DeleteFunc(rules, func(r Rule) bool { return len(r.With) == 0 })
	if slices.ContainsFunc(e.removed, func(n string) bool { return strings.EqualFold(n, "xdg-open") }) {
		// parseConfig adds its own back, and names it in the last rule.
		apps["xdg-open"], rules[len(rules)-1] = c.Apps["xdg-open"], c.Rules[len(c.Rules)-1]
	}
	return reflect.DeepEqual(c.Apps, apps) && reflect.DeepEqual(c.Rules, rules)
}

// byHand returns what to write in the configuration old to make the change e.
func byHand(old *Config, e configEdit) string {
	s := ""
	if len(e.apps) > 0 {
		entries, err := marshalApps(e.apps, 2)
		if err != nil {
			return ""
		}
		s += " Add these under apps:\n" + entries
	}
	if len(e.removed) > 0 {
		s += "\nRemove these from apps: " + shownList(e.removed)
	}
	for _, i := range slices.Sorted(maps.Keys(e.rules)) {
		if len(e.rules[i].With) == 0 {
			s += fmt.Sprintf("\nRemove rule %d", i+1)
			continue
		}
		s += fmt.Sprintf("\nSet the with of rule %d to %s", i+1, shownList(e.rules[i].With))
	}
	for _, i := range slices.Sorted(maps.Keys(e.added)) {
		where := ""
		if i < len(old.Rules)-1 {
			where = fmt.Sprintf(", before rule %d", i+1)
		}
		for _, r := range e.added[i] {
			s += fmt.Sprintf("\nAdd a rule%s that matches %s, with %s", where, shownList(r.Match), shownList(r.With))
		}
	}
	return s
}

// ruleNodes returns the key and value of rules in the document doc: nil when it has none.
func ruleNodes(doc *yaml.Node) (key, value *yaml.Node) {
	key, value, _ = rootKey(doc, "rules")
	return key, value
}

// rootKey returns the key name of the document doc and its value, and the line of the key
// that follows it, or 0: nil when doc has no such key.
func rootKey(doc *yaml.Node, name string) (key, value *yaml.Node, next int) {
	if len(doc.Content) == 0 {
		return nil, nil, 0
	}
	root := doc.Content[0]
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == name {
			if i+2 < len(root.Content) {
				next = root.Content[i+2].Line
			}
			return root.Content[i], root.Content[i+1], next
		}
	}
	return nil, nil, 0
}

// removeRule returns data without rule i.
func removeRule(data []byte, i int) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	_, rules, after := rootKey(&doc, "rules")
	if rules == nil || rules.Kind != yaml.SequenceNode || rules.Style&yaml.FlowStyle != 0 || i >= len(rules.Content) {
		return nil, errors.New("rules is not a block, one rule per item")
	}
	if i+1 < len(rules.Content) {
		after = rules.Content[i+1].Line
	}
	item := rules.Content[i]
	return removeLines(data, item.Line, after, rules.Column-1) // the column of its dash
}

// removeApp returns data without the application name of apps.
func removeApp(data []byte, name string) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	_, apps, after := rootKey(&doc, "apps")
	if apps == nil || apps.Kind != yaml.MappingNode || apps.Style&yaml.FlowStyle != 0 {
		return nil, errors.New("apps is not a block, one application per line")
	}
	for i := 0; i+1 < len(apps.Content); i += 2 {
		if key := apps.Content[i]; key.Value == name {
			if i+2 < len(apps.Content) {
				after = apps.Content[i+2].Line
			}
			return removeLines(data, key.Line, after, key.Column-1)
		}
	}
	return nil, fmt.Errorf("apps.%s not found", shown(name))
}

// removeLines returns data without its lines from the line first, counted from 1, to the
// line after, or the end when 0. The blank lines and the comments indented by indent at
// most before after stay: they go with what follows.
func removeLines(data []byte, first, after, indent int) ([]byte, error) {
	lines := slices.Collect(strings.Lines(string(data)))
	if n := len(lines); n > 0 && !strings.HasSuffix(lines[n-1], "\n") {
		lines[n-1] += "\n"
	}
	end := len(lines)
	if after > 0 {
		end = after - 1
	}
	for end > first && endsBlock(lines[end-1], indent+1) {
		end--
	}
	if !strings.HasPrefix(strings.TrimLeft(lines[first-1], " "), "-") && !strings.Contains(lines[first-1], ":") {
		return nil, errors.New("unexpected layout")
	}
	return []byte(strings.Join(slices.Delete(lines, first-1, end), "")), nil
}

// setWith returns data with the with list of rule i replaced by names, written in the style
// of the list, and with the spelling of each name already in it: an alias stays an alias. The
// comments of a list with one item per line stay; it fails on the others that hold some.
func setWith(data []byte, i int, old *Config, names []string) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	_, rules := ruleNodes(&doc)
	if rules == nil || rules.Kind != yaml.SequenceNode || i >= len(rules.Content) {
		return nil, fmt.Errorf("rule %d not found", i+1)
	}
	var key, with *yaml.Node
	for j := 0; j+1 < len(rules.Content[i].Content); j += 2 {
		if rules.Content[i].Content[j].Value == "with" {
			key, with = rules.Content[i].Content[j], rules.Content[i].Content[j+1]
		}
	}
	if with == nil || with.Kind != yaml.SequenceNode || len(with.Content) == 0 {
		return nil, fmt.Errorf("rule %d: with is not a list", i+1)
	}
	lines := slices.Collect(strings.Lines(string(data)))
	if n := len(lines); n > 0 && !strings.HasSuffix(lines[n-1], "\n") {
		lines[n-1] += "\n"
	}
	if with.Style&yaml.FlowStyle == 0 {
		return setItems(lines, with, old, names)
	}
	commented := func(n *yaml.Node) bool { return n.HeadComment+n.LineComment+n.FootComment != "" }
	if slices.ContainsFunc(with.Content, commented) || with.Line > key.Line && key.LineComment != "" {
		return nil, fmt.Errorf("rule %d: the comments in its with list would be lost", i+1)
	}
	written, unused := make([]string, len(names)), slices.Clone(with.Content)
	for k, n := range names {
		written[k] = n
		if j := slices.IndexFunc(unused, func(item *yaml.Node) bool { key, ok := old.appNamed(item.Value); return ok && key == n }); j >= 0 {
			written[k] = unused[j].Value
			unused = slices.Delete(unused, j, j+1)
		}
	}
	start, open, sep := with.Line-1, byteOffset(lines[with.Line-1], with.Column), ""
	if with.Line > key.Line { // a folded list: it comes back after its key, foldLists folds it again if long
		start, sep = key.Line-1, " "
		at := byteOffset(lines[start], key.Column)
		open = at + strings.Index(lines[start][at:], ":") + 1
	}
	text := strings.Join(lines[start:], "")
	end := flowEnd(text, open+strings.Index(text[open:], "["))
	if end < 0 {
		return nil, fmt.Errorf("rule %d: with has no end", i+1)
	}
	list, err := yamlFlow(written)
	if err != nil {
		return nil, err
	}
	line, rest, _ := strings.Cut(text[end:], "\n")
	edited, err := foldLists([]byte(text[:open] + sep + list + line + "\n"))
	if err != nil {
		return nil, err
	}
	return []byte(strings.Join(lines[:start], "") + string(edited) + rest), nil
}

// setItems is setWith for a list with one item per line. The names already in it keep their
// line, and the comments above it. The comments above a name that goes stay with what
// follows, as in removeLines.
func setItems(lines []string, with *yaml.Node, old *Config, names []string) ([]byte, error) {
	first := with.Content[0]
	kept, above, next := map[string][]string{}, "", first.Line-1 // several lines: a name and its alias may both be there
	for _, item := range with.Content {
		above += strings.Join(lines[next:item.Line-1], "")
		next = item.Line
		if n, ok := old.appNamed(item.Value); ok && slices.Contains(names, n) {
			kept[n], above = append(kept[n], above+lines[item.Line-1]), ""
		}
	}
	// The same dash and indentation for the new ones.
	prefix := lines[first.Line-1][:byteOffset(lines[first.Line-1], first.Column)]
	var block []string
	for _, n := range names {
		if own := kept[n]; len(own) > 0 {
			block, kept[n] = append(block, own[0]), own[1:]
			continue
		}
		item, err := yaml.Marshal(&yaml.Node{Kind: yaml.ScalarNode, Value: n})
		if err != nil {
			return nil, err
		}
		block = append(block, prefix+string(item))
	}
	return []byte(strings.Join(slices.Replace(lines, first.Line-1, next, append(block, above)...), "")), nil
}

// addRules returns data with rules added before its rule of index before, at the end of its
// rules when it has none of this index, or in a new rules block at the end of data.
func addRules(data []byte, before int, rules []Rule) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	lines := slices.Collect(strings.Lines(string(data)))
	if n := len(lines); n > 0 && !strings.HasSuffix(lines[n-1], "\n") {
		lines[n-1] += "\n"
	}
	at, dash, header := len(lines), 2, "rules:\n"
	key, value := ruleNodes(&doc)
	if key != nil {
		at, header = key.Line, ""
		switch {
		case value.Kind == yaml.ScalarNode && value.Value == "": // rules: alone
		case value.Kind == yaml.SequenceNode && len(value.Content) == 0: // rules: []
			lines[at-1] = strings.Replace(lines[at-1], " []", "", 1)
		case value.Kind == yaml.SequenceNode && value.Style&yaml.FlowStyle == 0:
			dash = value.Column - 1 // a list starts at its first dash
			at = len(lines)
			root := doc.Content[0]
			for i := 0; i+2 < len(root.Content); i += 2 {
				if root.Content[i] == key {
					at = root.Content[i+2].Line - 1
				}
			}
			if before < len(value.Content) {
				at = value.Content[before].Line - 1
			}
			for at > key.Line && endsBlock(lines[at-1], dash+1) { // a comment at the dash goes with what follows
				at--
			}
		default:
			return nil, errors.New("rules is not a block, one rule per item")
		}
	}
	block := header
	indent := strings.Repeat(" ", dash)
	for _, r := range rules {
		match, err := yamlBlock(r.Match, indent+"    ")
		if err != nil {
			return nil, err
		}
		with, err := yamlBlock(r.With, indent+"    ") // the default first: never sorted
		if err != nil {
			return nil, err
		}
		block += indent + "- match:\n" + match + indent + "  with:\n" + with
	}
	return []byte(strings.Join(slices.Insert(lines, at, block), "")), nil
}

// yamlBlock returns items as a YAML list, one "- item" line each after indent.
func yamlBlock(items []string, indent string) (string, error) {
	var b strings.Builder
	for _, it := range items {
		item, err := yaml.Marshal(&yaml.Node{Kind: yaml.ScalarNode, Value: it})
		if err != nil {
			return "", err
		}
		b.WriteString(indent + "- " + string(item))
	}
	return b.String(), nil
}

// byteOffset returns the offset in line of the column, counted in characters from 1, as the
// YAML parser counts them.
func byteOffset(line string, column int) int {
	r := []rune(line)
	return len(string(r[:min(column-1, len(r))]))
}

// flowEnd returns the offset just after the ] that closes the [ at open in text, or -1.
// Quoted strings and comments may hold brackets.
func flowEnd(text string, open int) int {
	depth, starts := 0, false // starts: an item starts here, the only place where a quote opens a string
	for i := open; i < len(text); i++ {
		switch c := text[i]; {
		case c == '[' || c == '{':
			depth++
			starts = true
		case c == ',':
			starts = true
		case c == ']' || c == '}':
			if depth--; depth == 0 {
				return i + 1
			}
		case (c == '\'' || c == '"') && starts:
			starts = false
			for i++; i < len(text) && text[i] != c; i++ {
				if c == '"' && text[i] == '\\' {
					i++
				}
			}
		case c == '#' && i > 0 && (text[i-1] == ' ' || text[i-1] == '\t'):
			for i < len(text) && text[i] != '\n' {
				i++
			}
		case !strings.ContainsRune(" \t\r\n", rune(c)):
			starts = false
		}
	}
	return -1
}

// marshalApps returns the lines of apps, in blocks indented by indent spaces.
func marshalApps(apps map[string]App, indent int) (string, error) {
	var b strings.Builder
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(indent)
	if err := enc.Encode(apps); err != nil {
		return "", err
	}
	return b.String(), enc.Close()
}

// insertApps inserts apps at the end of the apps block of data, or in a new one at the end
// of data.
func insertApps(data []byte, apps map[string]App) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	lines := slices.Collect(strings.Lines(string(data)))
	if n := len(lines); n > 0 && !strings.HasSuffix(lines[n-1], "\n") {
		lines[n-1] += "\n"
	}
	at, indent, header := len(lines), 2, "apps:\n"
	if len(doc.Content) > 0 {
		root := doc.Content[0]
		for i := 0; i+1 < len(root.Content); i += 2 {
			key, value := root.Content[i], root.Content[i+1]
			if key.Value != "apps" {
				continue
			}
			at, header = key.Line, ""
			switch {
			case value.Kind == yaml.ScalarNode && value.Value == "": // apps: alone
			case value.Kind == yaml.MappingNode && len(value.Content) == 0: // apps: {}, as init writes it without any
				lines[at-1] = strings.Replace(lines[at-1], " {}", "", 1)
			case value.Kind == yaml.MappingNode && value.Style&yaml.FlowStyle == 0:
				indent = value.Content[0].Column - 1
				at = len(lines)
				if i+2 < len(root.Content) {
					at = root.Content[i+2].Line - 1
				}
				// The blank lines, and the comments less indented, go with what follows. A deeper
				// one may be the text of a multi-line command.
				for at > key.Line && endsBlock(lines[at-1], indent) {
					at--
				}
			default:
				return nil, errors.New("apps is not a block, one application per line")
			}
		}
	}
	entries, err := marshalApps(apps, indent)
	if err != nil {
		return nil, err
	}
	block := header
	for l := range strings.Lines(entries) {
		block += strings.Repeat(" ", indent) + l
	}
	return []byte(strings.Join(slices.Insert(lines, at, block), "")), nil
}

// endsBlock reports whether line, blank or a comment, is outside a block indented by indent.
func endsBlock(line string, indent int) bool {
	text := strings.TrimLeft(line, " ")
	return strings.TrimSpace(text) == "" || text[0] == '#' && len(line)-len(text) < indent
}

// yamlFlow returns items as a YAML list on one line: [a, b].
func yamlFlow(items []string) (string, error) {
	n := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
	for _, it := range items {
		n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: it})
	}
	b, err := yaml.Marshal(n)
	return strings.TrimSuffix(string(b), "\n"), err
}
