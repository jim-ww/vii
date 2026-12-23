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
