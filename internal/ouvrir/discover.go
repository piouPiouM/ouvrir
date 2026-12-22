package ouvrir

import (
	"bytes"
	"cmp"
	"errors"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/rkoesters/xdg/keyfile"
	"github.com/samber/lo"
	"github.com/samber/mo"
)

// foundApp is an application of this machine, as the configuration would name it.
type foundApp struct {
	App
	name       string // in the configuration: the desktop ID, or the file name of an AppImage
	id         string // the desktop ID, or the path of an AppImage without a desktop entry
	title      string // the name people know, as menus show it
	visible    bool   // in the menus
	opensFiles bool   // its command takes files
	configured bool   // the configuration has it
	other      bool   // the pick: its desktop entry does not open the type of the files
	unruled    bool   // the pick: the configuration has it, but no rule gives it for the files
	program    string // the path of what its command runs, when it adds no arguments
}

// desktopEntries returns the paths of the desktop entries, the first of each ID. They come
// from the XDG data directories only: desktopFile looks nowhere else.
func desktopEntries() []string {
	paths := lo.FlatMap(dataDirs(), func(dir string, _ int) []string { return desktopEntriesIn(filepath.Join(dir, "applications")) })
	return lo.UniqBy(paths, filepath.Base)
}

// desktopEntriesIn returns the paths of the desktop entries of the directory dir. A broken
// link is none: it hides no other.
func desktopEntriesIn(dir string) []string {
	files, _ := os.ReadDir(dir) // a missing directory has none
	return lo.FilterMap(files, func(file os.DirEntry, _ int) (string, bool) {
		path := filepath.Join(dir, file.Name())
		return path, strings.HasSuffix(path, ".desktop") && fileExists(path)
	})
}

// desktopID returns the ID of the desktop entry at path, without .desktop.
func desktopID(path string) string {
	return strings.TrimSuffix(filepath.Base(path), ".desktop")
}

// desktopApps returns the application of each of the desktop entries paths that can run
// here and whose ID and Name keep accepts: finding whether one can run costs more than reading it.
func desktopApps(paths []string, keep func(id, title string) bool) []foundApp {
	locale := menuLocale()
	return present(mapParallel(paths, func(path string) mo.Option[foundApp] { return desktopApp(path, locale, keep) }))
}

// menuLocale returns the language of the menus. keyfile.DefaultLocale reads LANGUAGE, a list
// such as fr:en, as one language.
// shortcut: the first language only; try the others if entries lack it often.
func menuLocale() keyfile.Locale {
	first, _, _ := strings.Cut(cmp.Or(os.Getenv("LANGUAGE"), os.Getenv("LC_ALL"), os.Getenv("LC_MESSAGES"), os.Getenv("LANG")), ":")
	locale, err := keyfile.ParseLocale(first)
	if err != nil {
		return keyfile.Locale{} // the names without translation
	}
	return locale
}

// entryGroup is the group of a desktop entry that describes the application.
const entryGroup = "Desktop Entry"

// readKeyFile reads the desktop entry at path, if it is a valid one.
func readKeyFile(path string) mo.Option[*keyfile.KeyFile] {
	file, err := os.Open(path)
	if err != nil {
		return mo.None[*keyfile.KeyFile]()
	}
	defer func() { _ = file.Close() }() // read-only: a close error loses nothing
	entry, err := keyfile.New(file)
	return mo.TupleToOption(entry, err == nil)
}

// desktopTitle returns the Name of the desktop entry at path, as the menus show it, or ""
// when it has none.
func desktopTitle(path string, locale keyfile.Locale) string {
	entry, ok := readKeyFile(path).Get()
	if !ok {
		return ""
	}
	title, err := entry.LocaleStringWithLocale(entryGroup, "Name", locale)
	if err != nil {
		return ""
	}
	return title
}

// desktopEntry is what ouvrir reads of a desktop entry.
type desktopEntry struct {
	id, title         string
	command           string // its Exec line
	needs             string // the program without which it is hidden, or ""
	dbus              bool   // D-Bus can start it
	terminal, visible bool
	hasTypes          bool // it says which MIME types it opens
}

// readDesktopEntry returns the desktop entry at path, or none when it is invalid, deleted,
// or not an application.
func readDesktopEntry(path string, locale keyfile.Locale) mo.Option[desktopEntry] {
	file, ok := readKeyFile(path).Get()
	if !ok {
		return mo.None[desktopEntry]()
	}
	// Only the keys in use, as the menus do: desktop.New rejects the entry for any other that is invalid.
	on := func(key string) bool {
		value, err := file.Bool(entryGroup, key)
		return err == nil && value
	}
	title, titleErr := file.LocaleStringWithLocale(entryGroup, "Name", locale)
	command, commandErr := file.String(entryGroup, "Exec")
	needs, needsErr := file.String(entryGroup, "TryExec")
	valid := errors.Join(titleErr, commandErr, needsErr) == nil && title != "" &&
		file.Value(entryGroup, "Type") == "Application" && !on("Hidden")
	return mo.TupleToOption(desktopEntry{
		id:       desktopID(path),
		title:    title,
		command:  command,
		needs:    needs,
		dbus:     on("DBusActivatable"),
		terminal: on("Terminal"),
		visible:  !on("NoDisplay"),
		hasTypes: file.Value(entryGroup, "MimeType") != "",
	}, valid)
}

// takesFiles reports whether the command of e, or the application on D-Bus, takes files.
func (e desktopEntry) takesFiles() bool {
	return containsAny(e.command, fileCodes) || e.dbus && e.hasTypes
}

// each reports whether the command of e opens one file per run.
func (e desktopEntry) each() bool { return containsAny(e.command, []string{"%f", "%u"}) }

// containsAny reports whether text contains one of parts.
func containsAny(text string, parts []string) bool {
	return lo.SomeBy(parts, func(part string) bool { return strings.Contains(text, part) })
}

// desktopApp returns the application of the desktop entry at path, or none when the entry is
// not an application, not one to keep, or cannot run here.
func desktopApp(path string, locale keyfile.Locale, keep func(id, title string) bool) mo.Option[foundApp] {
	entry, ok := readDesktopEntry(path, locale).Get()
	if !ok || !keep(entry.id, entry.title) || entry.needs != "" && notFound(entry.needs) != "" {
		return mo.None[foundApp]()
	}
	app := foundApp{
		App: App{Desktop: entry.id}, name: entry.id, id: entry.id, title: entry.title,
		visible: entry.visible, opensFiles: entry.takesFiles(),
	}
	// Flatpak exports the entry: the app is installed, no need for the slow flatpak list. An
	// entry with another ID is one more command of the same flatpak: it stays a desktop one.
	if desktopKey(path, "X-Flatpak") == entry.id {
		app.App = App{Flatpak: entry.id, Each: entry.each()}
		return checked(app).Map(func(app foundApp) (foundApp, bool) { return app, notFound("flatpak") == "" })
	}
	return entry.asItRuns(app).
		FlatMap(checked).
		Map(func(app foundApp) (foundApp, bool) { return app, app.installed(true) })
}

// asItRuns returns app, of the entry e, as what its command runs: an AppImage, or a terminal
// application, else the entry itself. It returns none when the program is not there.
func (e desktopEntry) asItRuns(app foundApp) mo.Option[foundApp] {
	run, ok := parseExec(e.command).Get()
	if !ok {
		return mo.TupleToOption(app, e.dbus || mayRun(e.command))
	}
	program, err := exec.LookPath(run.argv[0])
	if len(run.argv) == 1 {
		app.program = program
	}
	switch {
	case err != nil:
		return mo.TupleToOption(app, e.dbus)
	case filepath.IsAbs(program) && isAppImage(program):
		app.App = App{AppImage: shortenHome(program), Args: run.argv[1:], Env: run.env, Each: e.each()}
	case e.terminal:
		app.App = App{Cmd: run.argv[0], Args: run.argv[1:], Env: run.env, Each: e.each()}
	}
	return mo.Some(app)
}

// checked returns app with its kind, or none when it does not have exactly one.
func checked(app foundApp) mo.Option[foundApp] {
	err := app.check()
	return mo.TupleToOption(app, err == nil)
}

// mayRun reports whether the program of an Exec line is found. One with a quoted space or an
// escape, which parseExec does not read either, has the benefit of the doubt.
func mayRun(line string) bool {
	words := strings.Fields(line)
	return len(words) > 0 && (strings.ContainsAny(words[0], "\"\\") || notFound(words[0]) == "")
}

// fileCodes are the field codes of an Exec line that stand for the files.
var fileCodes = []string{"%f", "%F", "%u", "%U"}

// otherCodes are the field codes that stand for the icon, the name and the path of the entry.
var otherCodes = []string{"%i", "%c", "%k"}

// execLine is an Exec line: the environment that env sets, and the command without the field
// codes.
type execLine struct {
	env  map[string]string
	argv []string
}

// parseExec splits an Exec line. It returns none for a line the configuration cannot express.
// shortcut: no escapes, no quoted spaces, no files before arguments; such an entry stays a
// desktop application, which runs the line itself.
func parseExec(line string) mo.Option[execLine] {
	words := lo.Map(strings.Fields(line), func(word string, _ int) string { return unquoted(word) })
	words = lo.Without(words, otherCodes...)
	argv := lo.Without(words, fileCodes...)
	filesLast := slices.Equal(argv, words[:len(argv)])
	if !filesLast || lo.SomeBy(argv, func(word string) bool { return strings.ContainsAny(word, "\"\\%") }) {
		return mo.None[execLine]()
	}
	run := splitEnv(argv)
	return mo.TupleToOption(run, len(run.argv) > 0 && !strings.HasPrefix(run.argv[0], "-")) // an option of env
}

// unquoted returns word without the double quotes around it.
func unquoted(word string) string {
	if len(word) > 1 && word[0] == '"' && word[len(word)-1] == '"' {
		return word[1 : len(word)-1]
	}
	return word
}

// splitEnv returns the command that argv runs, and the environment, when it runs it through
// env.
func splitEnv(argv []string) execLine {
	if len(argv) == 0 || filepath.Base(argv[0]) != "env" {
		return execLine{argv: argv}
	}
	command := lo.DropWhile(argv[1:], func(word string) bool { return strings.Contains(word, "=") })
	variables := argv[1 : len(argv)-len(command)]
	return execLine{argv: command, env: lo.SliceToMap(variables, func(variable string) (string, string) {
		name, value, _ := strings.Cut(variable, "=")
		return name, value
	})}
}

// appImages returns the AppImages whose name keep accepts, found next to those of entries, on PATH, in the home
// directory and in its visible folders: no standard says where they go.
// shortcut: one level of folders; go deeper if people nest them, at the cost of the scan.
func appImages(entries []foundApp, keep func(name string) bool) []foundApp {
	paths := lo.FlatMap(appImageDirs(entries), func(dir string, _ int) []string {
		files, _ := os.ReadDir(dir) // a file, or a missing PATH entry, has none
		return lo.FilterMap(files, func(file os.DirEntry, _ int) (string, bool) {
			return filepath.Join(dir, file.Name()), !file.IsDir() && keep(appImageName(file.Name()))
		})
	})
	return present(mapParallel(paths, appImage))
}

// appImageDirs returns the directories where appImages looks, once each.
func appImageDirs(entries []foundApp) []string {
	near := lo.FilterMap(entries, func(entry foundApp, _ int) (string, bool) {
		return filepath.Dir(expandHome(entry.value)), entry.kind == "appimage"
	})
	dirs := slices.Concat(near, filepath.SplitList(os.Getenv("PATH")), homeFolders())
	cleaned := lo.Map(dirs, func(dir string, _ int) string { return filepath.Clean(dir) })
	return lo.Uniq(lo.Filter(cleaned, func(dir string, _ int) bool { return filepath.IsAbs(dir) }))
}

// homeFolders returns the home directory, then its visible folders and files.
func homeFolders() []string {
	home := homeDir()
	if home == "" {
		return nil
	}
	children, _ := os.ReadDir(home) // unreadable: nothing to find there
	return append([]string{home}, lo.FilterMap(children, func(child os.DirEntry, _ int) (string, bool) {
		return filepath.Join(home, child.Name()), !strings.HasPrefix(child.Name(), ".")
	})...)
}

// appImage returns the application of the file at path, if it is an AppImage.
func appImage(path string) mo.Option[foundApp] {
	if !isAppImage(path) {
		return mo.None[foundApp]()
	}
	name, short := appImageName(filepath.Base(path)), shortenHome(path)
	return checked(foundApp{App: App{AppImage: short}, name: name, id: short, title: name, visible: true, opensFiles: true})
}

// appImageName returns the name of the AppImage file, without its extension.
func appImageName(file string) string {
	if ext := filepath.Ext(file); strings.EqualFold(ext, ".appimage") {
		return strings.TrimSuffix(file, ext)
	}
	return file
}

// isAppImage reports whether the file at path is an executable AppImage: by its extension,
// or by the magic bytes of the format, AI then 1 or 2, at offset 8 of the ELF header.
func isAppImage(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&0o111 == 0 {
		return false
	}
	if strings.EqualFold(filepath.Ext(path), ".appimage") {
		return true
	}
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() { _ = file.Close() }() // read-only: a close error loses nothing
	head := make([]byte, 11)
	if _, err := io.ReadFull(file, head); err != nil {
		return false
	}
	return bytes.HasPrefix(head, []byte("\x7fELF")) && (string(head[8:]) == "AI\x01" || string(head[8:]) == "AI\x02")
}

// shortenHome is the reverse of expandHome: the configuration then suits any $HOME.
func shortenHome(path string) string {
	home := homeDir()
	if home == "" {
		return path
	}
	if rest, ok := strings.CutPrefix(path, strings.TrimSuffix(home, "/")+"/"); ok {
		return "~/" + rest
	}
	return path
}

// lookup returns the applications called name, ignoring case: the desktop entries with
// this ID, else with it as the last part of their ID (org.mozilla.firefox), else with this
// Name; else the program on PATH; else the AppImages with this file name, version aside.
func lookup(name string) []foundApp {
	paths := desktopEntries()
	// By ID first: the file names tell it, without reading the entries.
	for _, idOf := range []func(path string) string{desktopID, func(path string) string { return lastPart(desktopID(path)) }} {
		matching := lo.Filter(paths, func(path string, _ int) bool { return strings.EqualFold(idOf(path), name) })
		if apps := distinct(desktopApps(matching, anyApp)); len(apps) > 0 {
			return apps
		}
	}
	if apps := distinct(desktopApps(paths, func(_, title string) bool { return strings.EqualFold(title, name) })); len(apps) > 0 {
		return apps
	}
	if app, ok := onPath(name).Get(); ok {
		return []foundApp{app}
	}
	return distinct(appImages(desktopApps(paths, anyApp), func(file string) bool {
		rest, ok := strings.CutPrefix(strings.ToLower(file), strings.ToLower(name))
		return ok && (rest == "" || versionSuffix.MatchString(rest))
	}))
}

var versionSuffix = regexp.MustCompile(`^[-_. ]v?\d`)

// search returns the applications whose name, or ID, contains part, case aside: those
// called part first. The program part on PATH is one only when nothing else is called so.
// Entries hidden from the menus need their full name.
func search(part string) []foundApp {
	paths := desktopEntries()
	called := func(app foundApp) bool {
		return strings.EqualFold(app.id, part) || strings.EqualFold(lastPart(app.id), part) || strings.EqualFold(app.title, part)
	}
	apps := desktopApps(paths, func(id, title string) bool { return containsFold(id, part) || containsFold(title, part) })
	apps = lo.Filter(apps, func(app foundApp, _ int) bool { return app.visible || called(app) })
	if lo.NoneBy(apps, called) {
		onPath(part).ForEach(func(app foundApp) { apps = append(apps, app) })
	}
	near := apps // AppImages hide next to those of the entries: read them all only when nothing matched
	if len(apps) == 0 {
		near = desktopApps(paths, anyApp)
	}
	apps = append(apps, appImages(near, func(file string) bool { return containsFold(file, part) })...)
	slices.SortStableFunc(apps, byTitle)
	calledSo, others := lo.FilterReject(apps, func(app foundApp, _ int) bool { return called(app) })
	return distinct(slices.Concat(calledSo, others))
}

// byTitle compares the titles of two applications, case aside.
func byTitle(a, b foundApp) int {
	return cmp.Compare(strings.ToLower(a.title), strings.ToLower(b.title))
}

// lastPart returns firefox for org.mozilla.firefox.
func lastPart(id string) string {
	return id[strings.LastIndex(id, ".")+1:]
}

// onPath returns the terminal application of the program name, if it is on PATH.
func onPath(name string) mo.Option[foundApp] {
	if strings.ContainsAny(name, "/ \t") {
		return mo.None[foundApp]()
	}
	if path, err := exec.LookPath(name); err != nil || isAppImage(path) { // appImages finds these
		return mo.None[foundApp]()
	}
	return checked(foundApp{App: App{Cmd: name}, name: name, id: name, title: name})
}

func anyApp(string, string) bool { return true }

// distinct returns apps, only the first of those that run the same thing.
func distinct(apps []foundApp) []foundApp { return lo.UniqBy(apps, foundApp.key) }

// key identifies what a runs, whatever its name. An AppImage counts once through symlinks.
func (a App) key() [2]string {
	if a.kind != "appimage" {
		return [2]string{a.kind, a.value}
	}
	path := expandHome(a.value)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	return [2]string{a.kind, path}
}

// genericParts are the parts of a desktop ID that do not tell which application it is:
// desktop environments, their toolkits, and words any application could use.
var genericParts = []string{
	"budgie", "cinnamon", "cosmic", "dde", "deepin", "enlightenment", "gnome", "hyprland", "kde", "lxde", "lxqt",
	"mate", "pantheon", "plasma", "sway", "unity", "xfce",
	"gtk", "qt",
	"app", "application", "client", "default", "desktop", "gui", "linux", "main",
}

// shortID returns the last part of a desktop ID that is not generic, version aside (gtk3):
// Maps for org.gnome.Maps, vpn for proton.vpn.app.gtk. The first part, a domain such as
// org, never counts: without another, it returns the whole ID. Nor does one that starts
// with a digit, part of a version: libreoffice24.8-writer stays whole.
func shortID(id string) string {
	parts := strings.Split(id, ".")
	for _, part := range slices.Backward(parts[1:]) {
		if telling(part) {
			return part
		}
	}
	return id
}

// telling reports whether part, of a desktop ID, tells which application it is.
func telling(part string) bool {
	return part != "" && (part[0] < '0' || part[0] > '9') &&
		!slices.Contains(genericParts, strings.TrimRight(strings.ToLower(part), "0123456789"))
}

// shortKey returns the key of the application id in the configuration: its short ID, in
// lowercase and without spaces.
func shortKey(id string) string { return machineName(shortID(id)) }

func machineName(name string) string {
	return strings.Join(strings.Fields(strings.ToLower(name)), "-")
}

// shortKey returns the key of a in the configuration: from its ID, or from its name for an
// AppImage without a desktop entry, which has none.
func (a foundApp) shortKey() string {
	if strings.Contains(a.id, "/") {
		return machineName(a.name)
	}
	return shortKey(a.id)
}

// keyed returns apps, with their title, by their key in c: the short desktop ID, maps for
// org.gnome.Maps, or their full name when c, or another of apps, has that key.
func (c *Config) keyed(apps []foundApp) map[string]App {
	byKey := map[string]App{}
	taken := func(key string) bool { return lo.HasKey(byKey, key) || c.appNamed(key).IsPresent() }
	for _, app := range apps {
		key := app.shortKey()
		shared := lo.SomeBy(apps, func(other foundApp) bool {
			return other.name != app.name && (machineName(other.name) == key || other.shortKey() == key)
		})
		if shared || c.appNamed(key).IsPresent() {
			key = machineName(app.name)
		}
		app.Title = app.title
		byKey[freeName(key, "-"+app.kind, taken)] = app.App
	}
	return byKey
}

// scan returns the applications of this machine that the menus show, once each, and those
// of c whatever the menus say. The new ones get a name free in c. The xdg-open that the file
// does not have is not one of them: nothing there to remove.
func (c *Config) scan() []foundApp {
	entries := desktopApps(desktopEntries(), anyApp)
	apps := c.known(entries, appImages(entries, func(string) bool { return true }))
	return lo.Reject(apps, func(app foundApp, _ int) bool { return c.implicit && app.configured && app.name == "xdg-open" })
}

// suggestions returns the installed applications that open files of type mime, as their
// desktop entries and the mimeapps.list files say, those of c included.
// shortcut: the type itself, not its parents (text/plain for text/markdown); add them if
// the lists come out short.
func (c *Config) suggestions(mime string) []foundApp {
	if mime == "" {
		return nil
	}
	byMime, removed, _ := scanMimeApps(mimeAppsFiles()) // unreadable: the entries still tell
	paths := lo.Filter(desktopEntries(), func(path string, _ int) bool {
		id := desktopID(path)
		declared := slices.Contains(strings.Split(desktopKey(path, "MimeType"), ";"), mime) && !slices.Contains(removed[mime], id)
		return declared || slices.Contains(byMime[mime], id)
	})
	return c.openers(desktopApps(paths, anyApp))
}

// others returns the installed applications that open files, of any type, but those of c
// called names, that the pick has already, and those in suggested.
func (c *Config) others(names []string, suggested []foundApp) []foundApp {
	openers := without(c.openers(desktopApps(desktopEntries(), anyApp)), names)
	return lo.FilterMap(openers, func(app foundApp, _ int) (foundApp, bool) {
		offered := lo.SomeBy(suggested, func(other foundApp) bool { return other.key() == app.key() })
		app.other = true
		return app, !offered
	})
}

// openers returns those of entries that open files, by title: those of c, once each and as c
// runs them, when they can run, and the others that the menus show.
func (c *Config) openers(entries []foundApp) []foundApp {
	opening := lo.Filter(c.known(entries, nil), func(app foundApp, _ int) bool { return app.opensFiles })
	running := lo.FilterMap(opening, func(app foundApp, _ int) (foundApp, bool) {
		if !app.configured {
			return app, true
		}
		app.App, app.unruled = c.Apps[app.name], true
		app.title = cmp.Or(app.Title, app.name)
		return app, app.installed(c.here) // not c.installed: its cache is not for concurrent use
	})
	apps := lo.UniqBy(running, func(app foundApp) string { return app.name }) // several entries may run one application of c
	slices.SortStableFunc(apps, byTitle)
	return apps
}

// without returns apps but those of the configuration called names.
func without(apps []foundApp, names []string) []foundApp {
	return lo.Reject(apps, func(app foundApp, _ int) bool { return app.configured && slices.Contains(names, app.name) })
}

// known returns entries then files, once each: those that c has under their name in c,
// marked configured, and the others that the menus show, under a name free in c.
func (c *Config) known(entries, files []foundApp) []foundApp {
	configured := c.namesByKey(entries)
	taken := map[string]bool{} // by the new ones, in lowercase: names ignore case
	isTaken := func(name string) bool { return taken[strings.ToLower(name)] || c.appNamed(name).IsPresent() }
	// Two entries may run one application: the one that takes files, and shows, wins.
	ranked := slices.SortedStableFunc(slices.Values(entries), func(a, b foundApp) int { return cmp.Compare(a.menuRank(), b.menuRank()) })
	var apps []foundApp
	// The files last: an AppImage with an entry is as its entry says.
	for _, app := range distinct(slices.Concat(ranked, files)) {
		switch name := configured[app.key()]; {
		case name != "":
			app.name, app.configured = name, true
		case !app.visible:
			continue
		default:
			app.name = freeName(app.name, "-"+app.kind, isTaken)
			taken[strings.ToLower(app.name)] = true
		}
		apps = append(apps, app)
	}
	return apps
}

// menuRank orders the entries that run one application, the best first.
func (a foundApp) menuRank() int {
	switch {
	case a.visible && a.opensFiles:
		return 0
	case a.visible:
		return 1
	}
	return 2
}

// namesByKey returns the name in c of what each of its applications runs, and of the entries
// that run the same.
func (c *Config) namesByKey(entries []foundApp) map[[2]string]string {
	// The scan removes by this name: nvim, not another one that runs nvim -R. So the shortest
	// commands come first, and what an application runs itself before the entries like it.
	length := func(name string) int { return len(strings.Fields(c.Apps[name].value)) + len(c.Apps[name].Args) }
	names := slices.SortedFunc(maps.Keys(c.Apps), func(a, b string) int {
		return cmp.Or(cmp.Compare(length(a), length(b)), cmp.Compare(a, b))
	})
	type run struct {
		key  [2]string
		name string
	}
	own := lo.Map(names, func(name string, _ int) run { return run{c.Apps[name].key(), name} })
	alike := lo.FlatMap(names, func(name string, _ int) []run {
		same := lo.Filter(entries, c.Apps[name].runBy())
		return lo.Map(same, func(entry foundApp, _ int) run { return run{entry.key(), name} })
	})
	byKey := map[[2]string]string{}
	for _, run := range slices.Concat(own, alike) {
		if byKey[run.key] == "" {
			byKey[run.key] = run.name
		}
	}
	return byKey
}

// runBy returns what tells whether an entry runs the application a.
func (a App) runBy() func(entry foundApp, _ int) bool {
	switch a.kind {
	case "desktop": // its entry may run a flatpak or an AppImage
		id := desktopID(desktopFile(a.value).OrEmpty())
		return func(entry foundApp, _ int) bool { return entry.id == id }
	case "gui", "cmd": // its entry may run the same program
		program, err := exec.LookPath(words(a.value)[0])
		return func(entry foundApp, _ int) bool {
			return err == nil && entry.program == program && (a.kind == "cmd") == (entry.kind == "cmd")
		}
	}
	return func(foundApp, int) bool { return false }
}
