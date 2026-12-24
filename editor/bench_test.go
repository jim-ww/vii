package editor

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/jim-ww/vii/text"
)

// synthSource generates a file of fixed-length lines on demand, so huge
// files cost no memory. Reads copy from a precomputed block, like reading
// a cached file.
type synthSource struct{ size int64 }

const synthLineLen = 48

var synthBlock = func() []byte {
	var b bytes.Buffer
	for n := range 1 << 15 { // 1.5MB of distinct lines, repeated
		s := fmt.Sprintf("line %08d some text for a realistic line", n)
		b.WriteString(s + strings.Repeat(".", synthLineLen-1-len(s)) + "\n")
	}
	return b.Bytes()
}()

func (s synthSource) Size() int64 { return s.size }

func (s synthSource) ReadAt(p []byte, off int64) (int, error) {
	n := 0
	for n < len(p) && off < s.size {
		i := off % int64(len(synthBlock))
		c := copy(p[n:], synthBlock[i:])
		c = int(min(int64(c), s.size-off))
		n += c
		off += int64(c)
	}
	return n, nil
}

var sizes = []struct {
	name string
	size int64
}{
	{"1KB", 1 << 10},
	{"1MB", 1 << 20},
	{"100MB", 100 << 20},
	{"10GB", 10 << 30},
}

func benchEditor(size int64) *Editor {
	e := New(NewBuffer("bench", text.New(synthSource{size}, 0)))
	return e
}

var keyX = Key{Code: KeyRune, Rune: 'x'}

func keys(s string) []Key {
	k, err := ParseKeys(s)
	if err != nil {
		panic(err)
	}
	return k
}

func feed(e *Editor, s string) {
	for _, k := range keys(s) {
		e.Handle(k)
	}
}

// BenchmarkOpen measures opening a file and drawing the first frame.
func BenchmarkOpen(b *testing.B) {
	for _, sz := range sizes {
		b.Run(sz.name, func(b *testing.B) {
			g := NewGrid(200, 50)
			for b.Loop() {
				e := benchEditor(sz.size)
				e.Render(g)
			}
		})
	}
}

// BenchmarkTyping measures one inserted character plus a frame, in the
// middle of the file.
func BenchmarkTyping(b *testing.B) {
	for _, sz := range sizes {
		b.Run(sz.name, func(b *testing.B) {
			e := benchEditor(sz.size)
			g := NewGrid(200, 50)
			mid := (sz.size / 2 / synthLineLen) * synthLineLen
			e.Window().SetSelections([]Selection{Cursor(mid)}, 0)
			feed(e, "i")
			e.Render(g)
			enter := keys("<CR>")[0]
			i := 0
			for b.Loop() {
				// A line break every 80 characters, like real typing.
				if i++; i%80 == 0 {
					e.Handle(enter)
				} else {
					e.Handle(keyX)
				}
				e.Render(g)
			}
		})
	}
}

// BenchmarkMotion measures j/k plus a frame.
func BenchmarkMotion(b *testing.B) {
	for _, sz := range sizes {
		b.Run(sz.name, func(b *testing.B) {
			e := benchEditor(sz.size)
			g := NewGrid(200, 50)
			mid := (sz.size / 2 / synthLineLen) * synthLineLen
			e.Window().SetSelections([]Selection{Cursor(mid)}, 0)
			e.Render(g)
			j, k := keys("j")[0], keys("k")[0]
			i := 0
			for b.Loop() {
				if i%2 == 0 {
					e.Handle(j)
				} else {
					e.Handle(k)
				}
				i++
				e.Render(g)
			}
		})
	}
}

// BenchmarkRender measures a frame with nothing changed.
func BenchmarkRender(b *testing.B) {
	for _, sz := range sizes {
		b.Run(sz.name, func(b *testing.B) {
			e := benchEditor(sz.size)
			g := NewGrid(200, 50)
			e.Render(g)
			for b.Loop() {
				e.Render(g)
			}
		})
	}
}

// BenchmarkGotoEnd measures G plus a frame on a fresh editor: counts all
// lines the first time.
func BenchmarkGotoEnd(b *testing.B) {
	for _, sz := range sizes[:3] {
		b.Run(sz.name, func(b *testing.B) {
			g := NewGrid(200, 50)
			for b.Loop() {
				e := benchEditor(sz.size)
				feed(e, "G")
				e.Render(g)
			}
		})
	}
}

// BenchmarkLongLine measures moving on a 10MB single line plus a frame.
func BenchmarkLongLine(b *testing.B) {
	line := bytes.Repeat([]byte("abcdefgh "), 10<<20/9)
	for _, wrap := range []bool{true, false} {
		b.Run(fmt.Sprintf("wrap=%v", wrap), func(b *testing.B) {
			e := New(NewBuffer("long", text.FromBytes(line)))
			e.Wrap = wrap
			e.Window().SetSelections([]Selection{Cursor(int64(len(line) / 2))}, 0)
			g := NewGrid(200, 50)
			e.Render(g)
			w, bk := keys("w")[0], keys("b")[0]
			i := 0
			for b.Loop() {
				if i%2 == 0 {
					e.Handle(w)
				} else {
					e.Handle(bk)
				}
				i++
				e.Render(g)
			}
		})
	}
}

// BenchmarkManyCursors measures typing with many cursors plus a frame.
func BenchmarkManyCursors(b *testing.B) {
	for _, n := range []int{100, 1000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			e := benchEditor(1 << 20)
			var sels []Selection
			for i := range n {
				sels = append(sels, Cursor(int64(i)*synthLineLen))
			}
			e.Window().SetSelections(sels, 0)
			feed(e, "i")
			g := NewGrid(200, 50)
			for b.Loop() {
				e.Handle(keyX)
				e.Render(g)
			}
		})
	}
}

// BenchmarkSearch measures a search finding a match near the end.
func BenchmarkSearch(b *testing.B) {
	for _, sz := range sizes[:3] {
		b.Run(sz.name, func(b *testing.B) {
			e := benchEditor(sz.size)
			last := (sz.size/synthLineLen - 1) % (1 << 15)
			pat := fmt.Sprintf("line %08d ", last)
			for b.Loop() {
				e.Window().SetSelections([]Selection{Cursor(0)}, 0)
				feed(e, "/"+pat+"<CR>")
			}
		})
	}
}

// BenchmarkUndo measures undo plus redo after 10000 changes.
func BenchmarkUndo(b *testing.B) {
	e := benchEditor(1 << 20)
	for range 10000 {
		feed(e, "x")
	}
	g := NewGrid(200, 50)
	u, r := keys("u")[0], keys("<C-r>")[0]
	for b.Loop() {
		e.Handle(u)
		e.Handle(r)
		e.Render(g)
	}
}

// BenchmarkDecorations measures a frame with 10000 pushed decorations
// spread over a 1MB file.
func BenchmarkDecorations(b *testing.B) {
	for _, typing := range []bool{false, true} {
		b.Run(map[bool]string{false: "frame", true: "typing"}[typing], func(b *testing.B) {
			e := benchEditor(1 << 20)
			var ds []Decoration
			for i := range 10000 {
				off := int64(i) * 100
				ds = append(ds, Decoration{Kind: Highlight, Range: Range{off, off + 5}, Style: Style{Bold: true}})
			}
			e.Window().Buffer().SetDecorations("bench", ds)
			g := NewGrid(200, 50)
			if typing {
				feed(e, "i")
			}
			for b.Loop() {
				if typing {
					e.Handle(keyX)
				}
				e.Render(g)
			}
		})
	}
}

// BenchmarkPaste measures pasting 1MB.
func BenchmarkPaste(b *testing.B) {
	data := strings.Repeat("pasted line of text\n", 1<<20/20)
	g := NewGrid(200, 50)
	for b.Loop() {
		e := benchEditor(1 << 10)
		e.Handle(Paste{Text: data})
		e.Render(g)
	}
}

// BenchmarkRenderThemed measures a frame with a theme base style, which
// applies to every cell.
func BenchmarkRenderThemed(b *testing.B) {
	e := benchEditor(1 << 20)
	e.Theme.Text = Style{Fg: RGB | 0xcccccc, Bg: RGB | 0x111111}
	g := NewGrid(200, 50)
	for b.Loop() {
		e.Render(g)
	}
}

// BenchmarkCommands measures commands over a whole 1MB file (32k lines),
// and undoing them.
func BenchmarkCommands(b *testing.B) {
	for _, tc := range []struct{ name, keys string }{
		{"substitute", ":%s/line/LINE/g<CR>"},
		{"global", ":v/1/d<CR>"},
		{"indent", "ggVG>"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			for b.Loop() {
				b.StopTimer()
				e := benchEditor(1 << 20)
				b.StartTimer()
				feed(e, tc.keys)
				feed(e, "u")
			}
		})
	}
	b.Run("normal", func(b *testing.B) {
		for b.Loop() {
			b.StopTimer()
			e := benchEditor(1 << 18)
			b.StartTimer()
			feed(e, ":%norm A;<CR>")
		}
	})
}
