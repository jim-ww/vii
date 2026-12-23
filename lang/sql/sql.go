// Package sql adds SQL with the sqls language server.
package sql

import (
	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/lang/internal/kit"
	"github.com/jim-ww/vii/lsp"
)

// Config configures the package; a nil part is turned off.
type Config struct {
	LSP *lsp.Server
}

// Defaults returns sqls from PATH.
func Defaults() Config {
	return Config{LSP: &lsp.Server{Name: "sqls", Command: []string{"sqls"}, Languages: []string{"sql"}, Roots: []string{".git"}}}
}

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs this configuration.
func (c Config) Bundle() editor.Package {
	return kit.Package("sql", kit.Parts{Languages: []string{"sql"}, Servers: []*lsp.Server{c.LSP}})
}
