package editor

import (
	"testing"

	"github.com/jim-ww/vii/text"
)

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

func TestWordEndBack(t *testing.T) {
	for _, tt := range []struct {
		in, keys string
		want     int64
	}{
		{"bb|}x\n", "ge", 1},
		{"foo ba|r\n", "ge", 2},
		{"foo b|ar\n", "ge", 2},
		{"a\n\n|b\n", "ge", 2},
		{"}|}a\n", "ge", 0},
		{"foo.bar b|az\n", "gE", 6},
		{"one two |three\n", "2ge", 2},
	} {
		e := newEditor(t, tt.in)
		typeKeys(t, e, tt.keys)
		if h := e.Window().Selections()[0].Head; h != tt.want {
			t.Errorf("%q %s: %d, want %d", tt.in, tt.keys, h, tt.want)
		}
	}
	e := newEditor(t, "foo b|ar\n")
	typeKeys(t, e, "dge")
	if got := e.Window().Buffer().Text().String(); got != "for\n" {
		t.Errorf("dge: %q", got)
	}
}

func TestLineStartMotions(t *testing.T) {
	e := newEditor(t, "|a\n  b\n\tc\n")
	typeKeys(t, e, "<CR>")
	if h := e.Window().Selections()[0].Head; h != 4 {
		t.Fatalf("<CR>: %d", h)
	}
	typeKeys(t, e, "+-")
	if h := e.Window().Selections()[0].Head; h != 4 {
		t.Fatalf("+-: %d", h)
	}
	typeKeys(t, e, "d+")
	if got := e.Window().Buffer().Text().String(); got != "a\n" {
		t.Fatalf("d+: %q", got)
	}
}

func TestMoreVimCommands(t *testing.T) {
	e := newEditor(t, "|ab  \n")
	typeKeys(t, e, "g_")
	if h := e.Window().Selections()[0].Head; h != 1 {
		t.Errorf("g_: %d", h)
	}
	e = newEditor(t, "|ab\ncd\n")
	typeKeys(t, e, "yygpix<Esc>")
	if got := e.Window().Buffer().Text().String(); got != "ab\nab\nxcd\n" {
		t.Errorf("yygp: %q", got)
	}
	e = newEditor(t, "|ab\n")
	typeKeys(t, e, "ylgpix<Esc>")
	if got := e.Window().Buffer().Text().String(); got != "aaxb\n" {
		t.Errorf("ylgp: %q", got)
	}
	e = newEditor(t, "|abc\nd\n")
	typeKeys(t, e, "lix<Esc>jgiy<Esc>")
	if got := e.Window().Buffer().Text().String(); got != "axybc\nd\n" {
		t.Errorf("gi: %q", got)
	}
	e = newEditor(t, "|abc\n")
	typeKeys(t, e, "vl<Esc>0gvd")
	if got := e.Window().Buffer().Text().String(); got != "c\n" {
		t.Errorf("gv: %q", got)
	}
	e = newEditor(t, "|a a\na a\n")
	typeKeys(t, e, ":s/a/b/<CR>j&")
	if got := e.Window().Buffer().Text().String(); got != "b a\nb a\n" {
		t.Errorf("&: %q", got)
	}
	typeKeys(t, e, ":s/a/c/g<CR>g&")
	if got := e.Window().Buffer().Text().String(); got != "b c\nb c\n" {
		t.Errorf("g&: %q", got)
	}
	e = newEditor(t, "|foobar foo\n")
	typeKeys(t, e, "wg#")
	if h := e.Window().Selections()[0].Head; h != 0 {
		t.Errorf("g#: %d", h)
	}
}

func TestExclusiveMotionAtLineStart(t *testing.T) {
	for _, tt := range []struct{ in, keys, want string }{
		{"|a\nb\n\nc\n", "d}", "\nc\n"},
		{"|a\nb\n\nc\n", "c}x<Esc>", "x\n\nc\n"},
		{"x |a\nb\n\nc\n", "d}", "x \n\nc\n"},
		{"|a b\nfoo\n", "d/foo<CR>", "foo\n"},
	} {
		e := newEditor(t, tt.in)
		typeKeys(t, e, tt.keys)
		if got := e.Window().Buffer().Text().String(); got != tt.want {
			t.Errorf("%q + %s = %q, want %q", tt.in, tt.keys, got, tt.want)
		}
	}
}

func TestOperatorSearchModes(t *testing.T) {
	e := newEditor(t, "|abc foo\n")
	typeKeys(t, e, "d/foo<CR>")
	if e.Mode() != e.Normal || e.Window().Buffer().Text().String() != "foo\n" {
		t.Fatalf("d/foo: mode %s, %q", e.Mode().Name, e.Window().Buffer().Text().String())
	}
	e = newEditor(t, "|abc foo\n")
	typeKeys(t, e, "c/foo<CR>x<Esc>")
	if got := e.Window().Buffer().Text().String(); got != "xfoo\n" || e.Mode() != e.Normal {
		t.Fatalf("c/foo: mode %s, %q", e.Mode().Name, got)
	}
	e = newEditor(t, "|abc foo\n")
	typeKeys(t, e, "d/foo<Esc>")
	if e.Mode() != e.Normal || e.Window().Buffer().Text().String() != "abc foo\n" {
		t.Fatalf("d/ cancelled: mode %s, %q", e.Mode().Name, e.Window().Buffer().Text().String())
	}
}

func TestBackspaceMotion(t *testing.T) {
	e := newEditor(t, "ab\n|cd\n")
	typeKeys(t, e, "<BS>")
	if h := e.Window().Selections()[0].Head; h != 1 {
		t.Fatalf("<BS> at a line start: %d", h)
	}
}

func TestHugeCounts(t *testing.T) {
	for _, k := range []string{"yl99999999999p", "99999999999ix<Esc>"} {
		e := newEditor(t, "|ab\n")
		typeKeys(t, e, k)
		if n := e.Window().Buffer().Text().Size(); n > 1<<20 {
			t.Errorf("%s built %d bytes", k, n)
		}
	}
}

func TestReplaceOnType(t *testing.T) {
	e := newEditor(t, "|f(arg)\n")
	typeKeys(t, e, "f(a")
	e.Context().ReplaceOnType(Range{Start: 2, End: 5})
	typeKeys(t, e, "xy<Esc>")
	if got := e.Window().Buffer().Text().String(); got != "f(xy)\n" {
		t.Fatalf("type over: %q", got)
	}
	typeKeys(t, e, "u")
	if got := e.Window().Buffer().Text().String(); got != "f(arg)\n" {
		t.Fatalf("undo: %q", got)
	}
	typeKeys(t, e, "0f(a")
	e.Context().ReplaceOnType(Range{Start: 2, End: 5})
	typeKeys(t, e, "<Right>z<Esc>")
	if got := e.Window().Buffer().Text().String(); got != "f(azrg)\n" {
		t.Fatalf("moving cancels: %q", got)
	}
}

func TestJoinOverEmptyLines(t *testing.T) {
	for _, tt := range []struct{ in, keys, want string }{
		{"|a\n\nb\n", "3J", "a b\n"},
		{"|a\n\nb\n", "J", "a\nb\n"},
		{"|\n\nb\n", "3J", "b\n"},
		{"|a \n\n  b\n", "3J", "a  b\n"},
	} {
		e := newEditor(t, tt.in)
		typeKeys(t, e, tt.keys)
		if got := e.Window().Buffer().Text().String(); got != tt.want {
			t.Errorf("%q %s: %q, want %q", tt.in, tt.keys, got, tt.want)
		}
	}
}

func TestLiteralAndArgumentKeys(t *testing.T) {
	for _, tt := range []struct{ in, keys, want string }{
		{"|ab\n", "i<C-v><Tab><Esc>", "\tab\n"},
		{"|ab\n", "i<C-v><C-a><Esc>", "\x01ab\n"},
		{"|ab\n", "r<Tab>", "\tb\n"},
		{"|a\tb\n", "f<Tab>x", "ab\n"},
	} {
		e := newEditor(t, tt.in)
		e.Indent = "    "
		typeKeys(t, e, tt.keys)
		if got := e.Window().Buffer().Text().String(); got != tt.want {
			t.Errorf("%q %s: %q, want %q", tt.in, tt.keys, got, tt.want)
		}
	}
}

// TestCursorOnLastMultibyteChar checks motions to the end of a text that
// ends in a multibyte character without a final newline leave the
// cursor on that character, not inside it.
func TestCursorOnLastMultibyteChar(t *testing.T) {
	for _, keys := range []string{"ww", "ee", "$", "G$", "9l", "vww"} {
		e := newEditor(t, "|ab 日本")
		typeKeys(t, e, keys)
		if h := e.Window().Selections()[0].Head; h != 6 {
			t.Errorf("%s: cursor at %d, want 6 (on 本)", keys, h)
		}
		typeKeys(t, e, "<Esc>x")
		if got := e.Window().Buffer().Text().String(); got != "ab 日" {
			t.Errorf("%s then x: %q", keys, got)
		}
	}
}

// TestDotWithinRepeat checks a . among the repeated keys (a change whose
// first command fails on replay) doesn't repeat again.
func TestDotWithinRepeat(t *testing.T) {
	e := newEditor(t, "|abc\n")
	e.dot = []Input{Key{Code: KeyRune, Rune: '.'}}
	typeKeys(t, e, ".")
	if got := e.Window().Buffer().Text().String(); got != "abc\n" {
		t.Fatalf("%q", got)
	}
}

// TestReplaceManyBadChanges checks invalid and overlapping changes are
// dropped instead of corrupting the text.
func TestReplaceManyBadChanges(t *testing.T) {
	b := NewBuffer("x", text.FromBytes([]byte("abcdef")))
	b.ReplaceMany([]Change{
		{Off: 4, Del: 1, Ins: []byte("E")},
		{Off: 0, Del: 2, Ins: []byte("AB")},
		{Off: 1, Del: 2, Ins: []byte("overlap")},
		{Off: 5, Del: 9, Ins: []byte("past end")},
		{Off: 3, Del: -1, Ins: []byte("negative")},
	})
	if got := b.Text().String(); got != "ABcdEf" {
		t.Fatalf("%q", got)
	}
}
