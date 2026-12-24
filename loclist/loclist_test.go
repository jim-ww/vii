package loclist_test

import (
	"testing"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/internal/vitest"
	"github.com/jim-ww/vii/loclist"
)

func place(path string, line int) editor.ListItem {
	return editor.ListItem{Text: path, Loc: &editor.Location{Path: path, Line: line, Col: 1}}
}

func TestLocList(t *testing.T) {
	e := vitest.Open(t, map[string]string{"a.go": "foo\nfoo\n", "b.go": "x\nfoo\n"}, "a.go", loclist.Bundle())
	loclist.Set(e.Window(), []editor.ListItem{place("a.go", 1), place("a.go", 2), place("b.go", 2)})
	vitest.Keys(t, e, "]l]l]l")
	if e.Window().Buffer().Path != "b.go" || vitest.Line(e) != 2 {
		t.Fatalf("]l: %s %d (%s)", e.Window().Buffer().Path, vitest.Line(e), e.Message())
	}
	vitest.Keys(t, e, ":lfirst<CR>")
	if e.Message() != "(1 of 3) a.go" {
		t.Fatalf(":lfirst: %q", e.Message())
	}
	vitest.Keys(t, e, ":split<CR>")
	if l := loclist.Of(e.Window()); l == nil || len(l.Items) != 3 {
		t.Fatal("split didn't copy the location list")
	}
	vitest.Keys(t, e, ":lnext<CR><C-w>w")
	if l := loclist.Of(e.Window()); l.Index != 0 {
		t.Fatalf("the split moved the first window's entry: %d", l.Index)
	}
	vitest.Keys(t, e, "<C-w>w")
	loclist.Set(e.Window(), nil)
	vitest.Keys(t, e, ":lnext<CR>")
	if e.Message() != "location list is empty" {
		t.Fatalf("empty: %q", e.Message())
	}
	vitest.Keys(t, e, "<C-w>w:ll 3<CR>")
	if e.Window().Buffer().Path != "b.go" {
		t.Fatalf(":ll 3 in the first window: %s (%s)", e.Window().Buffer().Path, e.Message())
	}
}

func TestAbsent(t *testing.T) {
	e := vitest.Open(t, map[string]string{"a": "x\n"}, "a")
	vitest.Keys(t, e, ":lnext<CR>")
	if e.Message() == "location list is empty" {
		t.Fatal(":lnext without the package")
	}
}
