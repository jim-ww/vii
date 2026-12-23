//go:build cgo

package treesitter

import (
	"context"

	ts "github.com/tree-sitter/go-tree-sitter"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/highlight"
	"github.com/jim-ww/vii/text"
)

// session keeps a parser and the last tree of one buffer, so edits are
// reparsed incrementally.
type session struct {
	g      *grammar
	parser *ts.Parser
	tree   *ts.Tree
	buf    []byte
}

// NewSession starts an incremental session.
func (e *Engine) NewSession(lang string) (highlight.Session, error) {
	g := e.grammar(lang)
	if g.err != nil {
		return nil, g.err
	}
	p := ts.NewParser()
	if err := p.SetLanguage(g.lang); err != nil {
		p.Close()
		return nil, err
	}
	return &session{g: g, parser: p, buf: make([]byte, 64<<10)}, nil
}

// point returns the tree-sitter position of off in t.
func point(t text.Text, off int64) ts.Point {
	line, _ := t.LineOf(off)
	start, _ := t.LineStart(line)
	return ts.Point{Row: uint(line), Column: uint(off - start)}
}

// Update tells the tree about the edits and reparses t, reusing the
// unchanged parts of the old tree. Positions (rows and columns) of the
// edits are computed on t, which is exact for the edit ends and close
// enough for tree-sitter's bookkeeping otherwise; bytes are exact.
func (s *session) Update(ctx context.Context, t text.Text, edits []text.Edit) error {
	if s.tree != nil {
		for _, e := range edits {
			start := uint(e.Off)
			sp := point(t, min(e.Off, t.Size()))
			np := point(t, min(e.Off+e.Ins, t.Size()))
			s.tree.Edit(&ts.InputEdit{
				StartByte: start, OldEndByte: start + uint(e.Del), NewEndByte: start + uint(e.Ins),
				StartPosition: sp, OldEndPosition: ts.Point{Row: sp.Row, Column: sp.Column + uint(e.Del)}, NewEndPosition: np,
			})
		}
	}
	tree := s.parser.ParseWithOptions(func(i int, _ ts.Point) []byte {
		if int64(i) >= t.Size() {
			return nil
		}
		n, _ := t.ReadAt(s.buf, int64(i))
		return s.buf[:n]
	}, s.tree, &ts.ParseOptions{ProgressCallback: func(ts.ParseState) bool { return ctx.Err() != nil }})
	if tree == nil {
		// Cancelled: the old tree no longer matches the text; start over
		// next time.
		if s.tree != nil {
			s.tree.Close()
			s.tree = nil
		}
		return ctx.Err()
	}
	if s.tree != nil {
		s.tree.Close()
	}
	s.tree = tree
	return nil
}

// Spans runs the highlight query on r only.
func (s *session) Spans(ctx context.Context, t text.Text, r editor.Range) ([]highlight.Span, error) {
	if s.tree == nil || r.End <= r.Start {
		return nil, nil
	}
	// Predicates (#match?, #eq?) read node text by absolute offsets.
	src, err := t.Bytes(0, t.Size())
	if err != nil {
		return nil, err
	}
	return runQuery(ctx, s.g, s.tree, src, uint(r.Start), uint(r.End))
}

func (s *session) Close() {
	if s.tree != nil {
		s.tree.Close()
	}
	s.parser.Close()
}

// runQuery paints captures within [from, to) and returns them as spans.
// Where captures overlap, an inner capture wins over an enclosing one,
// and for the same node the earlier pattern wins.
func runQuery(ctx context.Context, g *grammar, tree *ts.Tree, src []byte, from, to uint) ([]highlight.Span, error) {
	qc := ts.NewQueryCursor()
	defer qc.Close()
	qc.SetByteRange(from, to)
	paint := make([]highlight.Token, to-from)
	captures := qc.Captures(g.query, tree.RootNode(), src)
	var lastStart, lastEnd uint = 1<<63 - 1, 0
	for n := 0; ; n++ {
		m, idx := captures.Next()
		if m == nil {
			break
		}
		if n%4096 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		c := m.Captures[idx]
		tok := g.tokens[c.Index]
		start, end := c.Node.StartByte(), c.Node.EndByte()
		if start == lastStart && end == lastEnd {
			continue
		}
		lastStart, lastEnd = start, end
		if tok == highlight.None {
			continue
		}
		for i := max(start, from); i < end && i < to; i++ {
			paint[i-from] = tok
		}
	}
	var spans []highlight.Span
	for i := 0; i < len(paint); {
		j := i + 1
		for j < len(paint) && paint[j] == paint[i] {
			j++
		}
		if paint[i] != highlight.None {
			spans = append(spans, highlight.Span{Start: int64(from) + int64(i), End: int64(from) + int64(j), Token: paint[i]})
		}
		i = j
	}
	return spans, nil
}
