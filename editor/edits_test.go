package editor

import "testing"

func TestSmallEdits(t *testing.T) {
	tests := []struct {
		name, in, keys, want string
	}{
		{"r", "|abc", "rx", "|xbc"},
		{"3r", "|abcd", "3rx", "xx|xd"},
		{"r too few", "|ab", "3rx", "|ab"},
		{"r unicode", "|日b", "rx", "|xb"},
		{"~", "|aBc", "~", "A|Bc"},
		{"5~ at end", "a|bc", "5~", "aB|C"},
		{"gUiw", "f|oo bar", "gUiw", "|FOO bar"},
		{"guu", "|AB\nC", "guu", "|ab\nC"},
		{"g~~", "|aB\nc", "g~~", "|Ab\nc"},
		{">>", "|a\nb", ">>", "\t|a\nb"},
		{">j", "|a\nb", ">j", "\t|a\n\tb"},
		{">> empty line", "|\na", ">>", "|\na"},
		{"<<", "\t|a", "<<", "|a"},
		{"<< spaces", "    |a", "<<", "|a"},
		{"3>>", "|a\nb\nc\nd", "3>>", "\t|a\n\tb\n\tc\nd"},
		{">ip", "a\n|b\n\nc", ">ip", "\t|a\n\tb\n\nc"},
		{"J", "|a\n  b", "J", "a| b"},
		{"J trailing blanks", "|a  \nb", "J", "a  |b"},
		{"J final newline", "|ab\n", "J", "|ab\n"},
		{"J blank next", "|a\t\n\nb", "J", "a|\t\nb"},
		{"gJ", "|a\n  b", "gJ", "a|  b"},
		{"J empty line", "|a\n\nb", "J", "|a\nb"},
		{"3J", "|a\nb\nc", "3J", "a b| c"},
		{"J last line", "a\n|b", "J", "a\n|b"},
		{"J paren", "|f(\n)", "J", "f(|)"},
		{"s", "|abc", "sx<Esc>", "|xbc"},
		{"S", "  a|b\nc", "Sx<Esc>", "  |x\nc"},
		{">> repeat", "|a", ">>.", "\t\t|a"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEditor(t, tt.in)
			typeKeys(t, e, tt.keys)
			if got := formatState(e); got != tt.want {
				t.Errorf("%q + %s = %q, want %q", tt.in, tt.keys, got, tt.want)
			}
		})
	}
}

func TestCountedLinesOnLastLine(t *testing.T) {
	e := newEditor(t, "a\n|b\n")
	typeKeys(t, e, "2dd")
	if got := e.Window().Buffer().Text().String(); got != "a\nb\n" {
		t.Fatalf("2dd on the last line: %q", got)
	}
	e = newEditor(t, "|a\nb\n")
	typeKeys(t, e, "5dd")
	if got := e.Window().Buffer().Text().String(); got != "" {
		t.Fatalf("5dd with two lines: %q", got)
	}
}

func TestDeleteWordEmptyLine(t *testing.T) {
	e := newEditor(t, "|\n\na\n")
	typeKeys(t, e, "dw")
	if got := e.Window().Buffer().Text().String(); got != "\na\n" {
		t.Fatalf("dw on an empty line: %q", got)
	}
}

func TestPutLinesIntoEmptyBuffer(t *testing.T) {
	e := newEditor(t, "|one\n")
	typeKeys(t, e, "ddp")
	if got := e.Window().Buffer().Text().String(); got != "one\n" {
		t.Fatalf("ddp on the only line: %q", got)
	}
}

func TestChangeOnEmptyLine(t *testing.T) {
	for _, keys := range []string{"sx<Esc>", "clx<Esc>", "Cx<Esc>", "cwx<Esc>"} {
		e := newEditor(t, "|\nb\n")
		typeKeys(t, e, keys)
		if got := e.Window().Buffer().Text().String(); got != "x\nb\n" {
			t.Errorf("%s on an empty line: %q", keys, got)
		}
	}
}
