package editor

import "testing"

func TestChangelist(t *testing.T) {
	e := newEditor(t, "|a\nb\nc\nd")
	typeKeys(t, e, "xjjxGx")
	typeKeys(t, e, "g;")
	if got := formatState(e); got != "\nb\n|\n" {
		t.Fatalf("g;: %q", got)
	}
	typeKeys(t, e, "2g;")
	if got := formatState(e); got != "|\nb\n\n" {
		t.Fatalf("2g;: %q", got)
	}
	typeKeys(t, e, "g,")
	if got := formatState(e); got != "\nb\n|\n" {
		t.Fatalf("g,: %q", got)
	}
	typeKeys(t, e, "g;g;")
	if e.Message() != "at start of changelist" {
		t.Fatalf("past the start: %q", e.Message())
	}
	// Changes on one line are one entry.
	e = newEditor(t, "|abc\nd")
	typeKeys(t, e, "xxjxg;g;")
	if e.Message() != "" || formatState(e) != "|c\n" {
		t.Fatalf("one entry per line: %q %q", formatState(e), e.Message())
	}
}

func TestChangeMarks(t *testing.T) {
	e := newEditor(t, "|a\nb\nc")
	typeKeys(t, e, "yj")
	if s, _ := e.Window().Buffer().mark('['); s != 0 {
		t.Fatalf("'[ after yj: %d", s)
	}
	typeKeys(t, e, "Gp`[")
	if got := formatState(e); got != "a\nb\nc\n|a\nb" {
		t.Fatalf("`[ after p: %q", got)
	}
	typeKeys(t, e, "`]")
	if got := formatState(e); got != "a\nb\nc\na\n|b" {
		t.Fatalf("`] after p: %q", got)
	}
	typeKeys(t, e, "ggcwxyz<Esc>`[v`]d")
	if got := formatState(e); got != "|\nb\nc\na\nb" {
		t.Fatalf("`[v`]d after cw: %q", got)
	}
}
