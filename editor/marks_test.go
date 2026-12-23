package editor

import "testing"

func TestMarksAndJumps(t *testing.T) {
	tests := []struct {
		name, in, keys, want string
	}{
		{"mark exact", "a|bc\nd\ne", "mxG`x", "a|bc\nd\ne"},
		{"mark line", "  a|b\nd", "mxj'x", "  |ab\nd"},
		{"mark follows edits", "a|b", "mx0ix<Esc>`x", "xa|b"},
		{"d to mark", "|abcdef", "3lmx0d`x", "|def"},
		{"y to mark line", "|a\nb\nc", "mxjj" + "y'x" + "P", "|a\nb\nc\na\nb\nc"},
		{"unset mark", "|a", "`q", "|a"},
		{"`` returns", "|a\nb\nc", "G``", "|a\nb\nc"},
		{"'' returns", "  |a\nb\nc", "G''", "  |a\nb\nc"},
		{"`. last change", "|a\nb\ncd", "Gx" + "gg`.", "a\nb\n|d"},
		{"`< `> visual", "|abcdef", "lvll<Esc>0`>", "abc|def"},
		{"C-o", "|a\nb\nc", "G<C-o>", "|a\nb\nc"},
		{"C-o C-i", "|a\nb\nc", "G<C-o><C-i>", "a\nb\n|c"},
		{"C-o twice", "|a\nb\nc\nd", "2GG<C-o><C-o>", "|a\nb\nc\nd"},
		{"search jumps", "|a x\nb x", "/x<CR>n<C-o>", "a |x\nb x"},
		{":N jumps", "|a\nb\nc", ":3<CR><C-o>", "|a\nb\nc"},
		{"j is no jump", "|a\nb\nc", "j<C-o>", "a\n|b\nc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEditor(t, tt.in)
			typeKeys(t, e, tt.keys)
			if got := formatState(e); got != tt.want {
				t.Errorf("%q + %s = %q, want %q (msg %q)", tt.in, tt.keys, got, tt.want, e.Message())
			}
		})
	}
}
