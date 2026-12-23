// Package statusline is a status line showing, left to right: the mode
// (not in normal mode), the file and whether it is modified, the language
// servers and diagnostic counts; on the right the pending keys, the
// selection count, and the position as a percentage, line and column.
package statusline

import (
	"fmt"
	"strings"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/lsp"
)

// Config configures the status line.
type Config struct {
	// Separator goes between the parts on the left.
	Separator string
	// NormalMode shows NORMAL too.
	NormalMode bool
}

// Defaults separates parts with " » " and hides the normal mode.
func Defaults() Config { return Config{Separator: " » "} }

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs this configuration.
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("statusline", func(e *editor.Editor) error {
		e.StatusLine = func(c *editor.Context, w *editor.Window, _ int) []editor.Span {
			return cfg.line(c, w)
		}
		return nil
	})
}

func (cfg Config) line(c *editor.Context, w *editor.Window) []editor.Span {
	e := c.Editor()
	b := w.Buffer()
	current := w == c.Window()
	var parts []string
	if current && (cfg.NormalMode || e.Mode() != e.Normal) {
		mode := e.Mode().Name
		if r := e.Recording(); r != 0 {
			mode += " @" + string(r)
		}
		parts = append(parts, mode)
	} else if r := e.Recording(); current && r != 0 {
		parts = append(parts, "@"+string(r))
	}
	name := b.DisplayName()
	if b.Modified() {
		name += " [+]"
	}
	parts = append(parts, name)
	if l := lsp.Get(e); l != nil {
		if names := l.Servers(b); len(names) > 0 {
			parts = append(parts, "["+strings.Join(names, "+")+"]")
		}
	}
	counts := b.DiagnosticCounts()
	var diag []string
	if n := counts[editor.SeverityError]; n > 0 {
		diag = append(diag, fmt.Sprintf("E:%d", n))
	}
	if n := counts[editor.SeverityWarning]; n > 0 {
		diag = append(diag, fmt.Sprintf("W:%d", n))
	}
	if len(diag) > 0 {
		parts = append(parts, strings.Join(diag, " "))
	}

	t := b.Text()
	sels := w.Selections()
	head := sels[w.Primary()].Head
	line, _ := t.LineOf(head)
	right := ""
	if current {
		if p := e.PendingKeys(); p != "" {
			right += p + "  "
		}
	}
	if len(sels) > 1 {
		right += fmt.Sprintf("%d/%d  ", w.Primary()+1, len(sels))
	}
	pct := 100
	if t.Size() > 0 {
		pct = int((head*100 + t.Size() - 1) / t.Size())
	}
	right += fmt.Sprintf("%d%% « %d, %d ", pct, line+1, editor.Column(t, head, b.TabWidth())+1)
	return []editor.Span{{Text: " " + strings.Join(parts, cfg.Separator)}, {Text: right, Right: true}}
}
