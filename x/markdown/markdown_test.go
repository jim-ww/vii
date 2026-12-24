package markdown

import (
	"strings"
	"testing"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/lang"
	"github.com/jim-ww/vii/text"
)

func TestRender(t *testing.T) {
	src := "x\n## Title\n- item **bold** and `code`\n  - sub [link](http://x)\n- [x] done\n---\n```go\n**not bold**\n```\n> quote *em*\n"
	e := editor.New(editor.NewBuffer("a.md", text.FromBytes([]byte(src))))
	if err := e.Use(lang.Bundle(), Bundle()); err != nil {
		t.Fatal(err)
	}
	g := editor.NewGrid(30, 12)
	e.Render(g)
	rows := strings.Split(g.String(), "\n")
	want := []string{
		"x", // the cursor line stays raw
		"▎ Title",
		"• item bold and code",
		"  ◦ sub link",
		"• ☑ done",
		"─────────────────────────────",
		"── go ───────────────────────",
		"**not bold**",
		"─────────────────────────────",
		"▎ quote em",
	}
	for i, w := range want {
		if got := strings.TrimRight(rows[i], " "); got != w {
			t.Errorf("row %d: %q, want %q", i, got, w)
		}
	}
}

func TestTable(t *testing.T) {
	src := "x\n| a | long header | n |\n|---|:-:|--:|\n| `ccc` | d | 1 |\n|e|f|100|\n"
	e := editor.New(editor.NewBuffer("a.md", text.FromBytes([]byte(src))))
	if err := e.Use(lang.Bundle(), Bundle()); err != nil {
		t.Fatal(err)
	}
	g := editor.NewGrid(40, 6)
	e.Render(g)
	rows := strings.Split(g.String(), "\n")
	want := []string{
		"x",
		"│ a   │ long header │   n │",
		"├─────┼─────────────┼─────┤",
		"│ ccc │      d      │   1 │",
		"│ e   │      f      │ 100 │",
	}
	for i, w := range want {
		if got := strings.TrimRight(rows[i], " "); got != w {
			t.Errorf("row %d: %q, want %q", i, got, w)
		}
	}
}

// TestWideTable checks a table wider than the window has its widest
// columns cut to fit, so its rows don't wrap.
func TestWideTable(t *testing.T) {
	src := "x\n| a | b |\n|---|---|\n| short | a very long cell that would never fit |\n| **bold text here** | c |\n"
	e := editor.New(editor.NewBuffer("a.md", text.FromBytes([]byte(src))))
	if err := e.Use(lang.Bundle(), Bundle()); err != nil {
		t.Fatal(err)
	}
	g := editor.NewGrid(24, 6)
	e.Render(g)
	rows := strings.Split(g.String(), "\n")
	want := []string{
		"x",
		"│ a         │ b        │",
		"├───────────┼──────────┤",
		"│ short     │ a very…  │",
		"│ bold tex… │ c        │",
	}
	for i, w := range want {
		if got := strings.TrimRight(rows[i], " "); got != w {
			t.Errorf("row %d: %q, want %q", i, got, w)
		}
	}
}

// TestStructureFollowsEdits checks the kept scan stays right through
// edits that change fences and tables and ones that don't.
func TestStructureFollowsEdits(t *testing.T) {
	src := "text\n\n| a | b |\n|---|---|\n| c | d |\n\n```\ncode\n```\nend\n"
	e := editor.New(editor.NewBuffer("a.md", text.FromBytes([]byte(src))))
	if err := e.Use(lang.Bundle(), Bundle()); err != nil {
		t.Fatal(err)
	}
	g := editor.NewGrid(40, 14)
	for _, keys := range []string{"ggAxyz<Esc>", "Gix<Esc>", "7Gx", "u", "3Gwiqq<Esc>", "ggi```<CR><Esc>", "u", "jjjdd"} {
		ks, _ := editor.ParseKeys(keys)
		for _, k := range ks {
			e.Handle(k)
		}
		e.Render(g)
		got := g.String()
		// A fresh editor on the same text must draw the same.
		e2 := editor.New(editor.NewBuffer("a.md", e.Window().Buffer().Text()))
		e2.Use(lang.Bundle(), Bundle())
		e2.Window().SetSelections(e.Window().Selections(), 0)
		g2 := editor.NewGrid(40, 14)
		e2.Render(g2)
		body := func(s string) string { return s[:strings.LastIndex(strings.TrimRight(s, "\n"), "\n")] }
		if body(got) != body(g2.String()) {
			t.Fatalf("after %s:\n%s\nfresh:\n%s", keys, got, g2.String())
		}
	}
}
