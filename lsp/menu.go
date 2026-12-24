package lsp

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jim-ww/vii/editor"
)

// How completion items look in the menu: a marker for their kind and a
// signature with keywords, types, numbers and strings colored.

// kindMarks are the marker and syntax token of each completion kind.
var kindMarks = map[int]struct{ mark, token string }{
	1: {"t", "comment"}, 2: {"m", "function"}, 3: {"f", "function"}, 4: {"f", "function"},
	5: {"F", "constant"}, 6: {"v", "builtin"}, 7: {"C", "type"}, 8: {"I", "type"},
	9: {"P", "namespace"}, 10: {"F", "constant"}, 11: {"u", "number"}, 12: {"v", "constant"},
	13: {"E", "type"}, 14: {"k", "keyword"}, 15: {"s", "string"}, 16: {"c", "string"},
	17: {"/", "string"}, 18: {"r", "builtin"}, 19: {"/", "string"}, 20: {"e", "constant"},
	21: {"c", "constant"}, 22: {"S", "type"}, 23: {"e", "keyword"}, 24: {"o", "keyword"},
	25: {"T", "type"},
}

var signatureKeywords = map[string]bool{
	"func": true, "struct": true, "interface": true, "map": true, "chan": true, "const": true,
	"var": true, "type": true, "package": true, "function": true, "class": true, "new": true,
	"readonly": true, "async": true, "let": true, "def": true, "fn": true, "mut": true,
	"keyof": true, "typeof": true, "extends": true, "import": true,
}

var signatureBuiltins = map[string]bool{
	"bool": true, "byte": true, "rune": true, "string": true, "error": true, "any": true,
	"int": true, "int8": true, "int16": true, "int32": true, "int64": true,
	"uint": true, "uint8": true, "uint16": true, "uint32": true, "uint64": true, "uintptr": true,
	"float32": true, "float64": true, "complex64": true, "complex128": true,
	"number": true, "boolean": true, "void": true, "null": true, "undefined": true,
	"unknown": true, "never": true, "object": true, "nil": true, "true": true, "false": true,
}

// highlightSignature splits s into spans colored like code: keywords,
// builtin and capitalized (exported, type) names, numbers and strings;
// punctuation dimmed.
func highlightSignature(s string, syntax map[string]editor.Style) []editor.Span {
	var out []editor.Span
	add := func(text string, st editor.Style) {
		if n := len(out); n > 0 && out[n-1].Style == st {
			out[n-1].Text += text
			return
		}
		out = append(out, editor.Span{Text: text, Style: st})
	}
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == '_' || unicode.IsLetter(r):
			j := i
			for j < len(s) {
				r2, n2 := utf8.DecodeRuneInString(s[j:])
				if r2 != '_' && !unicode.IsLetter(r2) && !unicode.IsDigit(r2) {
					break
				}
				j += n2
			}
			w := s[i:j]
			var st editor.Style
			switch {
			case signatureKeywords[w]:
				st = syntax["keyword"]
			case signatureBuiltins[w]:
				st = syntax["builtin"]
			case unicode.IsUpper(r):
				st = syntax["type"]
			}
			add(w, st)
			i = j
		case unicode.IsDigit(r):
			j := i
			for j < len(s) && (s[j] >= '0' && s[j] <= '9' || s[j] == '.' || s[j] == 'x' || s[j] >= 'a' && s[j] <= 'f') {
				j++
			}
			add(s[i:j], syntax["number"])
			i = j
		case r == '"' || r == '\'' || r == '`':
			j := i + 1
			for j < len(s) && rune(s[j]) != r {
				if s[j] == '\\' {
					j++
				}
				j++
			}
			j = min(j+1, len(s))
			add(s[i:j], syntax["string"])
			i = j
		case strings.HasPrefix(s[i:], "//"):
			add(s[i:], syntax["comment"])
			i = len(s)
		case unicode.IsSpace(r):
			add(" ", editor.Style{})
			i += n
		default:
			add(string(r), editor.Style{Dim: true})
			i += n
		}
	}
	return out
}

// menuItem makes the menu entry of a completion item.
func menuItem(it CompletionItem, syntax map[string]editor.Style) editor.ListItem {
	text := it.Label
	if it.FilterText != "" {
		text = it.FilterText
	}
	li := editor.ListItem{Text: text}
	if k, ok := kindMarks[it.Kind]; ok {
		li.Mark, li.MarkStyle = k.mark, syntax[k.token]
		li.MarkStyle.Bold = true
	}
	detail := strings.Join(strings.Fields(it.Detail), " ")
	if detail == "" && it.LabelDetails != nil {
		detail = strings.TrimSpace(it.LabelDetails.Detail + " " + it.LabelDetails.Description)
	}
	// The mark already says it's a function.
	detail = strings.TrimPrefix(detail, "func")
	if detail != "" {
		li.DetailSpans = highlightSignature(detail, syntax)
	} else {
		li.Detail = completionKinds[it.Kind]
	}
	return li
}

// codeStyle colors the code lines of an info box.
func codeStyle(code []bool, syntax map[string]editor.Style) func(int, string) []editor.Span {
	return func(i int, text string) []editor.Span {
		if i < len(code) && code[i] {
			return highlightSignature(text, syntax)
		}
		return nil
	}
}
