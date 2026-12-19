package ouvrir

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// fakeMachine makes a machine of its own: a home, XDG directories and a PATH that hold
// only what the test writes. It returns the home.
func fakeMachine(t *testing.T, tools map[string]string, files map[string]string) string {
	t.Helper()
	home := t.TempDir()
	fakePath(t, tools)
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("XDG_DATA_DIRS", filepath.Join(home, "system"))
	for name, content := range files {
		p := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		mode := os.FileMode(0o600)
		if !strings.HasSuffix(name, ".desktop") {
			mode = 0o700
		}
		if err := os.WriteFile(p, []byte(strings.ReplaceAll(content, "HOME", home)), mode); err != nil {
			t.Fatal(err)
		}
	}
	return home
}

func entry(lines string) string {
	return "[Desktop Entry]\nType=Application\n" + lines + "\n"
}

func machine(t *testing.T) string {
	t.Helper()
	const magic = "\x7fELF\x02\x01\x01\x00AI\x02"
	return fakeMachine(t, map[string]string{
		"nvim": "", "vim": "", "firefox": "", "obsidian": "", "flatpak": "", "gio": "", "tool": "",
	}, map[string]string{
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
		"My-Apps/obsidian.appimage":                       "",
		"My-Apps/Krita-5.2.AppImage":                      "",
		"Elsewhere/no-extension":                          magic,
		"Elsewhere/script":                                "#!/bin/sh\n",
		".cache/skipped.AppImage":                         "",
	})
}

func TestAppKindExact(t *testing.T) {
	machine(t)
	for name, want := range map[string]string{
		"nvim":                "nvim: nvim\n",
		"firefox":             "desktop: org.mozilla.firefox\n",
		"org.mozilla.Firefox": "desktop: org.mozilla.firefox\n",
		"obsidian":            "appimage: ~/My-Apps/obsidian.appimage\n", // not the program on PATH
		"vim":                 "vim: vim\n",
		"box":                 "flatpak: org.example.Box\n",
		"odd one":             "desktop: odd\n",
		"odd.desktop":         "desktop: odd\n",
		"handler":             "desktop: hidden\n",
		"krita":               "appimage: ~/My-Apps/Krita-5.2.AppImage\n",
		"no":                  "", // no-extension is not a version of it
		"no-extension":        "appimage: ~/Elsewhere/no-extension\n",
		"fire":                "",
		"gone":                "",
		"deleted":             "",
		"script":              "",
		"skipped":             "",
		"./nvim":              "",
		"":                    "",
	} {
		checkAppKind(t, name, true, want)
	}
}

func TestAppKindPartial(t *testing.T) {
	machine(t)
	for name, want := range map[string]string{
		"nvim":        "nvim: nvim\n",
		"firefox":     "desktop: org.mozilla.firefox\n",
		"FIRE":        "desktop: org.mozilla.firefox\n",
		"obsidian":    "appimage: ~/My-Apps/obsidian.appimage\n",
		"link":        "desktop: acme-links\n",
		"acme":        "desktop: acme-links    # Links\ndesktop: com.acme.vpn  # The VPN\n", // by ID, one opens no file
		"kri":         "appimage: ~/My-Apps/Krita-5.2.AppImage\n",
		"handle":      "", // hidden from the menus
		"handler":     "desktop: hidden\n",
		"org.example": "flatpak: org.example.Box\n",
		"nvi":         "", // programs on PATH need their full name
		" ":           "",
	} {
		checkAppKind(t, name, false, want)
	}
}

func checkAppKind(t *testing.T, name string, exact bool, want string) {
	t.Helper()
	var out, stderr bytes.Buffer
	err := AppKind(name, exact, Options{Out: &out, Err: &stderr})
	if out.String() != want || (err != nil) != (want == "") {
		t.Errorf("AppKind(%q, %v) = %q, %v, want %q", name, exact, out.String(), err, want)
	}
	if hint := strings.Contains(stderr.String(), "- --no-sandbox"); hint != (name == "obsidian") {
		t.Errorf("AppKind(%q, %v) reported %q", name, exact, stderr.String())
	}
}

func names(apps []foundApp) []string {
	out := make([]string, len(apps))
	for i, a := range apps {
		out[i] = a.name
	}
	return out
}

func TestScan(t *testing.T) {
	machine(t)
	c := mustParse(t, "apps: { ff: { desktop: org.mozilla.firefox }, vim: nvim, box: { desktop: org.example.Box }, h: { desktop: hidden } }")
	var opens, noFiles, configured []string
	for _, a := range c.scan() {
		switch {
		case a.configured:
			configured = append(configured, a.name)
		case a.opensFiles:
			opens = append(opens, a.name)
		default:
			noFiles = append(noFiles, a.name)
		}
	}
	for _, tt := range []struct {
		name      string
		got, want []string
	}{
		{"new", opens, []string{"Krita-5.2", "acme-links", "no-extension", "obsidian", "odd", "vim-cmd"}},
		{"no files", noFiles, []string{"com.acme.vpn", "settings"}},
		{"configured", configured, []string{"box", "ff", "h"}}, // even hidden from the menus
	} {
		if got := slices.Sorted(slices.Values(tt.got)); !slices.Equal(got, tt.want) {
			t.Errorf("%s = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestShortID(t *testing.T) {
	for id, want := range map[string]string{
		"org.gnome.Maps":                 "Maps",
		"proton.vpn.app.gtk":             "vpn",
		"org.gnome.seahorse.Application": "seahorse",
		"com.spotify.Client":             "spotify",
		"org.example.Viewer.Gtk3":        "Viewer",
		"org.gnome.Rhythmbox3":           "Rhythmbox3",
		"org.kde.plasma.desktop":         "org.kde.plasma.desktop",
		"org.mate.Default":               "org.mate.Default",
		"gnome":                          "gnome",
		"vivaldi-stable":                 "vivaldi-stable",
	} {
		if got := shortID(id); got != want {
			t.Errorf("shortID(%q) = %q, want %q", id, got, want)
		}
	}
}

func TestKeyed(t *testing.T) {
	c := mustParse(t, "apps: { Maps: maps }")
	var apps []foundApp
	for _, id := range []string{"org.gnome.Maps", "org.gnome.Boxes", "org.gnome.Files", "org.kde.Files", "org.example.vim", "vim", "plain"} {
		apps = append(apps, foundApp{id: id, name: id, App: App{Desktop: id}})
	}
	apps = append(apps, foundApp{id: "~/Krita-5.2.AppImage", name: "Krita-5.2", App: App{AppImage: "~/Krita-5.2.AppImage"}})
	got := map[string]string{}
	for key, a := range c.keyed(apps) {
		got[key] = a.Desktop + a.AppImage
	}
	want := map[string]string{
		"org.gnome.Maps":  "org.gnome.Maps", // Maps is in the configuration
		"Boxes":           "org.gnome.Boxes",
		"org.gnome.Files": "org.gnome.Files", // two new Files
		"org.kde.Files":   "org.kde.Files",
		"org.example.vim": "org.example.vim",
		"vim":             "vim",
		"plain":           "plain",
		"Krita-5.2":       "~/Krita-5.2.AppImage",
	}
	if !maps.Equal(got, want) {
		t.Errorf("keyed() = %v, want %v", got, want)
	}
}

func TestAppList(t *testing.T) {
	apps := []foundApp{
		{name: "z.maps", id: "z.maps", title: "Maps", opensFiles: true, App: App{kind: "flatpak"}},
		{name: "kdrive", id: "kdrive", title: "kDrive", opensFiles: true, App: App{kind: "appimage"}},
		{name: "kdrive2", id: "a.kdrive", title: "kDrive", opensFiles: true, App: App{kind: "desktop"}},
		{name: "vpn", id: "vpn", title: "VPN", App: App{kind: "desktop"}},
		{name: "ff", id: "firefox", title: "Firefox", opensFiles: true, configured: true, App: App{kind: "desktop"}},
	}
	var m tea.Model = newAppList(apps)
	press := func(keys ...string) appList {
		for _, k := range keys {
			msg := tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
			switch k {
			case "enter":
				msg = tea.KeyPressMsg{Code: tea.KeyEnter}
			case "esc":
				msg = tea.KeyPressMsg{Code: tea.KeyEscape}
			case "space":
				msg = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
			}
			m, _ = m.Update(msg)
		}
		return m.(appList)
	}
	check := func(step string, want ...string) {
		t.Helper()
		if got := names(m.(appList).rows); !slices.Equal(got, want) {
			t.Errorf("%s: rows = %q, want %q", step, got, want)
		}
	}
	check("by name", "ff", "kdrive", "kdrive2", "z.maps")
	if strings.Contains(m.View().Content, "a.kdrive") {
		t.Error("the app IDs show at first")
	}
	press("space", "j", "space", "s") // ff is configured: not selectable; same name twice: one selected
	check("by kind", "kdrive", "ff", "kdrive2", "z.maps")
	press("s")
	check("by name again: the app IDs are hidden", "ff", "kdrive", "kdrive2", "z.maps")
	press("i", "s", "s")
	check("by app ID", "kdrive2", "ff", "kdrive", "z.maps")
	if l := m.(appList); !strings.Contains(l.View().Content, "a.kdrive") || l.rows[l.cursor].name != "kdrive" {
		t.Error("the app IDs must show, and the cursor stay on its application")
	}
	press("i")
	check("by name once the app IDs are hidden", "ff", "kdrive", "kdrive2", "z.maps")
	press("a")
	check("all", "ff", "kdrive", "kdrive2", "z.maps", "vpn")
	press("G", "space", "a")
	check("selected stays", "ff", "kdrive", "kdrive2", "z.maps", "vpn")
	press("space")
	press("a", "a")
	press("/", "z", ".", "m", "enter") // the hidden IDs filter too
	check("filtered", "z.maps")
	press("space", "s")
	check("sorted while filtered", "z.maps")
	press("esc")
	check("filter cleared, by kind", "kdrive", "ff", "kdrive2", "z.maps")
	if l := press("enter"); l.cancelled || !l.closed || !l.selected["kdrive"] || l.selected["kdrive2"] || !l.selected["z.maps"] || l.selected["ff"] || l.selected["vpn"] {
		t.Errorf("selected = %v, cancelled = %v, want kdrive and z.maps", l.selected, l.cancelled)
	}
	m = newAppList(apps)
	if l := press("esc"); !l.cancelled {
		t.Error("esc without a filter must cancel")
	}
}

func TestSaveApps(t *testing.T) {
	home := machine(t)
	found := map[string]App{}
	for _, a := range mustParse(t, "").scan() {
		found[a.name] = a.App
	}
	apps := map[string]App{"obsidian": found["obsidian"], "odd": found["odd"], "vim": found["vim"]}
	const added = `
  obsidian:
    appimage: ~/My-Apps/obsidian.appimage
    args:
      - --no-sandbox
    env:
      DESKTOPINTEGRATION: "1"
  odd:
    desktop: odd
  vim: vim
`
	wide := strings.NewReplacer("\n      ", "\n            ", "\n    ", "\n        ", "\n  ", "\n    ").Replace(added)
	const rules = "rules:\n  - match: [.md]\n    with: [nvim]\n"
	for name, tt := range map[string]struct{ before, after string }{
		"block": {
			"# mine\n\napps:\n    # editors\n    nvim: nvim   # the best\n    # last\n\n# which opens what\n" + rules,
			"# mine\n\napps:\n    # editors\n    nvim: nvim   # the best\n    # last" + wide + "\n# which opens what\n" + rules,
		},
		"apps last":          {rules + "apps:\n  nvim: nvim", rules + "apps:\n  nvim: nvim" + added},
		"multi-line command": {"apps:\n  nvim:\n    shell: |\n      nvim %F\n      # end\n\n" + rules, "apps:\n  nvim:\n    shell: |\n      nvim %F\n      # end" + added + "\n" + rules},
		"no apps":            {"# mine", "# mine\napps:" + added},
		"empty apps":         {"apps:\nrules: []\n", "apps:" + added + "rules: []\n"},
		"flow apps":          {"apps: { nvim: nvim }\n", ""},
		"flow document":      {"{ rules: [] }\n", ""},
	} {
		// A link, as dotfiles managers make: it must survive.
		target, link := filepath.Join(home, "dotfiles.yaml"), filepath.Join(home, "link.yaml")
		if err := os.WriteFile(target, []byte(tt.before), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(link)
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		err := saveApps(link, apps, Options{Out: &bytes.Buffer{}})
		if tt.after == "" {
			if err == nil || !strings.Contains(err.Error(), "odd:\n  desktop: odd\n") || readFile(t, target) != tt.before {
				t.Errorf("%s: error = %v, want one with the lines to add, and the file unchanged", name, err)
			}
			continue
		}
		if got := readFile(t, target); err != nil || got != tt.after {
			t.Errorf("%s: %v, got\n%s\nwant\n%s", name, err, got, tt.after)
		}
		if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Errorf("%s: the link was replaced", name)
		}
		// Each write keeps a backup named to the second.
		backups, _ := filepath.Glob(target + ".*.bak")
		for _, b := range backups {
			_ = os.Remove(b)
		}
	}
	path := filepath.Join(home, "new", "config.yaml")
	if err := saveApps(path, apps, Options{Out: &bytes.Buffer{}}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); !strings.HasPrefix(got, "# yaml-language-server: $schema=") {
		t.Errorf("new file = %q, want the modeline first", got)
	}
}
