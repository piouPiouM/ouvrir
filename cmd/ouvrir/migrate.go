package main

import (
	"github.com/spf13/cobra"

	"github.com/pioupioum/ouvrir/internal/ouvrir"
)

func newMigrateCmd() *cobra.Command {
	var dryRun, yes bool
	cmd := &cobra.Command{
		Use:   "migrate",
		Short: "Update the configuration of an older version to the current format",
		Long: `Update a configuration written for an older version of ouvrir. Your applications,
rules and comments stay.

It shows the changes and asks before writing. The previous file is kept as
config.yaml.<date>.bak.`,
		Example: `  ouvrir migrate -n | less   preview the configuration
  ouvrir migrate             update it, after a confirmation
  ouvrir migrate --yes       update it without asking, as in a script`,
		Args:              usage(cobra.NoArgs),
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return ouvrir.Migrate(yes, options(cmd, dryRun))
		},
	}
	cmd.Flags().BoolVarP(&dryRun, "dry-run", "n", false, "print the configuration instead of writing it")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "write without asking")
	return cmd
}
