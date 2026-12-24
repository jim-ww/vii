package editor

import (
	"github.com/jim-ww/vii/text"
)

// More vim motions: | gm gM go N% [[ ]] [] ][ [( [{ ]) ]} [m ]m [M ]M, and
// horizontal scrolling (zh zl zs ze zH zL).

// percentLine returns the first non-blank of the line n percent into
// the text (N%).
func percentLine(t text.Text, n int) int64 {
	lines := lastLine(t) + 1
	line := min((int64(n)*lines+99)/100, lines) - 1
	start, err := t.LineStart(max(line, 0))
	if err != nil {
		return 0
	}
	return firstNonBlank(t, start)
}

// sectionStart reports whether the line at ls starts a section: '{' in
// its first column, as vim; also a line starting in the first column and
// ending in '{' (a Go or C function), so [[ finds functions.
func sectionStart(t text.Text, ls int64, open byte) bool {
	c := byteAt(t, ls)
	if c == int(open) || c == '\f' {
		return true
	}
	if open != '{' || c == ' ' || c == '\t' || c == '\n' || c == '\r' || c < 0 {
		return false
	}
	le := lineEnd(t, ls)
	for p := le - 1; p > ls; p-- {
		switch byteAt(t, p) {
		case ' ', '\t', '\r':
			continue
		case '{':
			return true
		}
		break
	}
	return false
}

// sectionMotion moves to the count'th line starting a section with open
// ('{' for [[ and ]], '}' for [] and ][), or the text's start or end.
func sectionMotion(name string, forward bool, open byte) *Motion {
	return &Motion{Name: name, Jump: true, Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		t := c.Text()
		line, err := t.LineOf(p.Off)
		if err != nil {
			return p, false
		}
		for range max(n, 1) {
			for {
				if forward {
					line++
					if !lineExists(t, line) {
						return Pos{lineStart(t, t.Size()), -1}, lineStart(t, t.Size()) != lineStart(t, p.Off)
					}
				} else {
					line--
					if line < 0 {
						return Pos{0, -1}, p.Off > 0
					}
				}
				ls, _ := t.LineStart(line)
				if sectionStart(t, ls, open) {
					break
				}
			}
		}
		ls, _ := t.LineStart(line)
		return Pos{ls, -1}, true
	}}
}

// maxUnmatched bounds how far [( and friends look.
const maxUnmatched = 1 << 20

// unmatchedMotion moves to the count'th enclosing open bracket before
// the cursor ([( [{) or closing one after it (]) ]}).
func unmatchedMotion(name string, open, close byte, forward bool) *Motion {
	return &Motion{Name: name, Jump: true, Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		t := c.Text()
		off := p.Off
		for range max(n, 1) {
			depth := 0
			found := false
			if forward {
				for q := off + 1; q < min(t.Size(), p.Off+maxUnmatched); q++ {
					switch byte(byteAt(t, q)) {
					case open:
						depth++
					case close:
						if depth == 0 {
							off, found = q, true
						}
						depth--
					}
					if found {
						break
					}
				}
			} else {
				for q := off - 1; q >= max(0, p.Off-maxUnmatched); q-- {
					switch byte(byteAt(t, q)) {
					case close:
						depth++
					case open:
						if depth == 0 {
							off, found = q, true
						}
						depth--
					}
					if found {
						break
					}
				}
			}
			if !found {
				break
			}
		}
		return Pos{off, -1}, off != p.Off
	}}
}

// unmatchedBrace returns the unmatched brace c ('{' backward, '}'
// forward) from off, not counting the byte at off, within lim bytes of
// from.
func unmatchedBrace(t text.Text, off, from int64, c byte) (int64, bool) {
	depth := 0
	if c == '}' {
		for q := off + 1; q < min(t.Size(), from+maxUnmatched); q++ {
			switch byte(byteAt(t, q)) {
			case '{':
				depth++
			case '}':
				if depth == 0 {
					return q, true
				}
				depth--
			}
		}
		return 0, false
	}
	for q := off - 1; q >= max(0, from-maxUnmatched); q-- {
		switch byte(byteAt(t, q)) {
		case '}':
			depth++
		case '{':
			if depth == 0 {
				return q, true
			}
			depth--
		}
	}
	return 0, false
}

// methodMotion moves to the count'th start (start) or end of a method
// before or after the cursor: braces one level inside the outermost
// block, as vim's [m ]m [M ]M for Java-like code.
func methodMotion(name string, forward, start bool) *Motion {
	return &Motion{Name: name, Jump: true, Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		t := c.Text()
		findc := byte('{')
		if forward {
			findc = '}'
		}
		// The outermost enclosing brace, and the one just inside it.
		outer, inner := int64(-1), int64(-1)
		for cur := p.Off; ; {
			q, ok := unmatchedBrace(t, cur, p.Off, findc)
			if !ok {
				break
			}
			inner, outer, cur = outer, q, q
		}
		norm := (findc == '{') == start
		n = max(n, 1)
		pos, cur := int64(-1), p.Off
		if inner >= 0 {
			pos, cur = inner, inner
			if norm {
				n--
			}
		}
		for ; n > 0; n-- {
			for {
				if forward {
					cur++
				} else {
					cur--
				}
				if cur < 0 || cur >= t.Size() || cur < p.Off-maxUnmatched || cur > p.Off+maxUnmatched {
					n = 0
					break
				}
				ch := byte(byteAt(t, cur))
				if ch != '{' && ch != '}' {
					continue
				}
				switch {
				case ch == findc && norm || n == 1 && !norm:
					outer, pos, n = cur, cur, 0
				case outer < 0:
					outer, pos = cur, cur
				default:
					q, ok := unmatchedBrace(t, cur, p.Off, findc)
					if !ok {
						pos, n = -1, 0
					} else {
						cur, pos = q, q
					}
				}
				break
			}
		}
		if pos < 0 {
			return p, false
		}
		return Pos{pos, -1}, pos != p.Off
	}}
}

// hscroll scrolls an unwrapped window by cols columns (negative: left),
// or puts the cursor's column at its left (at 0) or right (at 1) edge,
// moving the cursor onto the screen if it would leave it.
func hscroll(name string, by func(w *Window, n int) int, edge int) *Action {
	return &Action{Name: name, NoRepeat: true, Fn: func(c *Context, n int) {
		e, w := c.e, c.Window()
		if e.Wrap || w.textW <= 0 {
			return
		}
		t := c.Text()
		tw := c.Buffer().TabWidth()
		head := w.Selections()[w.primary].Head
		col := column(t, head, tw)
		switch edge {
		case 0:
			w.left = col
		case 1:
			w.left = max(col-w.textW+1, 0)
		default:
			w.left = max(w.left+by(w, max(n, 1)), 0)
		}
		ls := lineStart(t, head)
		var to int64 = -1
		switch {
		case col < w.left:
			to = atColumn(t, ls, w.left, tw)
		case col >= w.left+w.textW:
			to = atColumn(t, ls, w.left+w.textW-1, tw)
		}
		if to >= 0 {
			w.SetSelections([]Selection{Cursor(normalPos(t, to))}, 0)
		}
	}}
}

var (
	// MotionColumn goes to screen column count (|).
	MotionColumn = &Motion{Name: "column", Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		t := c.Text()
		col := max(n, 1) - 1
		return Pos{atColumn(t, lineStart(t, p.Off), col, c.Buffer().TabWidth()), col}, true
	}}
	// MotionMiddleScreen goes to the middle of the window's width (gm);
	// MotionMiddleLine to the middle of the line's text, or count
	// percent of it (gM).
	MotionMiddleScreen = &Motion{Name: "middle-screen", Fn: func(c *Context, p Pos, _ int) (Pos, bool) {
		t := c.Text()
		return Pos{atColumn(t, lineStart(t, p.Off), c.Window().textW/2, c.Buffer().TabWidth()), -1}, true
	}}
	MotionMiddleLine = &Motion{Name: "middle-line", Fn: func(c *Context, p Pos, _ int) (Pos, bool) {
		t := c.Text()
		tw := c.Buffer().TabWidth()
		ls := lineStart(t, p.Off)
		pct := 50
		if c.Count > 0 {
			pct = min(c.Count, 100)
		}
		col := column(t, lineEnd(t, ls), tw) * pct / 100
		return Pos{normalPos(t, atColumn(t, ls, col, tw)), -1}, true
	}}
	// MotionByte goes to byte count of the text, from 1 (go).
	MotionByte = &Motion{Name: "byte", Jump: true, Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		t := c.Text()
		return Pos{normalPos(t, charStart(t, min(int64(max(n, 1)-1), t.Size()))), -1}, true
	}}
	// MotionPercent goes to the line count percent into the text (N%),
	// or, without a count, to the matching bracket (%).
	MotionPercent = &Motion{Name: "percent", Inclusive: true, Jump: true, Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		if c.Count == 0 && c.e.opCount == 0 {
			return MotionMatchBracket.Fn(c, p, n)
		}
		return Pos{percentLine(c.Text(), min(n, 100)), -1}, true
	}}

	MotionSectionBackward     = sectionMotion("section-backward", false, '{')
	MotionSectionForward      = sectionMotion("section-forward", true, '{')
	MotionSectionEndBackward  = sectionMotion("section-end-backward", false, '}')
	MotionSectionEndForward   = sectionMotion("section-end-forward", true, '}')
	MotionUnmatchedParen      = unmatchedMotion("unmatched-paren", '(', ')', false)
	MotionUnmatchedBrace      = unmatchedMotion("unmatched-brace", '{', '}', false)
	MotionUnmatchedParenEnd   = unmatchedMotion("unmatched-paren-end", '(', ')', true)
	MotionUnmatchedBraceEnd   = unmatchedMotion("unmatched-brace-end", '{', '}', true)
	MotionMethodStartBackward = methodMotion("method-start-backward", false, true)
	MotionMethodStartForward  = methodMotion("method-start-forward", true, true)
	MotionMethodEndBackward   = methodMotion("method-end-backward", false, false)
	MotionMethodEndForward    = methodMotion("method-end-forward", true, false)

	ActionScrollRight       = hscroll("scroll-right", func(_ *Window, n int) int { return n }, -1)
	ActionScrollLeft        = hscroll("scroll-left", func(_ *Window, n int) int { return -n }, -1)
	ActionScrollHalfRight   = hscroll("scroll-half-right", func(w *Window, _ int) int { return w.textW / 2 }, -1)
	ActionScrollHalfLeft    = hscroll("scroll-half-left", func(w *Window, _ int) int { return -w.textW / 2 }, -1)
	ActionScrollCursorLeft  = hscroll("scroll-cursor-left", nil, 0)
	ActionScrollCursorRight = hscroll("scroll-cursor-right", nil, 1)
)

func installMotions2(e *Editor, must func(error)) {
	for keys, m := range map[string]*Motion{
		"|": MotionColumn, "gm": MotionMiddleScreen, "gM": MotionMiddleLine, "go": MotionByte,
		"[[": MotionSectionBackward, "]]": MotionSectionForward, "[]": MotionSectionEndBackward, "][": MotionSectionEndForward,
		"[(": MotionUnmatchedParen, "[{": MotionUnmatchedBrace, "])": MotionUnmatchedParenEnd, "]}": MotionUnmatchedBraceEnd,
		"[m": MotionMethodStartBackward, "]m": MotionMethodStartForward, "[M": MotionMethodEndBackward, "]M": MotionMethodEndForward,
	} {
		must(e.Motion(keys, m))
	}
	for _, m := range []*Mode{e.Normal, e.Visual, e.VisualLine} {
		for keys, a := range map[string]*Action{
			"zl": ActionScrollRight, "zh": ActionScrollLeft, "zL": ActionScrollHalfRight, "zH": ActionScrollHalfLeft,
			"zs": ActionScrollCursorLeft, "ze": ActionScrollCursorRight,
		} {
			must(m.Keys.Bind(keys, a))
		}
	}
}

// charStart returns the start of the character holding byte off.
func charStart(t text.Text, off int64) int64 {
	for k := 0; k < 3 && off > 0 && off < t.Size() && byteAt(t, off)&0xC0 == 0x80; k++ {
		off--
	}
	if off < t.Size() {
		off = clusterStart(t, off)
	}
	return off
}
