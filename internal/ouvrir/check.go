package ouvrir

import (
	"fmt"
	"maps"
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

// releaseVersion is a release tag, as go install module@vX.Y.Z stamps it. Pseudo-versions
// and dirty builds name no tag.
var releaseVersion = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)

// schemaURL returns where editors fetch the schema, for the modeline of a generated
// configuration: the release of this build, so that the schema matches it, or main.
// shortcut: pre-releases get main; pin them too if they ship schema changes.
func schemaURL() string {
	ref := "main"
	if v := Version(); releaseVersion.MatchString(v) {
		ref = v
	}
	return "https://raw.githubusercontent.com/pioupioum/ouvrir/" + ref + "/config.schema.json"
}

// modeline returns the first line of a configuration ouvrir writes: editors read it.
func modeline() string {
	return "# yaml-language-server: $schema=" + schemaURL() + "\n"
}

// Schema prints the JSON schema of the configuration, for editor completion.
func Schema(o Options) error {
	_, err := o.Out.Write(schema)
	return err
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
		width, kindWidth = max(width, len(r.name)), max(kindWidth, len(r.kind))
	}
	for _, r := range rows {
		mark, name, kind, value := styleOK.Render("✓"), styleName, styleKind, lipgloss.NewStyle()
		if r.missing != "" {
			mark, name, kind, value = styleKO.Render("✗"), styleFaint, styleFaint, styleFaint
		}
		b.WriteString(mark + " " + name.Render(fmt.Sprintf("%-*s", width, r.name)))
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
