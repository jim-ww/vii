package lsp

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

// diag is a diagnostic in a buffer. Its range is held by marks, so it
// follows edits made after it was published.
type diag struct {
	start, end int64 // at publish time; current positions via marks
	marks      [2]text.Mark
	severity   int
	message    string
	source     string
	raw        Diagnostic
}

// publish replaces a server's diagnostics for a document.
func (l *LSP) publish(c *client, uri string, ds []Diagnostic) {
	var b *editor.Buffer
	for buf, d := range c.docs {
		if d.uri == uri {
			b = buf
		}
	}
	if b == nil {
		return // not open; ignore
	}
	t := b.Text()
	for _, old := range l.diags[b][c] {
		b.Marks().Remove(old.marks[0])
		b.Marks().Remove(old.marks[1])
	}
	out := make([]diag, 0, len(ds))
	for _, d := range ds {
		start, end := toOffset(t, d.Range.Start, c.enc), toOffset(t, d.Range.End, c.enc)
		sev := d.Severity
		if sev < 1 || sev > 4 {
			sev = 1
		}
		src := d.Source
		if src == "" {
			src = c.cfg.Name
		}
		end = max(end, start)
		marks := [2]text.Mark{b.Marks().Add(start, text.Left), b.Marks().Add(end, text.Left)}
		out = append(out, diag{start, end, marks, sev, d.Message, src, d})
	}
	slices.SortFunc(out, func(a, b diag) int { return cmp.Compare(a.start, b.start) })
	if l.diags[b] == nil {
		l.diags[b] = map[*client][]diag{}
	}
	l.diags[b][c] = out
	l.showDiagnostics(b)
}

// showDiagnostics rebuilds the buffer's diagnostic decorations from all
// servers.
func (l *LSP) showDiagnostics(b *editor.Buffer) {
	var decs []editor.Decoration
	t := b.Text()
	eolDone := map[int64]bool{}
	for _, ds := range l.diags[b] {
		for _, d := range ds {
			end := d.end
			if end == d.start {
				end = min(d.start+1, t.Size()) // mark at least one character
			}
			decs = append(decs,
				editor.Decoration{Kind: editor.Highlight, Range: editor.Range{Start: d.start, End: end}, Style: l.cfg.Underline[d.severity], Priority: 10 - d.severity},
				editor.Decoration{Kind: editor.Sign, Range: editor.Range{Start: d.start, End: d.start}, Text: l.cfg.Signs[d.severity], Style: l.cfg.SignStyles[d.severity], Priority: 10 - d.severity},
			)
			if l.cfg.DiagnosticText && d.severity <= 2 {
				ls := editor.LineStart(t, d.start)
				if !eolDone[ls] {
					eolDone[ls] = true
					decs = append(decs, editor.Decoration{Kind: editor.EOL, Range: editor.Range{Start: d.start, End: d.start}, Text: "■ " + firstLine(d.message), Style: l.cfg.Text[d.severity]})
				}
			}
		}
	}
	b.SetDecorations("diagnostics", decs)
}

// current returns the buffer's diagnostics at their current positions,
// sorted.
func (l *LSP) current(b *editor.Buffer) []diag {
	var out []diag
	for _, ds := range l.diags[b] {
		for _, d := range ds {
			d.start, _ = b.Marks().Get(d.marks[0])
			d.end, _ = b.Marks().Get(d.marks[1])
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b diag) int { return cmp.Compare(a.start, b.start) })
	return out
}

func (l *LSP) gotoDiagnostic(c *editor.Context, forward bool) {
	b := c.Buffer()
	ds := l.current(b)
	if len(ds) == 0 {
		c.Message("no diagnostics")
		return
	}
	head := c.Window().Selections()[c.Window().Primary()].Head
	line := editor.LineStart(c.Text(), head)
	target := -1
	if forward {
		for i, d := range ds {
			if editor.LineStart(c.Text(), d.start) > line {
				target = i
				break
			}
		}
		if target < 0 {
			target = 0
		}
	} else {
		for i := len(ds) - 1; i >= 0; i-- {
			if editor.LineStart(c.Text(), ds[i].start) < line {
				target = i
				break
			}
		}
		if target < 0 {
			target = len(ds) - 1
		}
	}
	d := ds[target]
	c.Jump(b, d.start)
	c.Message("%s: %s", d.source, firstLine(d.message))
}

func (l *LSP) lineDiagnostics(c *editor.Context) {
	b := c.Buffer()
	t := c.Text()
	head := c.Window().Selections()[c.Window().Primary()].Head
	line := editor.LineStart(t, head)
	var lines []string
	for _, d := range l.current(b) {
		if editor.LineStart(t, d.start) == line {
			label := map[int]string{1: "error", 2: "warning", 3: "info", 4: "hint"}[d.severity]
			lines = append(lines, fmt.Sprintf("%s %s: %s", label, d.source, strings.Split(d.message, "\n")[0]))
			for _, more := range strings.Split(d.message, "\n")[1:] {
				lines = append(lines, "  "+more)
			}
		}
	}
	if len(lines) == 0 {
		c.Message("no diagnostics on this line")
		return
	}
	c.ShowInfo(&editor.Info{Lines: lines})
}

// diagnosticsPicker lists the diagnostics of all buffers.
func (l *LSP) diagnosticsPicker(c *editor.Context) {
	type loc struct {
		b   *editor.Buffer
		off int64
	}
	var items []editor.ListItem
	for _, b := range c.Editor().Buffers() {
		t := b.Text()
		for _, d := range l.current(b) {
			line, _ := t.LineOf(d.start)
			sev := map[int]string{1: "E", 2: "W", 3: "I", 4: "H"}[d.severity]
			items = append(items, editor.ListItem{
				Text:   fmt.Sprintf("%s %s:%d %s", sev, b.DisplayName(), line+1, firstLine(d.message)),
				Detail: d.source,
				Value:  loc{b, d.start},
			})
		}
	}
	if len(items) == 0 {
		c.Message("no diagnostics")
		return
	}
	c.Pick(&editor.Picker{
		Title: "diagnostics",
		Items: items,
		Preview: func(it editor.ListItem) ([]string, int) {
			lc := it.Value.(loc)
			line, _ := lc.b.Text().LineOf(lc.off)
			return editor.FilePreview(lc.b.Text(), line, 20)
		},
		Accept: func(c *editor.Context, it editor.ListItem) {
			lc := it.Value.(loc)
			c.Jump(lc.b, lc.off)
		},
	})
}

// applyEdits applies text edits computed for a buffer's current text.
func applyTextEdits(b *editor.Buffer, edits []TextEdit, enc encoding) {
	t := b.Text()
	cs := make([]editor.Change, 0, len(edits))
	for _, e := range edits {
		start, end := toOffset(t, e.Range.Start, enc), toOffset(t, e.Range.End, enc)
		cs = append(cs, editor.Change{Off: start, Del: end - start, Ins: []byte(e.NewText)})
	}
	slices.SortStableFunc(cs, func(a, b editor.Change) int { return cmp.Compare(a.Off, b.Off) })
	// Drop overlapping edits rather than corrupting the text.
	out := cs[:0]
	var end int64 = -1
	for _, c := range cs {
		if c.Off < end {
			continue
		}
		out = append(out, c)
		end = c.Off + c.Del
	}
	b.ReplaceMany(out)
	b.Commit()
}

// applyWorkspaceEdit applies edits to every file named, opening files
// that are not open. Changed buffers are left unsaved.
func (l *LSP) applyWorkspaceEdit(ctx *editor.Context, c *client, we WorkspaceEdit) error {
	files := 0
	for uri, edits := range we.edits() {
		b, err := l.bufferFor(uri)
		if err != nil {
			ctx.Message("%v", err)
			return err
		}
		enc := c.enc
		applyTextEdits(b, edits, enc)
		files++
	}
	if files > 1 {
		ctx.Message("changed %d files", files)
	}
	return nil
}
