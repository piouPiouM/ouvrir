package ouvrir_test

import (
	"strings"
	"testing"
)

// scanned are the applications of the machine in the tests of the scan.
var scanned = map[string]string{
	"system/applications/org.mozilla.firefox.desktop": entry("Name=Firefox\nExec=firefox %u"),
	"data/applications/obsidian.desktop":              entry("Name=Obsidian\nExec=env DESKTOPINTEGRATION=1 \"HOME/My-Apps/obsidian.appimage\" --no-sandbox %U"),
	"system/applications/vim.desktop":                 entry("Name=Vim\nExec=vim %F\nTerminal=true"),
	"system/applications/org.example.Box.desktop":     entry("Name=Box\nExec=flatpak run org.example.Box @@ %f @@\nX-Flatpak=org.example.Box"),
	"system/applications/odd.desktop":                 entry("Name=Odd One\nExec=tool --open=%f --last"),
	"system/applications/settings.desktop":            entry("Name=Settings\nExec=tool"),
	"system/applications/hidden.desktop":              entry("Name=Handler\nExec=tool %f\nNoDisplay=true"),
	"My-Apps/obsidian.appimage":                       "",
}

const scanTools = "nvim vim firefox flatpak tool xdg-open"

// TestScanAdds checks how the applications join each form of apps, and that nothing else in
// the file changes.
func TestScanAdds(t *testing.T) {
	const rules = "rules:\n  - match: [.md]\n    with: [nvim]\n"
	for name, tt := range map[string]struct{ config, want string }{
		"block": {"# mine\n\napps:\n    # editors\n    nvim: nvim   # the best\n    # last\n\n# which opens what\n" + rules, `Added to HOME/.config/ouvrir/config.yaml: box, firefox, obsidian, odd
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
Name the new ones in the with list of a rule to open files with them.
--- file
# mine

apps:
    # editors
    nvim: nvim   # the best
    # last
    box:
        title: Box
        flatpak: org.example.Box
        each: true
    firefox:
        title: Firefox
        desktop: org.mozilla.firefox
    obsidian:
        title: Obsidian
        appimage: ~/My-Apps/obsidian.appimage
        args:
            - --no-sandbox
        env:
            DESKTOPINTEGRATION: "1"
    odd:
        title: Odd One
        desktop: odd

# which opens what
rules:
  - match: [.md]
    with: [nvim]
`},
		"apps last": {rules + "apps:\n  nvim: nvim", `Added to HOME/.config/ouvrir/config.yaml: box, firefox, obsidian, odd
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
Name the new ones in the with list of a rule to open files with them.
--- file
rules:
  - match: [.md]
    with: [nvim]
apps:
  nvim: nvim
  box:
    title: Box
    flatpak: org.example.Box
    each: true
  firefox:
    title: Firefox
    desktop: org.mozilla.firefox
  obsidian:
    title: Obsidian
    appimage: ~/My-Apps/obsidian.appimage
    args:
      - --no-sandbox
    env:
      DESKTOPINTEGRATION: "1"
  odd:
    title: Odd One
    desktop: odd
`},
		"multi-line command": {"apps:\n  nvim:\n    shell: |\n      nvim %F\n      # end\n\n" + rules, `Added to HOME/.config/ouvrir/config.yaml: box, firefox, obsidian, odd
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
Name the new ones in the with list of a rule to open files with them.
--- file
apps:
  nvim:
    shell: |
      nvim %F
      # end
  box:
    title: Box
    flatpak: org.example.Box
    each: true
  firefox:
    title: Firefox
    desktop: org.mozilla.firefox
  obsidian:
    title: Obsidian
    appimage: ~/My-Apps/obsidian.appimage
    args:
      - --no-sandbox
    env:
      DESKTOPINTEGRATION: "1"
  odd:
    title: Odd One
    desktop: odd

rules:
  - match: [.md]
    with: [nvim]
`},
		"no configuration": {"", `Added to HOME/.config/ouvrir/config.yaml: box, firefox, obsidian, odd
Name the new ones in the with list of a rule to open files with them.
--- file
# yaml-language-server: $schema=./config.schema.json

version: 2

apps:
  box:
    title: Box
    flatpak: org.example.Box
    each: true
  firefox:
    title: Firefox
    desktop: org.mozilla.firefox
  obsidian:
    title: Obsidian
    appimage: ~/My-Apps/obsidian.appimage
    args:
      - --no-sandbox
    env:
      DESKTOPINTEGRATION: "1"
  odd:
    title: Odd One
    desktop: odd
`},
		"no apps": {"# mine", `Added to HOME/.config/ouvrir/config.yaml: box, firefox, obsidian, odd
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
Name the new ones in the with list of a rule to open files with them.
--- file
# mine
apps:
  box:
    title: Box
    flatpak: org.example.Box
    each: true
  firefox:
    title: Firefox
    desktop: org.mozilla.firefox
  obsidian:
    title: Obsidian
    appimage: ~/My-Apps/obsidian.appimage
    args:
      - --no-sandbox
    env:
      DESKTOPINTEGRATION: "1"
  odd:
    title: Odd One
    desktop: odd
`},
		"empty apps": {"apps:\nrules: []\n", `Added to HOME/.config/ouvrir/config.yaml: box, firefox, obsidian, odd
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
Name the new ones in the with list of a rule to open files with them.
--- file
apps:
  box:
    title: Box
    flatpak: org.example.Box
    each: true
  firefox:
    title: Firefox
    desktop: org.mozilla.firefox
  obsidian:
    title: Obsidian
    appimage: ~/My-Apps/obsidian.appimage
    args:
      - --no-sandbox
    env:
      DESKTOPINTEGRATION: "1"
  odd:
    title: Odd One
    desktop: odd
rules: []
`},
		"empty flow apps": {"apps: {} # none\nrules: []\n", `Added to HOME/.config/ouvrir/config.yaml: box, firefox, obsidian, odd
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
Name the new ones in the with list of a rule to open files with them.
--- file
apps: # none
  box:
    title: Box
    flatpak: org.example.Box
    each: true
  firefox:
    title: Firefox
    desktop: org.mozilla.firefox
  obsidian:
    title: Obsidian
    appimage: ~/My-Apps/obsidian.appimage
    args:
      - --no-sandbox
    env:
      DESKTOPINTEGRATION: "1"
  odd:
    title: Odd One
    desktop: odd
rules: []
`},
		"flow apps": {"apps: { nvim: nvim }\n", `stderr: error: cannot edit the configuration: apps is not a block, one application per line. Add these under apps:
box:
  title: Box
  flatpak: org.example.Box
  each: true
firefox:
  title: Firefox
  desktop: org.mozilla.firefox
obsidian:
  title: Obsidian
  appimage: ~/My-Apps/obsidian.appimage
  args:
    - --no-sandbox
  env:
    DESKTOPINTEGRATION: "1"
odd:
  title: Odd One
  desktop: odd

status: 1
--- file
apps: { nvim: nvim }
`},
		"flow document": {"{ rules: [] }\n", `stderr: error: cannot edit the configuration: unexpected layout. Add these under apps:
box:
  title: Box
  flatpak: org.example.Box
  each: true
firefox:
  title: Firefox
  desktop: org.mozilla.firefox
obsidian:
  title: Obsidian
  appimage: ~/My-Apps/obsidian.appimage
  args:
    - --no-sandbox
  env:
    DESKTOPINTEGRATION: "1"
odd:
  title: Odd One
  desktop: odd

status: 1
--- file
{ rules: [] }
`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMachine(t, scanTools, scanned)
			if tt.config != "" {
				m.write(t, configFile, tt.config)
			}
			got := m.terminal(t, "scan", false, step{wait: "enter save", keys: "/o" + enter + ctrlA + enter})
			same(t, "scan", got.report()+"--- file\n"+m.read(t, configFile), tt.want)
		})
	}
}

// TestScanKeys checks the short keys of the applications that the scan adds.
func TestScanKeys(t *testing.T) {
	t.Parallel()
	files := map[string]string{"Krita-5.2.AppImage": "", "My App.AppImage": ""}
	for _, id := range []string{
		"org.gnome.Maps", "org.gnome.Boxes", "org.gnome.Epiphany", "org.gnome.Files", "org.kde.Files", "org.example.vim", "vim", "plain",
		"proton.vpn.app.gtk", "org.gnome.seahorse.Application", "com.spotify.Client", "org.example.Viewer.Gtk3", "org.gnome.Rhythmbox3",
		"org.kde.plasma.desktop", "org.mate.Default", "gnome", "vivaldi-stable", "org.telegram.desktop", "libreoffice24.8-writer", "tool-1.2",
	} {
		files["system/applications/"+id+".desktop"] = entry("Name=The " + id + "\nExec=tool --id=" + id + " %f")
	}
	m := newMachine(t, "tool", files)
	m.write(t, configFile, "apps:\n  maps: maps\n  Web Browser: { cmd: web, alias: epiphany }\n")
	got := m.terminal(t, "scan", false, step{wait: "enter save", keys: ctrlA + enter})
	same(t, "scan", got.report()+"--- file\n"+m.read(t, configFile), `Added to HOME/.config/ouvrir/config.yaml: boxes, gnome, krita-5.2, libreoffice24.8-writer, my-app, org.example.vim, org.gnome.epiphany, org.gnome.files, org.gnome.maps, org.kde.files, org.kde.plasma.desktop, org.mate.default, plain, rhythmbox3, seahorse, spotify, telegram, tool-1.2, viewer, vim, vivaldi-stable, vpn
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
Name the new ones in the with list of a rule to open files with them.
--- file
apps:
  maps: maps
  Web Browser: { cmd: web, alias: epiphany }
  boxes:
    title: The org.gnome.Boxes
    desktop: org.gnome.Boxes
  gnome:
    title: The gnome
    desktop: gnome
  krita-5.2:
    title: Krita-5.2
    appimage: ~/Krita-5.2.AppImage
  libreoffice24.8-writer:
    title: The libreoffice24.8-writer
    desktop: libreoffice24.8-writer
  my-app:
    title: My App
    appimage: ~/My App.AppImage
  org.example.vim:
    title: The org.example.vim
    desktop: org.example.vim
  org.gnome.epiphany:
    title: The org.gnome.Epiphany
    desktop: org.gnome.Epiphany
  org.gnome.files:
    title: The org.gnome.Files
    desktop: org.gnome.Files
  org.gnome.maps:
    title: The org.gnome.Maps
    desktop: org.gnome.Maps
  org.kde.files:
    title: The org.kde.Files
    desktop: org.kde.Files
  org.kde.plasma.desktop:
    title: The org.kde.plasma.desktop
    desktop: org.kde.plasma.desktop
  org.mate.default:
    title: The org.mate.Default
    desktop: org.mate.Default
  plain:
    title: The plain
    desktop: plain
  rhythmbox3:
    title: The org.gnome.Rhythmbox3
    desktop: org.gnome.Rhythmbox3
  seahorse:
    title: The org.gnome.seahorse.Application
    desktop: org.gnome.seahorse.Application
  spotify:
    title: The com.spotify.Client
    desktop: com.spotify.Client
  telegram:
    title: The org.telegram.desktop
    desktop: org.telegram.desktop
  tool-1.2:
    title: The tool-1.2
    desktop: tool-1.2
  viewer:
    title: The org.example.Viewer.Gtk3
    desktop: org.example.Viewer.Gtk3
  vim:
    title: The vim
    desktop: vim
  vivaldi-stable:
    title: The vivaldi-stable
    desktop: vivaldi-stable
  vpn:
    title: The proton.vpn.app.gtk
    desktop: proton.vpn.app.gtk
`)
}

// TestScanRemoves checks that the applications that the scan removes leave apps and the with
// lists, that a rule left without any goes, and that the comments of what follows stay.
func TestScanRemoves(t *testing.T) {
	const config = `apps:
  # terminal
  vim: { cmd: vim, alias: vi }
  ff:
    desktop: org.mozilla.firefox
    # done

  # boxes
  The Box: { flatpak: org.example.Box, alias: box }

rules:
  - match: [.md]
    with: [vi, ff]
  # only firefox
  - match: [text/*]
    with:
      - ff
  - match: [image/*]
    with: [box, vi]
`
	const settings = "settings: { scan: { removeWithoutConfirmation: true } }\n"
	const list = settings + "apps:\n  ff: { desktop: org.mozilla.firefox }\n  vim: { cmd: vim, alias: vi }\nrules:\n  - match: [.md]\n    with:\n"
	const firefox = "/firefox" + enter + " " + enter
	for name, tt := range map[string]struct{ config, keys, answer, want string }{
		"one, yes": {config, firefox, "y", `Removed from HOME/.config/ouvrir/config.yaml: ff
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
apps:
  # terminal
  vim: { cmd: vim, alias: vi }

  # boxes
  The Box: { flatpak: org.example.Box, alias: box }

rules:
  - match: [.md]
    with: [vi]
  # only firefox
  - match: [image/*]
    with: [box, vi]
`},
		"one, no": {config, firefox, "n", `Nothing changed: the configuration is unchanged.
--- file
apps:
  # terminal
  vim: { cmd: vim, alias: vi }
  ff:
    desktop: org.mozilla.firefox
    # done

  # boxes
  The Box: { flatpak: org.example.Box, alias: box }

rules:
  - match: [.md]
    with: [vi, ff]
  # only firefox
  - match: [text/*]
    with:
      - ff
  - match: [image/*]
    with: [box, vi]
`},
		"one, escape": {config, firefox, esc, `status: 130
--- file
apps:
  # terminal
  vim: { cmd: vim, alias: vi }
  ff:
    desktop: org.mozilla.firefox
    # done

  # boxes
  The Box: { flatpak: org.example.Box, alias: box }

rules:
  - match: [.md]
    with: [vi, ff]
  # only firefox
  - match: [text/*]
    with:
      - ff
  - match: [image/*]
    with: [box, vi]
`},
		"all": {config, ctrlA + ctrlA + enter, "y", `Removed from HOME/.config/ouvrir/config.yaml: The Box, ff, vim
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
apps:
  # terminal

  # boxes

rules:
  # only firefox
`},
		"one added, one kept": {config, "/fire" + enter + " /\x7f\x7f\x7f\x7fodd" + enter + " " + enter, "n", `Added to HOME/.config/ouvrir/config.yaml: odd
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
Name the new ones in the with list of a rule to open files with them.
--- file
apps:
  # terminal
  vim: { cmd: vim, alias: vi }
  ff:
    desktop: org.mozilla.firefox
    # done

  # boxes
  The Box: { flatpak: org.example.Box, alias: box }
  odd:
    title: Odd One
    desktop: odd

rules:
  - match: [.md]
    with: [vi, ff]
  # only firefox
  - match: [text/*]
    with:
      - ff
  - match: [image/*]
    with: [box, vi]
`},
		"without confirmation": {settings + config, firefox, "", `Removed from HOME/.config/ouvrir/config.yaml: ff
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
settings: { scan: { removeWithoutConfirmation: true } }
apps:
  # terminal
  vim: { cmd: vim, alias: vi }

  # boxes
  The Box: { flatpak: org.example.Box, alias: box }

rules:
  - match: [.md]
    with: [vi]
  # only firefox
  - match: [image/*]
    with: [box, vi]
`},
		"commented list": {list + "      # browser\n      - ff # web\n      - vim # editor\n", firefox, "", `Removed from HOME/.config/ouvrir/config.yaml: ff
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
settings: { scan: { removeWithoutConfirmation: true } }
apps:
  vim: { cmd: vim, alias: vi }
rules:
  - match: [.md]
    with:
      # browser
      - vim # editor
`},
		"a name and its alias": {list + "      - vim # editor\n      - vi\n      - ff\n", firefox, "", `Removed from HOME/.config/ouvrir/config.yaml: ff
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
settings: { scan: { removeWithoutConfirmation: true } }
apps:
  vim: { cmd: vim, alias: vi }
rules:
  - match: [.md]
    with:
      - vim # editor
      - vi
`},
		"on one line": {strings.TrimSuffix(list, "\n") + " [vim, vi, ff]\n", firefox, "", `Removed from HOME/.config/ouvrir/config.yaml: ff
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
settings: { scan: { removeWithoutConfirmation: true } }
apps:
  vim: { cmd: vim, alias: vi }
rules:
  - match: [.md]
    with: [vim, vi]
`},
		"apps on one line": {settings + "apps: { ff: { desktop: org.mozilla.firefox } }\n", firefox, "", `stderr: error: cannot edit the configuration: apps is not a block, one application per line.
Remove these from apps: ff
status: 1
--- file
settings: { scan: { removeWithoutConfirmation: true } }
apps: { ff: { desktop: org.mozilla.firefox } }
`},
		"rules on one line": {settings + "apps:\n  ff: { desktop: org.mozilla.firefox }\n  vim: vim\nrules: [{ match: [.md], with: [ff] }, { match: [.txt], with: [vim, ff] }]\n", firefox, "", `stderr: error: cannot edit the configuration: rules is not a block, one rule per item.
Remove these from apps: ff
Remove rule 1
Set the with of rule 2 to vim
status: 1
--- file
settings: { scan: { removeWithoutConfirmation: true } }
apps:
  ff: { desktop: org.mozilla.firefox }
  vim: vim
rules: [{ match: [.md], with: [ff] }, { match: [.txt], with: [vim, ff] }]
`},
		"nothing selected": {config, enter, "", `Nothing changed: the configuration is unchanged.
--- file
apps:
  # terminal
  vim: { cmd: vim, alias: vi }
  ff:
    desktop: org.mozilla.firefox
    # done

  # boxes
  The Box: { flatpak: org.example.Box, alias: box }

rules:
  - match: [.md]
    with: [vi, ff]
  # only firefox
  - match: [text/*]
    with:
      - ff
  - match: [image/*]
    with: [box, vi]
`},
		"cancelled": {config, " " + esc, "", `status: 130
--- file
apps:
  # terminal
  vim: { cmd: vim, alias: vi }
  ff:
    desktop: org.mozilla.firefox
    # done

  # boxes
  The Box: { flatpak: org.example.Box, alias: box }

rules:
  - match: [.md]
    with: [vi, ff]
  # only firefox
  - match: [text/*]
    with:
      - ff
  - match: [image/*]
    with: [box, vi]
`},
		"xdg-open of the file": {settings + "apps:\n  XDG-Open: { gui: firefox }\n  vim: vim\nrules:\n  - match: [.md]\n    with: [vim, xdg-open]\n", "/xdg" + enter + " " + enter, "", `Removed from HOME/.config/ouvrir/config.yaml: XDG-Open
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
settings: { scan: { removeWithoutConfirmation: true } }
apps:
  vim: vim
rules:
  - match: [.md]
    with: [vim]
`},
		"alone in the document": {settings + "apps:\n  ff: { desktop: org.mozilla.firefox }\n", firefox, "", `Removed from HOME/.config/ouvrir/config.yaml: ff
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
settings: { scan: { removeWithoutConfirmation: true } }
apps:
`},
		"an application of twin": {settings + "apps:\n  a-diff: vim -d\n  b-diff: { cmd: vim, args: [-d] }\n  vim: vim\n", "/vim" + enter + " " + enter, "", `Removed from HOME/.config/ouvrir/config.yaml: vim
The previous file is HOME/.config/ouvrir/config.yaml.TIME.bak
--- file
settings: { scan: { removeWithoutConfirmation: true } }
apps:
  a-diff: vim -d
  b-diff: { cmd: vim, args: [-d] }
`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMachine(t, scanTools, scanned)
			m.write(t, configFile, tt.config)
			steps := []step{{wait: "enter save", keys: tt.keys}}
			if tt.answer != "" {
				steps = append(steps, step{wait: "Remove", keys: tt.answer})
			}
			got := m.terminal(t, "scan", false, steps...)
			same(t, "scan", got.report()+"--- file\n"+m.read(t, configFile), tt.want)
		})
	}
}

// TestScanScreen checks what the scan shows, and the keys that change it.
func TestScanScreen(t *testing.T) {
	const config = "apps:\n  ff: { desktop: org.mozilla.firefox }\n  h: { desktop: hidden }\n"
	for name, tt := range map[string]struct {
		steps        []step
		want, absent []string
	}{
		"list": {
			[]step{{wait: "esc cancel", keys: esc}},
			[]string{"Add to the configuration, or remove from it", "0 selected · 0 removed", "[✓] Firefox", "[✓] Handler", "[ ] Vim", "in config", "a show 1 more that take no file", "s sort by kind"},
			[]string{"Settings", "App ID"},
		},
		"those that take no file": {[]step{{wait: "esc cancel", keys: "a"}, {wait: "takes no file", keys: esc}}, []string{"Settings", "a hide those that take no file"}, nil},
		"app IDs, sorted by them": {[]step{{wait: "esc cancel", keys: "iss"}, {wait: "org.example.Box", keys: "i" + esc}}, []string{"App ID"}, nil},
		"selected and removed":    {[]step{{wait: "esc cancel", keys: ctrlA + ctrlA}, {wait: "✗", keys: esc}}, []string{"✗"}, nil},
		"space without a row":     {[]step{{wait: "esc cancel", keys: "/none" + enter + " " + ctrlC}}, []string{"Add to"}, nil},
		"filter, then cleared":    {[]step{{wait: "esc cancel", keys: "/vim"}, {wait: "1 of 6", keys: esc}, {wait: "Firefox", keys: esc}}, []string{"enter keep the filter"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := newMachine(t, scanTools, scanned)
			m.write(t, configFile, config)
			got := m.terminal(t, "scan", false, tt.steps...)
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
			same(t, "the configuration", m.read(t, configFile), config)
			same(t, "status", got.report(), "status: 130\n")
		})
	}
}
