package editor

import (
	"errors"
	"testing"
)

func TestYankPut(t *testing.T) {
	tests := []struct {
		name, in, keys, want string
	}{
		{"yw P", "|foo bar", "ywP", "foo| foo bar"},
		{"yw p", "|foo bar", "yw$p", "foo barfoo| "},
		{"yy p", "|a\nb\n", "yyp", "a\n|a\nb\n"},
		{"yy P", "a\n|b\n", "yyP", "a\n|b\nb\n"},
		{"Y p indent", "|  a\nb", "Yjp", "  a\nb\n  |a"},
		{"yy p last line no newline", "a\n|b", "yyp", "a\nb\n|b"},
		{"2yy", "|a\nb\nc\n", "2yyGp", "a\nb\nc\n|a\nb\n"},
		{"yj keeps cursor", "|a\nb\n", "yj", "|a\nb\n"},
		{"yk moves up", "a\n|b\n", "yk", "|a\nb\n"},
		{"yiw", "foo b|ar", "yiw0P", "ba|rfoo bar"},
		{"count p", "|a", "yl3p", "aaa|a"},
		{"dd p", "|a\nb\nc\n", "ddp", "b\n|a\nc\n"},
		{"x goes to small delete register", "|ab", "yl" + "x" + "p", "b|a"},
		{"small delete register", "|ab", "x" + `"-p`, "b|a"},
		{"named register", "|ab", `"ayl` + "x" + `"ap`, "b|a"},
		{"append register", "|ab", `"ayl` + "l" + `"Ayl` + `$"ap`, "aba|b"},
		{"black hole", "|ab", "yl" + `"_x` + "p", "b|a"},
		{"0 register keeps yank", "|ab", "yl" + "dd" + `"0p`, "|a"},
		{"empty register", "|a", `"bp`, "|a"},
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

type fakeClipboard struct {
	data []byte
	err  error
}

func (c *fakeClipboard) Read() ([]byte, error) { return c.data, c.err }
func (c *fakeClipboard) Write(b []byte) error {
	if c.err != nil {
		return c.err
	}
	c.data = append([]byte(nil), b...)
	return nil
}

func TestClipboard(t *testing.T) {
	clip := &fakeClipboard{}
	e := newEditor(t, "|a\nb\n")
	e.Registers.Clipboard = clip
	typeKeys(t, e, "yy")
	if string(clip.data) != "a\n" {
		t.Fatalf("clipboard %q", clip.data)
	}
	// Read back unchanged: still linewise.
	typeKeys(t, e, "jp")
	if got := formatState(e); got != "a\nb\n|a\n" {
		t.Fatalf("after p: %q", got)
	}
	// Copied elsewhere: charwise unless it ends with a newline.
	clip.data = []byte("xy")
	typeKeys(t, e, "ggP")
	if got := formatState(e); got != "x|ya\nb\na\n" {
		t.Fatalf("external paste: %q", got)
	}
	// Small deletes don't touch the clipboard.
	typeKeys(t, e, "x")
	if string(clip.data) != "xy" {
		t.Fatalf("x replaced clipboard: %q", clip.data)
	}
	clip.err = errors.New("no display")
	typeKeys(t, e, "u") // back to before the external paste
	typeKeys(t, e, "yy")
	if e.Message() != "clipboard: no display" {
		t.Fatalf("message %q", e.Message())
	}
	// The yank is kept even though the clipboard failed.
	before := e.Window().Buffer().Text().String()
	typeKeys(t, e, "p")
	if got := e.Window().Buffer().Text().String(); got == before {
		t.Fatalf("put after a failed clipboard write did nothing: %q", got)
	}
}

func TestMultiCursorRegister(t *testing.T) {
	e := newEditor(t, "|ab |cd")
	typeKeys(t, e, "yl$p")
	// Two cursors yanked a and c; $ merges them into one cursor at the
	// end, which gets both values joined.
	if got := formatState(e); got != "ab cda\n|c" {
		t.Fatalf("got %q", got)
	}
	e = newEditor(t, "|ab |cd")
	typeKeys(t, e, "ylp")
	if got := formatState(e); got != "a|ab c|cd" {
		t.Fatalf("distributed: %q", got)
	}
}

func TestUnnamedFollowsLastStore(t *testing.T) {
	e := newEditor(t, "|ab\n")
	typeKeys(t, e, "xp")
	if got := e.Window().Buffer().Text().String(); got != "ba\n" {
		t.Fatalf("xp: %q", got)
	}
	e = newEditor(t, "|one\ntwo\n")
	typeKeys(t, e, "\"ayyjp")
	if got := e.Window().Buffer().Text().String(); got != "one\ntwo\none\n" {
		t.Fatalf("\"ayy then p: %q", got)
	}
}

type fakeClip struct{ data []byte }

func (f *fakeClip) Read() ([]byte, error) { return f.data, nil }
func (f *fakeClip) Write(b []byte) error  { f.data = append([]byte(nil), b...); return nil }

func TestSmallDeleteKeepsClipboard(t *testing.T) {
	e := newEditor(t, "|ab\ncd\n")
	clip := &fakeClip{}
	e.Registers.Clipboard = clip
	typeKeys(t, e, "yyx")
	if string(clip.data) != "ab\n" {
		t.Fatalf("small delete overwrote the clipboard: %q", clip.data)
	}
	typeKeys(t, e, "p")
	if got := e.Window().Buffer().Text().String(); got != "ba\ncd\n" {
		t.Fatalf("p after x: %q", got)
	}
	clip.data = []byte("Z")
	typeKeys(t, e, "p")
	if got := e.Window().Buffer().Text().String(); got != "baZ\ncd\n" {
		t.Fatalf("p after an outside copy: %q", got)
	}
}

func TestClipboardRegisters(t *testing.T) {
	clip := &fakeClip{}
	e := newEditor(t, "|foo bar")
	e.Registers.Clipboard = clip
	typeKeys(t, e, `"+yiw`)
	if string(clip.data) != "foo" {
		t.Fatalf(`"+yiw: clipboard %q`, clip.data)
	}
	clip.data = []byte("X")
	typeKeys(t, e, `$"*p`)
	if got := e.Window().Buffer().Text().String(); got != "foo barX" {
		t.Fatalf(`"*p: %q`, got)
	}
	typeKeys(t, e, `"+dd`)
	if string(clip.data) != "foo barX\n" {
		t.Fatalf(`"+dd: clipboard %q`, clip.data)
	}
	typeKeys(t, e, `p`)
	if got := e.Window().Buffer().Text().String(); got != "foo barX\n" {
		t.Fatalf("p after \"+dd: %q", got)
	}
}

func TestClipboardRegistersWithoutClipboard(t *testing.T) {
	e := newEditor(t, "|foo bar")
	typeKeys(t, e, `"+yiw$"*p`)
	if got := e.Window().Buffer().Text().String(); got != "foo barfoo" {
		t.Fatalf("%q", got)
	}
}

func TestNumberedRegisters(t *testing.T) {
	e := newEditor(t, "|a\nb\nc\nd\ne")
	typeKeys(t, e, "dddddd")
	for reg, want := range map[rune]string{'1': "c\n", '2': "b\n", '3': "a\n"} {
		if r, _ := e.Registers.Get(reg); string(r.Joined()) != want {
			t.Errorf(`"%c = %q, want %q`, reg, r.Joined(), want)
		}
	}
	// Small deletes, yanks and named registers leave them.
	typeKeys(t, e, `xyy"add`)
	if r, _ := e.Registers.Get('1'); string(r.Joined()) != "c\n" {
		t.Errorf(`"1 after x, yy, "add = %q`, r.Joined())
	}
	// "1p. puts "1 then "2 then "3.
	e = newEditor(t, "|a\nb\nc\nx")
	typeKeys(t, e, `dddddd"1p..`)
	if got := e.Window().Buffer().Text().String(); got != "x\nc\nb\na" {
		t.Errorf(`"1p..: %q`, got)
	}
	// A change spanning lines goes to "1 too.
	e = newEditor(t, "|a b\nc d")
	typeKeys(t, e, "wd/d<CR>")
	if r, _ := e.Registers.Get('1'); string(r.Joined()) != "b\nc " {
		t.Errorf(`"1 after cj: %q`, r.Joined())
	}
}
