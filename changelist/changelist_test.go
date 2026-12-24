package changelist_test

import (
	"strings"
	"testing"

	"github.com/jim-ww/vii/changelist"
	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/internal/vitest"
)

func open(t *testing.T, s string) *editor.Editor {
	return vitest.Open(t, map[string]string{"f": s}, "f", changelist.Bundle())
}

func state(e *editor.Editor) string {
	w := e.Window()
	s := w.Buffer().Text().String()
	h := w.Selections()[w.Primary()].Head
	return s[:h] + "|" + s[h:]
}

func TestChangelist(t *testing.T) {
	e := open(t, "a\nb\nc\nd")
	vitest.Keys(t, e, "xjjxGx")
	vitest.Keys(t, e, "g;")
	if got := state(e); got != "\nb\n|\n" {
		t.Fatalf("g;: %q", got)
	}
	vitest.Keys(t, e, "2g;")
	if got := state(e); got != "|\nb\n\n" {
		t.Fatalf("2g;: %q", got)
	}
	vitest.Keys(t, e, "g,")
	if got := state(e); got != "\nb\n|\n" {
		t.Fatalf("g,: %q", got)
	}
	vitest.Keys(t, e, "g;g;")
	if e.Message() != "at start of changelist" {
		t.Fatalf("past the start: %q", e.Message())
	}
	// Changes on one line are one entry.
	e = open(t, "abc\nd")
	vitest.Keys(t, e, "xxjxg;g;")
	if e.Message() != "" || state(e) != "|c\n" {
		t.Fatalf("one entry per line: %q %q", state(e), e.Message())
	}
}

func TestList(t *testing.T) {
	e := open(t, "a\nb\n")
	vitest.Keys(t, e, "xjx:changes<CR>")
	g := editor.NewGrid(40, 10)
	e.Render(g)
	if !strings.Contains(g.String(), "    1     2    0") || !strings.Contains(g.String(), "    2     1    0") {
		t.Fatalf(":changes shows\n%s", g.String())
	}
	vitest.Keys(t, e, "<Esc>uu")
	vitest.Keys(t, e, "g;")
	if state(e) != "a\n|b\n" {
		t.Fatalf("g; after undo: %q", state(e))
	}
}
