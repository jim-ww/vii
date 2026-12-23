package editor

import (
	"fmt"
	"strings"

	"github.com/jim-ww/vii/text"
	"github.com/rivo/uniseg"
)

// Window layout: each buffer line becomes a display line, the line's text
// with decorations applied (inline text, concealment, styles), wrapped
// into rows, with virtual lines above and below.

// cell is one displayed grapheme.
type cell struct {
	s   string
	w   int
	st  Style
	off int64 // buffer offset shown, -1 for virtual text
	brk bool  // the line break position: drawn only when selected
}

// dline is a laid-out buffer line.
type dline struct {
	above, below [][]cell // virtual lines, one row each
	rows         [][]cell // the text, wrapped
	eol          []cell   // end-of-line text, after the last row
}

func (d *dline) height() int { return len(d.above) + len(d.rows) + len(d.below) }

// find returns the row (counting virtual lines above) and column of the
// cell showing off, if any.
func (d *dline) find(off int64) (row, x int, ok bool) {
	for r, cells := range d.rows {
		col := 0
		for _, c := range cells {
			if c.off == off {
				return len(d.above) + r, col, true
			}
			col += c.w
		}
	}
	return 0, 0, false
}

// layoutParams are the per-frame inputs of line layout.
type layoutParams struct {
	t       text.Text
	decs    []Decoration
	sels    []Selection // highlighted
	primary int64       // shown by the terminal cursor, not highlighted; -1 if none
	width   int         // wrap width, 0 for no wrapping
	conceal func(line int64) bool
}

// decsIn returns the decorations touching [start, end].
func decsIn(decs []Decoration, start, end int64) []Decoration {
	var out []Decoration
	for _, d := range decs {
		if d.Range.Start > end {
			break
		}
		if d.Range.End >= start || d.Range.Start >= start {
			out = append(out, d)
		}
	}
	return out
}

// layoutLine lays out the line starting at start.
func layoutLine(p layoutParams, line, start int64) dline {
	t := p.t
	end := lineEnd(t, start)
	decs := decsIn(p.decs, start, end)
	conceal := p.conceal == nil || p.conceal(line)
	var d dline
	var cells []cell
	col := 0
	add := func(s string, st Style, off int64) {
		state := -1
		for len(s) > 0 {
			var c string
			var w int
			c, s, w, state = uniseg.FirstGraphemeClusterInString(s, state)
			w = max(w, 1)
			cells = append(cells, cell{s: c, w: w, st: st, off: off})
			col += w
		}
	}
	inline := func(off int64) {
		for _, dc := range decs {
			if dc.Kind == Inline && dc.Range.Start == off {
				add(dc.Text, dc.Style, -1)
			}
		}
	}
	styleAt := func(off int64) Style {
		var st Style
		for _, dc := range decs {
			if dc.Kind == Highlight && dc.Range.Start <= off && off < dc.Range.End {
				st = mergeStyle(st, dc.Style)
			}
		}
		if off != p.primary && isSelected(p.sels, off) {
			st = mergeStyle(st, styleSelection)
		}
		return st
	}
	off := start
	b, _ := t.Bytes(start, end-start)
	state := -1
	for off < end {
		inline(off)
		if conceal {
			if dc, ok := concealAt(decs, off); ok {
				add(dc.Text, mergeStyle(dc.Style, selStyle(p.sels, off)), -1)
				next := min(max(dc.Range.End, off+1), end)
				b = b[next-off:]
				off, state = next, -1
				continue
			}
		}
		var c []byte
		c, _, _, state = uniseg.FirstGraphemeCluster(b, state)
		if len(c) == 0 {
			c = b[:1]
		}
		w := clusterWidth(c, col)
		cells = append(cells, cell{s: clusterText(c, w), w: w, st: clusterStyle(c, w, styleAt(off)), off: off})
		col += w
		off += int64(len(c))
		b = b[len(c):]
	}
	inline(end)
	brkStyle := selStyle(p.sels, end)
	if end == p.primary {
		brkStyle = Style{}
	}
	cells = append(cells, cell{s: " ", w: 1, st: brkStyle, off: end, brk: true})
	d.rows = wrap(cells, p.width, p.primary)
	for _, dc := range decs {
		switch {
		case dc.Kind == EOL && dc.Range.Start >= start && dc.Range.Start <= end:
			if len(d.eol) > 0 {
				d.eol = append(d.eol, cell{s: " ", w: 1, off: -1})
			}
			d.eol = append(d.eol, textCells(dc.Text, dc.Style)...)
		case dc.Kind == LineAbove && dc.Range.Start >= start && dc.Range.Start <= end:
			d.above = append(d.above, textCells(dc.Text, dc.Style))
		case dc.Kind == LineBelow && dc.Range.Start >= start && dc.Range.Start <= end:
			d.below = append(d.below, textCells(dc.Text, dc.Style))
		}
	}
	return d
}

func concealAt(decs []Decoration, off int64) (Decoration, bool) {
	var found Decoration
	ok := false
	for _, d := range decs {
		if d.Kind == Conceal && d.Range.Start == off && (!ok || d.Priority >= found.Priority) {
			found, ok = d, true
		}
	}
	return found, ok
}

func selStyle(sels []Selection, off int64) Style {
	if isSelected(sels, off) {
		return styleSelection
	}
	return Style{}
}

func textCells(s string, st Style) []cell {
	var out []cell
	state := -1
	for len(s) > 0 {
		var c string
		var w int
		c, s, w, state = uniseg.FirstGraphemeClusterInString(s, state)
		out = append(out, cell{s: c, w: max(w, 1), st: st, off: -1})
	}
	return out
}

// clusterText returns how a cluster is shown in w cells: tabs as spaces,
// control characters as ^X, invalid bytes as <xx>.
func clusterText(c []byte, w int) string {
	switch {
	case c[0] == '\t':
		return strings.Repeat(" ", w)
	case w == 4 && len(c) == 1 && c[0] >= 0x80:
		return fmt.Sprintf("<%02x>", c[0])
	case c[0] < 0x20:
		return "^" + string(rune(c[0]+'@'))
	case c[0] == 0x7f:
		return "^?"
	}
	return string(c)
}

func clusterStyle(c []byte, w int, st Style) Style {
	if c[0] != '\t' && (c[0] < 0x20 || c[0] == 0x7f || w == 4 && len(c) == 1 && c[0] >= 0x80) {
		st.Dim = true
	}
	return st
}

// wrap splits cells into rows of at most width columns; width 0 keeps
// one row. A wide cell that doesn't fit starts the next row. The line
// break position only starts a row when the cursor is on it.
func wrap(cells []cell, width int, cursor int64) [][]cell {
	if width <= 0 {
		return [][]cell{cells}
	}
	var rows [][]cell
	var row []cell
	w := 0
	for _, c := range cells {
		if w+c.w > width && len(row) > 0 && (!c.brk || c.off == cursor) {
			rows = append(rows, row)
			row, w = nil, 0
		}
		row = append(row, c)
		w += c.w
	}
	return append(rows, row)
}

// GutterColumn is a column left of the text: line numbers, signs.
type GutterColumn interface {
	// Width returns the column's width for w.
	Width(c *Context, w *Window) int
	// Draw returns the text for one row: the first row of a line
	// (Row 0), a wrapped continuation (Row > 0), or a virtual line or a
	// row past the end of the text (Line -1).
	Draw(c *Context, w *Window, row GutterRow) Span
}

// GutterRow describes a row for a gutter column.
type GutterRow struct {
	Line        int64
	Row         int
	Decorations []Decoration // decorations on the line
	Cursor      bool         // the line has the primary cursor
}

// LineNumbers is a gutter column of line numbers; Relative shows
// distances from the cursor line, with the cursor line's own number.
type LineNumbers struct {
	Relative bool
	Style    Style
	Current  Style // style of the cursor line's number
}

func (n LineNumbers) Width(c *Context, w *Window) int {
	lines := lastLine(w.Buffer().Text()) + 1
	return max(len(fmt.Sprint(lines)), 3) + 1
}

func (n LineNumbers) Draw(c *Context, w *Window, r GutterRow) Span {
	width := n.Width(c, w) - 1
	if r.Line < 0 || r.Row > 0 {
		return Span{Text: strings.Repeat(" ", width+1)}
	}
	num := r.Line + 1
	st := n.Style
	if r.Cursor {
		st = n.Current
	}
	if n.Relative && !r.Cursor {
		cur, _ := w.Buffer().Text().LineOf(w.Selections()[w.primary].Head)
		num = r.Line - cur
		if num < 0 {
			num = -num
		}
		return Span{Text: fmt.Sprintf("%*d ", width, num), Style: st}
	}
	if n.Relative {
		return Span{Text: fmt.Sprintf("%-*d ", width, num), Style: st}
	}
	return Span{Text: fmt.Sprintf("%*d ", width, num), Style: st}
}

// Signs is a gutter column showing the highest-priority Sign decoration
// of each line.
type Signs struct {
	// Width in cells; 2 if zero.
	Cells int
}

func (s Signs) Width(*Context, *Window) int {
	if s.Cells > 0 {
		return s.Cells
	}
	return 2
}

func (s Signs) Draw(c *Context, w *Window, r GutterRow) Span {
	width := s.Width(c, w)
	blank := Span{Text: strings.Repeat(" ", width)}
	if r.Line < 0 || r.Row > 0 {
		return blank
	}
	var best *Decoration
	for i, d := range r.Decorations {
		if d.Kind == Sign && (best == nil || d.Priority >= best.Priority) {
			best = &r.Decorations[i]
		}
	}
	if best == nil {
		return blank
	}
	txt := best.Text
	if pad := width - uniseg.StringWidth(txt); pad > 0 {
		txt += strings.Repeat(" ", pad)
	}
	return Span{Text: txt, Style: best.Style}
}

// renderText draws w's text area r: gutter, then the laid-out lines from
// the window's scroll position, keeping the primary cursor visible.
func (e *Editor) renderText(g *Grid, w *Window, r Rect) {
	t := w.buf.Text()
	c := e.ctx()
	gw := 0
	for _, col := range e.Gutter {
		gw += col.Width(c, w)
	}
	if gw >= r.W {
		gw = 0
	}
	textW := r.W - gw
	sels := w.Selections()
	hl := sels
	current := w == e.win
	if current && e.mode == e.VisualLine {
		hl = make([]Selection, len(sels))
		for i, s := range sels {
			hl[i] = Selection{lineStart(t, s.Start()), lineEnd(t, s.End())}
		}
	}
	head := sels[w.primary].Head
	// Decorations for roughly the visible part; wrapped lines make it
	// smaller, never larger, than height lines from the top.
	w.followCursor()
	visStart, _ := t.LineStart(w.top)
	visEnd, err := t.LineStart(w.top + int64(r.H) + 1)
	if err != nil {
		visEnd = t.Size()
	}
	decs := e.visibleDecorations(w, Range{visStart, visEnd})
	cursorLines := map[int64]bool{}
	if current && e.mode != e.Insert {
		for _, s := range sels {
			l, _ := t.LineOf(s.Head)
			cursorLines[l] = true
		}
	}
	width := 0
	if e.Wrap {
		width = textW
	}
	primary := int64(-1)
	if current {
		primary = head
	}
	p := layoutParams{t: t, decs: decs, sels: hl, primary: primary, width: width, conceal: func(l int64) bool { return !cursorLines[l] }}
	cache := map[int64]*dline{}
	lay := func(line int64) *dline {
		if d, ok := cache[line]; ok {
			return d
		}
		start, err := t.LineStart(line)
		var d dline
		if err != nil {
			d = dline{rows: [][]cell{textCells(fmt.Sprintf("<%v>", err), styleSpecial)}}
		} else {
			d = layoutLine(p, line, start)
		}
		cache[line] = &d
		return &d
	}
	curLine, _ := t.LineOf(head)
	w.ensureVisible(lay, curLine, head, r.H)
	if !e.Wrap {
		if _, x, ok := lay(curLine).find(head); ok {
			if x < w.left {
				w.left = x
			} else if x >= w.left+textW {
				w.left = x - textW + 1
			}
		}
	} else {
		w.left = 0
	}

	last := lastLine(t)
	y := 0
	drawGutter := func(row GutterRow) {
		x := r.X
		for _, col := range e.Gutter {
			if gw == 0 {
				break
			}
			cw := col.Width(c, w)
			s := col.Draw(c, w, row)
			g.put(x, r.Y+y, x+cw, s.Text, s.Style)
			x += cw
		}
	}
	for line := w.top; y < r.H; line++ {
		if line > last {
			drawGutter(GutterRow{Line: -1})
			g.put(r.X+gw, r.Y+y, r.X+r.W, "~", styleSpecial)
			y++
			continue
		}
		d := lay(line)
		ls, _ := t.LineStart(line)
		le := lineEnd(t, ls)
		lineDecs := decsIn(decs, ls, le)
		rows := make([][]cell, 0, d.height())
		rows = append(rows, d.above...)
		rows = append(rows, d.rows...)
		rows = append(rows, d.below...)
		skip := 0
		if line == w.top {
			skip = w.topRow
		}
		for i := skip; i < len(rows) && y < r.H; i++ {
			textRow := i - len(d.above)
			gr := GutterRow{Line: line, Row: textRow, Decorations: lineDecs, Cursor: line == curLine}
			if textRow < 0 || textRow >= len(d.rows) {
				gr.Line = -1
			}
			drawGutter(gr)
			cells := rows[i]
			if textRow == len(d.rows)-1 {
				cells = append(append([]cell(nil), cells...), d.eol...)
			}
			e.drawRow(g, r.X+gw, r.Y+y, textW, w.left, cells, current, head)
			y++
		}
	}
}

// drawRow draws cells from display column left, and places the terminal
// cursor on the cell showing head (current window only).
func (e *Editor) drawRow(g *Grid, x0, y, width, left int, cells []cell, current bool, head int64) {
	col := 0
	limit := x0 + width
	for _, c := range cells {
		x := col - left
		col += c.w
		if x+c.w <= 0 {
			continue
		}
		if x >= width {
			break
		}
		if current && c.off == head && c.off >= 0 {
			g.CursorX, g.CursorY = x0+max(x, 0), y
		}
		if c.brk && !c.st.Reverse {
			continue
		}
		s := c.s
		if x < 0 || x+c.w > width { // partly visible wide cell
			s = strings.Repeat(" ", min(x+c.w, width)-max(x, 0))
		}
		g.put(x0+max(x, 0), y, limit, s, c.st)
	}
}

// ensureVisible scrolls so the row with head (on line cur) is within the
// window's height rows.
func (w *Window) ensureVisible(lay func(int64) *dline, cur, head int64, height int) {
	d := lay(cur)
	hrow, _, _ := d.find(head)
	if cur < w.top || cur == w.top && hrow < w.topRow {
		w.top, w.topRow = cur, max(hrow-height+1, 0)
		return
	}
	if cur-w.top < int64(height) {
		// Rows from the scroll position to the cursor row.
		n := hrow + 1 - w.topRow
		for l := w.top; l < cur; l++ {
			n += lay(l).height()
		}
		if n <= height {
			return
		}
	}
	// Put the cursor row at the bottom.
	remaining := height - (hrow + 1)
	if remaining < 0 {
		w.top, w.topRow = cur, hrow-height+1
		return
	}
	line, topRow := cur, 0
	for line > 0 && remaining > 0 {
		h := lay(line - 1).height()
		line--
		if h > remaining {
			topRow = h - remaining
			break
		}
		remaining -= h
	}
	w.top, w.topRow = line, topRow
}
