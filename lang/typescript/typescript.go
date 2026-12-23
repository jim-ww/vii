// Package typescript adds TypeScript and JavaScript (with JSX):
// typescript-language-server, and biome for formatting and linting.
package typescript

import (
	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/format"
	_ "github.com/jim-ww/vii/highlight/treesitter/grammars/javascript"
	_ "github.com/jim-ww/vii/highlight/treesitter/grammars/typescript"
	"github.com/jim-ww/vii/lang/biome"
	"github.com/jim-ww/vii/lang/internal/kit"
	"github.com/jim-ww/vii/lint"
	"github.com/jim-ww/vii/lsp"
)

// Languages served.
var Languages = []string{"typescript", "tsx", "javascript", "jsx"}

// Config configures the package; a nil part is turned off.
type Config struct {
	LSP    *lsp.Server
	Format *format.Formatter
	Lint   *lint.Linter
}

// Defaults returns typescript-language-server and biome from PATH.
func Defaults() Config { return With(biome.Defaults()) }

// With returns the defaults with biome configured by o.
func With(o biome.Options) Config {
	return Config{
		LSP: &lsp.Server{
			Name: "typescript", Command: []string{"typescript-language-server", "--stdio"}, Languages: Languages,
			Roots:      []string{"tsconfig.json", "jsconfig.json", "package.json", ".git"},
			LanguageID: map[string]string{"tsx": "typescriptreact", "jsx": "javascriptreact"},
		},
		Format: o.Formatter(Languages...),
		Lint:   o.Linter(Languages...),
	}
}

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs this configuration.
func (c Config) Bundle() editor.Package {
	return kit.Package("typescript", kit.Parts{
		Languages:  Languages,
		Servers:    []*lsp.Server{c.LSP},
		Formatters: []*format.Formatter{c.Format},
		Linters:    []*lint.Linter{c.Lint},
	})
}
