package ouvrir

import (
	"cmp"
	"encoding/json"
	"errors"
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

// pick asks on the terminal which application opens the files of g: one of its names, the
// default first, or one it suggests. With the suggestions, a shows the other applications.
func (c *Config) pick(g *group) (choice, error) {
	rows := make([]foundApp, len(g.names))
	for i, n := range g.names {
		a := c.Apps[n]
		rows[i] = foundApp{App: a, name: n, title: cmp.Or(a.Title, n), configured: true}
		if a.kind == "desktop" || a.kind == "flatpak" {
			rows[i].id = a.value
		}
	}
	l := newPickList(append(rows, g.suggested...), g.files)
	if c.Settings.suggests() {
		l.more = func() []foundApp { return c.others(g.names, g.suggested) } // may outlive the list: nothing writes to c
	}
	l, err := runList(l, "pick")
	if err != nil {
		return choice{}, err
	}
	return choice{app: l.rows[l.cursor], save: l.save, first: l.first}, nil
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
	groups, err := c.group(files, true, mimeType, nil, o.Err)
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

// confirmWrite asks before the command flag writes a file, and fails unless the answer is yes.
func confirmWrite(flag, title, description string) error {
	yes, err := confirm(flag, title, description)
	switch {
	case errors.Is(err, huh.ErrUserAborted), err == nil && !yes:
		return errCancelled
	case err != nil:
		return fmt.Errorf("%w (or pass --yes)", err)
	}
	return nil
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
	err = form.
		WithTheme(huh.ThemeFunc(func(bool) *huh.Styles { return pickTheme(dark, line, width) })).
		WithKeyMap(keys).
		WithProgramOptions(clearOnCancel). // first: it replaces the options WithInput and WithOutput add
		WithInput(tty).
		WithOutput(tty).
		Run()
	if err == nil && form.State != huh.StateCompleted {
		return huh.ErrUserAborted // SIGTERM ended it, without an answer
	}
	return err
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
