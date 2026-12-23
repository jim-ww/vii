// Package svelte adds Svelte: svelteserver, and biome for formatting.
package svelte

import (
	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/format"
	_ "github.com/jim-ww/vii/highlight/treesitter/grammars/svelte"
	"github.com/jim-ww/vii/lang/biome"
	"github.com/jim-ww/vii/lang/internal/kit"
	"github.com/jim-ww/vii/lsp"
)

// Config configures the package; a nil part is turned off.
type Config struct {
	LSP    *lsp.Server
	Format *format.Formatter
}

// Defaults returns svelteserver and biome from PATH. Biome formats Svelte
// only with html.experimentalFullSupportEnabled in its configuration.
func Defaults() Config { return With(biome.Defaults()) }

// With returns the defaults with biome configured by o.
func With(o biome.Options) Config {
	return Config{
		LSP:    &lsp.Server{Name: "svelte", Command: []string{"svelteserver", "--stdio"}, Languages: []string{"svelte"}, Roots: []string{"package.json", ".git"}},
		Format: o.Formatter("svelte"),
	}
}

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs this configuration.
func (c Config) Bundle() editor.Package {
	return kit.Package("svelte", kit.Parts{
		Languages:  []string{"svelte"},
		Servers:    []*lsp.Server{c.LSP},
		Formatters: []*format.Formatter{c.Format},
	})
}
