package ouvrir

import (
	"os/exec"
	"path"
	"runtime"
	"slices"
	"strings"
	"sync"
)

// rank returns how closely one of patterns matches a file of MIME type mime and base name
// base: 0 file name glob, 1 MIME type, 2 MIME glob, 3 '*'. A pattern with a / is a MIME
// type; a leading . stands for *. ; file names match case-insensitively.
func rank(patterns []string, mime, base string) (int, bool) {
	best := -1
	for _, p := range patterns {
		r := -1
		switch {
		case p == "*":
			r = 3
		case strings.Contains(p, "/"):
			if ok, _ := path.Match(p, mime); ok {
				r = 1
				if strings.ContainsAny(p, "*?[") {
					r = 2
				}
			}
		default:
			if strings.HasPrefix(p, ".") {
				p = "*" + p
			}
			if ok, _ := path.Match(strings.ToLower(p), strings.ToLower(base)); ok {
				r = 0
			}
		}
		if r >= 0 && (best < 0 || r < best) {
			best = r
		}
	}
	return best, best >= 0
}

// candidates returns the installed applications for a file, each once: best rank first,
// then in rule order.
func (c *Config) candidates(mime, base string, installed func(string) bool) []string {
	var byRank [4][]string
	for _, r := range c.Rules {
		if k, ok := rank(r.Match, mime, base); ok {
			byRank[k] = append(byRank[k], r.With...)
		}
	}
	var names []string
	for _, ns := range byRank {
		for _, n := range ns {
			if !slices.Contains(names, n) && installed(n) {
				names = append(names, n)
			}
		}
	}
	return names
}

// mapParallel returns f of each item, in order, with at most one call per CPU at a time:
// each xdg-mime run takes tens of milliseconds, mostly waiting on its shell script.
func mapParallel(items []string, f func(string) string) []string {
	out := make([]string, len(items))
	sem := make(chan struct{}, runtime.NumCPU())
	var wg sync.WaitGroup
	for i, it := range items {
		sem <- struct{}{}
		wg.Go(func() {
			defer func() { <-sem }()
			out[i] = f(it)
		})
	}
	wg.Wait()
	return out
}

// mimeType returns the MIME type of file from the shared MIME database, by name then by
// content, or "" for a missing file. file(1) would say text/plain for Markdown.
func mimeType(file string) string {
	out, err := exec.Command("xdg-mime", "query", "filetype", notOptions([]string{file})[0]).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
