package editor

import "testing"

func TestDisplayMotions(t *testing.T) {
	// An 8-column text area: "aaaa bbbb cccc" wraps at words into
	// three rows.
	tests := []struct{ in, keys, want string }{
		{"|aaaa bbbb cccc\nx", "gj", "aaaa |bbbb cccc\nx"},
		{"a|aaa bbbb cccc\nx", "gjgj", "aaaa bbbb c|ccc\nx"},
		{"aaaa bbbb |cccc\nx", "gj", "aaaa bbbb cccc\n|x"},
		{"aaaa bbbb |cccc\nx", "gkgk", "|aaaa bbbb cccc\nx"},
		{"x\naaaa bbbb |cccc", "3gk", "|x\naaaa bbbb cccc"},
		{"|x\naaaa bbbb cccc", "2gj", "x\naaaa |bbbb cccc"},
		{"|aaaa bbbb cccc\nx", "dgj", "|bbbb cccc\nx"},
		{"|x", "gj", "|x"},
	}
	for _, tt := range tests {
		t.Run(tt.in+" "+tt.keys, func(t *testing.T) {
			e := newEditor(t, tt.in)
			e.Gutter = nil
			render(e, 8, 10)
			typeKeys(t, e, tt.keys)
			if got := formatState(e); got != tt.want {
				t.Errorf("%q + %s = %q, want %q", tt.in, tt.keys, got, tt.want)
			}
		})
	}
	e := newEditor(t, "|aaaa bbbb cccc\nx")
	e.Wrap = false
	render(e, 10, 10)
	typeKeys(t, e, "gj")
	if got := formatState(e); got != "aaaa bbbb cccc\n|x" {
		t.Errorf("unwrapped gj: %q", got)
	}
}
