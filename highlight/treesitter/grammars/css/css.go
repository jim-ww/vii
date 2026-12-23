//go:build cgo

package css

import (
	grammar "github.com/tree-sitter/tree-sitter-css/bindings/go"

	"github.com/jim-ww/vii/highlight/treesitter"
)

func init() {
	treesitter.Register("css", grammar.Language, "css")
}
