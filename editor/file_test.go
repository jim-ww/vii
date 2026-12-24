package editor

import (
	"bytes"
	"io"
	"io/fs"
	"testing"
)

type memFile struct{ *bytes.Reader }

func (f memFile) Close() error { return nil }

type memFS map[string][]byte

func (m memFS) Open(path string) (File, error) {
	b, ok := m[path]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return memFile{bytes.NewReader(b)}, nil
}

func (m memFS) Save(path string, write func(io.Writer) error) error {
	var buf bytes.Buffer
	if err := write(&buf); err != nil {
		return err
	}
	m[path] = buf.Bytes()
	return nil
}

func openTest(t *testing.T, fsys memFS, path string) *Editor {
	t.Helper()
	b, err := OpenBuffer(fsys, path)
	if err != nil {
		t.Fatal(err)
	}
	e := New(b)
	e.FS = fsys
	return e
}

func TestWriteCommands(t *testing.T) {
	fsys := memFS{"a.txt": []byte("hello\n")}
	e := openTest(t, fsys, "a.txt")
	typeKeys(t, e, "x:w<CR>")
	if string(fsys["a.txt"]) != "ello\n" || e.Window().Buffer().Modified() {
		t.Fatalf(":w: %q modified=%v", fsys["a.txt"], e.Window().Buffer().Modified())
	}
	typeKeys(t, e, ":w b.txt<CR>")
	if string(fsys["b.txt"]) != "ello\n" || e.Window().Buffer().Path != "a.txt" {
		t.Fatalf(":w b.txt: %q path %q", fsys["b.txt"], e.Window().Buffer().Path)
	}
	typeKeys(t, e, ":w b.txt<CR>")
	if e.Message() == "" {
		t.Fatal(":w over existing file without !: no error")
	}
	typeKeys(t, e, "x:wq<CR>")
	if !e.Quitting() || string(fsys["a.txt"]) != "llo\n" {
		t.Fatalf(":wq: quitting=%v %q", e.Quitting(), fsys["a.txt"])
	}
}

func TestEditCommand(t *testing.T) {
	fsys := memFS{"a.txt": []byte("a\n"), "b.txt": []byte("b\n")}
	e := openTest(t, fsys, "a.txt")
	typeKeys(t, e, "x:e b.txt<CR>")
	if b := e.Window().Buffer(); b.Path != "b.txt" || b.Text().String() != "b\n" {
		t.Fatalf(":e b.txt: %q %q", b.Path, b.Text())
	}
	// The modified buffer stays open, hidden.
	if a := e.FindBuffer("a.txt"); a == nil || !a.Modified() {
		t.Fatal("a.txt not kept as a modified hidden buffer")
	}
	typeKeys(t, e, "x:e!<CR>")
	if got := e.Window().Buffer().Text().String(); got != "b\n" {
		t.Fatalf(":e! reload: %q", got)
	}
}

func TestExitWritesOnlyWhenModified(t *testing.T) {
	fsys := memFS{"a.txt": []byte("a\n")}
	e := openTest(t, fsys, "a.txt")
	delete(fsys, "a.txt")
	typeKeys(t, e, ":x<CR>")
	if _, ok := fsys["a.txt"]; ok || !e.Quitting() {
		t.Fatal(":x wrote an unmodified buffer")
	}
}

func TestWriteLines(t *testing.T) {
	fsys := memFS{"a.txt": []byte("a\nb\nc\n")}
	e := openTest(t, fsys, "a.txt")
	typeKeys(t, e, ":2,3w b.txt<CR>")
	if string(fsys["b.txt"]) != "b\nc\n" {
		t.Fatalf(":2,3w b.txt: %q (%s)", fsys["b.txt"], e.Message())
	}
	typeKeys(t, e, "Vj:w c.txt<CR>")
	if string(fsys["c.txt"]) != "a\nb\n" {
		t.Fatalf(":'<,'>w c.txt: %q (%s)", fsys["c.txt"], e.Message())
	}
	typeKeys(t, e, "<Esc>:1w!<CR>")
	if string(fsys["a.txt"]) != "a\nb\nc\n" || e.Message() == "" {
		t.Fatalf(":1w! to the own file: %q (%s)", fsys["a.txt"], e.Message())
	}
	typeKeys(t, e, ":1w! b.txt<CR>")
	if string(fsys["b.txt"]) != "a\n" {
		t.Fatalf(":1w! b.txt: %q", fsys["b.txt"])
	}
	typeKeys(t, e, ":%w d.txt<CR>")
	if string(fsys["d.txt"]) != "a\nb\nc\n" {
		t.Fatalf(":%%w d.txt: %q", fsys["d.txt"])
	}
}

func TestWriteCommand(t *testing.T) {
	e := openTest(t, memFS{"a.txt": []byte("a\nb\n")}, "a.txt")
	typeKeys(t, e, ":w !wc<CR>")
	if e.Message() != ":w !cmd needs the filter package" {
		t.Fatalf("message %q", e.Message())
	}
	var got string
	e.SetWriteCommand(func(c *Context, cmd string, r Range) error {
		b, _ := c.Text().Bytes(r.Start, r.End-r.Start)
		got = cmd + ":" + string(b)
		return nil
	})
	typeKeys(t, e, ":w !wc -l<CR>")
	if got != "wc -l:a\nb\n" {
		t.Fatalf("got %q", got)
	}
	typeKeys(t, e, ":2w !cat<CR>")
	if got != "cat:b\n" {
		t.Fatalf("got %q", got)
	}
}

func TestFileMarks(t *testing.T) {
	fsys := memFS{"a.txt": []byte("a1\na2\n"), "b.txt": []byte("b1\n  b2\n")}
	e := openTest(t, fsys, "a.txt")
	typeKeys(t, e, "jlmA:e b.txt<CR>jmB")
	typeKeys(t, e, "`A")
	if b := e.Window().Buffer(); b.Path != "a.txt" || formatState(e) != "a1\na|2\n" {
		t.Fatalf("`A: %s %q (%s)", b.Path, formatState(e), e.Message())
	}
	typeKeys(t, e, "'B")
	if b := e.Window().Buffer(); b.Path != "b.txt" || formatState(e) != "b1\n  |b2\n" {
		t.Fatalf("'B: %s %q (%s)", b.Path, formatState(e), e.Message())
	}
	typeKeys(t, e, "d`A")
	if e.Message() != "mark A is in another file" || e.Window().Buffer().Text().String() != "b1\n  b2\n" {
		t.Fatalf("d`A: %q (%s)", e.Window().Buffer().Text().String(), e.Message())
	}
	// Closed buffers keep their file marks as positions.
	typeKeys(t, e, ":bd a.txt<CR>`A")
	if b := e.Window().Buffer(); b.Path != "a.txt" || formatState(e) != "a1\na|2\n" {
		t.Fatalf("`A after :bd: %s %q (%s)", b.Path, formatState(e), e.Message())
	}
	typeKeys(t, e, "`C")
	if e.Message() != "mark not set: C" {
		t.Fatalf("`C: %s", e.Message())
	}
}
