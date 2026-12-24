package editor

import "testing"

func TestInsertConveniences(t *testing.T) {
	tests := []struct {
		name, in, keys, want string
	}{
		{"autoindent", "\tab|", "a<CR>x<Esc>", "\tab\n\t|x"},
		{"autoindent split", "  a|b", "i<CR><Esc>", "  a\n | b"},
		{"enter on blank line", "  a|", "a<CR><CR>x<Esc>", "  a\n\n  |x"},
		{"enter before text", "  |ab", "i<CR><Esc>", "\n | ab"},
		{"o autoindent", "\t|a", "ox<Esc>", "\ta\n\t|x"},
		{"C-w", "foo bar|", "a<C-w><Esc>", "foo| "},
		{"C-w spaces", "foo bar  |", "i<C-w><Esc>", "foo| "},
		{"C-w line start", "a\n|b", "i<C-w><Esc>", "|ab"},
		{"C-u", "  foo ba|r", "i<C-u><Esc>", " | r"},
		{"C-u at indent", "  |r", "i<C-u><Esc>", "|r"},
		{"C-r", "|foo", "yiwA <C-r>\"<Esc>", "foo fo|o"},
		{"no autoindent", "\ta|", "a<CR>x<Esc>", "\ta\n|x"},
		{"C-t", "a|b", "i<C-t>x<Esc>", "\ta|xb"},
		{"C-d", "\t\ta|b", "i<C-d>x<Esc>", "\ta|xb"},
		{"C-d in indent", "\t|\ta", "i<C-d>x<Esc>", "|x\ta"},
		{"C-d unindented", "a|b", "i<C-d>x<Esc>", "a|xb"},
		{"C-t two lines", "a|b\ncd", "<C-j>i<C-t><Esc>", "\t|ab\n\t|cd"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEditor(t, tt.in)
			if tt.name == "no autoindent" {
				e.AutoIndent = nil
			}
			typeKeys(t, e, tt.keys)
			if got := formatState(e); got != tt.want {
				t.Errorf("%q + %s = %q, want %q", tt.in, tt.keys, got, tt.want)
			}
		})
	}
}

func TestSuspendRequest(t *testing.T) {
	e := newEditor(t, "|a")
	typeKeys(t, e, "<C-z>")
	if !e.TakeSuspend() || e.TakeSuspend() {
		t.Fatal("suspend request not taken exactly once")
	}
}

func TestUnusedIndentDropped(t *testing.T) {
	for _, tt := range []struct{ in, keys, want string }{
		{"\t|a\n", "o<Esc>", "\ta\n\n"},
		{"\t|a\n", "O<Esc>", "\n\ta\n"},
		{"\t|a\n", "ox<Esc>", "\ta\n\tx\n"},
		{"\t|a\n", "cc<Esc>", "\n"},
		{"\t|a\n", "A<CR><CR>x<Esc>", "\ta\n\n\tx\n"},
		{"\t|\n", "A<Esc>", "\t\n"}, // existing blanks stay
	} {
		e := newEditor(t, tt.in)
		typeKeys(t, e, tt.keys)
		if got := e.Window().Buffer().Text().String(); got != tt.want {
			t.Errorf("%q + %s = %q, want %q", tt.in, tt.keys, got, tt.want)
		}
	}
}

func TestCountedInsert(t *testing.T) {
	for _, tt := range []struct{ in, keys, want string }{
		{"|a\n", "3ix<Esc>", "xxxa\n"},
		{"|a\n", "2Ab<Esc>", "abb\n"},
		{"|a\n", "3oz<Esc>", "a\nz\nz\nz\n"},
		{"|a\n", "2Oz<Esc>", "z\nz\na\n"},
	} {
		e := newEditor(t, tt.in)
		typeKeys(t, e, tt.keys)
		if got := e.Window().Buffer().Text().String(); got != tt.want {
			t.Errorf("%q + %s = %q, want %q", tt.in, tt.keys, got, tt.want)
		}
	}
}

func TestReplaceMode(t *testing.T) {
	for _, tt := range []struct{ in, keys, want string }{
		{"|abc\n", "Rxy<Esc>", "xyc\n"},
		{"|ab\n", "Rxyz<Esc>", "xyz\n"},
		{"|abc\n", "Rxy<BS><BS>z<Esc>", "zbc\n"},
		{"|ab\n", "Rxyz<BS><Esc>", "xy\n"},
		{"|abc\n", "Rx<Esc>j.", "xbc\n"},
		{"|abcd\n", "Rx<Esc>l.", "xxcd\n"},
	} {
		e := newEditor(t, tt.in)
		typeKeys(t, e, tt.keys)
		if got := e.Window().Buffer().Text().String(); got != tt.want {
			t.Errorf("%q + %s = %q, want %q", tt.in, tt.keys, got, tt.want)
		}
	}
	e := newEditor(t, "|abc\n")
	typeKeys(t, e, "R")
	if e.Mode() != e.Replace {
		t.Fatal("R: not in replace mode")
	}
	typeKeys(t, e, "xy<Esc>u")
	if got := e.Window().Buffer().Text().String(); got != "abc\n" {
		t.Fatalf("undo replace: %q", got)
	}
}

func TestInsertNormalOnce(t *testing.T) {
	tests := []struct{ in, keys, want string }{
		{"ab|c", "i<C-o>0x<Esc>", "|xabc"},
		{"abc|", "A<C-o>0x<Esc>", "|xabc"},
		{"|abc", "A<C-o>~x<Esc>", "abC|x"},
		{"a|bc", "i<C-o>dwx<Esc>", "a|x"},
		{"|abc\nd", "A<C-o>jx<Esc>", "abc\nd|x"},
		{"|abc", "A<C-o>:s/a/z/<CR>x<Esc>", "|xzbc"},
		{"|abc", "A<C-o>vhdx<Esc>", "a|x"},
		{"|abc", "A<C-o><Esc>x<Esc>", "abc|x"},
		{"|abc", "A<C-o>2lx<Esc>", "abc|x"},
		{"|abc", "I<C-o>2lx<Esc>", "ab|xc"},
		{"|日é", "A<C-o>ex<Esc>", "日é|x"},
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

func TestInsertMore(t *testing.T) {
	tests := []struct{ in, keys, want string }{
		{"|x", "ifoo<Esc>A<C-a><Esc>", "foox|foo"[:0] + "fooxfo|o"},
		{"|x", "ifoo<Esc>\".p", "fo|ofoox"[:0] + "foofo|ox"},
		{"abc\n|", "a<C-y><C-y><Esc>", "abc\na|b"},
		{"|\nabc", "a<C-e><C-e><C-e><C-e><Esc>", "ab|c\nabc"},
		{"\ta|\n12345678901", "a<C-e><Esc>", "\taa|\n12345678901"[:0] + "\ta|0\n12345678901"},
		{"\tfoo\n|x", "yy]p", "\tfoo\nx\n|x"},
		{"|  a\n    b\n\tc", "yjG]p", "  a\n    b\n\tc\n        |a\n          b"}, // the buffer indents with spaces
		{"|  a\n    b\n\tc", "yjG[p", "  a\n    b\n        |a\n          b\n\tc"},
	}
	for _, tt := range tests {
		t.Run(tt.keys, func(t *testing.T) {
			e := newEditor(t, tt.in)
			typeKeys(t, e, tt.keys)
			if got := formatState(e); got != tt.want {
				t.Errorf("%q + %s = %q, want %q", tt.in, tt.keys, got, tt.want)
			}
		})
	}
}
