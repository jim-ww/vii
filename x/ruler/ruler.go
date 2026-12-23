// Package ruler highlights text past a column, like vim's colorcolumn
// for long lines.
package ruler

import (
	"unicode/utf8"

	"github.com/jim-ww/vii/editor"
)

// Config configures the ruler.
type Config struct {
	// Column: text from this display column on (0-based) is styled.
	Column int
	// Style is the theme's ColorColumn if empty.
	Style editor.Style
}

// Defaults marks text past 100 columns.
func Defaults() Config { return Config{Column: 100} }

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs this configuration.
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("ruler", func(e *editor.Editor) error {
		e.AddDecorator("ruler", func(c *editor.Context, w *editor.Window, visible editor.Range) []editor.Decoration {
			t := w.Buffer().Text()
			start := editor.LineStart(t, visible.Start)
			b, err := t.Bytes(start, min(visible.End, t.Size())-start)
			if err != nil {
				return nil
			}
			st := editor.Or(cfg.Style, c.Editor().Theme.ColorColumn)
			tw := w.Buffer().TabWidth()
			var out []editor.Decoration
			col, over := 0, -1
			flush := func(end int) {
				if over >= 0 {
					out = append(out, editor.Decoration{Kind: editor.Highlight, Range: editor.Range{Start: start + int64(over), End: start + int64(end)}, Style: st})
				}
				col, over = 0, -1
			}
			for i := 0; i < len(b); {
				r, n := utf8.DecodeRune(b[i:])
				switch r {
				case '\n':
					flush(i)
				case '\t':
					col += tw - col%tw
				default:
					col++
				}
				if r != '\n' && col > cfg.Column && over < 0 {
					over = i
				}
				i += n
			}
			flush(len(b))
			return out
		})
		return nil
	})
}
