package osfs

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/jim-ww/vii/editor"
)

// bigFile writes a file of numbered lines of about size bytes.
func bigFile(b *testing.B, size int64) string {
	b.Helper()
	path := filepath.Join(b.TempDir(), "big.txt")
	f, err := os.Create(path)
	if err != nil {
		b.Fatal(err)
	}
	w := bufio.NewWriterSize(f, 1<<20)
	var n int64
	for i := 0; n < size; i++ {
		c, _ := fmt.Fprintf(w, "%09d,some,csv,like,fields,%d\n", i, i%977)
		n += int64(c)
	}
	w.Flush()
	f.Close()
	return path
}

func open(b *testing.B, path string) *editor.Editor {
	buf, err := editor.OpenBuffer(FS{}, path)
	if err != nil {
		b.Fatal(err)
	}
	e := editor.New(buf)
	e.FS = FS{}
	return e
}

func press(e *editor.Editor, keys string) {
	ks, _ := editor.ParseKeys(keys)
	for _, k := range ks {
		e.Handle(k)
	}
}

// BenchmarkRealFile measures a 1GB file on disk (page cache): opening
// with the first frame, going to the end (counting all lines the first
// time), and editing there.
func BenchmarkRealFile(b *testing.B) {
	path := bigFile(b, 1<<30)
	g := editor.NewGrid(200, 50)
	b.Run("open", func(b *testing.B) {
		for b.Loop() {
			e := open(b, path)
			e.Render(g)
			e.Window().Buffer().Close()
		}
	})
	b.Run("G-first", func(b *testing.B) {
		for b.Loop() {
			e := open(b, path)
			press(e, "G")
			e.Render(g)
			e.Window().Buffer().Close()
		}
	})
	b.Run("type-at-end", func(b *testing.B) {
		e := open(b, path)
		press(e, "Go")
		e.Render(g)
		x, _ := editor.ParseKeys("x")
		for b.Loop() {
			e.Handle(x[0])
			e.Render(g)
		}
	})
	b.Run("search-near-end", func(b *testing.B) {
		e := open(b, path)
		for b.Loop() {
			press(e, "gg/^029000000,<CR>")
		}
	})
}
