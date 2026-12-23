package text

import (
	"bytes"
	"sync/atomic"
)

// node is a treap node keyed implicitly by byte offset. Every node holds
// one piece. Nodes are never modified after construction, except for the
// memoized newline counts, which are derived values written atomically.
type node struct {
	left, right *node
	prio        uint64
	p           piece
	size        int64        // bytes in subtree
	nl          atomic.Int64 // newlines in subtree, -1 if not yet known
	pnl         atomic.Int64 // newlines in p, -1 if not yet known
}

var prioSeq atomic.Uint64

// nextPrio returns a well-mixed priority (splitmix64 over a counter), so
// tree shape is deterministic for a given sequence of operations.
func nextPrio() uint64 {
	z := prioSeq.Add(0x9e3779b97f4a7c15)
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

func newNode(p piece) *node {
	return build(nil, p, nil, nextPrio(), -1)
}

// build makes a node and fills in aggregates. pnl is the piece's newline
// count if known, else -1; for added text it is computed here.
func build(l *node, p piece, r *node, prio uint64, pnl int64) *node {
	n := &node{left: l, right: r, prio: prio, p: p}
	n.size = l.sz() + p.n + r.sz()
	if pnl < 0 && p.data != nil {
		pnl = int64(bytes.Count(p.data, nl))
	}
	n.pnl.Store(pnl)
	n.nl.Store(-1)
	if pnl >= 0 {
		ln, rn := l.knownNL(), r.knownNL()
		if ln >= 0 && rn >= 0 {
			n.nl.Store(ln + pnl + rn)
		}
	}
	return n
}

func (n *node) with(l, r *node) *node {
	return build(l, n.p, r, n.prio, n.pnl.Load())
}

func (n *node) sz() int64 {
	if n == nil {
		return 0
	}
	return n.size
}

func (n *node) knownNL() int64 {
	if n == nil {
		return 0
	}
	return n.nl.Load()
}

func (n *node) pieceNewlines(src Source) (int64, error) {
	if c := n.pnl.Load(); c >= 0 {
		return c, nil
	}
	c, err := n.p.countNewlines(src, 0, n.p.n)
	if err != nil {
		return 0, err
	}
	n.pnl.Store(c)
	return c, nil
}

func (n *node) newlines(src Source) (int64, error) {
	if n == nil {
		return 0, nil
	}
	if c := n.nl.Load(); c >= 0 {
		return c, nil
	}
	l, err := n.left.newlines(src)
	if err != nil {
		return 0, err
	}
	p, err := n.pieceNewlines(src)
	if err != nil {
		return 0, err
	}
	r, err := n.right.newlines(src)
	if err != nil {
		return 0, err
	}
	n.nl.Store(l + p + r)
	return l + p + r, nil
}

// nth looks for the k-th newline (k >= 1) in the subtree, scanning in
// order and skipping subtrees whose count is known. If found, it returns
// the newline's offset; otherwise the subtree's newline count, which is
// memoized since the whole subtree was scanned.
func (n *node) nth(src Source, k int64) (pos, count int64, found bool, err error) {
	if n == nil {
		return 0, 0, false, nil
	}
	if c := n.nl.Load(); c >= 0 && c < k {
		return 0, c, false, nil
	}
	pos, lc, found, err := n.left.nth(src, k)
	if found || err != nil {
		return pos, 0, found, err
	}
	base := n.left.sz()
	var pc int64
	if c := n.pnl.Load(); c >= 0 && c < k-lc {
		pc = c
	} else {
		pos, pc, found, err = n.p.nth(src, k-lc)
		if found || err != nil {
			return base + pos, 0, found, err
		}
		n.pnl.Store(pc)
	}
	base += n.p.n
	pos, rc, found, err := n.right.nth(src, k-lc-pc)
	if found || err != nil {
		return base + pos, 0, found, err
	}
	n.nl.Store(lc + pc + rc)
	return 0, lc + pc + rc, false, nil
}

// merge concatenates a and b.
func merge(a, b *node) *node {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	case a.prio >= b.prio:
		return a.with(a.left, merge(a.right, b))
	default:
		return b.with(merge(a, b.left), b.right)
	}
}

// split returns the first off bytes of t and the rest.
func split(t *node, off int64) (*node, *node) {
	if t == nil {
		return nil, nil
	}
	ls := t.left.sz()
	switch {
	case off <= ls:
		if off == 0 {
			return nil, t
		}
		a, b := split(t.left, off)
		return a, t.with(b, t.right)
	case off >= ls+t.p.n:
		if off == t.size {
			return t, nil
		}
		a, b := split(t.right, off-ls-t.p.n)
		return t.with(t.left, a), b
	default:
		// Both halves keep t's priority, which preserves the heap order.
		k := off - ls
		return build(t.left, t.p.sub(0, k), nil, t.prio, -1),
			build(nil, t.p.sub(k, t.p.n-k), t.right, t.prio, -1)
	}
}

// extendLast appends p to the last piece of t in place, if that piece is
// added text ending at the end of the add buffer.
func extendLast(t *node, a *addBuf, p []byte) (*node, bool) {
	if t == nil {
		return nil, false
	}
	if t.right != nil {
		r, ok := extendLast(t.right, a, p)
		if !ok {
			return nil, false
		}
		return t.with(t.left, r), true
	}
	if t.p.data == nil {
		return nil, false
	}
	d, ok := a.extend(t.p.data, p)
	if !ok {
		return nil, false
	}
	return build(t.left, piece{data: d, n: int64(len(d))}, nil, t.prio, -1), true
}

// walk calls fn for each piece overlapping [off, end), in order, with the
// number of leading piece bytes to skip. It stops when fn returns false.
func (n *node) walk(off int64, fn func(p piece, skip int64) bool) bool {
	if n == nil {
		return true
	}
	ls := n.left.sz()
	if off < ls {
		if !n.left.walk(off, fn) {
			return false
		}
		off = ls
	}
	if off < ls+n.p.n {
		if !fn(n.p, off-ls) {
			return false
		}
	}
	return n.right.walk(max(off-ls-n.p.n, 0), fn)
}
