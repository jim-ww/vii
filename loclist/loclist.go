// Package loclist gives each window a location list (vim's): a place
// list of its own, stepped through with ]l [l and the :l… commands as the
// quickfix list is with ]q [q and :c…. A window split from another
// starts with a copy of its list.
package loclist

import "github.com/jim-ww/vii/editor"

type key struct{}

// Of returns w's location list, or nil.
func Of(w *editor.Window) *editor.PlaceList {
	l, _ := w.Var(key{}).(*editor.PlaceList)
	return l
}

// Set replaces w's location list.
func Set(w *editor.Window, items []editor.ListItem) {
	l := &editor.PlaceList{}
	l.Set(items)
	w.SetVar(key{}, l)
}

// Commands are the location list's commands.
var Commands = editor.NewPlaceCommands("location list", "loclist", func(c *editor.Context) *editor.PlaceList {
	w := c.Window()
	if l := Of(w); l != nil {
		return l
	}
	Set(w, nil)
	return Of(w)
})

// Bundle installs the commands: ]l [l, :lopen :lnext :lprev :lfirst
// :llast :ll :lclose :ldo :lfdo.
func Bundle() editor.Package {
	return editor.PackageFunc("loclist", func(e *editor.Editor) error {
		e.Subscribe(func(_ *editor.Context, ev editor.Event) {
			if ev, ok := ev.(editor.WindowOpened); ok {
				if l := Of(ev.Window); l != nil {
					cp := *l
					ev.Window.SetVar(key{}, &cp) // its own index
				}
			}
		})
		if err := e.Normal.Keys.Bind("]l", Commands.Next); err != nil {
			return err
		}
		if err := e.Normal.Keys.Bind("[l", Commands.Prev); err != nil {
			return err
		}
		for _, c := range []struct {
			a     *editor.Action
			names []string
		}{
			{Commands.List, []string{"lopen", "lop", "llist", "lli"}},
			{Commands.Next, []string{"lnext", "lne"}},
			{Commands.Prev, []string{"lprevious", "lprev", "lp", "lNext", "lN"}},
			{Commands.First, []string{"lfirst", "lfir", "lrewind", "lr"}},
			{Commands.Last, []string{"llast", "lla"}},
			{Commands.Go, []string{"ll"}},
			{Commands.Close, []string{"lclose", "lcl"}},
			{Commands.Do, []string{"ldo"}},
			{Commands.FileDo, []string{"lfdo"}},
		} {
			if err := e.Command(c.a, c.names...); err != nil {
				return err
			}
		}
		return nil
	})
}
