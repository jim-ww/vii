package editor

import (
	"fmt"
	"strings"
)

// :map and friends: key mappings made while editing, replaying keys.
// They replace any binding of their keys for the session and give it
// back when unmapped; :noremap mappings replay their keys with the
// bindings mappings replaced.

// mapSource is the source of bindings made with :map.
const mapSource = ":map"

// mapKeys binds keys to b as a mapping, keeping a binding it replaces.
func (m *Keymap) mapKeys(keys string, b Binding) error {
	seq, err := ParseKeys(keys)
	if err != nil {
		return err
	}
	if len(seq) == 0 {
		return fmt.Errorf("map: empty key sequence")
	}
	n := &m.root
	for i, k := range seq {
		if n.b != nil {
			return fmt.Errorf("map %s: %s is bound to %s", keys, formatKeys(seq[:i]), n.b.name())
		}
		if n.next == nil {
			n.next = make(map[Key]*keyNode)
		}
		if n.next[k] == nil {
			n.next[k] = &keyNode{}
		}
		n = n.next[k]
	}
	if len(n.next) > 0 {
		return fmt.Errorf("map %s: longer sequences start with it", keys)
	}
	if n.b != nil && n.src != mapSource {
		n.shadow, n.shadowSrc = n.b, n.src
	}
	n.b, n.src = b, mapSource
	return nil
}

// unmapKeys removes a mapping, giving back the binding it replaced.
func (m *Keymap) unmapKeys(keys string) error {
	seq, err := ParseKeys(keys)
	if err != nil {
		return err
	}
	n := &m.root
	for _, k := range seq {
		if n = n.next[k]; n == nil {
			return fmt.Errorf("no mapping for %s", keys)
		}
	}
	if n.src != mapSource {
		return fmt.Errorf("no mapping for %s", keys)
	}
	if n.shadow != nil {
		n.b, n.src, n.shadow, n.shadowSrc = n.shadow, n.shadowSrc, nil, ""
		return nil
	}
	m.Unbind(keys)
	return nil
}

// mapping is a binding that replays keys.
func (e *Editor) mapping(rhs string, noremap bool) (*Action, error) {
	if strings.EqualFold(rhs, "<Nop>") {
		return &Action{Name: "<Nop>", NoRepeat: true, Fn: func(*Context, int) {}}, nil
	}
	keys, err := ParseKeys(rhs)
	if err != nil {
		return nil, err
	}
	name := "map " + rhs
	if noremap {
		name = "noremap " + rhs
	}
	return &Action{Name: name, Fn: func(c *Context, count int) {
		e := c.e
		if e.macroDepth >= maxMacroDepth || e.tooDeep {
			e.msg = "mapping recursion too deep"
			e.failed, e.tooDeep = true, true
			return
		}
		e.macroDepth++
		defer func() { e.macroDepth-- }()
		if noremap {
			e.noremap++
			defer func() { e.noremap-- }()
		}
		e.reset()
		if count > 0 {
			for _, r := range fmt.Sprint(count) {
				e.handleKey(Key{Code: KeyRune, Rune: r})
			}
		}
		for _, k := range keys {
			if e.tooDeep {
				return
			}
			e.handleKey(k)
		}
	}}, nil
}

// mapModes returns the modes a :map command applies to.
func (e *Editor) mapModes(kind byte, bang bool) []*Mode {
	switch kind {
	case 'n':
		return []*Mode{e.Normal}
	case 'v', 'x':
		return []*Mode{e.Visual, e.VisualLine}
	case 'o':
		return []*Mode{e.Pending}
	case 'i':
		return []*Mode{e.Insert}
	case 'c':
		return []*Mode{e.Prompt}
	}
	if bang {
		return []*Mode{e.Insert, e.Prompt}
	}
	return []*Mode{e.Normal, e.Visual, e.VisualLine, e.Pending}
}

// mapCommand makes :map (kind 0), :nmap, :vmap, :xmap, :omap, :imap or
// :cmap, or their noremap forms.
func mapCommand(kind byte, noremap bool) *Action {
	return cmd("map", func(c *Context) error {
		e := c.e
		args := strings.TrimSpace(c.Args())
		if args == "" {
			return keysCommand(c)
		}
		lhs, rhs, ok := strings.Cut(args, " ")
		rhs = strings.TrimSpace(rhs)
		modes := e.mapModes(kind, c.Bang())
		if !ok || rhs == "" {
			// Show what lhs is bound to.
			var shown []string
			for _, m := range modes {
				if seq, err := ParseKeys(lhs); err == nil {
					if b, _ := m.Keys.lookup(seq); b != nil {
						shown = append(shown, fmt.Sprintf("%s %s %s", strings.ToLower(m.Name), lhs, b.name()))
					}
				}
			}
			if len(shown) == 0 {
				return fmt.Errorf("no mapping for %s", lhs)
			}
			c.Message("%s", strings.Join(shown, "; "))
			return nil
		}
		b, err := e.mapping(rhs, noremap)
		if err != nil {
			return err
		}
		for _, m := range modes {
			if err := m.Keys.mapKeys(lhs, b); err != nil {
				return err
			}
		}
		return nil
	})
}

// unmapCommand makes :unmap and its mode forms.
func unmapCommand(kind byte) *Action {
	return cmd("unmap", func(c *Context) error {
		lhs := strings.TrimSpace(c.Args())
		if lhs == "" {
			return fmt.Errorf("usage: unmap {keys}")
		}
		var errs []error
		modes := c.e.mapModes(kind, c.Bang())
		for _, m := range modes {
			if err := m.Keys.unmapKeys(lhs); err != nil {
				errs = append(errs, err)
			}
		}
		if len(errs) == len(modes) {
			return errs[0]
		}
		return nil
	})
}

func installMapCommands(e *Editor, must func(error)) {
	for _, c := range []struct {
		kind  byte
		maps  []string
		norem []string
		unmap []string
	}{
		{0, []string{"map"}, []string{"noremap", "no"}, []string{"unmap", "unm"}},
		{'n', []string{"nmap", "nm"}, []string{"nnoremap", "nn", "nno"}, []string{"nunmap", "nun"}},
		{'v', []string{"vmap", "vm"}, []string{"vnoremap", "vn", "vno"}, []string{"vunmap", "vu"}},
		{'x', []string{"xmap", "xm"}, []string{"xnoremap", "xn", "xno"}, []string{"xunmap", "xu"}},
		{'o', []string{"omap", "om"}, []string{"onoremap", "ono"}, []string{"ounmap", "ou"}},
		{'i', []string{"imap", "im"}, []string{"inoremap", "ino"}, []string{"iunmap", "iu"}},
		{'c', []string{"cmap", "cm"}, []string{"cnoremap", "cno"}, []string{"cunmap", "cu"}},
	} {
		must(e.Command(mapCommand(c.kind, false), c.maps...))
		must(e.Command(mapCommand(c.kind, true), c.norem...))
		must(e.Command(unmapCommand(c.kind), c.unmap...))
	}
}
