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
