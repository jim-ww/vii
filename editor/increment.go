package editor

import (
	"math/big"
	"strings"

	"github.com/jim-ww/vii/text"
)

// Incrementing and decrementing numbers (vim's <C-a> and <C-x>): decimal
// with an optional minus sign, hexadecimal (0x) and binary (0b), as with
// neovim's default nrformats.

// number is a number found in a line: its range and value parts.
type number struct {
	r      Range
	neg    bool
	prefix string // "0x", "0X", "0b", "0B" or ""
	digits string
	upper  bool // hexadecimal digits in upper case
}

// findNumber returns the first number in the line containing from that
// ends after from, if it starts before limit.
func findNumber(t text.Text, from, limit int64) (number, bool) {
	ls := lineStart(t, from)
	le := lineEnd(t, from)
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
			n.r = Range{ls + int64(start), ls + int64(end)}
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

// increment adds delta times count to the number at or after each cursor
// and puts the cursor on its last character.
func increment(c *Context, delta int64) {
	t := c.Text()
	sels := c.Window().Selections()
	var edits []edit
	for _, s := range sels {
		n, ok := findNumber(t, s.Head, lineEnd(t, s.Head))
		if !ok || len(edits) > 0 && n.r.Start < edits[len(edits)-1].R.End {
			continue
		}
		v := n.add(big.NewInt(delta))
		edits = append(edits, edit{R: n.r, Ins: []byte(v), Cursor: n.r.Start + int64(len(v)) - 1})
	}
	if len(edits) == 0 {
		c.e.failed = true
		return
	}
	applyEdits(c, edits)
}

// incrementVisual adds delta to the first number in each line of the
// selections, starting at the selection on its first line; progressive
// adds it once more on every line (vim's g<C-a>).
func incrementVisual(c *Context, delta int64, progressive bool) {
	e := c.e
	ranges, linewise := e.selectionRanges()
	e.leaveVisual()
	t := c.Text()
	var edits []edit
	step := int64(1)
	for _, r := range ranges {
		for ls := lineStart(t, r.Start); ls < max(r.End, r.Start+1) && ls <= t.Size(); {
			from := max(ls, r.Start)
			if linewise {
				from = ls
			}
			le := lineEnd(t, ls)
			if n, ok := findNumber(t, from, min(le, r.End)); ok && (len(edits) == 0 || n.r.Start >= edits[len(edits)-1].R.End) {
				d := delta
				if progressive {
					d *= step
					step++
				}
				edits = append(edits, edit{R: n.r, Ins: []byte(n.add(big.NewInt(d))), Cursor: n.r.Start})
			}
			next := nextCluster(t, le)
			if next <= ls || le >= t.Size() {
				break
			}
			ls = next
		}
	}
	if len(edits) == 0 {
		c.e.failed = true
		return
	}
	sels := c.Window().Selections()
	applyEdits(c, edits)
	// Cursors return to the selection starts.
	c.Window().SetSelections(sels, c.Window().Primary())
}

var (
	// ActionIncrement and ActionDecrement add and subtract the count
	// to the number at or after the cursor (<C-a>, <C-x>).
	ActionIncrement = action("increment", func(c *Context, n int) { increment(c, int64(max(n, 1))) })
	ActionDecrement = action("decrement", func(c *Context, n int) { increment(c, -int64(max(n, 1))) })
	// ActionVisualIncrement and ActionVisualDecrement change the first
	// number in each selected line (visual <C-a>; vim's visual <C-x> is
	// unbound, as it skips a match); the progressive ones add 1, 2, 3…
	// times the count (g<C-a>, g<C-x>).
	ActionVisualIncrement = action("visual-increment", func(c *Context, n int) {
		incrementVisual(c, int64(max(n, 1)), false)
	})
	ActionVisualDecrement = action("visual-decrement", func(c *Context, n int) {
		incrementVisual(c, -int64(max(n, 1)), false)
	})
	ActionVisualIncrementProgressive = action("visual-increment-progressive", func(c *Context, n int) {
		incrementVisual(c, int64(max(n, 1)), true)
	})
	ActionVisualDecrementProgressive = action("visual-decrement-progressive", func(c *Context, n int) {
		incrementVisual(c, -int64(max(n, 1)), true)
	})
)

func installIncrement(e *Editor, must func(error)) {
	must(e.Normal.Keys.Bind("<C-a>", ActionIncrement))
	must(e.Normal.Keys.Bind("<C-x>", ActionDecrement))
	// Visual <C-x> skips a match (multiple selections, as in vis);
	// g<C-x> decrements.
	for _, m := range []*Mode{e.Visual, e.VisualLine} {
		must(m.Keys.Bind("<C-a>", ActionVisualIncrement))
		must(m.Keys.Bind("g<C-a>", ActionVisualIncrementProgressive))
		must(m.Keys.Bind("g<C-x>", ActionVisualDecrementProgressive))
	}
}
