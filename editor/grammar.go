package editor

import (
	"fmt"
	"slices"
	"strings"
)

// Range is a half-open byte range [Start, End).
type Range struct {
	Start, End int64
}

// Pos is a cursor position with the display column vertical motions try
// to keep (-1 if not set).
type Pos struct {
	Off int64
	Col int
}

// Binding is something a key sequence can be bound to: *Motion,
// *TextObject, *Operator or *Action.
type Binding interface {
	name() string
}

// Motion moves a cursor. Bound in normal mode it moves every selection;
// after an operator it defines the range the operator acts on.
type Motion struct {
	Name string
	// Linewise motions make operators act on whole lines (j, k, G).
	Linewise bool
	// Inclusive motions include the target character in an operator's
	// range (e, $); exclusive ones stop before it (w, h, l).
	Inclusive bool
	// Arg motions take a character typed after their keys (f, t),
	// available as Context.Arg.
	Arg bool
	// Jump motions record the position they leave in the jumplist
	// (G, /, %).
	Jump bool
	// Fn returns the target position, or false if the motion fails.
	// count is at least 1. Motions that keep the column (j, k) read and
	// return p.Col; others return Col -1.
	Fn func(c *Context, p Pos, count int) (Pos, bool)
}

// TextObject selects a range around a selection (iw, a", ip). Linewise
// objects return a range from the first to the last line's start; the
// editor extends it to whole lines.
type TextObject struct {
	Name     string
	Linewise bool
	Arg      bool
	Fn       func(c *Context, s Selection, count int) (Range, bool)
}

// Operator acts on ranges given by a motion or text object, one per
// selection, in buffer order (d, c, y).
type Operator struct {
	Name string
	// Fn applies the operator. linewise ranges cover whole lines,
	// including their line breaks.
	Fn func(c *Context, ranges []Range, linewise bool)
}

// Action is a command: bound to keys, or called by name from the command
// line.
type Action struct {
	Name string
	// Arg actions take a character typed after their keys (r, q, @).
	Arg bool
	// NoRepeat actions are never what dot repeats, even when they
	// change the buffer (undo, dot itself).
	NoRepeat bool
	Fn       func(c *Context, count int)
}

func (m *Motion) name() string     { return m.Name }
func (o *TextObject) name() string { return o.Name }
func (o *Operator) name() string   { return o.Name }
func (a *Action) name() string     { return a.Name }

// Keymap maps key sequences to bindings. Each binding records its
// source: "core", the package that bound it, or "" for main.go.
type Keymap struct {
	root  keyNode
	owner *Editor // supplies the source of new bindings
}

type keyNode struct {
	next map[Key]*keyNode
	b    Binding
	src  string
	// shadow is the binding a :map mapping replaced.
	shadow    Binding
	shadowSrc string
}

func (m *Keymap) source() string {
	if m.owner == nil {
		return ""
	}
	return m.owner.installing
}

// sourceName names a binding source in messages.
func sourceName(src string) string {
	if src == "" {
		return "main.go"
	}
	return src
}

// overrides decides whether a binding from src replaces one from old:
// main.go replaces anything, a package replaces core defaults, and a
// package never silently replaces another package. A package binding
// over main.go's is dropped, and so is a default (AsDefault) over
// anything but a default.
func overrides(src, old string) (replace bool, err error) {
	switch {
	case src == "" || old == "core" || src == old:
		return true, nil
	case src == "core":
		return false, nil
	case old == "":
		return false, nil
	}
	return false, fmt.Errorf("bound by both %s and %s", old, src)
}

// Bind binds keys (vim notation) to b, replacing an existing binding of
// the same sequence. Binding a prefix of a bound sequence, or extending a
// bound sequence, is an error: sequences are never told apart by timing.
func (m *Keymap) Bind(keys string, b Binding) error {
	seq, err := ParseKeys(keys)
	if err != nil {
		return err
	}
	if len(seq) == 0 {
		return fmt.Errorf("bind %q: empty key sequence", keys)
	}
	src := m.source()
	n, i := m.grow(seq)
	if i < len(seq) {
		return fmt.Errorf("bind %q to %s (%s): %q is bound to %s (%s)", keys, b.name(), sourceName(src), formatKeys(seq[:i]), n.b.name(), sourceName(n.src))
	}
	if len(n.next) > 0 {
		return fmt.Errorf("bind %q to %s (%s): longer sequences start with it", keys, b.name(), sourceName(src))
	}
	if n.b != nil {
		replace, err := overrides(src, n.src)
		if err != nil {
			return fmt.Errorf("keys %q: %v", keys, err)
		}
		if !replace {
			return nil
		}
	}
	n.b, n.src = b, src
	return nil
}

// BindingInfo describes a key binding for listings.
type BindingInfo struct {
	Keys, Name, Source string
	Binding            Binding
}

// Bindings lists the keymap's bindings in key order.
func (m *Keymap) Bindings() []BindingInfo {
	var out []BindingInfo
	var walk func(n *keyNode, prefix []Key)
	walk = func(n *keyNode, prefix []Key) {
		if n.b != nil {
			out = append(out, BindingInfo{formatKeys(prefix), n.b.name(), sourceName(n.src), n.b})
		}
		keys := make([]Key, 0, len(n.next))
		for k := range n.next {
			keys = append(keys, k)
		}
		slices.SortFunc(keys, func(a, b Key) int { return strings.Compare(a.String(), b.String()) })
		for _, k := range keys {
			walk(n.next[k], append(prefix, k))
		}
	}
	walk(&m.root, nil)
	return out
}

// byName returns a binding with this name (an action, motion or
// operator bound to some keys), searching without listing.
func (m *Keymap) byName(name string) (Binding, bool) {
	var find func(n *keyNode) Binding
	find = func(n *keyNode) Binding {
		if n.b != nil && n.b.name() == name {
			return n.b
		}
		for _, c := range n.next {
			if b := find(c); b != nil {
				return b
			}
		}
		return nil
	}
	b := find(&m.root)
	return b, b != nil
}

// Unbind removes the binding of keys, if any.
func (m *Keymap) Unbind(keys string) {
	seq, err := ParseKeys(keys)
	if err != nil {
		return
	}
	n := &m.root
	var path []*keyNode
	for _, k := range seq {
		path = append(path, n)
		if n = n.next[k]; n == nil {
			return
		}
	}
	n.b = nil
	for i := len(seq) - 1; i >= 0 && n.b == nil && len(n.next) == 0; i-- {
		delete(path[i].next, seq[i])
		n = path[i]
	}
}

// grow returns the node for seq, adding missing ones. If a prefix of seq
// is bound, it returns that prefix's node and length instead.
func (m *Keymap) grow(seq []Key) (*keyNode, int) {
	n := &m.root
	for i, k := range seq {
		if n.b != nil {
			return n, i
		}
		if n.next == nil {
			n.next = make(map[Key]*keyNode)
		}
		if n.next[k] == nil {
			n.next[k] = &keyNode{}
		}
		n = n.next[k]
	}
	return n, len(seq)
}

// node returns the node for seq, or nil.
func (m *Keymap) node(seq []Key) *keyNode {
	n := &m.root
	for _, k := range seq {
		if n = n.next[k]; n == nil {
			return nil
		}
	}
	return n
}

// lookup returns the binding for seq, or whether seq is a prefix of one.
func (m *Keymap) lookup(seq []Key) (b Binding, prefix bool) {
	n := m.node(seq)
	if n == nil {
		return nil, false
	}
	if n.src == mapSource && m.owner != nil && m.owner.noremap > 0 {
		return n.shadow, n.shadow == nil && len(n.next) > 0 // a :noremap mapping replaying
	}
	return n.b, n.b == nil && len(n.next) > 0
}

func formatKeys(seq []Key) string {
	var s strings.Builder
	for _, k := range seq {
		s.WriteString(k.String())
	}
	return s.String()
}
