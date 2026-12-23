// Package lsp is a language server client: diagnostics, completion,
// hover, navigation, rename, code actions, formatting and inlay hints,
// with several servers per buffer.
//
// Servers are contributed to languages: a server starts on the first
// buffer that needs it and serves every buffer of its project root.
// Requests are routed per kind: completion merges all servers, hover asks
// each in turn until one answers, navigation and rename use the first
// server able to.
package lsp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jim-ww/vii/editor"
)

// Server describes a language server.
type Server struct {
	Name    string
	Command []string
	// Languages the server handles (package lang names).
	Languages []string
	// Roots are marker files whose nearest directory is the project
	// root; the buffer's directory if none is found.
	Roots []string
	// When, if set, decides whether to start for a project root (e.g.
	// only when the project uses tailwind).
	When func(root string) bool
	// LanguageID maps a language name to the LSP language id where they
	// differ (tsx → typescriptreact).
	LanguageID map[string]string
	// Settings answer workspace/configuration and are sent once
	// initialized.
	Settings    map[string]any
	InitOptions any
	Env         []string
	// FormatOnSave formats with this server before writing;
	// OrganizeImports runs source.organizeImports first.
	FormatOnSave    bool
	OrganizeImports bool
}

// Keys are the default bindings; an empty string leaves a command
// unbound.
type Keys struct {
	Hover, Definition, Declaration, TypeDefinition, Implementation, References string
	Rename, CodeAction, Symbols, Format, Complete                              string
	NextDiagnostic, PrevDiagnostic, LineDiagnostics, Diagnostics, ToggleHints  string
}

// Config configures the client.
type Config struct {
	Servers []Server
	Keys    Keys
	// AutoComplete requests completion while typing, after a word
	// character or a trigger character, once typing pauses for
	// CompleteDelay.
	AutoComplete  bool
	CompleteDelay time.Duration
	// MaxCompletions caps the merged completion list.
	MaxCompletions int
	// InlayHints shows inlay hints (toggled with Keys.ToggleHints).
	InlayHints bool
	// DiagnosticText shows the first line of each diagnostic at the end
	// of its line.
	DiagnosticText bool
	// Styles and signs per severity (1 error … 4 hint).
	Underline  [5]editor.Style
	Text       [5]editor.Style
	Signs      [5]string
	SignStyles [5]editor.Style
	HintStyle  editor.Style
}

// Defaults returns the default configuration, without servers.
func Defaults() Config {
	c := func(n int) editor.Color { return editor.Color(n + 1) }
	return Config{
		Keys: Keys{
			Hover: "K", Definition: "gd", Declaration: "gD", TypeDefinition: "grt", Implementation: "gri",
			References: "grr", Rename: "grn", CodeAction: "gra", Symbols: "gO", Format: "<Space>f", Complete: "<C-Space>",
			NextDiagnostic: "]d", PrevDiagnostic: "[d", LineDiagnostics: "<Space>q", Diagnostics: "<Space>sd", ToggleHints: "<Space>ih",
		},
		AutoComplete:   true,
		CompleteDelay:  30 * time.Millisecond,
		MaxCompletions: 200,
		InlayHints:     false,
		DiagnosticText: true,
		Underline: [5]editor.Style{
			{}, {Underline: editor.UnderlineCurly, UnderlineColor: c(1)}, {Underline: editor.UnderlineCurly, UnderlineColor: c(3)},
			{Underline: editor.UnderlineDotted, UnderlineColor: c(4)}, {Underline: editor.UnderlineDotted, UnderlineColor: c(8)},
		},
		Text:       [5]editor.Style{{}, {Fg: c(1), Italic: true}, {Fg: c(3), Italic: true}, {Fg: c(4), Italic: true}, {Fg: c(8), Italic: true}},
		Signs:      [5]string{"", "E", "W", "I", "H"},
		SignStyles: [5]editor.Style{{}, {Fg: c(1), Bold: true}, {Fg: c(3), Bold: true}, {Fg: c(4)}, {Fg: c(8)}},
		HintStyle:  editor.Style{Fg: c(8), Italic: true},
	}
}

// LSP is the client package. Use it as an editor.Package; its methods
// give status for status lines.
type LSP struct {
	cfg      Config
	e        *editor.Editor
	clients  map[string]*client // name + root
	byBuf    map[*editor.Buffer][]*client
	diags    map[*editor.Buffer]map[*client][]diag
	hints    bool
	quitting bool
	complete struct {
		ids map[*client]int
	}
}

// New returns the client package.
func New(cfg Config) *LSP {
	return &LSP{cfg: cfg, clients: map[string]*client{}, byBuf: map[*editor.Buffer][]*client{},
		diags: map[*editor.Buffer]map[*client][]diag{}, hints: cfg.InlayHints}
}

func (l *LSP) Name() string { return "lsp" }

// Install contributes the servers and binds the keys.
func (l *LSP) Install(e *editor.Editor) error {
	l.e = e
	for i := range l.cfg.Servers {
		s := &l.cfg.Servers[i]
		e.Contribute(editor.Contribution{
			Name:      s.Name,
			Languages: s.Languages,
			When: func(b *editor.Buffer) bool {
				if b.Path == "" {
					return false
				}
				return s.When == nil || s.When(findRoot(b.Path, s.Roots))
			},
			Attach: func(c *editor.Context, b *editor.Buffer) { l.attach(c, s, b) },
		})
	}
	e.Subscribe(l.event)
	return l.bind(e)
}

// findRoot returns the nearest directory above path holding one of the
// markers, or path's directory.
func findRoot(path string, markers []string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Dir(path)
	}
	dir := filepath.Dir(abs)
	for d := dir; ; d = filepath.Dir(d) {
		for _, m := range markers {
			if _, err := os.Stat(filepath.Join(d, m)); err == nil {
				return d
			}
		}
		if p := filepath.Dir(d); p == d {
			return dir
		}
	}
}

// FileExists reports whether root contains one of the named files (for
// Server.When).
func FileExists(root string, names ...string) bool {
	for _, n := range names {
		if _, err := os.Stat(filepath.Join(root, n)); err == nil {
			return true
		}
	}
	return false
}

// FileContains reports whether root/name contains s.
func FileContains(root, name, s string) bool {
	b, err := os.ReadFile(filepath.Join(root, name))
	return err == nil && strings.Contains(string(b), s)
}

// attach starts (or reuses) the server for b's root and opens b in it.
func (l *LSP) attach(ctx *editor.Context, s *Server, b *editor.Buffer) {
	root := findRoot(b.Path, s.Roots)
	key := s.Name + "\x00" + root
	c := l.clients[key]
	if c == nil {
		var err error
		if c, err = l.start(ctx, s, root); err != nil {
			ctx.Message("%v", err)
			return
		}
		l.clients[key] = c
	}
	if !slices.Contains(l.byBuf[b], c) {
		l.byBuf[b] = append(l.byBuf[b], c)
	}
	c.whenReady(func() { l.open(c, b) })
}

func (l *LSP) languageID(c *client, b *editor.Buffer) string {
	name := b.Language().Name
	if id, ok := c.cfg.LanguageID[name]; ok {
		return id
	}
	switch name {
	case "tsx":
		return "typescriptreact"
	case "jsx":
		return "javascriptreact"
	case "bash", "zsh":
		return "shellscript"
	}
	return name
}

func (l *LSP) open(c *client, b *editor.Buffer) {
	if c.docs[b] != nil || c.dead != nil {
		return
	}
	d := &document{uri: pathToURI(b.Path), version: 1, lang: l.languageID(c, b)}
	c.docs[b] = d
	c.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{
		"uri": d.uri, "languageId": d.lang, "version": d.version, "text": b.Text().String(),
	}})
	if l.hints {
		l.requestHints(b)
	}
}

// started runs when a server finished initializing.
func (l *LSP) started(ctx *editor.Context, c *client, took time.Duration) {
	if took > 2*time.Second {
		ctx.Message("%s ready after %v", c.cfg.Name, took.Round(100*time.Millisecond))
	}
}

// forget drops a dead client.
func (l *LSP) forget(ctx *editor.Context, c *client) {
	for k, x := range l.clients {
		if x == c {
			delete(l.clients, k)
		}
	}
	for b, cs := range l.byBuf {
		l.byBuf[b] = slices.DeleteFunc(cs, func(x *client) bool { return x == c })
		if l.diags[b] != nil {
			for _, d := range l.diags[b][c] {
				b.Marks().Remove(d.marks[0])
				b.Marks().Remove(d.marks[1])
			}
			delete(l.diags[b], c)
			l.showDiagnostics(b)
		}
		b.ClearDecorations("hints:" + c.cfg.Name)
	}
}

// event keeps servers in sync with buffers.
func (l *LSP) event(ctx *editor.Context, ev editor.Event) {
	switch ev := ev.(type) {
	case editor.BufferChanged:
		for _, c := range l.byBuf[ev.Buffer] {
			l.change(c, ev)
		}
		l.changed(ctx, ev)
	case editor.BufferSaved:
		for _, c := range l.byBuf[ev.Buffer] {
			if d := c.docs[ev.Buffer]; d != nil {
				c.notify("textDocument/didSave", map[string]any{"textDocument": map[string]any{"uri": d.uri}})
			}
		}
	case editor.BufferClosed:
		for _, c := range l.byBuf[ev.Buffer] {
			if d := c.docs[ev.Buffer]; d != nil {
				c.notify("textDocument/didClose", map[string]any{"textDocument": map[string]any{"uri": d.uri}})
				delete(c.docs, ev.Buffer)
			}
		}
		delete(l.byBuf, ev.Buffer)
		delete(l.diags, ev.Buffer)
	}
}

// change sends a didChange: incremental for a single edit (typing),
// the whole text otherwise.
func (l *LSP) change(c *client, ev editor.BufferChanged) {
	d := c.docs[ev.Buffer]
	if d == nil || c.dead != nil {
		return
	}
	d.version++
	var changes []map[string]any
	if c.syncKind == 2 && len(ev.Edits) == 1 {
		e := ev.Edits[0]
		ins, _ := ev.New.Bytes(e.Off, e.Ins)
		changes = []map[string]any{{"range": toRange(ev.Old, e.Off, e.Off+e.Del, c.enc), "text": string(ins)}}
	} else {
		changes = []map[string]any{{"text": ev.New.String()}}
	}
	c.notify("textDocument/didChange", map[string]any{
		"textDocument":   map[string]any{"uri": d.uri, "version": d.version},
		"contentChanges": changes,
	})
}

// serverRequest answers requests the server sends.
func (l *LSP) serverRequest(ctx *editor.Context, c *client, m message) {
	switch m.Method {
	case "workspace/configuration":
		var p struct {
			Items []struct {
				Section string `json:"section"`
			} `json:"items"`
		}
		json.Unmarshal(m.Params, &p)
		out := make([]any, len(p.Items))
		for i, it := range p.Items {
			out[i] = settingsSection(c.cfg.Settings, it.Section)
		}
		c.reply(m.ID, out)
	case "workspace/applyEdit":
		var p struct {
			Edit WorkspaceEdit `json:"edit"`
		}
		json.Unmarshal(m.Params, &p)
		err := l.applyWorkspaceEdit(ctx, c, p.Edit)
		c.reply(m.ID, map[string]any{"applied": err == nil})
	case "workspace/workspaceFolders":
		c.reply(m.ID, []map[string]any{{"uri": pathToURI(c.root), "name": filepath.Base(c.root)}})
	default: // registerCapability, workDoneProgress/create, showMessageRequest, …
		c.reply(m.ID, nil)
	}
}

// settingsSection returns a dotted section of the settings, or all of
// them for an empty section.
func settingsSection(settings map[string]any, section string) any {
	if section == "" {
		return settings
	}
	var cur any = settings
	for part := range strings.SplitSeq(section, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[part]
	}
	return cur
}

func (l *LSP) notification(ctx *editor.Context, c *client, m message) {
	switch m.Method {
	case "textDocument/publishDiagnostics":
		var p struct {
			URI         string       `json:"uri"`
			Diagnostics []Diagnostic `json:"diagnostics"`
		}
		if json.Unmarshal(m.Params, &p) == nil {
			l.publish(c, p.URI, p.Diagnostics)
		}
	case "window/showMessage":
		var p struct {
			Type    int    `json:"type"`
			Message string `json:"message"`
		}
		if json.Unmarshal(m.Params, &p) == nil && p.Type <= 2 {
			ctx.Message("%s: %s", c.cfg.Name, firstLine(p.Message))
		}
	case "$/progress":
		var p struct {
			Value struct {
				Kind    string `json:"kind"`
				Title   string `json:"title"`
				Message string `json:"message"`
			} `json:"value"`
		}
		if json.Unmarshal(m.Params, &p) == nil {
			if p.Value.Kind == "end" {
				c.status = ""
			} else if t := p.Value.Title + " " + p.Value.Message; strings.TrimSpace(t) != "" {
				c.status = strings.TrimSpace(t)
			}
		}
	}
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return s
}

// bufferFor returns the open buffer for a URI, opening the file if
// needed (for edits and jumps into files not open yet).
func (l *LSP) bufferFor(uri string) (*editor.Buffer, error) {
	path := uriToPath(uri)
	if rel, err := filepath.Rel(mustWd(), path); err == nil && !strings.HasPrefix(rel, "..") {
		if b := l.e.FindBuffer(rel); b != nil {
			return b, nil
		}
	}
	if b := l.e.FindBuffer(path); b != nil {
		return b, nil
	}
	for _, b := range l.e.Buffers() {
		if b.Path != "" {
			if abs, err := filepath.Abs(b.Path); err == nil && abs == path {
				return b, nil
			}
		}
	}
	return l.e.OpenFile(path)
}

func mustWd() string {
	wd, _ := os.Getwd()
	return wd
}

// clientsFor returns the buffer's ready clients, optionally only those
// with a capability.
func (l *LSP) clientsFor(b *editor.Buffer, capability func(capabilities) json.RawMessage) []*client {
	var out []*client
	for _, c := range l.byBuf[b] {
		if c.ready && c.dead == nil && c.docs[b] != nil && (capability == nil || has(capability(c.caps))) {
			out = append(out, c)
		}
	}
	return out
}

// Status describes a buffer's servers and diagnostics for a status
// line: "gopls … E:1 W:2".
func (l *LSP) Status(b *editor.Buffer) string {
	var parts []string
	for _, c := range l.byBuf[b] {
		name := c.cfg.Name
		if !c.ready {
			name += "…"
		} else if c.status != "" {
			name += "*"
		}
		parts = append(parts, name)
	}
	counts := [5]int{}
	for _, ds := range l.diags[b] {
		for _, d := range ds {
			counts[min(max(d.severity, 1), 4)]++
		}
	}
	s := strings.Join(parts, " ")
	if counts[1] > 0 {
		s += fmt.Sprintf(" E:%d", counts[1])
	}
	if counts[2] > 0 {
		s += fmt.Sprintf(" W:%d", counts[2])
	}
	return strings.TrimSpace(s)
}

// Shutdown asks all servers to exit (call before the editor exits).
func (l *LSP) Shutdown() {
	l.quitting = true
	for _, c := range l.clients {
		c.shutdown()
	}
}
