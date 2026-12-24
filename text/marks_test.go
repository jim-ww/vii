package text

import (
	"math/rand/v2"
	"testing"
)

// TestApplyAsBatch checks applying edit sequences that form a batch
// moves marks as applying them one by one does.
func TestApplyAsBatch(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	for round := range 2000 {
		size := int64(200)
		var edits []Edit
		n := 5 + r.IntN(20)
		switch round % 3 {
		case 0: // descending, apart
			off := size
			for range n {
				off -= 2 + int64(r.IntN(8))
				del := min(int64(r.IntN(3)), off-1)
				off -= del
				if off < 0 {
					break
				}
				edits = append(edits, Edit{Off: off, Del: del, Ins: int64(r.IntN(4))})
				off-- // a gap below
			}
		case 1: // ascending, after each insertion
			off, cur := int64(0), size
			for range n {
				off += 1 + int64(r.IntN(8))
				del := int64(r.IntN(3))
				if off+del > cur {
					break
				}
				ins := int64(r.IntN(4))
				edits = append(edits, Edit{Off: off, Del: del, Ins: ins})
				cur += ins - del
				off += ins + 1
			}
		default: // anything
			cur := size
			for range n {
				off := int64(r.IntN(int(cur) + 1))
				del := min(int64(r.IntN(4)), cur-off)
				ins := int64(r.IntN(4))
				edits = append(edits, Edit{Off: off, Del: del, Ins: ins})
				cur += ins - del
			}
		}
		var ms Marks
		var want []int64
		var ids []Mark
		for off := int64(0); off <= size; off++ {
			for _, g := range []Gravity{Left, Right} {
				ids = append(ids, ms.Add(off, g))
				o := off
				for _, e := range edits {
					o = Transform(o, g, e)
				}
				want = append(want, o)
			}
		}
		ms.Apply(edits...)
		for i, id := range ids {
			if got, _ := ms.Get(id); got != want[i] {
				t.Fatalf("round %d: mark %d at %d, want %d\nedits %v", round, i, got, want[i], edits)
			}
		}
	}
}
