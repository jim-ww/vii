package editor

import (
	"fmt"
	"strings"
	"testing"
)

func cursorOf(w *Window) int64 { return w.Selections()[w.Primary()].Head }

func TestBufferList(t *testing.T) {
	fsys := memFS{"a": []byte("aaa\n"), "b": []byte("bbb\n"), "c": []byte("ccc\n")}
	e := openTest(t, fsys, "a")
	typeKeys(t, e, "ll:e b<CR>")
	w := e.Window()
	if w.Buffer().Path != "b" || len(e.Buffers()) != 2 {
		t.Fatalf("after :e b: %s, %d buffers", w.Buffer().Path, len(e.Buffers()))
	}
	// <C-^> returns to a with its cursor kept.
	typeKeys(t, e, "<C-^>")
	if w.Buffer().Path != "a" || cursorOf(w) != 2 {
		t.Fatalf("alternate: %s cursor %d", w.Buffer().Path, cursorOf(w))
	}
	typeKeys(t, e, ":e c<CR>:bp<CR>")
	if w.Buffer().Path != "b" {
		t.Fatalf(":bp: %s", w.Buffer().Path)
	}
	typeKeys(t, e, ":bn<CR>:bn<CR>")
	if w.Buffer().Path != "a" {
		t.Fatalf(":bn wraps: %s", w.Buffer().Path)
	}
	typeKeys(t, e, ":b 3<CR>")
	if w.Buffer().Path != "c" {
		t.Fatalf(":b 3: %s", w.Buffer().Path)
	}
	typeKeys(t, e, ":b b<CR>")
	if w.Buffer().Path != "b" {
		t.Fatalf(":b b: %s", w.Buffer().Path)
	}
	typeKeys(t, e, ":ls<CR>")
	if got := e.Message(); got != "1 a  2% b  3# c" {
		t.Fatalf(":ls = %q", got)
	}
	// :e of an open file reuses its buffer.
	typeKeys(t, e, ":e a<CR>")
	if len(e.Buffers()) != 3 || w.Buffer().Path != "a" {
		t.Fatal(":e reopened an open file")
	}
}

func TestHiddenBufferFollowsEdits(t *testing.T) {
	fsys := memFS{"a": []byte("hello world\n"), "b": []byte("b\n")}
	e := openTest(t, fsys, "a")
	typeKeys(t, e, "w:e b<CR>")
	a := e.FindBuffer("a")
	a.Insert(0, []byte(">> ")) // a package editing a hidden buffer
	a.Commit()
	typeKeys(t, e, ":b a<CR>")
	if got := cursorOf(e.Window()); got != 9 {
		t.Fatalf("restored cursor %d, want 9 (moved with the insert)", got)
	}
}

func TestBufferDelete(t *testing.T) {
	fsys := memFS{"a": []byte("a\n"), "b": []byte("b\n")}
	e := openTest(t, fsys, "a")
	typeKeys(t, e, ":e b<CR>x:bd<CR>")
	if !strings.Contains(e.Message(), "unsaved") || len(e.Buffers()) != 2 {
		t.Fatalf(":bd modified: %q, %d buffers", e.Message(), len(e.Buffers()))
	}
	typeKeys(t, e, ":bd!<CR>")
	if len(e.Buffers()) != 1 || e.Window().Buffer().Path != "a" {
		t.Fatalf(":bd!: %d buffers, showing %s", len(e.Buffers()), e.Window().Buffer().Path)
	}
	typeKeys(t, e, ":bd<CR>")
	if len(e.Buffers()) != 1 || e.Window().Buffer().Path != "" {
		t.Fatal("deleting the last buffer should leave an empty one")
	}
}

func TestQuitChecksHiddenBuffers(t *testing.T) {
	fsys := memFS{"a": []byte("a\n"), "b": []byte("b\n")}
	e := openTest(t, fsys, "a")
	typeKeys(t, e, "x:e b<CR>:q<CR>")
	if e.Quitting() || !strings.Contains(e.Message(), "a has unsaved changes") {
		t.Fatalf("quit with hidden changes: %v %q", e.Quitting(), e.Message())
	}
	typeKeys(t, e, ":wa<CR>")
	if string(fsys["a"]) != "\n" {
		t.Fatalf(":wa: %q", fsys["a"])
	}
	typeKeys(t, e, ":q<CR>")
	if !e.Quitting() {
		t.Fatal("not quitting after :wa")
	}
}

func TestSplits(t *testing.T) {
	e := newEditor(t, "|line1\nline2\nline3\n")
	typeKeys(t, e, ":sp<CR>")
	if n := len(e.Windows()); n != 2 {
		t.Fatalf("%d windows after :sp", n)
	}
	top, bottom := e.Windows()[0], e.Windows()[1]
	if e.Window() != bottom || top.Buffer() != bottom.Buffer() {
		t.Fatal(":sp should focus a new window on the same buffer")
	}
	// Independent cursors; edits in one window move the other's.
	typeKeys(t, e, "j<C-w>k")
	if e.Window() != top || cursorOf(top) != 0 || cursorOf(bottom) != 6 {
		t.Fatalf("cursors %d %d", cursorOf(top), cursorOf(bottom))
	}
	typeKeys(t, e, "ix<Esc>")
	if cursorOf(bottom) != 7 {
		t.Fatalf("other window's cursor %d, want 7", cursorOf(bottom))
	}
	g := render(e, 20, 10)
	rows := strings.Split(g.String(), "\n")
	if !strings.Contains(rows[3], "NORMAL") || strings.Contains(rows[8], "NORMAL") || !strings.Contains(rows[8], "test") {
		t.Fatalf("status lines:\n%s", g)
	}
	typeKeys(t, e, ":q<CR>")
	if e.Quitting() || len(e.Windows()) != 1 || e.Window() != bottom {
		t.Fatalf(":q in a split should close the window")
	}
}

func TestVSplitRender(t *testing.T) {
	e := newEditor(t, "|ab\ncd")
	typeKeys(t, e, ":vs<CR>")
	g := render(e, 21, 5)
	rows := strings.Split(g.String(), "\n")
	if rows[0] != "ab        │ab" {
		t.Fatalf("row 0 %q", rows[0])
	}
	l, r := e.Windows()[0].Rect(), e.Windows()[1].Rect()
	if l != (Rect{0, 0, 10, 4}) || r != (Rect{11, 0, 10, 4}) {
		t.Fatalf("rects %v %v", l, r)
	}
	if g.CursorX != 11 {
		t.Fatalf("cursor x %d, want 11 (right window is current)", g.CursorX)
	}
	typeKeys(t, e, "<C-w>h")
	if e.Window() != e.Windows()[0] {
		t.Fatal("<C-w>h did not focus the left window")
	}
	typeKeys(t, e, "<C-w>l<C-w>o")
	if len(e.Windows()) != 1 || e.Window() != e.Windows()[0] {
		t.Fatal("<C-w>o")
	}
}

func TestNestedSplits(t *testing.T) {
	e := newEditor(t, "|x")
	typeKeys(t, e, ":vs<CR>:sp<CR>")
	l := e.Layout()
	if l.Dir != Columns || len(l.Children) != 2 || l.Children[1].Dir != Rows || len(l.Children[1].Children) != 2 {
		t.Fatalf("layout %+v", l)
	}
	typeKeys(t, e, ":sp<CR>")
	if len(e.Layout().Children[1].Children) != 3 {
		t.Fatal("a split in the same direction should add a sibling")
	}
	typeKeys(t, e, "<C-w>c<C-w>c")
	if l := e.Layout(); l.Dir != Columns || len(l.Children) != 2 || l.Children[1].Win == nil {
		t.Fatalf("collapsed layout %+v", l)
	}
}

// A tabs package keeps layouts and swaps them; windows outside the
// current layout stay alive.
func TestSwapLayouts(t *testing.T) {
	e := newEditor(t, "|abc")
	first := e.Layout()
	w2 := NewWindow(e.Window().Buffer())
	if err := e.SetLayout(Leaf(w2)); err != nil {
		t.Fatal(err)
	}
	if e.Window() != w2 {
		t.Fatal("current window not moved into the new layout")
	}
	typeKeys(t, e, "lx")
	if err := e.SetLayout(first); err != nil {
		t.Fatal(err)
	}
	if got := formatState(e); got != "|ac" {
		t.Fatalf("first layout's window: %q", got)
	}
	if err := e.SetLayout(Layout{}); err == nil {
		t.Fatal("empty layout accepted")
	}
}

func TestEvents(t *testing.T) {
	fsys := memFS{"a": []byte("a\n"), "b": []byte("b\n")}
	e := openTest(t, fsys, "a")
	var got []string
	e.Subscribe(func(_ *Context, ev Event) {
		if _, ok := ev.(CommandDone); !ok {
			got = append(got, strings.TrimPrefix(fmt.Sprintf("%T", ev), "editor."))
		}
	})
	typeKeys(t, e, ":e b<CR>:sp<CR><C-w>c:bd<CR>")
	want := "BufferOpened BufferShown WindowOpened FocusChanged WindowClosed FocusChanged BufferShown BufferClosed"
	if s := strings.Join(got, " "); s != want {
		t.Fatalf("events\n%s\nwant\n%s", s, want)
	}
}

func TestTopBar(t *testing.T) {
	e := newEditor(t, "|abc")
	e.TopBar = func(c *Context, _ *Window, _ int) []Span {
		return []Span{{Text: "tabs"}, {Text: fmt.Sprint(len(c.Editor().Buffers())), Right: true}}
	}
	g := render(e, 10, 5)
	rows := strings.Split(g.String(), "\n")
	if rows[0] != "tabs     1" || rows[1] != "abc" {
		t.Fatalf("rows %q", rows[:2])
	}
}

func TestWindowResize(t *testing.T) {
	e := newEditor(t, "|a\n")
	typeKeys(t, e, "<C-w>s")
	g := render(e, 40, 21)
	top := e.Windows()[0].Rect().H
	typeKeys(t, e, "5<C-w>+")
	render(e, 40, 21)
	if h := e.Window().Rect().H; h <= top {
		t.Fatalf("5<C-w>+ left height %d (was %d)", h, top)
	}
	typeKeys(t, e, "<C-w>=")
	render(e, 40, 21)
	if a, b := e.Windows()[0].Rect().H, e.Windows()[1].Rect().H; a-b > 1 || b-a > 1 {
		t.Fatalf("<C-w>= heights %d and %d", a, b)
	}
	typeKeys(t, e, "<C-w>_")
	render(e, 40, 21)
	if h := e.Window().Rect().H; h < 15 {
		t.Fatalf("<C-w>_ height %d", h)
	}
	for _, w := range e.Windows() {
		if w.Rect().H < 2 {
			t.Fatalf("a window got %d rows", w.Rect().H)
		}
	}
	_ = g
	typeKeys(t, e, "<C-w>v<C-w><lt>")
	render(e, 40, 21)
}

func TestWindowMoves(t *testing.T) {
	names := func(e *Editor) string {
		var s []string
		for _, w := range e.Windows() {
			s = append(s, w.Buffer().Text().String())
		}
		return strings.Join(s, ",")
	}
	e := newEditor(t, "|a")
	typeKeys(t, e, ":new<CR>ib<Esc>:new<CR>ic<Esc>")
	render(e, 40, 20)
	if got := names(e); got != "a,b,c" {
		t.Fatalf("setup: %s", got)
	}
	// The last window exchanges with the one before.
	typeKeys(t, e, "<C-w>x")
	if got := names(e); got != "a,c,b" || e.Window().Buffer().Text().String() != "b" {
		t.Fatalf("<C-w>x: %s, in %q", got, e.Window().Buffer().Text().String())
	}
	typeKeys(t, e, "<C-w>r")
	if got := names(e); got != "b,a,c" || e.Window().Buffer().Text().String() != "b" {
		t.Fatalf("<C-w>r: %s", got)
	}
	typeKeys(t, e, "<C-w>R")
	if got := names(e); got != "a,c,b" {
		t.Fatalf("<C-w>R: %s", got)
	}
	typeKeys(t, e, "<C-w>L")
	if l := e.Layout(); l.Dir != Columns || len(l.Children) != 2 || l.Children[1].Win != e.Window() {
		t.Fatalf("<C-w>L: %+v", l)
	}
	typeKeys(t, e, "<C-w>K")
	if l := e.Layout(); l.Dir != Rows || l.Children[0].Win != e.Window() {
		t.Fatalf("<C-w>K: %+v", l)
	}
	render(e, 40, 20)
	typeKeys(t, e, ":resize 3<CR>")
	render(e, 40, 20)
	if h := e.Window().Rect().H; h != 4 {
		t.Fatalf(":resize 3: height %d", h)
	}
	typeKeys(t, e, ":res +2<CR>")
	render(e, 40, 20)
	if h := e.Window().Rect().H; h != 6 {
		t.Fatalf(":res +2: height %d", h)
	}
}
