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
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/fold"
	"github.com/jim-ww/vii/internal/toolout"
	"github.com/jim-ww/vii/text"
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
// unbound. Diagnostics navigation (]d [d) is part of the editor.
type Keys struct {
	Hover, Definition, Declaration, TypeDefinition, Implementation, References string
	Rename, CodeAction, Symbols, Format, Complete, ToggleHints                 string
	// WorkspaceSymbols searches symbols in the whole project.
	WorkspaceSymbols string
	// Signature shows signature help in insert mode; it also appears
	// after the server's trigger characters (( and , usually).
	Signature string
}

// Config configures the client. Servers are added with Add, usually by
// language packages.
type Config struct {
	Keys Keys
	// AutoComplete requests completion while typing, after a word
	// character or a trigger character, once typing pauses for
	// CompleteDelay.
	AutoComplete  bool
	CompleteDelay time.Duration
	// MaxCompletions caps the merged completion list.
	MaxCompletions int
	// MaxSize is the largest file sent to language servers: they get the
	// whole text on open, and on every change if they don't sync
	// incrementally.
	MaxSize int64
	// InlayHints shows inlay hints (toggled with Keys.ToggleHints).
	InlayHints bool
	HintStyle  editor.Style
}

// Defaults returns the default configuration, without servers.
func Defaults() Config {
	return Config{
		Keys: Keys{
			Hover: "K", Definition: "gd", Declaration: "gD", TypeDefinition: "grt", Implementation: "gri",
			References: "grr", Rename: "grn", CodeAction: "gra", Symbols: "gO", Format: "<Space>f", Complete: "<C-Space>",
			ToggleHints: "<Space>ih", Signature: "<C-s>", WorkspaceSymbols: "<Space>ss",
		},
		AutoComplete:   true,
		CompleteDelay:  30 * time.Millisecond,
		MaxCompletions: 200,
		MaxSize:        8 << 20,
	}
}

// LSP is the client: one per editor, shared by every package adding
// servers. Its methods give status for status lines.
type LSP struct {
	cfg      Config
	e        *editor.Editor
	clients  map[string]*client // name + root
	byBuf    map[*editor.Buffer][]*client
	hints    bool
	startErr map[string]error // last failed start per server
	quitting bool
	complete struct {
		ids map[*client]int
	}
}

type sharedKey struct{}

// Bundle sets up the client with cfg. It is only needed to change the
// defaults, and must come before packages that add servers.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs the package with this configuration.
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("lsp", func(e *editor.Editor) error {
		if e.HasShared(sharedKey{}) {
			return errors.New("already set up with defaults: put lsp.Bundle before packages adding servers")
		}
		return install(e, cfg)
	})
}

// Of returns the editor's client, setting it up with Defaults if no
// Bundle did.
func Of(e *editor.Editor) *LSP {
	if !e.HasShared(sharedKey{}) {
		if err := e.Use(editor.PackageFunc("lsp", func(e *editor.Editor) error { return install(e, Defaults()) })); err != nil {
			panic(err) // only key conflicts, reported by Bundle in practice
		}
	}
	return e.Shared(sharedKey{}, nil).(*LSP)
}

// Get returns the editor's client, or nil if no package set one up.
func Get(e *editor.Editor) *LSP {
	if !e.HasShared(sharedKey{}) {
		return nil
	}
	return e.Shared(sharedKey{}, nil).(*LSP)
}

func install(e *editor.Editor, cfg Config) error {
	l := &LSP{cfg: cfg, e: e, clients: map[string]*client{}, byBuf: map[*editor.Buffer][]*client{}, hints: cfg.InlayHints, startErr: map[string]error{}}
	e.Shared(sharedKey{}, func() any { return l })
	e.Subscribe(l.event)
	fold.AddSource(e, "lsp", l.folds)
	return l.bind(e)
}

// Add registers a server with the editor's client: it starts for buffers
// of its languages.
func Add(e *editor.Editor, s Server) {
	l := Of(e)
	srv := &s
	e.Contribute(editor.Contribution{
		Name:      srv.Name,
		Languages: srv.Languages,
		When: func(b *editor.Buffer) bool {
			if b.Path == "" {
				return false
			}
			return srv.When == nil || srv.When(findRoot(b.Path, srv.Roots))
		},
		Attach: func(c *editor.Context, b *editor.Buffer) { l.attach(c, srv, b) },
		Health: func(c *editor.Context, b *editor.Buffer) string { return l.health(srv, b) },
	})
}

// health describes srv's state for b in :health.
func (l *LSP) health(srv *Server, b *editor.Buffer) string {
	for _, cl := range l.byBuf[b] {
		if cl.cfg.Name != srv.Name {
			continue
		}
		switch {
		case cl.dead != nil:
			return fmt.Sprintf("✗ %v (log %s)", cl.dead, logPath(srv.Name))
		case !cl.ready:
			return "… starting, root " + toolout.ShortPath(cl.root)
		}
		return "✓ running, root " + toolout.ShortPath(cl.root)
	}
	if err := l.startErr[srv.Name]; err != nil {
		return "✗ " + err.Error()
	}
	if size := b.Text().Size(); l.cfg.MaxSize > 0 && size > l.cfg.MaxSize {
		return "off: the file is over lsp MaxSize"
	}
	return "not started"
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
	if size := b.Text().Size(); l.cfg.MaxSize > 0 && size > l.cfg.MaxSize {
		ctx.Message("%s: %dMB is too large for %s (lsp MaxSize)", b.DisplayName(), size>>20, s.Name)
		return
	}
	root := findRoot(b.Path, s.Roots)
	key := s.Name + "\x00" + root
	c := l.clients[key]
	if c == nil {
		var err error
		if c, err = l.start(ctx, s, root); err != nil {
			l.startErr[s.Name] = err
			ctx.Message("%v", err)
			return
		}
		delete(l.startErr, s.Name)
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
	if has(c.caps.FoldingRange) {
		fold.Refresh(l.e, b)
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
		b.SetDiagnostics("lsp:"+c.cfg.Name, nil)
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
	case editor.Closing:
		l.Shutdown()
	case editor.BufferSaved:
		for _, c := range l.byBuf[ev.Buffer] {
			// Only servers asking for it: some treat an unexpected
			// didSave as fatal.
			save, withText := syncSave(c.caps.Sync)
			if d := c.docs[ev.Buffer]; d != nil && save {
				params := map[string]any{"textDocument": map[string]any{"uri": d.uri}}
				if withText {
					params["text"] = ev.Buffer.Text().String()
				}
				c.notify("textDocument/didSave", params)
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
	}
}

// change sends a didChange: incremental for a single edit (typing),
// the whole text otherwise.
// incrementalChanges returns the edits as LSP content changes when they
// can be expressed against the old text: one edit, or edits in strictly
// descending order that don't overlap (multi-cursor typing), each of
// which leaves the text before it unchanged. nil otherwise.
func incrementalChanges(ev editor.BufferChanged, enc encoding) []map[string]any {
	edits := ev.Edits
	if len(edits) == 0 {
		return nil
	}
	for i := 1; i < len(edits); i++ {
		if edits[i].Off+edits[i].Del > edits[i-1].Off {
			return nil
		}
	}
	// Where each edit's text ends up in the new text: shifted by the
	// edits before it (applied after it, being lower).
	changes := make([]map[string]any, len(edits))
	shift := int64(0)
	for i := len(edits) - 1; i >= 0; i-- {
		e := edits[i]
		ins, err := ev.New.Bytes(e.Off+shift, e.Ins)
		if err != nil {
			return nil
		}
		changes[i] = map[string]any{"range": toRange(ev.Old, e.Off, e.Off+e.Del, enc), "text": string(ins)}
		shift += e.Ins - e.Del
	}
	return changes
}

// fullSyncHold is the size above which full-sync changes are held back
// until typing pauses.
const fullSyncHold = 64 << 10

func (l *LSP) change(c *client, ev editor.BufferChanged) {
	d := c.docs[ev.Buffer]
	if d == nil || c.dead != nil || c.syncKind == 0 { // 0: the server wants no changes
		return
	}
	d.version++
	changes := incrementalChanges(ev, c.enc)
	if c.syncKind != 2 || changes == nil {
		if ev.New.Size() > fullSyncHold {
			// The whole text per keystroke is too much for a large
			// document: send it when typing pauses (or before the next
			// message to this server).
			d.stale = ev.Buffer
			l.e.Context().Debounce("lsp-full-sync", 50*time.Millisecond, func(*editor.Context) {
				for _, cl := range l.clients {
					cl.flushStale()
				}
			})
			return
		}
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
// textFor returns the text of uri for reading: an open buffer's, else
// the file read from disk, without opening a buffer (previews, listings).
func (l *LSP) textFor(uri string) (text.Text, error) {
	if b := l.openBuffer(uri); b != nil {
		return b.Text(), nil
	}
	path := uriToPath(uri)
	if fi, err := os.Stat(path); err != nil {
		return text.Text{}, err
	} else if fi.Size() > 16<<20 {
		return text.Text{}, fmt.Errorf("%s: too large to preview", filepath.Base(path))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return text.Text{}, err
	}
	return text.FromBytes(data), nil
}

// openBuffer returns the buffer showing uri, if one is open.
func (l *LSP) openBuffer(uri string) *editor.Buffer {
	path := uriToPath(uri)
	if rel, err := filepath.Rel(mustWd(), path); err == nil && !strings.HasPrefix(rel, "..") {
		if b := l.e.FindBuffer(rel); b != nil {
			return b
		}
	}
	if b := l.e.FindBuffer(path); b != nil {
		return b
	}
	for _, b := range l.e.Buffers() {
		if b.Path != "" {
			if abs, err := filepath.Abs(b.Path); err == nil && abs == path {
				return b
			}
		}
	}
	return nil
}

func (l *LSP) bufferFor(uri string) (*editor.Buffer, error) {
	if b := l.openBuffer(uri); b != nil {
		return b, nil
	}
	return l.e.OpenFile(uriToPath(uri))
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
	counts := b.DiagnosticCounts()
	s := strings.Join(l.Servers(b), " ")
	if counts[1] > 0 {
		s += fmt.Sprintf(" E:%d", counts[1])
	}
	if counts[2] > 0 {
		s += fmt.Sprintf(" W:%d", counts[2])
	}
	return strings.TrimSpace(s)
}

// FilesChanged tells the running servers whose project holds them that
// files changed on disk outside the editor (generated code, a checkout),
// so they don't keep stale results.
func FilesChanged(e *editor.Editor, paths ...string) {
	l := Get(e)
	if l == nil {
		return
	}
	for _, c := range l.clients {
		var changes []map[string]any
		for _, p := range paths {
			abs, err := filepath.Abs(p)
			if err != nil {
				continue
			}
			if c.root == "" || abs == c.root || strings.HasPrefix(abs, c.root+string(filepath.Separator)) {
				changes = append(changes, map[string]any{"uri": pathToURI(abs), "type": 2})
			}
		}
		if len(changes) > 0 && c.dead == nil {
			c.notify("workspace/didChangeWatchedFiles", map[string]any{"changes": changes})
		}
	}
}

// Servers returns the names of b's servers: "…" marks one starting,
// "*" one reporting progress.
func (l *LSP) Servers(b *editor.Buffer) []string {
	var names []string
	for _, c := range l.byBuf[b] {
		name := c.cfg.Name
		if !c.ready {
			name += "…"
		} else if c.status != "" {
			name += "*"
		}
		names = append(names, name)
	}
	return names
}

// Shutdown asks all servers to exit (call before the editor exits).
func (l *LSP) Shutdown() {
	l.quitting = true
	for _, c := range l.clients {
		c.shutdown()
	}
}
