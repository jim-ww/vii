package editor

import (
	"fmt"
	"slices"
	"sort"

	"github.com/jim-ww/vii/text"
)

// Folds hide runs of lines behind one line. A buffer's folds are line
// ranges kept as marks, so they follow edits; each is open or closed.
// Folds come from zf (FoldMethod "manual") or are found again after
// changes by the indent rules or a fold source (a language server,
// tree-sitter). A closed fold shows as its first line; vertical motions,
// scrolling and line counts treat it as one line, and operators take it
// whole.

// fold is a range of lines: from the line of start to the line of end.
type fold struct {
	start, end text.Mark
	closed     bool
}

// lineSpan is the lines first to last.
type lineSpan struct{ first, last int64 }

// foldState is a buffer's folds.
type foldState struct {
	folds []fold // by start
	// level is vim's foldlevel: zm and zr close and open folds deeper
	// than it.
	level int
	// disabled shows every fold open (zn, zi; vim's nofoldenable).
	disabled bool
	// found: folds have been found once (the first time, those deeper
	// than the level start closed); version is the buffer version they
	// were found for.
	found   bool
	version uint64
	// asked is the version folds were last asked for, if askedAny.
	asked    uint64
	askedAny bool

	// The outermost closed folds' lines, by first line, and the hidden
	// lines before each: for the version and gen they were made for.
	spans      []lineSpan
	hiddenSum  []int64
	cacheVer   uint64
	cacheGen   int
	gen        int
	cacheValid bool
}

// changed invalidates the cached spans after folds open, close or change.
func (fs *foldState) changed() { fs.gen++ }

// foldLines returns the lines of f.
func (b *Buffer) foldLines(f fold) (lineSpan, bool) {
	s, ok1 := b.marks.Get(f.start)
	e, ok2 := b.marks.Get(f.end)
	if !ok1 || !ok2 || e < s {
		return lineSpan{}, false
	}
	t := b.text
	first, err1 := t.LineOf(s)
	last, err2 := t.LineOf(e)
	if err1 != nil || err2 != nil {
		return lineSpan{}, false
	}
	return lineSpan{first, last}, true
}

// closedSpans returns the outermost closed folds' lines, sorted, and the
// lines hidden before each.
func (b *Buffer) closedSpans() ([]lineSpan, []int64) {
	fs := &b.folds
	if fs.disabled || len(fs.folds) == 0 {
		return nil, nil
	}
	if fs.cacheValid && fs.cacheVer == b.version && fs.cacheGen == fs.gen {
		return fs.spans, fs.hiddenSum
	}
	var spans []lineSpan
	for _, f := range fs.folds {
		if !f.closed {
			continue
		}
		if s, ok := b.foldLines(f); ok && s.last > s.first {
			spans = append(spans, s)
		}
	}
	slices.SortFunc(spans, func(a, b lineSpan) int {
		if a.first != b.first {
			return int(a.first - b.first)
		}
		return int(b.last - a.last)
	})
	out := spans[:0]
	for _, s := range spans {
		if n := len(out); n > 0 && s.first <= out[n-1].last {
			out[n-1].last = max(out[n-1].last, s.last)
			continue
		}
		out = append(out, s)
	}
	sums := make([]int64, len(out))
	var hidden int64
	for i, s := range out {
		sums[i] = hidden
		hidden += s.last - s.first
	}
	fs.spans, fs.hiddenSum = out, sums
	fs.cacheVer, fs.cacheGen, fs.cacheValid = b.version, fs.gen, true
	return out, sums
}

// closedAt returns the outermost closed fold holding line.
func (b *Buffer) closedAt(line int64) (lineSpan, bool) {
	spans, _ := b.closedSpans()
	i := sort.Search(len(spans), func(i int) bool { return spans[i].last >= line })
	if i < len(spans) && spans[i].first <= line {
		return spans[i], true
	}
	return lineSpan{}, false
}

// hasClosedFolds reports whether any fold is closed.
func (b *Buffer) hasClosedFolds() bool {
	spans, _ := b.closedSpans()
	return len(spans) > 0
}

// visibleLine returns the line shown for line: the first of the closed
// fold holding it, or itself.
func (b *Buffer) visibleLine(line int64) int64 {
	if s, ok := b.closedAt(line); ok {
		return s.first
	}
	return line
}

// hiddenLine reports whether line is inside a closed fold, past its
// first line.
func (b *Buffer) hiddenLine(line int64) bool {
	s, ok := b.closedAt(line)
	return ok && line > s.first
}

// hiddenBefore returns how many lines before line are hidden in closed
// folds (not counting their first lines).
func (b *Buffer) hiddenBefore(line int64) int64 {
	spans, sums := b.closedSpans()
	i := sort.Search(len(spans), func(i int) bool { return spans[i].first >= line })
	if i == 0 {
		return 0
	}
	n := sums[i-1]
	s := spans[i-1]
	return n + min(s.last, line-1) - s.first
}

// visibleCount returns how many lines show from line a to line b
// (inclusive, a <= b), a closed fold counting as one.
func (b *Buffer) visibleCount(from, to int64) int64 {
	from, to = b.visibleLine(from), b.visibleLine(to)
	if to < from {
		return 0
	}
	return to - from + 1 - (b.hiddenBefore(to+1) - b.hiddenBefore(from+1))
}

// linesDown returns the line n shown lines below line (above if n is
// negative), stopping at the first or last line, and how many it moved.
func (b *Buffer) linesDown(line, n int64) (int64, int64) {
	t := b.text
	line = b.visibleLine(line)
	if !b.hasClosedFolds() {
		target := max(line+n, 0)
		target = min(target, lastLineBefore(t, target))
		d := target - line
		return target, max(d, -d)
	}
	var moved int64
	for ; n > 0; n-- {
		next := line + 1
		if s, ok := b.closedAt(line); ok {
			next = s.last + 1
		}
		if !lineExists(t, next) {
			break
		}
		line = next
		moved++
	}
	for ; n < 0 && line > 0; n++ {
		line = b.visibleLine(line - 1)
		moved++
	}
	return line, moved
}

// foldsAt returns the indexes of the folds holding line, outermost
// first.
func (b *Buffer) foldsAt(line int64) []int {
	t := b.text
	ls, err := t.LineStart(line)
	if err != nil {
		return nil
	}
	le := lineEnd(t, ls)
	type hit struct {
		i     int
		start int64
		end   int64
	}
	var hits []hit
	for i, f := range b.folds.folds {
		s, ok1 := b.marks.Get(f.start)
		e, ok2 := b.marks.Get(f.end)
		if ok1 && ok2 && s <= le && e >= ls {
			hits = append(hits, hit{i, s, e})
		}
	}
	// Outer folds start earlier, or as early and end later.
	slices.SortStableFunc(hits, func(a, b hit) int {
		if a.start != b.start {
			return int(a.start - b.start)
		}
		return int(b.end - a.end)
	})
	out := make([]int, len(hits))
	for i, h := range hits {
		out[i] = h.i
	}
	return out
}

// addFold adds a fold over lines first to last.
func (b *Buffer) addFold(first, last int64, closed bool) {
	t := b.text
	s, err1 := t.LineStart(first)
	l, err2 := t.LineStart(last)
	if err1 != nil || err2 != nil {
		return
	}
	f := fold{
		start:  b.marks.Add(s, text.Right),
		end:    b.marks.Add(lineEnd(t, l), text.Left),
		closed: closed,
	}
	fs := &b.folds
	i := sort.Search(len(fs.folds), func(i int) bool {
		o, _ := b.marks.Get(fs.folds[i].start)
		return o > s
	})
	fs.folds = slices.Insert(fs.folds, i, f)
	fs.changed()
}

// removeFolds deletes the folds at the indexes.
func (b *Buffer) removeFolds(idx []int) {
	fs := &b.folds
	drop := map[int]bool{}
	var marks []text.Mark
	for _, i := range idx {
		drop[i] = true
		marks = append(marks, fs.folds[i].start, fs.folds[i].end)
	}
	b.marks.RemoveMany(marks)
	out := fs.folds[:0]
	for i, f := range fs.folds {
		if !drop[i] {
			out = append(out, f)
		}
	}
	fs.folds = out
	fs.changed()
}

// depths returns each fold's nesting depth (1 for outermost).
func (b *Buffer) depths() []int {
	fs := b.folds.folds
	type iv struct {
		i          int
		start, end int64
	}
	ivs := make([]iv, 0, len(fs))
	for i, f := range fs {
		s, ok1 := b.marks.Get(f.start)
		e, ok2 := b.marks.Get(f.end)
		if ok1 && ok2 {
			ivs = append(ivs, iv{i, s, e})
		}
	}
	slices.SortStableFunc(ivs, func(a, b iv) int {
		if a.start != b.start {
			return int(a.start - b.start)
		}
		return int(b.end - a.end)
	})
	out := make([]int, len(fs))
	var stack []int64 // ends of the folds holding the current one
	for _, v := range ivs {
		for len(stack) > 0 && stack[len(stack)-1] < v.start {
			stack = stack[:len(stack)-1]
		}
		stack = append(stack, v.end)
		out[v.i] = len(stack)
	}
	return out
}

// applyLevel closes the folds deeper than level and opens the others.
func (b *Buffer) applyLevel(level int) {
	fs := &b.folds
	fs.level = max(level, 0)
	for i, d := range b.depths() {
		fs.folds[i].closed = d > fs.level
	}
	fs.changed()
}

// maxDepth returns the deepest fold's depth.
func (b *Buffer) maxDepth() int {
	return slices.Max(append(b.depths(), 0))
}

// FoldRange is a fold a fold source found: lines First to Last, from 0.
type FoldRange struct{ First, Last int64 }

// setFoldRanges replaces the folds with ranges found for the buffer's
// current version. Folds starting on the same line as a closed one stay
// closed; the first time, those deeper than the level start closed.
func (b *Buffer) setFoldRanges(ranges []FoldRange, level int) {
	fs := &b.folds
	closed := map[int64]bool{}
	for _, f := range fs.folds {
		if s, ok := b.foldLines(f); ok && f.closed {
			closed[s.first] = true
		}
	}
	all := make([]int, len(fs.folds))
	for i := range all {
		all[i] = i
	}
	b.removeFolds(all)
	slices.SortFunc(ranges, func(a, b FoldRange) int {
		if a.First != b.First {
			return int(a.First - b.First)
		}
		return int(b.Last - a.Last)
	})
	t := b.text
	var starts, ends []int64
	var shut []bool
	for _, r := range ranges {
		if r.Last <= r.First || r.First < 0 {
			continue
		}
		s, err1 := t.LineStart(r.First)
		l, err2 := t.LineStart(r.Last)
		if err1 != nil || err2 != nil {
			continue
		}
		starts, ends = append(starts, s), append(ends, lineEnd(t, l))
		shut = append(shut, closed[r.First])
	}
	sm, em := b.marks.AddMany(starts, text.Right), b.marks.AddMany(ends, text.Left)
	for i := range sm {
		fs.folds = append(fs.folds, fold{start: sm[i], end: em[i], closed: shut[i]})
	}
	if !fs.found {
		fs.found = true
		b.applyLevel(level)
	}
	fs.version = b.version
	fs.changed()
}

// wholeFolds widens ranges touching closed folds to whole lines
// including the folds, as vim's operators take closed folds whole.
func (e *Editor) wholeFolds(ranges []Range, linewise bool) ([]Range, bool) {
	b := e.win.buf
	if !b.hasClosedFolds() {
		return ranges, linewise
	}
	t := b.text
	widened := map[int]bool{}
	for i, r := range ranges {
		first, _ := t.LineOf(r.Start)
		end := r.End
		if end > r.Start {
			end--
		}
		last, _ := t.LineOf(end)
		f1, ok1 := b.closedAt(first)
		f2, ok2 := b.closedAt(last)
		if !ok1 && !ok2 {
			continue
		}
		if ok1 {
			first = f1.first
		}
		if ok2 {
			last = f2.last
		}
		s, err1 := t.LineStart(first)
		l, err2 := t.LineStart(last)
		if err1 != nil || err2 != nil {
			continue
		}
		ranges[i] = lineRange(t, s, l)
		widened[i] = true
	}
	if len(widened) > 0 && !linewise {
		for i, r := range ranges {
			if widened[i] {
				continue
			}
			end := r.End
			if end > r.Start {
				end--
			}
			ranges[i] = lineRange(t, r.Start, end)
		}
		linewise = true
	}
	return ranges, linewise
}

// foldedDecorations returns the decorations of the lines shown from
// visStart: each run of lines between closed folds asked for apart, so
// hidden lines cost nothing.
func (e *Editor) foldedDecorations(w *Window, visStart int64, height int) []Decoration {
	b := w.buf
	t := b.text
	var decs []Decoration
	line, _ := t.LineOf(visStart)
	from := visStart
	for shown := 0; shown <= height; {
		s, ok := b.closedAt(line)
		if ok {
			line = s.first
		}
		// A run ends at a fold's first line (included) or after the
		// rows left.
		end := line
		for n := shown; n <= height; n++ {
			if f, ok := b.closedAt(end); ok {
				end = f.first
				break
			}
			if !lineExists(t, end+1) {
				break
			}
			end++
		}
		shown += int(end-line) + 1
		le := t.Size()
		if ls, err := t.LineStart(end); err == nil {
			le = min(lineEnd(t, ls)+1, t.Size())
		}
		le = min(le, from+int64(height+1)*LongLine)
		decs = append(decs, e.visibleDecorations(w, Range{from, le})...)
		next := end + 1
		if f, ok := b.closedAt(end); ok {
			next = f.last + 1
		}
		start, err := t.LineStart(next)
		if err != nil || !lineExists(t, next) {
			break
		}
		line, from = next, start
	}
	slices.SortStableFunc(decs, cmpDecoration)
	return decs
}

// foldLine lays out the closed fold s as one row: its first line, cut
// at the window's edge, then how many lines it holds.
func (e *Editor) foldLine(p layoutParams, w *Window, s lineSpan, textW int, bounds func(int64) (int64, int64, bool)) dline {
	ls, le, ok := bounds(s.first)
	if !ok {
		return dline{rows: [][]cell{nil}}
	}
	p.width = 0
	d := layoutLine(p, s.first, ls, le, 0, w.left+textW, w.left)
	var row []cell
	if len(d.rows) > 0 {
		row = d.rows[0]
	}
	st := Or(e.Theme.Folded, e.Theme.Special)
	marker := fmt.Sprintf("··· %d lines", s.last-s.first+1)
	return dline{rows: [][]cell{row}, eol: textCells(marker, st), startCol: d.startCol, style: e.Theme.Folded}
}
