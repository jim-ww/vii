package editor

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jim-ww/vii/text"
)

// Multiple selections: keys to add and remove selections, and sam-style
// structural regular expressions.

// selectionsFromRanges turns half-open ranges into inclusive selections
// and enters visual mode.
func (e *Editor) selectRanges(ranges []Range, primary int) {
	t := e.win.buf.Text()
	sels := make([]Selection, 0, len(ranges))
	for _, r := range ranges {
		if r.End <= r.Start {
			continue
		}
		sels = append(sels, Selection{r.Start, prevCluster(t, r.End)})
	}
	if len(sels) == 0 {
		return
	}
	e.win.SetSelections(sels, min(primary, len(sels)-1))
	if !e.visual() {
		e.mode = e.Visual
	} else if e.mode == e.Prompt {
		e.prompt.from = e.Visual
	}
}

// nextMatch finds the next occurrence of the primary selection's text
// after the last selection, wrapping, skipping existing selections.
func (e *Editor) nextMatch() (Range, bool) {
	t := e.win.buf.Text()
	sels := e.win.Selections()
	p := sels[e.win.primary]
	b, err := t.Bytes(p.Start(), nextCluster(t, p.End())-p.Start())
	if err != nil || len(b) == 0 {
		return Range{}, false
	}
	re, err := compilePattern(regexp.QuoteMeta(string(b)))
	if err != nil {
		return Range{}, false
	}
	from := p.End()
	for range len(sels) + 1 {
		r, ok, _, err := searchForward(t, re, from)
		if err != nil || !ok {
			return Range{}, false
		}
		taken := false
		for _, s := range sels {
			if s.Start() == r.Start {
				taken = true
			}
		}
		if !taken {
			return r, true
		}
		from = r.Start
	}
	return Range{}, false
}

func (e *Editor) addSelection(r Range) {
	t := e.win.buf.Text()
	s := Selection{r.Start, prevCluster(t, r.End)}
	sels := append(e.win.Selections(), s)
	e.win.SetSelections(sels, len(sels)-1)
}

var (
	// ActionSelectWord selects the word under each cursor.
	ActionSelectWord = &Action{Name: "select-word", NoRepeat: true, Fn: func(c *Context, _ int) {
		t := c.Text()
		var ranges []Range
		for _, s := range c.Window().Selections() {
			ranges = append(ranges, wordObject(t, s.Head, false))
		}
		c.e.selectRanges(ranges, c.Window().Primary())
	}}
	// ActionSelectNext adds the next occurrence of the primary
	// selection's text as the new primary selection.
	ActionSelectNext = &Action{Name: "select-next", NoRepeat: true, Fn: func(c *Context, _ int) {
		if r, ok := c.e.nextMatch(); ok {
			c.e.addSelection(r)
		} else {
			c.Message("no more matches")
		}
	}}
	// ActionSkipNext replaces the primary selection with the next
	// occurrence of its text.
	ActionSkipNext = &Action{Name: "skip-next", NoRepeat: true, Fn: func(c *Context, _ int) {
		r, ok := c.e.nextMatch()
		if !ok {
			c.Message("no more matches")
			return
		}
		w := c.Window()
		sels := w.Selections()
		if len(sels) == 1 {
			w.SetSelections([]Selection{{r.Start, prevCluster(c.Text(), r.End)}}, 0)
			return
		}
		sels = append(sels[:w.primary], sels[w.primary+1:]...)
		w.SetSelections(sels, 0)
		c.e.addSelection(r)
	}}
	// ActionRemovePrimary removes the primary selection; the previous
	// one becomes primary.
	ActionRemovePrimary = &Action{Name: "remove-primary", NoRepeat: true, Fn: func(c *Context, _ int) {
		w := c.Window()
		sels := w.Selections()
		if len(sels) < 2 {
			return
		}
		i := w.primary
		sels = append(sels[:i], sels[i+1:]...)
		w.SetSelections(sels, max(i-1, 0))
	}}
	ActionCursorBelow = &Action{Name: "cursor-below", NoRepeat: true, Fn: func(c *Context, n int) { c.e.addCursorVertical(max(n, 1)) }}
	ActionCursorAbove = &Action{Name: "cursor-above", NoRepeat: true, Fn: func(c *Context, n int) { c.e.addCursorVertical(-max(n, 1)) }}
	// ActionKeepPrimary drops every selection but the primary one.
	ActionKeepPrimary = &Action{Name: "keep-primary", NoRepeat: true, Fn: func(c *Context, _ int) {
		w := c.Window()
		w.SetSelections([]Selection{w.PrimarySelection()}, 0)
	}}
)

// addCursorVertical adds a cursor n lines below the last selection (or
// above the first), at the primary cursor's column.
func (e *Editor) addCursorVertical(n int) {
	t := e.win.buf.Text()
	sels := e.win.Selections()
	from := sels[len(sels)-1]
	if n < 0 {
		from = sels[0]
	}
	col := e.win.col(e.win.primary)
	if col < 0 {
		col = column(t, sels[e.win.primary].Head, e.win.buf.TabWidth())
	}
	p, ok := vertical(t, Pos{from.Head, col}, n, e.win.buf.TabWidth())
	if !ok {
		e.failed = true
		return
	}
	cols := make([]int, len(sels)+1)
	for i := range cols {
		cols[i] = col
	}
	sels = append(sels, Cursor(p.Off))
	e.win.SetSelections(sels, len(sels)-1)
	e.win.setCols(cols)
}

// Structural regular expressions (sam, vis):
//
//	x/re/ cmd   select each match of re in each range
//	x cmd       select each line in each range
//	y/re/ cmd   select the text between matches
//	g/re/ cmd   keep ranges containing a match
//	v/re/ cmd   keep ranges without a match
//	c/text/     replace each range with text
//	i/text/     insert text before each range
//	a/text/     append text after each range
//	d           delete each range
//
// From visual mode the ranges are the selections. Otherwise x and y start
// from the whole text, and g and v from its lines (so :g/re/d deletes
// matching lines, as in vim). Without a final c, i, a or d the resulting
// ranges become selections. Anything else after g/re/ or v/re/ is an ex
// command run on each line (:g/re/norm A;, :g/re/s/a/b/, :g/^/m0).

type structural struct {
	op   byte
	arg  string
	re   *pattern
	next *structural
	ex   string // after g or v: a command line run on each line (vim)
}

// startsStructural reports whether s begins a structural command rather
// than an ex command (:g/re/s/a/b/, :g/re/norm A;).
func startsStructural(s string) bool {
	return strings.IndexByte("xygvciad", s[0]) >= 0 && (len(s) == 1 || !isAlnum(s[1]))
}

func parseStructural(op byte, s string) (*structural, error) {
	st := &structural{op: op}
	s = strings.TrimLeft(s, " ")
	switch op {
	case 'x', 'y', 'g', 'v', 'c', 'i', 'a':
		if s == "" || isAlnum(s[0]) || s[0] == ' ' {
			if op != 'x' {
				return nil, fmt.Errorf("%c needs /text/", op)
			}
			break
		}
		arg, rest, err := splitDelimited(s)
		if err != nil {
			return nil, err
		}
		st.arg, s = arg, rest
		if op == 'x' || op == 'y' || op == 'g' || op == 'v' {
			if st.re, err = compilePattern(arg); err != nil {
				return nil, err
			}
		}
	case 'd':
	default:
		return nil, fmt.Errorf("unknown structural command %c", op)
	}
	s = strings.TrimLeft(s, " ")
	if s == "" {
		return st, nil
	}
	if op == 'c' || op == 'i' || op == 'a' || op == 'd' {
		return nil, fmt.Errorf("unexpected %q after %c", s, op)
	}
	if (op == 'g' || op == 'v') && !startsStructural(s) {
		st.ex = s
		return st, nil
	}
	next, err := parseStructural(s[0], s[1:])
	if err != nil {
		return nil, err
	}
	st.next = next
	return st, nil
}

func isAlnum(b byte) bool {
	return 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z' || '0' <= b && b <= '9'
}

// splitDelimited splits "/text/rest" on its first character; a backslash
// escapes the delimiter. A missing closing delimiter ends at the string end.
func splitDelimited(s string) (string, string, error) {
	d := s[0]
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		switch {
		case s[i] == '\\' && i+1 < len(s) && s[i+1] == d:
			b.WriteByte(d)
			i++
		case s[i] == d:
			return b.String(), s[i+1:], nil
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String(), "", nil
}

func (st *structural) apply(t text.Text, ranges []Range) ([]Range, error) {
	var out []Range
	for _, r := range ranges {
		switch st.op {
		case 'x', 'y':
			if st.re == nil {
				out = append(out, linesIn(t, r)...)
				continue
			}
			prev := r.Start
			err := eachMatch(t, st.re, r.Start, r.End, func(m Range) bool {
				if m.End > r.End {
					return false
				}
				if st.op == 'x' && m.End > m.Start {
					out = append(out, m)
				}
				if st.op == 'y' {
					out = append(out, Range{prev, m.Start})
					prev = m.End
				}
				return true
			})
			if err != nil {
				return nil, err
			}
			if st.op == 'y' {
				out = append(out, Range{prev, r.End})
			}
		case 'g', 'v':
			found := false
			wholeLines := (r.Start == 0 || byteAt(t, r.Start-1) == '\n') &&
				(r.End == t.Size() || byteAt(t, r.End-1) == '\n' || byteAt(t, r.End) == '\n' || byteAt(t, r.End) == '\r')
			if st.re.inLine && wholeLines && r.End-r.Start <= 64<<10 {
				// One line (or a short range): match its bytes alone
				// instead of a search window around it.
				b, err := t.Bytes(r.Start, r.End-r.Start)
				if err != nil {
					return nil, err
				}
				found = st.re.re.Match(b)
			} else if err := eachMatch(t, st.re, r.Start, r.End, func(m Range) bool {
				found = m.End <= r.End
				return !found
			}); err != nil {
				return nil, err
			}
			if found == (st.op == 'g') {
				out = append(out, r)
			}
		}
	}
	return out, nil
}

// linesIn returns the lines (without their breaks) within r.
func linesIn(t text.Text, r Range) []Range {
	var out []Range
	for pos := r.Start; pos < r.End; {
		end := min(lineEnd(t, pos), r.End)
		out = append(out, Range{pos, end})
		if end >= t.Size() {
			break
		}
		pos = nextCluster(t, end)
	}
	return out
}

// orStructural runs the structural command op when a delimiter directly
// follows the name (":x/re/"), and a otherwise (":x", ":x file").
func orStructural(op byte, a *Action) *Action {
	st := structuralCommand(op)
	return &Action{Name: a.Name, NoRepeat: true, Fn: func(c *Context, n int) {
		if raw := c.cmd.raw; raw != "" && raw[0] != ' ' && !isAlnum(raw[0]) {
			st.Fn(c, n)
			return
		}
		a.Fn(c, n)
	}}
}

// structuralCommand runs a structural command line from :x, :y, :g, :v.
func structuralCommand(op byte) *Action {
	return cmd(string(op), func(c *Context) error {
		op := op
		if op == 'g' && c.Bang() {
			op = 'v' // vim's :g!
		}
		st, err := parseStructural(op, c.Args())
		if err != nil {
			return err
		}
		e := c.e
		t := c.Text()
		var ranges []Range
		lines := false // ranges are the lines of the text (vim's :g)
		switch {
		case c.FromVisual():
			ranges, _ = e.selectionRanges()
		case op == 'g' || op == 'v':
			lines = true
			lr, ok := c.Lines()
			if !ok {
				lr = LineRange{0, lastLine(t)}
			}
			for l := lr.First; l <= lr.Last; l++ {
				s, err := t.LineStart(l)
				if err != nil {
					break
				}
				ranges = append(ranges, lineRange(t, s, s))
			}
		default:
			ranges = []Range{{0, t.Size()}}
			if lr, ok := c.Lines(); ok {
				r, err := lineSpanRange(t, lr)
				if err != nil {
					return err
				}
				ranges = []Range{r}
			}
		}
		for ; st != nil; st = st.next {
			if st.op == 'c' || st.op == 'i' || st.op == 'a' || st.op == 'd' {
				return structuralEdit(c, st, ranges, lines)
			}
			if ranges, err = st.apply(t, ranges); err != nil {
				return err
			}
			if len(ranges) == 0 {
				return errors.New("no matches")
			}
			if st.ex != "" {
				return exOnLines(c, ranges, st.ex)
			}
		}
		e.selectRanges(mergeRanges(ranges), 0)
		e.keepVisual = true
		return nil
	})
}

// exOnLines runs an ex command line with the cursor at the start of the
// line of each range, in order; lines deleted meanwhile are skipped.
func exOnLines(c *Context, ranges []Range, line string) error {
	e := c.e
	b := c.Buffer()
	// Each line is held by marks at its start and past its end: a deleted
	// line's marks meet.
	type lineMarks struct{ start, end text.Mark }
	marks := make([]lineMarks, 0, len(ranges))
	t := b.Text()
	for _, r := range ranges {
		l, _ := t.LineOf(r.Start)
		if b := byteAt(t, r.Start); (b == '\n' || b == '\r') && r.End == t.Size() && r.End > r.Start+1 {
			// A last line without a final break: its range starts with
			// the break before it.
			l, _ = t.LineOf(r.End - 1)
		}
		start, _ := t.LineStart(l)
		end := t.Size()
		if next, err := t.LineStart(l + 1); err == nil {
			end = next
		}
		marks = append(marks, lineMarks{b.Marks().Add(start, text.Right), b.Marks().Add(end, text.Left)})
	}
	defer b.holdCommits()()
	defer func() {
		for _, m := range marks {
			b.Marks().Remove(m.start)
			b.Marks().Remove(m.end)
		}
	}()
	for _, m := range marks {
		off, ok1 := b.Marks().Get(m.start)
		end, ok2 := b.Marks().Get(m.end)
		t := b.Text()
		if !ok1 || !ok2 || off > t.Size() || end <= off && off < t.Size() {
			continue
		}
		c.Window().SetSelections([]Selection{Cursor(off)}, 0)
		if err := e.execute(c, line); err != nil {
			return err
		}
		if e.win.buf != b {
			return errors.New("the command left the buffer")
		}
	}
	return nil
}

// structuralEdit applies a final c, i, a or d to ranges. Edits of lines
// selected by :g or :v from normal mode leave one cursor, as in vim;
// otherwise there is a cursor per edit.
func structuralEdit(c *Context, st *structural, ranges []Range, lines bool) error {
	ranges = mergeRanges(ranges)
	text := []byte(expandEscapes(st.arg))
	edits := make([]edit, len(ranges))
	for i, r := range ranges {
		switch st.op {
		case 'c':
			edits[i] = edit{R: r, Ins: text, Cursor: r.Start}
		case 'i':
			edits[i] = edit{R: Range{r.Start, r.Start}, Ins: text, Cursor: r.Start}
		case 'a':
			edits[i] = edit{R: Range{r.End, r.End}, Ins: text, Cursor: r.End}
		case 'd':
			edits[i] = edit{R: r, Cursor: r.Start}
		}
	}
	pos := applyEdits(c, edits)
	if lines {
		last := firstNonBlank(c.Text(), min(pos[len(pos)-1], max(c.Text().Size()-1, 0)))
		c.Window().SetSelections([]Selection{Cursor(last)}, 0)
	}
	if len(edits) > 1 {
		c.Message("%d changes", len(edits))
	}
	return nil
}

// expandEscapes interprets \n, \t and \\ in inserted text.
func expandEscapes(s string) string {
	return string(expandReplacement(strings.ReplaceAll(s, "&", `\&`), nil, nil))
}

func installMulti(e *Editor, must func(error)) {
	for _, m := range []*Mode{e.Visual, e.VisualLine} {
		for keys, a := range map[string]*Action{
			"<Tab>": ActionAlignLeft, "<S-Tab>": ActionAlignRight,
			"g+": ActionRotateSelections, "g-": ActionRotateSelectionsBack,
			"g)": ActionNextPrimary, "g(": ActionPrevPrimary,
		} {
			must(m.Keys.Bind(keys, a))
		}
	}
	for keys, a := range map[string]*Action{"g)": ActionNextPrimary, "g(": ActionPrevPrimary} {
		must(e.Normal.Keys.Bind(keys, a))
	}
	must(e.Normal.Keys.Bind("<C-n>", ActionSelectWord))
	for _, m := range []*Mode{e.Visual, e.VisualLine} {
		must(m.Keys.Bind("<C-n>", ActionSelectNext))
		must(m.Keys.Bind("<C-x>", ActionSkipNext))
		must(m.Keys.Bind("<C-p>", ActionRemovePrimary))
	}
	for _, m := range []*Mode{e.Normal, e.Visual, e.VisualLine} {
		must(m.Keys.Bind("<C-j>", ActionCursorBelow))
		must(m.Keys.Bind("<C-k>", ActionCursorAbove))
	}
	for _, op := range []byte("gv") {
		must(e.Command(structuralCommand(op), string(op)))
	}
}

// vis-style tools for multiple selections: aligning them, rotating their
// text, and moving the primary selection.

// alignSelections pads the selections with spaces so their starts (or
// their ends, with right) share a display column; selections on one line
// are aligned to each other only through those before them.
func alignSelections(c *Context, right bool) {
	w := c.Window()
	t := c.Text()
	tw := c.Buffer().TabWidth()
	sels := w.Selections()
	if len(sels) < 2 {
		return
	}
	col := func(s Selection) int {
		if right {
			return column(t, nextCluster(t, s.End()), tw)
		}
		return column(t, s.Start(), tw)
	}
	target := 0
	for _, s := range sels {
		target = max(target, col(s))
	}
	edits := make([]edit, len(sels))
	for i, s := range sels {
		pad := strings.Repeat(" ", target-col(s))
		at := s.Start()
		edits[i] = edit{R: Range{at, at}, Ins: []byte(pad), Cursor: at + int64(len(pad))}
	}
	b := c.Buffer()
	ends := make([]text.Mark, len(sels))
	for i, s := range sels {
		ends[i] = b.Marks().Add(s.End(), text.Right)
	}
	applyEdits(c, edits)
	out := make([]Selection, len(sels))
	for i, s := range sels {
		end, _ := b.Marks().Get(ends[i])
		b.Marks().Remove(ends[i])
		start := c.Window().Selections()[i].Head
		if s.Head < s.Anchor {
			out[i] = Selection{Anchor: end, Head: start}
		} else {
			out[i] = Selection{Anchor: start, Head: end}
		}
	}
	w.SetSelections(out, w.Primary())
}

// rotateSelections moves each selection's text to the next selection
// (the last one's to the first), or the previous one with back.
func rotateSelections(c *Context, back bool, count int) {
	w := c.Window()
	t := c.Text()
	sels := w.Selections()
	n := len(sels)
	if n < 2 {
		return
	}
	texts := make([][]byte, n)
	ranges := make([]Range, n)
	for i, s := range sels {
		ranges[i] = Range{s.Start(), nextCluster(t, s.End())}
		b, err := t.Bytes(ranges[i].Start, ranges[i].End-ranges[i].Start)
		if err != nil {
			c.Message("%v", err)
			return
		}
		texts[i] = b
	}
	k := count % n
	if back {
		k = n - k
	}
	edits := make([]edit, n)
	for i := range sels {
		from := (i - k + n) % n
		edits[i] = edit{R: ranges[i], Ins: texts[from], Cursor: ranges[i].Start}
	}
	pos := applyEdits(c, edits)
	out := make([]Selection, n)
	for i := range sels {
		from := (i - k + n) % n
		end := pos[i] + int64(len(texts[from]))
		out[i] = Selection{Anchor: pos[i], Head: prevCluster(c.Text(), end)}
	}
	w.SetSelections(out, w.Primary())
}

var (
	// ActionAlignLeft and ActionAlignRight align the selections' starts
	// or ends with spaces (visual <Tab> and <S-Tab>, as in vis).
	ActionAlignLeft  = action("align-selections", func(c *Context, _ int) { alignSelections(c, false) })
	ActionAlignRight = action("align-selections-right", func(c *Context, _ int) { alignSelections(c, true) })
	// ActionRotateSelections and ActionRotateSelectionsBack move each
	// selection's text to the next or previous selection (visual g+,
	// g-).
	ActionRotateSelections = action("rotate-selections", func(c *Context, n int) {
		rotateSelections(c, false, max(n, 1))
	})
	ActionRotateSelectionsBack = action("rotate-selections-back", func(c *Context, n int) {
		rotateSelections(c, true, max(n, 1))
	})
	// ActionNextPrimary and ActionPrevPrimary make the next or previous
	// selection the primary one (g) and g().
	ActionNextPrimary = &Action{Name: "next-primary", NoRepeat: true, Fn: func(c *Context, n int) { cyclePrimary(c, max(n, 1)) }}
	ActionPrevPrimary = &Action{Name: "prev-primary", NoRepeat: true, Fn: func(c *Context, n int) { cyclePrimary(c, -max(n, 1)) }}
)

func cyclePrimary(c *Context, by int) {
	w := c.Window()
	n := len(w.Selections())
	w.SetSelections(w.Selections(), ((w.Primary()+by)%n+n)%n)
}
