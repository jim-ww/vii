//go:build cgo

package treesitter

import (
	"context"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

// FoldQuery reports whether lang has a fold query, and its error.
func FoldQuery(lang string) (bool, error) {
	g := foldsFor(lang)
	return g.query != nil, g.err
}

// FindFolds returns the folds of src in lang.
func FindFolds(lang, src string) ([]editor.LineRange, error) {
	return findFolds(context.Background(), foldsFor(lang), text.FromBytes([]byte(src)))
}
