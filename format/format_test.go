package format

import (
	"bytes"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/lang"
	"github.com/jim-ww/vii/osfs"
	"github.com/jim-ww/vii/text"
)

func applyChanges(old []byte, cs []editor.Change) []byte {
	var out []byte
	var pos int64
	for _, c := range cs {
		out = append(out, old[pos:c.Off]...)
		out = append(out, c.Ins...)
		pos = c.Off + c.Del
	}
	return append(out, old[pos:]...)
}

func TestDiffRandom(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	words := []string{"a\n", "b\n", "c\n", "func x() {\n", "}\n", "\n"}
	gen := func() []byte {
		var b bytes.Buffer
		for range r.IntN(30) {
			b.WriteString(words[r.IntN(len(words))])
		}
		if r.IntN(3) == 0 {
			b.WriteString("no newline")
		}
		return b.Bytes()
	}
	for range 2000 {
		old, new := gen(), gen()
		cs := Diff(old, new)
		if got := applyChanges(old, cs); !bytes.Equal(got, new) {
			t.Fatalf("diff of %q -> %q gave %q (changes %+v)", old, new, got, cs)
		}
	}
	// A local change gives a local edit.
	old := []byte(strings.Repeat("keep\n", 100) + "x  :=1\n" + strings.Repeat("keep\n", 100))
	new := []byte(strings.Repeat("keep\n", 100) + "x := 1\n" + strings.Repeat("keep\n", 100))
	if cs := Diff(old, new); len(cs) != 1 || cs[0].Del != 7 {
		t.Fatalf("local diff %+v", cs)
	}
}

func BenchmarkDiff(b *testing.B) {
	var old, new bytes.Buffer
	for i := range 20000 {
		line := "line " + strings.Repeat("x", i%40) + "\n"
		old.WriteString(line)
		if i%500 == 0 {
			new.WriteString("changed\n")
		} else {
			new.WriteString(line)
		}
	}
	for b.Loop() {
		Diff(old.Bytes(), new.Bytes())
	}
}

func TestFormatOnSave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.go")
	os.WriteFile(path, []byte("package a\n\nfunc  f()  {}   \n\n\n"), 0o644)
	b, err := editor.OpenBuffer(osfs.FS{}, path)
	if err != nil {
		t.Fatal(err)
	}
	e := editor.New(b)
	e.FS = osfs.FS{}
	squash := editor.PackageFunc("squash", func(e *editor.Editor) error {
		Add(e, Formatter{
			Name: "squash", Languages: []string{"go"},
			// Collapse runs of spaces, like a formatter would.
			Command: func(string) []string { return []string{"sed", "-E", "s/ +/ /g"} },
		})
		return nil
	})
	if err := e.Use(lang.Bundle(), Defaults().Bundle(), squash); err != nil {
		t.Fatal(err)
	}
	ks, _ := editor.ParseKeys(":w<CR>")
	for _, k := range ks {
		e.Handle(k)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		data, _ := os.ReadFile(path)
		if string(data) == "package a\n\nfunc f() {}\n" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("saved %q (message %q)", data, e.Message())
		}
		select {
		case <-e.Wake():
			e.RunPosted()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestFinalNewline(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{"a  ", "a\n"},
		{"a\r\nb", "a\r\nb\r\n"},
		{"", ""},
		{"a\n\n\n", "a\n"},
	} {
		b := editor.NewBuffer("x.txt", text.FromBytes([]byte(tt.in)))
		f := &formatter{cfg: Defaults()}
		f.trim(b)
		if got := b.Text().String(); got != tt.want {
			t.Errorf("%q: %q, want %q", tt.in, got, tt.want)
		}
	}
}
