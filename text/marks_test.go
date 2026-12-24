package text

import (
	"fmt"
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

// modelMark is the reference for TestMarksModel: positions moved by
// Transform one by one.
type modelMark struct {
	off int64
	g   Gravity
}

// checkMarks verifies the chunk structure: chunks non-empty and bounded,
// positions sorted across them, entries pointing at their slots.
func checkMarks(t *testing.T, ms *Marks) {
	t.Helper()
	prev := int64(-1 << 62)
	n := 0
	for ci, c := range ms.chunks {
		if c.idx != ci {
			t.Fatalf("chunk %d has index %d", ci, c.idx)
		}
		if len(c.offs) == 0 || len(c.offs) > maxChunk || len(c.offs) != len(c.ids) {
			t.Fatalf("chunk %d has %d offs, %d ids", ci, len(c.offs), len(c.ids))
		}
		for i, id := range c.ids {
			off := c.abs(i)
			if off < prev {
				t.Fatalf("chunk %d slot %d: %d after %d", ci, i, off, prev)
			}
			prev = off
			if e := ms.entries[id]; !e.used || e.c != c || int(e.slot) != i {
				t.Fatalf("entry %d points at %p/%d, is in %p/%d", id, e.c, e.slot, c, i)
			}
			n++
		}
	}
	if n != ms.live {
		t.Fatalf("%d marks in chunks, %d live", n, ms.live)
	}
}

// TestMarksModel runs random operations on Marks and a model.
func TestMarksModel(t *testing.T) {
	r := rand.New(rand.NewPCG(21, 22))
	for round := range 60 {
		var ms Marks
		model := map[Mark]*modelMark{}
		size := int64(2000 + r.IntN(5000))
		randOff := func() int64 { return int64(r.IntN(int(size) + 1)) }
		for step := range 1500 {
			switch op := r.IntN(100); {
			case op < 30 || len(model) < 50:
				g := Gravity(r.IntN(2))
				off := randOff()
				if r.IntN(4) == 0 && len(model) > 0 { // pile marks on one place
					for _, mm := range model {
						off = mm.off
						break
					}
				}
				model[ms.Add(off, g)] = &modelMark{off, g}
			case op < 40:
				for m := range model {
					ms.Remove(m)
					delete(model, m)
					break
				}
			case op < 42: // many at once
				if r.IntN(2) == 0 {
					offs := make([]int64, 20+r.IntN(400))
					g := Gravity(r.IntN(2))
					for i := range offs {
						offs[i] = randOff()
					}
					for i, m := range ms.AddMany(offs, g) {
						model[m] = &modelMark{offs[i], g}
					}
				} else {
					var rm []Mark
					for m := range model {
						if r.IntN(2) == 0 {
							rm = append(rm, m)
						}
					}
					ms.RemoveMany(rm)
					for _, m := range rm {
						delete(model, m)
					}
				}
			case op < 45:
				for m, mm := range model {
					mm.off = randOff()
					ms.Set(m, mm.off)
					break
				}
			case op < 75: // one edit
				off := randOff()
				del := min(int64(r.IntN(40)), size-off)
				if r.IntN(10) == 0 {
					del = min(int64(r.IntN(2000)), size-off) // swallows many marks
				}
				ed := Edit{off, del, int64(r.IntN(30))}
				ms.Apply(ed)
				for _, mm := range model {
					mm.off = Transform(mm.off, mm.g, ed)
				}
				size += ed.Ins - ed.Del
			case op < 85: // a sequence
				var eds []Edit
				cur := size
				for range 2 + r.IntN(8) {
					off := int64(r.IntN(int(cur) + 1))
					del := min(int64(r.IntN(20)), cur-off)
					ed := Edit{off, del, int64(r.IntN(10))}
					eds = append(eds, ed)
					cur += ed.Ins - ed.Del
				}
				ms.Apply(eds...)
				for _, mm := range model {
					for _, ed := range eds {
						mm.off = Transform(mm.off, mm.g, ed)
					}
				}
				size = cur
			case op < 97: // a batch, few or many edits
				var batch []Edit
				var at int64
				n := 1 + r.IntN(5)
				if r.IntN(3) == 0 {
					n = 50 + r.IntN(400)
				}
				for range n {
					at += int64(r.IntN(30))
					if at > size {
						break
					}
					del := min(int64(r.IntN(6)), size-at)
					if r.IntN(20) == 0 {
						del = min(int64(r.IntN(300)), size-at)
					}
					batch = append(batch, Edit{at, del, int64(r.IntN(5))})
					at += del + 1
				}
				ms.ApplyBatch(batch)
				// The model: applied last first, one by one.
				for _, mm := range model {
					for i := len(batch) - 1; i >= 0; i-- {
						mm.off = Transform(mm.off, mm.g, batch[i])
					}
				}
				for _, ed := range batch {
					size += ed.Ins - ed.Del
				}
			default:
				size = max(size-int64(r.IntN(100)), 0)
				ms.Clamp(size)
				for _, mm := range model {
					mm.off = min(mm.off, size)
				}
			}
			checkMarks(t, &ms)
			for m, mm := range model {
				if got, ok := ms.Get(m); !ok || got != mm.off {
					t.Fatalf("round %d step %d: mark at %d (%v), want %d", round, step, got, ok, mm.off)
				}
			}
		}
	}
}

// BenchmarkMarks measures moving marks through a typed character, with
// marks every 20 bytes (diagnostics, decorations) in a 1MB text.
func BenchmarkMarks(b *testing.B) {
	for _, n := range []int{1000, 50000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			var ms Marks
			for i := range n {
				ms.Add(int64(i)*(1<<20)/int64(n), Gravity(i%2))
			}
			off := int64(1 << 19)
			for b.Loop() {
				ms.Apply(Edit{Off: off, Ins: 1})
				off++
			}
		})
	}
}
