package editor

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jim-ww/vii/text"
)

// Command line: ":[range]name[!] [args]". Commands are Actions registered
// by name, so anything bindable to keys is also a command.

// LineRange is a range of lines, 0-based and inclusive.
type LineRange struct {
	First, Last int64
}

// cmdArgs is what a command invocation passes beyond the Context.
type Cmd struct {
	args   string
	bang   bool
	raw    string // arguments as typed, before trimming
	lines  *LineRange
	visual bool // run from visual mode; the selections are the target
}

// Command registers a under name and aliases for the command line.
// Registering a taken name is an error.
func (e *Editor) Command(a *Action, names ...string) error {
	if e.commands == nil {
		e.commands = make(map[string]*Action)
		e.commandSrc = make(map[string]string)
	}
	var take []string
	for _, n := range names {
		if old, ok := e.commands[n]; ok {
			replace, err := overrides(e.installing, e.commandSrc[n])
			if err != nil {
				return fmt.Errorf("command %q (%s): %v", n, old.Name, err)
			}
			if !replace {
				continue
			}
		}
		take = append(take, n)
	}
	for _, n := range take {
		e.commands[n] = a
		e.commandSrc[n] = e.installing
	}
	return nil
}

// Args returns the command's argument text.
func (c *Context) Args() string { return c.cmd.args }

// Bang reports whether the command was given with "!".
func (c *Context) Bang() bool { return c.cmd.bang }

// Lines returns the line range given to the command, if any. From visual
// mode it is the lines the selections cover.
func (c *Context) Lines() (LineRange, bool) {
	if c.cmd.lines == nil {
		return LineRange{}, false
	}
	return *c.cmd.lines, true
}

// FromVisual reports whether the command was run from visual mode, in
// which case it should act on the selections.
func (c *Context) FromVisual() bool { return c.cmd.visual }

// Execute runs a command line.
func (e *Editor) Execute(line string) {
	c := e.ctx()
	c.Count = 0
	e.Registers.Set(':', Register{Values: [][]byte{[]byte(line)}})
	if err := e.execute(c, line); err != nil {
		e.msg = err.Error()
		e.failed = true
	}
	e.finish()
}

func (e *Editor) execute(c *Context, line string) error {
	t := c.Text()
	s := strings.TrimLeft(line, " :")
	lines, rest, err := parseRange(c, s)
	if err != nil {
		return err
	}
	s = strings.TrimLeft(rest, " ")
	visual := e.visual()
	if lines == nil && visual {
		sels := e.win.Selections()
		first, _ := t.LineOf(sels[0].Start())
		last, _ := t.LineOf(sels[len(sels)-1].End())
		lines = &LineRange{first, last}
	}
	defer func() {
		if e.visual() && !e.keepVisual {
			e.leaveVisual()
		}
		e.keepVisual = false
	}()
	// Name: letters, or a single other character. Hyphenated names
	// (lsp-info) are taken when registered, so :s-a-b- still works.
	n := 0
	for n < len(s) && unicode.IsLetter(rune(s[n])) {
		n++
	}
	for m := n; m < len(s) && s[m] == '-'; {
		k := m + 1
		for k < len(s) && unicode.IsLetter(rune(s[k])) {
			k++
		}
		if k == m+1 {
			break
		}
		if _, ok := e.commands[s[:k]]; ok {
			n = k
		}
		m = k
	}
	if n == 0 && len(s) > 0 && s[0] != ' ' {
		n = 1
	}
	name, s := s[:n], s[n:]
	if name == "" {
		if lines == nil {
			return nil
		}
		// ":N" goes to a line.
		start, err := t.LineStart(lines.Last)
		if err != nil {
			return err
		}
		e.win.pushJump(e.win.Selections()[e.win.primary].Head)
		e.win.SetSelections([]Selection{Cursor(firstNonBlank(t, start))}, 0)
		return nil
	}
	a, ok := e.commands[name]
	if !ok {
		return fmt.Errorf("not a command: %s", name)
	}
	bang := strings.HasPrefix(s, "!")
	if bang {
		s = s[1:]
	}
	c.cmd = Cmd{args: strings.TrimSpace(s), raw: s, bang: bang, lines: lines, visual: visual}
	a.Fn(c, 0)
	return nil
}

// parseRange parses an optional line range ("%", ".", "$", "N", "a,b",
// with +N/-N offsets) at the start of s.
func parseRange(c *Context, s string) (*LineRange, string, error) {
	t := c.Text()
	if strings.HasPrefix(s, "%") {
		return &LineRange{0, lastLine(t)}, s[1:], nil
	}
	first, s, ok, err := parseAddress(c, s)
	if err != nil || !ok {
		return nil, s, err
	}
	last := first
	if strings.HasPrefix(s, ";") {
		// "a;b": b is relative to a, where the cursor moves.
		if start, err := t.LineStart(first); err == nil {
			c.Window().SetSelections([]Selection{Cursor(start)}, 0)
		}
		s = "," + s[1:]
	}
	if strings.HasPrefix(s, ",") {
		var ok2 bool
		last, s, ok2, err = parseAddress(c, s[1:])
		if err != nil {
			return nil, s, err
		}
		if !ok2 {
			last = first
		}
	}
	if first > last {
		first, last = last, first
	}
	max := lastLine(t)
	if first < 0 || last > max {
		return nil, s, errors.New("invalid range")
	}
	return &LineRange{first, last}, s, nil
}

func parseAddress(c *Context, s string) (int64, string, bool, error) {
	t := c.Text()
	cur, _ := t.LineOf(c.Window().Selections()[c.Window().Primary()].Head)
	var line int64
	ok := true
	switch {
	case strings.HasPrefix(s, "."):
		line, s = cur, s[1:]
	case len(s) > 1 && (s[0] == '+' || s[0] == '-') && '0' <= s[1] && s[1] <= '9':
		line = cur // an offset from the cursor line (:.,+2)
	case strings.HasPrefix(s, "$"):
		line, s = lastLine(t), s[1:]
	case len(s) > 0 && '0' <= s[0] && s[0] <= '9':
		n := 0
		for n < len(s) && '0' <= s[n] && s[n] <= '9' {
			n++
		}
		v, err := strconv.ParseInt(s[:n], 10, 64)
		if err != nil {
			return 0, s, false, err
		}
		line, s = max(v-1, 0), s[n:]
	case len(s) > 0 && (s[0] == '+' || s[0] == '-'):
		line = cur
	case len(s) > 1 && s[0] == '\'':
		off, found := c.Buffer().mark(rune(s[1]))
		if !found {
			return 0, s, false, fmt.Errorf("mark %c not set", s[1])
		}
		line, _ = t.LineOf(off)
		s = s[2:]
	case len(s) > 0 && (s[0] == '/' || s[0] == '?'):
		// A pattern: the next (or previous) line matching it.
		delim := s[0]
		end := strings.IndexByte(s[1:], delim)
		pat := s[1:]
		if end >= 0 {
			pat, s = s[1:1+end], s[2+end:]
		} else {
			s = ""
		}
		if pat == "" {
			pat = c.e.lastPattern
		}
		re, err := c.e.compileSearch(pat)
		if err != nil {
			return 0, s, false, err
		}
		var r Range
		var found bool
		if delim == '/' {
			from := lineEnd(t, lineStartOf(t, cur))
			r, found, _, err = searchForward(t, re, from)
		} else {
			r, found, _, err = searchBackward(t, re, lineStartOf(t, cur))
		}
		if err != nil {
			return 0, s, false, err
		}
		if !found {
			return 0, s, false, fmt.Errorf("pattern not found: %s", pat)
		}
		line, _ = t.LineOf(r.Start)
	default:
		ok = false
	}
	if !ok {
		return 0, s, false, nil
	}
	for len(s) > 0 && (s[0] == '+' || s[0] == '-') {
		sign := int64(1)
		if s[0] == '-' {
			sign = -1
		}
		s = s[1:]
		n := 0
		for n < len(s) && '0' <= s[n] && s[n] <= '9' {
			n++
		}
		v := int64(1)
		if n > 0 {
			v, _ = strconv.ParseInt(s[:n], 10, 64)
		}
		line += sign * v
		s = s[n:]
	}
	return line, s, true, nil
}

// lineSpanRange returns the byte range of whole lines lr.
func lineSpanRange(t text.Text, lr LineRange) (Range, error) {
	a, err := t.LineStart(lr.First)
	if err != nil {
		return Range{}, err
	}
	b, err := t.LineStart(lr.Last)
	if err != nil {
		return Range{}, err
	}
	return lineRange(t, a, b), nil
}

// currentLines returns the command's line range, or the cursor's line.
func currentLines(c *Context) LineRange {
	if lr, ok := c.Lines(); ok {
		return lr
	}
	t := c.Text()
	l, _ := t.LineOf(c.Window().Selections()[c.Window().Primary()].Head)
	return LineRange{l, l}
}

// NewCommand makes an ex command from fn: an error is shown and fails the
// command, stopping a macro or :argdo running it.
func NewCommand(name string, fn func(c *Context) error) *Action { return cmd(name, fn) }

func cmd(name string, fn func(c *Context) error) *Action {
	return &Action{Name: name, NoRepeat: true, Fn: func(c *Context, _ int) {
		if err := fn(c); err != nil {
			c.Message("%v", err)
			c.e.failed = true
		}
	}}
}

var errUnsaved = errors.New("unsaved changes (add ! to override)")

var (
	// CmdWrite saves the buffer or writes it to a file; with a range
	// (other than the whole text) it writes those lines. ":w !cmd" sends
	// them to a command (SetWriteCommand).
	CmdWrite = cmd("write", writeCommand)
)

// writeCommand is :w: ":w", ":w file", ":{range}w file", ":w !cmd" and
// ":w >> file" (appending).
func writeCommand(c *Context) error {
	if arg := c.Args(); strings.HasPrefix(arg, ">>") {
		arg, err := c.e.expandFileName(strings.TrimSpace(arg[2:]), c.Buffer().Path, "")
		if err != nil {
			return err
		}
		return c.appendTo(arg, wholeOr(c))
	}
	if arg := c.Args(); !c.Bang() && strings.HasPrefix(arg, "!") {
		if c.e.writeCommand == nil {
			return errors.New(":w !cmd needs the filter package")
		}
		r, err := lineSpanRange(c.Text(), wholeOr(c))
		if err != nil {
			return err
		}
		return c.e.writeCommand(c, strings.TrimSpace(arg[1:]), r)
	}
	arg, err := c.FileArg()
	if err != nil {
		return err
	}
	if lr, ok := c.Lines(); ok && (lr.First > 0 || lr.Last < lastLine(c.Text())) {
		return c.writeLines(arg, lr)
	}
	return c.writeTo(arg, nil)
}

var (
	// CmdQuit closes the window; the last window quits the editor,
	// unless a buffer has unsaved changes (override with !).
	CmdQuit      = cmd("quit", func(c *Context) error { return c.e.quitWindow(c.Bang()) })
	CmdQuitAll   = cmd("quit-all", func(c *Context) error { return c.e.quitAll(c.Bang()) })
	CmdWriteAll  = cmd("write-all", func(c *Context) error { c.e.saveAll(nil); return nil })
	CmdWriteQuit = cmd("write-quit", func(c *Context) error {
		bang := c.Bang()
		arg, err := c.FileArg()
		if err != nil {
			return err
		}
		return c.writeTo(arg, func(c *Context) error { return c.e.quitWindow(bang) })
	})
	// CmdExit writes the buffer if it changed, then closes the window.
	CmdExit = cmd("exit", func(c *Context) error {
		bang := c.Bang()
		quit := func(c *Context) error { return c.e.quitWindow(bang) }
		if b := c.Buffer(); b.Modified() || b.NewFile() {
			arg, err := c.FileArg()
			if err != nil {
				return err
			}
			return c.writeTo(arg, quit)
		}
		return quit(c)
	})
	CmdWriteQuitAll = cmd("write-quit-all", func(c *Context) error {
		c.e.saveAll(func(c *Context) error { return c.e.quitAll(false) })
		return nil
	})
	// CmdEdit shows a file in the window, keeping the current buffer
	// open. Without a file name it reloads the buffer from disk.
	CmdEdit = cmd("edit", func(c *Context) error {
		path, err := c.FileArg()
		if err != nil {
			return err
		}
		if path == "" {
			return c.e.reload(c.Buffer(), c.Bang())
		}
		b, err := c.e.OpenFile(path)
		if err != nil {
			return err
		}
		c.e.Show(c.Window(), b)
		return nil
	})
	CmdBuffer = cmd("buffer", func(c *Context) error {
		if c.Args() == "" {
			return nil
		}
		b, err := c.e.bufferArg(c.Args())
		if err != nil {
			return err
		}
		c.e.Show(c.Window(), b)
		return nil
	})
	CmdBufferNext   = cmd("buffer-next", func(c *Context) error { c.e.cycleBuffer(1); return nil })
	CmdBufferPrev   = cmd("buffer-prev", func(c *Context) error { c.e.cycleBuffer(-1); return nil })
	CmdBufferDelete = cmd("buffer-delete", func(c *Context) error {
		b := c.Buffer()
		if c.Args() != "" {
			var err error
			if b, err = c.e.bufferArg(c.Args()); err != nil {
				return err
			}
		}
		return c.e.CloseBuffer(b, c.Bang())
	})
	CmdBufferList = cmd("buffer-list", func(c *Context) error {
		c.Message("%s", c.e.bufferList())
		return nil
	})
	CmdSplit  = splitCommand("split", Rows, false)
	CmdVSplit = splitCommand("vsplit", Columns, false)
	CmdNew    = splitCommand("new", Rows, true)
	CmdVNew   = splitCommand("vnew", Columns, true)
	CmdClose  = cmd("close", func(c *Context) error { return c.e.CloseWindow(c.Window()) })
	CmdOnly   = cmd("only", func(c *Context) error { c.e.onlyWindow(); return nil })
	// CmdAttached shows the buffer's language, indentation and the
	// contributions attached to it, with their sources.
	CmdAttached = cmd("attached", func(c *Context) error {
		b := c.Buffer()
		lang := "none"
		if b.lang != nil {
			lang = b.lang.Name
		}
		lines := []string{"language: " + lang, fmt.Sprintf("indent: %q", b.Indent)}
		for _, a := range b.attached {
			lines = append(lines, "  "+a)
		}
		c.ShowInfo(&Info{Lines: lines, Title: b.DisplayName(), Center: true})
		return nil
	})
	// CmdKeys lists the key bindings of every mode with their sources;
	// choosing a normal mode binding runs it.
	CmdKeys = cmd("keys", keysCommand)
)

// keysCommand lists every key binding in a picker; Enter runs one.
func keysCommand(c *Context) error {
	var items []ListItem
	e := c.e
	for _, m := range []*Mode{e.Normal, e.Visual, e.Pending, e.Insert, e.Prompt, e.PickerMode} {
		for _, b := range m.Keys.Bindings() {
			var keys string
			if m == e.Normal {
				keys = b.Keys
			}
			items = append(items, ListItem{Text: fmt.Sprintf("%-8s %-12s %-24s %s", strings.ToLower(m.Name), b.Keys, b.Name, b.Source), Value: keys})
		}
	}
	c.Pick(&Picker{Title: "keys", Items: items, Accept: func(c *Context, it ListItem) {
		keys, _ := it.Value.(string)
		if keys == "" {
			return
		}
		seq, err := ParseKeys(keys)
		if err != nil {
			return
		}
		// After the key that accepted is done.
		c.e.post("keys", "", func(c *Context) {
			for _, k := range seq {
				c.e.Handle(k)
			}
		})
	}})
	return nil
}

var (
	CmdSubstitute = cmd("substitute", func(c *Context) error { return substitute(c) })
	CmdDelete     = cmd("delete", func(c *Context) error { return lineOperator(c, OpDelete) })
	CmdYank       = cmd("yank", func(c *Context) error { return lineOperator(c, OpYank) })
	CmdEarlier    = cmd("earlier", func(c *Context) error { return timeTravel(c, true) })
	CmdLater      = cmd("later", func(c *Context) error { return timeTravel(c, false) })
)

// writeTo saves the buffer, or writes it to path if given, then runs
// after (if not nil) once the write succeeded. A buffer without a file
// name takes path as its name.
func (c *Context) writeTo(path string, after func(c *Context) error) error {
	path = c.e.ExpandHome(path)
	b := c.Buffer()
	then := func(c *Context, err error) {
		if err == nil && after != nil {
			err = after(c)
		}
		if err != nil {
			c.Message("%v", err)
			c.e.failed = true
		}
	}
	if path == "" || path == b.Path {
		c.e.forceSave = c.Bang()
		c.Save(then)
		return nil
	}
	if c.e.FS == nil {
		return errors.New("no file access")
	}
	if b.Path == "" {
		b.Path = path
		c.e.detect(b)
		c.Save(then)
		return nil
	}
	if _, err := c.e.FS.Open(path); err == nil && !c.Bang() {
		return fmt.Errorf("%s exists (add ! to override)", path)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := b.WriteTo(c.e.FS, path); err != nil {
		return err
	}
	if after != nil {
		return after(c)
	}
	return nil
}

// wholeOr returns the command's line range, or every line.
func wholeOr(c *Context) LineRange {
	if lr, ok := c.Lines(); ok {
		return lr
	}
	return LineRange{0, lastLine(c.Text())}
}

// writeLines writes lines of the buffer to another file (:{range}w
// file). Unlike vim, the buffer's own file never takes part of it: the
// buffer would count as saved while its file lost the other lines, and
// a reload would drop them.
func (c *Context) writeLines(path string, lr LineRange) error {
	path = c.e.ExpandHome(path)
	b := c.Buffer()
	if path == "" || path == b.Path {
		return errors.New("can't write part of the buffer to its own file")
	}
	if c.e.FS == nil {
		return errors.New("no file access")
	}
	if _, err := c.e.FS.Open(path); err == nil && !c.Bang() {
		return fmt.Errorf("%s exists (add ! to override)", path)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	t := b.Text()
	r, err := lineSpanRange(t, lr)
	if err != nil {
		return err
	}
	if err := c.e.FS.Save(path, func(w io.Writer) error {
		_, err := io.Copy(w, io.NewSectionReader(t, r.Start, r.End-r.Start))
		return err
	}); err != nil {
		return err
	}
	c.Message("%q %d lines written", path, lr.Last-lr.First+1)
	return nil
}

// lineOperator runs op on the command's lines: ":[range]d [x] [count]"
// as in vim, with an optional register and a count of lines from the
// range's last line.
func lineOperator(c *Context, op *Operator) error {
	t := c.Text()
	lr := currentLines(c)
	reg := c.e.reg
	args := strings.TrimSpace(c.Args())
	if args != "" && (args[0] < '0' || args[0] > '9') {
		r, n := utf8.DecodeRuneInString(args)
		if !c.e.Registers.Valid(r) {
			return fmt.Errorf("invalid register %q", r)
		}
		reg, args = r, strings.TrimSpace(args[n:])
	}
	if args != "" {
		n, err := strconv.Atoi(args)
		if err != nil || n <= 0 {
			return fmt.Errorf("invalid count %q", args)
		}
		lr = LineRange{lr.Last, min(lr.Last+int64(n)-1, lastLine(t))}
	}
	r, err := lineSpanRange(t, lr)
	if err != nil {
		return err
	}
	saved, savedReg := c.e.op, c.e.reg
	c.e.op, c.e.reg = op, reg
	op.Fn(c, []Range{r}, true)
	c.e.op, c.e.reg = saved, savedReg
	return nil
}

// substitution is a :s command's pattern, replacement and flags.
type substitution struct{ pat, rep, flags string }

// substituteFlags are the flags :s takes.
const substituteFlags = "gciIne"

// substitute implements :s/pattern/replacement/flags, with any
// delimiter. Flags: g every match in a line, i ignoring case, I matching
// case, n counting matches without replacing, e no error without one, c
// asking at each match. Without a pattern (":s", ":s g") it repeats the
// last substitution with the flags given; & keeps the last flags (":s&").
func substitute(c *Context) error {
	var pat, rep, flags string
	args := strings.TrimSpace(c.Args())
	if strings.Trim(args, substituteFlags+"&") == "" && !strings.Contains(args[min(1, len(args)):], "&") {
		last := c.e.lastSub
		if last == nil {
			return errors.New("no previous substitute")
		}
		pat, rep, flags = last.pat, last.rep, args
		if rest, ok := strings.CutPrefix(args, "&"); ok {
			flags = last.flags + rest
		}
	} else {
		var err error
		if pat, rep, flags, err = splitSubstitute(c.Args()); err != nil {
			return err
		}
		if pat == "" {
			pat = c.e.lastPattern
		}
	}
	if pat == "" {
		return errors.New("no previous pattern")
	}
	c.e.lastSub = &substitution{pat, rep, flags}
	var err error
	var re *pattern
	switch {
	case strings.Contains(flags, "I"):
		re, err = compilePattern(pat)
	case strings.Contains(flags, "i"):
		re, err = compilePattern("(?i)" + pat)
	default:
		re, err = c.e.compileSearch(pat)
	}
	if err != nil {
		return err
	}
	c.e.setSearch(pat, true)
	global := strings.Contains(flags, "g")
	t := c.Text()
	var scopes []Range
	if c.FromVisual() && c.e.mode == c.e.Visual {
		ranges, _ := c.e.selectionRanges()
		scopes = ranges
	} else {
		r, err := lineSpanRange(t, currentLines(c))
		if err != nil {
			return err
		}
		scopes = []Range{r}
	}
	var edits []edit
	prevLine := int64(-1)
	// The line of the last match and its text, for the next matches on
	// it (matches come in order).
	cls, cle := int64(-1), int64(-1)
	var csrc []byte
	for _, scope := range scopes {
		err := eachMatch(t, re, scope.Start, scope.End, func(r Range) bool {
			if r.End > scope.End {
				return true
			}
			if r.Start < cls || r.Start > cle || r.End > cle || bytes.IndexByte(csrc[:r.Start-cls], '\n') >= 0 {
				cls = lineStart(t, r.Start)
				cle = max(lineEnd(t, r.End), r.End)
				var err error
				if csrc, err = t.Bytes(cls, cle-cls); err != nil {
					return false
				}
			}
			if !global && cls == prevLine {
				return true
			}
			prevLine = cls
			// Expand with the match's groups, matching on its line.
			ls, src := cls, csrc
			m := re.re.FindSubmatchIndex(src[r.Start-ls:])
			if m == nil {
				return true
			}
			for i := range m {
				if m[i] >= 0 {
					m[i] += int(r.Start - ls)
				}
			}
			edits = append(edits, edit{R: r, Ins: expandReplacement(rep, src, m), Cursor: ls})
			return true
		})
		if err != nil {
			return err
		}
	}
	if len(edits) == 0 {
		if strings.Contains(flags, "e") {
			return nil
		}
		return fmt.Errorf("pattern not found: %s", pat)
	}
	if strings.Contains(flags, "n") {
		lines := map[int64]bool{}
		for _, ed := range edits {
			l, _ := t.LineOf(ed.R.Start)
			lines[l] = true
		}
		c.Message("%d matches on %d lines", len(edits), len(lines))
		return nil
	}
	if strings.Contains(flags, "c") {
		if c.e.askKey != nil {
			return errors.New("the c flag asks one match at a time; not with :g or :cdo")
		}
		confirmEdits(c, edits, string(rep))
		return nil
	}
	pos := applyEdits(c, edits)
	last := pos[len(pos)-1]
	c.Window().SetSelections([]Selection{Cursor(firstNonBlank(c.Text(), last))}, 0)
	if len(edits) > 1 {
		c.Message("%d substitutions", len(edits))
	}
	return nil
}

// splitSubstitute splits "/pat/rep/flags"; the first character is the
// delimiter, which a backslash escapes.
func splitSubstitute(s string) (pat, rep, flags string, err error) {
	if s == "" {
		return "", "", "", errors.New("usage: s/pattern/replacement/[g]")
	}
	d := s[0]
	var parts []string
	var cur strings.Builder
	for i := 1; i < len(s); i++ {
		switch {
		case s[i] == '\\' && i+1 < len(s) && s[i+1] == d:
			cur.WriteByte(d)
			i++
		case s[i] == d && len(parts) < 2:
			parts = append(parts, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(s[i])
		}
	}
	parts = append(parts, cur.String())
	for len(parts) < 3 {
		parts = append(parts, "")
	}
	return parts[0], parts[1], parts[2], nil
}

// timeTravel implements :earlier/:later N (states), Ns, Nm, Nh.
func timeTravel(c *Context, back bool) error {
	arg := c.Args()
	if arg == "" {
		arg = "1"
	}
	if n, err := strconv.Atoi(arg); err == nil {
		f := c.Buffer().Forward
		if back {
			f = c.Buffer().Back
		}
		for range n {
			if _, ok := f(); !ok {
				break
			}
		}
		return nil
	}
	d, err := time.ParseDuration(arg)
	if err != nil {
		return fmt.Errorf("invalid time: %s", arg)
	}
	b := c.Buffer()
	b.Commit()
	var edits []text.Edit
	if back {
		edits = b.hist.Earlier(d)
	} else {
		edits = b.hist.Later(d)
	}
	b.text = b.hist.Text()
	b.changed(edits...)
	return nil
}

// Search.

func (e *Editor) setSearch(pattern string, forward bool) {
	e.lastPattern, e.searchForward = pattern, forward
	e.searchHidden = false
	e.Registers.Set('/', Register{Values: [][]byte{[]byte(pattern)}})
}

func searchMotion(name string, reverse bool) *Motion {
	return &Motion{Name: name, Jump: true, Fn: func(c *Context, p Pos, _ int) (Pos, bool) {
		e := c.e
		if e.lastPattern == "" {
			c.Message("no previous pattern")
			return p, false
		}
		e.searchHidden = false
		re, err := e.compileSearch(e.lastPattern)
		if err != nil {
			c.Message("%v", err)
			return p, false
		}
		forward := e.searchForward != reverse
		search := searchForward
		if !forward {
			search = searchBackward
		}
		n := max(c.Count, 1)
		off := p.Off
		for range n {
			r, ok, wrapped, err := search(c.Text(), re, off)
			if err != nil {
				c.Message("%v", err)
				return p, false
			}
			if !ok {
				c.Message("pattern not found: %s", e.lastPattern)
				return p, false
			}
			if wrapped {
				if forward {
					c.Message("search hit BOTTOM, continuing at TOP")
				} else {
					c.Message("search hit TOP, continuing at BOTTOM")
				}
			}
			off = r.Start
		}
		return Pos{off, -1}, true
	}}
}

var (
	MotionSearchNext = searchMotion("search-next", false)
	MotionSearchPrev = searchMotion("search-prev", true)
)

func searchPrompt(forward bool) *Action {
	prefix := "/"
	if !forward {
		prefix = "?"
	}
	return &Action{Name: "search", NoRepeat: true, Fn: func(c *Context, _ int) {
		c.Prompt(prefix, &c.e.searchHistory, func(c *Context, pattern string) {
			if pattern == "" {
				pattern = c.e.lastPattern
			}
			if _, err := c.e.compileSearch(pattern); err != nil {
				c.Message("%v", err)
				return
			}
			c.e.setSearch(pattern, forward)
			c.e.move(c, MotionSearchNext)
		})
		if c.e.IncSearch {
			c.e.startIncSearch(forward)
		}
	}}
}

// incSearch is the state of a search being typed: the view and
// selections to return to, and the pattern and match shown.
type incSearch struct {
	win          *Window
	sels         []Selection
	top, topSeg  int64
	topRow, left int
	forward      bool
	pattern      string
	match        Range
}

// startIncSearch makes the open search prompt move to the first match
// as the pattern is typed (IncSearch); closing it restores the view.
func (e *Editor) startIncSearch(forward bool) {
	w := e.win
	st := &incSearch{win: w, sels: w.Selections(), top: w.top, topSeg: w.topSeg, topRow: w.topRow, left: w.left, forward: forward}
	e.inc = st
	restore := func() {
		w.SetSelections(slices.Clone(st.sels), w.Primary())
		w.top, w.topSeg, w.topRow, w.left = st.top, st.topSeg, st.topRow, st.left
	}
	e.prompt.change = func(c *Context, text string) {
		restore()
		st.pattern, st.match = "", Range{}
		if text == "" {
			return
		}
		re, err := e.compileSearch(text)
		if err != nil {
			return
		}
		st.pattern = text
		search := searchForward
		if !forward {
			search = searchBackward
		}
		t := w.buf.Text()
		r, ok, _, err := search(t, re, st.sels[w.Primary()].Head)
		if err != nil || !ok {
			return
		}
		st.match = r
		sels := slices.Clone(st.sels)
		p := w.Primary()
		sels[p].Head = r.Start
		if !e.visual() {
			sels[p].Anchor = r.Start
		}
		w.SetSelections(sels, p)
	}
	e.prompt.done = func(c *Context) {
		restore()
		e.inc = nil
	}
}

// operatorSearch is / or ? after an operator (d/foo): the operator
// applies up to the match once the pattern is entered.
func operatorSearch(forward bool) *Action {
	prefix := "/"
	if !forward {
		prefix = "?"
	}
	return &Action{Name: "operator-search", Fn: func(c *Context, count int) {
		op := c.Operator()
		if op == nil {
			return
		}
		c.Prompt(prefix, &c.e.searchHistory, func(c *Context, pattern string) {
			if pattern == "" {
				pattern = c.e.lastPattern
			}
			if _, err := c.e.compileSearch(pattern); err != nil {
				c.Message("%v", err)
				return
			}
			c.e.setSearch(pattern, forward)
			c.Count = count
			c.Operate(op, MotionSearchNext)
		})
	}}
}

// searchWord searches for the word under the cursor (* and #; g* and g#
// without word boundaries).
func searchWord(forward bool) *Action { return searchWordAction(forward, true) }

func searchWordAction(forward, whole bool) *Action {
	return &Action{Name: "search-word", NoRepeat: true, Fn: func(c *Context, count int) {
		t := c.Text()
		r := wordObject(t, c.Window().Selections()[c.Window().Primary()].Head, false)
		w, err := t.Bytes(r.Start, r.End-r.Start)
		if err != nil || len(strings.TrimSpace(string(w))) == 0 {
			c.Message("no word under cursor")
			return
		}
		pat := regexp.QuoteMeta(string(w))
		if rr, _ := runeAt(t, r.Start); whole && class(rr) == classWord {
			pat = `\b` + pat + `\b`
		}
		c.e.setSearch(pat, forward)
		c.Count = count
		c.e.move(c, MotionSearchNext)
	}}
}

var (
	ActionCommandLine = &Action{Name: "command-line", NoRepeat: true, Fn: func(c *Context, _ int) {
		c.Prompt(":", &c.e.cmdHistory, func(c *Context, s string) { c.e.Execute(s) })
		c.e.prompt.complete = c.e.completeCommandLine
	}}
	ActionSearch       = searchPrompt(true)
	ActionSearchBack   = searchPrompt(false)
	ActionSearchWord   = searchWord(true)
	ActionSearchWordBk = searchWord(false)
	ActionSearchPart   = searchWordAction(true, false)
	ActionSearchPartBk = searchWordAction(false, false)
	// ActionRepeatSubstitute repeats the last :s on the cursor line (&);
	// ActionRepeatSubstituteAll on every line, with its flags (g&).
	ActionRepeatSubstitute    = &Action{Name: "repeat-substitute", Fn: func(c *Context, _ int) { repeatSubstitute(c, false) }}
	ActionRepeatSubstituteAll = &Action{Name: "repeat-substitute-all", Fn: func(c *Context, _ int) { repeatSubstitute(c, true) }}
	// ActionFileInfo shows the file name, state, line count and position
	// (<C-g>).
	ActionFileInfo = &Action{Name: "file-info", NoRepeat: true, Fn: func(c *Context, _ int) {
		b := c.Buffer()
		t := b.Text()
		head := c.Window().Selections()[c.Window().Primary()].Head
		line, _ := t.LineOf(head)
		lines := lastLine(t) + 1
		state := ""
		if b.Modified() {
			state = " [+]"
		}
		pct := 100
		if lines > 0 {
			pct = int((line + 1) * 100 / lines)
		}
		c.Message("%q%s %d lines --%d%%--", b.DisplayName(), state, lines, pct)
	}}
)

// repeatSubstitute repeats the last substitution on the cursor line
// without its flags (&), or on every line with them (g&), as in vim.
func repeatSubstitute(c *Context, all bool) {
	if c.e.lastSub == nil {
		c.Message("no previous substitute")
		return
	}
	if all {
		c.Execute("%s&")
		return
	}
	c.Execute("s")
}

func installCommands(e *Editor, must func(error)) {
	must(e.Command(CmdWrite, "w", "write"))
	must(e.Command(CmdQuit, "q", "quit"))
	must(e.Command(CmdQuitAll, "qa", "qall", "quitall"))
	must(e.Command(CmdWriteAll, "wa", "wall"))
	must(e.Command(CmdWriteQuit, "wq"))
	must(e.Command(CmdWriteQuitAll, "wqa", "wqall", "xa", "xall"))
	must(e.Command(orStructural('x', CmdExit), "x"))
	must(e.Command(CmdExit, "xit", "exit"))
	must(e.Command(CmdEdit, "e", "edit"))
	must(e.Command(CmdBuffer, "b", "buffer"))
	must(e.Command(CmdBufferNext, "bn", "bnext"))
	must(e.Command(CmdBufferPrev, "bp", "bprevious", "bN", "bNext"))
	must(e.Command(CmdBufferDelete, "bd", "bdelete"))
	must(e.Command(CmdBufferList, "ls", "buffers", "files"))
	must(e.Command(CmdSplit, "sp", "split"))
	must(e.Command(CmdVSplit, "vs", "vsplit"))
	must(e.Command(CmdNew, "new"))
	must(e.Command(CmdVNew, "vne", "vnew"))
	must(e.Command(CmdClose, "clo", "close"))
	must(e.Command(CmdOnly, "on", "only"))
	must(e.Command(CmdKeys, "keys"))
	installMapCommands(e, must)
	must(e.Command(CmdAttached, "attached", "info"))
	must(e.Command(CmdSubstitute, "s", "substitute"))
	must(e.Command(CmdSet, "set", "se", "setlocal", "setl"))
	installExCommands2(e, must)
	installArgList(e, must)
	installVimgrep(e, must)
	e.CompleteArgs(CompleteOptions, "set", "se", "setlocal", "setl")
	must(e.Command(CmdDelete, "d", "delete"))
	must(e.Command(orStructural('y', CmdYank), "y"))
	must(e.Command(CmdYank, "yank"))
	must(e.Command(CmdEarlier, "earlier"))
	must(e.Command(CmdLater, "later"))
	must(e.Pending.Keys.Bind("/", operatorSearch(true)))
	must(e.Pending.Keys.Bind("?", operatorSearch(false)))
	for _, m := range []*Mode{e.Normal, e.Visual, e.VisualLine} {
		for keys, a := range map[string]*Action{
			":": ActionCommandLine, "/": ActionSearch, "?": ActionSearchBack,
			"*": ActionSearchWord, "#": ActionSearchWordBk, "g*": ActionSearchPart, "g#": ActionSearchPartBk,
			"&": ActionRepeatSubstitute, "g&": ActionRepeatSubstituteAll, "<C-g>": ActionFileInfo,
		} {
			must(m.Keys.Bind(keys, a))
		}
	}
	must(e.Motion("n", MotionSearchNext))
	must(e.Motion("N", MotionSearchPrev))
}

// splitCommand opens a window: on a file, a new empty buffer (empty), or
// the current buffer.
func splitCommand(name string, dir Dir, empty bool) *Action {
	return cmd(name, func(c *Context) error {
		b := c.Buffer()
		switch {
		case c.Args() != "":
			path, err := c.FileArg()
			if err != nil {
				return err
			}
			if b, err = c.e.OpenFile(path); err != nil {
				return err
			}
		case empty:
			b = NewBuffer("", text.FromBytes(nil))
			c.e.AddBuffer(b)
		}
		c.e.SplitWindow(dir, b)
		return nil
	})
}

// FindBinding returns the binding named name (as :keys lists it): bound
// in mode, else in any mode, else a command's action.
func (e *Editor) FindBinding(mode *Mode, name string) (Binding, bool) {
	modes := []*Mode{mode, e.Normal, e.Visual, e.Pending, e.Insert, e.Prompt, e.PickerMode}
	for _, m := range modes {
		if m == nil {
			continue
		}
		if b, ok := m.Keys.byName(name); ok {
			return b, true
		}
	}
	for _, a := range e.commands {
		if a.Name == name {
			return a, true
		}
	}
	return nil, false
}

func lineStartOf(t text.Text, line int64) int64 {
	off, err := t.LineStart(line)
	if err != nil {
		return t.Size()
	}
	return off
}

// confirmEdits asks at each of edits (made against the current text)
// whether to make it, as :s///c does: y yes, n no, a all remaining, l
// this one and stop, q or Esc stop. The changes are one undo state.
func confirmEdits(c *Context, edits []edit, rep string) {
	b := c.Buffer()
	type place struct{ start, end text.Mark }
	places := make([]place, len(edits))
	for i, ed := range edits {
		places[i] = place{b.Marks().Add(ed.R.Start, text.Right), b.Marks().Add(ed.R.End, text.Left)}
	}
	release := b.holdCommits()
	done, made := 0, 0
	finish := func(c *Context) {
		for _, p := range places {
			b.Marks().Remove(p.start)
			b.Marks().Remove(p.end)
		}
		release()
		b.Commit()
		c.Message("%d of %d substitutions", made, len(edits))
	}
	replace := func(i int) {
		start, _ := b.Marks().Get(places[i].start)
		end, _ := b.Marks().Get(places[i].end)
		b.Replace(start, max(end-start, 0), edits[i].Ins)
		made++
	}
	var ask func(c *Context)
	ask = func(c *Context) {
		if done >= len(edits) || c.Buffer() != b {
			finish(c)
			return
		}
		start, _ := b.Marks().Get(places[done].start)
		c.Window().SetSelections([]Selection{Cursor(start)}, 0)
		c.AskKey(fmt.Sprintf("replace with %s (y/n/a/q/l)?", rep), func(c *Context, k Key) {
			switch {
			case k.Code == KeyRune && k.Rune == 'y':
				replace(done)
				done++
			case k.Code == KeyRune && k.Rune == 'n':
				done++
			case k.Code == KeyRune && k.Rune == 'a':
				for ; done < len(edits); done++ {
					replace(done)
				}
			case k.Code == KeyRune && k.Rune == 'l':
				replace(done)
				done = len(edits)
			case k.Code == KeyEsc || k.Code == KeyRune && k.Rune == 'q':
				done = len(edits)
			}
			ask(c)
		})
	}
	ask(c)
}
