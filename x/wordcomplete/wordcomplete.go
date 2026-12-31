// Package wordcomplete completes words from the open buffers while
// typing, as a source of the completion menu joined with others (lsp,
// paths).
package wordcomplete

import (
	"time"
	"unicode/utf8"

	"github.com/jim-ww/vii/editor"
)

// Source is the menu source name.
const Source = "words"

// Config configures completion.
type Config struct {
	// MinLength is how long the word typed must be for the menu.
	MinLength int
	// Delay is how long typing must pause.
	Delay time.Duration
	// Priority places the words among the menu's sources (lsp is 0).
	Priority int
}

// Defaults: after 3 characters, below the other sources.
func Defaults() Config {
	return Config{MinLength: 3, Delay: 30 * time.Millisecond, Priority: 20}
}

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs this configuration.
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("wordcomplete", func(e *editor.Editor) error {
		e.Subscribe(func(c *editor.Context, ev editor.Event) {
			ch, ok := ev.(editor.BufferChanged)
			if !ok {
				return
			}
			typed, ok := ch.Typed(c)
			if !ok || typed < utf8.RuneSelf && !editor.IsWordRune(rune(typed)) {
				return
			}
			if c.MenuShows(Source) || c.MenuShows("") {
				return // the open menu filters as you type
			}
			b := ch.Buffer
			c.Debounce("wordcomplete", cfg.Delay, func(c *editor.Context) {
				if c.InInsert() && c.Buffer() == b {
					cfg.complete(c)
				}
			})
		})
		return nil
	})
}

func (cfg Config) complete(c *editor.Context) {
	t := c.Text()
	head := c.Window().Head()
	from := editor.WordBefore(t, head)
	b, _ := t.Bytes(from, head-from)
	prefix := string(b)
	if utf8.RuneCountInString(prefix) < max(cfg.MinLength, 1) {
		return
	}
	start, words := editor.Words(c, true)
	items := make([]editor.ListItem, 0, len(words))
	for _, w := range words {
		if w != prefix {
			items = append(items, editor.ListItem{Text: w, Detail: "word"})
		}
	}
	if len(items) > 0 {
		c.ShowMenu(&editor.Menu{Items: items, Source: Source, Priority: cfg.Priority, Start: start})
	}
}
