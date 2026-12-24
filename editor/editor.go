package editor

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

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
	Normal *Mode
	Insert *Mode
	// Replace overwrites text as you type (R); it counts as insert mode
	// for dot-repeat and the like.
	Replace *Mode
	Pending *Mode // keys after an operator: motions and text objects
	// Visual and VisualLine select text: motions move each selection's
	// head, operators act on the selections.
	Visual     *Mode
	VisualLine *Mode
	// Prompt edits a line on the message line (":", "/", package prompts).
	Prompt *Mode
	// PickerMode edits a picker's query and moves its selection.
	PickerMode *Mode
	// MenuKeys are checked first in insert mode while a completion menu
	// is shown.
	MenuKeys Keymap

	// FS is used to read and write files; nil means no file access.
	FS FS
	// Registers holds yanked and deleted text; set Registers.Clipboard
	// to connect the system clipboard.
	Registers Registers
	// Indent is one level of indentation for > and <.
	Indent string
	// Wrap wraps long lines; otherwise they scroll horizontally.
	Wrap bool
	// TextWidth, if positive, breaks lines typed past it at a blank and
	// is the width gq formats to (vim's textwidth); a language's
	// TextWidth applies without it.
	TextWidth int
	// HLSearch shows the matches of the last search, with a search
	// decorator installed (vim's hlsearch).
	HLSearch bool
	// IncSearch moves to the first match while a search pattern is
	// typed, showing every match (vim's incsearch).
	IncSearch bool
	// ScrollOff is how many lines are kept visible above and below the
	// cursor (vim's scrolloff), at most half the window; SideScrollOff
	// how many columns left and right of it in unwrapped lines
	// (sidescrolloff).
	ScrollOff, SideScrollOff int
	// Gutter is the columns left of the text, in order.
	Gutter []GutterColumn
	// TaskTimeout bounds background tasks that set no timeout.
	TaskTimeout time.Duration
	// CallbackBudget is how long a main-loop callback may take before
	// the watchdog reports it.
	CallbackBudget time.Duration
	// SaveHookTimeout bounds how long a save waits for its hooks.
	SaveHookTimeout time.Duration
	// IgnoreCase makes searches (/, ?, n, :s) case-insensitive; with
	// SmartCase, patterns containing upper case stay case-sensitive.
	IgnoreCase, SmartCase bool
	// WrapWords wraps long lines after a blank rather than at any
	// character (vim's linebreak), when Wrap is on.
	WrapWords bool
	// BreakIndent starts the continuation rows of wrapped lines at the
	// line's indentation (vim's breakindent).
	BreakIndent bool
	// MessageLine reserves the bottom row for messages and the prompt;
	// without it they cover the bottom status line while shown.
	MessageLine bool
	// Theme is how everything looks.
	Theme Theme
	// TabMarker, if set, is shown in the first cell of each tab (in the
	// theme's Invisible style), like vim's list or vis's showtabs.
	TabMarker string
	// DiagnosticStyle is how diagnostics are shown.
	DiagnosticStyle DiagnosticStyle
	// Home is the user's home directory, for ~ in file names (the shell
	// sets it; the core doesn't read the environment).
	Home string
	// Open, if set, opens a URL or file with the system's handler (gx);
	// the core doesn't run programs itself.
	Open func(target string) error
	// Program, if set, returns a function running argv on the terminal,
	// for Context.RunInteractive (K runs KeywordPrg with it).
	Program func(argv []string) func() error
	// KeywordPrg looks up the word under the cursor (K, vim's
	// keywordprg): a program and its arguments, or an ex command
	// starting with ":".
	KeywordPrg string
	// FoldMethod is where folds come from (vim's foldmethod): "manual"
	// (or empty) for zf, "indent", or a fold source a package added
	// ("lsp", "treesitter"), which falls back to indent where it can't
	// serve a buffer.
	FoldMethod string
	// FoldLevel is the depth past which folds found for a buffer start
	// closed (foldlevel): 0 closes all, a large number none.
	FoldLevel int
	// TopBar, if set, draws a row above the windows (a tab line).
	TopBar Bar
	// CloseLastWindow, if set, is called when :q closes the layout's
	// last window; returning true keeps the editor running (a tabs
	// package shows another layout).
	CloseLastWindow func(c *Context) bool
	// StatusLine draws each window's status line; nil means
	// DefaultStatusLine.
	StatusLine Bar
	// AutoIndent returns the indentation for a new line opened after (or,
	// with above, before) the line containing off. nil disables it.
	AutoIndent func(t text.Text, off int64, above bool) []byte

	mode *Mode
	win  *Window
	msg  string
	quit bool

	// command being typed
	seq     []Key
	count   int
	reg     rune // register named with "x, 0 if none
	readReg bool // the next key names a register
	op      *Operator
	opKeys  []Key
	opCount int
	prefix  int     // count typed before the command, not after an operator
	argFor  Binding // binding waiting for its character argument
	arg     rune
	haveArg bool

	// dot repeat: the events of the command being typed and of the last
	// command that changed the buffer
	rec        []Input
	recVersion uint64
	recPrefix  int
	dot        []Input
	dotPrefix  int
	dotReplay  bool

	// macros
	macroReg   rune // register being recorded into, 0 if none
	macroKeys  []Key
	macroDepth int
	noremap    int // replaying a :noremap mapping
	// insertOnce is set while a normal-mode command runs from insert
	// mode (<C-o>): armed until that key is handled, with the clamped
	// positions of cursors that were past their line's end.
	insertOnce      bool
	insertOnceArmed bool
	insertOnceEOL   []int64
	fileMarks       map[rune]*fileMark // A–Z
	prevDir         string             // :cd -
	// tooDeep stops every macro, @: and :normal running once one of
	// them recursed too deep, until the next key typed.
	tooDeep   bool
	lastMacro rune
	failed    bool // a command failed; stops macro playback

	lastFind   find // for ; and ,
	fromVisual bool // the command left visual mode
	// block makes visual mode select a block (<C-v>); lastBlock is
	// whether the last visual selection was one (gv); storeBlock makes
	// Store keep text as a block.
	block, lastBlock, storeBlock bool
	// blockCursors: the cursors of a block insert (I, A, c) become one
	// when it ends.
	blockCursors bool

	prompt        *prompt
	commands      map[string]*Action
	cmdHistory    []string
	searchHistory []string
	lastPattern   string
	searchHidden  bool // :nohlsearch until the next search
	inc           *incSearch
	searchForward bool
	keepVisual    bool // the command made selections; stay in visual mode
	suspend       bool
	saving        int // saves waiting for their hooks; input is held
	saveHooks     []saveHook
	installing    string            // source of registrations: "core", a package, or "" (main.go)
	commandSrc    map[string]string // source of each command name

	picker *pickerState
	menu   *menuState
	info   *Info

	buffers     []*Buffer
	nextBufID   int
	layout      Layout
	subscribers []func(*Context, Event)
	decorators  []namedDecorator
	loop        loop

	languages     []*Language
	contributions []*contribution
	shared        map[any]any
	interactive   *Interactive
	searchCache   *compiledSearch
	readCommand   func(c *Context, cmd string) error          // :r !cmd
	writeCommand  func(c *Context, cmd string, r Range) error // :w !cmd
	replaceOnType *typeOver
	askKey        *keyQuestion
	redraw        bool // <C-l>: the shell redraws every cell
	health        []healthCheck
	argComplete   map[string]ArgCompleter
	messages      []loggedMessage // :messages
	lastLogged    string
	offscreen     []*Window // open windows left out of the layout (other tabs)
	qf            placeList
	argList       []string
	foldSources   map[string]FoldSource
	settings      []setOption // added by packages (AddSetting)
	lastMotion    *Motion     // the motion of the command being finished
	argIndex      int
	// area is the windows' screen area at the last render.
	area Rect
	// forceSave makes the next save replace a read-only file (:w!).
	forceSave bool
	// lastSub is the last substitution (for :s, & and g&).
	lastSub *substitution
	// lastVisual is the visual mode last left (gv).
	lastVisual *Mode
	// replaceUndo holds, per cursor, what replace mode overwrote.
	replaceUndo [][]replaced
	// Lines holding indentation the editor inserted in this insert
	// session (dropUnusedIndent).
	aiBuf   *Buffer
	aiMarks []text.Mark
	// Where a counted insert started (startInsert).
	insBuf   *Buffer
	insMarks []text.Mark
	// typedFrom marks where the primary cursor started inserting, for
	// the ". register.
	typedFrom text.Mark
	typedBuf  *Buffer
	insCount  int
	insLine   bool
}

// TakeSuspend reports whether the user asked to suspend the editor
// (<C-z>), clearing the request. The terminal shell handles it.
func (e *Editor) TakeSuspend() bool {
	s := e.suspend
	e.suspend = false
	return s
}

// TakeRedraw reports whether the user asked to redraw the whole screen
// (<C-l>), clearing the request. The terminal shell handles it.
func (e *Editor) TakeRedraw() bool {
	r := e.redraw
	e.redraw = false
	return r
}

// New returns an editor showing b, with the standard modes and keys.
func New(b *Buffer) *Editor {
	e := &Editor{
		Normal:     &Mode{Name: "NORMAL", Grammar: true},
		Insert:     &Mode{Name: "INSERT", Fallback: insertKey, Cursor: CursorBar},
		Replace:    &Mode{Name: "REPLACE", Fallback: replaceKey, Cursor: CursorUnderline},
		Pending:    &Mode{Name: "PENDING", Grammar: true},
		Visual:     &Mode{Name: "VISUAL", Grammar: true},
		VisualLine: &Mode{Name: "VISUAL LINE", Grammar: true},
		Prompt:     &Mode{Name: "PROMPT", Fallback: promptKey, Cursor: CursorBar},
		PickerMode: &Mode{Name: "PICK", Fallback: promptKey, Cursor: CursorBar},
	}
	e.mode = e.Normal
	e.Indent = "\t"
	e.AutoIndent = CopyIndent
	e.Wrap = true
	e.IncSearch = true
	e.HLSearch = true
	e.TaskTimeout = 30 * time.Second
	e.KeywordPrg = "man"
	e.CallbackBudget = 50 * time.Millisecond
	e.SaveHookTimeout = 5 * time.Second
	e.Theme = DefaultTheme()
	e.WrapWords = true
	e.BreakIndent = true
	e.DiagnosticStyle = DefaultDiagnosticStyle()
	e.loop.init()
	for _, m := range []*Mode{e.Normal, e.Insert, e.Pending, e.Visual, e.VisualLine, e.Prompt, e.PickerMode} {
		m.Keys.owner = e
	}
	e.MenuKeys.owner = e
	e.installing = "core"
	e.win = NewWindow(b)
	e.layout = Leaf(e.win)
	e.AddBuffer(b)
	installDefaults(e)
	e.installing = ""
	return e
}

// Package is a feature package: it registers bindings, commands,
// decorators and subscriptions through the editor's ordinary API.
type Package interface {
	Name() string
	Install(e *Editor) error
}

// PackageFunc makes a Package from a name and an install function.
func PackageFunc(name string, install func(e *Editor) error) Package {
	return pkgFunc{name, install}
}

type pkgFunc struct {
	name    string
	install func(e *Editor) error
}

func (p pkgFunc) Name() string            { return p.name }
func (p pkgFunc) Install(e *Editor) error { return p.install(e) }

// Use installs packages. Everything a package registers is tagged with
// its name: a binding or command registered by two packages is an
// error naming both, a package may replace core defaults, and a binding
// made from main.go (outside Use) always wins.
func (e *Editor) Use(pkgs ...Package) error {
	for _, p := range pkgs {
		outer := e.installing // a package may install others it needs
		e.installing = p.Name()
		err := p.Install(e)
		e.installing = outer
		if err != nil {
			return fmt.Errorf("%s: %w", p.Name(), err)
		}
	}
	return nil
}

// AsDefault runs fn, which registers bindings and commands, as the core
// does its defaults: any package or main.go may replace them, whenever it
// is installed.
func (e *Editor) AsDefault(fn func() error) error {
	outer := e.installing
	e.installing = "core"
	defer func() { e.installing = outer }()
	return fn()
}

// AddMode registers a mode created by a package, so its bindings are
// tagged with their source.
func (e *Editor) AddMode(m *Mode) { m.Keys.owner = e }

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
	if e.reg != 0 {
		s = `"` + string(e.reg)
	} else if e.readReg {
		s = `"`
	}
	if e.count > 0 || e.opCount > 0 {
		s += fmt.Sprint(max(e.opCount, 1) * max(e.count, 1))
	}
	return s + formatKeys(e.opKeys) + formatKeys(e.seq)
}

// Quitting reports whether the editor has been asked to quit.
func (e *Editor) Quitting() bool { return e.quit }

// Motion binds a motion in normal, operator-pending and visual modes.
func (e *Editor) Motion(keys string, m *Motion) error {
	for _, mode := range []*Mode{e.Normal, e.Pending, e.Visual, e.VisualLine} {
		if err := mode.Keys.Bind(keys, m); err != nil {
			return err
		}
	}
	return nil
}

// TextObject binds a text object in operator-pending and visual modes.
func (e *Editor) TextObject(keys string, o *TextObject) error {
	for _, mode := range []*Mode{e.Pending, e.Visual, e.VisualLine} {
		if err := mode.Keys.Bind(keys, o); err != nil {
			return err
		}
	}
	return nil
}

// Operator binds an operator in normal and visual modes.
func (e *Editor) Operator(keys string, o *Operator) error {
	for _, mode := range []*Mode{e.Normal, e.Visual, e.VisualLine} {
		if err := mode.Keys.Bind(keys, o); err != nil {
			return err
		}
	}
	return nil
}

// visual reports whether visual mode is active, including under a
// prompt opened from it.
func (e *Editor) visual() bool {
	m := e.mode
	if m == e.Prompt && e.prompt != nil {
		m = e.prompt.from
	}
	return m == e.Visual || m == e.VisualLine
}

// Recording returns the register a macro is being recorded into, 0 if
// none.
func (e *Editor) Recording() rune { return e.macroReg }

// Handle processes one input event. While a BlockEdits task runs, input
// is held back and handled when it is done.
func (e *Editor) Handle(ev Input) {
	if e.blocked() {
		e.loop.held = append(e.loop.held, ev)
		return
	}
	e.tooDeep = false
	if e.macroReg != 0 && e.macroDepth == 0 {
		switch ev := ev.(type) {
		case Key:
			e.macroKeys = append(e.macroKeys, ev)
		case Paste:
			for _, r := range ev.Text {
				k := Key{Code: KeyRune, Rune: r}
				if r == '\n' {
					k = Key{Code: KeyEnter}
				}
				e.macroKeys = append(e.macroKeys, k)
			}
		}
	}
	e.handleInput(ev)
}

func (e *Editor) handleInput(ev Input) {
	switch ev := ev.(type) {
	case Key:
		e.handleKey(ev)
		e.endInsertOnce()
	case Paste:
		if p := e.prompt; p != nil && (e.mode == e.Prompt || e.mode == e.PickerMode) {
			// Into the command line or picker query: one line.
			text := strings.ReplaceAll(strings.TrimRight(ev.Text, "\n"), "\n", " ")
			p.insert(text)
			if e.picker != nil {
				e.refreshPicker()
			}
			return
		}
		e.record(ev)
		e.paste(ev.Text)
	case Focus:
		if ev.In {
			e.emit(FocusGained{})
		}
	}
	e.promptChanged()
}

// record adds an event to the command being recorded for dot-repeat.
func (e *Editor) record(ev Input) {
	if e.dotReplay {
		return
	}
	if len(e.rec) == 0 {
		e.recVersion = e.win.buf.Version()
	}
	e.rec = append(e.rec, ev)
}

func (e *Editor) ctx() *Context { return &Context{e: e, Count: e.count} }

// Context returns a context for using the editor outside a binding, such
// as from main.go or a package's setup. It must be used on the main loop.
func (e *Editor) Context() *Context { return e.ctx() }

func (e *Editor) handleKey(k Key) {
	e.msg = ""
	if e.info != nil && e.scrollInfo(k) {
		return
	}
	if e.replaceOnType != nil && e.typeOverRange(k) {
		return
	}
	if ask := e.askKey; ask != nil {
		e.askKey = nil
		c := e.ctx()
		ask.fn(c, k)
		if e.askKey == nil {
			e.finish()
		}
		return
	}
	e.info = nil // any other key closes an info box
	if e.menu != nil && e.inserting() && len(e.seq) == 0 {
		if b, _ := e.MenuKeys.lookup([]Key{k}); b != nil {
			e.record(k)
			e.dispatch(b)
			return
		}
	}
	defer func() {
		e.refreshPicker()
		e.refreshMenu()
	}()
	m := e.Mode()
	if m.Grammar && len(e.seq) == 0 && e.argFor == nil && !e.readReg && k.Code == KeyRune && k.Mods == 0 &&
		('1' <= k.Rune && k.Rune <= '9' || k.Rune == '0' && e.count > 0) {
		e.count = min(e.count*10+int(k.Rune-'0'), 1<<30)
		if e.op == nil {
			e.prefix = e.count
		} else {
			e.record(k)
		}
		return
	}
	e.record(k)
	if e.argFor != nil {
		b := e.argFor
		e.argFor = nil
		r, ok := argRune(k)
		if !ok {
			e.cancel()
			return
		}
		e.arg, e.haveArg = r, true
		e.dispatch(b)
		return
	}
	if e.readReg {
		e.readReg = false
		if k.Code != KeyRune || k.Mods != 0 || !e.Registers.Valid(k.Rune) {
			e.msg = "invalid register " + k.String()
			e.fail()
			return
		}
		e.reg = k.Rune
		return
	}
	if m.Grammar && e.op == nil && len(e.seq) == 0 && k == (Key{Code: KeyRune, Rune: '"'}) {
		e.readReg = true
		return
	}
	if k.Code == KeyEsc && (e.op != nil || len(e.seq) > 0 || e.count > 0 || e.reg != 0 || e.mode == e.Normal) {
		if e.mode == e.Normal && e.op == nil && len(e.seq) == 0 && e.count == 0 && e.reg == 0 {
			// Esc with nothing pending drops all but the primary selection.
			if sels := e.win.Selections(); len(sels) > 1 {
				e.win.SetSelections([]Selection{sels[e.win.primary]}, 0)
			}
		}
		e.cancel()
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
		e.fail()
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

// takesArg reports whether b needs a character typed after its keys.
func takesArg(b Binding) bool {
	switch b := b.(type) {
	case *Motion:
		return b.Arg
	case *TextObject:
		return b.Arg
	case *Action:
		return b.Arg
	}
	return false
}

func (e *Editor) dispatch(b Binding) {
	if b == ActionRecordMacro && e.macroReg != 0 {
		e.stopMacro()
		e.cancel()
		return
	}
	if takesArg(b) && !e.haveArg {
		e.argFor = b
		return
	}
	c := e.ctx()
	switch b := b.(type) {
	case *Operator:
		if e.visual() {
			e.op = b
			e.operateVisual()
			break
		}
		if e.op != nil {
			e.msg = "unknown key " + e.PendingKeys()
			e.fail()
			return
		}
		e.op, e.opKeys, e.opCount = b, e.seq, e.count
		e.seq, e.count = nil, 0
		return
	case *Motion:
		if e.op != nil {
			c.Count = e.totalCount()
			e.operate(e.motionRangesLinewise(c, b))
		} else {
			e.lastMotion = b
			e.move(c, b)
		}
	case *TextObject:
		if e.visual() {
			e.selectObject(c, b)
			break
		}
		if e.op == nil {
			e.msg = "text object " + b.Name + " needs an operator"
			break
		}
		var ranges []Range
		for _, s := range e.win.Selections() {
			if r, ok := b.Fn(c, s, max(e.totalCount(), 1)); ok {
				if b.Linewise {
					r = lineRange(c.Text(), r.Start, r.End)
				}
				ranges = append(ranges, r)
			}
		}
		e.operate(ranges, b.Linewise)
	case *Action:
		if b.NoRepeat {
			e.rec = nil
		}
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
	from := sels[e.win.primary].Head
	buf := e.win.buf
	defer func() {
		if to := e.win.Selections()[e.win.primary].Head; m.Jump && to != from && e.win.buf == buf {
			e.win.pushJump(from)
		}
	}()
	out := make([]Selection, len(sels))
	cols := make([]int, len(sels))
	moved := false
	for i, s := range sels {
		out[i], cols[i] = s, -1
		p, ok := m.Fn(c, Pos{s.Head, e.win.col(i)}, max(c.Count, 1))
		if e.win.buf != buf {
			return // the motion went to another buffer (a file mark)
		}
		if ok {
			out[i], cols[i] = Cursor(p.Off), p.Col
			if e.visual() {
				out[i].Anchor = s.Anchor
			}
			moved = true
		}
	}
	if !moved {
		e.failed = true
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
			// Changing nothing at a line end still starts inserting
			// (s, cl, C, cw on an empty line), as in vim.
			if e.op == OpChange && (m == MotionRight || m == MotionLineEnd || m == MotionWordStart || m == MotionBigWordStart) {
				ranges = append(ranges, Range{s.Head, s.Head})
			}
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

// motionRangesLinewise returns the ranges of m from every cursor and
// whether to operate on whole lines, with vim's rules for exclusive
// motions ending at a line start (d}, c/pat): the end moves back to the
// end of the previous line, and when every range also starts at or
// before its line's first non-blank, the operation is linewise.
func (e *Editor) motionRangesLinewise(c *Context, m *Motion) ([]Range, bool) {
	ranges := e.motionRanges(c, m)
	if m.Linewise || m.Inclusive || len(ranges) == 0 {
		return ranges, m.Linewise
	}
	t := e.win.buf.Text()
	linewise := true
	adjusted := false
	for i, r := range ranges {
		if r.End <= r.Start || r.End >= t.Size() || lineStart(t, r.End) != r.End || lineStart(t, r.Start) == lineStart(t, r.End) {
			linewise = false
			continue
		}
		adjusted = true
		ranges[i].End = lineEnd(t, r.End-1)
		if r.Start > firstNonBlank(t, r.Start) {
			linewise = false
		}
	}
	if !adjusted {
		return ranges, false
	}
	if linewise {
		for i, r := range ranges {
			ranges[i] = lineRange(t, r.Start, max(r.End-1, r.Start))
		}
	}
	return ranges, linewise
}

// operateLines applies the pending operator to count lines from each
// cursor (dd, 3cc).
func (e *Editor) operateLines() {
	t := e.win.buf.Text()
	n := int64(max(e.totalCount(), 1))
	var ranges []Range
	for _, s := range e.win.Selections() {
		line, _ := t.LineOf(s.Head)
		last, _ := e.win.buf.linesDown(line, n-1)
		if n > 1 && last == e.win.buf.visibleLine(line) {
			continue // no lines below to take, as in vim (2dd on the last line)
		}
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
	ranges, linewise = e.wholeFolds(ranges, linewise)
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
	e.seq, e.count, e.prefix = nil, 0, 0
	e.reg, e.readReg = 0, false
	e.argFor, e.arg, e.haveArg = nil, 0, false
	e.op, e.opKeys, e.opCount = nil, nil, 0
}

// cancel abandons the command being typed.
func (e *Editor) cancel() {
	e.reset()
	if !e.inserting() {
		e.rec = nil
	}
}

// fail abandons the command being typed as an error, which stops macro
// playback.
func (e *Editor) fail() {
	e.cancel()
	e.failed = true
}

// finish ends a command: unless it entered insert mode, its edits become
// one undo state, cursors are kept on characters, and a command that
// changed the buffer becomes the one dot repeats.
func (e *Editor) finish() {
	prefix := e.prefix
	e.reset()
	if !e.visual() {
		e.block = false
	}
	e.trackTyped()
	e.adjustFolds()
	if e.inserting() {
		e.recPrefix = max(e.recPrefix, prefix)
		return
	}
	e.win.buf.Commit()
	if !e.insertOnce || e.insertOnceArmed || e.mode != e.Normal {
		// Back in insert mode after <C-o>, a cursor may stay past
		// the line's end.
		e.clampCursors()
	}
	if e.visual() || e.fromVisual {
		// Changes made from visual mode are not repeated: they would
		// replay without their selection.
		e.rec, e.recPrefix, e.fromVisual = nil, 0, false
		return
	}
	if len(e.rec) > 0 && e.win.buf.Version() != e.recVersion {
		e.dot, e.dotPrefix = e.rec, max(prefix, e.recPrefix)
	}
	e.rec, e.recPrefix = nil, 0
}

// repeat replays the last change, with count replacing its count.
func (e *Editor) repeat(count int) {
	if len(e.dot) == 0 || e.dotReplay {
		return // nothing to repeat, or a . within the repeated keys
	}
	if count > 0 {
		e.dotPrefix = count
	}
	e.reset()
	// "1p... puts "2, "3 and on, as in vim.
	if len(e.dot) >= 2 {
		if q, ok := e.dot[0].(Key); ok && q.Code == KeyRune && q.Rune == '"' {
			if d, ok := e.dot[1].(Key); ok && d.Code == KeyRune && '1' <= d.Rune && d.Rune < '9' {
				e.dot = slices.Clone(e.dot)
				d.Rune++
				e.dot[1] = d
			}
		}
	}
	e.dotReplay = true
	defer func() { e.dotReplay = false }()
	if e.dotPrefix > 0 {
		for _, r := range fmt.Sprint(e.dotPrefix) {
			e.handleKey(Key{Code: KeyRune, Rune: r})
		}
	}
	for _, ev := range e.dot {
		e.handleInput(ev)
	}
}

// maxMacroDepth bounds macros calling macros.
const maxMacroDepth = 100

func (e *Editor) startMacro(reg rune) {
	if !('a' <= reg && reg <= 'z' || 'A' <= reg && reg <= 'Z') {
		e.msg = "invalid register " + string(reg)
		return
	}
	e.macroReg, e.macroKeys = reg, nil
}

func (e *Editor) stopMacro() {
	keys := e.macroKeys
	if n := len(keys); n > 0 {
		keys = keys[:n-1] // the q that stopped recording
	}
	e.Registers.Set(e.macroReg, Register{Values: [][]byte{[]byte(formatKeys(keys))}})
	e.macroReg, e.macroKeys = 0, nil
}

// playMacro runs the keys in a register count times, stopping at the
// first failing command.
func (e *Editor) playMacro(reg rune, count int) {
	if reg == '@' {
		reg = e.lastMacro
	}
	if reg == 0 {
		e.msg = "no previous macro"
		return
	}
	if e.macroDepth >= maxMacroDepth || e.tooDeep {
		e.msg = "macro recursion too deep"
		e.failed, e.tooDeep = true, true
		return
	}
	r, err := e.ctx().GetRegister(reg)
	if err != nil {
		e.msg = err.Error()
		return
	}
	if reg == ':' {
		// @: repeats the last command line.
		line := string(r.Joined())
		if line == "" {
			e.msg = "no previous command line"
			return
		}
		e.lastMacro = reg
		e.reset()
		e.macroDepth++
		defer func() { e.macroDepth-- }()
		e.failed = false
		for range max(count, 1) {
			if e.Execute(line); e.failed || e.tooDeep {
				return
			}
		}
		return
	}
	keys, err := ParseKeys(string(r.Joined()))
	if err != nil {
		e.msg = err.Error()
		return
	}
	e.lastMacro = reg
	e.reset()
	e.macroDepth++
	defer func() { e.macroDepth-- }()
	e.failed = false
	for range max(count, 1) {
		for _, k := range keys {
			e.handleKey(k)
			if e.failed {
				return
			}
		}
	}
}

// clampCursors keeps normal-mode cursors on a character: not on a line
// break unless the line is empty, not past the end.
func (e *Editor) clampCursors() {
	t := e.win.buf.Text()
	sels := e.win.Selections()
	changed := false
	for i, s := range sels {
		p := normalPos(t, s.Head)
		if e.visual() {
			// In visual mode the head may sit on a line break ($
			// selects it, as in vim).
			p = visualPos(t, s.Head)
			if a := visualPos(t, s.Anchor); p != s.Head || a != s.Anchor {
				sels[i] = Selection{a, p}
				changed = true
			}
			continue
		}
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

// visualPos keeps a visual-mode position inside the text; the final
// line break counts as the last line's end only when the line is empty.
func visualPos(t text.Text, p int64) int64 {
	if t.Size() == 0 {
		return 0
	}
	p = max(p, 0)
	if p >= t.Size() {
		p = prevCluster(t, t.Size())
	}
	if p == t.Size()-1 && byteAt(t, p) == '\n' && p > 0 && byteAt(t, p-1) != '\n' {
		return normalPos(t, p)
	}
	return p
}

// clusterStart returns the start of the character (grapheme cluster)
// containing p.
func clusterStart(t text.Text, p int64) int64 {
	if p <= 0 {
		return 0
	}
	// ASCII only continues a cluster as the \n of \r\n.
	if c := byteAt(t, p); c >= 0 && c < 0x80 && (c != '\n' || byteAt(t, p-1) != '\r') {
		return p
	}
	return prevCluster(t, p+1)
}

func normalPos(t text.Text, p int64) int64 {
	if t.Size() == 0 {
		return 0
	}
	p = max(p, 0)
	if p >= t.Size() {
		p = prevCluster(t, t.Size()) // the last character, whatever its size
	} else {
		p = clusterStart(t, p)
	}
	if le := lineEnd(t, p); p >= le {
		if ls := lineStart(t, p); le > ls {
			return prevCluster(t, le)
		}
		return le
	}
	return p
}

func (e *Editor) paste(s string) {
	if !e.inserting() {
		e.reset()
	}
	e.insertAtCursors([]byte(s))
	if !e.inserting() {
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
	cs := make([]Change, len(sels))
	for i, s := range sels {
		cs[i] = Change{Off: s.Head, Ins: p}
	}
	e.win.buf.ReplaceMany(cs)
}

// scrollInfo scrolls an open info box for <C-d>, <C-u>, <C-e>, <C-y>.
func (e *Editor) scrollInfo(k Key) bool {
	if k.Code != KeyRune || k.Mods != ModCtrl {
		return false
	}
	in := e.info
	half := max(in.rows/2, 1)
	switch k.Rune {
	case 'd':
		in.top += half
	case 'u':
		in.top = max(in.top-half, 0)
	case 'e':
		in.top++
	case 'y':
		in.top = max(in.top-1, 0)
	default:
		return false
	}
	return true
}

// inserting reports whether typing inserts text: insert or replace mode.
func (e *Editor) inserting() bool { return e.mode == e.Insert || e.mode == e.Replace }

// argRune returns the character a key stands for as an argument (r, f,
// <C-v>): itself, a tab for <Tab>, a control character for Ctrl+letter.
func argRune(k Key) (rune, bool) {
	switch {
	case k.Code == KeyRune && k.Mods&^ModShift == 0:
		return k.Rune, true
	case k.Code == KeyRune && k.Mods == ModCtrl && (k.Rune >= 'a' && k.Rune <= 'z' || k.Rune >= '@' && k.Rune <= '_'):
		return k.Rune & 0x1f, true
	case k.Code == KeyTab && k.Mods == 0:
		return '\t', true
	}
	return 0, false
}

func insertKey(c *Context, k Key) {
	if k.Code != KeyRune || k.Mods&^ModShift != 0 {
		c.e.msg = "unknown key " + k.String()
		return
	}
	c.e.insertAtCursors([]byte(string(k.Rune)))
	if k.Rune != ' ' && k.Rune != '\t' {
		c.e.autoWrap(c)
	}
}

// Context is what bindings receive: access to the editor for the
// duration of one command.
type Context struct {
	e *Editor
	// Count is the count typed before the command, 0 if none.
	Count int
	cmd   Cmd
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

// Arg returns the character typed after a binding that takes one.
func (c *Context) Arg() rune { return c.e.arg }

// Register returns the register named for this command, 0 if none.
func (c *Context) Register() rune { return c.e.reg }

// Store saves the text of ranges taken by op in the named register, or
// where the register policy says.
func (c *Context) Store(op *Operator, ranges []Range, linewise bool) {
	t := c.Text()
	r := Register{Linewise: linewise, Block: c.e.storeBlock && !linewise}
	for _, rg := range ranges {
		b, err := t.Bytes(rg.Start, rg.End-rg.Start)
		if err != nil {
			c.Message("%v", err)
			return
		}
		if linewise {
			b = linewiseValue(b)
		}
		r.Values = append(r.Values, b)
	}
	if op == OpYank && len(ranges) > 0 {
		b := c.Buffer()
		start, end := ranges[0].Start, ranges[len(ranges)-1].End
		b.setMark('[', start)
		b.setMark(']', max(prevCluster(t, end), start))
	}
	if err := c.e.Registers.store(c.e.reg, RegisterOp{op, linewise}, r); err != nil {
		c.Message("clipboard: %v", err)
	}
	if op == OpYank {
		c.e.emit(Yanked{c.Buffer(), slices.Clone(ranges), linewise})
	}
}

// Shared returns the per-editor value stored under key, creating it with
// create on first use. Packages that others add to (a language server
// client that language packages register servers with) keep their state
// here, so there is one instance per editor whoever asks first.
func (e *Editor) Shared(key any, create func() any) any {
	if e.shared == nil {
		e.shared = map[any]any{}
	}
	if v, ok := e.shared[key]; ok {
		return v
	}
	v := create()
	e.shared[key] = v
	return v
}

// HasShared reports whether a shared value exists under key.
func (e *Editor) HasShared(key any) bool {
	_, ok := e.shared[key]
	return ok
}

// linewiseValue normalizes whole lines to end with their line break: a
// range at the end of the text starts with the break before its lines.
func linewiseValue(b []byte) []byte {
	switch {
	case bytes.HasPrefix(b, []byte("\r\n")) && !bytes.HasSuffix(b, []byte("\n")):
		return append(b[2:], "\r\n"...)
	case bytes.HasPrefix(b, []byte("\n")) && !bytes.HasSuffix(b, []byte("\n")):
		return append(b[1:], '\n')
	case !bytes.HasSuffix(b, []byte("\n")):
		return append(b, '\n')
	}
	return b
}

// GetRegister returns the content of a register, including the
// read-only ones that depend on editor state.
func (c *Context) GetRegister(name rune) (Register, error) {
	switch name {
	case '%':
		return Register{Values: [][]byte{[]byte(c.Buffer().Path)}}, nil
	case 0:
		name = '"'
	}
	return c.e.Registers.Get(name)
}

// SetMode switches the mode.
func (c *Context) SetMode(m *Mode) { c.e.mode = m }

// Editor returns the editor, for the rare binding that needs more than
// the context provides.
func (c *Context) Editor() *Editor { return c.e }

// Message shows a message in the status line.
func (c *Context) Message(format string, args ...any) {
	c.e.msg = fmt.Sprintf(format, args...)
}

// Save runs the save hooks on the current buffer, writes it, and then
// calls then (if not nil) with the result. Hooks may finish later, so
// then may run after Save returns.
func (c *Context) Save(then func(c *Context, err error)) {
	c.e.saveBuffer(c.Buffer(), then)
}

// SaveHook runs before a buffer is written and may change it (format,
// trim whitespace). It calls done on the main loop when finished,
// possibly later from a task callback; the write waits for every hook,
// holding input, up to Editor.SaveHookTimeout.
type SaveHook func(c *Context, b *Buffer, done func())

type saveHook struct {
	name, source string
	fn           SaveHook
}

// AddSaveHook registers a save hook. Hooks run in registration order.
func (e *Editor) AddSaveHook(name string, h SaveHook) {
	e.saveHooks = append(e.saveHooks, saveHook{name, sourceName(e.installing), h})
}

// saveBuffer runs the save hooks for b one after another, then writes it
// and calls then with the result. Input is held meanwhile.
func (e *Editor) saveBuffer(b *Buffer, then func(c *Context, err error)) {
	force := e.forceSave
	e.forceSave = false
	report := func(err error) {
		if err == nil && e.msg == "" { // a hook's message (a formatter error) stays
			e.msg = writtenMessage(b)
		}
		if then != nil {
			then(e.ctx(), err)
		} else if err != nil {
			e.msg = err.Error()
			e.failed = true
		}
	}
	if e.FS == nil {
		report(errors.New("no file access"))
		return
	}
	finished := false
	write := func() {
		if finished {
			return
		}
		finished = true
		e.saving--
		b.Commit()
		err := b.save(e.FS, force)
		if err == nil {
			e.emit(BufferSaved{b})
		}
		report(err)
	}
	e.saving++
	hooks := slices.Clone(e.saveHooks)
	var next func(i int)
	next = func(i int) {
		if finished {
			return
		}
		if i == len(hooks) {
			write()
			return
		}
		h := hooks[i]
		called := false
		done := func() {
			if !called {
				called = true
				next(i + 1)
			}
		}
		func() {
			defer func() {
				if r := recover(); r != nil {
					e.msg = fmt.Sprintf("save hook %s (%s) panicked: %v", h.name, h.source, r)
					done()
				}
			}()
			h.fn(e.ctx(), b, done)
		}()
	}
	if len(hooks) > 0 && e.SaveHookTimeout > 0 {
		time.AfterFunc(e.SaveHookTimeout, func() {
			e.post("save timeout", "", func(c *Context) {
				if !finished {
					e.msg = "save hooks timed out; wrote anyway"
					write()
				}
			})
		})
	}
	next(0)
}

// Execute runs a command line, as if typed after ":".
func (c *Context) Execute(line string) {
	saved := c.e.prompt
	c.e.Execute(line)
	if c.e.prompt == nil { // a command opening a picker keeps its prompt
		c.e.prompt = saved
	}
}

// Quit quits the editor at once, discarding unsaved changes.
func (c *Context) Quit() { c.e.quit = true }

// writtenMessage reports a write as vim does: name, lines and bytes. The
// line count is left out for huge files, where counting reads it all.
func writtenMessage(b *Buffer) string {
	t := b.Text()
	if t.Size() > 64<<20 {
		return fmt.Sprintf("%q %dB written", b.DisplayName(), t.Size())
	}
	lines := lastLine(t) + 1
	if t.Size() == 0 {
		lines = 0
	}
	return fmt.Sprintf("%q %dL, %dB written", b.DisplayName(), lines, t.Size())
}
