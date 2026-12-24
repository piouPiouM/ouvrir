// Package ouvrir_test checks what ouvrir does through its exported functions only: a failure
// is a broken contract, not a change of the code behind it.
package ouvrir_test

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/pioupioum/ouvrir/internal/ouvrir"
)

// callEnv names the command that a child of the tests runs: see machine.terminal.
const callEnv = "OUVRIR_TEST_CALL"

func TestMain(m *testing.M) {
	if name := os.Getenv(callEnv); name != "" {
		os.Exit(call(name, os.Args[1:]))
	}
	os.Exit(m.Run())
}

// call runs the command name as cmd/ouvrir does, and returns its exit status.
func call(name string, args []string) int {
	opts := ouvrir.Options{Out: os.Stdout, Err: os.Stderr}
	yes := false
	files := slices.DeleteFunc(args, func(arg string) bool {
		opts.DryRun = opts.DryRun || arg == "-n"
		yes = yes || arg == "--yes"
		return arg == "-n" || arg == "--yes"
	})
	var err error
	switch name {
	case "open":
		err = ouvrir.Open(files, false, opts)
	case "pick":
		err = ouvrir.Open(files, true, opts)
	case "scan":
		err = ouvrir.Scan(opts)
	case "init":
		err = ouvrir.Init(yes, strings.Join(files, ""), opts)
	case "migrate":
		err = ouvrir.Migrate(yes, opts)
	case "check":
		err = ouvrir.Check(opts, true)
	}
	var exit *ouvrir.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exit) && exit.Err == nil:
		return exit.Code
	}
	fmt.Fprintln(os.Stderr, "error:", err)
	return 1
}

// machine is a home of its own, with XDG directories and a PATH that hold only what the test
// writes.
type machine struct {
	home       string
	env        map[string]string
	background string // of its terminal: red/green/blue
}

// gio knows the types of the files by their extension.
const gio = `case "$1" in
help) exit 0 ;;
info) ;;
*) exit 0 ;;
esac
for file; do :; done
[ -e "$file" ] || exit 1
case "$file" in
*.md) type=text/markdown ;;
*.png | *.PNG) type=image/png ;;
*.jpg) type=image/jpeg ;;
*.txt) type=text/plain ;;
*.py) type=text/x-python ;;
*.tsx) type=application/x-tiled-tsx ;;
*) exit 0 ;;
esac
echo "attributes:"
echo "  standard::content-type: $type"`

// newMachine makes a machine with the programs tools, separated by spaces, that do nothing,
// and files, by their path in its home. Those of bin are on PATH: shell scripts. HOME in
// them is the home.
func newMachine(t *testing.T, tools string, files map[string]string) machine {
	t.Helper()
	home := t.TempDir()
	m := machine{home: home, background: "00/00/00", env: map[string]string{
		"HOME":                home,
		"PATH":                filepath.Join(home, "bin"),
		"XDG_CONFIG_HOME":     filepath.Join(home, ".config"),
		"XDG_CONFIG_DIRS":     filepath.Join(home, "none"),
		"XDG_DATA_HOME":       filepath.Join(home, "data"),
		"XDG_DATA_DIRS":       filepath.Join(home, "system"),
		"XDG_CURRENT_DESKTOP": "",
		"TERMINAL":            "",
		"DISPLAY":             "",
		"WAYLAND_DISPLAY":     "",
		"LANGUAGE":            "",
		"LC_ALL":              "C",
		"NO_COLOR":            "",
		"TERM":                "xterm-256color",
		"COLORTERM":           "truecolor",
	}}
	m.write(t, "work/.keep", "")
	m.write(t, "bin/.keep", "")
	m.write(t, "bin/gio", gio)
	for tool := range strings.FieldsSeq(tools) {
		m.write(t, "bin/"+tool, "")
	}
	for name, content := range files {
		m.write(t, name, content)
	}
	return m
}

// write writes the file name of the home.
func (m machine) write(t *testing.T, name, content string) {
	t.Helper()
	path := filepath.Join(m.home, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(name, "bin/") {
		content = "#!/bin/sh\n" + content + "\n"
	}
	mode := os.FileMode(0o700)
	if ext := filepath.Ext(name); ext == ".desktop" || ext == ".yaml" || ext == ".list" {
		mode = 0o600
	}
	if err := os.WriteFile(path, []byte(strings.ReplaceAll(content, "HOME", m.home)), mode); err != nil {
		t.Fatal(err)
	}
}

// remove removes the file name of the home.
func (m machine) remove(t *testing.T, name string) {
	t.Helper()
	if err := os.Remove(filepath.Join(m.home, name)); err != nil {
		t.Fatal(err)
	}
}

// read returns the content of the file name of the home, or "" without one.
func (m machine) read(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(m.home, name))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(content)
}

// configFile is the configuration, in the home.
const configFile = ".config/ouvrir/config.yaml"

// enter makes the tests run on m, in its directory work, with the files a.md, b.png...
func (m machine) enter(t *testing.T, files ...string) {
	t.Helper()
	for name, value := range m.env {
		t.Setenv(name, value)
	}
	for _, file := range files {
		m.write(t, "work/"+file, "")
	}
	t.Chdir(filepath.Join(m.home, "work"))
}

var backupTime = regexp.MustCompile(`\d{8}-\d{6}`)

// tidy returns text with HOME for the home, and TIME for the date of a backup.
func (m machine) tidy(text string) string {
	return backupTime.ReplaceAllString(strings.ReplaceAll(text, m.home, "HOME"), "TIME")
}

// output is what a command prints, tidied, and its error.
type output struct {
	out, stderr string
	err         error
}

// run calls command with options that catch what it prints.
func (m machine) run(opts ouvrir.Options, command func(ouvrir.Options) error) output {
	var out, stderr bytes.Buffer
	opts.Out, opts.Err = &out, &stderr
	err := command(opts)
	return output{m.tidy(out.String()), m.tidy(stderr.String()), err}
}

// text returns all of o, to compare at once.
func (m machine) text(o output) string {
	text := o.out
	if o.stderr != "" {
		text += "stderr: " + o.stderr
	}
	if o.err != nil {
		text += "error: " + m.tidy(o.err.Error()) + "\n"
	}
	return text
}

// same reports an error unless got is want.
func same(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s:\n%s\nwant:\n%s", what, got, want)
	}
}

func entry(lines string) string {
	return "[Desktop Entry]\nType=Application\n" + lines + "\n"
}

// step waits for a text on the screen, after those of the steps before, then does do, if
// any, types keys, and sends signal, if any.
type step struct {
	wait   string
	keys   string
	do     func()
	signal os.Signal
}

const (
	enter = "\r"
	esc   = "\x1b"
	down  = "\x1b[B"
	ctrlA = "\x01"
	ctrlC = "\x03"
)

// session is a command that ran on a terminal: its exit status, the text it showed, without
// styles, and with them.
type session struct {
	output
	status      int
	screen, raw string
}

// report returns the status and the output of a session, without its screen.
func (s session) report() string {
	text := s.out
	if s.stderr != "" {
		text += "stderr: " + s.stderr
	}
	if s.status != 0 {
		text += fmt.Sprintf("status: %d\n", s.status)
	}
	return text
}

// screenText is what a terminal shows, as a command writes it.
type screenText struct {
	mutex sync.Mutex
	text  []byte
}

func (s *screenText) String() string {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	return string(s.text)
}

var styles = regexp.MustCompile("\x1b\\[[0-9;:]*m")

// watch adds what the terminal gets to s until the command ends, and answers its question on
// the background.
func (s *screenText) watch(tty *os.File, background string) {
	buffer := make([]byte, 1<<16)
	for {
		n, err := tty.Read(buffer)
		if err != nil {
			return // the command ended
		}
		s.mutex.Lock()
		s.text = append(s.text, buffer[:n]...)
		s.mutex.Unlock()
		if bytes.Contains(buffer[:n], []byte("\x1b]11;?")) {
			_, _ = tty.WriteString("\x1b]11;rgb:" + background + "\x1b\\")
		}
		if bytes.Contains(buffer[:n], []byte("\x1b[c")) {
			_, _ = tty.WriteString("\x1b[?62c")
		}
	}
}

// openTTY returns both ends of a new terminal of 100 columns and 30 lines.
func openTTY(t *testing.T) (control, tty *os.File) {
	t.Helper()
	control, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { _ = control.Close() })
	fd := int(control.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	number, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	if err := unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, &unix.Winsize{Row: 30, Col: 100}); err != nil {
		t.Fatal(err)
	}
	tty, err = os.OpenFile("/dev/pts/"+strconv.Itoa(number), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	return control, tty
}

// terminal runs a command, "pick a.md", in a terminal of its own, and types the keys of the
// steps. Its stdout is not the terminal, unless onScreen.
func (m machine) terminal(t *testing.T, command string, onScreen bool, steps ...step) session {
	t.Helper()
	control, tty := openTTY(t)
	args := strings.Fields(command)
	child := exec.Command(os.Args[0], args[1:]...) //nolint:gosec // the tests themselves
	child.Dir = filepath.Join(m.home, "work")
	// Bubble Tea may still read the size of the terminal when ouvrir closes it, after a key
	// typed at once: a race, without effect, that must not fail the tests.
	child.Env = []string{callEnv + "=" + args[0], "GORACE=atexit_sleep_ms=0 exitcode=0 log_path=race"}
	for name, value := range m.env {
		child.Env = append(child.Env, name+"="+value)
	}
	var out, stderr bytes.Buffer
	child.Stdin, child.Stdout, child.Stderr = tty, &out, &stderr
	if onScreen {
		child.Stdout = tty
	}
	child.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	_ = tty.Close()
	screen, watched := &screenText{}, make(chan struct{})
	go func() { screen.watch(control, m.background); close(watched) }()
	stuck := time.AfterFunc(10*time.Second, func() { _ = child.Process.Kill() })
	defer stuck.Stop()

	seen := 0
	for _, step := range steps {
		at := -1
		for at < 0 {
			text := styles.ReplaceAllString(screen.String(), "")
			at = strings.Index(text[min(seen, len(text)):], step.wait)
			select {
			case <-watched:
				if at < 0 {
					_ = child.Wait()
					t.Fatalf("%s ended before %q: %s\n%q", command, step.wait, stderr.String(), text)
				}
			case <-time.After(2 * time.Millisecond):
			}
		}
		seen += at + len(step.wait)
		if step.do != nil {
			step.do()
		}
		if _, err := control.WriteString(step.keys); err != nil {
			t.Fatal(err)
		}
		if step.signal != nil {
			if err := child.Process.Signal(step.signal); err != nil {
				t.Fatal(err)
			}
		}
	}
	<-watched
	_ = child.Wait() // the status says it
	raw := screen.String()
	return session{
		output: output{out: m.tidy(out.String()), stderr: m.tidy(stderr.String())},
		status: child.ProcessState.ExitCode(), screen: styles.ReplaceAllString(raw, ""), raw: raw,
	}
}

// merged returns files with those of more.
func merged(files, more map[string]string) map[string]string {
	all := maps.Clone(files)
	maps.Copy(all, more)
	return all
}
