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
		Long: `Write the configuration from the default applications of the system, as
xdg-mime default and file managers record them in the mimeapps.list files,
desktop-specific ones first.

Each installed desktop entry becomes a desktop application, under its name in
the menus, and each list of applications a rule with the MIME types that use it:
the defaults first, then the added associations. Rules use the name of each
application when it is one word, as names ignore case, else its alias: the last
part of its desktop ID, in lowercase. URL schemes and volume types are left out.

init replaces the configuration, hand-written applications included: the
current file is kept next to it as config.yaml.<date>.bak. It asks first, on the
terminal; without one, pass --yes.

--output saves the preview of --dry-run to a file, and leaves the configuration
alone: to edit it before use, or to keep it with your dotfiles. It asks only to
replace a file, kept as a dated .bak too.

The file starts with a yaml-language-server modeline that points to
config.schema.json, which init writes next to it, for editor completion: see
ouvrir schema. With --output, a schema already there stays as it is.`,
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
