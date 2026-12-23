// Package yankflash briefly highlights yanked text.
package yankflash

import (
	"context"
	"time"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

// Config configures the flash.
type Config struct {
	// Style is the theme's Flash if empty.
	Style    editor.Style
	Duration time.Duration
}

// Defaults flashes for 150ms.
func Defaults() Config { return Config{Duration: 150 * time.Millisecond} }

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs this configuration.
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("yankflash", func(e *editor.Editor) error {
		e.Subscribe(func(c *editor.Context, ev editor.Event) {
			y, ok := ev.(editor.Yanked)
			if !ok {
				return
			}
			ds := make([]editor.Decoration, len(y.Ranges))
			for i, r := range y.Ranges {
				ds[i] = editor.Decoration{Kind: editor.Highlight, Range: r, Style: editor.Or(cfg.Style, c.Editor().Theme.Flash), Priority: 100}
			}
			b := y.Buffer
			b.SetDecorations("yankflash", ds)
			editor.Go(c, editor.TaskOptions{Name: "yank flash", Source: "yankflash", Buffer: b, Key: "yankflash"},
				func(ctx context.Context, _ text.Text) (struct{}, error) {
					select {
					case <-time.After(cfg.Duration):
					case <-ctx.Done():
					}
					return struct{}{}, ctx.Err()
				},
				func(c *editor.Context, _ struct{}, err error) {
					if err == nil {
						b.ClearDecorations("yankflash")
					}
				})
		})
		return nil
	})
}
