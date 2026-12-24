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

Files with the same application open together. Without a configuration, every
file opens with xdg-open.

Exit status:
  0      every application started
  1      a configuration error, or an application that could not start
  2      a usage error
  130    the pick or the confirmation was cancelled
  other  the exit status of the terminal application that failed`,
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
	root.Flags().StringVar(&app, "app", "", "open with the application of this `name` in the configuration")
	root.Flags().Var(&terminal, "terminal", terminalUsage)
	root.Flags().SetInterspersed(false) // after the first file, a file named -n is a file
	cobra.CheckErr(root.RegisterFlagCompletionFunc("app", completeApps))
	cobra.CheckErr(root.RegisterFlagCompletionFunc("terminal", completeTerminal))
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return usageError{err} })
	root.AddCommand(newPickCmd(), newCheckCmd(), newInitCmd(), newMigrateCmd(), newInfoCmd(), newSchemaCmd())
	return root
}

// mistypedCommand fails when the only argument is no file but looks like a command,
// such as chekc: ArbitraryArgs turns off cobra's own suggestions. After --, it is a file.
func mistypedCommand(cmd *cobra.Command, args []string) error {
	if len(args) != 1 || cmd.ArgsLenAtDash() >= 0 || fileExists(args[0]) {
		return nil
	}
	if similar := cmd.SuggestionsFor(args[0]); len(similar) > 0 {
		return usageError{fmt.Errorf("unknown command %q, did you mean %s? To open a file of that name: ouvrir ./%s", args[0], strings.Join(similar, " or "), args[0])}
	}
	return nil
}

func fileExists(path string) bool {
	_, err := os.Lstat(path)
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

const terminalUsage = "where terminal applications run: here, new (a new terminal) or auto"

// terminalFlag is --terminal: auto, here or new.
type terminalFlag ouvrir.TerminalMode

func (f *terminalFlag) String() string {
	if ouvrir.TerminalMode(*f) == ouvrir.TerminalAuto {
		return "auto"
	}
	return string(*f)
}

func (f *terminalFlag) Set(value string) error {
	switch mode := ouvrir.TerminalMode(value); mode {
	case "auto":
		*f = terminalFlag(ouvrir.TerminalAuto)
	case ouvrir.TerminalHere, ouvrir.TerminalNew:
		*f = terminalFlag(mode)
	default:
		return fmt.Errorf("%q is not auto, here or new", value)
	}
	return nil
}

func (f *terminalFlag) Type() string { return "where" }

// options returns the options of a command that opens files.
func (f *terminalFlag) options(cmd *cobra.Command, dryRun bool) ouvrir.Options {
	opts := options(cmd, dryRun)
	opts.Terminal = ouvrir.TerminalMode(*f)
	return opts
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
