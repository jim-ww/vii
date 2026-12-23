//go:build cgo

package bash

import (
	grammar "github.com/tree-sitter/tree-sitter-bash/bindings/go"

	"github.com/jim-ww/vii/highlight/treesitter"
)

func init() {
	treesitter.Register("bash", grammar.Language, "bash")
}
