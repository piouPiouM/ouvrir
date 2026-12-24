package ouvrir_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pioupioum/ouvrir/internal/ouvrir"
)

// installed are the applications of the machine in the tests of info app.
var installed = map[string]string{
	"system/applications/org.mozilla.firefox.desktop": entry("Name=Firefox\nExec=firefox %u"),
	"data/applications/obsidian.desktop":              entry("Name=Obsidian\nExec=env DESKTOPINTEGRATION=1 \"HOME/My-Apps/obsidian.appimage\" --no-sandbox %U"),
	"system/applications/vim.desktop":                 entry("Name=Vim\nExec=vim %F\nTerminal=true"),
	"system/applications/org.example.Box.desktop":     entry("Name=Box\nExec=/usr/bin/flatpak run org.example.Box @@ %f @@\nX-Flatpak=org.example.Box"),
	"system/applications/odd.desktop":                 entry("Name=Odd One\nExec=tool --open=%f --last"),
	"system/applications/settings.desktop":            entry("Name=Settings\nExec=tool"),
	"system/applications/acme-links.desktop":          entry("Name=Links\nExec=tool %u\nMimeType=x-scheme-handler/tool;"),
	"system/applications/com.acme.vpn.desktop":        entry("Name=The VPN\nExec=tool"),
	"system/applications/hidden.desktop":              entry("Name=Handler\nExec=tool %f\nNoDisplay=true"),
	"system/applications/uninstalled.desktop":         entry("Name=Gone\nExec=gone %f"),
	"system/applications/org.example.Deleted.desktop": entry("Name=Deleted\nExec=tool %f"),
	"data/applications/org.example.Deleted.desktop":   entry("Name=Deleted\nExec=tool %f\nHidden=true"),
	"data/applications/org.telegram.desktop.desktop":  entry("Name=Telegram\nComment=a\\,b\nStartupNotify=\nExec=tool -- %u"), // invalid keys, not in use
	"system/applications/org.gnome.Loupe.desktop":     entry("Name=Loupe\nExec=loupe %U"),
	"system/applications/stale.desktop":               entry("Name=Stale\nExec=gone --open=%f"),
	"system/applications/noexec.desktop":              entry("Name=Nothing"),
	"system/applications/photo.desktop":               entry("Name=Image\nName[fr]=Photo\nExec=HOME/My-Apps/obsidian.appimage --photo %f"),
	"My-Apps/obsidian.appimage":                       "",
	"My-Apps/Krita-5.2.AppImage":                      "",
	"Elsewhere/no-extension":                          "\x7fELF\x02\x01\x01\x00AI\x02",
	"Elsewhere/script":                                "#!/bin/sh\n",
	".cache/skipped.AppImage":                         "",
}

const installedTools = "nvim vim firefox obsidian flatpak tool loupe"

func appKind(name string, exact bool) func(ouvrir.Options) error {
	return func(opts ouvrir.Options) error { return ouvrir.AppKind(name, exact, opts) }
}

func TestAppKind(t *testing.T) {
	m := newMachine(t, installedTools, installed)
	m.enter(t)
	t.Setenv("LANGUAGE", "fr:en")
	for name, want := range map[string]string{
		"nvim": "nvim: nvim\n", "firefox": "desktop: org.mozilla.firefox\n", "org.mozilla.Firefox": "desktop: org.mozilla.firefox\n", "obsidian": `appimage: ~/My-Apps/obsidian.appimage
stderr: With the options of its desktop entry:
obsidian:
  appimage: ~/My-Apps/obsidian.appimage
  args:
    - --no-sandbox
  env:
    DESKTOPINTEGRATION: "1"
`, "vim": "vim: vim\n", "box": `flatpak: org.example.Box
stderr: With the options of its desktop entry:
org.example.Box:
  flatpak: org.example.Box
  each: true
`, "odd one": "desktop: odd\n", "odd.desktop": "desktop: odd\n", "handler": "desktop: hidden\n", "krita": "appimage: ~/My-Apps/Krita-5.2.AppImage\n",
		"no": "error: no application no: no desktop entry, program on PATH or AppImage has this name\n", "no-extension": "appimage: ~/Elsewhere/no-extension\n", "fire": "error: no application fire: no desktop entry, program on PATH or AppImage has this name\n", "gone": "error: no application gone: no desktop entry, program on PATH or AppImage has this name\n", "deleted": "error: no application deleted: no desktop entry, program on PATH or AppImage has this name\n", "script": "error: no application script: no desktop entry, program on PATH or AppImage has this name\n", "skipped": "error: no application skipped: no desktop entry, program on PATH or AppImage has this name\n", "stale": "error: no application stale: no desktop entry, program on PATH or AppImage has this name\n", "nothing": "error: no application nothing: no desktop entry, program on PATH or AppImage has this name\n", "photo": `appimage: ~/My-Apps/obsidian.appimage
stderr: With the options of its desktop entry:
photo:
  appimage: ~/My-Apps/obsidian.appimage
  args:
    - --photo
  each: true
`,
		"org.telegram.desktop": "desktop: org.telegram.desktop\n", "org.telegram.desktop.desktop": "desktop: org.telegram.desktop\n", "Krita-5.2.AppImage": "appimage: ~/My-Apps/Krita-5.2.AppImage\n", "./nvim": "error: no application ./nvim: no desktop entry, program on PATH or AppImage has this name\n", "": "error: the name of the application is empty\n",
	} {
		same(t, "info app --exact "+name, m.text(m.run(ouvrir.Options{}, appKind(name, true))), want)
	}
	for name, want := range map[string]string{
		"nvim": "nvim: nvim\n", "FIRE": "desktop: org.mozilla.firefox\n", "link": "desktop: acme-links\n", "acme": `desktop: acme-links    # Links
desktop: com.acme.vpn  # The VPN
`, "kri": "appimage: ~/My-Apps/Krita-5.2.AppImage\n", "handle": "error: no application handle: no desktop entry, program on PATH or AppImage has this name\n", "handler": "desktop: hidden\n", "org.example": `flatpak: org.example.Box
stderr: With the options of its desktop entry:
org.example.Box:
  flatpak: org.example.Box
  each: true
`, "nvi": "error: no application nvi: no desktop entry, program on PATH or AppImage has this name\n", " ": "error: the name of the application is empty\n",
	} {
		same(t, "info app "+name, m.text(m.run(ouvrir.Options{}, appKind(name, false))), want)
	}
}

// TestAppKindExec checks which Exec lines the configuration can say as a command.
func TestAppKindExec(t *testing.T) {
	for line, want := range map[string]string{
		"tool %F": "app: tool\n",
		"tool -a %i %c %k %f": `app: tool
stderr: With the options of its desktop entry:
app:
  cmd: tool
  args:
    - -a
  each: true
`,
		`env A=1 B= "tool" x %u`: `app: tool
stderr: With the options of its desktop entry:
app:
  cmd: tool
  args:
    - x
  env:
    A: "1"
    B: ""
  each: true
`,
		"/usr/bin/env tool %f": `app: tool
stderr: With the options of its desktop entry:
app:
  cmd: tool
  each: true
`,
		"env -i tool %f":      "desktop: app\n",
		"env A=1":             "desktop: app\n",
		"tool %f --last":      "desktop: app\n",
		"tool --open=%f":      "desktop: app\n",
		`"HOME/my tool" x %f`: "desktop: app\n",
		"":                    "error: no application app: no desktop entry, program on PATH or AppImage has this name\n",
	} {
		m := newMachine(t, "tool env", map[string]string{"data/applications/app.desktop": entry("Name=App\nTerminal=true\nExec=" + line), "my tool": ""})
		m.enter(t)
		same(t, "info app with Exec="+line, m.text(m.run(ouvrir.Options{}, appKind("app", true))), want)
	}
}

// TestAppImageOnPath checks that an AppImage on PATH is no terminal application.
func TestAppImageOnPath(t *testing.T) {
	m := newMachine(t, "", map[string]string{"tools/krita": "\x7fELF\x02\x01\x01\x00AI\x02"})
	m.enter(t)
	t.Setenv("PATH", filepath.Join(m.home, "tools"))
	for _, exact := range []bool{true, false} {
		same(t, "info app krita", m.text(m.run(ouvrir.Options{}, appKind("krita", exact))), "appimage: ~/tools/krita\n")
	}
}

func TestInstalledNames(t *testing.T) {
	m := newMachine(t, installedTools, installed)
	// A broken link hides nothing.
	if err := os.Symlink("gone.desktop", filepath.Join(m.home, "data", "applications", "odd.desktop")); err != nil {
		t.Fatal(err)
	}
	m.enter(t)
	same(t, "installed names", strings.Join(ouvrir.InstalledNames(), "\n"), `Box	Box
Image	Image
Krita-5.2	~/My-Apps/Krita-5.2.AppImage
Links	Links
Loupe	Loupe
Telegram	Telegram
acme-links	Links
desktop	Telegram
firefox	Firefox
no-extension	~/Elsewhere/no-extension
obsidian	Obsidian
odd	Odd One
photo	Image
settings	Settings
vim	Vim
vpn	The VPN`)
	empty := newMachine(t, "", nil)
	empty.enter(t)
	same(t, "installed names of an empty machine", strings.Join(ouvrir.InstalledNames(), "\n"), "")
}

// TestScanFindsNothing checks that the scan needs no terminal to say so.
func TestScanFindsNothing(t *testing.T) {
	m := newMachine(t, "", nil)
	m.enter(t)
	same(t, "scan", m.text(m.run(ouvrir.Options{}, ouvrir.Scan)), "No application found.\n")
	m.write(t, configFile, "apps: [\n")
	same(t, "scan with a broken configuration", m.text(m.run(ouvrir.Options{}, ouvrir.Scan)), "error: HOME/.config/ouvrir/config.yaml: yaml: line 1: did not find expected node content\n")
}

func initialize(yes bool, output string) func(ouvrir.Options) error {
	return func(opts ouvrir.Options) error { return ouvrir.Init(yes, output, opts) }
}

// TestInitPreview checks the configuration made from the mimeapps.list files: the lists of
// the desktop first, installed applications only, and files only.
func TestInitPreview(t *testing.T) {
	files := map[string]string{
		".config/test-mimeapps.list": "[Default Applications]\ntext/markdown=org.a.Edit.desktop\n",
		".config/mimeapps.list": "# comment\n[Default Applications]\ntext/markdown=org.gnome.Loupe.desktop\nimage/png=gone.desktop;org.gnome.Loupe.desktop;\n" +
			"x-scheme-handler/http=foot.desktop\nx-content/audio=foot.desktop\ntext/plain=org.a.Edit.desktop;org.b.Edit.desktop\napplication/pdf=Zotero.desktop;zotero.desktop\nodd line\n" +
			"[Added Associations]\nimage/png=org.a.Edit.desktop;org.gnome.Loupe.desktop;dropped.desktop\napplication/vnd.oasis.opendocument.text=writer.desktop\napplication/vnd.oasis.opendocument.text,odd=writer.desktop\ntext/rtf=writer.desktop\n" +
			"[Removed Associations]\nimage/png=dropped.desktop;\n",
		"data/applications/mimeapps.list": "[Default Applications]\ntext/html=vivaldi-stable.desktop;foot.desktop\ntext/x-notes=org.c.Notes.desktop;org.d.notes.desktop\ntext/x-gone=gone.desktop\n",
	}
	for id, name := range map[string]string{
		"org.gnome.Loupe": "Image Viewer\nName[fr]=Visionneuse", "org.a.Edit": "Text Editor", "org.b.Edit": "Text Editor", "vivaldi-stable": "Vivaldi", "foot": "", "org.c.Notes": "Notes",
		"org.d.notes": "notes", "Zotero": "Zotero", "zotero": "Zotero", "writer": "Writer", "dropped": "Dropped",
	} {
		files["data/applications/"+id+".desktop"] = "[Desktop Entry]\nName=" + name + "\n"
	}
	m := newMachine(t, "xdg-open", files)
	m.enter(t)
	t.Setenv("XDG_CURRENT_DESKTOP", "Test:Other")
	t.Setenv("LANGUAGE", "fr")
	got := m.run(ouvrir.Options{DryRun: true}, initialize(false, ""))
	same(t, "init -n", m.text(got), `# yaml-language-server: $schema=./config.schema.json
# Generated by ouvrir init from the mimeapps.list files.

version: 2

# How the commands work, by command: every setting is optional.
settings:
  pick:
    suggestions: true # also offer installed applications that no rule gives
  scan:
    removeWithoutConfirmation: false # info scan asks before removing applications

apps:
  foot:
    title: foot
    desktop: foot
  loupe:
    title: Visionneuse
    desktop: org.gnome.Loupe
  org.a.edit:
    title: Text Editor
    desktop: org.a.Edit
  org.b.edit:
    title: Text Editor
    desktop: org.b.Edit
  org.c.notes:
    title: Notes
    desktop: org.c.Notes
  org.d.notes:
    title: notes
    desktop: org.d.notes
  vivaldi-stable:
    title: Vivaldi
    desktop: vivaldi-stable
  writer:
    title: Writer
    desktop: writer
  zotero:
    title: Zotero
    desktop: Zotero
  zotero-desktop:
    title: Zotero
    desktop: zotero
rules:
  - match:
      - application/pdf
    with:
      - zotero
      - zotero-desktop
  - match:
      - application/vnd.oasis.opendocument.text
      - application/vnd.oasis.opendocument.text,odd
      - text/rtf
    with:
      - writer
  - match:
      - image/png
    with:
      - loupe
      - org.a.edit
  - match:
      - text/html
    with:
      - vivaldi-stable
      - foot
  - match:
      - text/markdown
    with:
      - org.a.edit
      - loupe
  - match:
      - text/plain
    with:
      - org.a.edit
      - org.b.edit
  - match:
      - text/x-notes
    with:
      - org.c.notes
      - org.d.notes
`)

	// Without any list: the settings, and no rule.
	empty := newMachine(t, "", nil)
	empty.enter(t)
	same(t, "init -n without a list", empty.text(empty.run(ouvrir.Options{DryRun: true}, initialize(false, ""))), `# yaml-language-server: $schema=./config.schema.json
# Generated by ouvrir init from the mimeapps.list files.

version: 2

# How the commands work, by command: every setting is optional.
settings:
  pick:
    suggestions: true # also offer installed applications that no rule gives
  scan:
    removeWithoutConfirmation: false # info scan asks before removing applications

apps: {}
rules: []
`)
}

// names returns the files of a directory of the home, with TIME for the date of the backups.
func (m machine) names(t *testing.T, directory string) string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(m.home, directory))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, m.tidy(entry.Name()))
	}
	return strings.Join(names, " ")
}

const ownSchema = `{"title": "another tool"}`

// TestInit checks what init writes, and what it leaves alone.
func TestInit(t *testing.T) {
	m := newMachine(t, "xdg-open", map[string]string{
		".config/mimeapps.list":            "[Default Applications]\nimage/png=viewer.desktop\n",
		"data/applications/viewer.desktop": entry("Name=Viewer"),
	})
	m.enter(t)
	preview := m.run(ouvrir.Options{DryRun: true}, initialize(false, "")).out
	same(t, "init --yes", m.text(m.run(ouvrir.Options{}, initialize(true, ""))), "Wrote 1 file types and 1 applications to HOME/.config/ouvrir/config.yaml\n")
	same(t, "the configuration", m.read(t, configFile), preview)
	if schema := m.read(t, ".config/ouvrir/config.schema.json"); !strings.Contains(schema, `"const": "viewer"`) {
		t.Errorf("the schema next to it does not offer viewer: %.300s", schema)
	}
	same(t, "files", m.names(t, ".config/ouvrir"), "config.schema.json config.yaml")

	// The configuration there is kept, and its link and mode too. The schema of another tool
	// stays.
	m.remove(t, configFile)
	m.write(t, "dotfiles.yaml", "apps: {}\n")
	m.write(t, ".config/ouvrir/config.schema.json", ownSchema)
	target, link := filepath.Join(m.home, "dotfiles.yaml"), filepath.Join(m.home, configFile)
	if err := os.Chmod(target, 0o640); err != nil { //nolint:gosec // not the mode of a temporary file
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	same(t, "init --yes over a configuration", m.text(m.run(ouvrir.Options{}, initialize(true, ""))), `Wrote 1 file types and 1 applications to HOME/.config/ouvrir/config.yaml
The previous file is HOME/dotfiles.yaml.TIME.bak
`)
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link is gone: %v", err)
	}
	if info, err := os.Stat(target); err != nil || info.Mode().Perm() != 0o640 {
		t.Errorf("the mode changed: %v", err)
	}
	same(t, "the configuration behind the link", m.read(t, "dotfiles.yaml"), preview)
	same(t, "the schema of another tool", m.read(t, ".config/ouvrir/config.schema.json"), ownSchema)
	backups, _ := filepath.Glob(target + ".*.bak")
	if len(backups) != 1 {
		t.Fatalf("backups = %q, want one", backups)
	}
	if old, err := os.ReadFile(backups[0]); err != nil || string(old) != "apps: {}\n" {
		t.Errorf("the backup = %q, %v", old, err)
	}

	// A copy of the preview in a new file asks nothing, and leaves a schema there alone.
	copyPath := filepath.Join(m.home, "copies", "ouvrir.yaml")
	same(t, "init to a new file", m.text(m.run(ouvrir.Options{DryRun: true}, initialize(false, copyPath))), "Wrote 1 file types and 1 applications to HOME/copies/ouvrir.yaml\n")
	same(t, "the copy", m.read(t, "copies/ouvrir.yaml"), preview)
	const ours = `{"title": "ouvrir configuration"}`
	m.write(t, "copies/config.schema.json", ours)
	same(t, "init to another file", m.text(m.run(ouvrir.Options{}, initialize(false, filepath.Join(m.home, "copies", "other.yaml")))), "Wrote 1 file types and 1 applications to HOME/copies/other.yaml\n")
	same(t, "the schema of another configuration", m.read(t, "copies/config.schema.json"), ours)
	same(t, "init to a directory", m.text(m.run(ouvrir.Options{}, initialize(true, m.home))), "error: HOME is a directory: give the file path, such as HOME/config.yaml\n")
}

func migrate(yes bool) func(ouvrir.Options) error {
	return func(opts ouvrir.Options) error { return ouvrir.Migrate(yes, opts) }
}

// TestMigrateFormats checks the text of migrated configurations, that a second migration
// changes nothing, and that what the edit cannot follow stays as it is.
func TestMigrateFormats(t *testing.T) {
	for name, tt := range map[string]struct{ config, want string }{
		"as init of 1.1 writes it": {"# mine\napps:\n  Firefox:\n    desktop: org.mozilla.firefox\n    alias: firefox # web\n  Éditeur d’image GIMP:\n    desktop: gimp\n    alias: gimp\nrules:\n  - match: [image/*]\n    with: [gimp, Firefox] # both\n", `Firefox is now firefox
Éditeur d’image GIMP is now gimp
The format is now version 2
Updated HOME/.config/ouvrir/config.yaml
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
# mine
version: 2
apps:
  firefox:
    desktop: org.mozilla.firefox
    title: Firefox # web
  gimp:
    desktop: gimp
    title: Éditeur d’image GIMP
rules:
  - match: [image/*]
    with: [gimp, firefox] # both
`},
		"without alias": {"apps:\n  Image Viewer:\n    desktop: org.gnome.Loupe\n  Boxes: { flatpak: org.gnome.Boxes }\n  Vim: vim -c 'set x, y'\n  bat: bat\nsettings: { pick: { suggestions: false } }\nrules:\n  - match: [.md]\n    with:\n      # first\n      - 'Image Viewer'\n      - \"Vim\"\n      - bat\n", `Image Viewer is now loupe
Boxes is now boxes
Vim is now vim
The format is now version 2
Updated HOME/.config/ouvrir/config.yaml
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
version: 2
apps:
  loupe:
    title: Image Viewer
    desktop: org.gnome.Loupe
  boxes: { title: Boxes, flatpak: org.gnome.Boxes }
  vim: { title: Vim, cmd: 'vim -c ''set x, y''' }
  bat: bat
settings: { pick: { suggestions: false } }
rules:
  - match: [.md]
    with:
      # first
      - loupe
      - vim
      - bat
`},
		"names that differ by case": {"apps: { Vim: vim, vim: nvim, X: { cmd: a, alias: VIM } }\nrules: [{ match: [.md], with: [Vim, vim, VIM] }]\n", `Vim is now vim-cmd-cmd
X is now vim-cmd
The format is now version 2
Updated HOME/.config/ouvrir/config.yaml
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
version: 2
apps: { vim-cmd-cmd: { title: Vim, cmd: vim }, vim: nvim, vim-cmd: { cmd: a, title: X } }
rules: [{ match: [.md], with: [vim-cmd-cmd, vim, vim-cmd] }]
`},
		"alias removed only": {"apps:\n  vim: { cmd: vim, alias: vim }\n  bat: { alias: bat, cmd: bat }\n  less:\n    alias: less\n    cmd: less\n  loupe: { title: Loupe, gui: loupe, alias: loupe }\n  xdg-open: { gui: firefox, alias: web }\nrules: [{ match: [.md], with: [web] }]\n", `The format is now version 2
Updated HOME/.config/ouvrir/config.yaml
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
version: 2
apps:
  vim: { cmd: vim }
  bat: { cmd: bat }
  less:
    cmd: less
  loupe: { title: Loupe, gui: loupe }
  xdg-open: { gui: firefox }
rules: [{ match: [.md], with: [xdg-open] }]
`},
		"quotes and comments in a list": {"apps: { \"it's\": vim, 'a]b': vim, c: vim }\nrules: [{ match: [.md], with: [\"it's\", 'a]b', # ]\n  c] }]\n", `The format is now version 2
Updated HOME/.config/ouvrir/config.yaml
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
version: 2
apps: { "it's": vim, 'a]b': vim, c: vim }
rules: [{ match: [.md], with: ["it's", 'a]b', # ]
  c] }]
`},
		"current format": {"version: 2\napps:\n  loupe: { title: Image Viewer, gui: loupe }\n", `HOME/.config/ouvrir/config.yaml is in the current format already.
--- file
version: 2
apps:
  loupe: { title: Image Viewer, gui: loupe }
`},
		"one word, current": {"version: 2\napps: { Vim: vim }\n", `HOME/.config/ouvrir/config.yaml is in the current format already.
--- file
version: 2
apps: { Vim: vim }
`},
		"alias, current": {"version: 2\napps: { X: { cmd: x, alias: y } }\n", `X is now y
Updated HOME/.config/ouvrir/config.yaml
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
version: 2
apps: { y: { cmd: x, title: X } }
`},
		"after the header": {"# yaml-language-server: x\n# mine\n\n# the applications\napps: { nvim: nvim }\n", `The format is now version 2
Updated HOME/.config/ouvrir/config.yaml
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
# yaml-language-server: x
# mine

version: 2

# the applications
apps: { nvim: nvim }
`},
		"header next to the first key": {"# head\napps: { nvim: nvim }\n", `The format is now version 2
Updated HOME/.config/ouvrir/config.yaml
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
# head
version: 2
apps: { nvim: nvim }
`},
		"document marker": {"# mine\n\n---\napps: { nvim: nvim }\n", `The format is now version 2
Updated HOME/.config/ouvrir/config.yaml
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
# mine

---
version: 2
apps: { nvim: nvim }
`},
		"on one line": {"{ apps: { nvim: nvim } }\n", `The format is now version 2
Updated HOME/.config/ouvrir/config.yaml
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
{ version: 2, apps: { nvim: nvim } }
`},
		"empty, on one line": {"{}\n", `The format is now version 2
Updated HOME/.config/ouvrir/config.yaml
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
{version: 2}
`},
		"indented": {"  apps: { nvim: nvim }\n  rules: []\n", `The format is now version 2
Updated HOME/.config/ouvrir/config.yaml
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
  version: 2
  apps: { nvim: nvim }
  rules: []
`},
		"version 1": {"apps: { nvim: nvim }\nversion: 1 # old\n", `The format is now version 2
Updated HOME/.config/ouvrir/config.yaml
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
apps: { nvim: nvim }
version: 2 # old
`},
		"empty": {"", `HOME/.config/ouvrir/config.yaml is in the current format already.
--- file
`},
		"comment only": {"# mine\n", `HOME/.config/ouvrir/config.yaml is in the current format already.
--- file
# mine
`},
		"a complex key": {"apps:\n  ? |\n    Vim x\n  : vim\n", `error: HOME/.config/ouvrir/config.yaml: cannot migrate the configuration, nothing written: line 2: unexpected layout
--- file
apps:
  ? |
    Vim x
  : vim
`},
		"an anchor": {"apps:\n  &a Vim x: vim\n", `error: HOME/.config/ouvrir/config.yaml: cannot migrate the configuration, nothing written: line 2: unexpected layout
--- file
apps:
  &a Vim x: vim
`},
		"an alias of another name": {"apps: { a: { alias: b }, b: b }\n", `error: HOME/.config/ouvrir/config.yaml: cannot migrate the configuration, nothing written: apps.a: alias "b" already names the app "b"
--- file
apps: { a: { alias: b }, b: b }
`},
		"a list": {"- a\n", `error: HOME/.config/ouvrir/config.yaml: cannot migrate the configuration, nothing written: yaml: unmarshal errors:
  line 1: cannot unmarshal !!seq into ouvrir.config
--- file
- a
`},
		"a text": {"text\n", "error: HOME/.config/ouvrir/config.yaml: cannot migrate the configuration, nothing written: yaml: unmarshal errors:\n  line 1: cannot unmarshal !!str `text` into ouvrir.config\n--- file\ntext\n"},
		"not YAML": {"a: [\n", `error: HOME/.config/ouvrir/config.yaml: yaml: line 1: did not find expected node content
--- file
a: [
`},
		"newer": {"version: 9\n", `error: HOME/.config/ouvrir/config.yaml: version 9 of the format is of a newer ouvrir, this one reads up to 2: update ouvrir
--- file
version: 9
`},
		"newer, with an alias": {"version: 3\napps: { X: { cmd: x, alias: y } }\n", `error: HOME/.config/ouvrir/config.yaml: version 3 of the format is of a newer ouvrir, this one reads up to 2: update ouvrir
--- file
version: 3
apps: { X: { cmd: x, alias: y } }
`},
		"the schema of its release": {"# yaml-language-server: $schema=https://raw.githubusercontent.com/pioupioum/ouvrir/v1.1.0/config.schema.json\n# mine\n\napps: { nvim: nvim }\n", `The schema is now ./config.schema.json
The format is now version 2
Updated HOME/.config/ouvrir/config.yaml
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
# yaml-language-server: $schema=./config.schema.json
# mine

version: 2

apps: { nvim: nvim }
`},
		"indented, after the header": {"# mine\n\n  apps: { nvim: nvim }\n  rules: []\n", `The format is now version 2
Updated HOME/.config/ouvrir/config.yaml
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
# mine

  version: 2

  apps: { nvim: nvim }
  rules: []
`},
		"unknown key, current": {"version: 2\nbogus: 1\n", `error: HOME/.config/ouvrir/config.yaml: yaml: unmarshal errors:
  line 2: field bogus not found in type ouvrir.Config
--- file
version: 2
bogus: 1
`},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t, "xdg-open", map[string]string{configFile: tt.config})
			m.enter(t)
			got := m.run(ouvrir.Options{}, migrate(true))
			same(t, "migrate", m.text(got)+"--- file\n"+m.read(t, configFile), tt.want)
			if got.err != nil {
				return
			}
			again := m.run(ouvrir.Options{}, migrate(true))
			same(t, "migrate again", m.text(again), "HOME/"+configFile+" is in the current format already.\n")
		})
	}
}

// TestMigrate checks what surrounds the migration: the warning, the dry run and the backup.
func TestMigrate(t *testing.T) {
	m := newMachine(t, "xdg-open", nil)
	m.enter(t)
	same(t, "migrate without a configuration", m.text(m.run(ouvrir.Options{}, migrate(true))), "error: no configuration to migrate: HOME/.config/ouvrir/config.yaml does not exist\n")
	same(t, "the warning without a configuration", m.text(m.run(ouvrir.Options{}, ouvrir.WarnDeprecated)), "")
	const old = "apps: { Image Viewer: { gui: loupe, alias: loupe } }\n"
	m.write(t, configFile, old)
	same(t, "the warning", m.text(m.run(ouvrir.Options{}, ouvrir.WarnDeprecated)), "stderr: ouvrir: deprecated in the configuration: version 1 of the format, alias, application names of several words. It still works, and ouvrir migrate updates it.\n")
	same(t, "migrate -n", m.text(m.run(ouvrir.Options{DryRun: true}, migrate(false))), `version: 2
apps: { loupe: { gui: loupe, title: Image Viewer } }
`)
	same(t, "the configuration after a dry run", m.read(t, configFile), old)
	if got := m.run(ouvrir.Options{}, migrate(true)); got.err != nil {
		t.Fatal(got.err)
	}
	same(t, "the warning once migrated", m.text(m.run(ouvrir.Options{}, ouvrir.WarnDeprecated)), "")
	backups, _ := filepath.Glob(filepath.Join(m.home, configFile+".*.bak"))
	if len(backups) != 1 {
		t.Fatalf("backups = %q, want one", backups)
	}
	if kept, err := os.ReadFile(backups[0]); err != nil || string(kept) != old {
		t.Errorf("the backup = %q, %v", kept, err)
	}
	if slices.Contains(strings.Fields(m.names(t, ".config/ouvrir")), "config.schema.json") {
		t.Error("a configuration that names no schema got one")
	}
	t.Setenv("XDG_CONFIG_HOME", "relative")
	t.Setenv("HOME", "")
	same(t, "migrate without a configuration directory", m.text(m.run(ouvrir.Options{}, migrate(true))), "error: cannot locate the configuration: path in $XDG_CONFIG_HOME is relative\n")
}
