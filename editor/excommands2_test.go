package editor

import (
	"strings"
	"testing"
)

func TestUndoCommands(t *testing.T) {
	e := newEditor(t, "|abc")
	typeKeys(t, e, "xxu")
	typeKeys(t, e, "x")
	typeKeys(t, e, ":undo 2<CR>")
	if got := e.Window().Buffer().Text().String(); got != "c" {
		t.Fatalf(":undo 2: %q (%s)", got, e.Message())
	}
	typeKeys(t, e, ":undo 0<CR>")
	if got := e.Window().Buffer().Text().String(); got != "abc" {
		t.Fatalf(":undo 0: %q", got)
	}
	typeKeys(t, e, ":redo<CR>")
	if got := e.Window().Buffer().Text().String(); got != "bc" {
		t.Fatalf(":redo: %q", got)
	}
	typeKeys(t, e, ":undo 9<CR>")
	if e.Message() != "no undo state 9" {
		t.Fatalf(":undo 9: %q", e.Message())
	}
	typeKeys(t, e, ":undolist<CR>")
	if e.info == nil || len(e.info.Lines) != 4 {
		t.Fatalf(":undolist: %+v", e.info)
	}
}

func TestMarkCommands(t *testing.T) {
	e := newEditor(t, "|a\nb\nc")
	typeKeys(t, e, ":2mark x<CR>gg'x")
	if got := formatState(e); got != "a\n|b\nc" {
		t.Fatalf(":mark: %q", got)
	}
	typeKeys(t, e, "ma:delm a-c<CR>'a")
	if e.Message() != "mark not set: a" {
		t.Fatalf(":delm: %q", e.Message())
	}
	typeKeys(t, e, ":delm!<CR>'x")
	if e.Message() != "mark not set: x" {
		t.Fatalf(":delm!: %q", e.Message())
	}
}

func TestPutRetab(t *testing.T) {
	e := newEditor(t, "|a\nb")
	typeKeys(t, e, "yy:2put<CR>")
	if got := e.Window().Buffer().Text().String(); got != "a\nb\na" {
		t.Fatalf(":2put: %q", got)
	}
	typeKeys(t, e, ":1put!<CR>")
	if got := e.Window().Buffer().Text().String(); got != "a\na\nb\na" {
		t.Fatalf(":1put!: %q", got)
	}
	e = newEditor(t, "|\t\ta\n    b\n  \tc")
	e.Window().Buffer().Indent = "  "
	typeKeys(t, e, ":retab 4<CR>")
	if got := e.Window().Buffer().Text().String(); got != "        a\n    b\n    c" {
		t.Fatalf(":retab with spaces: %q", got)
	}
	e.Window().Buffer().Indent = "\t"
	typeKeys(t, e, ":retab<CR>")
	if got := e.Window().Buffer().Text().String(); got != "\t\ta\n\tb\n\tc" {
		t.Fatalf(":retab with tabs: %q", got)
	}
}

func TestWriteVariants(t *testing.T) {
	fsys := memFS{"a.txt": []byte("a\nb\n"), "log": []byte("x\n")}
	e := openTest(t, fsys, "a.txt")
	typeKeys(t, e, ":update<CR>")
	if string(fsys["a.txt"]) != "a\nb\n" {
		t.Fatal(":update wrote an unchanged buffer")
	}
	typeKeys(t, e, "x:up<CR>")
	if string(fsys["a.txt"]) != "\nb\n" {
		t.Fatalf(":up: %q", fsys["a.txt"])
	}
	typeKeys(t, e, ":w >> log<CR>")
	if string(fsys["log"]) != "x\n\nb\n" {
		t.Fatalf(":w >> log: %q (%s)", fsys["log"], e.Message())
	}
	typeKeys(t, e, ":2w >>log<CR>")
	if string(fsys["log"]) != "x\n\nb\nb\n" {
		t.Fatalf(":2w >>log: %q", fsys["log"])
	}
	typeKeys(t, e, ":saveas c.txt<CR>")
	if b := e.Window().Buffer(); b.Path != "c.txt" || string(fsys["c.txt"]) != "\nb\n" {
		t.Fatalf(":saveas: %q %q", b.Path, fsys["c.txt"])
	}
	typeKeys(t, e, ":saveas a.txt<CR>")
	if !strings.Contains(e.Message(), "exists") {
		t.Fatalf(":saveas over a file: %q", e.Message())
	}
}

func TestDoCommands(t *testing.T) {
	fsys := memFS{"a.txt": []byte("x\n"), "b.txt": []byte("x\n")}
	e := openTest(t, fsys, "a.txt")
	typeKeys(t, e, ":e b.txt<CR>:bufdo s/x/y/<CR>")
	for _, b := range e.Buffers() {
		if got := b.Text().String(); got != "y\n" {
			t.Errorf(":bufdo: %s %q", b.Path, got)
		}
	}
	typeKeys(t, e, ":vs<CR>:windo s/y/z/<CR>")
	if got := e.Window().Buffer().Text().String(); got != "z\n" {
		t.Errorf(":windo: %q", got)
	}
	e.SetQuickfix([]ListItem{{Text: "1", Loc: &Location{Path: "a.txt", Line: 1}}, {Text: "2", Loc: &Location{Path: "a.txt", Line: 1}}, {Text: "3", Loc: &Location{Path: "b.txt", Line: 1}}})
	typeKeys(t, e, ":cfdo s/$/!/<CR>")
	if a, b := e.FindBuffer("a.txt").Text().String(), e.FindBuffer("b.txt").Text().String(); a != "y!\n" || b != "z!\n" {
		t.Errorf(":cfdo: %q %q", a, b)
	}
	typeKeys(t, e, ":clast<CR>")
	if e.Window().Buffer().Path != "b.txt" || e.qf.Index != 2 {
		t.Errorf(":clast: %s %d", e.Window().Buffer().Path, e.qf.Index)
	}
	typeKeys(t, e, ":cc 2<CR>")
	if e.qf.Index != 1 {
		t.Errorf(":cc 2: %d", e.qf.Index)
	}
	typeKeys(t, e, ":cfirst<CR>")
	if e.qf.Index != 0 {
		t.Errorf(":cfirst: %d", e.qf.Index)
	}
}

func TestQuickfixColumnInCharacter(t *testing.T) {
	e := openTest(t, memFS{"a.go": []byte("x日本\n")}, "a.go")
	e.SetQuickfix([]ListItem{{Text: "a", Loc: &Location{Path: "a.go", Line: 1, Col: 3}}})
	typeKeys(t, e, "]q")
	if got := formatState(e); got != "x|日本\n" {
		t.Fatalf("got %q", got)
	}
}
