// Package fold adds vim's folds: runs of lines shown as one line (the
// core's hidden lines, Buffer.SetHidden). A buffer's folds are line
// ranges kept as marks, so they follow edits; each is open or closed.
// They are made by hand with zf (Method "manual"), or found again after
// changes by indentation ("indent") or a source another package adds
// with AddSource ("lsp", "treesitter").
//
// Folds belong to the buffer: every window on it shows the same ones.
// The cursor landing in a closed fold opens it (vim's foldopen), except
// after gg and G, which stop on the fold's first line.
package fold

import (
	"cmp"
	"slices"
	"sort"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

// Config configures folding.
type Config struct {
	// Method is where folds come from (vim's foldmethod): "manual" (or
	// empty) for zf, "indent", or a source added with AddSource, which
	// falls back to indent where it can't serve a buffer.
	Method string
	// Level is the depth past which found folds start closed
	// (foldlevel): 0 closes all, a large number none.
	Level int
}

// Defaults: manual folds.
func Defaults() Config { return Config{Method: "manual"} }

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// fold is a range of lines: from the line of start to the line of end.
type fold struct {
	start, end text.Mark
	closed     bool
}

// buffer is a buffer's folds.
type buffer struct {
	b     *editor.Buffer
	folds []fold // by start
	// level is vim's foldlevel: zm and zr close and open folds deeper
	// than it.
	level int
	// disabled shows every fold open (zn, zi; vim's nofoldenable).
	disabled bool
	// found: folds have been found once (the first time, those deeper
	// than the level start closed).
	found bool
	// asked is the version folds were last asked for, if askedAny.
	asked    uint64
	askedAny bool

	// The hidden lines, for the version and gen they were made for.
	hidden   *editor.HiddenLines
	shut     []fold // the closed folds, for cacheGen
	cacheVer uint64
	cacheGen int
	gen      int
	cached   bool
}

// changed invalidates the hidden lines after folds open, close or
// change.
func (f *buffer) changed() { f.gen++ }

// state is the editor's folding.
type state struct {
	installed bool
	method    string
	level     int
	sources   map[string]Source
	bufs      map[*editor.Buffer]*buffer
}

type key struct{}

func of(e *editor.Editor) *state {
	return e.Shared(key{}, func() any {
		return &state{sources: map[string]Source{}, bufs: map[*editor.Buffer]*buffer{}}
	}).(*state)
}

// buf returns b's folds.
func (s *state) buf(b *editor.Buffer) *buffer {
	f := s.bufs[b]
	if f == nil {
		f = &buffer{b: b, level: s.level}
		s.bufs[b] = f
		b.SetHidden(f.hiddenLines)
	}
	return f
}

// Bundle installs folding: the z commands, :fold :foldopen :foldclose,
// and :set foldmethod foldlevel foldenable.
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("fold", func(e *editor.Editor) error {
		s := of(e)
		s.installed, s.method, s.level = true, cfg.Method, max(cfg.Level, 0)
		for _, b := range e.Buffers() {
			s.buf(b)
		}
		e.Subscribe(func(c *editor.Context, ev editor.Event) {
			switch ev := ev.(type) {
			case editor.BufferOpened:
				s.buf(ev.Buffer)
			case editor.BufferClosed:
				delete(s.bufs, ev.Buffer)
			case editor.BufferShown:
				s.check(c)
			case editor.CommandDone:
				s.adjust(c, ev.Motion)
			}
		})
		s.addSettings(e)
		s.check(e.Context())
		return install(e)
	})
}

// manual reports whether folds are made by hand.
func (s *state) manual() bool { return s.method == "" || s.method == "manual" }

// lines returns the lines of f.
func (f *buffer) lines(fd fold) (editor.LineRange, bool) {
	m := f.b.Marks()
	s, ok1 := m.Get(fd.start)
	e, ok2 := m.Get(fd.end)
	if !ok1 || !ok2 || e < s {
		return editor.LineRange{}, false
	}
	t := f.b.Text()
	first, err1 := t.LineOf(s)
	last, err2 := t.LineOf(e)
	if err1 != nil || err2 != nil {
		return editor.LineRange{}, false
	}
	return editor.LineRange{First: first, Last: last}, true
}

// hiddenLines returns the closed folds' lines, for Buffer.SetHidden.
func (f *buffer) hiddenLines() *editor.HiddenLines {
	if f.disabled || len(f.folds) == 0 {
		return nil
	}
	v := f.b.Version()
	if f.cached && f.cacheVer == v && f.cacheGen == f.gen {
		return f.hidden
	}
	if !f.cached || f.cacheGen != f.gen {
		f.shut = f.shut[:0]
		for _, fd := range f.folds {
			if fd.closed {
				f.shut = append(f.shut, fd)
			}
		}
	}
	f.hidden = nil
	if len(f.shut) > 0 {
		var runs []editor.LineRange
		for _, fd := range f.shut {
			if r, ok := f.lines(fd); ok {
				runs = append(runs, r)
			}
		}
		f.hidden = editor.NewHiddenLines(runs)
	}
	f.cacheVer, f.cacheGen, f.cached = v, f.gen, true
	return f.hidden
}

// closedAt returns the outermost closed fold holding line.
func (f *buffer) closedAt(line int64) (editor.LineRange, bool) {
	return f.hiddenLines().At(line)
}

// hiddenLine reports whether line is inside a closed fold, past its
// first line.
func (f *buffer) hiddenLine(line int64) bool {
	r, ok := f.closedAt(line)
	return ok && line > r.First
}

// at returns the indexes of the folds holding line, outermost first.
func (f *buffer) at(line int64) []int {
	t := f.b.Text()
	ls, err := t.LineStart(line)
	if err != nil {
		return nil
	}
	le := lineEnd(t, line)
	m := f.b.Marks()
	type hit struct {
		i          int
		start, end int64
	}
	var hits []hit
	for i, fd := range f.folds {
		s, ok1 := m.Get(fd.start)
		e, ok2 := m.Get(fd.end)
		if ok1 && ok2 && s <= le && e >= ls {
			hits = append(hits, hit{i, s, e})
		}
	}
	// Outer folds start earlier, or as early and end later.
	slices.SortStableFunc(hits, func(a, b hit) int {
		return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(b.end, a.end))
	})
	out := make([]int, len(hits))
	for i, h := range hits {
		out[i] = h.i
	}
	return out
}

// lineEnd returns the end of line (its line break, or the text's end).
func lineEnd(t text.Text, line int64) int64 {
	if s, err := t.LineStart(line + 1); err == nil && s > 0 {
		return s - 1
	}
	return t.Size()
}

// add adds a fold over lines first to last.
func (f *buffer) add(first, last int64, closed bool) {
	t := f.b.Text()
	s, err1 := t.LineStart(first)
	_, err2 := t.LineStart(last)
	if err1 != nil || err2 != nil {
		return
	}
	m := f.b.Marks()
	fd := fold{start: m.Add(s, text.Right), end: m.Add(lineEnd(t, last), text.Left), closed: closed}
	i := sort.Search(len(f.folds), func(i int) bool {
		o, _ := m.Get(f.folds[i].start)
		return o > s
	})
	f.folds = slices.Insert(f.folds, i, fd)
	f.changed()
}

// remove deletes the folds at the indexes.
func (f *buffer) remove(idx []int) {
	drop := map[int]bool{}
	var marks []text.Mark
	for _, i := range idx {
		drop[i] = true
		marks = append(marks, f.folds[i].start, f.folds[i].end)
	}
	f.b.Marks().RemoveMany(marks)
	out := f.folds[:0]
	for i, fd := range f.folds {
		if !drop[i] {
			out = append(out, fd)
		}
	}
	f.folds = out
	f.changed()
}

// all returns the indexes of every fold.
func (f *buffer) all() []int {
	out := make([]int, len(f.folds))
	for i := range out {
		out[i] = i
	}
	return out
}

// depths returns each fold's nesting depth (1 for outermost).
func (f *buffer) depths() []int {
	m := f.b.Marks()
	type iv struct {
		i          int
		start, end int64
	}
	ivs := make([]iv, 0, len(f.folds))
	for i, fd := range f.folds {
		s, ok1 := m.Get(fd.start)
		e, ok2 := m.Get(fd.end)
		if ok1 && ok2 {
			ivs = append(ivs, iv{i, s, e})
		}
	}
	slices.SortStableFunc(ivs, func(a, b iv) int {
		return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(b.end, a.end))
	})
	out := make([]int, len(f.folds))
	var stack []int64 // ends of the folds holding the current one
	for _, v := range ivs {
		for len(stack) > 0 && stack[len(stack)-1] < v.start {
			stack = stack[:len(stack)-1]
		}
		stack = append(stack, v.end)
		out[v.i] = len(stack)
	}
	return out
}

// applyLevel closes the folds deeper than level and opens the others.
func (f *buffer) applyLevel(level int) {
	f.level = max(level, 0)
	for i, d := range f.depths() {
		f.folds[i].closed = d > f.level
	}
	f.changed()
}

// maxDepth returns the deepest fold's depth.
func (f *buffer) maxDepth() int { return slices.Max(append(f.depths(), 0)) }

// span is a fold found, as the offsets of its start and end.
type span struct{ start, end int64 }

// spansOf returns the offsets of ranges of lines in t, outer folds first,
// dropping those not in t and of one line.
func spansOf(t text.Text, ranges []editor.LineRange) []span {
	slices.SortFunc(ranges, func(a, b editor.LineRange) int {
		return cmp.Or(cmp.Compare(a.First, b.First), cmp.Compare(b.Last, a.Last))
	})
	out := make([]span, 0, len(ranges))
	for _, r := range ranges {
		if r.Last <= r.First || r.First < 0 {
			continue
		}
		s, err1 := t.LineStart(r.First)
		_, err2 := t.LineStart(r.Last)
		if err1 == nil && err2 == nil {
			out = append(out, span{s, lineEnd(t, r.Last)})
		}
	}
	return out
}

// setSpans replaces the folds with those found for the buffer's current
// version. Only the folds that differ are made again: after an edit most
// have followed it. Folds starting on the same line as a closed one stay
// closed; the first time, those deeper than the level start closed.
func (f *buffer) setSpans(spans []span, level int) {
	m := f.b.Marks()
	same := func(fd fold, sp span) bool {
		s, ok1 := m.Get(fd.start)
		e, ok2 := m.Get(fd.end)
		return ok1 && ok2 && s == sp.start && e == sp.end
	}
	pre, old, now := 0, len(f.folds), len(spans)
	for pre < old && pre < now && same(f.folds[pre], spans[pre]) {
		pre++
	}
	for old > pre && now > pre && same(f.folds[old-1], spans[now-1]) {
		old--
		now--
	}
	if pre < old || pre < now {
		t := f.b.Text()
		closed := map[int64]bool{}
		var marks []text.Mark
		for _, fd := range f.folds[pre:old] {
			if s, ok := m.Get(fd.start); ok && fd.closed {
				closed[editor.LineStart(t, s)] = true
			}
			marks = append(marks, fd.start, fd.end)
		}
		m.RemoveMany(marks)
		starts, ends := make([]int64, now-pre), make([]int64, now-pre)
		for i, sp := range spans[pre:now] {
			starts[i], ends[i] = sp.start, sp.end
		}
		sm, em := m.AddMany(starts, text.Right), m.AddMany(ends, text.Left)
		made := make([]fold, now-pre)
		for i := range made {
			made[i] = fold{start: sm[i], end: em[i], closed: closed[starts[i]]}
		}
		f.folds = slices.Replace(f.folds, pre, old, made...)
		f.changed()
	}
	if !f.found {
		f.found = true
		f.applyLevel(level)
	}
}
