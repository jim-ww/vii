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

func TestIncSearch(t *testing.T) {
	e := newEditor(t, "|a foo\nb\nfoo c")
	typeKeys(t, e, "/fo")
	if got := formatState(e); got != "a |foo\nb\nfoo c" {
		t.Fatalf("typing /fo: %q", got)
	}
	if e.inc == nil || e.inc.match != (Range{2, 4}) {
		t.Fatalf("match %+v", e.inc)
	}
	typeKeys(t, e, "o c")
	if got := formatState(e); got != "a foo\nb\n|foo c" {
		t.Fatalf("typing /foo c: %q", got)
	}
	typeKeys(t, e, "<Esc>")
	if got := formatState(e); got != "|a foo\nb\nfoo c" || e.inc != nil {
		t.Fatalf("after <Esc>: %q", got)
	}
	typeKeys(t, e, "/foo<CR>")
	if got := formatState(e); got != "a |foo\nb\nfoo c" {
		t.Fatalf("after /foo<CR>: %q", got)
	}
	typeKeys(t, e, "G?a<BS>b")
	if got := formatState(e); got != "a foo\n|b\nfoo c" {
		t.Fatalf("?b: %q", got)
	}
	typeKeys(t, e, "<Esc>")
	// In visual mode the selection follows.
	typeKeys(t, e, "ggv/c")
	if s := e.Window().Selections()[0]; s.Anchor != 0 || s.Head != 12 {
		t.Fatalf("visual /c: %+v", s)
	}
}

func TestIncSearchHighlight(t *testing.T) {
	e := newEditor(t, "|ab ab")
	e.Gutter = nil
	if err := e.Use(PackageFunc("hl", func(e *Editor) error {
		e.AddDecorator("search", SearchHighlight(Style{}))
		return nil
	})); err != nil {
		t.Fatal(err)
	}
	typeKeys(t, e, "/ab")
	g := render(e, 20, 3)
	if g.Cell(3, 0).Style != e.Theme.CurSearch || g.Cell(0, 0).Style != e.Theme.Search {
		t.Fatalf("styles %+v %+v", g.Cell(3, 0).Style, g.Cell(0, 0).Style)
	}
}
