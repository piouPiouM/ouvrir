package ouvrir

import (
	"fmt"
	"os"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/huh/v2"
)

// pick asks on the terminal which of the applications names opens files, the default
// first.
func (c *Config) pick(names, files []string) (string, error) {
	width := 0
	for _, n := range names {
		width = max(width, len(n))
	}
	options := make([]huh.Option[string], len(names))
	for i, n := range names {
		a := c.Apps[n]
		options[i] = huh.NewOption(fmt.Sprintf("%-*s  %s · %s", width, n, a.kind, a.value), n)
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
	keys.Quit = key.NewBinding(key.WithKeys("ctrl+c", "esc")) // esc cancels, as in fzf
	return huh.NewForm(huh.NewGroup(field)).
		WithTheme(huh.ThemeFunc(huh.ThemeCatppuccin)).
		WithKeyMap(keys).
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
