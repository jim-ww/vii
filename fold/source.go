package fold

import (
	"bufio"
	"context"
	"io"
	"time"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

// Source finds b's folds (lines from 0) and calls done on the main loop:
// ok false when it can't for this buffer, which then gets indent folds.
type Source func(c *editor.Context, b *editor.Buffer, done func(ranges []editor.LineRange, ok bool))

// AddSource registers a fold source under name, for Config.Method and
// :set foldmethod.
func AddSource(e *editor.Editor, name string, fn Source) {
	of(e).sources[name] = fn
}

// Refresh finds b's folds again soon: a source can serve it now (its
// language server started).
func Refresh(e *editor.Editor, b *editor.Buffer) {
	s := of(e)
	if f := s.bufs[b]; f != nil {
		f.askedAny = false
		if b == e.Window().Buffer() {
			s.check(e.Context())
		}
	}
}

// delay is how long after the last change folds are found again.
const delay = 300 * time.Millisecond

// maxPlaced is how many folds are placed in the text at once; more are in
// the background.
const maxPlaced = 500

// maxDepth bounds the nesting of indent folds.
const maxDepth = 20

// check finds the folds of the current buffer again if it changed: at
// once the first time, else after typing pauses.
func (s *state) check(c *editor.Context) {
	if !s.installed || s.manual() {
		return
	}
	b := c.Buffer()
	f := s.buf(b)
	if f.askedAny && f.asked == b.Version() {
		return
	}
	if !f.found {
		s.find(c, f)
		return
	}
	c.Debounce("folds", delay, func(c *editor.Context) {
		if c.Buffer() == b && f.asked != b.Version() {
			s.find(c, f)
		}
	})
}

// find asks the fold source for f's folds.
func (s *state) find(c *editor.Context, f *buffer) {
	b := f.b
	version := b.Version()
	f.asked, f.askedAny = version, true
	e := c.Editor()
	apply := func(ranges []editor.LineRange) {
		if b.Version() != version || s.bufs[b] != f {
			return // changed meanwhile; found again after the next pause
		}
		set := func(c *editor.Context, spans []span) {
			f.setSpans(spans, s.level)
			if c.Buffer() == b {
				toStart(c, f)
			}
		}
		if len(ranges) <= maxPlaced {
			set(e.Context(), spansOf(b.Text(), ranges))
			return
		}
		editor.Go(e.Context(), editor.TaskOptions{Name: "place folds", Source: "fold", Buffer: b, Key: "place-folds", Policy: editor.DiscardIfChanged},
			func(_ context.Context, t text.Text) ([]span, error) { return spansOf(t, ranges), nil },
			func(c *editor.Context, spans []span, err error) {
				if err == nil && s.bufs[b] == f && f.asked == version {
					set(c, spans)
				}
			})
	}
	src := s.sources[s.method]
	if s.method == "indent" || src == nil {
		indentFolds(c, b, apply)
		return
	}
	src(c, b, func(ranges []editor.LineRange, ok bool) {
		if !ok {
			indentFolds(e.Context(), b, apply)
			return
		}
		apply(ranges)
	})
}

// indentFolds finds folds by indentation in the background, as vim's
// foldmethod=indent: a line's level is its indent in shiftwidths, blank
// lines take the lower level of the lines around them, and each run of
// lines at a level or deeper is a fold.
func indentFolds(c *editor.Context, b *editor.Buffer, done func([]editor.LineRange)) {
	unit := b.Indent
	if unit == "" {
		unit = c.Editor().Indent
	}
	tw := max(b.TabWidth(), 1)
	sw := 0
	for _, ch := range unit {
		if ch == '\t' {
			sw += tw - sw%tw
		} else {
			sw++
		}
	}
	sw = max(sw, 1)
	editor.Go(c, editor.TaskOptions{Name: "indent folds", Source: "fold", Buffer: b, Key: "folds", Policy: editor.DiscardIfChanged},
		func(ctx context.Context, t text.Text) ([]editor.LineRange, error) {
			return indentRanges(ctx, t, sw, tw)
		},
		func(_ *editor.Context, ranges []editor.LineRange, err error) {
			if err == nil {
				done(ranges)
			}
		})
}

func indentRanges(ctx context.Context, t text.Text, sw, tw int) ([]editor.LineRange, error) {
	var levels []int
	sc := bufio.NewScanner(io.NewSectionReader(t, 0, t.Size()))
	sc.Buffer(make([]byte, 64<<10), 1<<30)
	for n := 0; sc.Scan(); n++ {
		if n%4096 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		line := sc.Bytes()
		width, blank := 0, true
		for _, ch := range line {
			if ch == ' ' {
				width++
			} else if ch == '\t' {
				width += tw - width%tw
			} else {
				blank = ch == '\r'
				break
			}
		}
		if blank {
			levels = append(levels, -1)
		} else {
			levels = append(levels, min(width/sw, maxDepth))
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	// Blank lines: the lower of the levels around them.
	prev := 0
	for i := range levels {
		if levels[i] != -1 {
			if levels[i] >= 0 {
				prev = levels[i]
			}
			continue
		}
		next := 0
		for j := i + 1; j < len(levels); j++ {
			if levels[j] >= 0 {
				next = levels[j]
				break
			}
		}
		for j := i; j < len(levels) && levels[j] < 0; j++ {
			levels[j] = -2 - min(prev, next) // marked, resolved below
		}
	}
	for i, l := range levels {
		if l <= -2 {
			levels[i] = -2 - l
		}
	}
	var out []editor.LineRange
	var open []int64 // start line of the fold at each level
	for i, l := range levels {
		for len(open) > l {
			out = append(out, editor.LineRange{First: open[len(open)-1], Last: int64(i - 1)})
			open = open[:len(open)-1]
		}
		for len(open) < l {
			open = append(open, int64(i))
		}
	}
	for len(open) > 0 {
		out = append(out, editor.LineRange{First: open[len(open)-1], Last: int64(len(levels) - 1)})
		open = open[:len(open)-1]
	}
	return out, nil
}
