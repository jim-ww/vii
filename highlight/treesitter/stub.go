//go:build !cgo

// Package treesitter is a highlighting engine using tree-sitter parsers
// (cgo). Built without cgo, it supports no languages, so a Chain falls
// through to the next engine.
package treesitter

import (
	"context"
	"errors"
	"unsafe"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/fold"
	"github.com/jim-ww/vii/highlight"
)

// Folds adds a "treesitter" fold source that leaves every buffer to
// indent folds: without cgo there are no parsers.
func Folds() editor.Package {
	return editor.PackageFunc("treesitter-folds", func(e *editor.Editor) error {
		fold.AddSource(e, "treesitter", func(_ *editor.Context, _ *editor.Buffer, done func([]editor.LineRange, bool)) { done(nil, false) })
		return nil
	})
}

// Register does nothing without cgo.
func Register(string, func() unsafe.Pointer, ...string) {}

// Languages returns nothing without cgo.
func Languages() []string { return nil }

// Engine is unavailable without cgo.
type Engine struct{}

// New returns an engine that supports nothing.
func New() *Engine { return &Engine{} }

func (*Engine) Name() string         { return "tree-sitter (unavailable)" }
func (*Engine) Supports(string) bool { return false }
func (*Engine) Highlight(context.Context, string, []byte) ([]highlight.Span, error) {
	return nil, errors.New("tree-sitter needs cgo")
}
