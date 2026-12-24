package text

import "time"

// History is an undo tree of text states. Undo and redo move along the
// current branch; Back and Forward move through states in creation order
// across branches (vim's g- and g+); Earlier and Later move by time.
//
// Every move returns the edits that turn the previous state into the new
// one, so marks and selections can follow.
type History struct {
	root, cur, saved *state
	states           []*state // by seq
}

type state struct {
	parent *state
	redo   *state // child that redo moves to: the most recently left one
	text   Text
	edits  []Edit // from parent to this state
	seq    int
	time   time.Time
}

// NewHistory starts a history at t.
func NewHistory(t Text) *History {
	s := &state{text: t, time: time.Now()}
	return &History{root: s, cur: s, saved: s, states: []*state{s}}
}

// Text returns the current state's text.
func (h *History) Text() Text { return h.cur.text }

// Commit records t, reached from the current state through edits, as a
// new state and makes it current. Empty edit lists are ignored.
func (h *History) Commit(t Text, edits []Edit) {
	if len(edits) == 0 {
		return
	}
	s := &state{parent: h.cur, text: t, edits: edits, seq: len(h.states), time: time.Now()}
	h.cur.redo = s
	h.states = append(h.states, s)
	h.cur = s
}

// Undo moves to the parent state. It returns false at the root.
func (h *History) Undo() ([]Edit, bool) {
	if h.cur.parent == nil {
		return nil, false
	}
	return h.moveTo(h.cur.parent), true
}

// Redo moves to the most recently left child. It returns false if there
// is none.
func (h *History) Redo() ([]Edit, bool) {
	if h.cur.redo == nil {
		return nil, false
	}
	return h.moveTo(h.cur.redo), true
}

// Back moves to the state created just before the current one, possibly
// on another branch. It returns false at the root.
func (h *History) Back() ([]Edit, bool) {
	if h.cur.seq == 0 {
		return nil, false
	}
	return h.moveTo(h.states[h.cur.seq-1]), true
}

// Forward moves to the state created just after the current one.
func (h *History) Forward() ([]Edit, bool) {
	if h.cur.seq+1 >= len(h.states) {
		return nil, false
	}
	return h.moveTo(h.states[h.cur.seq+1]), true
}

// Earlier moves to the newest state created at least d before the
// current one, or the root.
func (h *History) Earlier(d time.Duration) []Edit {
	limit := h.cur.time.Add(-d)
	target := h.root
	for _, s := range h.states[:h.cur.seq] {
		if !s.time.After(limit) {
			target = s
		}
	}
	return h.moveTo(target)
}

// Later moves to the oldest state created at least d after the current
// one, or the newest state.
func (h *History) Later(d time.Duration) []Edit {
	limit := h.cur.time.Add(d)
	target := h.states[len(h.states)-1]
	for _, s := range h.states[h.cur.seq+1:] {
		if !s.time.Before(limit) {
			target = s
			break
		}
	}
	return h.moveTo(target)
}

// Goto moves to state seq (0 is the root, then in creation order). It
// returns false if there is no such state.
func (h *History) Goto(seq int) ([]Edit, bool) {
	if seq < 0 || seq >= len(h.states) {
		return nil, false
	}
	return h.moveTo(h.states[seq]), true
}

// Seq returns the current state's number.
func (h *History) Seq() int { return h.cur.seq }

// Leaf describes a state no other was made from: an end of a branch.
type Leaf struct {
	Seq     int
	Changes int // states from the root to it
	Time    time.Time
}

// Leaves returns the ends of the branches, in creation order.
func (h *History) Leaves() []Leaf {
	parent := make(map[*state]bool, len(h.states))
	for _, s := range h.states {
		if s.parent != nil {
			parent[s.parent] = true
		}
	}
	var out []Leaf
	for _, s := range h.states[1:] {
		if parent[s] {
			continue
		}
		n := 0
		for p := s; p.parent != nil; p = p.parent {
			n++
		}
		out = append(out, Leaf{s.seq, n, s.time})
	}
	return out
}

// MarkSaved records the current state as the one on disk.
func (h *History) MarkSaved() { h.saved = h.cur }

// Modified reports whether the current state differs from the saved one.
func (h *History) Modified() bool { return h.cur != h.saved }

// moveTo makes target current and returns the edits from the old current
// state: inverse edits up to the common ancestor, then edits down.
func (h *History) moveTo(target *state) []Edit {
	from := h.cur
	depth := func(s *state) int {
		d := 0
		for ; s.parent != nil; s = s.parent {
			d++
		}
		return d
	}
	a, b := from, target
	da, db := depth(a), depth(b)
	var up, down []*state
	for ; da > db; da-- {
		up = append(up, a)
		a = a.parent
	}
	for ; db > da; db-- {
		down = append(down, b)
		b = b.parent
	}
	for a != b {
		up = append(up, a)
		down = append(down, b)
		a, b = a.parent, b.parent
	}
	var edits []Edit
	for _, s := range up {
		s.parent.redo = s
		for i := len(s.edits) - 1; i >= 0; i-- {
			edits = append(edits, s.edits[i].Inverse())
		}
	}
	for i := len(down) - 1; i >= 0; i-- {
		s := down[i]
		s.parent.redo = s
		edits = append(edits, s.edits...)
	}
	h.cur = target
	return edits
}
