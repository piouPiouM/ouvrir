package ouvrir

import (
	"maps"
	"slices"
	"strings"

	"github.com/samber/lo"
)

// namedChoice is a name that completion offers, and what it says of it.
type namedChoice struct{ name, description string }

// line returns c as the shell completion takes it: its description after a tab.
func (c namedChoice) line(int) string { return c.name + "\t" + c.description }

// choices returns the names and aliases of the applications of c, sorted by name, each with
// its description: its kind and value, or the name it is an alias of.
func (c *Config) choices() []namedChoice {
	return lo.FlatMap(slices.Sorted(maps.Keys(c.Apps)), func(name string, _ int) []namedChoice {
		app := c.Apps[name]
		names := []namedChoice{{name, app.kind + ": " + app.value}}
		if app.Alias != "" && !strings.EqualFold(app.Alias, name) {
			names = append(names, namedChoice{app.Alias, "alias of " + name})
		}
		return names
	})
}

// AppNames returns the names and aliases of the applications of the configuration, each
// with its description after a tab, for the shell completion. Without a configuration, none.
func AppNames() []string {
	config, err := load()
	if err != nil {
		return nil
	}
	return lo.Map(config.choices(), namedChoice.line)
}

// InstalledNames returns names that info app finds, each with its title after a tab, for
// the shell completion: the last part of the ID of the desktop entries shown in the menus,
// their name in the menus when one word, and the AppImages. Not the programs on PATH: the
// shell completes those.
func InstalledNames() []string {
	entries := lo.Filter(desktopApps(desktopEntries(), anyApp), func(app foundApp, _ int) bool { return app.visible })
	names := lo.FlatMap(entries, func(app foundApp, _ int) []namedChoice {
		last := namedChoice{lastPart(app.id), app.title}
		if strings.ContainsAny(app.title, " \t") {
			return []namedChoice{last}
		}
		return []namedChoice{last, {app.title, app.title}}
	})
	images := lo.Map(appImages(entries, func(string) bool { return true }), func(app foundApp, _ int) namedChoice {
		return namedChoice{app.name, app.id}
	})
	named := lo.Filter(slices.Concat(names, images), func(name namedChoice, _ int) bool { return name.name != "" })
	unique := lo.UniqBy(named, func(name namedChoice) string { return strings.ToLower(name.name) })
	return slices.Sorted(slices.Values(lo.Map(unique, namedChoice.line)))
}
