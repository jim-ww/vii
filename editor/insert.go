package editor

import (
	"bytes"
	"slices"

	"github.com/jim-ww/vii/text"
)

// The insert session: where inserting started, what was typed, counted
// and repeated inserts, and indentation inserted but left unused.

// trackTyped marks where inserting started, once insert mode begins.
func (e *Editor) trackTyped() {
	if !e.inserting() {
		e.dropTyped()
		return
	}
	if e.typedBuf == nil {
		b := e.win.buf
		e.typedBuf = b
		e.typedFrom = b.Marks().Add(e.win.Head(), text.Left)
	}
}

func (e *Editor) dropTyped() {
	if e.typedBuf != nil {
		e.typedBuf.Marks().Remove(e.typedFrom)
		e.typedBuf = nil
	}
}

// maxTyped bounds the ". register.
const maxTyped = 1 << 20

// storeTyped saves the text inserted since inserting started, before the
// primary cursor, in the ". register.
func (e *Editor) storeTyped() {
	defer e.dropTyped()
	b := e.win.buf
	if e.typedBuf != b {
		return
	}
	from, ok := b.Marks().Get(e.typedFrom)
	head := e.win.Head()
	if !ok || from > head || head-from > maxTyped {
		return
	}
	typed, err := b.Text().Bytes(from, head-from)
	if err != nil || len(typed) == 0 {
		return
	}
	e.Registers.Set('.', Register{Values: [][]byte{typed}})
}

// insertNearChar inserts at each cursor the character at its display
// column dir lines away.
func insertNearChar(c *Context, dir int64) {
	tw := c.Buffer().TabWidth()
	ok := false
	eachSelection(c, func(t text.Text, _ int, s Selection) edit {
		line, _ := t.LineOf(s.Head)
		other := line + dir
		if other < 0 || !lineExists(t, other) {
			return edit{R: Range{s.Head, s.Head}, Cursor: s.Head}
		}
		ls, _ := t.LineStart(other)
		p := atColumn(t, ls, column(t, s.Head, tw), tw)
		if p >= lineEnd(t, ls) {
			return edit{R: Range{s.Head, s.Head}, Cursor: s.Head}
		}
		ch, _ := t.Bytes(p, nextCluster(t, p)-p)
		ok = true
		return edit{R: Range{s.Head, s.Head}, Ins: ch, Cursor: s.Head + int64(len(ch))}
	})
	if !ok {
		c.e.failed = true
	}
}

// endInsertOnce returns to insert mode once the command run with <C-o>
// is complete and left the editor in normal mode.
func (e *Editor) endInsertOnce() {
	if !e.insertOnce {
		return
	}
	if e.insertOnceArmed {
		e.insertOnceArmed = false
		return
	}
	switch {
	case e.mode == e.Normal:
		if len(e.seq) > 0 || e.op != nil || e.count > 0 || e.readReg || e.reg != 0 || e.argFor != nil {
			return // still typing the command
		}
	case e.visual() || e.mode == e.Prompt || e.mode == e.PickerMode:
		return // the command goes on
	default:
		e.insertOnce = false // it entered insert mode itself
		return
	}
	e.insertOnce = false
	t := e.win.buf.Text()
	sels := e.win.Selections()
	for i, s := range sels {
		if slices.Contains(e.insertOnceEOL, s.Head) {
			sels[i] = Cursor(lineEnd(t, s.Head))
		}
	}
	e.win.SetSelections(sels, e.win.Primary())
	e.startInsert(e.ctx(), 0, false)
}

// insertShift indents or outdents each cursor's line once.
func insertShift(c *Context, outdent bool) {
	unit := []byte(c.e.Indent)
	if c.Buffer().Indent != "" {
		unit = []byte(c.Buffer().Indent)
	}
	prev := int64(-1)
	eachSelection(c, func(t text.Text, _ int, s Selection) edit {
		ls := lineStart(t, s.Head)
		if ls == prev {
			return edit{R: Range{s.Head, s.Head}, Cursor: s.Head}
		}
		prev = ls
		if outdent {
			n := outdentLen(t, ls, unit)
			return edit{R: Range{ls, ls + n}, Cursor: max(s.Head-n, ls)}
		}
		return edit{R: Range{ls, ls}, Ins: unit, Cursor: s.Head + int64(len(unit))}
	})
}

// markAutoIndent remembers the cursors' lines as holding indentation the
// editor inserted (o, O, cc, Enter), so it can be dropped if left
// unused, as in vim.
func (e *Editor) markAutoIndent(c *Context) {
	b := c.Buffer()
	if e.aiBuf != b {
		e.clearAutoIndent()
		e.aiBuf = b
	}
	t := b.Text()
	for _, s := range c.Window().Selections() {
		e.aiMarks = append(e.aiMarks, b.Marks().Add(lineStart(t, s.Head), text.Left))
	}
}

func (e *Editor) clearAutoIndent() {
	if e.aiBuf != nil {
		for _, m := range e.aiMarks {
			e.aiBuf.Marks().Remove(m)
		}
	}
	e.aiBuf, e.aiMarks = nil, nil
}

// dropUnusedIndent removes the inserted indentation of lines the
// cursors leave without having typed anything on them.
func (e *Editor) dropUnusedIndent(c *Context) {
	b := c.Buffer()
	if e.aiBuf != b || len(e.aiMarks) == 0 {
		e.clearAutoIndent()
		return
	}
	marked := map[int64]bool{}
	for _, m := range e.aiMarks {
		if off, ok := b.Marks().Get(m); ok {
			marked[off] = true
		}
	}
	e.clearAutoIndent()
	t := b.Text()
	var cs []Change
	for _, s := range c.Window().Selections() {
		ls, le := lineStart(t, s.Head), lineEnd(t, s.Head)
		if !marked[ls] || le == ls || s.Head != le || firstNonBlank(t, ls) < le {
			continue
		}
		if n := len(cs); n > 0 && cs[n-1].Off == ls {
			continue
		}
		cs = append(cs, Change{Off: ls, Del: le - ls})
	}
	if len(cs) > 0 {
		b.ReplaceMany(cs)
	}
}

// startInsert enters insert mode remembering where each cursor starts
// inserting, so a count repeats the text typed (3ix, 3ofoo).
func (e *Editor) startInsert(c *Context, count int, line bool) {
	e.clearInsertStart()
	if count > 1 {
		b := c.Buffer()
		e.insBuf, e.insCount, e.insLine = b, count, line
		t := b.Text()
		for _, s := range c.Window().Selections() {
			start := s.Head
			if line {
				start = lineStart(t, s.Head)
			}
			e.insMarks = append(e.insMarks, b.Marks().Add(start, text.Left))
		}
	}
	c.SetMode(e.Insert)
}

func (e *Editor) clearInsertStart() {
	if e.insBuf != nil {
		for _, m := range e.insMarks {
			e.insBuf.Marks().Remove(m)
		}
	}
	e.insBuf, e.insMarks, e.insCount, e.insLine = nil, nil, 0, false
}

// repeatInsert inserts what each cursor typed count-1 more times.
func (e *Editor) repeatInsert(c *Context) {
	defer e.clearInsertStart()
	b := c.Buffer()
	sels := c.Window().Selections()
	if e.insBuf != b || e.insCount < 2 || len(e.insMarks) != len(sels) {
		return
	}
	t := b.Text()
	edits := make([]edit, len(sels))
	for i, s := range sels {
		start, ok := b.Marks().Get(e.insMarks[i])
		if !ok || start > s.Head {
			return
		}
		typed, err := t.Bytes(start, s.Head-start)
		if err != nil {
			return
		}
		unit := typed
		at := s.Head
		if e.insLine {
			unit = append(lineBreak(t, lineEnd(t, s.Head)), typed...)
			at = lineEnd(t, s.Head)
		}
		if int64(len(unit))*int64(e.insCount) > maxRepeat {
			c.Message("count too large: %d copies", e.insCount)
			return
		}
		ins := bytes.Repeat(unit, e.insCount-1)
		edits[i] = edit{R: Range{at, at}, Ins: ins, Cursor: at + int64(len(ins))}
	}
	applyEdits(c, edits)
}

// maxRepeat bounds the text a count can produce (p, counted insert), so
// a mistyped count doesn't build gigabytes.
const maxRepeat = 64 << 20
