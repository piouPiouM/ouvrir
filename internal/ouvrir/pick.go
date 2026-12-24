package ouvrir

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"os"
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/samber/lo"
)

// pick asks on the terminal which application opens the files of asked: one of its names, the
// default first, or one it suggests. With the suggestions, a shows the other applications.
func (c *Config) pick(asked *group) (choice, error) {
	rows := lo.Map(asked.names, func(name string, _ int) foundApp { return c.pickRow(name) })
	list := newPickList(append(rows, asked.suggested...), asked.files)
	if c.Settings.suggests() {
		list.more = func() []foundApp { return c.others(asked.names, asked.suggested) } // may outlive the list: nothing writes to c
	}
	list, err := runList(list, "pick")
	if err != nil {
		return choice{}, err
	}
	return choice{app: list.rows[list.cursor], save: list.save, first: list.first}, nil
}

// pickRow returns the application name of c as the pick shows it.
func (c *Config) pickRow(name string) foundApp {
	app := c.Apps[name]
	row := foundApp{App: app, name: name, title: cmp.Or(app.Title, name), configured: true}
	if app.kind == "desktop" || app.kind == "flatpak" {
		row.id = app.value
	}
	return row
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
func PrintPicks(files []string, opts Options) error {
	// json would replace the bytes, and the script would open another file.
	if file, found := lo.Find(files, func(file string) bool { return !utf8.ValidString(file) }); found {
		return fmt.Errorf("%q: not UTF-8, JSON cannot hold this file name", file)
	}
	config, err := loadFor(opts)
	if err != nil {
		return err
	}
	groups, err := config.group(files, true, mimeType, nil, opts.Err)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(opts.Out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	return encoder.Encode(lo.Map(groups, func(group *group, _ int) pickJSON {
		return pickJSON{Files: group.files, Apps: lo.Map(group.names, config.describe)}
	}))
}

// describe returns the application name of c for the scripts.
func (c *Config) describe(name string, _ int) appJSON {
	app := c.Apps[name]
	return appJSON{Name: name, Kind: app.kind, Value: app.value}
}

// confirm asks a yes or no question on the terminal, no by default.
func confirm(flag, title, description string) (bool, error) {
	yes := false
	err := ask(flag, huh.NewConfirm().Title(title).Description(description).Value(&yes))
	return yes, err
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

// openTerminal opens the terminal, whatever stdin and stdout are. flag names the command or
// option that needs it, for the error.
func openTerminal(flag string) (*os.File, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("%s needs a terminal: %w", flag, err)
	}
	return tty, nil
}

// ask runs a form of one field on the terminal: see openTerminal.
func ask(flag string, field huh.Field) error {
	tty, err := openTerminal(flag)
	if err != nil {
		return err
	}
	defer func() { _ = tty.Close() }() // the answer is already read: nothing to lose
	// huh never asks the terminal for its background, so it always picks the light palette.
	line, dark := currentLine(tty)
	width := 0
	form := huh.NewForm(huh.NewGroup(field))
	// huh cancels with an interrupt, which skips the last render and leaves the form on
	// screen: quit instead, huh still returns ErrUserAborted. A real SIGINT stays one.
	clearOnCancel := tea.WithFilter(func(_ tea.Model, msg tea.Msg) tea.Msg {
		switch msg := msg.(type) {
		case tea.KeyPressMsg:
			if cancels(msg, field) {
				return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
			}
		case tea.WindowSizeMsg:
			width = msg.Width
		case tea.InterruptMsg:
			if form.State == huh.StateAborted {
				return tea.QuitMsg{}
			}
		}
		return msg
	})
	err = form.
		WithTheme(huh.ThemeFunc(func(bool) *huh.Styles { return pickTheme(dark, line, width) })).
		WithKeyMap(huh.NewDefaultKeyMap()).
		WithProgramOptions(clearOnCancel). // first: it replaces the options WithInput and WithOutput add
		WithInput(tty).
		WithOutput(tty).
		Run()
	if err == nil && form.State != huh.StateCompleted {
		return huh.ErrUserAborted // SIGTERM ended it, without an answer
	}
	return err
}

// cancels reports whether pressed cancels the form of field: esc, as in fzf, unless the
// field has a use for it: to leave its filter.
func cancels(pressed tea.KeyPressMsg, field huh.Field) bool {
	used := lo.SomeBy(field.KeyBinds(), func(binding key.Binding) bool { return key.Matches(pressed, binding) })
	return pressed.String() == "esc" && !used
}

// pickTheme is the theme of the forms, with the background line over the whole current line
// of a list, in a terminal of this width: 0 while it is not known.
func pickTheme(dark bool, line color.Color, width int) *huh.Styles {
	theme := huh.ThemeCatppuccin(dark)
	focused := &theme.Focused
	focused.SelectSelector = focused.SelectSelector.Background(line)
	focused.SelectedOption = focused.SelectedOption.Background(line).
		Width(max(0, width-focused.Base.GetHorizontalFrameSize()-lipgloss.Width(focused.SelectSelector.String())))
	return theme
}

// currentLine returns the background of the current line of a list, and whether the terminal
// is dark. No fixed color stands out in every theme: it is made from the background the
// terminal reports, or black when it does not answer.
func currentLine(tty *os.File) (line color.Color, dark bool) {
	background, err := lipgloss.BackgroundColor(tty, tty)
	if err != nil || background == nil {
		background = color.Black
	}
	dark = tea.BackgroundColorMsg{Color: background}.IsDark()
	return highlight(background, dark), dark
}

// highlight moves background a seventh of the way to white, or to black for a light one: enough to
// see the line, and the text colors of the theme stay readable on it.
func highlight(background color.Color, dark bool) color.Color {
	return lipgloss.Blend1D(8, background, lipgloss.LightDark(dark)(color.Black, color.White))[1]
}

// listFiles returns the files one per line, the first limit only, as shown.
func listFiles(files []string, limit int) string {
	names := lo.Map(files[:min(len(files), limit)], func(file string, _ int) string { return shown(file) })
	list := strings.Join(names, "\n")
	if len(files) > limit {
		list += fmt.Sprintf("\n… %d more", len(files)-limit)
	}
	return list
}
