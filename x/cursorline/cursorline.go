// Package cursorline highlights the line of the primary cursor in the
// current window.
package cursorline

import "github.com/jim-ww/vii/editor"

// Config configures the highlight.
type Config struct {
	// Style is the theme's CursorLine if empty.
	Style editor.Style
}

// Defaults uses the theme.
func Defaults() Config { return Config{} }

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs this configuration.
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("cursorline", func(e *editor.Editor) error {
		e.AddDecorator("cursorline", func(c *editor.Context, w *editor.Window, _ editor.Range) []editor.Decoration {
			if w != c.Window() {
				return nil
			}
			h := w.Selections()[w.Primary()].Head
			return []editor.Decoration{{Kind: editor.Line, Range: editor.Range{Start: h, End: h}, Style: editor.Or(cfg.Style, c.Editor().Theme.CursorLine), Priority: -100}}
		})
		return nil
	})
}
