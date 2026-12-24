// Package surround adds, changes and deletes surrounding pairs: ds( and
// cs([ in normal mode, S( in visual mode. Opening brackets add inner
// spaces ("( x )"), closing ones don't ("(x)"), as in vim-surround.
package surround

import (
	"cmp"
	"slices"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

var pairs = map[rune][2]string{
	'(': {"( ", " )"}, ')': {"(", ")"}, 'b': {"(", ")"},
	'[': {"[ ", " ]"}, ']': {"[", "]"},
	'{': {"{ ", " }"}, '}': {"{", "}"}, 'B': {"{", "}"},
	'<': {"<", ">"}, '>': {"<", ">"},
	'"': {"\"", "\""}, '\'': {"'", "'"}, '`': {"`", "`"},
}

// object returns the text object selecting a pair around the cursor.
func object(r rune) *editor.TextObject {
	switch r {
	case '(', ')', 'b':
		return editor.BracketObject('(', ')', true)
	case '[', ']':
		return editor.BracketObject('[', ']', true)
	case '{', '}', 'B':
		return editor.BracketObject('{', '}', true)
	case '<', '>':
		return editor.BracketObject('<', '>', true)
	case '"', '\'', '`':
		return editor.QuoteObject(byte(r), false) // the inside; quotes are around it
	}
	return nil
}

// Bundle installs ds, cs and visual S.
func Bundle() editor.Package {
	return editor.PackageFunc("surround", func(e *editor.Editor) error {
		// ds and cs: s after the d or c operator names the pair. cs then
		// reads the new pair from the next key through a one-shot mode.
		var from rune
		next := &editor.Mode{Name: "SURROUND", Fallback: func(c *editor.Context, k editor.Key) {
			c.SetMode(c.Editor().Normal)
			if k.Code == editor.KeyRune {
				surroundTo(c, from, k.Rune)
			}
		}}
		e.AddMode(next)
		if err := e.Pending.Keys.Bind("s", &editor.Action{Name: "surround", Arg: true, Fn: func(c *editor.Context, _ int) {
			switch c.Operator() {
			case editor.OpDelete:
				change(c, c.Arg(), "", "")
			case editor.OpChange:
				from = c.Arg()
				c.SetMode(next)
			default:
				c.Message("surround works with d and c")
			}
		}}); err != nil {
			return err
		}
		return e.Visual.Keys.Bind("S", &editor.Action{Name: "surround", Arg: true, Fn: func(c *editor.Context, _ int) {
			wrap(c, c.Arg())
		}})
	})
}

func surroundTo(c *editor.Context, from, to rune) {
	p, ok := pairs[to]
	if !ok {
		c.Message("unknown pair %c", to)
		return
	}
	change(c, from, p[0], p[1])
	c.Buffer().Commit()
}

// change replaces the pair r around each cursor with open and close
// (deleting it when both are empty).
func change(c *editor.Context, r rune, open, close string) {
	obj := object(r)
	if obj == nil {
		c.Message("unknown pair %c", r)
		return
	}
	t := c.Text()
	var cs []editor.Change
	seen := map[editor.Range]bool{} // several cursors in one pair change it once
	for _, s := range c.Window().Selections() {
		rg, ok := obj.Fn(c, s, 1)
		if !ok || seen[rg] {
			continue
		}
		seen[rg] = true
		start, end := rg.Start, rg.End
		olen, clen := int64(1), int64(1)
		if r == '"' || r == '\'' || r == '`' {
			start, end = rg.Start-1, rg.End+1 // the inside: widen to the quotes
		} else {
			// A pair written with inner spaces loses them too.
			if b, _ := t.Bytes(start+1, 1); string(b) == " " && hasSpaceBefore(t, end-1) && end-start >= 4 {
				olen, clen = 2, 2
			}
		}
		cs = append(cs,
			editor.Change{Off: start, Del: olen, Ins: []byte(open)},
			editor.Change{Off: end - clen, Del: clen, Ins: []byte(close)})
	}
	slices.SortFunc(cs, func(a, b editor.Change) int { return cmp.Compare(a.Off, b.Off) })
	// Pairs partly overlapping others (cursors in crossing pairs) are
	// left out rather than mangled.
	var keep []editor.Change
	var end int64 = -1
	for _, ch := range cs {
		if ch.Off < end {
			continue
		}
		keep = append(keep, ch)
		end = ch.Off + ch.Del
	}
	c.Buffer().ReplaceMany(keep)
}

func hasSpaceBefore(t text.Text, off int64) bool {
	b, _ := t.Bytes(off-1, 1)
	return string(b) == " "
}

// wrap surrounds each visual selection with the pair for r.
func wrap(c *editor.Context, r rune) {
	p, ok := pairs[r]
	if !ok {
		c.Message("unknown pair %c", r)
		return
	}
	t := c.Text()
	var cs []editor.Change
	for _, s := range c.Window().Selections() {
		end := min(s.End()+int64(len(string(firstRune(t, s.End())))), t.Size())
		cs = append(cs, editor.Change{Off: s.Start(), Ins: []byte(p[0])}, editor.Change{Off: end, Ins: []byte(p[1])})
	}
	c.Buffer().ReplaceMany(cs)
	c.SetMode(c.Editor().Normal) // selections become cursors at their heads
}

func firstRune(t text.Text, off int64) rune {
	b, _ := t.Bytes(off, min(4, t.Size()-off))
	if r := []rune(string(b)); len(r) > 0 {
		return r[0]
	}
	return 0
}
