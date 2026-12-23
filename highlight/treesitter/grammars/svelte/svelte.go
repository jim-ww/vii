//go:build cgo

package svelte

import (
	grammar "github.com/tree-sitter-grammars/tree-sitter-svelte/bindings/go"

	"github.com/jim-ww/vii/highlight/treesitter"
)

func init() {
	treesitter.Register("svelte", grammar.Language, "svelte")
}
