package editor

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Commands showing editor state: ga, :registers, :marks.

// ActionCharInfo shows the code of the character under the cursor (ga).
var ActionCharInfo = &Action{Name: "char-info", NoRepeat: true, Fn: func(c *Context, _ int) {
	t := c.Text()
	off := c.Window().Selections()[c.Window().Primary()].Head
	b, _ := t.Bytes(off, min(utf8.UTFMax, t.Size()-off))
	if len(b) == 0 || b[0] == '\n' {
		c.Message("NUL")
		return
	}
	r, n := utf8.DecodeRune(b)
	switch {
	case r == utf8.RuneError && n <= 1:
		c.Message("<%02x> invalid byte", b[0])
	case r < 0x80:
		c.Message("<%s> %d, Hex %02x, Oct %03o", printable(r), r, r, r)
	default:
		c.Message("<%c> %d, Hex %04x, Oct %o, UTF-8 % x", r, r, r, r, b[:n])
	}
}}

func printable(r rune) string {
	if r < 0x20 || r == 0x7f {
		return "^" + string(r^0x40)
	}
	return string(r)
}

// CmdRegisters lists the registers with content (:registers).
var CmdRegisters = cmd("registers", func(c *Context) error {
	rs := c.e.Registers
	names := []rune{'"', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9', '-', '+', '.', ':', '/', '%'}
	for r := 'a'; r <= 'z'; r++ {
		names = append(names, r)
	}
	lines := []string{"type name content"}
	for _, name := range names {
		var reg Register
		switch name {
		case '%':
			reg = Register{Values: [][]byte{[]byte(c.Buffer().Path)}}
		case '"':
			reg, _ = rs.Get(name)
		default:
			reg = rs.regs[name]
		}
		s := string(reg.Joined())
		if s == "" {
			continue
		}
		kind := "c"
		if reg.Linewise {
			kind = "l"
		}
		lines = append(lines, fmt.Sprintf("  %s  \"%c   %s", kind, name, oneLine(s, 70)))
	}
	c.ShowInfo(&Info{Lines: lines, Title: "registers", Center: true})
	return nil
})

// CmdMarks lists the buffer's marks (:marks).
var CmdMarks = cmd("marks", func(c *Context) error {
	b := c.Buffer()
	t := b.Text()
	var names []rune
	for name := range b.named {
		names = append(names, name)
	}
	slices.Sort(names)
	lines := []string{"mark line  col text"}
	for _, name := range names {
		off, ok := b.mark(name)
		if !ok {
			continue
		}
		line, _ := t.LineOf(off)
		start, _ := t.LineStart(line)
		text, _ := t.Bytes(start, min(lineEnd(t, start)-start, 200))
		lines = append(lines, fmt.Sprintf(" %c %6d %4d %s", name, line+1, off-start, oneLine(string(text), 60)))
	}
	var files []rune
	for name := range c.e.fileMarks {
		files = append(files, name)
	}
	slices.Sort(files)
	for _, name := range files {
		m := c.e.fileMarks[name]
		line, col, path := m.line, m.col, m.path
		if m.buf != nil {
			mt := m.buf.Text()
			off, _ := m.buf.marks.Get(m.mark)
			line, _ = mt.LineOf(off)
			start, _ := mt.LineStart(line)
			col, path = off-start, m.buf.DisplayName()
		}
		lines = append(lines, fmt.Sprintf(" %c %6d %4d %s", name, line+1, col, path))
	}
	if len(lines) == 1 {
		return errorf("no marks set")
	}
	c.ShowInfo(&Info{Lines: lines, Title: "marks", Center: true})
	return nil
})

// oneLine shows s on one line: line breaks as ^J, cut to n runes.
func oneLine(s string, n int) string {
	s = strings.NewReplacer("\n", "^J", "\t", "^I", "\r", "^M").Replace(s)
	if utf8.RuneCountInString(s) > n {
		s = string([]rune(s)[:n]) + "…"
	}
	return s
}

type loggedMessage struct {
	at   time.Time
	text string
}

// logMessage keeps the message shown for :messages.
func (e *Editor) logMessage() {
	if e.msg == "" || e.msg == e.lastLogged || e.askKey != nil {
		if e.msg == "" {
			e.lastLogged = ""
		}
		return
	}
	e.lastLogged = e.msg
	e.messages = append(e.messages, loggedMessage{time.Now(), e.msg})
	if len(e.messages) > 200 {
		e.messages = slices.Delete(e.messages, 0, len(e.messages)-200)
	}
}

// CmdMessages lists the messages shown recently (:messages).
var CmdMessages = cmd("messages", func(c *Context) error {
	if len(c.e.messages) == 0 {
		return errorf("no messages")
	}
	lines := make([]string, len(c.e.messages))
	for i, m := range c.e.messages {
		lines[i] = m.at.Format("15:04:05") + "  " + m.text
	}
	in := &Info{Lines: lines, Title: "messages", Center: true}
	in.top = max(len(lines)-20, 0) // the newest in view
	c.ShowInfo(in)
	return nil
})

func installInspect(e *Editor, must func(error)) {
	must(e.Command(CmdMessages, "messages", "mes"))
	must(e.Normal.Keys.Bind("ga", ActionCharInfo))
	must(e.Command(CmdRegisters, "registers", "reg", "display", "di"))
	must(e.Command(CmdMarks, "marks"))
}
