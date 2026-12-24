package diff

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

func TestLines(t *testing.T) {
	r := rand.New(rand.NewPCG(4, 4))
	words := []string{"a", "b", "c", "d"}
	gen := func() []string {
		var out []string
		for range r.IntN(20) {
			out = append(out, words[r.IntN(len(words))])
		}
		return out
	}
	for range 2000 {
		a, b := gen(), gen()
		// Applying the hunks to a gives b.
		var got []string
		i := 0
		for _, h := range Lines(a, b) {
			got = append(got, a[i:h.OldStart]...)
			got = append(got, b[h.NewStart:h.NewStart+h.NewLines]...)
			i = h.OldStart + h.OldLines
		}
		got = append(got, a[i:]...)
		if !slices.Equal(got, b) {
			t.Fatalf("%q -> %q: got %q (%+v)", a, b, got, Lines(a, b))
		}
	}
	h := Lines([]string{"x", "y", "z"}, []string{"x", "Y", "z", "w"})
	if len(h) != 2 || h[0] != (Hunk{1, 1, 1, 1}) || h[1] != (Hunk{3, 0, 3, 1}) {
		t.Fatalf("%+v", h)
	}
}

// TestAnchoredValid checks edit scripts for large inputs (anchored)
// turn a into b.
func TestAnchoredValid(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	for round := range 50 {
		var a []string
		for i := range 1000 + r.IntN(3000) {
			if r.IntN(5) == 0 {
				a = append(a, "dup\n")
			} else {
				a = append(a, fmt.Sprintf("l%d\n", i))
			}
		}
		b := append([]string(nil), a...)
		for range r.IntN(2000) {
			i := r.IntN(len(b))
			switch r.IntN(3) {
			case 0:
				b[i] = "x\n"
			case 1:
				b = append(b[:i], b[i+1:]...)
			default:
				b = append(b[:i], append([]string{"new\n"}, b[i:]...)...)
			}
		}
		ops := anchored(a, b)
		var got []string
		i, j := 0, 0
		for _, op := range ops {
			switch op {
			case 'e':
				if a[i] != b[j] {
					t.Fatalf("round %d: kept %q against %q", round, a[i], b[j])
				}
				got = append(got, a[i])
				i, j = i+1, j+1
			case 'd':
				i++
			case 'i':
				got = append(got, b[j])
				j++
			}
		}
		if i != len(a) || j != len(b) || len(got) != len(b) {
			t.Fatalf("round %d: script covers %d/%d and %d/%d", round, i, len(a), j, len(b))
		}
	}
}
