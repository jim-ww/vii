package editor

import (
	"bufio"
	"context"
	"io"
	"time"

	"github.com/jim-ww/vii/text"
)

// Fold sources find a buffer's folds for a FoldMethod other than
// "manual". "indent" is built in; packages add others ("lsp",
// "treesitter"). A source that can't serve a buffer (no language server
// for it) leaves it to the indent rules.

// FoldSource finds b's folds and calls done on the main loop: ok false
// when it can't for this buffer.
type FoldSource func(c *Context, b *Buffer, done func(ranges []FoldRange, ok bool))

// AddFoldSource registers a fold source under name, for FoldMethod.
func (e *Editor) AddFoldSource(name string, fn FoldSource) {
	if e.foldSources == nil {
		e.foldSources = map[string]FoldSource{}
	}
	e.foldSources[name] = fn
}

// RefreshFolds finds b's folds again soon: a fold source can serve it
// now (its language server started).
func (e *Editor) RefreshFolds(b *Buffer) {
	b.folds.askedAny = false
	if b == e.win.buf {
		e.checkFolds()
	}
}

// foldDelay is how long after the last change folds are found again.
const foldDelay = 300 * time.Millisecond

// maxFoldDepth bounds the nesting of indent folds.
const maxFoldDepth = 20

// checkFolds finds the folds of the current buffer again if it changed:
// at once the first time, else after typing pauses.
func (e *Editor) checkFolds() {
	b := e.win.buf
	if e.FoldMethod == "" || e.FoldMethod == "manual" || b.folds.askedAny && b.folds.asked == b.version {
		return
	}
	if !b.folds.found {
		e.findFolds(e.ctx(), b)
		return
	}
	e.ctx().Debounce("folds", foldDelay, func(c *Context) {
		if c.Buffer() == b && b.folds.asked != b.version {
			c.e.findFolds(c, b)
		}
	})
}

// findFolds asks the fold source for b's folds.
func (e *Editor) findFolds(c *Context, b *Buffer) {
	version := b.version
	b.folds.asked, b.folds.askedAny = version, true
	apply := func(ranges []FoldRange) {
		if b.version != version {
			return // changed meanwhile; found again after the next pause
		}
		b.setFoldRanges(ranges, e.FoldLevel)
		for _, w := range e.Windows() {
			if w.buf == b && w == e.win {
				e.ctx().toFoldStart()
			}
		}
	}
	src := e.foldSources[e.FoldMethod]
	if e.FoldMethod == "indent" || src == nil {
		e.indentFolds(c, b, apply)
		return
	}
	src(c, b, func(ranges []FoldRange, ok bool) {
		if !ok {
			e.indentFolds(e.ctx(), b, apply)
			return
		}
		apply(ranges)
	})
}

// indentFolds finds folds by indentation in the background, as vim's
// foldmethod=indent: a line's level is its indent in shiftwidths, blank
// lines take the lower level of the lines around them, and each run of
// lines at a level or deeper is a fold.
func (e *Editor) indentFolds(c *Context, b *Buffer, done func([]FoldRange)) {
	unit := b.Indent
	if unit == "" {
		unit = e.Indent
	}
	tw := b.TabWidth()
	_, sw := indentOf(unit, tw)
	sw = max(sw, 1)
	Go(c, TaskOptions{Name: "indent folds", Source: "folds", Buffer: b, Key: "folds", Policy: DiscardIfChanged},
		func(ctx context.Context, t text.Text) ([]FoldRange, error) {
			return indentRanges(ctx, t, sw, tw)
		},
		func(c *Context, ranges []FoldRange, err error) {
			if err == nil {
				done(ranges)
			}
		})
}

func indentRanges(ctx context.Context, t text.Text, sw, tw int) ([]FoldRange, error) {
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
			levels = append(levels, min(width/sw, maxFoldDepth))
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
	var out []FoldRange
	var open []int64 // start line of the fold at each level
	for i, l := range levels {
		for len(open) > l {
			out = append(out, FoldRange{open[len(open)-1], int64(i - 1)})
			open = open[:len(open)-1]
		}
		for len(open) < l {
			open = append(open, int64(i))
		}
	}
	for len(open) > 0 {
		out = append(out, FoldRange{open[len(open)-1], int64(len(levels) - 1)})
		open = open[:len(open)-1]
	}
	return out, nil
}
