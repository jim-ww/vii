package editor

import (
	"strings"

	"github.com/jim-ww/vii/text"
)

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

func installMulti2(e *Editor, must func(error)) {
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
}
