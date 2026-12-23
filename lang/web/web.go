// Package web adds HTML, CSS/SCSS and JSON: the vscode language servers,
// and biome for formatting and linting.
package web

import (
	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/format"
	_ "github.com/jim-ww/vii/highlight/treesitter/grammars/css"
	_ "github.com/jim-ww/vii/highlight/treesitter/grammars/html"
	_ "github.com/jim-ww/vii/highlight/treesitter/grammars/json"
	"github.com/jim-ww/vii/lang/biome"
	"github.com/jim-ww/vii/lang/internal/kit"
	"github.com/jim-ww/vii/lint"
	"github.com/jim-ww/vii/lsp"
)

// Config configures the package; a nil part is turned off.
type Config struct {
	HTML, CSS, JSON *lsp.Server
	// Format formats CSS and JSON; HTMLFormat formats HTML (biome needs
	// html.formatter.enabled in its configuration).
	Format, HTMLFormat *format.Formatter
	// Lint lints CSS and JSON.
	Lint *lint.Linter
}

// Defaults returns vscode-langservers-extracted and biome from PATH.
func Defaults() Config { return With(biome.Defaults(), biome.Defaults()) }

// With returns the defaults with biome configured by o for CSS and JSON
// and by html for HTML.
func With(o, html biome.Options) Config {
	roots := []string{"package.json", ".git"}
	return Config{
		HTML:       &lsp.Server{Name: "html", Command: []string{"vscode-html-language-server", "--stdio"}, Languages: []string{"html"}, Roots: roots},
		CSS:        &lsp.Server{Name: "css", Command: []string{"vscode-css-language-server", "--stdio"}, Languages: []string{"css", "scss"}, Roots: roots},
		JSON:       &lsp.Server{Name: "json", Command: []string{"vscode-json-language-server", "--stdio"}, Languages: []string{"json", "jsonc"}, Roots: roots},
		Format:     o.Formatter("css", "json", "jsonc"),
		HTMLFormat: html.Formatter("html"),
		Lint:       o.Linter("css", "json", "jsonc"),
	}
}

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs this configuration.
func (c Config) Bundle() editor.Package {
	return kit.Package("web", kit.Parts{
		Languages:  []string{"html", "css", "scss", "json", "jsonc"},
		Servers:    []*lsp.Server{c.HTML, c.CSS, c.JSON},
		Formatters: []*format.Formatter{c.Format, c.HTMLFormat},
		Linters:    []*lint.Linter{c.Lint},
	})
}
