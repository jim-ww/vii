package text

// Change replaces Del bytes at Off with Ins.
type Change struct {
	Off, Del int64
	Ins      []byte
}

// batchMin is the number of changes from which ReplaceAll rebuilds the
// tree instead of editing it change by change.
var batchMin = 256

// ReplaceAll returns a Text with the changes made: non-overlapping, in
// ascending order, offsets in t. Many changes (a substitution over the
// whole file) rebuild the tree in one pass instead of one path copy per
// change. Changes out of order are made one by one, last first.
func (t Text) ReplaceAll(cs []Change) Text {
	ordered := true
	var end int64
	for _, c := range cs {
		if c.Off < end || c.Del < 0 || c.Off+c.Del > t.Size() {
			ordered = false
			break
		}
		end = c.Off + c.Del
	}
	// Rebuilding costs a node per piece; editing, a path per change.
	if len(cs) < batchMin || t.root.cnt() > 16*len(cs) || !ordered {
		// One by one, last first, so earlier offsets stay valid.
		for i := len(cs) - 1; i >= 0; i-- {
			c := cs[i]
			if c.Del > 0 {
				t = t.Delete(c.Off, c.Del)
			}
			if len(c.Ins) > 0 {
				t = t.Insert(c.Off, c.Ins)
			}
		}
		return t
	}
	if t.add == nil {
		t.add = &addBuf{}
	}
	// All inserted text in one add buffer block.
	var total int
	for _, c := range cs {
		total += len(c.Ins)
	}
	all := make([]byte, 0, total)
	for _, c := range cs {
		all = append(all, c.Ins...)
	}
	data := t.add.append(all)

	type part struct {
		p   piece
		pnl int64 // newlines in p if known, else -1
	}
	var out []part
	emit := func(p piece, pnl int64) {
		if p.n > 0 {
			out = append(out, part{p, pnl})
		}
	}
	ci, inserted, used := 0, false, 0
	insert := func() {
		if inserted {
			return
		}
		inserted = true
		n := len(cs[ci].Ins)
		ins := data[used : used+n : used+n]
		used += n
		// Joined with a small added piece before it, as Insert does, so
		// typing at many places doesn't leave a piece per keystroke.
		if k := len(out) - 1; n > 0 && k >= 0 && out[k].p.data != nil && out[k].p.n+int64(n) <= mergeLimit {
			joined := t.add.append(append(append(make([]byte, 0, int(out[k].p.n)+n), out[k].p.data...), ins...))
			out[k] = part{piece{data: joined, n: int64(len(joined))}, -1}
			return
		}
		emit(piece{data: ins, n: int64(n)}, -1)
	}
	var pos int64 // offset of the current piece
	var walk func(n *node)
	walk = func(n *node) {
		if n == nil {
			return
		}
		walk(n.left)
		p, plen := n.p, n.p.n
		cur := pos // start of the part of p not yet emitted or deleted
		whole := true
		for ci < len(cs) && cs[ci].Off <= pos+plen {
			c := cs[ci]
			if c.Off > cur {
				emit(p.sub(cur-pos, c.Off-cur), -1)
				cur = c.Off
			}
			whole = false
			insert()
			if delEnd := c.Off + c.Del; delEnd <= pos+plen {
				cur = max(cur, delEnd)
				ci, inserted = ci+1, false
				continue
			}
			cur = pos + plen // the deletion goes on into the next pieces
			break
		}
		if whole {
			emit(p, n.pnl.Load()) // untouched: keeps its newline count
		} else if cur < pos+plen {
			emit(p.sub(cur-pos, pos+plen-cur), -1)
		}
		pos += plen
		walk(n.right)
	}
	walk(t.root)
	for ; ci < len(cs); ci, inserted = ci+1, false {
		insert() // at the end of the text
	}

	// A treap over the parts with fresh random priorities, built in
	// linear time: the Cartesian tree of the priorities, by a stack.
	prio := make([]uint64, len(out))
	left, right := make([]int, len(out)), make([]int, len(out))
	var stack []int
	for i := range out {
		prio[i] = nextPrio()
		left[i], right[i] = -1, -1
		last := -1
		for len(stack) > 0 && prio[stack[len(stack)-1]] < prio[i] {
			last = stack[len(stack)-1]
			stack = stack[:len(stack)-1]
		}
		left[i] = last
		if len(stack) > 0 {
			right[stack[len(stack)-1]] = i
		}
		stack = append(stack, i)
	}
	var assemble func(i int) *node
	assemble = func(i int) *node {
		if i < 0 {
			return nil
		}
		l, r := assemble(left[i]), assemble(right[i])
		return build(l, out[i].p, r, prio[i], out[i].pnl)
	}
	t.root = nil
	if len(stack) > 0 {
		t.root = assemble(stack[0])
	}
	return t
}
