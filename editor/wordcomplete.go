package editor

import (
	"slices"
	"unicode"
	"unicode/utf8"
)

// Word completion from the open buffers (<C-n> and <C-p> in insert
// mode), for text without a language server.

// wordScan bounds the text read for words: around the cursor in the
// current buffer, and the start of each other buffer.
const (
	wordScanNear  = 128 << 10
	wordScanOther = 32 << 10
	wordMax       = 5000
)

func isWordRune(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// words appends the words of b to out, in order, skipping seen ones and
// the word at skip.
func words(b []byte, base, skip int64, seen map[string]bool, out []string) []string {
	start := -1
	for i := 0; i <= len(b); {
		r, n := utf8.RuneError, 1
		if i < len(b) {
			r, n = utf8.DecodeRune(b[i:])
		}
		if i < len(b) && isWordRune(r) {
			if start < 0 {
				start = i
			}
		} else if start >= 0 {
			w := string(b[start:i])
			if base+int64(start) != skip && len(w) > 1 && !seen[w] {
				seen[w] = true
				out = append(out, w)
			}
			start = -1
		}
		i += n
		if len(out) >= wordMax {
			break
		}
	}
	return out
}

// completeWords opens a menu of words starting with the one before the
// cursor: the current buffer's nearest first (after the cursor first for
// <C-n>, before it for <C-p>), then other buffers'.
func completeWords(c *Context, backward bool) {
	e := c.e
	t := c.Text()
	head := c.Window().Selections()[c.Window().Primary()].Head
	start := head
	for start > 0 {
		r, n := lastRune(t, start)
		if !isWordRune(r) {
			break
		}
		start -= int64(n)
	}
	from := max(start-wordScanNear/2, 0)
	to := min(head+wordScanNear/2, t.Size())
	seen := map[string]bool{}
	before, _ := t.Bytes(from, start-from)
	after, _ := t.Bytes(head, to-head)
	// Nearest first: words before the cursor from the closest back.
	prev := words(before, from, start, map[string]bool{}, nil)
	slices.Reverse(prev)
	next := words(after, head, start, map[string]bool{}, nil)
	var list []string
	add := func(ws []string) {
		for _, w := range ws {
			if !seen[w] {
				seen[w] = true
				list = append(list, w)
			}
		}
	}
	if backward {
		add(prev)
		add(next)
	} else {
		add(next)
		add(prev)
	}
	for _, b := range e.buffers {
		if b == c.Buffer() || len(list) >= wordMax {
			continue
		}
		bt := b.Text()
		data, _ := bt.Bytes(0, min(bt.Size(), wordScanOther))
		list = words(data, 0, -1, seen, list)
	}
	prefix, _ := t.Bytes(start, head-start)
	var items []ListItem
	for _, w := range list {
		if len(w) > len(prefix) && string(prefix) == w[:len(prefix)] {
			items = append(items, ListItem{Text: w})
		}
	}
	if len(items) == 0 {
		c.Message("no completions")
		return
	}
	if backward {
		slices.Reverse(items)
	}
	c.ShowMenu(&Menu{Items: items, Start: start})
	if backward && e.menu != nil && len(e.menu.matches) > 0 {
		e.menu.sel = len(e.menu.matches) - 1
	}
}

func lastRune(t interface {
	Bytes(off, n int64) ([]byte, error)
}, off int64) (rune, int) {
	b, _ := t.Bytes(max(off-utf8.UTFMax, 0), min(off, utf8.UTFMax))
	return utf8.DecodeLastRune(b)
}

var (
	// ActionCompleteNext completes the word before the cursor from words
	// in the open buffers, nearest after the cursor first (<C-n>).
	ActionCompleteNext = &Action{Name: "complete-word", Fn: func(c *Context, _ int) { completeWords(c, false) }}
	// ActionCompletePrev does so nearest before the cursor first (<C-p>).
	ActionCompletePrev = &Action{Name: "complete-word-back", Fn: func(c *Context, _ int) { completeWords(c, true) }}
)

func installWordComplete(e *Editor, must func(error)) {
	must(e.Insert.Keys.Bind("<C-n>", ActionCompleteNext))
	must(e.Insert.Keys.Bind("<C-p>", ActionCompletePrev))
}
