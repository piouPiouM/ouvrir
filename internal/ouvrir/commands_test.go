package ouvrir

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestOpenDefaults(t *testing.T) {
	configured(t, behaviorConfig)
	var out, stderr bytes.Buffer
	opts := Options{Out: &out, Err: &stderr, DryRun: true, Terminal: TerminalHere}
	if err := Open([]string{"a.md", "b.png", "none.md"}, false, opts); err != nil {
		t.Fatal(err)
	}
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if want := "Image Viewer: loupe " + dir + "/b.png &\nnvim: nvim a.md none.md\n"; out.String() != want {
		t.Errorf("Open() prints %q, want %q", out.String(), want)
	}
	if want := "ouvrir: none.md: no such file\n"; stderr.String() != want {
		t.Errorf("Open() reports %q, want %q", stderr.String(), want)
	}
}

func TestSchemaWithoutConfig(t *testing.T) {
	configured(t, "apps: { nvim: nvim }\nrules: [{ match: [.md], with: [other] }]\n")
	var out, stderr bytes.Buffer
	if err := Schema(Options{Out: &out, Err: &stderr}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"title": "ouvrir configuration"`) || strings.Contains(out.String(), `"const": "nvim"`) {
		t.Errorf("Schema() = %.300s, want a schema that offers no application", out.String())
	}
	if got := stderr.String(); !strings.HasPrefix(got, "ouvrir: ") || !strings.HasSuffix(got, "\nThe schema offers no application.\n") {
		t.Errorf("Schema() reports %q", got)
	}
}

func TestScanFindsNothing(t *testing.T) {
	path := configured(t, "apps: {}\n")
	var out bytes.Buffer
	if err := Scan(Options{Out: &out}); err != nil || out.String() != "No application found.\n" {
		t.Errorf("Scan() = %v, %q", err, out.String())
	}
	if got := readFile(t, path); got != "apps: {}\n" {
		t.Errorf("Scan() changed the configuration to %q", got)
	}
}

// backupTime is the date in the name of a backup.
var backupTime = regexp.MustCompile(`\d{8}-\d{6}`)

func TestInitMessages(t *testing.T) {
	path := configured(t, "apps: {}\n")
	lists := map[string]string{
		filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "mimeapps.list"):                "[Default Applications]\nimage/png=viewer.desktop\nimage/jpeg=viewer.desktop\ntext/plain=gone.desktop\n",
		filepath.Join(os.Getenv("XDG_DATA_HOME"), "applications", "viewer.desktop"): "[Desktop Entry]\nName=Viewer\n",
	}
	for file, content := range lists {
		if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := Init(true, "", Options{Out: &out}); err != nil {
		t.Fatal(err)
	}
	want := "Wrote 2 file types and 1 applications to " + path + "\nThe previous file is " + path + ".TIME.bak\n"
	if got := backupTime.ReplaceAllString(out.String(), "TIME"); got != want {
		t.Errorf("Init() prints %q, want %q", got, want)
	}
	if got := readFile(t, path); !strings.Contains(got, "  viewer:\n    title: Viewer\n    desktop: viewer\n") || strings.Contains(got, "gone") {
		t.Errorf("Init() writes %s", got)
	}
}

// escapes are the styles of a view.
var escapes = regexp.MustCompile("\x1b\\[[0-9;:]*m")

// screen returns the lines of the view of list in a window of 90 columns, without their
// styles nor the spaces that end them.
func screen(list appList, keys ...string) string {
	var model tea.Model = list
	model, _ = model.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	for _, key := range keys {
		model, _ = model.Update(keyPress(key))
	}
	lines := strings.Split(escapes.ReplaceAllString(model.View().Content, ""), "\n")
	for index, line := range lines {
		lines[index] = strings.TrimRight(line, " ")
	}
	return strings.Join(lines, "\n")
}

func TestScreens(t *testing.T) {
	apps := []foundApp{
		{App: App{kind: "gui", value: "loupe"}, name: "loupe", title: "Image Viewer", id: "org.Loupe", opensFiles: true},
		{App: App{kind: "cmd", value: "nvim"}, name: "nvim", title: "Neovim", id: "nvim", opensFiles: true, configured: true},
		{App: App{kind: "gui", value: "clock"}, name: "clock", title: "Clock", id: "org.Clock"},
	}
	offered := []foundApp{apps[1], apps[0]}
	offered[0].unruled = true
	for name, tt := range map[string]struct{ got, want string }{
		"scan": {screen(newAppList(apps)), `
Add to the configuration, or remove from it
2 of 2 applications · 0 selected · 0 removed
      Name ↓        Kind
> [ ] Image Viewer  gui
  [✓] Neovim        cmd   in config

space select • / filter • s sort by kind • i show app IDs • a show 1 more that take no fil
enter save • esc cancel
`},
		"scan all": {screen(newAppList(apps), "a", "i", "space", "down", "down", "x"), `
Add to the configuration, or remove from it
3 of 3 applications · 1 selected · 1 removed
      Name ↓        Kind                 App ID
  [ ] Clock         gui   takes no file  org.Clock
  [✓] Image Viewer  gui                  org.Loupe
> [✗] Neovim        cmd   in config      nvim

space select • / filter • s sort by kind • i hide app IDs • a hide those that take no file
enter save • esc cancel
`},
		"scan filter": {screen(newAppList(apps), "/", "n", "v"), `
Add to the configuration, or remove from it
/nv   1 of 2 applications · 0 selected · 0 removed
      Name ↓        Kind
> [✓] Neovim        cmd   in config

enter keep the filter • esc clear it
`},
		"pick": {screen(newPickList(offered, []string{"a.md", "b\x1b.md"})), `
Open with
a.md
"b\x1b.md"
2 of 2 applications
  Name          Kind  Runs
> Neovim        cmd   nvim   not in rules
  Image Viewer  gui   loupe  not in config

↑↓ move • / filter • i show app IDs
enter open • o open, add to the rules • d open, make it the default • esc cancel
`},
		"pick another": {screen(newPickList(offered, []string{"a.md"}), "down"), `
Open with
a.md
2 of 2 applications
  Name          Kind  Runs
  Neovim        cmd   nvim   not in rules
> Image Viewer  gui   loupe  not in config

↑↓ move • / filter • i show app IDs
enter open • o open, add to the configuration • d open, make it the default • esc cancel
`},
	} {
		if got := "\n" + tt.got + "\n"; got != tt.want {
			t.Errorf("%s:%s", name, got)
		}
	}
}
