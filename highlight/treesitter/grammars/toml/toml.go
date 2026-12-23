//go:build cgo

package toml

import (
	grammar "github.com/tree-sitter-grammars/tree-sitter-toml/bindings/go"

	"github.com/jim-ww/vii/highlight/treesitter"
)

func init() {
	treesitter.Register("toml", grammar.Language, "toml")
}
