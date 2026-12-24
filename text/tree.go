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
	count       int          // pieces in subtree
	nl          atomic.Int64 // newlines in subtree, -1 if not yet known
	pnl         atomic.Int64 // newlines in p, -1 if not yet known
	idx         atomic.Pointer[lineIndex]
}

// indexBlock is the granularity of a piece's newline index: finding a
// line or counting newlines within a piece scans at most this many bytes.
const indexBlock = 4 << 10

// lineIndex holds, for each indexBlock-sized block of a piece's first
// covered bytes, the number of newlines before it, and the count in the
// covered part. Built with bytes.Count, it costs 4 bytes per block (1MB
// per GB). It covers only as far as lookups needed, growing by doubling,
// so editing a large piece doesn't read all of it.
type lineIndex struct {
	before  []uint32
	count   int64 // newlines in the covered part
	covered int64 // bytes indexed: a multiple of indexBlock, or the piece size
}

// indexTo returns the piece's newline index covering at least its first
// upto bytes (or all of it), extending it if needed.
func (n *node) indexTo(src Source, upto int64) (*lineIndex, error) {
	old := n.idx.Load()
	if old != nil && (old.covered >= upto || old.covered == n.p.n) {
		return old, nil
	}
	var from, count int64
	var before []uint32
	if old != nil {
		from, count = old.covered, old.count
		before = make([]uint32, len(old.before), n.p.n/indexBlock+1)
		copy(before, old.before)
	}
	to := max(upto, 2*from, unindexedScan)
	to = min((to+indexBlock-1)/indexBlock*indexBlock, n.p.n)
	err := n.p.scan(src, from, to, func(b []byte, at int64) bool {
		// Scans start block-aligned and read multiples of the block size.
		for i := 0; i < len(b); i += indexBlock {
			before = append(before, uint32(count))
			count += int64(bytes.Count(b[i:min(i+indexBlock, len(b))], nl))
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	ix := &lineIndex{before: before, count: count, covered: to}
	n.idx.Store(ix)
	if to == n.p.n {
		n.pnl.Store(count)
	}
	return ix, nil
}

// index returns the piece's complete newline index.
func (n *node) index(src Source) (*lineIndex, error) { return n.indexTo(src, n.p.n) }

// pieceNth returns the offset within the piece of its k-th newline
// (k >= 1), or false and the piece's newline count.
func (n *node) pieceNth(src Source, k int64) (pos, count int64, found bool, err error) {
	if pnl := n.pnl.Load(); pnl >= 0 && k > pnl {
		return 0, pnl, false, nil
	}
	ix, err := n.indexTo(src, 0)
	for err == nil && ix.count < k && ix.covered < n.p.n {
		ix, err = n.indexTo(src, 2*ix.covered)
	}
	if err != nil {
		return 0, 0, false, err
	}
	if k > ix.count {
		return 0, ix.count, false, nil
	}
	// The last block with fewer than k newlines before it.
	lo, hi := 0, len(ix.before)
	for lo < hi {
		m := (lo + hi) / 2
		if int64(ix.before[m]) < k {
			lo = m + 1
		} else {
			hi = m
		}
	}
	blk := lo - 1
	rem := k - int64(ix.before[blk])
	pos = -1
	err = n.p.scan(src, int64(blk)*indexBlock, n.p.n, func(b []byte, at int64) bool {
		for i := 0; ; {
			x := bytes.IndexByte(b[i:], '\n')
			if x < 0 {
				return true
			}
			i += x
			if rem--; rem == 0 {
				pos = at + int64(i)
				return false
			}
			i++
		}
	})
	if err == nil && pos < 0 {
		err = ErrSourceChanged
	}
	return pos, 0, pos >= 0, err
}

// unindexedScan is the least a piece's index covers when built.
const unindexedScan = 64 << 10

// countBefore returns the number of newlines in the piece before off.
func (n *node) countBefore(src Source, off int64) (int64, error) {
	ix, err := n.indexTo(src, off+1)
	if err != nil {
		return 0, err
	}
	blk := off / indexBlock
	if blk >= int64(len(ix.before)) {
		return ix.count, nil
	}
	c, err := n.p.countNewlines(src, blk*indexBlock, off)
	return int64(ix.before[blk]) + c, err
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
	n.count = l.cnt() + 1 + r.cnt()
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

// with returns a copy of n with new children; the piece and its memoized
// line data carry over.
func (n *node) with(l, r *node) *node {
	c := build(l, n.p, r, n.prio, n.pnl.Load())
	c.idx.Store(n.idx.Load())
	return c
}

func (n *node) cnt() int {
	if n == nil {
		return 0
	}
	return n.count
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
	ix, err := n.index(src)
	if err != nil {
		return 0, err
	}
	return ix.count, nil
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
		pos, pc, found, err = n.pieceNth(src, k-lc)
		if found || err != nil {
			return base + pos, 0, found, err
		}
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
func split(src Source, t *node, off int64) (*node, *node) {
	if t == nil {
		return nil, nil
	}
	ls := t.left.sz()
	switch {
	case off <= ls:
		if off == 0 {
			return nil, t
		}
		a, b := split(src, t.left, off)
		return a, t.with(b, t.right)
	case off >= ls+t.p.n:
		if off == t.size {
			return t, nil
		}
		a, b := split(src, t.right, off-ls-t.p.n)
		return t.with(t.left, a), b
	default:
		// The halves get fresh priorities: reusing t's in both would
		// leave equal priorities that chain up as pieces are split and
		// extended again (typing and deleting at the same place).
		k := off - ls
		lp, rp := t.p.sub(0, k), t.p.sub(k, t.p.n-k)
		// Newline counts of the halves: the smaller one is counted, the
		// other follows from the piece's, so a split doesn't rescan a
		// large piece.
		lnl, rnl := int64(-1), int64(-1)
		if pnl := t.pnl.Load(); pnl >= 0 && t.p.data == nil {
			if k <= t.p.n-k {
				if c, err := t.p.countNewlines(src, 0, k); err == nil {
					lnl, rnl = c, pnl-c
				}
			} else if c, err := t.p.countNewlines(src, k, t.p.n); err == nil {
				lnl, rnl = pnl-c, c
			}
		}
		return merge(t.left, build(nil, lp, nil, nextPrio(), lnl)), merge(build(nil, rp, nil, nextPrio(), rnl), t.right)
	}
}

// extendAt returns t with p appended to the piece ending at off, if that
// piece is added text: in place when it ends the add buffer, else copied
// together with p when small. Only the path to that piece is copied.
func extendAt(t *node, off int64, a *addBuf, p []byte) (*node, bool) {
	if t == nil {
		return nil, false
	}
	ls := t.left.sz()
	switch end := ls + t.p.n; {
	case off <= ls:
		l, ok := extendAt(t.left, off, a, p)
		if !ok {
			return nil, false
		}
		return t.with(l, t.right), true
	case off > end:
		r, ok := extendAt(t.right, off-end, a, p)
		if !ok {
			return nil, false
		}
		return t.with(t.left, r), true
	case off < end || t.p.data == nil:
		return nil, false
	}
	d, ok := a.extend(t.p.data, p)
	if !ok {
		if t.p.n+int64(len(p)) > mergeLimit {
			return nil, false
		}
		joined := make([]byte, 0, int(t.p.n)+len(p))
		d = a.append(append(append(joined, t.p.data...), p...))
	}
	return build(t.left, piece{data: d, n: int64(len(d))}, t.right, t.prio, -1), true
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
