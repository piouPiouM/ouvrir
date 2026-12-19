// Package ouvrir opens files with the default application of their type, or with one
// picked in a list of the installed ones.
package ouvrir

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"charm.land/huh/v2"
)

// Options are what every command shares.
type Options struct {
	DryRun   bool         // print the commands or the configuration, change nothing
	Out      io.Writer    // data
	Err      io.Writer    // warnings and errors the command reports itself
	Terminal TerminalMode // where terminal applications run
}

// TerminalMode is where terminal applications run.
type TerminalMode string

// The terminal modes: TerminalAuto, the zero value, decides from how ouvrir runs.
const (
	TerminalAuto TerminalMode = ""     // here when ouvrir runs in the foreground of a terminal
	TerminalHere TerminalMode = "here" // in this terminal
	TerminalNew  TerminalMode = "new"  // in a new terminal
)

// here reports whether terminal applications run in this terminal.
func (m TerminalMode) here() bool {
	switch m {
	case TerminalHere:
		return true
	case TerminalNew:
		return false
	}
	return inTerminal()
}

// ExitError is a failure with its exit status. Err is nil when the failure is already
// reported, such as a terminal application that failed.
type ExitError struct {
	Code int
	Err  error
}

func (e *ExitError) Error() string {
	if e.Err == nil {
		return fmt.Sprintf("exit status %d", e.Code)
	}
	return e.Err.Error()
}

func (e *ExitError) Unwrap() error { return e.Err }

// errCancelled is a pick or a confirmation the user cancelled: nothing more to say.
var errCancelled = &ExitError{Code: 130}

// Open opens the files with the default application of their type, or with one picked
// for each group of files when pick is set.
func Open(files []string, pick bool, o Options) error {
	c, err := load()
	if err != nil {
		return err
	}
	c.here = o.Terminal.here()
	groups, err := c.group(files, pick, mimeType, o.Err)
	if err != nil {
		return err
	}
	status := 0
	for _, g := range groups {
		name := g.names[0]
		if pick {
			if name, err = c.pick(g.names, g.files); errors.Is(err, huh.ErrUserAborted) {
				return errCancelled
			} else if err != nil {
				return err
			}
		}
		for _, l := range c.Apps[name].launches(name, g.files, c.here) {
			if o.DryRun {
				if _, err := fmt.Fprintln(o.Out, l); err != nil {
					return err
				}
				continue
			}
			err := l.run()
			if err == nil {
				continue
			}
			status = exitStatus(err)
			if interrupted(err) {
				return &ExitError{Code: status} // the user quit: the other files do not open, as in a shell loop
			}
			if !errors.As(err, new(*exec.ExitError)) {
				_, _ = fmt.Fprintf(o.Err, "ouvrir: %s: %v\n", shown(name), err) // could not start: the others still open
			}
		}
	}
	if status != 0 {
		return &ExitError{Code: status}
	}
	return nil
}

// load reads the configuration at its path.
func load() (*Config, error) {
	path, err := ConfigPath()
	if err != nil {
		return nil, err
	}
	return loadConfig(path)
}

// group is files that open with the same application, after the same pick.
type group struct {
	names []string // the installed applications, default first
	files []string
}

// group gathers the files by default application, or by list of applications when
// picking, in the order of the files. mimeOf gives the MIME type of a file; warn gets
// the warnings.
func (c *Config) group(files []string, byList bool, mimeOf func(string) string, warn io.Writer) ([]*group, error) {
	mimes := mapParallel(files, mimeOf)
	var groups []*group
	byKey := map[string]*group{}
	for i, f := range files {
		if !fileExists(f) {
			// Detached applications hide their errors, and a sandboxed one cannot create it.
			_, _ = fmt.Fprintf(warn, "ouvrir: %s: no such file\n", shown(f))
		}
		names := c.candidates(mimes[i], filepath.Base(f), c.installed)
		if len(names) == 0 {
			return nil, fmt.Errorf("%s: no installed application, not even xdg-open", shown(f))
		}
		key := names[0]
		if byList {
			key = strings.Join(names, "\n")
		}
		g := byKey[key]
		if g == nil {
			g = &group{names: names}
			byKey[key] = g
			groups = append(groups, g)
		}
		g.files = append(g.files, f)
	}
	return groups, nil
}

// exitStatus returns the exit status of a failed run: the application's, or 1 when it
// could not start.
func exitStatus(err error) int {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return 1
	}
	if ws, ok := exit.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return 128 + int(ws.Signal()) // as a shell reports it; ExitCode says -1
	}
	return exit.ExitCode()
}

// interrupted reports whether a terminal application was killed by ctrl+c or ctrl+\.
func interrupted(err error) bool {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return false
	}
	ws, ok := exit.Sys().(syscall.WaitStatus)
	return ok && ws.Signaled() && (ws.Signal() == syscall.SIGINT || ws.Signal() == syscall.SIGQUIT)
}
