package ouvrir

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestMigrated(t *testing.T) {
	for name, tt := range map[string]struct{ in, want string }{
		"as init of 1.1 writes it": {
			"# mine\napps:\n  Firefox:\n    desktop: org.mozilla.firefox\n    alias: firefox # web\n  Éditeur d’image GIMP:\n    desktop: gimp\n    alias: gimp\nrules:\n  - match: [image/*]\n    with: [gimp, Firefox] # both\n",
			"# mine\nversion: 2\napps:\n  firefox:\n    desktop: org.mozilla.firefox\n    title: Firefox # web\n  gimp:\n    desktop: gimp\n    title: Éditeur d’image GIMP\nrules:\n  - match: [image/*]\n    with: [gimp, firefox] # both\n",
		},
		"without alias": {
			"apps:\n  Image Viewer:\n    desktop: org.gnome.Loupe\n  Boxes: { flatpak: org.gnome.Boxes }\n  Vim: vim -c 'set x, y'\n  bat: bat\nsettings: { pick: { suggestions: false } }\nrules:\n  - match: [.md]\n    with:\n      # first\n      - 'Image Viewer'\n      - \"Vim\"\n      - bat\n",
			"version: 2\napps:\n  loupe:\n    title: Image Viewer\n    desktop: org.gnome.Loupe\n  boxes: { title: Boxes, flatpak: org.gnome.Boxes }\n  vim: { title: Vim, cmd: 'vim -c ''set x, y''' }\n  bat: bat\nsettings: { pick: { suggestions: false } }\nrules:\n  - match: [.md]\n    with:\n      # first\n      - loupe\n      - vim\n      - bat\n",
		},
		"names that differ by case only": {
			"apps: { Vim: vim, vim: nvim, X: { cmd: a, alias: VIM } }\nrules: [{ match: [.md], with: [Vim, vim, VIM] }]\n",
			"version: 2\napps: { vim-cmd-cmd: { title: Vim, cmd: vim }, vim: nvim, vim-cmd: { cmd: a, title: X } }\nrules: [{ match: [.md], with: [vim-cmd-cmd, vim, vim-cmd] }]\n",
		},
		"alias removed only": {
			"apps:\n  vim: { cmd: vim, alias: vim }\n  bat: { alias: bat, cmd: bat }\n  less:\n    alias: less\n    cmd: less\n  loupe: { title: Loupe, gui: loupe, alias: loupe }\n  xdg-open: { gui: firefox, alias: web }\nrules: [{ match: [.md], with: [web] }]\n",
			"version: 2\napps:\n  vim: { cmd: vim }\n  bat: { cmd: bat }\n  less:\n    cmd: less\n  loupe: { title: Loupe, gui: loupe }\n  xdg-open: { gui: firefox }\nrules: [{ match: [.md], with: [xdg-open] }]\n",
		},
		"current format":                   {"version: 2\napps:\n  loupe: { title: Image Viewer, gui: loupe }\n", "version: 2\napps:\n  loupe: { title: Image Viewer, gui: loupe }\n"},
		"one word, in the current version": {"version: 2\napps: { Vim: vim }\n", "version: 2\napps: { Vim: vim }\n"},
		"alias in the current version":     {"version: 2\napps: { X: { cmd: x, alias: y } }\n", "version: 2\napps: { y: { cmd: x, title: X } }\n"},
		"after the header": {
			"# yaml-language-server: x\n# mine\n\n# the applications\napps: { nvim: nvim }\n",
			"# yaml-language-server: x\n# mine\n\nversion: 2\n\n# the applications\napps: { nvim: nvim }\n",
		},
		"document marker": {"# mine\n\n---\napps: { nvim: nvim }\n", "# mine\n\n---\nversion: 2\napps: { nvim: nvim }\n"},
		"on one line":     {"{ apps: { nvim: nvim } }\n", "{ version: 2, apps: { nvim: nvim } }\n"},
		"version 1":       {"apps: { nvim: nvim }\nversion: 1 # old\n", "apps: { nvim: nvim }\nversion: 2 # old\n"},
		"empty":           {"", ""},
	} {
		t.Run(name, func(t *testing.T) {
			got, _, err := migrated([]byte(tt.in))
			if err != nil || string(got) != tt.want {
				t.Fatalf("migrated() = %v\n%s\nwant\n%s", err, got, tt.want)
			}
			if again, _, err := migrated(got); err != nil || !bytes.Equal(again, got) {
				t.Errorf("migrated() again = %v\n%s\nwant no change", err, again)
			}
		})
	}
	// What the edit cannot follow stays as it is.
	for _, in := range []string{"apps:\n  ? |\n    Vim x\n  : vim\n", "apps:\n  &a Vim x: vim\n"} {
		if got, _, err := migrated([]byte(in)); err == nil {
			t.Errorf("migrated() of %q = %q, want an error", in, got)
		}
	}
}

func TestMigrate(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	path := filepath.Join(dir, "ouvrir", "config.yaml")
	if err := Migrate(true, Options{}); err == nil {
		t.Error("Migrate() without a configuration succeeded")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	const old = "apps: { Image Viewer: { gui: loupe, alias: loupe } }\n"
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	o := Options{Out: &out, Err: &stderr}
	if err := WarnDeprecated(o); err != nil || !strings.Contains(stderr.String(), "ouvrir migrate") {
		t.Errorf("WarnDeprecated() = %v, %q, want it to name ouvrir migrate", err, stderr.String())
	}
	const want = "version: 2\napps: { loupe: { gui: loupe, title: Image Viewer } }\n"
	if err := Migrate(false, Options{Out: &out, Err: &stderr, DryRun: true}); err != nil || out.String() != want || readFile(t, path) != old {
		t.Errorf("Migrate() in a dry run = %v, %q", err, out.String())
	}
	if err := Migrate(true, o); err != nil || readFile(t, path) != want || !strings.Contains(out.String(), "Image Viewer is now loupe\n") {
		t.Errorf("Migrate() = %v, %q, wrote %q", err, out.String(), readFile(t, path))
	}
	backups, _ := filepath.Glob(path + ".*.bak")
	if len(backups) != 1 || readFile(t, backups[0]) != old {
		t.Errorf("backups = %q, want one, of the old file", backups)
	}
	stderr.Reset()
	if err := WarnDeprecated(o); err != nil || stderr.Len() > 0 {
		t.Errorf("WarnDeprecated() once migrated = %v, %q", err, stderr.String())
	}
}

// TestMigratedCumulative checks that a configuration of the oldest format goes through
// every migration at once, and one of a version between through the last ones only, even
// when ouvrir no longer reads either.
func TestMigratedCumulative(t *testing.T) {
	// A later change: associations became rules. This ouvrir does not read associations.
	later := migration{
		outdated: func(doc *yaml.Node) []string {
			if rootEntry(doc, "associations").IsPresent() {
				return []string{"associations"}
			}
			return nil
		},
		apply: func(data []byte, doc *yaml.Node) ([]byte, []string, error) {
			entry, found := rootEntry(doc, "associations").Get()
			if !found {
				return data, nil, nil
			}
			e := &textEdit{text: string(data)}
			e.replace(entry.key, "rules")
			out, err := e.apply()
			return out, []string{"associations is now rules"}, err
		},
	}
	defer func(old []migration) { migrations = old }(migrations)
	migrations = append(slices.Clone(migrations), later)

	const want = "version: 3\napps: { loupe: { gui: loupe, title: Image Viewer } }\nrules: [{ match: [.md], with: [xdg-open] }]\n"
	for in, changes := range map[string][]string{
		"apps: { Image Viewer: { gui: loupe, alias: loupe } }\nassociations: [{ match: [.md], with: [xdg-open] }]\n": {"Image Viewer is now loupe", "associations is now rules", "The format is now version 3"},
		strings.Replace(strings.Replace(want, "rules", "associations", 1), "3", "2", 1):                              {"associations is now rules", "The format is now version 3"},
		want: nil,
	} {
		out, got, err := migrated([]byte(in))
		if err != nil || string(out) != want || !slices.Equal(got, changes) {
			t.Errorf("migrated() of %q = %q, %q, %v, want %q, %q", in, out, got, err, want, changes)
		}
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	for in, hint := range map[string]bool{"associations: []\n": true, "associations: []\nbogus: 1\n": false, "bogus: 1\n": false} {
		if err := os.WriteFile(path, []byte(in), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadConfig(path); err == nil || strings.Contains(err.Error(), "ouvrir migrate") != hint {
			t.Errorf("loadConfig() of %q = %v, want ouvrir migrate named: %v", in, err, hint)
		}
	}
}

func TestVersion(t *testing.T) {
	for in, want := range map[string]string{
		"version: 2\n":                  "",
		"version: 1\n":                  "",
		"apps: {}\n":                    "",
		"version: 3\nlater: { a: b }\n": "update ouvrir", // not: unknown key later
		"version: two\n":                "a number",
		"version: 0\n":                  "a number",
		"version:\n":                    "a number",
	} {
		if _, err := parseConfig(strings.NewReader(in)); (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("parseConfig() of %q = %v, want %q", in, err, want)
		}
	}
	// What ouvrir gives as a model has the current version.
	var s struct {
		Required   []string
		Properties struct{ Version struct{ Const int } }
	}
	if err := json.Unmarshal(schema, &s); err != nil || s.Properties.Version.Const != currentVersion() || !slices.Contains(s.Required, "version") {
		t.Errorf("the schema has %+v, %v, want version %d, required", s, err, currentVersion())
	}
	g, err := generateConfig(nil, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	example := readFile(t, filepath.Join("..", "..", "config.example.yaml"))
	for name, data := range map[string]string{"init": string(g.data), "the example": example} {
		if c := mustParse(t, data); c.Version != currentVersion() || len(outdated([]byte(data))) > 0 {
			t.Errorf("%s has version %d and %q outdated, want version %d", name, c.Version, outdated([]byte(data)), currentVersion())
		}
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	if _, err := editFile(path, configEdit{apps: map[string]App{"nvim": mustParse(t, "apps: { nvim: nvim }").Apps["nvim"]}}); err != nil {
		t.Fatal(err)
	}
	if got, want := readFile(t, path), modeline()+"\nversion: 2\n\napps:\n  nvim: nvim\n"; got != want {
		t.Errorf("a new configuration is\n%s\nwant\n%s", got, want)
	}
}
