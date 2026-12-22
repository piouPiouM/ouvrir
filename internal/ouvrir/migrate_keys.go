package ouvrir

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// shortKeys moves from the format of ouvrir 1.1, where the key of an application was its
// full name, with a short alias, to a short key and a title.
var shortKeys = migration{outdated: longNames, apply: shortenKeys}

// app11 is an application as ouvrir 1.1 describes it: what its new key comes from.
type app11 struct{ alias, kind, id string }

// apps11 returns the applications of the document doc by name.
func apps11(doc *yaml.Node) map[string]app11 {
	found := map[string]app11{}
	_, apps, _ := rootKey(doc, "apps")
	if apps == nil || apps.Kind != yaml.MappingNode {
		return found
	}
	for i := 0; i+1 < len(apps.Content); i += 2 {
		a, value := app11{kind: "cmd"}, apps.Content[i+1]
		for j := 0; value.Kind == yaml.MappingNode && j+1 < len(value.Content); j += 2 {
			switch k, v := value.Content[j].Value, value.Content[j+1].Value; k {
			case "alias":
				a.alias = v
			case "desktop", "flatpak":
				a.kind, a.id = k, v
			case "gui", "shell", "appimage":
				a.kind = k
			}
		}
		found[apps.Content[i].Value] = a
	}
	return found
}

// longNames returns what of the format of ouvrir 1.1 doc has. A name of one word is a key
// of the current format too, whatever its case.
func longNames(doc *yaml.Node) []string {
	var alias, words, twice bool
	lower := map[string]bool{}
	for n, a := range apps11(doc) {
		alias = alias || a.alias != ""
		words = words || len(strings.Fields(n)) > 1
		twice = twice || lower[strings.ToLower(n)]
		lower[strings.ToLower(n)] = true
	}
	var what []string
	if alias {
		what = append(what, "alias")
	}
	if words {
		what = append(what, "application names of several words")
	}
	if twice {
		what = append(what, "application names that differ by case only")
	}
	return what
}

// newKeys returns the key of each of apps in the current format, by name: its alias, else
// its name when one word, else its short ID, in lowercase. Those in this format already keep
// their name.
func newKeys(apps map[string]app11) map[string]string {
	keys, taken := map[string]string{}, map[string]bool{"xdg-open": true}
	names := slices.Sorted(maps.Keys(apps))
	for _, n := range names {
		// The last application of every file has to keep its name.
		if apps[n].alias == "" && machineName(n) == n || strings.EqualFold(n, "xdg-open") {
			keys[n], taken[strings.ToLower(n)] = n, true
		}
	}
	add := func(n, key string) {
		if taken[key] && apps[n].id != "" {
			key = machineName(apps[n].id)
		}
		for taken[key] {
			key += "-" + apps[n].kind
		}
		keys[n], taken[key] = key, true
	}
	for _, n := range names { // the aliases first: the rules use them
		if keys[n] == "" && apps[n].alias != "" {
			add(n, machineName(apps[n].alias))
		}
	}
	for _, n := range names {
		switch {
		case keys[n] != "":
		case apps[n].id != "" && len(strings.Fields(n)) > 1:
			add(n, shortKey(apps[n].id))
		default:
			add(n, machineName(n))
		}
	}
	return keys
}

// releaseSchema is the first line of a configuration that ouvrir 1.0 or 1.1 wrote: the schema
// of that release, which rejects the version and the titles.
var releaseSchema = regexp.MustCompile(`^# yaml-language-server: \$schema=https://raw\.githubusercontent\.com/pioupioum/ouvrir/v1\.[01]\.\d+/config\.schema\.json\r?\n`)

// shortenKeys gives each application its new key, there and in the rules, and its old name
// as the title, in place of the alias. A configuration that names the schema of its release
// names the one next to it instead.
func shortenKeys(data []byte, doc *yaml.Node) ([]byte, []string, error) {
	apps := apps11(doc)
	aliases := map[string]string{}
	for n, a := range apps {
		aliases[n] = a.alias
	}
	names, err := nameIndex(aliases)
	if err != nil {
		return nil, nil, err
	}
	keys := newKeys(apps)
	t := &textEdit{text: string(data)}
	var changes []string
	if _, list, _ := rootKey(doc, "apps"); list != nil {
		for i := 0; i+1 < len(list.Content); i += 2 {
			name, value := list.Content[i], list.Content[i+1]
			title := ""
			if key := keys[name.Value]; key != name.Value {
				title = name.Value
				t.replace(name, key)
				changes = append(changes, fmt.Sprintf("%s is now %s", shown(title), shown(key)))
			}
			t.retitle(value, title)
		}
	}
	renamed := func(name string) string {
		if n, ok := named(names, name).Get(); ok {
			return keys[n]
		}
		return name // xdg-open, which needs no definition, or an unknown one
	}
	if _, rules := ruleNodes(doc); rules != nil {
		for _, r := range rules.Content {
			for j := 0; j+1 < len(r.Content); j += 2 {
				if r.Content[j].Value != "with" {
					continue
				}
				for _, item := range r.Content[j+1].Content {
					if key := renamed(item.Value); key != item.Value {
						t.replace(item, key)
					}
				}
			}
		}
	}
	if line := releaseSchema.FindString(t.text); line != "" {
		t.changes = append(t.changes, change{0, len(line), modeline()})
		changes = append(changes, "The schema is now ./"+schemaFile)
	}
	out, err := t.apply()
	if err != nil {
		return nil, nil, err
	}
	return out, changes, sameApps(data, out, keys, renamed)
}

// sameApps fails unless out is data with the applications under keys and the rules renamed,
// and nothing else. It decodes no type of the current format, which may change.
func sameApps(data, out []byte, keys map[string]string, renamed func(string) string) error {
	type rule struct {
		With []string       `yaml:"with"`
		Rest map[string]any `yaml:",inline"`
	}
	type config struct {
		Apps  map[string]any `yaml:"apps"`
		Rules []rule         `yaml:"rules"`
		Rest  map[string]any `yaml:",inline"`
	}
	var want, got config
	if err := yaml.Unmarshal(data, &want); err != nil {
		return err
	}
	if err := yaml.Unmarshal(out, &got); err != nil {
		return err
	}
	if len(got.Apps) != len(want.Apps) {
		return errors.New("unexpected layout")
	}
	for n, app := range want.Apps {
		if keys[n] != n {
			if cmd, ok := app.(string); ok {
				app = map[string]any{"cmd": cmd}
			}
		}
		if a, ok := app.(map[string]any); ok {
			delete(a, "alias")
			if a["title"] == nil && keys[n] != n {
				a["title"] = n
			}
		}
		if !reflect.DeepEqual(got.Apps[keys[n]], app) {
			return errors.New("unexpected layout")
		}
	}
	for _, r := range want.Rules {
		for i, n := range r.With {
			r.With[i] = renamed(n)
		}
	}
	if !reflect.DeepEqual(got.Rules, want.Rules) || !reflect.DeepEqual(got.Rest, want.Rest) {
		return errors.New("unexpected layout")
	}
	return nil
}

// retitle gives the application value the title, unless "" or it has one, and removes its
// alias.
func (t *textEdit) retitle(value *yaml.Node, title string) {
	if value.Kind == yaml.ScalarNode {
		if title != "" {
			start, end := t.span(value)
			t.changes = append(t.changes, change{start, end, "{ title: " + t.scalar(title) + ", cmd: " + t.scalar(value.Value) + " }"})
		}
		return
	}
	alias := -1
	for i := 0; i+1 < len(value.Content); i += 2 {
		switch value.Content[i].Value {
		case "alias":
			alias = i
		case "title":
			title = ""
		}
	}
	switch flow := value.Style&yaml.FlowStyle != 0; {
	case alias >= 0 && title != "":
		t.replace(value.Content[alias], "title")
		t.replace(value.Content[alias+1], title)
	case alias >= 0:
		start, _ := t.span(value.Content[alias])
		_, end := t.span(value.Content[alias+1])
		switch {
		case !flow: // its line
			start = strings.LastIndex(t.text[:start], "\n") + 1
			if i := strings.Index(t.text[end:], "\n"); i >= 0 {
				end += i + 1
			} else {
				end = len(t.text)
			}
		case alias+2 < len(value.Content):
			end, _ = t.span(value.Content[alias+2])
		default:
			start = max(0, strings.LastIndex(t.text[:start], ","))
		}
		t.changes = append(t.changes, change{start, end, ""})
	case title != "" && len(value.Content) > 0:
		first := value.Content[0]
		start, _ := t.span(first)
		sep := ", "
		if !flow {
			sep = "\n" + strings.Repeat(" ", first.Column-1)
		}
		t.changes = append(t.changes, change{start, start, "title: " + t.scalar(title) + sep})
	}
}
