//go:build cgo

package python

import (
	grammar "github.com/tree-sitter/tree-sitter-python/bindings/go"

	"github.com/jim-ww/vii/highlight/treesitter"
)

func init() {
	treesitter.Register("python", grammar.Language, "python")
}
