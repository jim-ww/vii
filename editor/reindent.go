package editor

import (
	"strings"
)

// Reindenting lines (the = operator). A language computes indentation
// with its Reindenter; languages without one aren't reindented.

// Reindenter computes the indentation of lines. before holds the lines
// above them, nearest last (the editor passes a few hundred at most);
// lines are returned with their indentation replaced, unit being one
// level.
type Reindenter interface {
	Reindent(before, lines []string, unit string, tabWidth int) []string
}

// BraceIndent indents by nesting of (), [] and {}: a line is one level
// deeper than the brackets open before it, less those closed at its
// start. Strings, and comments starting with Comment, are skipped;
// lines starting with a Dedent prefix (Go's "case ") go one level out.
type BraceIndent struct {
	Comment string
	Dedent  []string
}

// Reindent implements Reindenter.
func (bi BraceIndent) Reindent(before, lines []string, unit string, tabWidth int) []string {
	unitW := max(strWidth(unit, 0, tabWidth), 1)
	// The depth after the nearest line with text above.
	depth := 0
	for i := len(before) - 1; i >= 0; i-- {
		body := strings.TrimLeft(before[i], " \t")
		if body == "" {
			continue
		}
		indent := before[i][:len(before[i])-len(body)]
		lead, opens, closes := bi.count(body)
		depth = (strWidth(indent, 0, tabWidth)+unitW-1)/unitW + lead + bi.dedented(body) + opens - closes
		break
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		body := strings.TrimLeft(l, " \t")
		if body == "" {
			out[i] = ""
			continue
		}
		lead, opens, closes := bi.count(body)
		level := max(depth-lead-bi.dedented(body), 0)
		out[i] = strings.Repeat(unit, level) + body
		depth = max(depth+opens-closes, 0)
	}
	return out
}

// dedented is 1 if the line starts with a Dedent prefix.
func (bi BraceIndent) dedented(body string) int {
	for _, p := range bi.Dedent {
		if strings.HasPrefix(body, p) {
			return 1
		}
	}
	return 0
}

// count returns the closing brackets at the start of body, and all the
// opening and closing ones outside strings and comments.
func (bi BraceIndent) count(body string) (lead, opens, closes int) {
	leading := true
	var quote byte
	for i := 0; i < len(body); i++ {
		c := body[i]
		if quote != 0 {
			switch {
			case c == '\\':
				i++
			case c == quote:
				quote = 0
			}
			continue
		}
		if bi.Comment != "" && strings.HasPrefix(body[i:], bi.Comment) {
			break
		}
		if strings.HasPrefix(body[i:], "/*") {
			if end := strings.Index(body[i+2:], "*/"); end >= 0 {
				i += end + 3
				continue
			}
			break
		}
		switch c {
		case '"', '\'', '`':
			quote = c
		case '(', '[', '{':
			opens++
		case ')', ']', '}':
			closes++
			if leading {
				lead++
			}
			continue
		case ' ', '\t':
			continue
		}
		leading = false
	}
	return lead, opens, closes
}

// maxReindentContext is how many lines above a range = reads.
const maxReindentContext = 200

// OpReindent reindents the lines of its ranges with their language's
// Reindenter (=).
var OpReindent = &Operator{Name: "reindent", Fn: func(c *Context, ranges []Range, _ bool) {
	b := c.Buffer()
	l := b.Language()
	if l == nil || l.Reindent == nil {
		c.Message("no indentation rules for this file")
		c.e.failed = true
		return
	}
	unit := b.Indent
	if unit == "" {
		unit = c.e.Indent
	}
	t := b.Text()
	var edits []edit
	for _, r := range ranges {
		start := lineStart(t, r.Start)
		end := lineEnd(t, max(r.End-1, r.Start))
		if len(edits) > 0 && start < edits[len(edits)-1].R.End {
			continue
		}
		first, _ := t.LineOf(start)
		ctxStart := lineStartOf(t, max(first-maxReindentContext, 0))
		var before []string
		if ctxStart < start {
			ctx, err := t.Bytes(ctxStart, start-ctxStart)
			if err != nil {
				c.Message("%v", err)
				return
			}
			before = splitLines(string(ctx))
			if n := len(before); n > 0 && before[n-1] == "" {
				before = before[:n-1]
			}
		}
		src, err := t.Bytes(start, end-start)
		if err != nil {
			c.Message("%v", err)
			return
		}
		brk := string(lineBreak(t, lineEnd(t, start)))
		out := strings.Join(l.Reindent.Reindent(before, splitLines(string(src)), unit, b.TabWidth()), brk)
		edits = append(edits, edit{R: Range{start, end}, Ins: []byte(out), Cursor: start})
	}
	if len(edits) == 0 {
		return
	}
	starts := applyEdits(c, edits)
	t = b.Text()
	sels := make([]Selection, len(starts))
	for i, p := range starts {
		sels[i] = Cursor(firstNonBlank(t, p))
	}
	c.Window().SetSelections(sels, min(c.Window().Primary(), len(sels)-1))
}}

// splitLines splits s at line breaks (\n or \r\n).
func splitLines(s string) []string {
	return strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
}
