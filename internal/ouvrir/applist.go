package ouvrir

import (
	"cmp"
	"errors"
	"fmt"
	"image/color"
	"os"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// column is a column of the scan list, which it can be sorted by.
type column struct {
	title string
	of    func(foundApp) string
}

var columns = []column{
	{"Name", func(a foundApp) string { return a.title }},
	{"Kind", func(a foundApp) string { return a.kind }},
	{"App ID", func(a foundApp) string { return a.id }},
}

const (
	tagNoFile   = "takes no file"
	nameColumn  = 0
	appIDColumn = 2
	listRows    = 15 // at most: the list scrolls
	tagWidth    = len(tagNoFile)
	listChrome  = 6 // the lines around the rows
)

// appList is the list of the scan. Of the form library, the multi-select has no columns, and
// forgets the filter and the cursor when its rows change.
type appList struct {
	apps      []foundApp // all of them, sorted
	rows      []foundApp // those that match the filter
	selected  map[string]bool
	filter    textinput.Model
	filtering bool // typing the filter
	sortBy    int
	showID    bool
	showAll   bool // those that take no file too
	cursor    int
	width     int
	height    int
	line      color.Color // the background of the current line
	closed    bool
	cancelled bool
}

func newAppList(apps []foundApp) appList {
	filter := textinput.New()
	filter.Prompt = "/"
	return appList{filter: filter, selected: map[string]bool{}, height: listRows + listChrome}.sorted(apps, nameColumn)
}

// pickApps asks on the terminal which of apps to keep.
func pickApps(apps []foundApp) ([]foundApp, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, fmt.Errorf("scan needs a terminal: %w", err)
	}
	defer func() { _ = tty.Close() }() // the answer is already read: nothing to lose
	list := newAppList(apps)
	list.line, _ = currentLine(tty)
	end, err := tea.NewProgram(list, tea.WithInput(tty), tea.WithOutput(tty)).Run()
	if errors.Is(err, tea.ErrInterrupted) {
		return nil, errCancelled
	}
	if err != nil {
		return nil, err
	}
	l, ok := end.(appList)
	if !ok || l.cancelled {
		return nil, errCancelled
	}
	return slices.DeleteFunc(l.apps, func(a foundApp) bool { return !l.selected[a.name] }), nil
}

func (l appList) Init() tea.Cmd { return nil }

func (l appList) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		l.width, l.height = msg.Width, msg.Height
		return l, nil
	case tea.KeyPressMsg:
		return l.press(msg)
	}
	var cmd tea.Cmd
	l.filter, cmd = l.filter.Update(msg)
	return l.filtered(), cmd // a paste changes the filter too
}

// press handles a key: those of both modes first, then those of the filter, or the list.
func (l appList) press(k tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "ctrl+c":
		l.closed, l.cancelled = true, true
		return l, tea.Quit
	case "up":
		return l.moved(-1), nil
	case "down":
		return l.moved(1), nil
	case "pgup":
		return l.moved(-l.visible()), nil
	case "pgdown":
		return l.moved(l.visible()), nil
	case "ctrl+a":
		return l.toggled(l.rows), nil
	case "esc":
		if !l.filtering && l.filter.Value() == "" {
			l.closed, l.cancelled = true, true
			return l, tea.Quit
		}
		l.filter.SetValue("")
		l.filtering = false
		l.filter.Blur()
		return l.filtered(), nil
	}
	if l.filtering {
		if k.String() == "enter" {
			l.filtering = false
			l.filter.Blur()
			return l, nil
		}
		var cmd tea.Cmd
		l.filter, cmd = l.filter.Update(k)
		return l.filtered(), cmd
	}
	switch k.String() {
	case "enter":
		l.closed = true
		return l, tea.Quit
	case "space", "x":
		if len(l.rows) > 0 {
			return l.toggled(l.rows[l.cursor : l.cursor+1]), nil
		}
	case "/":
		l.filtering = true
		return l, l.filter.Focus()
	case "s":
		return l.sorted(l.apps, l.nextSort()), nil
	case "i":
		l.showID = !l.showID
		if !l.showID && l.sortBy == appIDColumn {
			return l.sorted(l.apps, nameColumn), nil
		}
	case "a":
		l.showAll = !l.showAll
		return l.filtered(), nil
	case "k":
		return l.moved(-1), nil
	case "j":
		return l.moved(1), nil
	case "home", "g":
		return l.moved(-len(l.rows)), nil
	case "end", "G":
		return l.moved(len(l.rows)), nil
	}
	return l, nil
}

func (l appList) moved(by int) appList {
	l.cursor = max(0, min(l.cursor+by, len(l.rows)-1))
	return l
}

// columns returns the columns on the screen: the list sorts by these only.
func (l appList) columns() []column {
	if l.showID {
		return columns
	}
	return columns[:appIDColumn]
}

func (l appList) nextSort() int { return (l.sortBy + 1) % len(l.columns()) }

// offered returns the applications on offer, the filter aside. One already selected, or in
// the configuration, stays when those that take no file are hidden.
func (l appList) offered() []foundApp {
	return slices.DeleteFunc(slices.Clone(l.apps), func(a foundApp) bool {
		return !a.opensFiles && !l.showAll && !a.configured && !l.selected[a.name]
	})
}

// toggled selects rows, or none of them when all are selected. Those of the configuration
// stay as they are: the scan removes nothing.
func (l appList) toggled(rows []foundApp) appList {
	rows = slices.DeleteFunc(slices.Clone(rows), func(a foundApp) bool { return a.configured })
	all := !slices.ContainsFunc(rows, func(a foundApp) bool { return !l.selected[a.name] })
	for _, a := range rows {
		l.selected[a.name] = !all
	}
	return l
}

// sorted sorts apps by a column, then by name, case aside.
func (l appList) sorted(apps []foundApp, by int) appList {
	l.sortBy = by
	l.apps = slices.SortedStableFunc(slices.Values(apps), func(a, b foundApp) int {
		return cmp.Or(
			cmp.Compare(strings.ToLower(columns[by].of(a)), strings.ToLower(columns[by].of(b))),
			cmp.Compare(strings.ToLower(a.title), strings.ToLower(b.title)),
			cmp.Compare(a.name, b.name),
		)
	})
	return l.filtered()
}

// filtered applies the filter to every column, hidden or not. The cursor stays on its
// application while it is there.
func (l appList) filtered() appList {
	current := ""
	if l.cursor < len(l.rows) {
		current = l.rows[l.cursor].name
	}
	l.rows = slices.DeleteFunc(l.offered(), func(a foundApp) bool {
		return !slices.ContainsFunc(columns, func(c column) bool { return containsFold(c.of(a), l.filter.Value()) })
	})
	l.cursor = max(0, slices.IndexFunc(l.rows, func(a foundApp) bool { return a.name == current }))
	return l
}

// visible returns how many rows show at once.
func (l appList) visible() int {
	return max(1, min(listRows, l.height-listChrome))
}

func (l appList) View() tea.View {
	if l.closed {
		return tea.NewView("") // leaves nothing on the screen
	}
	shownColumns, offered := l.columns(), l.offered()
	widths := make([]int, len(shownColumns))
	header := "      "
	for i, c := range shownColumns {
		title := c.title
		if i == l.sortBy {
			title += " ↓"
		}
		widths[i] = lipgloss.Width(title)
		for _, a := range offered { // all of them: the columns stay still while filtering
			widths[i] = max(widths[i], lipgloss.Width(shown(c.of(a))))
		}
		if i == appIDColumn {
			header += pad("", tagWidth) + "  "
		}
		header += pad(title, widths[i]) + "  "
	}
	count := 0
	for _, on := range l.selected {
		if on {
			count++
		}
	}
	status := styleFaint.Render(fmt.Sprintf("%d of %d applications · %d selected", len(l.rows), len(offered), count))
	if l.filtering || l.filter.Value() != "" {
		status = l.filter.View() + "  " + status
	}
	lines := []string{styleTitle.Render("Add to the configuration"), status, styleFaint.Render(header)}
	top := max(0, min(l.cursor-l.visible()/2, len(l.rows)-l.visible()))
	for i := top; i < min(top+l.visible(), len(l.rows)); i++ {
		lines = append(lines, l.row(l.rows[i], i == l.cursor, shownColumns, widths))
	}
	lines = append(lines, "")
	for h := range strings.SplitSeq(l.help(), "\n") {
		lines = append(lines, styleFaint.Render(h))
	}
	if l.width > 0 {
		for i, s := range lines {
			lines[i] = lipgloss.NewStyle().MaxWidth(l.width).Render(s)
		}
	}
	return tea.NewView(strings.Join(lines, "\n"))
}

// row renders one application. The current one gets a background over the whole line, and no
// faint text, to read its columns across.
func (l appList) row(a foundApp, current bool, shownColumns []column, widths []int) string {
	base, faint := lipgloss.NewStyle(), styleFaint
	if current {
		base = base.Background(l.line)
		faint = base
	}
	// Each part carries the background: a style ends with a reset, which would cut it.
	on := func(s lipgloss.Style) lipgloss.Style { return s.Inherit(base) }
	pointer, mark, styles := base.Render("  "), base.Render("[ ] "), []lipgloss.Style{base, on(styleKind), faint}
	if current {
		pointer, styles[0] = on(styleTitle).Render("> "), on(styleName)
	}
	if l.selected[a.name] {
		mark = on(styleOK).Render("[✓] ")
	}
	tag, tagStyle := "", base
	if !a.opensFiles {
		tag, tagStyle = tagNoFile, on(styleWhy)
	}
	if a.configured {
		mark, tag, tagStyle = faint.Render("[✓] "), "in config", on(styleOK)
		for i := range styles {
			styles[i] = faint.Italic(true)
		}
	}
	s := pointer + mark
	for i, c := range shownColumns {
		if i == appIDColumn { // IDs are long: a narrow terminal cuts them, not the tag
			s += tagStyle.Render(pad(tag, tagWidth)) + base.Render("  ")
			tag = ""
		}
		s += styles[i].Render(pad(shown(c.of(a)), widths[i])) + base.Render("  ")
	}
	s += tagStyle.Render(tag)
	if current {
		s += base.Render(pad("", l.width-lipgloss.Width(s)))
	}
	return s
}

func (l appList) help() string {
	if l.filtering {
		return "enter keep the filter • esc clear it"
	}
	ids, esc := "show", "cancel"
	if l.showID {
		ids = "hide"
	}
	if l.filter.Value() != "" {
		esc = "clear the filter"
	}
	all := ""
	if l.showAll {
		all = " • a hide those that take no file"
	} else if n := len(l.apps) - len(l.offered()); n > 0 {
		all = fmt.Sprintf(" • a show %d more that take no file", n)
	}
	return fmt.Sprintf("space select • / filter • s sort by %s • i %s app IDs%s\nenter add • esc %s",
		strings.ToLower(l.columns()[l.nextSort()].title), ids, all, esc)
}

// pad fills s with spaces up to width, in terminal cells.
func pad(s string, width int) string {
	return s + strings.Repeat(" ", max(0, width-lipgloss.Width(s)))
}

// containsFold reports whether s contains part, case aside.
func containsFold(s, part string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(part))
}
