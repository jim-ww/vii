// Package changelist adds vim's changelist: g; and g, go back and forth
// through the places changed in a buffer (one entry per line), and
// :changes lists them.
package changelist

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

// maxChanges bounds a buffer's changelist.
const maxChanges = 100

// list is a buffer's changelist, oldest first; idx is the position in
// it, len(marks) when not moving through it.
type list struct {
	marks []text.Mark
	idx   int
}

type state map[*editor.Buffer]*list

// Bundle binds g; and g, and adds :changes.
func Bundle() editor.Package {
	return editor.PackageFunc("changelist", func(e *editor.Editor) error {
		s := state{}
		e.Subscribe(func(_ *editor.Context, ev editor.Event) {
			switch ev := ev.(type) {
			case editor.BufferCommitted:
				s.record(ev.Buffer)
			case editor.BufferClosed:
				if l := s[ev.Buffer]; l != nil {
					for _, m := range l.marks {
						ev.Buffer.Marks().Remove(m)
					}
					delete(s, ev.Buffer)
				}
			}
		})
		return errors.Join(
			e.Normal.Keys.Bind("g;", &editor.Action{Name: "change-back", NoRepeat: true, Fn: func(c *editor.Context, n int) { s.move(c, -max(n, 1)) }}),
			e.Normal.Keys.Bind("g,", &editor.Action{Name: "change-forward", NoRepeat: true, Fn: func(c *editor.Context, n int) { s.move(c, max(n, 1)) }}),
			e.Command(editor.NewCommand("changes", s.show), "changes"),
		)
	})
}

// record adds the start of the change just made (its '[ mark), replacing
// the newest entry if that is on the same line.
func (s state) record(b *editor.Buffer) {
	lo, ok := b.Mark('[')
	if !ok {
		return
	}
	l := s[b]
	if l == nil {
		l = &list{}
		s[b] = l
	}
	t := b.Text()
	ms := b.Marks()
	if n := len(l.marks); n > 0 {
		if off, ok := ms.Get(l.marks[n-1]); ok {
			l1, _ := t.LineOf(off)
			l2, _ := t.LineOf(lo)
			if l1 == l2 {
				ms.Set(l.marks[n-1], lo)
				l.idx = n
				return
			}
		}
	}
	l.marks = append(l.marks, ms.Add(lo, text.Right))
	if len(l.marks) > maxChanges {
		ms.Remove(l.marks[0])
		l.marks = l.marks[1:]
	}
	l.idx = len(l.marks)
}

// move goes n entries through the changelist (back if negative).
func (s state) move(c *editor.Context, n int) {
	b := c.Buffer()
	l := s[b]
	if l == nil || len(l.marks) == 0 {
		c.Fail(errors.New("changelist is empty"))
		return
	}
	i := l.idx + n
	switch {
	case i < 0:
		c.Fail(errors.New("at start of changelist"))
		return
	case i >= len(l.marks):
		c.Fail(errors.New("at end of changelist"))
		return
	}
	l.idx = i
	off, _ := b.Marks().Get(l.marks[i])
	t := c.Text()
	c.Window().SetSelections([]editor.Selection{editor.Cursor(editor.NormalPos(t, min(off, t.Size())))}, 0)
}

// show lists the changelist (:changes).
func (s state) show(c *editor.Context) error {
	b := c.Buffer()
	l := s[b]
	if l == nil {
		l = &list{}
	}
	t := b.Text()
	lines := []string{"change line  col text"}
	for i, m := range l.marks {
		off, ok := b.Marks().Get(m)
		if !ok {
			continue
		}
		line, _ := t.LineOf(off)
		start, _ := t.LineStart(line)
		txt, _ := t.Bytes(start, min(editor.LineEnd(t, start)-start, 200))
		mark := " "
		if i == l.idx {
			mark = ">"
		}
		lines = append(lines, fmt.Sprintf("%s%5d %5d %4d %s", mark, len(l.marks)-i, line+1, off-start, oneLine(string(txt), 60)))
	}
	if l.idx == len(l.marks) {
		lines = append(lines, ">")
	}
	c.ShowInfo(&editor.Info{Lines: lines, Title: "changes", Center: true})
	return nil
}

// oneLine shows s on one line: tabs as ^I, cut to n runes.
func oneLine(s string, n int) string {
	s = strings.NewReplacer("\t", "^I", "\r", "^M").Replace(s)
	if utf8.RuneCountInString(s) > n {
		s = string([]rune(s)[:n]) + "…"
	}
	return s
}
