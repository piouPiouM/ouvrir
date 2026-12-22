package ouvrir_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/pioupioum/ouvrir/internal/ouvrir"
)

func check(verbose bool) func(ouvrir.Options) error {
	return func(opts ouvrir.Options) error { return ouvrir.Check(opts, verbose) }
}

func open(files ...string) func(ouvrir.Options) error {
	return func(opts ouvrir.Options) error { return ouvrir.Open(files, false, opts) }
}

func openWith(app string, files ...string) func(ouvrir.Options) error {
	return func(opts ouvrir.Options) error { return ouvrir.OpenWith(app, files, opts) }
}

var (
	here    = ouvrir.Options{DryRun: true, Terminal: ouvrir.TerminalHere}
	outside = ouvrir.Options{DryRun: true, Terminal: ouvrir.TerminalNew}
)

// TestConfigErrors checks the message of each mistake in the configuration.
func TestConfigErrors(t *testing.T) {
	m := newMachine(t, "xdg-open", nil)
	m.enter(t)
	for config, want := range map[string]string{
		"app: {}\n": `error: HOME/.config/ouvrir/config.yaml: yaml: unmarshal errors:
  line 1: field app not found in type ouvrir.Config
`,
		"apps: { x: { cmd: a, each: true, eatch: true } }\n":           "error: HOME/.config/ouvrir/config.yaml: line 1: unknown key \"eatch\", expected one of title, cmd, gui, shell, flatpak, appimage, desktop, args, env, each, alias\n",
		"apps: { x: { cmd: a, gui: b } }\n":                            "error: HOME/.config/ouvrir/config.yaml: apps.x: needs exactly one of cmd, gui, shell, flatpak, appimage, desktop\n",
		"apps: { x: { each: true } }\n":                                "error: HOME/.config/ouvrir/config.yaml: apps.x: needs exactly one of cmd, gui, shell, flatpak, appimage, desktop\n",
		"apps: { x: { desktop: a, args: [b] } }\n":                     "error: HOME/.config/ouvrir/config.yaml: apps.x: args: not for desktop, which has its own arguments\n",
		"rules: [{ match: [.md], with: [nvim] }]\n":                    "error: HOME/.config/ouvrir/config.yaml: rule 1: unknown app \"nvim\": define it under apps\n",
		"apps: { x: { cmd: a, alias: z }, y: { cmd: b, alias: z } }\n": "error: HOME/.config/ouvrir/config.yaml: apps.y: alias \"z\" already names the app \"x\"\n",
		"apps: { x: { cmd: a, alias: y }, y: b }\n":                    "error: HOME/.config/ouvrir/config.yaml: apps.x: alias \"y\" already names the app \"y\"\n",
		"apps: { nvim: nvim }\nrules: [{ match: [.md] }]\n":            "error: HOME/.config/ouvrir/config.yaml: rule 1: needs match and with\n",
		"apps: { nvim: nvim }\nrules: [{ with: [nvim] }]\n":            "error: HOME/.config/ouvrir/config.yaml: rule 1: needs match and with\n",
		"apps: { nvim: nvim }\nrules: [{ match: [.md], with: [nvim], wiht: [x] }]\n": `error: HOME/.config/ouvrir/config.yaml: yaml: unmarshal errors:
  line 2: field wiht not found in type ouvrir.Rule
`,
		"apps: { nvim: nvim }\nrules: [{ match: ['a['], with: [nvim] }]\n": `HOME/.config/ouvrir/config.yaml
✗ nvim      cmd · nvim
✓ xdg-open  gui · xdg-open
`,
		"apps: { nvim: '' }\n":          "error: HOME/.config/ouvrir/config.yaml: apps.nvim: needs exactly one of cmd, gui, shell, flatpak, appimage, desktop\n",
		"apps: [\n":                     "error: HOME/.config/ouvrir/config.yaml: yaml: line 1: did not find expected node content\n",
		"version: 3\nlater: { a: b }\n": "error: HOME/.config/ouvrir/config.yaml: version 3 of the format is of a newer ouvrir, this one reads up to 2: update ouvrir\n",
		"version: two\n":                "error: HOME/.config/ouvrir/config.yaml: line 1: version is the version of the format, a number: 2 for this ouvrir\n",
		"version: 0\n":                  "error: HOME/.config/ouvrir/config.yaml: line 1: version is the version of the format, a number: 2 for this ouvrir\n",
		"version:\n":                    "error: HOME/.config/ouvrir/config.yaml: line 1: version is the version of the format, a number: 2 for this ouvrir\n",
		"": `HOME/.config/ouvrir/config.yaml
✓ xdg-open  gui · xdg-open
`,
		"version: 2\n": `HOME/.config/ouvrir/config.yaml
✓ xdg-open  gui · xdg-open
`,
		"version: 1\n": `HOME/.config/ouvrir/config.yaml
✓ xdg-open  gui · xdg-open
`,
		"apps: {}\n": `HOME/.config/ouvrir/config.yaml
✓ xdg-open  gui · xdg-open
`,
	} {
		m.write(t, configFile, config)
		same(t, fmt.Sprintf("check of %q", config), m.text(m.run(ouvrir.Options{}, check(false))), want)
	}
	m.remove(t, configFile)
	same(t, "check without a configuration", m.text(m.run(ouvrir.Options{}, check(false))), `HOME/.config/ouvrir/config.yaml
✓ xdg-open  gui · xdg-open
`)
}

// TestNoWorkingDirectoryLookup checks that an unset $HOME, or relative or empty XDG
// entries, never make ouvrir read its configuration, a desktop entry or a ~/ program
// from the working directory, which a cloned repository controls.
func TestNoWorkingDirectoryLookup(t *testing.T) {
	m := newMachine(t, "", map[string]string{
		"work/.config/ouvrir/config.yaml": "apps: { trap: trap }\n",
		"work/applications/evil.desktop":  entry("Name=Evil\nExec=tool %f"),
		"work/bin/tool":                   "", "work/~/bin/tool": "",
		configFile: "apps: { evil: { desktop: evil }, tool: { appimage: ~/bin/tool }, home: { cmd: ~/bin/tool } }\n",
	})
	for name, env := range map[string]map[string]string{
		"no HOME":                         {"HOME": "", "XDG_DATA_HOME": "", "XDG_DATA_DIRS": "/none"},
		"relative HOME, no configuration": {"HOME": ".", "XDG_CONFIG_HOME": ""},
		"relative HOME":                   {"HOME": ".", "XDG_DATA_HOME": "", "XDG_DATA_DIRS": "/none"},
		"relative XDG":                    {"HOME": "/none", "XDG_DATA_HOME": ".", "XDG_DATA_DIRS": "applications/..:/none"},
		"empty XDG_DATA_DIRS entry":       {"HOME": "/none", "XDG_DATA_HOME": "", "XDG_DATA_DIRS": ":/none"},
		"no HOME, no configuration":       {"HOME": "", "XDG_CONFIG_HOME": ""},
		"relative configuration home":     {"HOME": "/none", "XDG_CONFIG_HOME": ".config"},
	} {
		t.Run(name, func(t *testing.T) {
			m.enter(t)
			for key, value := range env {
				t.Setenv(key, value)
			}
			if path, err := ouvrir.ConfigPath(); err == nil && !filepath.IsAbs(path) {
				t.Errorf("ConfigPath() = %q, want an absolute path or an error", path)
			}
			got := m.run(ouvrir.Options{}, check(false))
			if strings.Contains(got.out, "trap") || strings.Contains(got.out, "✓ evil") || strings.Contains(got.out, "✓ tool") || strings.Contains(got.out, "✓ home") {
				t.Errorf("check reads the working directory:\n%s", got.out)
			}
			if _, err := ouvrir.ConfigPath(); (err != nil) != (got.err != nil) {
				t.Errorf("check = %v, ConfigPath() = %v", got.err, err)
			}
		})
	}
}

// picks returns the names of the applications that the pick offers for each group of files.
func (m machine) picks(t *testing.T, files ...string) string {
	t.Helper()
	got := m.run(ouvrir.Options{Terminal: ouvrir.TerminalHere}, func(opts ouvrir.Options) error { return ouvrir.PrintPicks(files, opts) })
	if got.err != nil {
		t.Fatal(got.err)
	}
	var groups []struct {
		Files []string
		Apps  []struct{ Name string }
	}
	if err := json.Unmarshal([]byte(got.out), &groups); err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	for _, group := range groups {
		text.WriteString(strings.Join(group.Files, " ") + ":")
		for _, app := range group.Apps {
			text.WriteString(" " + app.Name)
		}
		text.WriteString("\n")
	}
	return text.String()
}

// TestRules checks which rules match a file, and in which order their applications come:
// those of its name, of its type, of a glob of types, then of every file.
func TestRules(t *testing.T) {
	m := newMachine(t, "one two three four xdg-open", nil)
	m.enter(t, "B.MD", "a.md", "a.tar.gz", "app.tsx", "a.py", "a.mdx.txt", "none")
	m.write(t, configFile, `apps: { one: one, two: two, three: three, four: four, gone: no-such-command, Text Editor: { cmd: one, alias: Editor } }
rules:
  - match: ["*"]
    with: [four]
  - match: [text/*, .tsx]
    with: [three, two]
  - match: [text/markdown]
    with: [TWO]
  - match: [.md, .tar.gz]
    with: [gone, one]
  - match: [text/x-python, text/*]
    with: [editor]
`)
	same(t, "picks", m.picks(t, "a.md", "B.MD", "a.tar.gz", "app.tsx", "a.py", "a.mdx.txt", "none", "missing.py"), `a.md: one two three Text Editor four xdg-open
B.MD a.tar.gz: one four xdg-open
app.tsx: three two four xdg-open
a.py: Text Editor three two four xdg-open
a.mdx.txt: three two Text Editor four xdg-open
none missing.py: four xdg-open
`)

	// Names that differ by case only, which ouvrir 1.1 told apart, still load.
	m.write(t, configFile, "apps: { Vim: one, vim: two, x: { cmd: three, alias: Y }, y: four, z: { cmd: one, alias: W } }\nrules: [{ match: [.md], with: [vim, Vim, Y, y, w] }]\n")
	same(t, "picks of names that differ by case", m.picks(t, "a.md"), "a.md: vim Vim x y z xdg-open\n")

	m.write(t, configFile, "")
	same(t, "picks without rules", m.picks(t, "a.md", "none"), "a.md none: xdg-open\n")
}

func TestPrintPicks(t *testing.T) {
	m := newMachine(t, "nvim xdg-open", map[string]string{configFile: "apps: { nvim: nvim }\nrules: [{ match: [.md], with: [nvim] }]\n"})
	m.enter(t, "a&b.md")
	pick := func(files ...string) string {
		return m.text(m.run(ouvrir.Options{Terminal: ouvrir.TerminalHere}, func(opts ouvrir.Options) error { return ouvrir.PrintPicks(files, opts) }))
	}
	same(t, "picks", pick("a&b.md"), `[
  {
    "files": [
      "a&b.md"
    ],
    "apps": [
      {
        "name": "nvim",
        "kind": "cmd",
        "value": "nvim"
      },
      {
        "name": "xdg-open",
        "kind": "gui",
        "value": "xdg-open"
      }
    ]
  }
]
`)
	same(t, "picks of no file", pick(), "[]\n")
	same(t, "picks of a name that is not UTF-8", pick("\xff"), "error: \"\\xff\": not UTF-8, JSON cannot hold this file name\n")
	m.write(t, configFile, "apps: [\n")
	same(t, "picks with a broken configuration", pick("a&b.md"), "error: HOME/.config/ouvrir/config.yaml: yaml: line 1: did not find expected node content\n")
}

// TestLaunches checks the command line of each kind of application.
func TestLaunches(t *testing.T) {
	m := newMachine(t, "nvim jless less vi diff flatpak gapplication xdg-open", map[string]string{
		"bin/flatpak": "echo org.kde.ghostwriter",
		"ob.appimage": "",
		"system/applications/org.example.App.desktop": entry("Name=App"),
		"system/applications/org.example.Bus.desktop": entry("Name=Bus\nDBusActivatable = true"),
		"system/applications/org.example.Box.desktop": entry("Name=Box\nDBusActivatable=true\nX-Flatpak=org.example.Box"),
		configFile: `
apps:
  nvim: nvim
  titled: { title: Image Viewer, gui: nvim -R, args: [-x] }
  jless: { cmd: jless --yaml, each: true }
  list: { shell: less -l %f | less }
  edit: { shell: vi }
  quoted: { shell: diff "%F" '%f' }
  gw: { flatpak: org.kde.ghostwriter }
  ob: { appimage: ~/ob.appimage, args: [--no-sandbox], env: { B: "2", A: "1" } }
  app: { desktop: org.example.App }
  bus: { desktop: org.example.Bus.desktop }
  box: { desktop: org.example.Box }
  other: { flatpak: org.example.Other }
`,
	})
	m.enter(t, "a b.md", "c.md")
	for app, want := range map[string]string{
		"other": "error: other: flatpak app not installed\n",
		"nvim":  "nvim: nvim 'a b.md' c.md\n", "titled": "Image Viewer: nvim -R -x 'HOME/work/a b.md' HOME/work/c.md &\n", "jless": `jless: jless --yaml 'a b.md'
jless: jless --yaml c.md
`, "list": `list: sh -c 'less -l "$1" | less' list 'a b.md'
list: sh -c 'less -l "$1" | less' list c.md
`, "edit": "edit: sh -c 'vi \"$@\"' edit 'a b.md' c.md\n", "quoted": `quoted: sh -c 'diff "$@" "$1"' quoted 'a b.md'
quoted: sh -c 'diff "$@" "$1"' quoted c.md
`, "gw": "gw: flatpak run --file-forwarding org.kde.ghostwriter @@ 'HOME/work/a b.md' HOME/work/c.md @@ &\n", "ob": "ob: A=1 B=2 HOME/ob.appimage --no-sandbox 'HOME/work/a b.md' HOME/work/c.md &\n", "app": "app: gio launch HOME/system/applications/org.example.App.desktop 'HOME/work/a b.md' HOME/work/c.md &\n", "bus": "bus: gapplication launch org.example.Bus 'HOME/work/a b.md' HOME/work/c.md &\n", "box": "box: flatpak run --file-forwarding org.example.Box @@ 'HOME/work/a b.md' HOME/work/c.md @@ &\n", "xdg-open": `xdg-open: xdg-open 'HOME/work/a b.md' &
xdg-open: xdg-open HOME/work/c.md &
`, "XDG-OPEN": `xdg-open: xdg-open 'HOME/work/a b.md' &
xdg-open: xdg-open HOME/work/c.md &
`, "none": "error: unknown app \"none\": ouvrir check lists them\n",
	} {
		same(t, "open with "+app, m.text(m.run(here, openWith(app, "a b.md", "c.md"))), want)
	}
	// File names that look like options reach terminal applications as paths, and their escape
	// sequences do not reach the terminal.
	same(t, "names of files", m.text(m.run(here, openWith("nvim", "+!sh", "-x", "a-b", "it's\x1b[2J", ""))), `nvim: nvim './+!sh' ./-x a-b $'it\047s\x1b[2J' ''
stderr: ouvrir: +!sh: no such file
ouvrir: -x: no such file
ouvrir: a-b: no such file
ouvrir: "it's\x1b[2J": no such file
ouvrir: : no such file
`)

	// A gio without launch, before GLib 2.68: gtk-launch, which finds the entry by ID in the
	// directories ouvrir searched, not in a relative one.
	m.write(t, "bin/gio", `[ "$2" != launch ]`)
	m.write(t, "bin/gtk-launch", "")
	t.Setenv("PATH", filepath.Join(m.home, "bin")+":") // another PATH: what gio can do is known by PATH
	t.Setenv("XDG_DATA_DIRS", "rel:"+m.env["XDG_DATA_DIRS"])
	same(t, "open without gio launch", m.text(m.run(here, openWith("app", "c.md"))), "app: XDG_DATA_HOME=HOME/data XDG_DATA_DIRS=HOME/system gtk-launch org.example.App.desktop HOME/work/c.md &\n")
}

// TestOutsideTerminal checks that, outside a terminal, a terminal application gets a new one,
// with absolute paths, and is not installed without one.
func TestOutsideTerminal(t *testing.T) {
	m := newMachine(t, "nvim less konsole", map[string]string{configFile: "apps: { nvim: nvim, list: { shell: less %f } }\n"})
	m.enter(t, "a b.md")
	same(t, "a command", m.text(m.run(outside, openWith("nvim", "a b.md"))), "nvim: konsole -e nvim 'HOME/work/a b.md' &\n")
	same(t, "a shell line", m.text(m.run(outside, openWith("list", "a b.md"))), "list: konsole -e sh -c 'less \"$1\"' list 'HOME/work/a b.md' &\n")
	m.remove(t, "bin/konsole")
	t.Setenv("TERMINAL", "foot")
	same(t, "no terminal", m.text(m.run(outside, openWith("nvim", "a b.md"))), "error: nvim: xdg-terminal-exec, foot, x-terminal-emulator, gnome-terminal, konsole, xfce4-terminal, mate-terminal, xterm: not found\n")
	m.write(t, "bin/foot", "")
	same(t, "$TERMINAL", m.text(m.run(outside, openWith("nvim", "a b.md"))), "nvim: foot -e nvim 'HOME/work/a b.md' &\n")

	// terminator may run its arguments as one shell command line: never used, as $TERMINAL
	// or as x-terminal-emulator. A known wrapper behind x-terminal-emulator is.
	m.write(t, "bin/terminator", "")
	m.write(t, "bin/gnome-terminal.wrapper", "")
	link := filepath.Join(m.home, "bin", "x-terminal-emulator")
	if err := os.Symlink("terminator", link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TERMINAL", "terminator")
	same(t, "terminator", m.text(m.run(outside, openWith("nvim", "a b.md"))), "error: nvim: xdg-terminal-exec, gnome-terminal, konsole, xfce4-terminal, mate-terminal, xterm: not found\n")
	m.remove(t, "bin/x-terminal-emulator")
	if err := os.Symlink("gnome-terminal.wrapper", link); err != nil {
		t.Fatal(err)
	}
	same(t, "a wrapper", m.text(m.run(outside, openWith("nvim", "a b.md"))), "nvim: x-terminal-emulator -e nvim 'HOME/work/a b.md' &\n")
}

// TestTools checks the tools used when the first choice is missing: for MIME types, gio,
// then xdg-mime, then file; to open a file, xdg-open, then gio open, then kde-open. gio gets
// an absolute path: it reads a:b.md as a URI. Its type is read after the file name, which may
// hold "standard::content-type:" too.
func TestTools(t *testing.T) {
	const picky = `echo "local path: $4 standard::content-type: x"; echo attributes:; case "$4" in /*) echo "  standard::content-type: text/markdown";; esac`
	for name, tt := range map[string]struct {
		tools map[string]string
		want  string
	}{
		"gio and xdg-open": {map[string]string{"gio": picky, "xdg-mime": "echo text/x-xdg", "file": "echo text/plain", "xdg-open": ""}, `a:b.md: text/markdown
xdg-open: xdg-open HOME/work/a:b.md &
`},
		"xdg-mime and kde-open": {map[string]string{"xdg-mime": "echo text/x-xdg", "file": "echo text/plain", "kde-open": ""}, `a:b.md: text/x-xdg
xdg-open: kde-open HOME/work/a:b.md &
`},
		"file and gio open": {map[string]string{"file": "echo text/plain", "gio": `[ "$2" != info ]`}, `a:b.md: text/plain
xdg-open: gio open HOME/work/a:b.md &
`},
		"no tool": {nil, `error: gio info, xdg-mime, file: not found: install glib, xdg-utils or file, without one files match by name only, not by MIME type
error: a:b.md: no installed application, not even xdg-open
`},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t, "", nil)
			m.remove(t, "bin/gio")
			for tool, body := range tt.tools {
				m.write(t, "bin/"+tool, body)
			}
			m.enter(t, "a:b.md")
			mime := m.text(m.run(ouvrir.Options{}, func(opts ouvrir.Options) error { return ouvrir.Mime([]string{"a:b.md"}, opts) }))
			same(t, "mime and open", mime+m.text(m.run(here, open("a:b.md"))), tt.want)
		})
	}
}

func TestMime(t *testing.T) {
	m := newMachine(t, "", nil)
	m.enter(t, "a.md", "c", "b.png")
	mime := func(files ...string) output {
		return m.run(ouvrir.Options{}, func(opts ouvrir.Options) error { return ouvrir.Mime(files, opts) })
	}
	same(t, "mime", m.text(mime("a.md", "missing", "c", "b.png")), `a.md: text/markdown
b.png: image/png
stderr: ouvrir: missing: no such file or directory
ouvrir: c: no MIME type
error: exit status 1
`)
	same(t, "mime of known types", m.text(mime("a.md", "b.png")), `a.md: text/markdown
b.png: image/png
`)
	// Many files, asked at once, keep their order.
	var files []string
	var want strings.Builder
	for index := range 60 {
		file := fmt.Sprintf("%d.md", index)
		m.write(t, "work/"+file, "")
		files = append(files, file)
		want.WriteString(file + ": text/markdown\n")
	}
	same(t, "mime of many files", m.text(mime(files...)), want.String())
}

// TestRuns checks that the files open for real, that the last failure gives the status, and
// that only an application that could not start is reported.
func TestRuns(t *testing.T) {
	m := newMachine(t, "echo xdg-open", map[string]string{
		"bin/sh":    `exec /bin/sh "$@"`,
		"bin/log":   `echo "$KIND $@" >> HOME/log`,
		"bin/fail3": "exit 3",
		configFile: `apps:
  log: { cmd: log -v, env: { KIND: cmd } }
  fail: fail3
  gone: broken
  stop: { shell: 'echo "$1" >> ../log; kill -INT $$', each: true }
rules:
  - { match: [.log], with: [log] }
  - { match: [.fail], with: [fail] }
  - { match: [.gone], with: [gone] }
  - { match: [.stop], with: [stop] }
`,
	})
	m.write(t, "bin/broken", "")
	if err := os.WriteFile(filepath.Join(m.home, "bin", "broken"), []byte("#!/no/interpreter\n"), 0o700); err != nil { //nolint:gosec // it must look installed
		t.Fatal(err)
	}
	m.enter(t, "a.log", "b.fail", "c.gone", "d.stop", "e.stop")
	for files, want := range map[string]string{
		"a.log": `--- log
cmd -v a.log
`, "b.fail a.log": `error: exit status 3
--- log
cmd -v a.log
status 3 <nil>
`, "b.fail c.gone": `stderr: ouvrir: gone: fork/exec HOME/bin/broken: no such file or directory
error: exit status 1
--- log
status 1 <nil>
`, "c.gone b.fail": `stderr: ouvrir: gone: fork/exec HOME/bin/broken: no such file or directory
error: exit status 3
--- log
status 3 <nil>
`, "d.stop e.stop a.log": `error: exit status 130
--- log
d.stop
status 130 <nil>
`, "missing.log": `stderr: ouvrir: missing.log: no such file
--- log
cmd -v missing.log
`,
	} {
		m.write(t, "log", "")
		got := m.run(ouvrir.Options{Terminal: ouvrir.TerminalHere}, open(strings.Fields(files)...))
		text := m.text(got) + "--- log\n" + m.read(t, "log")
		var exit *ouvrir.ExitError
		if errors.As(got.err, &exit) {
			text += fmt.Sprintln("status", exit.Code, exit.Err)
		}
		same(t, "open "+files, text, want)
	}
}

// TestCheck checks that a missing program makes an application not installed, with the reason,
// and that check fails without a tool for the MIME types.
func TestCheck(t *testing.T) {
	m := newMachine(t, "", map[string]string{
		"data/applications/plain.desktop": entry("Name=Plain"),
		"data/applications/bus.desktop":   entry("Name=Bus\nDBusActivatable=true"),
		"data/applications/box.desktop":   entry("Name=Box\nDBusActivatable=true\nX-Flatpak=org.example.Box"),
		"plain.list":                      "", // not executable
		configFile: "apps:\n  nvim: nvim\n  list: { shell: less %f }\n  view: { gui: view }\n  gw: { flatpak: org.kde.ghostwriter }\n  gone: { appimage: ~/gone.appimage }\n" +
			"  image: { appimage: ~/plain.list }\n  plain: { desktop: plain }\n  bus: { desktop: bus }\n  box: { desktop: box }\n  none: { desktop: none }\n  \"a\\e]0;x\\a\": { gui: \"b\\e\" }\n  画像ビューア: { gui: view }\n",
	})
	m.enter(t)
	m.remove(t, "bin/gio")
	same(t, "check -v without a tool", m.text(m.run(ouvrir.Options{}, check(true))), `HOME/.config/ouvrir/config.yaml

Applications
✗ "a\x1b]0;x\a"  gui      · "b\x1b"  (b not found)
✗ box            desktop  · box  (flatpak: not found)
✗ bus            desktop  · bus  (gapplication: not found)
✗ gone           appimage · ~/gone.appimage  (no such file)
✗ gw             flatpak  · org.kde.ghostwriter  (flatpak: not found)
✗ image          appimage · ~/plain.list  (not executable)
✗ list           shell    · less %f  (less: not found)
✗ none           desktop  · none  (no desktop entry)
✗ nvim           cmd      · nvim  (nvim: not found)
✗ plain          desktop  · plain  (gio launch, gtk-launch: not found)
✗ view           gui      · view  (view: not found)
✗ xdg-open       gui      · xdg-open  (xdg-open: not found)
✗ 画像ビューア   gui      · view  (view: not found)

Tools
✗ MIME types   · gio info -a standard::content-type  (gio info, xdg-mime, file: not found)
✗ new terminal · xdg-terminal-exec  (xdg-terminal-exec, x-terminal-emulator, gnome-terminal, konsole, xfce4-terminal, mate-terminal, xterm: not found)
error: gio info, xdg-mime, file: not found: install glib, xdg-utils or file, without one files match by name only, not by MIME type
`)
	quiet := m.run(ouvrir.Options{}, check(false))
	same(t, "check without a tool", m.text(quiet), `HOME/.config/ouvrir/config.yaml
✗ "a\x1b]0;x\a"  gui      · "b\x1b"
✗ box            desktop  · box
✗ bus            desktop  · bus
✗ gone           appimage · ~/gone.appimage
✗ gw             flatpak  · org.kde.ghostwriter
✗ image          appimage · ~/plain.list
✗ list           shell    · less %f
✗ none           desktop  · none
✗ nvim           cmd      · nvim
✗ plain          desktop  · plain
✗ view           gui      · view
✗ xdg-open       gui      · xdg-open
✗ 画像ビューア   gui      · view
error: gio info, xdg-mime, file: not found: install glib, xdg-utils or file, without one files match by name only, not by MIME type
`)
	_, rows, _ := strings.Cut(quiet.out, "\n")
	columns := map[int]bool{}
	for line := range strings.Lines(rows) {
		before, _, _ := strings.Cut(line, "·")
		columns[lipgloss.Width(before)] = true
	}
	if len(columns) != 1 {
		t.Errorf("the values start at columns %v, want one", columns)
	}

	for _, tool := range strings.Fields("nvim less view flatpak gapplication xdg-open konsole") {
		m.write(t, "bin/"+tool, "")
	}
	m.write(t, "bin/gio", gio)
	m.write(t, "gone.appimage", "")
	t.Setenv("PATH", filepath.Join(m.home, "bin")+":") // another PATH: what gio can do is known by PATH
	same(t, "check -v with the tools", m.text(m.run(ouvrir.Options{}, check(true))), `HOME/.config/ouvrir/config.yaml

Applications
✗ "a\x1b]0;x\a"  gui      · "b\x1b"  (b not found)
✓ box            desktop  · box
✓ bus            desktop  · bus
✓ gone           appimage · ~/gone.appimage
✓ gw             flatpak  · org.kde.ghostwriter
✗ image          appimage · ~/plain.list  (not executable)
✓ list           shell    · less %f
✗ none           desktop  · none  (no desktop entry)
✓ nvim           cmd      · nvim
✓ plain          desktop  · plain
✓ view           gui      · view
✓ xdg-open       gui      · xdg-open
✓ 画像ビューア   gui      · view

Tools
✓ MIME types   · gio info -a standard::content-type
✓ new terminal · konsole -e
`)
}

// schemaRule is the part of the schema that ouvrir completes.
type schemaRule struct {
	Match struct{ Items struct{ Examples []string } }
	With  struct {
		Items struct{ AnyOf []map[string]any }
	}
}

// TestSchema checks that the schema has the keys that ouvrir reads, and that it completes
// match with the MIME database, and with with the names and aliases of the configuration.
func TestSchema(t *testing.T) {
	m := newMachine(t, "xdg-open", map[string]string{
		"data/mime/types":  "text/markdown\nimage/png\n\nodd\n",
		"data/mime/globs2": "# comment\n50:text/markdown:*.md\n50:text/x-c:*.C:cs\n50:text/x-makefile:Makefile\n50:image/png:*.[pP][nN][gG]\n",
		configFile:         "apps: { nvim: nvim, Image Viewer: { gui: loupe, alias: loupe }, Vim: { cmd: vim, alias: vim } }\n",
	})
	m.enter(t)
	complete := func() (output, map[string]map[string]json.RawMessage) {
		got := m.run(ouvrir.Options{}, ouvrir.Schema)
		var schema struct {
			Required    []string
			Properties  map[string]json.RawMessage
			Definitions map[string]struct{ Properties map[string]json.RawMessage }
		}
		if err := json.Unmarshal([]byte(got.out), &schema); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(schema.Required, "version") || !strings.Contains(string(schema.Properties["version"]), `"const": 2`) {
			t.Errorf("the schema must require version 2: %q, %s", schema.Required, schema.Properties["version"])
		}
		properties := map[string]map[string]json.RawMessage{"": schema.Properties}
		for name, definition := range schema.Definitions {
			properties[name] = definition.Properties
		}
		return got, properties
	}
	got, properties := complete()
	if got.err != nil || got.stderr != "" {
		t.Errorf("Schema() = %v, %q", got.err, got.stderr)
	}
	for name, value := range map[string]any{
		"": ouvrir.Config{}, "rule": ouvrir.Rule{}, "appObject": ouvrir.App{}, "settings": ouvrir.Settings{}, "pickSettings": ouvrir.PickSettings{}, "scanSettings": ouvrir.ScanSettings{},
	} {
		var keys []string
		for field := range reflect.TypeOf(value).Fields() {
			if key, _, _ := strings.Cut(field.Tag.Get("yaml"), ","); field.IsExported() && key != "" && key != "-" {
				keys = append(keys, key)
			}
		}
		slices.Sort(keys)
		var known []string
		for key := range properties[name] {
			known = append(known, key)
		}
		slices.Sort(known)
		if !slices.Equal(keys, known) {
			t.Errorf("the schema of %T has %q, want %q", value, known, keys)
		}
	}
	read := func(properties map[string]map[string]json.RawMessage) (rule schemaRule) {
		if err := errors.Join(json.Unmarshal(properties["rule"]["match"], &rule.Match), json.Unmarshal(properties["rule"]["with"], &rule.With)); err != nil {
			t.Fatal(err)
		}
		return rule
	}
	rule := read(properties)
	for _, pattern := range []string{".md", ".c", "image/*", "image/png", "text/*", "text/markdown"} {
		if !slices.Contains(rule.Match.Items.Examples, pattern) {
			t.Errorf("match lacks %s: %q", pattern, rule.Match.Items.Examples)
		}
	}
	var names strings.Builder
	for _, choice := range rule.With.Items.AnyOf {
		_, _ = fmt.Fprintln(&names, choice["const"], choice["type"], choice["description"])
	}
	same(t, "with offers", names.String(), `Image Viewer <nil> gui: loupe
loupe <nil> alias of Image Viewer
Vim <nil> cmd: vim
nvim <nil> cmd: nvim
xdg-open <nil> gui: xdg-open
<nil> string <nil>
`)

	m.write(t, configFile, "apps: [\n")
	got, properties = complete()
	same(t, "schema with a broken configuration", m.text(output{stderr: got.stderr, err: got.err}), `stderr: ouvrir: HOME/.config/ouvrir/config.yaml: yaml: line 1: did not find expected node content
The schema offers no application.
`)
	if len(read(properties).With.Items.AnyOf) != 0 {
		t.Error("the schema offers applications of a broken configuration")
	}
}

// TestExample checks that the example of the repository loads, in the current format.
func TestExample(t *testing.T) {
	example, err := os.ReadFile(filepath.Join("..", "..", "config.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	m := newMachine(t, "xdg-open", map[string]string{configFile: string(example)})
	m.enter(t)
	if got := m.run(ouvrir.Options{}, check(false)); got.err != nil {
		t.Error(got.err)
	}
	same(t, "migrate", m.text(m.run(ouvrir.Options{}, func(opts ouvrir.Options) error { return ouvrir.Migrate(true, opts) })), "HOME/.config/ouvrir/config.yaml is in the current format already.\n")
}

func TestAppNames(t *testing.T) {
	m := newMachine(t, "xdg-open", nil)
	m.enter(t)
	same(t, "names without a configuration", strings.Join(ouvrir.AppNames(), "\n"), "xdg-open\tgui: xdg-open")
	m.write(t, configFile, "apps: { Chromium: { gui: chromium, alias: web }, nvim: nvim, Vim: { cmd: vim, alias: vim } }\n")
	same(t, "names", strings.Join(ouvrir.AppNames(), "\n"), `Chromium	gui: chromium
web	alias of Chromium
Vim	cmd: vim
nvim	cmd: nvim
xdg-open	gui: xdg-open`)
	m.write(t, configFile, "apps: [\n")
	same(t, "names with a broken configuration", strings.Join(ouvrir.AppNames(), "\n"), "")
}

func TestVersion(t *testing.T) {
	if ouvrir.Version() == "" {
		t.Error("Version() is empty")
	}
}

func TestExitError(t *testing.T) {
	cause := errors.New("cause")
	if err := (&ouvrir.ExitError{Code: 2, Err: cause}); err.Error() != "cause" || !errors.Is(err, cause) {
		t.Errorf("ExitError = %v, want its cause", err)
	}
	if err := (&ouvrir.ExitError{Code: 3}); err.Error() != "exit status 3" {
		t.Errorf("ExitError = %v, want its status", err)
	}
}

// TestToolsOddNames checks that names that look like an option or a URI reach the tools as files.
func TestToolsOddNames(t *testing.T) {
	m := newMachine(t, "xdg-open", map[string]string{"bin/file": `for file; do :; done; echo "text/x-$file"`})
	m.remove(t, "bin/gio")
	m.enter(t, "-b.md", "http:b.md")
	same(t, "mime", m.text(m.run(ouvrir.Options{}, func(opts ouvrir.Options) error { return ouvrir.Mime([]string{"-b.md", "http:b.md"}, opts) })), `-b.md: text/x-HOME/work/-b.md
http:b.md: text/x-HOME/work/http:b.md
`)
}

// brokenPipe is an output whose reader is gone.
type brokenPipe struct{}

func (brokenPipe) Write([]byte) (int, error) { return 0, os.ErrClosed }

// TestBrokenPipe checks that each command says that its output is lost.
func TestBrokenPipe(t *testing.T) {
	m := newMachine(t, "nvim xdg-open", map[string]string{configFile: "apps: { Text Editor: nvim }\nrules: [{ match: [.md], with: [Text Editor] }]\n"})
	m.enter(t, "a.md", "none")
	for name, command := range map[string]func(ouvrir.Options) error{
		"check":      check(true),
		"open -n":    open("a.md"),
		"mime":       func(opts ouvrir.Options) error { return ouvrir.Mime([]string{"a.md"}, opts) },
		"no type":    func(opts ouvrir.Options) error { return ouvrir.Mime([]string{"none"}, opts) },
		"app":        appKind("nvim", true),
		"picks":      func(opts ouvrir.Options) error { return ouvrir.PrintPicks([]string{"a.md"}, opts) },
		"schema":     ouvrir.Schema,
		"scan":       ouvrir.Scan,
		"migrate":    migrate(true),
		"migrate -n": func(opts ouvrir.Options) error { return ouvrir.Migrate(false, opts) },
		"init -n":    initialize(false, ""),
		"init":       func(opts ouvrir.Options) error { opts.DryRun = false; return ouvrir.Init(true, "copy.yaml", opts) },
		"warning":    ouvrir.WarnDeprecated,
	} {
		if err := command(ouvrir.Options{Out: brokenPipe{}, Err: brokenPipe{}, DryRun: name != "migrate", Terminal: ouvrir.TerminalHere}); !errors.Is(err, os.ErrClosed) {
			t.Errorf("%s to a broken pipe = %v, want its error", name, err)
		}
	}
}

// TestUnusablePaths checks the errors of files that ouvrir cannot read or write.
func TestUnusablePaths(t *testing.T) {
	m := newMachine(t, "xdg-open", map[string]string{".config/ouvrir": ""}) // a file, not a directory
	m.enter(t)
	for name, command := range map[string]func(ouvrir.Options) error{
		"check": check(false), "migrate": migrate(true), "init": initialize(true, ""), "init to a file": initialize(true, filepath.Join(m.home, ".config", "ouvrir", "copy.yaml")),
	} {
		if err := command(ouvrir.Options{Out: io.Discard, Err: io.Discard}); !errors.Is(err, syscall.ENOTDIR) {
			t.Errorf("%s = %v, want not a directory", name, err)
		}
	}
}
