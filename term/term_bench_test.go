package term

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/vt"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

// BenchmarkDraw measures a keystroke through to the terminal: handling,
// rendering, converting cells and tcell's diffing and output (into a mock
// terminal, whose emulation makes this an upper bound).
func BenchmarkDraw(b *testing.B) {
	files, _ := filepath.Glob("../editor/*.go")
	var src bytes.Buffer
	for _, f := range files {
		data, _ := os.ReadFile(f)
		src.Write(data)
	}
	s, err := tcell.NewTerminfoScreenFromTty(vt.NewMockTerm(vt.MockOptSize{X: 200, Y: 50}))
	if err != nil {
		b.Fatal(err)
	}
	if err := s.Init(); err != nil {
		b.Fatal(err)
	}
	defer s.Fini()
	e := editor.New(editor.NewBuffer("x.go", text.FromBytes(src.Bytes())))
	e.Gutter = []editor.GutterColumn{editor.LineNumbers{Relative: true}}
	r := runner{s: s, e: e}
	r.draw()
	for _, tc := range []struct{ name, keys string }{{"j/k", "jk"}, {"scroll <C-d>/<C-u>", "<C-d><C-u>"}} {
		ks, _ := editor.ParseKeys(tc.keys)
		b.Run(tc.name, func(b *testing.B) {
			for b.Loop() {
				for _, k := range ks {
					e.Handle(k)
					r.draw()
				}
			}
			b.ReportMetric(float64(b.Elapsed().Microseconds())/float64(b.N*len(ks)), "µs/key")
		})
	}
}
