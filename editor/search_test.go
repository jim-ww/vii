package editor

import (
	"fmt"
	"math/rand/v2"
	"testing"
)

// TestLiteralAcceleration checks that candidate search gives exactly the
// plain regex's matches.
func TestLiteralAcceleration(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 3))
	patterns := []string{
		"ab", "^ab", "ab+c", "^a\\w*", "a.b", "\\bab\\b", "ab$", "^$", "a", "(?i)ab", "a[^x]b", "ab|cd", "a\\nb",
	}
	alphabet := []byte("abcd \nx")
	for _, p := range patterns {
		pt, err := compilePattern(p)
		if err != nil {
			t.Fatal(err)
		}
		for range 300 {
			b := make([]byte, r.IntN(60))
			for i := range b {
				b[i] = alphabet[r.IntN(len(alphabet))]
			}
			got := fmt.Sprint(pt.matches(b))
			want := fmt.Sprint(pt.re.FindAllIndex(b, -1))
			if got == "[]" {
				got = "[]"
			}
			if want == "[]" {
				want = "[]"
			}
			if got != want {
				t.Fatalf("pattern %q on %q: got %s, want %s (lit %q bol %v)", p, b, got, want, pt.lit, pt.bol)
			}
		}
	}
	if pt, _ := compilePattern("^ab"); string(pt.lit) != "ab" || !pt.bol {
		t.Fatalf("^ab: lit %q bol %v", pt.lit, pt.bol)
	}
	if pt, _ := compilePattern("a[^x]b"); pt.lit != nil {
		t.Fatal("a pattern that can match a newline must not be accelerated")
	}
}

func TestIgnoreCase(t *testing.T) {
	e := newEditor(t, "|x Foo foo")
	e.IgnoreCase = true
	typeKeys(t, e, "/foo<CR>")
	if h := e.Window().Selections()[0].Head; h != 2 {
		t.Fatalf("ignorecase: %d", h)
	}
	e.SmartCase = true
	typeKeys(t, e, "0/Foo<CR>n")
	if h := e.Window().Selections()[0].Head; h != 2 {
		t.Fatalf("smartcase keeps Foo exact: %d", h)
	}
}

func TestIndexFold(t *testing.T) {
	for _, tt := range []struct {
		b, lit string
		want   int
	}{
		{"xx FuNc y", "func", 3}, {"fun func", "FUNC", 4}, {"abc", "d", -1}, {"ab", "abc", -1}, {"a1b", "1B", 1},
	} {
		if got := indexFold([]byte(tt.b), []byte(tt.lit)); got != tt.want {
			t.Errorf("indexFold(%q, %q) = %d, want %d", tt.b, tt.lit, got, tt.want)
		}
	}
	// A fold-case literal search finds every case, like the regex.
	e := newEditor(t, "|x Func FUNC func")
	e.IgnoreCase = true
	typeKeys(t, e, "/func<CR>nn")
	if h := e.Window().Selections()[0].Head; h != 12 {
		t.Fatalf("third match at %d", h)
	}
}
