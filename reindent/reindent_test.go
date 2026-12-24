package reindent_test

import (
	"strings"
	"testing"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/internal/vitest"
	"github.com/jim-ww/vii/lang"
	"github.com/jim-ww/vii/reindent"
)

func TestBraceIndent(t *testing.T) {
	goIndent := reindent.BraceIndent{Comment: "//", Dedent: []string{"case ", "default:"}}
	tests := []struct {
		name          string
		bi            reindent.BraceIndent
		before, lines string
		want          string
	}{
		{"block", goIndent, "", "func f() {\nx := 1\nif x {\ny()\n}\n}", "func f() {\n\tx := 1\n\tif x {\n\t\ty()\n\t}\n}"},
		{"context", goIndent, "func f() {\n\tif x {", "y()\n}", "\t\ty()\n\t}"},
		{"after closer", goIndent, "\t\t}", "y()", "\t\ty()"},
		{"switch", goIndent, "", "switch x {\ncase 1:\ny()\ndefault:\nz()\n}", "switch x {\ncase 1:\n\ty()\ndefault:\n\tz()\n}"},
		{"strings", goIndent, "", "s := \"{\"\nx", "s := \"{\"\nx"},
		{"comments", goIndent, "", "x // {\ny", "x // {\ny"},
		{"blank lines", goIndent, "", "{\n  \n}", "{\n\n}"},
		{"call", reindent.BraceIndent{Comment: "//"}, "", "f(a,\nb)\nc", "f(a,\n\tb)\nc"},
		{"leading closers", reindent.BraceIndent{}, "", "{[\nx\n]}\ny", "{[\n\t\tx\n]}\ny"},
	}
	for _, tt := range tests {
		var before []string
		if tt.before != "" {
			before = strings.Split(tt.before, "\n")
		}
		got := strings.Join(tt.bi.Reindent(before, strings.Split(tt.lines, "\n"), "\t", 4), "\n")
		if got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

func state(e *editor.Editor) string {
	w := e.Window()
	s := w.Buffer().Text().String()
	h := w.Selections()[w.Primary()].Head
	return s[:h] + "|" + s[h:]
}

func TestOperator(t *testing.T) {
	files := map[string]string{"f.go": "func f() {\nx()\n    if y {\nz()\n}\n}\n", "a.txt": "a\n  b"}
	e := vitest.Open(t, files, "f.go", lang.Bundle(), reindent.Bundle())
	e.Window().Buffer().Indent = "\t"
	vitest.Keys(t, e, "=G")
	if got := state(e); got != "|func f() {\n\tx()\n\tif y {\n\t\tz()\n\t}\n}\n" {
		t.Fatalf("=G: %q", got)
	}
	vitest.Keys(t, e, "jI  <Esc>==")
	if got := state(e); got != "func f() {\n\t|x()\n\tif y {\n\t\tz()\n\t}\n}\n" {
		t.Fatalf("==: %q", got)
	}
	vitest.Keys(t, e, ":e a.txt<CR>=j")
	if e.Message() != "no indentation rules for this file" || state(e) != "|a\n  b" {
		t.Fatalf("no rules: %q %q", state(e), e.Message())
	}
}
