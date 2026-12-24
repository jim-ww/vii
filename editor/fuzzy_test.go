package editor

import (
	"fmt"
	"github.com/jim-ww/vii/text"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

func TestFuzzyMatch(t *testing.T) {
	for _, tt := range []struct {
		q, text string
		ok      bool
	}{
		{"edr", "editor/render.go", true},
		{"rnd", "render.go", true},
		{"xyz", "render.go", false},
		{"Rend", "render.go", false}, // upper case: exact case
		{"Rend", "Render.go", true},
		{"ed go", "editor/render.go", true},
		{"ed zz", "editor/render.go", false},
		{"", "anything", true},
		{"日本", "dir/日本語.txt", true},
	} {
		if _, ok := fuzzyMatch(tt.q, tt.text); ok != tt.ok {
			t.Errorf("fuzzyMatch(%q, %q) ok = %v, want %v", tt.q, tt.text, ok, tt.ok)
		}
	}
}

func TestFuzzyRanking(t *testing.T) {
	items := []ListItem{
		{Text: "docs/remainder.txt"},
		{Text: "editor/render.go"},
		{Text: "editor/render_test.go"},
		{Text: "r/e/n/d/e/r"},
	}
	got := fuzzyFilter("render", items)
	if items[got[0].item].Text != "editor/render.go" {
		var names []string
		for _, m := range got {
			names = append(names, fmt.Sprintf("%s=%d", items[m.item].Text, m.score))
		}
		t.Fatalf("ranking %v", names)
	}
	got = fuzzyFilter("rt", []ListItem{{Text: "aaartbbb"}, {Text: "render_test.go"}})
	if got[0].item != 1 {
		t.Fatal("boundary matches should rank first")
	}
}

func BenchmarkFuzzyFilter(b *testing.B) {
	items := make([]ListItem, 100000)
	for i := range items {
		items[i] = ListItem{Text: fmt.Sprintf("src/module%d/sub%d/file_%d_handler.go", i%100, i%37, i)}
	}
	for _, q := range []string{"hand", "m42s7f", "zzzz"} {
		b.Run(q, func(b *testing.B) {
			for b.Loop() {
				fuzzyFilter(q, items)
			}
		})
	}
}

// TestFilterShortcuts checks character masks and narrowing to the
// previous matches give what filtering everything does.
func TestFilterShortcuts(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	words := []string{"src", "Main", "go", "héllo", "K", "x_y", "a-b", "/", ".", "ﬁle", "Kelvin", "日本", "test", "Foo"}
	items := make([]ListItem, 3000)
	for i := range items {
		var sb strings.Builder
		for range 1 + r.IntN(5) {
			sb.WriteString(words[r.IntN(len(words))])
		}
		items[i] = ListItem{Text: sb.String()}
	}
	masks := make([]uint64, len(items))
	for i, it := range items {
		masks[i] = charMask(it.Text)
	}
	for range 300 {
		var q string
		var prev []match
		for range 1 + r.IntN(6) {
			q += string("abcdefgikmnorstxyKFM _./日é"[r.IntN(26)])
			var among []int
			if prev != nil {
				for _, m := range prev {
					among = append(among, m.item)
				}
				slices.Sort(among)
			}
			got := fuzzyFilterIn(q, items, masks, among)
			want := fuzzyFilter(q, items)
			if !slices.Equal(got, want) {
				t.Fatalf("query %q: %d matches, want %d", q, len(got), len(want))
			}
			prev = got
		}
	}
}

// BenchmarkPickerTyping measures typing a query into a picker of 100k
// paths, a filter per key.
func BenchmarkPickerTyping(b *testing.B) {
	r := rand.New(rand.NewPCG(1, 1))
	words := strings.Fields("src lib internal cmd pkg editor text render window buffer test util config server client api handler model view http json parse token")
	exts := []string{".go", ".ts", ".md", ".nix", "_test.go", ".json"}
	items := make([]ListItem, 100000)
	for i := range items {
		var sb strings.Builder
		for range 2 + r.IntN(3) {
			sb.WriteString(words[r.IntN(len(words))] + "/")
		}
		sb.WriteString(words[r.IntN(len(words))] + exts[r.IntN(len(exts))])
		items[i] = ListItem{Text: sb.String()}
	}
	e := newEditorB(b)
	for b.Loop() {
		e.Context().Pick(&Picker{Title: "t", Items: items})
		for _, k := range []string{"r", "e", "n", "d", "t", "e", "s"} {
			ks, _ := ParseKeys(k)
			e.Handle(ks[0])
		}
		ks, _ := ParseKeys("<Esc>")
		e.Handle(ks[0])
	}
}

func newEditorB(b *testing.B) *Editor {
	return New(NewBuffer("x", text.FromBytes(nil)))
}
