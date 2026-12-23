package diff

import (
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
