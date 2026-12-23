// Package pairs closes brackets and quotes as you type: the closing
// character is inserted too, typed over when you reach it, deleted with
// its opener by backspace, and Enter between braces opens an indented
// block.
package pairs

import (
	"strings"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

// Pairs maps openers to closers.
var Pairs = map[rune]rune{'(': ')', '[': ']', '{': '}', '"': '"', '\'': '\'', '`': '`'}

// Bundle installs the insert-mode keys.
func Bundle() editor.Package {
	return editor.PackageFunc("pairs", func(e *editor.Editor) error {
		closers := map[rune]bool{}
		for open, close := range Pairs {
			closers[close] = true
			if err := bindRune(e, open, func(c *editor.Context) { typeOpen(c, open, close) }); err != nil {
				return err
			}
		}
		for close := range closers {
			if _, isOpen := Pairs[close]; isOpen {
				continue // quotes are handled as openers
			}
			if err := bindRune(e, close, func(c *editor.Context) { typeClose(c, close) }); err != nil {
				return err
			}
		}
		if err := e.Insert.Keys.Bind("<BS>", &editor.Action{Name: "pairs-backspace", Fn: backspace}); err != nil {
			return err
		}
		return e.Insert.Keys.Bind("<CR>", &editor.Action{Name: "pairs-newline", Fn: newline})
	})
}

func bindRune(e *editor.Editor, r rune, fn func(*editor.Context)) error {
	keys := string(r)
	if r == '<' {
		keys = "<lt>"
	}
	return e.Insert.Keys.Bind(keys, &editor.Action{Name: "pairs", Fn: func(c *editor.Context, _ int) { fn(c) }})
}

func runeAt(t text.Text, off int64) rune {
	var b [4]byte
	n, _ := t.ReadAt(b[:], off)
	if n == 0 {
		return 0
	}
	return []rune(string(b[:n]))[0]
}

func runeBefore(t text.Text, off int64) rune {
	if off == 0 {
		return 0
	}
	start := max(off-4, 0)
	b, _ := t.Bytes(start, off-start)
	r := []rune(string(b))
	if len(r) == 0 {
		return 0
	}
	return r[len(r)-1]
}

func isWord(r rune) bool {
	return r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r > 127
}

// edit applies one change per cursor: insert ins at the cursor (after
// deleting del bytes before it and skip bytes after), and puts the
// cursor move bytes into the inserted text.
type edit struct {
	before, after int64
	ins           string
	cursor        int
}

func apply(c *editor.Context, f func(t text.Text, head int64) edit) {
	b := c.Buffer()
	t := b.Text()
	sels := c.Window().Selections()
	cs := make([]editor.Change, len(sels))
	pos := make([]int64, len(sels))
	var shift int64
	for i, s := range sels {
		e := f(t, s.Head)
		start := s.Head - e.before
		cs[i] = editor.Change{Off: start, Del: e.before + e.after, Ins: []byte(e.ins)}
		pos[i] = start + int64(e.cursor) + shift
		shift += int64(len(e.ins)) - e.before - e.after
	}
	b.ReplaceMany(cs)
	out := make([]editor.Selection, len(pos))
	for i, p := range pos {
		out[i] = editor.Cursor(p)
	}
	c.Window().SetSelections(out, c.Window().Primary())
}

func typeOpen(c *editor.Context, open, close rune) {
	apply(c, func(t text.Text, head int64) edit {
		next, prev := runeAt(t, head), runeBefore(t, head)
		o := string(open)
		switch {
		case open == close && next == close:
			return edit{after: int64(len(o)), ins: o, cursor: len(o)} // type over the closing quote
		case open == close && (isWord(prev) || isWord(next)):
			return edit{ins: o, cursor: len(o)} // an apostrophe, or quoting a word
		case open != close && isWord(next):
			return edit{ins: o, cursor: len(o)}
		}
		return edit{ins: o + string(close), cursor: len(o)}
	})
}

func typeClose(c *editor.Context, close rune) {
	apply(c, func(t text.Text, head int64) edit {
		s := string(close)
		if runeAt(t, head) == close {
			return edit{after: int64(len(s)), ins: s, cursor: len(s)}
		}
		return edit{ins: s, cursor: len(s)}
	})
}

func backspace(c *editor.Context, n int) {
	t := c.Text()
	for _, s := range c.Window().Selections() {
		prev := runeBefore(t, s.Head)
		if close, ok := Pairs[prev]; !ok || runeAt(t, s.Head) != close {
			editor.ActionInsertBackspace.Fn(c, n)
			return
		}
	}
	apply(c, func(t text.Text, head int64) edit {
		return edit{before: int64(len(string(runeBefore(t, head)))), after: int64(len(string(runeAt(t, head))))}
	})
}

func newline(c *editor.Context, n int) {
	t := c.Text()
	for _, s := range c.Window().Selections() {
		prev := runeBefore(t, s.Head)
		if close, ok := Pairs[prev]; !ok || prev == close || runeAt(t, s.Head) != close {
			editor.ActionInsertNewline.Fn(c, n)
			return
		}
	}
	unit := c.Buffer().Indent
	if unit == "" {
		unit = "\t"
	}
	apply(c, func(t text.Text, head int64) edit {
		ls := editor.LineStart(t, head)
		line, _ := t.Bytes(ls, head-ls)
		ind := line[:len(line)-len(strings.TrimLeft(string(line), " \t"))]
		inner := "\n" + string(ind) + unit
		return edit{ins: inner + "\n" + string(ind), cursor: len(inner)}
	})
}
