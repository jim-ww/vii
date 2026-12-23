package editor

import (
	"fmt"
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
