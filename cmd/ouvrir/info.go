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
		Args: usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(newInfoMimeCmd(), newInfoAppCmd(), newInfoScanCmd())
	return cmd
}

func newInfoMimeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mime FILE...",
		Short: "Print the MIME type of files, as the rules match it",
		Long: `Print the MIME type of each file, as the rules match it: FILE: TYPE. It comes
from the first tool found of gio, xdg-mime and file. A missing file is reported,
and the exit status is then 1.`,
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
		Long: `Print the kind and value of the applications of this machine whose name or
application ID contains NAME, case ignored, to copy under apps. Several results
carry their name in a comment, those called NAME first.

The applications are the desktop entries, then the AppImage files, and the
program NAME on PATH when nothing else is called so. A desktop entry gives
appimage, flatpak, or cmd for a terminal application, else desktop. One hidden
from the menus needs its full name.

With --exact, the first that is called NAME wins:
  1. a desktop entry: its ID, the last part of its ID, or its name in the menus
  2. a program on PATH: cmd, in its short form, NAME: NAME
  3. an AppImage file, with or without a version after NAME

When a desktop entry adds arguments or environment variables, or opens one file
at a time, the complete entry follows on stderr.`,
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
		Long: `List the installed applications that open files, and add those you select at the
end of the apps of the configuration. Their key is the last part of their app
ID, Maps for org.gnome.Maps, or the full ID when that key is taken. Parts such
as gnome, gtk, app or default are skipped: proton.vpn.app.gtk gives vpn.

The rest of the file stays as it is, and the previous version is kept as
config.yaml.<date>.bak. Then name the applications in a rule: one without a rule
opens nothing.

The applications are the desktop entries of the XDG data directories that the
menus show, then the AppImages next to those of the entries, on PATH, in $HOME
and in its visible folders, one level deep. For a terminal program without a
desktop entry, see ouvrir info app.

Those the configuration has already are checked and tagged "in config". Untick
one to remove it: from apps, from the with lists of the rules, and the rules left
without any go too. The list counts them, and asks before removing, unless
removeWithoutConfirmation is true under settings.scan in the configuration: No
keeps them, and still adds those selected; esc cancels both. An
application of the configuration that the scan does not find stays. An application whose desktop entry takes no file is left out, until
you press a: launched with a file, it would open without it.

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
  ctrl+c       cancel: nothing is written, exit status 130`,
		Args:              usage(cobra.NoArgs),
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return ouvrir.Scan(options(cmd, false))
		},
	}
}
