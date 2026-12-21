package ouvrir

import (
	"maps"
	"slices"
	"strings"
)

// choices returns the names and aliases of the applications of c, sorted by name, each with
// its description: its kind and value, or the name it is an alias of.
func (c *Config) choices() [][2]string {
	var names [][2]string
	for _, n := range slices.Sorted(maps.Keys(c.Apps)) {
		a := c.Apps[n]
		names = append(names, [2]string{n, a.kind + ": " + a.value})
		if a.Alias != "" && !strings.EqualFold(a.Alias, n) {
			names = append(names, [2]string{a.Alias, "alias of " + n})
		}
	}
	return names
}

// AppNames returns the names and aliases of the applications of the configuration, each
// with its description after a tab, for the shell completion. Without a configuration, none.
func AppNames() []string {
	c, err := load()
	if err != nil {
		return nil
	}
	var names []string
	for _, n := range c.choices() {
		names = append(names, n[0]+"\t"+n[1])
	}
	return names
}

// InstalledNames returns names that info app finds, each with its title after a tab, for
// the shell completion: the last part of the ID of the desktop entries shown in the menus,
// their name in the menus when one word, and the AppImages. Not the programs on PATH: the
// shell completes those.
func InstalledNames() []string {
	entries := slices.DeleteFunc(desktopApps(desktopEntries(), anyApp), func(a foundApp) bool { return !a.visible })
	seen := map[string]bool{}
	var names []string
	add := func(name, title string) {
		if name != "" && !seen[strings.ToLower(name)] {
			seen[strings.ToLower(name)] = true
			names = append(names, name+"\t"+title)
		}
	}
	for _, a := range entries {
		add(lastPart(a.id), a.title)
		if !strings.ContainsAny(a.title, " \t") {
			add(a.title, a.title)
		}
	}
	for _, a := range appImages(entries, func(string) bool { return true }) {
		add(a.name, a.id)
	}
	slices.Sort(names)
	return names
}
