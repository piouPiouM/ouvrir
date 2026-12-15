// Package ouvrir holds the JSON schema of the configuration. It sits at the root of the
// repository, next to config.example.yaml, so that the example's yaml-language-server
// modeline finds it, in the checkout as once copied next to the configuration.
package ouvrir

import _ "embed"

// Schema is the JSON schema of config.yaml.
//
//go:embed config.schema.json
var Schema []byte
