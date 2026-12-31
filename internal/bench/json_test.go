package bench

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/fold"
	"github.com/jim-ww/vii/highlight"
	"github.com/jim-ww/vii/highlight/chroma"
	"github.com/jim-ww/vii/highlight/treesitter"
	_ "github.com/jim-ww/vii/highlight/treesitter/grammars/json"
	"github.com/jim-ww/vii/lang"
	"github.com/jim-ww/vii/options"
	"github.com/jim-ww/vii/pairs"
	"github.com/jim-ww/vii/text"
	"github.com/jim-ww/vii/x/cursorline"
	"github.com/jim-ww/vii/x/statusline"
	"github.com/jim-ww/vii/x/trailing"
	"github.com/jim-ww/vii/x/wordcomplete"
)

func jsonSource(size int, minified bool) []byte {
	var b bytes.Buffer
	nl, in := "\n", "\t"
	if minified {
		nl, in = "", ""
	}
	b.WriteString("[" + nl)
	for i := 0; b.Len() < size; i++ {
		fmt.Fprintf(&b, "%s{%s%s%s\"id\": %d,%s%s%s\"name\": \"user %d\",%s%s%s\"tags\": [\"a\", \"b\", true, null],%s%s%s\"score\": %d.5%s%s},%s",
			in, nl, in, in, i, nl, in, in, i, nl, in, in, nl, in, in, i*7, nl, in, nl)
	}
	b.WriteString("{}" + nl + "]\n")
	return b.Bytes()
}

func BenchmarkJSON(b *testing.B) {
	engines := []struct {
		name string
		pk   []editor.Package
	}{
		{"bare", nil},
		{"chroma", []editor.Package{lang.Bundle(), highlight.Bundle(chroma.Engine{})}},
		{"treesitter", []editor.Package{lang.Bundle(), highlight.Bundle(treesitter.New(), chroma.Engine{})}},
		{"ide", []editor.Package{options.Bundle(), lang.Bundle(), highlight.Bundle(treesitter.New(), chroma.Engine{}), treesitter.Folds(),
			fold.Config{Method: "treesitter", Level: 99}.Bundle(), pairs.Bundle(), statusline.Bundle(), cursorline.Bundle(), trailing.Bundle(), wordcomplete.Bundle()}},
	}
	for _, min := range []bool{false, true} {
		for _, en := range engines {
			for _, op := range []struct{ name, keys, setup string }{
				{"j k", "jk", ""}, {"w b", "wb", ""}, {"type", "x<BS>", "i"}, {"quote", "\"<BS>", "i"}, {"dd u", "ddu", ""}, {"percent", "%", ""}, {"scroll", "<C-d><C-u>", ""},
			} {
				b.Run(fmt.Sprintf("min=%v/%s/%s", min, en.name, op.name), func(b *testing.B) {
					src := jsonSource(5<<20, min)
					e := editor.New(editor.NewBuffer("bench.json", text.FromBytes(src)))
					if err := e.Use(en.pk...); err != nil {
						b.Fatal(err)
					}
					g := editor.NewGrid(200, 50)
					e.Window().SetSelections([]editor.Selection{editor.Cursor(int64(len(src) / 2))}, 0)
					e.Render(g)
					for range 30 {
						time.Sleep(50 * time.Millisecond)
						e.RunPosted()
						e.Render(g)
					}
					press(e, g, op.setup)
					ks, _ := editor.ParseKeys(op.keys)
					var worst time.Duration
					b.ResetTimer()
					for b.Loop() {
						for _, k := range ks {
							t := time.Now()
							e.Handle(k)
							e.RunPosted()
							e.Render(g)
							worst = max(worst, time.Since(t))
						}
					}
					b.ReportMetric(float64(b.Elapsed().Microseconds())/float64(b.N*len(ks)), "µs/key")
					b.ReportMetric(float64(worst.Microseconds()), "worst-µs")
				})
			}
		}
	}
}
