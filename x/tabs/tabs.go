// Package tabs adds tab pages, as vim's: each tab is a layout of windows,
// and only the current one is shown. A tab line lists the tabs while
// there are two or more.
//
// Commands: :tabnew [file] (:tabe), :tabclose (:tabc), :tabonly (:tabo),
// :tabnext (:tabn), :tabprevious (:tabp, :tabN). Keys: gt and gT, with a
// count for gt going to that tab. :q in a tab's last window closes the
// tab.
package tabs

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/jim-ww/vii/editor"
)

// Config configures the package.
type Config struct {
	// Next and Prev switch tabs; empty leaves them unbound.
	Next, Prev string
	// AlwaysShow shows the tab line with one tab too.
	AlwaysShow bool
}

// Defaults binds gt and gT.
func Defaults() Config { return Config{Next: "gt", Prev: "gT"} }

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// tab is a tab page other than the current one, whose layout is the
// editor's.
type tab struct {
	layout editor.Layout
	win    *editor.Window // focused when the tab is shown
}

type tabs struct {
	cfg  Config
	list []tab // all tabs; list[cur] is stale while it is current
	cur  int
}

// Bundle installs this configuration.
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("tabs", func(e *editor.Editor) error {
		if e.TopBar != nil {
			return errors.New("tabs: the editor's TopBar is already set")
		}
		if e.CloseLastWindow != nil {
			return errors.New("tabs: the editor's CloseLastWindow is already set")
		}
		t := &tabs{cfg: cfg, list: []tab{{}}}
		e.CloseLastWindow = func(c *editor.Context) bool {
			if len(t.list) < 2 {
				return false
			}
			t.close(c, t.cur)
			return true
		}
		t.updateBar(e)
		next := &editor.Action{Name: "tab-next", NoRepeat: true, Fn: func(c *editor.Context, n int) {
			if n > 0 {
				t.show(c, n-1) // 3gt: the third tab
				return
			}
			t.show(c, (t.cur+1)%len(t.list))
		}}
		prev := &editor.Action{Name: "tab-prev", NoRepeat: true, Fn: func(c *editor.Context, n int) {
			t.show(c, ((t.cur-max(n, 1))%len(t.list)+len(t.list))%len(t.list))
		}}
		if cfg.Next != "" {
			if err := e.Normal.Keys.Bind(cfg.Next, next); err != nil {
				return err
			}
		}
		if cfg.Prev != "" {
			if err := e.Normal.Keys.Bind(cfg.Prev, prev); err != nil {
				return err
			}
		}
		cmds := []struct {
			a     *editor.Action
			names []string
		}{
			{&editor.Action{Name: "tab-new", NoRepeat: true, Fn: func(c *editor.Context, _ int) {
				path, err := c.FileArg()
				if err != nil {
					c.Message("%v", err)
					return
				}
				t.open(c, path)
			}}, []string{"tabnew", "tabedit", "tabe"}},
			{&editor.Action{Name: "tab-close", NoRepeat: true, Fn: func(c *editor.Context, _ int) {
				if len(t.list) < 2 {
					c.Message("cannot close the last tab")
					return
				}
				t.close(c, t.cur)
			}}, []string{"tabclose", "tabc"}},
			{&editor.Action{Name: "tab-only", NoRepeat: true, Fn: func(c *editor.Context, _ int) {
				for i := len(t.list) - 1; i >= 0; i-- {
					if i != t.cur {
						t.close(c, i)
					}
				}
			}}, []string{"tabonly", "tabo"}},
			{next, []string{"tabnext", "tabn"}},
			{prev, []string{"tabprevious", "tabp", "tabNext", "tabN"}},
		}
		for _, cmd := range cmds {
			if err := e.Command(cmd.a, cmd.names...); err != nil {
				return err
			}
		}
		e.CompleteArgs(editor.CompleteFiles, "tabnew", "tabedit", "tabe")
		return nil
	})
}

// save stores the shown layout in the current tab's entry.
func (t *tabs) save(e *editor.Editor) {
	t.list[t.cur] = tab{layout: e.Layout(), win: e.Window()}
}

// show switches to tab i.
func (t *tabs) show(c *editor.Context, i int) {
	e := c.Editor()
	if i < 0 || i >= len(t.list) {
		c.Message("no tab %d", i+1)
		return
	}
	if i == t.cur {
		return
	}
	t.save(e)
	t.cur = i
	if err := e.SetLayout(t.list[i].layout); err != nil {
		c.Message("%v", err)
		return
	}
	if w := t.list[i].win; w != nil && t.list[i].layout.Contains(w) {
		e.Focus(w)
	}
}

// open adds a tab after the current one, showing path or the current
// buffer.
func (t *tabs) open(c *editor.Context, path string) {
	e := c.Editor()
	b := c.Buffer()
	if path != "" {
		var err error
		if b, err = e.OpenFile(path); err != nil {
			c.Message("%v", err)
			return
		}
	}
	t.save(e)
	w := e.OpenWindow(b)
	t.list = append(t.list[:t.cur+1], append([]tab{{layout: editor.Leaf(w), win: w}}, t.list[t.cur+1:]...)...)
	t.cur++
	if err := e.SetLayout(editor.Leaf(w)); err != nil {
		c.Message("%v", err)
		return
	}
	e.Focus(w)
	t.updateBar(e)
}

// close closes tab i and its windows; its buffers stay open.
func (t *tabs) close(c *editor.Context, i int) {
	e := c.Editor()
	if i == t.cur {
		t.save(e)
		next := i + 1
		if next >= len(t.list) {
			next = i - 1
		}
		t.show(c, next)
	}
	for _, w := range t.list[i].layout.Windows() {
		e.CloseWindow(w)
	}
	t.list = append(t.list[:i], t.list[i+1:]...)
	if t.cur > i {
		t.cur--
	}
	t.updateBar(e)
}

// updateBar shows the tab line when there is more than one tab.
func (t *tabs) updateBar(e *editor.Editor) {
	if len(t.list) < 2 && !t.cfg.AlwaysShow {
		e.TopBar = nil
		return
	}
	e.TopBar = func(c *editor.Context, _ *editor.Window, width int) []editor.Span {
		th := &c.Editor().Theme
		var spans []editor.Span
		for i, tb := range t.list {
			w := tb.win
			if i == t.cur {
				w = c.Window()
			}
			name := "[No Name]"
			if w != nil {
				b := w.Buffer()
				name = filepath.Base(b.DisplayName())
				if b.Modified() {
					name += " +"
				}
			}
			st := th.StatusLineNC
			if i == t.cur {
				st = th.StatusLine
			}
			spans = append(spans, editor.Span{Text: fmt.Sprintf(" %d %s ", i+1, name), Style: st})
		}
		return spans
	}
}
