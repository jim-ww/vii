package editor

import (
	"bytes"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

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
	startCol     int      // column of the first cell (cells before skip were not stored)
	style        Style    // Line decorations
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
	// extra is how many columns past the primary cursor can be visible;
	// layout of the cursor's segment stops there.
	extra int
	arena *cellArena
	theme *Theme
	// resume, if set, starts the layout of segment resumeAt at offset
	// resume.off with column resume.col (a counted point before the view).
	resume   *resumePoint
	resumeAt unit
	// tabWidth is the tab stop width; tabMark, if set, is shown in the
	// first cell of each tab.
	tabWidth int
	tabMark  string
	words    bool // wrap at blanks
	// breakIndent starts wrapped rows at the line's indentation.
	breakIndent bool
}

// cellArena reuses cell memory from frame to frame. Cells live only until
// the frame is drawn.
type cellArena struct {
	buf  []cell
	used int
}

func (a *cellArena) reset() {
	if a.used > cap(a.buf) {
		a.buf = make([]cell, 0, a.used+a.used/4)
	}
	a.buf, a.used = a.buf[:0], 0
}

// take returns an empty slice with spare capacity from the arena.
func (a *cellArena) take() []cell { return a.buf[len(a.buf):len(a.buf)] }

// give records cells taken from the arena: if they still use its memory
// it moves past them; either way their size counts toward the next
// frame's arena.
func (a *cellArena) give(cells []cell) {
	a.used += len(cells)
	if n := len(cells); n > 0 && len(a.buf)+n <= cap(a.buf) && &a.buf[:len(a.buf)+n][len(a.buf)] == &cells[0] {
		a.buf = a.buf[:len(a.buf)+n]
	}
}

// decsIn returns the decorations touching [start, end].
func decsIn(decs []Decoration, start, end int64) []Decoration {
	touches := func(d *Decoration) bool { return d.Range.End >= start || d.Range.Start >= start }
	i := 0
	for i < len(decs) && decs[i].Range.Start <= end && !touches(&decs[i]) {
		i++
	}
	// Mostly the rest up to end touch too: no copy then.
	j := i
	for j < len(decs) && decs[j].Range.Start <= end && touches(&decs[j]) {
		j++
	}
	out := decs[i:j:j]
	for ; j < len(decs) && decs[j].Range.Start <= end; j++ {
		if touches(&decs[j]) {
			out = append(out, decs[j])
		}
	}
	return out
}

// unit is a display segment: a line, or a part of a line longer than
// LongLine.
type unit struct {
	line, seg int64
}

// layoutLine lays out segment seg of the line [ls, le). Virtual lines
// above belong to the first segment; the line break, end-of-line text
// and virtual lines below to the last.
//
// With maxCol > 0, layout stops past that column (nothing beyond can be
// visible); the segment holding the primary cursor stops p.extra columns
// past the cursor.
//
// Without wrapping, cells ending before column skip are counted but not
// stored (they are scrolled off to the left).
// resumePoint is a cluster boundary and its column. With rows > 0 it is
// the start of that row of the wrapped segment, whose continuation rows
// have the given indent.
type resumePoint struct {
	off          int64
	col          int
	rows, indent int
}

func layoutLine(p layoutParams, line, ls, le, seg int64, maxCol, skip int) dline {
	t := p.t
	start, end := segAt(t, ls, le, seg), segAt(t, ls, le, seg+1)
	col, rowsBefore, indent := 0, 0, 0
	if r := p.resume; r != nil && p.resumeAt == (unit{line, seg}) && r.off > start && r.off <= end {
		start, col, rowsBefore, indent = r.off, r.col, r.rows, r.indent
	}
	first, last := seg == 0, end >= le
	decs := decsIn(p.decs, start, end)
	conceal := p.conceal == nil || p.conceal(line)
	var d dline
	// Read only what layout can use: up to maxCol columns (at least one
	// byte per column), or the whole segment.
	readEnd := end
	if maxCol > 0 && !(p.primary >= start && p.primary <= end) {
		readEnd = min(end, start+int64(maxCol)*4+maxCluster)
	}
	b, _ := t.Bytes(start, readEnd-start)
	var cells []cell
	if p.arena != nil {
		cells = p.arena.take()
		defer func() { p.arena.give(cells) }()
	} else {
		cells = make([]cell, 0, min(len(b), 4096)+1)
	}
	// Only the selections touching this segment are checked per cell.
	var sels []Selection
	for _, s := range p.sels {
		if s.Anchor == s.Head && s.Head == p.primary {
			continue // the terminal cursor shows it; nothing to highlight
		}
		if s.Start() <= end && s.End() >= start {
			sels = append(sels, s)
		}
	}
	stored := false
	push := func(c cell) {
		if col+c.w <= skip {
			return
		}
		if !stored {
			d.startCol, stored = col, true
		}
		cells = append(cells, c)
	}
	add := func(s string, st Style, off int64) {
		state := -1
		for len(s) > 0 {
			var c string
			var w int
			c, s, w, state = uniseg.FirstGraphemeClusterInString(s, state)
			w = max(w, 1)
			push(cell{s: c, w: w, st: st, off: off})
			col += w
		}
	}
	// The decorations by kind, in their order (start, then priority).
	// Offsets only grow while a line is laid out, so each kind is walked
	// forward once instead of searched per cell.
	var highlights, conceals, inlines []Decoration
	nh := 0
	for i := range decs {
		if decs[i].Kind == Highlight {
			nh++
		}
	}
	if nh == len(decs) {
		highlights = decs
	} else {
		highlights = make([]Decoration, 0, nh)
	}
	for i := range decs {
		if nh == len(decs) {
			break
		}
		dc := decs[i]
		switch dc.Kind {
		case Highlight:
			highlights = append(highlights, dc)
		case Conceal:
			conceals = append(conceals, dc)
		case Inline:
			inlines = append(inlines, dc)
		}
	}
	ii := 0
	inline := func(off int64) {
		for ii < len(inlines) && inlines[ii].Range.Start < off {
			ii++
		}
		for ii < len(inlines) && inlines[ii].Range.Start == off {
			add(inlines[ii].Text, inlines[ii].Style, -1)
			ii++
		}
	}
	ci := 0
	concealHere := func(off int64) (Decoration, bool) {
		for ci < len(conceals) && conceals[ci].Range.Start < off {
			ci++
		}
		var found Decoration
		ok := false
		for j := ci; j < len(conceals) && conceals[j].Range.Start == off; j++ {
			found, ok = conceals[j], true // the last has the highest priority
		}
		return found, ok
	}
	plain := len(highlights) == 0 && len(sels) == 0
	// The merged highlight style holds from hlFrom until hlUntil, where
	// a highlight starts or ends.
	hlFrom, hlUntil := int64(1), int64(0)
	hi := 0 // the highlights before it have ended
	var hlStyle Style
	highlightAt := func(off int64) Style {
		if off >= hlFrom && off < hlUntil {
			return hlStyle
		}
		hlStyle, hlFrom, hlUntil = Style{}, off, int64(math.MaxInt64)
		for hi < len(highlights) && highlights[hi].Range.End <= off {
			hi++
		}
		for i := hi; i < len(highlights); i++ {
			dc := &highlights[i]
			if dc.Range.Start > off {
				hlUntil = min(hlUntil, dc.Range.Start)
				break // sorted by start: none of the rest has begun
			}
			if off < dc.Range.End {
				hlStyle = mergeStyle(hlStyle, dc.Style)
				hlUntil = min(hlUntil, dc.Range.End)
			}
		}
		return hlStyle
	}
	styleAt := func(off int64) Style {
		var st Style
		if plain {
			return st
		}
		st = highlightAt(off)
		if off != p.primary && isSelected(sels, off) {
			st = mergeStyle(st, p.theme.Selection)
		}
		return st
	}
	off := start
	state := -1
	hasCursor := p.primary >= start && p.primary <= end
	truncated := false
	for off < end {
		if hasCursor && off > p.primary && maxCol == 0 {
			maxCol = col + p.extra
		}
		if maxCol > 0 && col > maxCol && (!hasCursor || off > p.primary) {
			truncated = true
			break
		}
		inline(off)
		if conceal {
			if dc, ok := concealHere(off); ok {
				add(dc.Text, mergeStyle(dc.Style, selStyle(p.theme, sels, off)), -1)
				next := min(max(dc.Range.End, off+1), end)
				if next-off > int64(len(b)) {
					truncated = true
					break
				}
				b = b[next-off:]
				off, state = next, -1
				continue
			}
		}
		if len(b) == 0 {
			truncated = true
			break
		}
		if len(sels) == 0 && isPrintable(b[0]) {
			// A run of printable ASCII in one style: a cell per byte.
			st, stop := styleAt(off), end
			if !plain {
				stop = min(stop, hlUntil)
			}
			if ii < len(inlines) {
				stop = min(stop, inlines[ii].Range.Start)
			}
			if conceal && ci < len(conceals) {
				stop = min(stop, conceals[ci].Range.Start)
			}
			if hasCursor && off <= p.primary {
				stop = min(stop, p.primary+1)
			} else if maxCol > 0 {
				stop = min(stop, off+int64(max(maxCol-col, 0))+1)
			}
			if n := asciiRun(b[:min(stop-off, int64(len(b)))], b); n > 0 {
				from := min(max(skip-col, 0), n)
				if from < n && !stored {
					d.startCol, stored = col+from, true
				}
				k := len(cells)
				cells = slices.Grow(cells, n-from)[:k+n-from]
				for i, ch := range b[from:n] {
					cells[k+i] = cell{s: asciiStrings[ch&0x7f], w: 1, st: st, off: off + int64(from+i)}
				}
				col, off, b, state = col+n, off+int64(n), b[n:], -1
				continue
			}
		}
		var c []byte
		c, _, state = firstCluster(b, state)
		w := clusterWidth(c, col, p.tabWidth)
		if col+w > skip {
			st := clusterStyle(c, w, styleAt(off), p.theme.Special)
			if c[0] == '\t' && p.tabMark != "" {
				push(cell{s: p.tabMark + spaces[:w-1], w: w, st: mergeStyle(st, p.theme.Invisible), off: off})
			} else {
				push(cell{s: clusterText(c, w), w: w, st: st, off: off})
			}
		}
		col += w
		off += int64(len(c))
		b = b[len(c):]
	}
	if last && !truncated {
		inline(end)
		brkStyle := selStyle(p.theme, sels, end)
		if end == p.primary {
			brkStyle = Style{}
		}
		push(cell{s: " ", w: 1, st: brkStyle, off: end, brk: true})
	}
	if p.breakIndent && first && p.width > 0 && rowsBefore == 0 {
		for i := range cells {
			c := &cells[i]
			if !isBlankCell(c) || c.brk {
				break
			}
			indent += c.w
		}
		if indent*2 > p.width {
			indent = 0
		}
	}
	d.rows = wrap(cells, p.width, p.primary, p.words, indent, rowsBefore > 0)
	if rowsBefore > 0 {
		d.rows = append(make([][]cell, rowsBefore, rowsBefore+len(d.rows)), d.rows...)
	}
	for _, dc := range decs {
		anchored := dc.Range.Start >= ls && dc.Range.Start <= le
		switch {
		case !anchored:
		case dc.Kind == EOL && last:
			if len(d.eol) > 0 {
				d.eol = append(d.eol, cell{s: " ", w: 1, off: -1})
			}
			d.eol = append(d.eol, textCells(dc.Text, dc.Style)...)
		case dc.Kind == LineAbove && first:
			d.above = append(d.above, textCells(dc.Text, dc.Style))
		case dc.Kind == LineBelow && last:
			d.below = append(d.below, textCells(dc.Text, dc.Style))
		case dc.Kind == Line && first:
			d.style = mergeStyle(d.style, dc.Style)
		}
	}
	return d
}

func isPrintable(c byte) bool { return c >= 0x20 && c < 0x7f }

// asciiRun returns how many bytes run starts with that are printable
// ASCII and clusters of their own; run is the start of b.
func asciiRun(run, b []byte) int {
	n := 0
	for n < len(run) && isPrintable(run[n]) {
		n++
	}
	if n > 0 && n < len(b) && b[n] >= utf8.RuneSelf {
		n-- // a combining mark may follow
	}
	return n
}

func selStyle(th *Theme, sels []Selection, off int64) Style {
	if isSelected(sels, off) {
		return th.Selection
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
	case len(c) == 1:
		return asciiStrings[c[0]]
	}
	return string(c)
}

// asciiStrings avoids allocating a string per ASCII character.
var asciiStrings = func() (s [128]string) {
	for i := range s {
		s[i] = string(rune(i))
	}
	return
}()

func clusterStyle(c []byte, w int, st, special Style) Style {
	if c[0] != '\t' && (c[0] < 0x20 || c[0] == 0x7f || w == 4 && len(c) == 1 && c[0] >= 0x80) {
		st = mergeStyle(st, special)
	}
	return st
}

// wrap splits cells into rows of at most width columns; width 0 keeps
// one row. A wide cell that doesn't fit starts the next row. The line
// break position only starts a row when the cursor is on it. With cont, the
// first row is a continuation too.
func wrap(cells []cell, width int, cursor int64, words bool, indent int, cont bool) [][]cell {
	if width <= 0 {
		return [][]cell{cells}
	}
	rows := make([][]cell, 0, 1+len(cells)/width)
	start, w := 0, 0
	space := -1 // the last blank cell in the row, for word wrapping
	avail := width
	if cont {
		avail = width - indent
	}
	for i := 0; i < len(cells); i++ {
		c := &cells[i]
		if w+c.w > avail && i > start && (!c.brk || c.off == cursor) {
			// Break after the row's last blank, unless that leaves a
			// sliver or the next character is itself a blank.
			if words && space > start && space < i-1 && !isBlankCell(c) && i-space < avail/2+1 {
				i = space + 1
			}
			rows = append(rows, cells[start:i:i])
			start, w, space = i, 0, -1
			avail = width - indent // continuation rows start indented
			c = &cells[i]
		}
		if isBlankCell(c) && !c.brk {
			space = i
		}
		w += c.w
	}
	rows = append(rows, cells[start:])
	if indent > 0 {
		pad := cell{s: spaces[:indent], w: indent, off: -1}
		from := 1
		if cont {
			from = 0
		}
		for i := from; i < len(rows); i++ {
			rows[i] = append([]cell{pad}, rows[i]...)
		}
	}
	return rows
}

// wrapRows returns where the wrapped rows of the segment [start, end)
// start, up to the one with target: counted as wrap breaks them, without
// making cells.
func (p *layoutParams) wrapRows(start, end, target int64, first bool) []resumePoint {
	b, err := p.t.Bytes(start, min(target+maxCluster, end)-start)
	if err != nil {
		return nil
	}
	limit := int(target - start)
	// next measures the cluster at i.
	next := func(i, col, state int) (n, w int, blank bool, _ int) {
		c, _, state := firstCluster(b[i:], state)
		return len(c), clusterWidth(c, col, p.tabWidth), c[0] == ' ' && len(c) == 1 || c[0] == '\t' && p.tabMark == "", state
	}
	indent := 0
	if p.breakIndent && first {
		for i, state := 0, -1; i < len(b); {
			n, w, blank, st := next(i, indent, state)
			if !blank {
				break
			}
			i, state, indent = i+n, st, indent+w
		}
		if indent*2 > p.width {
			indent = 0
		}
	}
	type pos struct{ i, col, cell int }
	rows := make([]resumePoint, 1, 128)
	rows[0] = resumePoint{off: start, indent: indent}
	at, row := pos{}, pos{}
	space := pos{cell: -1} // after the row's last blank
	w, avail, state := 0, p.width, -1
	for at.i < limit && at.i < len(b) {
		if w < avail {
			rest := b[at.i:]
			if n := asciiRun(rest[:min(avail-w, limit-at.i, len(rest))], rest); n > 0 {
				if k := bytes.LastIndexByte(rest[:n], ' ') + 1; k > 0 {
					space = pos{at.i + k, at.col + k, at.cell + k}
				}
				at = pos{at.i + n, at.col + n, at.cell + n}
				w, state = w+n, -1
				continue
			}
		}
		n, cw, blank, st := next(at.i, at.col, state)
		if w+cw > avail && at.cell > row.cell {
			if p.words && space.cell-1 > row.cell && space.cell < at.cell && !blank && at.cell-space.cell+1 < avail/2+1 {
				at = space
			}
			rows = append(rows, resumePoint{off: start + int64(at.i), col: at.col, rows: len(rows), indent: indent})
			row, space = at, pos{cell: -1}
			w, avail, state = 0, p.width-indent, -1
			continue
		}
		at, state = pos{at.i + n, at.col + cw, at.cell + 1}, st
		w += cw
		if blank {
			space = at
		}
	}
	return rows
}

func isBlankCell(c *cell) bool {
	return c.s != "" && c.s[0] == ' ' && (len(c.s) == 1 || strings.Trim(c.s, " ") == "")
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
	CursorLine  int64        // the primary cursor's line
	Width       int          // the column's width this frame (its Width)
}

// LineNumbers is a gutter column of line numbers; Relative shows
// distances from the cursor line, with the cursor line's own number.
type LineNumbers struct {
	Relative bool
	// Style and Current (the cursor line's number) default to the
	// theme's LineNumber and CurrentLineNumber.
	Style   Style
	Current Style
}

func (n LineNumbers) Width(c *Context, w *Window) int {
	// The widest number visible; counting all lines of a huge file
	// just for the width would read all of it.
	lines := lastLineBefore(w.Buffer().Text(), w.top+w.height()) + 1
	return max(len(fmt.Sprint(lines)), 3) + 1
}

func (n LineNumbers) Draw(c *Context, w *Window, r GutterRow) Span {
	width := r.Width - 1
	if width < 0 {
		width = n.Width(c, w) - 1
	}
	if r.Line < 0 || r.Row > 0 {
		return Span{Text: strings.Repeat(" ", width+1)}
	}
	num := r.Line + 1
	st := Or(n.Style, c.e.Theme.LineNumber)
	if r.Cursor {
		st = Or(n.Current, c.e.Theme.CurrentLineNumber)
	}
	format := "%*d "
	switch {
	case n.Relative && !r.Cursor:
		lo, hi := min(r.Line, r.CursorLine), max(r.Line, r.CursorLine)
		num = hi - lo
		if b := w.Buffer(); b.hasClosedFolds() {
			num = b.visibleCount(lo, hi) - 1
		}
	case n.Relative:
		format = "%-*d "
	}
	return Span{Text: fmt.Sprintf(format, width, num), Style: st}
}

// Signs is a gutter column showing the highest-priority Sign decoration
// of each line.
type Signs struct {
	// Width in cells; 2 if zero.
	Cells int
	// Sources limits the column to decorations set under these names
	// ("diagnostics", "git"); empty means all.
	Sources []string
}

func (s Signs) Width(*Context, *Window) int {
	if s.Cells > 0 {
		return s.Cells
	}
	return 2
}

func (s Signs) Draw(c *Context, w *Window, r GutterRow) Span {
	width := r.Width
	if width <= 0 {
		width = s.Width(c, w)
	}
	blank := Span{Text: strings.Repeat(" ", width)}
	if r.Line < 0 || r.Row > 0 {
		return blank
	}
	var best *Decoration
	for i, d := range r.Decorations {
		if len(s.Sources) > 0 && !slices.Contains(s.Sources, d.Source) {
			continue
		}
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
	// Column widths once per frame.
	gws := make([]int, len(e.Gutter))
	for i, col := range e.Gutter {
		gws[i] = col.Width(c, w)
		gw += gws[i]
	}
	if gw >= r.W {
		gw = 0
	}
	textW := r.W - gw
	w.textW = textW
	sels := w.Selections()
	current := w == e.win
	head := sels[w.primary].Head
	w.followCursor(e.ScrollOff)
	b := w.buf
	folded := b.hasClosedFolds()
	cur := unitOf(t, head)
	var curFold lineSpan // the closed fold the cursor is on
	if folded {
		if s, ok := b.closedAt(cur.line); ok {
			cur, curFold = unit{s.first, 0}, s
		}
		if s, ok := b.closedAt(w.top); ok && (s.first != w.top || w.topSeg > 0) {
			w.top, w.topSeg, w.topRow = s.first, 0, 0
		}
	}
	width := 0
	if e.Wrap {
		width = textW
	}
	decs := e.frameDecorations(w, folded, r.H, width, cur, head)
	cursorLines := map[int64]bool{}
	if current {
		for _, s := range sels {
			l, _ := t.LineOf(s.Head)
			cursorLines[l] = true
		}
	}
	primary := int64(-1)
	if current {
		primary = head
	}
	w.arena.reset()
	p := layoutParams{t: t, decs: decs, sels: e.highlights(w, t, sels), primary: primary, width: width, conceal: func(l int64) bool { return !cursorLines[l] }, arena: &w.arena, theme: &e.Theme, tabWidth: w.buf.TabWidth(), tabMark: e.TabMarker, words: e.WrapWords, breakIndent: e.BreakIndent}
	lineBounds := (&lineIndex{t: t, lines: make(map[int64]byteSpan, 2*r.H), scratch: make([]byte, 4096)}).bounds
	if e.Wrap {
		p.extra = (r.H + 1) * textW
	} else {
		p.extra = textW
	}
	// Unwrapped, the cursor's column in a long segment is measured by a
	// fast count, the view scrolled to it, and only the visible part of
	// the segment laid out. Decorations that change widths (concealed or
	// inserted text) need the full layout.
	curFast := false
	if !e.Wrap {
		if ls, le, ok := lineBounds(cur.line); ok {
			start := segAt(t, ls, le, cur.seg)
			if head-start > fastColumnMin && !widthDecorations(decs, start, head) {
				w.followColumn(textWidth(t, start, head, p.tabWidth), textW, e.SideScrollOff)
				curFast = true
			}
		}
	}
	// The view holds the cursor, so only so many wrapped rows before and
	// after it can show: visibleRows limits the layout of a long segment
	// up to the cursor's to those.
	so := min(max(e.ScrollOff, 0), (r.H-1)/2)
	curRow := 0 // the cursor's row in its segment
	visibleRows := func(lp *layoutParams, u unit, start, end int64) {
		target := end
		if u == cur {
			target = min(head, end)
		}
		rows := lp.wrapRows(start, end, target, u.seg == 0)
		last := len(rows) - 1
		before := r.H
		switch {
		case u != cur:
			before = r.H - min(curRow, r.H)
		case w.top == cur.line && int64(w.topSeg) == cur.seg:
			curRow = last
			if rel := last - w.topRow; rel >= 0 && rel < r.H {
				before = rel
				lp.extra = (r.H - rel + so + 2) * textW
			}
		default:
			curRow = last
			if w.top < cur.line || w.top == cur.line && int64(w.topSeg) < cur.seg {
				lp.extra = (r.H - min(last, r.H) + so + 2) * textW
			}
		}
		if k := last - before - so - 2; k > 0 {
			lp.resume, lp.resumeAt = &rows[k], u
		}
	}
	cache := make(map[unit]*dline, 2*r.H)
	lay := func(u unit) *dline {
		if d, ok := cache[u]; ok {
			return d
		}
		// Segments after the cursor only need what fits on screen.
		// With wrapping, those before it are measured in full for
		// scrolling; without, every segment is one row.
		maxCol, skip := 0, 0
		switch {
		case u == cur && !curFast:
		case !e.Wrap:
			maxCol, skip = w.left+textW, w.left
		case u.line > cur.line || u.line == cur.line && u.seg > cur.seg:
			maxCol = p.extra
		}
		var d dline
		if s, ok := b.closedAt(u.line); folded && ok && s.first == u.line {
			d = e.foldLine(p, w, s, textW, lineBounds)
			cache[u] = &d
			return &d
		}
		if ls, le, ok := lineBounds(u.line); ok {
			lp := p
			// Scrolled right: start the layout near the view instead of
			// at the segment start, where widths can be counted.
			if skip > resumeMin {
				start, end := segAt(t, ls, le, u.seg), segAt(t, ls, le, u.seg+1)
				if !widthDecorations(decs, start, end) {
					rp := columnPoint(t, start, end, skip, p.tabWidth)
					lp.resume, lp.resumeAt = &rp, u
				}
			}
			if e.Wrap && maxCol == 0 && le-ls > int64(r.H*textW) {
				start, end := segAt(t, ls, le, u.seg), segAt(t, ls, le, u.seg+1)
				if !rowDecorations(decs, start, end) {
					visibleRows(&lp, u, start, end)
				}
			}
			d = layoutLine(lp, u.line, ls, le, u.seg, maxCol, skip)
		} else {
			d = dline{rows: [][]cell{nil}}
		}
		cache[u] = &d
		return &d
	}
	lastShown := func() int64 {
		if folded {
			l, _ := b.linesDown(w.top, int64(r.H)+1)
			return l
		}
		return lastLineBefore(t, w.top+int64(r.H)+1)
	}
	next := func(u unit) (unit, bool) {
		if s, ok := b.closedAt(u.line); folded && ok {
			_, _, ok := lineBounds(s.last + 1)
			return unit{s.last + 1, 0}, ok
		}
		ls, le, _ := lineBounds(u.line)
		if u.seg+1 < segments(ls, le) {
			return unit{u.line, u.seg + 1}, true
		}
		_, _, ok := lineBounds(u.line + 1)
		return unit{u.line + 1, 0}, ok
	}
	prev := func(u unit) (unit, bool) {
		if u.seg > 0 {
			return unit{u.line, u.seg - 1}, true
		}
		if u.line == 0 {
			return u, false
		}
		if folded {
			if s, ok := b.closedAt(u.line - 1); ok {
				return unit{s.first, 0}, true
			}
		}
		ls, le, _ := lineBounds(u.line - 1)
		return unit{u.line - 1, segments(ls, le) - 1}, true
	}
	w.ensureVisible(lay, next, prev, cur, head, r.H, e.ScrollOff)
	last := lastShown()
	switch {
	case curFast: // scrolled to the counted column above
	case curFold.last > 0: // the cursor's fold line shows from its start
	case !e.Wrap:
		if _, x, ok := lay(cur).find(head); ok {
			w.followColumn(x+lay(cur).startCol, textW, e.SideScrollOff)
		}
	default:
		w.left = 0
	}

	y := 0
	drawGutter := func(row GutterRow) {
		x := r.X
		for i, col := range e.Gutter {
			if gw == 0 {
				break
			}
			cw := gws[i]
			row.Width = cw
			s := col.Draw(c, w, row)
			g.put(x, r.Y+y, x+cw, s.Text, s.Style)
			x += cw
		}
	}
	u, ok := unit{w.top, w.topSeg}, true
	for ; y < r.H && ok && u.line <= last; u, ok = next(u) {
		d := lay(u)
		var lineDecs []Decoration
		if len(e.Gutter) > 0 && len(decs) > 0 {
			ls, le, _ := lineBounds(u.line)
			lineDecs = decsIn(decs, ls, le)
		}
		skip := 0
		if u.line == w.top && u.seg == w.topSeg {
			skip = w.topRow
		}
		for i := skip; i < d.height() && y < r.H; i++ {
			textRow := i - len(d.above)
			gr := GutterRow{Line: u.line, Row: textRow, Decorations: lineDecs, Cursor: u.line == cur.line, CursorLine: cur.line}
			if u.seg > 0 {
				gr.Row = textRow + 1 // a continuation, like a wrapped row
			}
			var cells []cell
			switch {
			case textRow < 0:
				cells, gr.Line = d.above[i], -1
			case textRow >= len(d.rows):
				cells, gr.Line = d.below[textRow-len(d.rows)], -1
			default:
				cells = d.rows[textRow]
			}
			drawGutter(gr)
			if current && u.line == curFold.first && curFold.last > 0 && textRow == 0 {
				g.CursorX, g.CursorY = r.X+gw, r.Y+y
			}
			col0 := 0
			if textRow == 0 {
				col0 = d.startCol
			}
			var base Style
			if textRow >= 0 && textRow < len(d.rows) && d.style != (Style{}) {
				base = d.style
				g.put(r.X+gw, r.Y+y, r.X+r.W, strings.Repeat(" ", textW), base)
			}
			x := e.drawRow(g, r.X+gw, r.Y+y, textW, w.left, cells, col0, current, head, base)
			if textRow == len(d.rows)-1 && len(d.eol) > 0 {
				e.drawRow(g, r.X+gw, r.Y+y, textW, w.left, d.eol, x, false, -1, base)
			}
			y++
		}
	}
	for ; y < r.H; y++ {
		drawGutter(GutterRow{Line: -1})
		g.put(r.X+gw, r.Y+y, r.X+r.W, "~", e.Theme.Special)
	}
}

// unitOf returns the display segment containing off.
func unitOf(t text.Text, off int64) unit {
	line, _ := t.LineOf(off)
	ls, _ := t.LineStart(line)
	le := lineEnd(t, ls)
	s, _ := segment(t, ls, le, off)
	return unit{line, (s - ls) / LongLine}
}

// lastLineBefore returns limit if that line exists, else the last line.
// Unlike lastLine it doesn't count the lines of the whole text when
// limit exists.
func lastLineBefore(t text.Text, limit int64) int64 {
	if lineExists(t, limit) {
		return limit
	}
	return lastLine(t)
}

// lineExists reports whether line l exists. A final newline ends the last
// line rather than starting an empty one.
func lineExists(t text.Text, l int64) bool {
	if l < 0 {
		return false
	}
	s, err := t.LineStart(l)
	return err == nil && (s < t.Size() || l == 0 || byteAt(t, t.Size()-1) != '\n')
}

// drawRow draws cells from display column col0 of the row, scrolled by
// left, and places the terminal cursor on the cell showing head (current
// window only). It returns the column after the cells.
func (e *Editor) drawRow(g *Grid, x0, y, width, left int, cells []cell, col0 int, current bool, head int64, base Style) int {
	col := col0
	limit := x0 + width
	for i := range cells {
		c := &cells[i]
		x := col - left
		col += c.w
		if x+c.w <= 0 {
			continue
		}
		if x >= width {
			continue
		}
		if current && c.off == head && c.off >= 0 {
			g.CursorX, g.CursorY = x0+max(x, 0), y
		}
		if c.brk && !c.st.Reverse {
			continue
		}
		st := c.st
		if base != (Style{}) {
			st = mergeStyle(base, st)
		}
		if x < 0 || x+c.w > width { // partly visible wide cell
			g.put(x0+max(x, 0), y, limit, strings.Repeat(" ", min(x+c.w, width)-max(x, 0)), st)
			continue
		}
		if c.w == 1 {
			g.Cells[y*g.W+x0+x] = Cell{c.s, 1, st}
			continue
		}
		g.set(x0+x, y, c.s, c.w, st)
	}
	return col
}

// followColumn scrolls horizontally so column x is visible in width
// columns, with so columns on either side (vim's sidescrolloff).
func (w *Window) followColumn(x, width, so int) {
	so = min(max(so, 0), (width-1)/2)
	if x-so < w.left {
		w.left = max(x-so, 0)
	} else if x+so >= w.left+width {
		w.left = x + so - width + 1
	}
}

// ensureVisible scrolls so the row with head (in display segment cur)
// is within the window's height rows, with so rows around it where the
// text has them.
func (w *Window) ensureVisible(lay func(unit) *dline, next, prev func(unit) (unit, bool), cur unit, head int64, height, so int) {
	so = min(max(so, 0), (height-1)/2)
	top := unit{w.top, w.topSeg}
	hrow, _, _ := lay(cur).find(head)
	if top != cur && w.topRow > 0 { // fewer rows since a resize or an edit
		w.topRow = min(w.topRow, max(lay(top).height()-1, 0))
	}
	before := cur.line < top.line || cur.line == top.line && cur.seg < top.seg
	if before || cur == top && hrow < w.topRow {
		// The line's earlier rows too, where they fit.
		w.placeRow(lay, prev, cur, hrow, max(so, min(hrow, height-1)))
		return
	}
	// Rows from the scroll position to the cursor row, giving up once
	// they exceed the height.
	n := hrow + 1 - w.topRow
	if cur != top {
		n = lay(top).height() - w.topRow + hrow + 1
		for u, ok := next(top); ok && u != cur && n <= height; u, ok = next(u) {
			n += lay(u).height()
		}
	}
	if n-1 < so {
		w.placeRow(lay, prev, cur, hrow, so)
		return
	}
	// Rows after the cursor row, up to so.
	below := lay(cur).height() - hrow - 1
	for u, ok := next(cur); ok && below < so; u, ok = next(u) {
		below += lay(u).height()
	}
	below = min(below, so)
	if n <= height-below {
		return
	}
	w.placeRow(lay, prev, cur, hrow, height-1-below)
}

// placeRow scrolls so that above rows precede the row hrow of cur, or
// as many as there are.
func (w *Window) placeRow(lay func(unit) *dline, prev func(unit) (unit, bool), cur unit, hrow, above int) {
	if above <= hrow {
		w.top, w.topSeg, w.topRow = cur.line, cur.seg, hrow-above
		return
	}
	remaining := above - hrow
	u, topRow := cur, 0
	for remaining > 0 {
		pu, ok := prev(u)
		if !ok {
			break
		}
		h := lay(pu).height()
		u = pu
		if h > remaining {
			topRow = h - remaining
			break
		}
		remaining -= h
	}
	w.top, w.topSeg, w.topRow = u.line, u.seg, topRow
}

// spaces pads marked tabs.
var spaces = strings.Repeat(" ", 256)

// shortLineEnd returns the offset of the line break ending the line
// starting at ls, if it is within a few KB; long lines are left to the
// newline index, which finds their end without reading them.
func shortLineEnd(t text.Text, ls int64, buf []byte) (int64, bool) {
	at := ls
	for _, n := range [...]int64{128, 1024, 4096} {
		k, _ := t.ReadAt(buf[:min(n, t.Size()-at)], at)
		if i := bytes.IndexByte(buf[:k], '\n'); i >= 0 {
			return at + int64(i), true
		}
		at += int64(k)
		if at >= t.Size() {
			return t.Size(), true
		}
	}
	return 0, false
}

// resumeMin is the scroll column from which unwrapped segments are laid
// out from a counted point instead of their start.
var resumeMin = 256

// fastColumnMin is how far into a segment the cursor must be for its
// column to be counted instead of laid out.
var fastColumnMin int64 = 4096

// widthDecorations reports whether decorations in [start, end) change
// display widths (concealed or inserted text).
func widthDecorations(decs []Decoration, start, end int64) bool {
	for _, d := range decs {
		if d.Range.Start > end {
			break
		}
		if (d.Kind == Conceal || d.Kind == Inline) && d.Range.End >= start {
			return true
		}
	}
	return false
}

// rowDecorations reports whether decorations change the rows of [start,
// end): its widths, or virtual lines above.
func rowDecorations(decs []Decoration, start, end int64) bool {
	for i := range decs {
		if decs[i].Kind == LineAbove {
			return true
		}
	}
	return widthDecorations(decs, start, end)
}

// textWidth returns the display width of [start, end), line breaks
// counting as control characters: printable ASCII counts one column without cluster
// segmentation.
func textWidth(t text.Text, start, end int64, tabWidth int) int {
	p := columnPoint(t, start, end, math.MaxInt, tabWidth)
	return p.col
}

// columnPoint returns the last cluster boundary in [start, end] whose
// column (counted from start, which must be a cluster boundary) is at
// most target, or end and its column if the text ends first.
func columnPoint(t text.Text, start, end int64, target int, tabWidth int) resumePoint {
	buf := make([]byte, min(end-start, 64<<10))
	col := 0
	var carry []byte
	for at := start; at < end || len(carry) > 0; {
		n, _ := t.ReadAt(buf[:min(int64(len(buf)), end-at)], at)
		at += int64(n)
		b := buf[:n]
		if len(carry) > 0 {
			b = append(carry, b...)
			carry = nil
		}
		state := -1
		for len(b) > 0 {
			// A run of printable ASCII, one column each; its last byte
			// waits if a combining mark may follow.
			k, lim := 0, min(len(b), target-col)
			for k < lim && b[k] >= 0x20 && b[k] < 0x7f {
				k++
			}
			if k > 0 && (k < len(b) && b[k] >= 0x80 || k == len(b) && at < end) {
				k--
			}
			if k > 0 {
				col += k
				b = b[k:]
				state = -1
				continue
			}
			if col >= target {
				return resumePoint{off: at - int64(len(b)), col: col}
			}
			if at < end && len(b) < maxCluster {
				carry = append([]byte(nil), b...) // finish with the next read
				break
			}
			off := at - int64(len(b))
			var c []byte
			c, b, state = firstCluster(b, state)
			w := clusterWidth(c, col, tabWidth)
			if col+w > target {
				return resumePoint{off: off, col: col} // a wide cluster across target
			}
			col += w
		}
		if n == 0 {
			if len(carry) == 0 {
				break
			}
			at = end // nothing more to read: the carry is the tail
		}
	}
	return resumePoint{off: end, col: col}
}

// highlights returns the ranges w draws selected: whole lines in visual
// line mode, the block in visual block mode.
func (e *Editor) highlights(w *Window, t text.Text, sels []Selection) []Selection {
	switch {
	case w != e.win:
		return sels
	case e.blockwise():
		return w.blockHighlight(t)
	case e.mode == e.VisualLine:
		hl := make([]Selection, len(sels))
		for i, s := range sels {
			hl[i] = Selection{lineStart(t, s.Start()), lineEnd(t, s.End())}
		}
		return hl
	}
	return sels
}

// frameDecorations returns w's decorations for at most the part that can
// be visible: height lines or height segments from the top, whichever is
// shorter, and the cursor's line. Lines wrapped at width (0: not wrapped)
// longer than LongLine fill the window by themselves.
func (e *Editor) frameDecorations(w *Window, folded bool, height, width int, cur unit, head int64) []Decoration {
	t := w.buf.Text()
	topStart, _ := t.LineStart(w.top)
	visStart := topStart + w.topSeg*LongLine
	if folded {
		return e.foldedDecorations(w, visStart, height)
	}
	visEnd, err := t.LineStart(w.top + int64(height) + 1)
	if err != nil {
		visEnd = t.Size()
	}
	visEnd = min(visEnd, visStart+int64(height+1)*LongLine)
	if cur.line >= w.top && head >= visEnd {
		// The cursor's long line runs past the lines counted.
		visEnd = min(head+LongLine, t.Size())
	}
	narrow := width > 0 && (visEnd-visStart > LongLine || head < visStart)
	if narrow {
		// Wrapped, long lines fill the window by themselves. The view
		// holds the cursor: at most a screenful before and after it.
		cols, tw := (height+1)*width, w.buf.TabWidth()
		visEnd = min(visEnd, columnPoint(t, max(head, visStart), max(visEnd, visStart), cols, tw).off+maxCluster)
		first, _ := t.LineStart(max(cur.line-int64(height), 0))
		from := columnsBefore(t, first, head, cols, tw)
		if head >= visStart {
			from = max(from, visStart)
		}
		visStart = from
	}
	visStart = min(visStart, t.Size()) // the top line may have become shorter
	visEnd = max(visEnd, visStart)
	decs := e.visibleDecorations(w, Range{visStart, visEnd})
	if !narrow {
		return decs
	}
	// Decorations changing widths move the rows after them: those from
	// the start of the segment count too.
	u := unitOf(t, visStart)
	ls, _ := t.LineStart(u.line)
	if start := segAt(t, ls, lineEnd(t, ls), u.seg); start < visStart && widthDecorations(decs, visStart, visEnd) {
		return e.visibleDecorations(w, Range{start, visEnd})
	}
	return decs
}

// columnsBefore returns an offset in [first, head] about cols columns
// before head, or first if there are fewer; line breaks count as columns.
func columnsBefore(t text.Text, first, head int64, cols, tabWidth int) int64 {
	for n := int64(cols) + maxCluster; ; n *= 4 {
		from := max(first, head-n)
		for from > first && !utf8.RuneStart(byte(byteAt(t, from))) {
			from--
		}
		if w := textWidth(t, from, head, tabWidth); w >= cols {
			return columnPoint(t, from, head, w-cols, tabWidth).off
		}
		if from == first {
			return first
		}
	}
}

type byteSpan struct{ ls, le int64 }

// lineIndex finds line bounds with one index lookup per line: a line
// starts where the previous one's break ends.
type lineIndex struct {
	t       text.Text
	lines   map[int64]byteSpan
	scratch []byte
}

// bounds returns the start and end (before the line break) of line.
func (li *lineIndex) bounds(line int64) (int64, int64, bool) {
	t := li.t
	if b, ok := li.lines[line]; ok {
		return b.ls, b.le, true
	}
	var ls int64
	if pb, ok := li.lines[line-1]; ok && pb.le < t.Size() {
		ls = nextCluster(t, pb.le)
	} else {
		var err error
		if ls, err = t.LineStart(line); err != nil {
			return 0, 0, false
		}
	}
	if line > 0 && ls >= t.Size() && byteAt(t, t.Size()-1) == '\n' {
		return 0, 0, false // no line after a final newline
	}
	le, ok := shortLineEnd(t, ls, li.scratch)
	if !ok {
		le = t.Size()
		if next, err := t.LineStart(line + 1); err == nil {
			le = next - 1
		}
	}
	if le > ls && le < t.Size() && byteAt(t, le-1) == '\r' {
		le--
	}
	li.lines[line] = byteSpan{ls, le}
	return ls, le, true
}
