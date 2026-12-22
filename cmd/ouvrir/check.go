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
		Long: `Print the path of the configuration, then each application: ✓ installed or
✗ missing, its kind, and what it runs. With -v, applications and tools come in
two groups: why each ✗ is missing, then the tools that find MIME types and open
a new terminal. Only installed applications are offered. Colors show in a
terminal only, and NO_COLOR turns them off.

An application is installed when its program is on PATH (cmd, gui, shell), its
flatpak ID is installed (flatpak), its AppImage is executable (appimage), or its
desktop entry exists and a program that launches it is on PATH: gio launch or
gtk-launch, or for a DBusActivatable entry gapplication, or flatpak for a
flatpak one (desktop). Outside a terminal, a terminal application (cmd, shell)
also needs a terminal to open: xdg-terminal-exec, $TERMINAL, x-terminal-emulator,
gnome-terminal, konsole, xfce4-terminal, mate-terminal or xterm. xdg-open falls
back to gio open, kde-open or kde-open5.

The configuration is checked as it loads: an unknown key, an application without
exactly one kind, or a rule without match or with, or naming an unknown
application, fails with exit status 1. So does a missing MIME tool (gio,
xdg-mime or file): without one, files match by name only. alias is deprecated: a
message on stderr says what replaces it.`,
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
