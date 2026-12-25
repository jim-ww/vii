package lsp

import (
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/jim-ww/vii/editor"
)

// completion asks every capable server, merges the results and shows the
// menu. A newer request cancels unanswered older ones.
func (l *LSP) completion(c *editor.Context, triggered bool) {
	b := c.Buffer()
	cs := l.clientsFor(b, func(c capabilities) json.RawMessage { return c.Completion })
	if len(cs) == 0 {
		return
	}
	if l.complete.ids == nil {
		l.complete.ids = map[*client]int{}
	}
	t := b.Text()
	head := c.Window().Selections()[c.Window().Primary()].Head
	start := editor.WordBefore(t, head)
	version := b.Version()
	type entry struct {
		cl   *client
		item CompletionItem
	}
	var all []entry
	pending := len(cs)
	for _, cl := range cs {
		if id, ok := l.complete.ids[cl]; ok {
			cl.cancel(id)
		}
		params := cursorParams(c, cl)
		params["context"] = map[string]any{"triggerKind": 1}
		l.complete.ids[cl] = cl.call("textDocument/completion", params, func(ctx *editor.Context, res json.RawMessage, err error) {
			delete(l.complete.ids, cl)
			if err == nil {
				for _, it := range decodeCompletion(res) {
					all = append(all, entry{cl, it})
				}
			}
			if pending--; pending > 0 {
				return
			}
			if len(all) == 0 || !ctx.InInsert() || ctx.Buffer() != b {
				return
			}
			// Text typed since the request still filters the menu, but
			// the edits refer to the text at request time.
			if b.Version() != version && !sameWord(b, start, head) {
				return
			}
			slices.SortStableFunc(all, func(x, y entry) int {
				return cmp.Compare(sortKey(x.item), sortKey(y.item))
			})
			if len(all) > l.cfg.MaxCompletions && l.cfg.MaxCompletions > 0 {
				all = all[:l.cfg.MaxCompletions]
			}
			items := make([]editor.ListItem, len(all))
			syntax := ctx.Editor().Theme.Syntax
			var docCode []bool // which lines of the shown doc are code
			for i, en := range all {
				items[i] = menuItem(en.item, syntax)
				items[i].Value = en
			}
			ctx.ShowMenu(&editor.Menu{
				Items:  items,
				Source: "lsp",
				Start:  start,
				Accept: func(c *editor.Context, it editor.ListItem, start int64) {
					en := it.Value.(entry)
					l.acceptCompletion(c, en.cl, en.item, start)
				},
				Doc: func(it editor.ListItem) []string {
					en := it.Value.(entry)
					var lines []string
					docCode = docCode[:0]
					if en.item.Detail != "" {
						lines, docCode = append(lines, en.item.Detail), append(docCode, true)
					}
					if doc, code := markupDoc(en.item.Documentation); len(doc) > 0 {
						if lines != nil {
							lines, docCode = append(lines, ""), append(docCode, false)
						}
						lines, docCode = append(lines, doc...), append(docCode, code...)
					}
					return lines
				},
				// Doc runs just before, for the item whose doc is drawn.
				DocStyle: func(i int, text string) []editor.Span {
					if i < len(docCode) && docCode[i] {
						return highlightSignature(text, syntax)
					}
					return nil
				},
			})
		})
	}
}

// sameWord reports whether the text from start to the cursor is still a
// word continuing the one the request was made for.
func sameWord(b *editor.Buffer, start, head int64) bool {
	return editor.WordBefore(b.Text(), head) == start
}

func sortKey(it CompletionItem) string {
	if it.SortText != "" {
		return it.SortText
	}
	return it.Label
}

// acceptCompletion replaces the typed word with the item, expanding a
// snippet (the cursor goes to the first tabstop), and applies additional
// edits such as imports.
func (l *LSP) acceptCompletion(c *editor.Context, cl *client, it CompletionItem, start int64) {
	b := c.Buffer()
	t := b.Text()
	head := c.Window().Selections()[c.Window().Primary()].Head
	newText := it.InsertText
	if newText == "" {
		newText = it.Label
	}
	from := start
	if te, ok := textEditOf(it.TextEdit); ok {
		newText = te.NewText
		from = min(toOffset(t, te.Range.Start, cl.enc), head)
	}
	cursor, placeholder := -1, 0
	if it.InsertTextFormat == 2 {
		newText, cursor, placeholder = expandSnippet(newText)
	}
	changes := []editor.Change{{Off: from, Del: head - from, Ins: []byte(newText)}}
	// Additional edits (imports) are in request-time coordinates, which
	// match the text before the word for edits above it.
	var extra []editor.Change
	for _, e := range it.AdditionalTextEdits {
		s, en := toOffset(t, e.Range.Start, cl.enc), toOffset(t, e.Range.End, cl.enc)
		if en <= from || s >= head {
			extra = append(extra, editor.Change{Off: s, Del: en - s, Ins: []byte(e.NewText)})
		}
	}
	changes = append(changes, extra...)
	slices.SortFunc(changes, func(a, b editor.Change) int { return cmp.Compare(a.Off, b.Off) })
	var shift int64
	for _, ch := range changes {
		if ch.Off < from {
			shift += int64(len(ch.Ins)) - ch.Del
		}
	}
	b.ReplaceMany(changes)
	pos := from + shift + int64(len(newText))
	if cursor >= 0 {
		pos = from + shift + int64(cursor)
	}
	c.Window().SetSelections([]editor.Selection{editor.Cursor(pos)}, 0)
	if cursor >= 0 && placeholder > 0 {
		// Typing replaces the placeholder's default text.
		c.ReplaceOnType(editor.Range{Start: pos, End: pos + int64(placeholder)})
	}
}

// expandSnippet turns LSP snippet syntax into plain text: placeholders
// keep their default text, choices their first option, variables are
// dropped. It returns the text, the offset of the first tabstop ($1,
// else $0) or -1, and the length of its placeholder text.
func expandSnippet(s string) (string, int, int) {
	var out strings.Builder
	stops := map[int]int{}
	ends := map[int]int{}
	var parse func(s string, depth int) string
	parse = func(s string, depth int) string {
		for i := 0; i < len(s); i++ {
			ch := s[i]
			switch {
			case ch == '\\' && i+1 < len(s):
				i++
				out.WriteByte(s[i])
			case ch == '$' && i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '9':
				j := i + 1
				for j < len(s) && s[j] >= '0' && s[j] <= '9' {
					j++
				}
				n, _ := strconv.Atoi(s[i+1 : j])
				if _, ok := stops[n]; !ok {
					stops[n] = out.Len()
				}
				i = j - 1
			case ch == '$' && i+1 < len(s) && s[i+1] == '{':
				end := matchingBrace(s, i+1)
				inner := s[i+2 : end]
				j := 0
				for j < len(inner) && inner[j] >= '0' && inner[j] <= '9' {
					j++
				}
				if j > 0 {
					n, _ := strconv.Atoi(inner[:j])
					if _, ok := stops[n]; !ok {
						stops[n] = out.Len()
					}
					rest := inner[j:]
					switch {
					case strings.HasPrefix(rest, ":"):
						parse(rest[1:], depth+1)
						if _, ok := ends[n]; !ok {
							ends[n] = out.Len()
						}
					case strings.HasPrefix(rest, "|"):
						opt, _, _ := strings.Cut(strings.TrimSuffix(rest[1:], "|"), ",")
						out.WriteString(opt)
					}
				} else if _, def, ok := strings.Cut(inner, ":"); ok {
					parse(def, depth+1) // a variable with a default
				}
				i = end
			default:
				out.WriteByte(ch)
			}
		}
		return ""
	}
	parse(s, 0)
	cursor, n := -1, 0
	if p, ok := stops[1]; ok {
		cursor = p
		if e, ok := ends[1]; ok && e > p {
			n = e - p
		}
	} else if p, ok := stops[0]; ok {
		cursor = p
	}
	return out.String(), cursor, n
}

// matchingBrace returns the index of the } closing the { at open.
func matchingBrace(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return len(s) - 1
}
