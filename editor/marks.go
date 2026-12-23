package editor

import (
	"github.com/jim-ww/vii/text"
)

// Named marks and the jumplist.
//
// Marks a–z belong to a buffer. Special marks: ` and ' (position before
// the last jump), . (last change), < and > (last visual selection).

// setMark sets a named mark at off.
func (b *Buffer) setMark(name rune, off int64) {
	if b.named == nil {
		b.named = make(map[rune]text.Mark)
	}
	if m, ok := b.named[name]; ok {
		b.marks.Set(m, off)
		return
	}
	b.named[name] = b.marks.Add(off, text.Right)
}

// mark returns a named mark's position.
func (b *Buffer) mark(name rune) (int64, bool) {
	if name == '\'' {
		name = '`'
	}
	m, ok := b.named[name]
	if !ok {
		return 0, false
	}
	return b.marks.Get(m)
}

func validMark(r rune) bool {
	return 'a' <= r && r <= 'z' || r == '`' || r == '\'' || r == '.' || r == '<' || r == '>' || r == '^'
}

// jump is a jumplist entry.
type jump struct {
	buf  *Buffer
	mark text.Mark
}

// maxJumps bounds the jumplist.
const maxJumps = 100

// pushJump records off as a position jumped away from. An existing entry
// on the same line is replaced, so the list has one entry per line.
func (w *Window) pushJump(off int64) {
	t := w.buf.Text()
	line, _ := t.LineOf(off)
	// Entries after the current position are dropped, like a browser's
	// forward history.
	for _, j := range w.jumps[w.jumpIdx:] {
		j.buf.marks.Remove(j.mark)
	}
	w.jumps = w.jumps[:w.jumpIdx]
	kept := w.jumps[:0]
	for _, j := range w.jumps {
		if p, ok := j.buf.marks.Get(j.mark); ok && j.buf == w.buf {
			if l, _ := t.LineOf(p); l == line {
				j.buf.marks.Remove(j.mark)
				continue
			}
		}
		kept = append(kept, j)
	}
	w.jumps = append(kept, jump{w.buf, w.buf.marks.Add(off, text.Right)})
	if len(w.jumps) > maxJumps {
		w.jumps[0].buf.marks.Remove(w.jumps[0].mark)
		w.jumps = w.jumps[1:]
	}
	w.jumpIdx = len(w.jumps)
	w.buf.setMark('`', off)
}

// jumpBy moves n entries through the jumplist (back if negative).
func (w *Window) jumpBy(n int) bool {
	head := w.Selections()[w.primary].Head
	if w.jumpIdx == len(w.jumps) && n < 0 {
		// Leaving the newest position: remember it for <C-i>.
		w.pushJump(head)
		w.jumpIdx = len(w.jumps) - 1
	}
	i := w.jumpIdx + n
	if i < 0 || i >= len(w.jumps) {
		return false
	}
	j := w.jumps[i]
	off, ok := j.buf.marks.Get(j.mark)
	if !ok || j.buf != w.buf {
		return false
	}
	w.jumpIdx = i
	w.buf.setMark('`', head)
	w.SetSelections([]Selection{Cursor(off)}, 0)
	return true
}

var (
	// ActionSetMark sets mark {a-z} at the primary cursor.
	ActionSetMark = &Action{Name: "set-mark", Arg: true, NoRepeat: true, Fn: func(c *Context, _ int) {
		r := c.Arg()
		if !('a' <= r && r <= 'z') {
			c.Message("invalid mark %c", r)
			return
		}
		w := c.Window()
		c.Buffer().setMark(r, w.Selections()[w.primary].Head)
	}}
	MotionMark     = markMotion("goto-mark", false)
	MotionMarkLine = markMotion("goto-mark-line", true)

	ActionJumpBack = &Action{Name: "jump-back", NoRepeat: true, Fn: func(c *Context, n int) {
		if !c.Window().jumpBy(-max(n, 1)) {
			c.e.failed = true
		}
	}}
	ActionJumpForward = &Action{Name: "jump-forward", NoRepeat: true, Fn: func(c *Context, n int) {
		if !c.Window().jumpBy(max(n, 1)) {
			c.e.failed = true
		}
	}}
)

// markMotion goes to a mark: exactly (`x) or to its line's first
// non-blank (linewise, 'x).
func markMotion(name string, linewise bool) *Motion {
	return &Motion{Name: name, Arg: true, Jump: true, Linewise: linewise, Fn: func(c *Context, p Pos, _ int) (Pos, bool) {
		r := c.Arg()
		if !validMark(r) {
			c.Message("invalid mark %c", r)
			return p, false
		}
		off, ok := c.Buffer().mark(r)
		if !ok {
			c.Message("mark not set: %c", r)
			return p, false
		}
		t := c.Text()
		off = min(off, t.Size())
		if linewise {
			off = firstNonBlank(t, off)
		}
		return Pos{off, -1}, true
	}}
}

func installMarks(e *Editor, must func(error)) {
	must(e.Normal.Keys.Bind("m", ActionSetMark))
	must(e.Motion("`", MotionMark))
	must(e.Motion("'", MotionMarkLine))
	for _, m := range []*Mode{e.Normal} {
		must(m.Keys.Bind("<C-o>", ActionJumpBack))
		must(m.Keys.Bind("<C-i>", ActionJumpForward))
		must(m.Keys.Bind("<Tab>", ActionJumpForward))
	}
}
