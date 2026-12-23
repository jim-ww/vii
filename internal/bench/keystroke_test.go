// Package bench measures single keystrokes end to end, as the terminal
// loop runs them: handle the key, run posted background results, render
// the whole screen.
package bench

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/highlight"
	"github.com/jim-ww/vii/highlight/treesitter"
	_ "github.com/jim-ww/vii/highlight/treesitter/grammars/golang"
	"github.com/jim-ww/vii/lang"
	"github.com/jim-ww/vii/options"
	"github.com/jim-ww/vii/pairs"
	"github.com/jim-ww/vii/text"
	"github.com/jim-ww/vii/x/cursorline"
	"github.com/jim-ww/vii/x/statusline"
	"github.com/jim-ww/vii/x/trailing"
	"github.com/jim-ww/vii/x/yankflash"
)

// goSource is real Go code, repeated to size.
func goSource(b *testing.B, size int) []byte {
	files, _ := filepath.Glob("../../editor/*.go")
	var src bytes.Buffer
	for src.Len() < size {
		for _, f := range files {
			data, err := os.ReadFile(f)
			if err != nil {
				b.Fatal(err)
			}
			src.Write(data)
			if src.Len() >= size {
				break
			}
		}
	}
	return src.Bytes()[:size]
}

func setup(b *testing.B, size int, ide bool) (*editor.Editor, *editor.Grid) {
	e := editor.New(editor.NewBuffer("bench.go", text.FromBytes(goSource(b, size))))
	if ide {
		err := e.Use(options.Bundle(), lang.Bundle(), highlight.Bundle(treesitter.New()), pairs.Bundle(),
			statusline.Bundle(), cursorline.Bundle(), trailing.Bundle(), yankflash.Bundle())
		if err != nil {
			b.Fatal(err)
		}
	}
	g := editor.NewGrid(200, 50)
	// Settle: first parse and draw, cursor mid-file on a long-ish line.
	press(e, g, "50%")
	time.Sleep(50 * time.Millisecond)
	e.RunPosted()
	e.Render(g)
	return e, g
}

func press(e *editor.Editor, g *editor.Grid, keys string) {
	ks, _ := editor.ParseKeys(keys)
	for _, k := range ks {
		e.Handle(k)
		e.RunPosted()
		e.Render(g)
	}
}

// Each sequence leaves the text and mode as it found them (or grows the
// text by little), so it can repeat. Times are per key.
var ops = []struct{ name, keys, setup string }{
	{"hjkl", "ljhk", ""},
	{"word w/b", "wb", ""},
	{"yank line yy", "yy", ""},
	{"yank word yw", "yw", ""},
	{"delete+put line ddP", "ddP", ""},
	{"undo/redo", "u<C-r>", "x"},
	{"insert/normal", "i<Esc>", ""},
	{"visual toggle", "v<Esc>", ""},
	{"visual extend", "jk", "v"},
	{"visual-line extend", "jk", "V"},
	{"type char", "x", "i"},
	{"type+erase", "x<BS>", "i"},
	{"new line", "<CR>", "i"},
	{"search next n", "n", "/func<CR>"},
}

func BenchmarkKeystroke(b *testing.B) {
	for _, size := range []int{10 << 10, 200 << 10, 5 << 20} {
		for _, ide := range []bool{false, true} {
			cfg := "bare"
			if ide {
				cfg = "ide"
			}
			for _, op := range ops {
				b.Run(fmt.Sprintf("%dKB/%s/%s", size>>10, cfg, op.name), func(b *testing.B) {
					e, g := setup(b, size, ide)
					press(e, g, op.setup)
					ks, _ := editor.ParseKeys(op.keys)
					b.ResetTimer()
					for b.Loop() {
						for _, k := range ks {
							e.Handle(k)
							e.RunPosted()
							e.Render(g)
						}
					}
					b.ReportMetric(float64(b.Elapsed().Microseconds())/float64(b.N*len(ks)), "µs/key")
				})
			}
		}
	}
}
