package main

import (
	"github.com/spf13/cobra"

	"github.com/piouPiouM/ouvrir/internal/ouvrir"
)

func newSchemaCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "schema",
		Short: "Print the JSON schema of the configuration, for editor completion",
		Long: `Print the JSON schema of the configuration. Editors that run yaml-language-server
(Neovim with yamlls, VS Code with the YAML extension) use it to complete and check
config.yaml, through the modeline on its first line.

A configuration written by ouvrir init points to the published schema. To work
offline, write the schema of this binary next to the configuration, and point
the modeline to it.`,
		Example: `  ouvrir schema > ~/.config/ouvrir/config.schema.json
  # then, as the first line of config.yaml:
  # yaml-language-server: $schema=./config.schema.json`,
		Args: usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return ouvrir.Schema(options(cmd, false))
		},
	}
}
