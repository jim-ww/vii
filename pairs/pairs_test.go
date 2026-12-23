package pairs

import (
	"testing"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

func TestPairs(t *testing.T) {
	for _, tt := range []struct{ in, keys, want string }{
		{"", "iif (x<Esc>", "if (x)"},
		{"", "if()<Esc>", "f()"},
		{"", "i\"ab\"<Esc>", "\"ab\""},
		{"", "idon't<Esc>", "don't"},
		{"", "i(<BS><Esc>", ""},
		{"", "i[[]]<Esc>", "[[]]"},
		{"x", "i(<Esc>", "(x"},
		{"", "ifunc f() {<CR>x<Esc>", "func f() {\n\tx\n}"},
		{"\tif a {", "A<CR>b<Esc>", "\tif a {\n\tb"},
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
	}
}
