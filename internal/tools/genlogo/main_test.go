package main

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestEmbedFonts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake pyftsubset is a shell script")
	}
	bin, fonts := t.TempDir(), t.TempDir()
	script := "#!/bin/sh\nfor a; do case $a in --output-file=*) printf font >\"${a#*=}\";; esac; done\n"
	if err := os.WriteFile(filepath.Join(bin, "pyftsubset"), []byte(script), 0o700); err != nil { //nolint:gosec // It must be executable.
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)

	for _, dir := range []string{"", fonts} {
		if _, err := embedFonts(dir, "a", "B"); err == nil {
			t.Errorf("embedFonts(%q) without fonts: want an error", dir)
		}
	}

	for _, name := range []string{"JetBrainsMono-ExtraBold.ttf", "SpaceGrotesk-Bold.ttf"} {
		if err := os.WriteFile(filepath.Join(fonts, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	css, err := embedFonts(fonts, "a", "B")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"JetBrains Mono"`, `"Space Grotesk"`, "base64,Zm9udA=="} {
		if !strings.Contains(css, want) {
			t.Errorf("missing %s in %s", want, css)
		}
	}
}

func TestNamespaces(t *testing.T) {
	const icon = `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 1 1" xlink:title="x"/>`
	var root svgRoot
	if err := xml.Unmarshal([]byte(icon), &root); err != nil {
		t.Fatal(err)
	}
	if got, want := root.namespaces(), ` xmlns:xlink="http://www.w3.org/1999/xlink"`; got != want {
		t.Errorf("namespaces() = %q, want %q", got, want)
	}
}

func TestSameFile(t *testing.T) {
	dir := t.TempDir()
	icon, link := filepath.Join(dir, "icon.svg"), filepath.Join(dir, "link.svg")
	if err := os.WriteFile(icon, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(icon, link); err != nil {
		t.Skip(err)
	}
	if !sameFile(icon, link) {
		t.Error("a link to the icon must be the same file")
	}
	if sameFile(icon, filepath.Join(dir, "missing.svg")) {
		t.Error("a missing output is not the icon")
	}
}
