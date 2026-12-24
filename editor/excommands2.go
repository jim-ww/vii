package editor

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strconv"
)

// More ex commands: undo states, buffer wiping, help and the working
// directory.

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

func installExCommands2(e *Editor, must func(error)) {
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
