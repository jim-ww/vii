package undofile

import (
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/osfs"
)

func open(t *testing.T, path, dir string) *editor.Editor {
	t.Helper()
	b, err := editor.OpenBuffer(osfs.FS{}, path)
	if err != nil {
		t.Fatal(err)
	}
	e := editor.New(b)
	e.FS = osfs.FS{}
	if err := e.Use(Config{Dir: dir}.Bundle()); err != nil {
		t.Fatal(err)
	}
	synctest.Wait()
	e.RunPosted()
	return e
}

func save(t *testing.T, e *editor.Editor) {
	t.Helper()
	var err error
	e.Context().Save(func(_ *editor.Context, e error) { err = e })
	if err != nil {
		t.Fatal(err)
	}
}

func TestUndoFile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		tmp := t.TempDir()
		dir := filepath.Join(tmp, "undo")
		path := filepath.Join(tmp, "a.txt")
		os.WriteFile(path, []byte("one\n"), 0o644)

		e := open(t, path, dir)
		b := e.Buffers()[0]
		b.Insert(0, []byte("zero\n"))
		b.Commit()
		b.Insert(b.Text().Size(), []byte("two\n"))
		b.Commit()
		save(t, e)
		e.Close()

		e = open(t, path, dir)
		b = e.Buffers()[0]
		if _, ok := b.Undo(); !ok || b.Text().String() != "zero\none\n" {
			t.Fatalf("first undo: %q", b.Text().String())
		}
		b.Undo()
		if got := b.Text().String(); got != "one\n" || !b.Modified() {
			t.Fatalf("second undo: %q", got)
		}
		e.Close()

		// Changed by another program: the history doesn't apply.
		os.WriteFile(path, []byte("other\n"), 0o644)
		e = open(t, path, dir)
		if _, ok := e.Buffers()[0].Undo(); ok {
			t.Fatal("history restored over other content")
		}
		e.Close()
		if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
			t.Fatalf("undo dir: %v %v", fi, err)
		}
	})
}
