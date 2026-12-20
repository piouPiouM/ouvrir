package ouvrir

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// MarshalYAML writes a as people do: a plain string for a terminal command, else the keys
// in use, the kind first.
func (a App) MarshalYAML() (any, error) {
	if a.kind == "cmd" && len(a.Args) == 0 && len(a.Env) == 0 && !a.Each && a.Alias == "" {
		return a.value, nil
	}
	n := &yaml.Node{}
	err := n.Encode(struct {
		Kind map[string]string `yaml:",inline"`
		Args []string          `yaml:"args,omitempty"`
		Env  map[string]string `yaml:"env,omitempty"`
		Each bool              `yaml:"each,omitempty"`

		Alias string `yaml:"alias,omitempty"`
	}{map[string]string{a.kind: a.value}, a.Args, a.Env, a.Each, a.Alias})
	if err != nil {
		return nil, err
	}
	last := len(n.Content) - 2 // the inline map comes last: people write the kind first
	n.Content = slices.Concat(n.Content[last:], n.Content[:last])
	return n, nil
}

// addApps returns the configuration data with apps added at the end of its apps. It
// edits the text: encoding the document again would lose its blank lines and alignment.
func addApps(data []byte, apps map[string]App) ([]byte, error) {
	old, err := parseConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	out, err := insertApps(data, apps)
	if err == nil {
		var c *Config
		c, err = parseConfig(bytes.NewReader(out))
		if err == nil && !extends(c, old, apps) {
			err = errors.New("unexpected layout")
		}
	}
	if err != nil {
		entries, yamlErr := marshalApps(apps, 2)
		if yamlErr != nil {
			return nil, yamlErr
		}
		return nil, fmt.Errorf("cannot edit the configuration: %w. Add these under apps:\n%s", err, entries)
	}
	return out, nil
}

// extends reports whether c is old and apps, with nothing else changed.
func extends(c, old *Config, apps map[string]App) bool {
	for n, a := range old.Apps {
		if !reflect.DeepEqual(c.Apps[n], a) {
			return false
		}
	}
	return len(c.Apps) == len(old.Apps)+len(apps) && reflect.DeepEqual(c.Rules, old.Rules)
}

// marshalApps returns the lines of apps, in blocks indented by indent spaces.
func marshalApps(apps map[string]App, indent int) (string, error) {
	var b strings.Builder
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(indent)
	if err := enc.Encode(apps); err != nil {
		return "", err
	}
	return b.String(), enc.Close()
}

// insertApps inserts apps at the end of the apps block of data, or in a new one at the end
// of data.
func insertApps(data []byte, apps map[string]App) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	lines := slices.Collect(strings.Lines(string(data)))
	if n := len(lines); n > 0 && !strings.HasSuffix(lines[n-1], "\n") {
		lines[n-1] += "\n"
	}
	at, indent, header := len(lines), 2, "apps:\n"
	if len(doc.Content) > 0 {
		root := doc.Content[0]
		for i := 0; i+1 < len(root.Content); i += 2 {
			key, value := root.Content[i], root.Content[i+1]
			if key.Value != "apps" {
				continue
			}
			at, header = key.Line, ""
			switch {
			case value.Kind == yaml.ScalarNode && value.Value == "": // apps: alone
			case value.Kind == yaml.MappingNode && len(value.Content) == 0: // apps: {}, as init writes it without any
				lines[at-1] = strings.Replace(lines[at-1], " {}", "", 1)
			case value.Kind == yaml.MappingNode && value.Style&yaml.FlowStyle == 0:
				indent = value.Content[0].Column - 1
				at = len(lines)
				if i+2 < len(root.Content) {
					at = root.Content[i+2].Line - 1
				}
				// The blank lines, and the comments less indented, go with what follows. A deeper
				// one may be the text of a multi-line command.
				for at > key.Line && endsBlock(lines[at-1], indent) {
					at--
				}
			default:
				return nil, errors.New("apps is not a block, one application per line")
			}
		}
	}
	entries, err := marshalApps(apps, indent)
	if err != nil {
		return nil, err
	}
	block := header
	for l := range strings.Lines(entries) {
		block += strings.Repeat(" ", indent) + l
	}
	return []byte(strings.Join(slices.Insert(lines, at, block), "")), nil
}

// endsBlock reports whether line, blank or a comment, is outside a block indented by indent.
func endsBlock(line string, indent int) bool {
	text := strings.TrimLeft(line, " ")
	return strings.TrimSpace(text) == "" || text[0] == '#' && len(line)-len(text) < indent
}
