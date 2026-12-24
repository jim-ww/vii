package editor

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/jim-ww/vii/text"
)

// Buffers, windows and the layout.

// Event is something that happened in the editor, delivered to
// subscribers on the main loop.
type Event interface{ editorEvent() }

type (
	// BufferOpened: a buffer was added to the buffer list.
	BufferOpened struct{ Buffer *Buffer }
	// BufferClosed: a buffer was removed from the buffer list.
	BufferClosed struct{ Buffer *Buffer }
	// BufferShown: a window now shows a buffer.
	BufferShown struct {
		Window *Window
		Buffer *Buffer
	}
	// BufferSaved: a buffer was written to its file.
	BufferSaved struct{ Buffer *Buffer }
	// WindowOpened: a window was added to the layout.
	WindowOpened struct{ Window *Window }
	// WindowClosed: a window was closed.
	WindowClosed struct{ Window *Window }
	// FocusChanged: another window became current.
	FocusChanged struct{ Window *Window }
	// LayoutChanged: the layout was replaced or changed.
	LayoutChanged struct{}
	// Closing: the editor is shutting down (Editor.Close).
	Closing struct{}
	// LanguageChanged: a buffer's language was detected or changed
	// (a language registered after the buffer was opened, a renamed
	// file).
	LanguageChanged struct{ Buffer *Buffer }
	// FocusGained: the terminal got focus back, or an interactive
	// program (Context.RunInteractive) returned; files may have changed.
	FocusGained struct{}
	// Yanked: text was yanked from Ranges of Buffer.
	Yanked struct {
		Buffer   *Buffer
		Ranges   []Range
		Linewise bool
	}
	// CommandDone: a command typed in normal, visual or insert mode
	// finished; Motion is the motion it moved by, if any.
	CommandDone struct{ Motion *Motion }
	// MessageShown: a new message appeared in the status line.
	MessageShown struct{ Text string }
)

func (BufferOpened) editorEvent()    {}
func (BufferClosed) editorEvent()    {}
func (BufferShown) editorEvent()     {}
func (BufferSaved) editorEvent()     {}
func (WindowOpened) editorEvent()    {}
func (WindowClosed) editorEvent()    {}
func (FocusChanged) editorEvent()    {}
func (LayoutChanged) editorEvent()   {}
func (Closing) editorEvent()         {}
func (FocusGained) editorEvent()     {}
func (LanguageChanged) editorEvent() {}
func (Yanked) editorEvent()          {}
func (CommandDone) editorEvent()     {}
func (MessageShown) editorEvent()    {}

// Close tells packages the editor is shutting down (they save state and
// stop servers) and releases the buffers' files. Call it once, after the
// terminal loop ends.
func (e *Editor) Close() {
	e.emit(Closing{})
	for _, b := range e.buffers {
		b.Close()
	}
}

// LastCursor returns where the cursor was when b was last shown, for a
// buffer not shown in any window.
func (b *Buffer) LastCursor() (int64, bool) {
	if b.saved == nil || len(b.saved.sels) == 0 {
		return 0, false
	}
	return b.marks.Get(b.saved.sels[min(b.saved.primary, len(b.saved.sels)-1)].head)
}

// Subscribe registers fn to receive editor events.
func (e *Editor) Subscribe(fn func(c *Context, ev Event)) {
	e.subscribers = append(e.subscribers, fn)
}

func (e *Editor) emit(ev Event) {
	for _, fn := range e.subscribers {
		fn(e.ctx(), ev)
	}
}

// Buffers returns the buffer list in order of opening.
func (e *Editor) Buffers() []*Buffer { return e.buffers }

// Windows returns the windows of the current layout.
func (e *Editor) Windows() []*Window { return e.layout.Windows() }

// Layout returns the current layout.
func (e *Editor) Layout() Layout { return e.layout }

// SetLayout replaces the layout. Windows left out stay alive (a package
// may show them again later); if the current window is left out, the
// layout's first window becomes current.
func (e *Editor) SetLayout(l Layout) error {
	ws := l.Windows()
	if len(ws) == 0 {
		return errors.New("layout has no windows")
	}
	// Windows left out stay open, off screen.
	for _, w := range e.layout.Windows() {
		if !l.Contains(w) && !slices.Contains(e.offscreen, w) {
			e.offscreen = append(e.offscreen, w)
		}
	}
	e.offscreen = slices.DeleteFunc(e.offscreen, l.Contains)
	e.layout = l
	if !l.Contains(e.win) {
		e.Focus(ws[0])
	}
	e.emit(LayoutChanged{})
	return nil
}

// Focus makes w the current window.
func (e *Editor) Focus(w *Window) {
	if w == e.win {
		return
	}
	e.reset()
	if e.mode != e.Normal && !e.inserting() {
		e.mode = e.Normal
	}
	e.win = w
	e.emit(FocusChanged{w})
}

// AddBuffer adds b to the buffer list.
func (e *Editor) AddBuffer(b *Buffer) {
	e.nextBufID++
	b.id = e.nextBufID
	e.buffers = append(e.buffers, b)
	b.diagStyle = &e.DiagnosticStyle
	b.theme = &e.Theme
	b.onChange = func(old, new text.Text, edits []text.Edit) {
		e.emit(BufferChanged{b, old, new, edits})
	}
	b.Indent = detectIndent(b.Text())
	e.detect(b)
	if b.Indent == "" && b.lang != nil {
		b.Indent = b.lang.Indent
	}
	e.emit(BufferOpened{b})
}

// detectIndent guesses the indentation unit from the first lines: a tab
// if most indented lines start with one, else the smallest common space
// width. It returns "" when there is no indentation to go by.
func detectIndent(t text.Text) string {
	b, _ := t.Bytes(0, min(t.Size(), 64<<10))
	tabs, spaced := 0, 0
	widths := map[int]int{}
	for line := range bytes.Lines(b) {
		switch {
		case len(line) > 1 && line[0] == '\t':
			tabs++
		case len(line) > 1 && line[0] == ' ':
			n := 0
			for n < len(line) && line[n] == ' ' {
				n++
			}
			if n < len(line) && line[n] != '\n' && line[n] != '*' { // skip block comment continuations
				spaced++
				widths[n]++
			}
		}
	}
	if tabs == 0 && spaced == 0 {
		return ""
	}
	if tabs >= spaced {
		return "\t"
	}
	for _, w := range []int{2, 4, 8, 3} {
		ok := true
		for n, count := range widths {
			if n%w != 0 && count > spaced/10 {
				ok = false
				break
			}
		}
		if ok && widths[w] > 0 {
			return strings.Repeat(" ", w)
		}
	}
	return "    "
}

// FindBuffer returns the open buffer for path, if any.
func (e *Editor) FindBuffer(path string) *Buffer {
	clean := filepath.Clean(path)
	for _, b := range e.buffers {
		if b.Path != "" && filepath.Clean(b.Path) == clean {
			return b
		}
	}
	return nil
}

// OpenFile returns the buffer for path, opening it if needed.
func (e *Editor) OpenFile(path string) (*Buffer, error) {
	path = e.ExpandHome(path)
	if b := e.FindBuffer(path); b != nil {
		return b, nil
	}
	if e.FS == nil {
		return nil, errors.New("no file access")
	}
	b, err := OpenBuffer(e.FS, path)
	if err != nil {
		return nil, err
	}
	e.AddBuffer(b)
	return b, nil
}

// Show displays b in w.
func (e *Editor) Show(w *Window, b *Buffer) {
	if w.buf == b {
		return
	}
	if w == e.win {
		e.reset()
	}
	w.setBuffer(b)
	e.emit(BufferShown{w, b})
}

// SplitWindow opens a window on b next to the current one and focuses it.
// A window on the same buffer starts at the same position.
func (e *Editor) SplitWindow(dir Dir, b *Buffer) *Window {
	nw := e.newWindow(b)
	e.layout = e.layout.Split(e.win, nw, dir)
	e.emit(WindowOpened{nw})
	e.Focus(nw)
	return nw
}

// OpenWindow returns a window on b outside the layout, for a package to
// place with SetLayout (a new tab). A window on the current buffer starts
// at the same position.
func (e *Editor) OpenWindow(b *Buffer) *Window {
	nw := e.newWindow(b)
	e.offscreen = append(e.offscreen, nw)
	e.emit(WindowOpened{nw})
	return nw
}

func (e *Editor) newWindow(b *Buffer) *Window {
	nw := NewWindow(b)
	nw.vars = maps.Clone(e.win.vars)
	if b == e.win.buf {
		nw.SetSelections(e.win.Selections(), e.win.primary)
		nw.top, nw.left = e.win.top, e.win.left
	}
	return nw
}

// CloseWindow removes w from the layout, or closes it if it isn't shown
// (a package kept it out of the layout). The layout's last window cannot
// be closed; its buffer stays open either way.
func (e *Editor) CloseWindow(w *Window) error {
	if !e.layout.Contains(w) {
		// A window kept out of the layout (another tab's).
		if !slices.Contains(e.offscreen, w) {
			return errors.New("window not open")
		}
		e.offscreen = slices.DeleteFunc(e.offscreen, func(x *Window) bool { return x == w })
		w.Close()
		e.emit(WindowClosed{w})
		return nil
	}
	ws := e.layout.Windows()
	if len(ws) <= 1 {
		return errors.New("cannot close the last window")
	}
	i := 0
	for i < len(ws) && ws[i] != w {
		i++
	}
	e.layout = e.layout.Remove(w)
	w.Close()
	e.emit(WindowClosed{w})
	if e.win == w {
		rest := e.layout.Windows()
		e.Focus(rest[max(i-1, 0)])
	}
	return nil
}

// CloseBuffer removes b from the buffer list. A modified buffer is kept
// unless force is set. Windows showing it switch to their alternate
// buffer, another buffer, or a new empty one.
func (e *Editor) CloseBuffer(b *Buffer, force bool) error {
	if b.Modified() && !force {
		return fmt.Errorf("%s has unsaved changes (add ! to override)", b.DisplayName())
	}
	idx := -1
	for i, x := range e.buffers {
		if x == b {
			idx = i
		}
	}
	if idx < 0 {
		return errors.New("buffer not open")
	}
	e.buffers = append(e.buffers[:idx], e.buffers[idx+1:]...)
	for _, w := range e.allWindows() {
		if w.alt == b {
			w.alt = nil
		}
		if w.buf != b {
			continue
		}
		next := w.alt
		if next == nil && len(e.buffers) > 0 {
			next = e.buffers[min(idx, len(e.buffers)-1)]
		}
		if next == nil {
			next = NewBuffer("", text.FromBytes(nil))
			e.AddBuffer(next)
		}
		e.Show(w, next)
		w.alt = nil
	}
	e.cancelBufferTasks(b)
	e.closeFileMarks(b)
	b.dropView()
	b.Close()
	e.emit(BufferClosed{b})
	return nil
}

// allWindows returns the current layout's windows. Windows a package
// keeps outside the layout are its responsibility.
// allWindows returns the open windows: the layout's, then those off
// screen.
func (e *Editor) allWindows() []*Window { return append(e.layout.Windows(), e.offscreen...) }

// DisplayName returns the buffer's path, or "[No Name]".
func (b *Buffer) DisplayName() string {
	if b.Path == "" {
		return "[No Name]"
	}
	return b.Path
}

// modifiedBuffer returns a modified buffer, preferring the current one.
func (e *Editor) modifiedBuffer() *Buffer {
	if e.win.buf.Modified() {
		return e.win.buf
	}
	for _, b := range e.buffers {
		if b.Modified() {
			return b
		}
	}
	return nil
}

// quitWindow closes the current window, or quits when it is the last
// one, refusing while any buffer has unsaved changes unless force.
func (e *Editor) quitWindow(force bool) error {
	if len(e.layout.Windows()) > 1 {
		return e.CloseWindow(e.win)
	}
	if e.CloseLastWindow != nil && e.CloseLastWindow(e.ctx()) {
		return nil
	}
	return e.quitAll(force)
}

func (e *Editor) quitAll(force bool) error {
	if b := e.modifiedBuffer(); b != nil && !force {
		return fmt.Errorf("%s has unsaved changes (add ! to override)", b.DisplayName())
	}
	e.quit = true
	return nil
}

// saveAll saves every modified buffer that has a file name (running
// save hooks), then runs after if all saves succeeded.
func (e *Editor) saveAll(after func(c *Context) error) {
	var todo []*Buffer
	var errs []error
	for _, b := range e.buffers {
		if !b.Modified() && !b.NewFile() {
			continue
		}
		if b.Path == "" {
			errs = append(errs, errors.New("[No Name]: no file name"))
			continue
		}
		todo = append(todo, b)
	}
	finish := func(c *Context) {
		err := errors.Join(errs...)
		if err == nil && after != nil {
			err = after(c)
		}
		if err != nil {
			c.Message("%v", err)
			e.failed = true
		}
	}
	var next func(c *Context, i int)
	next = func(c *Context, i int) {
		if i == len(todo) {
			finish(c)
			return
		}
		e.saveBuffer(todo[i], func(c *Context, err error) {
			if err != nil {
				errs = append(errs, err)
			}
			next(c, i+1)
		})
	}
	next(e.ctx(), 0)
}

// bufferArg finds a buffer by number, "#" (alternate), or a unique part
// of its path.
func (e *Editor) bufferArg(arg string) (*Buffer, error) {
	if arg == "#" {
		if e.win.alt == nil {
			return nil, errors.New("no alternate buffer")
		}
		return e.win.alt, nil
	}
	if n, err := strconv.Atoi(arg); err == nil {
		for _, b := range e.buffers {
			if b.id == n {
				return b, nil
			}
		}
		return nil, fmt.Errorf("no buffer %d", n)
	}
	var found []*Buffer
	for _, b := range e.buffers {
		if b.Path == arg {
			return b, nil
		}
		if strings.Contains(b.Path, arg) {
			found = append(found, b)
		}
	}
	switch len(found) {
	case 0:
		return nil, fmt.Errorf("no buffer matching %s", arg)
	case 1:
		return found[0], nil
	}
	return nil, fmt.Errorf("more than one buffer matches %s", arg)
}

// cycleBuffer shows the buffer n positions away in the buffer list.
func (e *Editor) cycleBuffer(n int) {
	if len(e.buffers) < 2 {
		return
	}
	i := 0
	for i < len(e.buffers) && e.buffers[i] != e.win.buf {
		i++
	}
	l := len(e.buffers)
	e.Show(e.win, e.buffers[((i+n)%l+l)%l])
}

// bufferList describes the buffer list on one line.
func (e *Editor) bufferList() string {
	var parts []string
	for _, b := range e.buffers {
		flags := ""
		if b == e.win.buf {
			flags += "%"
		} else if b == e.win.alt {
			flags += "#"
		}
		if b.Modified() {
			flags += "+"
		}
		parts = append(parts, fmt.Sprintf("%d%s %s", b.id, flags, b.DisplayName()))
	}
	return strings.Join(parts, "  ")
}

// neighbor returns the window next to the current one in a direction,
// using the rectangles of the last render.
func (e *Editor) neighbor(dx, dy int) *Window {
	cur := e.win.rect
	if cur.W == 0 {
		// Not rendered yet: use layout order.
		ws := e.layout.Windows()
		for i, w := range ws {
			if w != e.win {
				continue
			}
			if j := i + dx + dy; j >= 0 && j < len(ws) {
				return ws[j]
			}
		}
		return nil
	}
	var best *Window
	bestDist := 1 << 30
	for _, w := range e.layout.Windows() {
		if w == e.win {
			continue
		}
		r := w.rect
		var dist int
		switch {
		case dx < 0 && r.X+r.W <= cur.X && overlaps(r.Y, r.H, cur.Y, cur.H):
			dist = cur.X - (r.X + r.W)
		case dx > 0 && r.X >= cur.X+cur.W && overlaps(r.Y, r.H, cur.Y, cur.H):
			dist = r.X - (cur.X + cur.W)
		case dy < 0 && r.Y+r.H <= cur.Y && overlaps(r.X, r.W, cur.X, cur.W):
			dist = cur.Y - (r.Y + r.H)
		case dy > 0 && r.Y >= cur.Y+cur.H && overlaps(r.X, r.W, cur.X, cur.W):
			dist = r.Y - (cur.Y + cur.H)
		default:
			continue
		}
		if dist < bestDist {
			best, bestDist = w, dist
		}
	}
	return best
}

func overlaps(a, al, b, bl int) bool { return a < b+bl && b < a+al }

// Jump shows b in the current window with the cursor at off, recording
// the position left in the jumplist (go to definition, picker results).
func (c *Context) Jump(b *Buffer, off int64) {
	e := c.e
	w := e.win
	w.pushJump(w.Selections()[w.primary].Head)
	e.Show(w, b)
	off = min(max(off, 0), b.Text().Size())
	w.SetSelections([]Selection{Cursor(off)}, 0)
	if !e.inserting() {
		e.clampCursors()
	}
}

// WordAt returns the word at off (letters, digits, underscores), or an
// empty range at off.
func WordAt(t text.Text, off int64) Range {
	r := wordObject(t, off, false)
	if rr, _ := runeAt(t, r.Start); class(rr) != classWord {
		return Range{off, off}
	}
	return r
}

// WordBefore returns the start of the word ending at off (for
// completion: the part typed so far).
func WordBefore(t text.Text, off int64) int64 {
	start := off
	for start > 0 {
		r, sz := runeBefore(t, start)
		if class(r) != classWord {
			break
		}
		start -= int64(sz)
	}
	return start
}

// onlyWindow closes every window but the current one.
func (e *Editor) onlyWindow() {
	for _, w := range e.layout.Windows() {
		if w != e.win {
			e.CloseWindow(w)
		}
	}
}

// reload replaces a buffer's content with its file. Unsaved changes are
// kept unless force. Undo history starts over; marks keep their offsets
// within the new size.
func (e *Editor) reload(b *Buffer, force bool) error {
	if b.Path == "" {
		return errors.New("no file name")
	}
	if b.Modified() && !force {
		return errUnsaved
	}
	if e.FS == nil {
		return errors.New("no file access")
	}
	nb, err := OpenBuffer(e.FS, b.Path)
	if err != nil {
		return err
	}
	b.files = append(b.files, nb.files...)
	b.dropLineUndo()
	b.text, b.hist, b.pending = nb.text, nb.hist, nil
	b.newFile = nb.newFile
	b.marks.Clamp(b.text.Size())
	b.inserted += b.text.Size() // positions moved arbitrarily
	b.version++
	return nil
}

func windowAction(name string, fn func(c *Context, count int) error) *Action {
	return &Action{Name: name, NoRepeat: true, Fn: func(c *Context, n int) {
		if err := fn(c, n); err != nil {
			c.Message("%v", err)
			c.e.failed = true
		}
	}}
}

func focusDir(name string, dx, dy int) *Action {
	return windowAction(name, func(c *Context, n int) error {
		for range max(n, 1) {
			w := c.e.neighbor(dx, dy)
			if w == nil {
				break
			}
			c.e.Focus(w)
		}
		return nil
	})
}

// cycleWindow focuses the window n places away in layout order.
func cycleWindow(name string, n int) *Action {
	return windowAction(name, func(c *Context, count int) error {
		ws := c.e.layout.Windows()
		if count > 0 {
			c.e.Focus(ws[min(count, len(ws))-1])
			return nil
		}
		i := 0
		for ws[i] != c.Window() {
			i++
		}
		l := len(ws)
		c.e.Focus(ws[((i+n)%l+l)%l])
		return nil
	})
}

var (
	ActionSplit       = windowAction("split", func(c *Context, _ int) error { c.e.SplitWindow(Rows, c.Buffer()); return nil })
	ActionVSplit      = windowAction("vsplit", func(c *Context, _ int) error { c.e.SplitWindow(Columns, c.Buffer()); return nil })
	ActionNewWindow   = windowAction("new-window", func(c *Context, _ int) error { CmdNew.Fn(c, 0); return nil })
	ActionCloseWindow = windowAction("close-window", func(c *Context, _ int) error { return c.e.CloseWindow(c.Window()) })
	ActionQuitWindow  = windowAction("quit-window", func(c *Context, _ int) error { return c.e.quitWindow(false) })
	ActionOnlyWindow  = windowAction("only-window", func(c *Context, _ int) error { c.e.onlyWindow(); return nil })
	ActionWindowLeft  = focusDir("window-left", -1, 0)
	ActionWindowDown  = focusDir("window-down", 0, 1)
	ActionWindowUp    = focusDir("window-up", 0, -1)
	ActionWindowRight = focusDir("window-right", 1, 0)
	ActionWindowNext  = cycleWindow("window-next", 1)
	ActionWindowPrev  = cycleWindow("window-prev", -1)
	// ActionAlternate shows the window's alternate buffer (<C-^>).
	ActionAlternate = windowAction("alternate-buffer", func(c *Context, _ int) error {
		b, err := c.e.bufferArg("#")
		if err != nil {
			return err
		}
		c.e.Show(c.Window(), b)
		return nil
	})
)

// resizeWindow grows (or shrinks) the current window by count cells.
func resizeWindow(name string, dir Dir, sign int) *Action {
	return &Action{Name: name, NoRepeat: true, Fn: func(c *Context, n int) {
		e := c.e
		total := e.area.H
		if dir == Columns {
			total = e.area.W
		}
		e.layout = e.layout.Resize(e.win, dir, sign*max(n, 1), total)
		e.emit(LayoutChanged{})
	}}
}

// maximizeWindow gives the current window as much room as possible in
// one direction.
func maximizeWindow(name string, dir Dir) *Action {
	return &Action{Name: name, NoRepeat: true, Fn: func(c *Context, _ int) {
		e := c.e
		total := e.area.H
		if dir == Columns {
			total = e.area.W
		}
		e.layout = e.layout.Resize(e.win, dir, total*100, total)
		e.emit(LayoutChanged{})
	}}
}

var (
	ActionWindowTaller   = resizeWindow("window-taller", Rows, 1)
	ActionWindowShorter  = resizeWindow("window-shorter", Rows, -1)
	ActionWindowWider    = resizeWindow("window-wider", Columns, 1)
	ActionWindowNarrower = resizeWindow("window-narrower", Columns, -1)
	ActionWindowMaxHigh  = maximizeWindow("window-maximize-height", Rows)
	ActionWindowMaxWide  = maximizeWindow("window-maximize-width", Columns)
	ActionWindowEqualize = &Action{Name: "window-equalize", NoRepeat: true, Fn: func(c *Context, _ int) {
		c.e.layout = c.e.layout.Equalize()
		c.e.emit(LayoutChanged{})
	}}
)

var (
	// ActionWindowExchange swaps the window with the next one in its
	// row or column, or the count'th, or the previous one if it is the
	// last (<C-w>x); the cursor stays in place, in the other window.
	ActionWindowExchange = windowAction("window-exchange", func(c *Context, n int) error {
		e := c.e
		parent, i, ok := e.layout.parentOf(e.win)
		if !ok {
			return errors.New("only one window")
		}
		j := i + 1
		if n > 0 {
			j = n - 1
		} else if j >= len(parent.Children) {
			j = i - 1
		}
		if j < 0 || j >= len(parent.Children) || j == i {
			return errors.New("no window to exchange with")
		}
		other := parent.Children[j].Windows()[0]
		e.layout = e.layout.Swap(e.win, other)
		e.Focus(other)
		e.emit(LayoutChanged{})
		return nil
	})
	// ActionWindowRotate and ActionWindowRotateBack rotate the windows
	// of the window's row or column (<C-w>r, <C-w>R).
	ActionWindowRotate     = rotateWindows("window-rotate", false)
	ActionWindowRotateBack = rotateWindows("window-rotate-back", true)
	// Moving the window to an edge, full width or height (<C-w>K J H L).
	ActionWindowMoveTop    = moveWindow("window-move-top", Rows, true)
	ActionWindowMoveBottom = moveWindow("window-move-bottom", Rows, false)
	ActionWindowMoveLeft   = moveWindow("window-move-left", Columns, true)
	ActionWindowMoveRight  = moveWindow("window-move-right", Columns, false)
	// ActionSplitGotoFile opens the file under the cursor in a new
	// window (<C-w>f).
	ActionSplitGotoFile = windowAction("split-goto-file", func(c *Context, n int) error {
		c.e.SplitWindow(Rows, c.Buffer())
		ActionGotoFile.Fn(c, n)
		return nil
	})
	// CmdResize sets the window's height, or width with :vertical, to N
	// rows or columns, or changes it by +N or -N (:resize).
	CmdResize = cmd("resize", func(c *Context) error { return resizeTo(c, Rows) })
	// CmdVertical runs a command vertically; only :vertical resize is
	// known.
	CmdVertical = cmd("vertical", func(c *Context) error {
		name, rest, _ := strings.Cut(strings.TrimSpace(c.Args()), " ")
		switch name {
		case "resize", "res":
			c.cmd.args = strings.TrimSpace(rest)
			return resizeTo(c, Columns)
		case "split", "sp", "new":
			c.e.SplitWindow(Columns, c.Buffer())
			return nil
		}
		return fmt.Errorf("vertical %s: not supported", name)
	})
)

func rotateWindows(name string, back bool) *Action {
	return windowAction(name, func(c *Context, n int) error {
		for range max(n, 1) {
			l := c.e.layout.Rotate(c.e.win, back)
			c.e.layout = l
		}
		c.e.emit(LayoutChanged{})
		return nil
	})
}

func moveWindow(name string, dir Dir, first bool) *Action {
	return windowAction(name, func(c *Context, _ int) error {
		c.e.layout = c.e.layout.MoveToEdge(c.e.win, dir, first)
		c.e.emit(LayoutChanged{})
		return nil
	})
}

// resizeTo implements :resize and :vertical resize.
func resizeTo(c *Context, dir Dir) error {
	e := c.e
	arg := strings.TrimSpace(c.Args())
	cur, total := e.win.rect.H, e.area.H
	if dir == Columns {
		cur, total = e.win.rect.W, e.area.W
	}
	want := total // no argument: as large as possible
	if arg != "" {
		n, err := strconv.Atoi(arg)
		if err != nil {
			return fmt.Errorf("invalid size: %s", arg)
		}
		want = n
		if arg[0] == '+' || arg[0] == '-' {
			want = cur + n
		} else if dir == Rows {
			want = n + 1 // the status line
		}
	}
	e.layout = e.layout.SetSize(e.win, dir, want, func(w *Window) Rect { return w.rect })
	e.emit(LayoutChanged{})
	return nil
}

func installWindows(e *Editor, must func(error)) {
	for keys, a := range map[string]*Action{
		"s": ActionSplit, "S": ActionSplit, "<C-s>": ActionSplit,
		"v": ActionVSplit, "<C-v>": ActionVSplit,
		"n": ActionNewWindow, "<C-n>": ActionNewWindow,
		"c": ActionCloseWindow, "q": ActionQuitWindow, "<C-q>": ActionQuitWindow,
		"o": ActionOnlyWindow, "<C-o>": ActionOnlyWindow,
		"h": ActionWindowLeft, "<C-h>": ActionWindowLeft, "<Left>": ActionWindowLeft,
		"j": ActionWindowDown, "<C-j>": ActionWindowDown, "<Down>": ActionWindowDown,
		"k": ActionWindowUp, "<C-k>": ActionWindowUp, "<Up>": ActionWindowUp,
		"l": ActionWindowRight, "<C-l>": ActionWindowRight, "<Right>": ActionWindowRight,
		"w": ActionWindowNext, "<C-w>": ActionWindowNext, "W": ActionWindowPrev, "p": ActionWindowPrev,
		"+": ActionWindowTaller, "-": ActionWindowShorter, ">": ActionWindowWider, "<lt>": ActionWindowNarrower,
		"_": ActionWindowMaxHigh, "|": ActionWindowMaxWide, "=": ActionWindowEqualize,
		"x": ActionWindowExchange, "<C-x>": ActionWindowExchange, "r": ActionWindowRotate, "<C-r>": ActionWindowRotate,
		"R": ActionWindowRotateBack, "K": ActionWindowMoveTop, "J": ActionWindowMoveBottom,
		"H": ActionWindowMoveLeft, "L": ActionWindowMoveRight, "f": ActionSplitGotoFile, "<C-f>": ActionSplitGotoFile,
	} {
		must(e.Normal.Keys.Bind("<C-w>"+keys, a))
	}
	must(e.Command(CmdResize, "resize", "res"))
	must(e.Command(CmdVertical, "vertical", "vert"))
	must(e.Normal.Keys.Bind("<C-^>", ActionAlternate))
	must(e.Normal.Keys.Bind("<C-6>", ActionAlternate))
}
