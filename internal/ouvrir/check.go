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
	"github.com/samber/lo"

	repo "github.com/pioupioum/ouvrir"
)

// schema is the JSON schema of config.yaml, kept at the repository root.
var schema = repo.Schema

// Version returns the version of this build: the module version Go stamps from the tag
// (go install, or go build in a tagged checkout), a pseudo-version, or (devel).
func Version() string {
	if build, ok := debug.ReadBuildInfo(); ok && build.Main.Version != "" {
		return build.Main.Version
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
func Schema(opts Options) error {
	config, err := load()
	if err != nil {
		if _, err := fmt.Fprintf(opts.Err, "ouvrir: %v\nThe schema offers no application.\n", err); err != nil {
			return err
		}
	}
	data, err := completeSchema(config)
	if err != nil {
		return err
	}
	_, err = opts.Out.Write(data)
	return err
}

// completeSchema returns the schema, with the MIME types of this machine to complete
// match, and with the names and aliases of the applications of config, when not nil, to
// complete with. Any string stays valid: a glob, or a name in another case.
func completeSchema(config *Config) ([]byte, error) {
	var completed map[string]any
	if err := json.Unmarshal(schema, &completed); err != nil {
		return nil, err
	}
	rule := completed["definitions"].(map[string]any)["rule"].(map[string]any)["properties"].(map[string]any)
	match := rule["match"].(map[string]any)["items"].(map[string]any)
	match["examples"] = lo.Union(match["examples"].([]any), lo.ToAnySlice(mimePatterns()))
	if config != nil {
		// A const per name, and its description, which editors show next to it.
		names := lo.Map(config.choices(), func(name namedChoice, _ int) any {
			return map[string]any{"const": name.name, "description": name.description}
		})
		with := rule["with"].(map[string]any)
		with["items"] = map[string]any{"anyOf": append(names, with["items"])}
	}
	var text bytes.Buffer
	encoder := json.NewEncoder(&text)
	encoder.SetEscapeHTML(false) // < and > of commands stay readable
	encoder.SetIndent("", "  ")
	err := encoder.Encode(completed)
	return text.Bytes(), err
}

// simpleGlob is a file name glob of the MIME database that match takes as .ext.
var simpleGlob = regexp.MustCompile(`^\*\.[^*?\[\]]+$`)

// mimePatterns returns the patterns of match that the shared MIME database of this machine
// knows, sorted: its MIME types, their media types as globs (image/*), and the extensions
// of its file name globs (.md), in lowercase as match ignores their case.
func mimePatterns() []string {
	patterns := lo.FlatMap(dataDirs(), func(dir string, _ int) []string {
		// Without a database, none.
		types, _ := os.ReadFile(filepath.Join(dir, "mime", "types"))
		globs, _ := os.ReadFile(filepath.Join(dir, "mime", "globs2"))
		return slices.Concat(typePatterns(string(types)), globPatterns(string(globs)))
	})
	slices.Sort(patterns)
	return slices.Compact(patterns)
}

// typePatterns returns the MIME types of a types file, one per line, and their globs.
func typePatterns(types string) []string {
	return lo.FlatMap(strings.Split(types, "\n"), func(line string, _ int) []string {
		mime := strings.TrimSpace(line)
		media, _, ok := strings.Cut(mime, "/")
		if !ok {
			return nil
		}
		return []string{mime, media + "/*"}
	})
}

// globPatterns returns the extensions of a globs2 file: on each line, weight:type:glob, and
// flags after it.
func globPatterns(globs string) []string {
	return lo.FilterMap(strings.Split(globs, "\n"), func(line string, _ int) (string, bool) {
		fields := strings.Split(strings.TrimSpace(line), ":")
		if len(fields) < 3 || !simpleGlob.MatchString(fields[2]) {
			return "", false
		}
		return strings.ToLower(strings.TrimPrefix(fields[2], "*")), true
	})
}

// Check prints the configuration path, then every application, whether it is
// installed, and what it runs. Verbose adds why it cannot run, and a second group: the
// tools that find MIME types and start a terminal. It fails without a MIME tool.
func Check(opts Options, verbose bool) error {
	path, err := ConfigPath()
	if err != nil {
		return err
	}
	config, err := loadConfig(path)
	if err != nil {
		return err
	}
	var text strings.Builder
	text.WriteString(styleFaint.Render(path) + "\n")
	if verbose {
		text.WriteString("\n" + styleTitle.Render("Applications") + "\n")
	}
	writeRows(&text, config.appRows(), verbose)
	if verbose {
		text.WriteString("\n" + styleTitle.Render("Tools") + "\n")
		writeRows(&text, []row{toolRow("MIME types", mimeTools), toolRow("new terminal", terminals())}, verbose)
	}
	// lipgloss drops the colors when the output is not a terminal, or NO_COLOR is set.
	if _, err := lipgloss.Fprint(opts.Out, text.String()); err != nil {
		return err
	}
	return needMimeTool()
}

// appRows returns the row of each application of c, by name.
func (c *Config) appRows() []row {
	here := inTerminal()
	return lo.Map(slices.Sorted(maps.Keys(c.Apps)), func(name string, _ int) row {
		app := c.Apps[name]
		return row{name: shown(name), kind: app.kind, value: shown(app.value), missing: app.missing(here)}
	})
}

// toolRow returns the row called name of the first of tools that can run.
func toolRow(name string, tools [][]string) row {
	command, missing := firstFound(tools...)
	return row{name: name, value: strings.Join(command, " "), missing: missing}
}

// needMimeTool fails when no tool finds MIME types.
func needMimeTool() error {
	if _, missing := firstFound(mimeTools...); missing != "" {
		return fmt.Errorf("%s: install glib, xdg-utils or file, without one files match by name only, not by MIME type", missing)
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
func writeRows(text *strings.Builder, rows []row, verbose bool) {
	nameWidth := widest(lo.Map(rows, func(row row, _ int) string { return row.name }))
	kindWidth := widest(lo.Map(rows, func(row row, _ int) string { return row.kind }))
	for _, row := range rows {
		text.WriteString(row.render(nameWidth, kindWidth, verbose) + "\n")
	}
}

// render returns r as a line, with its name and its kind padded to their widths: no kind
// when its width is 0, as for the tools.
func (r row) render(nameWidth, kindWidth int, verbose bool) string {
	mark, name, kind, value := styleOK.Render("✓"), styleName, styleKind, lipgloss.NewStyle()
	if r.missing != "" {
		mark, name, kind, value = styleKO.Render("✗"), styleFaint, styleFaint, styleFaint
	}
	line := mark + " " + name.Render(pad(r.name, nameWidth))
	if kindWidth > 0 {
		line += "  " + kind.Render(pad(r.kind, kindWidth))
	}
	line += styleFaint.Render(" ·") + " " + value.Render(r.value)
	if r.missing != "" && verbose {
		line += "  " + styleWhy.Render("("+r.missing+")")
	}
	return line
}
