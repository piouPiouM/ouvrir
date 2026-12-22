package ouvrir

import (
	"cmp"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/samber/lo"
	"github.com/samber/mo"
)

// How closely a pattern matches a file, the closest first.
const (
	rankName = iota // a file name glob
	rankMIME        // a MIME type
	rankGlob        // a MIME glob
	rankAny         // '*'
)

// rank returns how closely one of patterns matches a file of MIME type mime and base name
// base, or none when no pattern does.
func rank(patterns []string, mime, base string) mo.Option[int] {
	ranks := lo.FilterMap(patterns, func(pattern string, _ int) (int, bool) { return patternRank(pattern, mime, base).Get() })
	if len(ranks) == 0 {
		return mo.None[int]()
	}
	return mo.Some(slices.Min(ranks))
}

// patternRank is rank for one pattern. One with a / is a MIME type; a leading . stands for
// *. ; file names match case-insensitively.
func patternRank(pattern, mime, base string) mo.Option[int] {
	if pattern == "*" {
		return mo.Some(rankAny)
	}
	if strings.Contains(pattern, "/") {
		matches, _ := path.Match(pattern, mime)
		if strings.ContainsAny(pattern, "*?[") {
			return mo.TupleToOption(rankGlob, matches)
		}
		return mo.TupleToOption(rankMIME, matches)
	}
	if strings.HasPrefix(pattern, ".") {
		pattern = "*" + pattern
	}
	matches, _ := path.Match(strings.ToLower(pattern), strings.ToLower(base))
	return mo.TupleToOption(rankName, matches)
}

// candidates returns the installed applications for a file, each once: best rank first,
// then in rule order.
func (c *Config) candidates(mime, base string, installed func(string) bool) []string {
	matching := lo.FilterMap(c.Rules, func(rule Rule, index int) (rankedRule, bool) {
		closeness, ok := rank(rule.Match, mime, base).Get()
		return rankedRule{index, closeness}, ok
	})
	slices.SortStableFunc(matching, func(a, b rankedRule) int { return cmp.Compare(a.rank, b.rank) })
	names := lo.FlatMap(matching, func(rule rankedRule, _ int) []string { return c.Rules[rule.index].With })
	return lo.Filter(lo.Uniq(names), func(name string, _ int) bool { return installed(name) })
}

// mapParallel returns f of each item, in order, with at most one call per CPU at a time:
// each MIME tool run takes milliseconds, xdg-mime tens, mostly waiting on its shell script.
func mapParallel[T any](items []string, f func(string) T) []T {
	results := make([]T, len(items))
	slots := make(chan struct{}, runtime.NumCPU())
	var running sync.WaitGroup
	for index, item := range items {
		slots <- struct{}{}
		running.Go(func() {
			defer func() { <-slots }()
			results[index] = f(item)
		})
	}
	running.Wait()
	return results
}

// mimeTools print the MIME type of a file, best first. gio and xdg-mime read the shared MIME
// database, by name then by content, as desktops do; xdg-mime wraps gio or KDE's tool, in
// a shell script. file reads the content only: it says text/plain for Markdown.
var mimeTools = [][]string{
	{"gio", "info", "-a", "standard::content-type"},
	{"xdg-mime", "query", "filetype"},
	{"file", "-b", "-L", "-E", "--mime-type"}, // -E: an error is not printed as the type
}

// mimeType returns the MIME type of file from the first of mimeTools found, or "" for a
// missing file or without any.
func mimeType(file string) string {
	tool, missing := firstFound(mimeTools...)
	if missing != "" {
		return ""
	}
	file = abs([]string{file})[0]
	if !filepath.IsAbs(file) {
		file = "./" + file // gio reads a:b.md as a URI, http:b.md too, and -b as an option
	}
	out, err := exec.Command(tool[0], slices.Concat(tool[1:], []string{file})...).Output() // tool shares mimeTools' array
	if err != nil {
		return ""
	}
	if tool[0] == "gio" {
		return gioType(string(out))
	}
	return strings.TrimSpace(string(out))
}

// gioType returns the MIME type in the output of gio info, or "". The last one: the uri and
// local path lines before it hold the file name.
func gioType(info string) string {
	const key = "standard::content-type:"
	at := strings.LastIndex(info, key)
	if at < 0 {
		return ""
	}
	return strings.TrimSpace(info[at+len(key):])
}
