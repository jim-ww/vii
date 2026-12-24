package text

import (
	"math/rand/v2"
	"testing"
)

func TestSpan(t *testing.T) {
	for _, tt := range []struct {
		from, to  int64
		edits     []Edit
		off, o, n int64
	}{
		{10, 9, []Edit{{5, 1, 0}}, 5, 1, 0},
		{10, 12, []Edit{{10, 0, 2}}, 10, 0, 2},
		{10, 10, []Edit{{2, 1, 1}, {7, 1, 1}}, 2, 6, 6},
		{10, 13, []Edit{{7, 0, 2}, {1, 0, 1}}, 1, 6, 9},
		{4, 0, []Edit{{0, 4, 0}}, 0, 4, 0},
	} {
		off, o, n := span(tt.from, tt.to, tt.edits)
		if off != tt.off || o != tt.o || n != tt.n {
			t.Errorf("span(%d, %d, %v) = %d %d %d, want %d %d %d", tt.from, tt.to, tt.edits, off, o, n, tt.off, tt.o, tt.n)
		}
	}
}

// TestStoreRestore builds random histories with branches, stores them and
// rebuilds them from the saved state's content alone.
func TestStoreRestore(t *testing.T) {
	for seed := range uint64(50) {
		r := rand.New(rand.NewPCG(seed, 7))
		tx := FromBytes([]byte("hello\nworld\n"))
		h := NewHistory(tx)
		for range 60 {
			switch r.IntN(5) {
			case 0:
				h.Undo()
			case 1:
				h.Redo()
			case 2:
				h.Goto(r.IntN(len(h.states)))
			default:
				tx = h.Text()
				var edits []Edit
				for range 1 + r.IntN(3) {
					off := r.Int64N(tx.Size() + 1)
					del := r.Int64N(tx.Size() - off + 1)
					ins := []byte("xyz\n"[:r.IntN(5)])
					tx = tx.Delete(off, del).Insert(off, ins)
					edits = append(edits, Edit{off, del, int64(len(ins))})
				}
				h.Commit(tx, edits)
			}
			if r.IntN(8) == 0 {
				h.MarkSaved()
			}
		}
		h.Goto(h.Saved())
		st, err := h.Clone().Store()
		if err != nil {
			t.Fatal(err)
		}
		got, err := Restore(FromBytes([]byte(h.Text().String())), st)
		if err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		if len(got.states) != len(h.states) || got.Seq() != h.Seq() || got.Saved() != h.Saved() {
			t.Fatalf("seed %d: %d states at %d, want %d at %d", seed, len(got.states), got.Seq(), len(h.states), h.Seq())
		}
		for i, s := range h.states {
			g := got.states[i]
			if g.text.String() != s.text.String() {
				t.Fatalf("seed %d state %d: %q, want %q", seed, i, g.text.String(), s.text.String())
			}
			if (g.redo == nil) != (s.redo == nil) || g.redo != nil && g.redo.seq != s.redo.seq {
				t.Fatalf("seed %d state %d: redo differs", seed, i)
			}
		}
		// The restored history keeps working.
		for range 20 {
			got.Back()
			got.Redo()
		}
	}
}

func TestRestoreMismatch(t *testing.T) {
	h := NewHistory(FromBytes([]byte("abc")))
	h.Commit(FromBytes([]byte("abXc")), []Edit{{2, 0, 1}})
	h.MarkSaved()
	st, _ := h.Store()
	if _, err := Restore(FromBytes([]byte("abc")), st); err == nil {
		t.Fatal("restored around other content")
	}
}
