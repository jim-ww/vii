package editor

import (
	"slices"
	"strings"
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

// asciiWord is IsWordRune for ASCII.
var asciiWord = func() (t [utf8.RuneSelf]bool) {
	for i := range t {
		t[i] = IsWordRune(rune(i))
	}
	return
}()

// words appends the words of b to out, in order, skipping seen ones and
// the word at skip.
func words(b []byte, base, skip int64, seen map[string]bool, out []string) []string {
	start := -1
	for i := 0; i <= len(b); {
		word, n := false, 1
		switch {
		case i == len(b):
		case b[i] < utf8.RuneSelf:
			word = asciiWord[b[i]]
		default:
			var r rune
			r, n = utf8.DecodeRune(b[i:])
			word = IsWordRune(r)
		}
		if word {
			if start < 0 {
				start = i
			}
		} else if start >= 0 {
			if w := b[start:i]; base+int64(start) != skip && len(w) > 1 && !seen[string(w)] {
				s := string(w)
				seen[s] = true
				out = append(out, s)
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

// Words returns where the word before the cursor starts, and the words
// of the open buffers but that one: the current buffer's nearest first
// (after the cursor first, or before it if backward), then other
// buffers'. The scan is bounded, for completion while typing.
func Words(c *Context, backward bool) (int64, []string) {
	e := c.e
	t := c.Text()
	head := c.Window().Head()
	start := head
	for start > 0 {
		r, n := lastRune(t, start)
		if !IsWordRune(r) {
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
	return start, list
}

// completeWords opens a menu of words starting with the one before the
// cursor (Words).
func completeWords(c *Context, backward bool) {
	t := c.Text()
	head := c.Window().Head()
	start, list := Words(c, backward)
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
	if e := c.e; backward && e.menu != nil && len(e.menu.matches) > 0 {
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

// completeLines opens a menu of lines from the open buffers starting
// with the current line's text before the cursor, ignoring indentation
// (<C-x><C-l>).
func completeLines(c *Context) {
	e := c.e
	t := c.Text()
	head := c.Window().Head()
	start := firstNonBlank(t, head)
	if start > head {
		start = head
	}
	prefix, _ := t.Bytes(start, head-start)
	seen := map[string]bool{}
	var items []ListItem
	add := func(data []byte, skip int) {
		for i, l := range strings.Split(string(data), "\n") {
			if i == skip {
				continue
			}
			l = strings.TrimRight(strings.TrimLeft(l, " \t"), "\r")
			if len(l) > len(prefix) && strings.HasPrefix(l, string(prefix)) && !seen[l] && len(items) < wordMax {
				seen[l] = true
				items = append(items, ListItem{Text: l})
			}
		}
	}
	from := lineStart(t, max(head-wordScanNear/2, 0))
	to := lineEnd(t, min(head+wordScanNear/2, t.Size()))
	data, _ := t.Bytes(from, to-from)
	cur, _ := t.LineOf(head)
	first, _ := t.LineOf(from)
	add(data, int(cur-first))
	for _, b := range e.buffers {
		if b == c.Buffer() {
			continue
		}
		bt := b.Text()
		data, _ := bt.Bytes(0, min(bt.Size(), wordScanOther))
		add(data, -1)
	}
	if len(items) == 0 {
		c.Message("no completions")
		return
	}
	c.ShowMenu(&Menu{Items: items, Start: start})
}

// completeFileNames opens a menu of file names completing the one
// before the cursor (<C-x><C-f>).
func completeFileNames(c *Context) {
	t := c.Text()
	head := c.Window().Head()
	start := head
	for start > lineStart(t, head) {
		r, n := lastRune(t, start)
		if !IsFileRune(r) || r == ':' {
			break
		}
		start -= int64(n)
	}
	prefix, _ := t.Bytes(start, head-start)
	var items []ListItem
	for _, f := range CompleteFiles(c, string(prefix)) {
		items = append(items, ListItem{Text: f})
	}
	if len(items) == 0 {
		c.Message("no completions")
		return
	}
	c.ShowMenu(&Menu{Items: items, Start: start})
}

var (
	// ActionCompleteLine completes the line from other lines (<C-x><C-l>).
	ActionCompleteLine = &Action{Name: "complete-line", Fn: func(c *Context, _ int) { completeLines(c) }}
	// ActionCompleteFile completes the file name before the cursor
	// (<C-x><C-f>).
	ActionCompleteFile = &Action{Name: "complete-file", Fn: func(c *Context, _ int) { completeFileNames(c) }}
)

func installWordComplete(e *Editor, must func(error)) {
	must(e.Insert.Keys.Bind("<C-n>", ActionCompleteNext))
	must(e.Insert.Keys.Bind("<C-p>", ActionCompletePrev))
	must(e.Insert.Keys.Bind("<C-x><C-n>", ActionCompleteNext))
	must(e.Insert.Keys.Bind("<C-x><C-p>", ActionCompletePrev))
	must(e.Insert.Keys.Bind("<C-x><C-l>", ActionCompleteLine))
	must(e.Insert.Keys.Bind("<C-x><C-f>", ActionCompleteFile))
}

// IsFileRune reports whether r can be part of a file name.
func IsFileRune(r rune) bool {
	return r == '/' || r == '.' || r == '_' || r == '-' || r == '~' || r == '+' || r == ':' || r == '@' ||
		'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' || r > 127
}
