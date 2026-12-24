//go:build cgo

package treesitter

import (
	"context"
	"embed"
	"fmt"
	"strings"
	"sync"

	ts "github.com/tree-sitter/go-tree-sitter"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/fold"
	"github.com/jim-ww/vii/text"
)

//go:embed queries/*/folds.scm
var foldFS embed.FS

// foldGrammar is a language's grammar and fold query; nil query when no
// fold query applies to it.
type foldGrammar struct {
	lang  *ts.Language
	query *ts.Query
	err   error
}

var (
	foldMu    sync.Mutex
	foldCache = map[string]*foldGrammar{}
)

// foldsFor returns lang's fold query: the folds.scm files of its query
// languages, in order.
func foldsFor(lang string) *foldGrammar {
	foldMu.Lock()
	defer foldMu.Unlock()
	if g := foldCache[lang]; g != nil {
		return g
	}
	def, ok := grammars[lang]
	g := &foldGrammar{}
	foldCache[lang] = g
	if !ok {
		return g
	}
	var src strings.Builder
	for _, q := range def.queries {
		if b, err := foldFS.ReadFile("queries/" + q + "/folds.scm"); err == nil {
			src.Write(b)
			src.WriteByte('\n')
		}
	}
	if src.Len() == 0 {
		return g
	}
	g.lang = ts.NewLanguage(def.lang())
	q, err := ts.NewQuery(g.lang, src.String())
	if err != nil {
		g.err = fmt.Errorf("tree-sitter %s folds: %v", lang, err)
		return g
	}
	g.query = q
	return g
}

// Folds returns a package adding the "treesitter" fold source
// (foldmethod=treesitter): the nodes its languages' folds.scm capture as
// @fold, found by parsing in the background. Languages without a fold
// query fall back to indent folds.
func Folds() editor.Package {
	return editor.PackageFunc("treesitter-folds", func(e *editor.Editor) error {
		fold.AddSource(e, "treesitter", foldSource)
		return nil
	})
}

func foldSource(c *editor.Context, b *editor.Buffer, done func([]editor.LineRange, bool)) {
	l := b.Language()
	if l == nil {
		done(nil, false)
		return
	}
	g := foldsFor(l.Name)
	if g.query == nil {
		if g.err != nil {
			c.Message("%v", g.err)
		}
		done(nil, false)
		return
	}
	editor.Go(c, editor.TaskOptions{Name: "tree-sitter folds", Source: "treesitter-folds", Buffer: b, Key: "treesitter-folds", Policy: editor.DiscardIfChanged},
		func(ctx context.Context, t text.Text) ([]editor.LineRange, error) { return findFolds(ctx, g, t) },
		func(c *editor.Context, ranges []editor.LineRange, err error) {
			if err != nil {
				done(nil, false)
				return
			}
			done(ranges, true)
		})
}

// findFolds parses t and returns the lines of the nodes captured.
func findFolds(ctx context.Context, g *foldGrammar, t text.Text) ([]editor.LineRange, error) {
	parser := ts.NewParser()
	defer parser.Close()
	if err := parser.SetLanguage(g.lang); err != nil {
		return nil, err
	}
	src, err := t.Bytes(0, t.Size())
	if err != nil {
		return nil, err
	}
	tree := parser.ParseWithOptions(func(i int, _ ts.Point) []byte {
		if i >= len(src) {
			return nil
		}
		return src[i:min(i+64<<10, len(src))]
	}, nil, &ts.ParseOptions{ProgressCallback: func(ts.ParseState) bool { return ctx.Err() != nil }})
	if tree == nil {
		return nil, ctx.Err()
	}
	defer tree.Close()
	qc := ts.NewQueryCursor()
	defer qc.Close()
	captures := qc.Captures(g.query, tree.RootNode(), src)
	seen := map[editor.LineRange]bool{}
	var out []editor.LineRange
	for n := 0; ; n++ {
		m, idx := captures.Next()
		if m == nil {
			break
		}
		if n%4096 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		node := m.Captures[idx].Node
		first, end := node.StartPosition(), node.EndPosition()
		last := int64(end.Row)
		if end.Column == 0 && end.Row > first.Row {
			last-- // ends at the start of the next line
		}
		r := editor.LineRange{First: int64(first.Row), Last: last}
		if r.Last > r.First && !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	return out, nil
}
