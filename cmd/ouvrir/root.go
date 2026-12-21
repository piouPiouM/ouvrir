package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/pioupioum/ouvrir/internal/ouvrir"
)

func newRootCmd() *cobra.Command {
	var dryRun bool
	var app string
	var terminal terminalFlag
	root := &cobra.Command{
		Use:   "ouvrir FILE...",
		Short: "Open files with the default application of their type",
		Long: `Open each file with the default application of its type, as the configuration
says:
  ` + configPathOrError() + `

The type comes from the file name and content (gio, xdg-mime or file). The rules that match it
rank by file name glob, then MIME type, then MIME glob, then "*"; the file opens
with the first installed application. xdg-open always comes last: without a
configuration, every file opens with it.

All the files open at once, those with the same application together. GUI
applications (gui, flatpak, appimage, desktop) are detached: the prompt comes
back at once, and their output is dropped. This terminal holds one terminal
application (cmd, shell), and ouvrir waits for it: the others open in a new
terminal each. Outside a terminal, they all do. With --terminal here, with stdout
redirected, or when no new terminal can open, they run here one after the other.
A new terminal closes when its application exits.
A missing file only gets a warning, so an editor can create it.

A file named like a command opens with its path, or after --.

Exit status:
  0      every application started
  1      a configuration error, or an application that could not start
  2      a usage error
  130    the pick or the confirmation was cancelled
  128+N  a terminal application was killed by signal N; after ctrl+c, those
         still to run in this terminal do not open
  N      the exit status of a terminal application that failed`,
		Example: `  ouvrir notes.md              open with the default application
  ouvrir notes.md img.png      each with its own, together when it is the same
  ouvrir -n notes.md           print the command instead of running it
  ouvrir pick notes.md         choose the application in a list
  ouvrir --app GIMP a.png      open with this application of the configuration
  ouvrir init                  write a configuration from the system defaults
  ouvrir info scan             add installed applications to the configuration
  ouvrir ./check               open a file named like a command
  ouvrir -- check              the same`,
		Args:              usage(cobra.MinimumNArgs(1)),
		ValidArgsFunction: completeFiles, // without it, cobra offers only the commands first
		// SuggestionsFor reads it as is; only cobra's own path, which ArbitraryArgs skips, defaults it.
		SuggestionsMinimumDistance: 2,
		Version:                    ouvrir.Version(), // adds -v and --version
		SilenceUsage:               true,
		SilenceErrors:              true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("app") {
				return ouvrir.OpenWith(app, args, terminal.options(cmd, dryRun))
			}
			if err := mistypedCommand(cmd, args); err != nil {
				return err
			}
			return ouvrir.Open(args, false, terminal.options(cmd, dryRun))
		},
	}
	root.Flags().BoolVarP(&dryRun, "dry-run", "n", false, "print each command, as a shell line, instead of running it")
	root.Flags().StringVar(&app, "app", "", "open with the application of this `name` or alias in the configuration, case ignored, whatever the type")
	root.Flags().Var(&terminal, "terminal", terminalUsage)
	root.Flags().SetInterspersed(false) // after the first file, a file named -n is a file
	cobra.CheckErr(root.RegisterFlagCompletionFunc("app", completeApps))
	cobra.CheckErr(root.RegisterFlagCompletionFunc("terminal", completeTerminal))
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return usageError{err} })
	root.AddCommand(newPickCmd(), newCheckCmd(), newInitCmd(), newInfoCmd(), newSchemaCmd())
	return root
}

// mistypedCommand fails when the only argument is no file but looks like a command,
// such as chekc: ArbitraryArgs turns off cobra's own suggestions. After --, it is a file.
func mistypedCommand(cmd *cobra.Command, args []string) error {
	if len(args) != 1 || cmd.ArgsLenAtDash() >= 0 || fileExists(args[0]) {
		return nil
	}
	if s := cmd.SuggestionsFor(args[0]); len(s) > 0 {
		return usageError{fmt.Errorf("unknown command %q, did you mean %s? To open a file of that name: ouvrir ./%s", args[0], strings.Join(s, " or "), args[0])}
	}
	return nil
}

func fileExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// options returns the options of a command, its output included.
func options(cmd *cobra.Command, dryRun bool) ouvrir.Options {
	return ouvrir.Options{DryRun: dryRun, Out: cmd.OutOrStdout(), Err: cmd.ErrOrStderr()}
}

// configPathOrError returns the configuration path for the help, or why there is none.
func configPathOrError() string {
	path, err := ouvrir.ConfigPath()
	if err != nil {
		return err.Error()
	}
	return path
}

const terminalUsage = "where terminal applications run: here, new (a new terminal), " +
	"or auto: here when ouvrir runs in the foreground of a terminal"

// terminalFlag is --terminal: auto, here or new.
type terminalFlag ouvrir.TerminalMode

func (f *terminalFlag) String() string {
	if ouvrir.TerminalMode(*f) == ouvrir.TerminalAuto {
		return "auto"
	}
	return string(*f)
}

func (f *terminalFlag) Set(v string) error {
	switch m := ouvrir.TerminalMode(v); m {
	case "auto":
		*f = terminalFlag(ouvrir.TerminalAuto)
	case ouvrir.TerminalHere, ouvrir.TerminalNew:
		*f = terminalFlag(m)
	default:
		return fmt.Errorf("%q is not auto, here or new", v)
	}
	return nil
}

func (f *terminalFlag) Type() string { return "where" }

// options returns the options of a command that opens files.
func (f *terminalFlag) options(cmd *cobra.Command, dryRun bool) ouvrir.Options {
	o := options(cmd, dryRun)
	o.Terminal = ouvrir.TerminalMode(*f)
	return o
}

// completeApps completes the names and aliases of the applications of the configuration.
func completeApps(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
	return ouvrir.AppNames(), cobra.ShellCompDirectiveNoFileComp
}

// completeTerminal completes the values of --terminal.
func completeTerminal(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
	return []cobra.Completion{
		cobra.CompletionWithDesc("auto", "here in the foreground of a terminal, else new"),
		cobra.CompletionWithDesc("here", "in the terminal of ouvrir"),
		cobra.CompletionWithDesc("new", "in a new terminal"),
	}, cobra.ShellCompDirectiveNoFileComp
}

// completeFiles lets the shell complete file names.
func completeFiles(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
	return nil, cobra.ShellCompDirectiveDefault
}
