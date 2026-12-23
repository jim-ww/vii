//go:build cgo

package json

import (
	grammar "github.com/tree-sitter/tree-sitter-json/bindings/go"

	"github.com/jim-ww/vii/highlight/treesitter"
)

func init() {
	treesitter.Register("json", grammar.Language, "json")
	treesitter.Register("jsonc", grammar.Language, "json")
}
