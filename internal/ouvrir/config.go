package ouvrir

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Config is the content of config.yaml.
type Config struct {
	Apps  map[string]App `yaml:"apps"`
	Rules []Rule         `yaml:"rules"`

	cache map[string]bool   // installed, by app name
	names map[string]string // app name, by name or alias in lowercase: names ignore case
	here  bool              // terminal applications run in this terminal
}

// Rule associates file types with applications, the default first.
type Rule struct {
	Match []string `yaml:"match"`
	With  []string `yaml:"with"`
}

// App is one way to open files. Exactly one of the kind fields, Cmd to Desktop, is set.
type App struct {
	Cmd      string            `yaml:"cmd"`
	GUI      string            `yaml:"gui"`
	Shell    string            `yaml:"shell"`
	Flatpak  string            `yaml:"flatpak"`
	AppImage string            `yaml:"appimage"`
	Desktop  string            `yaml:"desktop"`
	Args     []string          `yaml:"args"`
	Env      map[string]string `yaml:"env"`
	Each     bool              `yaml:"each"`
	Alias    string            `yaml:"alias"` // another name for the rules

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
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return parseConfig(strings.NewReader(""))
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }() // read-only: a close error loses nothing
	c, err := parseConfig(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// parseConfig decodes and checks a configuration, then adds xdg-open as the last
// application of every file.
func parseConfig(r io.Reader) (*Config, error) {
	c := &Config{cache: map[string]bool{}}
	d := yaml.NewDecoder(r)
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
	if !slices.ContainsFunc(slices.Collect(maps.Keys(c.Apps)), func(n string) bool { return strings.EqualFold(n, "xdg-open") }) {
		// Without xdg-utils, the opener of GLib or KDE, which reads one file per run. Not
		// kioclient exec nor exo-open: they run the executable or the launcher they open.
		run, _ := firstFound([]string{"xdg-open"}, []string{"gio", "open"}, []string{"kde-open"}, []string{"kde-open5"})
		cmd := strings.Join(run, " ")
		c.Apps["xdg-open"] = App{GUI: cmd, Each: true, kind: "gui", value: cmd}
	}
	var err error
	if c.names, err = c.index(); err != nil {
		return nil, err
	}
	for i, r := range c.Rules {
		if len(r.Match) == 0 || len(r.With) == 0 {
			return nil, fmt.Errorf("rule %d: needs match and with", i+1)
		}
		for j, name := range r.With {
			key, ok := c.appNamed(name)
			if !ok {
				return nil, fmt.Errorf("rule %d: unknown app %q: define it under apps", i+1, name)
			}
			r.With[j] = key
		}
	}
	xdgOpen, _ := c.appNamed("xdg-open")
	c.Rules = append(c.Rules, Rule{Match: []string{"*"}, With: []string{xdgOpen}})
	return c, nil
}

// index returns the application name of each name and alias, in lowercase: names ignore
// case. It fails when a name or an alias could also mean another application.
func (c *Config) index() (map[string]string, error) {
	names := map[string]string{}
	keys := slices.Sorted(maps.Keys(c.Apps))
	for _, n := range keys {
		if other, taken := names[strings.ToLower(n)]; taken {
			return nil, fmt.Errorf("apps.%s: the app %q has this name already, case aside", n, other)
		}
		names[strings.ToLower(n)] = n
	}
	for _, n := range keys {
		alias := c.Apps[n].Alias
		if alias == "" || strings.EqualFold(alias, n) {
			continue
		}
		if other, taken := names[strings.ToLower(alias)]; taken {
			return nil, fmt.Errorf("apps.%s: alias %q already names the app %q", n, alias, other)
		}
		names[strings.ToLower(alias)] = n
	}
	return names, nil
}

// appNamed returns the name of the application called name, or with that alias, case aside.
func (c *Config) appNamed(name string) (string, bool) {
	n, ok := c.names[strings.ToLower(name)]
	return n, ok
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
