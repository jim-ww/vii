package editor

import (
	"strings"
	"testing"
)

func TestBraceIndent(t *testing.T) {
	goIndent := BraceIndent{Comment: "//", Dedent: []string{"case ", "default:"}}
	tests := []struct {
		name          string
		bi            BraceIndent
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
		{"call", BraceIndent{Comment: "//"}, "", "f(a,\nb)\nc", "f(a,\n\tb)\nc"},
		{"leading closers", BraceIndent{}, "", "{[\nx\n]}\ny", "{[\n\t\tx\n]}\ny"},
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

func TestReindentOperator(t *testing.T) {
	e := newEditor(t, "|func f() {\nx()\n    if y {\nz()\n}\n}\n")
	e.Window().Buffer().lang = &Language{Name: "go", Reindent: BraceIndent{Comment: "//"}}
	e.Window().Buffer().Indent = "\t"
	typeKeys(t, e, "=G")
	if got := formatState(e); got != "|func f() {\n\tx()\n\tif y {\n\t\tz()\n\t}\n}\n" {
		t.Fatalf("=G: %q", got)
	}
	typeKeys(t, e, "jI  <Esc>==")
	if got := formatState(e); got != "func f() {\n\t|x()\n\tif y {\n\t\tz()\n\t}\n}\n" {
		t.Fatalf("==: %q", got)
	}
	e = newEditor(t, "|a\n  b")
	typeKeys(t, e, "=j")
	if e.Message() != "no indentation rules for this file" || formatState(e) != "|a\n  b" {
		t.Fatalf("no rules: %q %q", formatState(e), e.Message())
	}
}
