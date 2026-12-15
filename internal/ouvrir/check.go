package ouvrir

import (
	"fmt"
	"maps"
	"regexp"
	"runtime/debug"
	"slices"

	repo "github.com/piouPiouM/ouvrir"
)

// schema is the JSON schema of config.yaml, kept at the repository root.
var schema = repo.Schema

// Version returns the version of this build: the module version Go stamps from the tag
// (go install, or go build in a tagged checkout), a pseudo-version, or (devel).
func Version() string {
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" {
		return bi.Main.Version
	}
	return "(devel)"
}

// releaseVersion is a release tag, as go install module@vX.Y.Z stamps it. Pseudo-versions
// and dirty builds name no tag.
var releaseVersion = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)

// schemaURL returns where editors fetch the schema, for the modeline of a generated
// configuration: the release of this build, so that the schema matches it, or main.
// shortcut: pre-releases get main; pin them too if they ship schema changes.
func schemaURL() string {
	ref := "main"
	if v := Version(); releaseVersion.MatchString(v) {
		ref = v
	}
	return "https://raw.githubusercontent.com/piouPiouM/ouvrir/" + ref + "/config.schema.json"
}

// Schema prints the JSON schema of the configuration, for editor completion.
func Schema(o Options) error {
	_, err := o.Out.Write(schema)
	return err
}

// Check prints the configuration path, then every application, whether it is
// installed, and what it runs.
func Check(o Options) error {
	path, err := ConfigPath()
	if err != nil {
		return err
	}
	c, err := loadConfig(path)
	if err != nil {
		return err
	}
	names := slices.Sorted(maps.Keys(c.Apps))
	width := 0
	for _, n := range names {
		width = max(width, len(n))
	}
	if _, err := fmt.Fprintln(o.Out, path); err != nil {
		return err
	}
	for _, n := range names {
		mark := "✓"
		if !c.installed(n) {
			mark = "✗"
		}
		a := c.Apps[n]
		if _, err := fmt.Fprintf(o.Out, "%s %-*s  %s · %s\n", mark, width, n, a.kind, a.value); err != nil {
			return err
		}
	}
	return nil
}
