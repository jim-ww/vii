package editor

import "github.com/jim-ww/vii/text"

// replaced is one overwritten character in replace mode: what was there
// (nil if the text was appended at a line end) and how long the
// replacement is, so backspace can restore it.
type replaced struct {
	orig []byte
	n    int64
}

// ActionReplaceMode enters replace mode (R).
var ActionReplaceMode = &Action{Name: "replace-mode", Fn: func(c *Context, _ int) {
	c.e.replaceUndo = nil
	c.SetMode(c.e.Replace)
}}

// ActionReplaceBackspace moves back over the text typed in replace mode,
// putting back what it overwrote.
var ActionReplaceBackspace = &Action{Name: "replace-backspace", Fn: func(c *Context, _ int) {
	e := c.e
	sels := c.Window().Selections()
	if len(e.replaceUndo) != len(sels) {
		e.replaceUndo = nil
	}
	eachSelection(c, func(t text.Text, i int, s Selection) edit {
		if e.replaceUndo == nil || len(e.replaceUndo[i]) == 0 {
			if s.Head > lineStart(t, s.Head) {
				p := prevCluster(t, s.Head)
				return edit{R: Range{p, p}, Cursor: p}
			}
			return edit{R: Range{s.Head, s.Head}, Cursor: s.Head}
		}
		stack := e.replaceUndo[i]
		r := stack[len(stack)-1]
		e.replaceUndo[i] = stack[:len(stack)-1]
		start := max(s.Head-r.n, 0)
		return edit{R: Range{start, s.Head}, Ins: r.orig, Cursor: start}
	})
}}

// replaceKey overwrites the character under each cursor with a typed one,
// or appends at a line end.
func replaceKey(c *Context, k Key) {
	if k.Code != KeyRune || k.Mods&^ModShift != 0 {
		c.e.msg = "unknown key " + k.String()
		return
	}
	e := c.e
	ch := []byte(string(k.Rune))
	sels := c.Window().Selections()
	if len(e.replaceUndo) != len(sels) {
		e.replaceUndo = make([][]replaced, len(sels))
	}
	eachSelection(c, func(t text.Text, i int, s Selection) edit {
		end := s.Head
		var orig []byte
		if s.Head < lineEnd(t, s.Head) {
			end = nextCluster(t, s.Head)
			orig, _ = t.Bytes(s.Head, end-s.Head)
		}
		e.replaceUndo[i] = append(e.replaceUndo[i], replaced{orig: orig, n: int64(len(ch))})
		return edit{R: Range{s.Head, end}, Ins: ch, Cursor: s.Head + int64(len(ch))}
	})
}

func installReplace(e *Editor, must func(error)) {
	for keys, b := range map[string]Binding{
		"<Esc>": ActionNormalMode, "<BS>": ActionReplaceBackspace, "<CR>": ActionInsertNewline,
		"<Left>": MotionLeft, "<Right>": MotionRight, "<Up>": MotionUp, "<Down>": MotionDown,
	} {
		must(e.Replace.Keys.Bind(keys, b))
	}
	must(e.Normal.Keys.Bind("R", ActionReplaceMode))
}
