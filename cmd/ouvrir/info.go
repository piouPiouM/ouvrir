package main

import (
	"github.com/spf13/cobra"

	"github.com/pioupioum/ouvrir/internal/ouvrir"
)

func newInfoCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "info",
		Short: "Find what to write in the configuration: MIME types and applications",
		Long: `Find what to write in the configuration: the MIME type of files, for the
rules, and how applications of this machine run, for the apps.`,
		Example: `  ouvrir info mime notes.md a.png   print the MIME type of each file
  ouvrir info app firefox           print the kind of an application
  ouvrir info scan                  pick installed applications to add to apps, or remove`,
		Args:              usage(cobra.NoArgs),
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error { return ouvrir.WarnDeprecated(options(cmd, false)) },
		RunE:              func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(newInfoMimeCmd(), newInfoAppCmd(), newInfoScanCmd())
	return cmd
}

func newInfoMimeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "mime FILE...",
		Short:   "Print the MIME type of files, as the rules match it",
		Long:    `Print the MIME type of each file, to use in the rules of your configuration.`,
		Example: `  ouvrir info mime notes.md a.png`,
		Args:    usage(cobra.MinimumNArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			return ouvrir.Mime(args, options(cmd, false))
		},
	}
	cmd.Flags().SetInterspersed(false) // after the first file, a file named -n is a file
	return cmd
}

func newInfoAppCmd() *cobra.Command {
	var exact bool
	cmd := &cobra.Command{
		Use:   "app NAME",
		Short: "Print the kind of applications, to copy into the configuration",
		Long: `Print how to write an application in your configuration, ready to copy under
apps. NAME is all or part of its name or app ID, case ignored.`,
		Example: `  ouvrir info app nvim            nvim: nvim
  ouvrir info app firefox         desktop: org.mozilla.firefox
  ouvrir info app proton          every application with proton in its name
  ouvrir info app -e "Proton Pass"   this one only`,
		Args: usage(cobra.ExactArgs(1)),
		ValidArgsFunction: func(_ *cobra.Command, args []string, _ string) ([]cobra.Completion, cobra.ShellCompDirective) {
			if len(args) > 0 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			return ouvrir.InstalledNames(), cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return ouvrir.AppKind(args[0], exact, options(cmd, false))
		},
	}
	cmd.Flags().BoolVarP(&exact, "exact", "e", false, "match the whole name, not a part of it")
	return cmd
}

func newInfoScanCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "scan",
		Short: "Pick installed applications to add to the configuration, or to remove",
		Long: `Choose which installed applications your configuration has: tick one to add it,
untick one to remove it. The previous file is kept as config.yaml.<date>.bak.

An application you add opens nothing until a rule names it.

Keys:
  up, down     move
  space, x     select, or not
  ctrl+a       select all, or none
  /            filter by name, kind or app ID
  s            sort by the next column shown
  i            show or hide the app IDs
  a            show or hide the applications that take no file
  enter        add the selection, remove those unticked
  esc          clear the filter, or cancel
  ctrl+c       cancel: nothing is written`,
		Args:              usage(cobra.NoArgs),
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return ouvrir.Scan(options(cmd, false))
		},
	}
}
