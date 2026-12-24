package text

import (
	"cmp"
	"math"
	"slices"
)

// Edit describes one change: Del bytes at Off replaced by Ins bytes.
// In a sequence of edits, each offset refers to the text after the
// previous edits.
type Edit struct {
	Off, Del, Ins int64
}

// Inverse returns the edit that undoes e.
func (e Edit) Inverse() Edit { return Edit{e.Off, e.Ins, e.Del} }

// Gravity decides where a mark goes when text is inserted exactly at it.
type Gravity uint8

const (
	// Left keeps the mark before inserted text (the end of a range).
	Left Gravity = iota
	// Right moves the mark after inserted text (a cursor while typing).
	Right
)

// Mark identifies a position registered in Marks.
type Mark uint64

// Marks is a set of positions that follow edits. A mark inside replaced
// or deleted text moves to the start (Left) or end (Right) of the
// replacement.
//
// Marks are kept sorted by position in chunks, each holding offsets
// relative to its own delta: an edit rewrites the marks it touches and
// adds to the delta of the chunks after it, so its cost grows with the
// number of chunks, not of marks. A Mark is an index into entries plus a
// generation, so stale handles of removed marks are detected; each entry
// knows its chunk and slot, so Get is a lookup.
type Marks struct {
	entries []markEntry
	free    []uint32
	chunks  []*markChunk
	live    int
	// Scratch space for apply, reused between edits.
	touched []markSlot
	ids     []uint32
}

type markSlot struct {
	c *markChunk
	i int
}

type markEntry struct {
	c    *markChunk
	slot int32
	gen  uint32
	g    Gravity
	used bool
}

// markChunk holds marks in position order: offs[i] + delta is the
// position of mark ids[i].
type markChunk struct {
	idx   int // position in Marks.chunks
	delta int64
	offs  []int64
	ids   []uint32
}

// maxChunk is the most marks a chunk holds before it splits.
const maxChunk = 128

func (c *markChunk) abs(i int) int64 { return c.offs[i] + c.delta }

// reslot points the entries of c's marks from slot i on at their slots.
func (ms *Marks) reslot(c *markChunk, i int) {
	for ; i < len(c.ids); i++ {
		e := &ms.entries[c.ids[i]]
		e.c, e.slot = c, int32(i)
	}
}

func (m Mark) split() (uint32, uint32) { return uint32(m), uint32(m >> 32) }

func (ms *Marks) entry(m Mark) *markEntry {
	i, gen := m.split()
	if int(i) >= len(ms.entries) {
		return nil
	}
	e := &ms.entries[i]
	if !e.used || e.gen != gen {
		return nil
	}
	return e
}

// lowerBound returns the chunk and slot of the first mark at or after
// off; the chunk index is len(chunks) if there is none.
func (ms *Marks) lowerBound(off int64) (int, int) {
	lo, hi := 0, len(ms.chunks)
	for lo < hi {
		m := (lo + hi) / 2
		if c := ms.chunks[m]; c.abs(len(c.offs)-1) < off {
			lo = m + 1
		} else {
			hi = m
		}
	}
	if lo == len(ms.chunks) {
		return lo, 0
	}
	c := ms.chunks[lo]
	rel := off - c.delta
	i, j := 0, len(c.offs)
	for i < j {
		m := (i + j) / 2
		if c.offs[m] < rel {
			i = m + 1
		} else {
			j = m
		}
	}
	return lo, i
}

// place puts mark id at off in position order.
func (ms *Marks) place(id uint32, off int64) {
	ci, si := ms.lowerBound(off)
	if len(ms.chunks) == 0 {
		ms.chunks = append(ms.chunks, &markChunk{idx: 0})
		ci, si = 0, 0
	} else if ci == len(ms.chunks) {
		ci = len(ms.chunks) - 1
		si = len(ms.chunks[ci].offs)
	}
	c := ms.chunks[ci]
	c.offs = insertAt(c.offs, si, off-c.delta)
	c.ids = insertAt(c.ids, si, id)
	ms.reslot(c, si)
	if len(c.offs) > maxChunk {
		half := len(c.offs) / 2
		nc := &markChunk{delta: c.delta, offs: append([]int64(nil), c.offs[half:]...), ids: append([]uint32(nil), c.ids[half:]...)}
		c.offs, c.ids = c.offs[:half:half], c.ids[:half:half]
		ms.reslot(nc, 0)
		ms.chunks = insertAt(ms.chunks, ci+1, nc)
		ms.renumber(ci + 1)
	}
}

// renumber sets the chunks' indexes from i on.
func (ms *Marks) renumber(i int) {
	for ; i < len(ms.chunks); i++ {
		ms.chunks[i].idx = i
	}
}

func insertAt[T any](s []T, i int, v T) []T {
	var zero T
	s = append(s, zero)
	copy(s[i+1:], s[i:])
	s[i] = v
	return s
}

// unplace takes mark e out of its chunk, dropping or merging small
// chunks.
func (ms *Marks) unplace(e *markEntry) {
	c, i := e.c, int(e.slot)
	c.offs = append(c.offs[:i], c.offs[i+1:]...)
	c.ids = append(c.ids[:i], c.ids[i+1:]...)
	ms.reslot(c, i)
	e.c = nil
	if len(c.offs) > maxChunk/4 {
		return
	}
	ci := c.idx
	switch {
	case len(c.offs) == 0:
		ms.chunks = append(ms.chunks[:ci], ms.chunks[ci+1:]...)
		ms.renumber(ci)
	case ci+1 < len(ms.chunks) && len(c.offs)+len(ms.chunks[ci+1].offs) <= maxChunk:
		// Merge the next chunk into this one.
		n := ms.chunks[ci+1]
		from := len(c.offs)
		for k := range n.offs {
			c.offs = append(c.offs, n.offs[k]+n.delta-c.delta)
		}
		c.ids = append(c.ids, n.ids...)
		ms.reslot(c, from)
		ms.chunks = append(ms.chunks[:ci+1], ms.chunks[ci+2:]...)
		ms.renumber(ci + 1)
	}
}

// Add registers a mark at off.
func (ms *Marks) Add(off int64, g Gravity) Mark {
	var i uint32
	if n := len(ms.free); n > 0 {
		i = ms.free[n-1]
		ms.free = ms.free[:n-1]
	} else {
		i = uint32(len(ms.entries))
		ms.entries = append(ms.entries, markEntry{})
	}
	e := &ms.entries[i]
	e.gen++
	e.g, e.used = g, true
	ms.live++
	ms.place(i, off)
	return Mark(uint64(e.gen)<<32 | uint64(i))
}

// AddMany registers marks at offs (in any order) with gravity g, and
// returns them in the order of offs. Many marks are merged with the
// existing ones in one pass instead of being placed one by one.
func (ms *Marks) AddMany(offs []int64, g Gravity) []Mark {
	out := make([]Mark, len(offs))
	if len(offs) < 64 || len(offs) < ms.live/4 {
		for i, off := range offs {
			out[i] = ms.Add(off, g)
		}
		return out
	}
	order := make([]int, len(offs))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(offs[a], offs[b]) })
	ids := make([]uint32, 0, ms.live+len(offs))
	pos := make([]int64, 0, ms.live+len(offs))
	k := 0
	add := func(i int) {
		var id uint32
		if n := len(ms.free); n > 0 {
			id = ms.free[n-1]
			ms.free = ms.free[:n-1]
		} else {
			id = uint32(len(ms.entries))
			ms.entries = append(ms.entries, markEntry{})
		}
		e := &ms.entries[id]
		e.gen++
		e.g, e.used = g, true
		ms.live++
		out[i] = Mark(uint64(e.gen)<<32 | uint64(id))
		ids, pos = append(ids, id), append(pos, offs[i])
	}
	for _, c := range ms.chunks {
		for j, id := range c.ids {
			off := c.abs(j)
			for k < len(order) && offs[order[k]] < off {
				add(order[k])
				k++
			}
			ids, pos = append(ids, id), append(pos, off)
		}
	}
	for ; k < len(order); k++ {
		add(order[k])
	}
	ms.rebuild(ids, pos)
	return out
}

// RemoveMany unregisters marks, compacting each chunk once.
func (ms *Marks) RemoveMany(marks []Mark) {
	const gone = ^uint32(0)
	var touched []*markChunk
	for _, m := range marks {
		e := ms.entry(m)
		if e == nil {
			continue
		}
		c := e.c
		if len(touched) == 0 || touched[len(touched)-1] != c {
			touched = append(touched, c)
		}
		c.ids[e.slot] = gone
		e.c, e.used = nil, false
		i, _ := m.split()
		ms.free = append(ms.free, i)
		ms.live--
	}
	if len(touched) == 0 {
		return
	}
	empty := false
	for _, c := range touched {
		n := 0
		for j, id := range c.ids {
			if id != gone {
				c.ids[n], c.offs[n] = id, c.offs[j]
				n++
			}
		}
		c.ids, c.offs = c.ids[:n], c.offs[:n]
		ms.reslot(c, 0)
		empty = empty || n == 0
	}
	if empty {
		ms.chunks = slices.DeleteFunc(ms.chunks, func(c *markChunk) bool { return len(c.ids) == 0 })
		ms.renumber(0)
	}
	// Mostly empty chunks: pack them again.
	if len(ms.chunks) > 4 && len(ms.chunks)*maxChunk/8 > ms.live {
		ids := make([]uint32, 0, ms.live)
		offs := make([]int64, 0, ms.live)
		for _, c := range ms.chunks {
			for j, id := range c.ids {
				ids, offs = append(ids, id), append(offs, c.abs(j))
			}
		}
		ms.rebuild(ids, offs)
	}
}

// Get returns the mark's position, or false if it was removed.
func (ms *Marks) Get(m Mark) (int64, bool) {
	if e := ms.entry(m); e != nil {
		return e.c.abs(int(e.slot)), true
	}
	return 0, false
}

// Set moves an existing mark.
func (ms *Marks) Set(m Mark, off int64) {
	e := ms.entry(m)
	if e == nil {
		return
	}
	id, _ := m.split()
	c, from := e.c, int(e.slot)
	// Within its chunk (a cursor moving a little): shift the marks
	// between the old and new slot only.
	last := len(c.offs) - 1
	inChunk := (c.idx == 0 || off >= c.abs(0)) && (c.idx == len(ms.chunks)-1 || off <= c.abs(last))
	if !inChunk {
		ms.unplace(e)
		ms.place(id, off)
		return
	}
	rel := off - c.delta
	to := from
	for to > 0 && c.offs[to-1] > rel {
		to--
	}
	for to < last && c.offs[to+1] < rel {
		to++
	}
	switch {
	case to < from:
		copy(c.offs[to+1:from+1], c.offs[to:from])
		copy(c.ids[to+1:from+1], c.ids[to:from])
	case to > from:
		copy(c.offs[from:to], c.offs[from+1:to+1])
		copy(c.ids[from:to], c.ids[from+1:to+1])
	}
	c.offs[to], c.ids[to] = rel, id
	lo, hi := min(from, to), max(from, to)
	for i := lo; i <= hi; i++ {
		e := &ms.entries[c.ids[i]]
		e.c, e.slot = c, int32(i)
	}
}

// Remove unregisters a mark.
func (ms *Marks) Remove(m Mark) {
	if e := ms.entry(m); e != nil {
		ms.unplace(e)
		e.used = false
		i, _ := m.split()
		ms.free = append(ms.free, i)
		ms.live--
	}
}

// Len returns the number of marks.
func (ms *Marks) Len() int { return ms.live }

// Apply moves all marks through the edits, in order.
func (ms *Marks) Apply(edits ...Edit) {
	if len(edits) > 4 {
		if batch, ok := asBatch(edits); ok {
			ms.ApplyBatch(batch)
			return
		}
	}
	for _, ed := range edits {
		ms.apply(ed)
	}
}

// apply moves the marks through one edit: those in the replaced text (or
// at an insertion point) collapse to its start (Left) or end (Right),
// Left ones first so the order holds; those after it shift.
func (ms *Marks) apply(ed Edit) {
	if len(ms.chunks) == 0 {
		return
	}
	a, b, d := ed.Off, ed.Off+ed.Del, ed.Ins-ed.Del
	ci, si := ms.lowerBound(a)
	touched := ms.touched[:0]
	cj, sj := ci, si
scan:
	for ; cj < len(ms.chunks); cj, sj = cj+1, 0 {
		c := ms.chunks[cj]
		for ; sj < len(c.offs); sj++ {
			off := c.abs(sj)
			if ed.Del > 0 && off >= b || ed.Del == 0 && off != a {
				break scan
			}
			touched = append(touched, markSlot{c, sj})
		}
	}
	if d != 0 && cj < len(ms.chunks) {
		c := ms.chunks[cj]
		for i := sj; i < len(c.offs); i++ {
			c.offs[i] += d
		}
		for _, c := range ms.chunks[cj+1:] {
			c.delta += d
		}
	}
	ms.touched = touched
	if len(touched) == 0 {
		return
	}
	ids := ms.ids[:0]
	for _, t := range touched {
		if id := t.c.ids[t.i]; ms.entries[id].g != Right {
			ids = append(ids, id)
		}
	}
	for _, t := range touched {
		if id := t.c.ids[t.i]; ms.entries[id].g == Right {
			ids = append(ids, id)
		}
	}
	for k, t := range touched {
		id := ids[k]
		off := a
		if ms.entries[id].g == Right {
			off = a + ed.Ins
		}
		t.c.ids[t.i], t.c.offs[t.i] = id, off-t.c.delta
		e := &ms.entries[id]
		e.c, e.slot = t.c, int32(t.i)
	}
	ms.ids = ids
}

// asBatch returns a sequence of edits as the equivalent batch for
// ApplyBatch (ascending, offsets in the text before all of them) when the
// edits are apart from each other: strictly descending (each before the
// last, as multi-place changes are recorded), or strictly ascending (each
// after the text the last one inserted, as their undo is).
func asBatch(edits []Edit) ([]Edit, bool) {
	desc, asc := true, true
	for i := 1; i < len(edits) && (desc || asc); i++ {
		p, e := edits[i-1], edits[i]
		desc = desc && e.Off+e.Del < p.Off
		asc = asc && e.Off > p.Off+p.Ins
	}
	switch {
	case desc:
		out := make([]Edit, len(edits))
		for i, e := range edits {
			out[len(edits)-1-i] = e
		}
		return out, true
	case asc:
		out := make([]Edit, len(edits))
		var shift int64
		for i, e := range edits {
			e.Off -= shift
			out[i] = e
			shift += e.Ins - e.Del
		}
		return out, true
	}
	return nil, false
}

// ApplyBatch moves all marks through non-overlapping edits given in
// ascending order with offsets in the text before all of them (one edit
// per cursor). Few edits are applied one at a time, last first; many
// move every mark once, in O(log len(edits)), and rebuild the chunks.
func (ms *Marks) ApplyBatch(edits []Edit) {
	if len(edits) == 0 || len(ms.chunks) == 0 {
		return
	}
	if len(edits)*len(ms.chunks) < 4*ms.live {
		for i := len(edits) - 1; i >= 0; i-- {
			ms.apply(edits[i]) // the later ones don't move the earlier
		}
		return
	}
	// pre[k] is the size change of the first k edits.
	pre := make([]int64, len(edits)+1)
	for k, ed := range edits {
		pre[k+1] = pre[k] + ed.Ins - ed.Del
	}
	// Moved in place, chunk by chunk; only marks collapsed in a
	// replacement crossing each other need a re-sort.
	prev := int64(math.MinInt64)
	sorted := true
	k := 0
	for _, c := range ms.chunks {
		for i, id := range c.ids {
			off := c.abs(i)
			for k < len(edits) && edits[k].Off < off { // marks ascend: k only grows
				k++
			}
			switch g := ms.entries[id].g; {
			case k > 0 && off < edits[k-1].Off+edits[k-1].Del:
				off = Transform(off, g, edits[k-1]) + pre[k-1]
			case k < len(edits) && edits[k].Off == off:
				off = Transform(off, g, edits[k]) + pre[k]
			default:
				off += pre[k]
			}
			if off < prev {
				sorted = false
			}
			prev = off
			c.offs[i] = off - c.delta
		}
	}
	if sorted {
		return
	}
	ids := make([]uint32, 0, ms.live)
	offs := make([]int64, 0, ms.live)
	for _, c := range ms.chunks {
		for i, id := range c.ids {
			ids, offs = append(ids, id), append(offs, c.abs(i))
		}
	}
	idx := make([]int, len(ids))
	for i := range idx {
		idx[i] = i
	}
	slices.SortStableFunc(idx, func(x, y int) int { return cmp.Compare(offs[x], offs[y]) })
	ids2, offs2 := make([]uint32, len(ids)), make([]int64, len(ids))
	for i, k := range idx {
		ids2[i], offs2[i] = ids[k], offs[k]
	}
	ms.rebuild(ids2, offs2)
}

// rebuild replaces the chunks with ids at offs (in order), half full.
func (ms *Marks) rebuild(ids []uint32, offs []int64) {
	ms.chunks = ms.chunks[:0]
	for i := 0; i < len(ids); i += maxChunk / 2 {
		j := min(i+maxChunk/2, len(ids))
		c := &markChunk{offs: make([]int64, j-i, maxChunk/2+8), ids: make([]uint32, j-i, maxChunk/2+8)}
		copy(c.offs, offs[i:j])
		copy(c.ids, ids[i:j])
		ms.reslot(c, 0)
		c.idx = len(ms.chunks)
		ms.chunks = append(ms.chunks, c)
	}
}

// Clamp moves marks beyond size to size.
func (ms *Marks) Clamp(size int64) {
	for k := len(ms.chunks) - 1; k >= 0; k-- {
		c := ms.chunks[k]
		for i := len(c.offs) - 1; i >= 0; i-- {
			if c.abs(i) <= size {
				return
			}
			c.offs[i] = size - c.delta
		}
	}
}

// Transform returns where a position with gravity g ends up after e.
func Transform(off int64, g Gravity, e Edit) int64 {
	switch {
	case off < e.Off:
		return off
	case off == e.Off && e.Del == 0:
		if g == Right {
			return off + e.Ins
		}
		return off
	case off < e.Off+e.Del:
		if g == Right {
			return e.Off + e.Ins
		}
		return e.Off
	default:
		return off - e.Del + e.Ins
	}
}
