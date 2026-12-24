package editor

import (
	"github.com/jim-ww/vii/text"
)

// Line undo (vim's U): the line last changed by commands that changed
// only it, with its content before the first of them.

type lineUndo struct {
	mark text.Mark // the line's start
	orig []byte
}

// trackLine updates the line undo state for edits about to be committed
// over the committed text prev.
func (b *Buffer) trackLine(prev text.Text, edits []text.Edit) {
	if len(edits) == 0 {
		return
	}
	// The changed span, in the final text's coordinates.
	lo, hi := edits[0].Off, edits[0].Off+edits[0].Ins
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
	t := b.text
	line, err1 := t.LineOf(lo)
	last, err2 := t.LineOf(hi)
	if err1 != nil || err2 != nil || line != last || lineHasBreakIn(t, lo, hi) {
		b.dropLineUndo()
		return
	}
	start := lineStart(t, lo)
	if u := b.lineU; u != nil {
		if off, ok := b.marks.Get(u.mark); ok && off == start {
			return // the same line again: keep its first content
		}
	}
	// The line before the edits: the text before lo is unchanged. Its
	// length differs from the new line's by the size change, unless
	// line breaks were deleted (J).
	pstart := lineStart(prev, min(lo, prev.Size()))
	pend := lineEnd(prev, pstart)
	if lineEnd(t, start)-start-(pend-pstart) != t.Size()-prev.Size() {
		b.dropLineUndo()
		return
	}
	orig, err := prev.Bytes(pstart, pend-pstart)
	if err != nil {
		b.dropLineUndo()
		return
	}
	b.dropLineUndo()
	b.lineU = &lineUndo{mark: b.marks.Add(start, text.Left), orig: orig}
}

// lineHasBreakIn reports whether [lo, hi) holds a line break.
func lineHasBreakIn(t text.Text, lo, hi int64) bool {
	return hi > lo && lineEnd(t, lo) < hi
}

func (b *Buffer) dropLineUndo() {
	if b.lineU != nil {
		b.marks.Remove(b.lineU.mark)
		b.lineU = nil
	}
}

// ActionUndoLine restores the line last changed to its content before
// those changes (U); U again restores the changes.
var ActionUndoLine = &Action{Name: "undo-line", NoRepeat: true, Fn: func(c *Context, _ int) {
	b := c.Buffer()
	u := b.lineU
	if u == nil {
		c.e.failed = true
		return
	}
	start, ok := b.marks.Get(u.mark)
	t := b.Text()
	if !ok || start > t.Size() {
		b.dropLineUndo()
		c.e.failed = true
		return
	}
	end := lineEnd(t, start)
	cur, err := t.Bytes(start, end-start)
	if err != nil {
		c.Message("%v", err)
		return
	}
	orig := u.orig
	b.ReplaceMany([]Change{{Off: start, Del: end - start, Ins: orig}})
	b.Commit()
	// U undoes itself.
	b.dropLineUndo()
	b.lineU = &lineUndo{mark: b.marks.Add(start, text.Left), orig: cur}
	c.Window().SetSelections([]Selection{Cursor(firstNonBlank(b.Text(), start))}, 0)
}}
