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
      [
        application/vnd.oasis.opendocument.text,
        'application/vnd.oasis.opendocument.text,odd',
        text/rtf,
      ]
    with: [writer]
  - match: [text/plain]
    with: [editor]
`
	if got := string(g.data); !strings.HasSuffix(got, want) {
		t.Errorf("got\n%s\nwant it to end with%s", got, want)
	}
	if got := mustParse(t, string(g.data)).Rules[0].Match; !slices.Equal(got, long) {
		t.Errorf("match = %q, want %q", got, long)
	}
}

func TestGenerateConfigNames(t *testing.T) {
	titles := map[string]string{
		"org.gnome.Loupe": "Image Viewer", "org.a.Edit": "Text Editor", "org.b.Edit": "Text Editor",
		"vivaldi-stable": "Vivaldi", "foot": "foot",
	}
	g, err := generateConfig(map[string][]string{
		"image/png":  {"org.gnome.Loupe", "gone"},
		"text/plain": {"org.a.Edit", "org.b.Edit", "org.gnome.Loupe"},
		"text/html":  {"vivaldi-stable", "foot"},
	}, func(id string) string { return titles[id] })
	if err != nil {
		t.Fatal(err)
	}
	const want = `apps:
  Image Viewer:
    desktop: org.gnome.Loupe
    alias: loupe
  Text Editor (org.a.Edit):
    desktop: org.a.Edit
    alias: org.a.edit
  Text Editor (org.b.Edit):
    desktop: org.b.Edit
    alias: org.b.edit
  Vivaldi:
    desktop: vivaldi-stable
    alias: vivaldi
  foot:
    desktop: foot
    alias: foot
rules:
  - match: [image/png]
    with: [loupe]
  - match: [text/html]
    with: [vivaldi, foot]
  - match: [text/plain]
    with: [org.a.edit, org.b.edit, loupe]
`
	if got := string(g.data); !strings.HasSuffix(got, want) {
		t.Errorf("got\n%s\nwant it to end with\n%s", got, want)
	}
}

func TestOneWord(t *testing.T) {
	for title, want := range map[string]bool{
		"Vivaldi": true, "Éditeur": true, "Image Viewer": false, "ドキュメントビューアー": false, "文档查看器": false, "": false,
	} {
		if got := oneWord(title); got != want {
			t.Errorf("oneWord(%q) = %v, want %v", title, got, want)
		}
	}
}
