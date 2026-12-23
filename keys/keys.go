// Package keys binds keys to what is already there by name: an action,
// motion or operator as :keys lists it ("line-diagnostics",
// "window-next"), or a command line (":diagnostics"). An empty name
// unbinds. It is how configurations generated from Nix change bindings;
// in Go, Keymap.Bind does the same with the values themselves.
package keys

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jim-ww/vii/editor"
)

// Config maps keys (vim notation) to names, per mode.
type Config struct {
	Normal, Visual, Insert map[string]string
}

// Bundle installs the bindings. Names are looked up when installed, so
// put it after the packages whose actions it binds; names still unknown
// are looked up again when the keys are pressed.
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("keys", func(e *editor.Editor) error {
		for _, m := range []struct {
			mode *editor.Mode
			keys map[string]string
		}{{e.Normal, cfg.Normal}, {e.Visual, cfg.Visual}, {e.Insert, cfg.Insert}} {
			keys := make([]string, 0, len(m.keys))
			for k := range m.keys {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			for _, k := range keys {
				if err := bind(e, m.mode, k, m.keys[k]); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func bind(e *editor.Editor, mode *editor.Mode, keys, name string) error {
	switch {
	case name == "":
		mode.Keys.Unbind(keys)
		return nil
	case strings.HasPrefix(name, ":"):
		line := name[1:]
		return mode.Keys.Bind(keys, &editor.Action{Name: name, NoRepeat: true, Fn: func(c *editor.Context, _ int) { c.Execute(line) }})
	}
	if b, ok := e.FindBinding(mode, name); ok {
		mode.Keys.Unbind(keys) // replacing whatever is there, core or package
		return mode.Keys.Bind(keys, b)
	}
	mode.Keys.Unbind(keys)
	return mode.Keys.Bind(keys, &editor.Action{Name: name, NoRepeat: true, Fn: func(c *editor.Context, n int) {
		b, ok := c.Editor().FindBinding(mode, name)
		a, isAction := b.(*editor.Action)
		if !ok || !isAction {
			c.Message("%s", fmt.Sprintf("keys: no action %q", name))
			return
		}
		a.Fn(c, n)
	}})
}
