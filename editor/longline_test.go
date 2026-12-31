package editor

import (
	"math/rand"
	"strings"
	"testing"

	"github.com/jim-ww/vii/text"
)

// randomLine returns about n bytes of words, wide and combining
// characters, tabs and invalid bytes.
func randomLine(r *rand.Rand, n int) string {
	parts := []string{"foo", `{"id":12},`, " ", " ", "    ", "\t", "日本", "é", "👩‍👩‍👧", "\x01", "\xff", "🇩🇪🇫🇷", "12345678901234567890"}
	if r.Intn(2) == 0 {
		parts = parts[:5]
	}
	b := strings.Builder{}
	b.WriteString([]string{"", "\t", "  "}[r.Intn(3)])
	for b.Len() < n {
		b.WriteString(parts[r.Intn(len(parts))])
	}
	return b.String()
}

// The rows counted are the rows laid out, and a layout resumed at one has
// the same rows from there.
func TestWrapRows(t *testing.T) {
	for seed := range 200 {
		r := rand.New(rand.NewSource(int64(seed)))
		line := randomLine(r, 3000)
		end := int64(len(line))
		p := layoutParams{t: text.FromBytes([]byte(line)), primary: end, width: 5 + r.Intn(100), theme: &Theme{}, tabWidth: 8, words: r.Intn(2) == 0, breakIndent: r.Intn(2) == 0}
		if r.Intn(2) == 0 {
			p.tabMark = "›"
		}
		starts := func(d dline) []int64 {
			var out []int64
			for _, row := range d.rows {
				i := 0
				for i < len(row) && row[i].off < 0 { // the indentation
					i++
				}
				if i < len(row) && !row[i].brk {
					out = append(out, row[i].off)
				} else {
					out = append(out, -1)
				}
			}
			return out
		}
		full := starts(layoutLine(p, 0, 0, end, 0, 0, 0))
		rows := p.wrapRows(0, end, end, true)
		for i, rp := range rows {
			if i >= len(full) || rp.off != full[i] || rp.rows != i {
				t.Fatalf("seed %d: row %d counted at %d (row %d), laid out: %v", seed, i, rp.off, rp.rows, full)
			}
		}
		k := len(rows) / 2
		p.resume = &rows[k]
		resumed := starts(layoutLine(p, 0, 0, end, 0, 0, 0))
		if len(resumed) != len(full) {
			t.Fatalf("seed %d: %d rows resumed at %d, want %d", seed, len(resumed), k, len(full))
		}
		for i := k; i < len(full); i++ {
			if resumed[i] != full[i] {
				t.Fatalf("seed %d: resumed at %d: row %d starts at %d, want %d", seed, k, i, resumed[i], full[i])
			}
		}
	}
}

// Decorations cover the whole view wherever the cursor goes in long
// lines, and inline text in them lays out.
func TestLongLineDecorations(t *testing.T) {
	for seed := range 40 {
		r := rand.New(rand.NewSource(int64(seed)))
		src := "id 12\n" + randomLine(r, 40000) + "\nid 34\n" + randomLine(r, 40000) + "\n"
		// No clusters of several runes: a segment boundary can split them.
		src = strings.NewReplacer("\u0301", "", "👩‍👩‍👧", "日", "🇩🇪🇫🇷", "本").Replace(src)
		e := New(NewBuffer("f", text.FromBytes([]byte(src))))
		e.WrapWords, e.BreakIndent = r.Intn(2) == 0, r.Intn(2) == 0
		inlines := seed%3 == 0
		e.AddDecorator("digits", func(_ *Context, w *Window, v Range) []Decoration {
			b, err := w.Buffer().Text().Bytes(v.Start, min(v.End, int64(len(src)))-v.Start)
			if err != nil {
				t.Fatal(err)
			}
			var ds []Decoration
			for i, ch := range b {
				rg := Range{v.Start + int64(i), v.Start + int64(i) + 1}
				if ch >= '0' && ch <= '9' {
					ds = append(ds, Decoration{Kind: Highlight, Range: rg, Style: Style{Bold: true}})
				}
				if inlines && ch == '{' {
					ds = append(ds, Decoration{Kind: Inline, Range: Range{rg.Start, rg.Start}, Text: "<inline>"})
				}
			}
			return ds
		})
		moves := []string{"j", "k", "G", "gg", "$", "0", "9000l", "5000h", "w", "gj", "gk", "zz", "zt", "zb", "<C-d>", "<C-u>", "80%", "20%"}
		for range 40 {
			k := moves[r.Intn(len(moves))]
			feed(e, k)
			w, h := 20+r.Intn(150), 5+r.Intn(40)
			g := NewGrid(w, h)
			e.Render(g)
			for y := range h - 2 {
				for x := range w {
					c := g.Cell(x, y)
					if c.Str >= "0" && c.Str <= "9" && c.Style == (Style{}) {
						t.Fatalf("seed %d, %s, %dx%d: %q at %d,%d isn't decorated", seed, k, w, h, c.Str, x, y)
					}
				}
			}
			if g.CursorX < 0 {
				t.Fatalf("seed %d, %s, %dx%d: no cursor", seed, k, w, h)
			}
		}
	}
}
