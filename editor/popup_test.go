package editor

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
)

func TestPicker(t *testing.T) {
	e := newEditor(t, "|abc")
	var got string
	items := []ListItem{{Text: "editor/render.go"}, {Text: "text/text.go"}, {Text: "editor/display.go"}}
	ctxOf(e).Pick(&Picker{Title: "files", Items: items, Accept: func(c *Context, it ListItem) { got = it.Text }})
	if e.Mode() != e.PickerMode {
		t.Fatalf("mode %s", e.Mode().Name)
	}
	typeKeys(t, e, "disp<CR>")
	if got != "editor/display.go" || e.Mode() != e.Normal {
		t.Fatalf("accepted %q, mode %s", got, e.Mode().Name)
	}
	// Navigation and cancel.
	ctxOf(e).Pick(&Picker{Items: items, Accept: func(c *Context, it ListItem) { got = it.Text }})
	typeKeys(t, e, "<C-n><C-n><CR>")
	if got != "editor/display.go" {
		t.Fatalf("third item: %q", got)
	}
	got = ""
	ctxOf(e).Pick(&Picker{Items: items, Accept: func(c *Context, it ListItem) { got = it.Text }})
	typeKeys(t, e, "x<BS><BS><Esc>")
	if got != "" || e.Mode() != e.Normal {
		t.Fatal("cancel accepted or left picker mode")
	}
}

func TestPickerSource(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEditor(t, "|abc")
		var mu sync.Mutex // sources run in the background
		var queries []string
		var got string
		ctxOf(e).Pick(&Picker{
			Title: "grep",
			Source: func(ctx context.Context, q string, emit func([]ListItem)) error {
				mu.Lock()
				queries = append(queries, q)
				mu.Unlock()
				emit([]ListItem{{Text: "match for " + q}})
				return nil
			},
			Accept: func(c *Context, it ListItem) { got = it.Text },
		})
		typeKeys(t, e, "fo")
		settle(e)
		typeKeys(t, e, "o")
		settle(e)
		typeKeys(t, e, "<CR>")
		if got != "match for foo" {
			mu.Lock()
			defer mu.Unlock()
			t.Fatalf("got %q (queries %q)", got, queries)
		}
	})
}

func TestPickerRender(t *testing.T) {
	e := newEditor(t, "|abc")
	ctxOf(e).Pick(&Picker{
		Title: "files",
		Items: []ListItem{{Text: "one.go", Detail: "12"}, {Text: "two.go"}},
		Preview: func(it ListItem) ([]string, int) {
			return []string{"package main", "func " + it.Text}, 1
		},
	})
	g := render(e, 80, 20)
	s := g.String()
	for _, want := range []string{"files  2/2", "one.go 12", "func one.go", "> "} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %q in\n%s", want, s)
		}
	}
}

func TestMenu(t *testing.T) {
	e := newEditor(t, "fo|")
	typeKeys(t, e, "a")
	ctxOf(e).ShowMenu(&Menu{Start: 0, Items: []ListItem{{Text: "foobar"}, {Text: "format"}, {Text: "zebra"}}})
	if e.menu == nil || len(e.menu.matches) != 2 {
		t.Fatal("menu not filtered to fo*")
	}
	typeKeys(t, e, "o")
	if len(e.menu.matches) != 1 {
		t.Fatalf("after o: %d matches", len(e.menu.matches))
	}
	typeKeys(t, e, "<CR><Esc>")
	if got := e.Window().Buffer().Text().String(); got != "foobar" {
		t.Fatalf("accepted text %q", got)
	}
	// A space closes the menu.
	e = newEditor(t, "fo|")
	typeKeys(t, e, "a")
	ctxOf(e).ShowMenu(&Menu{Start: 0, Items: []ListItem{{Text: "foobar"}}})
	typeKeys(t, e, " ")
	if e.menu != nil {
		t.Fatal("menu still open after a space")
	}
	// <CR> without a menu still inserts a line break.
	typeKeys(t, e, "<CR><Esc>")
	if got := e.Window().Buffer().Text().String(); got != "fo \n" {
		t.Fatalf("text %q", got)
	}
}

func TestInfo(t *testing.T) {
	e := newEditor(t, "|abc")
	ctxOf(e).ShowInfo(&Info{Lines: []string{"func Foo()", "docs"}})
	if s := render(e, 40, 10).String(); !strings.Contains(s, "func Foo()") {
		t.Fatalf("info not shown:\n%s", s)
	}
	typeKeys(t, e, "x")
	if e.info != nil || e.Window().Buffer().Text().String() != "bc" {
		t.Fatal("next key should close the info box and still run")
	}
}

func TestWrapLines(t *testing.T) {
	got := WrapLines([]string{"short", "the quick brown fox jumps", "  indented words wrap here", "abcdefghij"}, 10)
	want := []string{"short", "the quick", "brown fox", "jumps", "  indented", "  words", "  wrap", "  here", "abcdefghij"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("%q", got)
	}
	if got := WrapLines([]string{"abcdefghijkl"}, 5); strings.Join(got, "|") != "abcde|fghij|kl" {
		t.Fatalf("long word: %q", got)
	}
}

func TestInfoScroll(t *testing.T) {
	e := newEditor(t, "|a\n")
	var lines []string
	for i := range 30 {
		lines = append(lines, fmt.Sprintf("line %d", i))
	}
	e.Context().ShowInfo(&Info{Lines: lines})
	g := render(e, 30, 10)
	if !strings.Contains(g.String(), "line 0") {
		t.Fatal("first line not shown")
	}
	typeKeys(t, e, "<C-d><C-d>")
	g = render(e, 30, 10)
	if strings.Contains(g.String(), "line 0") || !strings.Contains(g.String(), "line 6") {
		t.Fatalf("not scrolled:\n%s", g.String())
	}
	typeKeys(t, e, "j")
	if e.info != nil {
		t.Fatal("j did not close the box")
	}
}

func TestQuickfix(t *testing.T) {
	fsys := memFS{"a.txt": []byte("one\ntwo\nthree\n"), "b.txt": []byte("x\ny\n")}
	e := openTest(t, fsys, "a.txt")
	e.Context().Pick(&Picker{Title: "t", Items: []ListItem{
		{Text: "a2", Loc: &Location{Path: "a.txt", Line: 2}},
		{Text: "no place"},
		{Text: "b2", Loc: &Location{Path: "b.txt", Line: 2, Col: 1}},
	}})
	typeKeys(t, e, "<C-q>")
	if n := len(e.Quickfix()); n != 2 {
		t.Fatalf("%d quickfix items", n)
	}
	typeKeys(t, e, "]q")
	if h := e.Window().Selections()[0].Head; e.Window().Buffer().Path != "a.txt" || h != 4 {
		t.Fatalf("]q: %s %d", e.Window().Buffer().Path, h)
	}
	typeKeys(t, e, "]q")
	if e.Window().Buffer().Path != "b.txt" || e.Window().Selections()[0].Head != 2 {
		t.Fatalf("second ]q: %s %d", e.Window().Buffer().Path, e.Window().Selections()[0].Head)
	}
	typeKeys(t, e, "[q")
	if e.Window().Buffer().Path != "a.txt" {
		t.Fatalf("[q: %s", e.Window().Buffer().Path)
	}
	typeKeys(t, e, ":cnext<CR>")
	if e.Window().Buffer().Path != "b.txt" {
		t.Fatalf(":cnext: %s", e.Window().Buffer().Path)
	}
}

func TestQuickfixDo(t *testing.T) {
	fsys := memFS{"a.txt": []byte("foo one\nfoo two\n"), "b.txt": []byte("x foo\n")}
	e := openTest(t, fsys, "a.txt")
	e.SetQuickfix([]ListItem{
		{Loc: &Location{Path: "a.txt", Line: 1}}, {Loc: &Location{Path: "a.txt", Line: 2}}, {Loc: &Location{Path: "b.txt", Line: 1}},
	})
	typeKeys(t, e, ":cdo s/foo/bar/<CR>")
	if got := e.FindBuffer("a.txt").Text().String(); got != "bar one\nbar two\n" {
		t.Fatalf("a.txt: %q (%q)", got, e.Message())
	}
	if got := e.FindBuffer("b.txt").Text().String(); got != "x bar\n" {
		t.Fatalf("b.txt: %q", got)
	}
}

func TestWordCompletion(t *testing.T) {
	e := newEditor(t, "foobar fooqux\n|\nfoozed\n")
	typeKeys(t, e, "ifo<C-n>")
	if !e.Context().MenuOpen() {
		t.Fatalf("no menu (%q)", e.Message())
	}
	typeKeys(t, e, "<C-y>")
	if got := e.Window().Buffer().Text().String(); got != "foobar fooqux\nfoozed\nfoozed\n" {
		t.Fatalf("<C-n> took %q", got)
	}
	typeKeys(t, e, "<Esc>u")
	typeKeys(t, e, "ifoo<C-p><C-y>")
	if got := e.Window().Buffer().Text().String(); !strings.Contains(got, "\nfooqux\n") {
		t.Fatalf("<C-p> took %q", got)
	}
	typeKeys(t, e, "<Esc>")
	e2 := newEditor(t, "|\n")
	typeKeys(t, e2, "izz<C-n>")
	if e2.Message() != "no completions" || e2.Context().MenuOpen() {
		t.Fatalf("no words: %q", e2.Message())
	}
}

func TestMenuSources(t *testing.T) {
	e := newEditor(t, "a/fo|")
	typeKeys(t, e, "a")
	c := ctxOf(e)
	c.ShowMenu(&Menu{Source: "words", Priority: 10, Start: 2, Items: []ListItem{{Text: "foo"}, {Text: "fox"}}})
	typeKeys(t, e, "<C-n>") // a source's late items keep the selection
	c.ShowMenu(&Menu{Source: "paths", Priority: 5, Start: 2, Items: []ListItem{{Text: "fox"}, {Text: "fold/"}}})
	var got []string
	for i := range e.menu.matches {
		_, it := e.menu.item(i)
		got = append(got, it.Text)
	}
	if strings.Join(got, " ") != "fox fold/ foo" || !c.MenuShows("words") || c.MenuShows("lsp") {
		t.Fatalf("joined menu %q", got)
	}
	if _, it := e.menu.item(e.menu.sel); it.Text != "fox" {
		t.Fatalf("selected %q", it.Text)
	}
	c.ShowMenu(&Menu{Source: "paths", Priority: 5, Start: 2, Items: []ListItem{{Text: "folder/"}}})
	if len(e.menu.matches) != 3 {
		t.Fatalf("replacing a source's items: %d matches", len(e.menu.matches))
	}
	c.ShowMenu(&Menu{Start: 2, Items: []ListItem{{Text: "fo1"}}})
	if len(e.menu.menus) != 1 || c.MenuShows("words") {
		t.Fatal("a menu without a source didn't replace the menu")
	}
}

func TestMenuOnTinyScreen(t *testing.T) {
	e := newEditor(t, "a1 a2 a3 a4 a5 a6 a7 a8\n|\n")
	typeKeys(t, e, "ia<C-n>")
	for h := 1; h < 8; h++ {
		render(e, 20, h)
	}
}

func TestPasteIntoPrompt(t *testing.T) {
	e := newEditor(t, "|abc\n")
	typeKeys(t, e, ":")
	e.Handle(Paste{Text: "s/b/X/\n"})
	typeKeys(t, e, "<CR>")
	if got := e.Window().Buffer().Text().String(); got != "aXc\n" {
		t.Fatalf("paste into : went %q", got)
	}
}

func TestLineAndFileCompletion(t *testing.T) {
	e := newEditor(t, "\tfmt.Println(x)\nfoo\n|\n")
	typeKeys(t, e, "ifmt<C-x><C-l><C-y>")
	if got := e.Window().Buffer().Text().String(); got != "\tfmt.Println(x)\nfoo\nfmt.Println(x)\n" {
		t.Fatalf("<C-x><C-l>: %q (%s)", got, e.Message())
	}
	fsys := dirMemFS{memFS{"main.go": nil, "lib.go": nil}}
	e = newEditor(t, "|")
	e.FS = fsys
	typeKeys(t, e, "isrc/ma<C-x><C-f><C-y>")
	if got := e.Window().Buffer().Text().String(); got != "src/main.go" {
		t.Fatalf("<C-x><C-f>: %q (%s)", got, e.Message())
	}
}
