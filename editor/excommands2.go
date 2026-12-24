package editor

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strconv"
	"strings"
	"time"
)

// More vim ex commands: undo states, jumps, marks, :put, :retab,
// :update, :saveas, the quickfix list, and running a command in every
// buffer, window or quickfix file.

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
		b.Commit()
		edits, ok := b.hist.Goto(n)
		if !ok {
			return fmt.Errorf("no undo state %d", n)
		}
		b.dropLineUndo()
		b.text = b.hist.Text()
		b.changed(edits...)
		c.e.clampCursors()
		return nil
	})
	CmdRedo = cmd("redo", func(c *Context) error { ActionRedo.Fn(c, 1); return nil })
	// CmdUndoList lists the ends of the undo tree's branches (:undolist).
	CmdUndoList = cmd("undolist", func(c *Context) error {
		b := c.Buffer()
		b.Commit()
		leaves := b.hist.Leaves()
		if len(leaves) == 0 {
			return errorf("nothing to undo")
		}
		lines := []string{"number changes  when"}
		for _, l := range leaves {
			lines = append(lines, fmt.Sprintf("%6d %7d  %s", l.Seq, l.Changes, ago(l.Time)))
		}
		lines = append(lines, fmt.Sprintf("current: %d", b.hist.Seq()))
		c.ShowInfo(&Info{Lines: lines, Title: "undo list", Center: true})
		return nil
	})
	// CmdJumps lists the window's jumplist (:jumps).
	CmdJumps = cmd("jumps", func(c *Context) error {
		w := c.Window()
		lines := []string{" jump line  col file/text"}
		for i, j := range w.jumps {
			off, ok := j.buf.marks.Get(j.mark)
			if !ok {
				continue
			}
			t := j.buf.Text()
			line, _ := t.LineOf(off)
			start, _ := t.LineStart(line)
			what := j.buf.DisplayName()
			if j.buf == w.buf {
				txt, _ := t.Bytes(start, min(lineEnd(t, start)-start, 200))
				what = oneLine(string(txt), 60)
			}
			mark := " "
			if i == w.jumpIdx {
				mark = ">"
			}
			lines = append(lines, fmt.Sprintf("%s%4d %5d %4d %s", mark, abs(i-w.jumpIdx), line+1, off-start, what))
		}
		if w.jumpIdx == len(w.jumps) {
			lines = append(lines, ">")
		}
		c.ShowInfo(&Info{Lines: lines, Title: "jumps", Center: true})
		return nil
	})
	// CmdDelMarks deletes marks: letters, ranges like a-d, or every
	// lowercase mark with ! (:delmarks).
	CmdDelMarks = cmd("delmarks", func(c *Context) error {
		b := c.Buffer()
		var names []rune
		if c.Bang() {
			for r := 'a'; r <= 'z'; r++ {
				names = append(names, r)
			}
		} else {
			arg := []rune(strings.ReplaceAll(c.Args(), " ", ""))
			if len(arg) == 0 {
				return errorf("usage: delmarks {marks}, or delmarks!")
			}
			for i := 0; i < len(arg); i++ {
				if i+2 < len(arg) && arg[i+1] == '-' && arg[i] <= arg[i+2] {
					for r := arg[i]; r <= arg[i+2]; r++ {
						names = append(names, r)
					}
					i += 2
					continue
				}
				names = append(names, arg[i])
			}
		}
		for _, r := range names {
			switch {
			case 'A' <= r && r <= 'Z':
				if m := c.e.fileMarks[r]; m != nil {
					if m.buf != nil {
						m.buf.marks.Remove(m.mark)
					}
					delete(c.e.fileMarks, r)
				}
			case validMark(r):
				if m, ok := b.named[r]; ok {
					b.marks.Remove(m)
					delete(b.named, r)
				}
			default:
				return fmt.Errorf("invalid mark %c", r)
			}
		}
		return nil
	})
	// CmdMark sets a mark at the last line of the range (:mark a).
	CmdMark = cmd("mark", func(c *Context) error {
		arg := []rune(strings.TrimSpace(c.Args()))
		if len(arg) != 1 {
			return errorf("usage: mark {a-zA-Z}")
		}
		t := c.Text()
		off, err := t.LineStart(currentLines(c).Last)
		if err != nil {
			return err
		}
		switch r := arg[0]; {
		case 'a' <= r && r <= 'z':
			c.Buffer().setMark(r, off)
		case 'A' <= r && r <= 'Z':
			c.e.setFileMark(r, c.Buffer(), off)
		default:
			return fmt.Errorf("invalid mark %c", r)
		}
		return nil
	})
	// CmdPut puts a register's text as lines after the range's last line
	// (or above it with !), as vim's :put.
	CmdPut = cmd("put", func(c *Context) error {
		reg := '"'
		if arg := []rune(strings.TrimSpace(c.Args())); len(arg) > 0 {
			reg = arg[0]
			if !c.e.Registers.Valid(reg) {
				return fmt.Errorf("invalid register %c", reg)
			}
		}
		r, err := c.GetRegister(reg)
		if err != nil {
			c.Message("clipboard: %v", err)
		}
		if len(r.Values) == 0 {
			return errorf("register is empty")
		}
		v := r.Joined()
		if !bytes.HasSuffix(v, []byte("\n")) {
			v = append(v, '\n')
		}
		t := c.Text()
		start, err := t.LineStart(currentLines(c).Last)
		if err != nil {
			return err
		}
		ed := putLines(t, start, v, c.Bang())
		applyEdits(c, []edit{ed})
		return nil
	})
	// CmdRetab rewrites the indentation of the range's lines (all with
	// no range) with the buffer's indentation unit: tabs, or spaces
	// with expandtab; a count sets the tab width first.
	CmdRetab = cmd("retab", func(c *Context) error {
		b := c.Buffer()
		if arg := strings.TrimSpace(c.Args()); arg != "" {
			n, err := strconv.Atoi(arg)
			if err != nil || n <= 0 {
				return fmt.Errorf("invalid tab width: %s", arg)
			}
			b.SetTabWidth(n)
		}
		tw := b.TabWidth()
		unit := c.indentUnit()
		t := b.Text()
		lr := wholeOr(c)
		var edits []edit
		for l := lr.First; l <= lr.Last; l++ {
			ls, err := t.LineStart(l)
			if err != nil {
				break
			}
			end := ls
			for c := byteAt(t, end); c == ' ' || c == '\t'; c = byteAt(t, end) {
				end++
			}
			if end == ls {
				continue
			}
			old, _ := t.Bytes(ls, end-ls)
			neu := indentString(strWidth(string(old), 0, tw), unit, tw)
			if neu != string(old) {
				edits = append(edits, edit{R: Range{ls, end}, Ins: []byte(neu), Cursor: ls})
			}
		}
		if len(edits) == 0 {
			return nil
		}
		sels := c.Window().Selections()
		applyEdits(c, edits)
		c.Window().SetSelections([]Selection{Cursor(firstNonBlank(b.Text(), min(sels[0].Head, b.Text().Size())))}, 0)
		return nil
	})
	// CmdUpdate saves the buffer if it was changed (:update).
	CmdUpdate = cmd("update", func(c *Context) error {
		if !c.Buffer().Modified() {
			return nil
		}
		return writeCommand(c)
	})
	// CmdSaveAs writes the buffer to a new file, which it then belongs
	// to (:saveas).
	CmdSaveAs = cmd("saveas", func(c *Context) error {
		path, err := c.FileArg()
		if err != nil {
			return err
		}
		if path == "" {
			return errorf("usage: saveas file")
		}
		path = c.e.ExpandHome(path)
		if c.e.FS == nil {
			return errorf("no file access")
		}
		if _, err := c.e.FS.Open(path); err == nil && !c.Bang() {
			return fmt.Errorf("%s exists (add ! to override)", path)
		}
		b := c.Buffer()
		old := b.Path
		b.Path = path
		c.e.detect(b)
		c.Save(func(c *Context, err error) {
			if err != nil {
				b.Path = old
				c.Message("%v", err)
			}
		})
		return nil
	})
	CmdQuickfixFirst = cmd("quickfix-first", func(c *Context) error { c.quickfixGo(quickfixArg(c, 0)); return nil })
	CmdQuickfixLast  = cmd("quickfix-last", func(c *Context) error {
		c.quickfixGo(quickfixArg(c, len(c.e.quickfix)-1))
		return nil
	})
	// CmdQuickfixGo goes to entry N, or the current one (:cc N).
	CmdQuickfixGo = cmd("quickfix-go", func(c *Context) error {
		c.quickfixGo(quickfixArg(c, max(c.e.qfIndex, 0)))
		return nil
	})
	// CmdQuickfixClose closes the quickfix picker if it is open
	// (:cclose); the list itself stays.
	CmdQuickfixClose = cmd("quickfix-close", func(c *Context) error {
		if c.e.picker != nil {
			c.e.closePicker()
		}
		return nil
	})
	// CmdQuickfixFileDo runs a command once in each file of the quickfix
	// list (:cfdo).
	CmdQuickfixFileDo = cmd("quickfix-file-do", func(c *Context) error {
		line := c.Args()
		if line == "" {
			return errorf("usage: cfdo command")
		}
		var paths []string
		for _, it := range c.e.quickfix {
			if it.Loc != nil && !slices.Contains(paths, it.Loc.Path) {
				paths = append(paths, it.Loc.Path)
			}
		}
		if len(paths) == 0 {
			return errorf("quickfix list is empty")
		}
		for _, p := range paths {
			c.jumpLocation(Location{Path: p})
			c.e.Execute(line)
		}
		return nil
	})
	// CmdBufDo runs a command in each buffer (:bufdo).
	CmdBufDo = cmd("bufdo", func(c *Context) error {
		line := c.Args()
		if line == "" {
			return errorf("usage: bufdo command")
		}
		w := c.Window()
		for _, b := range slices.Clone(c.e.buffers) {
			if !slices.Contains(c.e.buffers, b) {
				continue
			}
			c.e.Show(w, b)
			c.e.Execute(line)
		}
		return nil
	})
	// CmdWinDo runs a command in each window (:windo).
	CmdWinDo = cmd("windo", func(c *Context) error {
		line := c.Args()
		if line == "" {
			return errorf("usage: windo command")
		}
		for _, w := range c.e.layout.Windows() {
			if !slices.Contains(c.e.layout.Windows(), w) {
				continue
			}
			c.e.Focus(w)
			c.e.Execute(line)
		}
		return nil
	})
)

// quickfixArg returns the entry a command's count or argument names
// (from 1), or def.
func quickfixArg(c *Context, def int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(c.Args())); err == nil {
		return n - 1
	}
	if lr, ok := c.Lines(); ok {
		return int(lr.Last)
	}
	return def
}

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

// ago describes how long ago t was.
func ago(t time.Time) string {
	d := time.Since(t).Round(time.Second)
	if d < time.Second {
		return "just now"
	}
	return d.String() + " ago"
}

func installExCommands2(e *Editor, must func(error)) {
	for _, c := range []struct {
		a     *Action
		names []string
	}{
		{CmdUndo, []string{"undo", "u", "un"}},
		{CmdRedo, []string{"redo", "red"}},
		{CmdUndoList, []string{"undolist", "undol"}},
		{CmdJumps, []string{"jumps", "ju"}},
		{CmdDelMarks, []string{"delmarks", "delm"}},
		{CmdMark, []string{"mark", "ma"}},
		{CmdPut, []string{"put", "pu"}},
		{CmdRetab, []string{"retab", "ret"}},
		{CmdUpdate, []string{"update", "up"}},
		{CmdSaveAs, []string{"saveas", "sav"}},
		{CmdQuickfixFirst, []string{"cfirst", "cfir", "crewind", "cr"}},
		{CmdQuickfixLast, []string{"clast", "cla"}},
		{CmdQuickfixGo, []string{"cc"}},
		{CmdQuickfixClose, []string{"cclose", "ccl"}},
		{CmdQuickfixFileDo, []string{"cfdo"}},
		{CmdBufDo, []string{"bufdo"}},
		{CmdWinDo, []string{"windo"}},
		{CmdBufferDelete, []string{"bwipeout", "bw"}},
		{CmdKeys, []string{"help", "h"}},
		{CmdCd, []string{"cd", "chdir", "lcd", "lchdir", "tcd", "tchdir"}},
		{CmdPwd, []string{"pwd", "pw"}},
	} {
		must(e.Command(c.a, c.names...))
	}
}
