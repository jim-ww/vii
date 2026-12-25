package editor

import "testing"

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
}

func TestWriteVariants(t *testing.T) {
	fsys := memFS{"a.txt": []byte("a\nb\n"), "log": []byte("x\n")}
	e := openTest(t, fsys, "a.txt")
	typeKeys(t, e, "x:w<CR>")
	typeKeys(t, e, ":w >> log<CR>")
	if string(fsys["log"]) != "x\n\nb\n" {
		t.Fatalf(":w >> log: %q (%s)", fsys["log"], e.Message())
	}
	typeKeys(t, e, ":2w >>log<CR>")
	if string(fsys["log"]) != "x\n\nb\nb\n" {
		t.Fatalf(":2w >>log: %q", fsys["log"])
	}
}

func TestDoCommands(t *testing.T) {
	fsys := memFS{"a.txt": []byte("x\n"), "b.txt": []byte("x\n")}
	e := openTest(t, fsys, "a.txt")
	typeKeys(t, e, ":%s/x/y/<CR>:e b.txt<CR>:%s/x/z/<CR>")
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

// TestUndoCommandsEmitChanges: :undo N, :earlier and :later tell
// listeners (highlighting, language servers) about the new text.
func TestUndoCommandsEmitChanges(t *testing.T) {
	e := newEditor(t, "|abc")
	changes := 0
	e.Subscribe(func(_ *Context, ev Event) {
		if _, ok := ev.(BufferChanged); ok {
			changes++
		}
	})
	typeKeys(t, e, "x")
	for _, cmd := range []string{":undo 0<CR>", ":later 1h<CR>", ":earlier 1h<CR>"} {
		n := changes
		typeKeys(t, e, cmd)
		if changes == n {
			t.Fatalf("%s: no BufferChanged", cmd)
		}
	}
}
