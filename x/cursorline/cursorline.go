// Package cursorline highlights the line of the primary cursor in the
// current window.
package cursorline

import "github.com/jim-ww/vii/editor"

// Config configures the highlight.
type Config struct {
	Style editor.Style
}

// Defaults uses a dark gray background.
func Defaults() Config { return Config{Style: editor.Style{Bg: editor.Color(236)}} }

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
			return []editor.Decoration{{Kind: editor.Line, Range: editor.Range{Start: h, End: h}, Style: cfg.Style, Priority: -100}}
		})
		return nil
	})
}
