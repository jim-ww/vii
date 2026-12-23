// Package x_test tests the extras through the editor.
package x_test

import (
	"testing"
	"time"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
	"github.com/jim-ww/vii/x/cursorline"
	"github.com/jim-ww/vii/x/ruler"
	"github.com/jim-ww/vii/x/trailing"
	"github.com/jim-ww/vii/x/yankflash"
)

func setup(t *testing.T, in string, pkgs ...editor.Package) *editor.Editor {
	t.Helper()
	e := editor.New(editor.NewBuffer("", text.FromBytes([]byte(in))))
	if err := e.Use(pkgs...); err != nil {
		t.Fatal(err)
	}
	return e
}

func keys(e *editor.Editor, s string) {
	ks, _ := editor.ParseKeys(s)
	for _, k := range ks {
		e.Handle(k)
	}
}

func draw(e *editor.Editor) *editor.Grid {
	g := editor.NewGrid(20, 5)
	e.Render(g)
	return g
}

func TestCursorLine(t *testing.T) {
	e := setup(t, "a\nb\n", cursorline.Bundle())
	keys(e, "j")
	g := draw(e)
	if g.Cell(10, 1).Style.Bg != e.Theme.CursorLine.Bg || g.Cell(10, 0).Style.Bg != 0 {
		t.Fatal("cursor line not highlighted")
	}
}

func TestTrailing(t *testing.T) {
	e := setup(t, "a  \nb\t\nc", trailing.Bundle())
	cfg := trailing.Config{Style: e.Theme.Whitespace}
	g := draw(e)
	if g.Cell(0, 0).Style.Bg != 0 || g.Cell(1, 0).Style.Bg != cfg.Style.Bg || g.Cell(2, 0).Style.Bg != cfg.Style.Bg || g.Cell(1, 1).Style.Bg != cfg.Style.Bg {
		t.Fatal("trailing whitespace not marked")
	}
	keys(e, "A")
	if g := draw(e); g.Cell(1, 0).Style.Bg != 0 {
		t.Fatal("marked where typing")
	}
}

func TestRuler(t *testing.T) {
	cfg := ruler.Config{Column: 3, Style: editor.Style{Bold: true}}
	e := setup(t, "abcdef\nab\n", cfg.Bundle())
	g := draw(e)
	if g.Cell(2, 0).Style.Bold || !g.Cell(3, 0).Style.Bold || !g.Cell(5, 0).Style.Bold || g.Cell(1, 1).Style.Bold {
		t.Fatal("ruler")
	}
}

func TestYankFlash(t *testing.T) {
	cfg := yankflash.Config{Style: editor.Style{Bold: true}, Duration: 10 * time.Millisecond}
	e := setup(t, "abc def\n", cfg.Bundle())
	keys(e, "yw")
	if len(e.Window().Buffer().Decorations("yankflash")) != 1 {
		t.Fatal("no flash")
	}
	deadline := time.Now().Add(2 * time.Second)
	for len(e.Window().Buffer().Decorations("yankflash")) > 0 {
		if time.Now().After(deadline) {
			t.Fatal("flash not cleared")
		}
		e.RunPosted()
		time.Sleep(time.Millisecond)
	}
}
