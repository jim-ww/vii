package editor

import (
	"strings"

	"github.com/rivo/uniseg"
)

// Formatting text to a width: the gq and gw operators, and breaking
// lines while typing past Editor.TextWidth.

// defaultFormatWidth is the width gq formats to without a text width,
// as in vim.
const defaultFormatWidth = 79

// textWidthOf returns the width lines of b are kept to: its own
// (SetTextWidth), else the editor's TextWidth, else its language's, or 0.
func (e *Editor) textWidthOf(b *Buffer) int {
	if b.textWidth > 0 {
		return b.textWidth
	}
	if e.TextWidth > 0 {
		return e.TextWidth
	}
	if l := b.Language(); l != nil {
		return l.TextWidth
	}
	return 0
}

// SetTextWidth sets the width b's lines are kept to, over the editor's
// and its language's (.editorconfig's max_line_length); 0 returns to
// those.
func (b *Buffer) SetTextWidth(n int) { b.textWidth = max(n, 0) }

// strWidth is the display width of s starting at column col, with tabs
// tw wide.
func strWidth(s string, col, tw int) int {
	w := col
	for s != "" {
		var cluster string
		cluster, s, _, _ = uniseg.FirstGraphemeClusterInString(s, -1)
		if cluster == "\t" {
			w += tw - w%tw
			continue
		}
		w += uniseg.StringWidth(cluster)
	}
	return w - col
}

// leaderOf splits a line into its leader (indentation, and a line
// comment prefix with the blanks after it) and the rest.
func leaderOf(line, comment string) (leader, rest string) {
	i := len(line) - len(strings.TrimLeft(line, " \t"))
	if comment != "" && strings.HasPrefix(line[i:], comment) {
		j := i + len(comment)
		j += len(line[j:]) - len(strings.TrimLeft(line[j:], " \t"))
		return line[:j], line[j:]
	}
	return line[:i], line[i:]
}

// isComment reports whether a line's leader holds the comment prefix.
func isComment(leader, comment string) bool {
	return comment != "" && strings.Contains(leader, comment)
}

// formatLines refills paragraphs of lines to width: lines with words
// and the same kind of leader (comment or not) form a paragraph, refilled
// with its first line's leader; lines without words separate them.
func formatLines(lines []string, width, tw int, comment string) []string {
	var out []string
	for i := 0; i < len(lines); {
		leader, rest := leaderOf(lines[i], comment)
		if strings.TrimSpace(rest) == "" {
			out = append(out, lines[i])
			i++
			continue
		}
		commented := isComment(leader, comment)
		if commented && !strings.HasSuffix(leader, " ") && !strings.HasSuffix(leader, "\t") {
			leader += " "
		}
		var words []string
		j := i
		for ; j < len(lines); j++ {
			l, r := leaderOf(lines[j], comment)
			if strings.TrimSpace(r) == "" || isComment(l, comment) != commented {
				break
			}
			words = append(words, strings.Fields(r)...)
		}
		lw := strWidth(leader, 0, tw)
		cur, curW := leader, lw
		for k, w := range words {
			ww := strWidth(w, 0, tw)
			if k > 0 && curW > lw && curW+1+ww > width {
				out = append(out, cur)
				cur, curW = leader, lw
			}
			if curW > lw {
				cur += " "
				curW++
			}
			cur += w
			curW += ww
		}
		out = append(out, cur)
		i = j
	}
	return out
}

// formatOperator refills the lines of its ranges to the text width
// (79 without one). keep leaves the cursors on the same text (gw);
// otherwise they go to the last formatted line (gq).
func formatOperator(name string, keep bool) *Operator {
	return &Operator{Name: name, Fn: func(c *Context, ranges []Range, _ bool) {
		b := c.Buffer()
		width := c.e.textWidthOf(b)
		if width <= 0 {
			width = defaultFormatWidth
		}
		comment := ""
		if l := b.Language(); l != nil {
			comment = l.Comment
		}
		w := c.Window()
		t := b.Text()
		var edits []edit
		var lasts []int64 // per edit: where its last line starts in its text
		for _, r := range ranges {
			start := lineStart(t, r.Start)
			end := lineEnd(t, max(r.End-1, r.Start))
			if len(edits) > 0 && start < edits[len(edits)-1].R.End {
				continue
			}
			src, err := t.Bytes(start, end-start)
			if err != nil {
				c.Message("%v", err)
				return
			}
			brk := string(lineBreak(t, lineEnd(t, start)))
			lines := strings.Split(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n")
			out := strings.Join(formatLines(lines, width, b.TabWidth(), comment), brk)
			last := 0
			if i := strings.LastIndex(out, brk); i >= 0 {
				last = i + len(brk)
			}
			edits = append(edits, edit{R: Range{start, end}, Ins: []byte(out), Cursor: start})
			lasts = append(lasts, int64(last))
		}
		if len(edits) == 0 {
			return
		}
		// gw: each cursor in an edited range keeps its place among the
		// range's non-blank characters.
		type place struct {
			edit int
			n    int
		}
		sels := w.Selections()
		places := make([]place, len(sels))
		for i, s := range sels {
			places[i] = place{-1, 0}
			for k, ed := range edits {
				if s.Head >= ed.R.Start && s.Head <= ed.R.End {
					src, _ := t.Bytes(ed.R.Start, s.Head-ed.R.Start)
					places[i] = place{k, nonBlanks(src)}
				}
			}
		}
		starts := applyEdits(c, edits)
		t = b.Text()
		if !keep {
			out := make([]Selection, len(starts))
			for k, p := range starts {
				out[k] = Cursor(firstNonBlank(t, p+lasts[k]))
			}
			w.SetSelections(out, min(w.Primary(), len(out)-1))
			return
		}
		out := make([]Selection, len(sels))
		for i, s := range sels {
			p := places[i]
			if p.edit < 0 {
				out[i] = s // outside the ranges: moved by the edits before it
				var shift int64
				for _, ed := range edits {
					if ed.R.End <= s.Head {
						shift += int64(len(ed.Ins)) - (ed.R.End - ed.R.Start)
					}
				}
				out[i] = Cursor(s.Head + shift)
				continue
			}
			ed := edits[p.edit]
			off := starts[p.edit]
			end := off + int64(len(ed.Ins))
			for n := 0; off < end; off++ {
				if c := byteAt(t, off); c != ' ' && c != '\t' && c != '\n' && c != '\r' {
					if n == p.n {
						break
					}
					n++
				}
			}
			out[i] = Cursor(off)
		}
		w.SetSelections(out, w.Primary())
	}}
}

// nonBlanks counts the bytes of b that are not blanks or line breaks.
func nonBlanks(b []byte) int {
	n := 0
	for _, c := range b {
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			n++
		}
	}
	return n
}

var (
	// OpFormat refills lines to the text width, leaving the cursor on
	// the last line (gq); OpFormatKeep leaves it where it was (gw).
	OpFormat     = formatOperator("format-text", false)
	OpFormatKeep = formatOperator("format-text-keep", true)
)

// autoWrap breaks the lines of cursors typed past the text width at
// their last blank before it, continuing a line comment, as vim does
// with textwidth.
func (e *Editor) autoWrap(c *Context) {
	b := c.Buffer()
	width := e.textWidthOf(b)
	if width <= 0 {
		return
	}
	comment := ""
	if l := b.Language(); l != nil {
		comment = l.Comment
	}
	t := b.Text()
	tw := b.TabWidth()
	var edits []edit
	for _, s := range c.Window().Selections() {
		ls := lineStart(t, s.Head)
		edits = append(edits, edit{R: Range{s.Head, s.Head}, Cursor: s.Head})
		if column(t, s.Head, tw) <= width {
			continue
		}
		before, err := t.Bytes(ls, s.Head-ls)
		if err != nil {
			continue
		}
		line := string(before)
		leader, rest := leaderOf(line, comment)
		// The last blank run starting at or before the width, after
		// some text.
		brk := -1
		for i := len(leader); i < len(line); i++ {
			if (line[i] == ' ' || line[i] == '\t') && i > len(leader) && line[i-1] != ' ' && line[i-1] != '\t' {
				if strWidth(line[:i], 0, tw) > width && brk >= 0 {
					break
				}
				brk = i
			}
		}
		if brk < 0 || strings.TrimSpace(rest) == "" {
			continue
		}
		end := brk
		for end < len(line) && (line[end] == ' ' || line[end] == '\t') {
			end++
		}
		next := leader
		if !isComment(leader, comment) {
			next = leader[:len(leader)-len(strings.TrimLeft(leader, " \t"))]
		}
		ins := string(lineBreak(t, lineEnd(t, ls))) + next
		r := Range{ls + int64(brk), ls + int64(end)}
		edits[len(edits)-1] = edit{R: r, Ins: []byte(ins), Cursor: s.Head - (r.End - r.Start) + int64(len(ins))}
	}
	applyEdits(c, edits)
}
