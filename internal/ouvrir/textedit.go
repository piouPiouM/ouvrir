package ouvrir

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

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
	out := t.text
	for _, c := range t.changes { // the last first: the offsets before stay right
		out = out[:c.start] + c.text + out[c.end:]
	}
	return []byte(out), nil
}

func (t *textEdit) replace(n *yaml.Node, s string) {
	start, end := t.span(n)
	t.changes = append(t.changes, change{start, end, t.scalar(s)})
}

// scalar returns the string s as YAML, quoted if needed, even in a list on one line.
func (t *textEdit) scalar(s string) string {
	list, err := yaml.Marshal(&yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle, Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: s},
	}})
	if err != nil {
		t.err = cmp.Or(t.err, err)
	}
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(string(list)), "["), "]")
}

// span returns the offsets in the text of the scalar n, quotes included. It takes those on
// one line, without anchor nor tag.
func (t *textEdit) span(n *yaml.Node) (start, end int) {
	for range n.Line - 1 {
		start += strings.Index(t.text[start:], "\n") + 1
	}
	line, _, _ := strings.Cut(t.text[start:], "\n")
	at := byteOffset(line, n.Column)
	start, line = start+at, line[at:]
	if n.Style&(yaml.SingleQuotedStyle|yaml.DoubleQuotedStyle) == 0 {
		if n.Kind == yaml.ScalarNode && strings.HasPrefix(line, n.Value) {
			return start, start + len(n.Value)
		}
	} else if line != "" {
		for i := 1; i < len(line); i++ {
			switch {
			case line[0] == '"' && line[i] == '\\', line[0] == '\'' && strings.HasPrefix(line[i:], "''"):
				i++
			case line[i] == line[0]:
				return start, start + i + 1
			}
		}
	}
	t.err = cmp.Or(t.err, fmt.Errorf("line %d: unexpected layout", n.Line))
	return start, start
}
