package ouvrir

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/samber/mo"
	"go.yaml.in/yaml/v3"
)

// textEdit gathers the changes to a YAML text, at the positions of its nodes. The first
// error stays in err.
type textEdit struct {
	text    string
	changes []change
	err     error
}

type change struct {
	start, end int
	text       string
}

func (t *textEdit) apply() ([]byte, error) {
	if t.err != nil {
		return nil, t.err
	}
	slices.SortFunc(t.changes, func(a, b change) int { return cmp.Compare(b.start, a.start) })
	edited := t.text
	for _, change := range t.changes { // the last first: the offsets before stay right
		edited = edited[:change.start] + change.text + edited[change.end:]
	}
	return []byte(edited), nil
}

// write puts text in place of what is from start to end.
func (t *textEdit) write(start, end int, text string) {
	t.changes = append(t.changes, change{start, end, text})
}

// insert puts text at the offset at.
func (t *textEdit) insert(at int, text string) { t.write(at, at, text) }

// replace puts the string value in place of node.
func (t *textEdit) replace(node *yaml.Node, value string) {
	start, end := t.span(node)
	t.write(start, end, t.scalar(value))
}

// scalar returns the string value as YAML, quoted if needed, even in a list on one line.
func (t *textEdit) scalar(value string) string {
	text, err := flowItem(&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value})
	if err != nil {
		t.err = cmp.Or(t.err, err)
	}
	return text
}

// flowItem returns item as YAML, encoded in a list on one line, without its brackets: an
// item may need quotes only there.
func flowItem(item *yaml.Node) (string, error) {
	list, err := yaml.Marshal(&yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle, Content: []*yaml.Node{item}})
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(string(list)), "["), "]"), err
}

// start returns the offset in the text of node.
func (t *textEdit) start(node *yaml.Node) int {
	start, _ := t.span(node)
	return start
}

// span returns the offsets in the text of the scalar node, quotes included. It takes those
// on one line, without anchor nor tag.
func (t *textEdit) span(node *yaml.Node) (start, end int) {
	for range node.Line - 1 {
		start += strings.Index(t.text[start:], "\n") + 1
	}
	line, _, _ := strings.Cut(t.text[start:], "\n")
	at := byteOffset(line, node.Column)
	start += at
	length, ok := scalarLength(line[at:], node).Get()
	if !ok {
		t.err = cmp.Or(t.err, fmt.Errorf("line %d: unexpected layout", node.Line))
	}
	return start, start + length
}

// scalarLength returns the length of the scalar node, which line starts with.
func scalarLength(line string, node *yaml.Node) mo.Option[int] {
	if node.Style&(yaml.SingleQuotedStyle|yaml.DoubleQuotedStyle) != 0 {
		return quotedLength(line)
	}
	return mo.TupleToOption(len(node.Value), node.Kind == yaml.ScalarNode && strings.HasPrefix(line, node.Value))
}

// quotedLength returns the length of the quoted string that line starts with.
func quotedLength(line string) mo.Option[int] {
	for i := 1; i < len(line); i++ {
		switch {
		case line[0] == '"' && line[i] == '\\', line[0] == '\'' && strings.HasPrefix(line[i:], "''"):
			i++
		case line[i] == line[0]:
			return mo.Some(i + 1)
		}
	}
	return mo.None[int]()
}
