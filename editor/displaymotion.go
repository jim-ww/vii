package editor

import "github.com/jim-ww/vii/text"

// Motions over display rows of wrapped lines (vim's gj and gk).

// layoutUnit lays out display segment u of w's buffer the way the window
// draws it, at its last rendered width, unconcealed as a cursor line is.
func (e *Editor) layoutUnit(w *Window, u unit) (dline, bool) {
	t := w.buf.Text()
	ls, err := t.LineStart(u.line)
	if err != nil || !lineExists(t, u.line) {
		return dline{}, false
	}
	le := lineEnd(t, ls)
	start, end := segAt(t, ls, le, u.seg), segAt(t, ls, le, u.seg+1)
	p := layoutParams{
		t: t, decs: e.visibleDecorations(w, Range{start, end}), primary: -1, width: w.textW,
		conceal: func(int64) bool { return false }, theme: &e.Theme, tabWidth: w.buf.TabWidth(),
		tabMark: e.TabMarker, words: e.WrapWords, breakIndent: e.BreakIndent,
	}
	return layoutLine(p, u.line, ls, le, u.seg, 0, 0), true
}

// nextUnit and prevUnit step to the following and preceding display
// segment.
func nextUnit(t text.Text, u unit) (unit, bool) {
	ls, err := t.LineStart(u.line)
	if err != nil {
		return u, false
	}
	if u.seg+1 < segments(ls, lineEnd(t, ls)) {
		return unit{u.line, u.seg + 1}, true
	}
	if !lineExists(t, u.line+1) {
		return u, false
	}
	return unit{u.line + 1, 0}, true
}

func prevUnit(t text.Text, u unit) (unit, bool) {
	if u.seg > 0 {
		return unit{u.line, u.seg - 1}, true
	}
	if u.line == 0 {
		return u, false
	}
	ls, err := t.LineStart(u.line - 1)
	if err != nil {
		return u, false
	}
	return unit{u.line - 1, segments(ls, lineEnd(t, ls)) - 1}, true
}

// rowOf returns the text row of d showing off and its column; an offset
// no cell shows (past a line's last character) is at the end of the
// last row.
func rowOf(d *dline, off int64) (row, x int) {
	if r, x, ok := d.find(off); ok {
		return r - len(d.above), x
	}
	last := max(len(d.rows)-1, 0)
	for _, c := range d.rows[last] {
		x += c.w
	}
	return last, x
}

// cellAt returns the offset shown in row of d at column x, or the
// nearest one before it.
func cellAt(d *dline, row, x int) (int64, bool) {
	col := 0
	off, ok := int64(-1), false
	for _, c := range d.rows[row] {
		if c.off >= 0 && (!ok || col <= x) {
			off, ok = c.off, true
		}
		col += c.w
		if col > x && ok {
			break
		}
	}
	return off, ok
}

// displayMotion moves count display rows down or up, keeping the column
// on screen. Without wrapping it moves lines, like j and k.
func displayMotion(name string, down bool) *Motion {
	lines := MotionUp
	if down {
		lines = MotionDown
	}
	return &Motion{Name: name, Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		e, w := c.e, c.Window()
		if !e.Wrap || w.textW <= 0 {
			return lines.Fn(c, p, n)
		}
		t := c.Text()
		u := unitOf(t, p.Off)
		d, ok := e.layoutUnit(w, u)
		if !ok || len(d.rows) == 0 {
			return p, false
		}
		row, x := rowOf(&d, p.Off)
		want := x
		if p.Col >= 0 {
			want = p.Col
		}
		moved := false
		for range max(n, 1) {
			if down {
				row++
			} else {
				row--
			}
			if row >= 0 && row < len(d.rows) {
				moved = true
				continue
			}
			step := prevUnit
			if down {
				step = nextUnit
			}
			nu, ok := step(t, u)
			if !ok {
				row = min(max(row, 0), len(d.rows)-1)
				break
			}
			nd, ok := e.layoutUnit(w, nu)
			if !ok || len(nd.rows) == 0 {
				row = min(max(row, 0), len(d.rows)-1)
				break
			}
			u, d, moved = nu, nd, true
			row = 0
			if !down {
				row = len(d.rows) - 1
			}
		}
		if !moved {
			return p, false
		}
		off, ok := cellAt(&d, row, want)
		if !ok {
			// An empty row: an empty line, or the end of one.
			ls, _ := t.LineStart(u.line)
			off = segAt(t, ls, lineEnd(t, ls), u.seg)
		}
		return Pos{off, want}, true
	}}
}

var (
	// MotionDisplayDown and MotionDisplayUp move by display rows of
	// wrapped lines (gj, gk).
	MotionDisplayDown = displayMotion("display-down", true)
	MotionDisplayUp   = displayMotion("display-up", false)
)
