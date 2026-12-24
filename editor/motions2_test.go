package editor

import (
	"strings"
	"testing"
)

func TestMotions2(t *testing.T) {
	tests := []struct{ in, keys, want string }{
		{"|abcdef", "4|", "abc|def"},
		{"|a\tb", "9|", "a\t|b"},
		{"|abcdef", "3go", "ab|cdef"},
		{"|}日本abc", "3go", "}|日本abc"},
		{"|a\nb\nc\nd", "50%", "a\n|b\nc\nd"},
		{"|a\nb\nc\nd", "100%", "a\nb\nc\n|d"},
		{"|(a)", "%", "(a|)"},
		{"|abcdefgh", "gM", "abcd|efgh"},
		{"a\nfunc f() {\nx\n}\n|y", "[[", "a\n|func f() {\nx\n}\ny"},
		{"|a\nfunc f() {\nx\n}\ny", "]]", "a\n|func f() {\nx\n}\ny"},
		{"|a\nfunc f() {\nx\n}\ny", "][", "a\nfunc f() {\nx\n|}\ny"},
		{"|a\n  if x {\nb", "]]", "a\n  if x {\n|b"},
		{"f(a, (b), |c)", "[(", "f|(a, (b), c)"},
		{"f(a, |(b), c)", "])", "f(a, (b|), c)"},
		{"{ a { b } |c }", "[{", "|{ a { b } c }"},
		{"{ |a { b } c }", "]}", "{ a { b } c |}"},
		{"{ |a { b } c }", "d]}", "{ |}"},
		{"class A {\n f() {\n  x\n }\n g() {\n  |y\n }\n}", "[m", "class A {\n f() {\n  x\n }\n g() |{\n  y\n }\n}"},
		{"class A {\n f() {\n  x\n }\n g() {\n  |y\n }\n}", "2[m", "class A {\n f() |{\n  x\n }\n g() {\n  y\n }\n}"},
		{"class A {\n f() {\n  |x\n }\n g() {\n  y\n }\n}", "]m", "class A {\n f() {\n  x\n }\n g() |{\n  y\n }\n}"},
		{"class A {\n f() {\n  x\n }\n g() {\n  |y\n }\n}", "]m", "class A {\n f() {\n  x\n }\n g() {\n  y\n }\n|}"},
		{"class A {\n f() {\n  x\n }\n g() {\n  |y\n }\n}", "[M", "class A {\n f() {\n  x\n |}\n g() {\n  y\n }\n}"},
		{"class A {\n f() {\n  x\n }\n g() {\n  |y\n }\n}", "]M", "class A {\n f() {\n  x\n }\n g() {\n  y\n |}\n}"},
		{"|a\nfunc f() {\n}\n", "]m", "a\nfunc f() |{\n}\n"},
	}
	for _, tt := range tests {
		t.Run(tt.in+" "+tt.keys, func(t *testing.T) {
			e := newEditor(t, tt.in)
			typeKeys(t, e, tt.keys)
			if got := formatState(e); got != tt.want {
				t.Errorf("%q + %s = %q, want %q", tt.in, tt.keys, got, tt.want)
			}
		})
	}
}

func TestHorizontalScroll(t *testing.T) {
	e := newEditor(t, "|"+strings.Repeat("abcdefghij", 5))
	e.Wrap, e.Gutter = false, nil
	render(e, 10, 4)
	typeKeys(t, e, "5zl")
	render(e, 10, 4)
	if w := e.Window(); w.left != 5 || cursorCol(e) != 5 {
		t.Fatalf("5zl: left %d cursor %d", w.left, cursorCol(e))
	}
	typeKeys(t, e, "zh")
	render(e, 10, 4)
	if w := e.Window(); w.left != 4 || cursorCol(e) != 5 {
		t.Fatalf("zh: left %d cursor %d", w.left, cursorCol(e))
	}
	typeKeys(t, e, "20lzs")
	render(e, 10, 4)
	if w := e.Window(); w.left != 25 {
		t.Fatalf("zs: left %d", w.left)
	}
	typeKeys(t, e, "ze")
	render(e, 10, 4)
	if w := e.Window(); w.left != 16 {
		t.Fatalf("ze: left %d", w.left)
	}
	typeKeys(t, e, "zH")
	render(e, 10, 4)
	if w := e.Window(); w.left != 11 || cursorCol(e) != 20 {
		t.Fatalf("zH: left %d cursor %d", w.left, cursorCol(e))
	}
}

func cursorCol(e *Editor) int64 {
	t := e.Window().Buffer().Text()
	h := e.Window().Selections()[0].Head
	return h - lineStart(t, h)
}
