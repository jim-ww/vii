// Package gotofile adds vim's gf and <C-w>f, opening the file named
// under the cursor (a trailing :line or :line:col jumps there), and gx,
// opening the URL or file under the cursor, or the selection, with the
// system's handler (Editor.Open, which the app sets).
package gotofile

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/jim-ww/vii/editor"
)

// Bundle binds the keys.
func Bundle() editor.Package {
	return editor.PackageFunc("gotofile", func(e *editor.Editor) error {
		errs := []error{
			e.Normal.Keys.Bind("gf", gotoFile),
			e.Normal.Keys.Bind("<C-w>f", splitGotoFile),
			e.Normal.Keys.Bind("<C-w><C-f>", splitGotoFile),
			e.Normal.Keys.Bind("gx", &editor.Action{Name: "open-external", NoRepeat: true, Fn: func(c *editor.Context, _ int) { openExternal(c, false) }}),
		}
		for _, m := range []*editor.Mode{e.Visual, e.VisualLine} {
			errs = append(errs, m.Keys.Bind("gx", &editor.Action{Name: "open-external-selection", NoRepeat: true, Fn: func(c *editor.Context, _ int) { openExternal(c, true) }}))
		}
		return errors.Join(errs...)
	})
}

// gotoFile opens the file named under the cursor (gf). Relative names are
// looked up next to the buffer's file, then in the working directory.
var gotoFile = &editor.Action{Name: "goto-file", NoRepeat: true, Fn: func(c *editor.Context, _ int) {
	e := c.Editor()
	name, line, col := fileUnderCursor(c)
	if name == "" {
		c.Fail(errors.New("no file name under cursor"))
		return
	}
	path, err := e.FindFile(name, c.Buffer().Path)
	if err != nil {
		c.Fail(err)
		return
	}
	b, err := e.OpenFile(path)
	if err != nil {
		c.Fail(err)
		return
	}
	off := int64(0)
	if line > 0 {
		t := b.Text()
		if start, err := t.LineStart(int64(line - 1)); err == nil {
			off = min(start+int64(max(col-1, 0)), editor.LineEnd(t, start))
		}
	}
	c.Jump(b, off)
}}

// splitGotoFile opens the file under the cursor in a new window (<C-w>f).
var splitGotoFile = &editor.Action{Name: "split-goto-file", NoRepeat: true, Fn: func(c *editor.Context, n int) {
	c.Editor().SplitWindow(editor.Rows, c.Buffer())
	gotoFile.Fn(c, n)
}}

// openExternal opens the URL or file name under the cursor, or the
// selected text, with the system's handler (gx).
func openExternal(c *editor.Context, selection bool) {
	e := c.Editor()
	if e.Open == nil {
		if selection {
			c.TakeSelections()
		}
		c.Fail(errors.New("gx: no way to open things here"))
		return
	}
	var target string
	if selection {
		ranges := c.TakeSelections()
		if b, err := c.Text().Bytes(ranges[0].Start, ranges[0].End-ranges[0].Start); err == nil {
			target = strings.TrimSpace(string(b))
		}
	} else {
		w := c.Window()
		target = urlAt(c, w.Selections()[w.Primary()].Head)
		if target == "" {
			if name, _, _ := fileUnderCursor(c); name != "" {
				if path, err := e.FindFile(name, c.Buffer().Path); err == nil {
					target = path
				} else {
					target = name
				}
			}
		}
	}
	if target == "" {
		c.Fail(errors.New("nothing to open under the cursor"))
		return
	}
	if err := e.Open(target); err != nil {
		c.Fail(fmt.Errorf("gx: %w", err))
	}
}

// urlPattern matches URLs in text, without trailing punctuation.
var urlPattern = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://[^\s"'<>()\[\]{}` + "`" + `]*[^\s"'<>()\[\]{}.,;:!?` + "`" + `]`)

// urlAt returns the URL around off on its line, if any.
func urlAt(c *editor.Context, off int64) string {
	t := c.Text()
	ls, le := editor.LineStart(t, off), editor.LineEnd(t, off)
	b, err := t.Bytes(ls, min(le-ls, 8192))
	if err != nil {
		return ""
	}
	i := int(off - ls)
	for _, m := range urlPattern.FindAllIndex(b, -1) {
		if m[0] <= i && i < m[1] {
			return string(b[m[0]:m[1]])
		}
	}
	return ""
}

func isFileChar(r rune) bool {
	return r == '/' || r == '.' || r == '_' || r == '-' || r == '~' || r == '+' || r == ':' || r == '@' ||
		'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' || r > 127
}

// fileUnderCursor returns the file name around the cursor and the line
// and column after it, if any.
func fileUnderCursor(c *editor.Context) (string, int, int) {
	t := c.Text()
	head := c.Window().Selections()[c.Window().Primary()].Head
	ls, le := editor.LineStart(t, head), editor.LineEnd(t, head)
	b, err := t.Bytes(ls, min(le-ls, 4096))
	if err != nil {
		return "", 0, 0
	}
	line := []rune(string(b))
	// The cursor's rune index in the line.
	pre, _ := t.Bytes(ls, head-ls)
	i := len([]rune(string(pre)))
	if i >= len(line) || !isFileChar(line[i]) {
		return "", 0, 0
	}
	start, end := i, i
	for start > 0 && isFileChar(line[start-1]) {
		start--
	}
	for end < len(line) && isFileChar(line[end]) {
		end++
	}
	word := strings.Trim(string(line[start:end]), ":.")
	parts := strings.Split(word, ":")
	name, n, col := parts[0], 0, 0
	if len(parts) > 1 {
		n, _ = strconv.Atoi(parts[1])
	}
	if len(parts) > 2 {
		col, _ = strconv.Atoi(parts[2])
	}
	return name, n, col
}
