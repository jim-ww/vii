package editor

import "github.com/jim-ww/vii/text"

// typeOver is a range the next typed character replaces (a snippet
// placeholder).
type typeOver struct {
	buf        *Buffer
	start, end text.Mark
}

// ReplaceOnType makes the next character typed in insert mode with the
// cursor at r.Start replace r (a snippet placeholder's default text);
// backspace and delete remove it. Any other key cancels it.
func (c *Context) ReplaceOnType(r Range) {
	c.e.clearTypeOver()
	if r.End <= r.Start {
		return
	}
	b := c.Buffer()
	c.e.replaceOnType = &typeOver{buf: b, start: b.Marks().Add(r.Start, text.Left), end: b.Marks().Add(r.End, text.Right)}
}

func (e *Editor) clearTypeOver() {
	if to := e.replaceOnType; to != nil {
		to.buf.Marks().Remove(to.start)
		to.buf.Marks().Remove(to.end)
		e.replaceOnType = nil
	}
}

// typeOverRange handles k for a pending ReplaceOnType: a typed character
// replaces the range, backspace or delete removes it. It reports
// whether k was handled.
func (e *Editor) typeOverRange(k Key) bool {
	to := e.replaceOnType
	defer e.clearTypeOver()
	if !e.inserting() || to.buf != e.win.buf || len(e.win.Selections()) != 1 {
		return false
	}
	start, ok1 := to.buf.Marks().Get(to.start)
	end, ok2 := to.buf.Marks().Get(to.end)
	if !ok1 || !ok2 || end <= start || e.win.Selections()[0].Head != start {
		return false
	}
	var ins []byte
	switch {
	case k.Code == KeyRune && k.Mods&^ModShift == 0:
		ins = []byte(string(k.Rune))
	case k.Code == KeyBackspace || k.Code == KeyDelete:
	default:
		return false
	}
	e.record(k)
	to.buf.Replace(start, end-start, ins)
	e.win.SetSelections([]Selection{Cursor(start + int64(len(ins)))}, 0)
	return true
}
