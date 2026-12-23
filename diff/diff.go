// Package diff computes line differences with Myers' algorithm.
package diff

import "slices"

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
	ops := Ops(a[pre:len(a)-suf], b[pre:len(b)-suf])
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
	n, m := len(a), len(b)
	if n == 0 && m == 0 {
		return nil
	}
	const maxD = 4096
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
				return backtrack(trace, n, m, d)
			}
		}
	}
	// Too different: delete all, insert all.
	out := make([]byte, 0, n+m)
	for range n {
		out = append(out, 'd')
	}
	for range m {
		out = append(out, 'i')
	}
	return out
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
