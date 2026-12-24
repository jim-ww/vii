package lsp

import (
	"testing"

	"github.com/jim-ww/vii/editor"
)

func TestHighlightSignature(t *testing.T) {
	syntax := map[string]editor.Style{
		"keyword": {Bold: true}, "builtin": {Italic: true}, "type": {Underline: editor.UnderlineSolid},
		"number": {Reverse: true}, "string": {Dim: true, Bold: true},
	}
	spans := highlightSignature(`func(s string, n int) (*Buffer, error) "x" 42`, syntax)
	got := map[string]editor.Style{}
	text := ""
	for _, sp := range spans {
		got[sp.Text] = sp.Style
		text += sp.Text
	}
	if text != `func(s string, n int) (*Buffer, error) "x" 42` {
		t.Fatalf("text changed: %q", text)
	}
	for w, want := range map[string]editor.Style{"func": syntax["keyword"], "string": syntax["builtin"], "Buffer": syntax["type"], `"x"`: syntax["string"], "42": syntax["number"]} {
		if got[w] != want {
			t.Errorf("%s: %+v, want %+v", w, got[w], want)
		}
	}
	it := menuItem(CompletionItem{Label: "Println", Kind: 3, Detail: "func(a ...any) (n int, err error)"}, syntax)
	if it.Mark != "f" || len(it.DetailSpans) == 0 || it.Text != "Println" {
		t.Fatalf("menu item %+v", it)
	}
	if it := menuItem(CompletionItem{Label: "x", Kind: 6}, syntax); it.Detail != "var" {
		t.Fatalf("no detail: %+v", it)
	}
}
