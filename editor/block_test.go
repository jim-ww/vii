package editor

import "testing"

func TestVisualBlock(t *testing.T) {
	tests := []struct{ in, keys, want string }{
		{"|abcd\nefgh\nijkl", "l<C-v>jld", "a|d\neh\nijkl"},
		{"|abcd\nefgh\nijkl", "l<C-v>jjlcX<Esc>", "a|Xd\neXh\niXl"},
		{"|abcd\nefgh", "l<C-v>jIX<Esc>", "a|Xbcd\neXfgh"},
		{"|abcd\nefgh", "l<C-v>jAX<Esc>", "ab|Xcd\nefXgh"},
		{"|abcd\nef\nijkl", "ll<C-v>jjIX<Esc>", "ab|Xcd\nef\nijXkl"},
		{"|abcd\nef\nijkl", "ll<C-v>jjAX<Esc>", "abc|Xd\nef X\nijkXl"},
		{"|ab\nabcd\na", "<C-v>jj$AX<Esc>", "ab|X\nabcdX\naX"},
		{"|abcd\nefgh", "l<C-v>jlrX", "a|XXd\neXXh"},
		{"|abcd\nefgh", "l<C-v>jl~", "a|BCd\neFGh"},
		{"|abcd\nefgh", "l<C-v>jlOd", "a|d\neh"},
		{"|abcd\nefgh", "<C-v>j<C-v>x", "abcd\n|fgh"},
		{"|abcd\nefgh", "<C-v>jvd", "|fgh"},
		{"|abcd\nefgh\n", "l<C-v>jly$p", "abcd|bc\nefghfg\n"},
		{"|abcd\nefgh\nij", "l<C-v>jlyjjP", "abcd\nefgh\ni|bcj\n fg"},
		{"|a\tb\nabcdefghij", "ll<C-v>jd", "a|\t\nabcdefghj"},
	}
	for _, tt := range tests {
		t.Run(tt.keys, func(t *testing.T) {
			e := newEditor(t, tt.in)
			typeKeys(t, e, tt.keys)
			if got := formatState(e); got != tt.want || e.Mode() != e.Normal {
				t.Errorf("%q + %s = %q (%s), want %q", tt.in, tt.keys, got, e.Mode().Name, tt.want)
			}
		})
	}
}

func TestVisualBlockModeName(t *testing.T) {
	e := newEditor(t, "|ab\ncd")
	typeKeys(t, e, "<C-v>")
	if e.ModeName() != "VISUAL BLOCK" {
		t.Fatalf("mode %q", e.ModeName())
	}
	typeKeys(t, e, "v")
	if e.ModeName() != "VISUAL" {
		t.Fatalf("after v: %q", e.ModeName())
	}
	typeKeys(t, e, "<C-v>j<Esc>gv")
	if e.ModeName() != "VISUAL BLOCK" {
		t.Fatalf("gv: %q", e.ModeName())
	}
}

func TestVisualBlockHighlight(t *testing.T) {
	e := newEditor(t, "|abcd\nefgh")
	e.Gutter = nil
	typeKeys(t, e, "l<C-v>jl")
	g := render(e, 20, 4)
	sel := e.Theme.Selection
	for y, row := range []string{"-ss-", "-ss-"} {
		for x, want := range row {
			if got := g.Cell(x, y).Style == sel; got != (want == 's') && !(x == 2 && y == 1) {
				t.Errorf("cell %d,%d selected %v, want %c", x, y, got, want)
			}
		}
	}
}
