// Package vimex adds vim's ex commands that vis does without: :mark,
// :delmarks, :put, :retab, :update, :saveas, :bufdo and :windo.
package vimex

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jim-ww/vii/editor"
)

// Bundle installs the commands.
func Bundle() editor.Package {
	return editor.PackageFunc("vimex", func(e *editor.Editor) error {
		return errors.Join(
			e.Command(cmdMark, "mark", "ma"),
			e.Command(cmdDelMarks, "delmarks", "delm"),
			e.Command(cmdPut, "put", "pu"),
			e.Command(cmdRetab, "retab", "ret"),
			e.Command(cmdUpdate, "update", "up"),
			e.Command(cmdSaveAs, "saveas", "sav"),
			e.Command(cmdBufDo, "bufdo"),
			e.Command(cmdWinDo, "windo"),
		)
	})
}

// currentLines is the command's range, or the cursor line.
func currentLines(c *editor.Context) editor.LineRange {
	if lr, ok := c.Lines(); ok {
		return lr
	}
	w := c.Window()
	l, _ := c.Text().LineOf(w.Selections()[w.Primary()].Head)
	return editor.LineRange{First: l, Last: l}
}

// cmdMark sets a mark at the last line of the range (:mark a).
var cmdMark = editor.NewCommand("mark", func(c *editor.Context) error {
	arg := []rune(strings.TrimSpace(c.Args()))
	if len(arg) != 1 || !('a' <= arg[0] && arg[0] <= 'z' || 'A' <= arg[0] && arg[0] <= 'Z') {
		return errors.New("usage: mark {a-zA-Z}")
	}
	off, err := c.Text().LineStart(currentLines(c).Last)
	if err != nil {
		return err
	}
	return c.SetMark(arg[0], off)
})

// cmdDelMarks deletes marks: letters, ranges like a-d, or every
// lowercase mark with ! (:delmarks).
var cmdDelMarks = editor.NewCommand("delmarks", func(c *editor.Context) error {
	var names []rune
	if c.Bang() {
		for r := 'a'; r <= 'z'; r++ {
			names = append(names, r)
		}
	} else {
		arg := []rune(strings.ReplaceAll(c.Args(), " ", ""))
		if len(arg) == 0 {
			return errors.New("usage: delmarks {marks}, or delmarks!")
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
		if err := c.DeleteMark(r); err != nil {
			return err
		}
	}
	return nil
})

// cmdPut puts a register's text as lines after the range's last line
// (or above it with !).
var cmdPut = editor.NewCommand("put", func(c *editor.Context) error {
	e := c.Editor()
	reg := '"'
	if arg := []rune(strings.TrimSpace(c.Args())); len(arg) > 0 {
		reg = arg[0]
		if !e.Registers.Valid(reg) {
			return fmt.Errorf("invalid register %c", reg)
		}
	}
	r, err := c.GetRegister(reg)
	if err != nil {
		c.Message("clipboard: %v", err)
	}
	if len(r.Values) == 0 {
		return errors.New("register is empty")
	}
	v := r.Joined()
	if !bytes.HasSuffix(v, []byte("\n")) {
		v = append(v, '\n')
	}
	b := c.Buffer()
	t := b.Text()
	start, err := t.LineStart(currentLines(c).Last)
	if err != nil {
		return err
	}
	at, first := start, start // where v goes, and where its first line starts
	if t.Size() == 0 {
		at, first = 0, 0
	} else if !c.Bang() {
		end := editor.LineEnd(t, start)
		if end == t.Size() {
			// The last line has no break: one goes before the lines
			// instead of after them.
			v = append([]byte("\n"), bytes.TrimSuffix(v, []byte("\n"))...)
			at, first = end, end+1
		} else {
			brk := int64(1)
			if c, _ := t.Bytes(end, 1); len(c) == 1 && c[0] == '\r' {
				brk = 2
			}
			at, first = end+brk, end+brk
		}
	}
	b.ReplaceMany([]editor.Change{{Off: at, Ins: v}})
	b.Commit()
	c.Window().SetSelections([]editor.Selection{editor.Cursor(editor.FirstNonBlank(b.Text(), first))}, 0)
	return nil
})

// cmdRetab rewrites the indentation of the range's lines (all with no
// range) with the buffer's indentation unit: tabs, or spaces with
// expandtab; a count sets the tab width first.
var cmdRetab = editor.NewCommand("retab", func(c *editor.Context) error {
	b := c.Buffer()
	if arg := strings.TrimSpace(c.Args()); arg != "" {
		n, err := strconv.Atoi(arg)
		if err != nil || n <= 0 {
			return fmt.Errorf("invalid tab width: %s", arg)
		}
		b.SetTabWidth(n)
	}
	tw := b.TabWidth()
	unit := b.Indent
	if unit == "" {
		unit = c.Editor().Indent
	}
	t := b.Text()
	lr, ok := c.Lines()
	if !ok {
		last, _ := t.LineOf(t.Size())
		lr = editor.LineRange{First: 0, Last: last}
	}
	var changes []editor.Change
	for l := lr.First; l <= lr.Last; l++ {
		ls, err := t.LineStart(l)
		if err != nil {
			break
		}
		lead := editor.FirstNonBlank(t, ls) - ls
		if lead == 0 {
			continue
		}
		old, _ := t.Bytes(ls, lead)
		width := 0
		for _, ch := range old {
			if ch == '\t' {
				width += tw - width%tw
			} else {
				width++
			}
		}
		neu := strings.Repeat(" ", width)
		if unit == "\t" {
			neu = strings.Repeat("\t", width/tw) + strings.Repeat(" ", width%tw)
		}
		if neu != string(old) {
			changes = append(changes, editor.Change{Off: ls, Del: lead, Ins: []byte(neu)})
		}
	}
	if len(changes) == 0 {
		return nil
	}
	w := c.Window()
	line, _ := t.LineOf(w.Selections()[w.Primary()].Head)
	b.ReplaceMany(changes)
	b.Commit()
	start, _ := b.Text().LineStart(line)
	w.SetSelections([]editor.Selection{editor.Cursor(editor.FirstNonBlank(b.Text(), start))}, 0)
	return nil
})

// cmdUpdate saves the buffer if it was changed (:update).
var cmdUpdate = editor.NewCommand("update", func(c *editor.Context) error {
	if c.Buffer().Modified() {
		c.Execute("write")
	}
	return nil
})

// cmdSaveAs writes the buffer to a new file, which it then belongs to
// (:saveas).
var cmdSaveAs = editor.NewCommand("saveas", func(c *editor.Context) error {
	e := c.Editor()
	path, err := c.FileArg()
	if err != nil {
		return err
	}
	if path == "" {
		return errors.New("usage: saveas file")
	}
	path = e.ExpandHome(path)
	if e.FS == nil {
		return errors.New("no file access")
	}
	if f, err := e.FS.Open(path); err == nil && !c.Bang() {
		f.Close()
		return fmt.Errorf("%s exists (add ! to override)", path)
	}
	b := c.Buffer()
	old := b.Path
	b.Path = path
	e.Detect(b)
	c.Save(func(c *editor.Context, err error) {
		if err != nil {
			b.Path = old
			e.Detect(b)
			c.Message("%v", err)
		}
	})
	return nil
})

// cmdBufDo runs a command in each buffer (:bufdo).
var cmdBufDo = editor.NewCommand("bufdo", func(c *editor.Context) error {
	e := c.Editor()
	line := c.Args()
	if line == "" {
		return errors.New("usage: bufdo command")
	}
	w := c.Window()
	for _, b := range slices.Clone(e.Buffers()) {
		if !slices.Contains(e.Buffers(), b) {
			continue
		}
		e.Show(w, b)
		e.Execute(line)
	}
	return nil
})

// cmdWinDo runs a command in each window (:windo).
var cmdWinDo = editor.NewCommand("windo", func(c *editor.Context) error {
	e := c.Editor()
	line := c.Args()
	if line == "" {
		return errors.New("usage: windo command")
	}
	for _, w := range e.Windows() {
		if !slices.Contains(e.Windows(), w) {
			continue
		}
		e.Focus(w)
		e.Execute(line)
	}
	return nil
})
