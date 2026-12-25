package editor

import (
	"cmp"
	"slices"

	"github.com/jim-ww/vii/text"
)

// Selection is a range between two positions. Head is where the cursor
// is; Anchor is the fixed end. Both are byte offsets of characters, and
// the selection covers both of them (in normal mode Anchor == Head and
// the selection is the character under the cursor).
type Selection struct {
	Anchor, Head int64
}

// Cursor returns a selection of the single position off.
func Cursor(off int64) Selection { return Selection{off, off} }

// Start returns the lower end.
func (s Selection) Start() int64 { return min(s.Anchor, s.Head) }

// End returns the higher end.
func (s Selection) End() int64 { return max(s.Anchor, s.Head) }

// Window shows a buffer and holds a set of selections in it. The set is
// never empty; one selection is primary.
type Window struct {
	buf     *Buffer
	sels    []selMarks
	cols    []int // per selection: column kept by vertical motions, -1 if none
	primary int
	textW   int // text area width at the last render

	top    int64 // first visible line
	topSeg int64 // first visible segment of the first line (long lines)
	topRow int   // rows of the first segment scrolled off (wrapped lines)
	left   int   // first visible display column
	rows   int   // text height at the last render

	jumps   []jump
	jumpIdx int // position in jumps; len(jumps) when not navigating

	arena cellArena

	alt  *Buffer     // alternate buffer (<C-^>)
	vars map[any]any // package values (Var)
	rect Rect        // screen area at the last render, including the status line
}

// Var returns the value a package keeps in w under key, or nil.
func (w *Window) Var(key any) any { return w.vars[key] }

// SetVar keeps a package's value in w under key; nil removes it. A window
// split from w starts with the same values, so they should not be changed
// in place.
func (w *Window) SetVar(key, v any) {
	if v == nil {
		delete(w.vars, key)
		return
	}
	if w.vars == nil {
		w.vars = map[any]any{}
	}
	w.vars[key] = v
}

// view is a window's state in a buffer, kept by the buffer while it is
// hidden. The selections stay marks, so they follow edits made to the
// hidden buffer.
type view struct {
	sels    []selMarks
	primary int
	top     int64
	left    int
}

// setBuffer shows b, leaving the current buffer's view with it and
// restoring b's saved view.
func (w *Window) setBuffer(b *Buffer) {
	if w.buf == b {
		return
	}
	old := w.buf
	old.dropView()
	old.saved = &view{sels: w.sels, primary: w.primary, top: w.top, left: w.left}
	w.sels, w.cols = nil, nil
	w.alt, w.buf = old, b
	if v := b.saved; v != nil {
		b.saved = nil
		w.sels, w.primary, w.top, w.left = v.sels, v.primary, v.top, v.left
		w.cols = make([]int, len(w.sels))
		for i := range w.cols {
			w.cols[i] = -1
		}
		return
	}
	w.top, w.left = 0, 0
	w.SetSelections([]Selection{Cursor(0)}, 0)
}

// Rect returns the window's screen area at the last render.
func (w *Window) Rect() Rect { return w.rect }

// TextWidth returns the width of the window's text area (without the
// gutter) as last drawn; 0 before the first frame.
func (w *Window) TextWidth() int { return w.textW }

type selMarks struct {
	anchor, head text.Mark
}

// NewWindow returns a window on b with a cursor at the start.
func NewWindow(b *Buffer) *Window {
	w := &Window{buf: b}
	w.SetSelections([]Selection{Cursor(0)}, 0)
	return w
}

// Buffer returns the buffer shown.
func (w *Window) Buffer() *Buffer { return w.buf }

// Selections returns the selections in buffer order.
func (w *Window) Selections() []Selection {
	out := make([]Selection, len(w.sels))
	for i, m := range w.sels {
		a, _ := w.buf.marks.Get(m.anchor)
		h, _ := w.buf.marks.Get(m.head)
		out[i] = Selection{a, h}
	}
	return out
}

// Primary returns the index of the primary selection.
func (w *Window) Primary() int { return w.primary }

// PrimarySelection returns the primary selection.
func (w *Window) PrimarySelection() Selection {
	m := w.sels[w.primary]
	a, _ := w.buf.marks.Get(m.anchor)
	h, _ := w.buf.marks.Get(m.head)
	return Selection{a, h}
}

// Head returns the head of the primary selection: the cursor.
func (w *Window) Head() int64 {
	h, _ := w.buf.marks.Get(w.sels[w.primary].head)
	return h
}

// SetSelections replaces the selection set. Selections are sorted and
// overlapping ones merged; primary indexes s and follows its selection.
// An empty s is ignored.
func (w *Window) SetSelections(s []Selection, primary int) {
	if len(s) == 0 {
		return
	}
	type indexed struct {
		Selection
		primary bool
	}
	xs := make([]indexed, len(s))
	for i, sel := range s {
		xs[i] = indexed{sel, i == primary}
	}
	slices.SortStableFunc(xs, func(a, b indexed) int {
		return cmp.Compare(a.Start(), b.Start())
	})
	merged := xs[:1]
	for _, x := range xs[1:] {
		last := &merged[len(merged)-1]
		if x.Start() > last.End() {
			merged = append(merged, x)
			continue
		}
		// Overlap: extend the earlier selection, keeping its direction.
		if x.End() > last.End() {
			if last.Head >= last.Anchor {
				last.Head = x.End()
			} else {
				last.Anchor = x.End()
			}
		}
		last.primary = last.primary || x.primary
	}
	w.primary = 0
	w.cols = w.cols[:0]
	if len(merged) == len(w.sels) {
		// As many as before: move the marks instead of replacing them.
		for i, x := range merged {
			w.buf.marks.Set(w.sels[i].anchor, x.Anchor)
			w.buf.marks.Set(w.sels[i].head, x.Head)
			w.cols = append(w.cols, -1)
			if x.primary {
				w.primary = i
			}
		}
		return
	}
	w.release()
	offs := make([]int64, 0, 2*len(merged))
	for _, x := range merged {
		offs = append(offs, x.Anchor, x.Head)
	}
	marks := w.buf.marks.AddMany(offs, text.Right)
	for i, x := range merged {
		w.sels = append(w.sels, selMarks{anchor: marks[2*i], head: marks[2*i+1]})
		w.cols = append(w.cols, -1)
		if x.primary {
			w.primary = i
		}
	}
}

func (w *Window) col(i int) int {
	if i < len(w.cols) {
		return w.cols[i]
	}
	return -1
}

// setCols sets the kept columns if they still match the selections.
func (w *Window) setCols(cols []int) {
	if len(cols) == len(w.sels) {
		w.cols = slices.Clone(cols)
	}
}

// Close releases the window's marks. Its view is left with the buffer,
// so showing the buffer again restores it.
func (w *Window) Close() {
	w.buf.dropView()
	w.buf.saved = &view{sels: w.sels, primary: w.primary, top: w.top, left: w.left}
	w.sels = nil
	for _, j := range w.jumps {
		j.buf.marks.Remove(j.mark)
	}
	w.jumps, w.jumpIdx = nil, 0
}

func (w *Window) release() {
	if len(w.sels) == 1 {
		w.buf.marks.Remove(w.sels[0].anchor)
		w.buf.marks.Remove(w.sels[0].head)
	} else if len(w.sels) > 1 {
		ms := make([]text.Mark, 0, 2*len(w.sels))
		for _, m := range w.sels {
			ms = append(ms, m.anchor, m.head)
		}
		w.buf.marks.RemoveMany(ms)
	}
	w.sels = w.sels[:0]
}
