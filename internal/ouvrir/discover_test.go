package ouvrir

import (
	"bytes"
	"fmt"
	"image/color"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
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
		"nvim": "", "vim": "", "firefox": "", "obsidian": "", "flatpak": "", "gio": "", "tool": "", "loupe": "",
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
		"data/applications/org.telegram.desktop.desktop":  entry("Name=Telegram\nComment=a\\,b\nStartupNotify=\nExec=tool -- %u"), // invalid keys, not in use
		"system/applications/org.gnome.Loupe.desktop":     entry("Name=Loupe\nExec=loupe %U"),
		"system/applications/stale.desktop":               entry("Name=Stale\nExec=gone --open=%f"),
		"system/applications/noexec.desktop":              entry("Name=Nothing"),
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
		"stale":               "",
		"nothing":             "",

		"org.telegram.desktop":         "desktop: org.telegram.desktop\n",
		"org.telegram.desktop.desktop": "desktop: org.telegram.desktop\n",
		"Krita-5.2.AppImage":           "appimage: ~/My-Apps/Krita-5.2.AppImage\n",
		"./nvim":                       "",
		"":                             "",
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
	c := mustParse(t, "apps: { ff: { desktop: org.mozilla.firefox }, vim: nvim, loupe: { gui: loupe --new }, box: { desktop: org.example.Box }, h: { desktop: hidden } }")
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
		{"new", opens, []string{"Krita-5.2", "acme-links", "no-extension", "obsidian", "odd", "org.telegram.desktop", "vim-cmd"}},
		{"no files", noFiles, []string{"com.acme.vpn", "settings"}},
		{"configured", configured, []string{"box", "ff", "h", "loupe"}}, // even hidden from the menus
	} {
		if got := slices.Sorted(slices.Values(tt.got)); !slices.Equal(got, tt.want) {
			t.Errorf("%s = %q, want %q", tt.name, got, tt.want)
		}
	}
	// The scan removes by name: an entry has the name of the application that runs the same,
	// not of one that adds options to it.
	c = mustParse(t, "apps: { a-diff: vim -d, b-diff: { cmd: vim, args: [-d] }, vim: vim, a-view: { gui: loupe --new }, viewer: { desktop: org.gnome.Loupe } }")
	configured = nil
	for _, a := range c.scan() {
		if a.configured {
			configured = append(configured, a.name)
		}
	}
	if got := slices.Sorted(slices.Values(configured)); !slices.Equal(got, []string{"viewer", "vim"}) {
		t.Errorf("configured = %q, want viewer and vim", got)
	}
}

// TestScanXDGOpen checks that the scan offers to remove xdg-open only from a file that has it.
func TestScanXDGOpen(t *testing.T) {
	fakeMachine(t, map[string]string{"xdg-open": "", "gio": ""}, map[string]string{
		"system/applications/opener.desktop": entry("Name=Opener\nExec=xdg-open %u"),
	})
	for config, want := range map[string][]string{"": {}, "apps: { xdg-open: { gui: xdg-open } }": {"xdg-open"}} {
		if got := names(mustParse(t, config).scan()); !slices.Equal(got, want) {
			t.Errorf("scan() with %q = %q, want %q", config, got, want)
		}
	}
}

// TestOthersHere checks that the pick offers the terminal applications of the configuration
// in a terminal, even when no new one can open.
func TestOthersHere(t *testing.T) {
	fakeMachine(t, map[string]string{"vim": "", "xdg-open": ""}, map[string]string{
		"system/applications/vim.desktop": entry("Name=Vim\nExec=vim %F\nTerminal=true"),
	})
	c := mustParse(t, "apps: { vim: vim }")
	c.here = true
	if got := names(c.clone().others(nil, nil)); !slices.Equal(got, []string{"vim"}) {
		t.Errorf("others() = %q, want vim", got)
	}
}

// TestSuggestions checks that the pick suggests the applications for the type, by their
// entry or the mimeapps.list files, and that a then shows those that open other files.
func TestSuggestions(t *testing.T) {
	fakeMachine(t, map[string]string{"tool": "", "loupe": "", "gio": "", "xdg-open": ""}, map[string]string{
		"system/applications/org.gnome.Loupe.desktop": entry("Name=Image Viewer\nExec=loupe %U\nMimeType=image/png;image/jpeg;"),
		"system/applications/viewer.desktop":          entry("Name=Viewer\nExec=tool %f"),
		"system/applications/editor.desktop":          entry("Name=Editor\nExec=tool --edit %F\nMimeType=text/plain;"),
		"system/applications/hidden.desktop":          entry("Name=Hidden\nExec=tool %f\nNoDisplay=true\nMimeType=image/png;"),
		"system/applications/settings.desktop":        entry("Name=Settings\nExec=tool"),
		"system/applications/paint.desktop":           entry("Name=Paint\nExec=tool --paint %f\nMimeType=image/png;"),
		".config/mimeapps.list":                       "[Added Associations]\nimage/png=viewer.desktop;\n[Removed Associations]\nimage/png=paint.desktop;\n",
	})
	c := mustParse(t, "apps: { loupe: { gui: loupe } }") // the same program as org.gnome.Loupe
	suggested := c.suggestions("image/png")
	if got := names(suggested); !slices.Equal(got, []string{"loupe", "viewer"}) || !suggested[0].unruled || suggested[0].kind != "gui" {
		t.Errorf("suggestions(image/png) = %+v, want loupe as configured, and viewer", suggested)
	}
	if got := names(c.others([]string{"loupe"}, nil)); slices.Contains(got, "loupe") {
		t.Errorf("others() = %q, want no loupe: the rules give it", got)
	}
	// A rule may give it for some files of a type only.
	c = mustParse(t, "apps: { loupe: { gui: loupe } }\nrules: [{ match: [.png], with: [loupe] }]")
	groups, err := c.group([]string{"a.png", "b"}, true, func(string) string { return "image/png" }, c.suggestions, io.Discard)
	if err != nil || len(groups) != 2 || !slices.Equal(names(groups[0].suggested), []string{"viewer"}) || !slices.Equal(names(groups[1].suggested), []string{"loupe", "viewer"}) {
		t.Errorf("group() = %+v, %v, want loupe suggested for b only", groups, err)
	}
	c = mustParse(t, "")
	suggested = c.suggestions("image/png")
	if got := names(suggested); !slices.Equal(got, []string{"org.gnome.Loupe", "viewer"}) {
		t.Errorf("suggestions(image/png) = %q, want Loupe and viewer", got)
	}
	if got := names(c.others(nil, suggested)); !slices.Equal(got, []string{"editor", "paint"}) {
		t.Errorf("others() = %q, want editor and paint: they open files, and are not suggested", got)
	}
	// An application picked for some files is still on offer for the next ones.
	asRead := c.clone()
	c.add(suggested[1], nil)
	if got := names(asRead.others(nil, nil)); !slices.Contains(got, "viewer") {
		t.Errorf("others() after a pick of viewer = %q, want it still there", got)
	}
	if got := c.suggestions(""); got != nil {
		t.Errorf("suggestions() without a type = %q", names(got))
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
		"org.telegram.desktop":           "telegram",
		"libreoffice24.8-writer":         "libreoffice24.8-writer",
		"tool-1.2":                       "tool-1.2",
	} {
		if got := shortID(id); got != want {
			t.Errorf("shortID(%q) = %q, want %q", id, got, want)
		}
	}
}

func TestKeyed(t *testing.T) {
	c := mustParse(t, "apps: { maps: maps, Web Browser: { cmd: web, alias: epiphany } }")
	var apps []foundApp
	for _, id := range []string{"org.gnome.Maps", "org.gnome.Boxes", "org.gnome.Epiphany", "org.gnome.Files", "org.kde.Files", "org.example.vim", "vim", "plain"} {
		apps = append(apps, foundApp{id: id, name: id, App: App{Desktop: id}})
	}
	apps = append(apps, foundApp{id: "~/Krita-5.2.AppImage", name: "Krita-5.2", App: App{AppImage: "~/Krita-5.2.AppImage"}})
	got := map[string]string{}
	for key, a := range c.keyed(apps) {
		got[key] = a.Desktop + a.AppImage
	}
	want := map[string]string{
		"org.gnome.maps":     "org.gnome.Maps", // maps is in the configuration, and names ignore case
		"boxes":              "org.gnome.Boxes",
		"org.gnome.epiphany": "org.gnome.Epiphany", // epiphany is an alias in the configuration
		"org.gnome.files":    "org.gnome.Files",    // two new Files
		"org.kde.files":      "org.kde.Files",
		"org.example.vim":    "org.example.vim",
		"vim":                "vim",
		"plain":              "plain",
		"krita-5.2":          "~/Krita-5.2.AppImage",
	}
	mine := foundApp{id: "~/My App.AppImage", name: "My App", title: "My App", App: App{AppImage: "~/My App.AppImage"}}
	if got := c.keyed([]foundApp{mine}); got["my-app"].Title != "My App" {
		t.Errorf("keyed() = %v, want my-app, with its title", got)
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
			m, _ = m.Update(keyPress(k))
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
	if view := m.View().Content; strings.Contains(view, "a.kdrive") || !strings.Contains(view, "0 selected · 0 removed") {
		t.Errorf("the app IDs show at first, or the counts are wrong:\n%s", view)
	}
	if !m.(appList).selected["ff"] {
		t.Error("an application of the configuration starts selected")
	}
	press("space", "j", "space", "s") // ff is configured: unticked, removed; same name twice: one selected
	if view := m.View().Content; !strings.Contains(view, "✗") || !strings.Contains(view, "1 selected") || !strings.Contains(view, "1 removed") {
		t.Errorf("the removal does not show:\n%s", view)
	}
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
	l := press("enter")
	added, removed := l.changes()
	if l.cancelled || !l.closed || !slices.Equal(names(added), []string{"kdrive", "z.maps"}) || !slices.Equal(removed, []string{"ff"}) {
		t.Errorf("added = %q, removed = %q, cancelled = %v, want kdrive and z.maps, and ff removed", names(added), removed, l.cancelled)
	}
	m = newAppList(apps)
	press("/")
	m, _ = m.Update(tea.PasteMsg{Content: "Maps"})
	check("pasted filter", "z.maps")
	m = newAppList(apps)
	press("ctrl+a", "ctrl+a") // all, then none: ff too
	if _, removed := m.(appList).changes(); !slices.Equal(removed, []string{"ff"}) {
		t.Errorf("ctrl+a twice: removed = %q, want ff", removed)
	}
	m = newAppList(apps)
	if l := press("esc"); !l.cancelled {
		t.Error("esc without a filter must cancel")
	}
}

// keyPress returns the message of the key k: a letter, enter, esc or space.
func keyPress(k string) tea.KeyPressMsg {
	switch k {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "ctrl+a":
		return tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl}
	}
	return tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
}

func TestPickList(t *testing.T) {
	apps := []foundApp{
		{name: "nvim", title: "nvim", configured: true, App: App{kind: "cmd", value: "nvim"}},
		{name: "Viewer", id: "org.gnome.Loupe", title: "Viewer", configured: true, App: App{kind: "desktop", value: "org.gnome.Loupe"}},
		{name: "bat", title: "bat", configured: true, App: App{kind: "cmd", value: "bat --paging=always"}},
	}
	var m tea.Model = newPickList(apps, []string{"notes.md"})
	press := func(keys ...string) appList {
		for _, k := range keys {
			m, _ = m.Update(keyPress(k))
		}
		return m.(appList)
	}
	view := m.View().Content
	for _, want := range []string{"Open with", "notes.md", "bat --paging=always"} {
		if !strings.Contains(view, want) {
			t.Errorf("view lacks %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "[ ]") || strings.Contains(view, "App ID") {
		t.Errorf("view shows marks or app IDs:\n%s", view)
	}
	if l := press("space", "s", "x"); !slices.Equal(names(l.rows), []string{"nvim", "Viewer", "bat"}) || len(l.selected) > 0 {
		t.Errorf("the pick sorts or selects: rows = %q, selected = %v", names(l.rows), l.selected)
	}
	if l := press("i"); !strings.Contains(l.View().Content, "App ID") {
		t.Error("i must show the app IDs")
	}
	press("/", "g", "n", "o", "m", "e", "enter") // the app IDs filter too
	if l := press("enter"); !l.closed || l.cancelled || l.rows[l.cursor].name != "Viewer" {
		t.Errorf("picked %q, closed = %v, want Viewer", l.rows[l.cursor].name, l.closed)
	}
	if l := press("d"); l.first {
		t.Error("a key typed after enter, before the list quits, must change nothing")
	}
	// Many files and rows fit a short terminal.
	var many []foundApp
	for i := range 30 {
		many = append(many, foundApp{name: fmt.Sprint(i), title: fmt.Sprint(i), configured: true})
	}
	m = newPickList(many, []string{"1", "2", "3", "4", "5", "6", "7"})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if n := strings.Count(m.View().Content, "\n") + 1; n > 24 {
		t.Errorf("the pick takes %d lines of 24", n)
	}
	m = newPickList(apps, []string{"notes.md"})
	press("/", "z", "enter")
	if l := press("enter"); l.closed {
		t.Error("enter without a row must not close the pick")
	}
	if l := press("esc", "a"); l.showAll || strings.Contains(l.View().Content, "a show") {
		t.Error("without suggestions, a does nothing")
	}

	// The suggestions follow, and a finds the other applications once.
	suggested := foundApp{name: "org.kde.ghostwriter", id: "org.kde.ghostwriter", title: "Ghostwriter", opensFiles: true, App: App{kind: "flatpak", value: "org.kde.ghostwriter"}}
	other := foundApp{name: "org.gnome.Loupe", id: "org.gnome.Loupe", title: "Image Viewer", opensFiles: true, other: true, App: App{kind: "desktop", value: "org.gnome.Loupe"}}
	l := newPickList(append(slices.Clone(apps), suggested), []string{"notes.md"})
	runs := 0
	l.more = func() []foundApp { runs++; return []foundApp{other} }
	m = l
	if view := m.View().Content; !strings.Contains(view, "not in config") || !strings.Contains(view, "a show the other applications") {
		t.Errorf("view lacks the suggestion or the a key:\n%s", view)
	}
	long := suggested
	long.value = strings.Repeat("long ", 30)
	narrow := newPickList([]foundApp{long}, []string{"notes.md"})
	narrow.more, narrow.width = l.more, 80
	if view := narrow.View().Content; !strings.Contains(view, "not in config") {
		t.Errorf("a long command hides the tag:\n%s", view)
	}
	var cmd tea.Cmd
	m, cmd = m.Update(keyPress("a"))
	if cmd == nil || !strings.Contains(m.View().Content, "finding the other applications") {
		t.Fatal("a must find the other applications")
	}
	m, _ = m.Update(cmd())
	if got := names(m.(appList).rows); !slices.Equal(got, []string{"nvim", "Viewer", "bat", "org.kde.ghostwriter", "org.gnome.Loupe"}) {
		t.Errorf("rows after a = %q", got)
	}
	if l := press("a"); len(l.rows) != 4 || !strings.Contains(l.View().Content, "a show 1 other applications") {
		t.Errorf("a again hides the other applications: rows = %q", names(l.rows))
	}
	if m, cmd = m.Update(keyPress("a")); cmd != nil || runs != 1 {
		t.Error("the other applications are found once")
	}
	if !strings.Contains(press("G").View().Content, "o open, add to the configuration") {
		t.Error("o must show on another application")
	}
	for k, want := range map[string][2]bool{"enter": {false, false}, "o": {true, false}, "d": {false, true}} {
		l := m.(appList)
		l.closed = false
		if l, _ := l.press(keyPress(k)); !l.(appList).closed || l.(appList).save != want[0] || l.(appList).first != want[1] {
			t.Errorf("%s: closed, save, first = %v, %v, %v, want true, %v, %v", k, l.(appList).closed, l.(appList).save, l.(appList).first, want[0], want[1])
		}
	}
	if strings.Contains(press("g").View().Content, "o open") {
		t.Error("o must not show on an application of the configuration")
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
		"empty flow apps":    {"apps: {} # none\nrules: []\n", "apps: # none" + added + "rules: []\n"},
		"flow apps":          {"apps: { nvim: nvim }\n", ""},
		"flow document":      {"{ rules: [] }\n", ""},
	} {
		// A link, as dotfiles managers make: it must survive.
		target, link := filepath.Join(home, "dotfiles.yaml"), filepath.Join(home, "link.yaml")
		if err := os.WriteFile(target, []byte(tt.before), 0o640); err != nil { //nolint:gosec // not the mode of a temporary file
			t.Fatal(err)
		}
		_ = os.Remove(link)
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		err := saveScan(link, configEdit{apps: apps}, Options{Out: &bytes.Buffer{}})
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
		if info, err := os.Stat(target); err != nil || info.Mode().Perm() != 0o640 {
			t.Errorf("%s: the mode changed", name)
		}
		// Each write keeps a backup named to the second.
		backups, _ := filepath.Glob(target + ".*.bak")
		for _, b := range backups {
			_ = os.Remove(b)
		}
	}
	path := filepath.Join(home, "new", "config.yaml")
	if err := saveScan(path, configEdit{apps: apps}, Options{Out: &bytes.Buffer{}}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); !strings.HasPrefix(got, "# yaml-language-server: $schema=") {
		t.Errorf("new file = %q, want the modeline first", got)
	}
}

func TestAppImageOnPath(t *testing.T) {
	home := fakeMachine(t, nil, map[string]string{"bin/krita": "\x7fELF\x02\x01\x01\x00AI\x02"})
	t.Setenv("PATH", filepath.Join(home, "bin"))
	for _, exact := range []bool{true, false} {
		checkAppKind(t, "krita", exact, "appimage: ~/bin/krita\n") // no terminal application
	}
}

// What the entries of an application say must survive its conversion to another kind.
func TestDesktopApps(t *testing.T) {
	home := fakeMachine(t, map[string]string{"gio": "", "flatpak": "", "tool": ""}, map[string]string{
		"data/applications/image.desktop":           entry("Name=Image\nName[fr]=Photo\nExec=HOME/image.AppImage %f"),
		"data/applications/term.desktop":            entry("Name=Term\nExec=tool %u\nTerminal=true"),
		"data/applications/org.example.Box.desktop": entry("Name=Box\nExec=flatpak run org.example.Box @@u %u @@\nX-Flatpak=org.example.Box"),
		"system/applications/linked.desktop":        entry("Name=Linked\nExec=tool %f"),
		"image.AppImage":                            "",
	})
	if err := os.Symlink("gone.desktop", filepath.Join(home, "data", "applications", "linked.desktop")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LANGUAGE", "fr:en")
	got := map[string]bool{}
	for _, a := range desktopApps(desktopEntries(), anyApp) {
		got[a.title+" "+a.kind] = a.Each
	}
	want := map[string]bool{"Photo appimage": true, "Term cmd": true, "Box flatpak": true, "Linked desktop": false}
	if !maps.Equal(got, want) {
		t.Errorf("one run per file = %v, want %v", got, want)
	}
}

func TestEscapedNames(t *testing.T) {
	home := fakeMachine(t, map[string]string{"gio": ""}, nil)
	const name = "a\x1b]0;x\a"
	var out bytes.Buffer
	path := filepath.Join(home, ".config", "ouvrir", "config.yaml")
	app := App{AppImage: "~/" + name}
	if err := app.check(); err != nil {
		t.Fatal(err)
	}
	if err := saveScan(path, configEdit{apps: map[string]App{name: app}}, Options{Out: &out}); err != nil {
		t.Fatal(err)
	}
	if err := Check(Options{Out: &out}, false); err != nil {
		t.Fatal(err)
	}
	out.WriteString(app.launch(name, nil, true).String())
	if s := out.String(); strings.Contains(s, "\a") || strings.Count(s, `a\x1b]0;x\a`) != 5 {
		t.Errorf("output = %q, want the names escaped", s)
	}
}

func TestCurrentRow(t *testing.T) {
	const bg = "48;2;1;2;3"
	l := newAppList([]foundApp{
		{name: "a", id: "a", title: "A", opensFiles: true, configured: true, App: App{kind: "desktop"}},
		{name: "b", id: "b", title: "B", App: App{kind: "desktop"}},
	})
	l.line, l.width, l.showAll, l.showID = color.RGBA{1, 2, 3, 255}, 60, true, true
	l = l.filtered()
	for i, a := range l.rows {
		current, other := l.row(a, true, l.columns(), []int{4, 7, 6}), l.row(a, false, l.columns(), []int{4, 7, 6})
		if lipgloss.Width(current) != l.width {
			t.Errorf("row %d is %d wide, want %d", i, lipgloss.Width(current), l.width)
		}
		for part := range strings.SplitSeq(strings.TrimSuffix(current, "\x1b[m"), "\x1b[m") {
			if !strings.Contains(part, bg) {
				t.Errorf("row %d: %q has no background", i, part)
			}
		}
		if strings.Contains(other, bg) {
			t.Errorf("row %d has the background of the current one", i)
		}
	}
}

// TestHighlight checks the contrast of the current line, as WCAG measures it: visible on the
// background of the terminal, with text still readable.
func TestHighlight(t *testing.T) {
	for name, tt := range map[string]struct {
		bg, text color.Color
		dark     bool
	}{
		"black":      {color.Black, lipgloss.Color("#cccccc"), true},
		"slate":      {lipgloss.Color("#30363d"), lipgloss.Color("#e6edf3"), true}, // a fixed #313244 did not show
		"catppuccin": {lipgloss.Color("#1e1e2e"), lipgloss.Color("#cdd6f4"), true},
		"white":      {color.White, lipgloss.Color("#1a1a1a"), false},
		"light":      {lipgloss.Color("#f5fcfd"), lipgloss.Color("#1a1a1a"), false},
	} {
		line := highlight(tt.bg, tt.dark)
		if c := contrast(line, tt.bg); c < 1.3 || c > 2 {
			t.Errorf("%s: contrast with the background = %.2f, want 1.3 to 2", name, c)
		}
		if c := contrast(line, tt.text); c < 4.5 {
			t.Errorf("%s: contrast with the text = %.2f, want 4.5 or more", name, c)
		}
	}
}

func contrast(a, b color.Color) float64 {
	luminance := func(c color.Color) float64 {
		linear := func(v uint32) float64 {
			f := float64(v) / 0xffff
			if f <= 0.04045 {
				return f / 12.92
			}
			return math.Pow((f+0.055)/1.055, 2.4)
		}
		r, g, b, _ := c.RGBA()
		return 0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(b)
	}
	x, y := luminance(a), luminance(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

func TestInstalledNames(t *testing.T) {
	machine(t)
	got := InstalledNames()
	for _, want := range []string{"firefox\tFirefox", "Loupe\tLoupe", "Telegram\tTelegram", "Krita-5.2\t~/My-Apps/Krita-5.2.AppImage", "Box\tBox"} {
		if !slices.Contains(got, want) {
			t.Errorf("InstalledNames() = %q, want it to contain %q", got, want)
		}
	}
	for _, hidden := range []string{"hidden\tHandler", "Handler\tHandler"} {
		if slices.Contains(got, hidden) {
			t.Errorf("InstalledNames() has %q, hidden from the menus", hidden)
		}
	}
	if !slices.IsSorted(got) {
		t.Errorf("InstalledNames() = %q, want them sorted", got)
	}
}

func TestAppNames(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := os.MkdirAll(filepath.Join(dir, "ouvrir"), 0o750); err != nil {
		t.Fatal(err)
	}
	config := "apps: { Chromium: { gui: chromium, alias: web }, nvim: nvim }\nrules: [{ match: [.html], with: [chromium] }]"
	if err := os.WriteFile(filepath.Join(dir, "ouvrir", "config.yaml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	want := []string{"Chromium\tgui: chromium", "web\talias of Chromium", "nvim\tcmd: nvim", "xdg-open\tgui: xdg-open"}
	if got := AppNames(); !slices.Equal(got, want) {
		t.Errorf("AppNames() = %q, want %q", got, want)
	}
}
