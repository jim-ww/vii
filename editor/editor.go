package editor

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/jim-ww/vii/text"
)

// Mode is an editor mode: a keymap plus how unbound keys are handled.
type Mode struct {
	Name string
	Keys Keymap
	// Grammar enables counts before commands (normal, visual,
	// operator-pending).
	Grammar bool
	// Fallback receives keys that match no binding. Without one they
	// are reported as unknown.
	Fallback func(c *Context, k Key)
	// Cursor is the terminal cursor's shape in this mode.
	Cursor CursorShape
}

// Editor is the editor state. It is owned by one goroutine; all methods
// must be called from it.
type Editor struct {
	Normal  *Mode
	Insert  *Mode
	Pending *Mode // keys after an operator: motions and text objects

	// FS is used to read and write files; nil means no file access.
	FS FS

	mode *Mode
	win  *Window
	msg  string
	quit bool

	// command being typed
	seq     []Key
	count   int
	op      *Operator
	opKeys  []Key
	opCount int
}

// New returns an editor showing b, with the standard modes and keys.
func New(b *Buffer) *Editor {
	e := &Editor{
		Normal:  &Mode{Name: "NORMAL", Grammar: true},
		Insert:  &Mode{Name: "INSERT", Fallback: insertKey, Cursor: CursorBar},
		Pending: &Mode{Name: "PENDING", Grammar: true},
	}
	e.mode = e.Normal
	e.win = NewWindow(b)
	installDefaults(e)
	return e
}

// Window returns the current window.
func (e *Editor) Window() *Window { return e.win }

// Mode returns the current mode (Pending while an operator waits).
func (e *Editor) Mode() *Mode {
	if e.op != nil {
		return e.Pending
	}
	return e.mode
}

// Message returns the message for the status line.
func (e *Editor) Message() string { return e.msg }

// PendingKeys returns the keys of the command being typed.
func (e *Editor) PendingKeys() string {
	s := ""
	if e.count > 0 || e.opCount > 0 {
		s = fmt.Sprint(max(e.opCount, 1) * max(e.count, 1))
	}
	return s + formatKeys(e.opKeys) + formatKeys(e.seq)
}

// Quitting reports whether the editor has been asked to quit.
func (e *Editor) Quitting() bool { return e.quit }

// Motion binds a motion in normal and operator-pending mode.
func (e *Editor) Motion(keys string, m *Motion) error {
	if err := e.Normal.Keys.Bind(keys, m); err != nil {
		return err
	}
	return e.Pending.Keys.Bind(keys, m)
}

// TextObject binds a text object in operator-pending mode.
func (e *Editor) TextObject(keys string, o *TextObject) error {
	return e.Pending.Keys.Bind(keys, o)
}

// Handle processes one input event.
func (e *Editor) Handle(ev Event) {
	switch ev := ev.(type) {
	case Key:
		e.handleKey(ev)
	case Paste:
		e.paste(ev.Text)
	}
}

func (e *Editor) ctx() *Context { return &Context{e: e, Count: e.count} }

func (e *Editor) handleKey(k Key) {
	e.msg = ""
	m := e.Mode()
	if m.Grammar && len(e.seq) == 0 && k.Code == KeyRune && k.Mods == 0 &&
		('1' <= k.Rune && k.Rune <= '9' || k.Rune == '0' && e.count > 0) {
		e.count = min(e.count*10+int(k.Rune-'0'), 1<<30)
		return
	}
	if k.Code == KeyEsc && (e.op != nil || len(e.seq) > 0 || e.count > 0 || e.mode == e.Normal) {
		e.reset()
		return
	}
	e.seq = append(e.seq, k)
	if e.op != nil && e.repeatsOperator() {
		e.operateLines()
		e.finish()
		return
	}
	b, prefix := m.Keys.lookup(e.seq)
	if prefix || e.op != nil && len(e.seq) < len(e.opKeys) && slices.Equal(e.seq, e.opKeys[:len(e.seq)]) {
		return
	}
	if b == nil {
		if m.Fallback != nil {
			seq := e.seq
			e.seq = nil
			for _, k := range seq {
				m.Fallback(e.ctx(), k)
			}
			return
		}
		e.msg = "unknown key " + formatKeys(e.seq)
		e.reset()
		return
	}
	e.dispatch(b)
}

// repeatsOperator reports whether the typed keys repeat the pending
// operator (dd, gcgc) or its last key (gcc), which makes it linewise.
func (e *Editor) repeatsOperator() bool {
	if slices.Equal(e.seq, e.opKeys) {
		return true
	}
	return len(e.opKeys) > 1 && len(e.seq) == 1 && e.seq[0] == e.opKeys[len(e.opKeys)-1]
}

func (e *Editor) dispatch(b Binding) {
	c := e.ctx()
	switch b := b.(type) {
	case *Operator:
		if e.op != nil {
			e.msg = "unknown key " + e.PendingKeys()
			e.reset()
			return
		}
		e.op, e.opKeys, e.opCount = b, e.seq, e.count
		e.seq, e.count = nil, 0
		return
	case *Motion:
		if e.op != nil {
			c.Count = e.totalCount()
			e.operate(e.motionRanges(c, b), b.Linewise)
		} else {
			e.move(c, b)
		}
	case *TextObject:
		if e.op == nil {
			e.msg = "text object " + b.Name + " needs an operator"
			break
		}
		var ranges []Range
		for _, s := range e.win.Selections() {
			if r, ok := b.Fn(c, s, max(e.totalCount(), 1)); ok {
				ranges = append(ranges, r)
			}
		}
		e.operate(ranges, b.Linewise)
	case *Action:
		b.Fn(c, e.count)
	}
	e.finish()
}

func (e *Editor) totalCount() int {
	if e.count == 0 && e.opCount == 0 {
		return 0
	}
	return max(e.count, 1) * max(e.opCount, 1)
}

// move applies a motion to every selection's cursor.
func (e *Editor) move(c *Context, m *Motion) {
	sels := e.win.Selections()
	out := make([]Selection, len(sels))
	cols := make([]int, len(sels))
	for i, s := range sels {
		out[i], cols[i] = s, -1
		p, ok := m.Fn(c, Pos{s.Head, e.win.col(i)}, max(c.Count, 1))
		if ok {
			out[i], cols[i] = Cursor(p.Off), p.Col
		}
	}
	e.win.SetSelections(out, e.win.Primary())
	e.win.setCols(cols)
}

func (e *Editor) motionRanges(c *Context, m *Motion) []Range {
	t := e.win.buf.Text()
	var ranges []Range
	for i, s := range e.win.Selections() {
		p, ok := m.Fn(c, Pos{s.Head, e.win.col(i)}, max(c.Count, 1))
		if !ok {
			continue
		}
		r := Range{min(s.Head, p.Off), max(s.Head, p.Off)}
		switch {
		case m.Linewise:
			r = lineRange(t, r.Start, r.End)
		case m.Inclusive:
			r.End = nextCluster(t, r.End)
		}
		ranges = append(ranges, r)
	}
	return ranges
}

// operateLines applies the pending operator to count lines from each
// cursor (dd, 3cc).
func (e *Editor) operateLines() {
	t := e.win.buf.Text()
	n := int64(max(e.totalCount(), 1))
	var ranges []Range
	for _, s := range e.win.Selections() {
		line, _ := t.LineOf(s.Head)
		last := min(line+n-1, lastLine(t))
		end, err := t.LineStart(last)
		if err != nil {
			end = s.Head
		}
		ranges = append(ranges, lineRange(t, s.Head, end))
	}
	e.operate(ranges, true)
}

// lineRange returns the whole lines from the line of from to the line of
// to, with their line breaks. When the last line has no line break, the
// break before the first line is included instead, so deleting the range
// leaves no empty line behind.
func lineRange(t text.Text, from, to int64) Range {
	start := lineStart(t, from)
	end := lineEnd(t, to)
	if end < t.Size() {
		return Range{start, nextCluster(t, end)}
	}
	if start > 0 {
		start = prevCluster(t, start)
	}
	return Range{start, end}
}

func (e *Editor) operate(ranges []Range, linewise bool) {
	op := e.op
	ranges = mergeRanges(ranges)
	if len(ranges) > 0 {
		op.Fn(e.ctx(), ranges, linewise)
	}
}

func mergeRanges(rs []Range) []Range {
	slices.SortFunc(rs, func(a, b Range) int { return cmp.Compare(a.Start, b.Start) })
	var out []Range
	for _, r := range rs {
		if n := len(out); n > 0 && r.Start <= out[n-1].End {
			out[n-1].End = max(out[n-1].End, r.End)
			continue
		}
		out = append(out, r)
	}
	return out
}

func (e *Editor) reset() {
	e.seq, e.count = nil, 0
	e.op, e.opKeys, e.opCount = nil, nil, 0
}

// finish ends a command: unless it entered insert mode, its edits become
// one undo state and cursors are kept on characters.
func (e *Editor) finish() {
	e.reset()
	if e.mode == e.Insert {
		return
	}
	e.win.buf.Commit()
	e.clampCursors()
}

// clampCursors keeps normal-mode cursors on a character: not on a line
// break unless the line is empty, not past the end.
func (e *Editor) clampCursors() {
	t := e.win.buf.Text()
	sels := e.win.Selections()
	changed := false
	for i, s := range sels {
		p := normalPos(t, s.Head)
		if p != s.Head || s.Anchor != s.Head {
			sels[i] = Cursor(p)
			changed = true
		}
	}
	if changed {
		cols := slices.Clone(e.win.cols)
		e.win.SetSelections(sels, e.win.Primary())
		if len(cols) == len(e.win.sels) {
			e.win.setCols(cols)
		}
	}
}

func normalPos(t text.Text, p int64) int64 {
	if t.Size() == 0 {
		return 0
	}
	p = min(max(p, 0), t.Size()-1)
	if le := lineEnd(t, p); p >= le {
		if ls := lineStart(t, p); le > ls {
			return prevCluster(t, le)
		}
		return le
	}
	return p
}

func (e *Editor) paste(s string) {
	if e.mode != e.Insert {
		e.reset()
	}
	e.insertAtCursors([]byte(s))
	if e.mode != e.Insert {
		// Like p: the cursor ends on the last pasted character.
		sels := e.win.Selections()
		t := e.win.buf.Text()
		for i, sel := range sels {
			sels[i] = Cursor(prevCluster(t, sel.Head))
		}
		e.win.SetSelections(sels, e.win.Primary())
		e.finish()
	}
}

// insertAtCursors inserts p at every cursor, last first, so earlier
// offsets stay valid; cursors move past the inserted text.
func (e *Editor) insertAtCursors(p []byte) {
	sels := e.win.Selections()
	for i := len(sels) - 1; i >= 0; i-- {
		e.win.buf.Insert(sels[i].Head, p)
	}
}

func insertKey(c *Context, k Key) {
	if k.Code != KeyRune || k.Mods&^ModShift != 0 {
		c.e.msg = "unknown key " + k.String()
		return
	}
	c.e.insertAtCursors([]byte(string(k.Rune)))
}

// Context is what bindings receive: access to the editor for the
// duration of one command.
type Context struct {
	e *Editor
	// Count is the count typed before the command, 0 if none.
	Count int
}

// Window returns the current window.
func (c *Context) Window() *Window { return c.e.win }

// Buffer returns the current buffer.
func (c *Context) Buffer() *Buffer { return c.e.win.buf }

// Text returns the current buffer's content.
func (c *Context) Text() text.Text { return c.e.win.buf.Text() }

// Operator returns the operator a motion is computed for, or nil when
// the motion moves the cursor.
func (c *Context) Operator() *Operator { return c.e.op }

// SetMode switches the mode.
func (c *Context) SetMode(m *Mode) { c.e.mode = m }

// Editor returns the editor, for the rare binding that needs more than
// the context provides.
func (c *Context) Editor() *Editor { return c.e }

// Message shows a message in the status line.
func (c *Context) Message(format string, args ...any) {
	c.e.msg = fmt.Sprintf(format, args...)
}

// Save writes the current buffer to its file.
func (c *Context) Save() error {
	if c.e.FS == nil {
		return errors.New("no file access")
	}
	return c.Buffer().Save(c.e.FS)
}

// Quit asks the editor to quit.
func (c *Context) Quit() { c.e.quit = true }
