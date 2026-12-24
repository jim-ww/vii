package editor

import (
	"strings"
	"testing"
	"testing/synctest"
)

func foldRows(g *Grid) []string {
	var out []string
	for _, l := range strings.Split(g.String(), "\n") {
		out = append(out, strings.TrimRight(l, " "))
	}
	return out
}

func TestManualFolds(t *testing.T) {
	e := newEditor(t, "|a\nb\nc\nd\ne\n")
	typeKeys(t, e, "jzfj")
	g := foldRows(render(e, 30, 6))
	if g[0] != "a" || g[1] != "b ··· 2 lines" || g[2] != "d" {
		t.Fatalf("closed fold:\n%s", strings.Join(g, "\n"))
	}
	if g := render(e, 30, 6); g.CursorY != 1 || g.CursorX != 0 {
		t.Errorf("cursor at %d,%d", g.CursorX, g.CursorY)
	}
	typeKeys(t, e, "j")
	if got := formatState(e); got != "a\nb\nc\n|d\ne\n" {
		t.Fatalf("j over the fold: %q", got)
	}
	typeKeys(t, e, "kk")
	if got := formatState(e); got != "|a\nb\nc\nd\ne\n" {
		t.Fatalf("k over the fold: %q", got)
	}
	typeKeys(t, e, "jzo")
	if g := foldRows(render(e, 30, 6)); g[2] != "c" {
		t.Fatalf("zo:\n%s", strings.Join(g, "\n"))
	}
	typeKeys(t, e, "jzc")
	if got := formatState(e); got != "a\n|b\nc\nd\ne\n" {
		t.Fatalf("zc moves to the fold's start: %q", got)
	}
	typeKeys(t, e, "dd")
	if got := formatState(e); got != "a\n|d\ne\n" {
		t.Fatalf("dd takes the closed fold: %q", got)
	}
	typeKeys(t, e, "u")
	typeKeys(t, e, "zE")
	if len(e.Window().Buffer().folds.folds) != 0 {
		t.Fatal("zE left folds")
	}
}

func TestFoldOpensOnSearch(t *testing.T) {
	e := newEditor(t, "|a\nb\nc\nd\n")
	typeKeys(t, e, "jzfjgg")
	typeKeys(t, e, "/c<CR>")
	if b := e.Window().Buffer(); b.hasClosedFolds() {
		t.Fatal("search into a fold left it closed")
	}
	typeKeys(t, e, "zcG")
	typeKeys(t, e, "gg:3<CR>")
	typeKeys(t, e, "zc")
	typeKeys(t, e, "G")
	if got := formatState(e); got != "a\nb\nc\n|d\n" {
		t.Fatalf("G: %q", got)
	}
}

func TestFoldScroll(t *testing.T) {
	var src strings.Builder
	for i := range 40 {
		src.WriteString(strings.Repeat("x", i%3+1) + "\n")
	}
	e := newEditor(t, "|"+src.String())
	e.ScrollOff = 0
	typeKeys(t, e, "jzf20j") // lines 2-22 in one fold
	render(e, 20, 6)
	typeKeys(t, e, "L")
	if l := ctxOf(e).cursorLine(); l != 23 {
		t.Fatalf("L on line %d", l+1)
	}
	typeKeys(t, e, "<C-e><C-e>")
	if w := e.Window(); w.top != 22 {
		t.Fatalf("<C-e> top %d", w.top)
	}
	typeKeys(t, e, "<C-y>")
	if w := e.Window(); w.top != 1 {
		t.Fatalf("<C-y> top %d", w.top)
	}
	e.Gutter = []GutterColumn{LineNumbers{Relative: true}}
	typeKeys(t, e, "gg")
	g := foldRows(render(e, 20, 6))
	if !strings.HasPrefix(g[2], "  2 ") || !strings.Contains(g[1], "···") {
		t.Fatalf("relative numbers:\n%s", strings.Join(g, "\n"))
	}
}

func TestIndentFolds(t *testing.T) { synctest.Test(t, testIndentFolds) }

func testIndentFolds(t *testing.T) {
	e := newEditor(t, "|f {\n\ta\n\tif {\n\t\tb\n\n\t\tc\n\t}\n}\ng\n")
	typeKeys(t, e, ":set fdm=indent<CR>")
	settle(e)
	b := e.Window().Buffer()
	var got []lineSpan
	for _, f := range b.folds.folds {
		s, _ := b.foldLines(f)
		got = append(got, s)
	}
	if len(got) != 2 || got[0] != (lineSpan{1, 6}) || got[1] != (lineSpan{3, 5}) {
		t.Fatalf("folds %v", got)
	}
	if !b.folds.folds[0].closed || !b.folds.folds[1].closed {
		t.Fatal("foldlevel 0 should close them")
	}
	typeKeys(t, e, "zr")
	if b.folds.folds[0].closed || !b.folds.folds[1].closed {
		t.Fatal("zr")
	}
	typeKeys(t, e, "zR")
	if b.hasClosedFolds() {
		t.Fatal("zR")
	}
	typeKeys(t, e, "zM")
	if !b.folds.folds[1].closed {
		t.Fatal("zM")
	}
	typeKeys(t, e, "zfj")
	if !strings.Contains(e.Message(), "foldmethod") {
		t.Fatalf("zf with indent folds: %q", e.Message())
	}
	// Edits find the folds again after a pause; closed ones stay closed.
	typeKeys(t, e, "<Esc>zRggOx<Esc>")
	settle(e)
	synctest.Wait()
	settle(e)
	if s, _ := b.foldLines(b.folds.folds[0]); s != (lineSpan{2, 7}) {
		t.Fatalf("after an edit: %v", s)
	}
}
