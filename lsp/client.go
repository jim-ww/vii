package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jim-ww/vii/editor"
)

// client is one running language server for one project root. All
// fields are owned by the main loop; a writer goroutine sends messages
// and a Stream task reads them.
type client struct {
	l      *LSP
	cfg    *Server
	root   string
	cmd    *exec.Cmd
	log    io.WriteCloser // the server's stderr
	out    *outbox
	nextID int
	// pending maps request ids to their callbacks.
	pending map[int]func(c *editor.Context, result json.RawMessage, err error)

	ready    bool     // initialized
	queue    []func() // run once initialized
	dead     error
	enc      encoding
	caps     capabilities
	syncKind int
	docs     map[*editor.Buffer]*document
	status   string // work in progress, from $/progress
}

type document struct {
	uri     string
	version int
	lang    string
	// stale: the server lacks the latest text (full sync of a large
	// document, sent when typing pauses or before the next message).
	stale *editor.Buffer
}

type capabilities struct {
	Completion     json.RawMessage `json:"completionProvider"`
	Hover          json.RawMessage `json:"hoverProvider"`
	Definition     json.RawMessage `json:"definitionProvider"`
	Declaration    json.RawMessage `json:"declarationProvider"`
	TypeDefinition json.RawMessage `json:"typeDefinitionProvider"`
	Implementation json.RawMessage `json:"implementationProvider"`
	WorkspaceSyms  json.RawMessage `json:"workspaceSymbolProvider"`
	References     json.RawMessage `json:"referencesProvider"`
	Rename         json.RawMessage `json:"renameProvider"`
	CodeAction     json.RawMessage `json:"codeActionProvider"`
	Formatting     json.RawMessage `json:"documentFormattingProvider"`
	Symbols        json.RawMessage `json:"documentSymbolProvider"`
	InlayHint      json.RawMessage `json:"inlayHintProvider"`
	SignatureHelp  json.RawMessage `json:"signatureHelpProvider"`
	FoldingRange   json.RawMessage `json:"foldingRangeProvider"`
	Sync           json.RawMessage `json:"textDocumentSync"`
	Encoding       string          `json:"positionEncoding"`
}

// has reports whether a capability is present and not false.
func has(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	return s != "" && s != "false" && s != "null"
}

// signatureTriggers returns the characters that request signature help.
func (c capabilities) signatureTriggers() []string {
	var p struct {
		TriggerCharacters   []string `json:"triggerCharacters"`
		RetriggerCharacters []string `json:"retriggerCharacters"`
	}
	json.Unmarshal(c.SignatureHelp, &p)
	return append(p.TriggerCharacters, p.RetriggerCharacters...)
}

// triggerCharacters returns the completion trigger characters.
func (c capabilities) triggerCharacters() []string {
	var p struct {
		TriggerCharacters []string `json:"triggerCharacters"`
	}
	json.Unmarshal(c.Completion, &p)
	return p.TriggerCharacters
}

// start launches the server and sends initialize. Messages are handled on
// the main loop as they arrive.
func (l *LSP) start(ctx *editor.Context, cfg *Server, root string) (*client, error) {
	if len(cfg.Command) == 0 {
		return nil, fmt.Errorf("%s: no command", cfg.Name)
	}
	cmd := exec.Command(cfg.Command[0], cfg.Command[1:]...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), cfg.Env...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	log := logFile(cfg.Name)
	cmd.Stderr = log
	if err := cmd.Start(); err != nil {
		log.Close()
		return nil, fmt.Errorf("%s: %w", cfg.Name, err)
	}
	c := &client{l: l, cfg: cfg, root: root, cmd: cmd, log: log, out: newOutbox(),
		pending: map[int]func(*editor.Context, json.RawMessage, error){}, docs: map[*editor.Buffer]*document{}, syncKind: 2}
	go c.out.run(stdin)
	editor.Stream(ctx, editor.TaskOptions{Name: cfg.Name, Source: "lsp", Timeout: -1},
		func(ctx context.Context, emit func([]byte)) error {
			r := bufio.NewReaderSize(stdout, 1<<16)
			for {
				msg, err := readMessage(r)
				if err != nil {
					if err == io.EOF {
						err = cmd.Wait()
						if err == nil {
							err = fmt.Errorf("exited")
						}
					}
					return err
				}
				emit(msg)
			}
		},
		func(ctx *editor.Context, msg []byte) { c.receive(ctx, msg) },
		func(ctx *editor.Context, err error) { c.exited(ctx, err) })
	c.initialize(ctx)
	return c, nil
}

// logFile returns where a server's stderr goes.
func logFile(name string) io.WriteCloser {
	discard := nopCloser{io.Discard}
	path := logPath(name)
	if path == "" {
		return discard
	}
	os.MkdirAll(filepath.Dir(path), 0o755)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return discard
	}
	return f
}

type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }

func (c *client) send(v any) {
	if c.dead != nil {
		return
	}
	msg, err := frame(v)
	if err != nil {
		return
	}
	c.out.put(msg)
}

// outbox is an unbounded, ordered queue of messages for the writer
// goroutine, so the main loop never blocks on a slow server.
type outbox struct {
	mu     sync.Mutex
	q      [][]byte
	closed bool
	wake   chan struct{}
}

func newOutbox() *outbox { return &outbox{wake: make(chan struct{}, 1)} }

func (o *outbox) put(msg []byte) {
	o.mu.Lock()
	o.q = append(o.q, msg)
	o.mu.Unlock()
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

func (o *outbox) close() {
	o.mu.Lock()
	o.closed = true
	o.mu.Unlock()
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

// run writes queued messages until closed.
func (o *outbox) run(w io.WriteCloser) {
	defer w.Close()
	for range o.wake {
		o.mu.Lock()
		q, closed := o.q, o.closed
		o.q = nil
		o.mu.Unlock()
		for _, msg := range q {
			if _, err := w.Write(msg); err != nil {
				return
			}
		}
		if closed {
			return
		}
	}
}

// call sends a request; done runs on the main loop with the result.
// It returns the request id (for cancel).
func (c *client) call(method string, params any, done func(ctx *editor.Context, result json.RawMessage, err error)) int {
	c.flushStale()
	c.nextID++
	id := c.nextID
	if done != nil {
		c.pending[id] = done
	}
	c.send(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	return id
}

// cancel drops a request's callback and tells the server.
func (c *client) cancel(id int) {
	if _, ok := c.pending[id]; ok {
		delete(c.pending, id)
		c.notify("$/cancelRequest", map[string]any{"id": id})
	}
}

func (c *client) notify(method string, params any) {
	c.flushStale()
	c.send(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

func (c *client) reply(id json.RawMessage, result any) {
	c.send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

// flushStale sends the text of documents whose full-sync changes were
// held back, so the server sees it before anything else.
func (c *client) flushStale() {
	for _, d := range c.docs {
		if b := d.stale; b != nil {
			d.stale = nil
			c.send(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didChange", "params": map[string]any{
				"textDocument":   map[string]any{"uri": d.uri, "version": d.version},
				"contentChanges": []map[string]any{{"text": b.Text().String()}},
			}})
		}
	}
}

// whenReady runs fn now if the server is initialized, else afterwards.
func (c *client) whenReady(fn func()) {
	if c.ready {
		fn()
		return
	}
	c.queue = append(c.queue, fn)
}

func (c *client) receive(ctx *editor.Context, raw []byte) {
	var m message
	if err := json.Unmarshal(raw, &m); err != nil {
		return
	}
	switch {
	case m.Method == "" && len(m.ID) > 0: // response
		id, err := strconv.Atoi(strings.Trim(string(m.ID), `"`))
		if err != nil {
			return
		}
		done := c.pending[id]
		delete(c.pending, id)
		if done == nil {
			return
		}
		var rerr error
		if m.Error != nil {
			rerr = m.Error
		}
		done(ctx, m.Result, rerr)
	case len(m.ID) > 0: // request from the server
		c.l.serverRequest(ctx, c, m)
	default:
		c.l.notification(ctx, c, m)
	}
}

func (c *client) exited(ctx *editor.Context, err error) {
	if c.dead == nil {
		c.dead = err
		if err == nil {
			c.dead = fmt.Errorf("exited")
		}
	}
	c.out.close()
	c.log.Close()
	c.l.forget(ctx, c)
	// Fail what was waiting for an answer (a save waiting on a format,
	// say) before the exit message, so the message stays.
	pending := c.pending
	c.pending = map[int]func(*editor.Context, json.RawMessage, error){}
	for _, id := range slices.Sorted(maps.Keys(pending)) {
		pending[id](ctx, nil, c.dead)
	}
	if !c.l.quitting {
		ctx.Message("%s: %v (log: %s)", c.cfg.Name, c.dead, logPath(c.cfg.Name))
	}
}

func (c *client) initialize(ctx *editor.Context) {
	params := map[string]any{
		"processId":        os.Getpid(),
		"clientInfo":       map[string]any{"name": "vii"},
		"rootUri":          pathToURI(c.root),
		"rootPath":         c.root,
		"workspaceFolders": []map[string]any{{"uri": pathToURI(c.root), "name": filepath.Base(c.root)}},
		"capabilities": map[string]any{
			"general": map[string]any{"positionEncodings": []string{"utf-8", "utf-16"}},
			"textDocument": map[string]any{
				"synchronization": map[string]any{"didSave": true, "dynamicRegistration": false},
				"completion": map[string]any{
					"completionItem": map[string]any{"snippetSupport": true, "documentationFormat": []string{"markdown", "plaintext"}, "labelDetailsSupport": true},
					"contextSupport": true,
				},
				"hover":          map[string]any{"contentFormat": []string{"markdown", "plaintext"}},
				"definition":     map[string]any{"linkSupport": true},
				"declaration":    map[string]any{"linkSupport": true},
				"typeDefinition": map[string]any{"linkSupport": true},
				"implementation": map[string]any{"linkSupport": true},
				"references":     map[string]any{},
				"rename":         map[string]any{},
				"codeAction": map[string]any{
					"codeActionLiteralSupport": map[string]any{"codeActionKind": map[string]any{"valueSet": []string{
						"", "quickfix", "refactor", "refactor.extract", "refactor.inline", "refactor.rewrite", "source", "source.organizeImports", "source.fixAll",
					}}},
					"resolveSupport": map[string]any{"properties": []string{"edit"}},
				},
				"formatting":         map[string]any{},
				"documentSymbol":     map[string]any{"hierarchicalDocumentSymbolSupport": true},
				"publishDiagnostics": map[string]any{},
				"inlayHint":          map[string]any{},
				"foldingRange":       map[string]any{"lineFoldingOnly": true},
				"signatureHelp":      map[string]any{"signatureInformation": map[string]any{"documentationFormat": []string{"plaintext"}}},
			},
			"workspace": map[string]any{
				"applyEdit":              true,
				"workspaceEdit":          map[string]any{"documentChanges": true},
				"configuration":          true,
				"workspaceFolders":       true,
				"didChangeConfiguration": map[string]any{"dynamicRegistration": false},
			},
			"window": map[string]any{"workDoneProgress": true, "showMessage": map[string]any{}},
		},
	}
	if c.cfg.InitOptions != nil {
		params["initializationOptions"] = c.cfg.InitOptions
	}
	start := time.Now()
	c.call("initialize", params, func(ctx *editor.Context, result json.RawMessage, err error) {
		if err != nil {
			ctx.Message("%s: initialize: %v", c.cfg.Name, err)
			return
		}
		var r struct {
			Capabilities capabilities `json:"capabilities"`
		}
		json.Unmarshal(result, &r)
		c.caps = r.Capabilities
		if c.caps.Encoding == "utf-8" {
			c.enc = utf8enc
		}
		c.syncKind = syncKind(c.caps.Sync)
		c.notify("initialized", map[string]any{})
		if c.cfg.Settings != nil {
			c.notify("workspace/didChangeConfiguration", map[string]any{"settings": c.cfg.Settings})
		}
		c.ready = true
		for _, fn := range c.queue {
			fn()
		}
		c.queue = nil
		c.l.started(ctx, c, time.Since(start))
	})
}

// syncKind reads textDocumentSync: a number or an object with change.
func syncKind(raw json.RawMessage) int {
	var n int
	if json.Unmarshal(raw, &n) == nil {
		return n
	}
	var o struct {
		Change int `json:"change"`
	}
	if json.Unmarshal(raw, &o) == nil {
		return o.Change
	}
	return 1
}

// syncSave reads whether textDocumentSync asks for didSave, and with the
// text.
func syncSave(raw json.RawMessage) (save, text bool) {
	var o struct {
		Save json.RawMessage `json:"save"`
	}
	if json.Unmarshal(raw, &o) != nil || !has(o.Save) {
		return false, false
	}
	var opts struct {
		IncludeText bool `json:"includeText"`
	}
	json.Unmarshal(o.Save, &opts)
	return true, opts.IncludeText
}

// shutdown asks the server to exit.
func (c *client) shutdown() {
	if c.dead != nil {
		return
	}
	c.call("shutdown", nil, func(*editor.Context, json.RawMessage, error) {
		c.notify("exit", nil)
	})
}

// logPath is the file a server's stderr goes to.
func logPath(name string) string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "vii", "lsp-"+name+".log")
}
