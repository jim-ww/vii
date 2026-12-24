package editor

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"
)

// ActionGotoFile opens the file named under the cursor (gf). A trailing
// :line or :line:col (compiler and grep output) jumps there. Relative
// names are looked up next to the buffer's file, then in the working
// directory.
var ActionGotoFile = &Action{Name: "goto-file", NoRepeat: true, Fn: func(c *Context, _ int) {
	name, line, col := fileUnderCursor(c)
	if name == "" {
		c.Message("no file name under cursor")
		return
	}
	path, err := c.e.findFile(name, c.Buffer().Path)
	if err != nil {
		c.Message("%v", err)
		return
	}
	b, err := c.e.OpenFile(path)
	if err != nil {
		c.Message("%v", err)
		return
	}
	off := int64(0)
	if line > 0 {
		t := b.Text()
		if start, err := t.LineStart(int64(line - 1)); err == nil {
			off = min(start+int64(max(col-1, 0)), lineEnd(t, start))
		}
	}
	c.Jump(b, off)
}}

func isFileChar(r rune) bool {
	return r == '/' || r == '.' || r == '_' || r == '-' || r == '~' || r == '+' || r == ':' || r == '@' ||
		'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' || r > 127
}

// fileUnderCursor returns the file name around the cursor and the line
// and column after it, if any.
func fileUnderCursor(c *Context) (string, int, int) {
	t := c.Text()
	head := c.Window().Selections()[c.Window().Primary()].Head
	ls, le := lineStart(t, head), lineEnd(t, head)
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

// findFile resolves a file name from a buffer at from: absolute, next to
// it, or relative to the working directory, checking existence when the
// file system can.
func (e *Editor) findFile(name, from string) (string, error) {
	name = e.ExpandHome(name)
	if strings.HasPrefix(name, "~/") {
		return "", errors.New("~ paths need Editor.Home")
	}
	var candidates []string
	if filepath.IsAbs(name) {
		candidates = []string{name}
	} else {
		if from != "" {
			candidates = append(candidates, filepath.Join(filepath.Dir(from), name))
		}
		candidates = append(candidates, name)
	}
	sfs, ok := e.FS.(StatFS)
	if !ok {
		return candidates[0], nil
	}
	for _, p := range candidates {
		if fi, err := sfs.Stat(p); err == nil && !fi.IsDir() {
			return p, nil
		}
	}
	return "", errors.New("no file " + name)
}
