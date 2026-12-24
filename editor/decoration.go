package editor

import (
	"cmp"
	"slices"

	"github.com/jim-ww/vii/text"
)

// Decorations describe what to show on or around text without changing
// it. Packages never draw on text areas; they describe, and the editor
// lays out.

// DecorationKind is what a decoration does.
type DecorationKind uint8

const (
	// Highlight styles the text in Range.
	Highlight DecorationKind = iota
	// Inline inserts Text before Range.Start; following text moves right.
	Inline
	// EOL shows Text after the end of the line containing Range.Start.
	EOL
	// LineAbove shows Text as a virtual line above the line of
	// Range.Start; LineBelow below it.
	LineAbove
	LineBelow
	// Conceal shows Range as Text (possibly empty). Lines with a cursor
	// of the current window are shown unconcealed.
	Conceal
	// Sign shows Text in a Signs gutter column on the line of
	// Range.Start.
	Sign
	// Line styles the whole width of the rows of the line of
	// Range.Start, beneath other styles (a cursor line).
	Line
)

// Decoration is one thing to show. Higher Priority wins where
// decorations overlap (styles merge in priority order).
type Decoration struct {
	Kind     DecorationKind
	Range    Range
	Text     string
	Style    Style
	Priority int
	// Source is the name the decoration was set under (SetDecorations)
	// or the decorator's name; filled in by the editor.
	Source string
}

// Decorator computes decorations for the visible part of a window, every
// frame (search matches, matching brackets, syntax colors).
type Decorator func(c *Context, w *Window, visible Range) []Decoration

type namedDecorator struct {
	name string
	fn   Decorator
}

// AddDecorator registers a decorator under a source name.
func (e *Editor) AddDecorator(name string, d Decorator) {
	e.decorators = append(e.decorators, namedDecorator{name, d})
}

// storedDecoration is a pushed decoration; its range is held by marks.
type storedDecoration struct {
	d          Decoration
	start, end text.Mark
}

// SetDecorations replaces the decorations of a source (diagnostics, git
// hunks) in the buffer. They follow edits until replaced or cleared.
func (b *Buffer) SetDecorations(source string, ds []Decoration) {
	b.ClearDecorations(source)
	if len(ds) == 0 {
		return
	}
	if b.decor == nil {
		b.decor = make(map[string][]storedDecoration)
	}
	stored := make([]storedDecoration, len(ds))
	for i, d := range ds {
		stored[i] = storedDecoration{
			d:     d,
			start: b.marks.Add(d.Range.Start, text.Left),
			end:   b.marks.Add(d.Range.End, text.Left),
		}
	}
	b.decor[source] = stored
	// Their order by position, found once: marks keep their order
	// through edits, so the resolved list rarely needs sorting again.
	order := make([]int, len(ds))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(i, j int) int { return cmpDecoration(ds[i], ds[j]) })
	if b.decorOrder == nil {
		b.decorOrder = map[string][]int{}
	}
	b.decorOrder[source] = order
	var longest int64
	for _, d := range ds {
		longest = max(longest, d.Range.End-d.Range.Start)
	}
	if b.decorReach == nil {
		b.decorReach = map[string]decorReach{}
	}
	b.decorReach[source] = decorReach{longest, b.inserted}
	delete(b.decorCache, source)
}

// ClearDecorations removes a source's decorations.
func (b *Buffer) ClearDecorations(source string) {
	for _, s := range b.decor[source] {
		b.marks.Remove(s.start)
		b.marks.Remove(s.end)
	}
	delete(b.decor, source)
	delete(b.decorCache, source)
	delete(b.decorOrder, source)
	delete(b.decorReach, source)
}

// decorReach bounds how far before a range a source's decorations can
// start and still reach into it: the longest at SetDecorations, plus
// whatever was inserted since (which can only lengthen them that much).
type decorReach struct {
	longest  int64
	inserted int64 // Buffer.inserted at SetDecorations
}

// visibleStored returns a source's decorations overlapping r, in order:
// found by binary search over their order by position (which edits keep)
// and resolved only around r, so typing in a buffer with many
// decorations doesn't resolve them all per keystroke.
func (b *Buffer) visibleStored(source string, r Range) []Decoration {
	reach := b.decorReach[source]
	back := reach.longest + b.inserted - reach.inserted
	if back > 64<<10 {
		// Lengthened too much to bound: all of them, once per change.
		rd := b.resolved(source)
		i, _ := slices.BinarySearch(rd.ends, r.Start)
		var out []Decoration
		for _, d := range rd.decs[i:] {
			if d.Range.Start > r.End {
				break
			}
			if d.Range.End >= r.Start {
				out = append(out, d)
			}
		}
		return out
	}
	stored, order := b.decor[source], b.decorOrder[source]
	startOf := func(i int) int64 {
		off, _ := b.marks.Get(stored[order[i]].start)
		return off
	}
	from := r.Start - back
	lo, hi := 0, len(order)
	for lo < hi {
		m := (lo + hi) / 2
		if startOf(m) < from {
			lo = m + 1
		} else {
			hi = m
		}
	}
	var out []Decoration
	for i := lo; i < len(order); i++ {
		d := b.resolve(stored[order[i]])
		if d.Range.Start > r.End {
			break
		}
		if d.Range.End >= r.Start {
			d.Source = source
			out = append(out, d)
		}
	}
	return out
}

// resolvedDecorations is a source's decorations at their positions for
// one buffer version, sorted, with the running maximum of their ends.
type resolvedDecorations struct {
	version uint64
	decs    []Decoration
	ends    []int64
}

// resolved returns a source's decorations resolved for the current
// version: once per change instead of once per frame.
func (b *Buffer) resolved(source string) *resolvedDecorations {
	if rd := b.decorCache[source]; rd != nil && rd.version == b.version {
		return rd
	}
	stored := b.decor[source]
	rd := &resolvedDecorations{version: b.version, decs: make([]Decoration, len(stored)), ends: make([]int64, len(stored))}
	for i, k := range b.decorOrder[source] {
		rd.decs[i] = b.resolve(stored[k])
		rd.decs[i].Source = source
	}
	if !slices.IsSortedFunc(rd.decs, cmpDecoration) { // marks met in an edit
		slices.SortStableFunc(rd.decs, cmpDecoration)
	}
	var m int64 = -1
	for i, d := range rd.decs {
		m = max(m, d.Range.End)
		rd.ends[i] = m
	}
	if b.decorCache == nil {
		b.decorCache = map[string]*resolvedDecorations{}
	}
	b.decorCache[source] = rd
	return rd
}

// Decorations returns a source's decorations at their current positions.
func (b *Buffer) Decorations(source string) []Decoration {
	var out []Decoration
	for _, s := range b.decor[source] {
		out = append(out, b.resolve(s))
	}
	return out
}

func (b *Buffer) resolve(s storedDecoration) Decoration {
	d := s.d
	d.Range.Start, _ = b.marks.Get(s.start)
	d.Range.End, _ = b.marks.Get(s.end)
	d.Range.End = max(d.Range.End, d.Range.Start)
	return d
}

// visibleDecorations collects pushed and pulled decorations overlapping
// r, sorted by start then priority (then source order).
func (e *Editor) visibleDecorations(w *Window, r Range) []Decoration {
	var lists [][]Decoration
	total := 0
	add := func(ds []Decoration) {
		if len(ds) == 0 {
			return
		}
		if !slices.IsSortedFunc(ds, cmpDecoration) {
			slices.SortStableFunc(ds, cmpDecoration)
		}
		lists = append(lists, ds)
		total += len(ds)
	}
	names := make([]string, 0, len(w.buf.decor))
	for name := range w.buf.decor {
		names = append(names, name)
	}
	slices.Sort(names) // a fixed order for ties
	for _, name := range names {
		add(w.buf.visibleStored(name, r))
	}
	c := e.ctx()
	for _, nd := range e.decorators {
		ds := nd.fn(c, w, r)
		for i := range ds {
			ds[i].Source = nd.name
		}
		add(ds)
	}
	if len(lists) == 1 {
		return lists[0]
	}
	// Merge the sorted lists; ties go to the earlier list, as a stable
	// sort of their concatenation would.
	out := make([]Decoration, 0, total)
	pos := make([]int, len(lists))
	for len(out) < total {
		best := -1
		for i, l := range lists {
			if pos[i] < len(l) && (best < 0 || cmpDecoration(l[pos[i]], lists[best][pos[best]]) < 0) {
				best = i
			}
		}
		out = append(out, lists[best][pos[best]])
		pos[best]++
	}
	return out
}

func cmpDecoration(a, b Decoration) int {
	if n := cmp.Compare(a.Range.Start, b.Range.Start); n != 0 {
		return n
	}
	return cmp.Compare(a.Priority, b.Priority)
}

// SearchHighlight is a decorator highlighting matches of the last search
// pattern, in st or the theme's Search style.
func SearchHighlight(st Style) Decorator {
	return func(c *Context, w *Window, visible Range) []Decoration {
		e := c.e
		st := Or(st, e.Theme.Search)
		pattern := e.lastPattern
		var current Range // the match a search being typed moved to
		if in := e.inc; in != nil {
			pattern = in.pattern
			if w == in.win {
				current = in.match
			}
		} else if e.searchHidden || !e.HLSearch {
			return nil
		}
		if pattern == "" {
			return nil
		}
		re, err := e.compileSearch(pattern)
		if err != nil {
			return nil
		}
		var out []Decoration
		if current.End > current.Start {
			out = append(out, Decoration{Kind: Highlight, Range: current, Style: e.Theme.CurSearch})
		}
		eachMatch(w.buf.Text(), re, visible.Start, visible.End, func(r Range) bool {
			if r.End > r.Start && r != current {
				out = append(out, Decoration{Kind: Highlight, Range: r, Style: st})
			}
			return len(out) < 10000
		})
		return out
	}
}

// MatchingBracket is a decorator highlighting the bracket matching the
// one under the current window's primary cursor, in st or the theme's
// MatchingBracket style.
func MatchingBracket(st Style) Decorator {
	return func(c *Context, w *Window, _ Range) []Decoration {
		st := Or(st, c.e.Theme.MatchingBracket)
		if w != c.e.win {
			return nil
		}
		t := w.buf.Text()
		head := w.Selections()[w.primary].Head
		m, ok := matchBracket(t, head)
		if !ok {
			return nil
		}
		return []Decoration{
			{Kind: Highlight, Range: Range{head, head + 1}, Style: st},
			{Kind: Highlight, Range: Range{m, m + 1}, Style: st},
		}
	}
}
