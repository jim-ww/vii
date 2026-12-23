//go:build cgo

package javascript

import (
	grammar "github.com/tree-sitter/tree-sitter-javascript/bindings/go"

	"github.com/jim-ww/vii/highlight/treesitter"
)

func init() {
	treesitter.Register("javascript", grammar.Language, "javascript", "jsx")
	treesitter.Register("jsx", grammar.Language, "javascript", "jsx")
}
