package osfs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jim-ww/vii/editor"
)

func TestGotoFile(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "b.go"), []byte("one\ntwo\nthree\n"), 0o644)
	a := filepath.Join(dir, "a.txt")
	os.WriteFile(a, []byte("see b.go:3:2 here\n"), 0o644)
	b, err := editor.OpenBuffer(FS{}, a)
	if err != nil {
		t.Fatal(err)
	}
	e := editor.New(b)
	e.FS = FS{}
	ks, _ := editor.ParseKeys("wwgf")
	for _, k := range ks {
		e.Handle(k)
	}
	w := e.Window()
	if w.Buffer().Path != filepath.Join(dir, "b.go") {
		t.Fatalf("showing %q (message %q)", w.Buffer().Path, e.Message())
	}
	if h := w.Selections()[0].Head; h != 9 {
		t.Fatalf("cursor at %d, want 9 (line 3, column 2)", h)
	}
}
