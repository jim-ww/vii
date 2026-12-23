package editor

import (
	"fmt"
	"strings"

	"github.com/jim-ww/vii/text"
)

// The quickfix list: places collected from a picker (grep results,
// references, diagnostics) to step through with ]q and [q.

// SetQuickfix replaces the quickfix list.
func (e *Editor) SetQuickfix(items []ListItem) {
	e.quickfix, e.qfIndex = items, -1
}

// Quickfix returns the quickfix list.
func (e *Editor) Quickfix() []ListItem { return e.quickfix }

// jumpLocation opens loc's file and moves there.
func (c *Context) jumpLocation(loc Location) {
	path, err := c.e.findFile(loc.Path, "")
	if err != nil {
		path = loc.Path
	}
	b, err := c.e.OpenFile(path)
	if err != nil {
		c.Message("%v", err)
		return
	}
	off := int64(0)
	if loc.Line > 0 {
		t := b.Text()
		if start, err := t.LineStart(int64(loc.Line - 1)); err == nil {
			off = min(start+int64(max(loc.Col-1, 0)), lineEnd(t, start))
		}
	}
	c.Jump(b, off)
}

func (c *Context) quickfixGo(i int) {
	e := c.e
	if len(e.quickfix) == 0 {
		c.Message("quickfix list is empty")
		return
	}
	if i < 0 || i >= len(e.quickfix) {
		c.Message("no more items")
		return
	}
	e.qfIndex = i
	it := e.quickfix[i]
	c.jumpLocation(*it.Loc)
	c.Message("(%d of %d) %s", i+1, len(e.quickfix), it.Text)
}

var (
	// ActionPickerQuickfix sends the picker's matching items that have a
	// location to the quickfix list (<C-q>).
	ActionPickerQuickfix = pickerAction("picker-quickfix", func(c *Context, ps *pickerState) {
		var items []ListItem
		for _, m := range ps.matches {
			if it := ps.items[m.item]; it.Loc != nil {
				items = append(items, it)
			}
		}
		c.e.closePicker()
		if len(items) == 0 {
			c.Message("no places to send to the quickfix list")
			return
		}
		c.e.SetQuickfix(items)
		c.Message("%d items in the quickfix list", len(items))
	})
	ActionQuickfixNext = &Action{Name: "quickfix-next", NoRepeat: true, Fn: func(c *Context, n int) {
		c.quickfixGo(c.e.qfIndex + max(n, 1))
	}}
	ActionQuickfixPrev = &Action{Name: "quickfix-prev", NoRepeat: true, Fn: func(c *Context, n int) {
		i := c.e.qfIndex - max(n, 1)
		if c.e.qfIndex < 0 {
			i = len(c.e.quickfix) - 1
		}
		c.quickfixGo(i)
	}}
	// ActionQuickfixList shows the quickfix list in a picker (:copen).
	ActionQuickfixList = &Action{Name: "quickfix-list", NoRepeat: true, Fn: func(c *Context, _ int) {
		e := c.e
		if len(e.quickfix) == 0 {
			c.Message("quickfix list is empty")
			return
		}
		items := make([]ListItem, len(e.quickfix))
		for i, it := range e.quickfix {
			it.Value = i
			items[i] = it
		}
		c.Pick(&Picker{
			Title: fmt.Sprintf("quickfix  %d", len(items)),
			Items: items,
			Accept: func(c *Context, it ListItem) {
				c.quickfixGo(it.Value.(int))
			},
		})
	}}
)

// CmdQuickfixDo runs a command at every quickfix entry (:cdo s/a/b/g),
// for changes across files; the buffers are left unsaved (:wa saves).
var CmdQuickfixDo = cmd("quickfix-do", func(c *Context) error {
	line := c.Args()
	if line == "" {
		return errorf("usage: cdo command")
	}
	e := c.e
	if len(e.quickfix) == 0 {
		return errorf("quickfix list is empty")
	}
	changed := map[*Buffer]bool{}
	for i := range e.quickfix {
		e.qfIndex = i
		c.jumpLocation(*e.quickfix[i].Loc)
		before := c.Buffer().Version()
		e.Execute(line)
		if c.Buffer().Version() != before {
			changed[c.Buffer()] = true
		}
	}
	c.Message("ran at %d places, changed %d files", len(e.quickfix), len(changed))
	return nil
})

func errorf(format string, args ...any) error { return fmt.Errorf(format, args...) }

func installQuickfix(e *Editor, must func(error)) {
	must(e.Command(CmdQuickfixDo, "cdo"))
	must(e.Command(CmdNormal, "normal", "norm"))
	must(e.Normal.Keys.Bind("]q", ActionQuickfixNext))
	must(e.Normal.Keys.Bind("[q", ActionQuickfixPrev))
	must(e.Command(ActionQuickfixList, "copen", "cope", "clist", "cl"))
	must(e.Command(ActionQuickfixNext, "cnext", "cn"))
	must(e.Command(ActionQuickfixPrev, "cprev", "cp", "cprevious"))
}

// CmdNormal runs keys as typed in normal mode on every line of the range,
// or the cursor line (:normal A;). Keys use vim notation; insert or
// visual mode is left after each line.
var CmdNormal = cmd("normal", func(c *Context) error {
	keys, err := ParseKeys(strings.TrimPrefix(c.cmd.raw, " ")) // the separating space only
	if err != nil {
		return err
	}
	if len(keys) == 0 {
		return errorf("usage: normal keys")
	}
	e := c.e
	t := c.Text()
	var first, last int64
	if r, ok := c.Lines(); ok {
		first, last = r.First, r.Last
	} else {
		l, _ := t.LineOf(c.Window().Selections()[c.Window().Primary()].Head)
		first, last = l, l
	}
	// Marks keep each line's start as earlier lines change.
	b := c.Buffer()
	var marks []text.Mark
	for l := first; l <= last; l++ {
		start, err := b.Text().LineStart(l)
		if err != nil {
			break
		}
		marks = append(marks, b.Marks().Add(start, text.Left))
	}
	defer func() {
		for _, m := range marks {
			b.Marks().Remove(m)
		}
	}()
	e.mode = e.Normal
	esc := Key{Code: KeyEsc}
	for _, m := range marks {
		off, ok := b.Marks().Get(m)
		if !ok {
			continue
		}
		c.Window().SetSelections([]Selection{Cursor(off)}, 0)
		e.reset() // no state left from the command line
		for _, k := range keys {
			e.handleInput(k)
		}
		for e.mode != e.Normal {
			before := e.mode
			e.handleInput(esc)
			if e.mode == before {
				break
			}
		}
	}
	return nil
})
