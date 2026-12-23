package lsp

import (
	"cmp"
	"slices"

	"github.com/jim-ww/vii/editor"
)

// lspDiag ties a stored diagnostic to its server, for code actions.
type lspDiag struct {
	c   *client
	raw Diagnostic
}

// publish replaces a server's diagnostics for a document in the buffer's
// diagnostics store.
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
	out := make([]editor.Diagnostic, 0, len(ds))
	for _, d := range ds {
		start, end := toOffset(t, d.Range.Start, c.enc), toOffset(t, d.Range.End, c.enc)
		src := d.Source
		if src == "" {
			src = c.cfg.Name
		}
		out = append(out, editor.Diagnostic{
			Range: editor.Range{Start: start, End: max(end, start)}, Severity: editor.Severity(d.Severity),
			Message: d.Message, Source: src, Data: lspDiag{c, d},
		})
	}
	b.SetDiagnostics("lsp:"+c.cfg.Name, out)
}

// serverDiagnostics returns a server's diagnostics in b touching [from,
// to] or the line of at, for code action requests.
func serverDiagnostics(b *editor.Buffer, c *client, from, to, at int64) []Diagnostic {
	t := b.Text()
	line := editor.LineStart(t, at)
	out := []Diagnostic{}
	for _, d := range b.Diagnostics() {
		ld, ok := d.Data.(lspDiag)
		if !ok || ld.c != c {
			continue
		}
		if d.Range.Start <= to && d.Range.End >= from || editor.LineStart(t, d.Range.Start) == line {
			out = append(out, ld.raw)
		}
	}
	return out
}

// applyTextEdits applies text edits computed for a buffer's current text.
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
		applyTextEdits(b, edits, c.enc)
		files++
	}
	if files > 1 {
		ctx.Message("changed %d files", files)
	}
	return nil
}
