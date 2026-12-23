package editor

import "testing"

func TestVisual(t *testing.T) {
	tests := []struct {
		name, in, keys, want string
	}{
		{"vd", "|abcd", "vld", "|cd"},
		{"v backwards", "ab|cd", "vhd", "a|d"},
		{"vy", "a|bcd", "vlyP", "ab|cbcd"},
		{"vc", "|abcd", "vlcx<Esc>", "|xcd"},
		{"v esc keeps head", "|abcd", "vll<Esc>", "ab|cd"},
		{"vo swaps", "|abcd", "vllold", "a|d"},
		{"viw", "foo b|ar baz", "viwd", "foo | baz"},
		{"vi(", "f(a|b)", "vi(d", "f(|)"},
		{"vU", "|abc", "vlU", "|ABc"},
		{"v~", "|aBc", "vl~", "|Abc"},
		{"Vd", "a\n|b\nc", "Vd", "a\n|c"},
		{"Vjd", "|a\nb\nc", "Vjd", "|c"},
		{"V>", "|a\nb", "Vj>", "\t|a\n\tb"},
		{"VI", "|a\nb\nc", "VjI-<Esc>", "|-a\n|-b\nc"},
		{"VA", "|a\nb", "VjA;<Esc>", "a|;\nb|;"},
		{"vI", "a|bc", "vlIx<Esc>", "a|xbc"},
		{"vA", "a|bc", "vlAx<Esc>", "abc|x"},
		{"vp", "|ab cd", "yiwwviwp", "ab |ab"},
		{"vip", "a\n|b\n\nc", "vipd", "|\nc"},
		{"v multi cursor", "|ab |cd", "vld", "| "},
		{"vd not repeated", "|abcd", "vld.", "|cd"},
		{"vj keeps anchor", "a|bc\ndef", "vjd", "a|f"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEditor(t, tt.in)
			typeKeys(t, e, tt.keys)
			if got := formatState(e); got != tt.want {
				t.Errorf("%q + %s = %q, want %q", tt.in, tt.keys, got, tt.want)
			}
			if e.Mode() != e.Normal {
				t.Errorf("mode %s, want NORMAL", e.Mode().Name)
			}
		})
	}
}

func TestVisualRender(t *testing.T) {
	e := newEditor(t, "|ab\ncd\nef")
	typeKeys(t, e, "Vj")
	g := render(e, 10, 6)
	if e.Mode() != e.VisualLine {
		t.Fatalf("mode %s", e.Mode().Name)
	}
	for _, c := range []struct{ x, y int }{{1, 0}, {0, 1}, {1, 1}} {
		if c.y == g.CursorY && c.x == g.CursorX {
			continue
		}
		if !g.Cell(c.x, c.y).Style.Reverse {
			t.Errorf("cell %d,%d not highlighted", c.x, c.y)
		}
	}
	if g.Cell(0, 2).Style.Reverse {
		t.Error("unselected line highlighted")
	}
}

func TestVisualLineEndIncludesBreak(t *testing.T) {
	e := newEditor(t, "|ab\ncd\n")
	typeKeys(t, e, "v$d")
	if got := e.Window().Buffer().Text().String(); got != "cd\n" {
		t.Fatalf("v$d: %q", got)
	}
	e = newEditor(t, "a|b\n")
	typeKeys(t, e, "v$y")
	if r, _ := e.Registers.Get('"'); string(r.Joined()) != "b" {
		t.Fatalf("v$y on the last line: %q", r.Joined())
	}
}

func TestVisualReplace(t *testing.T) {
	e := newEditor(t, "|ab日\ncd\n")
	typeKeys(t, e, "vjrx")
	if got := e.Window().Buffer().Text().String(); got != "xxx\nxd\n" {
		t.Fatalf("vjrx: %q", got)
	}
	e = newEditor(t, "|ab\ncd\nef\n")
	typeKeys(t, e, "Vjr-")
	if got := e.Window().Buffer().Text().String(); got != "--\n--\nef\n" {
		t.Fatalf("Vjr-: %q", got)
	}
}

func TestVisualLineOperators(t *testing.T) {
	for _, tt := range []struct{ keys, want string }{
		{"lvD", "b\nc\n"},
		{"lvjX", "c\n"},
		{"lvSz<Esc>", "z\nb\nc\n"},
		{"vYjp", "aa\nb\naa\nc\n"},
	} {
		e := newEditor(t, "|aa\nb\nc\n")
		typeKeys(t, e, tt.keys)
		if got := e.Window().Buffer().Text().String(); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.keys, got, tt.want)
		}
	}
}
