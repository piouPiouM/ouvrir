package ouvrir

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"
	"golang.org/x/sys/unix"
)

func mustParse(t *testing.T, yaml string) *Config {
	t.Helper()
	c, err := parseConfig(strings.NewReader(yaml))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// fakePath sets PATH to a new directory holding only tools: name → sh script body, which
// exits 0 when empty. It returns the directory.
func fakePath(t *testing.T, tools map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range tools {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil { //nolint:gosec // a tool must be executable
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	return dir
}

// pinTerminal makes ouvrir run in a terminal, or outside one, whatever runs the tests.
func pinTerminal(t *testing.T, in bool) {
	t.Helper()
	saved := inTerminal
	inTerminal = func() bool { return in }
	t.Cleanup(func() { inTerminal = saved })
}

// A pipe, and a tty that is not ouvrir's controlling terminal, such as the VT a compositor
// hands to what a keybinding runs, are no terminal to run in.
func TestInForeground(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }() // read-only use: nothing to lose
	defer func() { _ = w.Close() }() // read-only use: nothing to lose
	if inForeground(r.Fd()) {
		t.Error("a pipe is in the foreground")
	}
	ptmx, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skip(err)
	}
	defer func() { _ = ptmx.Close() }() // read-only use: nothing to lose
	if err := unix.IoctlSetPointerInt(int(ptmx.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(int(ptmx.Fd()), unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	pts, err := os.OpenFile("/dev/pts/"+strconv.Itoa(n), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pts.Close() }() // read-only use: nothing to lose
	if inForeground(pts.Fd()) {
		t.Error("a tty of another session is in the foreground")
	}
}

func TestRank(t *testing.T) {
	tests := []struct {
		name       string
		patterns   []string
		mime, base string
		want       int
		ok         bool
	}{
		{"extension, any case", []string{".md"}, "text/markdown", "B.MD", 0, true},
		{"double extension", []string{".tar.gz"}, "application/x-compressed-tar", "a.tar.gz", 0, true},
		{"misdetected .tsx by name", []string{"text/*", ".tsx"}, "application/x-tiled-tsx", "app.tsx", 0, true},
		{"exact MIME", []string{"text/markdown"}, "text/markdown", "a.md", 1, true},
		{"MIME glob", []string{"text/*"}, "text/x-python", "a.py", 2, true},
		{"best of the patterns", []string{"text/*", "text/markdown"}, "text/markdown", "a.md", 1, true},
		{"every file", []string{"*"}, "", "x", 3, true},
		{"missing file: no MIME type", []string{"text/*"}, "", "new.py", 0, false},
		{"other extension", []string{".md"}, "text/plain", "a.mdx.txt", 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := rank(tt.patterns, tt.mime, tt.base)
			if ok != tt.ok || (ok && got != tt.want) {
				t.Errorf("rank() = %d, %v; want %d, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestCandidates(t *testing.T) {
	c := mustParse(t, `
apps:
  nvim: nvim
  ghostwriter: { flatpak: org.kde.ghostwriter }
  Text Editor: { gui: gnome-text-editor, alias: editor }
  missing: { flatpak: org.example.Missing }
rules:
  - match: [text/*]
    with: [Editor, nvim]
  - match: [.md]
    with: [missing, GhostWriter, nvim]
`)
	installed := func(n string) bool { return n != "missing" }
	got := c.candidates("text/markdown", "a.md", installed)
	want := []string{"ghostwriter", "nvim", "Text Editor", "xdg-open"}
	if !slices.Equal(got, want) {
		t.Errorf("candidates() = %v, want %v", got, want)
	}
	if got := c.candidates("", "unknown", installed); !slices.Equal(got, []string{"xdg-open"}) {
		t.Errorf("candidates() of an unknown file = %v, want [xdg-open]", got)
	}
}

func TestConfigErrors(t *testing.T) {
	tests := map[string]string{
		"unknown top-level key":            "app: {}",
		"unknown app key":                  "apps: { x: { cmd: a, each: true, eatch: true } }",
		"two kinds":                        "apps: { x: { cmd: a, gui: b } }",
		"no kind":                          "apps: { x: { each: true } }",
		"args of desktop":                  "apps: { x: { desktop: a, args: [b] } }",
		"unknown app in a rule":            "rules: [{ match: [.md], with: [nvim] }]",
		"same alias twice":                 "apps: { x: { cmd: a, alias: z }, y: { cmd: b, alias: z } }",
		"alias of another app":             "apps: { x: { cmd: a, alias: y }, y: b }",
		"names that differ by case only":   "apps: { nvim: nvim, NVim: nvim }",
		"alias of another app, case aside": "apps: { x: { cmd: a, alias: Y }, y: b }",
		"same alias twice, case aside":     "apps: { x: { cmd: a, alias: z }, y: { cmd: b, alias: Z } }",
		"rule without with":                "apps: { nvim: nvim }\nrules: [{ match: [.md] }]",
		"unknown rule key":                 "apps: { nvim: nvim }\nrules: [{ match: [.md], with: [nvim], wiht: [nvim] }]",
	}
	for name, yaml := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := parseConfig(strings.NewReader(yaml)); err == nil {
				t.Error("parseConfig() succeeded, want an error")
			}
		})
	}
}

func TestLaunches(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("HOME", dir)
	t.Setenv("XDG_DATA_HOME", dir)
	fakePath(t, map[string]string{"gio": "", "xdg-open": ""})
	if err := os.MkdirAll(filepath.Join(dir, "applications"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "applications", "org.example.App.desktop"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "applications", "org.example.Bus.desktop"), []byte("[Desktop Entry]\nDBusActivatable = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "applications", "org.example.Box.desktop"), []byte("[Desktop Entry]\nDBusActivatable=true\nX-Flatpak=org.example.Box\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := mustParse(t, `
apps:
  nvim: nvim
  jless: { cmd: jless --yaml, each: true }
  list: { shell: unzip -l %f | less }
  edit: { shell: vi }
  quoted: { shell: diff "%F" '%f' }
  gw: { flatpak: org.kde.ghostwriter }
  ob: { appimage: ~/ob.appimage, args: [--no-sandbox], env: { B: "2", A: "1" } }
  app: { desktop: org.example.App, each: true }
  bus: { desktop: org.example.Bus.desktop }
  box: { desktop: org.example.Box }
`)
	files := []string{"a b.md", "c.md"}
	tests := []struct{ app, want string }{
		{"nvim", "nvim: nvim 'a b.md' c.md"},
		{"jless", "jless: jless --yaml 'a b.md'\njless: jless --yaml c.md"},
		{"list", `list: sh -c 'unzip -l "$1" | less' list 'a b.md'` + "\n" + `list: sh -c 'unzip -l "$1" | less' list c.md`},
		{"edit", `edit: sh -c 'vi "$@"' edit 'a b.md' c.md`},
		{"quoted", `quoted: sh -c 'diff "$@" "$1"' quoted 'a b.md'` + "\n" + `quoted: sh -c 'diff "$@" "$1"' quoted c.md`},
		{"gw", "gw: flatpak run --file-forwarding org.kde.ghostwriter @@ '" + dir + "/a b.md' " + dir + "/c.md @@ &"},
		{"ob", "ob: A=1 B=2 " + dir + "/ob.appimage --no-sandbox '" + dir + "/a b.md' " + dir + "/c.md &"},
		{"app", "app: gio launch " + dir + "/applications/org.example.App.desktop '" + dir + "/a b.md' " + dir + "/c.md &"},
		{"bus", "bus: gapplication launch org.example.Bus '" + dir + "/a b.md' " + dir + "/c.md &"},
		{"box", "box: flatpak run --file-forwarding org.example.Box @@ '" + dir + "/a b.md' " + dir + "/c.md @@ &"},
		{"xdg-open", "xdg-open: xdg-open '" + dir + "/a b.md' &\nxdg-open: xdg-open " + dir + "/c.md &"},
	}
	for _, tt := range tests {
		t.Run(tt.app, func(t *testing.T) {
			var got []string
			for _, l := range c.Apps[tt.app].launches(tt.app, files, true) {
				got = append(got, l.String())
			}
			if s := strings.Join(got, "\n"); s != tt.want {
				t.Errorf("launches() =\n%s\nwant\n%s", s, tt.want)
			}
		})
	}
	// File names that look like options reach terminal apps as paths.
	// And escape sequences in them do not reach the terminal.
	if got := c.Apps["nvim"].launch("nvim", []string{"+!sh", "-x", "a-b", "it's\x1b[2J"}, true).String(); got != `nvim: nvim './+!sh' ./-x a-b $'it\047s\x1b[2J'` {
		t.Errorf("launch() = %s", got)
	}
	if got := listFiles([]string{"a.md", "b\x1b]0;x\a.md", "c.md"}, 2); got != "a.md\n\"b\\x1b]0;x\\a.md\"\n… 1 more" {
		t.Errorf("listFiles() = %q", got)
	}

	// A gio without launch, before GLib 2.68: gtk-launch, which finds the entry by ID in
	// the directories ouvrir searched, not in a relative one.
	fakePath(t, map[string]string{"gio": `[ "$2" != launch ]`, "gtk-launch": ""})
	t.Setenv("XDG_DATA_DIRS", "rel:/usr/share")
	want := "app: XDG_DATA_HOME=" + dir + " XDG_DATA_DIRS=/usr/share gtk-launch org.example.App.desktop '" + dir + "/a b.md' " + dir + "/c.md &"
	if got := c.Apps["app"].launch("app", files, true).String(); got != want {
		t.Errorf("launch() =\n%s\nwant\n%s", got, want)
	}
}

// TestOutsideTerminal checks that, started outside a terminal, a terminal application
// runs in a new terminal with absolute paths, and is not offered without one.
func TestOutsideTerminal(t *testing.T) {
	dir := fakePath(t, map[string]string{"nvim": "", "unzip": "", "konsole": ""})
	t.Chdir(dir)
	t.Setenv("TERMINAL", "")
	c := mustParse(t, `
apps:
  nvim: nvim
  list: { shell: unzip -l %f | less }
`)
	for app, want := range map[string]string{
		"nvim": "nvim: konsole -e nvim '" + dir + "/a b.md' &",
		"list": "list: konsole -e sh -c 'unzip -l \"$1\" | less' list '" + dir + "/a b.md' &",
	} {
		if got := c.Apps[app].launch(app, []string{"a b.md"}, false).String(); got != want {
			t.Errorf("launch() =\n%s\nwant\n%s", got, want)
		}
		if m := c.Apps[app].missing(false); m != "" {
			t.Errorf("%s: missing() = %q, want installed", app, m)
		}
	}
	if err := os.Remove(filepath.Join(dir, "konsole")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TERMINAL", "foot")
	want := "xdg-terminal-exec, foot, x-terminal-emulator, gnome-terminal, konsole, xfce4-terminal, mate-terminal, xterm: not found"
	if m := c.Apps["nvim"].missing(false); m != want {
		t.Errorf("missing() = %q, want %q", m, want)
	}

	// terminator may run its arguments as one shell command line: never used, as $TERMINAL
	// or as x-terminal-emulator. A known wrapper behind x-terminal-emulator is.
	for _, name := range []string{"terminator", "gnome-terminal.wrapper"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0o700); err != nil { //nolint:gosec // a terminal must be executable
			t.Fatal(err)
		}
	}
	xte := filepath.Join(dir, "x-terminal-emulator")
	if err := os.Symlink("terminator", xte); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TERMINAL", "terminator")
	want = "xdg-terminal-exec, gnome-terminal, konsole, xfce4-terminal, mate-terminal, xterm: not found"
	if m := c.Apps["nvim"].missing(false); m != want {
		t.Errorf("x-terminal-emulator → terminator: missing() = %q, want %q", m, want)
	}
	if err := os.Remove(xte); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("gnome-terminal.wrapper", xte); err != nil {
		t.Fatal(err)
	}
	want = "nvim: x-terminal-emulator -e nvim '" + dir + "/a b.md' &"
	if got := c.Apps["nvim"].launch("nvim", []string{"a b.md"}, false).String(); got != want {
		t.Errorf("x-terminal-emulator → gnome-terminal.wrapper: launch() =\n%s\nwant\n%s", got, want)
	}
}

// TestFallbacks checks the tools used when the first choice is missing: for MIME types,
// gio, then xdg-mime, then file; to open a file, xdg-open, then gio open, then kde-open.
// gio gets an absolute path: it reads a:b.md as a URI. Its type is read after the file
// name, which may hold "standard::content-type:" too.
func TestFallbacks(t *testing.T) {
	gio := `echo "local path: $4 standard::content-type: x"; echo attributes:; case "$4" in /*) echo "  standard::content-type: text/markdown";; esac`
	for _, tt := range []struct {
		name         string
		tools        map[string]string
		mime, opener string
	}{
		{
			name:   "gio and xdg-open",
			tools:  map[string]string{"gio": gio, "xdg-mime": "echo text/x-xdg", "file": "echo text/plain", "xdg-open": ""},
			mime:   "text/markdown",
			opener: "xdg-open",
		},
		{
			name:   "xdg-mime and kde-open",
			tools:  map[string]string{"xdg-mime": "echo text/x-xdg", "file": "echo text/plain", "kde-open": ""},
			mime:   "text/x-xdg",
			opener: "kde-open",
		},
		{
			name:   "file and gio open",
			tools:  map[string]string{"file": "echo text/plain", "gio": `[ "$2" != info ]`},
			mime:   "text/plain",
			opener: "gio open",
		},
		{name: "no tool", tools: map[string]string{}, mime: "", opener: "xdg-open"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fakePath(t, tt.tools)
			if got := mimeType("a:b.md"); got != tt.mime {
				t.Errorf("mimeType() = %q, want %q", got, tt.mime)
			}
			if got := mustParse(t, "").Apps["xdg-open"].value; got != tt.opener {
				t.Errorf("opener = %q, want %q", got, tt.opener)
			}
		})
	}
}

// TestMissing checks that a missing program makes an application not installed, with the
// reason check prints, instead of a failed run; and that check fails without a MIME tool.
func TestMissing(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir) // empty: no program is found
	t.Setenv("HOME", dir)
	t.Setenv("XDG_DATA_HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("TERMINAL", "")
	pinTerminal(t, true)
	entries := map[string]string{
		"plain": "[Desktop Entry]\n",
		"bus":   "[Desktop Entry]\nDBusActivatable=true\n",
		"box":   "[Desktop Entry]\nDBusActivatable=true\nX-Flatpak=org.example.Box\n",
	}
	if err := os.MkdirAll(filepath.Join(dir, "applications"), 0o750); err != nil {
		t.Fatal(err)
	}
	for id, s := range entries {
		if err := os.WriteFile(filepath.Join(dir, "applications", id+".desktop"), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "plain.appimage"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	c := mustParse(t, `
apps:
  nvim: nvim
  gw: { flatpak: org.kde.ghostwriter }
  gone: { appimage: ~/gone.appimage }
  plain-appimage: { appimage: ~/plain.appimage }
  plain: { desktop: plain }
  bus: { desktop: bus }
  box: { desktop: box }
  none: { desktop: none }
`)
	for name, want := range map[string]string{
		"nvim":           "nvim: not found",
		"gw":             "flatpak: not found",
		"gone":           "no such file",
		"plain-appimage": "not executable",
		"plain":          "gio launch, gtk-launch: not found",
		"bus":            "gapplication: not found",
		"box":            "flatpak: not found",
		"none":           "no desktop entry",
	} {
		if got := c.Apps[name].missing(true); got != want {
			t.Errorf("%s: missing() = %q, want %q", name, got, want)
		}
	}
	for verbose, want := range map[bool]string{
		false: "✗ xdg-open  gui · xdg-open\n",
		true: "✗ xdg-open  gui · xdg-open  (xdg-open: not found)\n\nTools\n" +
			"✗ MIME types   · gio info -a standard::content-type  (gio info, xdg-mime, file: not found)\n" +
			"✗ new terminal · xdg-terminal-exec  (xdg-terminal-exec, x-terminal-emulator, gnome-terminal, konsole, xfce4-terminal, mate-terminal, xterm: not found)\n",
	} {
		var out bytes.Buffer
		err := Check(Options{Out: &out, Err: io.Discard}, verbose)
		if err == nil || !strings.Contains(err.Error(), "gio info, xdg-mime, file: not found") {
			t.Errorf("Check(%v) error = %v, want gio info, xdg-mime, file: not found", verbose, err)
		}
		if !strings.HasSuffix(out.String(), want) {
			t.Errorf("Check(%v) printed %q, want it to end with %q", verbose, out.String(), want)
		}
		if strings.Contains(out.String(), "\n\nApplications\n") != verbose {
			t.Errorf("Check(%v) printed %q, want the Applications title only when verbose", verbose, out.String())
		}
	}
}

// TestNoWorkingDirectoryLookup checks that an unset $HOME, or relative or empty XDG
// entries, never make ouvrir read its configuration, a desktop entry or a ~/ program
// from the working directory, which a cloned repository controls.
func TestNoWorkingDirectoryLookup(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for _, p := range []string{".config/ouvrir/config.yaml", "applications/evil.desktop", "bin/tool", "~/bin/tool"} {
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o700); err != nil { //nolint:gosec // the tool must look executable
			t.Fatal(err)
		}
	}
	tests := []struct{ name, home, configHome, dataHome, dataDirs string }{
		{"no HOME", "", "", "", "/usr/share"},
		{"relative HOME", ".", "", "", "/usr/share"},
		{"relative XDG", dir + "/nowhere", ".config", ".", "applications/..:/usr/share"},
		{"empty XDG_DATA_DIRS entry", dir + "/nowhere", "", "", ":/usr/share"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("HOME", tt.home)
			t.Setenv("XDG_CONFIG_HOME", tt.configHome)
			t.Setenv("XDG_DATA_HOME", tt.dataHome)
			t.Setenv("XDG_DATA_DIRS", tt.dataDirs)
			if p, err := ConfigPath(); err == nil && !filepath.IsAbs(p) {
				t.Errorf("ConfigPath() = %q, want an absolute path or an error", p)
			}
			if p := desktopFile("evil"); p != "" {
				t.Errorf("desktopFile() = %q, want none", p)
			}
			if (App{AppImage: "~/bin/tool", kind: "appimage", value: "~/bin/tool"}).installed(true) {
				t.Error("a ~/ program resolved in the working directory")
			}
		})
	}
}

// TestSchema keeps config.schema.json in step with the structs, and with the example.
func TestSchema(t *testing.T) {
	var s struct {
		Properties  map[string]any
		Definitions map[string]struct{ Properties map[string]any }
	}
	if err := json.Unmarshal(schema, &s); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name   string
		schema map[string]any
		keys   []string
	}{
		{"config", s.Properties, yamlKeys(Config{})},
		{"rule", s.Definitions["rule"].Properties, yamlKeys(Rule{})},
		{"app", s.Definitions["appObject"].Properties, yamlKeys(App{})},
		{"settings", s.Definitions["settings"].Properties, yamlKeys(Settings{})},
		{"pick settings", s.Definitions["pickSettings"].Properties, yamlKeys(PickSettings{})},
		{"scan settings", s.Definitions["scanSettings"].Properties, yamlKeys(ScanSettings{})},
	} {
		got := slices.Sorted(func(yield func(string) bool) {
			for k := range tt.schema {
				if !yield(k) {
					return
				}
			}
		})
		if want := slices.Sorted(slices.Values(tt.keys)); !slices.Equal(got, want) {
			t.Errorf("schema %s keys = %v, struct keys = %v", tt.name, got, want)
		}
	}
	example := filepath.Join("..", "..", "config.example.yaml")
	if !fileExists(example) {
		t.Fatalf("%s: missing", example) // loadConfig would read it as empty
	}
	if _, err := loadConfig(example); err != nil {
		t.Errorf("config.example.yaml: %v", err)
	}
}

// TestCompleteSchema checks that the schema completes match with the MIME database, and with
// with the names and aliases of the configuration, and still takes any string.
func TestCompleteSchema(t *testing.T) {
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_DATA_DIRS", filepath.Join(data, "none"))
	for name, content := range map[string]string{
		"types":  "text/markdown\nimage/png\n",
		"globs2": "# comment\n50:text/markdown:*.md\n50:text/x-c:*.C:cs\n50:text/x-makefile:Makefile\n50:image/png:*.[pP][nN][gG]\n",
	} {
		p := filepath.Join(data, "mime", name)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c := mustParse(t, "apps: { nvim: nvim, Image Viewer: { gui: loupe, alias: loupe }, Vim: { cmd: vim, alias: vim } }")
	got, err := completeSchema(c)
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Definitions map[string]struct {
			Properties map[string]struct {
				Items struct {
					Examples []string
					AnyOf    []map[string]any
				}
			}
		}
	}
	if err := json.Unmarshal(got, &s); err != nil {
		t.Fatal(err)
	}
	rule := s.Definitions["rule"].Properties
	for _, p := range []string{".md", ".c", "image/*", "image/png", "text/*", "text/markdown", "\"*\""} {
		if !slices.Contains(rule["match"].Items.Examples, p) {
			t.Errorf("match examples lack %s: %v", p, rule["match"].Items.Examples)
		}
	}
	var names []string
	for _, a := range rule["with"].Items.AnyOf {
		if n, ok := a["const"].(string); ok {
			names = append(names, n+" = "+a["description"].(string))
		} else if a["type"] != "string" {
			t.Errorf("with items: unexpected %v", a)
		}
	}
	want := []string{"Image Viewer = gui: loupe", "loupe = alias of Image Viewer", "Vim = cmd: vim", "nvim = cmd: nvim", "xdg-open = gui: " + c.Apps["xdg-open"].value}
	if !slices.Equal(names, want) {
		t.Errorf("with names = %q, want %q", names, want)
	}
	if len(rule["with"].Items.AnyOf) != len(want)+1 {
		t.Errorf("with items take no other string: %v", rule["with"].Items.AnyOf)
	}
}

// TestWriteSchema checks that a schema that is not ouvrir's stays as it is.
func TestWriteSchema(t *testing.T) {
	dir := t.TempDir()
	path, other := filepath.Join(dir, "config.yaml"), filepath.Join(dir, "config.schema.json")
	if err := os.WriteFile(other, []byte(`{"title": "another tool"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now() // a backup per second: each write a second later
	if _, err := writeConfig(path, []byte(modeline()+"apps: { nvim: nvim }\n"), now); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, other); got != `{"title": "another tool"}` {
		t.Errorf("the schema of another tool became %.80q", got)
	}
	if err := os.Remove(other); err != nil {
		t.Fatal(err)
	}
	// Without the modeline, the configuration names another schema: none is written.
	if _, err := writeConfig(path, []byte("apps: { nvim: nvim }\n"), now.Add(time.Second)); err != nil || fileExists(other) {
		t.Errorf("writeConfig() without the modeline = %v, wrote the schema: %v", err, fileExists(other))
	}
	if _, err := writeConfig(path, []byte(modeline()+"apps: { nvim: nvim }\n"), now.Add(2*time.Second)); err != nil || !strings.Contains(readFile(t, other), `"const": "nvim"`) {
		t.Errorf("writeConfig() = %v, want a schema that offers nvim", err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMapParallel(t *testing.T) {
	items := make([]string, 100)
	for i := range items {
		items[i] = strings.Repeat("x", i)
	}
	got := mapParallel(items, strings.ToUpper)
	for i, s := range got {
		if s != strings.ToUpper(items[i]) {
			t.Fatalf("mapParallel()[%d] = %q, want %q", i, s, strings.ToUpper(items[i]))
		}
	}
}

func TestPickAll(t *testing.T) {
	c := mustParse(t, "apps: { a: a, b: b, c: c }\nrules: [{ match: [.md], with: [a, b] }]")
	viewer := foundApp{name: "org.gnome.Loupe", id: "org.gnome.Loupe", title: "Image Viewer", App: App{Desktop: "org.gnome.Loupe", kind: "desktop", value: "org.gnome.Loupe"}}
	editor := foundApp{name: "editor", id: "editor", title: "Editor", App: App{Desktop: "editor", kind: "desktop", value: "editor"}}
	groups := []*group{
		{names: []string{"a", "b"}, files: []string{"1.md"}, mimes: []string{"text/markdown"}},
		{names: []string{"c"}, files: []string{"2.png"}, mimes: []string{"image/png"}},
		{names: []string{"b"}, files: []string{"3.md"}, mimes: []string{"text/markdown"}},
		{names: []string{"xdg-open"}, files: []string{"4.png", "5.png"}, mimes: []string{"image/png", "image/png"}},
		{names: []string{"xdg-open"}, files: []string{"6.png"}, mimes: []string{"image/png"}},
		{names: []string{"xdg-open"}, files: []string{"7.txt"}, mimes: []string{"text/plain"}},
		{names: []string{"xdg-open"}, files: []string{"8.txt"}, mimes: []string{"text/plain"}},
	}
	picks := []choice{
		{app: foundApp{name: "b", configured: true}},
		{app: foundApp{name: "c", configured: true}},
		{app: foundApp{name: "b", configured: true}},
		{app: viewer},              // enter: opens only
		{app: viewer, first: true}, // d: saves, as the default
		{app: editor},
		{app: editor, save: true}, // o: saves, after the default
	}
	i := 0
	picked, e, err := c.pickAll(groups, func(*group) (choice, error) { i++; return picks[i-1], nil })
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, g := range picked {
		got = append(got, g.names[0]+": "+strings.Join(g.files, " "))
	}
	if want := []string{"b: 1.md 3.md", "c: 2.png", "loupe: 4.png 5.png 6.png", "editor: 7.txt 8.txt"}; !slices.Equal(got, want) {
		t.Errorf("pickAll() = %q, want %q", got, want)
	}
	// Each once, in a new rule for its type: loupe first, editor after xdg-open.
	if len(e.apps) != 2 || e.apps["loupe"].Desktop != "org.gnome.Loupe" || e.apps["loupe"].Title != "Image Viewer" || e.apps["editor"].Desktop != "editor" || len(e.rules) != 0 ||
		len(e.added[1]) != 2 || !slices.Equal(e.added[1][0].With, []string{"loupe"}) || !slices.Equal(e.added[1][1].With, []string{"xdg-open", "editor"}) ||
		!slices.Equal(e.defaults, []string{"loupe"}) {
		t.Errorf("pickAll() changes %+v", e)
	}
	// Enter alone changes nothing to save.
	_, e, err = mustParse(t, "").pickAll(groups[3:4], func(*group) (choice, error) { return choice{app: viewer}, nil })
	if err != nil || len(e.apps)+len(e.rules)+len(e.added) != 0 {
		t.Errorf("enter on another application: changes %+v, %v, want none", e, err)
	}
	if _, ok := c.appNamed("loupe"); !ok {
		t.Error("the new application must be in the configuration, to open the files")
	}
	// Two applications of one name, suggested for two types: the second gets a name of its own.
	other := foundApp{name: "editor", id: "com.other.editor", title: "Editor", App: App{Desktop: "com.other.editor", kind: "desktop", value: "com.other.editor"}}
	if k := c.add(other, nil); k == "editor" || c.Apps["editor"].Desktop != "editor" {
		t.Errorf("add() = %q: it must not replace the application editor", k)
	}
	// Two entries may run one program with other arguments: each keeps its own.
	diff := foundApp{name: "diff", id: "diff", title: "Diff", App: App{Cmd: "vim", Args: []string{"-d"}, kind: "cmd", value: "vim"}}
	view := foundApp{name: "view", id: "view", title: "View", App: App{Cmd: "vim", Args: []string{"-R"}, kind: "cmd", value: "vim"}}
	if a, b := c.add(diff, nil), c.add(view, nil); a == b || c.add(diff, nil) != a || !slices.Equal(c.Apps[b].Args, view.Args) {
		t.Errorf("add() = %q then %q, want two applications", a, b)
	}
	_, _, err = c.pickAll(groups, func(*group) (choice, error) { return choice{}, errCancelled })
	if !errors.Is(err, errCancelled) {
		t.Errorf("pickAll() = %v, want the cancel", err)
	}
}

// TestPickAllShared checks that d on a rule of several types gives the type a rule of its
// own, before it, and that a later rule still changes at its index in the file.
func TestPickAllShared(t *testing.T) {
	const yaml = "apps: { loupe: loupe, nvim: nvim, gimp: gimp }\nrules:\n  - match: [image/jpeg, image/png]\n    with: [loupe]\n  - match: [.md]\n    with: [nvim]\n"
	c := mustParse(t, yaml)
	groups := []*group{
		{names: []string{"loupe"}, files: []string{"a.png"}, mimes: []string{"image/png"}},
		{names: []string{"nvim"}, files: []string{"b.md"}, mimes: []string{"text/markdown"}},
	}
	picks := []choice{{app: foundApp{name: "gimp", configured: true}, first: true}, {app: foundApp{name: "loupe", configured: true}, first: true}}
	i := 0
	_, e, err := c.pickAll(groups, func(*group) (choice, error) { i++; return picks[i-1], nil })
	if err != nil {
		t.Fatal(err)
	}
	// d on the default changes nothing, not even a rule of its own.
	_, none, err := mustParse(t, yaml).pickAll(groups[:1], func(*group) (choice, error) {
		return choice{app: foundApp{name: "loupe", configured: true}, first: true}, nil
	})
	if err != nil || len(none.apps)+len(none.rules)+len(none.added)+len(none.defaults) != 0 {
		t.Errorf("d on the default: changes %+v, %v, want none", none, err)
	}
	got, err := editConfig([]byte(yaml), e)
	want := "apps: { loupe: loupe, nvim: nvim, gimp: gimp }\nrules:\n  - match:\n      - image/png\n    with:\n      - gimp\n      - loupe\n  - match: [image/jpeg, image/png]\n    with: [loupe]\n  - match: [.md]\n    with: [loupe, nvim]\n"
	if err != nil || string(got) != want {
		t.Errorf("editConfig() = %v\n%s\nwant\n%s", err, got, want)
	}
}

// TestPickAllUntyped checks that d on a file without a type to match says that no rule
// changed, not that the application is the default.
func TestPickAllUntyped(t *testing.T) {
	groups := []*group{{names: []string{"xdg-open"}, files: []string{"LICENSE"}, mimes: []string{""}}}
	_, e, err := mustParse(t, "apps: { nvim: nvim }").pickAll(groups, func(*group) (choice, error) {
		return choice{app: foundApp{name: "nvim", configured: true}, first: true}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := save(e, Options{DryRun: true, Err: &out}); err != nil || !strings.Contains(out.String(), "LICENSE: no MIME type") || strings.Contains(out.String(), "default") {
		t.Errorf("save() = %v, %q, want that no rule changed", err, out.String())
	}
}

// TestPickAllUnruled checks that o adds an application of the configuration to the rules of
// a type that no rule gives it for, and not to apps again.
func TestPickAllUnruled(t *testing.T) {
	const yaml = "apps: { loupe: loupe, gimp: gimp }\nrules:\n  - match: [image/png]\n    with: [loupe]\n  - match: [image/jpeg]\n    with: [gimp]\n"
	groups := []*group{{names: []string{"gimp"}, files: []string{"a.jpg"}, mimes: []string{"image/jpeg"}}}
	_, e, err := mustParse(t, yaml).pickAll(groups, func(*group) (choice, error) {
		return choice{app: foundApp{name: "loupe", configured: true, unruled: true}, save: true}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	c := mustParse(t, yaml)
	if len(e.apps) != 0 || len(e.rules) != 1 || !slices.Equal(e.rules[1].With, []string{"gimp", "loupe"}) {
		t.Errorf("pickAll() changes %+v, want loupe after gimp", e)
	}
	if out, err := editConfig([]byte(yaml), e); err != nil || len(mustParse(t, string(out)).Apps) != len(c.Apps) {
		t.Errorf("editConfig() = %v\n%s", err, out)
	}
}

func TestWarnDeprecated(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	path := filepath.Join(dir, "ouvrir", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	for config, want := range map[string]string{
		"apps: { nvim: nvim }": "",
		"apps: [":              "", // the command itself reports it
		"apps: { nvim: nvim, Image Viewer: { gui: loupe, args: [--new], alias: loupe } }": "used by 1 of the apps of the configuration. Make each alias the key,\n" +
			"there and in the with lists of the rules, and the full name the title. For Image Viewer:\nloupe:\n  title: Image Viewer\n  gui: loupe\n  args:\n    - --new\n",
	} {
		if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
			t.Fatal(err)
		}
		var stderr bytes.Buffer
		if err := WarnDeprecated(Options{Err: &stderr}); err != nil || !strings.HasSuffix(stderr.String(), want) || (want == "") != (stderr.Len() == 0) {
			t.Errorf("WarnDeprecated() of %s = %v\n%s", config, err, stderr.String())
		}
	}
}

func TestInstalledApp(t *testing.T) {
	fakePath(t, map[string]string{"nvim": ""})
	c := mustParse(t, `
apps:
  Neovim: { cmd: nvim, alias: vi }
  Vim: { cmd: nvim, alias: vim } # the alias of its own name, case aside, is no conflict
  gone: no-such-command
`)
	c.here = true
	for name, want := range map[string]string{"Neovim": "Neovim", "neovim": "Neovim", "vi": "Neovim", "VI": "Neovim", "vim": "Vim", "gone": "", "bogus": ""} {
		got, err := c.installedApp(name)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("installedApp(%q) = %q, %v, want %q", name, got, err, want)
		}
	}
}

// TestLaunchesAtOnce checks that no run waits for an application to close, when a new
// terminal can open.
func TestLaunchesAtOnce(t *testing.T) {
	dir := fakePath(t, map[string]string{"konsole": ""})
	t.Chdir(dir)
	t.Setenv("TERMINAL", "")
	c := mustParse(t, `
apps:
  nvim: nvim
  list: { shell: less %f }
  view: { gui: view }
`)
	c.here = true
	picked := []*group{
		{names: []string{"nvim"}, files: []string{"a.md"}},
		{names: []string{"list"}, files: []string{"b.zip"}},
		{names: []string{"view"}, files: []string{"c.png"}},
	}
	for windows, want := range map[bool][]string{
		true: {
			"list: konsole -e sh -c 'less \"$1\"' list " + dir + "/b.zip &",
			"view: view " + dir + "/c.png &",
			"nvim: nvim a.md",
		},
		false: {
			"view: view " + dir + "/c.png &",
			"nvim: nvim a.md",
			"list: sh -c 'less \"$1\"' list b.zip",
		},
	} {
		var got []string
		for _, l := range c.launchesAtOnce(picked, windows) {
			got = append(got, l.String())
		}
		if !slices.Equal(got, want) {
			t.Errorf("launchesAtOnce(windows=%v) =\n%s\nwant\n%s", windows, strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

// TestDescriptorsStayHere checks that the files of <(cmd), which only this process tree can
// open, never go to a new terminal.
func TestDescriptorsStayHere(t *testing.T) {
	fakePath(t, map[string]string{"xterm": ""})
	t.Setenv("TERMINAL", "")
	c := mustParse(t, "apps: { one: one, two: two }")
	c.here = true
	for _, file := range []string{"/dev/fd/62", "/proc/self/fd/12", "/dev/stdin"} {
		for _, l := range c.launchesAtOnce([]*group{
			{names: []string{"one"}, files: []string{"a.md"}},
			{names: []string{"two"}, files: []string{file}},
		}, true) {
			if l.detach {
				t.Errorf("%s opens in a new terminal: %s", file, l)
			}
		}
	}
}

// TestRedirectedStdout checks that all the output of terminal applications reaches a
// redirected stdout, even when a new terminal can open.
func TestRedirectedStdout(t *testing.T) {
	pinTerminal(t, true)
	dir := fakePath(t, map[string]string{"xterm": "", "one": `echo "one $1"`, "two": `echo "two $1"`})
	t.Chdir(dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("TERMINAL", "")
	t.Setenv("DISPLAY", ":0")
	if err := os.Mkdir("ouvrir", 0o750); err != nil {
		t.Fatal(err)
	}
	config := `apps: { one: one, two: two }
rules:
  - { match: [.a], with: [one] }
  - { match: [.b], with: [two] }
`
	if err := os.WriteFile("ouvrir/config.yaml", []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := os.Create("out")
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Stdout
	os.Stdout = out
	t.Cleanup(func() { os.Stdout = saved; _ = out.Close() })
	if err := Open([]string{"1.a", "2.b"}, false, Options{Out: io.Discard, Err: io.Discard}); err != nil {
		t.Fatal(err)
	}
	if got, want := readFile(t, "out"), "one 1.a\ntwo 2.b\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

func TestCanOpenTerminal(t *testing.T) {
	t.Setenv("TERMINAL", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	for _, tt := range []struct {
		display string
		tools   map[string]string
		want    bool
	}{
		{":0", map[string]string{"xterm": ""}, true},
		{"", map[string]string{"xterm": ""}, false},
		{":0", nil, false},
	} {
		t.Setenv("DISPLAY", tt.display)
		fakePath(t, tt.tools)
		if got := canOpenTerminal(); got != tt.want {
			t.Errorf("canOpenTerminal() with display %q and %v = %v", tt.display, tt.tools, got)
		}
	}
}

// TestInterrupt checks that an application killed by ctrl+c stops the other runs, and
// that ouvrir exits as a shell would.
func TestInterrupt(t *testing.T) {
	pinTerminal(t, true)
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := os.MkdirAll("ouvrir", 0o750); err != nil {
		t.Fatal(err)
	}
	config := `apps:
  stop: { shell: 'echo "$1" >> log; kill -INT $$', each: true }
rules:
  - { match: [.txt], with: [stop] }
`
	if err := os.WriteFile("ouvrir/config.yaml", []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	var exit *ExitError
	if err := Open([]string{"a.txt", "b.txt"}, false, Options{Out: io.Discard, Err: io.Discard, Terminal: TerminalHere}); !errors.As(err, &exit) || exit.Code != 130 {
		t.Errorf("Open() = %v, want exit status 130", err)
	}
	log, err := os.ReadFile("log")
	if err != nil {
		t.Fatal(err)
	}
	if string(log) != "a.txt\n" {
		t.Errorf("runs = %q, want only a.txt", log)
	}
}

// TestInit checks -init: mimeapps.list precedence, installed apps only, files only, and
// the old configuration kept as .bak.
func TestInit(t *testing.T) {
	dir := t.TempDir()
	cfg, data := filepath.Join(dir, "cfg"), filepath.Join(dir, "data")
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("XDG_CONFIG_DIRS", filepath.Join(dir, "none"))
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_DATA_DIRS", filepath.Join(dir, "none"))
	t.Setenv("XDG_CURRENT_DESKTOP", "Test")
	t.Setenv("LANGUAGE", "fr")
	files := map[string]string{
		"cfg/test-mimeapps.list": "[Default Applications]\ntext/markdown=editor.desktop\n",
		"cfg/mimeapps.list": "# comment\n[Default Applications]\ntext/markdown=viewer.desktop\n" +
			"application/pdf=gone.desktop;viewer.desktop;\nx-scheme-handler/http=viewer.desktop\n" +
			"[Added Associations]\napplication/pdf=editor.desktop;viewer.desktop;dropped.desktop\n" +
			"[Removed Associations]\napplication/pdf=dropped.desktop;\n",
		"data/applications/editor.desktop":  "[Desktop Entry]\nName=Text Editor\nName[fr]=Éditeur\n",
		"data/applications/viewer.desktop":  "",
		"data/applications/dropped.desktop": "",
		"cfg/ouvrir/config.yaml":            "apps: {}\n",
	}
	for p, content := range files {
		p = filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := Init(true, "", Options{Out: io.Discard, Err: io.Discard}); err != nil {
		t.Fatalf("Init() = %v", err)
	}
	// A preview saved to a new file needs no confirmation, so no terminal.
	copyPath := filepath.Join(dir, "copies", "ouvrir.yaml")
	if err := Init(false, copyPath, Options{Out: io.Discard, Err: io.Discard}); err != nil {
		t.Fatalf("Init(output) = %v", err)
	}
	preview, written := new(strings.Builder), readFile(t, copyPath)
	if err := Init(false, "", Options{DryRun: true, Out: preview, Err: io.Discard}); err != nil || written != preview.String() {
		t.Errorf("saved preview differs from the -n output (%v)", err)
	}
	if err := Init(true, dir, Options{Out: io.Discard, Err: io.Discard}); err == nil || !strings.Contains(err.Error(), "is a directory") {
		t.Errorf("Init(directory) = %v, want a directory error", err)
	}
	// A preview next to another configuration leaves the schema of that one alone.
	schemaPath, own := filepath.Join(dir, "copies", schemaFile), `{"title": "ouvrir configuration"}`
	if err := os.WriteFile(schemaPath, []byte(own), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Init(false, filepath.Join(dir, "copies", "other.yaml"), Options{Out: io.Discard, Err: io.Discard}); err != nil || readFile(t, schemaPath) != own {
		t.Errorf("Init(output) = %v, and must not replace the schema already there", err)
	}
	path := filepath.Join(cfg, "ouvrir", "config.yaml")
	if got, _ := os.ReadFile(path); !strings.HasPrefix(string(got), "# yaml-language-server: $schema=./config.schema.json\n") {
		t.Errorf("modeline = %.80q, want the schema next to it", got)
	}
	// The schema next to it completes the applications of the configuration.
	if got := readFile(t, filepath.Join(cfg, "ouvrir", "config.schema.json")); !strings.Contains(got, `"const": "editor"`) || !strings.Contains(readFile(t, path), "  editor:\n    title: Éditeur\n") {
		t.Errorf("config.schema.json does not offer editor, titled Éditeur:\n%.300s", got)
	}
	c, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	all := func(string) bool { return true }
	for _, tt := range []struct{ mime, base, want string }{
		{"text/markdown", "a.md", "editor viewer xdg-open"},
		{"application/pdf", "a.pdf", "viewer editor xdg-open"},
		{"x-scheme-handler/http", "", "xdg-open"},
	} {
		if got := strings.Join(c.candidates(tt.mime, tt.base, all), " "); got != tt.want {
			t.Errorf("candidates(%s) = %s, want %s", tt.mime, got, tt.want)
		}
	}
	// A second run keeps the backup of the hand-written file.
	if _, err := writeConfig(path, []byte("apps: {}\n# second\n"), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	backups, err := filepath.Glob(path + ".*.bak")
	if err != nil || len(backups) != 2 {
		t.Fatalf("backups = %v, %v, want 2", backups, err)
	}
	if old, err := os.ReadFile(backups[0]); err != nil || string(old) != "apps: {}\n" {
		t.Errorf("first backup = %q, %v, want the hand-written file", old, err)
	}
}

func TestWriteRowsAligned(t *testing.T) {
	var b strings.Builder
	writeRows(&b, []row{{name: "foot", kind: "cmd"}, {name: "Visionneur d’images", kind: "gui"}, {name: "画像ビューア", kind: "desktop"}}, false)
	for line := range strings.Lines(b.String()) {
		before, _, _ := strings.Cut(line, "·")
		// The mark, the widest name and kind, and the spaces between them.
		if got, want := lipgloss.Width(before), 2+19+2+7+1; got != want {
			t.Errorf("the value of %q starts at column %d, want %d", line, got, want)
		}
	}
}

// TestAdopt checks where the rules offer a new application: a plain pick keeps the default,
// first makes it the default, and a MIME glob or * is left alone.
func TestAdopt(t *testing.T) {
	const yaml = `
apps: { nvim: nvim, bat: bat, gone: no-such-command, X: x }
rules:
  - match: [text/*]
    with: [bat]
  - match: [.md]
    with: [gone]
  - match: [text/markdown]
    with: [nvim, bat]
`
	installed := func(n string) bool { return n != "gone" }
	for _, tt := range []struct {
		name, mime, base string
		first            bool
		index            int
		with             string // of the rule at index
		candidates       string
	}{
		{"after the default, in its rule", "text/markdown", "a.md", false, 2, "nvim bat X", "nvim bat X xdg-open"},
		{"first, in the best rule, though not installed", "text/markdown", "a.md", true, 1, "X gone", "X nvim bat xdg-open"},
		{"not in a glob: a rule for the type", "text/plain", "a.txt", false, 3, "bat X", "bat X xdg-open"},
		{"first, not in a glob either", "text/plain", "a.txt", true, 3, "X", "X bat xdg-open"},
		{"no rule: after xdg-open", "image/png", "a.png", false, 3, "xdg-open X", "xdg-open X"},
		{"no type: by extension", "", "a.PNG", true, 3, "X", "X xdg-open"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := mustParse(t, yaml)
			def := c.candidates(tt.mime, tt.base, installed)[0]
			i := c.adopt(tt.mime, tt.base, "X", def, tt.first)
			if i != tt.index || strings.Join(c.Rules[i].With, " ") != tt.with {
				t.Errorf("adopt() = rule %d with %v, want rule %d with %s", i, c.Rules[i].With, tt.index, tt.with)
			}
			if got := strings.Join(c.candidates(tt.mime, tt.base, installed), " "); got != tt.candidates {
				t.Errorf("candidates = %s, want %s", got, tt.candidates)
			}
			if c.Rules[len(c.Rules)-1].With[0] != "xdg-open" {
				t.Error("the rule of xdg-open must stay last")
			}
		})
	}
	// A rule for other types too: the type gets a rule of its own, before it.
	for _, tt := range []struct {
		first bool
		with  string
	}{{true, "X loupe"}, {false, "loupe X"}} {
		c := mustParse(t, "apps: { loupe: loupe, X: x }\nrules:\n  - match: [image/jpeg, image/png]\n    with: [loupe]\n")
		i := c.adopt("image/png", "a.png", "X", "loupe", tt.first)
		if i != 0 || strings.Join(c.Rules[0].Match, " ") != "image/png" || strings.Join(c.Rules[0].With, " ") != tt.with || strings.Join(c.Rules[1].With, " ") != "loupe" {
			t.Errorf("adopt() of a shared rule = %d, rules %v, want image/png with %s before it", i, c.Rules, tt.with)
		}
		if c.adopt("image/png", "b.png", "X", "loupe", tt.first); len(c.Rules) != 3 {
			t.Errorf("adopt() again = rules %v: the rule of the type takes it now", c.Rules)
		}
	}
	// A MIME glob or * next to the type matches other files too: the same.
	for match, own := range map[string]string{"[.md, text/*]": ".md", "[text/markdown, '*']": "text/markdown"} {
		c := mustParse(t, "apps: { nvim: nvim, X: x }\nrules: [{ match: "+match+", with: [nvim] }]")
		c.adopt("text/markdown", "a.md", "X", "nvim", true)
		if len(c.Rules) != 3 || !slices.Equal(c.Rules[0].Match, []string{own}) || !slices.Equal(c.Rules[1].With, []string{"nvim"}) {
			t.Errorf("adopt() of %s = rules %v, want %s alone before it", match, c.Rules, own)
		}
	}
	// A rule whose patterns all match the file is its own.
	if c := mustParse(t, "apps: { X: x }\nrules: [{ match: [text/markdown, .md], with: [xdg-open] }]"); c.adopt("text/markdown", "a.md", "X", "xdg-open", true) != 0 || len(c.Rules) != 2 {
		t.Errorf("adopt() split a rule that matches only the file: %v", c.Rules)
	}
	for _, base := range []string{"Makefile", "a.*", "a.[md]", "a.m?", `a.\*`} {
		if c := mustParse(t, yaml); c.adopt("", base, "X", "bat", false) != -1 {
			t.Errorf("adopt(%q) without a type, nor a plain extension, must change nothing", base)
		}
	}
}

// TestEditConfig checks that the rules change in their own style, and nothing else does.
func TestEditConfig(t *testing.T) {
	x := map[string]App{"X": {GUI: "x", kind: "gui", value: "x"}}
	for _, tt := range []struct {
		name, in string
		rules    map[int]Rule
		added    map[int][]Rule
		want     string
	}{
		{
			"flow list, alias kept",
			"apps:\n  nvim: { cmd: nvim, alias: vi }\n\nrules:\n  - match: [.md] # notes\n    with: [vi] # editor\n",
			map[int]Rule{0: {Match: []string{".md"}, With: []string{"X", "nvim"}}},
			nil,
			"apps:\n  nvim: { cmd: nvim, alias: vi }\n  X:\n    gui: x\n\nrules:\n  - match: [.md] # notes\n    with: [X, vi] # editor\n",
		},
		{
			"block list",
			"apps: { nvim: nvim }\nrules:\n  - match: [.md]\n    with:\n      - nvim\n",
			map[int]Rule{0: {Match: []string{".md"}, With: []string{"nvim", "X"}}},
			nil,
			"apps: { nvim: nvim }\nrules:\n  - match: [.md]\n    with:\n      - nvim\n      - X\n",
		},
		{
			"block list, comments kept",
			"apps: { bat: bat, nvim: nvim }\nrules:\n  - match: [.md]\n    with:\n      - nvim # editor\n      # pager\n      - bat\n",
			map[int]Rule{0: {Match: []string{".md"}, With: []string{"X", "nvim", "bat"}}},
			nil,
			"apps: { bat: bat, nvim: nvim }\nrules:\n  - match: [.md]\n    with:\n      - X\n      - nvim # editor\n      # pager\n      - bat\n",
		},
		{
			"flow list, quotes in the names",
			"apps:\n  Dan's App: dan\n  a]b: ab\nrules:\n  - match: [.md]\n    with: [Dan's App, 'a]b'] # it's here\n",
			map[int]Rule{0: {Match: []string{".md"}, With: []string{"Dan's App", "a]b", "X"}}},
			nil,
			"apps:\n  Dan's App: dan\n  a]b: ab\n  X:\n    gui: x\nrules:\n  - match: [.md]\n    with: [Dan's App, 'a]b', X] # it's here\n",
		},
		{
			"new rule, wide dashes",
			"apps: { nvim: nvim }\nrules:\n  -   match: [.md]\n      with: [nvim]\n",
			nil,
			map[int][]Rule{0: {{Match: []string{"text/plain"}, With: []string{"X"}}}},
			"apps: { nvim: nvim }\nrules:\n  - match:\n      - text/plain\n    with:\n      - X\n  -   match: [.md]\n      with: [nvim]\n",
		},
		{
			"new rule, after a dash alone",
			"apps: { nvim: nvim }\nrules:\n-\n match: [.md]\n with: [nvim]\n",
			nil,
			map[int][]Rule{1: {{Match: []string{"text/plain"}, With: []string{"X"}}}},
			"apps: { nvim: nvim }\nrules:\n-\n match: [.md]\n with: [nvim]\n- match:\n    - text/plain\n  with:\n    - X\n",
		},
		{
			"folded list, short again",
			"apps: { nvim: nvim }\nrules:\n  - match: [.md]\n    with:\n      [\n        nvim,\n      ]\n# end\n",
			map[int]Rule{0: {Match: []string{".md"}, With: []string{"X", "nvim"}}},
			nil,
			"apps: { nvim: nvim }\nrules:\n  - match: [.md]\n    with: [X, nvim]\n# end\n",
		},
		{
			"long list, folded",
			"apps: { " + strings.Repeat("y", 70) + ": y, nvim: nvim }\nrules:\n  - match: [.md]\n    with: [nvim]\n",
			map[int]Rule{0: {Match: []string{".md"}, With: []string{"nvim", "X", strings.Repeat("y", 70)}}},
			nil,
			"apps: { " + strings.Repeat("y", 70) + ": y, nvim: nvim }\nrules:\n  - match: [.md]\n    with:\n      [\n        nvim,\n        X,\n        " + strings.Repeat("y", 70) + ",\n      ]\n",
		},
		{
			"new rule, at the end of rules",
			"apps: { nvim: nvim }\nrules:\n- match: [.md]\n  with: [nvim]\n\n# the end\n",
			nil,
			map[int][]Rule{1: {{Match: []string{"text/plain"}, With: []string{"nvim", "X"}}}},
			"apps: { nvim: nvim }\nrules:\n- match: [.md]\n  with: [nvim]\n- match:\n    - text/plain\n  with:\n    - nvim\n    - X\n\n# the end\n",
		},
		{
			"new rule, without rules",
			"apps: { nvim: nvim }",
			nil,
			map[int][]Rule{0: {{Match: []string{"text/plain"}, With: []string{"X"}}}},
			"apps: { nvim: nvim }\nrules:\n  - match:\n      - text/plain\n    with:\n      - X\n",
		},
		{
			"new rule, empty rules",
			"rules: []\napps: { nvim: nvim }\n",
			nil,
			map[int][]Rule{0: {{Match: []string{"text/plain"}, With: []string{"X"}}}},
			"rules:\n  - match:\n      - text/plain\n    with:\n      - X\napps: { nvim: nvim }\n",
		},
		{
			"new rule, match sorted, with in order",
			"rules: []\napps: { nvim: nvim }\n",
			nil,
			map[int][]Rule{0: {{Match: []string{"text/plain", ".txt"}, With: []string{"X", "nvim"}}}},
			"rules:\n  - match:\n      - .txt\n      - text/plain\n    with:\n      - X\n      - nvim\napps: { nvim: nvim }\n",
		},
		{
			"new rule, before a rule, and its comment",
			"apps: { nvim: nvim }\nrules:\n  - match: [.md]\n    with: [nvim]\n\n  # images\n  - match: [image/png, image/jpeg]\n    with: [nvim]\n",
			map[int]Rule{0: {Match: []string{".md"}, With: []string{"nvim", "X"}}},
			map[int][]Rule{1: {{Match: []string{"image/png"}, With: []string{"X", "nvim"}}}, 2: {{Match: []string{"text/plain"}, With: []string{"X"}}}},
			"apps: { nvim: nvim }\nrules:\n  - match: [.md]\n    with: [nvim, X]\n  - match:\n      - image/png\n    with:\n      - X\n      - nvim\n\n  # images\n  - match: [image/png, image/jpeg]\n    with: [nvim]\n  - match:\n      - text/plain\n    with:\n      - X\n",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			apps := x
			if !strings.Contains(tt.in, "apps:\n") {
				apps = nil // a flow apps takes none
				tt.want = strings.Replace(tt.want, "nvim: nvim }", "nvim: nvim, X: { gui: x } }", 1)
				tt.in = strings.Replace(tt.in, "nvim: nvim }", "nvim: nvim, X: { gui: x } }", 1)
			}
			got, err := editConfig([]byte(tt.in), configEdit{apps: apps, rules: tt.rules, added: tt.added})
			if err != nil || string(got) != tt.want {
				t.Errorf("editConfig() = %v\n%s\nwant\n%s", err, got, tt.want)
			}
		})
	}
	_, err := editConfig([]byte("apps: { nvim: nvim }\nrules: [{ match: [.md], with: [nvim] }]\n"), configEdit{added: map[int][]Rule{1: {{Match: []string{"text/plain"}, With: []string{"nvim"}}}}})
	if err == nil || !strings.Contains(err.Error(), "Add a rule that matches text/plain, with nvim") {
		t.Errorf("editConfig() of a flow rules = %v, want what to write by hand", err)
	}
	for _, list := range []string{"[\n      nvim, # editor\n    ]", "# the best\n      [nvim]"} {
		_, err := editConfig([]byte("apps: { nvim: nvim, bat: bat }\nrules:\n  - match: [.md]\n    with: "+list+"\n"), configEdit{rules: map[int]Rule{0: {Match: []string{".md"}, With: []string{"nvim", "bat"}}}})
		if err == nil || !strings.Contains(err.Error(), "Set the with of rule 1 to nvim, bat") {
			t.Errorf("editConfig() of %q = %v, want what to write by hand: its comment would go", list, err)
		}
	}
}

// TestSavePick checks that a pick writes its changes to the configuration, but in a dry run.
func TestSavePick(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	path := filepath.Join(dir, "ouvrir", "config.yaml")
	const yaml = "apps:\n  nvim: { cmd: nvim, alias: vi }\n\nrules:\n  - match: [text/markdown]\n    with: [vi]\n"
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	c := mustParse(t, yaml)
	ghostwriter := foundApp{name: "org.kde.ghostwriter", id: "org.kde.ghostwriter", App: App{Flatpak: "org.kde.ghostwriter", kind: "flatpak", value: "org.kde.ghostwriter"}}
	g := &group{names: []string{"nvim"}, files: []string{"a.md"}, mimes: []string{"text/markdown"}}
	_, e, err := c.pickAll([]*group{g}, func(*group) (choice, error) { return choice{app: ghostwriter, save: true, first: true}, nil })
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := save(e, Options{DryRun: true, Err: &out}); err != nil || readFile(t, path) != yaml || !strings.Contains(out.String(), "would update") {
		t.Errorf("dry run: %v, %q, the file must stay as it is", err, out.String())
	}
	out.Reset()
	if err := save(e, Options{Err: &out}); err != nil || !strings.Contains(out.String(), "added ghostwriter; ghostwriter is the default") {
		t.Fatalf("save() = %v, %q", err, out.String())
	}
	want := "apps:\n  nvim: { cmd: nvim, alias: vi }\n  ghostwriter:\n    flatpak: org.kde.ghostwriter\n\nrules:\n  - match: [text/markdown]\n    with: [ghostwriter, vi]\n"
	if got := readFile(t, path); got != want {
		t.Errorf("config =\n%s\nwant\n%s", got, want)
	}
	// The rule edited by hand during the pick: writing the with read before would lose bat.
	e = configEdit{rules: map[int]Rule{0: {Match: []string{"text/markdown"}, With: []string{"nvim"}}}, base: mustParse(t, yaml).Rules}
	edited := strings.Replace(strings.Replace(yaml, "with: [vi]", "with: [vi, bat]", 1), "alias: vi }\n", "alias: vi }\n  bat: bat\n", 1)
	if _, err := editConfig([]byte(edited), e); err == nil {
		t.Error("editConfig() of rules changed since must fail: it would drop bat")
	}
}

// TestEditConfigRemove checks that removed applications leave apps and the with lists, that
// a rule left without any goes, and that the comments of what follows stay.
func TestEditConfigRemove(t *testing.T) {
	const in = `apps:
  # terminal
  nvim: { cmd: nvim, alias: vi }
  bat:
    cmd: bat
    args: [--paging=always]

  # images
  Image Viewer: { gui: loupe, alias: loupe }

rules:
  - match: [.md]
    with: [vi, bat]
  # only bat
  - match: [text/*]
    with:
      - bat
  - match: [image/*]
    with: [loupe, vi]
`
	c := mustParse(t, in)
	e := c.removal([]string{"bat", "Image Viewer"})
	got, err := editConfig([]byte(in), e)
	const want = `apps:
  # terminal
  nvim: { cmd: nvim, alias: vi }

  # images

rules:
  - match: [.md]
    with: [vi]
  # only bat
  - match: [image/*]
    with: [vi]
`
	if err != nil || string(got) != want {
		t.Errorf("editConfig() = %v\n%s\nwant\n%s", err, got, want)
	}
	got, err = editConfig([]byte(in), c.removal([]string{"nvim", "bat", "Image Viewer"}))
	if err != nil || strings.Contains(string(got), "match") || strings.Contains(string(got), "cmd") {
		t.Errorf("editConfig() of all = %v\n%s", err, got)
	}
	_, err = editConfig([]byte("apps: { nvim: nvim, bat: bat }\n"), configEdit{removed: []string{"bat"}})
	if err == nil || !strings.Contains(err.Error(), "Remove these from apps: bat") {
		t.Errorf("editConfig() of a flow apps = %v, want what to write by hand", err)
	}
	// ouvrir adds its own xdg-open once the one of the file is gone.
	for _, n := range []string{"xdg-open", "XDG-Open"} {
		in := "apps:\n  " + n + ": { gui: firefox }\n  nvim: nvim\nrules:\n  - match: [.md]\n    with: [nvim, xdg-open]\n"
		got, err := editConfig([]byte(in), mustParse(t, in).removal([]string{n}))
		if err != nil || string(got) != "apps:\n  nvim: nvim\nrules:\n  - match: [.md]\n    with: [nvim]\n" {
			t.Errorf("editConfig() without %s = %v\n%s", n, err, got)
		}
	}
	// The comment above a name that goes stays with the next one.
	const list = "apps:\n  bat: bat\n  nvim: nvim\nrules:\n  - match: [.md]\n    with:\n      # terminal\n      - bat # pager\n      - nvim # editor\n"
	got, err = editConfig([]byte(list), mustParse(t, list).removal([]string{"bat"}))
	if err != nil || string(got) != "apps:\n  nvim: nvim\nrules:\n  - match: [.md]\n    with:\n      # terminal\n      - nvim # editor\n" {
		t.Errorf("editConfig() of a commented list = %v\n%s", err, got)
	}
	// A name and its alias in one list keep their lines.
	const twice = "apps:\n  bat: bat\n  nvim: { cmd: nvim, alias: vi }\nrules:\n  - match: [.md]\n    with:\n      - nvim # editor\n      - vi\n      - bat\n"
	got, err = editConfig([]byte(twice), mustParse(t, twice).removal([]string{"bat"}))
	if err != nil || !strings.HasSuffix(string(got), "    with:\n      - nvim # editor\n      - vi\n") {
		t.Errorf("editConfig() of a name and its alias = %v\n%s", err, got)
	}
	const flow = "apps:\n  bat: bat\n  nvim: { cmd: nvim, alias: vi }\nrules:\n  - match: [.md]\n    with: [nvim, vi, bat]\n"
	got, err = editConfig([]byte(flow), mustParse(t, flow).removal([]string{"bat"}))
	if err != nil || !strings.HasSuffix(string(got), "    with: [nvim, vi]\n") {
		t.Errorf("editConfig() of a name and its alias, on one line = %v\n%s", err, got)
	}
	_, err = editConfig([]byte("apps: { \"a\\eb\": a }\n"), configEdit{removed: []string{"a\x1bb"}})
	if err == nil || strings.Contains(err.Error(), "\x1b") {
		t.Errorf("editConfig() = %q, want the escape sequence of the name quoted", err)
	}
}

func TestDryRunTitle(t *testing.T) {
	c := mustParse(t, "apps:\n  loupe: { title: Image Viewer, gui: loupe }\n  vim: vim\n")
	for name, want := range map[string]string{"loupe": "Image Viewer: loupe /a.png &\n", "vim": "vim: vim /a.png\n"} {
		c.here = true
		var out strings.Builder
		launches := c.launchesAtOnce([]*group{{names: []string{name}, files: []string{"/a.png"}}}, false)
		if err := runAll(launches, Options{DryRun: true, Out: &out}); err != nil || out.String() != want {
			t.Errorf("dry run of %s = %q, %v, want %q", name, out.String(), err, want)
		}
	}
}
