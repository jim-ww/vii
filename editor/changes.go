package editor

import (
	"fmt"

	"github.com/jim-ww/vii/text"
)

// The changelist (g; and g,) and the '[ and '] marks around the last
// change.

// maxChanges bounds the changelist.
const maxChanges = 100

// changedSpan returns the span edits (applied in order) changed, in the
// final text's coordinates.
func changedSpan(edits []text.Edit) (lo, hi int64) {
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

// recordChange sets the '[ and '] marks to the span of edits and adds
// its start to the changelist, replacing the newest entry if that is on
// the same line.
func (b *Buffer) recordChange(edits []text.Edit) {
	if len(edits) == 0 {
		return
	}
	lo, hi := changedSpan(edits)
	t := b.text
	lo, hi = min(lo, t.Size()), min(hi, t.Size())
	if c := byteAt(t, lo); lo < hi && (c == '\n' || c == '\r') {
		lo = min(nextCluster(t, lo), hi) // lines added after a last line: their start
	}
	b.setMark('[', lo)
	b.setMark(']', max(prevCluster(t, hi), lo))
	if n := len(b.changes); n > 0 {
		if off, ok := b.marks.Get(b.changes[n-1]); ok {
			l1, _ := t.LineOf(off)
			l2, _ := t.LineOf(lo)
			if l1 == l2 {
				b.marks.Set(b.changes[n-1], lo)
				b.changeIdx = n
				return
			}
		}
	}
	b.changes = append(b.changes, b.marks.Add(lo, text.Right))
	if len(b.changes) > maxChanges {
		b.marks.Remove(b.changes[0])
		b.changes = b.changes[1:]
	}
	b.changeIdx = len(b.changes)
}

// changeBy moves n entries through the changelist (back if negative).
func changeBy(c *Context, n int) error {
	b := c.Buffer()
	if len(b.changes) == 0 {
		return fmt.Errorf("changelist is empty")
	}
	i := b.changeIdx + n
	switch {
	case i < 0:
		return fmt.Errorf("at start of changelist")
	case i >= len(b.changes):
		return fmt.Errorf("at end of changelist")
	}
	b.changeIdx = i
	off, _ := b.marks.Get(b.changes[i])
	t := c.Text()
	c.Window().SetSelections([]Selection{Cursor(normalPos(t, min(off, t.Size())))}, 0)
	return nil
}

var (
	// ActionChangeBack and ActionChangeForward move through the
	// changelist (g; and g,).
	ActionChangeBack = &Action{Name: "change-back", NoRepeat: true, Fn: func(c *Context, n int) {
		if err := changeBy(c, -max(n, 1)); err != nil {
			c.Message("%v", err)
			c.e.failed = true
		}
	}}
	ActionChangeForward = &Action{Name: "change-forward", NoRepeat: true, Fn: func(c *Context, n int) {
		if err := changeBy(c, max(n, 1)); err != nil {
			c.Message("%v", err)
			c.e.failed = true
		}
	}}
	// CmdChanges lists the changelist (:changes).
	CmdChanges = cmd("changes", func(c *Context) error {
		b := c.Buffer()
		t := b.Text()
		lines := []string{"change line  col text"}
		for i, m := range b.changes {
			off, ok := b.marks.Get(m)
			if !ok {
				continue
			}
			line, _ := t.LineOf(off)
			start, _ := t.LineStart(line)
			txt, _ := t.Bytes(start, min(lineEnd(t, start)-start, 200))
			mark := " "
			if i == b.changeIdx {
				mark = ">"
			}
			lines = append(lines, fmt.Sprintf("%s%5d %5d %4d %s", mark, len(b.changes)-i, line+1, off-start, oneLine(string(txt), 60)))
		}
		if b.changeIdx == len(b.changes) {
			lines = append(lines, ">")
		}
		c.ShowInfo(&Info{Lines: lines, Title: "changes", Center: true})
		return nil
	})
)

func installChanges(e *Editor, must func(error)) {
	must(e.Normal.Keys.Bind("g;", ActionChangeBack))
	must(e.Normal.Keys.Bind("g,", ActionChangeForward))
	must(e.Command(CmdChanges, "changes"))
}
