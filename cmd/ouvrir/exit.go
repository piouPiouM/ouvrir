package main

import (
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/piouPiouM/ouvrir/internal/ouvrir"
)

// usageError is a command line that the commands do not accept.
type usageError struct{ error }

// exitCode reports err on stderr unless it is already reported, and returns the exit
// status: 0 success, 1 failure, 2 usage error, or the status the command chose.
func exitCode(err error, stderr io.Writer) int {
	if err == nil {
		return 0
	}
	var exit *ouvrir.ExitError
	if errors.As(err, &exit) {
		if exit.Err != nil {
			_, _ = fmt.Fprintln(stderr, "ouvrir:", exit.Err)
		}
		return exit.Code
	}
	_, _ = fmt.Fprintln(stderr, "ouvrir:", err)
	if errors.As(err, new(usageError)) {
		_, _ = fmt.Fprintln(stderr, "Run 'ouvrir --help' for usage.")
		return 2
	}
	return 1
}

// usage makes the errors of an Args validator usage errors.
func usage(validate cobra.PositionalArgs) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := validate(cmd, args); err != nil {
			return usageError{err}
		}
		return nil
	}
}
