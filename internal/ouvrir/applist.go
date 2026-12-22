package ouvrir

import (
	"cmp"
	"errors"
	"fmt"
	"image/color"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/samber/lo"
)

// column is a column of the scan list, which it can be sorted by.
type column struct {
	title string
	of    func(foundApp) string
}

// The columns of the lists, the App ID last: it shows only after i.
var (
	scanColumns = []column{
		{"Name", func(a foundApp) string { return a.title }},
		{"Kind", func(a foundApp) string { return a.kind }},
		{"App ID", func(a foundApp) string { return a.id }},
	}
	pickColumns = slices.Insert(slices.Clone(scanColumns), 2, column{"Runs", func(a foundApp) string { return a.value }})
)

const (
	tagNoFile  = "takes no file"
	nameColumn = 0
	tagColumn  = 2  // the column after the tags, the App ID or what the pick runs: long, a narrow terminal cuts it, not the tags
	listRows   = 15 // at most: the list scrolls
	tagWidth   = len(tagNoFile)
	listChrome = 6 // the lines around the rows
)

// appList is the list of the scan, or of the pick, which has files. Of the form library, the
// multi-select has no columns, and forgets the filter and the cursor when its rows change.
type appList struct {
	apps      []foundApp        // all of them, sorted
	rows      []foundApp        // those that match the filter
	all       []column          // those it can show
	files     []string          // the files of the pick; none for the scan
	more      func() []foundApp // the pick: the other applications, that a shows
	asked     bool              // more runs
	loaded    bool              // more ran
	save      bool              // the pick: o adds another application to the configuration
	first     bool              // the pick: d makes the application the default, and saves it
	selected  map[string]bool
	filter    textinput.Model
	filtering bool // typing the filter
	sortBy    int  // -1: in the order given
	showID    bool
	showAll   bool // those that take no file too
	cursor    int
	width     int
	height    int
	line      color.Color // the background of the current line
	closed    bool
	cancelled bool
}

// newAppList returns the list of the scan: those of the configuration selected, to keep.
func newAppList(apps []foundApp) appList {
	filter := textinput.New()
	filter.Prompt = "/"
	selected := map[string]bool{}
	for _, a := range apps {
		selected[a.name] = a.configured
	}
	return appList{all: scanColumns, filter: filter, selected: selected, height: listRows + listChrome}.sorted(apps, nameColumn)
}

// newPickList returns the list of the pick of the applications apps for files, in this order.
func newPickList(apps []foundApp, files []string) appList {
	l := newAppList(nil)
	l.all, l.files, l.sortBy, l.apps = pickColumns, files, -1, apps
	return l.filtered()
}

// pickApps asks on the terminal which of apps to keep: it returns those to add to the
// configuration, and the names of those to remove from it.
func pickApps(apps []foundApp) (added []foundApp, removed []string, err error) {
	l, err := runList(newAppList(apps), "scan")
	if err != nil {
		return nil, nil, err
	}
	added, removed = l.changes()
	return added, removed, nil
}

// changes returns the applications selected that the configuration does not have, and the
// names of those it has that are no longer selected, once each.
func (l appList) changes() (added []foundApp, removed []string) {
	for _, a := range l.apps {
		switch {
		case a.configured && !l.selected[a.name] && !slices.Contains(removed, a.name):
			removed = append(removed, a.name)
		case !a.configured && l.selected[a.name]:
			added = append(added, a)
		}
	}
	return added, removed
}

// runList shows l on the terminal until it closes. flag names the command, for the error.
func runList(l appList, flag string) (appList, error) {
	tty, err := openTerminal(flag)
	if err != nil {
		return l, err
	}
	defer func() { _ = tty.Close() }() // the answer is already read: nothing to lose
	l.line, _ = currentLine(tty)
	end, err := tea.NewProgram(l, tea.WithInput(tty), tea.WithOutput(tty)).Run()
	if errors.Is(err, tea.ErrInterrupted) {
		return l, errCancelled
	}
	if err != nil {
		return l, err
	}
	l, ok := end.(appList)
	if !ok || !l.closed || l.cancelled { // not closed: SIGTERM ended it, without an answer
		return l, errCancelled
	}
	return l, nil
}

// picking reports whether l is the list of the pick.
func (l appList) picking() bool { return l.files != nil }

// tagged reports whether rows may have a tag: those of the pick have none without suggestions.
func (l appList) tagged() bool { return !l.picking() || l.more != nil }

// idColumn returns the index of the App ID in l.all.
func (l appList) idColumn() int { return len(l.all) - 1 }

func (l appList) Init() tea.Cmd { return nil }

func (l appList) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if l.closed {
		return l, nil // the keys typed ahead, or the other applications, come before the quit
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		l.width, l.height = msg.Width, msg.Height
		return l, nil
	case tea.KeyPressMsg:
		return l.press(msg)
	case othersMsg:
		l.apps, l.loaded = append(l.apps, msg...), true
		return l.filtered(), nil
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
		if l.picking() {
			return l, nil
		}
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
	if l.picking() {
		switch k.String() {
		case "enter", "o", "d":
			if len(l.rows) == 0 {
				return l, nil
			}
			l.closed, l.save, l.first = true, k.String() == "o", k.String() == "d"
			return l, tea.Quit
		case "a":
			if l.more == nil {
				return l, nil
			}
			l.showAll = !l.showAll
			if !l.asked {
				l.asked = true
				more := l.more
				return l, func() tea.Msg { return othersMsg(more()) }
			}
			return l.filtered(), nil
		case "space", "x", "s":
			return l, nil // the scan's
		}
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
		if !l.showID && l.sortBy == l.idColumn() {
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

// othersMsg brings the other applications of the pick, found once a is pressed: finding
// them all takes a moment.
type othersMsg []foundApp

func (l appList) moved(by int) appList {
	l.cursor = max(0, min(l.cursor+by, len(l.rows)-1))
	return l
}

// columns returns the columns on the screen: the list sorts by these only.
func (l appList) columns() []column {
	if l.showID {
		return l.all
	}
	return l.all[:l.idColumn()]
}

func (l appList) nextSort() int { return (l.sortBy + 1) % len(l.columns()) }

// offered returns the applications on offer, the filter aside. One already selected, or in
// the configuration, stays when those that take no file are hidden.
func (l appList) offered() []foundApp {
	return slices.DeleteFunc(slices.Clone(l.apps), func(a foundApp) bool {
		if l.picking() {
			return a.other && !l.showAll
		}
		return !a.opensFiles && !l.showAll && !a.configured && !l.selected[a.name]
	})
}

// toggled selects rows, or none of them when all are selected. Those of the configuration
// that are not selected leave it.
func (l appList) toggled(rows []foundApp) appList {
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
			cmp.Compare(strings.ToLower(l.all[by].of(a)), strings.ToLower(l.all[by].of(b))),
			cmp.Compare(strings.ToLower(a.title), strings.ToLower(b.title)),
			cmp.Compare(a.name, b.name),
		)
	})
	return l.filtered()
}

// filtered applies the filter to every column, hidden or not, and to the names. The cursor stays on its
// application while it is there.
func (l appList) filtered() appList {
	current := ""
	if l.cursor < len(l.rows) {
		current = l.rows[l.cursor].name
	}
	l.rows = slices.DeleteFunc(l.offered(), func(a foundApp) bool {
		return !containsFold(a.name, l.filter.Value()) && !slices.ContainsFunc(l.all, func(c column) bool { return containsFold(c.of(a), l.filter.Value()) })
	})
	l.cursor = max(0, slices.IndexFunc(l.rows, func(a foundApp) bool { return a.name == current }))
	return l
}

// visible returns how many rows show at once: the files of the pick take lines too.
func (l appList) visible() int {
	chrome := listChrome
	if l.picking() {
		chrome += len(strings.Split(listFiles(l.files, 5), "\n"))
	}
	return max(1, min(listRows, l.height-chrome))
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
		if i == tagColumn && l.tagged() {
			header += pad("", tagWidth) + "  "
		}
		header += pad(title, widths[i]) + "  "
	}
	added, removed := l.changes()
	title, status := "Add to the configuration, or remove from it", fmt.Sprintf("%d of %d applications · %d selected · ", len(l.rows), len(offered), len(added))
	if len(removed) > 0 {
		status = styleFaint.Render(status) + styleKO.Render(fmt.Sprintf("%d removed", len(removed)))
	} else {
		status = styleFaint.Render(status + "0 removed")
	}
	if l.picking() {
		title, status = "Open with", styleFaint.Render(fmt.Sprintf("%d of %d applications", len(l.rows), len(offered)))
		header = header[len("[ ] "):]
	}
	if l.filtering || l.filter.Value() != "" {
		status = l.filter.View() + "  " + status
	}
	lines := []string{styleTitle.Render(title)}
	if l.picking() {
		lines = append(lines, strings.Split(listFiles(l.files, 5), "\n")...)
	}
	lines = append(lines, status, styleFaint.Render(header))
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
	pointer, mark := base.Render("  "), base.Render("[ ] ")
	styles := []lipgloss.Style{base, on(styleKind), faint, faint}
	if current {
		pointer, styles[0] = on(styleTitle).Render("> "), on(styleName)
	}
	if l.selected[a.name] {
		mark = on(styleOK).Render("[✓] ")
	}
	tag, tagStyle := "", base
	if !a.opensFiles && !l.picking() {
		tag, tagStyle = tagNoFile, on(styleWhy)
	}
	if l.picking() {
		mark = ""
		switch {
		case a.other:
			tag, tagStyle = "other type", on(styleWhy)
		case !a.configured:
			tag, tagStyle = "not in config", on(styleOK)
		case a.unruled:
			tag, tagStyle = "not in rules", on(styleOK)
		}
	} else if a.configured {
		mark, tag, tagStyle = faint.Render("[✓] "), "in config", on(styleOK)
		if !l.selected[a.name] {
			mark = base.Render("[") + on(styleKO).Render("✗") + base.Render("] ")
		}
		for i := range styles {
			styles[i] = faint.Italic(true)
		}
	}
	s := pointer + mark
	for i, c := range shownColumns {
		if i == tagColumn && l.tagged() {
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
	if l.picking() {
		more := ""
		switch {
		case l.more == nil:
		case l.showAll && !l.loaded:
			more = " • finding the other applications…"
		case l.showAll:
			more = " • a hide the other applications"
		case l.loaded:
			more = fmt.Sprintf(" • a show %d other applications", len(l.apps)-len(l.offered()))
		default:
			more = " • a show the other applications"
		}
		save := ""
		if len(l.rows) > 0 {
			switch a := l.rows[l.cursor]; {
			case !a.configured:
				save = " • o open, add to the configuration"
			case a.unruled:
				save = " • o open, add to the rules"
			}
		}
		return fmt.Sprintf("↑↓ move • / filter • i %s app IDs%s\nenter open%s • d open, make it the default • esc %s", ids, more, save, esc)
	}
	all := ""
	if l.showAll {
		all = " • a hide those that take no file"
	} else if n := len(l.apps) - len(l.offered()); n > 0 {
		all = fmt.Sprintf(" • a show %d more that take no file", n)
	}
	return fmt.Sprintf("space select • / filter • s sort by %s • i %s app IDs%s\nenter save • esc %s",
		strings.ToLower(l.columns()[l.nextSort()].title), ids, all, esc)
}

// pad fills s with spaces up to width, in terminal cells.
func pad(s string, width int) string {
	return s + strings.Repeat(" ", max(0, width-lipgloss.Width(s)))
}

// widest returns the width of the widest of texts, in terminal cells.
func widest(texts []string) int {
	return lo.Max(lo.Map(texts, func(text string, _ int) int { return lipgloss.Width(text) }))
}

// containsFold reports whether s contains part, case aside.
func containsFold(s, part string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(part))
}
