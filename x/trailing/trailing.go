// Package trailing marks trailing whitespace, except where the cursor is
// typing.
package trailing

import (
	"github.com/jim-ww/vii/editor"
)

// Config configures the marks.
type Config struct {
	// Style is the theme's Whitespace if empty.
	Style editor.Style
}

// Defaults uses the theme.
func Defaults() Config { return Config{} }

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs this configuration.
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("trailing", func(e *editor.Editor) error {
		e.AddDecorator("trailing", func(c *editor.Context, w *editor.Window, visible editor.Range) []editor.Decoration {
			t := w.Buffer().Text()
			b, err := t.Bytes(visible.Start, min(visible.End, t.Size())-visible.Start)
			if err != nil {
				return nil
			}
			cursor := int64(-1)
			if w == c.Window() && c.Editor().Mode() == c.Editor().Insert {
				cursor = w.Selections()[w.Primary()].Head
			}
			st := editor.Or(cfg.Style, c.Editor().Theme.Whitespace)
			var out []editor.Decoration
			mark := func(end int) {
				start := end
				for start > 0 && (b[start-1] == ' ' || b[start-1] == '\t') {
					start--
				}
				if start == end {
					return
				}
				s, e := visible.Start+int64(start), visible.Start+int64(end)
				if cursor >= s && cursor <= e {
					return
				}
				out = append(out, editor.Decoration{Kind: editor.Highlight, Range: editor.Range{Start: s, End: e}, Style: st})
			}
			for i, ch := range b {
				if ch == '\n' {
					end := i
					if end > 0 && b[end-1] == '\r' {
						end--
					}
					mark(end)
				}
			}
			if visible.End >= t.Size() {
				mark(len(b))
			}
			return out
		})
		return nil
	})
}
