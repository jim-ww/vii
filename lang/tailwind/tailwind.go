// Package tailwind adds the Tailwind CSS language server (class
// completion, hover, lint) in projects that use Tailwind.
package tailwind

import (
	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/lang/internal/kit"
	"github.com/jim-ww/vii/lsp"
)

// Config configures the package.
type Config struct {
	LSP *lsp.Server
}

// Uses reports whether the project at root uses Tailwind: a
// tailwind.config file or tailwindcss in package.json.
func Uses(root string) bool {
	return lsp.FileExists(root, "tailwind.config.js", "tailwind.config.ts", "tailwind.config.cjs", "tailwind.config.mjs") ||
		lsp.FileContains(root, "package.json", "tailwindcss")
}

// Defaults returns tailwindcss-language-server from PATH, for HTML, CSS,
// JavaScript/TypeScript, Svelte and templ, started only where Uses.
func Defaults() Config {
	return Config{LSP: &lsp.Server{
		Name: "tailwind", Command: []string{"tailwindcss-language-server", "--stdio"},
		Languages:  []string{"html", "css", "scss", "typescript", "tsx", "javascript", "jsx", "svelte", "templ"},
		Roots:      []string{"tailwind.config.js", "tailwind.config.ts", "tailwind.config.cjs", "tailwind.config.mjs", "package.json", ".git"},
		When:       Uses,
		Settings:   map[string]any{"tailwindCSS": map[string]any{"includeLanguages": map[string]any{"templ": "html"}}},
		LanguageID: map[string]string{"tsx": "typescriptreact", "jsx": "javascriptreact"},
	}}
}

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs this configuration.
func (c Config) Bundle() editor.Package {
	return kit.Package("tailwind", kit.Parts{Servers: []*lsp.Server{c.LSP}})
}
