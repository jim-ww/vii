// Package readline adds readline-style word keys to insert mode: <M-b>
// and <M-f> (also <C-Left>/<C-Right>, <M-Left>/<M-Right>) move by word,
// <M-BS> deletes the word before the cursor.
package readline

import (
	"unicode"
	"unicode/utf8"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

// Bundle installs the keys.
func Bundle() editor.Package {
	return editor.PackageFunc("readline", func(e *editor.Editor) error {
		back := &editor.Action{Name: "word-back", Fn: func(c *editor.Context, _ int) { move(c, wordBack) }}
		fwd := &editor.Action{Name: "word-forward", Fn: func(c *editor.Context, _ int) { move(c, wordForward) }}
		for keys, a := range map[string]*editor.Action{
			"<M-b>": back, "<C-Left>": back, "<M-Left>": back,
			"<M-f>": fwd, "<C-Right>": fwd, "<M-Right>": fwd,
			"<M-BS>": editor.ActionInsertDeleteWord,
		} {
			if err := e.Insert.Keys.Bind(keys, a); err != nil {
				return err
			}
		}
		return nil
	})
}

type class int

const (
	space class = iota
	word
	punct
)

func classOf(r rune) class {
	switch {
	case unicode.IsSpace(r):
		return space
	case r == '_' || r >= utf8.RuneSelf || unicode.IsLetter(r) || unicode.IsDigit(r):
		return word
	}
	return punct
}

func runeAt(t text.Text, off int64) (rune, int) {
	var b [4]byte
	n, _ := t.ReadAt(b[:min(int64(4), t.Size()-off)], off)
	return utf8.DecodeRune(b[:n])
}

func runeBefore(t text.Text, off int64) (rune, int) {
	start := max(off-4, 0)
	b, _ := t.Bytes(start, off-start)
	return utf8.DecodeLastRune(b)
}

// wordForward skips the run of the class at off, then spaces.
func wordForward(t text.Text, off int64) int64 {
	if off >= t.Size() {
		return off
	}
	r, _ := runeAt(t, off)
	cls := classOf(r)
	for off < t.Size() {
		r, n := runeAt(t, off)
		if classOf(r) != cls {
			break
		}
		off += int64(n)
	}
	for off < t.Size() {
		r, n := runeAt(t, off)
		if classOf(r) != space || r == '\n' {
			break
		}
		off += int64(n)
	}
	return off
}

// wordBack skips spaces before off, then the run of one class.
func wordBack(t text.Text, off int64) int64 {
	for off > 0 {
		r, n := runeBefore(t, off)
		if classOf(r) != space {
			break
		}
		off -= int64(n)
	}
	if off == 0 {
		return 0
	}
	r, _ := runeBefore(t, off)
	cls := classOf(r)
	for off > 0 {
		r, n := runeBefore(t, off)
		if classOf(r) != cls {
			break
		}
		off -= int64(n)
	}
	return off
}

func move(c *editor.Context, f func(text.Text, int64) int64) {
	t := c.Text()
	sels := c.Window().Selections()
	out := make([]editor.Selection, len(sels))
	for i, s := range sels {
		out[i] = editor.Cursor(f(t, s.Head))
	}
	c.Window().SetSelections(out, c.Window().Primary())
}
