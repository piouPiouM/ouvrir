package main

import (
	"github.com/spf13/cobra"

	"github.com/pioupioum/ouvrir/internal/ouvrir"
)

func newSchemaCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "schema",
		Short: "Print the JSON schema of the configuration, for editor completion",
		Long: `Print the JSON schema of the configuration. Editors that support YAML schemas use
it to complete and check config.yaml.

ouvrir init and ouvrir info scan set it up for you. After adding applications by
hand, run this command again to complete their names.`,
		Example: `  ouvrir schema > ~/.config/ouvrir/config.schema.json
  # then, as the first line of config.yaml:
  # yaml-language-server: $schema=./config.schema.json`,
		Args: usage(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return ouvrir.Schema(options(cmd, false))
		},
	}
}
