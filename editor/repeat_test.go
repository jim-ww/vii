package editor

import "testing"

func TestDotRepeat(t *testing.T) {
	tests := []struct {
		name, in, keys, want string
	}{
		{"x.", "|abcd", "x.", "|cd"},
		{"dw.", "|a b c d", "dw.", "|c d"},
		{"count replaces", "|abcdef", "x3.", "|ef"},
		{"original count", "|abcdef", "2x.", "|ef"},
		{"operator count", "|a b c d e", "d2w.", "|e"},
		{"insert session", "|a\nb", "Ax<Esc>j.", "ax\nb|x"},
		{"ciw", "|foo bar", "ciwX<Esc>w.", "X |X"},
		{"o", "|a", "ob<Esc>.", "a\nb\n|b"},
		{"motions not repeated", "|abc", "xl.", "|b"},
		{"undo not repeated", "|abc", "xu.", "|bc"},
		{"yank not repeated", "|abc", "xyl.", "|c"},
		{"register", "|ab", `"ax.` + `"ap`, "|b"},
		{"put", "|a", "ylp.", "aa|a"},
		{"multi cursor", "|ab |cd", "x.", "| "},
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

func TestMacros(t *testing.T) {
	e := newEditor(t, "|a1\na2\na3\na4")
	typeKeys(t, e, "qqI-<Esc>jq")
	if e.Recording() != 0 {
		t.Fatal("still recording")
	}
	if r, _ := e.Registers.Get('q'); string(r.Joined()) != "I-<Esc>j" {
		t.Fatalf("register q = %q", r.Joined())
	}
	typeKeys(t, e, "2@q")
	if got := formatState(e); got != "-a1\n-a2\n-a3\n|a4" {
		t.Fatalf("after 2@q: %q", got)
	}
	// @@ repeats; j fails on the last line and stops the macro.
	typeKeys(t, e, "@@@@")
	if got := formatState(e); got != "-a1\n-a2\n-a3\n|--a4" {
		t.Fatalf("after @@@@: %q", got)
	}
}

func TestMacroRecursion(t *testing.T) {
	e := newEditor(t, "|abc")
	e.Registers.Set('a', Register{Values: [][]byte{[]byte("x@a")}})
	typeKeys(t, e, "@a")
	if got := formatState(e); got != "|" {
		t.Fatalf("got %q", got)
	}
}

func TestMacroAppend(t *testing.T) {
	e := newEditor(t, "|abcd")
	typeKeys(t, e, "qaxqqAxq")
	if r, _ := e.Registers.Get('a'); string(r.Joined()) != "xx" {
		t.Fatalf("register a = %q", r.Joined())
	}
}

func TestRepeatCommandLine(t *testing.T) {
	e := newEditor(t, "|a\nb\nc\nd")
	typeKeys(t, e, ":d<CR>@:")
	if got := formatState(e); got != "|c\nd" {
		t.Fatalf("after :d @: = %q", got)
	}
	typeKeys(t, e, "@@")
	if got := formatState(e); got != "|d" {
		t.Fatalf("after @@ = %q", got)
	}
}

func TestRepeatCommandLineRecursion(t *testing.T) {
	e := newEditor(t, "|a")
	typeKeys(t, e, ":norm @:<CR>")
	if e.Message() != "macro recursion too deep" {
		t.Fatalf("message %q", e.Message())
	}
}

func TestRepeatCommandLineRecursionOnLines(t *testing.T) {
	e := newEditor(t, "|a\nb\nc\nd\ne\nf")
	typeKeys(t, e, ":%norm @:<CR>")
	if e.Message() != "macro recursion too deep" {
		t.Fatalf("message %q", e.Message())
	}
	typeKeys(t, e, "x")
	if got := formatState(e); got != "|\nb\nc\nd\ne\nf" {
		t.Fatalf("after x: %q", got)
	}
}
