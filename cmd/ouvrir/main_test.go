package main

import (
	"bytes"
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
