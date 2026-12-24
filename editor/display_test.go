package editor

import (
	"github.com/jim-ww/vii/text"
	"strings"
	"testing"
)

func rows(g *Grid) []string { return strings.Split(g.String(), "\n") }

func TestWrap(t *testing.T) {
	e := newEditor(t, "|0123456789abcdef\nx")
	g := render(e, 8, 6) // 4 text rows
	r := rows(g)
	if r[0] != "01234567" || r[1] != "89abcdef" || r[2] != "x" {
		t.Fatalf("rows %q", r[:4])
	}
	typeKeys(t, e, "$")
	g = render(e, 8, 6)
	if g.CursorX != 7 || g.CursorY != 1 {
		t.Fatalf("cursor %d,%d, want 7,1", g.CursorX, g.CursorY)
	}
}

func TestWrapScrolling(t *testing.T) {
	// Five lines of 20 characters in a 10-wide, 4-row window: 2 rows each.
	e := newEditor(t, "|"+strings.Repeat(strings.Repeat("a", 19)+"b\n", 5))
	render(e, 10, 6)
	typeKeys(t, e, "2j$")
	g := render(e, 10, 6)
	if g.CursorY != 3 || e.Window().top != 1 || e.Window().topRow != 0 {
		t.Fatalf("cursor row %d, top %d/%d", g.CursorY, e.Window().top, e.Window().topRow)
	}
	typeKeys(t, e, "0")
	g = render(e, 10, 6)
	if g.CursorY != 2 {
		t.Fatalf("cursor row %d after 0, want 2 (no scroll)", g.CursorY)
	}
	// A line taller than the window scrolls within itself.
	e = newEditor(t, "|"+strings.Repeat("x", 100))
	typeKeys(t, e, "$")
	g = render(e, 10, 6)
	if g.CursorY != 3 || e.Window().topRow != 6 {
		t.Fatalf("long line: cursor row %d, topRow %d", g.CursorY, e.Window().topRow)
	}
	typeKeys(t, e, "0")
	g = render(e, 10, 6)
	if g.CursorY != 0 || e.Window().topRow != 0 {
		t.Fatalf("long line start: cursor row %d, topRow %d", g.CursorY, e.Window().topRow)
	}
}

func TestDecorations(t *testing.T) {
	e := newEditor(t, "|let x = 1\nfoo")
	b := e.Window().Buffer()
	red := Style{Fg: 2}
	b.SetDecorations("test", []Decoration{
		{Kind: Highlight, Range: Range{4, 5}, Style: red},
		{Kind: Inline, Range: Range{5, 5}, Text: ": int"},
		{Kind: EOL, Range: Range{0, 0}, Text: "warning"},
		{Kind: LineAbove, Range: Range{10, 10}, Text: "-- above"},
		{Kind: LineBelow, Range: Range{10, 10}, Text: "-- below"},
	})
	g := render(e, 30, 8)
	r := rows(g)
	want := []string{"let x: int = 1 warning", "-- above", "foo", "-- below"}
	for i, w := range want {
		if r[i] != w {
			t.Fatalf("row %d = %q, want %q\n%s", i, r[i], w, g)
		}
	}
	if g.Cell(4, 0).Style != red {
		t.Fatalf("highlight style %+v", g.Cell(4, 0).Style)
	}
	// The cursor moves over text, not virtual text: l l l l l lands on
	// "=" after the inline hint.
	typeKeys(t, e, "6l")
	g = render(e, 30, 8)
	if g.CursorX != 11 {
		t.Fatalf("cursor x %d, want 11", g.CursorX)
	}
	// Decorations follow edits.
	typeKeys(t, e, "0iab<Esc>")
	if got := b.Decorations("test")[0].Range; got != (Range{6, 7}) {
		t.Fatalf("highlight range after insert %v", got)
	}
	b.ClearDecorations("test")
	if r := rows(render(e, 30, 8)); r[0] != "ablet x = 1" {
		t.Fatalf("after clear %q", r[0])
	}
	if n := b.Marks().Len(); n != 8 {
		t.Fatalf("%d marks left, want 8 (cursor anchor and head, the . ^ [ and ] marks, the line for U, a changelist entry)", n)
	}
}

func TestConceal(t *testing.T) {
	e := newEditor(t, "|x\n**bold** text")
	b := e.Window().Buffer()
	b.SetDecorations("md", []Decoration{
		{Kind: Conceal, Range: Range{2, 4}},
		{Kind: Conceal, Range: Range{8, 10}},
		{Kind: Conceal, Range: Range{11, 15}, Text: "TEXT"},
	})
	if r := rows(render(e, 20, 5)); r[1] != "bold TEXT" {
		t.Fatalf("concealed %q", r[1])
	}
	typeKeys(t, e, "j")
	if r := rows(render(e, 20, 5)); r[1] != "**bold** text" {
		t.Fatalf("cursor line should be unconcealed: %q", r[1])
	}
}

func TestGutter(t *testing.T) {
	e := newEditor(t, "a\n|b\n"+strings.Repeat("c", 12))
	e.Gutter = []GutterColumn{Signs{}, LineNumbers{}}
	e.Window().Buffer().SetDecorations("diag", []Decoration{
		{Kind: Sign, Range: Range{0, 0}, Text: "W", Priority: 1},
		{Kind: Sign, Range: Range{0, 0}, Text: "E", Priority: 2},
	})
	g := render(e, 12, 7)
	r := rows(g)
	want := []string{"E   1 a", "    2 b", "    3 cccccc", "      cccccc", "      ~"}
	for i, w := range want {
		if r[i] != w {
			t.Fatalf("row %d = %q, want %q\n%s", i, r[i], w, g)
		}
	}
	if g.CursorX != 6 || g.CursorY != 1 {
		t.Fatalf("cursor %d,%d", g.CursorX, g.CursorY)
	}
	e.Gutter = []GutterColumn{LineNumbers{Relative: true}}
	r = rows(render(e, 12, 7))
	if r[0] != "  1 a" || r[1] != "2   b" || r[2] != "  1 cccccccc" {
		t.Fatalf("relative %q", r[:3])
	}
}

func TestSearchHighlight(t *testing.T) {
	e := newEditor(t, "|foo bar foo")
	e.AddDecorator("search", SearchHighlight(Style{Bold: true}))
	typeKeys(t, e, "/foo<CR>")
	g := render(e, 20, 4)
	if !g.Cell(0, 0).Style.Bold || g.Cell(4, 0).Style.Bold || !g.Cell(10, 0).Style.Bold {
		t.Fatal("search matches not highlighted")
	}
	typeKeys(t, e, ":noh<CR>")
	if render(e, 20, 4).Cell(0, 0).Style.Bold {
		t.Fatal(":noh kept the highlight")
	}
	typeKeys(t, e, "n")
	if !render(e, 20, 4).Cell(0, 0).Style.Bold {
		t.Fatal("n didn't bring the highlight back")
	}
}

func TestLineDecoration(t *testing.T) {
	e := newEditor(t, "ab\n|cd\nef")
	e.AddDecorator("line", func(c *Context, w *Window, _ Range) []Decoration {
		h := w.Selections()[0].Head
		return []Decoration{{Kind: Line, Range: Range{h, h}, Style: Style{Bg: Color(4)}}, {Kind: Highlight, Range: Range{h, h + 1}, Style: Style{Bold: true}}}
	})
	g := render(e, 10, 4)
	for x := range 10 {
		if g.Cell(x, 1).Style.Bg != Color(4) {
			t.Fatalf("cell %d of the cursor line: %+v", x, g.Cell(x, 1).Style)
		}
		if g.Cell(x, 0).Style.Bg != 0 || g.Cell(x, 2).Style.Bg != 0 {
			t.Fatalf("cell %d of another line styled", x)
		}
	}
	if !g.Cell(0, 1).Style.Bold {
		t.Fatal("highlight lost over the line style")
	}
}

func TestTabWidth(t *testing.T) {
	e := newEditor(t, "\tx\n|ab\n")
	e.Window().Buffer().SetTabWidth(4)
	if r := rows(render(e, 20, 4)); r[0] != "    x" {
		t.Fatalf("tab width 4: %q", r[0])
	}
	typeKeys(t, e, "lk") // column 1 is inside the tab, so the cursor stays on it
	if h := e.Window().Selections()[0].Head; h != 0 {
		t.Fatalf("k from column 1: %d", h)
	}
	e.TabMarker = "›"
	if r := rows(render(e, 20, 4)); r[0] != "›   x" {
		t.Fatalf("marked tab: %q", r[0])
	}
}

func TestWrapWords(t *testing.T) {
	e := newEditor(t, "|aaa bbb ccc ddd\n")
	e.Wrap = true
	r := rows(render(e, 10, 5))
	if r[0] != "aaa bbb" || r[1] != "ccc ddd" {
		t.Fatalf("word wrap: %q", r[:2])
	}
	e.WrapWords = false
	r = rows(render(e, 10, 5))
	if r[0] != "aaa bbb cc" {
		t.Fatalf("character wrap: %q", r[0])
	}
}

func TestBreakIndent(t *testing.T) {
	e := newEditor(t, "|  - aaa bbb ccc ddd\n")
	e.Wrap = true
	r := rows(render(e, 12, 5))
	if r[0] != "  - aaa bbb" || r[1] != "  ccc ddd" {
		t.Fatalf("break indent: %q", r[:2])
	}
	typeKeys(t, e, "$")
	g := render(e, 12, 5)
	if g.CursorY != 1 || g.CursorX != 8 {
		t.Fatalf("cursor on the wrapped row at %d,%d", g.CursorX, g.CursorY)
	}
}

// TestFastColumn checks the counted cursor column of long unwrapped
// lines draws the same as laying the line out.
func TestFastColumn(t *testing.T) {
	var sb strings.Builder
	for i := range 3000 {
		sb.WriteString([]string{"abc ", "\t", "é", "日本", "é", "\x01", "x", "👍🏽"}[i%8])
	}
	line := sb.String()
	for _, off := range []int{0, 5000, 7001, len(line) / 2, len(line) - 3} {
		draw := func(min int64) (string, int) {
			old := fastColumnMin
			fastColumnMin = min
			defer func() { fastColumnMin = old }()
			e := New(NewBuffer("x", text.FromBytes([]byte(line+"\n"))))
			e.Wrap = false
			o := off
			o = strings.LastIndexByte(line[:o+1], 'a') // a cluster start
			e.Window().SetSelections([]Selection{Cursor(int64(o))}, 0)
			g := render(e, 60, 8)
			return g.String(), g.CursorX
		}
		fast, fx := draw(0)
		slow, sx := draw(1 << 40)
		if fast != slow || fx != sx {
			t.Fatalf("offset %d: fast\n%s (x %d)\nslow\n%s (x %d)", off, fast, fx, slow, sx)
		}
	}
}
