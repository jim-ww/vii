package editor

import (
	"bytes"
	"slices"
	"strings"

	"github.com/jim-ww/vii/text"
)

// Standard motions, operators, text objects and actions.

// endCol is the column kept after $, so vertical motions stay at line ends.
const endCol = 1 << 30

var (
	MotionLeft = &Motion{Name: "left", Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		t := c.Text()
		start, off := lineStart(t, p.Off), p.Off
		for ; n > 0 && off > start; n-- {
			off = prevCluster(t, off)
		}
		return Pos{off, -1}, off != p.Off
	}}
	MotionRight = &Motion{Name: "right", Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		t := c.Text()
		end, off := lineEnd(t, p.Off), p.Off
		for ; n > 0 && off < end; n-- {
			off = nextCluster(t, off)
		}
		return Pos{off, -1}, off != p.Off
	}}
	MotionDown = &Motion{Name: "down", Linewise: true, Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		return verticalFolds(c.Buffer(), p, n)
	}}
	MotionUp = &Motion{Name: "up", Linewise: true, Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		return verticalFolds(c.Buffer(), p, -n)
	}}
	// MotionNextLineStart and MotionPrevLineStart move count lines down
	// or up to the first non-blank (+, <CR>, -).
	MotionNextLineStart = &Motion{Name: "next-line-start", Linewise: true, Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		q, ok := verticalFolds(c.Buffer(), p, n)
		return Pos{firstNonBlank(c.Text(), q.Off), -1}, ok
	}}
	MotionPrevLineStart = &Motion{Name: "prev-line-start", Linewise: true, Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		q, ok := verticalFolds(c.Buffer(), p, -n)
		return Pos{firstNonBlank(c.Text(), q.Off), -1}, ok
	}}
	// MotionBack moves count characters left, continuing at the end of
	// the previous line (normal-mode <BS>).
	MotionBack = &Motion{Name: "back", Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		t := c.Text()
		off := p.Off
		for range max(n, 1) {
			if off == 0 {
				break
			}
			off = prevCluster(t, off)
			if r, _ := runeAt(t, off); (r == '\n' || r == '\r') && off > 0 && lineStart(t, off) != off {
				off = prevCluster(t, off) // onto the previous line's last character
			}
		}
		return Pos{off, -1}, off != p.Off
	}}
	MotionLineStart = &Motion{Name: "line-start", Fn: func(c *Context, p Pos, _ int) (Pos, bool) {
		return Pos{lineStart(c.Text(), p.Off), -1}, true
	}}
	MotionFirstNonBlank = &Motion{Name: "first-non-blank", Fn: func(c *Context, p Pos, _ int) (Pos, bool) {
		return Pos{firstNonBlank(c.Text(), p.Off), -1}, true
	}}
	MotionLineEnd = &Motion{Name: "line-end", Inclusive: true, Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		t := c.Text()
		off := p.Off
		if n > 1 {
			q, ok := vertical(t, Pos{off, 0}, n-1, c.Buffer().TabWidth())
			if !ok {
				return p, false
			}
			off = q.Off
		}
		start, end := lineStart(t, off), lineEnd(t, off)
		if start == end {
			return Pos{end, endCol}, n > 1
		}
		if c.e.visual() && c.e.op == nil && end < t.Size() {
			return Pos{end, endCol}, true // the line break too, as vim's v$
		}
		return Pos{prevCluster(t, end), endCol}, true
	}}
	MotionWordStart      = wordStart("word-start", class)
	MotionBigWordStart   = wordStart("WORD-start", bigClass)
	MotionWordBack       = wordBack("word-back", class)
	MotionBigWordBack    = wordBack("WORD-back", bigClass)
	MotionWordEnd        = wordEnd("word-end", class)
	MotionBigWordEnd     = wordEnd("WORD-end", bigClass)
	MotionWordEndBack    = wordEndBack("word-end-back", class)
	MotionBigWordEndBack = wordEndBack("WORD-end-back", bigClass)
	MotionFirstLine      = gotoLine("first-line", func(t text.Text) int64 { return 0 })
	MotionLastLine       = gotoLine("last-line", lastLine)
	TextObjectInnerWord  = &TextObject{Name: "inner-word", Fn: func(c *Context, s Selection, _ int) (Range, bool) {
		return wordObject(c.Text(), s.Head, false), true
	}}
	TextObjectAWord = &TextObject{Name: "a-word", Fn: func(c *Context, s Selection, _ int) (Range, bool) {
		return wordObject(c.Text(), s.Head, true), true
	}}
)

func vertical(t text.Text, p Pos, n, tw int) (Pos, bool) {
	col := p.Col
	if col < 0 {
		col = column(t, p.Off, tw)
	}
	line, err := t.LineOf(p.Off)
	if err != nil {
		return p, false
	}
	target := max(line+int64(n), 0)
	target = min(target, lastLineBefore(t, target))
	if target == line {
		return p, false
	}
	start, err := t.LineStart(target)
	if err != nil {
		return p, false
	}
	return Pos{atColumn(t, start, col, tw), col}, true
}

// verticalFolds is vertical with closed folds counting as one line.
func verticalFolds(b *Buffer, p Pos, n int) (Pos, bool) {
	t, tw := b.Text(), b.TabWidth()
	if !b.hasClosedFolds() {
		return vertical(t, p, n, tw)
	}
	col := p.Col
	if col < 0 {
		col = column(t, p.Off, tw)
	}
	line, err := t.LineOf(p.Off)
	if err != nil {
		return p, false
	}
	target, moved := b.linesDown(line, int64(n))
	if moved == 0 {
		return p, false
	}
	start, err := t.LineStart(target)
	if err != nil {
		return p, false
	}
	return Pos{atColumn(t, start, col, tw), col}, true
}

func gotoLine(name string, def func(text.Text) int64) *Motion {
	return &Motion{Name: name, Linewise: true, Jump: true, Fn: func(c *Context, p Pos, _ int) (Pos, bool) {
		t := c.Text()
		line := def(t)
		if c.Count > 0 {
			line = lastLineBefore(t, int64(c.Count-1))
		}
		start, err := t.LineStart(line)
		if err != nil {
			return p, false
		}
		return Pos{firstNonBlank(t, start), -1}, true
	}}
}

func bigClass(r rune) charClass {
	if class(r) == classSpace {
		return classSpace
	}
	return classWord
}

// wordEndBack moves to the end of the previous word (ge, gE); an empty
// line counts as a word.
func wordEndBack(name string, cls func(rune) charClass) *Motion {
	return &Motion{Name: name, Inclusive: true, Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		t := c.Text()
		off := p.Off
		for range n {
			if off == 0 {
				break
			}
			// Leave the current word.
			if r, _ := runeAt(t, off); cls(r) != classSpace {
				k := cls(r)
				for off > 0 {
					r, _ := runeBefore(t, off)
					if cls(r) != k || r == '\n' {
						break
					}
					off = prevCluster(t, off)
				}
			}
			// Back over blanks to the previous word's last character,
			// stopping on an empty line.
			for off > 0 {
				off = prevCluster(t, off)
				r, _ := runeAt(t, off)
				if isEmptyLine(t, off) || cls(r) != classSpace && r != '\n' && r != '\r' {
					break
				}
			}
		}
		return Pos{off, -1}, off != p.Off
	}}
}

func isEmptyLine(t text.Text, off int64) bool {
	r, _ := runeAt(t, off)
	return (r == '\n' || r == '\r') && lineStart(t, off) == off
}

func wordStart(name string, cls func(rune) charClass) *Motion {
	return &Motion{Name: name, Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		t := c.Text()
		size := t.Size()
		off := p.Off
		for i := 0; i < n && off < size; i++ {
			last := i == n-1
			// cw changes to the end of the word, like ce.
			if last && c.Operator() == OpChange {
				if r, _ := runeAt(t, off); cls(r) != classSpace {
					end := wordEndFrom(t, off, cls, false)
					return Pos{nextCluster(t, end), -1}, true
				}
			}
			r, sz := runeAt(t, off)
			if k := cls(r); k != classSpace {
				for off < size {
					r, sz = runeAt(t, off)
					if cls(r) != k || r == '\n' {
						break
					}
					off += int64(sz)
				}
			}
			// With an operator, the last word ends at the line end
			// rather than at the next line's first word.
			if last && c.Operator() != nil {
				if le := lineEnd(t, p.Off); le == lineStart(t, p.Off) && le == p.Off && le < size && c.Operator() != OpChange {
					// On an empty line the line itself goes (dw joins).
					return Pos{nextCluster(t, le), -1}, true
				} else if off <= le || lineEnd(t, off) == le {
					for off < le {
						if r, sz := runeAt(t, off); cls(r) == classSpace {
							off += int64(sz)
							continue
						}
						break
					}
					if off >= le {
						return Pos{le, -1}, true
					}
					return Pos{off, -1}, true
				}
			}
			for off < size {
				r, sz = runeAt(t, off)
				if r == '\n' {
					off += int64(sz)
					if isEmptyLine(t, off) {
						break
					}
					continue
				}
				if cls(r) != classSpace {
					break
				}
				off += int64(sz)
			}
		}
		return Pos{off, -1}, off != p.Off
	}}
}

func wordBack(name string, cls func(rune) charClass) *Motion {
	return &Motion{Name: name, Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		t := c.Text()
		off := p.Off
		for range n {
			if off == 0 {
				break
			}
			// Skip whitespace backwards, stopping at empty lines.
			for off > 0 {
				r, sz := runeBefore(t, off)
				if cls(r) != classSpace {
					break
				}
				off -= int64(sz)
				if isEmptyLine(t, off) && off != p.Off {
					break
				}
			}
			if isEmptyLine(t, off) && off != p.Off {
				continue
			}
			r, _ := runeBefore(t, off)
			k := cls(r)
			for off > 0 {
				r, sz := runeBefore(t, off)
				if cls(r) != k || r == '\n' {
					break
				}
				off -= int64(sz)
			}
		}
		return Pos{off, -1}, off != p.Off
	}}
}

func wordEnd(name string, cls func(rune) charClass) *Motion {
	return &Motion{Name: name, Inclusive: true, Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		t := c.Text()
		off := p.Off
		for range n {
			off = wordEndFrom(t, off, cls, true)
		}
		return Pos{off, -1}, off != p.Off
	}}
}

// wordEndFrom returns the last character of the word at or after off.
// With skip, a cursor already on a word end moves to the next word's end.
func wordEndFrom(t text.Text, off int64, cls func(rune) charClass, skip bool) int64 {
	size := t.Size()
	if skip {
		_, sz := runeAt(t, off)
		off += int64(sz)
	}
	for off < size {
		if r, sz := runeAt(t, off); cls(r) == classSpace {
			off += int64(sz)
			continue
		}
		break
	}
	if off >= size {
		return prevCluster(t, size)
	}
	r, sz := runeAt(t, off)
	k := cls(r)
	for {
		next, nsz := runeAt(t, off+int64(sz))
		if next < 0 || cls(next) != k || next == '\n' {
			return off
		}
		off += int64(sz)
		sz = nsz
	}
}

// wordObject returns the word or whitespace run at off; with around,
// trailing whitespace is included (leading if there is none).
func wordObject(t text.Text, off int64, around bool) Range {
	return wordObjectClass(t, off, around, class)
}

// edit is one change computed per selection: replace R with Ins, then put
// the cursor at Cursor (an offset in the text as if only this edit were
// applied).
type edit struct {
	R      Range
	Ins    []byte
	Cursor int64
}

// eachSelection applies f to every selection in buffer order. The edits
// must not overlap.
func eachSelection(c *Context, f func(t text.Text, i int, s Selection) edit) {
	b := c.Buffer()
	t := b.Text()
	sels := c.Window().Selections()
	edits := make([]edit, len(sels))
	for i, s := range sels {
		edits[i] = f(t, i, s)
	}
	applyEdits(c, edits)
}

// applyEdits applies non-overlapping edits in buffer order, puts a cursor
// at each edit's cursor position and returns those positions.
func applyEdits(c *Context, edits []edit) []int64 {
	out := make([]Selection, len(edits))
	pos := make([]int64, len(edits))
	cs := make([]Change, len(edits))
	var shift int64
	prevEnd := int64(0)
	for i, e := range edits {
		// Overlapping edits (several cursors deleting the same text) are
		// clipped to what the earlier ones left.
		if e.R.Start < prevEnd {
			e.R.Start = min(prevEnd, e.R.End)
			if e.R.End < prevEnd {
				e.R.End = prevEnd
				e.R.Start = prevEnd
			}
			e.Cursor = max(e.Cursor, e.R.Start)
		}
		// A cursor inside an earlier edit's text goes past it.
		e.Cursor = max(e.Cursor, prevEnd)
		prevEnd = e.R.End
		cs[i] = Change{Off: e.R.Start, Del: e.R.End - e.R.Start, Ins: e.Ins}
		pos[i] = e.Cursor + shift
		out[i] = Cursor(pos[i])
		shift += int64(len(e.Ins)) - (e.R.End - e.R.Start)
	}
	c.Buffer().ReplaceMany(cs)
	c.Window().SetSelections(out, c.Window().Primary())
	return pos
}

// Standard operators. Their functions are set in init because they
// refer to the operators themselves.
var (
	OpDelete = &Operator{Name: "delete"}
	OpChange = &Operator{Name: "change"}
	OpYank   = &Operator{Name: "yank"}
)

func init() {
	OpDelete.Fn = opDelete
	OpChange.Fn = opChange
	OpYank.Fn = opYank
}

func opDelete(c *Context, ranges []Range, linewise bool) {
	c.Store(OpDelete, ranges, linewise)
	edits := make([]edit, len(ranges))
	for i, r := range ranges {
		edits[i] = edit{R: r, Cursor: r.Start}
	}
	applyEdits(c, edits)
	if linewise {
		t := c.Text()
		sels := c.Window().Selections()
		for i, s := range sels {
			p := s.Head
			// Deleting the last lines leaves the cursor on the line break
			// before them; go to the start of that line.
			if p > 0 && p == t.Size() {
				p--
			}
			sels[i] = Cursor(firstNonBlank(t, p))
		}
		c.Window().SetSelections(sels, c.Window().Primary())
	}
}

func opChange(c *Context, ranges []Range, linewise bool) {
	c.Store(OpChange, ranges, linewise)
	t := c.Text()
	edits := make([]edit, len(ranges))
	for i, r := range ranges {
		if linewise {
			r = innerLines(t, r)
		}
		edits[i] = edit{R: r, Cursor: r.Start}
	}
	applyEdits(c, edits)
	if linewise {
		c.e.markAutoIndent(c)
	}
	c.SetMode(c.e.Insert)
}

// opYank stores text in a register. The cursor goes to the start of
// the yanked text, except that linewise yanks keep it on its line when
// the line is the first one yanked (yy, yj).
func opYank(c *Context, ranges []Range, linewise bool) {
	c.Store(OpYank, ranges, linewise)
	t := c.Text()
	sels := c.Window().Selections()
	for i, s := range sels {
		// A charwise yank after the cursor (an object found ahead, like
		// ya( outside parentheses) moves there too.
		if !linewise && len(ranges) == len(sels) && ranges[i].Start > s.Head {
			sels[i] = Cursor(ranges[i].Start)
			continue
		}
		for _, r := range ranges {
			if r.Start > s.Head || s.Head > r.End {
				continue
			}
			if !linewise || lineStart(t, s.Head) != lineStart(t, r.Start) && byteAt(t, r.Start) != '\n' {
				sels[i] = Cursor(r.Start)
			}
			break
		}
	}
	c.Window().SetSelections(sels, c.Window().Primary())
}

// put inserts a register's content at every cursor, count times; after
// the cursor (or below the line) unless before.
// put puts a register's text after (or before) each cursor; with after,
// the cursor goes just past the text (gp, gP).
func put(c *Context, count int, before bool, after ...bool) {
	r, err := c.GetRegister(c.Register())
	if err != nil {
		c.Message("clipboard: %v", err)
	}
	putRegister(c, r, err, count, before, len(after) > 0 && after[0])
}

func putRegister(c *Context, r Register, err error, count int, before, past bool) {
	if len(r.Values) == 0 {
		if err == nil {
			c.Message("register is empty")
		}
		return
	}
	n := len(c.Window().Selections())
	if int64(len(r.Joined()))*int64(max(count, 1)) > maxRepeat {
		c.Message("count too large: %d copies", count)
		return
	}
	if r.Block && len(r.Values) != n && n == 1 {
		putBlock(c, r, count, before)
		return
	}
	eachSelection(c, func(t text.Text, i int, s Selection) edit {
		v := r.Joined()
		if len(r.Values) == n {
			v = r.Values[i]
		}
		v = bytes.Repeat(v, max(count, 1))
		if r.Linewise {
			e := putLines(t, s.Head, v, before)
			if past {
				e.Cursor = e.R.Start + int64(len(e.Ins))
				if bytes.HasPrefix(e.Ins, []byte("\n")) && !bytes.HasSuffix(e.Ins, []byte("\n")) {
					e.Cursor = e.R.Start + int64(len(e.Ins)) // no line after the put lines: stay at their end
				}
			}
			return e
		}
		at := s.Head
		if !before && at < lineEnd(t, at) {
			at = nextCluster(t, at)
		}
		cur := at
		if len(v) > 0 {
			cur = at + int64(len(v)) - int64(lastClusterLen(v))
		}
		if past {
			cur = at + int64(len(v))
		}
		return edit{R: Range{at, at}, Ins: v, Cursor: cur}
	})
}

// putLines inserts whole lines (v ends with a line break) below or above
// the line containing off; the cursor goes to the first non-blank.
func putLines(t text.Text, off int64, v []byte, above bool) edit {
	if t.Size() == 0 {
		return edit{R: Range{0, 0}, Ins: v, Cursor: indentLen(v)} // an empty buffer gets the lines as they are
	}
	at := lineStart(t, off)
	if !above {
		end := lineEnd(t, off)
		if end == t.Size() {
			// Last line without a break: add one before the lines
			// instead of after them.
			v = append(lineBreak(t, end), bytes.TrimSuffix(v, []byte("\n"))...)
			v = bytes.TrimSuffix(v, []byte("\r"))
			at = end
			cur := at + int64(len(lineBreak(t, end)))
			return edit{R: Range{at, at}, Ins: v, Cursor: cur + indentLen(v[len(lineBreak(t, end)):])}
		}
		at = nextCluster(t, end)
	}
	return edit{R: Range{at, at}, Ins: v, Cursor: at + indentLen(v)}
}

// putIndented puts a linewise register with its lines shifted so the
// first one gets the cursor line's indentation (]p, [p); other text is
// put as by p and P.
func putIndented(c *Context, count int, before bool) {
	r, err := c.GetRegister(c.Register())
	if err != nil {
		c.Message("clipboard: %v", err)
	}
	if r.Linewise && len(r.Values) > 0 {
		t := c.Text()
		tw := c.Buffer().TabWidth()
		head := c.Window().Selections()[c.Window().Primary()].Head
		ls := lineStart(t, head)
		want := column(t, firstNonBlank(t, ls), tw)
		unit := c.indentUnit()
		vals := make([][]byte, len(r.Values))
		for i, v := range r.Values {
			lines := strings.Split(string(v), "\n")
			have := -1
			for _, l := range lines {
				if strings.TrimSpace(l) != "" {
					have = strWidth(l[:len(l)-len(strings.TrimLeft(l, " \t"))], 0, tw)
					break
				}
			}
			for k, l := range lines {
				body := strings.TrimLeft(l, " \t")
				if have < 0 || body == "" {
					continue
				}
				w := max(strWidth(l[:len(l)-len(body)], 0, tw)+want-have, 0)
				lines[k] = indentString(w, unit, tw) + body
			}
			vals[i] = []byte(strings.Join(lines, "\n"))
		}
		r = Register{Values: vals, Linewise: true}
	}
	putRegister(c, r, err, count, before, false)
}

// indentString returns indentation width columns wide: tabs and spaces
// if unit is a tab, else spaces.
func indentString(width int, unit string, tw int) string {
	if unit == "\t" && tw > 0 {
		return strings.Repeat("\t", width/tw) + strings.Repeat(" ", width%tw)
	}
	return strings.Repeat(" ", width)
}

func indentLen(b []byte) int64 {
	n := 0
	for n < len(b) && (b[n] == ' ' || b[n] == '\t') {
		n++
	}
	return int64(n)
}

func lastClusterLen(b []byte) int {
	t := text.FromBytes(b)
	return int(t.Size() - prevCluster(t, t.Size()))
}

// innerLines narrows a linewise range to the line contents, keeping the
// first line's indentation and the final line break.
func innerLines(t text.Text, r Range) Range {
	start, end := r.Start, r.End
	if b := byteAt(t, start); (b == '\n' || b == '\r') && end == t.Size() && start != lineStart(t, start) {
		start = nextCluster(t, start) // range began with the break before the lines
	}
	if end > start && byteAt(t, end-1) == '\n' {
		end = lineEnd(t, end-1)
	}
	return Range{min(firstNonBlank(t, start), end), end}
}

func action(name string, fn func(c *Context, count int)) *Action {
	return &Action{Name: name, Fn: fn}
}

// Operate applies op to the range of motion m from every cursor, using
// the context's count.
func (c *Context) Operate(op *Operator, m *Motion) {
	saved := c.e.op
	c.e.op = op
	c.e.operate(c.e.motionRangesLinewise(c, m))
	c.e.op = saved
}

var (
	ActionDeleteChar     = action("delete-char", func(c *Context, _ int) { c.Operate(OpDelete, MotionRight) })
	ActionDeleteCharBack = action("delete-char-back", func(c *Context, _ int) { c.Operate(OpDelete, MotionLeft) })
	ActionDeleteToEnd    = action("delete-to-end", func(c *Context, _ int) { c.Operate(OpDelete, MotionLineEnd) })
	ActionChangeToEnd    = action("change-to-end", func(c *Context, _ int) { c.Operate(OpChange, MotionLineEnd) })
	ActionInsert         = action("insert", func(c *Context, n int) { c.e.startInsert(c, n, false) })
	ActionAppend         = action("append", func(c *Context, n int) {
		eachSelection(c, func(t text.Text, _ int, s Selection) edit {
			p := s.Head
			if p < lineEnd(t, p) {
				p = nextCluster(t, p)
			}
			return edit{R: Range{p, p}, Cursor: p}
		})
		c.e.startInsert(c, n, false)
	})
	ActionInsertLineStart = action("insert-line-start", func(c *Context, n int) {
		eachSelection(c, func(t text.Text, _ int, s Selection) edit {
			p := firstNonBlank(t, s.Head)
			return edit{R: Range{p, p}, Cursor: p}
		})
		c.e.startInsert(c, n, false)
	})
	ActionAppendLineEnd = action("append-line-end", func(c *Context, n int) {
		eachSelection(c, func(t text.Text, _ int, s Selection) edit {
			p := lineEnd(t, s.Head)
			return edit{R: Range{p, p}, Cursor: p}
		})
		c.e.startInsert(c, n, false)
	})
	ActionOpenBelow = action("open-below", func(c *Context, n int) {
		eachSelection(c, func(t text.Text, _ int, s Selection) edit {
			end := lineEnd(t, s.Head)
			ins := append(lineBreak(t, end), c.e.autoIndent(t, s.Head, false)...)
			return edit{R: Range{end, end}, Ins: ins, Cursor: end + int64(len(ins))}
		})
		c.e.markAutoIndent(c)
		c.e.startInsert(c, n, true)
	})
	ActionOpenAbove = action("open-above", func(c *Context, n int) {
		eachSelection(c, func(t text.Text, _ int, s Selection) edit {
			start := lineStart(t, s.Head)
			ind := c.e.autoIndent(t, s.Head, true)
			ins := append(ind, lineBreak(t, lineEnd(t, s.Head))...)
			return edit{R: Range{start, start}, Ins: ins, Cursor: start + int64(len(ind))}
		})
		c.e.markAutoIndent(c)
		c.e.startInsert(c, n, true)
	})
	ActionUndo    = historyAction("undo", (*Buffer).Undo, "already at oldest change")
	ActionRedo    = historyAction("redo", (*Buffer).Redo, "already at newest change")
	ActionBack    = historyAction("undo-back", (*Buffer).Back, "already at oldest change")
	ActionForward = historyAction("undo-forward", (*Buffer).Forward, "already at newest change")
	ActionPut     = action("put", func(c *Context, n int) { put(c, n, false) })
	// ActionPutIndented and ActionPutIndentedBefore put lines with their
	// indentation changed to the cursor line's (]p, [p).
	ActionPutIndented       = action("put-indented", func(c *Context, n int) { putIndented(c, n, false) })
	ActionPutIndentedBefore = action("put-indented-before", func(c *Context, n int) { putIndented(c, n, true) })
	ActionPutBefore         = action("put-before", func(c *Context, n int) { put(c, n, true) })
	// ActionPutAfter and ActionPutBeforeAfter put and leave the cursor
	// just past the text (gp, gP).
	ActionPutAfter       = action("put-past", func(c *Context, n int) { put(c, n, false, true) })
	ActionPutBeforeAfter = action("put-before-past", func(c *Context, n int) { put(c, n, true, true) })
	// ActionInsertLast inserts where insert mode was last left (gi).
	ActionInsertLast = action("insert-last", func(c *Context, n int) {
		if off, ok := c.Buffer().mark('^'); ok {
			c.Window().SetSelections([]Selection{Cursor(min(off, c.Text().Size()))}, 0)
		}
		c.e.startInsert(c, n, false)
	})
	// MotionLastNonBlank moves to the last non-blank of the line (g_).
	MotionLastNonBlank = &Motion{Name: "last-non-blank", Inclusive: true, Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		t := c.Text()
		off := p.Off
		if n > 1 {
			q, ok := vertical(t, Pos{off, 0}, n-1, c.Buffer().TabWidth())
			if !ok {
				return p, false
			}
			off = q.Off
		}
		ls, end := lineStart(t, off), lineEnd(t, off)
		for end > ls && isBlank(byteAt(t, end-1)) {
			end--
		}
		if end > ls {
			end = prevCluster(t, end)
		}
		return Pos{end, -1}, true
	}}
	ActionYankLine  = action("yank-line", func(c *Context, _ int) { c.Operate(OpYank, motionLines) })
	ActionQuit      = action("quit", func(c *Context, _ int) { c.Execute("q!") })
	ActionWriteQuit = action("write-quit", func(c *Context, _ int) { c.Execute("x") })

	ActionNormalMode = action("normal-mode", func(c *Context, _ int) {
		c.e.storeTyped()
		c.e.dropUnusedIndent(c)
		c.e.repeatInsert(c)
		c.Buffer().setMark('^', c.Window().Selections()[c.Window().Primary()].Head)
		eachSelection(c, func(t text.Text, _ int, s Selection) edit {
			p := s.Head
			if p > lineStart(t, p) {
				p = prevCluster(t, p)
			}
			return edit{R: Range{p, p}, Cursor: p}
		})
		if c.e.blockCursors {
			c.e.blockCursors = false
			c.Window().SetSelections(c.Window().Selections()[:1], 0)
		}
		c.SetMode(c.e.Normal)
	})
	ActionInsertBackspace = action("insert-backspace", func(c *Context, _ int) {
		eachSelection(c, func(t text.Text, _ int, s Selection) edit {
			p := prevCluster(t, s.Head)
			return edit{R: Range{p, s.Head}, Cursor: p}
		})
	})
	ActionInsertDelete = action("insert-delete", func(c *Context, _ int) {
		eachSelection(c, func(t text.Text, _ int, s Selection) edit {
			return edit{R: Range{s.Head, nextCluster(t, s.Head)}, Cursor: s.Head}
		})
	})
	ActionInsertNewline = action("insert-newline", func(c *Context, _ int) {
		eachSelection(c, func(t text.Text, _ int, s Selection) edit {
			ins := append(lineBreak(t, lineEnd(t, s.Head)), c.e.autoIndent(t, s.Head, false)...)
			// If only blanks precede the cursor, they would be left
			// trailing; the indentation moves to the new line instead.
			start := s.Head
			if firstNonBlank(t, s.Head) >= s.Head {
				start = lineStart(t, s.Head)
			}
			return edit{R: Range{start, s.Head}, Ins: ins, Cursor: start + int64(len(ins))}
		})
		c.e.markAutoIndent(c)
	})
	// ActionInsertDeleteWord deletes the word before each cursor (<C-w>);
	// at a line start it joins with the previous line.
	ActionInsertDeleteWord = action("insert-delete-word", func(c *Context, _ int) {
		eachSelection(c, func(t text.Text, _ int, s Selection) edit {
			start, ls := s.Head, lineStart(t, s.Head)
			if start == ls {
				p := prevCluster(t, start)
				return edit{R: Range{p, start}, Cursor: p}
			}
			for start > ls && isBlank(byteAt(t, start-1)) {
				start--
			}
			if start > ls {
				r, _ := runeBefore(t, start)
				k := class(r)
				for start > ls {
					r, sz := runeBefore(t, start)
					if class(r) != k {
						break
					}
					start -= int64(sz)
				}
			}
			return edit{R: Range{start, s.Head}, Cursor: start}
		})
	})
	// ActionInsertDeleteLine deletes from each cursor back to the
	// indentation, or to the line start if already there (<C-u>).
	ActionInsertDeleteLine = action("insert-delete-line", func(c *Context, _ int) {
		eachSelection(c, func(t text.Text, _ int, s Selection) edit {
			start := firstNonBlank(t, s.Head)
			if start >= s.Head {
				start = lineStart(t, s.Head)
			}
			return edit{R: Range{start, s.Head}, Cursor: start}
		})
	})
	// ActionInsertIndent and ActionInsertOutdent indent and outdent the
	// cursors' lines by one unit in insert mode (<C-t>, <C-d>); the
	// cursors stay on their text.
	ActionInsertIndent  = action("insert-indent", func(c *Context, _ int) { insertShift(c, false) })
	ActionInsertOutdent = action("insert-outdent", func(c *Context, _ int) { insertShift(c, true) })
	// ActionInsertNormalOnce runs one normal-mode command and returns to
	// insert mode (<C-o>).
	ActionInsertNormalOnce = &Action{Name: "insert-normal-once", NoRepeat: true, Fn: func(c *Context, _ int) {
		e := c.e
		e.dropUnusedIndent(c)
		e.repeatInsert(c)
		w := c.Window()
		c.Buffer().setMark('^', w.Selections()[w.Primary()].Head)
		c.SetMode(e.Normal)
		e.insertOnce, e.insertOnceArmed = true, true
		// Cursors past their line's end go onto its last character, and
		// back after it if the command leaves them there, as in vim.
		t := c.Text()
		e.insertOnceEOL = e.insertOnceEOL[:0]
		for _, s := range w.Selections() {
			if p := s.Head; p > lineStart(t, p) && p == lineEnd(t, p) {
				e.insertOnceEOL = append(e.insertOnceEOL, prevCluster(t, p))
			}
		}
		e.clampCursors()
	}}
	// ActionInsertLastInserted inserts the text inserted last (<C-a>).
	ActionInsertLastInserted = action("insert-last-inserted", func(c *Context, _ int) {
		r, _ := c.e.Registers.Get('.')
		if v := r.Joined(); len(v) > 0 {
			c.e.insertAtCursors(v)
		}
	})
	// ActionInsertBelowChar and ActionInsertAboveChar insert the
	// character at the cursor's column in the line below or above
	// (<C-e>, <C-y>).
	ActionInsertBelowChar = action("insert-char-below", func(c *Context, _ int) { insertNearChar(c, 1) })
	ActionInsertAboveChar = action("insert-char-above", func(c *Context, _ int) { insertNearChar(c, -1) })
	// ActionInsertRegister inserts a register's content at each cursor
	// (<C-r>x).
	// ActionRedraw clears and redraws the screen (<C-l>), for a terminal
	// that drew something differently than expected.
	ActionRedraw = &Action{Name: "redraw", NoRepeat: true, Fn: func(c *Context, _ int) { c.e.redraw = true }}
	// ActionInsertLiteral inserts the next key's character as it is
	// (<C-v><Tab> inserts a tab whatever the indentation unit).
	ActionInsertLiteral = &Action{Name: "insert-literal", Arg: true, Fn: func(c *Context, _ int) {
		c.e.insertAtCursors([]byte(string(c.Arg())))
	}}
	ActionInsertRegister = &Action{Name: "insert-register", Arg: true, Fn: func(c *Context, _ int) {
		r, err := c.GetRegister(c.Arg())
		if err != nil {
			c.Message("clipboard: %v", err)
		}
		n := len(c.Window().Selections())
		eachSelection(c, func(t text.Text, i int, s Selection) edit {
			v := r.Joined()
			if len(r.Values) == n {
				v = r.Values[i]
			}
			return edit{R: Range{s.Head, s.Head}, Ins: v, Cursor: s.Head + int64(len(v))}
		})
	}}
	ActionSuspend   = &Action{Name: "suspend", NoRepeat: true, Fn: func(c *Context, _ int) { c.e.suspend = true }}
	ActionInsertTab = action("insert-tab", func(c *Context, _ int) { c.e.insertAtCursors([]byte{'\t'}) })
)

// Dot-repeat and macro actions. ActionRecordMacro is set in init
// because the editor compares bindings against it.
var (
	ActionRepeat = &Action{Name: "repeat", NoRepeat: true, Fn: func(c *Context, count int) {
		c.e.repeat(count)
	}}
	ActionRecordMacro = &Action{Name: "record-macro", Arg: true, NoRepeat: true}
	ActionPlayMacro   = &Action{Name: "play-macro", Arg: true, NoRepeat: true, Fn: func(c *Context, count int) {
		c.e.playMacro(c.Arg(), count)
	}}
)

func init() {
	ActionRecordMacro.Fn = func(c *Context, _ int) { c.e.startMacro(c.Arg()) }
}

func historyAction(name string, f func(*Buffer) ([]text.Edit, bool), fail string) *Action {
	a := action(name, func(c *Context, count int) {
		for range max(count, 1) {
			edits, ok := f(c.Buffer())
			if !ok {
				c.Message("%s", fail)
				return
			}
			// One cursor goes to the start of the change, like vim.
			if w := c.Window(); len(w.sels) == 1 && len(edits) > 0 {
				start := edits[0].Off
				for _, e := range edits {
					start = min(start, e.Off)
				}
				w.SetSelections([]Selection{Cursor(start)}, 0)
			}
		}
	})
	a.NoRepeat = true
	return a
}

// lineBreak returns the line break used at end (a line's end offset):
// the existing one, or "\n" for an unterminated last line.
func lineBreak(t text.Text, end int64) []byte {
	if byteAt(t, end) == '\r' {
		return []byte("\r\n")
	}
	return []byte("\n")
}

// indent returns the leading whitespace of the line containing off.
func indent(t text.Text, off int64) []byte {
	start := lineStart(t, off)
	b, _ := t.Bytes(start, firstNonBlank(t, off)-start)
	return b
}

// CopyIndent is the default AutoIndent: a new line gets the indentation
// of the line it is opened from.
func CopyIndent(t text.Text, off int64, _ bool) []byte { return indent(t, off) }

func (e *Editor) autoIndent(t text.Text, off int64, above bool) []byte {
	if e.AutoIndent == nil {
		return nil
	}
	return e.AutoIndent(t, off, above)
}

func installDefaults(e *Editor) {
	must := func(err error) {
		if err != nil {
			panic(err)
		}
	}
	for keys, m := range map[string]*Motion{
		"h": MotionLeft, "<Left>": MotionLeft, "l": MotionRight, "<Right>": MotionRight,
		"j": MotionDown, "<Down>": MotionDown, "k": MotionUp, "<Up>": MotionUp,
		"+": MotionNextLineStart, "<CR>": MotionNextLineStart, "-": MotionPrevLineStart, "<BS>": MotionBack,
		"g_": MotionLastNonBlank,
		"0":  MotionLineStart, "<Home>": MotionLineStart, "^": MotionFirstNonBlank,
		"$": MotionLineEnd, "<End>": MotionLineEnd,
		"w": MotionWordStart, "W": MotionBigWordStart, "b": MotionWordBack, "B": MotionBigWordBack,
		"e": MotionWordEnd, "E": MotionBigWordEnd, "ge": MotionWordEndBack, "gE": MotionBigWordEndBack, "gg": MotionFirstLine, "G": MotionLastLine,
		"f": MotionFindForward, "F": MotionFindBackward, "t": MotionTillForward, "T": MotionTillBackward,
		";": MotionRepeatFind, ",": MotionReverseFind, "%": MotionPercent,
		"}": MotionParagraphForward, "{": MotionParagraphBackward,
	} {
		must(e.Motion(keys, m))
	}
	must(e.TextObject("iw", TextObjectInnerWord))
	must(e.TextObject("aw", TextObjectAWord))
	for _, q := range []byte{'"', '\'', '`'} {
		must(e.TextObject("i"+string(q), quoteObject(q, false)))
		must(e.TextObject("a"+string(q), quoteObject(q, true)))
	}
	for _, br := range []struct {
		open, close byte
		alias       string
	}{
		{'(', ')', "b"}, {'[', ']', ""}, {'{', '}', "B"}, {'<', '>', ""},
	} {
		in, around := bracketObject(br.open, br.close, false, true), bracketObject(br.open, br.close, true, true)
		for _, k := range []string{string(br.open), string(br.close), br.alias} {
			if k == "" {
				continue
			}
			if k == "<" {
				k = "<lt>"
			}
			must(e.TextObject("i"+k, in))
			must(e.TextObject("a"+k, around))
		}
	}
	installObjects2(e, must)
	installMotions2(e, must)
	installChanges(e, must)
	must(e.TextObject("ip", paragraphObject(false)))
	must(e.TextObject("ap", paragraphObject(true)))
	for keys, op := range map[string]*Operator{
		"d": OpDelete, "c": OpChange, "y": OpYank,
		">": OpIndent, "<lt>": OpOutdent, "gu": OpLower, "gU": OpUpper, "g~": OpToggleCase,
	} {
		must(e.Operator(keys, op))
	}
	installVisual(e, must)
	installReplace(e, must)
	installQuickfix(e, must)
	installFolds(e, must)
	installExCommands(e, must)
	installInspect(e, must)
	installWordComplete(e, must)
	installHealth(e, must)
	installCommandComplete(e, must)
	installPrompt(e, must)
	installCommands(e, must)
	installMulti(e, must)
	installScroll(e, must)
	installIncrement(e, must)
	must(e.Operator("=", OpReindent))
	must(e.Operator("gq", OpFormat))
	must(e.Operator("gw", OpFormatKeep))
	installMarks(e, must)
	installWindows(e, must)
	installDiagnostics(e, must)
	for keys, a := range map[string]*Action{
		"x": ActionDeleteChar, "<Del>": ActionDeleteChar, "X": ActionDeleteCharBack,
		"D": ActionDeleteToEnd, "C": ActionChangeToEnd,
		"i": ActionInsert, "a": ActionAppend, "I": ActionInsertLineStart, "A": ActionAppendLineEnd,
		"o": ActionOpenBelow, "O": ActionOpenAbove,
		"u": ActionUndo, "<C-r>": ActionRedo, "g-": ActionBack, "g+": ActionForward,
		"p": ActionPut, "P": ActionPutBefore, "Y": ActionYankLine,
		"gp": ActionPutAfter, "gP": ActionPutBeforeAfter, "]p": ActionPutIndented, "[p": ActionPutIndentedBefore, "[P": ActionPutIndentedBefore, "]P": ActionPutIndentedBefore, "gi": ActionInsertLast, "gf": ActionGotoFile, "gx": ActionOpenExternal,
		"r": ActionReplace, "~": ActionToggleCase, "J": ActionJoin, "gJ": ActionJoinRaw,
		"s": ActionSubstitute, "S": ActionSubstituteLine,
		"v": ActionVisual, "V": ActionVisualLine, "<C-v>": ActionVisualBlock, "gv": ActionReselect,
		".": ActionRepeat, "q": ActionRecordMacro, "@": ActionPlayMacro,
		"<C-l>": ActionRedraw, "K": ActionKeyword, "U": ActionUndoLine, "ZQ": ActionQuit, "<C-z>": ActionSuspend, "ZZ": ActionWriteQuit,
	} {
		must(e.Normal.Keys.Bind(keys, a))
	}
	for keys, a := range map[string]*Action{
		"<Esc>": ActionNormalMode, "<BS>": ActionInsertBackspace, "<Del>": ActionInsertDelete,
		"<CR>": ActionInsertNewline, "<Tab>": ActionInsertTab,
		"<C-w>": ActionInsertDeleteWord, "<C-u>": ActionInsertDeleteLine, "<C-r>": ActionInsertRegister,
		"<C-v>": ActionInsertLiteral, "<C-t>": ActionInsertIndent, "<C-d>": ActionInsertOutdent,
		"<C-o>": ActionInsertNormalOnce, "<C-a>": ActionInsertLastInserted,
		"<C-e>": ActionInsertBelowChar, "<C-y>": ActionInsertAboveChar,
	} {
		must(e.Insert.Keys.Bind(keys, a))
	}
	for keys, m := range map[string]*Motion{
		"<Left>": MotionLeft, "<Right>": MotionRight, "<Up>": MotionUp, "<Down>": MotionDown,
		"<Home>": MotionLineStart, "<End>": MotionLineEnd,
	} {
		must(e.Insert.Keys.Bind(keys, m))
	}
}

// trackTyped marks where inserting started, once insert mode begins.
func (e *Editor) trackTyped() {
	if !e.inserting() {
		e.dropTyped()
		return
	}
	if e.typedBuf == nil {
		b := e.win.buf
		e.typedBuf = b
		e.typedFrom = b.Marks().Add(e.win.Selections()[e.win.primary].Head, text.Left)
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
	head := e.win.Selections()[e.win.primary].Head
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
