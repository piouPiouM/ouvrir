package ouvrir

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	repo "github.com/pioupioum/ouvrir"
)

// schema is the JSON schema of config.yaml, kept at the repository root.
var schema = repo.Schema

// Version returns the version of this build: the module version Go stamps from the tag
// (go install, or go build in a tagged checkout), a pseudo-version, or (devel).
func Version() string {
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" {
		return bi.Main.Version
	}
	return "(devel)"
}

// schemaFile is the schema that ouvrir writes next to the configuration, for the modeline.
const schemaFile = "config.schema.json"

// modeline returns the first line of a configuration ouvrir writes: editors read it, and
// find the schema next to the configuration, which ouvrir keeps up to date.
func modeline() string {
	return "# yaml-language-server: $schema=./" + schemaFile + "\n"
}

// Schema prints the JSON schema of the configuration, for editor completion, completed with
// the applications of the configuration and the MIME types of this machine. A configuration
// that does not load only leaves its applications out.
func Schema(o Options) error {
	c, err := load()
	if err != nil {
		if _, err := fmt.Fprintf(o.Err, "ouvrir: %v\nThe schema offers no application.\n", err); err != nil {
			return err
		}
	}
	data, err := completeSchema(c)
	if err != nil {
		return err
	}
	_, err = o.Out.Write(data)
	return err
}

// completeSchema returns the schema, with the MIME types of this machine to complete
// match, and with the names and aliases of the applications of c, when not nil, to
// complete with. Any string stays valid: a glob, or a name in another case.
func completeSchema(c *Config) ([]byte, error) {
	var s map[string]any
	if err := json.Unmarshal(schema, &s); err != nil {
		return nil, err
	}
	rule := s["definitions"].(map[string]any)["rule"].(map[string]any)["properties"].(map[string]any)
	match := rule["match"].(map[string]any)["items"].(map[string]any)
	for _, p := range mimePatterns() {
		if !slices.Contains(match["examples"].([]any), any(p)) {
			match["examples"] = append(match["examples"].([]any), p)
		}
	}
	if c != nil {
		// A const per name, and its description, which editors show next to it.
		var names []any
		for _, n := range slices.Sorted(maps.Keys(c.Apps)) {
			a := c.Apps[n]
			names = append(names, map[string]any{"const": n, "description": a.kind + ": " + a.value})
			if a.Alias != "" && !strings.EqualFold(a.Alias, n) {
				names = append(names, map[string]any{"const": a.Alias, "description": "alias of " + n})
			}
		}
		with := rule["with"].(map[string]any)
		with["items"] = map[string]any{"anyOf": append(names, with["items"])}
	}
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false) // < and > of commands stay readable
	e.SetIndent("", "  ")
	err := e.Encode(s)
	return b.Bytes(), err
}

// simpleGlob is a file name glob of the MIME database that match takes as .ext.
var simpleGlob = regexp.MustCompile(`^\*\.[^*?\[\]]+$`)

// mimePatterns returns the patterns of match that the shared MIME database of this machine
// knows, sorted: its MIME types, their media types as globs (image/*), and the extensions
// of its file name globs (.md), in lowercase as match ignores their case.
func mimePatterns() []string {
	set := map[string]bool{}
	for _, d := range dataDirs() {
		types, _ := os.ReadFile(filepath.Join(d, "mime", "types")) // without a database, none
		for t := range strings.Lines(string(types)) {
			if media, _, ok := strings.Cut(strings.TrimSpace(t), "/"); ok {
				set[strings.TrimSpace(t)], set[media+"/*"] = true, true
			}
		}
		globs, _ := os.ReadFile(filepath.Join(d, "mime", "globs2"))
		for l := range strings.Lines(string(globs)) {
			// weight:type:glob, and flags after it
			if f := strings.Split(strings.TrimSpace(l), ":"); len(f) >= 3 && simpleGlob.MatchString(f[2]) {
				set[strings.ToLower(f[2][1:])] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(set))
}

// Check prints the configuration path, then every application, whether it is
// installed, and what it runs. Verbose adds why it cannot run, and a second group: the
// tools that find MIME types and start a terminal. It fails without a MIME tool.
func Check(o Options, verbose bool) error {
	path, err := ConfigPath()
	if err != nil {
		return err
	}
	c, err := loadConfig(path)
	if err != nil {
		return err
	}
	apps := make([]row, 0, len(c.Apps))
	here := inTerminal()
	for _, n := range slices.Sorted(maps.Keys(c.Apps)) {
		a := c.Apps[n]
		apps = append(apps, row{name: shown(n), kind: a.kind, value: shown(a.value), missing: a.missing(here)})
	}
	type group struct {
		title string
		rows  []row
	}
	groups := []group{{"", apps}}
	if verbose {
		var tools []row
		for _, t := range []struct {
			name  string
			tools [][]string
		}{{"MIME types", mimeTools}, {"new terminal", terminals()}} {
			cmd, m := firstFound(t.tools...)
			tools = append(tools, row{name: t.name, value: strings.Join(cmd, " "), missing: m})
		}
		groups = []group{{"Applications", apps}, {"Tools", tools}}
	}
	var b strings.Builder
	b.WriteString(styleFaint.Render(path) + "\n")
	for _, g := range groups {
		if g.title != "" {
			b.WriteString("\n" + styleTitle.Render(g.title) + "\n")
		}
		writeRows(&b, g.rows, verbose)
	}
	// lipgloss drops the colors when the output is not a terminal, or NO_COLOR is set.
	if _, err := lipgloss.Fprint(o.Out, b.String()); err != nil {
		return err
	}
	return needMimeTool()
}

// needMimeTool fails when no tool finds MIME types.
func needMimeTool() error {
	if _, m := firstFound(mimeTools...); m != "" {
		return fmt.Errorf("%s: install glib, xdg-utils or file, without one files match by name only, not by MIME type", m)
	}
	return nil
}

type row struct{ name, kind, value, missing string }

// The 16 ANSI colors, which follow the terminal theme, light or dark.
var (
	styleFaint = lipgloss.NewStyle().Faint(true)
	styleName  = lipgloss.NewStyle().Bold(true)
	styleTitle = styleName.Foreground(lipgloss.Magenta)
	styleOK    = styleName.Foreground(lipgloss.Green)
	styleKO    = styleName.Foreground(lipgloss.Red)
	styleKind  = lipgloss.NewStyle().Foreground(lipgloss.Cyan)
	styleWhy   = lipgloss.NewStyle().Foreground(lipgloss.Yellow)
)

// writeRows writes one group of rows, aligned on its own widths: a missing row is faint,
// and verbose says why it is missing.
func writeRows(b *strings.Builder, rows []row, verbose bool) {
	width, kindWidth := 0, 0
	for _, r := range rows {
		width, kindWidth = max(width, lipgloss.Width(r.name)), max(kindWidth, len(r.kind))
	}
	for _, r := range rows {
		mark, name, kind, value := styleOK.Render("✓"), styleName, styleKind, lipgloss.NewStyle()
		if r.missing != "" {
			mark, name, kind, value = styleKO.Render("✗"), styleFaint, styleFaint, styleFaint
		}
		b.WriteString(mark + " " + name.Render(pad(r.name, width)))
		if kindWidth > 0 { // tools have no kind
			b.WriteString("  " + kind.Render(fmt.Sprintf("%-*s", kindWidth, r.kind)))
		}
		b.WriteString(styleFaint.Render(" ·") + " " + value.Render(r.value))
		if r.missing != "" && verbose {
			b.WriteString("  " + styleWhy.Render("("+r.missing+")"))
		}
		b.WriteString("\n")
	}
}
