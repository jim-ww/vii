package editor

import (
	"bytes"
	"strings"

	"github.com/jim-ww/vii/text"
)

// Visual block mode (vim's <C-v>): visual mode whose selection is the
// rectangle between the primary selection's anchor and head, in display
// columns. Operators act on its part of each line, as on multiple
// selections; I and A insert on every line, yanks put back as a block.

// blockwise reports whether visual mode is selecting a block.
func (e *Editor) blockwise() bool {
	m := e.mode
	if m == e.Prompt && e.prompt != nil {
		m = e.prompt.from
	}
	return e.block && m == e.Visual
}

// ModeName returns the name of the current mode, telling visual block
// mode apart from visual mode.
func (e *Editor) ModeName() string {
	if e.blockwise() {
		return "VISUAL BLOCK"
	}
	return e.mode.Name
}

// blockBounds returns the block's lines and display columns (right
// inclusive), and whether it extends to the line ends ($).
func (w *Window) blockBounds() (first, last int64, left, right int, toEnd bool) {
	t := w.buf.Text()
	tw := w.buf.TabWidth()
	s := w.Selections()[w.primary]
	la, _ := t.LineOf(s.Anchor)
	lh, _ := t.LineOf(s.Head)
	ca, ch := column(t, s.Anchor, tw), column(t, s.Head, tw)
	width := func(off int64, col int) int {
		if off >= lineEnd(t, off) {
			return 1
		}
		return max(column(t, nextCluster(t, off), tw)-col, 1)
	}
	left = min(ca, ch)
	right = max(ca+width(s.Anchor, ca), ch+width(s.Head, ch)) - 1
	return min(la, lh), max(la, lh), left, right, w.col(w.primary) == endCol
}

// blockRanges returns the block's part of each line it covers; lines
// ending before the block have none.
func (w *Window) blockRanges() []Range {
	t := w.buf.Text()
	tw := w.buf.TabWidth()
	first, last, left, right, toEnd := w.blockBounds()
	var out []Range
	for l := first; l <= last; l++ {
		ls, err := t.LineStart(l)
		if err != nil {
			break
		}
		le := lineEnd(t, ls)
		start := atColumn(t, ls, left, tw)
		if start >= le {
			continue
		}
		end := le
		if !toEnd {
			if off := atColumn(t, ls, right, tw); off < le {
				end = nextCluster(t, off)
			}
		}
		out = append(out, Range{start, end})
	}
	return out
}

var (
	// ActionVisualBlock starts selecting a block, or switches visual
	// mode to it; in visual block mode it returns to normal mode
	// (<C-v>).
	ActionVisualBlock = &Action{Name: "visual-block", NoRepeat: true, Fn: func(c *Context, _ int) {
		e := c.e
		if e.blockwise() {
			e.leaveVisualKeepHead()
			return
		}
		w := c.Window()
		if !e.visual() {
			s := w.Selections()[w.primary]
			w.SetSelections([]Selection{s}, 0)
		}
		e.mode, e.block = e.Visual, true
	}}
	// ActionVisualBlockSwap goes to the other end of the block's line,
	// staying on it (O); outside block mode it is o.
	ActionVisualBlockSwap = &Action{Name: "visual-block-swap", NoRepeat: true, Fn: func(c *Context, n int) {
		e := c.e
		if !e.blockwise() {
			ActionVisualSwap.Fn(c, n)
			return
		}
		w := c.Window()
		t := c.Text()
		tw := c.Buffer().TabWidth()
		s := w.Selections()[w.primary]
		ca, ch := column(t, s.Anchor, tw), column(t, s.Head, tw)
		anchor := atColumn(t, lineStart(t, s.Anchor), ch, tw)
		head := atColumn(t, lineStart(t, s.Head), ca, tw)
		w.SetSelections([]Selection{{Anchor: anchor, Head: head}}, 0)
	}}
)

// blockInsert inserts on every line of the block: before it (I), on
// lines reaching it, or after it (A), padding short lines with spaces;
// with $, at the line ends.
func (e *Editor) blockInsert(c *Context, after bool) {
	w := e.win
	t := w.buf.Text()
	tw := w.buf.TabWidth()
	first, last, left, right, toEnd := w.blockBounds()
	var edits []edit
	for l := first; l <= last; l++ {
		ls, err := t.LineStart(l)
		if err != nil {
			break
		}
		le := lineEnd(t, ls)
		switch {
		case !after:
			if p := atColumn(t, ls, left, tw); p < le {
				edits = append(edits, edit{R: Range{p, p}, Cursor: p})
			}
		case toEnd:
			edits = append(edits, edit{R: Range{le, le}, Cursor: le})
		default:
			p := atColumn(t, ls, right+1, tw)
			pad := ""
			if p >= le {
				pad = strings.Repeat(" ", max(right+1-column(t, le, tw), 0))
			}
			edits = append(edits, edit{R: Range{p, p}, Ins: []byte(pad), Cursor: p + int64(len(pad))})
		}
	}
	e.leaveVisual()
	if len(edits) == 0 {
		return
	}
	applyEdits(c, edits)
	e.mode = e.Insert
	e.fromVisual = true
	e.blockCursors = true
}

// putBlock puts a block register's lines into the lines from the
// cursor's down, at its column (after it unless before), padding short
// lines and adding lines past the end.
func putBlock(c *Context, r Register, count int, before bool) {
	w := c.Window()
	t := c.Text()
	tw := c.Buffer().TabWidth()
	head := w.Selections()[w.primary].Head
	col := column(t, head, tw)
	if !before && head < lineEnd(t, head) {
		col = column(t, nextCluster(t, head), tw)
	}
	line, _ := t.LineOf(head)
	brk := lineBreak(t, lineEnd(t, head))
	var edits []edit
	for i, v := range r.Values {
		v = bytes.Repeat(v, max(count, 1))
		ls, err := t.LineStart(line + int64(i))
		if err != nil || !lineExists(t, line+int64(i)) {
			// Past the last line: new lines, padded to the column.
			var ins []byte
			end := t.Size()
			if end > 0 && byteAt(t, end-1) != '\n' {
				ins = append(ins, brk...)
			}
			for j, rest := range r.Values[i:] {
				if j > 0 {
					ins = append(ins, brk...)
				}
				ins = append(ins, strings.Repeat(" ", col)...)
				ins = append(ins, bytes.Repeat(rest, max(count, 1))...)
			}
			edits = append(edits, edit{R: Range{end, end}, Ins: ins, Cursor: end})
			break
		}
		le := lineEnd(t, ls)
		p := atColumn(t, ls, col, tw)
		ins := v
		if p >= le {
			ins = append([]byte(strings.Repeat(" ", max(col-column(t, le, tw), 0))), v...)
		}
		edits = append(edits, edit{R: Range{p, p}, Ins: ins, Cursor: p})
	}
	pos := applyEdits(c, edits)
	w.SetSelections([]Selection{Cursor(pos[0])}, 0)
}

// blockHighlight returns the selections to draw for the block.
func (w *Window) blockHighlight(t text.Text) []Selection {
	var out []Selection
	for _, r := range w.blockRanges() {
		out = append(out, Selection{Anchor: r.Start, Head: prevCluster(t, r.End)})
	}
	if len(out) == 0 {
		head := w.Selections()[w.primary].Head
		out = []Selection{Cursor(head)}
	}
	return out
}
