//go:build cgo

package yaml

import (
	grammar "github.com/tree-sitter-grammars/tree-sitter-yaml/bindings/go"

	"github.com/jim-ww/vii/highlight/treesitter"
)

func init() {
	treesitter.Register("yaml", grammar.Language, "yaml")
	treesitter.Register("dockercompose", grammar.Language, "yaml")
}
