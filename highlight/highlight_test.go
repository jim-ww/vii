package highlight_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/highlight"
	"github.com/jim-ww/vii/highlight/chroma"
	"github.com/jim-ww/vii/highlight/treesitter"
	_ "github.com/jim-ww/vii/highlight/treesitter/grammars/all"
	"github.com/jim-ww/vii/lang"
	"github.com/jim-ww/vii/text"
)

func run(e *editor.Editor) {
	for range 5 {
		time.Sleep(50 * time.Millisecond)
		synctest.Wait()
		e.RunPosted()
	}
}

func styleAt(e *editor.Editor, x, y int) editor.Style {
	g := editor.NewGrid(40, 6)
	e.Render(g)
	return g.Cell(x, y).Style
}

func testEngine(t *testing.T, engine highlight.Engine) {
	synctest.Test(t, func(t *testing.T) {
		b := editor.NewBuffer("main.go", text.FromBytes([]byte("package main\n// c\nfunc f() {}\n")))
		e := editor.New(b)
		cfg := highlight.Defaults(engine)
		if err := e.Use(lang.Bundle()); err != nil {
			t.Fatal(err)
		}
		e.Use(cfg.Bundle())
		run(e)
		kw := highlight.FromTheme(&e.Theme)[highlight.Keyword]
		if got := styleAt(e, 0, 0); got != kw {
			t.Fatalf("package: style %+v, want %+v", got, kw)
		}
		cm := highlight.FromTheme(&e.Theme)[highlight.Comment]
		if got := styleAt(e, 0, 1); got != cm {
			t.Fatalf("comment: style %+v, want %+v", got, cm)
		}
		// Typing before the comment shifts it at once and stays right
		// after the rehighlight.
		for _, k := range []string{"j", "I", "x", "<Esc>"} {
			ks, _ := editor.ParseKeys(k)
			e.Handle(ks[0])
		}
		if got := styleAt(e, 1, 1); got != cm {
			t.Fatalf("shifted comment: style %+v", got)
		}
		run(e)
		if got := styleAt(e, 2, 1); got != cm {
			t.Fatalf("comment after rehighlight: style %+v", got)
		}
	})
}

func TestTreeSitter(t *testing.T) { testEngine(t, highlight.Chain(treesitter.New(), chroma.Engine{})) }
func TestChroma(t *testing.T) {
	// chroma's regex library starts a clock goroutine on first use;
	// start it outside the synctest bubble.
	chroma.Engine{}.Highlight(context.Background(), "go", []byte("package x"))
	testEngine(t, chroma.Engine{})
}
