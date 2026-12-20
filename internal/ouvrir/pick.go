package ouvrir

import (
	"encoding/json"
	"fmt"
	"image/color"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
)

// pick asks on the terminal which of the applications names opens files, the default
// first.
func (c *Config) pick(names, files []string) (string, error) {
	width, kindWidth := 0, 0
	for _, n := range names {
		width = max(width, lipgloss.Width(shown(n)))
		kindWidth = max(kindWidth, len(c.Apps[n].kind))
	}
	options := make([]huh.Option[string], len(names))
	for i, n := range names {
		a := c.Apps[n]
		options[i] = huh.NewOption(fmt.Sprintf("%s  %-*s · %s", pad(shown(n), width), kindWidth, a.kind, shown(a.value)), n)
	}
	choice := names[0]
	selection := huh.NewSelect[string]().
		Title("Open with").
		Description(listFiles(files, 5)).
		Options(options...).
		Value(&choice)
	return choice, ask("pick", selection)
}

// pickJSON is one pick: the files that share it and their applications, the default first.
type pickJSON struct {
	Files []string  `json:"files"`
	Apps  []appJSON `json:"apps"`
}

type appJSON struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

// PrintPicks prints the picks that Open would ask for, as JSON, and opens nothing.
func PrintPicks(files []string, o Options) error {
	for _, f := range files {
		// json would replace the bytes, and the script would open another file.
		if !utf8.ValidString(f) {
			return fmt.Errorf("%q: not UTF-8, JSON cannot hold this file name", f)
		}
	}
	c, err := load()
	if err != nil {
		return err
	}
	c.here = o.Terminal.here()
	groups, err := c.group(files, true, mimeType, o.Err)
	if err != nil {
		return err
	}
	picks := make([]pickJSON, len(groups))
	for i, g := range groups {
		picks[i].Files = g.files
		for _, n := range g.names {
			a := c.Apps[n]
			picks[i].Apps = append(picks[i].Apps, appJSON{Name: n, Kind: a.kind, Value: a.value})
		}
	}
	e := json.NewEncoder(o.Out)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	return e.Encode(picks)
}

// confirm asks a yes or no question on the terminal, no by default.
func confirm(flag, title, description string) (bool, error) {
	ok := false
	err := ask(flag, huh.NewConfirm().Title(title).Description(description).Value(&ok))
	return ok, err
}

// ask runs a form of one field on /dev/tty, so it works with stdin or stdout redirected.
// flag names the option that needs the terminal, for the error.
func ask(flag string, field huh.Field) error {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("%s needs a terminal: %w", flag, err)
	}
	defer func() { _ = tty.Close() }() // the answer is already read: nothing to lose
	keys := huh.NewDefaultKeyMap()
	// huh never asks the terminal for its background, so it always picks the light palette.
	line, dark := currentLine(tty)
	width := 0
	form := huh.NewForm(huh.NewGroup(field))
	// huh cancels with an interrupt, which skips the last render and leaves the form on
	// screen: quit instead, huh still returns ErrUserAborted. A real SIGINT stays one.
	clearOnCancel := tea.WithFilter(func(_ tea.Model, msg tea.Msg) tea.Msg {
		// esc cancels, as in fzf, unless the field has a use for it: to leave its filter.
		if k, ok := msg.(tea.KeyPressMsg); ok && k.String() == "esc" && !slices.ContainsFunc(field.KeyBinds(), func(b key.Binding) bool { return key.Matches(k, b) }) {
			return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
		}
		if size, ok := msg.(tea.WindowSizeMsg); ok {
			width = size.Width
		}
		if _, ok := msg.(tea.InterruptMsg); ok && form.State == huh.StateAborted {
			return tea.QuitMsg{}
		}
		return msg
	})
	return form.
		WithTheme(huh.ThemeFunc(func(bool) *huh.Styles { return pickTheme(dark, line, width) })).
		WithKeyMap(keys).
		WithProgramOptions(clearOnCancel). // first: it replaces the options WithInput and WithOutput add
		WithInput(tty).
		WithOutput(tty).
		Run()
}

// pickTheme is the theme of the forms, with the background line over the whole current line
// of a list, in a terminal of this width: 0 while it is not known.
func pickTheme(dark bool, line color.Color, width int) *huh.Styles {
	t := huh.ThemeCatppuccin(dark)
	f := &t.Focused
	f.SelectSelector = f.SelectSelector.Background(line)
	f.SelectedOption = f.SelectedOption.Background(line).
		Width(max(0, width-f.Base.GetHorizontalFrameSize()-lipgloss.Width(f.SelectSelector.String())))
	return t
}

// currentLine returns the background of the current line of a list, and whether the terminal
// is dark. No fixed color stands out in every theme: it is made from the background the
// terminal reports, or black when it does not answer.
func currentLine(tty *os.File) (line color.Color, dark bool) {
	bg, err := lipgloss.BackgroundColor(tty, tty)
	if err != nil || bg == nil {
		bg = color.Black
	}
	dark = tea.BackgroundColorMsg{Color: bg}.IsDark()
	return highlight(bg, dark), dark
}

// highlight moves bg a seventh of the way to white, or to black for a light one: enough to
// see the line, and the text colors of the theme stay readable on it.
func highlight(bg color.Color, dark bool) color.Color {
	return lipgloss.Blend1D(8, bg, lipgloss.LightDark(dark)(color.Black, color.White))[1]
}

// listFiles returns the files one per line, the first n only, as shown.
func listFiles(files []string, n int) string {
	shownFiles := make([]string, min(len(files), n))
	for i := range shownFiles {
		shownFiles[i] = shown(files[i])
	}
	s := strings.Join(shownFiles, "\n")
	if len(files) > n {
		s += fmt.Sprintf("\n… %d more", len(files)-n)
	}
	return s
}
