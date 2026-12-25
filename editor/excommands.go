package editor

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strconv"
	"strings"

	"github.com/jim-ww/vii/text"
)

// CmdNormal runs keys as typed in normal mode on every line of the range,
// or the cursor line (:normal A;). Keys use vim notation; insert or
// visual mode is left after each line.
var CmdNormal = cmd("normal", func(c *Context) error {
	keys, err := ParseKeys(strings.TrimPrefix(c.cmd.raw, " ")) // the separating space only
	if err != nil {
		return err
	}
	if len(keys) == 0 {
		return errorf("usage: normal keys")
	}
	e := c.e
	lr := cmdLines(c)
	first, last := lr.First, lr.Last
	// Marks keep the start of each line to come as earlier lines
	// change: for a window of lines at a time, plus one at the line after
	// it, from which the next window is counted (a mark per line of the
	// whole range would make every edit move them all).
	b := c.Buffer()
	const window = 256
	var marks []text.Mark
	defer func() {
		for _, m := range marks {
			b.Marks().Remove(m)
		}
	}()
	addMarks := func(from int64, n int64) {
		for l := from; l < from+n; l++ {
			start, err := b.Text().LineStart(l)
			if err != nil {
				break
			}
			marks = append(marks, b.Marks().Add(start, text.Left))
		}
	}
	defer b.holdCommits()()
	e.mode = e.Normal
	esc := Key{Code: KeyEsc}
	remaining := last - first + 1
	addMarks(first, min(remaining, window+1))
	for remaining > 0 && len(marks) > 0 && !e.tooDeep {
		m := marks[0]
		if len(marks) == 1 && remaining > 1 {
			// The window is used up: count the next one from here.
			off, _ := b.Marks().Get(m)
			l, _ := b.Text().LineOf(off)
			addMarks(l+1, min(remaining-1, window))
		}
		marks = marks[1:]
		off, ok := b.Marks().Get(m)
		b.Marks().Remove(m)
		remaining--
		if !ok {
			continue
		}
		c.Window().SetSelections([]Selection{Cursor(off)}, 0)
		e.reset() // no state left from the command line
		for _, k := range keys {
			if e.tooDeep {
				break
			}
			e.handleInput(k)
		}
		for e.mode != e.Normal {
			before := e.mode
			e.handleInput(esc)
			if e.mode == before {
				break
			}
		}
	}
	return nil
})

// CmdSort sorts the lines of the range, or the whole text (:sort). Flags:
// n numeric (by the first number in each line), i ignoring case, u
// dropping duplicates; ! reverses.
var CmdSort = cmd("sort", func(c *Context) error {
	flags := c.Args()
	t := c.Text()
	first, last := int64(0), lastLine(t)
	if r, ok := c.Lines(); ok {
		first, last = r.First, r.Last
	}
	start, err := t.LineStart(first)
	if err != nil {
		return err
	}
	end := t.Size()
	if next, err := t.LineStart(last + 1); err == nil {
		end = next
	}
	b, err := t.Bytes(start, end-start)
	if err != nil {
		return err
	}
	src := string(b)
	final := strings.HasSuffix(src, "\n")
	lines := strings.Split(strings.TrimSuffix(src, "\n"), "\n")
	key := func(s string) string {
		if strings.Contains(flags, "i") {
			return strings.ToLower(s)
		}
		return s
	}
	num := func(s string) (float64, bool) {
		i := strings.IndexAny(s, "-0123456789")
		if i < 0 {
			return 0, false
		}
		j := i + 1
		for j < len(s) && (s[j] >= '0' && s[j] <= '9' || s[j] == '.') {
			j++
		}
		v, err := strconv.ParseFloat(s[i:j], 64)
		return v, err == nil
	}
	slices.SortStableFunc(lines, func(a, b string) int {
		if strings.Contains(flags, "n") {
			x, okx := num(a)
			y, oky := num(b)
			switch {
			case !okx && oky:
				return -1
			case okx && !oky:
				return 1
			case okx && oky && x != y:
				return cmp.Compare(x, y)
			}
			return 0
		}
		return strings.Compare(key(a), key(b))
	})
	if c.Bang() {
		slices.Reverse(lines)
	}
	if strings.Contains(flags, "u") {
		lines = slices.CompactFunc(lines, func(a, b string) bool { return key(a) == key(b) })
	}
	out := strings.Join(lines, "\n")
	if final {
		out += "\n"
	}
	if out != src {
		c.Buffer().Replace(start, end-start, []byte(out))
	}
	c.Window().SetSelections([]Selection{Cursor(start)}, 0)
	return nil
})

// CmdNoHighlight hides the search highlight until the next search
// (:nohlsearch).
var CmdNoHighlight = cmd("no-highlight", func(c *Context) error {
	c.e.searchHidden = true
	return nil
})

// cursorAtLastLine puts the cursor on the first non-blank of the line
// containing off (vim leaves it on the last line :m, :t and :> touch).
func cursorAtLastLine(c *Context, off int64) {
	t := c.Text()
	off = min(max(off, 0), max(t.Size()-1, 0))
	c.Window().SetSelections([]Selection{Cursor(firstNonBlank(t, off))}, 0)
}

// cmdLines returns the command's range, or the cursor line.
func cmdLines(c *Context) LineRange {
	if r, ok := c.Lines(); ok {
		return r
	}
	l, _ := c.Text().LineOf(c.Window().Head())
	return LineRange{l, l}
}

func cmdShift(name string, outdent bool) *Action {
	return cmd(name, func(c *Context) error {
		mark := ">"
		if outdent {
			mark = "<"
		}
		lr := cmdLines(c)
		// Each further > or < shifts once more (:>>).
		for range 1 + strings.Count(c.cmd.raw, mark) {
			r, err := lineSpanRange(c.Text(), lr)
			if err != nil {
				return err
			}
			shift(c, []Range{r}, outdent)
		}
		if start, err := c.Text().LineStart(lr.Last); err == nil {
			cursorAtLastLine(c, start)
		}
		return nil
	})
}

// CmdJoin joins the range's lines, or the cursor line and the next (:j;
// :j! without inserting spaces).
var CmdJoin = cmd("join-lines", func(c *Context) error {
	lr := cmdLines(c)
	start, err := c.Text().LineStart(lr.First)
	if err != nil {
		return err
	}
	c.Window().SetSelections([]Selection{Cursor(start)}, 0)
	join(c, max(int(lr.Last-lr.First+1), 2), !c.Bang())
	return nil
})

func installExCommands(e *Editor, must func(error)) {
	must(e.Command(cmdShift("shift-right", false), ">"))
	must(e.Command(cmdShift("shift-left", true), "<"))
	must(e.Command(CmdJoin, "j", "join"))
	must(e.Command(CmdNoHighlight, "nohlsearch", "noh", "nohl"))
	must(e.Command(CmdNormal, "normal", "norm"))
	must(e.Command(CmdSort, "sort", "sor"))
	must(e.Command(CmdCopyLines, "t", "copy", "co"))
	must(e.Command(CmdMoveLines, "m", "move", "mo"))
	must(e.Command(orReadCommand(CmdRead), "r", "read"))
	for _, c := range []struct {
		a     *Action
		names []string
	}{
		{CmdUndo, []string{"undo", "u", "un"}},
		{CmdRedo, []string{"redo", "red"}},
		{CmdBufferDelete, []string{"bwipeout", "bw"}},
		{CmdKeys, []string{"help", "h"}},
		{CmdCd, []string{"cd", "chdir", "lcd", "lchdir", "tcd", "tchdir"}},
		{CmdPwd, []string{"pwd", "pw"}},
	} {
		must(e.Command(c.a, c.names...))
	}
}

// lineBlock returns the bytes of lines first..last with a final line
// break, and their range.
func lineBlock(t text.Text, first, last int64) (string, Range, error) {
	start, err := t.LineStart(first)
	if err != nil {
		return "", Range{}, err
	}
	end := t.Size()
	if next, err := t.LineStart(last + 1); err == nil {
		end = next
	}
	b, err := t.Bytes(start, end-start)
	if err != nil {
		return "", Range{}, err
	}
	s := string(b)
	if !strings.HasSuffix(s, "\n") {
		s += string(textBreak(t))
	}
	return s, Range{start, end}, nil
}

// textBreak returns the line break the text uses: that of its first
// line, "\n" if it has none.
func textBreak(t text.Text) []byte {
	if end := lineEnd(t, 0); end < t.Size() {
		return lineBreak(t, end)
	}
	return []byte("\n")
}

// destination parses the address after :m or :t: the lines go below it
// (0 for the top). It returns the line index the block goes before.
func destination(c *Context) (int64, error) {
	arg := strings.TrimSpace(c.Args())
	if arg == "0" {
		return 0, nil
	}
	line, rest, ok, err := parseAddress(c, arg)
	if err != nil {
		return 0, err
	}
	if !ok || strings.TrimSpace(rest) != "" {
		return 0, errorf("bad destination %q", arg)
	}
	return line + 1, nil
}

// insertLinesAt inserts block (lines ending in a break) before line at.
func insertLinesAt(b *Buffer, at int64, block string) int64 {
	t := b.Text()
	off, err := t.LineStart(at)
	if err != nil || !lineExists(t, at) {
		off = t.Size()
		if off > 0 && byteAt(t, off-1) != '\n' {
			// After an unterminated last line: the break goes before.
			br := string(textBreak(t))
			block = br + strings.TrimSuffix(strings.TrimSuffix(block, "\n"), "\r")
		}
	}
	b.Insert(off, []byte(block))
	return off
}

// CmdCopyLines copies the range's lines below an address (:t, :co).
var CmdCopyLines = cmd("copy-lines", func(c *Context) error {
	t := c.Text()
	r := cmdLines(c)
	at, err := destination(c)
	if err != nil {
		return err
	}
	block, _, err := lineBlock(t, r.First, r.Last)
	if err != nil {
		return err
	}
	off := insertLinesAt(c.Buffer(), at, block)
	cursorAtLastLine(c, off+int64(len(block))-1)
	return nil
})

// CmdMoveLines moves the range's lines below an address (:m).
var CmdMoveLines = cmd("move-lines", func(c *Context) error {
	t := c.Text()
	r := cmdLines(c)
	at, err := destination(c)
	if err != nil {
		return err
	}
	if at > r.First && at <= r.Last+1 {
		// Onto itself: only the cursor moves.
		if start, err := t.LineStart(r.Last); err == nil {
			cursorAtLastLine(c, start)
		}
		return nil
	}
	block, rg, err := lineBlock(t, r.First, r.Last)
	if err != nil {
		return err
	}
	b := c.Buffer()
	n := r.Last - r.First + 1
	// Delete first, then insert where the destination is now.
	del := rg
	if rg.End == t.Size() && rg.Start > 0 && !strings.HasSuffix(string(mustBytes(t, rg)), "\n") {
		del.Start = lineEnd(t, rg.Start-1) // the last line: take the break before it instead
	}
	b.Delete(del.Start, del.End-del.Start)
	if at > r.Last {
		at -= n
	}
	off := insertLinesAt(b, at, block)
	cursorAtLastLine(c, off+int64(len(block))-1)
	return nil
})

func mustBytes(t text.Text, r Range) []byte {
	b, _ := t.Bytes(r.Start, r.End-r.Start)
	return b
}

// CmdRead inserts a file's text below the cursor line, or the range's
// last line (:r file).
var CmdRead = cmd("read", func(c *Context) error {
	name, err := c.FileArg()
	if err != nil {
		return err
	}
	if name = strings.TrimSpace(name); name == "" {
		return errorf("usage: r file")
	}
	if c.e.FS == nil {
		return errorf("no file access")
	}
	path, err := c.e.FindFile(name, c.Buffer().Path)
	if err != nil {
		return err
	}
	f, err := c.e.FS.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	data := make([]byte, f.Size())
	if _, err := f.ReadAt(data, 0); err != nil && int64(len(data)) != f.Size() {
		return err
	}
	return insertBelow(c, string(data))
})

// insertBelow puts text as lines below the cursor line or the range.
func insertBelow(c *Context, s string) error {
	if s == "" {
		return nil
	}
	if !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	off := insertLinesAt(c.Buffer(), cmdLines(c).Last+1, s)
	c.Window().SetSelections([]Selection{Cursor(firstNonBlank(c.Text(), off))}, 0)
	return nil
}

// InsertBelow puts text as lines below the cursor line (or the command's
// range), for commands like :r !cmd.
func (c *Context) InsertBelow(s string) error { return insertBelow(c, s) }

// SetReadCommand sets the handler of :r !cmd (the filter package's).
func (e *Editor) SetReadCommand(fn func(c *Context, cmd string) error) { e.readCommand = fn }

// SetWriteCommand sets the handler of :w !cmd, which gets the text of
// the command's lines (every line without a range).
func (e *Editor) SetWriteCommand(fn func(c *Context, cmd string, r Range) error) {
	e.writeCommand = fn
}

func orReadCommand(a *Action) *Action {
	return &Action{Name: a.Name, NoRepeat: true, Fn: func(c *Context, n int) {
		if arg := strings.TrimSpace(c.Args()); strings.HasPrefix(arg, "!") {
			if c.e.readCommand == nil {
				c.Message(":r !cmd needs the filter package")
				return
			}
			if err := c.e.readCommand(c, strings.TrimSpace(arg[1:])); err != nil {
				c.Message("%v", err)
			}
			return
		}
		a.Fn(c, n)
	}}
}

// Undo states, buffer wiping, help and the working directory.

var (
	// CmdUndo undoes once, or goes to undo state N (:undo N, 0 being
	// the original text).
	CmdUndo = cmd("undo", func(c *Context) error {
		arg := c.Args()
		if arg == "" {
			ActionUndo.Fn(c, 1)
			return nil
		}
		n, err := strconv.Atoi(arg)
		if err != nil {
			return fmt.Errorf("invalid undo state: %s", arg)
		}
		b := c.Buffer()
		if _, ok := b.move(func() ([]text.Edit, bool) { return b.hist.Goto(n) }); !ok {
			return fmt.Errorf("no undo state %d", n)
		}
		return nil
	})
	CmdRedo = cmd("redo", func(c *Context) error { ActionRedo.Fn(c, 1); return nil })
)

// appendTo appends the buffer's lines in lr to the file at path
// (:w >> file).
func (c *Context) appendTo(path string, lr LineRange) error {
	path = c.e.ExpandHome(path)
	if path == "" {
		path = c.Buffer().Path
	}
	if path == "" {
		return errorf("no file name")
	}
	if c.e.FS == nil {
		return errorf("no file access")
	}
	var old []byte
	if f, err := c.e.FS.Open(path); err == nil {
		old, err = io.ReadAll(io.NewSectionReader(f, 0, f.Size()))
		f.Close()
		if err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	t := c.Text()
	r, err := lineSpanRange(t, lr)
	if err != nil {
		return err
	}
	return c.e.FS.Save(path, func(w io.Writer) error {
		if _, err := w.Write(old); err != nil {
			return err
		}
		_, err := io.Copy(w, io.NewSectionReader(t, r.Start, r.End-r.Start))
		return err
	})
}
