//go:build cgo

package html

import (
	grammar "github.com/tree-sitter/tree-sitter-html/bindings/go"

	"github.com/jim-ww/vii/highlight/treesitter"
)

func init() {
	treesitter.Register("html", grammar.Language, "html")
}
