package editor

import (
	"fmt"
	"maps"
	"slices"

	"github.com/jim-ww/vii/text"
)

// Named marks and the jumplist.
//
// Marks a–z belong to a buffer, A–Z to the editor (file marks: going to
// one opens its file). Special marks: ` and ' (position before the last
// jump), . (last change), < and > (last visual selection).

// fileMark is a mark A–Z: a mark in an open buffer, or a file position
// once the buffer is closed.
type fileMark struct {
	buf       *Buffer
	mark      text.Mark
	path      string
	line, col int64
}

// setFileMark sets file mark name at off in b.
func (e *Editor) setFileMark(name rune, b *Buffer, off int64) {
	if e.fileMarks == nil {
		e.fileMarks = make(map[rune]*fileMark)
	}
	if old := e.fileMarks[name]; old != nil && old.buf != nil {
		old.buf.marks.Remove(old.mark)
	}
	e.fileMarks[name] = &fileMark{buf: b, mark: b.marks.Add(off, text.Right), path: b.Path}
}

// closeFileMarks turns the file marks in b into file positions.
func (e *Editor) closeFileMarks(b *Buffer) {
	t := b.Text()
	for name, m := range e.fileMarks {
		if m.buf != b {
			continue
		}
		off, _ := b.marks.Get(m.mark)
		b.marks.Remove(m.mark)
		if b.Path == "" {
			delete(e.fileMarks, name)
			continue
		}
		line, _ := t.LineOf(off)
		start, _ := t.LineStart(line)
		*m = fileMark{path: b.Path, line: line, col: off - start}
	}
}

// fileMark returns the buffer and position of file mark name, opening
// its file if it was closed.
func (e *Editor) fileMark(name rune) (*Buffer, int64, error) {
	m := e.fileMarks[name]
	if m == nil {
		return nil, 0, fmt.Errorf("mark not set: %c", name)
	}
	if m.buf != nil {
		off, _ := m.buf.marks.Get(m.mark)
		return m.buf, off, nil
	}
	b, err := e.OpenFile(m.path)
	if err != nil {
		return nil, 0, err
	}
	t := b.Text()
	start, err := t.LineStart(m.line)
	if err != nil {
		start = lineStart(t, t.Size())
	}
	off := min(start+m.col, lineEnd(t, start))
	e.setFileMark(name, b, off)
	return b, off, nil
}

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

// Mark returns the position of mark name: a–z, or a special one (` ' .
// < > ^ [ ]).
func (b *Buffer) Mark(name rune) (int64, bool) { return b.mark(name) }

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
	return 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || r == '`' || r == '\'' || r == '.' || r == '<' || r == '>' || r == '^' ||
		r == '[' || r == ']'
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
	// ActionSetMark sets mark {a-zA-Z} at the primary cursor.
	ActionSetMark = &Action{Name: "set-mark", Arg: true, NoRepeat: true, Fn: func(c *Context, _ int) {
		r := c.Arg()
		w := c.Window()
		head := w.Selections()[w.primary].Head
		switch {
		case 'a' <= r && r <= 'z':
			c.Buffer().setMark(r, head)
		case 'A' <= r && r <= 'Z':
			c.e.setFileMark(r, c.Buffer(), head)
		default:
			c.Message("invalid mark %c", r)
		}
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
		var off int64
		if 'A' <= r && r <= 'Z' {
			b, o, err := c.e.fileMark(r)
			if err != nil {
				c.Message("%v", err)
				return p, false
			}
			if b != c.Buffer() {
				// Another file: go there, as a jump of its own.
				if c.e.op != nil || c.e.visual() {
					c.Message("mark %c is in another file", r)
					return p, false
				}
				if linewise {
					o = firstNonBlank(b.Text(), o)
				}
				c.Jump(b, o)
				return p, false
			}
			off = o
		} else {
			o, ok := c.Buffer().mark(r)
			if !ok {
				c.Message("mark not set: %c", r)
				return p, false
			}
			off = o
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

// MarkInfo is a named mark, for listing.
type MarkInfo struct {
	Name rune
	// Buffer holds the mark; nil for a file mark whose file was closed.
	Buffer *Buffer
	Path   string
	// Line (from 0) and Col (bytes) of the mark.
	Line, Col int64
}

// MarkList returns b's named marks and then the file marks, each by name.
func (e *Editor) MarkList(b *Buffer) []MarkInfo {
	var out []MarkInfo
	at := func(name rune, mb *Buffer, off int64) MarkInfo {
		t := mb.Text()
		line, _ := t.LineOf(off)
		start, _ := t.LineStart(line)
		return MarkInfo{Name: name, Buffer: mb, Path: mb.Path, Line: line, Col: off - start}
	}
	names := slices.Sorted(maps.Keys(b.named))
	for _, name := range names {
		if off, ok := b.mark(name); ok {
			out = append(out, at(name, b, off))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(e.fileMarks)) {
		m := e.fileMarks[name]
		if m.buf != nil {
			off, _ := m.buf.marks.Get(m.mark)
			out = append(out, at(name, m.buf, off))
		} else {
			out = append(out, MarkInfo{Name: name, Path: m.path, Line: m.line, Col: m.col})
		}
	}
	return out
}

// SetMark sets mark name at off in the current buffer: a–z belong to
// the buffer, A–Z are file marks.
func (c *Context) SetMark(name rune, off int64) error {
	switch {
	case 'a' <= name && name <= 'z':
		c.Buffer().setMark(name, off)
	case 'A' <= name && name <= 'Z':
		c.e.setFileMark(name, c.Buffer(), off)
	default:
		return fmt.Errorf("invalid mark %c", name)
	}
	return nil
}

// DeleteMark deletes mark name of the current buffer, or file mark name.
func (c *Context) DeleteMark(name rune) error {
	b := c.Buffer()
	switch {
	case 'A' <= name && name <= 'Z':
		if m := c.e.fileMarks[name]; m != nil {
			if m.buf != nil {
				m.buf.marks.Remove(m.mark)
			}
			delete(c.e.fileMarks, name)
		}
	case validMark(name):
		if m, ok := b.named[name]; ok {
			b.marks.Remove(m)
			delete(b.named, name)
		}
	default:
		return fmt.Errorf("invalid mark %c", name)
	}
	return nil
}

// Jump is a jumplist entry.
type Jump struct {
	Buffer *Buffer
	Off    int64
}

// Jumps returns w's jumplist, oldest first, and the position in it:
// len(jumps) when not moving through it.
func (w *Window) Jumps() (jumps []Jump, current int) {
	for i, j := range w.jumps {
		off, ok := j.buf.marks.Get(j.mark)
		if !ok {
			if i < w.jumpIdx {
				current--
			}
			continue
		}
		jumps = append(jumps, Jump{j.buf, off})
	}
	return jumps, current + w.jumpIdx
}
