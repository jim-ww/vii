// Package arglist keeps vim's argument list: the files vii was started
// with, or set with :args, stepped through with :next and :prev and run
// over with :argdo.
package arglist

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/glob"
)

type key struct{}

type list struct {
	files []string
	index int
}

func of(e *editor.Editor) *list {
	return e.Shared(key{}, func() any { return &list{} }).(*list)
}

// Files returns the argument list and the current entry.
func Files(e *editor.Editor) ([]string, int) {
	l := of(e)
	return l.files, l.index
}

// Set replaces the argument list; the current entry is the first.
func Set(e *editor.Editor, files []string) {
	l := of(e)
	l.files, l.index = slices.Clone(files), 0
}

// Bundle installs the commands: :args :argadd :next :prev :first :last
// :argdo. The list starts as the files open then: those vii was started
// with.
func Bundle() editor.Package {
	return editor.PackageFunc("arglist", func(e *editor.Editor) error {
		var files []string
		for _, b := range e.Buffers() {
			if b.Path != "" {
				files = append(files, b.Path)
			}
		}
		Set(e, files)
		for _, c := range []struct {
			a     *editor.Action
			names []string
		}{
			{cmdArgs, []string{"args", "ar"}},
			{cmdArgAdd, []string{"argadd", "arga"}},
			{cmdNext, []string{"next", "n"}},
			{cmdPrev, []string{"previous", "prev", "N", "Next"}},
			{cmdFirst, []string{"first", "fir", "rewind", "rew"}},
			{cmdLast, []string{"last", "la"}},
			{cmdArgDo, []string{"argdo"}},
		} {
			if err := e.Command(c.a, c.names...); err != nil {
				return err
			}
		}
		e.CompleteArgs(editor.CompleteFiles, "args", "ar", "argadd", "arga")
		return nil
	})
}

// argFiles splits a command's argument into file names, expanding
// patterns.
func argFiles(c *editor.Context) ([]string, error) {
	e := c.Editor()
	var out []string
	for _, f := range strings.Fields(c.Args()) {
		names := glob.Expand(e.FS, e.ExpandHome(f))
		if len(names) == 0 {
			return nil, fmt.Errorf("no match: %s", f)
		}
		out = append(out, names...)
	}
	return out, nil
}

// edit shows argument i in the window.
func edit(c *editor.Context, i int) error {
	e := c.Editor()
	l := of(e)
	if len(l.files) == 0 {
		return fmt.Errorf("argument list is empty")
	}
	if i < 0 || i >= len(l.files) {
		return fmt.Errorf("no more files")
	}
	b, err := e.OpenFile(l.files[i])
	if err != nil {
		return err
	}
	l.index = i
	e.Show(c.Window(), b)
	return nil
}

// count returns a command's count argument, or 1.
func count(c *editor.Context) int {
	if n, err := strconv.Atoi(strings.TrimSpace(c.Args())); err == nil && n > 0 {
		return n
	}
	return 1
}

// String shows the list with the current entry in brackets.
func (l *list) String() string {
	parts := make([]string, len(l.files))
	for i, f := range l.files {
		if i == l.index {
			f = "[" + f + "]"
		}
		parts[i] = f
	}
	return strings.Join(parts, " ")
}

var (
	// cmdArgs shows the argument list, or replaces it and edits the
	// first file (:args **/*.go).
	cmdArgs = editor.NewCommand("args", func(c *editor.Context) error {
		if c.Args() == "" {
			c.Message("%s", of(c.Editor()))
			return nil
		}
		files, err := argFiles(c)
		if err != nil {
			return err
		}
		Set(c.Editor(), files)
		return edit(c, 0)
	})
	// cmdArgAdd adds files to the argument list after the current one.
	cmdArgAdd = editor.NewCommand("argadd", func(c *editor.Context) error {
		files := []string{c.Buffer().Path}
		if c.Args() != "" {
			var err error
			if files, err = argFiles(c); err != nil {
				return err
			}
		}
		l := of(c.Editor())
		at := min(l.index+1, len(l.files))
		l.files = slices.Insert(l.files, at, files...)
		return nil
	})
	cmdNext  = editor.NewCommand("arg-next", func(c *editor.Context) error { return edit(c, of(c.Editor()).index+count(c)) })
	cmdPrev  = editor.NewCommand("arg-prev", func(c *editor.Context) error { return edit(c, of(c.Editor()).index-count(c)) })
	cmdFirst = editor.NewCommand("arg-first", func(c *editor.Context) error { return edit(c, 0) })
	cmdLast  = editor.NewCommand("arg-last", func(c *editor.Context) error { return edit(c, len(of(c.Editor()).files)-1) })
	// cmdArgDo runs a command in each file of the argument list.
	cmdArgDo = editor.NewCommand("argdo", func(c *editor.Context) error {
		line := c.Args()
		if line == "" {
			return fmt.Errorf("usage: argdo command")
		}
		for i := range len(of(c.Editor()).files) {
			if err := edit(c, i); err != nil {
				return err
			}
			c.Editor().Execute(line)
		}
		return nil
	})
)
