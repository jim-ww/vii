package fold

import (
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

// The commands, as in vim: zf zF zd zD zE create and delete manual folds;
// zo zO zc zC za zA zv zx zX zM zR zm zr open and close them; zn zN zi
// turn folding off and on; zj zk [z ]z move by folds.

var (
	errMethod = errors.New("folds come from foldmethod: set foldmethod=manual to make them by hand")
	errNoFold = errors.New("no fold found")
)

// cursorLine returns the primary cursor's line.
func cursorLine(c *editor.Context) int64 {
	w := c.Window()
	l, _ := c.Text().LineOf(w.Selections()[w.Primary()].Head)
	return l
}

// toStart moves the cursors out of closed folds onto their first lines.
func toStart(c *editor.Context, f *buffer) {
	w := c.Window()
	t := f.b.Text()
	sels := w.Selections()
	moved := false
	for i, s := range sels {
		l, _ := t.LineOf(s.Head)
		if r, ok := f.closedAt(l); ok && l > r.First {
			if start, err := t.LineStart(r.First); err == nil {
				sels[i] = editor.Cursor(editor.FirstNonBlank(t, start))
				moved = true
			}
		}
	}
	if moved {
		w.SetSelections(sels, w.Primary())
	}
}

// openCursor opens the closed folds holding the primary cursor's line.
func openCursor(c *editor.Context, f *buffer) {
	line := cursorLine(c)
	for f.hiddenLine(line) {
		if !f.open(line, 0, true) {
			break
		}
	}
}

// open opens folds at line: the outermost closed one, count levels deep,
// or every one with all.
func (f *buffer) open(line int64, count int, all bool) bool {
	n := max(count, 1)
	done := false
	for _, i := range f.at(line) {
		fd := &f.folds[i]
		if !fd.closed {
			continue
		}
		if !all && n == 0 {
			break
		}
		fd.closed = false
		done = true
		n--
	}
	f.changed()
	return done
}

// close closes folds at line: the innermost open one, count levels out,
// or every one with all.
func (f *buffer) close(line int64, count int, all bool) bool {
	idx := f.at(line)
	slices.Reverse(idx)
	n := max(count, 1)
	done := false
	for _, i := range idx {
		fd := &f.folds[i]
		if all {
			fd.closed, done = true, true
			continue
		}
		if fd.closed {
			continue
		}
		if n == 0 {
			break
		}
		fd.closed, done = true, true
		n--
	}
	f.changed()
	return done
}

// linesDown returns the line n shown lines below line, a closed fold
// counting as one.
func (f *buffer) linesDown(line int64, n int) int64 {
	t := f.b.Text()
	for ; n > 0; n-- {
		next := line + 1
		if r, ok := f.closedAt(line); ok {
			next = r.Last + 1
		}
		if _, err := t.LineStart(next); err != nil || next > lastLine(t) {
			break
		}
		line = next
	}
	return line
}

// lastLine returns the last line, not counting an empty one after a
// final line break.
func lastLine(t text.Text) int64 {
	l, _ := t.LineOf(t.Size())
	if l > 0 && t.Size() > 0 {
		if s, err := t.LineStart(l); err == nil && s == t.Size() {
			l--
		}
	}
	return l
}

type action func(c *editor.Context, s *state, f *buffer, line int64, count int) error

func (s *state) action(name string, fn action) *editor.Action {
	return &editor.Action{Name: name, NoRepeat: true, Fn: func(c *editor.Context, count int) {
		f := s.buf(c.Buffer())
		if err := fn(c, s, f, cursorLine(c), count); err != nil {
			c.Fail(err)
			return
		}
		toStart(c, f)
	}}
}

func manualOnly(fn action) action {
	return func(c *editor.Context, s *state, f *buffer, line int64, n int) error {
		if !s.manual() {
			return errMethod
		}
		return fn(c, s, f, line, n)
	}
}

var actions = []struct {
	keys, name string
	fn         action
}{
	{"zF", "fold-lines", manualOnly(func(_ *editor.Context, _ *state, f *buffer, line int64, n int) error {
		last := f.linesDown(line, max(n, 1)-1)
		if r, ok := f.closedAt(last); ok {
			last = r.Last
		}
		f.add(line, last, true)
		return nil
	})},
	{"zo", "fold-open", func(_ *editor.Context, _ *state, f *buffer, line int64, n int) error {
		if !f.open(line, n, false) && len(f.at(line)) == 0 {
			return errNoFold
		}
		return nil
	}},
	{"zO", "fold-open-all", func(_ *editor.Context, _ *state, f *buffer, line int64, _ int) error {
		if len(f.at(line)) == 0 {
			return errNoFold
		}
		f.open(line, 0, true)
		return nil
	}},
	{"zc", "fold-close", func(_ *editor.Context, _ *state, f *buffer, line int64, n int) error {
		if !f.close(line, n, false) && len(f.at(line)) == 0 {
			return errNoFold
		}
		return nil
	}},
	{"zC", "fold-close-all", func(_ *editor.Context, _ *state, f *buffer, line int64, _ int) error {
		if !f.close(line, 0, true) {
			return errNoFold
		}
		return nil
	}},
	{"za", "fold-toggle", func(_ *editor.Context, _ *state, f *buffer, line int64, n int) error {
		if _, ok := f.closedAt(line); ok {
			f.open(line, n, false)
		} else if !f.close(line, n, false) {
			return errNoFold
		}
		return nil
	}},
	{"zA", "fold-toggle-all", func(_ *editor.Context, _ *state, f *buffer, line int64, _ int) error {
		if _, ok := f.closedAt(line); ok {
			f.open(line, 0, true)
		} else if !f.close(line, 0, true) {
			return errNoFold
		}
		return nil
	}},
	// zv opens the folds hiding the cursor line.
	{"zv", "fold-view", func(c *editor.Context, _ *state, f *buffer, _ int64, _ int) error {
		openCursor(c, f)
		return nil
	}},
	// zx closes and opens folds by the fold level again, then shows the
	// cursor line; zX doesn't.
	{"zx", "fold-reapply", func(c *editor.Context, _ *state, f *buffer, _ int64, _ int) error {
		f.applyLevel(f.level)
		openCursor(c, f)
		return nil
	}},
	{"zX", "fold-reapply-only", func(_ *editor.Context, _ *state, f *buffer, _ int64, _ int) error {
		f.applyLevel(f.level)
		return nil
	}},
	{"zM", "fold-close-every", func(_ *editor.Context, _ *state, f *buffer, _ int64, _ int) error {
		f.disabled = false
		f.applyLevel(0)
		return nil
	}},
	{"zR", "fold-open-every", func(_ *editor.Context, _ *state, f *buffer, _ int64, _ int) error {
		f.applyLevel(f.maxDepth())
		return nil
	}},
	{"zm", "fold-more", func(_ *editor.Context, _ *state, f *buffer, _ int64, n int) error {
		f.disabled = false
		f.applyLevel(min(f.level, f.maxDepth()) - max(n, 1))
		return nil
	}},
	{"zr", "fold-less", func(_ *editor.Context, _ *state, f *buffer, _ int64, n int) error {
		f.applyLevel(min(f.level+max(n, 1), f.maxDepth()))
		return nil
	}},
	{"zn", "fold-disable", func(_ *editor.Context, _ *state, f *buffer, _ int64, _ int) error {
		f.disabled = true
		f.changed()
		return nil
	}},
	{"zN", "fold-enable", func(_ *editor.Context, _ *state, f *buffer, _ int64, _ int) error {
		f.disabled = false
		f.changed()
		return nil
	}},
	{"zi", "fold-invert", func(_ *editor.Context, _ *state, f *buffer, _ int64, _ int) error {
		f.disabled = !f.disabled
		f.changed()
		return nil
	}},
	// zd deletes the fold at the cursor: the closed one it is on, else
	// the innermost; zD every fold at the cursor; zE every fold.
	{"zd", "fold-delete", manualOnly(func(_ *editor.Context, _ *state, f *buffer, line int64, _ int) error {
		idx := f.at(line)
		if len(idx) == 0 {
			return errNoFold
		}
		pick := idx[len(idx)-1]
		for _, i := range idx {
			if f.folds[i].closed {
				pick = i
				break
			}
		}
		f.remove([]int{pick})
		return nil
	})},
	{"zD", "fold-delete-all", manualOnly(func(_ *editor.Context, _ *state, f *buffer, line int64, _ int) error {
		idx := f.at(line)
		if len(idx) == 0 {
			return errNoFold
		}
		f.remove(idx)
		return nil
	})},
	{"zE", "fold-eliminate", manualOnly(func(_ *editor.Context, _ *state, f *buffer, _ int64, _ int) error {
		f.remove(f.all())
		return nil
	})},
}

// edge returns the first or last line of the innermost open fold at line
// that doesn't start (end) there, as vim's [z ]z.
func (f *buffer) edge(line int64, start bool) (int64, bool) {
	idx := f.at(line)
	for i := len(idx) - 1; i >= 0; i-- {
		r, ok := f.lines(f.folds[idx[i]])
		if !ok {
			continue
		}
		if start && r.First < line {
			return r.First, true
		}
		if !start && r.Last > line {
			return r.Last, true
		}
	}
	return 0, false
}

func (s *state) motion(name string, find func(f *buffer, line int64) (int64, bool)) *editor.Motion {
	return &editor.Motion{Name: name, Linewise: true, Fn: func(c *editor.Context, p editor.Pos, n int) (editor.Pos, bool) {
		f := s.buf(c.Buffer())
		t := c.Text()
		line, _ := t.LineOf(p.Off)
		moved := false
		for range max(n, 1) {
			l, ok := find(f, line)
			if !ok {
				break
			}
			line, moved = l, true
		}
		if !moved {
			return p, false
		}
		start, err := t.LineStart(line)
		if err != nil {
			return p, false
		}
		return editor.Pos{Off: editor.FirstNonBlank(t, start), Col: -1}, true
	}}
}

var motions = []struct {
	keys, name string
	find       func(f *buffer, line int64) (int64, bool)
}{
	// zj moves to the start of the next fold.
	{"zj", "fold-next", func(f *buffer, line int64) (int64, bool) {
		best, ok := int64(-1), false
		for _, fd := range f.folds {
			if r, valid := f.lines(fd); valid && r.First > line && (!ok || r.First < best) {
				best, ok = r.First, true
			}
		}
		return best, ok
	}},
	// zk moves to the end of the previous fold.
	{"zk", "fold-prev", func(f *buffer, line int64) (int64, bool) {
		best, ok := int64(-1), false
		for _, fd := range f.folds {
			if r, valid := f.lines(fd); valid && r.Last < line && r.Last > best {
				best, ok = r.Last, true
			}
		}
		return best, ok
	}},
	// [z and ]z move to the start and end of the open fold the cursor
	// is in.
	{"[z", "fold-start", func(f *buffer, line int64) (int64, bool) { return f.edge(line, true) }},
	{"]z", "fold-end", func(f *buffer, line int64) (int64, bool) { return f.edge(line, false) }},
}

// rangeCommand runs fn on the command's range, or the cursor line.
func (s *state) rangeCommand(name string, fn func(c *editor.Context, f *buffer, lr editor.LineRange) error) *editor.Action {
	return editor.NewCommand(name, func(c *editor.Context) error {
		lr, ok := c.Lines()
		if !ok {
			l := cursorLine(c)
			lr = editor.LineRange{First: l, Last: l}
		}
		f := s.buf(c.Buffer())
		if err := fn(c, f, lr); err != nil {
			return err
		}
		toStart(c, f)
		return nil
	})
}

func install(e *editor.Editor) error {
	s := of(e)
	// zf makes a closed fold of the lines moved over.
	op := &editor.Operator{Name: "fold", Fn: func(c *editor.Context, ranges []editor.Range, _ bool) {
		if !s.manual() {
			c.Fail(errMethod)
			return
		}
		f := s.buf(c.Buffer())
		t := c.Text()
		for _, r := range ranges {
			first, _ := t.LineOf(r.Start)
			last, _ := t.LineOf(max(r.End-1, r.Start))
			f.add(first, last, true)
		}
		toStart(c, f)
	}}
	if err := e.Operator("zf", op); err != nil {
		return err
	}
	for _, a := range actions {
		if err := e.Normal.Keys.Bind(a.keys, s.action(a.name, a.fn)); err != nil {
			return err
		}
	}
	for _, m := range motions {
		if err := e.Motion(m.keys, s.motion(m.name, m.find)); err != nil {
			return err
		}
	}
	cmds := []struct {
		a     *editor.Action
		names []string
	}{
		// :fold makes a closed fold of the range.
		{s.rangeCommand("fold", func(_ *editor.Context, f *buffer, lr editor.LineRange) error {
			if !s.manual() {
				return errMethod
			}
			f.add(lr.First, lr.Last, true)
			return nil
		}), []string{"fold", "fo"}},
		// :foldopen and :foldclose open and close one level of folds in
		// the range, or all with !.
		{s.rangeCommand("fold-open", func(c *editor.Context, f *buffer, lr editor.LineRange) error {
			for l := lr.First; l <= lr.Last; l++ {
				f.open(l, 1, c.Bang())
			}
			return nil
		}), []string{"foldopen", "foldo"}},
		{s.rangeCommand("fold-close", func(c *editor.Context, f *buffer, lr editor.LineRange) error {
			for l := lr.First; l <= lr.Last; l++ {
				f.close(l, 1, c.Bang())
			}
			return nil
		}), []string{"foldclose", "foldc"}},
	}
	for _, c := range cmds {
		if err := e.Command(c.a, c.names...); err != nil {
			return err
		}
	}
	return nil
}

// adjust keeps the primary cursor out of closed folds after a command:
// gg and G move it to the fold's first line, anything else that lands
// inside opens the folds (vim's foldopen). It also finds folds again
// after changes.
func (s *state) adjust(c *editor.Context, m *editor.Motion) {
	s.check(c)
	f := s.bufs[c.Buffer()]
	if f == nil || !f.hiddenLine(cursorLine(c)) {
		return
	}
	if m == editor.MotionFirstLine || m == editor.MotionLastLine {
		toStart(c, f)
		return
	}
	openCursor(c, f)
}

// addSettings adds :set foldmethod (fdm), foldlevel (fdl) and foldenable
// (fen).
func (s *state) addSettings(e *editor.Editor) {
	e.AddSetting(editor.Setting{
		Names: []string{"foldmethod", "fdm"},
		Get: func(*editor.Context) any {
			if s.manual() {
				return "manual"
			}
			return s.method
		},
		Set: func(c *editor.Context, v string) error {
			if _, ok := s.sources[v]; !ok && v != "manual" && v != "indent" {
				return fmt.Errorf("unknown foldmethod: %s", v)
			}
			s.method = v
			for _, f := range s.bufs {
				f.found, f.askedAny = false, false
			}
			s.check(c)
			return nil
		},
	})
	e.AddSetting(editor.Setting{
		Names: []string{"foldlevel", "fdl"},
		Get:   func(*editor.Context) any { return fmt.Sprint(s.level) },
		Set: func(_ *editor.Context, v string) error {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return fmt.Errorf("invalid number: %s", v)
			}
			s.level = n
			return nil
		},
	})
	e.AddSetting(editor.Setting{
		Names: []string{"foldenable", "fen"},
		Get:   func(c *editor.Context) any { return !s.buf(c.Buffer()).disabled },
		Set: func(c *editor.Context, v string) error {
			f := s.buf(c.Buffer())
			f.disabled = v != "true"
			f.changed()
			return nil
		},
	})
}
