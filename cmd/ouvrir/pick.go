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

Then come the other installed applications that open the type: "not in config"
tags those the configuration does not have, "not in rules" those that no rule
gives for the files. a shows those of any type.
enter opens the files with one, and leaves the configuration as it is. o also
adds it to apps when missing, and to the rule of the default of the files, after
it. d makes the application picked the default instead, first in the best rule for the files,
one of the configuration too. A rule for a MIME glob or * would offer it for more
types: a rule for the type gets it instead, and so does a rule that matches other
types too, before it. The previous file is kept as config.yaml.<date>.bak. With -n, the configuration is left as it is.
suggestions: false under settings.pick, in the configuration, turns the
suggestions off.

After the last pick, all the files open at once, as with ouvrir FILE...

With --json, nothing opens: it prints each pick, with its files and applications,
for a script that shows its own list and opens the files with ouvrir --app.

The list draws on the terminal (/dev/tty), so stdin or stdout can be redirected.

Keys:
  up, down     move
  /            filter by name, kind, command or app ID
  i            show or hide the app IDs
  a            show or hide the applications of any type
  enter        open with the selection
  o            open, and add the application to the configuration or its rules
  d            open, and make the selection the default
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
