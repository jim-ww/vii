package editor

import "testing"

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
