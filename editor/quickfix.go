package editor

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Place lists: the quickfix list, and each window's location list.
// Places collected from a picker (grep results, references,
// diagnostics), :vimgrep or :make are stepped through with ]q [q
// (]l [l) and the :c… (:l…) commands.

// PlaceList is a list of places and the current one (-1 before any).
type PlaceList struct {
	Items []ListItem
	Index int
}

// Set replaces the places, before the first.
func (l *PlaceList) Set(items []ListItem) { l.Items, l.Index = items, -1 }

// SetQuickfix replaces the quickfix list.
func (e *Editor) SetQuickfix(items []ListItem) { e.qf.Set(items) }

// Quickfix returns the quickfix list.
func (e *Editor) Quickfix() []ListItem { return e.qf.Items }

// SetLocList replaces w's location list.
func (w *Window) SetLocList(items []ListItem) { w.loc.Set(items) }

// LocList returns w's location list.
func (w *Window) LocList() []ListItem { return w.loc.Items }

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

// placeKind is a place list as its commands see it.
type placeKind struct {
	name string // "quickfix list"
	list func(c *Context) *PlaceList
}

var (
	quickfixKind = placeKind{"quickfix list", func(c *Context) *PlaceList { return &c.e.qf }}
	locListKind  = placeKind{"location list", func(c *Context) *PlaceList { return &c.Window().loc }}
)

// goTo moves to entry i of the list.
func (k placeKind) goTo(c *Context, i int) {
	l := k.list(c)
	if len(l.Items) == 0 {
		c.Message("%s is empty", k.name)
		return
	}
	if i < 0 || i >= len(l.Items) {
		c.Message("no more items")
		return
	}
	l.Index = i
	it := l.Items[i]
	c.jumpLocation(*it.Loc)
	c.Message("(%d of %d) %s", i+1, len(l.Items), it.Text)
}

// argIndex returns the entry a command's count or argument names (from
// 1), or def.
func argIndex(c *Context, def int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(c.Args())); err == nil {
		return n - 1
	}
	if lr, ok := c.Lines(); ok {
		return int(lr.Last)
	}
	return def
}

// PlaceCommands are the commands of a place list, as for the quickfix
// list: next and previous entries (count steps), a picker of all of
// them, the first, last and Nth (:cfirst N, :clast, :cc N), closing the
// picker, and running a command at each entry or once per file (:cdo,
// :cfdo).
type PlaceCommands struct {
	Next, Prev, List, First, Last, Go, Close, Do, FileDo *Action
}

// NewPlaceCommands returns the commands of the list returned by list;
// name says what it is in messages ("location list"), and prefix starts
// the actions' names ("loclist" makes "loclist-next").
func NewPlaceCommands(name, prefix string, list func(c *Context) *PlaceList) PlaceCommands {
	return placeKind{name, list}.actions(prefix)
}

func (k placeKind) actions(prefix string) PlaceCommands {
	name := func(s string) string { return prefix + "-" + s }
	return PlaceCommands{
		Next: &Action{Name: name("next"), NoRepeat: true, Fn: func(c *Context, n int) {
			k.goTo(c, k.list(c).Index+max(n, 1))
		}},
		Prev: &Action{Name: name("prev"), NoRepeat: true, Fn: func(c *Context, n int) {
			l := k.list(c)
			i := l.Index - max(n, 1)
			if l.Index < 0 {
				i = len(l.Items) - 1
			}
			k.goTo(c, i)
		}},
		List: &Action{Name: name("list"), NoRepeat: true, Fn: func(c *Context, _ int) {
			l := k.list(c)
			if len(l.Items) == 0 {
				c.Message("%s is empty", k.name)
				return
			}
			items := make([]ListItem, len(l.Items))
			for i, it := range l.Items {
				it.Value = i
				items[i] = it
			}
			c.Pick(&Picker{
				Title: fmt.Sprintf("%s  %d", strings.TrimSuffix(k.name, " list"), len(items)),
				Items: items,
				Accept: func(c *Context, it ListItem) {
					k.goTo(c, it.Value.(int))
				},
			})
		}},
		First: cmd(name("first"), func(c *Context) error { k.goTo(c, argIndex(c, 0)); return nil }),
		Last: cmd(name("last"), func(c *Context) error {
			k.goTo(c, argIndex(c, len(k.list(c).Items)-1))
			return nil
		}),
		Go: cmd(name("go"), func(c *Context) error {
			k.goTo(c, argIndex(c, max(k.list(c).Index, 0)))
			return nil
		}),
		// The list stays; only its picker closes.
		Close: cmd(name("close"), func(c *Context) error {
			if c.e.picker != nil {
				c.e.closePicker()
			}
			return nil
		}),
		// Runs a command at every entry, for changes across files; the
		// buffers are left unsaved (:wa saves).
		Do: cmd(name("do"), func(c *Context) error {
			line := c.Args()
			if line == "" {
				return errorf("usage: %cdo command", prefix[0])
			}
			l := k.list(c)
			if len(l.Items) == 0 {
				return errorf("%s is empty", k.name)
			}
			items := l.Items
			changed := map[*Buffer]bool{}
			for i := range items {
				l.Index = i
				c.jumpLocation(*items[i].Loc)
				before := c.Buffer().Version()
				c.e.Execute(line)
				if c.Buffer().Version() != before {
					changed[c.Buffer()] = true
				}
			}
			c.Message("ran at %d places, changed %d files", len(items), len(changed))
			return nil
		}),
		// Runs a command once in each file of the list.
		FileDo: cmd(name("file-do"), func(c *Context) error {
			line := c.Args()
			if line == "" {
				return errorf("usage: %cfdo command", prefix[0])
			}
			var paths []string
			for _, it := range k.list(c).Items {
				if it.Loc != nil && !slices.Contains(paths, it.Loc.Path) {
					paths = append(paths, it.Loc.Path)
				}
			}
			if len(paths) == 0 {
				return errorf("%s is empty", k.name)
			}
			for _, p := range paths {
				c.jumpLocation(Location{Path: p})
				c.e.Execute(line)
			}
			return nil
		}),
	}
}

var (
	quickfixActions = quickfixKind.actions("quickfix")
	locListActions  = locListKind.actions("loclist")

	ActionQuickfixNext = quickfixActions.Next
	ActionQuickfixPrev = quickfixActions.Prev
	// ActionQuickfixList shows the quickfix list in a picker (:copen).
	ActionQuickfixList = quickfixActions.List
	CmdQuickfixFirst   = quickfixActions.First
	CmdQuickfixLast    = quickfixActions.Last
	// CmdQuickfixGo goes to entry N, or the current one (:cc N).
	CmdQuickfixGo = quickfixActions.Go
	// CmdQuickfixClose closes the quickfix picker if it is open
	// (:cclose); the list itself stays.
	CmdQuickfixClose = quickfixActions.Close
	// CmdQuickfixDo runs a command at every quickfix entry (:cdo s/a/b/g).
	CmdQuickfixDo = quickfixActions.Do
	// CmdQuickfixFileDo runs a command once in each file of the quickfix
	// list (:cfdo).
	CmdQuickfixFileDo = quickfixActions.FileDo

	ActionLocListNext = locListActions.Next
	ActionLocListPrev = locListActions.Prev
	ActionLocListList = locListActions.List
	CmdLocListFirst   = locListActions.First
	CmdLocListLast    = locListActions.Last
	CmdLocListGo      = locListActions.Go
	CmdLocListClose   = locListActions.Close
	CmdLocListDo      = locListActions.Do
	CmdLocListFileDo  = locListActions.FileDo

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
)

func errorf(format string, args ...any) error { return fmt.Errorf(format, args...) }

func installQuickfix(e *Editor, must func(error)) {
	must(e.Normal.Keys.Bind("]q", ActionQuickfixNext))
	must(e.Normal.Keys.Bind("[q", ActionQuickfixPrev))
	must(e.Normal.Keys.Bind("]l", ActionLocListNext))
	must(e.Normal.Keys.Bind("[l", ActionLocListPrev))
	for _, c := range []struct {
		a     *Action
		names []string
	}{
		{ActionQuickfixList, []string{"copen", "cope", "clist", "cl"}},
		{ActionQuickfixNext, []string{"cnext", "cn"}},
		{ActionQuickfixPrev, []string{"cprev", "cp", "cprevious", "cNext", "cN"}},
		{CmdQuickfixFirst, []string{"cfirst", "cfir", "crewind", "cr"}},
		{CmdQuickfixLast, []string{"clast", "cla"}},
		{CmdQuickfixGo, []string{"cc"}},
		{CmdQuickfixClose, []string{"cclose", "ccl"}},
		{CmdQuickfixDo, []string{"cdo"}},
		{CmdQuickfixFileDo, []string{"cfdo"}},
		{ActionLocListList, []string{"lopen", "lop", "llist", "lli"}},
		{ActionLocListNext, []string{"lnext", "lne"}},
		{ActionLocListPrev, []string{"lprevious", "lprev", "lp", "lNext", "lN"}},
		{CmdLocListFirst, []string{"lfirst", "lfir", "lrewind", "lr"}},
		{CmdLocListLast, []string{"llast", "lla"}},
		{CmdLocListGo, []string{"ll"}},
		{CmdLocListClose, []string{"lclose", "lcl"}},
		{CmdLocListDo, []string{"ldo"}},
		{CmdLocListFileDo, []string{"lfdo"}},
	} {
		must(e.Command(c.a, c.names...))
	}
}
