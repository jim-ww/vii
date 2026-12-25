// Package wordcomplete completes words from the open buffers while
// typing, as a source of the completion menu joined with others (lsp,
// paths).
package wordcomplete

import (
	"time"
	"unicode"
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
			if !ok || ch.Buffer != c.Buffer() || !c.InInsert() || len(ch.Edits) != 1 || ch.Edits[0].Ins != 1 || ch.Edits[0].Del != 0 {
				return
			}
			typed, _ := ch.New.Bytes(ch.Edits[0].Off, 1)
			if r := rune(typed[0]); r < utf8.RuneSelf && r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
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
	head := c.Window().Selections()[c.Window().Primary()].Head
	start, words := editor.Words(c, true)
	b, _ := t.Bytes(start, head-start)
	prefix := string(b)
	if utf8.RuneCountInString(prefix) < max(cfg.MinLength, 1) {
		return
	}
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
