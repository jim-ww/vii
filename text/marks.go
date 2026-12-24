package text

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
// Marks live in a slice; a Mark is an index plus a generation, so
// lookups need no map and stale handles of removed marks are detected.
type Marks struct {
	entries []markEntry
	free    []uint32
	live    int
}

type markEntry struct {
	off  int64
	gen  uint32
	g    Gravity
	used bool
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
	e.off, e.g, e.used = off, g, true
	ms.live++
	return Mark(uint64(e.gen)<<32 | uint64(i))
}

// Get returns the mark's position, or false if it was removed.
func (ms *Marks) Get(m Mark) (int64, bool) {
	if e := ms.entry(m); e != nil {
		return e.off, true
	}
	return 0, false
}

// Set moves an existing mark.
func (ms *Marks) Set(m Mark, off int64) {
	if e := ms.entry(m); e != nil {
		e.off = off
	}
}

// Remove unregisters a mark.
func (ms *Marks) Remove(m Mark) {
	if e := ms.entry(m); e != nil {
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
		for i := range ms.entries {
			if e := &ms.entries[i]; e.used {
				e.off = Transform(e.off, e.g, ed)
			}
		}
	}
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
// per cursor). Each mark is moved once, in O(log len(edits)).
func (ms *Marks) ApplyBatch(edits []Edit) {
	if len(edits) == 0 {
		return
	}
	// pre[k] is the size change of the first k edits.
	pre := make([]int64, len(edits)+1)
	for k, ed := range edits {
		pre[k+1] = pre[k] + ed.Ins - ed.Del
	}
	for i := range ms.entries {
		e := &ms.entries[i]
		if !e.used {
			continue
		}
		off := e.off
		// k: edits starting before the mark.
		lo, hi := 0, len(edits)
		for lo < hi {
			m := (lo + hi) / 2
			if edits[m].Off < off {
				lo = m + 1
			} else {
				hi = m
			}
		}
		k := lo
		switch {
		case k > 0 && off < edits[k-1].Off+edits[k-1].Del:
			e.off = Transform(off, e.g, edits[k-1]) + pre[k-1]
		case k < len(edits) && edits[k].Off == off:
			e.off = Transform(off, e.g, edits[k]) + pre[k]
		default:
			e.off = off + pre[k]
		}
	}
}

// Clamp moves marks beyond size to size.
func (ms *Marks) Clamp(size int64) {
	for i := range ms.entries {
		if e := &ms.entries[i]; e.used && e.off > size {
			e.off = size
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
