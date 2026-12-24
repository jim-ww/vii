package editor

import (
	"fmt"
	"slices"
	"sort"
)

// Hidden lines: runs of lines shown as their first line, as closed folds
// are (package fold hides them). Vertical motions, scrolling and line
// counts treat such a run as one line, operators take it whole, and it
// renders as its first line and how many lines it holds, in
// Theme.Folded.

// lineSpan is the lines first to last.
type lineSpan struct{ first, last int64 }

// HiddenLines is a buffer's hidden runs of lines (NewHiddenLines).
type HiddenLines struct {
	spans []lineSpan // sorted, apart
	sums  []int64    // lines hidden before each span
}

// NewHiddenLines makes the hidden lines from runs: each hides the lines
// after its first; overlapping runs merge, and one-line runs hide
// nothing.
func NewHiddenLines(runs []LineRange) *HiddenLines {
	var spans []lineSpan
	for _, r := range runs {
		if r.Last > r.First && r.First >= 0 {
			spans = append(spans, lineSpan{r.First, r.Last})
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
	h := &HiddenLines{spans: out, sums: make([]int64, len(out))}
	var hidden int64
	for i, s := range out {
		h.sums[i] = hidden
		hidden += s.last - s.first
	}
	return h
}

// At returns the run holding line.
func (h *HiddenLines) At(line int64) (LineRange, bool) {
	if h == nil {
		return LineRange{}, false
	}
	i := sort.Search(len(h.spans), func(i int) bool { return h.spans[i].last >= line })
	if i < len(h.spans) && h.spans[i].first <= line {
		return LineRange{h.spans[i].first, h.spans[i].last}, true
	}
	return LineRange{}, false
}

// SetHidden sets how b's hidden lines are found: fn is asked every frame
// and motion, so it should return the same value while nothing changed;
// nil hides nothing.
func (b *Buffer) SetHidden(fn func() *HiddenLines) { b.hidden = fn }

// Hidden returns b's hidden lines, or nil.
func (b *Buffer) Hidden() *HiddenLines {
	if b.hidden == nil {
		return nil
	}
	return b.hidden()
}

// closedSpans returns the hidden runs, sorted, and the lines hidden
// before each.
func (b *Buffer) closedSpans() ([]lineSpan, []int64) {
	h := b.Hidden()
	if h == nil {
		return nil, nil
	}
	return h.spans, h.sums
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
