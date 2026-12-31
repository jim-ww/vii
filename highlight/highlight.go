// Package highlight colors text by syntax. Engines (chroma, tree-sitter)
// turn text into spans of a shared token vocabulary; a palette maps
// tokens to styles, so colors stay the same whichever engine runs.
//
// Highlighting runs in the background on a snapshot. While it runs, or
// while edits arrive, the last result is shifted with each edit so colors
// stay in place. Files larger than the budget are highlighted around the
// visible part only.
package highlight

import (
	"bytes"
	"context"
	"reflect"
	"sort"
	"time"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

// Token is a kind of syntax element.
type Token uint8

const (
	None Token = iota
	Keyword
	Type
	Function
	String
	Number
	Constant
	Comment
	Operator
	Punctuation
	Variable
	Builtin
	Tag
	Attribute
	Namespace
	Property
	Preproc
	Escape
	Regexp
	Heading
	Emphasis
	Strong
	Link
	Code
	Added
	Deleted
	Changed
	Error
)

// Span is a highlighted byte range.
type Span struct {
	Start, End int64
	Token      Token
}

// Engine produces spans for a language.
type Engine interface {
	Name() string
	// Supports reports whether the engine can highlight the language.
	Supports(lang string) bool
	// Highlight returns spans for src in order. src is a whole file or
	// a part of one starting at a line start.
	Highlight(ctx context.Context, lang string, src []byte) ([]Span, error)
}

// Session is per-buffer parse state of an incremental engine: it is
// told about edits and reparses only what changed, and computes spans for
// any region of its current tree. A session is used by one goroutine at
// a time.
type Session interface {
	// Update applies the edits made since the last update (in order)
	// and reparses t, the text after them. The first update parses t
	// from scratch.
	Update(ctx context.Context, t text.Text, edits []text.Edit) error
	// Spans returns spans within r of the text last passed to Update.
	Spans(ctx context.Context, t text.Text, r editor.Range) ([]Span, error)
	Close()
}

// Incremental is an engine that can keep sessions.
type Incremental interface {
	Engine
	// NewSession starts a session for a language the engine supports.
	NewSession(lang string) (Session, error)
}

// Chain tries engines in order: the first that supports a language
// highlights it, and if it fails the next one is tried.
func Chain(engines ...Engine) Engine { return chain(engines) }

type chain []Engine

func (c chain) Name() string { return "chain" }

func (c chain) Supports(lang string) bool {
	for _, e := range c {
		if e.Supports(lang) {
			return true
		}
	}
	return false
}

// NewSession starts a session with the first engine supporting lang, if
// it is incremental.
func (c chain) NewSession(lang string) (Session, error) {
	for _, e := range c {
		if !e.Supports(lang) {
			continue
		}
		if inc, ok := e.(Incremental); ok {
			return inc.NewSession(lang)
		}
		return nil, nil
	}
	return nil, nil
}

func (c chain) Highlight(ctx context.Context, lang string, src []byte) ([]Span, error) {
	var err error
	for _, e := range c {
		if !e.Supports(lang) {
			continue
		}
		var spans []Span
		if spans, err = e.Highlight(ctx, lang, src); err == nil {
			return spans, nil
		}
	}
	return nil, err
}

// Palette maps tokens to styles.
type Palette map[Token]editor.Style

var tokenNames = [...]string{
	None: "", Keyword: "keyword", Type: "type", Function: "function", String: "string", Number: "number",
	Constant: "constant", Comment: "comment", Operator: "operator", Punctuation: "punctuation",
	Variable: "variable", Builtin: "builtin", Tag: "tag", Attribute: "attribute", Namespace: "namespace",
	Property: "property", Preproc: "preproc", Escape: "escape", Regexp: "regexp", Heading: "heading",
	Emphasis: "emphasis", Strong: "strong", Link: "link", Code: "code", Added: "added", Deleted: "deleted",
	Changed: "changed", Error: "error",
}

// String returns the token's name, the key of its style in
// editor.Theme.Syntax.
func (t Token) String() string {
	if int(t) < len(tokenNames) {
		return tokenNames[t]
	}
	return ""
}

// FromTheme returns the palette of a theme's Syntax styles.
func FromTheme(th *editor.Theme) Palette {
	p := Palette{}
	for t, name := range tokenNames {
		if st, ok := th.Syntax[name]; ok && name != "" {
			p[Token(t)] = st
		}
	}
	return p
}

// Config configures the highlighter.
type Config struct {
	Engine Engine
	// Palette overrides the theme's Syntax styles if set.
	Palette Palette
	// MaxSize is the largest file highlighted whole; larger files are
	// highlighted around the visible part.
	MaxSize int64
	// Margin is how much text around the visible part is highlighted
	// in large files.
	Margin int64
	// Delay is how long to wait after an edit before highlighting again.
	Delay time.Duration
	// SlowMaxSize and SlowMargin replace MaxSize and Margin for engines
	// that highlight from scratch every time (chroma): larger files are
	// highlighted around the visible part only.
	SlowMaxSize, SlowMargin int64
}

// Defaults returns a configuration using engine.
func Defaults(engine Engine) Config {
	return Config{Engine: engine, MaxSize: 4 << 20, Margin: 64 << 10, Delay: 15 * time.Millisecond, SlowMaxSize: 64 << 10, SlowMargin: 16 << 10}
}

// state is a buffer's highlighting.
type state struct {
	spans []Span // in the buffer's current coordinates
	// region is the part highlighted (the whole text for files within
	// MaxSize); requested is the region of a running task.
	region, requested editor.Range
	whole             bool

	// Incremental engines: one session per buffer, updated by one
	// worker at a time.
	session Session
	pending []text.Edit // edits not yet given to the session
	since   []text.Edit // edits made while the worker runs, applied to its result
	running bool
	dirty   bool
	want    editor.Range // region the decorator last needed
}

type highlighter struct {
	cfg    Config
	states map[*editor.Buffer]*state
	// The palette from the theme, rebuilt when the theme's Syntax map
	// changes.
	themeSyntax map[string]editor.Style
	themePal    Palette
}

// Bundle installs highlighting.
func Bundle(engines ...Engine) editor.Package { return Defaults(Chain(engines...)).Bundle() }

// Bundle installs highlighting with this configuration.
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("highlight", func(e *editor.Editor) error {
		h := &highlighter{cfg: cfg, states: map[*editor.Buffer]*state{}}
		e.Subscribe(h.event)
		e.AddDecorator("highlight", h.decorate)
		e.AddHealthCheck("highlight", h.health)
		for _, b := range e.Buffers() {
			h.start(e, b)
		}
		return nil
	})
}

// health describes how the current buffer is highlighted, for :health.
func (h *highlighter) health(c *editor.Context) []string {
	b := c.Buffer()
	lang, ok := h.lang(b)
	if !ok {
		return []string{"✗ no engine for this language"}
	}
	name := h.cfg.Engine.Name()
	if ch, isChain := h.cfg.Engine.(chain); isChain {
		for _, e := range ch {
			if e.Supports(lang) {
				name = e.Name()
				break
			}
		}
	}
	st := h.states[b]
	switch {
	case st == nil:
		return []string{name + ": not started"}
	case st.session != nil:
		return []string{"✓ " + name + ", incremental"}
	case st.whole:
		return []string{"✓ " + name + ", whole file"}
	}
	return []string{"✓ " + name + ", around the visible part (file over the size for whole-file highlighting)"}
}

func (h *highlighter) lang(b *editor.Buffer) (string, bool) {
	l := b.Language()
	if l == nil || h.cfg.Engine == nil || !h.cfg.Engine.Supports(l.Name) {
		return "", false
	}
	return l.Name, true
}

func (h *highlighter) start(e *editor.Editor, b *editor.Buffer) {
	if _, ok := h.lang(b); !ok {
		return
	}
	st := &state{}
	h.states[b] = st
	if inc, ok := h.cfg.Engine.(Incremental); ok && b.Text().Size() <= h.cfg.MaxSize {
		lang, _ := h.lang(b)
		if s, err := inc.NewSession(lang); err == nil && s != nil {
			st.session = s
			st.want = editor.Range{Start: 0, End: min(b.Text().Size(), h.cfg.Margin)}
			h.work(e, b, st)
			return
		}
	}
	if b.Text().Size() <= h.slowMax() {
		st.whole = true
		h.run(e, b, editor.Range{Start: 0, End: b.Text().Size()})
	}
}

// drop forgets a buffer's state, closing its session unless a task
// still uses it.
func (h *highlighter) drop(b *editor.Buffer) {
	if st := h.states[b]; st != nil && st.session != nil && !st.running {
		st.session.Close()
	}
	delete(h.states, b)
}

func (h *highlighter) event(c *editor.Context, ev editor.Event) {
	switch ev := ev.(type) {
	case editor.BufferOpened:
		h.start(c.Editor(), ev.Buffer)
	case editor.LanguageChanged:
		h.drop(ev.Buffer)
		h.start(c.Editor(), ev.Buffer)
	case editor.BufferClosed:
		h.drop(ev.Buffer)
	case editor.BufferChanged:
		st := h.states[ev.Buffer]
		if st == nil {
			return
		}
		st.shift(ev.Edits)
		b := ev.Buffer
		if st.session != nil {
			st.pending = append(st.pending, ev.Edits...)
			if st.running {
				st.since = append(st.since, ev.Edits...)
			}
			st.want = shiftRange(st.want, ev.Edits)
			c.Debounce("highlight", h.cfg.Delay, func(c *editor.Context) {
				if h.states[b] == st {
					h.work(c.Editor(), b, st)
				}
			})
			return
		}
		st.whole = b.Text().Size() <= h.slowMax()
		c.Debounce("highlight", h.cfg.Delay, func(c *editor.Context) {
			if h.states[b] != st {
				return
			}
			if st.whole {
				h.run(c.Editor(), b, editor.Range{Start: 0, End: b.Text().Size()})
			} else {
				h.run(c.Editor(), b, st.region)
			}
		})
	}
}

// shift moves spans through edits, dropping spans touched by them. Many
// edits at once (multi-cursor) drop everything after the first edit
// until the next highlight.
func (st *state) shift(edits []text.Edit) {
	if len(edits) > 16 {
		first := edits[0].Off
		for _, e := range edits {
			first = min(first, e.Off)
		}
		i := sort.Search(len(st.spans), func(i int) bool { return st.spans[i].End > first })
		st.spans = st.spans[:i]
		st.region.End = min(st.region.End, first)
		return
	}
	for _, ed := range edits {
		delta := ed.Ins - ed.Del
		end := ed.Off + ed.Del
		out := st.spans[:0]
		for _, s := range st.spans {
			switch {
			case s.End <= ed.Off:
				out = append(out, s)
			case s.Start >= end:
				s.Start += delta
				s.End += delta
				out = append(out, s)
			case s.Start < ed.Off && s.End >= end:
				// The edit is inside the span (typing in a string): it
				// grows or shrinks with it.
				s.End += delta
				out = append(out, s)
			}
		}
		st.spans = out
		if st.region.End >= ed.Off {
			st.region.End = max(st.region.End+delta, ed.Off)
		}
	}
}

// shiftRange moves a range through edits.
func shiftRange(r editor.Range, edits []text.Edit) editor.Range {
	for _, e := range edits {
		r.Start = text.Transform(r.Start, text.Left, e)
		r.End = text.Transform(r.End, text.Right, e)
	}
	return r
}

// work runs the buffer's session worker: apply pending edits, reparse,
// and compute spans for the wanted region. One run at a time; a request
// during a run starts another when it ends.
func (h *highlighter) work(e *editor.Editor, b *editor.Buffer, st *state) {
	if st.running {
		st.dirty = true
		return
	}
	st.running, st.dirty = true, false
	edits := st.pending
	st.pending, st.since = nil, nil
	want := st.want
	editor.Go(e.Context(), editor.TaskOptions{
		Name: "highlight " + b.DisplayName(), Source: "highlight", Buffer: b,
	}, func(ctx context.Context, t text.Text) ([]Span, error) {
		if err := st.session.Update(ctx, t, edits); err != nil {
			return nil, err
		}
		want.End = min(want.End, t.Size())
		return st.session.Spans(ctx, t, want)
	}, func(c *editor.Context, spans []Span, err error) {
		st.running = false
		if h.states[b] != st {
			st.session.Close()
			return
		}
		if err == nil {
			res := &state{spans: spans, region: want}
			res.shift(st.since) // edits made while it ran
			st.spans, st.region = res.spans, res.region
		}
		st.since = nil
		if st.dirty || len(st.pending) > 0 {
			h.work(c.Editor(), b, st)
		}
	})
}

// run highlights region r of b in the background.
func (h *highlighter) run(e *editor.Editor, b *editor.Buffer, r editor.Range) {
	lang, ok := h.lang(b)
	st := h.states[b]
	if !ok || st == nil {
		return
	}
	st.requested = r
	engine := h.cfg.Engine
	editor.Go(e.Context(), editor.TaskOptions{
		Name: "highlight " + b.DisplayName(), Source: "highlight", Buffer: b, Key: "highlight", Policy: editor.DiscardIfChanged,
	}, func(ctx context.Context, t text.Text) ([]Span, error) {
		end := min(r.End, t.Size())
		src, err := t.Bytes(r.Start, end-r.Start)
		if err != nil {
			return nil, err
		}
		spans, err := engine.Highlight(ctx, lang, src)
		for i := range spans {
			spans[i].Start += r.Start
			spans[i].End += r.Start
		}
		return spans, err
	}, func(c *editor.Context, spans []Span, err error) {
		if err != nil || h.states[b] != st {
			return
		}
		st.spans, st.region, st.requested = spans, r, editor.Range{}
	})
}

// decorate returns the visible spans; for large files it requests the
// region around the visible part when needed.
func (h *highlighter) decorate(c *editor.Context, w *editor.Window, vis editor.Range) []editor.Decoration {
	b := w.Buffer()
	st := h.states[b]
	if st == nil {
		return nil
	}
	if st.session != nil {
		if vis.Start < st.region.Start || vis.End > st.region.End {
			t := b.Text()
			st.want = editor.Range{Start: max(vis.Start-h.cfg.Margin, 0), End: min(vis.End+h.cfg.Margin, t.Size())}
			h.work(c.Editor(), b, st)
		}
	} else if !st.whole && (vis.Start < st.region.Start || vis.End > st.region.End) && st.requested == (editor.Range{}) {
		t := b.Text()
		m := h.slowMargin()
		start := partStart(t, max(vis.Start-m, 0), vis.Start)
		h.run(c.Editor(), b, editor.Range{Start: start, End: min(vis.End+m, t.Size())})
	}
	palette := h.cfg.Palette
	if palette == nil {
		th := &c.Editor().Theme
		if h.themePal == nil || reflect.ValueOf(th.Syntax).UnsafePointer() != reflect.ValueOf(h.themeSyntax).UnsafePointer() {
			h.themeSyntax, h.themePal = th.Syntax, FromTheme(th)
		}
		palette = h.themePal
	}
	var styles [256]editor.Style
	var has [256]bool
	for t, st := range palette {
		styles[t], has[t] = st, true
	}
	i := sort.Search(len(st.spans), func(i int) bool { return st.spans[i].End > vis.Start })
	j := i + sort.Search(len(st.spans)-i, func(k int) bool { return st.spans[i+k].Start >= vis.End })
	out := make([]editor.Decoration, 0, j-i)
	for ; i < j; i++ {
		s := st.spans[i]
		if !has[s.Token] {
			continue
		}
		style := styles[s.Token]
		out = append(out, editor.Decoration{Kind: editor.Highlight, Range: editor.Range{Start: s.Start, End: s.End}, Style: style, Priority: -10})
	}
	return out
}

// partStart returns where to start highlighting a part of t from off, not
// past limit: the start of off's line, or if that is far back (minified
// code) after a separator that is unlikely to be inside a string.
func partStart(t text.Text, off, limit int64) int64 {
	if start := editor.LineStart(t, off); off-start <= maxLineBack {
		return start
	}
	b, err := t.Bytes(off, limit-off)
	if err != nil {
		return off
	}
	for _, sep := range []string{"},", "};", "><", ","} {
		if i := bytes.Index(b, []byte(sep)); i >= 0 {
			return off + int64(i) + 1
		}
	}
	return off
}

// maxLineBack is how far before the margin a line may start for the part
// to start with it.
const maxLineBack = 16 << 10

// slowMax and slowMargin are the limits for engines without sessions.
func (h *highlighter) slowMax() int64 {
	if h.cfg.SlowMaxSize > 0 {
		return min(h.cfg.SlowMaxSize, h.cfg.MaxSize)
	}
	return h.cfg.MaxSize
}

func (h *highlighter) slowMargin() int64 {
	if h.cfg.SlowMargin > 0 {
		return h.cfg.SlowMargin
	}
	return h.cfg.Margin
}
