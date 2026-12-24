package lsp

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// JSON-RPC framing and the subset of LSP types the client uses.

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string {
	if e.Code == 0 {
		return e.Message
	}
	return fmt.Sprintf("%s (%d)", e.Message, e.Code)
}

// readMessage reads one Content-Length framed message.
func readMessage(r *bufio.Reader) ([]byte, error) {
	length := -1
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		if v, ok := strings.CutPrefix(line, "Content-Length:"); ok {
			if length, err = strconv.Atoi(strings.TrimSpace(v)); err != nil {
				return nil, fmt.Errorf("bad Content-Length %q", v)
			}
		}
	}
	if length < 0 {
		return nil, errors.New("message without Content-Length")
	}
	buf := make([]byte, length)
	_, err := io.ReadFull(r, buf)
	return buf, err
}

// frame encodes v as a framed message.
func frame(v any) ([]byte, error) {
	body, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return append([]byte(fmt.Sprintf("Content-Length: %d\r\n\r\n", len(body))), body...), nil
}

type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

type Location struct {
	URI   string `json:"uri"`
	Range Range  `json:"range"`
}

// locationOrLink decodes Location and LocationLink alike.
type locationOrLink struct {
	URI                  string `json:"uri"`
	Range                Range  `json:"range"`
	TargetURI            string `json:"targetUri"`
	TargetSelectionRange Range  `json:"targetSelectionRange"`
}

func (l locationOrLink) location() Location {
	if l.TargetURI != "" {
		return Location{URI: l.TargetURI, Range: l.TargetSelectionRange}
	}
	return Location{URI: l.URI, Range: l.Range}
}

// decodeLocations decodes null, a Location, or an array of Location or
// LocationLink.
func decodeLocations(raw json.RawMessage) []Location {
	var many []locationOrLink
	if json.Unmarshal(raw, &many) == nil {
		out := make([]Location, 0, len(many))
		for _, l := range many {
			out = append(out, l.location())
		}
		return out
	}
	var one locationOrLink
	if json.Unmarshal(raw, &one) == nil && (one.URI != "" || one.TargetURI != "") {
		return []Location{one.location()}
	}
	return nil
}

type TextEdit struct {
	Range   Range  `json:"range"`
	NewText string `json:"newText"`
}

type textDocumentEdit struct {
	TextDocument struct {
		URI string `json:"uri"`
	} `json:"textDocument"`
	Edits []TextEdit `json:"edits"`
}

type WorkspaceEdit struct {
	Changes         map[string][]TextEdit `json:"changes,omitempty"`
	DocumentChanges []json.RawMessage     `json:"documentChanges,omitempty"`
}

// edits returns the edits per URI; file operations in documentChanges
// are skipped.
func (w WorkspaceEdit) edits() map[string][]TextEdit {
	out := map[string][]TextEdit{}
	for uri, es := range w.Changes {
		out[uri] = append(out[uri], es...)
	}
	for _, raw := range w.DocumentChanges {
		var d textDocumentEdit
		if json.Unmarshal(raw, &d) == nil && d.TextDocument.URI != "" {
			out[d.TextDocument.URI] = append(out[d.TextDocument.URI], d.Edits...)
		}
	}
	return out
}

type Diagnostic struct {
	Range    Range           `json:"range"`
	Severity int             `json:"severity"`
	Code     json.RawMessage `json:"code,omitempty"`
	Source   string          `json:"source,omitempty"`
	Message  string          `json:"message"`
}

type Command struct {
	Title     string            `json:"title"`
	Command   string            `json:"command"`
	Arguments []json.RawMessage `json:"arguments,omitempty"`
}

type CodeAction struct {
	Title       string          `json:"title"`
	Kind        string          `json:"kind,omitempty"`
	IsPreferred bool            `json:"isPreferred,omitempty"`
	Edit        *WorkspaceEdit  `json:"edit,omitempty"`
	Command     json.RawMessage `json:"command,omitempty"`
	Data        json.RawMessage `json:"data,omitempty"`
}

type CompletionItem struct {
	Label        string `json:"label"`
	Kind         int    `json:"kind,omitempty"`
	Detail       string `json:"detail,omitempty"`
	LabelDetails *struct {
		Detail      string `json:"detail,omitempty"`
		Description string `json:"description,omitempty"`
	} `json:"labelDetails,omitempty"`
	Documentation       json.RawMessage `json:"documentation,omitempty"`
	SortText            string          `json:"sortText,omitempty"`
	FilterText          string          `json:"filterText,omitempty"`
	InsertText          string          `json:"insertText,omitempty"`
	InsertTextFormat    int             `json:"insertTextFormat,omitempty"`
	TextEdit            json.RawMessage `json:"textEdit,omitempty"`
	AdditionalTextEdits []TextEdit      `json:"additionalTextEdits,omitempty"`
}

type completionList struct {
	IsIncomplete bool             `json:"isIncomplete"`
	Items        []CompletionItem `json:"items"`
}

// decodeCompletion decodes an array of items or a CompletionList.
func decodeCompletion(raw json.RawMessage) []CompletionItem {
	var items []CompletionItem
	if json.Unmarshal(raw, &items) == nil {
		return items
	}
	var l completionList
	json.Unmarshal(raw, &l)
	return l.Items
}

// textEditOf decodes a completion item's TextEdit or InsertReplaceEdit
// (using its replace range).
func textEditOf(raw json.RawMessage) (TextEdit, bool) {
	if len(raw) == 0 {
		return TextEdit{}, false
	}
	var e struct {
		Range   *Range `json:"range"`
		Replace *Range `json:"replace"`
		NewText string `json:"newText"`
	}
	if json.Unmarshal(raw, &e) != nil {
		return TextEdit{}, false
	}
	switch {
	case e.Range != nil:
		return TextEdit{*e.Range, e.NewText}, true
	case e.Replace != nil:
		return TextEdit{*e.Replace, e.NewText}, true
	}
	return TextEdit{}, false
}

type InlayHint struct {
	Position     Position        `json:"position"`
	Label        json.RawMessage `json:"label"`
	PaddingLeft  bool            `json:"paddingLeft,omitempty"`
	PaddingRight bool            `json:"paddingRight,omitempty"`
}

// labelText joins a hint label given as a string or as parts.
func (h InlayHint) labelText() string {
	var s string
	if json.Unmarshal(h.Label, &s) == nil {
		return s
	}
	var parts []struct {
		Value string `json:"value"`
	}
	json.Unmarshal(h.Label, &parts)
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Value)
	}
	return b.String()
}

type documentSymbol struct {
	Name           string           `json:"name"`
	Kind           int              `json:"kind"`
	Detail         string           `json:"detail,omitempty"`
	Range          Range            `json:"range"`
	SelectionRange Range            `json:"selectionRange"`
	Children       []documentSymbol `json:"children,omitempty"`
	// SymbolInformation form:
	Location *Location `json:"location,omitempty"`
}

// markupText extracts readable text from hover contents or
// documentation: MarkupContent, a MarkedString, or an array of them.
// Code fence lines are dropped; their content stays.
func markupText(raw json.RawMessage) string {
	lines, _ := markupDoc(raw)
	return strings.Join(lines, "\n")
}

// markupDoc turns hover or documentation content into lines for an info
// box, and which of them are code.
func markupDoc(raw json.RawMessage) ([]string, []bool) {
	if len(raw) == 0 {
		return nil, nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return cleanMarkdownLines(s)
	}
	var mc struct {
		Kind     string `json:"kind"`
		Value    string `json:"value"`
		Language string `json:"language"`
	}
	if json.Unmarshal(raw, &mc) == nil && mc.Value != "" {
		if mc.Language != "" { // a MarkedString: all code
			lines := strings.Split(strings.TrimSpace(mc.Value), "\n")
			code := make([]bool, len(lines))
			for i := range code {
				code[i] = true
			}
			return lines, code
		}
		return cleanMarkdownLines(mc.Value)
	}
	var many []json.RawMessage
	if json.Unmarshal(raw, &many) == nil {
		var lines []string
		var code []bool
		for _, m := range many {
			l, c := markupDoc(m)
			if len(l) == 0 {
				continue
			}
			if len(lines) > 0 {
				lines, code = append(lines, ""), append(code, false)
			}
			lines, code = append(lines, l...), append(code, c...)
		}
		return lines, code
	}
	return nil, nil
}

var (
	mdLink     = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	mdEmphasis = regexp.MustCompile(`\*\*([^*]+)\*\*|__([^_]+)__`)
	mdCode     = regexp.MustCompile("`([^`]+)`")
	mdEscape   = regexp.MustCompile(`\\([\\` + "`" + `*_{}\[\]()#+\-.!<>|])`)
)

// cleanMarkdown turns markdown into plain text for info boxes: fence
// lines and markup go, links keep their text, rules become a short line.
// Code inside fences is kept as it is.
func cleanMarkdown(s string) string {
	lines, _ := cleanMarkdownLines(s)
	return strings.Join(lines, "\n")
}

// cleanMarkdownLines is cleanMarkdown giving lines, and which of them
// were fenced code.
func cleanMarkdownLines(s string) ([]string, []bool) {
	var out []string
	var code []bool
	fenced := false
	for line := range strings.SplitSeq(strings.TrimSpace(s), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			fenced = !fenced
			continue
		}
		line = strings.TrimRight(line, " ")
		if !fenced {
			switch {
			case trimmed == "---" || trimmed == "***" || trimmed == "___":
				line = "──────"
			case strings.HasPrefix(trimmed, "#"):
				line = strings.TrimLeft(trimmed, "# ")
			}
			line = mdLink.ReplaceAllString(line, "$1")
			line = mdEmphasis.ReplaceAllString(line, "$1$2")
			line = mdCode.ReplaceAllString(line, "$1")
			line = mdEscape.ReplaceAllString(line, "$1")
		}
		if line == "" && len(out) > 0 && out[len(out)-1] == "" {
			continue // one blank line between paragraphs
		}
		out = append(out, line)
		code = append(code, fenced)
	}
	return out, code
}

// symbolKinds and completionKinds name LSP kinds briefly.
var symbolKinds = map[int]string{
	1: "file", 2: "module", 3: "namespace", 4: "package", 5: "class", 6: "method", 7: "property",
	8: "field", 9: "constructor", 10: "enum", 11: "interface", 12: "func", 13: "var", 14: "const",
	15: "string", 16: "number", 17: "bool", 18: "array", 19: "object", 20: "key", 21: "null",
	22: "enum member", 23: "struct", 24: "event", 25: "operator", 26: "type param",
}

var completionKinds = map[int]string{
	1: "text", 2: "method", 3: "func", 4: "ctor", 5: "field", 6: "var", 7: "class", 8: "iface",
	9: "module", 10: "prop", 11: "unit", 12: "value", 13: "enum", 14: "kw", 15: "snip",
	16: "color", 17: "file", 18: "ref", 19: "dir", 20: "member", 21: "const", 22: "struct",
	23: "event", 24: "op", 25: "type",
}
