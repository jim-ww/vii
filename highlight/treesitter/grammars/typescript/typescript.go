//go:build cgo

package typescript

import (
	grammar "github.com/tree-sitter/tree-sitter-typescript/bindings/go"

	"github.com/jim-ww/vii/highlight/treesitter"
)

func init() {
	treesitter.Register("typescript", grammar.LanguageTypescript, "typescript", "javascript")
	treesitter.Register("tsx", grammar.LanguageTSX, "typescript", "javascript", "jsx")
}
