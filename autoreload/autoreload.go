// Package autoreload reloads buffers whose files other programs changed:
// when the terminal regains focus, after interactive programs, and every
// Interval. A buffer with unsaved changes is left alone, with a message.
package autoreload

import (
	"context"
	"time"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

// Config configures reloading.
type Config struct {
	// Interval between checks; 0 checks only on focus.
	Interval time.Duration
}

// Defaults checks every 2 seconds.
func Defaults() Config { return Config{Interval: 2 * time.Second} }

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs this configuration.
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("autoreload", func(e *editor.Editor) error {
		warned := map[*editor.Buffer]bool{}
		e.Subscribe(func(c *editor.Context, ev editor.Event) {
			switch ev := ev.(type) {
			case editor.FocusGained:
				Check(c, warned)
			case editor.BufferClosed:
				delete(warned, ev.Buffer)
			}
		})
		if cfg.Interval > 0 {
			var tick func(c *editor.Context)
			tick = func(c *editor.Context) {
				editor.Go(c, editor.TaskOptions{Name: "autoreload", Source: "autoreload", Key: "autoreload"},
					func(ctx context.Context, _ text.Text) (struct{}, error) {
						select {
						case <-time.After(cfg.Interval):
						case <-ctx.Done():
						}
						return struct{}{}, ctx.Err()
					},
					func(c *editor.Context, _ struct{}, err error) {
						if err != nil {
							return
						}
						Check(c, warned)
						tick(c)
					})
			}
			tick(e.Context())
		}
		return nil
	})
}

// Check reloads changed buffers; warned remembers buffers already
// reported as changed with unsaved changes.
func Check(c *editor.Context, warned map[*editor.Buffer]bool) {
	e := c.Editor()
	for _, b := range e.Buffers() {
		if !b.ChangedOnDisk(e.FS) {
			continue
		}
		if b.Modified() {
			if !warned[b] {
				warned[b] = true
				c.Message("%s changed on disk; the buffer has unsaved changes", b.DisplayName())
			}
			continue
		}
		// Cursors keep their line and column.
		type pos struct{ line, col int64 }
		saved := map[*editor.Window][]pos{}
		for _, w := range e.Windows() {
			if w.Buffer() != b {
				continue
			}
			t := b.Text()
			for _, s := range w.Selections() {
				l, _ := t.LineOf(s.Head)
				st, _ := t.LineStart(l)
				saved[w] = append(saved[w], pos{l, s.Head - st})
			}
		}
		if err := b.Reload(e.FS); err != nil {
			c.Message("reload %s: %v", b.DisplayName(), err)
			continue
		}
		delete(warned, b)
		t := b.Text()
		for w, ps := range saved {
			sels := make([]editor.Selection, len(ps))
			for i, p := range ps {
				st, err := t.LineStart(p.line)
				if err != nil {
					st = editor.LineStart(t, t.Size())
				}
				sels[i] = editor.Cursor(min(st+p.col, editor.LineEnd(t, st)))
			}
			w.SetSelections(sels, min(w.Primary(), len(sels)-1))
		}
	}
}
