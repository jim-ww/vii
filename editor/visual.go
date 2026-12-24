package editor

// selectionRanges returns the ranges the selections cover: inclusive of
// both ends, or whole lines in VisualLine mode.
func (e *Editor) selectionRanges() ([]Range, bool) {
	t := e.win.buf.Text()
	if e.blockwise() {
		return e.win.blockRanges(), false
	}
	linewise := e.mode == e.VisualLine
	var ranges []Range
	for _, s := range e.win.Selections() {
		if linewise {
			ranges = append(ranges, lineRange(t, s.Start(), s.End()))
		} else {
			ranges = append(ranges, Range{s.Start(), nextCluster(t, s.End())})
		}
	}
	return ranges, linewise
}

// TakeSelections returns the visual selections' ranges (whole lines in
// visual line mode, each line's part in block mode) and returns to
// normal mode, for commands acting on them.
func (c *Context) TakeSelections() []Range {
	e := c.e
	ranges, _ := e.selectionRanges()
	e.leaveVisual()
	return ranges
}

// operateVisual applies the pending operator to the selections and
// leaves visual mode, unless the operator chose another mode (c).
func (e *Editor) operateVisual() {
	ranges, linewise := e.selectionRanges()
	block := e.blockwise()
	e.storeBlock = block
	defer func() { e.storeBlock = false }()
	e.leaveVisual()
	e.operate(ranges, linewise)
	if block {
		e.oneBlockCursor()
	}
}

// oneBlockCursor leaves the first cursor of a block operation, or marks
// a block insert's cursors to become one when it ends.
func (e *Editor) oneBlockCursor() {
	if e.inserting() {
		e.blockCursors = true
		return
	}
	sels := e.win.Selections()
	e.win.SetSelections(sels[:1], 0)
}

// rememberVisual sets the < and > marks to the primary selection, for gv
// and '<,'>.
func (e *Editor) rememberVisual() {
	e.lastVisual, e.lastBlock = e.mode, e.blockwise()
	s := e.win.Selections()[e.win.primary]
	e.win.buf.setMark('<', s.Start())
	e.win.buf.setMark('>', s.End())
}

// leaveVisual returns to normal mode with cursors at the selection starts.
func (e *Editor) leaveVisual() {
	e.rememberVisual()
	sels := e.win.Selections()
	for i, s := range sels {
		sels[i] = Cursor(s.Start())
	}
	e.win.SetSelections(sels, e.win.Primary())
	e.mode, e.block = e.Normal, false
	e.fromVisual = true
}

// selectObject extends each selection to the text object around it.
func (e *Editor) selectObject(c *Context, o *TextObject) {
	t := c.Text()
	sels := e.win.Selections()
	for i, s := range sels {
		r, ok := o.Fn(c, s, max(c.Count, 1))
		if !ok || r.End <= r.Start && !o.Linewise {
			continue
		}
		start, end := r.Start, r.End
		if !o.Linewise {
			end = prevCluster(t, r.End)
		}
		sels[i] = Selection{min(start, s.Start()), max(end, s.End())}
	}
	if o.Linewise {
		e.mode = e.VisualLine
	}
	e.win.SetSelections(sels, e.win.Primary())
}

func enterVisual(mode func(*Editor) *Mode) *Action {
	return &Action{Name: "visual", NoRepeat: true, Fn: func(c *Context, _ int) {
		m := mode(c.e)
		if c.e.mode == m && !c.e.blockwise() {
			c.e.leaveVisualKeepHead()
			return
		}
		c.e.mode, c.e.block = m, false
	}}
}

// leaveVisualKeepHead returns to normal mode with cursors where the
// heads are (Esc, or v in visual mode).
func (e *Editor) leaveVisualKeepHead() {
	e.rememberVisual()
	sels := e.win.Selections()
	for i, s := range sels {
		sels[i] = Cursor(s.Head)
	}
	e.win.SetSelections(sels, e.win.Primary())
	e.mode, e.block = e.Normal, false
}

var (
	// ActionReselect selects the last visual selection again (gv).
	ActionReselect = &Action{Name: "reselect", NoRepeat: true, Fn: func(c *Context, _ int) {
		b := c.Buffer()
		start, ok1 := b.mark('<')
		end, ok2 := b.mark('>')
		if !ok1 || !ok2 {
			c.Message("no previous selection")
			return
		}
		mode := c.e.lastVisual
		if mode != c.e.Visual && mode != c.e.VisualLine {
			mode = c.e.Visual
		}
		c.Window().SetSelections([]Selection{{Anchor: start, Head: end}}, 0)
		c.e.mode, c.e.block = mode, c.e.lastBlock && mode == c.e.Visual
	}}
	ActionVisual     = enterVisual(func(e *Editor) *Mode { return e.Visual })
	ActionVisualLine = enterVisual(func(e *Editor) *Mode { return e.VisualLine })
	// Whole-line operators in visual mode (vim's D, X, Y, C, S, R).
	ActionVisualDeleteLines = visualLines("visual-delete-lines", OpDelete)
	ActionVisualYankLines   = visualLines("visual-yank-lines", OpYank)
	ActionVisualChangeLines = visualLines("visual-change-lines", OpChange)
	// ActionVisualReplace replaces every character of the selections
	// (not line breaks) with the typed one.
	ActionVisualReplace = &Action{Name: "visual-replace", Arg: true, Fn: func(c *Context, _ int) {
		e := c.e
		ranges, _ := e.selectionRanges()
		e.leaveVisual()
		ch := []byte(string(c.Arg()))
		t := c.Text()
		var cs []Change
		for _, r := range mergeRanges(ranges) {
			b, err := t.Bytes(r.Start, r.End-r.Start)
			if err != nil {
				return
			}
			var out []byte
			for len(b) > 0 {
				cl, rest, _ := firstCluster(b, -1)
				if cl[0] == '\n' || cl[0] == '\r' {
					out = append(out, cl...)
				} else {
					out = append(out, ch...)
				}
				b = rest
			}
			cs = append(cs, Change{Off: r.Start, Del: r.End - r.Start, Ins: out})
		}
		c.Buffer().ReplaceMany(cs)
		if len(cs) > 0 {
			c.Window().SetSelections([]Selection{Cursor(cs[0].Off)}, 0)
		}
	}}
	ActionVisualExit = &Action{Name: "visual-exit", NoRepeat: true, Fn: func(c *Context, _ int) {
		c.e.leaveVisualKeepHead()
	}}
	// ActionVisualSwap moves each cursor to the other end of its selection.
	ActionVisualSwap = &Action{Name: "visual-swap", NoRepeat: true, Fn: func(c *Context, _ int) {
		sels := c.Window().Selections()
		for i, s := range sels {
			sels[i] = Selection{s.Head, s.Anchor}
		}
		c.Window().SetSelections(sels, c.Window().Primary())
	}}
	// ActionVisualInsert inserts before each selection; in VisualLine
	// mode, at the start of every selected line.
	ActionVisualInsert = &Action{Name: "visual-insert", Fn: func(c *Context, _ int) {
		if c.e.blockwise() {
			c.e.blockInsert(c, false)
			return
		}
		c.e.visualInsert(false)
	}}
	// ActionVisualAppend appends after each selection; in VisualLine
	// mode, at the end of every selected line.
	ActionVisualAppend = &Action{Name: "visual-append", Fn: func(c *Context, _ int) {
		if c.e.blockwise() {
			c.e.blockInsert(c, true)
			return
		}
		c.e.visualInsert(true)
	}}
	// ActionVisualPut replaces the selections with a register's content,
	// keeping the register.
	ActionVisualPut = &Action{Name: "visual-put", Fn: func(c *Context, n int) {
		e := c.e
		ranges, linewise := e.selectionRanges()
		e.leaveVisual()
		r, err := c.GetRegister(c.Register())
		if err != nil {
			c.Message("clipboard: %v", err)
		}
		if len(r.Values) == 0 {
			if err == nil {
				c.Message("register is empty")
			}
			return
		}
		edits := make([]edit, len(ranges))
		for i, rg := range ranges {
			v := r.Joined()
			if len(r.Values) == len(ranges) {
				v = r.Values[i]
			}
			if linewise && !r.Linewise {
				v = append(v, '\n')
			}
			edits[i] = edit{R: rg, Ins: v, Cursor: rg.Start}
		}
		applyEdits(c, edits)
	}}
)

func (e *Editor) visualInsert(after bool) {
	t := e.win.buf.Text()
	var out []Selection
	for _, s := range e.win.Selections() {
		if e.mode != e.VisualLine {
			p := s.Start()
			if after {
				p = nextCluster(t, s.End())
			}
			out = append(out, Cursor(p))
			continue
		}
		for _, ls := range lineSpans(t, []Range{lineRange(t, s.Start(), s.End())}) {
			p := ls
			if after {
				p = lineEnd(t, ls)
			}
			out = append(out, Cursor(p))
		}
	}
	e.win.SetSelections(out, 0)
	e.mode = e.Insert
	e.fromVisual = true
}

func installVisual(e *Editor, must func(error)) {
	for _, m := range []*Mode{e.Visual, e.VisualLine} {
		for keys, b := range map[string]Binding{
			"<Esc>": ActionVisualExit, "v": ActionVisual, "V": ActionVisualLine, "o": ActionVisualSwap,
			"x": OpDelete, "<Del>": OpDelete, "s": OpChange, "u": OpLower, "U": OpUpper, "~": OpToggleCase,
			"J": ActionJoin, "gJ": ActionJoinRaw, "I": ActionVisualInsert, "A": ActionVisualAppend,
			"p": ActionVisualPut, "P": ActionVisualPut, "r": ActionVisualReplace,
			"D": ActionVisualDeleteLines, "X": ActionVisualDeleteLines, "Y": ActionVisualYankLines,
			"C": ActionVisualChangeLines, "S": ActionVisualChangeLines, "R": ActionVisualChangeLines,
			"<C-v>": ActionVisualBlock, "O": ActionVisualBlockSwap, "gx": ActionOpenExternal,
		} {
			must(m.Keys.Bind(keys, b))
		}
	}
}

// visualLines applies op to the whole lines of the selections.
func visualLines(name string, op *Operator) *Action {
	return &Action{Name: name, Fn: func(c *Context, _ int) {
		e := c.e
		t := e.win.buf.Text()
		var ranges []Range
		for _, s := range e.win.Selections() {
			ranges = append(ranges, lineRange(t, s.Start(), s.End()))
		}
		e.leaveVisual()
		saved := e.op
		e.op = op
		e.operate(ranges, true)
		e.op = saved
	}}
}
