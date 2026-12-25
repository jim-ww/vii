// Package diff computes line differences with Myers' algorithm.
package diff

import (
	"bytes"
	"slices"
)

// Split returns the lines of b with their line breaks.
func Split(b []byte) []string {
	var out []string
	for l := range bytes.Lines(b) {
		out = append(out, string(l))
	}
	return out
}

// Hunk is a run of changed lines: Old lines starting at OldStart were
// replaced by New lines starting at NewStart (0-based). A pure insertion
// has OldLines 0, a pure deletion NewLines 0.
type Hunk struct {
	OldStart, OldLines int
	NewStart, NewLines int
}

// Lines returns the hunks turning a into b.
func Lines(a, b []string) []Hunk {
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	ops := anchored(a[pre:len(a)-suf], b[pre:len(b)-suf])
	var hunks []Hunk
	i, j := pre, pre
	for k := 0; k < len(ops); {
		if ops[k] == 'e' {
			i++
			j++
			k++
			continue
		}
		h := Hunk{OldStart: i, NewStart: j}
		for k < len(ops) && ops[k] != 'e' {
			if ops[k] == 'd' {
				i++
				h.OldLines++
			} else {
				j++
				h.NewLines++
			}
			k++
		}
		hunks = append(hunks, h)
	}
	return hunks
}

// Ops returns an edit script: 'e' keep, 'd' delete from a, 'i' insert
// from b. Beyond maxD differences it gives up on minimality and replaces
// the rest, bounding the cost. Each step keeps only the diagonals it
// reached, so memory grows with the square of the differences, not with
// the file size.
func Ops(a, b []string) []byte {
	if ops, ok := ops(a, b, 4096); ok {
		return ops
	}
	// Too different: delete all, insert all.
	out := make([]byte, 0, len(a)+len(b))
	for range a {
		out = append(out, 'd')
	}
	for range b {
		out = append(out, 'i')
	}
	return out
}

// ops is Myers' diff giving up (false) beyond maxD differences.
func ops(a, b []string, maxD int) ([]byte, bool) {
	n, m := len(a), len(b)
	if n == 0 && m == 0 {
		return nil, true
	}
	limit := min(n+m, maxD)
	off := limit + 1
	v := make([]int, 2*limit+3)
	var trace [][]int // trace[d] holds v[off-d-1 : off+d+2] before step d
	for d := 0; d <= limit; d++ {
		trace = append(trace, slices.Clone(v[off-d-1:off+d+2]))
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || k != d && v[off+k-1] < v[off+k+1] {
				x = v[off+k+1]
			} else {
				x = v[off+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[off+k] = x
			if x >= n && y >= m {
				return backtrack(trace, n, m, d), true
			}
		}
	}
	return nil, false
}

func backtrack(trace [][]int, n, m, d int) []byte {
	x, y := n, m
	var rev []byte
	for ; d > 0; d-- {
		saved := trace[d] // diagonal k is at index k+d+1
		at := func(k int) int { return saved[k+d+1] }
		k := x - y
		var pk int
		if k == -d || k != d && at(k-1) < at(k+1) {
			pk = k + 1
		} else {
			pk = k - 1
		}
		px := at(pk)
		py := px - pk
		for x > px && y > py {
			rev = append(rev, 'e')
			x--
			y--
		}
		if x == px {
			rev = append(rev, 'i')
		} else {
			rev = append(rev, 'd')
		}
		x, y = px, py
	}
	for x > 0 && y > 0 {
		rev = append(rev, 'e')
		x--
		y--
	}
	slices.Reverse(rev)
	return rev
}

// anchored is Ops for long inputs split at anchors first: lines that
// occur once in each, kept in order (the longest increasing run of their
// positions, as patience diff does). The gaps between them are diffed
// with Ops, so scattered changes over a large file stay cheap instead of
// making one diff with thousands of differences.
func anchored(a, b []string) []byte {
	if len(a)+len(b) < 1024 {
		return Ops(a, b)
	}
	// Few differences: Myers directly, giving up early otherwise.
	if ops, ok := ops(a, b, 256); ok {
		return ops
	}
	type seen struct{ na, nb, ia, ib int }
	count := make(map[string]*seen, len(a))
	for i, l := range a {
		s := count[l]
		if s == nil {
			s = &seen{}
			count[l] = s
		}
		s.na++
		s.ia = i
	}
	for i, l := range b {
		if s := count[l]; s != nil {
			s.nb++
			s.ib = i
		}
	}
	// Unique pairs in order of a.
	var pa, pb []int
	for i, l := range a {
		if s := count[l]; s.na == 1 && s.nb == 1 && s.ia == i {
			pa, pb = append(pa, i), append(pb, s.ib)
		}
	}
	keep := lis(pb)
	if len(keep) == 0 {
		return Ops(a, b)
	}
	var out []byte
	ia, ib := 0, 0
	for _, k := range keep {
		out = append(out, Ops(a[ia:pa[k]], b[ib:pb[k]])...)
		out = append(out, 'e')
		ia, ib = pa[k]+1, pb[k]+1
	}
	return append(out, Ops(a[ia:], b[ib:])...)
}

// lis returns the indices of a longest strictly increasing subsequence
// of xs.
func lis(xs []int) []int {
	var tails []int // tails[l]: index of the smallest tail of a run of length l+1
	prev := make([]int, len(xs))
	for i, x := range xs {
		lo, hi := 0, len(tails)
		for lo < hi {
			m := (lo + hi) / 2
			if xs[tails[m]] < x {
				lo = m + 1
			} else {
				hi = m
			}
		}
		prev[i] = -1
		if lo > 0 {
			prev[i] = tails[lo-1]
		}
		if lo == len(tails) {
			tails = append(tails, i)
		} else {
			tails[lo] = i
		}
	}
	out := make([]int, len(tails))
	for i, k := len(tails)-1, -1; i >= 0; i-- {
		if k < 0 {
			k = tails[len(tails)-1]
		}
		out[i] = k
		k = prev[k]
	}
	return out
}
