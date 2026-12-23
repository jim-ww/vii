package editor

import (
	"bytes"
	"strings"
	"unicode"

	"github.com/jim-ww/vii/text"
)

// Small editing commands: replace, case changes, joining and indenting.

// motionLines covers count lines from the cursor; with an operator it
// makes the operator linewise (Y, S).
var motionLines = &Motion{Name: "lines", Linewise: true, Fn: func(c *Context, p Pos, n int) (Pos, bool) {
	if n <= 1 {
		return p, true
	}
	q, ok := vertical(c.Text(), p, n-1, c.Buffer().TabWidth())
	return Pos{q.Off, -1}, ok
}}

// lineSpans returns the start offsets of the lines covered by ranges,
// each line once.
func lineSpans(t text.Text, ranges []Range) []int64 {
	var starts []int64
	for _, r := range ranges {
		end := r.End
		if end > r.Start {
			end-- // a linewise range ends after its last line break
		}
		first, err := t.LineOf(r.Start)
		if err != nil {
			continue
		}
		last, err := t.LineOf(end)
		if err != nil {
			continue
		}
		// A linewise range at the end of the text starts with the break
		// before its lines.
		if b := byteAt(t, r.Start); (b == '\n' || b == '\r') && r.End == t.Size() && first < last {
			first++
		}
		for l := first; l <= last; l++ {
			s, err := t.LineStart(l)
			if err != nil {
				break
			}
			if n := len(starts); n == 0 || starts[n-1] < s {
				starts = append(starts, s)
			}
		}
	}
	return starts
}

// shift indents (or outdents) the lines covered by ranges by one
// Editor.Indent unit. Empty lines are not indented.
func shift(c *Context, ranges []Range, outdent bool) {
	t := c.Text()
	unit := []byte(c.e.Indent)
	if c.Buffer().Indent != "" {
		unit = []byte(c.Buffer().Indent)
	}
	var edits []edit
	for _, ls := range lineSpans(t, ranges) {
		if outdent {
			n := outdentLen(t, ls, unit)
			edits = append(edits, edit{R: Range{ls, ls + n}, Cursor: ls})
		} else if !isBlankLine(t, ls) {
			edits = append(edits, edit{R: Range{ls, ls}, Ins: unit, Cursor: ls})
		}
	}
	if len(edits) == 0 {
		return
	}
	applyEdits(c, edits)
	// The cursor goes to the first non-blank of the first line.
	first := c.Window().Selections()[0].Head
	c.Window().SetSelections([]Selection{Cursor(firstNonBlank(c.Text(), first))}, 0)
}

// outdentLen returns how many leading bytes of the line make up one
// indent unit: a tab, or up to the unit's width in spaces.
func outdentLen(t text.Text, ls int64, unit []byte) int64 {
	width := TabWidth
	if len(unit) > 0 && unit[0] == ' ' {
		width = len(unit)
	}
	if byteAt(t, ls) == '\t' {
		return 1
	}
	n := int64(0)
	for n < int64(width) && byteAt(t, ls+n) == ' ' {
		n++
	}
	if byteAt(t, ls+n) == '\t' && n < int64(width) {
		n++
	}
	return n
}

// caseOperator replaces each range with f applied to its text.
func caseOperator(name string, f func(string) string) *Operator {
	return &Operator{Name: name, Fn: func(c *Context, ranges []Range, _ bool) {
		t := c.Text()
		edits := make([]edit, len(ranges))
		for i, r := range ranges {
			b, err := t.Bytes(r.Start, r.End-r.Start)
			if err != nil {
				c.Message("%v", err)
				return
			}
			edits[i] = edit{R: r, Ins: []byte(f(string(b))), Cursor: r.Start}
		}
		applyEdits(c, edits)
	}}
}

func toggleCase(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsUpper(r) {
			return unicode.ToLower(r)
		}
		return unicode.ToUpper(r)
	}, s)
}

var (
	OpIndent     = &Operator{Name: "indent", Fn: func(c *Context, r []Range, _ bool) { shift(c, r, false) }}
	OpOutdent    = &Operator{Name: "outdent", Fn: func(c *Context, r []Range, _ bool) { shift(c, r, true) }}
	OpUpper      = caseOperator("upper", strings.ToUpper)
	OpLower      = caseOperator("lower", strings.ToLower)
	OpToggleCase = caseOperator("toggle-case", toggleCase)

	// ActionReplace replaces count characters with the typed one.
	ActionReplace = &Action{Name: "replace", Arg: true, Fn: func(c *Context, n int) {
		ch := []byte(string(c.Arg()))
		eachSelection(c, func(t text.Text, _ int, s Selection) edit {
			end, k := s.Head, 0
			for ; k < max(n, 1) && end < lineEnd(t, s.Head); k++ {
				end = nextCluster(t, end)
			}
			if k < max(n, 1) {
				return edit{R: Range{s.Head, s.Head}, Cursor: s.Head} // not enough characters
			}
			ins := bytes.Repeat(ch, k)
			return edit{R: Range{s.Head, end}, Ins: ins, Cursor: s.Head + int64(len(ins)-len(ch))}
		})
	}}

	// ActionToggleCase toggles the case of count characters and moves
	// past them.
	ActionToggleCase = action("toggle-case-char", func(c *Context, n int) {
		eachSelection(c, func(t text.Text, _ int, s Selection) edit {
			end := s.Head
			for k := 0; k < max(n, 1) && end < lineEnd(t, s.Head); k++ {
				end = nextCluster(t, end)
			}
			b, _ := t.Bytes(s.Head, end-s.Head)
			ins := []byte(toggleCase(string(b)))
			return edit{R: Range{s.Head, end}, Ins: ins, Cursor: s.Head + int64(len(ins))}
		})
	})

	// ActionJoin joins count lines (at least two) as vim's J: the joined
	// lines lose their indentation and are separated by one space, unless
	// the line already ends with a blank or the next starts with ")".
	ActionJoin = action("join", func(c *Context, n int) { join(c, n, true) })
	// ActionJoinRaw joins lines as they are (vim's gJ).
	ActionJoinRaw = action("join-raw", func(c *Context, n int) { join(c, n, false) })

	ActionSubstitute     = action("substitute", func(c *Context, _ int) { c.Operate(OpChange, MotionRight) })
	ActionSubstituteLine = action("substitute-line", func(c *Context, _ int) { c.Operate(OpChange, motionLines) })
)

func join(c *Context, n int, spaces bool) {
	joins := max(n-1, 1)
	var edits []edit
	var last []int // per cursor: index of its last join
	t := c.Text()
	for _, s := range c.Window().Selections() {
		pos := s.Head
		if len(edits) > 0 {
			last = append(last, len(edits)-1)
		}
		// As vim: a space goes in unless the joined text is still empty,
		// the line before ends in a blank, or the next starts with ")".
		// An empty line before counts as not ending in a blank (3J on
		// "a", "", "b" gives "a b").
		segStart := lineStart(t, pos)
		joined := false // the joined text isn't empty
		for range joins {
			end := lineEnd(t, pos)
			if end >= t.Size() {
				break
			}
			next := nextCluster(t, end)
			if next >= t.Size() {
				break // the final line break ends the last line; nothing follows
			}
			if n := len(edits); n > 0 && edits[n-1].R.End > end {
				break // overlaps the previous cursor's joins
			}
			stop := next
			var ins []byte
			if spaces {
				for isBlank(byteAt(t, stop)) {
					stop++
				}
				lastByte := 0
				if end > segStart {
					lastByte, joined = byteAt(t, end-1), true
				}
				if b := byteAt(t, stop); joined && !isBlank(lastByte) && b != ')' && b != '\n' && b != '\r' && b != -1 {
					ins = []byte(" ")
				}
			}
			edits = append(edits, edit{R: Range{end, stop}, Ins: ins, Cursor: end})
			pos, segStart = next, stop
		}
	}
	if len(edits) == 0 {
		return
	}
	last = append(last, len(edits)-1)
	pos := applyEdits(c, edits)
	var sels []Selection
	for _, i := range last {
		sels = append(sels, Cursor(pos[i]))
	}
	c.Window().SetSelections(sels, 0)
}
