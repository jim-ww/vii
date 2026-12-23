//go:build cgo

package golang

import (
	grammar "github.com/tree-sitter/tree-sitter-go/bindings/go"

	"github.com/jim-ww/vii/highlight/treesitter"
)

func init() {
	treesitter.Register("go", grammar.Language, "go")
}
