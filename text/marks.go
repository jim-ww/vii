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

type markPos struct {
	off int64
	g   Gravity
}

// Marks is a set of positions that follow edits. A mark inside replaced
// or deleted text moves to the start (Left) or end (Right) of the
// replacement.
type Marks struct {
	m    map[Mark]markPos
	next Mark
}

// Add registers a mark at off.
func (ms *Marks) Add(off int64, g Gravity) Mark {
	if ms.m == nil {
		ms.m = make(map[Mark]markPos)
	}
	ms.next++
	ms.m[ms.next] = markPos{off, g}
	return ms.next
}

// Get returns the mark's position, or false if it was removed.
func (ms *Marks) Get(m Mark) (int64, bool) {
	p, ok := ms.m[m]
	return p.off, ok
}

// Set moves an existing mark.
func (ms *Marks) Set(m Mark, off int64) {
	if p, ok := ms.m[m]; ok {
		p.off = off
		ms.m[m] = p
	}
}

// Remove unregisters a mark.
func (ms *Marks) Remove(m Mark) { delete(ms.m, m) }

// Len returns the number of marks.
func (ms *Marks) Len() int { return len(ms.m) }

// Apply moves all marks through the edits, in order.
func (ms *Marks) Apply(edits ...Edit) {
	for _, e := range edits {
		for id, p := range ms.m {
			p.off = Transform(p.off, p.g, e)
			ms.m[id] = p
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

// Clamp moves marks beyond size to size.
func (ms *Marks) Clamp(size int64) {
	for id, p := range ms.m {
		if p.off > size {
			p.off = size
			ms.m[id] = p
		}
	}
}
