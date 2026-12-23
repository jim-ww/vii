package osfs

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

func TestRoundTripPreservesBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	content := []byte("a\r\nb\n\xff\xfe invalid\n\xef\xbb\xbfno final newline")
	if err := os.WriteFile(path, content, 0o640); err != nil {
		t.Fatal(err)
	}
	b, err := editor.OpenBuffer(FS{}, path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	b.Insert(0, []byte("x"))
	if err := b.Save(FS{}); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if want := append([]byte("x"), content...); !bytes.Equal(got, want) {
		t.Fatalf("saved %q, want %q", got, want)
	}
	if b.Modified() {
		t.Fatal("modified after save")
	}
	st, _ := os.Stat(path)
	if st.Mode().Perm() != 0o640 {
		t.Fatalf("mode %v, want 0640", st.Mode().Perm())
	}
	// The buffer still reads the old file's bytes after the replacement.
	if got := b.Text().String(); got != "x"+string(content) {
		t.Fatalf("buffer after save: %q", got)
	}
	// Undo reaches back into the original file.
	b.Undo()
	if got := b.Text().String(); got != string(content) {
		t.Fatalf("undo after save: %q", got)
	}
}

func TestSaveFollowsSymlink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	link := filepath.Join(dir, "link")
	os.WriteFile(real, []byte("old"), 0o600)
	if err := os.Symlink("real", link); err != nil {
		t.Fatal(err)
	}
	b, err := editor.OpenBuffer(FS{}, link)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	b.Replace(0, 3, []byte("new"))
	if err := b.Save(FS{}); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(link); fi.Mode()&fs.ModeSymlink == 0 {
		t.Fatal("symlink replaced by a file")
	}
	if got, _ := os.ReadFile(real); string(got) != "new" {
		t.Fatalf("target content %q", got)
	}
}

func TestNewFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new.txt")
	b, err := editor.OpenBuffer(FS{}, path)
	if err != nil {
		t.Fatal(err)
	}
	if !b.NewFile() || b.Text().Size() != 0 {
		t.Fatal("missing file should give an empty new buffer")
	}
	b.Insert(0, []byte("hi\n"))
	if err := b.Save(FS{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != "hi\n" {
		t.Fatalf("content %q", got)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("temp files left behind: %v", entries)
	}
}

func TestFailedWriteKeepsOriginal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	os.WriteFile(path, []byte("keep"), 0o644)
	err := FS{}.Save(path, func(w io.Writer) error {
		w.Write([]byte("partial"))
		return errors.New("boom")
	})
	if err == nil {
		t.Fatal("no error")
	}
	if got, _ := os.ReadFile(path); string(got) != "keep" {
		t.Fatalf("original changed: %q", got)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("temp files left behind: %v", entries)
	}
}

func TestTruncatedFile(t *testing.T) {
	defer func(l int64) { WholeLimit = l }(WholeLimit)
	WholeLimit = 0 // read lazily
	path := filepath.Join(t.TempDir(), "f")
	os.WriteFile(path, bytes.Repeat([]byte("x\n"), 1000), 0o644)
	f, err := FS{}.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tx := text.New(f, 64)
	os.Truncate(path, 10)
	if _, err := tx.Bytes(0, tx.Size()); !errors.Is(err, text.ErrSourceChanged) {
		t.Fatalf("err = %v, want ErrSourceChanged", err)
	}
}

// A small file is read whole, so rewriting it in place doesn't change
// the buffer.
func TestRewrittenSmallFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	os.WriteFile(path, []byte("old content\n"), 0o644)
	f, err := FS{}.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tx := text.New(f, 4)
	os.WriteFile(path, []byte("NEW CONTENT\n"), 0o644)
	if got := tx.String(); got != "old content\n" {
		t.Fatalf("buffer reads %q", got)
	}
}

func TestOpenDirectory(t *testing.T) {
	if _, err := (FS{}).Open(t.TempDir()); err == nil {
		t.Fatal("opening a directory: no error")
	}
}
