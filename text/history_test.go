package text

import (
	"bytes"
	"math/rand/v2"
	"testing"
	"testing/synctest"
	"time"
)

func TestTransform(t *testing.T) {
	tests := []struct {
		off  int64
		g    Gravity
		e    Edit
		want int64
	}{
		{5, Left, Edit{8, 2, 0}, 5},  // before the edit
		{5, Left, Edit{5, 0, 3}, 5},  // insert at mark, left
		{5, Right, Edit{5, 0, 3}, 8}, // insert at mark, right
		{5, Left, Edit{3, 4, 0}, 3},  // inside deletion
		{5, Right, Edit{3, 4, 2}, 5}, // inside replacement, right: end of new text
		{5, Left, Edit{3, 2, 0}, 3},  // just after deletion
		{9, Left, Edit{3, 2, 5}, 12}, // after replacement
	}
	for _, tt := range tests {
		if got := Transform(tt.off, tt.g, tt.e); got != tt.want {
			t.Errorf("Transform(%d, %v, %+v) = %d, want %d", tt.off, tt.g, tt.e, got, tt.want)
		}
	}
}

// TestHistoryRandom commits random edits that never touch a sentinel
// byte, moves around the tree at random, and checks that the text matches
// the recorded state and that a mark on the sentinel still points to it.
func TestHistoryRandom(t *testing.T) {
	for seed := range uint64(20) {
		r := rand.New(rand.NewPCG(seed, 3))
		tx := FromBytes([]byte("abc\nZdef\n"))
		h := NewHistory(tx)
		var marks Marks
		m := marks.Add(4, Right)
		seen := map[*state]string{h.cur: tx.String()}
		for range 300 {
			var edits []Edit
			switch r.IntN(6) {
			case 0, 1:
				cur := h.Text()
				z, _ := marks.Get(m)
				var group []Edit
				for range r.IntN(3) + 1 {
					var e Edit
					if r.IntN(2) == 0 {
						off := r.Int64N(cur.Size() + 1)
						p := []byte("xy\n")[:r.IntN(3)+1]
						cur = cur.Insert(off, p)
						e = Edit{off, 0, int64(len(p))}
					} else {
						off := r.Int64N(cur.Size())
						n := r.Int64N(cur.Size()-off) + 1
						if off <= z && z < off+n {
							continue
						}
						cur = cur.Delete(off, n)
						e = Edit{off, n, 0}
					}
					group = append(group, e)
					marks.Apply(e)
					z, _ = marks.Get(m)
				}
				h.Commit(cur, group)
				seen[h.cur] = cur.String()
			case 2:
				edits, _ = h.Undo()
			case 3:
				edits, _ = h.Redo()
			case 4:
				edits, _ = h.Back()
			case 5:
				edits, _ = h.Forward()
			}
			marks.Apply(edits...)
			if got := h.Text().String(); got != seen[h.cur] {
				t.Fatalf("seed %d: text %q, want %q", seed, got, seen[h.cur])
			}
			z, _ := marks.Get(m)
			if b, _ := h.Text().Bytes(z, 1); !bytes.Equal(b, []byte("Z")) {
				t.Fatalf("seed %d: mark at %d points to %q in %q", seed, z, b, h.Text())
			}
		}
	}
}

func TestRedoFollowsLastBranch(t *testing.T) {
	h := NewHistory(FromBytes(nil))
	a := h.Text().Insert(0, []byte("a"))
	h.Commit(a, []Edit{{0, 0, 1}})
	h.Undo()
	b := h.Text().Insert(0, []byte("b"))
	h.Commit(b, []Edit{{0, 0, 1}})
	h.Undo()
	h.Redo()
	if got := h.Text().String(); got != "b" {
		t.Fatalf("redo went to %q, want b", got)
	}
	h.Back() // to "a", across branches
	if got := h.Text().String(); got != "a" {
		t.Fatalf("back went to %q, want a", got)
	}
	h.Undo()
	h.Redo()
	if got := h.Text().String(); got != "a" {
		t.Fatalf("redo after visiting a went to %q, want a", got)
	}
}

func TestEarlierLater(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := NewHistory(FromBytes(nil))
		for _, c := range "abc" {
			time.Sleep(10 * time.Second)
			tx := h.Text().Insert(h.Text().Size(), []byte(string(c)))
			h.Commit(tx, []Edit{{tx.Size() - 1, 0, 1}})
		}
		h.Earlier(15 * time.Second)
		if got := h.Text().String(); got != "a" {
			t.Fatalf("earlier 15s: %q, want a", got)
		}
		h.Later(10 * time.Second)
		if got := h.Text().String(); got != "ab" {
			t.Fatalf("later 10s: %q, want ab", got)
		}
		h.Earlier(time.Hour)
		if got := h.Text().String(); got != "" {
			t.Fatalf("earlier 1h: %q, want empty", got)
		}
		h.Later(time.Hour)
		if got := h.Text().String(); got != "abc" {
			t.Fatalf("later 1h: %q, want abc", got)
		}
	})
}

func TestModified(t *testing.T) {
	h := NewHistory(FromBytes([]byte("x")))
	if h.Modified() {
		t.Fatal("fresh history modified")
	}
	h.Commit(h.Text().Delete(0, 1), []Edit{{0, 1, 0}})
	if !h.Modified() {
		t.Fatal("not modified after commit")
	}
	h.Undo()
	if h.Modified() {
		t.Fatal("modified after undo to saved state")
	}
}

// TestApplyBatch checks that a batch moves marks exactly like applying
// the same edits one by one, last first.
func TestApplyBatch(t *testing.T) {
	r := rand.New(rand.NewPCG(9, 9))
	for range 500 {
		var batch, seq Marks
		var ids []Mark
		for range 30 {
			off, g := r.Int64N(100), Gravity(r.IntN(2))
			ids = append(ids, batch.Add(off, g))
			seq.Add(off, g)
		}
		var edits []Edit
		pos := int64(0)
		for pos < 100 {
			pos += r.Int64N(10)
			del := r.Int64N(4)
			if pos+del > 100 {
				break
			}
			edits = append(edits, Edit{pos, del, r.Int64N(4)})
			pos += del + 1
		}
		batch.ApplyBatch(edits)
		for i := len(edits) - 1; i >= 0; i-- {
			seq.Apply(edits[i])
		}
		for _, id := range ids {
			a, _ := batch.Get(id)
			b, _ := seq.Get(id)
			if a != b {
				t.Fatalf("edits %v: batch %d, sequential %d", edits, a, b)
			}
		}
	}
}

func TestMarkHandles(t *testing.T) {
	var ms Marks
	a := ms.Add(1, Left)
	ms.Remove(a)
	b := ms.Add(2, Left) // reuses the slot
	if _, ok := ms.Get(a); ok {
		t.Fatal("stale handle still valid")
	}
	if off, ok := ms.Get(b); !ok || off != 2 || ms.Len() != 1 {
		t.Fatalf("new mark: %d %v, len %d", off, ok, ms.Len())
	}
	ms.Remove(a) // removing a stale handle is a no-op
	if ms.Len() != 1 {
		t.Fatal("stale remove changed the set")
	}
}

func TestHistoryGotoLeaves(t *testing.T) {
	t0 := FromBytes([]byte("a"))
	h := NewHistory(t0)
	t1 := t0.Insert(1, []byte("b"))
	h.Commit(t1, []Edit{{1, 0, 1}})
	t2 := t1.Insert(2, []byte("c"))
	h.Commit(t2, []Edit{{2, 0, 1}})
	h.Undo()
	t3 := t1.Insert(2, []byte("d"))
	h.Commit(t3, []Edit{{2, 0, 1}})
	if l := h.Leaves(); len(l) != 2 || l[0].Seq != 2 || l[1].Seq != 3 || l[1].Changes != 2 {
		t.Fatalf("leaves %+v", l)
	}
	if _, ok := h.Goto(2); !ok || h.Text().String() != "abc" || h.Seq() != 2 {
		t.Fatalf("goto 2: %q", h.Text().String())
	}
	if _, ok := h.Goto(0); !ok || h.Text().String() != "a" {
		t.Fatalf("goto 0: %q", h.Text().String())
	}
	if _, ok := h.Goto(9); ok {
		t.Fatal("goto 9 ok")
	}
}
