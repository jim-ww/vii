// Package lua adds Lua: lua-language-server and stylua.
package lua

import (
	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/format"
	_ "github.com/jim-ww/vii/highlight/treesitter/grammars/lua"
	"github.com/jim-ww/vii/lang/internal/kit"
	"github.com/jim-ww/vii/lsp"
)

// Config configures the package; a nil part is turned off.
type Config struct {
	LSP    *lsp.Server
	Format *format.Formatter
}

// Defaults returns lua-language-server and stylua from PATH.
func Defaults() Config {
	return Config{
		LSP: &lsp.Server{Name: "lua", Command: []string{"lua-language-server"}, Languages: []string{"lua"}, Roots: []string{".luarc.json", "stylua.toml", ".stylua.toml", ".git"}},
		Format: &format.Formatter{Name: "stylua", Languages: []string{"lua"}, Command: func(path string) []string {
			return []string{"stylua", "--stdin-filepath", path, "-"}
		}},
	}
}

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs this configuration.
func (c Config) Bundle() editor.Package {
	return kit.Package("lua", kit.Parts{
		Languages:  []string{"lua"},
		Servers:    []*lsp.Server{c.LSP},
		Formatters: []*format.Formatter{c.Format},
	})
}
