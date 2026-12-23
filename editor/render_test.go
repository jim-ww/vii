package editor

import (
	"strings"
	"testing"
)

func render(e *Editor, w, h int) *Grid {
	g := NewGrid(w, h)
	e.Render(g)
	return g
}

func TestRender(t *testing.T) {
	e := newEditor(t, "a\tb\n|\x01\xff日\r\nend\n")
	g := render(e, 20, 6)
	want := "a       b\n" +
		"^A<ff>日\n" +
		"end\n" +
		"~\n"
	if got := g.String(); !strings.HasPrefix(got, want) {
		t.Fatalf("got\n%s\nwant prefix\n%s", got, want)
	}
	if g.CursorX != 0 || g.CursorY != 1 {
		t.Fatalf("cursor at %d,%d, want 0,1", g.CursorX, g.CursorY)
	}
	status := strings.Split(g.String(), "\n")[4]
	if !strings.Contains(status, "NORMAL") || !strings.HasSuffix(status, "2:1") {
		t.Fatalf("status line %q", status)
	}
}

func TestRenderScrolls(t *testing.T) {
	e := newEditor(t, "|"+strings.Repeat("line\n", 100))
	typeKeys(t, e, "50j")
	g := render(e, 10, 7) // 5 text rows
	lines := strings.Split(g.String(), "\n")
	if g.CursorY != 4 {
		t.Fatalf("cursor row %d, want 4 (bottom)", g.CursorY)
	}
	if !strings.Contains(lines[5], "51:1") {
		t.Fatalf("status %q", lines[5])
	}
	typeKeys(t, e, "gg")
	if g = render(e, 10, 7); g.CursorY != 0 {
		t.Fatalf("cursor row after gg %d", g.CursorY)
	}
}

func TestRenderHorizontalScroll(t *testing.T) {
	e := newEditor(t, "|0123456789abcdef")
	e.Wrap = false
	typeKeys(t, e, "$")
	g := render(e, 8, 4)
	if got := strings.Split(g.String(), "\n")[0]; got != "89abcdef" {
		t.Fatalf("row %q", got)
	}
	if g.CursorX != 7 {
		t.Fatalf("cursor x %d", g.CursorX)
	}
}

func TestRenderSelections(t *testing.T) {
	e := newEditor(t, "|ab |cd")
	g := render(e, 10, 4)
	if !g.Cell(3, 0).Style.Reverse {
		t.Fatal("secondary cursor not highlighted")
	}
	if g.Cell(0, 0).Style.Reverse {
		t.Fatal("primary cursor highlighted; it uses the terminal cursor")
	}
	if !strings.Contains(strings.Split(g.String(), "\n")[2], "1/2") {
		t.Fatal("status lacks selection count")
	}
}

func TestRenderInsertCursor(t *testing.T) {
	e := newEditor(t, "ab|")
	typeKeys(t, e, "A")
	g := render(e, 10, 4)
	if g.Cursor != CursorBar || g.CursorX != 2 {
		t.Fatalf("cursor %v at %d", g.Cursor, g.CursorX)
	}
}

// Every cell of a tab or a ^X must be its own grid cell, or the terminal
// keeps stale content in the others.
func TestExpansionsFillCells(t *testing.T) {
	e := newEditor(t, "|\tx\x01")
	g := render(e, 20, 4)
	for x := 0; x < 11; x++ {
		c := g.Cell(x, 0)
		if c.Width != 1 || c.Str == "" {
			t.Fatalf("cell %d = %+v", x, c)
		}
	}
}

func TestNoMessageLine(t *testing.T) {
	e := newEditor(t, "|a\nb\n")
	e.MessageLine = false
	rows := strings.Split(render(e, 20, 4).String(), "\n")
	if !strings.Contains(rows[3], "NORMAL") {
		t.Fatalf("status line not at the bottom: %q", rows)
	}
	typeKeys(t, e, ":")
	rows = strings.Split(render(e, 20, 4).String(), "\n")
	if strings.TrimRight(rows[3], " ") != ":" {
		t.Fatalf("prompt doesn't cover the status line: %q", rows[3])
	}
	typeKeys(t, e, "<Esc>")
	e.Context().Message("hello")
	rows = strings.Split(render(e, 20, 4).String(), "\n")
	if strings.TrimRight(rows[3], " ") != "hello" {
		t.Fatalf("message row %q", rows[3])
	}
}

func TestBarTruncation(t *testing.T) {
	e := newEditor(t, "|a\n")
	g := NewGrid(12, 1)
	e.drawBar(g, Rect{0, 0, 12, 1}, []Span{{Text: "left side text"}, {Text: "R1", Right: true}}, Style{})
	if got := strings.TrimRight(g.String(), "\n"); got != "left sid… R1" {
		t.Fatalf("%q", got)
	}
}
