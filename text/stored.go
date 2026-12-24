package text

import (
	"bytes"
	"errors"
	"time"
)

// Storing a history: each state keeps its place in the tree and the span
// its parent's text changed in, so the whole tree can be rebuilt from
// any one state's text (the file on disk).

// Step is a state of a stored history.
type Step struct {
	Parent int // seq of the parent; -1 for the root
	Redo   int // seq of the child redo moves to; -1 for none
	Time   time.Time
	Edits  []Edit // from the parent, for marks
	// Off is where the parent's Old bytes were replaced by New.
	Off      int64
	Old, New []byte
}

// Stored is a history as stored. Saved is the state the file on disk
// holds.
type Stored struct {
	Steps []Step
	Saved int
}

// Clone returns a copy of h that can be read on another goroutine while h
// keeps changing.
func (h *History) Clone() *History {
	c := &History{states: make([]*state, len(h.states))}
	for i, s := range h.states {
		cs := *s
		c.states[i] = &cs
	}
	for _, s := range c.states {
		if s.parent != nil {
			s.parent = c.states[s.parent.seq]
		}
		if s.redo != nil {
			s.redo = c.states[s.redo.seq]
		}
	}
	c.root, c.cur, c.saved = c.states[0], c.states[h.cur.seq], c.states[h.saved.seq]
	return c
}

// Saved returns the number of the state last marked saved.
func (h *History) Saved() int { return h.saved.seq }

// span returns where edits, applied in order to a text of size from,
// changed it: the offset and the lengths of the span before and after.
func span(from, to int64, edits []Edit) (off, oldN, newN int64) {
	if len(edits) == 0 {
		return 0, 0, 0
	}
	off, tail := to, to
	size := to // size after edit i, going backwards
	for i := len(edits) - 1; i >= 0; i-- {
		e := edits[i]
		off = min(off, e.Off)
		tail = min(tail, size-(e.Off+e.Ins))
		size += e.Del - e.Ins
	}
	off, tail = max(off, 0), max(tail, 0)
	oldN, newN = from-tail-off, to-tail-off
	if oldN < 0 || newN < 0 {
		return 0, from, to
	}
	return off, oldN, newN
}

// Store returns the history in storable form. It reads the changed spans
// of every state, so it belongs on a clone in the background.
func (h *History) Store() (Stored, error) {
	st := Stored{Steps: make([]Step, len(h.states)), Saved: h.saved.seq}
	for i, s := range h.states {
		step := Step{Parent: -1, Redo: -1, Time: s.time, Edits: s.edits}
		if s.redo != nil {
			step.Redo = s.redo.seq
		}
		if p := s.parent; p != nil {
			step.Parent = p.seq
			off, oldN, newN := span(p.text.Size(), s.text.Size(), s.edits)
			var err error
			if step.Old, err = p.text.Bytes(off, oldN); err != nil {
				return Stored{}, err
			}
			if step.New, err = s.text.Bytes(off, newN); err != nil {
				return Stored{}, err
			}
			step.Off = off
		}
		st.Steps[i] = step
	}
	return st, nil
}

var errBadHistory = errors.New("text: stored history doesn't fit the text")

// Restore rebuilds a stored history around t, the text of its saved
// state, which becomes current. Texts of other states are built with an
// add buffer of their own, so Restore may run on another goroutine than
// the one editing t.
func Restore(t Text, st Stored) (*History, error) {
	n := len(st.Steps)
	if n == 0 || st.Saved < 0 || st.Saved >= n || st.Steps[0].Parent != -1 {
		return nil, errBadHistory
	}
	h := &History{states: make([]*state, n)}
	children := make([][]int, n)
	for i, step := range st.Steps {
		if i > 0 && (step.Parent < 0 || step.Parent >= i) || step.Redo >= n {
			return nil, errBadHistory
		}
		h.states[i] = &state{edits: step.Edits, seq: i, time: step.Time}
		if i > 0 {
			children[step.Parent] = append(children[step.Parent], i)
		}
	}
	for i, step := range st.Steps {
		s := h.states[i]
		if i > 0 {
			s.parent = h.states[step.Parent]
		}
		if step.Redo > 0 {
			if st.Steps[step.Redo].Parent != i {
				return nil, errBadHistory
			}
			s.redo = h.states[step.Redo]
		}
	}
	orig, own := t.add, &addBuf{}
	replace := func(t Text, off int64, del, ins []byte) (Text, bool) {
		if t.add == orig {
			t.add = own
		}
		if off < 0 || off+int64(len(del)) > t.Size() {
			return t, false
		}
		if got, err := t.Bytes(off, int64(len(del))); err != nil || !bytes.Equal(got, del) {
			return t, false
		}
		return t.Delete(off, int64(len(del))).Insert(off, ins), true
	}
	// Up from the saved state to the root, then down every branch.
	known := make([]bool, n)
	h.states[st.Saved].text, known[st.Saved] = t, true
	for i := st.Saved; i > 0; i = st.Steps[i].Parent {
		step := st.Steps[i]
		pt, ok := replace(h.states[i].text, step.Off, step.New, step.Old)
		if !ok {
			return nil, errBadHistory
		}
		if !known[step.Parent] {
			h.states[step.Parent].text, known[step.Parent] = pt, true
		}
	}
	queue := []int{0}
	for len(queue) > 0 {
		i := queue[0]
		queue = queue[1:]
		for _, c := range children[i] {
			if !known[c] {
				ct, ok := replace(h.states[i].text, st.Steps[c].Off, st.Steps[c].Old, st.Steps[c].New)
				if !ok {
					return nil, errBadHistory
				}
				h.states[c].text, known[c] = ct, true
			}
			queue = append(queue, c)
		}
	}
	h.root, h.cur, h.saved = h.states[0], h.states[st.Saved], h.states[st.Saved]
	return h, nil
}
