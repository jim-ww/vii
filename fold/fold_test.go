package fold_test

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/fold"
	"github.com/jim-ww/vii/internal/vitest"
)

func rows(e *editor.Editor) []string {
	g := editor.NewGrid(30, 6)
	e.Render(g)
	var out []string
	for _, l := range strings.Split(g.String(), "\n") {
		out = append(out, strings.TrimRight(l, " "))
	}
	return out
}

// state shows the text with | at the cursor.
func state(e *editor.Editor) string {
	w := e.Window()
	s := w.Buffer().Text().String()
	h := w.Head()
	return s[:h] + "|" + s[h:]
}

func closed(e *editor.Editor) bool {
	return e.Window().Buffer().Hidden() != nil && strings.Contains(strings.Join(rows(e), "\n"), "···")
}

func TestManual(t *testing.T) {
	e := vitest.Open(t, map[string]string{"f": "a\nb\nc\nd\ne\n"}, "f", fold.Bundle())
	vitest.Keys(t, e, "jzfj")
	if g := rows(e); g[0] != "a" || g[1] != "b ··· 2 lines" || g[2] != "d" {
		t.Fatalf("closed fold:\n%s", strings.Join(g, "\n"))
	}
	vitest.Keys(t, e, "jkzo")
	if g := rows(e); g[2] != "c" {
		t.Fatalf("zo:\n%s", strings.Join(g, "\n"))
	}
	vitest.Keys(t, e, "jzc")
	if got := state(e); got != "a\n|b\nc\nd\ne\n" {
		t.Fatalf("zc moves to the fold's start: %q", got)
	}
	vitest.Keys(t, e, "dd")
	if got := state(e); got != "a\n|d\ne\n" {
		t.Fatalf("dd takes the closed fold: %q", got)
	}
	vitest.Keys(t, e, "uzE")
	vitest.Keys(t, e, "zo")
	if e.Message() != "no fold found" {
		t.Fatalf("zE left folds: %q", e.Message())
	}
	vitest.Keys(t, e, "ggzf2j:2<CR>zj")
	if vitest.Line(e) != 2 {
		t.Fatalf("zj: line %d", vitest.Line(e))
	}
}

func TestOpensOnLanding(t *testing.T) {
	e := vitest.Open(t, map[string]string{"f": "a\nb\nc\nd\n"}, "f", fold.Bundle())
	vitest.Keys(t, e, "jzfjgg/c<CR>")
	if closed(e) {
		t.Fatal("search into a fold left it closed")
	}
	vitest.Keys(t, e, "zcG")
	vitest.Keys(t, e, "gg:3<CR>zcG")
	if got := state(e); got != "a\nb\nc\n|d\n" {
		t.Fatalf("G: %q", got)
	}
}

func TestIndent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := "f {\n\ta\n\tif {\n\t\tb\n\n\t\tc\n\t}\n}\ng\n"
		e := vitest.Open(t, map[string]string{"f": src}, "f", fold.Config{Method: "indent"}.Bundle())
		vitest.Settle(e)
		if g := rows(e); g[0] != "f {" || !strings.Contains(g[1], "··· 6 lines") {
			t.Fatalf("level 0 closes the outer fold:\n%s", strings.Join(g, "\n"))
		}
		vitest.Keys(t, e, "zr")
		if g := strings.Join(rows(e), "\n"); !strings.Contains(g, "··· 3 lines") || strings.Contains(g, "··· 6 lines") {
			t.Fatalf("zr:\n%s", g)
		}
		vitest.Keys(t, e, "zR")
		if closed(e) {
			t.Fatal("zR")
		}
		vitest.Keys(t, e, "zfj")
		if !strings.Contains(e.Message(), "foldmethod") {
			t.Fatalf("zf with indent folds: %q", e.Message())
		}
		// Edits find the folds again after a pause; closed ones stay
		// closed.
		vitest.Keys(t, e, "<Esc>jzcggOx<Esc>")
		vitest.Settle(e)
		synctest.Wait()
		vitest.Settle(e)
		if g := rows(e); !strings.Contains(g[2], "··· 6 lines") {
			t.Fatalf("after an edit:\n%s", strings.Join(g, "\n"))
		}
	})
}

func TestSource(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := vitest.Open(t, map[string]string{"f": "a\nb\nc\nd\n"}, "f")
		fold.AddSource(e, "test", func(_ *editor.Context, _ *editor.Buffer, done func([]editor.LineRange, bool)) {
			done([]editor.LineRange{{First: 1, Last: 3}}, true)
		})
		if err := e.Use(fold.Config{Method: "test"}.Bundle()); err != nil {
			t.Fatal(err)
		}
		vitest.Settle(e)
		if g := rows(e); g[1] != "b ··· 3 lines" {
			t.Fatalf("source:\n%s", strings.Join(g, "\n"))
		}
		vitest.Keys(t, e, ":set fdm=nope<CR>")
		if e.Message() != "unknown foldmethod: nope" {
			t.Fatalf(":set fdm=nope: %q", e.Message())
		}
	})
}

func TestAbsent(t *testing.T) {
	e := vitest.Open(t, map[string]string{"f": "a\nb\n"}, "f")
	vitest.Keys(t, e, "zfj")
	if e.Window().Buffer().Hidden() != nil {
		t.Fatal("zf without the package")
	}
}

// Many folds are placed in the background, and an edit keeps the state
// of those it leaves alone.
func TestManyFolds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		src := strings.Repeat("f {\n\ta\n}\n", 2000)
		e := vitest.Open(t, map[string]string{"f": src}, "f", fold.Config{Method: "indent", Level: 99}.Bundle())
		settle := func() {
			for range 3 {
				time.Sleep(time.Second)
				synctest.Wait()
				vitest.Settle(e)
			}
		}
		settle()
		vitest.Keys(t, e, ":set foldmethod=many<CR>")
		fold.AddSource(e, "many", func(_ *editor.Context, b *editor.Buffer, done func([]editor.LineRange, bool)) {
			var out []editor.LineRange
			for i, l := range strings.Split(b.Text().String(), "\n") {
				if l == "f {" {
					out = append(out, editor.LineRange{First: int64(i), Last: int64(i + 2)})
				}
			}
			done(out, true)
		})
		vitest.Keys(t, e, ":set foldmethod=many<CR>")
		settle()
		vitest.Keys(t, e, "3jzcggOx<Esc>")
		settle()
		g := rows(e)
		if g[0] != "x" || g[1] != "f {" || g[4] != "f { ··· 3 lines" {
			t.Fatalf("after an edit:\n%s", strings.Join(g, "\n"))
		}
		vitest.Keys(t, e, "jzc")
		if g := rows(e); g[1] != "f { ··· 3 lines" || g[2] != "f { ··· 3 lines" {
			t.Fatalf("closing a found fold:\n%s", strings.Join(g, "\n"))
		}
	})
}
