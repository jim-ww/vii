// Package inspect adds vim's commands that show editor state: ga (the
// character under the cursor), :registers, :marks, :jumps, :undolist and
// :messages.
package inspect

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jim-ww/vii/editor"
)

// maxMessages bounds the messages kept for :messages.
const maxMessages = 200

type message struct {
	at   time.Time
	text string
}

// Bundle installs the commands.
func Bundle() editor.Package {
	return editor.PackageFunc("inspect", func(e *editor.Editor) error {
		var messages []message
		e.Subscribe(func(_ *editor.Context, ev editor.Event) {
			if m, ok := ev.(editor.MessageShown); ok {
				messages = append(messages, message{time.Now(), m.Text})
				if len(messages) > maxMessages {
					messages = slices.Delete(messages, 0, len(messages)-maxMessages)
				}
			}
		})
		cmdMessages := editor.NewCommand("messages", func(c *editor.Context) error {
			if len(messages) == 0 {
				return errors.New("no messages")
			}
			lines := make([]string, len(messages))
			for i, m := range messages {
				lines[i] = m.at.Format("15:04:05") + "  " + m.text
			}
			c.ShowInfo(&editor.Info{Lines: lines, Title: "messages", Center: true, Top: max(len(lines)-20, 0)})
			return nil
		})
		return errors.Join(
			e.Normal.Keys.Bind("ga", charInfo),
			e.Command(cmdMessages, "messages", "mes"),
			e.Command(cmdRegisters, "registers", "reg", "display", "di"),
			e.Command(cmdMarks, "marks"),
			e.Command(cmdJumps, "jumps", "ju"),
			e.Command(cmdUndoList, "undolist", "undol"),
		)
	})
}

// charInfo shows the code of the character under the cursor (ga).
var charInfo = &editor.Action{Name: "char-info", NoRepeat: true, Fn: func(c *editor.Context, _ int) {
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

// cmdRegisters lists the registers with content (:registers).
var cmdRegisters = editor.NewCommand("registers", func(c *editor.Context) error {
	rs := &c.Editor().Registers
	names := []rune{'"', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9', '-', '+', '.', ':', '/', '%'}
	for r := 'a'; r <= 'z'; r++ {
		names = append(names, r)
	}
	lines := []string{"type name content"}
	for _, name := range names {
		var reg editor.Register
		switch name {
		case '%':
			reg = editor.Register{Values: [][]byte{[]byte(c.Buffer().Path)}}
		case '"':
			reg, _ = rs.Get(name)
		default:
			reg = rs.Stored(name)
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
	c.ShowInfo(&editor.Info{Lines: lines, Title: "registers", Center: true})
	return nil
})

// cmdMarks lists the buffer's marks and the file marks (:marks).
var cmdMarks = editor.NewCommand("marks", func(c *editor.Context) error {
	lines := []string{"mark line  col file/text"}
	for _, m := range c.Editor().MarkList(c.Buffer()) {
		what := m.Path
		if m.Name < 'A' || m.Name > 'Z' { // the buffer's own marks
			what = oneLine(lineText(m.Buffer, m.Line), 60)
		} else if m.Buffer != nil {
			what = m.Buffer.DisplayName()
		}
		lines = append(lines, fmt.Sprintf(" %c %6d %4d %s", m.Name, m.Line+1, m.Col, what))
	}
	if len(lines) == 1 {
		return errors.New("no marks set")
	}
	c.ShowInfo(&editor.Info{Lines: lines, Title: "marks", Center: true})
	return nil
})

// cmdJumps lists the window's jumplist (:jumps).
var cmdJumps = editor.NewCommand("jumps", func(c *editor.Context) error {
	w := c.Window()
	jumps, cur := w.Jumps()
	lines := []string{" jump line  col file/text"}
	for i, j := range jumps {
		t := j.Buffer.Text()
		line, _ := t.LineOf(j.Off)
		start, _ := t.LineStart(line)
		what := j.Buffer.DisplayName()
		if j.Buffer == w.Buffer() {
			what = oneLine(lineText(j.Buffer, line), 60)
		}
		mark := " "
		if i == cur {
			mark = ">"
		}
		lines = append(lines, fmt.Sprintf("%s%4d %5d %4d %s", mark, abs(i-cur), line+1, j.Off-start, what))
	}
	if cur == len(jumps) {
		lines = append(lines, ">")
	}
	c.ShowInfo(&editor.Info{Lines: lines, Title: "jumps", Center: true})
	return nil
})

// cmdUndoList lists the ends of the undo tree's branches (:undolist).
var cmdUndoList = editor.NewCommand("undolist", func(c *editor.Context) error {
	b := c.Buffer()
	b.Commit()
	h := b.History()
	leaves := h.Leaves()
	if len(leaves) == 0 {
		return errors.New("nothing to undo")
	}
	lines := []string{"number changes  when"}
	for _, l := range leaves {
		lines = append(lines, fmt.Sprintf("%6d %7d  %s", l.Seq, l.Changes, ago(l.Time)))
	}
	lines = append(lines, fmt.Sprintf("current: %d", h.Seq()))
	c.ShowInfo(&editor.Info{Lines: lines, Title: "undo list", Center: true})
	return nil
})

// lineText returns line n of b, cut to 200 bytes.
func lineText(b *editor.Buffer, n int64) string {
	t := b.Text()
	start, err := t.LineStart(n)
	if err != nil {
		return ""
	}
	end := editor.LineEnd(t, start)
	s, _ := t.Bytes(start, min(end-start, 200))
	return string(s)
}

// oneLine shows s on one line: line breaks as ^J, cut to n runes.
func oneLine(s string, n int) string {
	s = strings.NewReplacer("\n", "^J", "\t", "^I", "\r", "^M").Replace(s)
	if utf8.RuneCountInString(s) > n {
		s = string([]rune(s)[:n]) + "…"
	}
	return s
}

// ago describes how long ago t was.
func ago(t time.Time) string {
	d := time.Since(t).Round(time.Second)
	if d < time.Second {
		return "just now"
	}
	return d.String() + " ago"
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
