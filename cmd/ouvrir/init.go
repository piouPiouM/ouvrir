package main

import (
	"github.com/spf13/cobra"

	"github.com/pioupioum/ouvrir/internal/ouvrir"
)

func newInitCmd() *cobra.Command {
	var dryRun, yes bool
	var output string
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Write the configuration from the default applications of the system",
		Long: `Create your configuration from the default applications of your system, the ones
your file manager uses.

It replaces the current configuration, your own changes included. It asks first,
and keeps the previous file as config.yaml.<date>.bak.`,
		Example: `  ouvrir init -n | less        preview the configuration
  ouvrir init                  write it, after a confirmation
  ouvrir init --yes            write it without asking, as in a script
  ouvrir init -o ouvrir.yaml   save the preview to ouvrir.yaml`,
		Args: usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return ouvrir.Init(yes, output, options(cmd, dryRun))
		},
	}
	cmd.Flags().BoolVarP(&dryRun, "dry-run", "n", false, "print the configuration instead of writing it")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "write without asking")
	cmd.Flags().StringVarP(&output, "output", "o", "", "save the preview to this file; the configuration is left alone")
	return cmd
}
