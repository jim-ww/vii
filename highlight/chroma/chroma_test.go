package chroma

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jim-ww/vii/highlight"
)

func TestHighlight(t *testing.T) {
	src := []byte("package main\n\n// hi\nfunc main() { x := \"s\" + 42 }\n")
	spans, err := Engine{}.Highlight(context.Background(), "go", src)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]highlight.Token{"package": highlight.Keyword, "// hi": highlight.Comment, "main": highlight.Function, `"s"`: highlight.String, "42": highlight.Number}
	found := map[string]bool{}
	for _, s := range spans {
		w := string(src[s.Start:s.End])
		if tok, ok := want[w]; ok && tok == s.Token {
			found[w] = true
		}
	}
	for w := range want {
		if !found[w] {
			t.Errorf("%q not highlighted as %v (spans %v)", w, want[w], spans)
		}
	}
	for _, lang := range []string{"go", "templ", "svelte", "nix", "typescript", "tsx", "python", "markdown", "dockercompose", "jsonc", "bash"} {
		if !(Engine{}).Supports(lang) {
			t.Errorf("%s not supported", lang)
		}
	}
	if (Engine{}).Supports("nonexistent") {
		t.Error("unknown language supported")
	}
}

func goSource(b *testing.B, size int) []byte {
	var src []byte
	files, _ := filepath.Glob("../../editor/*.go")
	for len(src) < size {
		for _, f := range files {
			d, _ := os.ReadFile(f)
			src = append(src, d...)
		}
	}
	return bytes.Clone(src[:size])
}

func BenchmarkHighlight(b *testing.B) {
	for _, size := range []int{10 << 10, 100 << 10, 1 << 20} {
		src := goSource(b, size)
		b.Run(byteSize(size), func(b *testing.B) {
			b.SetBytes(int64(size))
			for b.Loop() {
				Engine{}.Highlight(context.Background(), "go", src)
			}
		})
	}
}

func byteSize(n int) string {
	if n >= 1<<20 {
		return "1MB"
	}
	if n >= 100<<10 {
		return "100KB"
	}
	return "10KB"
}
