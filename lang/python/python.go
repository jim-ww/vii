// Package python adds Python: basedpyright, and ruff for formatting and
// linting.
package python

import (
	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/format"
	_ "github.com/jim-ww/vii/highlight/treesitter/grammars/python"
	"github.com/jim-ww/vii/lang/internal/kit"
	"github.com/jim-ww/vii/lint"
	"github.com/jim-ww/vii/lsp"
)

// Config configures the package; a nil part is turned off.
type Config struct {
	LSP    *lsp.Server
	Format *format.Formatter
	Lint   *lint.Linter
}

// Defaults returns basedpyright and ruff from PATH.
func Defaults() Config {
	return Config{
		LSP: &lsp.Server{
			Name: "basedpyright", Command: []string{"basedpyright-langserver", "--stdio"}, Languages: []string{"python"},
			Roots: []string{"pyproject.toml", "setup.py", "setup.cfg", "requirements.txt", ".git"},
		},
		Format: &format.Formatter{Name: "ruff", Languages: []string{"python"}, Command: func(path string) []string {
			return []string{"ruff", "format", "--stdin-filename", path, "-"}
		}},
		Lint: &lint.Linter{
			Name: "ruff", Languages: []string{"python"}, Stdin: true, OnOpen: true, OnChange: true,
			Command: func(path string) []string {
				return []string{"ruff", "check", "--output-format=concise", "--stdin-filename", path, "-"}
			},
			Parse: lint.ParseLines,
		},
	}
}

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs this configuration.
func (c Config) Bundle() editor.Package {
	return kit.Package("python", kit.Parts{
		Languages:  []string{"python"},
		Servers:    []*lsp.Server{c.LSP},
		Formatters: []*format.Formatter{c.Format},
		Linters:    []*lint.Linter{c.Lint},
	})
}
