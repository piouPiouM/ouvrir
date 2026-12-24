package main

import (
	"github.com/spf13/cobra"

	"github.com/pioupioum/ouvrir/internal/ouvrir"
)

func newSchemaCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "schema",
		Short: "Print the JSON schema of the configuration, for editor completion",
		Long: `Print the JSON schema of the configuration. Editors that run yaml-language-server
(Neovim with yamlls, VS Code with the YAML extension) use it to complete and check
config.yaml, through the modeline on its first line.

It completes the match of rules with the MIME types and file extensions of the
shared MIME database of this machine, and their with with the names and aliases
of the applications of the configuration. Any other value stays valid: a glob, or
a name in another case.

A configuration that ouvrir writes (init, info scan) points to config.schema.json
next to it, and ouvrir writes that schema each time it writes the configuration.
After editing the applications by hand, write it again.`,
		Example: `  ouvrir schema > ~/.config/ouvrir/config.schema.json
  # then, as the first line of config.yaml:
  # yaml-language-server: $schema=./config.schema.json`,
		Args: usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return ouvrir.Schema(options(cmd, false))
		},
	}
}
