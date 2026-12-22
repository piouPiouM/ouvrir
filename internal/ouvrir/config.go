package ouvrir

import (
	"bytes"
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
func (a *App) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		a.Cmd = n.Value
		return nil
	}
	if n.Kind == yaml.MappingNode {
		keys := yamlKeys(App{})
		for i := 0; i < len(n.Content); i += 2 {
			if k := n.Content[i]; !slices.Contains(keys, k.Value) {
				return fmt.Errorf("line %d: unknown key %q, expected one of %s", k.Line, k.Value, strings.Join(keys, ", "))
			}
		}
	}
	type plain App // without the UnmarshalYAML method
	return n.Decode((*plain)(a))
}

// yamlKeys returns the YAML keys of the struct v.
func yamlKeys(v any) []string {
	var keys []string
	t := reflect.TypeOf(v)
	for i := range t.NumField() {
		if tag := t.Field(i).Tag.Get("yaml"); tag != "" {
			keys = append(keys, strings.Split(tag, ",")[0])
		}
	}
	return keys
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
	c, err := parseConfig(bytes.NewReader(data))
	if err != nil && migrates(data) {
		return nil, fmt.Errorf("%s: %w: it is in the format of an older version, run ouvrir migrate to update it", path, err)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// parseConfig decodes and checks a configuration, then adds xdg-open as the last
// application of every file.
func parseConfig(r io.Reader) (*Config, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	// First: a later format may have keys that this ouvrir does not know.
	if err := checkVersion(data); err != nil {
		return nil, err
	}
	c := &Config{cache: map[string]bool{}}
	d := yaml.NewDecoder(bytes.NewReader(data))
	d.KnownFields(true)
	if err := d.Decode(c); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if c.Apps == nil {
		c.Apps = map[string]App{}
	}
	for name, a := range c.Apps {
		if err := a.check(); err != nil {
			return nil, fmt.Errorf("apps.%s: %w", name, err)
		}
		c.Apps[name] = a
	}
	if !slices.ContainsFunc(slices.Collect(maps.Keys(c.Apps)), isXDGOpen) {
		// Without xdg-utils, the opener of GLib or KDE, which reads one file per run. Not
		// kioclient exec nor exo-open: they run the executable or the launcher they open.
		run, _ := firstFound([]string{"xdg-open"}, []string{"gio", "open"}, []string{"kde-open"}, []string{"kde-open5"})
		cmd := strings.Join(run, " ")
		c.Apps["xdg-open"], c.implicit = App{GUI: cmd, Each: true, kind: "gui", value: cmd}, true
	}
	if c.names, err = c.index(); err != nil {
		return nil, err
	}
	for i, r := range c.Rules {
		if len(r.Match) == 0 || len(r.With) == 0 {
			return nil, fmt.Errorf("rule %d: needs match and with", i+1)
		}
		for j, name := range r.With {
			key, ok := c.appNamed(name).Get()
			if !ok {
				return nil, fmt.Errorf("rule %d: unknown app %q: define it under apps", i+1, name)
			}
			r.With[j] = key
		}
	}
	c.Rules = append(c.Rules, Rule{Match: []string{"*"}, With: []string{c.appNamed("xdg-open").OrEmpty()}})
	return c, nil
}

// isXDGOpen reports whether name is that of the last application of every file.
func isXDGOpen(name string) bool { return strings.EqualFold(name, "xdg-open") }

// index returns the names of the applications of c and their aliases: see nameIndex.
func (c *Config) index() (map[string]string, error) {
	aliases := map[string]string{}
	for n, a := range c.Apps {
		aliases[n] = a.Alias
	}
	return nameIndex(aliases)
}

// nameIndex returns the application name of each name and alias, as written and in
// lowercase, from the alias of each name: names ignore case. When two differ by case only,
// as ouvrir 1.1 allowed, each keeps its own spelling. It fails when an alias is also the
// name or the alias of another application.
func nameIndex(aliases map[string]string) (map[string]string, error) {
	names := map[string]string{}
	keys := slices.Sorted(maps.Keys(aliases))
	for _, n := range keys {
		names[n] = n
	}
	for _, n := range keys {
		alias := aliases[n]
		if alias == "" {
			continue
		}
		if other, taken := names[alias]; taken && other != n {
			return nil, fmt.Errorf("apps.%s: alias %q already names the app %q", n, alias, other)
		}
		names[alias] = n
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
	var set []string
	for _, f := range fields {
		if strings.TrimSpace(f[1]) != "" {
			a.kind, a.value = f[0], strings.TrimSpace(f[1])
			set = append(set, f[0])
		}
	}
	switch {
	case len(set) != 1:
		return errors.New("needs exactly one of cmd, gui, shell, flatpak, appimage, desktop")
	case len(a.Args) > 0 && (a.kind == "shell" || a.kind == "desktop"):
		return fmt.Errorf("args: not for %s, which has its own arguments", a.kind)
	}
	return nil
}

// adopt makes the rules offer the application name for a file of type mime called base, and
// returns the index of the rule it changes or adds, or -1 when none: no type to match.
// first makes it the default. Else it comes after def, the default it keeps: in the rule of
// def. A rule for a MIME glob or * would offer it for more types: a rule for the type, which
// outranks them, gets it instead. So does a rule that matches other files too: a copy of it
// for the pattern that matches this one, before it, which outranks it.
func (c *Config) adopt(mime, base, name, def string, first bool) int {
	user := len(c.Rules) - 1 // the last one is ouvrir's, for xdg-open
	best, bestRank := -1, 4
	for i, r := range c.Rules[:user] {
		if k, ok := rank(r.Match, mime, base); ok && k < bestRank && (first || slices.Contains(r.With, def)) {
			best, bestRank = i, k
		}
	}
	if best < 0 || bestRank > 1 {
		pattern := mime
		if pattern == "" {
			// A glob character in the file name would make a rule for other files too.
			if pattern = strings.ToLower(filepath.Ext(base)); !plainExt.MatchString(pattern) {
				return -1
			}
		}
		with := []string{def, name}
		if first {
			with = []string{name}
		}
		c.Rules = slices.Insert(c.Rules, user, Rule{Match: []string{pattern}, With: with})
		return user
	}
	with := slices.DeleteFunc(slices.Clone(c.Rules[best].With), func(n string) bool { return n == name && first })
	if first {
		with = slices.Insert(with, 0, name)
	} else if !slices.Contains(with, name) {
		with = append(with, name)
	}
	own, shared := "", false
	for _, p := range c.Rules[best].Match {
		k, ok := rank([]string{p}, mime, base)
		shared = shared || !ok || k > 1 // a MIME glob or * matches other files too
		if ok && k == bestRank && own == "" {
			own = p
		}
	}
	if shared {
		c.Rules = slices.Insert(c.Rules, best, Rule{Match: []string{own}, With: with})
		return best
	}
	c.Rules[best].With = with
	return best
}

// removal returns the change that removes the applications names from c: from apps, from
// the with lists of the rules, and the rules left without any.
func (c *Config) removal(names []string) configEdit {
	e := configEdit{removed: names, rules: map[int]Rule{}, base: c.Rules}
	for i, r := range c.Rules[:len(c.Rules)-1] { // the last one is ouvrir's
		with := slices.DeleteFunc(slices.Clone(r.With), func(n string) bool { return slices.Contains(names, n) })
		if len(with) < len(r.With) {
			e.rules[i] = Rule{Match: r.Match, With: with}
		}
	}
	return e
}

// plainExt is a file extension without glob characters, that match takes as it is.
var plainExt = regexp.MustCompile(`^\.[a-z0-9._+-]+$`)

// installed reports whether the application name can run, once per name.
func (c *Config) installed(name string) bool {
	ok, seen := c.cache[name]
	if !seen {
		a := c.Apps[name]
		ok = a.installed(c.here)
		c.cache[name] = ok
	}
	return ok
}
