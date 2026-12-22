package ouvrir

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/samber/lo"
	"github.com/samber/mo"
	"go.yaml.in/yaml/v3"
)

// Config is the content of config.yaml.
type Config struct {
	Version  int            `yaml:"version"` // of the format: see migrations
	Apps     map[string]App `yaml:"apps"`
	Rules    []Rule         `yaml:"rules"`
	Settings Settings       `yaml:"settings"`

	cache    map[string]bool   // installed, by app name
	names    map[string]string // app name, by name or alias, as written and in lowercase
	here     bool              // terminal applications run in this terminal
	implicit bool              // xdg-open comes from parseConfig, not from the file
}

// Settings change how the commands of ouvrir work, by command. A nil one has its default.
type Settings struct {
	Pick PickSettings `yaml:"pick"`
	Scan ScanSettings `yaml:"scan"`
}

// ScanSettings are the settings of ouvrir info scan.
type ScanSettings struct {
	RemoveWithoutConfirmation bool `yaml:"removeWithoutConfirmation"`
}

// PickSettings are the settings of ouvrir pick.
type PickSettings struct {
	Suggestions *bool `yaml:"suggestions"` // true by default
}

// suggests reports whether the pick offers the installed applications that open the type
// and that the configuration does not have.
func (s Settings) suggests() bool { return s.Pick.Suggestions == nil || *s.Pick.Suggestions }

// Rule associates file types with applications, the default first.
type Rule struct {
	Match []string `yaml:"match"`
	With  []string `yaml:"with"`
}

// App is one way to open files. Exactly one of the kind fields, Cmd to Desktop, is set.
type App struct {
	Title    string            `yaml:"title"` // the full name, as the menus show it
	Cmd      string            `yaml:"cmd"`
	GUI      string            `yaml:"gui"`
	Shell    string            `yaml:"shell"`
	Flatpak  string            `yaml:"flatpak"`
	AppImage string            `yaml:"appimage"`
	Desktop  string            `yaml:"desktop"`
	Args     []string          `yaml:"args"`
	Env      map[string]string `yaml:"env"`
	Each     bool              `yaml:"each"`
	Alias    string            `yaml:"alias"` // deprecated: another name for the rules

	kind, value string // the kind field set, and its value
}

// UnmarshalYAML reads a plain string as a terminal command, and rejects unknown keys:
// the decoder's KnownFields does not reach custom unmarshalers.
func (a *App) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		a.Cmd = node.Value
		return nil
	}
	if err := checkAppKeys(node); err != nil {
		return err
	}
	type plain App // without the UnmarshalYAML method
	return node.Decode((*plain)(a))
}

// checkAppKeys fails when the application node has a key that App does not.
func checkAppKeys(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return nil
	}
	known := yamlKeys(App{})
	entry, found := lo.Find(yamlEntries(node), func(entry yamlEntry) bool { return !slices.Contains(known, entry.key.Value) })
	if found {
		return fmt.Errorf("line %d: unknown key %q, expected one of %s", entry.key.Line, entry.key.Value, strings.Join(known, ", "))
	}
	return nil
}

// yamlKeys returns the YAML keys of the struct value.
func yamlKeys(value any) []string {
	structure := reflect.TypeOf(value)
	tags := lo.Times(structure.NumField(), func(index int) string { return structure.Field(index).Tag.Get("yaml") })
	return lo.FilterMap(tags, func(tag string, _ int) (string, bool) {
		key, _, _ := strings.Cut(tag, ",")
		return key, tag != ""
	})
}

// ConfigPath returns the path of the configuration file. It fails rather than return a
// relative path: the configuration runs commands, and a relative path would read it from
// the working directory, which a cloned repository controls.
func ConfigPath() (string, error) {
	dir, err := os.UserConfigDir() // fails on an unset $HOME or a relative $XDG_CONFIG_HOME
	if err == nil && !filepath.IsAbs(dir) {
		err = fmt.Errorf("%q is relative", dir)
	}
	if err != nil {
		return "", fmt.Errorf("cannot locate the configuration: %w", err)
	}
	return filepath.Join(dir, "ouvrir", "config.yaml"), nil
}

// loadConfig reads the configuration file at path. A missing file is an empty configuration:
// every file opens with xdg-open.
func loadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	config, err := parseConfig(bytes.NewReader(data))
	if err != nil && migrates(data) {
		return nil, fmt.Errorf("%s: %w: it is in the format of an older version, run ouvrir migrate to update it", path, err)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return config, nil
}

// parseConfig decodes and checks a configuration, then adds xdg-open as the last
// application of every file.
func parseConfig(r io.Reader) (*Config, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return mo.TupleToResult(decodeConfig(data)).
		Map(tap((*Config).checkApps)).
		Map(tap((*Config).indexNames)).
		Map(tap((*Config).checkRules)).
		Get()
}

// decodeConfig reads the configuration data, without checking its applications and rules.
func decodeConfig(data []byte) (*Config, error) {
	// First: a later format may have keys that this ouvrir does not know.
	if err := checkVersion(data); err != nil {
		return nil, err
	}
	config := &Config{cache: map[string]bool{}}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(config); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if config.Apps == nil {
		config.Apps = map[string]App{}
	}
	return config, nil
}

// checkApps sets the kind of the applications of c, and adds xdg-open if it is not there.
func (c *Config) checkApps() error {
	for name, app := range c.Apps {
		if err := app.check(); err != nil {
			return fmt.Errorf("apps.%s: %w", name, err)
		}
		c.Apps[name] = app
	}
	if !lo.SomeBy(slices.Collect(maps.Keys(c.Apps)), isXDGOpen) {
		// Without xdg-utils, the opener of GLib or KDE, which reads one file per run. Not
		// kioclient exec nor exo-open: they run the executable or the launcher they open.
		run, _ := firstFound([]string{"xdg-open"}, []string{"gio", "open"}, []string{"kde-open"}, []string{"kde-open5"})
		command := strings.Join(run, " ")
		c.Apps["xdg-open"], c.implicit = App{GUI: command, Each: true, kind: "gui", value: command}, true
	}
	return nil
}

// isXDGOpen reports whether name is that of the last application of every file.
func isXDGOpen(name string) bool { return strings.EqualFold(name, "xdg-open") }

// checkRules gives the applications of the rules of c their name, whatever their spelling,
// and adds the last rule, that of ouvrir.
func (c *Config) checkRules() error {
	for index, rule := range c.Rules {
		if len(rule.Match) == 0 || len(rule.With) == 0 {
			return fmt.Errorf("rule %d: needs match and with", index+1)
		}
		with, err := lo.MapErr(rule.With, func(spelling string, _ int) (string, error) {
			name, ok := c.appNamed(spelling).Get()
			if !ok {
				return "", fmt.Errorf("rule %d: unknown app %q: define it under apps", index+1, spelling)
			}
			return name, nil
		})
		if err != nil {
			return err
		}
		c.Rules[index].With = with
	}
	c.Rules = append(c.Rules, Rule{Match: []string{"*"}, With: []string{c.appNamed("xdg-open").OrEmpty()}})
	return nil
}

// indexNames sets the names of c, from those of its applications and their aliases: see
// nameIndex.
func (c *Config) indexNames() (err error) {
	c.names, err = nameIndex(lo.MapValues(c.Apps, func(app App, _ string) string { return app.Alias }))
	return err
}

// nameIndex returns the application name of each name and alias, as written and in
// lowercase, from the alias of each name: names ignore case. When two differ by case only,
// as ouvrir 1.1 allowed, each keeps its own spelling. It fails when an alias is also the
// name or the alias of another application.
func nameIndex(aliases map[string]string) (map[string]string, error) {
	keys := slices.Sorted(maps.Keys(aliases))
	names := lo.SliceToMap(keys, func(name string) (string, string) { return name, name })
	aliased := lo.Filter(keys, func(name string, _ int) bool { return aliases[name] != "" })
	for _, name := range aliased {
		alias := aliases[name]
		if other, taken := names[alias]; taken && other != name {
			return nil, fmt.Errorf("apps.%s: alias %q already names the app %q", name, alias, other)
		}
		names[alias] = name
	}
	for _, spelling := range slices.Sorted(maps.Keys(names)) {
		if lower := strings.ToLower(spelling); names[lower] == "" {
			names[lower] = names[spelling]
		}
	}
	return names, nil
}

// named returns the application called name in names, of nameIndex, case aside.
func named(names map[string]string, name string) mo.Option[string] {
	if app, ok := names[name]; ok {
		return mo.Some(app)
	}
	app, ok := names[strings.ToLower(name)]
	return mo.TupleToOption(app, ok)
}

// appNamed returns the name of the application called name, or with that alias, case aside.
func (c *Config) appNamed(name string) mo.Option[string] { return named(c.names, name) }

// clone returns a copy of c, for the picks, that adding applications to c leaves as it is.
func (c *Config) clone() *Config {
	return &Config{Apps: maps.Clone(c.Apps), Settings: c.Settings, names: maps.Clone(c.names), here: c.here}
}

// check sets the kind of a, and fails unless exactly one kind field is set.
func (a *App) check() error {
	fields := [][2]string{
		{"cmd", a.Cmd}, {"gui", a.GUI}, {"shell", a.Shell},
		{"flatpak", a.Flatpak}, {"appimage", a.AppImage}, {"desktop", a.Desktop},
	}
	set := lo.FilterMap(fields, func(field [2]string, _ int) ([2]string, bool) {
		kind, value := field[0], strings.TrimSpace(field[1])
		return [2]string{kind, value}, value != ""
	})
	if len(set) != 1 {
		return errors.New("needs exactly one of cmd, gui, shell, flatpak, appimage, desktop")
	}
	a.kind, a.value = set[0][0], set[0][1]
	if len(a.Args) > 0 && (a.kind == "shell" || a.kind == "desktop") {
		return fmt.Errorf("args: not for %s, which has its own arguments", a.kind)
	}
	return nil
}

// adopt makes the rules offer the application name for a file of type mime called base, and
// returns the index of the rule it changes or adds, or none without a type to match.
// first makes it the default. Else it comes after def, the default it keeps: in the rule of
// def. A rule for a MIME glob or * would offer it for more types: a rule for the type, which
// outranks them, gets it instead. So does a rule that matches other files too: a copy of it
// for the pattern that matches this one, before it, which outranks it.
func (c *Config) adopt(mime, base, name, def string, first bool) mo.Option[int] {
	best, found := c.bestRule(mime, base, func(rule Rule) bool { return first || slices.Contains(rule.With, def) }).Get()
	if !found || best.rank > rankMIME {
		return c.adoptInNewRule(mime, base, name, def, first)
	}
	rule := c.Rules[best.index]
	with := offering(rule.With, name, first)
	if !rule.shared(mime, base) {
		c.Rules[best.index].With = with
		return mo.Some(best.index)
	}
	own, _ := lo.Find(rule.Match, func(pattern string) bool { return patternRank(pattern, mime, base) == mo.Some(best.rank) })
	c.Rules = slices.Insert(c.Rules, best.index, Rule{Match: []string{own}, With: with})
	return mo.Some(best.index)
}

// adoptInNewRule is adopt with a rule of its own for the type of the file, the last one but
// that of ouvrir.
func (c *Config) adoptInNewRule(mime, base, name, def string, first bool) mo.Option[int] {
	pattern, ok := ownPattern(mime, base).Get()
	if !ok {
		return mo.None[int]()
	}
	with := []string{def, name}
	if first {
		with = []string{name}
	}
	last := len(c.Rules) - 1
	c.Rules = slices.Insert(c.Rules, last, Rule{Match: []string{pattern}, With: with})
	return mo.Some(last)
}

// ownPattern returns the pattern for the files like the one of type mime called base: its
// type, else its extension.
func ownPattern(mime, base string) mo.Option[string] {
	if mime != "" {
		return mo.Some(mime)
	}
	// A glob character in the file name would make a rule for other files too.
	extension := strings.ToLower(filepath.Ext(base))
	return mo.TupleToOption(extension, plainExt.MatchString(extension))
}

// offering returns with and the application name: before the others when first, else after
// them, unless it is already there.
func offering(with []string, name string, first bool) []string {
	switch {
	case first:
		return slices.Concat([]string{name}, lo.Without(with, name))
	case slices.Contains(with, name):
		return slices.Clone(with)
	}
	return slices.Concat(with, []string{name})
}

// rankedRule is a rule that matches a file, by its index, and how closely: see rank.
type rankedRule struct{ index, rank int }

// bestRule returns the first of the rules of c that match the file the most closely, among
// those that suit, but for the last one, that of ouvrir.
func (c *Config) bestRule(mime, base string, suits func(Rule) bool) mo.Option[rankedRule] {
	matching := lo.FilterMap(c.Rules[:len(c.Rules)-1], func(rule Rule, index int) (rankedRule, bool) {
		closeness, ok := rank(rule.Match, mime, base).Get()
		return rankedRule{index, closeness}, ok && suits(rule)
	})
	if len(matching) == 0 {
		return mo.None[rankedRule]()
	}
	return mo.Some(slices.MinFunc(matching, func(a, b rankedRule) int { return cmp.Compare(a.rank, b.rank) }))
}

// shared reports whether r matches other files than those like the one of type mime called
// base: with another pattern, or with a MIME glob or *.
func (r Rule) shared(mime, base string) bool {
	return lo.SomeBy(r.Match, func(pattern string) bool {
		return patternRank(pattern, mime, base).OrElse(rankAny) > rankMIME
	})
}

// removal returns the change that removes the applications names from c: from apps, from
// the with lists of the rules, and the rules left without any.
func (c *Config) removal(names []string) configEdit {
	edit := configEdit{removed: names, rules: map[int]Rule{}, base: c.Rules}
	for index, rule := range c.Rules[:len(c.Rules)-1] { // the last one is ouvrir's
		if with := lo.Without(rule.With, names...); len(with) < len(rule.With) {
			edit.rules[index] = Rule{Match: rule.Match, With: with}
		}
	}
	return edit
}

// plainExt is a file extension without glob characters, that match takes as it is.
var plainExt = regexp.MustCompile(`^\.[a-z0-9._+-]+$`)

// installed reports whether the application name can run, once per name.
func (c *Config) installed(name string) bool {
	runs, seen := c.cache[name]
	if !seen {
		runs = c.Apps[name].installed(c.here)
		c.cache[name] = runs
	}
	return runs
}
