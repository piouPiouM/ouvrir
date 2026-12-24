package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	tests := []struct {
		name     string
		args     []string
		code     int
		stdout   string // a prefix
		stderr   string // a substring
		noConfig bool
	}{
		{name: "no file", args: []string{}, code: 2, stderr: "requires at least 1 arg"},
		{name: "unknown flag", args: []string{"--bogus"}, code: 2, stderr: "unknown flag"},
		{name: "check takes no file", args: []string{"check", "x"}, code: 2, stderr: "Run 'ouvrir --help'"},
		{name: "init takes no file", args: []string{"init", "a.md"}, code: 2},
		{name: "yes is for init", args: []string{"-y", "a.md"}, code: 2, stderr: "unknown shorthand flag"},
		{name: "open", args: []string{"-n", "a.md"}, stdout: "xdg-open: xdg-open " + dir + "/a.md &", stderr: "a.md: no such file"},
		{name: "app", args: []string{"--app", "xdg-open", "-n", "a.md"}, stdout: "xdg-open: xdg-open " + dir + "/a.md &", stderr: "a.md: no such file"},
		{name: "app with a file named almost like a command", args: []string{"--app", "xdg-open", "-n", "chekc"}, stdout: "xdg-open: xdg-open " + dir + "/chekc &"},
		{name: "unknown app", args: []string{"--app", "bogus", "a.md"}, code: 1, stderr: `unknown app "bogus"`},
		{name: "empty app", args: []string{"--app", "", "a.md"}, code: 1, stderr: `unknown app ""`},
		{name: "pick json", args: []string{"pick", "--json", "a&b.md"}, stdout: "[\n  {\n    \"files\": [\n      \"a&b.md\"\n    ],\n    \"apps\": [\n      {\n        \"name\": \"xdg-open\",\n        \"kind\": \"gui\",", stderr: "a&b.md: no such file"},
		{name: "pick json not UTF-8", args: []string{"pick", "--json", "caf\xe9.md"}, code: 1, stderr: `"caf\xe9.md": not UTF-8`},
		{name: "pick json needs a file", args: []string{"pick", "--json"}, code: 2},
		{name: "flags stop at the first file", args: []string{"-n", "a.md", "-n"}, stdout: "xdg-open: xdg-open " + dir + "/a.md &\nxdg-open: xdg-open " + dir + "/-n &"},
		{name: "mistyped command", args: []string{"chekc"}, code: 2, stderr: `did you mean check?`},
		{name: "a file named like a command", args: []string{"-n", "--", "check"}, stdout: "xdg-open: xdg-open " + dir + "/check &"},
		{name: "check", args: []string{"check"}, stdout: dir + "/ouvrir/config.yaml\n✓ xdg-open"},
		{name: "info", args: []string{"info"}, stdout: "Find what"},
		{name: "info unknown", args: []string{"info", "bogus"}, code: 2, stderr: "unknown command"},
		{name: "info mime needs a file", args: []string{"info", "mime"}, code: 2},
		{name: "info mime missing file", args: []string{"info", "mime", "a.md"}, code: 1, stderr: "a.md: no such file"},
		{name: "info app takes one name", args: []string{"info", "app"}, code: 2},
		{name: "info app unknown", args: []string{"info", "app", "no-such-app"}, code: 1, stderr: "no application no-such-app"},
		{name: "info app exact", args: []string{"info", "app", "--exact", "no-such-app"}, code: 1, stderr: "no application no-such-app"},
		{name: "info scan takes no argument", args: []string{"info", "scan", "x"}, code: 2},
		{name: "schema", args: []string{"schema"}, stdout: "{"},
		{name: "complete app", args: []string{"__complete", "--app", ""}, stdout: "xdg-open\tgui: xdg-open\n:4\n"},
		{name: "complete terminal", args: []string{"__complete", "--terminal", ""}, stdout: "auto\t"},
		{name: "complete terminal of pick", args: []string{"__complete", "pick", "--terminal", ""}, stdout: "auto\t"},
		{name: "complete info app once", args: []string{"__complete", "info", "app", "x", ""}, stdout: ":4\n"},
		{name: "help", args: []string{"--help"}, stdout: "Open each file"},
		{name: "version", args: []string{"--version"}, stdout: "ouvrir version "},
		{name: "version shorthand", args: []string{"-v"}, stdout: "ouvrir version "},
		{name: "no config path", args: []string{"check"}, code: 1, stderr: "cannot locate the configuration", noConfig: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.noConfig {
				t.Setenv("XDG_CONFIG_HOME", "relative")
			}
			var stdout, stderr bytes.Buffer
			if code := run(tt.args, &stdout, &stderr); code != tt.code {
				t.Errorf("exit status = %d, want %d; stderr: %s", code, tt.code, stderr.String())
			}
			if !strings.HasPrefix(stdout.String(), tt.stdout) {
				t.Errorf("stdout = %q, want it to start with %q", stdout.String(), tt.stdout)
			}
			if !strings.Contains(stderr.String(), tt.stderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tt.stderr)
			}
		})
	}
}

// TestTerminalAppWithoutTerminal checks that --terminal here keeps terminal applications when
// no terminal can open, as when a file manager calls ouvrir without a terminal.
func TestTerminalAppWithoutTerminal(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("PATH", dir)
	t.Setenv("TERMINAL", "")
	for name, content := range map[string]string{
		"edit":               "#!/bin/sh\n",
		"a.md":               "",
		"ouvrir/config.yaml": "apps: { edit: edit }\nrules: [{ match: ['*.md'], with: [edit] }]\n",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o700); err != nil { //nolint:gosec // edit must be executable
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{"pick", "--json", "--terminal", "here", "a.md"},
		{"--app", "edit", "-n", "--terminal", "here", "a.md"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "edit") {
			t.Errorf("run(%q) = %d, stdout %q, stderr %q, want edit", args, code, stdout.String(), stderr.String())
		}
	}
}

func TestRunDeprecatedAlias(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	path := filepath.Join(dir, "ouvrir", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("apps: { Image Viewer: { gui: loupe, alias: loupe } }"), 0o600); err != nil {
		t.Fatal(err)
	}
	for args, want := range map[string]int{
		"check": 1, "info": 1, "info mime a.md": 1, "info app no-such-app": 1, "pick --json a.md": 1,
		"schema": 0, "-n a.md": 0,
	} {
		var stdout, stderr bytes.Buffer
		run(strings.Fields(args), &stdout, &stderr)
		if n := strings.Count(stderr.String(), "deprecated in the configuration: version 1 of the format, alias"); n != want {
			t.Errorf("ouvrir %s: %d messages, want %d: %s", args, n, want, stderr.String())
		}
	}
}
