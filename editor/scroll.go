package editor

// Scrolling and screen-relative motions. They use the text height of the
// window's last render.

// height returns the window's text height, or a default before the first
// render.
func (w *Window) height() int64 {
	if w.rows > 0 {
		return int64(w.rows)
	}
	return 24
}

// scrollOff returns the lines kept visible around the cursor
// (Editor.ScrollOff), at most half the window.
func (w *Window) scrollOff(so int) int64 {
	return min(int64(max(so, 0)), (w.height()-1)/2)
}

// followCursor scrolls vertically so the primary cursor is visible with
// so lines around it.
func (w *Window) followCursor(so int) {
	t := w.buf.Text()
	line, err := t.LineOf(w.Selections()[w.primary].Head)
	if err != nil {
		return
	}
	off := w.scrollOff(so)
	b := w.buf
	if b.hasClosedFolds() {
		// Counted in shown lines, a closed fold being one.
		line = b.visibleLine(line)
		if top := b.visibleLine(w.top); top != w.top {
			w.top, w.topSeg, w.topRow = top, 0, 0
		}
		above, _ := b.linesDown(line, -off)
		below, _ := b.linesDown(line, off)
		if above < w.top {
			w.top, w.topSeg, w.topRow = above, 0, 0
		} else if b.visibleCount(w.top, below) > w.height() {
			w.top, _ = b.linesDown(below, -(w.height() - 1))
			w.topSeg, w.topRow = 0, 0
		}
		return
	}
	below := min(off, max(lastLineBefore(t, line+off)-line, 0))
	if line-off < w.top {
		w.top, w.topSeg, w.topRow = max(line-off, 0), 0, 0
	} else if line+below >= w.top+w.height() {
		w.top, w.topSeg, w.topRow = line+below-w.height()+1, 0, 0
	}
}

// scrollBy moves the view n lines (down if positive) and keeps cursors on
// screen; with moveCursors they move by n lines too (<C-d>, <C-f>).
func (e *Editor) scrollBy(c *Context, n int64, moveCursors bool) {
	w := e.win
	w.followCursor(e.ScrollOff)
	t := c.Text()
	if w.buf.hasClosedFolds() {
		e.scrollByFolds(c, n, moveCursors)
		return
	}
	last := lastLineBefore(t, w.top+n+w.height())
	top := min(max(w.top+n, 0), max(last-w.height()+1, 0))
	bottom := min(top+w.height()-1, last)
	// Cursors stay ScrollOff lines from the edges, except at the ends
	// of the text.
	off := w.scrollOff(e.ScrollOff)
	lo, hi := top, bottom
	if top > 0 {
		lo = top + off
	}
	if lineExists(t, bottom+1) {
		hi = bottom - off
	}
	sels := w.Selections()
	cols := make([]int, len(sels))
	for i, s := range sels {
		cols[i] = w.col(i)
		if cols[i] < 0 {
			cols[i] = column(t, s.Head, w.buf.TabWidth())
		}
		line, _ := t.LineOf(s.Head)
		target := line
		if moveCursors {
			target += n
		}
		target = min(max(target, lo), hi)
		if target == line {
			continue
		}
		if start, err := t.LineStart(target); err == nil {
			sels[i] = Cursor(atColumn(t, start, cols[i], w.buf.TabWidth()))
		}
	}
	w.top, w.topSeg, w.topRow = top, 0, 0
	w.SetSelections(sels, w.primary)
	w.setCols(cols)
}

// scrollByFolds is scrollBy counting shown lines, a closed fold being
// one.
func (e *Editor) scrollByFolds(c *Context, n int64, moveCursors bool) {
	w := e.win
	b := w.buf
	t := c.Text()
	h := w.height()
	top, _ := b.linesDown(w.top, n)
	bottom, got := b.linesDown(top, h-1)
	if got < h-1 { // the text ends first
		top, _ = b.linesDown(bottom, -(h - 1))
	}
	off := w.scrollOff(e.ScrollOff)
	lo, hi := top, bottom
	if top > 0 {
		lo, _ = b.linesDown(top, off)
	}
	if next, moved := b.linesDown(bottom, 1); moved > 0 && next > bottom {
		hi, _ = b.linesDown(bottom, -off)
	}
	sels := w.Selections()
	cols := make([]int, len(sels))
	for i, s := range sels {
		cols[i] = w.col(i)
		if cols[i] < 0 {
			cols[i] = column(t, s.Head, b.TabWidth())
		}
		line, _ := t.LineOf(s.Head)
		line = b.visibleLine(line)
		target := line
		if moveCursors {
			target, _ = b.linesDown(line, n)
		}
		target = min(max(target, lo), hi)
		if target == line {
			continue
		}
		if start, err := t.LineStart(target); err == nil {
			sels[i] = Cursor(atColumn(t, start, cols[i], b.TabWidth()))
		}
	}
	w.top, w.topSeg, w.topRow = top, 0, 0
	w.SetSelections(sels, w.primary)
	w.setCols(cols)
}

func scrollAction(name string, lines func(w *Window, count int) int64, moveCursors bool) *Action {
	return &Action{Name: name, NoRepeat: true, Fn: func(c *Context, count int) {
		c.e.scrollBy(c, lines(c.Window(), count), moveCursors)
	}}
}

func halfPage(w *Window, count int) int64 { return max(w.height()/2, 1) }
func fullPage(w *Window, count int) int64 {
	return max(w.height()-2, 1) * int64(max(count, 1))
}

// placeLine scrolls so the primary cursor's line is at frac of the
// screen (0 top, 1/2 middle, 1 bottom).
func placeLine(name string, num, den int64) *Action {
	return &Action{Name: name, NoRepeat: true, Fn: func(c *Context, _ int) {
		w := c.Window()
		line, _ := c.Text().LineOf(w.Selections()[w.primary].Head)
		off := w.scrollOff(c.e.ScrollOff)
		above := off + (w.height()-1-2*off)*num/den
		if w.buf.hasClosedFolds() {
			w.top, _ = w.buf.linesDown(line, -above)
			w.topSeg, w.topRow = 0, 0
			return
		}
		w.top, w.topSeg, w.topRow = max(line-above, 0), 0, 0
	}}
}

// screenLine moves to a line on screen: top (H), middle (M), bottom (L).
func screenLine(name string, which int) *Motion {
	return &Motion{Name: name, Linewise: true, Jump: true, Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		w := c.Window()
		w.followCursor(c.e.ScrollOff)
		t := c.Text()
		if w.buf.hasClosedFolds() {
			return screenLineFolds(c, w, which, n)
		}
		last := lastLineBefore(t, w.top+w.height()-1)
		// H and L stop ScrollOff lines from the edges, except at the
		// ends of the text.
		off := w.scrollOff(c.e.ScrollOff)
		lo, hi := w.top, last
		if w.top > 0 {
			lo = min(w.top+off, last)
		}
		if lineExists(t, last+1) {
			hi = max(last-off, lo)
		}
		var line int64
		switch which {
		case 0:
			line = min(max(w.top+int64(n-1), lo), hi)
		case 1:
			line = w.top + (last-w.top)/2
		case 2:
			line = max(min(last-int64(n-1), hi), lo)
		}
		start, err := t.LineStart(line)
		if err != nil {
			return p, false
		}
		return Pos{firstNonBlank(t, start), -1}, true
	}}
}

// screenLineFolds is H, M and L counting shown lines.
func screenLineFolds(c *Context, w *Window, which, n int) (Pos, bool) {
	b := w.buf
	t := b.text
	last, _ := b.linesDown(w.top, w.height()-1)
	off := w.scrollOff(c.e.ScrollOff)
	lo, hi := w.top, last
	if w.top > 0 {
		lo, _ = b.linesDown(w.top, off)
		lo = min(lo, last)
	}
	if _, moved := b.linesDown(last, 1); moved > 0 {
		hi, _ = b.linesDown(last, -off)
		hi = max(hi, lo)
	}
	var line int64
	switch which {
	case 0:
		line, _ = b.linesDown(w.top, int64(n-1))
		line = min(max(line, lo), hi)
	case 1:
		line, _ = b.linesDown(w.top, (b.visibleCount(w.top, last)-1)/2)
	case 2:
		line, _ = b.linesDown(last, -int64(n-1))
		line = max(min(line, hi), lo)
	}
	start, err := t.LineStart(line)
	if err != nil {
		return Pos{}, false
	}
	return Pos{firstNonBlank(t, start), -1}, true
}

var (
	ActionScrollDown   = scrollAction("scroll-down", func(_ *Window, n int) int64 { return int64(max(n, 1)) }, false)
	ActionScrollUp     = scrollAction("scroll-up", func(_ *Window, n int) int64 { return -int64(max(n, 1)) }, false)
	ActionHalfPageDown = scrollAction("half-page-down", halfPage, true)
	ActionHalfPageUp   = scrollAction("half-page-up", func(w *Window, n int) int64 { return -halfPage(w, n) }, true)
	ActionPageDown     = scrollAction("page-down", fullPage, true)
	ActionPageUp       = scrollAction("page-up", func(w *Window, n int) int64 { return -fullPage(w, n) }, true)
	ActionCursorTop    = placeLine("cursor-top", 0, 1)
	ActionCursorMiddle = placeLine("cursor-middle", 1, 2)
	ActionCursorBottom = placeLine("cursor-bottom", 1, 1)
	MotionScreenTop    = screenLine("screen-top", 0)
	MotionScreenMiddle = screenLine("screen-middle", 1)
	MotionScreenBottom = screenLine("screen-bottom", 2)
)

func installScroll(e *Editor, must func(error)) {
	for _, m := range []*Mode{e.Normal, e.Visual, e.VisualLine} {
		for keys, a := range map[string]*Action{
			"<C-e>": ActionScrollDown, "<C-y>": ActionScrollUp,
			"<C-d>": ActionHalfPageDown, "<C-u>": ActionHalfPageUp,
			"<C-f>": ActionPageDown, "<C-b>": ActionPageUp,
			"<PageDown>": ActionPageDown, "<PageUp>": ActionPageUp,
			"zt": ActionCursorTop, "zz": ActionCursorMiddle, "zb": ActionCursorBottom,
			"z<CR>": firstNonBlankAfter(ActionCursorTop), "z.": firstNonBlankAfter(ActionCursorMiddle), "z-": firstNonBlankAfter(ActionCursorBottom),
		} {
			must(m.Keys.Bind(keys, a))
		}
	}
	must(e.Motion("gj", MotionDisplayDown))
	must(e.Motion("gk", MotionDisplayUp))
	must(e.Motion("g<Down>", MotionDisplayDown))
	must(e.Motion("g<Up>", MotionDisplayUp))
	must(e.Motion("H", MotionScreenTop))
	must(e.Motion("M", MotionScreenMiddle))
	must(e.Motion("L", MotionScreenBottom))
}

// firstNonBlankAfter runs a and then moves the cursors to their lines'
// first non-blank (z<CR>, z., z-).
func firstNonBlankAfter(a *Action) *Action {
	return &Action{Name: a.Name + "-first-non-blank", NoRepeat: true, Fn: func(c *Context, n int) {
		a.Fn(c, n)
		t := c.Text()
		sels := c.Window().Selections()
		for i, s := range sels {
			sels[i] = Cursor(firstNonBlank(t, s.Head))
		}
		c.Window().SetSelections(sels, c.Window().Primary())
	}}
}
