package editor

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/jim-ww/vii/text"
)

// Diagnostics: one store per buffer fed by any number of sources
// (language servers, linters), shown as decorations and navigated with
// ]d and [d.

// Severity of a diagnostic.
type Severity int

const (
	SeverityError Severity = 1 + iota
	SeverityWarning
	SeverityInfo
	SeverityHint
)

// Diagnostic is a problem reported in a buffer.
type Diagnostic struct {
	Range    Range
	Severity Severity
	Message  string
	// Source is the tool that reported it (shown with the message).
	Source string
	// Data is for the reporting package (an LSP diagnostic, for code
	// actions).
	Data any
}

// DiagnosticStyle is how diagnostics look, per severity.
type DiagnosticStyle struct {
	Underline  [5]Style
	Text       [5]Style
	Signs      [5]string
	SignStyles [5]Style
	// EOL shows the first line of errors and warnings at the end of the
	// line.
	EOL bool
}

// DefaultDiagnosticStyle uses curly underlines and the terminal colors.
func DefaultDiagnosticStyle() DiagnosticStyle {
	c := func(n int) Color { return Color(n + 1) }
	return DiagnosticStyle{
		Underline: [5]Style{
			{}, {Underline: UnderlineCurly, UnderlineColor: c(1)}, {Underline: UnderlineCurly, UnderlineColor: c(3)},
			{Underline: UnderlineDotted, UnderlineColor: c(4)}, {Underline: UnderlineDotted, UnderlineColor: c(8)},
		},
		Text:       [5]Style{{}, {Fg: c(1), Italic: true}, {Fg: c(3), Italic: true}, {Fg: c(4), Italic: true}, {Fg: c(8), Italic: true}},
		Signs:      [5]string{"", "E", "W", "I", "H"},
		SignStyles: [5]Style{{}, {Fg: c(1), Bold: true}, {Fg: c(3), Bold: true}, {Fg: c(4)}, {Fg: c(8)}},
		EOL:        true,
	}
}

type storedDiagnostic struct {
	d     Diagnostic
	marks [2]text.Mark
}

// SetDiagnostics replaces a source's diagnostics in the buffer. They
// follow edits until replaced.
func (b *Buffer) SetDiagnostics(source string, ds []Diagnostic) {
	if b.diags == nil {
		b.diags = map[string][]storedDiagnostic{}
	}
	for _, s := range b.diags[source] {
		b.marks.Remove(s.marks[0])
		b.marks.Remove(s.marks[1])
	}
	stored := make([]storedDiagnostic, len(ds))
	for i, d := range ds {
		d.Severity = min(max(d.Severity, SeverityError), SeverityHint)
		stored[i] = storedDiagnostic{d, [2]text.Mark{b.marks.Add(d.Range.Start, text.Left), b.marks.Add(max(d.Range.End, d.Range.Start), text.Left)}}
	}
	if len(stored) == 0 {
		delete(b.diags, source)
	} else {
		b.diags[source] = stored
	}
	b.showDiagnostics()
}

// Diagnostics returns the buffer's diagnostics from all sources at their
// current positions, sorted by position.
func (b *Buffer) Diagnostics() []Diagnostic {
	var out []Diagnostic
	for _, src := range b.diags {
		for _, s := range src {
			d := s.d
			d.Range.Start, _ = b.marks.Get(s.marks[0])
			d.Range.End, _ = b.marks.Get(s.marks[1])
			out = append(out, d)
		}
	}
	slices.SortStableFunc(out, func(x, y Diagnostic) int {
		if c := cmp.Compare(x.Range.Start, y.Range.Start); c != 0 {
			return c
		}
		return cmp.Compare(x.Severity, y.Severity)
	})
	return out
}

// DiagnosticCounts returns the number of diagnostics per severity.
func (b *Buffer) DiagnosticCounts() (counts [5]int) {
	for _, src := range b.diags {
		for _, s := range src {
			counts[s.d.Severity]++
		}
	}
	return counts
}

// showDiagnostics rebuilds the decorations for all diagnostics.
func (b *Buffer) showDiagnostics() {
	st := b.diagStyle
	if st == nil {
		def := DefaultDiagnosticStyle()
		st = &def
	}
	t := b.Text()
	var decs []Decoration
	eol := map[int64]bool{}
	for _, d := range b.Diagnostics() {
		end := d.Range.End
		if end == d.Range.Start {
			end = min(d.Range.Start+1, t.Size()) // mark at least one character
		}
		pri := 10 - int(d.Severity)
		decs = append(decs,
			Decoration{Kind: Highlight, Range: Range{d.Range.Start, end}, Style: st.Underline[d.Severity], Priority: pri},
			Decoration{Kind: Sign, Range: Range{d.Range.Start, d.Range.Start}, Text: st.Signs[d.Severity], Style: st.SignStyles[d.Severity], Priority: pri},
		)
		if st.EOL && d.Severity <= SeverityWarning {
			ls := lineStart(t, d.Range.Start)
			if !eol[ls] {
				eol[ls] = true
				msg, _, _ := strings.Cut(strings.TrimSpace(d.Message), "\n")
				decs = append(decs, Decoration{Kind: EOL, Range: Range{d.Range.Start, d.Range.Start}, Text: "■ " + msg, Style: st.Text[d.Severity]})
			}
		}
	}
	b.SetDecorations("diagnostics", decs)
}

func severityName(s Severity) string {
	return [5]string{"", "error", "warning", "info", "hint"}[s]
}

// gotoDiagnostic moves to the next (or previous) line with a diagnostic,
// wrapping around, and shows its message.
func gotoDiagnostic(c *Context, forward bool) {
	b := c.Buffer()
	ds := b.Diagnostics()
	if len(ds) == 0 {
		c.Message("no diagnostics")
		return
	}
	t := b.Text()
	line := lineStart(t, c.Window().Selections()[c.Window().primary].Head)
	pick := -1
	if forward {
		for i, d := range ds {
			if lineStart(t, d.Range.Start) > line {
				pick = i
				break
			}
		}
		if pick < 0 {
			pick = 0
		}
	} else {
		for i := len(ds) - 1; i >= 0; i-- {
			if lineStart(t, ds[i].Range.Start) < line {
				pick = i
				break
			}
		}
		if pick < 0 {
			pick = len(ds) - 1
		}
	}
	d := ds[pick]
	c.Jump(b, d.Range.Start)
	msg, _, _ := strings.Cut(d.Message, "\n")
	c.Message("%s: %s", d.Source, msg)
}

var (
	ActionNextDiagnostic = &Action{Name: "next-diagnostic", NoRepeat: true, Fn: func(c *Context, _ int) { gotoDiagnostic(c, true) }}
	ActionPrevDiagnostic = &Action{Name: "prev-diagnostic", NoRepeat: true, Fn: func(c *Context, _ int) { gotoDiagnostic(c, false) }}
	// ActionLineDiagnostics shows the full messages on the cursor line.
	ActionLineDiagnostics = &Action{Name: "line-diagnostics", NoRepeat: true, Fn: func(c *Context, _ int) {
		b := c.Buffer()
		t := b.Text()
		line := lineStart(t, c.Window().Selections()[c.Window().primary].Head)
		var lines []string
		for _, d := range b.Diagnostics() {
			if lineStart(t, d.Range.Start) != line {
				continue
			}
			msg := strings.Split(strings.TrimSpace(d.Message), "\n")
			lines = append(lines, fmt.Sprintf("%s %s: %s", severityName(d.Severity), d.Source, msg[0]))
			for _, m := range msg[1:] {
				lines = append(lines, "  "+m)
			}
		}
		if len(lines) == 0 {
			c.Message("no diagnostics on this line")
			return
		}
		c.ShowInfo(&Info{Lines: lines})
	}}
	// ActionDiagnostics lists the diagnostics of all buffers.
	ActionDiagnostics = &Action{Name: "diagnostics", NoRepeat: true, Fn: func(c *Context, _ int) {
		type loc struct {
			b   *Buffer
			off int64
		}
		var items []ListItem
		for _, b := range c.e.buffers {
			t := b.Text()
			for _, d := range b.Diagnostics() {
				line, _ := t.LineOf(d.Range.Start)
				msg, _, _ := strings.Cut(d.Message, "\n")
				items = append(items, ListItem{
					Text:   fmt.Sprintf("%s %s:%d %s", strings.ToUpper(severityName(d.Severity)[:1]), b.DisplayName(), line+1, msg),
					Detail: d.Source,
					Value:  loc{b, d.Range.Start},
				})
			}
		}
		if len(items) == 0 {
			c.Message("no diagnostics")
			return
		}
		c.Pick(&Picker{
			Title: "diagnostics",
			Items: items,
			Preview: func(it ListItem) ([]string, int) {
				l := it.Value.(loc)
				line, _ := l.b.Text().LineOf(l.off)
				return FilePreview(l.b.Text(), line, 20)
			},
			Accept: func(c *Context, it ListItem) {
				l := it.Value.(loc)
				c.Jump(l.b, l.off)
			},
		})
	}}
)

func installDiagnostics(e *Editor, must func(error)) {
	must(e.Normal.Keys.Bind("]d", ActionNextDiagnostic))
	must(e.Normal.Keys.Bind("[d", ActionPrevDiagnostic))
	must(e.Normal.Keys.Bind("<C-w>d", ActionLineDiagnostics))
	must(e.Command(ActionDiagnostics, "diagnostics"))
}
