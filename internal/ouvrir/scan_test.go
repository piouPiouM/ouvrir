package ouvrir

import (
	"slices"
	"strings"
	"testing"
)

func TestGenerateConfigLayout(t *testing.T) {
	long := []string{"application/vnd.oasis.opendocument.text", "application/vnd.oasis.opendocument.text,odd", "text/rtf"}
	byMime := map[string][]string{"text/plain": {"editor"}}
	for _, m := range long {
		byMime[m] = []string{"writer"}
	}
	g, err := generateConfig(byMime, func(id string) string { return id })
	if err != nil {
		t.Fatal(err)
	}
	const want = `
rules:
  - match:
      - application/vnd.oasis.opendocument.text
      - application/vnd.oasis.opendocument.text,odd
      - text/rtf
    with:
      - writer
  - match:
      - text/plain
    with:
      - editor
`
	if got := string(g.data); !strings.HasSuffix(got, want) {
		t.Errorf("got\n%s\nwant it to end with%s", got, want)
	}
	if _, after, _ := strings.Cut(string(g.data), "\n\n"); !strings.HasPrefix(after, "version: 2\n\n"+defaultSettings) {
		t.Errorf("got\n%s\nwant the version, then the settings first", g.data)
	}
	if got := mustParse(t, string(g.data)).Rules[0].Match; !slices.Equal(got, long) {
		t.Errorf("match = %q, want %q", got, long)
	}
}

func TestGenerateConfigNames(t *testing.T) {
	titles := map[string]string{
		"org.gnome.Loupe": "Image Viewer", "org.a.Edit": "Text Editor", "org.b.Edit": "Text Editor",
		"vivaldi-stable": "Vivaldi", "foot": "foot", "org.c.Notes": "Notes", "org.d.notes": "notes",
	}
	g, err := generateConfig(map[string][]string{
		"image/png":  {"org.gnome.Loupe", "gone"},
		"text/plain": {"org.a.Edit", "org.b.Edit", "org.gnome.Loupe"},
		"text/html":  {"vivaldi-stable", "foot"},
		// Short IDs that differ by case only: the full ones.
		"text/markdown": {"org.c.Notes", "org.d.notes"},
	}, func(id string) string { return titles[id] })
	if err != nil {
		t.Fatal(err)
	}
	const want = `apps:
  foot:
    title: foot
    desktop: foot
  loupe:
    title: Image Viewer
    desktop: org.gnome.Loupe
  org.a.edit:
    title: Text Editor
    desktop: org.a.Edit
  org.b.edit:
    title: Text Editor
    desktop: org.b.Edit
  org.c.notes:
    title: Notes
    desktop: org.c.Notes
  org.d.notes:
    title: notes
    desktop: org.d.notes
  vivaldi-stable:
    title: Vivaldi
    desktop: vivaldi-stable
rules:
  - match:
      - image/png
    with:
      - loupe
  - match:
      - text/html
    with:
      - vivaldi-stable
      - foot
  - match:
      - text/markdown
    with:
      - org.c.notes
      - org.d.notes
  - match:
      - text/plain
    with:
      - org.a.edit
      - org.b.edit
      - loupe
`
	if got := string(g.data); !strings.HasSuffix(got, want) {
		t.Errorf("got\n%s\nwant it to end with\n%s", got, want)
	}
}

// TestGenerateConfigCase checks that IDs that differ by case only, as those of a package and
// of a copy in the home directory, make a configuration that loads: names ignore case.
func TestGenerateConfigCase(t *testing.T) {
	g, err := generateConfig(map[string][]string{"application/pdf": {"Zotero", "zotero"}}, func(string) string { return "Zotero" })
	if err != nil {
		t.Fatal(err)
	}
	if c := mustParse(t, string(g.data)); len(c.Rules[0].With) != 2 || c.Apps[c.Rules[0].With[0]].Desktop != "Zotero" || c.Apps[c.Rules[0].With[1]].Desktop != "zotero" {
		t.Errorf("got\n%s\nwant both applications, in order", g.data)
	}
}
