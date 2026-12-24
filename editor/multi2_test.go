package editor

import "testing"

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
