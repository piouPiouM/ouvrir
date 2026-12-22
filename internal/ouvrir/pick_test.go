package ouvrir_test

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// viewers are the applications of the machine in the tests of the pick.
var viewers = map[string]string{
	"system/applications/org.example.Zed.desktop":    entry("Name=Zed\nExec=zed %U\nMimeType=text/markdown;text/plain;image/png;"),
	"system/applications/org.gnome.Loupe.desktop":    entry("Name=Image Viewer\nExec=loupe %U\nMimeType=image/png;image/jpeg;"),
	"system/applications/org.example.Editor.desktop": entry("Name=Other Editor\nExec=other %F\nMimeType=text/x-other;"),
	"system/applications/paint.desktop":              entry("Name=Paint\nExec=paint %f\nMimeType=image/png;"),
	"system/applications/hidden.desktop":             entry("Name=Hidden\nExec=paint --hidden %f\nNoDisplay=true\nMimeType=text/markdown;"),
	"system/applications/settings.desktop":           entry("Name=Settings\nExec=settings"),
	".config/mimeapps.list":                          "[Removed Associations]\nimage/png=paint.desktop;\n",
	"work/a.md":                                      "", "work/b.md": "", "work/c.png": "", "work/d.png": "", "work/e.txt": "", "work/f.jpg": "", "work/LICENSE": "",
}

const viewerTools = "nvim bat gimp zed loupe other paint settings xdg-open"

// TestPickEdits checks what the pick writes to the configuration: d makes an application the
// default of the type, o offers it after the default, and nothing else changes.
func TestPickEdits(t *testing.T) {
	const zed = "/Zed" + enter
	const two = "apps:\n  nvim: nvim\n  bat: bat\n"
	long := strings.Repeat("y", 70)
	for name, tt := range map[string]struct{ file, keys, config, want string }{
		"flow list": {"a.md", zed + "d", "version: 2\napps:\n  nvim: nvim\n\nrules:\n  - match: [.md] # notes\n    with: [nvim] # editor\n", `stderr: Updated HOME/.config/ouvrir/config.yaml: added zed; zed is the default
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
version: 2
apps:
  nvim: nvim
  zed:
    title: Zed
    desktop: org.example.Zed

rules:
  - match: [.md] # notes
    with: [zed, nvim] # editor
`},
		"flow list, after": {"a.md", zed + "o", "version: 2\napps:\n  nvim: nvim\n\nrules:\n  - match: [.md] # notes\n    with: [nvim] # editor\n", `stderr: Updated HOME/.config/ouvrir/config.yaml: added zed
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
version: 2
apps:
  nvim: nvim
  zed:
    title: Zed
    desktop: org.example.Zed

rules:
  - match: [.md] # notes
    with: [nvim, zed] # editor
`},
		"alias kept": {"a.md", zed + "d", "apps:\n  nvim: { cmd: nvim, alias: vi }\nrules:\n  - match: [.md]\n    with: [vi]\n", `stderr: Updated HOME/.config/ouvrir/config.yaml: added zed; zed is the default
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
apps:
  nvim: { cmd: nvim, alias: vi }
  zed:
    title: Zed
    desktop: org.example.Zed
rules:
  - match: [.md]
    with: [zed, vi]
`},
		"block list": {"a.md", zed + "o", two + "rules:\n  - match: [.md]\n    with:\n      - nvim # editor\n      # pager\n      - bat\n", `stderr: Updated HOME/.config/ouvrir/config.yaml: added zed
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
apps:
  nvim: nvim
  bat: bat
  zed:
    title: Zed
    desktop: org.example.Zed
rules:
  - match: [.md]
    with:
      - nvim # editor
      # pager
      - bat
      - zed
`},
		"block list, first": {"a.md", zed + "d", two + "rules:\n  - match: [.md]\n    with:\n      - nvim # editor\n      # pager\n      - bat\n", `stderr: Updated HOME/.config/ouvrir/config.yaml: added zed; zed is the default
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
apps:
  nvim: nvim
  bat: bat
  zed:
    title: Zed
    desktop: org.example.Zed
rules:
  - match: [.md]
    with:
      - zed
      - nvim # editor
      # pager
      - bat
`},
		"quotes in the names": {"a.md", zed + "o", "apps:\n  Dan's App: nvim\n  a]b: bat\nrules:\n  - match: [.md]\n    with: [Dan's App, 'a]b'] # it's here\n", `stderr: Updated HOME/.config/ouvrir/config.yaml: added zed
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
apps:
  Dan's App: nvim
  a]b: bat
  zed:
    title: Zed
    desktop: org.example.Zed
rules:
  - match: [.md]
    with: [Dan's App, 'a]b', zed] # it's here
`},
		"folded list, short again": {"a.md", zed + "d", two + "rules:\n  - match: [.md]\n    with:\n      [\n        nvim,\n      ]\n# end\n", `stderr: Updated HOME/.config/ouvrir/config.yaml: added zed; zed is the default
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
apps:
  nvim: nvim
  bat: bat
  zed:
    title: Zed
    desktop: org.example.Zed
rules:
  - match: [.md]
    with: [zed, nvim]
# end
`},
		"long list, folded": {"a.md", zed + "o", "apps: { " + long + ": bat, nvim: nvim, zed: { gui: zed } }\nrules:\n  - match: [.md]\n    with: [nvim, " + long + "]\n", `stderr: Updated HOME/.config/ouvrir/config.yaml: rules changed
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
apps: { yyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyy: bat, nvim: nvim, zed: { gui: zed } }
rules:
  - match: [.md]
    with:
      [
        nvim,
        yyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyyy,
        zed,
      ]
`},
		"apps on one line": {"a.md", zed + "d", "apps: { nvim: nvim }\nrules:\n  - match: [.md]\n    with: [nvim]\n", `stderr: ouvrir: cannot edit the configuration: apps is not a block, one application per line. Add these under apps:
zed:
  title: Zed
  desktop: org.example.Zed

Set the with of rule 1 to zed, nvim
--- file
apps: { nvim: nvim }
rules:
  - match: [.md]
    with: [nvim]
`},
		"no configuration": {"a.md", zed + "d", "", `stderr: Updated HOME/.config/ouvrir/config.yaml: added zed; zed is the default
--- file
# yaml-language-server: $schema=./config.schema.json

version: 2

rules:
  - match:
      - text/markdown
    with:
      - zed
apps:
  zed:
    title: Zed
    desktop: org.example.Zed
`},
		"no rules": {"a.md", zed + "d", "apps:\n  nvim: nvim", `stderr: Updated HOME/.config/ouvrir/config.yaml: added zed; zed is the default
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
apps:
  nvim: nvim
  zed:
    title: Zed
    desktop: org.example.Zed
rules:
  - match:
      - text/markdown
    with:
      - zed
`},
		"empty rules": {"a.md", zed + "d", "rules: []\napps:\n  nvim: nvim\n", `stderr: Updated HOME/.config/ouvrir/config.yaml: added zed; zed is the default
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
rules:
  - match:
      - text/markdown
    with:
      - zed
apps:
  nvim: nvim
  zed:
    title: Zed
    desktop: org.example.Zed
`},
		"rules on one line": {"a.md", zed + "d", "apps:\n  nvim: nvim\nrules: [{ match: [.txt], with: [nvim] }]\n", `stderr: ouvrir: cannot edit the configuration: rules is not a block, one rule per item. Add these under apps:
zed:
  title: Zed
  desktop: org.example.Zed

Add a rule that matches text/markdown, with zed
--- file
apps:
  nvim: nvim
rules: [{ match: [.txt], with: [nvim] }]
`},
		"shared rule on one line": {"c.png", zed + "d", "apps:\n  loupe: { gui: loupe }\nrules: [{ match: [image/jpeg, image/png], with: [loupe] }]\n", `stderr: ouvrir: cannot edit the configuration: rules is not a block, one rule per item. Add these under apps:
zed:
  title: Zed
  desktop: org.example.Zed

Add a rule, before rule 1 that matches image/png, with zed, loupe
--- file
apps:
  loupe: { gui: loupe }
rules: [{ match: [image/jpeg, image/png], with: [loupe] }]
`},
		"rules without a value": {"a.md", zed + "d", "apps:\n  nvim: nvim\nrules:\n", `stderr: Updated HOME/.config/ouvrir/config.yaml: added zed; zed is the default
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
apps:
  nvim: nvim
  zed:
    title: Zed
    desktop: org.example.Zed
rules:
  - match:
      - text/markdown
    with:
      - zed
`},
		"MIME glob left alone": {"a.md", zed + "o", two + "rules:\n  - match: [text/*]\n    with: [bat]\n\n# the end\n", `stderr: Updated HOME/.config/ouvrir/config.yaml: added zed
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
apps:
  nvim: nvim
  bat: bat
  zed:
    title: Zed
    desktop: org.example.Zed
rules:
  - match: [text/*]
    with: [bat]
  - match:
      - text/markdown
    with:
      - bat
      - zed

# the end
`},
		"shared rule": {"c.png", zed + "d", "apps:\n  loupe: { gui: loupe }\nrules:\n  - match: [.md]\n    with: [loupe]\n\n  # images\n  - match: [image/jpeg, image/png]\n    with: [loupe]\n", `stderr: Updated HOME/.config/ouvrir/config.yaml: added zed; zed is the default
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
apps:
  loupe: { gui: loupe }
  zed:
    title: Zed
    desktop: org.example.Zed
rules:
  - match: [.md]
    with: [loupe]
  - match:
      - image/png
    with:
      - zed
      - loupe

  # images
  - match: [image/jpeg, image/png]
    with: [loupe]
`},
		"glob next to the type": {"a.md", zed + "d", "apps:\n  nvim: nvim\nrules:\n  - match: ['*', text/markdown]\n    with: [nvim]\n", `stderr: Updated HOME/.config/ouvrir/config.yaml: added zed; zed is the default
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
apps:
  nvim: nvim
  zed:
    title: Zed
    desktop: org.example.Zed
rules:
  - match:
      - text/markdown
    with:
      - zed
      - nvim
  - match: ['*', text/markdown]
    with: [nvim]
`},
		"wide dashes": {"a.md", zed + "d", "apps:\n  nvim: nvim\nrules:\n  -   match: [text/*]\n      with: [nvim]\n", `stderr: Updated HOME/.config/ouvrir/config.yaml: added zed; zed is the default
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
apps:
  nvim: nvim
  zed:
    title: Zed
    desktop: org.example.Zed
rules:
  -   match: [text/*]
      with: [nvim]
  - match:
      - text/markdown
    with:
      - zed
`},
		"dash alone": {"a.md", zed + "d", "apps:\n  nvim: nvim\nrules:\n-\n match: [text/*]\n with: [nvim]\n", `stderr: Updated HOME/.config/ouvrir/config.yaml: added zed; zed is the default
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
apps:
  nvim: nvim
  zed:
    title: Zed
    desktop: org.example.Zed
rules:
-
 match: [text/*]
 with: [nvim]
- match:
    - text/markdown
  with:
    - zed
`},
		"comment in a flow list": {"a.md", zed + "d", "apps:\n  nvim: nvim\nrules:\n  - match: [.md]\n    with: [\n      nvim, # editor\n    ]\n", `stderr: ouvrir: cannot edit the configuration: rule 1: the comments in its with list would be lost. Add these under apps:
zed:
  title: Zed
  desktop: org.example.Zed

Set the with of rule 1 to zed, nvim
--- file
apps:
  nvim: nvim
rules:
  - match: [.md]
    with: [
      nvim, # editor
    ]
`},
		"comment before a list": {"a.md", zed + "d", "apps:\n  nvim: nvim\nrules:\n  - match: [.md]\n    with: # the best\n      [nvim]\n", `stderr: ouvrir: cannot edit the configuration: rule 1: the comments in its with list would be lost. Add these under apps:
zed:
  title: Zed
  desktop: org.example.Zed

Set the with of rule 1 to zed, nvim
--- file
apps:
  nvim: nvim
rules:
  - match: [.md]
    with: # the best
      [nvim]
`},
		"not installed first": {"a.md", zed + "d", "apps:\n  gone: no-such-command\n  nvim: nvim\nrules:\n  - match: [.md]\n    with: [gone]\n  - match: [text/*]\n    with: [nvim]\n", `stderr: Updated HOME/.config/ouvrir/config.yaml: added zed; zed is the default
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
apps:
  gone: no-such-command
  nvim: nvim
  zed:
    title: Zed
    desktop: org.example.Zed
rules:
  - match: [.md]
    with: [zed, gone]
  - match: [text/*]
    with: [nvim]
`},
		"by extension": {"g.xyz", "a", "", `stderr: Updated HOME/.config/ouvrir/config.yaml: added zed; zed is the default
--- file
# yaml-language-server: $schema=./config.schema.json

version: 2

rules:
  - match:
      - .xyz
    with:
      - zed
apps:
  zed:
    title: Zed
    desktop: org.example.Zed
`},
		"no type to match": {"LICENSE", "a", "", `stderr: ouvrir: LICENSE: no MIME type nor extension for a rule to match: no rule changed for it
Updated HOME/.config/ouvrir/config.yaml: added zed
--- file
# yaml-language-server: $schema=./config.schema.json

version: 2

apps:
  zed:
    title: Zed
    desktop: org.example.Zed
`},
		"in apps, not in the rules": {"c.png", "/loupe" + enter + "o", "apps: { loupe: { gui: loupe }, gimp: gimp }\nrules:\n  - match: [image/png]\n    with: [gimp]\n", `stderr: Updated HOME/.config/ouvrir/config.yaml: rules changed
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
apps: { loupe: { gui: loupe }, gimp: gimp }
rules:
  - match: [image/png]
    with: [gimp, loupe]
`},
		"d on the default": {"a.md", "d", "apps: { nvim: nvim }\nrules: [{ match: [.md, .txt], with: [nvim] }]\n", `--- file
apps: { nvim: nvim }
rules: [{ match: [.md, .txt], with: [nvim] }]
`},
		"enter on another": {"a.md", zed + enter, "apps: { nvim: nvim }\nrules: [{ match: [.md], with: [nvim] }]\n", `--- file
apps: { nvim: nvim }
rules: [{ match: [.md], with: [nvim] }]
`},
		"escape": {"a.md", esc, "apps: { nvim: nvim }\nrules: [{ match: [.md], with: [nvim] }]\n", `status: 130
--- file
apps: { nvim: nvim }
rules: [{ match: [.md], with: [nvim] }]
`},
		"interrupt": {"a.md", ctrlC, "apps: { nvim: nvim }\nrules: [{ match: [.md], with: [nvim] }]\n", `status: 130
--- file
apps: { nvim: nvim }
rules: [{ match: [.md], with: [nvim] }]
`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMachine(t, viewerTools, viewers)
			m.write(t, "work/g.xyz", "")
			if tt.config != "" {
				m.write(t, configFile, tt.config)
			}
			steps := []step{{wait: "Open with", keys: tt.keys}}
			if tt.keys == "a" { // no type: all the applications are other ones, found on demand
				steps = append(steps, step{wait: "Other Editor", keys: zed + "d"})
			}
			got := m.terminal(t, "pick "+tt.file, false, steps...)
			same(t, "pick", got.report()+"--- file\n"+m.tidy(m.read(t, configFile)), tt.want)
		})
	}
}

// TestPickGroups checks that each list of applications is asked for once, that the files of
// one application open together, and that a choice serves the next groups.
func TestPickGroups(t *testing.T) {
	t.Parallel()
	const config = "version: 2\napps:\n  nvim: nvim\n  bat: bat\n  gimp: { gui: gimp }\nrules:\n  - match: [.md]\n    with: [nvim, bat]\n  - match: [.txt]\n    with: [bat]\n  - match: [image/png]\n    with: [gimp]\n"
	pick := func(t *testing.T, keys ...string) (machine, session) {
		m := newMachine(t, viewerTools, viewers)
		m.write(t, configFile, config)
		m.env["TERMINAL"] = ""
		steps := []step{{wait: "a.md", keys: keys[0]}, {wait: "c.png", keys: keys[1]}, {wait: "e.txt", keys: keys[2]}}
		return m, m.terminal(t, "pick -n a.md c.png b.md e.txt d.png", false, steps...)
	}
	for name, tt := range map[string]struct {
		keys []string
		want string
	}{
		"defaults": {[]string{enter, enter, enter}, `gimp: gimp HOME/work/c.png HOME/work/d.png &
nvim: nvim a.md b.md
bat: bat e.txt
`},
		"one for several": {[]string{down + enter, enter, enter}, `gimp: gimp HOME/work/c.png HOME/work/d.png &
bat: bat a.md b.md e.txt
`},
		"added, then again": {[]string{"/Zed" + enter + "d", "/Zed" + enter + "o", "/Zed" + enter + enter}, `Zed: gio launch HOME/system/applications/org.example.Zed.desktop HOME/work/a.md HOME/work/b.md HOME/work/c.png HOME/work/d.png HOME/work/e.txt &
stderr: Without -n, would update HOME/.config/ouvrir/config.yaml: added zed; zed is the default
`},
		"cancelled on second": {[]string{enter, enter, esc}, "status: 130\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, got := pick(t, tt.keys...)
			same(t, "pick", got.report(), tt.want)
			same(t, "the configuration after a dry run", m.read(t, configFile), config)
		})
	}
}

// TestPickFilterKeepsCurrent checks that the filter leaves the cursor on its application.
func TestPickFilterKeepsCurrent(t *testing.T) {
	t.Parallel()
	m := newMachine(t, viewerTools, viewers)
	m.write(t, configFile, "apps: { edit: nvim, page: bat }\nrules: [{ match: [.md], with: [edit, page] }]\n")
	got := m.terminal(t, "pick -n a.md", false, step{wait: "esc cancel", keys: "G/e" + enter + enter}) // all four names have an e
	same(t, "pick", got.report(), "Zed: gio launch HOME/system/applications/org.example.Zed.desktop HOME/work/a.md &\n")
}

// TestPickChangedSince checks that a configuration edited during the pick keeps the edit: the
// file opens, and ouvrir says that it saved nothing.
func TestPickChangedSince(t *testing.T) {
	t.Parallel()
	m := newMachine(t, viewerTools, viewers)
	m.write(t, configFile, "apps:\n  nvim: nvim\n  bat: bat\nrules:\n  - match: [.md]\n    with: [nvim]\n")
	const edited = "apps:\n  nvim: nvim\n  bat: bat\nrules:\n  - match: [.md]\n    with: [nvim, bat]\n"
	got := m.terminal(t, "pick a.md", false, step{wait: "Open with", keys: "/Zed" + enter + "d", do: func() { m.write(t, configFile, edited) }})
	same(t, "pick", got.report(), "stderr: ouvrir: the rules of the configuration changed since ouvrir read them: nothing written, run it again\n")
	same(t, "the configuration", m.read(t, configFile), edited)
}

// TestTerminated checks that SIGTERM is no answer: nothing opens, and nothing is saved.
func TestTerminated(t *testing.T) {
	const config = "apps:\n  nvim: nvim\n  loupe: { gui: loupe }\nrules:\n  - match: [.md]\n    with: [nvim]\n"
	add := step{wait: "enter save", keys: ctrlA}
	for name, tt := range map[string]struct {
		command string
		steps   []step
	}{
		"pick":               {"pick -n a.md", []step{{wait: "esc cancel", signal: syscall.SIGTERM}}},
		"pick without a row": {"pick -n a.md", []step{{wait: "esc cancel", keys: "/none"}, {wait: "0 of", signal: syscall.SIGTERM}}},
		"scan":               {"scan", []step{add, {wait: "[✓]", signal: syscall.SIGTERM}}},
		"scan, confirmation": {"scan", []step{add, {wait: "[✓]", keys: "/image" + enter + " " + enter}, {wait: "No keeps", signal: syscall.SIGTERM}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMachine(t, viewerTools, viewers)
			m.write(t, configFile, config)
			got := m.terminal(t, tt.command, false, tt.steps...)
			same(t, tt.command, got.report(), "status: 130\n")
			same(t, "the configuration", m.read(t, configFile), config)
		})
	}
}

// TestPickScreen checks what the pick shows, and the keys that change it.
func TestPickScreen(t *testing.T) {
	const config = "apps:\n  nvim: nvim\n  bat: { cmd: bat, args: [--paging=always] }\nrules:\n  - match: [.md]\n    with: [nvim, bat]\n"
	for name, tt := range map[string]struct {
		config string
		steps  []step
		want   []string
		absent []string
	}{
		"list": {
			config,
			[]step{{wait: "esc cancel", keys: esc}},
			[]string{"a.md", "4 of 4 applications", "not in config", "i show app IDs", "a show the other applications", "d open, make it the default"},
			[]string{"[ ]", "App ID", "Hidden", "Settings"},
		},
		"keys of the scan do nothing": {config, []step{{wait: "esc cancel", keys: " xsz" + ctrlA + enter}}, []string{"Open with"}, []string{"selected"}},
		"app IDs":                     {config, []step{{wait: "esc cancel", keys: "i"}, {wait: "org.example.Zed", keys: esc}}, []string{"App ID"}, nil},
		"other applications": {
			config,
			[]step{{wait: "esc cancel", keys: "a"}, {wait: "Other Editor", keys: "a"}, {wait: "show", keys: esc}},
			[]string{"other type", "Image Viewer"},
			[]string{"Settings", "Hidden"},
		},
		"filter without a match": {config, []step{{wait: "esc cancel", keys: "/none" + enter + enter + ctrlC}}, []string{"Open with"}, nil},
		"keys that move":         {config, []step{{wait: "esc cancel", keys: "G"}, {wait: "add to the configuration", keys: "jgk" + down + "\x1b[A\x1b[6~\x1b[5~\x1b[H\x1b[F" + enter}}, []string{"add to the configuration"}, nil},
		"without suggestions":    {config + "settings: { pick: { suggestions: false } }\n", []step{{wait: "esc cancel", keys: "a" + esc}}, []string{"3 of 3 applications"}, []string{"a show", "Zed"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMachine(t, viewerTools, viewers)
			m.write(t, configFile, tt.config)
			got := m.terminal(t, "pick a.md", false, tt.steps...)
			for _, want := range tt.want {
				if !strings.Contains(got.screen, want) {
					t.Errorf("the screen lacks %q:\n%q", want, got.screen)
				}
			}
			for _, absent := range tt.absent {
				if strings.Contains(got.screen, absent) {
					t.Errorf("the screen has %q:\n%q", absent, got.screen)
				}
			}
			if closed := strings.HasSuffix(tt.steps[len(tt.steps)-1].keys, enter); !closed && got.status != 130 {
				t.Errorf("status = %d, want 130: %s", got.status, got.stderr)
			}
			same(t, "the configuration", m.read(t, configFile), tt.config)
		})
	}
}

// TestPickFits checks that a long list and many files fit in the window: 30 lines.
func TestPickFits(t *testing.T) {
	t.Parallel()
	m := newMachine(t, "nvim", nil)
	var apps, names strings.Builder
	for index := range 60 {
		fmt.Fprintf(&apps, "  app%d: nvim\n", index)
		fmt.Fprintf(&names, "app%d, ", index)
	}
	m.write(t, configFile, "apps:\n"+apps.String()+"rules: [{ match: ['*'], with: ["+names.String()+"] }]\n")
	got := m.terminal(t, "pick 1 2 3 4 5 6 7", false, step{wait: "esc cancel", keys: esc})
	list, _, _ := strings.Cut(got.screen, "esc cancel")
	if lines := strings.Count(list, "\n") + 1; lines > 30 || !strings.Contains(list, "… 2 more") {
		t.Errorf("the pick takes %d lines of 30, and must show 5 files of 7:\n%s", lines, list)
	}
}

// luminance is the relative luminance of a color, from 0 to 255, as WCAG defines it.
func luminance(color [3]float64) float64 {
	linear := func(value float64) float64 {
		value /= 255
		if value > 0.04045 {
			return math.Pow((value+0.055)/1.055, 2.4)
		}
		return value / 12.92
	}
	return 0.2126*linear(color[0]) + 0.7152*linear(color[1]) + 0.0722*linear(color[2])
}

func contrast(a, b [3]float64) float64 {
	x, y := luminance(a), luminance(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

// TestCurrentLine checks the contrast of the current line, as WCAG measures it: visible on
// the background of the terminal, with text still readable.
func TestCurrentLine(t *testing.T) {
	background := regexp.MustCompile(`48;2;(\d+);(\d+);(\d+)`)
	for name, tt := range map[string]struct{ terminal, text [3]float64 }{
		"black":      {[3]float64{0, 0, 0}, [3]float64{0xcc, 0xcc, 0xcc}},
		"slate":      {[3]float64{0x30, 0x36, 0x3d}, [3]float64{0xe6, 0xed, 0xf3}}, // a fixed #313244 did not show
		"catppuccin": {[3]float64{0x1e, 0x1e, 0x2e}, [3]float64{0xcd, 0xd6, 0xf4}},
		"white":      {[3]float64{255, 255, 255}, [3]float64{0x1a, 0x1a, 0x1a}},
		"light":      {[3]float64{0xf5, 0xfc, 0xfd}, [3]float64{0x1a, 0x1a, 0x1a}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMachine(t, viewerTools, viewers)
			delete(m.env, "NO_COLOR")
			m.background = fmt.Sprintf("%02x/%02x/%02x", int(tt.terminal[0]), int(tt.terminal[1]), int(tt.terminal[2]))
			got := m.terminal(t, "pick a.md", false, step{wait: "esc cancel", keys: esc})
			found := background.FindStringSubmatch(got.raw)
			if found == nil {
				t.Fatalf("no background on the current line: %q", got.raw)
			}
			var line [3]float64
			for index := range line {
				line[index], _ = strconv.ParseFloat(found[index+1], 64)
			}
			if ratio := contrast(line, tt.terminal); ratio < 1.3 || ratio > 2 {
				t.Errorf("contrast with the background = %.2f, want 1.3 to 2", ratio)
			}
			if ratio := contrast(line, tt.text); ratio < 4.5 {
				t.Errorf("contrast with the text = %.2f, want 4.5 or more", ratio)
			}
		})
	}
}
