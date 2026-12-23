//go:build cgo

package lua

import (
	grammar "github.com/tree-sitter-grammars/tree-sitter-lua/bindings/go"

	"github.com/jim-ww/vii/highlight/treesitter"
)

func init() {
	treesitter.Register("lua", grammar.Language, "lua")
}
