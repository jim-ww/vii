// Package increment adds vim's <C-a> and <C-x>: adding to and
// subtracting from numbers, decimal with an optional minus sign,
// hexadecimal (0x) and binary (0b), as with neovim's default nrformats.
// In visual mode <C-a> changes the first number of each line and g<C-a>
// and g<C-x> count up or down progressively; visual <C-x> stays vis's
// (skipping a match).
package increment

import (
	"errors"
	"math/big"
	"strings"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

// Bundle binds the keys.
func Bundle() editor.Package {
	return editor.PackageFunc("increment", func(e *editor.Editor) error {
		errs := []error{
			e.Normal.Keys.Bind("<C-a>", &editor.Action{Name: "increment", Fn: func(c *editor.Context, n int) { normal(c, int64(max(n, 1))) }}),
			e.Normal.Keys.Bind("<C-x>", &editor.Action{Name: "decrement", Fn: func(c *editor.Context, n int) { normal(c, -int64(max(n, 1))) }}),
		}
		for _, m := range []*editor.Mode{e.Visual, e.VisualLine} {
			errs = append(errs,
				m.Keys.Bind("<C-a>", &editor.Action{Name: "visual-increment", Fn: func(c *editor.Context, n int) { visual(c, int64(max(n, 1)), false) }}),
				m.Keys.Bind("g<C-a>", &editor.Action{Name: "visual-increment-progressive", Fn: func(c *editor.Context, n int) { visual(c, int64(max(n, 1)), true) }}),
				m.Keys.Bind("g<C-x>", &editor.Action{Name: "visual-decrement-progressive", Fn: func(c *editor.Context, n int) { visual(c, -int64(max(n, 1)), true) }}),
			)
		}
		return errors.Join(errs...)
	})
}

// number is a number found in a line: its range and value parts.
type number struct {
	r      editor.Range
	neg    bool
	prefix string // "0x", "0X", "0b", "0B" or ""
	digits string
	upper  bool // hexadecimal digits in upper case
}

// findNumber returns the first number in the line containing from that
// ends after from, if it starts before limit.
func findNumber(t text.Text, from, limit int64) (number, bool) {
	ls := editor.LineStart(t, from)
	le := editor.LineEnd(t, from)
	b, err := t.Bytes(ls, le-ls)
	if err != nil {
		return number{}, false
	}
	at := int(from - ls)
	lim := int(min(limit, le) - ls)
	isDigit := func(c byte) bool { return '0' <= c && c <= '9' }
	isHex := func(c byte) bool { return isDigit(c) || 'a' <= c|0x20 && c|0x20 <= 'f' }
	for i := 0; i < len(b); {
		c := b[i]
		if !isDigit(c) {
			i++
			continue
		}
		start, end := i, i+1
		n := number{}
		if c == '0' && i+1 < len(b) {
			switch p := b[i+1] | 0x20; {
			case p == 'x' && i+2 < len(b) && isHex(b[i+2]):
				end = i + 2
				for end < len(b) && isHex(b[end]) {
					end++
				}
				n.prefix = string(b[i : i+2])
			case p == 'b' && i+2 < len(b) && (b[i+2] == '0' || b[i+2] == '1'):
				end = i + 2
				for end < len(b) && (b[end] == '0' || b[end] == '1') {
					end++
				}
				n.prefix = string(b[i : i+2])
			}
		}
		if n.prefix == "" {
			for end < len(b) && isDigit(b[end]) {
				end++
			}
			if start > 0 && b[start-1] == '-' {
				n.neg = true
				start--
			}
		}
		if end > at {
			if start >= lim {
				return number{}, false
			}
			n.r = editor.Range{Start: ls + int64(start), End: ls + int64(end)}
			digits := string(b[i:end])
			n.digits = strings.TrimPrefix(digits, n.prefix)
			n.upper = strings.ToUpper(n.digits) == n.digits && strings.ToLower(n.digits) != n.digits
			return n, true
		}
		i = end
	}
	return number{}, false
}

// add returns the number's text with delta added. Hexadecimal and binary
// numbers are unsigned: below zero they wrap around (at 64 bits, or more
// for longer numbers), as in vim. Leading zeros keep the width.
func (n number) add(delta *big.Int) string {
	base := 10
	switch strings.ToLower(n.prefix) {
	case "0x":
		base = 16
	case "0b":
		base = 2
	}
	v, _ := new(big.Int).SetString(n.digits, base)
	if n.neg {
		v.Neg(v)
	}
	v.Add(v, delta)
	neg := v.Sign() < 0
	if base != 10 && neg {
		// Unsigned: wrap around within the number's bits, at least 64.
		bits := max(len(n.digits)*map[int]int{16: 4, 2: 1}[base], 64)
		mod := new(big.Int).Lsh(big.NewInt(1), uint(bits))
		v.Mod(v, mod)
		neg = false
	}
	s := new(big.Int).Abs(v).Text(base)
	if n.upper {
		s = strings.ToUpper(s)
	}
	if len(n.digits) > 1 && n.digits[0] == '0' && len(s) < len(n.digits) {
		s = strings.Repeat("0", len(n.digits)-len(s)) + s
	}
	if neg {
		s = "-" + s
	}
	return n.prefix + s
}

// change is a number's new text.
type change struct {
	r      editor.Range
	ins    string
	cursor int64 // in the old text
}

// apply replaces the numbers and returns the cursors' new offsets.
func apply(c *editor.Context, cs []change) []int64 {
	changes := make([]editor.Change, len(cs))
	pos := make([]int64, len(cs))
	var shift int64
	for i, ch := range cs {
		changes[i] = editor.Change{Off: ch.r.Start, Del: ch.r.End - ch.r.Start, Ins: []byte(ch.ins)}
		pos[i] = ch.cursor + shift
		shift += int64(len(ch.ins)) - (ch.r.End - ch.r.Start)
	}
	c.Buffer().ReplaceMany(changes)
	return pos
}

// normal adds delta to the number at or after each cursor and puts the
// cursor on its last character.
func normal(c *editor.Context, delta int64) {
	t := c.Text()
	w := c.Window()
	var cs []change
	for _, s := range w.Selections() {
		n, ok := findNumber(t, s.Head, editor.LineEnd(t, s.Head))
		if !ok || len(cs) > 0 && n.r.Start < cs[len(cs)-1].r.End {
			continue
		}
		v := n.add(big.NewInt(delta))
		cs = append(cs, change{n.r, v, n.r.Start + int64(len(v)) - 1})
	}
	if len(cs) == 0 {
		c.Fail(nil)
		return
	}
	pos := apply(c, cs)
	sels := make([]editor.Selection, len(pos))
	for i, p := range pos {
		sels[i] = editor.Cursor(p)
	}
	w.SetSelections(sels, min(w.Primary(), len(sels)-1))
}

// visual adds delta to the first number in each line of the selections,
// starting at the selection on its first line; progressive adds it once
// more on every line (vim's g<C-a>).
func visual(c *editor.Context, delta int64, progressive bool) {
	w := c.Window()
	sels := w.Selections()
	primary := w.Primary()
	ranges := c.TakeSelections()
	t := c.Text()
	var cs []change
	step := int64(1)
	for _, r := range ranges {
		first, _ := t.LineOf(r.Start)
		last, _ := t.LineOf(max(r.End-1, r.Start))
		for l := first; l <= last; l++ {
			ls, err := t.LineStart(l)
			if err != nil {
				break
			}
			le := editor.LineEnd(t, ls)
			n, ok := findNumber(t, max(ls, r.Start), min(le, max(r.End, r.Start+1)))
			if !ok || len(cs) > 0 && n.r.Start < cs[len(cs)-1].r.End {
				continue
			}
			d := delta
			if progressive {
				d *= step
				step++
			}
			cs = append(cs, change{n.r, n.add(big.NewInt(d)), n.r.Start})
		}
	}
	if len(cs) == 0 {
		c.Fail(nil)
		return
	}
	apply(c, cs)
	// Cursors return to the selection starts.
	for i := range sels {
		sels[i] = editor.Cursor(min(sels[i].Start(), c.Text().Size()))
	}
	w.SetSelections(sels, primary)
}
