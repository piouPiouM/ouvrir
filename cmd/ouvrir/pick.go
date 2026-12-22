package main

import (
	"github.com/spf13/cobra"

	"github.com/pioupioum/ouvrir/internal/ouvrir"
)

func newPickCmd() *cobra.Command {
	var dryRun, asJSON bool
	var terminal terminalFlag
	cmd := &cobra.Command{
		Use:   "pick FILE...",
		Short: "Pick the application in a list of the installed ones for the type",
		Long: `Choose the application that opens the files. The default comes first, then the
others of your configuration, then the installed ones it does not have yet.

After the choice, the files open. o and d also save it in your configuration;
the previous file is kept as config.yaml.<date>.bak.

Keys:
  up, down     move
  /            filter by name, kind, command or app ID
  i            show or hide the app IDs
  a            show or hide the applications of any type
  enter        open with the selection
  o            open, and offer the application for this type from now on
  d            open, and make the application the default for this type
  esc          leave the filter, or cancel
  ctrl+c       cancel: nothing opens`,
		Example: `  ouvrir pick notes.md               choose how to open a Markdown file
  ouvrir pick notes.md a.png b.png   a pick for notes.md, then one for both images
  ouvrir pick -n notes.md            print the chosen command, run nothing
  ouvrir pick --json notes.md        print the applications of the list, as JSON`,
		Args:    usage(cobra.MinimumNArgs(1)),
		PreRunE: func(cmd *cobra.Command, _ []string) error { return ouvrir.WarnDeprecated(options(cmd, false)) },
		RunE: func(cmd *cobra.Command, args []string) error {
			if asJSON {
				return ouvrir.PrintPicks(args, terminal.options(cmd, dryRun))
			}
			return ouvrir.Open(args, true, terminal.options(cmd, dryRun))
		},
	}
	cmd.Flags().BoolVarP(&dryRun, "dry-run", "n", false, "print each command, as a shell line, instead of running it")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the files and applications of each pick as JSON, open nothing")
	cmd.Flags().Var(&terminal, "terminal", terminalUsage)
	cobra.CheckErr(cmd.RegisterFlagCompletionFunc("terminal", completeTerminal))
	cmd.Flags().SetInterspersed(false) // after the first file, a file named -n is a file
	return cmd
}
