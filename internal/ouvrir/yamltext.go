package ouvrir

import (
	"slices"
	"strings"

	"github.com/samber/lo"
	"github.com/samber/mo"
	"go.yaml.in/yaml/v3"
)

// yamlEntry is a key of a YAML mapping, and its value.
type yamlEntry struct {
	key, value *yaml.Node
	following  *yaml.Node // the next key, or nil
}

// nextLine returns the line of the key that follows, or 0.
func (e yamlEntry) nextLine() int {
	if e.following == nil {
		return 0
	}
	return e.following.Line
}

// yamlEntries returns the keys of mapping with their values, in order.
func yamlEntries(mapping *yaml.Node) []yamlEntry {
	return lo.Times(len(mapping.Content)/2, func(index int) yamlEntry {
		entry := yamlEntry{key: mapping.Content[2*index], value: mapping.Content[2*index+1]}
		if next := 2*index + 2; next < len(mapping.Content) {
			entry.following = mapping.Content[next]
		}
		return entry
	})
}

// entryNamed returns the key called name of mapping.
func entryNamed(mapping *yaml.Node, name string) mo.Option[yamlEntry] {
	return mo.TupleToOption(lo.Find(yamlEntries(mapping), func(entry yamlEntry) bool { return entry.key.Value == name }))
}

// rootEntry returns the key called name of the document doc.
func rootEntry(doc *yaml.Node, name string) mo.Option[yamlEntry] {
	if len(doc.Content) == 0 {
		return mo.None[yamlEntry]()
	}
	return entryNamed(doc.Content[0], name)
}

// contentNamed returns the nodes that the value of the key called name of mapping holds.
func contentNamed(mapping *yaml.Node, name string) []*yaml.Node {
	entry, found := entryNamed(mapping, name).Get()
	if !found {
		return nil
	}
	return entry.value.Content
}

// yamlDocument returns the document of the YAML text data.
func yamlDocument(data []byte) (*yaml.Node, error) {
	doc := &yaml.Node{}
	if err := yaml.Unmarshal(data, doc); err != nil {
		return nil, err
	}
	return doc, nil
}

// isFlow reports whether node is written on one line, between brackets or braces.
func isFlow(node *yaml.Node) bool { return node.Style&yaml.FlowStyle != 0 }

// isBlock reports whether node is of this kind, and written with one item per line.
func isBlock(node *yaml.Node, kind yaml.Kind) bool { return node.Kind == kind && !isFlow(node) }

// isBlank reports whether node is the value of a key without any.
func isBlank(node *yaml.Node) bool { return node.Kind == yaml.ScalarNode && node.Value == "" }

// textLines returns the lines of data, all of them with their end.
func textLines(data []byte) []string {
	lines := slices.Collect(strings.Lines(string(data)))
	if last := len(lines) - 1; last >= 0 && !strings.HasSuffix(lines[last], "\n") {
		lines[last] += "\n"
	}
	return lines
}

// linesBefore returns how many of lines come before the line next, counted from 1: all of
// them when next is 0.
func linesBefore(next int, lines []string) int {
	if next == 0 {
		return len(lines)
	}
	return next - 1
}

// blockEnd returns the end of the block of lines from first to end, indented by indent,
// without what goes with the lines that follow: the blank lines, and the comments less
// indented. A deeper one may be the text of a multi-line command.
func blockEnd(lines []string, first, end, indent int) int {
	for end > first && endsBlock(lines[end-1], indent) {
		end--
	}
	return end
}

// endsBlock reports whether line, blank or a comment, is outside a block indented by indent.
func endsBlock(line string, indent int) bool {
	text := strings.TrimLeft(line, " ")
	return strings.TrimSpace(text) == "" || text[0] == '#' && len(line)-len(text) < indent
}

// place is where new items go in a block of the configuration.
type place struct {
	line   int    // how many lines come before them
	indent int    // the spaces before them
	header string // the key of the block, when there is none yet
	empty  string // the empty list or mapping they replace, on the line before
}

// insert returns the text of lines with items at this place.
func (at place) insert(lines []string, items string) []byte {
	above := strings.Join(lines[:at.line], "")
	if at.empty != "" {
		above = strings.Join(lines[:at.line-1], "") + strings.Replace(lines[at.line-1], at.empty, "", 1)
	}
	return []byte(above + at.header + items + strings.Join(lines[at.line:], ""))
}

// byteOffset returns the offset in line of the column, counted in characters from 1, as the
// YAML parser counts them.
func byteOffset(line string, column int) int {
	runes := []rune(line)
	return len(string(runes[:min(column-1, len(runes))]))
}

// flowEnd returns the offset just after the ] that closes the [ at open in text, or -1.
// Quoted strings and comments may hold brackets.
func flowEnd(text string, open int) int {
	depth, starts := 0, false // starts: an item starts here, the only place where a quote opens a string
	for i := open; i < len(text); i++ {
		switch char := text[i]; {
		case char == '[' || char == '{':
			depth++
			starts = true
		case char == ',':
			starts = true
		case (char == ']' || char == '}') && depth == 1:
			return i + 1
		case char == ']' || char == '}':
			depth--
		case (char == '\'' || char == '"') && starts:
			starts = false
			i = closingQuote(text, i)
		case char == '#' && i > 0 && (text[i-1] == ' ' || text[i-1] == '\t'):
			i = lineEnd(text, i)
		case !strings.ContainsRune(" \t\r\n", rune(char)):
			starts = false
		}
	}
	return -1
}

// closingQuote returns the offset in text of the quote that closes the one at open, or of
// the end.
func closingQuote(text string, open int) int {
	i := open + 1
	for i < len(text) && text[i] != text[open] {
		if text[open] == '"' && text[i] == '\\' {
			i++
		}
		i++
	}
	return i
}

// lineEnd returns the offset of the end of the line of text that holds the offset from.
func lineEnd(text string, from int) int {
	if length := strings.IndexByte(text[from:], '\n'); length >= 0 {
		return from + length
	}
	return len(text)
}

// yamlFlow returns items as a YAML list on one line: [a, b].
func yamlFlow(items []string) (string, error) {
	list, err := yaml.Marshal(&yaml.Node{
		Kind:  yaml.SequenceNode,
		Style: yaml.FlowStyle,
		Content: lo.Map(items, func(item string, _ int) *yaml.Node {
			return &yaml.Node{Kind: yaml.ScalarNode, Value: item}
		}),
	})
	return strings.TrimSuffix(string(list), "\n"), err
}

// yamlBlock returns items as a YAML list, one "- item" line each after indent.
func yamlBlock(items []string, indent string) (string, error) {
	lines, err := lo.MapErr(items, func(item string, _ int) (string, error) {
		text, err := yamlScalar(item)
		return indent + "- " + text, err
	})
	return strings.Join(lines, ""), err
}

// yamlScalar returns item as a line of YAML.
func yamlScalar(item string) (string, error) {
	text, err := yaml.Marshal(&yaml.Node{Kind: yaml.ScalarNode, Value: item})
	return string(text), err
}
