package main

import (
	"github.com/spf13/cobra"

	"github.com/pioupioum/ouvrir/internal/ouvrir"
)

func newCheckCmd() *cobra.Command {
	var verbose bool
	cmd := &cobra.Command{
		Use:   "check",
		Short: "List the configured applications, and whether each is installed",
		Long: `List the applications of your configuration: ✓ installed or ✗ missing, with what
each one runs. An error in the configuration is reported too.`,
		Example: `  ouvrir check                  see what each file type can open with
  ouvrir check | grep ✗         list the applications that are not installed
  ouvrir check -v | grep ✗      and the program each one misses`,
		Args:    usage(cobra.NoArgs),
		PreRunE: func(cmd *cobra.Command, _ []string) error { return ouvrir.WarnDeprecated(options(cmd, false)) },
		RunE: func(cmd *cobra.Command, _ []string) error {
			return ouvrir.Check(options(cmd, false), verbose)
		},
	}
	cmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "say why each ✗ application is missing, such as the program not found")
	return cmd
}
