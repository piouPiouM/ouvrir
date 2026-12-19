package ouvrir

import (
	"fmt"
	"os"
	"slices"
	"strings"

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
		width = max(width, len(shown(n)))
		kindWidth = max(kindWidth, len(c.Apps[n].kind))
	}
	options := make([]huh.Option[string], len(names))
	for i, n := range names {
		a := c.Apps[n]
		options[i] = huh.NewOption(fmt.Sprintf("%-*s  %-*s · %s", width, shown(n), kindWidth, a.kind, shown(a.value)), n)
	}
	choice := names[0]
	selection := huh.NewSelect[string]().
		Title("Open with").
		Description(listFiles(files, 5)).
		Options(options...).
		Value(&choice)
	return choice, ask("pick", selection)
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
	dark := lipgloss.HasDarkBackground(tty, tty)
	form := huh.NewForm(huh.NewGroup(field))
	// huh cancels with an interrupt, which skips the last render and leaves the form on
	// screen: quit instead, huh still returns ErrUserAborted. A real SIGINT stays one.
	clearOnCancel := tea.WithFilter(func(_ tea.Model, msg tea.Msg) tea.Msg {
		// esc cancels, as in fzf, unless the field has a use for it: to leave its filter.
		if k, ok := msg.(tea.KeyPressMsg); ok && k.String() == "esc" && !slices.ContainsFunc(field.KeyBinds(), func(b key.Binding) bool { return key.Matches(k, b) }) {
			return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
		}
		if _, ok := msg.(tea.InterruptMsg); ok && form.State == huh.StateAborted {
			return tea.QuitMsg{}
		}
		return msg
	})
	return form.
		WithTheme(huh.ThemeFunc(func(bool) *huh.Styles { return huh.ThemeCatppuccin(dark) })).
		WithKeyMap(keys).
		WithProgramOptions(clearOnCancel). // first: it replaces the options WithInput and WithOutput add
		WithInput(tty).
		WithOutput(tty).
		Run()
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
