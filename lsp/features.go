package lsp

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/keywordprg"
	"github.com/jim-ww/vii/text"
)

// cursorParams returns textDocument/position params for the primary
// cursor.
func cursorParams(c *editor.Context, cl *client) map[string]any {
	b := c.Buffer()
	head := c.Window().Selections()[c.Window().Primary()].Head
	return map[string]any{
		"textDocument": map[string]any{"uri": cl.docs[b].uri},
		"position":     toPosition(b.Text(), head, cl.enc),
	}
}

// first sends a request to the first server with the capability.
func (l *LSP) first(c *editor.Context, capability func(capabilities) json.RawMessage, what string) *client {
	cs := l.clientsFor(c.Buffer(), capability)
	if len(cs) == 0 {
		c.Message("no language server for %s", what)
		return nil
	}
	return cs[0]
}

// hover asks the servers in turn until one has something to say (e.g.
// gopls, then tailwind on class names).
func (l *LSP) hover(c *editor.Context) {
	cs := l.clientsFor(c.Buffer(), func(c capabilities) json.RawMessage { return c.Hover })
	if len(cs) == 0 {
		if !keywordprg.Lookup(c, 0) {
			c.Message("no language server for hover")
		}
		return
	}
	var try func(i int)
	try = func(i int) {
		if i == len(cs) {
			c.Message("no hover information")
			return
		}
		cl := cs[i]
		cl.call("textDocument/hover", cursorParams(c, cl), func(ctx *editor.Context, res json.RawMessage, err error) {
			var h struct {
				Contents json.RawMessage `json:"contents"`
			}
			if err != nil || json.Unmarshal(res, &h) != nil || markupText(h.Contents) == "" {
				try(i + 1)
				return
			}
			lines, code := markupDoc(h.Contents)
			ctx.ShowInfo(&editor.Info{Lines: lines, Style: codeStyle(code, ctx.Editor().Theme.Syntax)})
		})
	}
	try(0)
}

// jumpTo asks the first capable server for locations and jumps (one) or
// lists them (several).
func (l *LSP) jumpTo(c *editor.Context, method string, capability func(capabilities) json.RawMessage, what string) {
	cl := l.first(c, capability, what)
	if cl == nil {
		return
	}
	params := cursorParams(c, cl)
	if method == "textDocument/references" {
		params["context"] = map[string]any{"includeDeclaration": true}
	}
	cl.call(method, params, func(ctx *editor.Context, res json.RawMessage, err error) {
		if err != nil {
			ctx.Message("%s: %v", what, err)
			return
		}
		locs := decodeLocations(res)
		switch len(locs) {
		case 0:
			ctx.Message("no %s found", what)
		case 1:
			l.jumpLocation(ctx, cl, locs[0])
		default:
			l.locationPicker(ctx, cl, what, locs)
		}
	})
}

func (l *LSP) jumpLocation(c *editor.Context, cl *client, loc Location) {
	b, err := l.bufferFor(loc.URI)
	if err != nil {
		c.Message("%v", err)
		return
	}
	c.Jump(b, toOffset(b.Text(), loc.Range.Start, cl.enc))
}

func (l *LSP) locationPicker(c *editor.Context, cl *client, title string, locs []Location) {
	items := make([]editor.ListItem, 0, len(locs))
	texts := map[string]text.Text{}
	textFor := func(uri string) (text.Text, error) {
		if t, ok := texts[uri]; ok {
			return t, nil
		}
		t, err := l.textFor(uri)
		if err == nil {
			texts[uri] = t
		}
		return t, err
	}
	for i, loc := range locs {
		path := relPath(uriToPath(loc.URI))
		it := editor.ListItem{Text: fmt.Sprintf("%s:%d", path, loc.Range.Start.Line+1), Value: loc,
			Loc: &editor.Location{Path: uriToPath(loc.URI), Line: loc.Range.Start.Line + 1, Col: loc.Range.Start.Character + 1}}
		// The line's text, for the first few hundred locations.
		if t, err := textFor(loc.URI); err == nil && i < 500 {
			if lines, _ := editor.FilePreview(t, int64(loc.Range.Start.Line), 0); len(lines) > 0 {
				it.Detail = strings.TrimSpace(lines[0])
			}
		}
		items = append(items, it)
	}
	c.Pick(&editor.Picker{
		Title: title,
		Items: items,
		Preview: func(it editor.ListItem) ([]string, int) {
			loc := it.Value.(Location)
			t, err := textFor(loc.URI)
			if err != nil {
				return []string{err.Error()}, -1
			}
			return editor.FilePreview(t, int64(loc.Range.Start.Line), 20)
		},
		Accept: func(c *editor.Context, it editor.ListItem) { l.jumpLocation(c, cl, it.Value.(Location)) },
	})
}

func relPath(p string) string {
	wd := mustWd()
	if strings.HasPrefix(p, wd+"/") {
		return p[len(wd)+1:]
	}
	return p
}

func (l *LSP) rename(c *editor.Context) {
	cl := l.first(c, func(c capabilities) json.RawMessage { return c.Rename }, "rename")
	if cl == nil {
		return
	}
	t := c.Text()
	head := c.Window().Selections()[c.Window().Primary()].Head
	w := editor.WordAt(t, head)
	word, _ := t.Bytes(w.Start, w.End-w.Start)
	params := cursorParams(c, cl)
	c.PromptText("rename to: ", string(word), func(c *editor.Context, name string) {
		if name == "" || name == string(word) {
			return
		}
		params["newName"] = name
		cl.call("textDocument/rename", params, func(ctx *editor.Context, res json.RawMessage, err error) {
			if err != nil {
				ctx.Message("rename: %v", err)
				return
			}
			var we WorkspaceEdit
			json.Unmarshal(res, &we)
			l.applyWorkspaceEdit(ctx, cl, we)
		})
	})
}

// codeActions lists the actions for the cursor (or selection), quick
// fixes first.
func (l *LSP) codeActions(c *editor.Context) {
	b := c.Buffer()
	cs := l.clientsFor(b, func(c capabilities) json.RawMessage { return c.CodeAction })
	if len(cs) == 0 {
		c.Message("no language server for code actions")
		return
	}
	sel := c.Window().Selections()[c.Window().Primary()]
	t := b.Text()
	type action struct {
		cl *client
		a  CodeAction
	}
	var actions []action
	pending := len(cs)
	for _, cl := range cs {
		diags := serverDiagnostics(b, cl, sel.Start(), sel.End(), sel.Head)
		cl.call("textDocument/codeAction", map[string]any{
			"textDocument": map[string]any{"uri": cl.docs[b].uri},
			"range":        toRange(t, sel.Start(), sel.End(), cl.enc),
			"context":      map[string]any{"diagnostics": diags},
		}, func(ctx *editor.Context, res json.RawMessage, err error) {
			var raw []json.RawMessage
			json.Unmarshal(res, &raw)
			for _, r := range raw {
				var a CodeAction
				if json.Unmarshal(r, &a) == nil {
					if a.Title == "" { // a bare Command
						var cmd Command
						json.Unmarshal(r, &cmd)
						a = CodeAction{Title: cmd.Title, Command: r}
					}
					actions = append(actions, action{cl, a})
				}
			}
			if pending--; pending > 0 {
				return
			}
			if len(actions) == 0 {
				ctx.Message("no code actions")
				return
			}
			slices.SortStableFunc(actions, func(x, y action) int {
				rank := func(a CodeAction) int {
					switch {
					case a.IsPreferred:
						return 0
					case strings.HasPrefix(a.Kind, "quickfix"):
						return 1
					}
					return 2
				}
				return cmp.Compare(rank(x.a), rank(y.a))
			})
			items := make([]editor.ListItem, len(actions))
			for i, a := range actions {
				items[i] = editor.ListItem{Text: a.a.Title, Detail: a.a.Kind + " " + a.cl.cfg.Name, Value: a}
			}
			ctx.Pick(&editor.Picker{Title: "code actions", Items: items, Accept: func(c *editor.Context, it editor.ListItem) {
				a := it.Value.(action)
				l.runAction(c, a.cl, a.a)
			}})
		})
	}
}

// runAction applies an action's edit and runs its command, resolving it
// first if it has neither.
func (l *LSP) runAction(c *editor.Context, cl *client, a CodeAction) {
	if a.Edit == nil && len(a.Command) == 0 && len(a.Data) > 0 {
		cl.call("codeAction/resolve", a, func(ctx *editor.Context, res json.RawMessage, err error) {
			var r CodeAction
			if err == nil && json.Unmarshal(res, &r) == nil && (r.Edit != nil || len(r.Command) > 0) {
				l.runAction(ctx, cl, r)
				return
			}
			ctx.Message("code action could not be resolved")
		})
		return
	}
	if a.Edit != nil {
		l.applyWorkspaceEdit(c, cl, *a.Edit)
	}
	if len(a.Command) > 0 {
		var cmd Command
		if json.Unmarshal(a.Command, &cmd) == nil && cmd.Command != "" {
			cl.call("workspace/executeCommand", map[string]any{"command": cmd.Command, "arguments": cmd.Arguments}, nil)
		}
	}
}

func (l *LSP) symbols(c *editor.Context) {
	cl := l.first(c, func(c capabilities) json.RawMessage { return c.Symbols }, "symbols")
	if cl == nil {
		return
	}
	b := c.Buffer()
	cl.call("textDocument/documentSymbol", map[string]any{"textDocument": map[string]any{"uri": cl.docs[b].uri}},
		func(ctx *editor.Context, res json.RawMessage, err error) {
			var syms []documentSymbol
			if err != nil || json.Unmarshal(res, &syms) != nil || len(syms) == 0 {
				ctx.Message("no symbols")
				return
			}
			var items []editor.ListItem
			var walk func(ss []documentSymbol, depth int)
			walk = func(ss []documentSymbol, depth int) {
				for _, s := range ss {
					r := s.SelectionRange
					if s.Location != nil {
						r = s.Location.Range
					}
					items = append(items, editor.ListItem{
						Text:   strings.Repeat("  ", depth) + s.Name,
						Detail: symbolKinds[s.Kind],
						Value:  toOffset(b.Text(), r.Start, cl.enc),
					})
					walk(s.Children, depth+1)
				}
			}
			walk(syms, 0)
			ctx.Pick(&editor.Picker{
				Title: "symbols",
				Items: items,
				Preview: func(it editor.ListItem) ([]string, int) {
					line, _ := b.Text().LineOf(it.Value.(int64))
					return editor.FilePreview(b.Text(), line, 20)
				},
				Accept: func(c *editor.Context, it editor.ListItem) { c.Jump(b, it.Value.(int64)) },
			})
		})
}

// workspaceSymbols searches the project's symbols as the query is
// typed, with the first capable server of the current buffer.
func (l *LSP) workspaceSymbols(c *editor.Context) {
	cl := l.first(c, func(c capabilities) json.RawMessage { return c.WorkspaceSyms }, "workspace symbols")
	if cl == nil {
		return
	}
	e := c.Editor()
	texts := map[string]text.Text{} // read on the main loop only (Preview)
	c.Pick(&editor.Picker{
		Title: "workspace symbols",
		Source: func(ctx context.Context, q string, emit func([]editor.ListItem)) error {
			if strings.TrimSpace(q) == "" {
				return nil
			}
			res := make(chan []editor.ListItem, 1)
			finished := make(chan struct{})
			defer close(finished)
			e.Post("workspace symbols", func(c *editor.Context) {
				if cl.dead != nil {
					res <- nil
					return
				}
				id := cl.call("workspace/symbol", map[string]any{"query": q}, func(_ *editor.Context, raw json.RawMessage, err error) {
					res <- workspaceSymbolItems(raw, err)
				})
				go func() {
					select {
					case <-ctx.Done():
						e.Post("workspace symbols", func(*editor.Context) { cl.cancel(id) })
					case <-finished:
					}
				}()
			})
			select {
			case items := <-res:
				if len(items) > 0 {
					emit(items)
				}
			case <-ctx.Done():
			}
			return nil
		},
		Preview: func(it editor.ListItem) ([]string, int) {
			loc := it.Value.(Location)
			t, ok := texts[loc.URI]
			if !ok {
				var err error
				if t, err = l.textFor(loc.URI); err != nil {
					return []string{err.Error()}, -1
				}
				texts[loc.URI] = t
			}
			return editor.FilePreview(t, int64(loc.Range.Start.Line), 20)
		},
		Accept: func(c *editor.Context, it editor.ListItem) { l.jumpLocation(c, cl, it.Value.(Location)) },
	})
}

// workspaceSymbolItems turns a workspace/symbol result (SymbolInformation
// or WorkspaceSymbol, whose location may lack a range) into items.
func workspaceSymbolItems(raw json.RawMessage, err error) []editor.ListItem {
	if err != nil {
		return nil
	}
	var syms []struct {
		Name     string `json:"name"`
		Kind     int    `json:"kind"`
		Location struct {
			URI   string `json:"uri"`
			Range *Range `json:"range"`
		} `json:"location"`
	}
	if json.Unmarshal(raw, &syms) != nil {
		return nil
	}
	items := make([]editor.ListItem, 0, len(syms))
	for _, s := range syms {
		loc := Location{URI: s.Location.URI}
		if s.Location.Range != nil {
			loc.Range = *s.Location.Range
		}
		items = append(items, editor.ListItem{
			Text:   s.Name, // gopls already qualifies it with the package
			Detail: symbolKinds[s.Kind] + " " + relPath(uriToPath(loc.URI)),
			Value:  loc,
			Loc:    &editor.Location{Path: uriToPath(loc.URI), Line: loc.Range.Start.Line + 1, Col: loc.Range.Start.Character + 1},
		})
	}
	return items
}

// format formats the buffer with the first capable server; done (if not
// nil) runs afterwards either way.
func (l *LSP) format(c *editor.Context, b *editor.Buffer, cl *client, done func()) {
	finish := func() {
		if done != nil {
			done()
		}
	}
	if cl == nil {
		cs := l.clientsFor(b, func(c capabilities) json.RawMessage { return c.Formatting })
		if len(cs) == 0 {
			c.Message("no language server for formatting")
			finish()
			return
		}
		cl = cs[0]
	}
	insertSpaces := b.Indent != "" && b.Indent[0] == ' '
	tabSize := b.TabWidth()
	if insertSpaces {
		tabSize = len(b.Indent)
	}
	version := b.Version()
	cl.call("textDocument/formatting", map[string]any{
		"textDocument": map[string]any{"uri": cl.docs[b].uri},
		"options":      map[string]any{"tabSize": tabSize, "insertSpaces": insertSpaces},
	}, func(ctx *editor.Context, res json.RawMessage, err error) {
		defer finish()
		if err != nil {
			ctx.Message("%s: format: %v", cl.cfg.Name, err)
			return
		}
		if b.Version() != version {
			return // the text changed meanwhile; the edits don't apply
		}
		var edits []TextEdit
		json.Unmarshal(res, &edits)
		if len(edits) > 0 {
			applyTextEdits(b, edits, cl.enc)
		}
	})
}

// organizeImports applies the server's source.organizeImports action.
func (l *LSP) organizeImports(c *editor.Context, b *editor.Buffer, cl *client, done func()) {
	version := b.Version()
	t := b.Text()
	cl.call("textDocument/codeAction", map[string]any{
		"textDocument": map[string]any{"uri": cl.docs[b].uri},
		"range":        toRange(t, 0, t.Size(), cl.enc),
		"context":      map[string]any{"diagnostics": []any{}, "only": []string{"source.organizeImports"}},
	}, func(ctx *editor.Context, res json.RawMessage, err error) {
		var actions []CodeAction
		if err == nil && b.Version() == version && json.Unmarshal(res, &actions) == nil {
			for _, a := range actions {
				if a.Edit != nil {
					l.applyWorkspaceEdit(ctx, cl, *a.Edit)
				}
			}
		}
		done()
	})
}

// saveHook organizes imports and formats with servers that ask for it.
func (l *LSP) saveHook(c *editor.Context, b *editor.Buffer, done func()) {
	var steps []func(next func())
	for _, cl := range l.clientsFor(b, nil) {
		if cl.cfg.OrganizeImports && has(cl.caps.CodeAction) {
			steps = append(steps, func(next func()) { l.organizeImports(c, b, cl, next) })
		}
		if cl.cfg.FormatOnSave && has(cl.caps.Formatting) {
			steps = append(steps, func(next func()) { l.format(c, b, cl, next) })
		}
	}
	var run func(i int)
	run = func(i int) {
		if i == len(steps) {
			done()
			return
		}
		steps[i](func() { run(i + 1) })
	}
	run(0)
}

// requestHints asks for inlay hints for the whole buffer and shows them
// as inline decorations.
func (l *LSP) requestHints(b *editor.Buffer) {
	for _, cl := range l.clientsFor(b, func(c capabilities) json.RawMessage { return c.InlayHint }) {
		t := b.Text()
		version := b.Version()
		cl.call("textDocument/inlayHint", map[string]any{
			"textDocument": map[string]any{"uri": cl.docs[b].uri},
			"range":        toRange(t, 0, t.Size(), cl.enc),
		}, func(ctx *editor.Context, res json.RawMessage, err error) {
			if err != nil || b.Version() != version {
				return
			}
			var hints []InlayHint
			json.Unmarshal(res, &hints)
			decs := make([]editor.Decoration, 0, len(hints))
			for _, h := range hints {
				label := h.labelText()
				if h.PaddingLeft {
					label = " " + label
				}
				if h.PaddingRight {
					label += " "
				}
				off := toOffset(b.Text(), h.Position, cl.enc)
				decs = append(decs, editor.Decoration{Kind: editor.Inline, Range: editor.Range{Start: off, End: off}, Text: label, Style: editor.Or(l.cfg.HintStyle, l.e.Theme.Hint)})
			}
			b.SetDecorations("hints:"+cl.cfg.Name, decs)
		})
	}
}

// changed runs after every buffer change: inlay hints and completion
// while typing.
func (l *LSP) changed(ctx *editor.Context, ev editor.BufferChanged) {
	b := ev.Buffer
	if len(l.byBuf[b]) == 0 {
		return
	}
	if l.hints {
		ctx.Debounce("lsp-hints", 300*time.Millisecond, func(c *editor.Context) { l.requestHints(b) })
	}
	if !l.cfg.AutoComplete || b != ctx.Buffer() || !ctx.InInsert() || len(ev.Edits) != 1 || ev.Edits[0].Ins != 1 || ev.Edits[0].Del != 0 {
		return
	}
	typed, _ := ev.New.Bytes(ev.Edits[0].Off, 1)
	ch := string(typed)
	for _, cl := range l.byBuf[b] {
		if slices.Contains(cl.caps.signatureTriggers(), ch) {
			ctx.Debounce("lsp-signature", 50*time.Millisecond, func(c *editor.Context) {
				if c.InInsert() && c.Buffer() == b {
					l.signature(c, true)
				}
			})
			break
		}
	}
	trigger := false
	for _, cl := range l.byBuf[b] {
		if slices.Contains(cl.caps.triggerCharacters(), ch) {
			trigger = true
		}
	}
	word := len(ch) == 1 && (ch[0] == '_' || ch[0] >= 'a' && ch[0] <= 'z' || ch[0] >= 'A' && ch[0] <= 'Z' || ch[0] >= '0' && ch[0] <= '9')
	if !trigger && !word {
		return
	}
	if word && (ctx.MenuShows("lsp") || ctx.MenuShows("")) {
		return // the open menu filters as you type
	}
	ctx.Debounce("lsp-complete", l.cfg.CompleteDelay, func(c *editor.Context) {
		if c.InInsert() && c.Buffer() == b {
			l.completion(c, trigger)
		}
	})
}

func (l *LSP) toggleHints(c *editor.Context) {
	l.hints = !l.hints
	for b := range l.byBuf {
		if l.hints {
			l.requestHints(b)
			continue
		}
		for _, cl := range l.byBuf[b] {
			b.ClearDecorations("hints:" + cl.cfg.Name)
		}
	}
}

func (l *LSP) bind(e *editor.Editor) error {
	k := l.cfg.Keys
	type named struct {
		name string
		fn   func(c *editor.Context)
	}
	normal := map[string]named{
		k.Hover: {"lsp-hover", l.hover},
		k.Definition: {"lsp-definition", func(c *editor.Context) {
			l.jumpTo(c, "textDocument/definition", func(c capabilities) json.RawMessage { return c.Definition }, "definition")
		}},
		k.Declaration: {"lsp-declaration", func(c *editor.Context) {
			l.jumpTo(c, "textDocument/declaration", func(c capabilities) json.RawMessage { return c.Declaration }, "declaration")
		}},
		k.TypeDefinition: {"lsp-type-definition", func(c *editor.Context) {
			l.jumpTo(c, "textDocument/typeDefinition", func(c capabilities) json.RawMessage { return c.TypeDefinition }, "type definition")
		}},
		k.Implementation: {"lsp-implementation", func(c *editor.Context) {
			l.jumpTo(c, "textDocument/implementation", func(c capabilities) json.RawMessage { return c.Implementation }, "implementation")
		}},
		k.References: {"lsp-references", func(c *editor.Context) {
			l.jumpTo(c, "textDocument/references", func(c capabilities) json.RawMessage { return c.References }, "references")
		}},
		k.Rename:           {"lsp-rename", l.rename},
		k.CodeAction:       {"lsp-code-action", l.codeActions},
		k.Symbols:          {"lsp-symbols", l.symbols},
		k.WorkspaceSymbols: {"lsp-workspace-symbols", l.workspaceSymbols},
		k.Format:           {"lsp-format", func(c *editor.Context) { l.format(c, c.Buffer(), nil, nil) }},
		k.ToggleHints:      {"lsp-toggle-hints", l.toggleHints},
	}
	for keys, n := range normal {
		if keys == "" {
			continue
		}
		fn := n.fn
		if err := e.Normal.Keys.Bind(keys, &editor.Action{Name: n.name, NoRepeat: true, Fn: func(c *editor.Context, _ int) { fn(c) }}); err != nil {
			return err
		}
	}
	if k.Signature != "" {
		if err := e.Insert.Keys.Bind(k.Signature, &editor.Action{Name: "lsp-signature", Fn: func(c *editor.Context, _ int) { l.signature(c, false) }}); err != nil {
			return err
		}
	}
	if k.Complete != "" {
		if err := e.Insert.Keys.Bind(k.Complete, &editor.Action{Name: "lsp-complete", Fn: func(c *editor.Context, _ int) { l.completion(c, false) }}); err != nil {
			return err
		}
	}
	for name, fn := range map[string]func(c *editor.Context){
		"lsp-info":    l.info,
		"lsp-restart": l.restart,
		"format":      func(c *editor.Context) { l.format(c, c.Buffer(), nil, nil) },
		"lsp-hints":   l.toggleHints,
	} {
		if err := e.Command(&editor.Action{Name: name, NoRepeat: true, Fn: func(c *editor.Context, _ int) { fn(c) }}, name); err != nil {
			return err
		}
	}
	e.AddSaveHook("lsp-format", l.saveHook)
	return nil
}

// info shows the servers attached to the buffer.
func (l *LSP) info(c *editor.Context) {
	var lines []string
	for _, cl := range l.byBuf[c.Buffer()] {
		state := "ready"
		switch {
		case cl.dead != nil:
			state = "dead: " + cl.dead.Error()
		case !cl.ready:
			state = "starting"
		case cl.status != "":
			state = cl.status
		}
		enc := "utf-16"
		if cl.enc == utf8enc {
			enc = "utf-8"
		}
		lines = append(lines, fmt.Sprintf("%s  %s  root %s  %s", cl.cfg.Name, state, cl.root, enc))
	}
	if len(lines) == 0 {
		lines = []string{"no language servers for this buffer"}
	}
	c.ShowInfo(&editor.Info{Lines: lines, Title: "lsp", Center: true})
}

// restart stops the buffer's servers; they start again on next attach.
func (l *LSP) restart(c *editor.Context) {
	b := c.Buffer()
	for _, cl := range l.byBuf[b] {
		cl.shutdown()
		cl.dead = fmt.Errorf("restarting")
		l.forget(c, cl)
	}
	c.Editor().Reattach(b)
}

// signature shows the signature of the call at the cursor in the
// message line, the active parameter between ‹ and ›. auto stays quiet
// when there is none.
func (l *LSP) signature(c *editor.Context, auto bool) {
	cs := l.clientsFor(c.Buffer(), func(c capabilities) json.RawMessage { return c.SignatureHelp })
	if len(cs) == 0 {
		if !auto {
			c.Message("no language server for signature help")
		}
		return
	}
	cl := cs[0]
	cl.call("textDocument/signatureHelp", cursorParams(c, cl), func(ctx *editor.Context, res json.RawMessage, err error) {
		var sh struct {
			Signatures []struct {
				Label           string `json:"label"`
				ActiveParameter *int   `json:"activeParameter"`
				Parameters      []struct {
					Label json.RawMessage `json:"label"`
				} `json:"parameters"`
			} `json:"signatures"`
			ActiveSignature int `json:"activeSignature"`
			ActiveParameter int `json:"activeParameter"`
		}
		if err != nil || json.Unmarshal(res, &sh) != nil || len(sh.Signatures) == 0 {
			if !auto {
				ctx.Message("no signature help")
			}
			return
		}
		sig := sh.Signatures[min(max(sh.ActiveSignature, 0), len(sh.Signatures)-1)]
		active := sh.ActiveParameter
		if sig.ActiveParameter != nil {
			active = *sig.ActiveParameter
		}
		label := sig.Label
		if active >= 0 && active < len(sig.Parameters) {
			if start, end, ok := paramRange(label, sig.Parameters[active].Label, cl.enc); ok {
				label = label[:start] + "‹" + label[start:end] + "›" + label[end:]
			}
		}
		ctx.Message("%s", label)
	})
}

// paramRange finds a parameter in a signature label: a string to look
// for, or [start, end) offsets in the position encoding's units.
func paramRange(label string, raw json.RawMessage, enc encoding) (int, int, bool) {
	var name string
	if json.Unmarshal(raw, &name) == nil {
		i := strings.Index(label, name)
		return i, i + len(name), i >= 0 && name != ""
	}
	var r [2]int
	if json.Unmarshal(raw, &r) != nil || r[0] > r[1] {
		return 0, 0, false
	}
	start, end := unitsToByte(label, r[0], enc), unitsToByte(label, r[1], enc)
	return start, end, start >= 0 && end >= start && end <= len(label)
}

// unitsToByte converts an offset in enc's units within s to bytes.
func unitsToByte(s string, units int, enc encoding) int {
	if enc == utf8enc {
		return min(units, len(s))
	}
	n := 0
	for i, r := range s {
		if n >= units {
			return i
		}
		if enc == utf16 && r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return len(s)
}

// folds is the "lsp" fold source: the first server's folding ranges.
func (l *LSP) folds(_ *editor.Context, b *editor.Buffer, done func([]editor.LineRange, bool)) {
	cs := l.clientsFor(b, func(c capabilities) json.RawMessage { return c.FoldingRange })
	if len(cs) == 0 {
		done(nil, false)
		return
	}
	cl := cs[0]
	cl.call("textDocument/foldingRange", map[string]any{"textDocument": map[string]any{"uri": cl.docs[b].uri}},
		func(_ *editor.Context, res json.RawMessage, err error) {
			var rs []struct {
				StartLine int64 `json:"startLine"`
				EndLine   int64 `json:"endLine"`
			}
			if err != nil || json.Unmarshal(res, &rs) != nil {
				done(nil, false)
				return
			}
			out := make([]editor.LineRange, 0, len(rs))
			for _, r := range rs {
				out = append(out, editor.LineRange{First: r.StartLine, Last: r.EndLine})
			}
			done(out, true)
		})
}
