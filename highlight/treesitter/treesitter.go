//go:build cgo

// Package treesitter is a highlighting engine using tree-sitter parsers
// (cgo). Built without cgo, it supports no languages, so a Chain falls
// through to the next engine.
package treesitter

import (
	"context"
	"embed"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unsafe"

	ts "github.com/tree-sitter/go-tree-sitter"

	"github.com/jim-ww/vii/highlight"
)

//go:embed queries/*/highlights.scm
var queryFS embed.FS

type grammarDef struct {
	lang    func() unsafe.Pointer
	queries []string
}

// grammars maps language names (package lang) to a grammar and the
// query languages whose highlights apply, in order.
var grammars = map[string]grammarDef{}

// Register adds a grammar for a language (package lang name): grammar
// returns the TSLanguage pointer, and queries name the highlight queries
// that apply, in order (see the queries directory). Grammar packages
// call it from init.
func Register(language string, grammar func() unsafe.Pointer, queries ...string) {
	grammars[language] = grammarDef{grammar, queries}
}

// Languages returns the languages with a registered grammar.
func Languages() []string {
	out := make([]string, 0, len(grammars))
	for l := range grammars {
		out = append(out, l)
	}
	slices.Sort(out)
	return out
}

// Engine highlights with tree-sitter. Safe for concurrent use.
type Engine struct {
	mu    sync.Mutex
	cache map[string]*grammar
}

var _ highlight.Engine = (*Engine)(nil)

type grammar struct {
	lang   *ts.Language
	query  *ts.Query
	tokens []highlight.Token // per capture index
	err    error
}

// New returns an engine.
func New() *Engine { return &Engine{cache: map[string]*grammar{}} }

func (*Engine) Name() string { return "tree-sitter" }

func (*Engine) Supports(lang string) bool {
	_, ok := grammars[lang]
	return ok
}

// query returns a query language's highlights with inherited queries
// prepended.
func query(name string, seen map[string]bool) string {
	if seen[name] {
		return ""
	}
	seen[name] = true
	b, err := queryFS.ReadFile("queries/" + name + "/highlights.scm")
	if err != nil {
		return ""
	}
	src := string(b)
	var out strings.Builder
	if first, _, _ := strings.Cut(src, "\n"); strings.HasPrefix(first, "; inherits:") {
		for p := range strings.SplitSeq(strings.TrimPrefix(first, "; inherits:"), ",") {
			out.WriteString(query(strings.TrimSpace(p), seen))
		}
	}
	out.WriteString(src)
	out.WriteByte('\n')
	return out.String()
}

func (e *Engine) grammar(lang string) *grammar {
	e.mu.Lock()
	defer e.mu.Unlock()
	if g := e.cache[lang]; g != nil {
		return g
	}
	def := grammars[lang]
	g := &grammar{lang: ts.NewLanguage(def.lang())}
	var src strings.Builder
	seen := map[string]bool{}
	for _, q := range def.queries {
		src.WriteString(query(q, seen))
	}
	q, qerr := ts.NewQuery(g.lang, src.String())
	if qerr != nil {
		g.err = fmt.Errorf("tree-sitter %s query: %v", lang, qerr)
	} else {
		g.query = q
		for _, name := range q.CaptureNames() {
			g.tokens = append(g.tokens, captureToken(name))
		}
	}
	e.cache[lang] = g
	return g
}

// Highlight parses src and runs the highlight query. Where captures
// overlap, an inner capture wins over an enclosing one, and for the same
// node the earlier pattern wins.
func (e *Engine) Highlight(ctx context.Context, lang string, src []byte) ([]highlight.Span, error) {
	g := e.grammar(lang)
	if g.err != nil {
		return nil, g.err
	}
	parser := ts.NewParser()
	defer parser.Close()
	if err := parser.SetLanguage(g.lang); err != nil {
		return nil, err
	}
	tree := parse(ctx, parser, src)
	if tree == nil {
		return nil, ctx.Err()
	}
	defer tree.Close()
	return runQuery(ctx, g, tree, src, 0, uint(len(src)))
}

// captureToken maps a capture name (@keyword.function, @string.escape)
// to the shared vocabulary.
func captureToken(name string) highlight.Token {
	switch {
	case name == "variable.builtin" || name == "constant.builtin" || name == "function.builtin" || name == "type.builtin" || name == "module.builtin":
		return highlight.Builtin
	case name == "string.escape" || name == "escape":
		return highlight.Escape
	case name == "string.regexp" || name == "string.regex":
		return highlight.Regexp
	case name == "string.special.key":
		return highlight.Property
	case name == "variable.parameter" || name == "parameter":
		return highlight.Variable
	}
	first, _, _ := strings.Cut(name, ".")
	switch first {
	case "keyword", "conditional", "repeat", "include", "exception", "storageclass":
		return highlight.Keyword
	case "function", "method", "constructor":
		return highlight.Function
	case "type":
		return highlight.Type
	case "string", "character":
		return highlight.String
	case "number", "float":
		return highlight.Number
	case "boolean", "constant":
		return highlight.Constant
	case "comment":
		return highlight.Comment
	case "operator":
		return highlight.Operator
	case "punctuation", "delimiter":
		return highlight.Punctuation
	case "property", "field":
		return highlight.Property
	case "tag":
		return highlight.Tag
	case "attribute":
		return highlight.Attribute
	case "module", "namespace":
		return highlight.Namespace
	case "label", "preproc", "define", "macro":
		return highlight.Preproc
	case "markup", "text":
		switch {
		case strings.Contains(name, "heading") || strings.Contains(name, "title"):
			return highlight.Heading
		case strings.Contains(name, "strong"):
			return highlight.Strong
		case strings.Contains(name, "italic") || strings.Contains(name, "emphasis"):
			return highlight.Emphasis
		case strings.Contains(name, "link") || strings.Contains(name, "uri"):
			return highlight.Link
		case strings.Contains(name, "raw") || strings.Contains(name, "literal"):
			return highlight.Code
		}
	}
	return highlight.None
}

// parse parses src in chunks, giving up when ctx is done (nil then).
func parse(ctx context.Context, parser *ts.Parser, src []byte) *ts.Tree {
	return parser.ParseWithOptions(func(i int, _ ts.Point) []byte {
		if i >= len(src) {
			return nil
		}
		return src[i:min(i+64<<10, len(src))]
	}, nil, &ts.ParseOptions{ProgressCallback: func(ts.ParseState) bool { return ctx.Err() != nil }})
}
