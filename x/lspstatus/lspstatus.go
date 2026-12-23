// Package lspstatus shows the language servers of the current buffer in
// the status line, after the file name. Install it after setting
// Editor.StatusLine.
package lspstatus

import (
	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/lsp"
)

// Bundle installs the status.
func Bundle() editor.Package {
	return editor.PackageFunc("lspstatus", func(e *editor.Editor) error {
		bar := e.StatusLine
		if bar == nil {
			bar = editor.DefaultStatusLine
		}
		l := lsp.Of(e)
		e.StatusLine = func(c *editor.Context, w *editor.Window, width int) []editor.Span {
			spans := bar(c, w, width)
			if s := l.Status(w.Buffer()); s != "" && len(spans) > 1 {
				spans = append(spans[:1:1], append([]editor.Span{{Text: " » " + s}}, spans[1:]...)...)
			}
			return spans
		}
		return nil
	})
}
