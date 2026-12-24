package ouvrir

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/samber/lo"
	"github.com/samber/mo"
	"go.yaml.in/yaml/v3"
)

// MarshalYAML writes a as people do: a plain string for a terminal command, else the keys
// in use, the title then the kind first.
func (a App) MarshalYAML() (any, error) {
	if a.kind == "cmd" && len(a.Args) == 0 && len(a.Env) == 0 && !a.Each && a.Alias == "" && a.Title == "" {
		return a.value, nil
	}
	node := &yaml.Node{}
	err := node.Encode(struct {
		Kind map[string]string `yaml:",inline"`
		Args []string          `yaml:"args,omitempty"`
		Env  map[string]string `yaml:"env,omitempty"`
		Each bool              `yaml:"each,omitempty"`

		Alias string `yaml:"alias,omitempty"`
	}{map[string]string{a.kind: a.value}, a.Args, a.Env, a.Each, a.Alias})
	if err != nil {
		return nil, err
	}
	last := len(node.Content) - 2 // the inline map comes last: people write the kind first
	node.Content = slices.Concat(node.Content[last:], node.Content[:last])
	if a.Title != "" {
		title := &yaml.Node{}
		if err := title.Encode(map[string]string{"title": a.Title}); err != nil {
			return nil, err
		}
		node.Content = slices.Concat(title.Content, node.Content)
	}
	return node, nil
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

// editFile makes the change edit to the configuration file at path, created if needed, and
// returns the backup of the old file, or "" when there was none.
func editFile(path string, edit configEdit) (string, error) {
	data, err := configText(path).
		Map(func(data []byte) ([]byte, error) { return editConfig(data, edit) }).
		Get()
	if err != nil {
		return "", err
	}
	return writeConfig(path, data, time.Now())
}

// configText returns the text of the configuration file at path, or of a new one.
func configText(path string) mo.Result[[]byte] {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return mo.Ok(fmt.Appendf(nil, "%s\nversion: %d\n\n", modeline(), currentVersion()))
	}
	return mo.TupleToResult(data, err)
}

// editConfig returns the configuration data with the change edit: new apps at the end of
// its apps. It edits the text: encoding the document again would lose its blank lines and
// alignment. It fails, with what to write by hand, unless the result is the expected one.
func editConfig(data []byte, edit configEdit) ([]byte, error) {
	old, err := parseConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	edit.added = sortedMatches(edit.added)
	if len(edit.rules)+len(edit.added) > 0 && edit.base != nil && !reflect.DeepEqual(old.Rules, edit.base) {
		// By index, the change would land on other rules.
		return nil, errors.New("the rules of the configuration changed since ouvrir read them: nothing written, run it again")
	}
	return editText(data, old, edit).
		Map(tap(func(edited []byte) error { return checkEdited(edited, old, edit) })).
		MapErr(func(err error) ([]byte, error) {
			return nil, fmt.Errorf("cannot edit the configuration: %w.%s", err, byHand(old, edit))
		}).
		Get()
}

// checkEdited fails unless the text edited is the configuration old with the change edit.
func checkEdited(edited []byte, old *Config, edit configEdit) error {
	config, err := parseConfig(bytes.NewReader(edited))
	if err != nil {
		return err
	}
	if !applies(config, old, edit) {
		return errors.New("unexpected layout")
	}
	return nil
}

// sortedMatches returns added with the match list of each rule sorted. The with lists keep
// their order: the default comes first.
func sortedMatches(added map[int][]Rule) map[int][]Rule {
	return lo.MapValues(added, func(rules []Rule, _ int) []Rule {
		return lo.Map(rules, func(rule Rule, _ int) Rule {
			return Rule{Match: slices.Sorted(slices.Values(rule.Match)), With: rule.With}
		})
	})
}

// textStep is one change to the text of the configuration.
type textStep func(data []byte) ([]byte, error)

// editText makes the change edit to the text data of the configuration old.
func editText(data []byte, old *Config, edit configEdit) mo.Result[[]byte] {
	return lo.Reduce(edit.steps(old), func(text mo.Result[[]byte], step textStep, _ int) mo.Result[[]byte] {
		return text.Map(step)
	}, mo.Ok(data))
}

// steps returns the changes of e to the text of the configuration old, in the order they
// apply: the with lists of its rules, its new rules, then its apps.
func (e configEdit) steps(old *Config) []textStep {
	indexes := lo.Union(slices.Collect(maps.Keys(e.rules)), slices.Collect(maps.Keys(e.added)))
	slices.SortFunc(indexes, func(a, b int) int { return b - a }) // the last first: the rules before keep their index
	steps := lo.FlatMap(indexes, func(index, _ int) []textStep { return e.ruleSteps(index, old) })
	for _, name := range e.removed {
		steps = append(steps, func(data []byte) ([]byte, error) { return removeApp(data, name) })
	}
	if len(e.apps) > 0 {
		steps = append(steps, func(data []byte) ([]byte, error) { return insertApps(data, e.apps) })
	}
	return steps
}

// ruleSteps returns the changes of e to the rule at index, then those before it.
func (e configEdit) ruleSteps(index int, old *Config) []textStep {
	var steps []textStep
	switch rule, changed := e.rules[index]; {
	case changed && len(rule.With) == 0:
		steps = append(steps, func(data []byte) ([]byte, error) { return removeRule(data, index) })
	case changed:
		steps = append(steps, func(data []byte) ([]byte, error) { return setWith(data, index, old, rule.With) })
	}
	if len(e.added[index]) > 0 {
		steps = append(steps, func(data []byte) ([]byte, error) { return addRules(data, index, e.added[index]) })
	}
	return steps
}

// applies reports whether config is old with the change edit, and nothing else.
func applies(config, old *Config, edit configEdit) bool {
	apps := lo.Assign(
		lo.OmitByKeys(old.Apps, edit.removed),
		lo.MapValues(edit.apps, func(_ App, name string) App { return config.Apps[name] }),
	)
	rules := lo.Map(old.Rules, func(rule Rule, index int) Rule { return lo.ValueOr(edit.rules, index, rule) })
	for _, index := range slices.Backward(slices.Sorted(maps.Keys(edit.added))) {
		rules = slices.Insert(rules, index, edit.added[index]...)
	}
	rules = lo.Filter(rules, func(rule Rule, _ int) bool { return len(rule.With) > 0 })
	if slices.ContainsFunc(edit.removed, isXDGOpen) {
		// parseConfig adds its own back, and names it in the last rule.
		apps["xdg-open"], rules[len(rules)-1] = config.Apps["xdg-open"], config.Rules[len(config.Rules)-1]
	}
	return reflect.DeepEqual(config.Apps, apps) && reflect.DeepEqual(config.Rules, rules)
}

// byHand returns what to write in the configuration old to make the change edit.
func byHand(old *Config, edit configEdit) string {
	text := ""
	if len(edit.apps) > 0 {
		entries, err := marshalApps(edit.apps, 2)
		if err != nil {
			return ""
		}
		text += " Add these under apps:\n" + entries
	}
	if len(edit.removed) > 0 {
		text += "\nRemove these from apps: " + shownList(edit.removed)
	}
	for _, index := range slices.Sorted(maps.Keys(edit.rules)) {
		text += ruleByHand(index, edit.rules[index])
	}
	for _, index := range slices.Sorted(maps.Keys(edit.added)) {
		text += newRulesByHand(old, index, edit.added[index])
	}
	return text
}

// ruleByHand says how to change the rule at index into rule.
func ruleByHand(index int, rule Rule) string {
	if len(rule.With) == 0 {
		return fmt.Sprintf("\nRemove rule %d", index+1)
	}
	return fmt.Sprintf("\nSet the with of rule %d to %s", index+1, shownList(rule.With))
}

// newRulesByHand says how to add rules before the one of old at index.
func newRulesByHand(old *Config, index int, rules []Rule) string {
	where := ""
	if index < len(old.Rules)-1 {
		where = fmt.Sprintf(", before rule %d", index+1)
	}
	return strings.Join(lo.Map(rules, func(rule Rule, _ int) string {
		return fmt.Sprintf("\nAdd a rule%s that matches %s, with %s", where, shownList(rule.Match), shownList(rule.With))
	}), "")
}

// removeRule returns data without the rule at index.
func removeRule(data []byte, index int) ([]byte, error) {
	doc, err := yamlDocument(data)
	if err != nil {
		return nil, err
	}
	entry, found := rootEntry(doc, "rules").Get()
	if !found || !isBlock(entry.value, yaml.SequenceNode) || index >= len(entry.value.Content) {
		return nil, errors.New("rules is not a block, one rule per item")
	}
	rules, next := entry.value.Content, entry.nextLine()
	if index+1 < len(rules) {
		next = rules[index+1].Line
	}
	return removeLines(data, rules[index].Line, next, entry.value.Column-1) // the column of its dash
}

// removeApp returns data without the application name of apps.
func removeApp(data []byte, name string) ([]byte, error) {
	doc, err := yamlDocument(data)
	if err != nil {
		return nil, err
	}
	apps, found := rootEntry(doc, "apps").Get()
	if !found || !isBlock(apps.value, yaml.MappingNode) {
		return nil, errors.New("apps is not a block, one application per line")
	}
	app, found := entryNamed(apps.value, name).Get()
	if !found {
		return nil, fmt.Errorf("apps.%s not found", shown(name))
	}
	return removeLines(data, app.key.Line, cmp.Or(app.nextLine(), apps.nextLine()), app.key.Column-1)
}

// removeLines returns data without its lines from the line first, counted from 1, to the
// line after, or the end when 0. The blank lines and the comments indented by indent at
// most before after stay: they go with what follows.
func removeLines(data []byte, first, after, indent int) ([]byte, error) {
	lines := textLines(data)
	end := blockEnd(lines, first, linesBefore(after, lines), indent+1)
	if !strings.HasPrefix(strings.TrimLeft(lines[first-1], " "), "-") && !strings.Contains(lines[first-1], ":") {
		return nil, errors.New("unexpected layout")
	}
	return []byte(strings.Join(slices.Delete(lines, first-1, end), "")), nil
}

// setWith returns data with the with list of the rule at index replaced by names, written in
// the style of the list, and with the spelling of each name already in it: an alias stays an
// alias. The comments of a list with one item per line stay; it fails on the others that hold
// some.
func setWith(data []byte, index int, old *Config, names []string) ([]byte, error) {
	doc, err := yamlDocument(data)
	if err != nil {
		return nil, err
	}
	rules, found := rootEntry(doc, "rules").Get()
	if !found || rules.value.Kind != yaml.SequenceNode || index >= len(rules.value.Content) {
		return nil, fmt.Errorf("rule %d not found", index+1)
	}
	with, found := entryNamed(rules.value.Content[index], "with").Get()
	if !found || with.value.Kind != yaml.SequenceNode || len(with.value.Content) == 0 {
		return nil, fmt.Errorf("rule %d: with is not a list", index+1)
	}
	if !isFlow(with.value) {
		return setItems(textLines(data), with.value, old, names)
	}
	if holdsComments(with) {
		return nil, fmt.Errorf("rule %d: the comments in its with list would be lost", index+1)
	}
	return setFlow(textLines(data), index, with, spelledAs(with.value, old, names))
}

// holdsComments reports whether the list with, on one line, holds comments that writing it
// again would lose.
func holdsComments(with yamlEntry) bool {
	commented := func(item *yaml.Node) bool { return item.HeadComment+item.LineComment+item.FootComment != "" }
	return slices.ContainsFunc(with.value.Content, commented) || with.value.Line > with.key.Line && with.key.LineComment != ""
}

// spelledAs returns names, each one as the list with of the configuration old spells it.
func spelledAs(with *yaml.Node, old *Config, names []string) []string {
	unused := slices.Clone(with.Content)
	return lo.Map(names, func(name string, _ int) string {
		at := slices.IndexFunc(unused, func(item *yaml.Node) bool { return old.appNamed(item.Value) == mo.Some(name) })
		if at < 0 {
			return name
		}
		spelling := unused[at].Value
		unused = slices.Delete(unused, at, at+1)
		return spelling
	})
}

// setFlow is setWith for a list between brackets, with, of the rule at index.
func setFlow(lines []string, index int, with yamlEntry, names []string) ([]byte, error) {
	start, sep := with.value.Line-1, ""
	open := byteOffset(lines[start], with.value.Column)
	if with.value.Line > with.key.Line { // a folded list: it comes back after its key, foldLists folds it again if long
		start, sep = with.key.Line-1, " "
		key := byteOffset(lines[start], with.key.Column)
		open = key + strings.Index(lines[start][key:], ":") + 1
	}
	text := strings.Join(lines[start:], "")
	end := flowEnd(text, open+strings.Index(text[open:], "["))
	if end < 0 {
		return nil, fmt.Errorf("rule %d: with has no end", index+1)
	}
	list, err := yamlFlow(names)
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
		if name, ok := old.appNamed(item.Value).Get(); ok && slices.Contains(names, name) {
			kept[name], above = append(kept[name], above+lines[item.Line-1]), ""
		}
	}
	// The same dash and indentation for the new ones.
	prefix := lines[first.Line-1][:byteOffset(lines[first.Line-1], first.Column)]
	block, err := lo.MapErr(names, func(name string, _ int) (string, error) {
		if own := kept[name]; len(own) > 0 {
			kept[name] = own[1:]
			return own[0], nil
		}
		item, err := yamlScalar(name)
		return prefix + item, err
	})
	if err != nil {
		return nil, err
	}
	return []byte(strings.Join(slices.Replace(lines, first.Line-1, next, append(block, above)...), "")), nil
}

// addRules returns data with rules added before its rule of index before, at the end of its
// rules when it has none of this index, or in a new rules block at the end of data.
func addRules(data []byte, before int, rules []Rule) ([]byte, error) {
	doc, err := yamlDocument(data)
	if err != nil {
		return nil, err
	}
	lines := textLines(data)
	at, err := rulesPlace(doc, lines, before)
	if err != nil {
		return nil, err
	}
	items, err := lo.MapErr(rules, func(rule Rule, _ int) (string, error) { return ruleText(rule, at.indent) })
	if err != nil {
		return nil, err
	}
	return at.insert(lines, strings.Join(items, "")), nil
}

// rulesPlace returns where to add rules in lines, the text of doc: see addRules.
func rulesPlace(doc *yaml.Node, lines []string, before int) (place, error) {
	rules, found := rootEntry(doc, "rules").Get()
	if !found {
		return place{line: len(lines), indent: 2, header: "rules:\n"}, nil
	}
	key, value := rules.key, rules.value
	switch {
	case isBlank(value): // rules: alone
		return place{line: key.Line, indent: 2}, nil
	case value.Kind == yaml.SequenceNode && len(value.Content) == 0:
		return place{line: key.Line, indent: 2, empty: " []"}, nil
	case !isBlock(value, yaml.SequenceNode):
		return place{}, errors.New("rules is not a block, one rule per item")
	}
	next := rules.nextLine()
	if before < len(value.Content) {
		next = value.Content[before].Line
	}
	dash := value.Column - 1                                           // a list starts at its first dash
	end := blockEnd(lines, key.Line, linesBefore(next, lines), dash+1) // a comment at the dash goes with what follows
	return place{line: end, indent: dash}, nil
}

// ruleText returns rule as an item of the rules, with its dash after indent spaces.
func ruleText(rule Rule, indent int) (string, error) {
	margin := strings.Repeat(" ", indent)
	match, err := yamlBlock(rule.Match, margin+"    ")
	if err != nil {
		return "", err
	}
	with, err := yamlBlock(rule.With, margin+"    ") // the default first: never sorted
	return margin + "- match:\n" + match + margin + "  with:\n" + with, err
}

// marshalApps returns the lines of apps, in blocks indented by indent spaces.
func marshalApps(apps map[string]App, indent int) (string, error) {
	var text strings.Builder
	encoder := yaml.NewEncoder(&text)
	encoder.SetIndent(indent)
	if err := encoder.Encode(apps); err != nil {
		return "", err
	}
	return text.String(), encoder.Close()
}

// insertApps inserts apps at the end of the apps block of data, or in a new one at the end
// of data.
func insertApps(data []byte, apps map[string]App) ([]byte, error) {
	doc, err := yamlDocument(data)
	if err != nil {
		return nil, err
	}
	lines := textLines(data)
	at, err := appsPlace(doc, lines)
	if err != nil {
		return nil, err
	}
	entries, err := marshalApps(apps, at.indent)
	if err != nil {
		return nil, err
	}
	margin := strings.Repeat(" ", at.indent)
	items := lo.Map(slices.Collect(strings.Lines(entries)), func(line string, _ int) string { return margin + line })
	return at.insert(lines, strings.Join(items, "")), nil
}

// appsPlace returns where to add applications in lines, the text of doc: see insertApps.
func appsPlace(doc *yaml.Node, lines []string) (place, error) {
	apps, found := rootEntry(doc, "apps").Get()
	if !found {
		return place{line: len(lines), indent: 2, header: "apps:\n"}, nil
	}
	key, value := apps.key, apps.value
	switch {
	case isBlank(value): // apps: alone
		return place{line: key.Line, indent: 2}, nil
	case value.Kind == yaml.MappingNode && len(value.Content) == 0: // as init writes it without any
		return place{line: key.Line, indent: 2, empty: " {}"}, nil
	case !isBlock(value, yaml.MappingNode):
		return place{}, errors.New("apps is not a block, one application per line")
	}
	indent := value.Content[0].Column - 1
	return place{line: blockEnd(lines, key.Line, linesBefore(apps.nextLine(), lines), indent), indent: indent}, nil
}
