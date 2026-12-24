package editor

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// The argument list: the files vii was started with, or set with :args,
// stepped through with :next and :prev and run over with :argdo.

// SetArgList replaces the argument list; the current entry is the first.
func (e *Editor) SetArgList(files []string) {
	e.argList, e.argIndex = slices.Clone(files), 0
}

// ArgList returns the argument list.
func (e *Editor) ArgList() []string { return e.argList }

// argFiles splits a command's argument into file names, expanding
// patterns.
func (c *Context) argFiles() ([]string, error) {
	var out []string
	for _, f := range strings.Fields(c.Args()) {
		names := c.e.Glob(f)
		if len(names) == 0 {
			return nil, fmt.Errorf("no match: %s", f)
		}
		out = append(out, names...)
	}
	return out, nil
}

// editArg shows argument i in the window.
func (c *Context) editArg(i int) error {
	e := c.e
	if len(e.argList) == 0 {
		return errorf("argument list is empty")
	}
	if i < 0 || i >= len(e.argList) {
		return errorf("no more files")
	}
	b, err := e.OpenFile(e.argList[i])
	if err != nil {
		return err
	}
	e.argIndex = i
	e.Show(c.Window(), b)
	return nil
}

// argCount returns a command's count argument, or 1.
func argCount(c *Context) int {
	if n, err := strconv.Atoi(strings.TrimSpace(c.Args())); err == nil && n > 0 {
		return n
	}
	return 1
}

// argListText shows the list with the current entry in brackets.
func (e *Editor) argListText() string {
	parts := make([]string, len(e.argList))
	for i, f := range e.argList {
		if i == e.argIndex {
			f = "[" + f + "]"
		}
		parts[i] = f
	}
	return strings.Join(parts, " ")
}

var (
	// CmdArgs shows the argument list, or replaces it and edits the
	// first file (:args **/*.go).
	CmdArgs = cmd("args", func(c *Context) error {
		if c.Args() == "" {
			c.Message("%s", c.e.argListText())
			return nil
		}
		files, err := c.argFiles()
		if err != nil {
			return err
		}
		c.e.SetArgList(files)
		return c.editArg(0)
	})
	// CmdArgAdd adds files to the argument list after the current one.
	CmdArgAdd = cmd("argadd", func(c *Context) error {
		files := []string{c.Buffer().Path}
		if c.Args() != "" {
			var err error
			if files, err = c.argFiles(); err != nil {
				return err
			}
		}
		e := c.e
		at := min(e.argIndex+1, len(e.argList))
		e.argList = slices.Insert(e.argList, at, files...)
		return nil
	})
	CmdArgNext  = cmd("arg-next", func(c *Context) error { return c.editArg(c.e.argIndex + argCount(c)) })
	CmdArgPrev  = cmd("arg-prev", func(c *Context) error { return c.editArg(c.e.argIndex - argCount(c)) })
	CmdArgFirst = cmd("arg-first", func(c *Context) error { return c.editArg(0) })
	CmdArgLast  = cmd("arg-last", func(c *Context) error { return c.editArg(len(c.e.argList) - 1) })
	// CmdArgDo runs a command in each file of the argument list (:argdo).
	CmdArgDo = cmd("argdo", func(c *Context) error {
		line := c.Args()
		if line == "" {
			return errorf("usage: argdo command")
		}
		for i := range len(c.e.argList) {
			if err := c.editArg(i); err != nil {
				return err
			}
			c.e.Execute(line)
		}
		return nil
	})
)

func installArgList(e *Editor, must func(error)) {
	for _, c := range []struct {
		a     *Action
		names []string
	}{
		{CmdArgs, []string{"args", "ar"}},
		{CmdArgAdd, []string{"argadd", "arga"}},
		{CmdArgNext, []string{"next", "n"}},
		{CmdArgPrev, []string{"previous", "prev", "N", "Next"}},
		{CmdArgFirst, []string{"first", "fir", "rewind", "rew"}},
		{CmdArgLast, []string{"last", "la"}},
		{CmdArgDo, []string{"argdo"}},
	} {
		must(e.Command(c.a, c.names...))
	}
	e.CompleteArgs(CompleteFiles, "args", "ar", "argadd", "arga")
}
