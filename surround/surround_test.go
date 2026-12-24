package surround

import (
	"testing"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

func TestSurround(t *testing.T) {
	for _, tt := range []struct{ in, keys, want string }{
		{"f(abc)", "3lds(", "fabc"},
		{"f( abc )", "4lds(", "fabc"},
		{`x "abc" y`, `4lds"`, "x abc y"},
		{"f(abc)", "3lcs([", "f[ abc ]"},
		{"f(abc)", "3lcs(]", "f[abc]"},
		{`x "a" y`, `3lcs"'`, "x 'a' y"},
		{"abc def", "veS)", "(abc) def"},
		{"abc def", "veS(", "( abc ) def"},
		{"abc def", "veS\"", "\"abc\" def"},
	} {
		e := editor.New(editor.NewBuffer("", text.FromBytes([]byte(tt.in))))
		if err := e.Use(Bundle()); err != nil {
			t.Fatal(err)
		}
		ks, _ := editor.ParseKeys(tt.keys)
		for _, k := range ks {
			e.Handle(k)
		}
		if got := e.Window().Buffer().Text().String(); got != tt.want {
			t.Errorf("%q + %s = %q, want %q", tt.in, tt.keys, got, tt.want)
		}
		if e.Mode() != e.Normal {
			t.Errorf("%q + %s: mode %s", tt.in, tt.keys, e.Mode().Name)
		}
	}
}

func TestChangeSamePairTwice(t *testing.T) {
	for _, tt := range []struct {
		in      string
		cursors []int64
		want    string
	}{
		{"(ab c)", []int64{1, 2}, "ab c"},
		{"( )", []int64{1}, " "},
		{"( a )", []int64{2}, "a"},
	} {
		e := editor.New(editor.NewBuffer("", text.FromBytes([]byte(tt.in))))
		if err := e.Use(Bundle()); err != nil {
			t.Fatal(err)
		}
		var sels []editor.Selection
		for _, c := range tt.cursors {
			sels = append(sels, editor.Cursor(c))
		}
		e.Window().SetSelections(sels, 0)
		ks, _ := editor.ParseKeys("ds(")
		for _, k := range ks {
			e.Handle(k)
		}
		if got := e.Window().Buffer().Text().String(); got != tt.want {
			t.Errorf("%q with cursors %v: %q, want %q", tt.in, tt.cursors, got, tt.want)
		}
	}
}
