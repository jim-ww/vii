// Package biome provides biome as a formatter and linter for the
// JavaScript, TypeScript, JSON, CSS, HTML and Svelte packages.
package biome

import (
	"os"
	"path/filepath"

	"github.com/jim-ww/vii/format"
	"github.com/jim-ww/vii/lint"
)

// Options configure biome.
type Options struct {
	// Command is the biome executable.
	Command string
	// ConfigDir holds a biome.json(c) used when the project has none.
	ConfigDir string
}

// Defaults runs biome from PATH with the project's own configuration.
func Defaults() Options { return Options{Command: "biome"} }

// projectConfig reports whether the file's project has a biome config,
// which then wins over ConfigDir.
func projectConfig(path string) bool {
	for d := filepath.Dir(path); ; d = filepath.Dir(d) {
		for _, n := range []string{"biome.json", "biome.jsonc"} {
			if _, err := os.Stat(filepath.Join(d, n)); err == nil {
				return true
			}
		}
		if p := filepath.Dir(d); p == d {
			return false
		}
	}
}

func (o Options) command(path string, args ...string) []string {
	cmd := append([]string{o.Command}, args...)
	if o.ConfigDir != "" && !projectConfig(path) {
		cmd = append(cmd, "--config-path="+o.ConfigDir)
	}
	return cmd
}

// Formatter formats languages with biome.
func (o Options) Formatter(languages ...string) *format.Formatter {
	return &format.Formatter{Name: "biome", Languages: languages, Command: func(path string) []string {
		return append(o.command(path, "format"), "--stdin-file-path="+path)
	}}
}

// Linter lints languages with biome while typing.
func (o Options) Linter(languages ...string) *lint.Linter {
	return &lint.Linter{
		// biome lints files only (stdin gets fixes, not findings).
		Name: "biome", Languages: languages, TempFile: true, OnOpen: true, OnChange: true,
		Command: func(path string) []string { return append(o.command(path, "lint", "--reporter=github"), path) },
		Parse:   lint.ParseGitHub,
	}
}
