// Package nix adds Nix: the nil language server and nixfmt.
package nix

import (
	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/format"
	"github.com/jim-ww/vii/lang/internal/kit"
	"github.com/jim-ww/vii/lsp"
)

// Config configures the package; a nil part is turned off.
type Config struct {
	LSP    *lsp.Server
	Format *format.Formatter
}

// Defaults returns nil and nixfmt from PATH.
func Defaults() Config {
	return Config{
		LSP: &lsp.Server{
			Name: "nil", Command: []string{"nil"}, Languages: []string{"nix"}, Roots: []string{"flake.nix", ".git"},
			Settings: map[string]any{"nil": map[string]any{"nix": map[string]any{"flake": map[string]any{"autoArchive": false}}}},
		},
		Format: &format.Formatter{Name: "nixfmt", Languages: []string{"nix"}, Command: func(path string) []string { return []string{"nixfmt", "--filename=" + path, "-"} }},
	}
}

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs this configuration.
func (c Config) Bundle() editor.Package {
	return kit.Package("nix", kit.Parts{
		Languages:  []string{"nix"},
		Servers:    []*lsp.Server{c.LSP},
		Formatters: []*format.Formatter{c.Format},
	})
}
