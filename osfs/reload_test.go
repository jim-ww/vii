package osfs

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jim-ww/vii/editor"
)

func TestReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	os.WriteFile(path, []byte("one\ntwo\nthree\n"), 0o644)
	b, err := editor.OpenBuffer(FS{}, path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if b.ChangedOnDisk(FS{}) {
		t.Fatal("changed right after opening")
	}
	m := b.Marks().Add(10, 0) // in "three"
	time.Sleep(10 * time.Millisecond)
	os.WriteFile(path, []byte("one\nTWO!\nthree\n"), 0o644)
	if !b.ChangedOnDisk(FS{}) {
		t.Fatal("change not noticed")
	}
	if err := b.Reload(FS{}); err != nil {
		t.Fatal(err)
	}
	if got := b.Text().String(); got != "one\nTWO!\nthree\n" {
		t.Fatalf("reloaded %q", got)
	}
	if off, _ := b.Marks().Get(m); off != 11 {
		t.Fatalf("mark after reload at %d, want 11", off)
	}
	if b.Modified() || b.ChangedOnDisk(FS{}) {
		t.Fatal("reloaded buffer modified or still changed")
	}
	if _, ok := b.Undo(); !ok || b.Text().String() != "one\ntwo\nthree\n" {
		t.Fatalf("undo reload: %q", b.Text().String())
	}
	if err := b.Save(FS{}); err != nil || b.ChangedOnDisk(FS{}) {
		t.Fatalf("own save seen as a change: %v", err)
	}
}
