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
	"github.com/samber/mo"
)

// column is a column of the scan list, which it can be sorted by.
type column struct {
	title string
	of    func(foundApp) string
}

// The columns of the lists, the App ID last: it shows only after i.
var (
	scanColumns = []column{
		{"Name", func(app foundApp) string { return app.title }},
		{"Kind", func(app foundApp) string { return app.kind }},
		{"App ID", func(app foundApp) string { return app.id }},
	}
	pickColumns = slices.Insert(slices.Clone(scanColumns), 2, column{"Runs", func(app foundApp) string { return app.value }})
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
	selected := lo.SliceToMap(apps, func(app foundApp) (string, bool) { return app.name, app.configured })
	return appList{all: scanColumns, filter: filter, selected: selected, height: listRows + listChrome}.sorted(apps, nameColumn)
}

// newPickList returns the list of the pick of the applications apps for files, in this order.
func newPickList(apps []foundApp, files []string) appList {
	list := newAppList(nil)
	list.all, list.files, list.sortBy, list.apps = pickColumns, files, -1, apps
	return list.filtered()
}

// pickApps asks on the terminal which of apps to keep: it returns those to add to the
// configuration, and the names of those to remove from it.
func pickApps(apps []foundApp) (added []foundApp, removed []string, err error) {
	list, err := runList(newAppList(apps), "scan")
	if err != nil {
		return nil, nil, err
	}
	added, removed = list.changes()
	return added, removed, nil
}

// changes returns the applications selected that the configuration does not have, and the
// names of those it has that are no longer selected, once each.
func (l appList) changes() (added []foundApp, removed []string) {
	added = lo.Filter(l.apps, func(app foundApp, _ int) bool { return !app.configured && l.selected[app.name] })
	removed = lo.FilterMap(l.apps, func(app foundApp, _ int) (string, bool) { return app.name, app.configured && !l.selected[app.name] })
	return added, lo.Uniq(removed)
}

// runList shows list on the terminal until it closes. flag names the command, for the error.
func runList(list appList, flag string) (appList, error) {
	tty, err := openTerminal(flag)
	if err != nil {
		return list, err
	}
	defer func() { _ = tty.Close() }() // the answer is already read: nothing to lose
	list.line, _ = currentLine(tty)
	end, err := tea.NewProgram(list, tea.WithInput(tty), tea.WithOutput(tty)).Run()
	if errors.Is(err, tea.ErrInterrupted) {
		return list, errCancelled
	}
	if err != nil {
		return list, err
	}
	closed, ok := end.(appList)
	if !ok || !closed.closed || closed.cancelled { // not closed: SIGTERM ended it, without an answer
		return closed, errCancelled
	}
	return closed, nil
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
	var command tea.Cmd
	l.filter, command = l.filter.Update(msg)
	return l.filtered(), command // a paste changes the filter too
}

// reaction is what a key makes of the list, and the command that follows.
type reaction struct {
	list    appList
	command tea.Cmd
}

func reacts(list appList, command tea.Cmd) mo.Option[reaction] {
	return mo.Some(reaction{list, command})
}

// press handles a key: those of both modes first, then those of the filter, or the list.
func (l appList) press(pressed tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	for _, handle := range []func(tea.KeyPressMsg) mo.Option[reaction]{l.pressAnywhere, l.pressInFilter, l.pressInPick, l.pressInList} {
		if after, handled := handle(pressed).Get(); handled {
			return after.list, after.command
		}
	}
	return l, nil
}

// pressAnywhere handles the keys that work while typing the filter too.
func (l appList) pressAnywhere(pressed tea.KeyPressMsg) mo.Option[reaction] {
	switch pressed.String() {
	case "ctrl+c":
		return reacts(l.cancel())
	case "up":
		return reacts(l.moved(-1), nil)
	case "down":
		return reacts(l.moved(1), nil)
	case "pgup":
		return reacts(l.moved(-l.visible()), nil)
	case "pgdown":
		return reacts(l.moved(l.visible()), nil)
	case "ctrl+a":
		if l.picking() {
			return reacts(l, nil)
		}
		return reacts(l.toggled(l.rows), nil)
	case "esc":
		if !l.filtering && l.filter.Value() == "" {
			return reacts(l.cancel())
		}
		l.filter.SetValue("")
		return reacts(l.leaveFilter().filtered(), nil)
	}
	return mo.None[reaction]()
}

// pressInFilter handles the other keys while typing the filter.
func (l appList) pressInFilter(pressed tea.KeyPressMsg) mo.Option[reaction] {
	if !l.filtering {
		return mo.None[reaction]()
	}
	if pressed.String() == "enter" {
		return reacts(l.leaveFilter(), nil)
	}
	var command tea.Cmd
	l.filter, command = l.filter.Update(pressed)
	return reacts(l.filtered(), command)
}

// pressInPick handles the keys that the pick has of its own, or that do nothing there.
func (l appList) pressInPick(pressed tea.KeyPressMsg) mo.Option[reaction] {
	if !l.picking() {
		return mo.None[reaction]()
	}
	switch name := pressed.String(); name {
	case "enter", "o", "d":
		if len(l.rows) == 0 {
			return reacts(l, nil)
		}
		l.closed, l.save, l.first = true, name == "o", name == "d"
		return reacts(l, tea.Quit)
	case "a":
		return reacts(l.toggleOthers())
	case "space", "x", "s":
		return reacts(l, nil) // the scan's
	}
	return mo.None[reaction]()
}

// pressInList handles the keys of the list, when not typing the filter.
func (l appList) pressInList(pressed tea.KeyPressMsg) mo.Option[reaction] {
	switch pressed.String() {
	case "enter":
		l.closed = true
		return reacts(l, tea.Quit)
	case "space", "x":
		if len(l.rows) > 0 {
			return reacts(l.toggled(l.rows[l.cursor:l.cursor+1]), nil)
		}
	case "/":
		l.filtering = true
		command := l.filter.Focus()
		return reacts(l, command)
	case "s":
		return reacts(l.sorted(l.apps, l.nextSort()), nil)
	case "i":
		l.showID = !l.showID
		if !l.showID && l.sortBy == l.idColumn() {
			return reacts(l.sorted(l.apps, nameColumn), nil)
		}
		return reacts(l, nil)
	case "a":
		l.showAll = !l.showAll
		return reacts(l.filtered(), nil)
	case "k":
		return reacts(l.moved(-1), nil)
	case "j":
		return reacts(l.moved(1), nil)
	case "home", "g":
		return reacts(l.moved(-len(l.rows)), nil)
	case "end", "G":
		return reacts(l.moved(len(l.rows)), nil)
	}
	return mo.None[reaction]()
}

// cancel closes the list without an answer.
func (l appList) cancel() (appList, tea.Cmd) {
	l.closed, l.cancelled = true, true
	return l, tea.Quit
}

// leaveFilter goes back to the list, with the filter as it is.
func (l appList) leaveFilter() appList {
	l.filtering = false
	l.filter.Blur()
	return l
}

// toggleOthers shows or hides the other applications of the pick, which it finds the first
// time.
func (l appList) toggleOthers() (appList, tea.Cmd) {
	if l.more == nil {
		return l, nil
	}
	l.showAll = !l.showAll
	if l.asked {
		return l.filtered(), nil
	}
	l.asked = true
	return l, func() tea.Msg { return othersMsg(l.more()) }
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
	return lo.Filter(l.apps, func(app foundApp, _ int) bool {
		if l.picking() {
			return !app.other || l.showAll
		}
		return app.opensFiles || l.showAll || app.configured || l.selected[app.name]
	})
}

// toggled selects rows, or none of them when all are selected. Those of the configuration
// that are not selected leave it.
func (l appList) toggled(rows []foundApp) appList {
	all := lo.EveryBy(rows, func(app foundApp) bool { return l.selected[app.name] })
	for _, app := range rows {
		l.selected[app.name] = !all
	}
	return l
}

// sorted sorts apps by a column, then by name, case aside.
func (l appList) sorted(apps []foundApp, by int) appList {
	column := l.all[by]
	l.sortBy = by
	l.apps = slices.SortedStableFunc(slices.Values(apps), func(a, b foundApp) int {
		return cmp.Or(
			cmp.Compare(strings.ToLower(column.of(a)), strings.ToLower(column.of(b))),
			byTitle(a, b),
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
	l.rows = lo.Filter(l.offered(), func(app foundApp, _ int) bool { return l.matches(app) })
	l.cursor = max(0, slices.IndexFunc(l.rows, func(app foundApp) bool { return app.name == current }))
	return l
}

// matches reports whether the filter lets app through.
func (l appList) matches(app foundApp) bool {
	part := l.filter.Value()
	return containsFold(app.name, part) || lo.SomeBy(l.all, func(column column) bool { return containsFold(column.of(app), part) })
}

// visible returns how many rows show at once: the files of the pick take lines too.
func (l appList) visible() int {
	return max(1, min(listRows, l.height-listChrome-len(l.fileLines())))
}

// fileLines returns the lines that name the files of the pick: none for the scan.
func (l appList) fileLines() []string {
	if !l.picking() {
		return nil
	}
	return strings.Split(listFiles(l.files, 5), "\n")
}

func (l appList) View() tea.View {
	if l.closed {
		return tea.NewView("") // leaves nothing on the screen
	}
	columns := l.columns()
	widths := l.widths(columns)
	title := "Add to the configuration, or remove from it"
	if l.picking() {
		title = "Open with"
	}
	top := max(0, min(l.cursor-l.visible()/2, len(l.rows)-l.visible()))
	shownRows := l.rows[top:min(top+l.visible(), len(l.rows))]
	lines := slices.Concat(
		[]string{styleTitle.Render(title)},
		l.fileLines(),
		[]string{l.status(), styleFaint.Render(l.header(columns, widths))},
		lo.Map(shownRows, func(app foundApp, index int) string { return l.row(app, top+index == l.cursor, columns, widths) }),
		[]string{""},
		lo.Map(strings.Split(l.help(), "\n"), func(line string, _ int) string { return styleFaint.Render(line) }),
	)
	if l.width > 0 {
		cut := lipgloss.NewStyle().MaxWidth(l.width)
		lines = lo.Map(lines, func(line string, _ int) string { return cut.Render(line) })
	}
	return tea.NewView(strings.Join(lines, "\n"))
}

// heading returns the title of a column, by its index, with the mark of the one the list is
// sorted by.
func (l appList) heading(column column, index int) string {
	if index == l.sortBy {
		return column.title + " ↓"
	}
	return column.title
}

// widths returns the width of each of columns, for all the applications on offer: the
// columns stay still while filtering.
func (l appList) widths(columns []column) []int {
	offered := l.offered()
	return lo.Map(columns, func(column column, index int) int {
		values := lo.Map(offered, func(app foundApp, _ int) string { return shown(column.of(app)) })
		return max(lipgloss.Width(l.heading(column, index)), widest(values))
	})
}

// header returns the titles of columns, above their rows.
func (l appList) header(columns []column, widths []int) string {
	header := "      "
	if l.picking() {
		header = "  " // without the marks
	}
	for index, column := range columns {
		if index == tagColumn && l.tagged() {
			header += pad("", tagWidth) + "  "
		}
		header += pad(l.heading(column, index), widths[index]) + "  "
	}
	return header
}

// status returns the filter, if any, and how many applications show, and change.
func (l appList) status() string {
	status := fmt.Sprintf("%d of %d applications", len(l.rows), len(l.offered()))
	added, removed := l.changes()
	switch {
	case l.picking():
		status = styleFaint.Render(status)
	case len(removed) > 0:
		status = styleFaint.Render(fmt.Sprintf("%s · %d selected · ", status, len(added))) + styleKO.Render(fmt.Sprintf("%d removed", len(removed)))
	default:
		status = styleFaint.Render(fmt.Sprintf("%s · %d selected · 0 removed", status, len(added)))
	}
	if l.filtering || l.filter.Value() != "" {
		return l.filter.View() + "  " + status
	}
	return status
}

// rowStyle is how the parts of a row look: on the current line, all of them carry its
// background, as a style ends with a reset, which would cut it.
type rowStyle struct{ base, faint lipgloss.Style }

// on returns style with the background of the row.
func (r rowStyle) on(style lipgloss.Style) lipgloss.Style { return style.Inherit(r.base) }

// row renders one application. The current one gets a background over the whole line, and no
// faint text, to read its columns across.
func (l appList) row(app foundApp, current bool, columns []column, widths []int) string {
	look := rowStyle{base: lipgloss.NewStyle(), faint: styleFaint}
	if current {
		look.base = look.base.Background(l.line)
		look.faint = look.base
	}
	pointer, styles := look.base.Render("  "), []lipgloss.Style{look.base, look.on(styleKind), look.faint, look.faint}
	if current {
		pointer, styles[0] = look.on(styleTitle).Render("> "), look.on(styleName)
	}
	if app.configured && !l.picking() {
		styles = lo.RepeatBy(len(styles), func(int) lipgloss.Style { return look.faint.Italic(true) })
	}
	tag, tagStyle := l.tag(app)
	tagStyle = look.on(tagStyle)
	line := pointer + l.mark(app, look)
	for index, column := range columns {
		if index == tagColumn && l.tagged() {
			line += tagStyle.Render(pad(tag, tagWidth)) + look.base.Render("  ")
			tag = ""
		}
		line += styles[index].Render(pad(shown(column.of(app)), widths[index])) + look.base.Render("  ")
	}
	line += tagStyle.Render(tag)
	if current {
		line += look.base.Render(pad("", l.width-lipgloss.Width(line)))
	}
	return line
}

// mark returns the box of app in the scan: selected, removed or neither. The pick has none.
func (l appList) mark(app foundApp, look rowStyle) string {
	switch selected := l.selected[app.name]; {
	case l.picking():
		return ""
	case app.configured && selected:
		return look.faint.Render("[✓] ")
	case app.configured:
		return look.base.Render("[") + look.on(styleKO).Render("✗") + look.base.Render("] ")
	case selected:
		return look.on(styleOK).Render("[✓] ")
	}
	return look.base.Render("[ ] ")
}

// tag returns what to know of app, or "", and its style.
func (l appList) tag(app foundApp) (string, lipgloss.Style) {
	if l.picking() {
		switch {
		case app.other:
			return "other type", styleWhy
		case !app.configured:
			return "not in config", styleOK
		case app.unruled:
			return "not in rules", styleOK
		}
		return "", lipgloss.NewStyle()
	}
	switch {
	case app.configured:
		return "in config", styleOK
	case !app.opensFiles:
		return tagNoFile, styleWhy
	}
	return "", lipgloss.NewStyle()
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
		return fmt.Sprintf("↑↓ move • / filter • i %s app IDs%s\nenter open%s • d open, make it the default • esc %s", ids, l.othersHelp(), l.saveHelp(), esc)
	}
	return fmt.Sprintf("space select • / filter • s sort by %s • i %s app IDs%s\nenter save • esc %s",
		strings.ToLower(l.columns()[l.nextSort()].title), ids, l.hiddenHelp(), esc)
}

// othersHelp says what a does in the pick.
func (l appList) othersHelp() string {
	switch {
	case l.more == nil:
		return ""
	case l.showAll && !l.loaded:
		return " • finding the other applications…"
	case l.showAll:
		return " • a hide the other applications"
	case l.loaded:
		return fmt.Sprintf(" • a show %d other applications", len(l.apps)-len(l.offered()))
	}
	return " • a show the other applications"
}

// saveHelp says what o does for the current application of the pick.
func (l appList) saveHelp() string {
	if len(l.rows) == 0 {
		return ""
	}
	switch app := l.rows[l.cursor]; {
	case !app.configured:
		return " • o open, add to the configuration"
	case app.unruled:
		return " • o open, add to the rules"
	}
	return ""
}

// hiddenHelp says what a does in the scan.
func (l appList) hiddenHelp() string {
	hidden := len(l.apps) - len(l.offered())
	switch {
	case l.showAll:
		return " • a hide those that take no file"
	case hidden > 0:
		return fmt.Sprintf(" • a show %d more that take no file", hidden)
	}
	return ""
}

// pad fills text with spaces up to width, in terminal cells.
func pad(text string, width int) string {
	return text + strings.Repeat(" ", max(0, width-lipgloss.Width(text)))
}

// widest returns the width of the widest of texts, in terminal cells.
func widest(texts []string) int {
	return lo.Max(lo.Map(texts, func(text string, _ int) int { return lipgloss.Width(text) }))
}

// containsFold reports whether text contains part, case aside.
func containsFold(text, part string) bool {
	return strings.Contains(strings.ToLower(text), strings.ToLower(part))
}
