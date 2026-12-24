// Package textformat adds vim's textwidth: lines typed past it break at
// their last blank before it (continuing a line comment), and gq and gw
// refill lines to it (79 without one). .editorconfig's max_line_length
// sets it per buffer (SetWidth).
package textformat

import (
	"errors"
	"strconv"
	"strings"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
	"github.com/rivo/uniseg"
)

// Config configures formatting.
type Config struct {
	// Width breaks lines typed past it and is what gq formats to
	// (textwidth); 0 for none.
	Width int
}

// Defaults: no text width.
func Defaults() Config { return Config{} }

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// defaultFormatWidth is the width gq formats to without a text width,
// as in vim.
const defaultFormatWidth = 79

type key struct{}

type state struct {
	installed bool
	width     int
	bufs      map[*editor.Buffer]int
}

func of(e *editor.Editor) *state {
	return e.Shared(key{}, func() any { return &state{bufs: map[*editor.Buffer]int{}} }).(*state)
}

// SetWidth sets the width b's lines are kept to, over the configured
// one; 0 returns to that.
func SetWidth(e *editor.Editor, b *editor.Buffer, n int) {
	if n > 0 {
		of(e).bufs[b] = n
	} else {
		delete(of(e).bufs, b)
	}
}

func (s *state) widthOf(b *editor.Buffer) int {
	if n := s.bufs[b]; n > 0 {
		return n
	}
	return s.width
}

// Bundle binds gq and gw, breaks typed lines and adds :set textwidth.
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("textformat", func(e *editor.Editor) error {
		s := of(e)
		s.installed, s.width = true, max(cfg.Width, 0)
		e.AddSetting(editor.Setting{
			Names: []string{"textwidth", "tw"},
			Get:   func(*editor.Context) any { return s.width },
			Set: func(_ *editor.Context, v string) error {
				n, err := strconv.Atoi(v)
				if err != nil || n < 0 {
					return errors.New("invalid textwidth: " + v)
				}
				s.width = n
				return nil
			},
		})
		e.Subscribe(func(c *editor.Context, ev editor.Event) {
			switch ev := ev.(type) {
			case editor.Typed:
				if ev.Rune != ' ' && ev.Rune != '\t' {
					s.autoWrap(c)
				}
			case editor.BufferClosed:
				delete(s.bufs, ev.Buffer)
			}
		})
		return errors.Join(
			e.Operator("gq", s.operator("format-text", false)),
			e.Operator("gw", s.operator("format-text-keep", true)),
		)
	})
}

// edit replaces r with ins.
type edit struct {
	r   editor.Range
	ins []byte
}

// apply makes the edits (ascending, not overlapping) and returns where
// each one's text starts.
func apply(b *editor.Buffer, edits []edit) []int64 {
	cs := make([]editor.Change, len(edits))
	starts := make([]int64, len(edits))
	var shift int64
	for i, ed := range edits {
		cs[i] = editor.Change{Off: ed.r.Start, Del: ed.r.End - ed.r.Start, Ins: ed.ins}
		starts[i] = ed.r.Start + shift
		shift += int64(len(ed.ins)) - (ed.r.End - ed.r.Start)
	}
	b.ReplaceMany(cs)
	return starts
}

func byteAt(t text.Text, off int64) byte {
	if off < 0 || off >= t.Size() {
		return 0
	}
	b, _ := t.Bytes(off, 1)
	if len(b) == 0 {
		return 0
	}
	return b[0]
}

// lineBreak is the break of the line ending at end.
func lineBreak(t text.Text, end int64) string {
	if byteAt(t, end) == '\r' {
		return "\r\n"
	}
	return "\n"
}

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
func (s *state) operator(name string, keep bool) *editor.Operator {
	return &editor.Operator{Name: name, Fn: func(c *editor.Context, ranges []editor.Range, _ bool) {
		b := c.Buffer()
		width := s.widthOf(b)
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
			start := editor.LineStart(t, r.Start)
			end := editor.LineEnd(t, max(r.End-1, r.Start))
			if len(edits) > 0 && start < edits[len(edits)-1].r.End {
				continue
			}
			src, err := t.Bytes(start, end-start)
			if err != nil {
				c.Fail(err)
				return
			}
			brk := lineBreak(t, editor.LineEnd(t, start))
			lines := strings.Split(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n")
			out := strings.Join(formatLines(lines, width, b.TabWidth(), comment), brk)
			last := 0
			if i := strings.LastIndex(out, brk); i >= 0 {
				last = i + len(brk)
			}
			edits = append(edits, edit{r: editor.Range{Start: start, End: end}, ins: []byte(out)})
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
				if s.Head >= ed.r.Start && s.Head <= ed.r.End {
					src, _ := t.Bytes(ed.r.Start, s.Head-ed.r.Start)
					places[i] = place{k, nonBlanks(src)}
				}
			}
		}
		starts := apply(b, edits)
		t = b.Text()
		if !keep {
			out := make([]editor.Selection, len(starts))
			for k, p := range starts {
				out[k] = editor.Cursor(editor.FirstNonBlank(t, p+lasts[k]))
			}
			w.SetSelections(out, min(w.Primary(), len(out)-1))
			return
		}
		out := make([]editor.Selection, len(sels))
		for i, s := range sels {
			p := places[i]
			if p.edit < 0 {
				var shift int64 // outside the ranges: moved by the edits before it
				for _, ed := range edits {
					if ed.r.End <= s.Head {
						shift += int64(len(ed.ins)) - (ed.r.End - ed.r.Start)
					}
				}
				out[i] = editor.Cursor(s.Head + shift)
				continue
			}
			ed := edits[p.edit]
			off := starts[p.edit]
			end := off + int64(len(ed.ins))
			for n := 0; off < end; off++ {
				if c := byteAt(t, off); c != ' ' && c != '\t' && c != '\n' && c != '\r' {
					if n == p.n {
						break
					}
					n++
				}
			}
			out[i] = editor.Cursor(off)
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

// autoWrap breaks the lines of cursors typed past the text width at
// their last blank before it, continuing a line comment, as vim does
// with textwidth.
func (s *state) autoWrap(c *editor.Context) {
	b := c.Buffer()
	width := s.widthOf(b)
	if width <= 0 {
		return
	}
	comment := ""
	if l := b.Language(); l != nil {
		comment = l.Comment
	}
	t := b.Text()
	tw := b.TabWidth()
	w := c.Window()
	sels := w.Selections()
	var edits []edit
	var cursors []int64 // in the old text
	for _, s := range sels {
		ls := editor.LineStart(t, s.Head)
		cursors = append(cursors, s.Head)
		if editor.Column(t, s.Head, tw) <= width {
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
		ins := lineBreak(t, editor.LineEnd(t, ls)) + next
		edits = append(edits, edit{r: editor.Range{Start: ls + int64(brk), End: ls + int64(end)}, ins: []byte(ins)})
	}
	if len(edits) == 0 {
		return
	}
	apply(c.Buffer(), edits)
	// Each cursor moves by the edits at or before it.
	out := make([]editor.Selection, len(cursors))
	for i, p := range cursors {
		np := p
		for _, ed := range edits {
			if ed.r.Start <= p {
				np += int64(len(ed.ins)) - (ed.r.End - ed.r.Start)
			}
		}
		out[i] = editor.Cursor(np)
	}
	w.SetSelections(out, w.Primary())
}
