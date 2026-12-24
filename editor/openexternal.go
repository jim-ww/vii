package editor

import (
	"regexp"
	"strings"
)

// urlPattern matches URLs in text, without trailing punctuation.
var urlPattern = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://[^\s"'<>()\[\]{}` + "`" + `]*[^\s"'<>()\[\]{}.,;:!?` + "`" + `]`)

// urlAt returns the URL around off on its line, if any.
func urlAt(c *Context, off int64) string {
	t := c.Text()
	ls, le := lineStart(t, off), lineEnd(t, off)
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

// ActionOpenExternal opens the URL or file name under the cursor, or the
// selected text, with the system's handler (gx): Editor.Open, which the
// app sets.
var ActionOpenExternal = &Action{Name: "open-external", NoRepeat: true, Fn: func(c *Context, _ int) {
	e := c.e
	if e.Open == nil {
		c.Message("gx: no way to open things here")
		return
	}
	var target string
	if e.visual() {
		ranges, _ := e.selectionRanges()
		e.leaveVisual()
		if b, err := c.Text().Bytes(ranges[0].Start, ranges[0].End-ranges[0].Start); err == nil {
			target = strings.TrimSpace(string(b))
		}
	} else {
		w := c.Window()
		target = urlAt(c, w.Selections()[w.Primary()].Head)
		if target == "" {
			if name, _, _ := fileUnderCursor(c); name != "" {
				if path, err := e.findFile(name, c.Buffer().Path); err == nil {
					target = path
				} else {
					target = name
				}
			}
		}
	}
	if target == "" {
		c.Message("nothing to open under the cursor")
		return
	}
	if err := e.Open(target); err != nil {
		c.Message("gx: %v", err)
	}
}}
