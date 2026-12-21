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
		Long: `Pick the application of the files in a list of the installed applications for
their type: the default first, each with its kind and command. Files that offer
the same list share one pick; others get one pick each.

After the last pick, all the files open at once, as with ouvrir FILE...

With --json, nothing opens: it prints each pick, with its files and applications,
for a script that shows its own list and opens the files with ouvrir --app.

The list draws on the terminal (/dev/tty), so stdin or stdout can be redirected.

Keys:
  up, down     move
  /            filter by name, kind, command or app ID
  i            show or hide the app IDs
  enter        open with the selection
  esc          leave the filter, or cancel
  ctrl+c       cancel: nothing opens, exit status 130`,
		Example: `  ouvrir pick notes.md               choose how to open a Markdown file
  ouvrir pick notes.md a.png b.png   a pick for notes.md, then one for both images
  ouvrir pick -n notes.md            print the chosen command, run nothing
  ouvrir pick --json notes.md        print the applications of the list, as JSON`,
		Args: usage(cobra.MinimumNArgs(1)),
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
