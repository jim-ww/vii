// Package golang adds Go: gopls (formatting with gofumpt and organizing
// imports on save, staticcheck, inlay hints) and golangci-lint.
package golang

import (
	"github.com/jim-ww/vii/editor"
	_ "github.com/jim-ww/vii/highlight/treesitter/grammars/golang"
	"github.com/jim-ww/vii/lang/internal/kit"
	"github.com/jim-ww/vii/lint"
	"github.com/jim-ww/vii/lsp"
)

// Config configures the package; a nil part is turned off.
type Config struct {
	LSP  *lsp.Server
	Lint *lint.Linter
}

// Defaults returns gopls and golangci-lint from PATH.
func Defaults() Config {
	return Config{
		LSP: &lsp.Server{
			Name: "gopls", Command: []string{"gopls", "-remote=auto"}, Languages: []string{"go", "gomod"},
			Roots: []string{"go.work", "go.mod", ".git"}, FormatOnSave: true, OrganizeImports: true,
			Settings: map[string]any{"gopls": map[string]any{
				"gofumpt":     true,
				"staticcheck": true,
				"hints": map[string]any{
					"parameterNames": true, "assignVariableTypes": true, "compositeLiteralFields": true,
					"constantValues": true, "functionTypeParameters": true, "rangeVariableTypes": true,
				},
			}},
		},
		Lint: &lint.Linter{
			Name: "golangci-lint", Languages: []string{"go"}, OnOpen: true, OnSave: true,
			Command: func(string) []string {
				return []string{"golangci-lint", "run", "--output.json.path=stdout", "--output.text.path=", "--show-stats=false", "."}
			},
			Parse: lint.ParseGolangci,
		},
	}
}

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs this configuration.
func (c Config) Bundle() editor.Package {
	return kit.Package("golang", kit.Parts{
		Languages: []string{"go", "gomod", "gosum"},
		Servers:   []*lsp.Server{c.LSP},
		Linters:   []*lint.Linter{c.Lint},
	})
}
