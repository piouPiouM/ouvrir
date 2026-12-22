package ouvrir

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// configured makes a machine with the configuration yaml and the files a.md, b.png and c, in
// the working directory. It returns the path of the configuration.
func configured(t *testing.T, yaml string) string {
	t.Helper()
	home := fakeMachine(t, map[string]string{
		"nvim": "", "loupe": "", "fail3": "exit 3",
		"gio": "for last; do :; done\ncase \"$last\" in\n*.md) echo 'standard::content-type: text/markdown' ;;\n*.png) echo 'standard::content-type: image/png' ;;\ninfo | open) ;;\n*) exit 1 ;;\nesac",
	}, map[string]string{".config/ouvrir/config.yaml": yaml, "work/a.md": "", "work/b.png": "", "work/c": ""})
	t.Chdir(filepath.Join(home, "work"))
	return filepath.Join(home, ".config", "ouvrir", "config.yaml")
}

const behaviorConfig = `version: 2
apps:
  nvim: nvim
  loupe: { title: Image Viewer, gui: loupe }
  fail: fail3
  gone: gone
rules:
  - match: [.md]
    with: [nvim, gone, loupe]
  - match: [image/*]
    with: [gone, loupe]
`

func TestMimeOutput(t *testing.T) {
	configured(t, "")
	var out, stderr bytes.Buffer
	err := Mime(strings.Fields("a.md missing c b.png"), Options{Out: &out, Err: &stderr})
	var exit *ExitError
	if !errors.As(err, &exit) || exit.Code != 1 || exit.Err != nil {
		t.Errorf("Mime() = %v, want exit status 1, already reported", err)
	}
	if want := "a.md: text/markdown\nb.png: image/png\n"; out.String() != want {
		t.Errorf("Mime() prints %q, want %q", out.String(), want)
	}
	if want := "ouvrir: missing: no such file or directory\nouvrir: c: no MIME type\n"; stderr.String() != want {
		t.Errorf("Mime() reports %q, want %q", stderr.String(), want)
	}
	if err := Mime(strings.Fields("a.md"), Options{Out: &out, Err: &stderr}); err != nil {
		t.Errorf("Mime() = %v", err)
	}
}

func TestPrintPicks(t *testing.T) {
	configured(t, behaviorConfig)
	var out, stderr bytes.Buffer
	o := Options{Out: &out, Err: &stderr, Terminal: TerminalHere}
	if err := PrintPicks([]string{"a.md", "b.png", "none.md", "c"}, o); err != nil {
		t.Fatal(err)
	}
	var got []pickJSON
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	compact, _ := json.Marshal(got)
	const want = `[{"files":["a.md","none.md"],"apps":[{"name":"nvim","kind":"cmd","value":"nvim"},{"name":"loupe","kind":"gui","value":"loupe"},{"name":"xdg-open","kind":"gui","value":"gio open"}]},` +
		`{"files":["b.png"],"apps":[{"name":"loupe","kind":"gui","value":"loupe"},{"name":"xdg-open","kind":"gui","value":"gio open"}]},` +
		`{"files":["c"],"apps":[{"name":"xdg-open","kind":"gui","value":"gio open"}]}]`
	if string(compact) != want {
		t.Errorf("PrintPicks() =\n%s\nwant\n%s", compact, want)
	}
	if stderr.String() != "ouvrir: none.md: no such file\n" {
		t.Errorf("PrintPicks() reports %q", stderr.String())
	}
	if err := PrintPicks([]string{"\xff"}, o); err == nil || err.Error() != `"\xff": not UTF-8, JSON cannot hold this file name` {
		t.Errorf("PrintPicks() of a name that is not UTF-8 = %v", err)
	}
}

func TestOpenWith(t *testing.T) {
	configured(t, behaviorConfig)
	var out, stderr bytes.Buffer
	o := Options{Out: &out, Err: &stderr, DryRun: true, Terminal: TerminalHere}
	if err := OpenWith("NVIM", []string{"a.md", "none"}, o); err != nil || out.String() != "nvim: nvim a.md none\n" || stderr.String() != "ouvrir: none: no such file\n" {
		t.Errorf("OpenWith() = %v, %q, %q", err, out.String(), stderr.String())
	}
	if err := OpenWith("gone", []string{"a.md"}, o); err == nil || err.Error() != "gone: gone: not found" {
		t.Errorf("OpenWith() of a missing application = %v", err)
	}
	if err := OpenWith("other", []string{"a.md"}, o); err == nil || err.Error() != `unknown app "other": ouvrir check lists them` {
		t.Errorf("OpenWith() of an unknown application = %v", err)
	}
}

// TestRunAllStatus checks that the last failure gives the status, that the other files still
// open, and that only an application that could not start is reported.
func TestRunAllStatus(t *testing.T) {
	configured(t, "")
	var stderr bytes.Buffer
	o := Options{Err: &stderr}
	var exit *ExitError
	missing := launch{name: "gone", argv: []string{"gone"}}
	fails := launch{name: "fail", argv: []string{"fail3"}}
	works := launch{name: "nvim", argv: []string{"nvim"}}
	if err := runAll([]launch{missing, fails, works}, o); !errors.As(err, &exit) || exit.Code != 3 {
		t.Errorf("runAll() = %v, want exit status 3", err)
	}
	if want := "ouvrir: gone: exec: \"gone\": executable file not found in $PATH\n"; stderr.String() != want {
		t.Errorf("runAll() reports %q, want %q", stderr.String(), want)
	}
	if err := runAll([]launch{fails, missing}, o); !errors.As(err, &exit) || exit.Code != 1 {
		t.Errorf("runAll() = %v, want exit status 1", err)
	}
	if err := runAll([]launch{works}, o); err != nil {
		t.Errorf("runAll() = %v", err)
	}
}

func TestMigrateMessages(t *testing.T) {
	path := configured(t, "version: 2\napps: { nvim: nvim }\n")
	var out bytes.Buffer
	o := Options{Out: &out}
	if err := Migrate(false, o); err != nil || out.String() != path+" is in the current format already.\n" {
		t.Errorf("Migrate() of the current format = %v, %q", err, out.String())
	}
	for content, want := range map[string]string{
		"version: 9\n":                      path + ": version 9 of the format is of a newer ouvrir, this one reads up to 2: update ouvrir",
		"version: 2\nbogus: 1\n":            path + ": yaml: unmarshal errors:\n  line 2: field bogus not found in type ouvrir.Config",
		"apps:\n  &a Vim x: vim\n":          path + ": cannot migrate the configuration, nothing written: line 2: unexpected layout",
		"apps: { a: { alias: b }, b: b }\n": path + ": cannot migrate the configuration, nothing written: apps.a: alias \"b\" already names the app \"b\"",
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := Migrate(true, o); err == nil || err.Error() != want {
			t.Errorf("Migrate() of %q = %v, want %s", content, err, want)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(true, o); err == nil || err.Error() != "no configuration to migrate: "+path+" does not exist" {
		t.Errorf("Migrate() without a configuration = %v", err)
	}
	t.Setenv("XDG_CONFIG_HOME", "relative")
	if err := Migrate(true, o); err == nil || !strings.HasPrefix(err.Error(), "cannot locate the configuration: ") {
		t.Errorf("Migrate() without a configuration directory = %v", err)
	}
}

func TestSetVersion(t *testing.T) {
	for in, want := range map[string]string{
		"{}\n":                     "{version: 2}\n",
		"{ a: b }\n":               "{ version: 2, a: b }\n",
		"a: b\n":                   "version: 2\na: b\n",
		"# head\n\na: b\n":         "# head\n\nversion: 2\n\na: b\n",
		"# head\na: b\n":           "# head\nversion: 2\na: b\n",
		"version: 1 # old\na: b\n": "version: 2 # old\na: b\n",
		"  a: b\n  c: d\n":         "  version: 2\n  a: b\n  c: d\n",
	} {
		if got, err := setVersion([]byte(in), 2); err != nil || string(got) != want {
			t.Errorf("setVersion() of %q = %q, %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "- a\n", "text\n"} {
		if got, err := setVersion([]byte(in), 2); err == nil || err.Error() != "unexpected layout" {
			t.Errorf("setVersion() of %q = %q, %v, want an error", in, got, err)
		}
	}
	if got, err := setVersion([]byte("a: [\n"), 2); err == nil {
		t.Errorf("setVersion() of invalid YAML = %q, want an error", got)
	}
}

func TestFlowEnd(t *testing.T) {
	for in, want := range map[string]int{
		"[a, b] c":          6,
		"[a, [b], {c: d}]x": 16,
		"['a]', b]":         9,
		`["a\"]", b] `:      11,
		"[it's]'":           6,
		"[a, # ]\n b]":      11,
		"[a#] ]":            4,
		"[a, b":             -1,
		"['a":               -1,
		"[a # b":            -1,
	} {
		if got := flowEnd(in, 0); got != want {
			t.Errorf("flowEnd(%q) = %d, want %d", in, got, want)
		}
	}
	if got := flowEnd("with: [a]", 6); got != 9 {
		t.Errorf("flowEnd() from 6 = %d, want 9", got)
	}
}

func TestParseExec(t *testing.T) {
	for line, want := range map[string]string{ // "" for a line the configuration cannot express
		"tool %F":                "map[] [tool]",
		"tool -a %i %c %k":       "map[] [tool -a]",
		`env A=1 B= "tool" x %u`: "map[A:1 B:] [tool x]",
		"/usr/bin/env tool":      "map[] [tool]",
		"env -i tool":            "",
		"env A=1":                "",
		"tool %f --last":         "",
		"tool --open=%f":         "",
		`"my tool" x`:            "",
		"":                       "",
	} {
		got := ""
		if run, ok := parseExec(line).Get(); ok {
			got = fmt.Sprint(run.env, run.argv)
		}
		if got != want {
			t.Errorf("parseExec(%q) = %q, want %q", line, got, want)
		}
	}
}
