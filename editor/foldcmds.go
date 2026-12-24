package editor

import (
	"errors"
	"slices"
)

// Fold commands, as in vim: zf zF zd zD zE create and delete manual
// folds; zo zO zc zC za zA zv zx zX zM zR zm zr open and close them;
// zn zN zi turn folding off and on; zj zk [z ]z move by folds.

var errFoldMethod = errors.New("folds come from foldmethod: set foldmethod=manual to make them by hand")

// cursorLine returns the primary cursor's line.
func (c *Context) cursorLine() int64 {
	w := c.Window()
	l, _ := c.Text().LineOf(w.Selections()[w.primary].Head)
	return l
}

// toFoldStart moves the cursors out of closed folds onto their first
// lines.
func (c *Context) toFoldStart() {
	w := c.Window()
	b := w.buf
	t := b.text
	sels := w.Selections()
	moved := false
	for i, s := range sels {
		l, _ := t.LineOf(s.Head)
		if b.hiddenLine(l) {
			if start, err := t.LineStart(b.visibleLine(l)); err == nil {
				sels[i] = Cursor(firstNonBlank(t, start))
				moved = true
			}
		}
	}
	if moved {
		w.SetSelections(sels, w.primary)
	}
}

// manualFolds reports whether folds are made by hand.
func (c *Context) manualFolds() bool {
	m := c.e.FoldMethod
	return m == "" || m == "manual"
}

// openAt opens folds at line: the outermost closed one, count levels
// deep, or every one with all.
func openAt(b *Buffer, line int64, count int, all bool) bool {
	n := max(count, 1)
	done := false
	for _, i := range b.foldsAt(line) {
		f := &b.folds.folds[i]
		if !f.closed {
			continue
		}
		if !all && n == 0 {
			break
		}
		f.closed = false
		done = true
		n--
	}
	b.folds.changed()
	return done
}

// closeAt closes folds at line: the innermost open one, count levels out,
// or every one with all.
func closeAt(b *Buffer, line int64, count int, all bool) bool {
	idx := b.foldsAt(line)
	slices.Reverse(idx)
	n := max(count, 1)
	done := false
	for _, i := range idx {
		f := &b.folds.folds[i]
		if all {
			f.closed, done = true, true
			continue
		}
		if f.closed {
			continue
		}
		if n == 0 {
			break
		}
		f.closed, done = true, true
		n--
	}
	b.folds.changed()
	return done
}

func foldAction(name string, fn func(c *Context, b *Buffer, line int64, count int) error) *Action {
	return &Action{Name: name, NoRepeat: true, Fn: func(c *Context, count int) {
		b := c.Buffer()
		if err := fn(c, b, c.cursorLine(), count); err != nil {
			c.Message("%v", err)
			c.e.failed = true
			return
		}
		c.toFoldStart()
	}}
}

var errNoFold = errors.New("no fold found")

var (
	// OpFold makes a closed fold of the lines moved over (zf).
	OpFold = &Operator{Name: "fold", Fn: func(c *Context, ranges []Range, _ bool) {
		if !c.manualFolds() {
			c.Message("%v", errFoldMethod)
			return
		}
		b := c.Buffer()
		t := b.text
		for _, r := range ranges {
			first, _ := t.LineOf(r.Start)
			last, _ := t.LineOf(max(r.End-1, r.Start))
			b.addFold(first, last, true)
		}
		c.toFoldStart()
	}}
	ActionFoldLines = foldAction("fold-lines", func(c *Context, b *Buffer, line int64, n int) error {
		if !c.manualFolds() {
			return errFoldMethod
		}
		last, _ := b.linesDown(line, int64(max(n, 1)-1))
		if s, ok := b.closedAt(last); ok {
			last = s.last
		}
		b.addFold(line, last, true)
		return nil
	})
	ActionFoldOpen = foldAction("fold-open", func(c *Context, b *Buffer, line int64, n int) error {
		if !openAt(b, line, n, false) && len(b.foldsAt(line)) == 0 {
			return errNoFold
		}
		return nil
	})
	ActionFoldOpenAll = foldAction("fold-open-all", func(c *Context, b *Buffer, line int64, _ int) error {
		if len(b.foldsAt(line)) == 0 {
			return errNoFold
		}
		openAt(b, line, 0, true)
		return nil
	})
	ActionFoldClose = foldAction("fold-close", func(c *Context, b *Buffer, line int64, n int) error {
		if !closeAt(b, line, n, false) && len(b.foldsAt(line)) == 0 {
			return errNoFold
		}
		return nil
	})
	ActionFoldCloseAll = foldAction("fold-close-all", func(c *Context, b *Buffer, line int64, _ int) error {
		if !closeAt(b, line, 0, true) {
			return errNoFold
		}
		return nil
	})
	ActionFoldToggle = foldAction("fold-toggle", func(c *Context, b *Buffer, line int64, n int) error {
		if _, ok := b.closedAt(line); ok {
			openAt(b, line, n, false)
		} else if !closeAt(b, line, n, false) {
			return errNoFold
		}
		return nil
	})
	ActionFoldToggleAll = foldAction("fold-toggle-all", func(c *Context, b *Buffer, line int64, _ int) error {
		if _, ok := b.closedAt(line); ok {
			openAt(b, line, 0, true)
		} else if !closeAt(b, line, 0, true) {
			return errNoFold
		}
		return nil
	})
	// ActionFoldView opens the folds hiding the cursor line (zv).
	ActionFoldView = foldAction("fold-view", func(c *Context, b *Buffer, _ int64, _ int) error {
		c.openCursorFolds()
		return nil
	})
	// ActionFoldReapply closes and opens folds by the fold level again,
	// then shows the cursor line (zx); ActionFoldReapplyOnly doesn't
	// (zX).
	ActionFoldReapply = foldAction("fold-reapply", func(c *Context, b *Buffer, _ int64, _ int) error {
		b.applyLevel(b.folds.level)
		c.openCursorFolds()
		return nil
	})
	ActionFoldReapplyOnly = foldAction("fold-reapply-only", func(c *Context, b *Buffer, _ int64, _ int) error {
		b.applyLevel(b.folds.level)
		return nil
	})
	ActionFoldCloseEvery = foldAction("fold-close-every", func(c *Context, b *Buffer, _ int64, _ int) error {
		b.folds.disabled = false
		b.applyLevel(0)
		return nil
	})
	ActionFoldOpenEvery = foldAction("fold-open-every", func(c *Context, b *Buffer, _ int64, _ int) error {
		b.applyLevel(b.maxDepth())
		return nil
	})
	ActionFoldMore = foldAction("fold-more", func(c *Context, b *Buffer, _ int64, n int) error {
		b.folds.disabled = false
		b.applyLevel(min(b.folds.level, b.maxDepth()) - max(n, 1))
		return nil
	})
	ActionFoldLess = foldAction("fold-less", func(c *Context, b *Buffer, _ int64, n int) error {
		b.applyLevel(min(b.folds.level+max(n, 1), b.maxDepth()))
		return nil
	})
	ActionFoldDisable = foldAction("fold-disable", func(c *Context, b *Buffer, _ int64, _ int) error {
		b.folds.disabled = true
		b.folds.changed()
		return nil
	})
	ActionFoldEnable = foldAction("fold-enable", func(c *Context, b *Buffer, _ int64, _ int) error {
		b.folds.disabled = false
		b.folds.changed()
		return nil
	})
	ActionFoldInvert = foldAction("fold-invert", func(c *Context, b *Buffer, _ int64, _ int) error {
		b.folds.disabled = !b.folds.disabled
		b.folds.changed()
		return nil
	})
	// ActionFoldDelete deletes the fold at the cursor: the closed one it
	// is on, else the innermost (zd); ActionFoldDeleteAll every fold at
	// the cursor (zD).
	ActionFoldDelete = foldAction("fold-delete", func(c *Context, b *Buffer, line int64, _ int) error {
		if !c.manualFolds() {
			return errFoldMethod
		}
		idx := b.foldsAt(line)
		if len(idx) == 0 {
			return errNoFold
		}
		pick := idx[len(idx)-1]
		for _, i := range idx {
			if b.folds.folds[i].closed {
				pick = i
				break
			}
		}
		b.removeFolds([]int{pick})
		return nil
	})
	ActionFoldDeleteAll = foldAction("fold-delete-all", func(c *Context, b *Buffer, line int64, _ int) error {
		if !c.manualFolds() {
			return errFoldMethod
		}
		idx := b.foldsAt(line)
		if len(idx) == 0 {
			return errNoFold
		}
		b.removeFolds(idx)
		return nil
	})
	// ActionFoldEliminate deletes every fold (zE).
	ActionFoldEliminate = foldAction("fold-eliminate", func(c *Context, b *Buffer, _ int64, _ int) error {
		if !c.manualFolds() {
			return errFoldMethod
		}
		all := make([]int, len(b.folds.folds))
		for i := range all {
			all[i] = i
		}
		b.removeFolds(all)
		return nil
	})

	// MotionFoldNext moves to the start of the next fold (zj).
	MotionFoldNext = foldMotion("fold-next", func(b *Buffer, line int64) (int64, bool) {
		best, ok := int64(-1), false
		for _, f := range b.folds.folds {
			if s, valid := b.foldLines(f); valid && s.first > line && (!ok || s.first < best) {
				best, ok = s.first, true
			}
		}
		return best, ok
	})
	// MotionFoldPrev moves to the end of the previous fold (zk).
	MotionFoldPrev = foldMotion("fold-prev", func(b *Buffer, line int64) (int64, bool) {
		best, ok := int64(-1), false
		for _, f := range b.folds.folds {
			if s, valid := b.foldLines(f); valid && s.last < line && s.last > best {
				best, ok = s.last, true
			}
		}
		return best, ok
	})
	// MotionFoldStart moves to the start of the open fold the cursor is
	// in, or the one holding it (count times) ([z).
	MotionFoldStart = foldMotion("fold-start", func(b *Buffer, line int64) (int64, bool) {
		return foldEdge(b, line, true)
	})
	// MotionFoldEnd moves to the end of the open fold the cursor is in
	// (]z).
	MotionFoldEnd = foldMotion("fold-end", func(b *Buffer, line int64) (int64, bool) {
		return foldEdge(b, line, false)
	})
)

// foldEdge returns the first or last line of the innermost open fold at
// line that doesn't start (end) there, as vim's [z ]z.
func foldEdge(b *Buffer, line int64, start bool) (int64, bool) {
	idx := b.foldsAt(line)
	for i := len(idx) - 1; i >= 0; i-- {
		f := b.folds.folds[idx[i]]
		s, ok := b.foldLines(f)
		if !ok {
			continue
		}
		if start && s.first < line {
			return s.first, true
		}
		if !start && s.last > line {
			return s.last, true
		}
	}
	return 0, false
}

func foldMotion(name string, find func(b *Buffer, line int64) (int64, bool)) *Motion {
	return &Motion{Name: name, Linewise: true, Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		b := c.Buffer()
		t := b.text
		line, _ := t.LineOf(p.Off)
		moved := false
		for range max(n, 1) {
			l, ok := find(b, line)
			if !ok {
				break
			}
			line, moved = l, true
		}
		if !moved {
			return p, false
		}
		start, err := t.LineStart(line)
		if err != nil {
			return p, false
		}
		return Pos{firstNonBlank(t, start), -1}, true
	}}
}

// openCursorFolds opens the closed folds holding the primary cursor's
// line.
func (c *Context) openCursorFolds() {
	b := c.Buffer()
	line := c.cursorLine()
	for b.hiddenLine(line) {
		if !openAt(b, line, 0, true) {
			break
		}
	}
}

// foldRangeCommand runs fn on every line of the command's range.
func foldRangeCommand(name string, fn func(b *Buffer, lr LineRange, bang bool) error) *Action {
	return cmd(name, func(c *Context) error {
		lr, ok := c.Lines()
		if !ok {
			l := c.cursorLine()
			lr = LineRange{l, l}
		}
		if err := fn(c.Buffer(), lr, c.Bang()); err != nil {
			return err
		}
		c.toFoldStart()
		return nil
	})
}

var (
	// CmdFold makes a closed fold of the range (:fold).
	CmdFold = cmd("fold", func(c *Context) error {
		if !c.manualFolds() {
			return errFoldMethod
		}
		lr, ok := c.Lines()
		if !ok {
			l := c.cursorLine()
			lr = LineRange{l, l}
		}
		c.Buffer().addFold(lr.First, lr.Last, true)
		c.toFoldStart()
		return nil
	})
	// CmdFoldOpen opens one level of folds in the range, or all with !
	// (:foldopen).
	CmdFoldOpen = foldRangeCommand("fold-open", func(b *Buffer, lr LineRange, bang bool) error {
		for l := lr.First; l <= lr.Last; l++ {
			openAt(b, l, 1, bang)
		}
		return nil
	})
	// CmdFoldClose closes one level of folds in the range, or all with !
	// (:foldclose).
	CmdFoldClose = foldRangeCommand("fold-close", func(b *Buffer, lr LineRange, bang bool) error {
		for l := lr.First; l <= lr.Last; l++ {
			closeAt(b, l, 1, bang)
		}
		return nil
	})
)

func installFolds(e *Editor, must func(error)) {
	must(e.Operator("zf", OpFold))
	for keys, a := range map[string]*Action{
		"zF": ActionFoldLines, "zo": ActionFoldOpen, "zO": ActionFoldOpenAll,
		"zc": ActionFoldClose, "zC": ActionFoldCloseAll, "za": ActionFoldToggle, "zA": ActionFoldToggleAll,
		"zv": ActionFoldView, "zx": ActionFoldReapply, "zX": ActionFoldReapplyOnly,
		"zM": ActionFoldCloseEvery, "zR": ActionFoldOpenEvery, "zm": ActionFoldMore, "zr": ActionFoldLess,
		"zn": ActionFoldDisable, "zN": ActionFoldEnable, "zi": ActionFoldInvert,
		"zd": ActionFoldDelete, "zD": ActionFoldDeleteAll, "zE": ActionFoldEliminate,
	} {
		must(e.Normal.Keys.Bind(keys, a))
	}
	must(e.Motion("zj", MotionFoldNext))
	must(e.Motion("zk", MotionFoldPrev))
	must(e.Motion("[z", MotionFoldStart))
	must(e.Motion("]z", MotionFoldEnd))
	must(e.Command(CmdFold, "fold", "fo"))
	must(e.Command(CmdFoldOpen, "foldopen", "foldo"))
	must(e.Command(CmdFoldClose, "foldclose", "foldc"))
}

// adjustFolds keeps the primary cursor out of closed folds after a
// command: gg and G move it to the fold's first line, anything else that
// lands inside opens the folds (vim's foldopen). It also finds folds
// again after changes.
func (e *Editor) adjustFolds() {
	m := e.lastMotion
	e.lastMotion = nil
	e.checkFolds()
	b := e.win.buf
	if !b.hasClosedFolds() {
		return
	}
	c := e.ctx()
	if !b.hiddenLine(c.cursorLine()) {
		return
	}
	if m == MotionFirstLine || m == MotionLastLine {
		c.toFoldStart()
		return
	}
	c.openCursorFolds()
}
