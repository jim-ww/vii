package vimex_test

import (
	"os"
	"strings"
	"testing"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/internal/vitest"
	"github.com/jim-ww/vii/vimex"
)

func text(e *editor.Editor) string { return e.Window().Buffer().Text().String() }

func TestMarks(t *testing.T) {
	e := vitest.Open(t, map[string]string{"f": "a\nb\nc"}, "f", vimex.Bundle())
	vitest.Keys(t, e, ":2mark x<CR>gg'x")
	if vitest.Line(e) != 2 {
		t.Fatalf(":mark: line %d (%s)", vitest.Line(e), e.Message())
	}
	vitest.Keys(t, e, "ma:delm a-c<CR>'a")
	if e.Message() != "mark not set: a" {
		t.Fatalf(":delm: %q", e.Message())
	}
	vitest.Keys(t, e, ":delm!<CR>'x")
	if e.Message() != "mark not set: x" {
		t.Fatalf(":delm!: %q", e.Message())
	}
	vitest.Keys(t, e, ":mark 1<CR>")
	if !strings.HasPrefix(e.Message(), "usage") {
		t.Fatalf(":mark 1: %q", e.Message())
	}
}

func TestPutRetab(t *testing.T) {
	e := vitest.Open(t, map[string]string{"f": "a\nb"}, "f", vimex.Bundle())
	vitest.Keys(t, e, "yy:2put<CR>")
	if got := text(e); got != "a\nb\na" {
		t.Fatalf(":2put: %q", got)
	}
	vitest.Keys(t, e, ":1put!<CR>")
	if got := text(e); got != "a\na\nb\na" {
		t.Fatalf(":1put!: %q", got)
	}
	vitest.Keys(t, e, ":1put<CR>")
	if got := text(e); got != "a\na\na\nb\na" || vitest.Line(e) != 2 {
		t.Fatalf(":1put: %q line %d", got, vitest.Line(e))
	}
	e = vitest.Open(t, map[string]string{"g": "\t\ta\n    b\n  \tc"}, "g", vimex.Bundle())
	e.Window().Buffer().Indent = "  "
	vitest.Keys(t, e, ":retab 4<CR>")
	if got := text(e); got != "        a\n    b\n    c" {
		t.Fatalf(":retab with spaces: %q", got)
	}
	e.Window().Buffer().Indent = "\t"
	vitest.Keys(t, e, ":retab<CR>")
	if got := text(e); got != "\t\ta\n\tb\n\tc" {
		t.Fatalf(":retab with tabs: %q", got)
	}
}

func TestUpdateSaveAs(t *testing.T) {
	e := vitest.Open(t, map[string]string{"a.txt": "a\nb\n"}, "a.txt", vimex.Bundle())
	read := func(p string) string { b, _ := os.ReadFile(p); return string(b) }
	os.WriteFile("a.txt", []byte("other\n"), 0o644)
	vitest.Keys(t, e, ":update<CR>")
	if read("a.txt") != "other\n" {
		t.Fatal(":update wrote an unchanged buffer")
	}
	os.WriteFile("a.txt", []byte("a\nb\n"), 0o644)
	vitest.Keys(t, e, "x:up<CR>")
	if read("a.txt") != "\nb\n" {
		t.Fatalf(":up: %q (%s)", read("a.txt"), e.Message())
	}
	vitest.Keys(t, e, ":saveas c.txt<CR>")
	if b := e.Window().Buffer(); b.Path != "c.txt" || read("c.txt") != "\nb\n" {
		t.Fatalf(":saveas: %q %q", b.Path, read("c.txt"))
	}
	vitest.Keys(t, e, ":saveas a.txt<CR>")
	if !strings.Contains(e.Message(), "exists") {
		t.Fatalf(":saveas over a file: %q", e.Message())
	}
}

func TestDo(t *testing.T) {
	e := vitest.Open(t, map[string]string{"a.txt": "x\n", "b.txt": "x\n"}, "a.txt", vimex.Bundle())
	vitest.Keys(t, e, ":e b.txt<CR>:bufdo s/x/y/<CR>")
	for _, b := range e.Buffers() {
		if got := b.Text().String(); got != "y\n" {
			t.Errorf(":bufdo: %s %q", b.Path, got)
		}
	}
	vitest.Keys(t, e, ":vs<CR>:windo s/y/z/<CR>")
	if got := text(e); got != "z\n" {
		t.Errorf(":windo: %q", got)
	}
}
