package editor

import (
	"strings"
	"testing"
)

func TestSet(t *testing.T) {
	e := newEditor(t, "|a\tb")
	typeKeys(t, e, ":set nowrap so=3 tw=40<CR>")
	if e.Wrap || e.ScrollOff != 3 || e.TextWidth != 40 || e.Message() != "" {
		t.Fatalf("wrap %v so %d tw %d (%s)", e.Wrap, e.ScrollOff, e.TextWidth, e.Message())
	}
	typeKeys(t, e, ":set wrap!<CR>:set invic<CR>")
	if !e.Wrap || !e.IgnoreCase {
		t.Fatalf("wrap %v ic %v", e.Wrap, e.IgnoreCase)
	}
	typeKeys(t, e, ":set wrap? so<CR>")
	if e.Message() != "wrap scrolloff=3" {
		t.Fatalf("query: %q", e.Message())
	}
	typeKeys(t, e, ":set et sw=2<CR>")
	if b := e.Window().Buffer(); b.Indent != "  " {
		t.Fatalf("et sw=2: indent %q", b.Indent)
	}
	typeKeys(t, e, ":set noet ts=4<CR>")
	if b := e.Window().Buffer(); b.Indent != "\t" || b.TabWidth() != 4 {
		t.Fatalf("noet ts=4: indent %q tabs %d", b.Indent, b.TabWidth())
	}
	typeKeys(t, e, ":set nu<CR>")
	if _, n := lineNumbers(e); n == nil || n.Relative {
		t.Fatalf("nu: %+v", n)
	}
	typeKeys(t, e, ":set rnu<CR>")
	if _, n := lineNumbers(e); n == nil || !n.Relative {
		t.Fatalf("rnu: %+v", n)
	}
	typeKeys(t, e, ":set nonu<CR>")
	if _, n := lineNumbers(e); n == nil || !n.Relative {
		t.Fatalf("nonu keeps relative numbers: %+v", n)
	}
	typeKeys(t, e, ":set nornu<CR>")
	if _, n := lineNumbers(e); n == nil || n.Relative {
		t.Fatalf("nornu: %+v", n)
	}
	typeKeys(t, e, ":set nonu<CR>")
	if _, n := lineNumbers(e); n != nil {
		t.Fatalf("nonu: %+v", n)
	}
	e.AddLanguage(&Language{Name: "go"})
	typeKeys(t, e, ":set ft=go<CR>")
	if l := e.Window().Buffer().Language(); l == nil || l.Name != "go" {
		t.Fatalf("ft=go: %v (%s)", l, e.Message())
	}
	for _, bad := range []string{":set bogus<CR>", ":set so=x<CR>", ":set wrap=1<CR>", ":set noso<CR>", ":set ft=nope<CR>"} {
		typeKeys(t, e, bad)
		if e.Message() == "" {
			t.Errorf("%s: no error", bad)
		}
	}
}

func TestKeywordLookup(t *testing.T) {
	e := newEditor(t, "see prin|tf here\n")
	var got []string
	e.Program = func(argv []string) func() error { got = argv; return func() error { return nil } }
	typeKeys(t, e, "K")
	if in := e.TakeInteractive(); in == nil || strings.Join(got, " ") != "man printf" {
		t.Fatalf("K ran %q", got)
	}
	typeKeys(t, e, "3K")
	e.TakeInteractive()
	if strings.Join(got, " ") != "man 3 printf" {
		t.Fatalf("3K ran %q", got)
	}
	e.FS = memFS{}
	typeKeys(t, e, ":set kp=:e<CR>K")
	if e.Window().Buffer().Path != "printf" {
		t.Fatalf(":e: %q (%s)", e.Window().Buffer().Path, e.Message())
	}
}

func TestAddSetting(t *testing.T) {
	e := newEditor(t, "|a\n")
	v := "x"
	e.AddSetting(Setting{Names: []string{"thing", "th"},
		Get: func(*Context) any { return v },
		Set: func(_ *Context, s string) error { v = s; return nil },
	})
	typeKeys(t, e, ":set th=y<CR>")
	if v != "y" {
		t.Fatalf("set: %q", v)
	}
	typeKeys(t, e, ":set thing?<CR>")
	if e.Message() != "thing=y" {
		t.Fatalf("query: %q", e.Message())
	}
}
