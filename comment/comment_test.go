package comment

import (
	"testing"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/lang"
	"github.com/jim-ww/vii/text"
)

func run(t *testing.T, path, in, keys string) string {
	t.Helper()
	e := editor.New(editor.NewBuffer(path, text.FromBytes([]byte(in))))
	if err := e.Use(lang.Bundle(), Bundle("gc")); err != nil {
		t.Fatal(err)
	}
	ks, _ := editor.ParseKeys(keys)
	for _, k := range ks {
		e.Handle(k)
	}
	return e.Window().Buffer().Text().String()
}

func TestComment(t *testing.T) {
	for _, tt := range []struct{ path, in, keys, want string }{
		{"a.go", "func f() {\n\tx()\n}\n", "jgcc", "func f() {\n\t// x()\n}\n"},
		{"a.go", "\t// x()\n", "gcc", "\tx()\n"},
		{"a.go", "a\n\n  b\n", "gcip", "// a\n\n  b\n"},
		{"a.go", "a\n  b\n", "gcj", "// a\n//   b\n"},
		{"a.go", "// a\n  b\n", "gcj", "// // a\n//   b\n"},
		{"a.nix", "x = 1;\n", "gcc", "# x = 1;\n"},
		{"a.html", "<p>\n", "gcc", "<!-- <p> -->\n"},
		{"a.html", "<!-- <p> -->\n", "gcc", "<p>\n"},
		{"a.go", "a\nb\nc\n", "Vjgc", "// a\n// b\nc\n"},
		{"a.go", "a\nb\n", "gcc.", "a\nb\n"},
	} {
		if got := run(t, tt.path, tt.in, tt.keys); got != tt.want {
			t.Errorf("%s %q + %s = %q, want %q", tt.path, tt.in, tt.keys, got, tt.want)
		}
	}
}
