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
	g, err := generateConfig(byMime, func(string) bool { return true })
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
