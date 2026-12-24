package ouvrir

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/samber/lo"
	"github.com/samber/mo"
	"go.yaml.in/yaml/v3"
)

// shortKeys moves from the format of ouvrir 1.1, where the key of an application was its
// full name, with a short alias, to a short key and a title.
var shortKeys = migration{outdated: longNames, apply: shortenKeys}

// app11 is an application as ouvrir 1.1 describes it: what its new key comes from.
type app11 struct{ alias, kind, id string }

// apps11 returns the applications of the document doc by name.
func apps11(doc *yaml.Node) map[string]app11 {
	apps, found := rootEntry(doc, "apps").Get()
	if !found || apps.value.Kind != yaml.MappingNode {
		return map[string]app11{}
	}
	return lo.SliceToMap(yamlEntries(apps.value), func(app yamlEntry) (string, app11) {
		return app.key.Value, readApp11(app.value)
	})
}

// readApp11 returns the application that value describes.
func readApp11(value *yaml.Node) app11 {
	app := app11{kind: "cmd"}
	if value.Kind != yaml.MappingNode {
		return app
	}
	for _, field := range yamlEntries(value) {
		switch name := field.key.Value; name {
		case "alias":
			app.alias = field.value.Value
		case "desktop", "flatpak":
			app.kind, app.id = name, field.value.Value
		case "gui", "shell", "appimage":
			app.kind = name
		}
	}
	return app
}

// longNames returns what of the format of ouvrir 1.1 doc has. A name of one word is a key
// of the current format too, whatever its case.
func longNames(doc *yaml.Node) []string {
	apps := apps11(doc)
	names := slices.Collect(maps.Keys(apps))
	var what []string
	if lo.SomeBy(slices.Collect(maps.Values(apps)), func(app app11) bool { return app.alias != "" }) {
		what = append(what, "alias")
	}
	if lo.SomeBy(names, severalWords) {
		what = append(what, "application names of several words")
	}
	if len(lo.UniqBy(names, strings.ToLower)) < len(names) {
		what = append(what, "application names that differ by case only")
	}
	return what
}

func severalWords(name string) bool { return len(strings.Fields(name)) > 1 }

// newKeys returns the key of each of apps in the current format, by name: its alias, else
// its name when one word, else its short ID, in lowercase. Those in this format already keep
// their name.
func newKeys(apps map[string]app11) map[string]string {
	keys, taken := map[string]string{}, map[string]bool{"xdg-open": true}
	names := slices.Sorted(maps.Keys(apps))
	for _, name := range names {
		// The last application of every file has to keep its name.
		if apps[name].alias == "" && machineName(name) == name || isXDGOpen(name) {
			keys[name], taken[strings.ToLower(name)] = name, true
		}
	}
	aliased := lo.Filter(names, func(name string, _ int) bool { return apps[name].alias != "" })
	for _, name := range slices.Concat(aliased, names) { // the aliases first: the rules use them
		if keys[name] != "" {
			continue
		}
		app := apps[name]
		key := app.key(name)
		if taken[key] && app.id != "" {
			key = machineName(app.id)
		}
		key = freeName(key, "-"+app.kind, func(key string) bool { return taken[key] })
		keys[name], taken[key] = key, true
	}
	return keys
}

// key returns the key that suits a, called name, in the current format.
func (a app11) key(name string) string {
	switch alias := machineName(a.alias); {
	case alias != "":
		return alias
	case a.id != "" && severalWords(name):
		return shortKey(a.id)
	}
	return machineName(name)
}

// freeName returns name, with suffix as many times as it takes for it not to be taken.
func freeName(name, suffix string, taken func(string) bool) string {
	for taken(name) {
		name += suffix
	}
	return name
}

// releaseSchema is the first line of a configuration that ouvrir 1.0 or 1.1 wrote: the schema
// of that release, which rejects the version and the titles.
var releaseSchema = regexp.MustCompile(`^# yaml-language-server: \$schema=https://raw\.githubusercontent\.com/pioupioum/ouvrir/v1\.[01]\.\d+/config\.schema\.json\r?\n`)

// shortenKeys gives each application its new key, there and in the rules, and its old name
// as the title, in place of the alias. A configuration that names the schema of its release
// names the one next to it instead.
func shortenKeys(data []byte, doc *yaml.Node) ([]byte, []string, error) {
	apps := apps11(doc)
	names, err := nameIndex(lo.MapValues(apps, func(app app11, _ string) string { return app.alias }))
	if err != nil {
		return nil, nil, err
	}
	keys := newKeys(apps)
	renamed := func(name string) string {
		if app, ok := named(names, name).Get(); ok {
			return keys[app]
		}
		return name // xdg-open, which needs no definition, or an unknown one
	}
	edit := &textEdit{text: string(data)}
	changes := edit.renameApps(doc, keys)
	edit.renameInRules(doc, renamed)
	if line := releaseSchema.FindString(edit.text); line != "" {
		edit.write(0, len(line), modeline())
		changes = append(changes, "The schema is now ./"+schemaFile)
	}
	out, err := edit.apply()
	if err != nil {
		return nil, nil, err
	}
	return out, changes, sameApps(data, out, keys, renamed)
}

// renameApps gives the applications of doc their key in keys, by name, and says so.
func (t *textEdit) renameApps(doc *yaml.Node, keys map[string]string) []string {
	apps, found := rootEntry(doc, "apps").Get()
	if !found {
		return nil
	}
	var changes []string
	for _, app := range yamlEntries(apps.value) {
		name := app.key.Value
		if keys[name] == name {
			t.retitle(app.value, "")
			continue
		}
		t.replace(app.key, keys[name])
		t.retitle(app.value, name)
		changes = append(changes, fmt.Sprintf("%s is now %s", shown(name), shown(keys[name])))
	}
	return changes
}

// renameInRules writes the names in the with lists of the rules of doc as renamed.
func (t *textEdit) renameInRules(doc *yaml.Node, renamed func(string) string) {
	rules, found := rootEntry(doc, "rules").Get()
	if !found {
		return
	}
	names := lo.FlatMap(rules.value.Content, func(rule *yaml.Node, _ int) []*yaml.Node { return contentNamed(rule, "with") })
	for _, name := range names {
		if key := renamed(name.Value); key != name.Value {
			t.replace(name, key)
		}
	}
}

// sameApps fails unless out is data with the applications under keys and the rules renamed,
// and nothing else. It decodes no type of the current format, which may change.
func sameApps(data, out []byte, keys map[string]string, renamed func(string) string) error {
	type rule struct {
		With []string       `yaml:"with"`
		Rest map[string]any `yaml:",inline"`
	}
	type config struct { // the errors of the YAML decoder name it
		Apps  map[string]any `yaml:"apps"`
		Rules []rule         `yaml:"rules"`
		Rest  map[string]any `yaml:",inline"`
	}
	var before, after config
	if err := yaml.Unmarshal(data, &before); err != nil {
		return err
	}
	if err := yaml.Unmarshal(out, &after); err != nil {
		return err
	}
	apps := lo.MapEntries(before.Apps, func(name string, app any) (string, any) {
		return keys[name], retitled(app, mo.TupleToOption(name, keys[name] != name))
	})
	sameRule := func(before, after rule) bool {
		with := lo.Map(before.With, func(name string, _ int) string { return renamed(name) })
		return slices.Equal(with, after.With) && reflect.DeepEqual(before.Rest, after.Rest)
	}
	if !maps.EqualFunc(apps, after.Apps, reflect.DeepEqual) ||
		!slices.EqualFunc(before.Rules, after.Rules, sameRule) ||
		!reflect.DeepEqual(before.Rest, after.Rest) {
		return errors.New("unexpected layout")
	}
	return nil
}

// retitled returns app, as YAML decodes it, without its alias, and with title when it has
// none.
func retitled(app any, title mo.Option[string]) any {
	if command, ok := app.(string); ok && title.IsPresent() {
		return map[string]any{"cmd": command, "title": title.OrEmpty()}
	}
	fields, ok := app.(map[string]any)
	if !ok {
		return app
	}
	fields = lo.OmitByKeys(fields, []string{"alias"})
	if title, ok := title.Get(); ok && fields["title"] == nil {
		fields["title"] = title
	}
	return fields
}

// retitle gives the application value the title, unless "" or it has one, and removes its
// alias.
func (t *textEdit) retitle(value *yaml.Node, title string) {
	if value.Kind == yaml.ScalarNode {
		t.retitleCommand(value, title)
		return
	}
	if entryNamed(value, "title").IsPresent() {
		title = ""
	}
	switch alias, hasAlias := entryNamed(value, "alias").Get(); {
	case hasAlias && title != "":
		t.replace(alias.key, "title")
		t.replace(alias.value, title)
	case hasAlias:
		start, end := t.fieldSpan(value, alias)
		t.write(start, end, "")
	case title != "" && len(value.Content) > 0:
		first, sep := value.Content[0], ", "
		if !isFlow(value) {
			sep = "\n" + strings.Repeat(" ", first.Column-1)
		}
		t.insert(t.start(first), "title: "+t.scalar(title)+sep)
	}
}

// retitleCommand gives the application value, a command alone, the title, unless "".
func (t *textEdit) retitleCommand(value *yaml.Node, title string) {
	if title == "" {
		return
	}
	start, end := t.span(value)
	t.write(start, end, "{ title: "+t.scalar(title)+", cmd: "+t.scalar(value.Value)+" }")
}

// fieldSpan returns the offsets in the text of field, of the mapping value, with what goes
// with it: its line, or its comma.
func (t *textEdit) fieldSpan(value *yaml.Node, field yamlEntry) (start, end int) {
	start = t.start(field.key)
	_, end = t.span(field.value)
	switch {
	case !isFlow(value):
		return strings.LastIndex(t.text[:start], "\n") + 1, min(lineEnd(t.text, end)+1, len(t.text))
	case field.following != nil:
		return start, t.start(field.following)
	}
	return max(0, strings.LastIndex(t.text[:start], ",")), end
}
