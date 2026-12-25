// Package tailwind adds the Tailwind CSS language server (class
// completion, hover, lint) and class sorting on format in projects that
// use Tailwind.
package tailwind

import (
	"path/filepath"
	"slices"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/format"
	"github.com/jim-ww/vii/internal/findup"
	"github.com/jim-ww/vii/lang/biome"
	"github.com/jim-ww/vii/lang/internal/kit"
	"github.com/jim-ww/vii/lsp"
)

// Config configures the package.
type Config struct {
	LSP *lsp.Server
	// Sort sorts classes when formatting; nil to keep their order.
	Sort *format.Formatter
}

// Uses reports whether the project at root uses Tailwind: a
// tailwind.config file or tailwindcss in package.json.
func Uses(root string) bool {
	return lsp.FileExists(root, configs...) ||
		lsp.FileContains(root, "package.json", "tailwindcss")
}

var configs = []string{"tailwind.config.js", "tailwind.config.ts", "tailwind.config.cjs", "tailwind.config.mjs"}

// Defaults returns tailwindcss-language-server from PATH, for HTML, CSS,
// JavaScript/TypeScript, Svelte and templ, started only where Uses, and
// biome from PATH sorting classes in HTML and JSX where Uses.
func Defaults() Config {
	return With(biome.Defaults())
}

// With is Defaults sorting classes with o.
func With(o biome.Options) Config {
	sort := o.ClassSorter("html", "jsx", "tsx")
	sort.When = func(path string) bool {
		root, ok := findup.Dir(filepath.Dir(path), slices.Concat(configs, []string{"package.json"})...)
		return ok && Uses(root)
	}
	return Config{
		LSP: &lsp.Server{
			Name: "tailwind", Command: []string{"tailwindcss-language-server", "--stdio"},
			Languages: []string{"html", "css", "scss", "typescript", "tsx", "javascript", "jsx", "svelte", "templ"},
			Roots:     slices.Concat(configs, []string{"package.json", ".git"}),
			When:      Uses,
			Settings:  map[string]any{"tailwindCSS": map[string]any{"includeLanguages": map[string]any{"templ": "html"}}},
		},
		Sort: sort,
	}
}

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs this configuration.
func (c Config) Bundle() editor.Package {
	return kit.Package("tailwind", kit.Parts{Servers: []*lsp.Server{c.LSP}, Formatters: []*format.Formatter{c.Sort}})
}
