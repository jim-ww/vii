package lsp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/fold"
	"github.com/jim-ww/vii/lang"
	"github.com/jim-ww/vii/osfs"
	"github.com/jim-ww/vii/text"
)

func TestPositions(t *testing.T) {
	tx := text.FromBytes([]byte("aé𝄞b\nxy"))
	// é is 2 bytes / 1 UTF-16 unit; 𝄞 is 4 bytes / 2 units.
	for _, tt := range []struct {
		off int64
		u16 Position
		u8  Position
	}{
		{0, Position{0, 0}, Position{0, 0}},
		{3, Position{0, 2}, Position{0, 3}},
		{7, Position{0, 4}, Position{0, 7}},
		{8, Position{0, 5}, Position{0, 8}},
		{10, Position{1, 1}, Position{1, 1}},
	} {
		if got := toPosition(tx, tt.off, utf16); got != tt.u16 {
			t.Errorf("utf16 toPosition(%d) = %v, want %v", tt.off, got, tt.u16)
		}
		if got := toPosition(tx, tt.off, utf8enc); got != tt.u8 {
			t.Errorf("utf8 toPosition(%d) = %v, want %v", tt.off, got, tt.u8)
		}
		if got := toOffset(tx, tt.u16, utf16); got != tt.off {
			t.Errorf("utf16 toOffset(%v) = %d, want %d", tt.u16, got, tt.off)
		}
		if got := toOffset(tx, tt.u8, utf8enc); got != tt.off {
			t.Errorf("utf8 toOffset(%v) = %d, want %d", tt.u8, got, tt.off)
		}
	}
	if got := toOffset(tx, Position{0, 99}, utf16); got != 8 {
		t.Errorf("past line end: %d", got)
	}
	if got := toOffset(tx, Position{9, 0}, utf16); got != tx.Size() {
		t.Errorf("past text end: %d", got)
	}
}

func TestSnippets(t *testing.T) {
	for in, want := range map[string]struct {
		text      string
		cursor, n int
	}{
		"fmt.Println(${1:a}, $2)$0":   {"fmt.Println(a, )", 12, 1},
		"func ${1:name}() {\n\t$0\n}": {"func name() {\n\t\n}", 5, 4},
		"${1|one,two|}":               {"one", 0, 0},
		"plain":                       {"plain", -1, 0},
		`a\$b$0`:                      {"a$b", 3, 0},
		"${TM_FILENAME:x}$0":          {"x", 1, 0},
	} {
		got, cur, n := expandSnippet(in)
		if got != want.text || cur != want.cursor || n != want.n {
			t.Errorf("expandSnippet(%q) = %q, %d, %d; want %q, %d, %d", in, got, cur, n, want.text, want.cursor, want.n)
		}
	}
}

func TestDecode(t *testing.T) {
	locs := decodeLocations(json.RawMessage(`[{"targetUri":"file:///a","targetRange":{},"targetSelectionRange":{"start":{"line":3,"character":1},"end":{"line":3,"character":2}}}]`))
	if len(locs) != 1 || locs[0].URI != "file:///a" || locs[0].Range.Start.Line != 3 {
		t.Fatalf("location link: %+v", locs)
	}
	if locs := decodeLocations(json.RawMessage(`{"uri":"file:///b","range":{}}`)); len(locs) != 1 {
		t.Fatalf("single location: %+v", locs)
	}
	if locs := decodeLocations(json.RawMessage(`null`)); len(locs) != 0 {
		t.Fatal("null")
	}
	if items := decodeCompletion(json.RawMessage(`{"isIncomplete":false,"items":[{"label":"x"}]}`)); len(items) != 1 {
		t.Fatal("completion list")
	}
	if got := markupText(json.RawMessage(`{"kind":"markdown","value":"` + "```go\\nfunc F()\\n```\\ndoc" + `"}`)); got != "func F()\ndoc" {
		t.Fatalf("markup %q", got)
	}
	if got := pathToURI("/a b/c.go"); got != "file:///a%20b/c.go" {
		t.Fatalf("uri %q", got)
	}
	if got := uriToPath("file:///a%20b/c.go"); got != "/a b/c.go" {
		t.Fatalf("path %q", got)
	}
}

// TestMain runs the test binary as a fake language server when asked.
func TestMain(m *testing.M) {
	if os.Getenv("VII_FAKE_LSP") == "1" {
		fakeServer()
		return
	}
	os.Exit(m.Run())
}

// fakeServer implements just enough of a language server: diagnostics
// for lines containing "bad", hover, definition, completion, formatting
// and rename.
func fakeServer() {
	r := bufio.NewReader(os.Stdin)
	w := os.Stdout
	send := func(v any) {
		b, _ := frame(v)
		w.Write(b)
	}
	docs := map[string]string{}
	publish := func(uri string) {
		var diags []map[string]any
		for i, line := range strings.Split(docs[uri], "\n") {
			if j := strings.Index(line, "bad"); j >= 0 {
				diags = append(diags, map[string]any{
					"range":    map[string]any{"start": map[string]any{"line": i, "character": j}, "end": map[string]any{"line": i, "character": j + 3}},
					"severity": 1, "message": "bad thing", "source": "fake",
				})
			}
		}
		if diags == nil {
			diags = []map[string]any{}
		}
		send(map[string]any{"jsonrpc": "2.0", "method": "textDocument/publishDiagnostics", "params": map[string]any{"uri": uri, "diagnostics": diags}})
	}
	for {
		raw, err := readMessage(r)
		if err != nil {
			return
		}
		var m message
		json.Unmarshal(raw, &m)
		var p map[string]any
		json.Unmarshal(m.Params, &p)
		reply := func(result any) {
			send(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result})
		}
		uriOf := func() string {
			td, _ := p["textDocument"].(map[string]any)
			s, _ := td["uri"].(string)
			return s
		}
		switch m.Method {
		case "initialize":
			if os.Getenv("VII_FAKE_SYNC") == "2" {
				// Incremental sync in UTF-16 positions, like most servers.
				reply(map[string]any{"capabilities": map[string]any{"textDocumentSync": 2}})
				break
			}
			reply(map[string]any{"capabilities": map[string]any{
				"textDocumentSync": 1, "hoverProvider": true, "definitionProvider": true,
				"completionProvider":         map[string]any{"triggerCharacters": []string{"."}},
				"documentFormattingProvider": true, "renameProvider": true, "positionEncoding": "utf-8",
				"signatureHelpProvider":   map[string]any{"triggerCharacters": []string{"("}},
				"workspaceSymbolProvider": true, "foldingRangeProvider": true,
			}})
		case "vii/doc":
			reply(docs[uriOf()])
		case "vii/die":
			os.Exit(1)
		case "textDocument/didOpen":
			td := p["textDocument"].(map[string]any)
			docs[td["uri"].(string)] = td["text"].(string)
			publish(td["uri"].(string))
		case "textDocument/didChange":
			for _, ch := range p["contentChanges"].([]any) {
				ch := ch.(map[string]any)
				r, ok := ch["range"].(map[string]any)
				if !ok {
					docs[uriOf()] = ch["text"].(string)
					continue
				}
				doc := docs[uriOf()]
				start, end := utf16Offset(doc, r["start"].(map[string]any)), utf16Offset(doc, r["end"].(map[string]any))
				docs[uriOf()] = doc[:start] + ch["text"].(string) + doc[end:]
			}
			publish(uriOf())
		case "textDocument/signatureHelp":
			reply(map[string]any{"signatures": []map[string]any{{"label": "hello(a int, b string)", "parameters": []map[string]any{{"label": []int{6, 11}}, {"label": "b string"}}}}, "activeParameter": 1})
		case "workspace/symbol":
			var syms []map[string]any
			for uri, doc := range docs {
				for i, line := range strings.Split(doc, "\n") {
					if j := strings.Index(line, "func "+p["query"].(string)); j >= 0 {
						syms = append(syms, map[string]any{"name": strings.TrimPrefix(strings.Fields(line[j:])[1], ""), "kind": 12,
							"location": map[string]any{"uri": uri, "range": map[string]any{"start": map[string]any{"line": i, "character": j + 5}, "end": map[string]any{"line": i, "character": j + 10}}}})
					}
				}
			}
			reply(syms)
		case "textDocument/foldingRange":
			reply([]map[string]any{{"startLine": 0, "endLine": 1}})
		case "textDocument/hover":
			reply(map[string]any{"contents": map[string]any{"kind": "markdown", "value": "```go\nfunc hello()\n```"}})
		case "textDocument/definition":
			reply([]map[string]any{{"uri": uriOf(), "range": map[string]any{"start": map[string]any{"line": 0, "character": 0}, "end": map[string]any{"line": 0, "character": 1}}}})
		case "textDocument/completion":
			reply(map[string]any{"items": []map[string]any{
				{"label": "Println", "kind": 3, "insertText": "Println(${1:a})$0", "insertTextFormat": 2},
				{"label": "Printf", "kind": 3},
			}})
		case "textDocument/formatting":
			reply([]map[string]any{{"range": map[string]any{"start": map[string]any{"line": 0, "character": 0}, "end": map[string]any{"line": 0, "character": 0}}, "newText": "// formatted\n"}})
		case "textDocument/rename":
			reply(map[string]any{"changes": map[string]any{uriOf(): []map[string]any{{
				"range": map[string]any{"start": map[string]any{"line": 1, "character": 5}, "end": map[string]any{"line": 1, "character": 10}}, "newText": p["newName"],
			}}}})
		case "shutdown":
			reply(nil)
		case "exit":
			return
		default:
			if len(m.ID) > 0 {
				reply(nil)
			}
		}
	}
}

// harness opens path in an editor with the fake server attached.
func harness(t *testing.T, content string, cfg func(*Config)) (*editor.Editor, *LSP) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "main.go")
	os.WriteFile(path, []byte(content), 0o644)
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module x\n"), 0o644)
	exe, _ := os.Executable()
	c := Defaults()
	c.CompleteDelay = time.Millisecond
	srv := Server{Name: "fake", Command: []string{exe}, Languages: []string{"go"}, Roots: []string{"go.mod"}, Env: []string{"VII_FAKE_LSP=1"}, FormatOnSave: true}
	if cfg != nil {
		cfg(&c)
	}
	b, err := editor.OpenBuffer(osfs.FS{}, path)
	if err != nil {
		t.Fatal(err)
	}
	e := editor.New(b)
	e.FS = osfs.FS{}
	fake := editor.PackageFunc("fake", func(e *editor.Editor) error { Add(e, srv); return nil })
	if err := e.Use(lang.Bundle(), c.Bundle(), fake); err != nil {
		t.Fatal(err)
	}
	l := Of(e)
	t.Cleanup(func() { l.Shutdown() })
	return e, l
}

// wait runs main-loop callbacks until cond holds.
func wait(t *testing.T, e *editor.Editor, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s (message %q)", what, e.Message())
		}
		select {
		case <-e.Wake():
			e.RunPosted()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func press(t *testing.T, e *editor.Editor, keys string) {
	t.Helper()
	ks, err := editor.ParseKeys(keys)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range ks {
		e.Handle(k)
	}
}

func TestFakeServer(t *testing.T) {
	e, l := harness(t, "package main\nfunc hello() {}\n// bad\n", nil)
	b := e.Window().Buffer()
	wait(t, e, "diagnostics", func() bool { return strings.Contains(l.Status(b), "E:1") })
	if got := l.Status(b); got != "fake E:1" {
		t.Fatalf("status %q", got)
	}
	// The diagnostic renders as an underline and end-of-line text.
	g := editor.NewGrid(40, 8)
	e.Render(g)
	if row := strings.Split(g.String(), "\n")[2]; !strings.Contains(row, "■ bad thing") {
		t.Fatalf("diagnostic text missing: %q", row)
	}
	if g.Cell(3, 2).Style.Underline != editor.UnderlineCurly {
		t.Fatal("diagnostic not underlined")
	}
	// Fixing the line clears it (full sync).
	press(t, e, "Gdd")
	wait(t, e, "cleared diagnostics", func() bool { return !strings.Contains(l.Status(b), "E:") })

	// Folds from the server.
	if err := e.Use(fold.Config{Method: "lsp"}.Bundle()); err != nil {
		t.Fatal(err)
	}
	wait(t, e, "lsp folds", func() bool {
		g := editor.NewGrid(40, 8)
		e.Render(g)
		return strings.Contains(g.String(), "··· 2 lines")
	})
	press(t, e, ":set fdm=manual<CR>zR")

	// Hover.
	press(t, e, "ggK")
	wait(t, e, "hover", func() bool {
		g := editor.NewGrid(40, 8)
		e.Render(g)
		return strings.Contains(g.String(), "func hello()")
	})
	press(t, e, "<Esc>")

	// Definition jumps.
	press(t, e, "jgd")
	wait(t, e, "definition", func() bool { return e.Window().Selections()[0].Head == 0 })

	// Completion with a snippet.
	press(t, e, "Go")
	press(t, e, "P")
	wait(t, e, "completion menu", func() bool { return e.Context().MenuOpen() })
	press(t, e, "rintl<CR>")
	if got := b.Text().String(); !strings.Contains(got, "Println(a)") {
		t.Fatalf("completion result %q", got)
	}
	// The cursor is on the first placeholder.
	head := e.Window().Selections()[0].Head
	if c, _ := b.Text().Bytes(head, 1); string(c) != "a" {
		t.Fatalf("cursor on %q, want the placeholder a", c)
	}
	// Typing replaces the placeholder.
	press(t, e, "xy")
	if got := b.Text().String(); !strings.Contains(got, "Println(xy)") {
		t.Fatalf("typing over the placeholder: %q", got)
	}
	press(t, e, "<Esc>")

	// Signature help after (.
	press(t, e, "ohello(")
	wait(t, e, "signature help", func() bool { return e.Message() == "hello(a int, ‹b string›)" })
	press(t, e, "<Esc>u")

	// Rename through a workspace edit.
	press(t, e, "gg")
	press(t, e, "grn")
	press(t, e, "<C-u>greet<CR>")
	wait(t, e, "rename", func() bool { return strings.Contains(b.Text().String(), "func greet()") })

	// Workspace symbols, queried as typed.
	press(t, e, "G<Space>ss")
	press(t, e, "gre")
	wait(t, e, "workspace symbols", func() bool {
		g := editor.NewGrid(60, 12)
		e.Render(g)
		return strings.Contains(g.String(), "greet()")
	})
	press(t, e, "<CR>")
	if h := e.Window().Selections()[0].Head; h != int64(len("package main\nfunc ")) {
		t.Fatalf("workspace symbol jump to %d", h)
	}

	// Format on save runs before the write.
	press(t, e, ":w<CR>")
	wait(t, e, "format on save", func() bool {
		data, _ := os.ReadFile(b.Path)
		return strings.HasPrefix(string(data), "// formatted\n")
	})
}

func TestBundleOrder(t *testing.T) {
	e := editor.New(editor.NewBuffer("", text.FromBytes(nil)))
	early := editor.PackageFunc("early", func(e *editor.Editor) error { Add(e, Server{Name: "x", Command: []string{"x"}}); return nil })
	if err := e.Use(early); err != nil {
		t.Fatal(err)
	}
	if err := e.Use(Defaults().Bundle()); err == nil {
		t.Fatal("Bundle after a package adding servers: no error")
	}
	// The default keys are tagged lsp, not with the package that
	// triggered the setup.
	for _, b := range e.Normal.Keys.Bindings() {
		if b.Keys == "K" && b.Source != "lsp" {
			t.Fatalf("K source %q", b.Source)
		}
	}
}

func TestCleanMarkdown(t *testing.T) {
	in := "```go\nfunc f(a_b int)\n```\n\n---\n\n\nOpens **path** as a `buffer`.\\_x\n\n[`f` on pkg.go.dev](https://x)"
	want := "func f(a_b int)\n\n──────\n\nOpens path as a buffer._x\n\nf on pkg.go.dev"
	if got := cleanMarkdown(in); got != want {
		t.Fatalf("%q\nwant %q", got, want)
	}
}

// utf16Offset converts an LSP position in UTF-16 units to a byte offset.
func utf16Offset(doc string, pos map[string]any) int {
	line, char := int(pos["line"].(float64)), int(pos["character"].(float64))
	off := 0
	for range line {
		i := strings.IndexByte(doc[off:], '\n')
		if i < 0 {
			return len(doc)
		}
		off += i + 1
	}
	units := 0
	for i, r := range doc[off:] {
		if units >= char || r == '\n' {
			return off + i
		}
		if r >= 0x10000 {
			units += 2
		} else {
			units++
		}
	}
	return len(doc)
}

// TestIncrementalSync edits at random with several cursors, undo and
// redo, and checks the server's copy matches the buffer after each.
func TestIncrementalSync(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module x\n"), 0o644)
	path := filepath.Join(dir, "a.go")
	os.WriteFile(path, []byte("package a\n\nvar s = \"héllo 😀 wörld\"\nfunc f() {}\n"), 0o644)
	exe, _ := os.Executable()
	b, err := editor.OpenBuffer(osfs.FS{}, path)
	if err != nil {
		t.Fatal(err)
	}
	e := editor.New(b)
	e.FS = osfs.FS{}
	c := Defaults()
	c.AutoComplete = false
	srv := Server{Name: "fake", Command: []string{exe}, Languages: []string{"go"}, Roots: []string{"go.mod"}, Env: []string{"VII_FAKE_LSP=1", "VII_FAKE_SYNC=2"}}
	fake := editor.PackageFunc("fake", func(e *editor.Editor) error { Add(e, srv); return nil })
	if err := e.Use(lang.Bundle(), c.Bundle(), fake); err != nil {
		t.Fatal(err)
	}
	l := Of(e)
	t.Cleanup(func() { l.Shutdown() })
	wait(t, e, "server", func() bool { return len(l.Servers(b)) == 1 && !strings.HasSuffix(l.Servers(b)[0], "…") })
	serverDoc := func() string {
		var got string
		done := false
		for _, cl := range l.byBuf[b] {
			cl.call("vii/doc", map[string]any{"textDocument": map[string]any{"uri": cl.docs[b].uri}}, func(_ *editor.Context, res json.RawMessage, _ error) {
				json.Unmarshal(res, &got)
				done = true
			})
		}
		wait(t, e, "vii/doc", func() bool { return done })
		return got
	}
	check := func(what string) {
		t.Helper()
		if got, want := serverDoc(), b.Text().String(); got != want {
			t.Fatalf("%s: server has\n%q\nbuffer has\n%q", what, got, want)
		}
	}
	// Several cursors typing: one change per cursor.
	press(t, e, "3G0fh<C-n><C-n>")
	press(t, e, "c😀Q<Esc>")
	check("multi-cursor change")
	if !strings.Contains(b.Text().String(), "😀Q") {
		t.Fatalf("multi-cursor change didn't happen: %q", b.Text().String())
	}
	r := rand.New(rand.NewPCG(1, 2))
	tokens := strings.Fields("x 😀 é <CR> <BS> <Del> w b j k l h 0 $ dd p u <C-r> <Esc> i a o A <C-n> <C-n> <Esc>")
	checks := 0
	for step := range 300 {
		tok := tokens[r.IntN(len(tokens))]
		press(t, e, tok)
		if step%10 == 0 || tok == "u" || tok == "<C-r>" {
			check(fmt.Sprintf("step %d (%s)", step, tok))
			checks++
		}
	}
	t.Logf("%d comparisons", checks)
}

// TestServerDies fails requests left unanswered by a server that exits.
func TestServerDies(t *testing.T) {
	e, l := harness(t, "package main\n", nil)
	b := e.Window().Buffer()
	wait(t, e, "server", func() bool { return len(l.Servers(b)) == 1 && !strings.HasSuffix(l.Servers(b)[0], "…") })
	var got error
	for _, cl := range l.byBuf[b] {
		cl.call("vii/die", nil, func(_ *editor.Context, _ json.RawMessage, err error) { got = err })
	}
	wait(t, e, "failed request", func() bool { return got != nil })
}

func TestMaxSize(t *testing.T) {
	e, l := harness(t, "package main\n// "+strings.Repeat("x", 100)+"\n", func(c *Config) { c.MaxSize = 50 })
	b := e.Window().Buffer()
	if n := len(l.Servers(b)); n != 0 {
		t.Fatalf("%d servers for a file over MaxSize", n)
	}
	if !strings.Contains(e.Message(), "too large") {
		t.Fatalf("message %q", e.Message())
	}
}

// TestFullSyncHeldBack types in a large document with a full-sync
// server: the text goes when typing pauses or before the next request.
func TestFullSyncHeldBack(t *testing.T) {
	big := "package main\n" + strings.Repeat("// filler line of text\n", 4000)
	e, l := harness(t, big, nil)
	b := e.Window().Buffer()
	wait(t, e, "server", func() bool { return len(l.Servers(b)) == 1 && !strings.HasSuffix(l.Servers(b)[0], "…") })
	serverDoc := func() string {
		var got string
		done := false
		for _, cl := range l.byBuf[b] {
			cl.call("vii/doc", map[string]any{"textDocument": map[string]any{"uri": cl.docs[b].uri}}, func(_ *editor.Context, res json.RawMessage, _ error) {
				json.Unmarshal(res, &got)
				done = true
			})
		}
		wait(t, e, "vii/doc", func() bool { return done })
		return got
	}
	press(t, e, "Gobad<Esc>")
	if got := serverDoc(); got != b.Text().String() {
		t.Fatalf("server copy differs after a request (%d vs %d bytes)", len(got), b.Text().Size())
	}
	press(t, e, "ggdd")
	wait(t, e, "diagnostics after the pause", func() bool { return strings.Contains(l.Status(b), "E:1") })
}
