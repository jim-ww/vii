// Package lineundo adds vim's U: it restores the line changed last to
// what it was before the changes that touched only it; U again restores
// the changes.
package lineundo

import (
	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

// line is the line changed last in a buffer.
type line struct {
	mark  text.Mark // its start
	orig  []byte    // its content before the changes
	after text.Text // the buffer's text after them
}

type state struct {
	lines    map[*editor.Buffer]*line
	applying bool
}

// Bundle binds U.
func Bundle() editor.Package {
	return editor.PackageFunc("lineundo", func(e *editor.Editor) error {
		s := &state{lines: map[*editor.Buffer]*line{}}
		e.Subscribe(func(_ *editor.Context, ev editor.Event) {
			switch ev := ev.(type) {
			case editor.BufferChanged:
				if !s.applying {
					s.track(ev)
				}
			case editor.BufferClosed:
				s.drop(ev.Buffer)
			}
		})
		return e.Normal.Keys.Bind("U", &editor.Action{Name: "undo-line", NoRepeat: true, Fn: s.undo})
	})
}

func (s *state) drop(b *editor.Buffer) {
	if l := s.lines[b]; l != nil {
		b.Marks().Remove(l.mark)
		delete(s.lines, b)
	}
}

func (s *state) set(b *editor.Buffer, start int64, orig []byte) {
	s.drop(b)
	s.lines[b] = &line{mark: b.Marks().Add(start, text.Left), orig: orig, after: b.Text()}
}

// track follows a change: one within a single line keeps that line's
// content from before its first change; anything else forgets it.
func (s *state) track(ev editor.BufferChanged) {
	b, old, t := ev.Buffer, ev.Old, ev.New
	if len(ev.Edits) == 0 {
		return
	}
	lo, hi := span(ev.Edits)
	first, err1 := t.LineOf(lo)
	last, err2 := t.LineOf(hi)
	start := editor.LineStart(t, lo)
	end := editor.LineEnd(t, start)
	if err1 != nil || err2 != nil || first != last || hi > end {
		s.drop(b)
		return
	}
	if l := s.lines[b]; l != nil {
		if off, ok := b.Marks().Get(l.mark); ok && off == start && l.after.Same(old) {
			l.after = t // the same line again: keep its first content
			return
		}
	}
	// The line before the change: the text before lo is unchanged. Its
	// length differs from the new line's by the size change, unless line
	// breaks were deleted (J).
	pstart := editor.LineStart(old, min(lo, old.Size()))
	pend := editor.LineEnd(old, pstart)
	if end-start-(pend-pstart) != t.Size()-old.Size() {
		s.drop(b)
		return
	}
	orig, err := old.Bytes(pstart, pend-pstart)
	if err != nil {
		s.drop(b)
		return
	}
	s.set(b, start, orig)
}

// span returns the span edits (applied in order) changed, in the final
// text's offsets.
func span(edits []text.Edit) (lo, hi int64) {
	lo, hi = edits[0].Off, edits[0].Off+edits[0].Ins
	for _, e := range edits[1:] {
		shift := func(p int64) int64 {
			switch {
			case p >= e.Off+e.Del:
				return p + e.Ins - e.Del
			case p > e.Off:
				return e.Off
			}
			return p
		}
		lo, hi = min(shift(lo), e.Off), max(shift(hi), e.Off+e.Ins)
	}
	return lo, hi
}

func (s *state) undo(c *editor.Context, _ int) {
	b := c.Buffer()
	l := s.lines[b]
	t := b.Text()
	if l == nil || !l.after.Same(t) {
		s.drop(b)
		c.Fail(nil)
		return
	}
	start, ok := b.Marks().Get(l.mark)
	if !ok || start > t.Size() {
		s.drop(b)
		c.Fail(nil)
		return
	}
	end := editor.LineEnd(t, start)
	cur, err := t.Bytes(start, end-start)
	if err != nil {
		c.Fail(err)
		return
	}
	s.applying = true
	b.ReplaceMany([]editor.Change{{Off: start, Del: end - start, Ins: l.orig}})
	b.Commit()
	s.applying = false
	s.set(b, start, cur) // U undoes itself
	c.Window().SetSelections([]editor.Selection{editor.Cursor(editor.FirstNonBlank(b.Text(), start))}, 0)
}
