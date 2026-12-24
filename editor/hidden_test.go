package editor

import (
	"strings"
	"testing"
)

func hiddenRows(g *Grid) []string {
	var out []string
	for _, l := range strings.Split(g.String(), "\n") {
		out = append(out, strings.TrimRight(l, " "))
	}
	return out
}

// hide hides runs of lines of the current buffer.
func hide(e *Editor, runs ...LineRange) {
	h := NewHiddenLines(runs)
	e.Window().Buffer().SetHidden(func() *HiddenLines { return h })
}

func TestHiddenLines(t *testing.T) {
	e := newEditor(t, "|a\nb\nc\nd\ne\n")
	hide(e, LineRange{1, 2})
	g := hiddenRows(render(e, 30, 6))
	if g[0] != "a" || g[1] != "b ··· 2 lines" || g[2] != "d" {
		t.Fatalf("hidden run:\n%s", strings.Join(g, "\n"))
	}
	typeKeys(t, e, "jj")
	if got := formatState(e); got != "a\nb\nc\n|d\ne\n" {
		t.Fatalf("j over the run: %q", got)
	}
	typeKeys(t, e, "kk")
	if got := formatState(e); got != "|a\nb\nc\nd\ne\n" {
		t.Fatalf("k over the run: %q", got)
	}
	typeKeys(t, e, "jdd")
	if got := formatState(e); got != "a\n|d\ne\n" {
		t.Fatalf("dd takes the run: %q", got)
	}
}

func TestHiddenScroll(t *testing.T) {
	var src strings.Builder
	for i := range 40 {
		src.WriteString(strings.Repeat("x", i%3+1) + "\n")
	}
	e := newEditor(t, "|"+src.String())
	e.ScrollOff = 0
	hide(e, LineRange{1, 21})
	render(e, 20, 6)
	typeKeys(t, e, "L")
	if l, _ := e.Window().Buffer().Text().LineOf(cursorOf(e.Window())); l != 23 {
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
	g := hiddenRows(render(e, 20, 6))
	if !strings.HasPrefix(g[2], "  2 ") || !strings.Contains(g[1], "···") {
		t.Fatalf("relative numbers:\n%s", strings.Join(g, "\n"))
	}
}

func TestCommandDone(t *testing.T) {
	e := newEditor(t, "|a\nb\n")
	var got []*Motion
	e.Subscribe(func(_ *Context, ev Event) {
		if ev, ok := ev.(CommandDone); ok {
			got = append(got, ev.Motion)
		}
	})
	typeKeys(t, e, "Gx")
	if len(got) != 2 || got[0] != MotionLastLine || got[1] != nil {
		t.Fatalf("got %v", got)
	}
}
