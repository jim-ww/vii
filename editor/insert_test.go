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
