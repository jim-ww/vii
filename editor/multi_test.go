package editor

import "testing"

func TestMultipleSelections(t *testing.T) {
	tests := []struct {
		name, in, keys, want string
	}{
		{"C-n word", "|foo bar foo foo", "<C-n>c-<Esc>", "|- bar foo foo"},
		{"C-n next", "|foo bar foo foo", "<C-n><C-n>c-<Esc>", "|- bar |- foo"},
		{"C-n all", "|foo bar foo foo", "<C-n><C-n><C-n>c-<Esc>", "|- bar |- |-"},
		{"C-n wraps", "foo bar |foo", "<C-n><C-n>d", "| bar| "},
		{"C-x skip", "|foo foo foo", "<C-n><C-n><C-x>d", "| foo| "},
		{"C-p remove", "|foo foo foo", "<C-n><C-n><C-n><C-p>d", "| | foo"},
		{"C-j", "|ab\ncd\nef", "<C-j><C-j>x", "|b\n|d\n|f"},
		{"C-k", "ab\n|cd", "<C-k>ix<Esc>", "|xab\n|xcd"},
		{"C-j keeps column", "a|bc\nd\nefg", "<C-j><C-j>x", "a|c\n|\ne|g"},
		{"esc keeps primary", "|ab\ncd", "<C-j><Esc>x", "ab\n|d"},
		{"x select", "|foo bar foo", ":x/foo/<CR>c-<Esc>", "|- bar |-"},
		{"x change", "|foo bar foo", ":x/foo/c/baz/<CR>", "|baz bar |baz"},
		{"x delete", "|a1b22c", `:x/\d+/d<CR>`, "a|b|c"},
		{"x insert append", "|a b", `:x/\w/i/(/<CR>`, "|(a |(b"},
		{"x append", "|a b", `:x/\w/a/)/<CR>`, "a|) b|)"},
		{"y between", "|a,b,c", ":y/,/c/x/<CR>", "|x,|x,|x"},
		{"x then x", "|ab ab\nab", ":x/ab ab/x/b/c/X/<CR>", "a|X a|X\nab"},
		{"x g filter", "|foo1 bar foo2", `:x/\w+/g/foo/c/F/<CR>`, "|F bar |F"},
		{"x v filter", "|foo1 bar foo2", `:x/\w+/v/foo/c/B/<CR>`, "foo1 |B foo2"},
		{"g deletes lines", "|a\nxb\nc\nxd", ":g/x/d<CR>", "a\n|c"},
		{"v deletes lines", "|a\nxb\nc", ":v/x/d<CR>", "|xb"},
		{"g! deletes other lines", "|a\nxb\nc", ":g!/x/d<CR>", "|xb"},
		{"x in visual", "|ab ab ab", "vee:x/b/c/X/<CR>", "a|X a|X ab"},
		{"x range", "|a\na\na", ":2,3x/a/c/b/<CR>", "a\n|b\n|b"},
		{"x newline escape", "|a,b", `:x/,/c/\n/<CR>`, "|a\nb"},
		{":x still exits", "|a", ":x<CR>", "|a"},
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

func TestStructuralSelectsInVisual(t *testing.T) {
	e := newEditor(t, "|foo bar foo")
	typeKeys(t, e, ":x/foo/<CR>")
	if e.Mode() != e.Visual || len(e.Window().Selections()) != 2 {
		t.Fatalf("mode %s, %d selections", e.Mode().Name, len(e.Window().Selections()))
	}
	typeKeys(t, e, ":x/zzz/<CR>")
	if e.Message() != "no matches" || len(e.Window().Selections()) != 2 {
		t.Fatalf("no-match: msg %q, %d selections", e.Message(), len(e.Window().Selections()))
	}
}

func TestMulti2(t *testing.T) {
	tests := []struct{ in, keys, want string }{
		{"|a=1\nbbb=2\ncc=3", ":x/=/<CR><Tab>", "a  =1\nbbb=2\ncc =3"},
		{"|a 1\nb 22\nc 333", ":x/\\d+/<CR><S-Tab>", "a   1\nb  22\nc 333"},
		{"|x1 x2 x3", ":x/x\\d/<CR>g+", "x3 x1 x2"},
		{"|x1 x2 x3", ":x/x\\d/<CR>g-", "x2 x3 x1"},
		{"|a bb ccc", ":x/\\w+/<CR>g+", "ccc a bb"},
		{"|a bb ccc", ":x/\\w+/<CR>2g+", "bb ccc a"},
	}
	for _, tt := range tests {
		t.Run(tt.keys, func(t *testing.T) {
			e := newEditor(t, tt.in)
			typeKeys(t, e, tt.keys)
			if got := e.Window().Buffer().Text().String(); got != tt.want {
				t.Errorf("%q + %s = %q, want %q (%s)", tt.in, tt.keys, got, tt.want, e.Message())
			}
		})
	}
	e := newEditor(t, "|ab cd ef")
	typeKeys(t, e, ":x/\\w+/<CR>g)")
	if p := e.Window().Primary(); p != 1 {
		t.Fatalf("g): primary %d", p)
	}
	typeKeys(t, e, "g(g(")
	if p := e.Window().Primary(); p != 2 {
		t.Fatalf("g(g(: primary %d", p)
	}
}
