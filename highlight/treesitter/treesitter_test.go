//go:build cgo

package treesitter_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/highlight"
	. "github.com/jim-ww/vii/highlight/treesitter"
	_ "github.com/jim-ww/vii/highlight/treesitter/grammars/all"
	"github.com/jim-ww/vii/text"
)

var samples = map[string]string{
	"go":            "package main\n\n// hi\nfunc main() { x := \"s\\n\" + 42 }\n",
	"templ":         "package p\n\ntempl Hello(name string) {\n\t<div class=\"x\">{ name }</div>\n}\n",
	"javascript":    "// c\nconst f = (a) => `t${a}` + 1;\n",
	"jsx":           "const x = <div className=\"a\">{y}</div>;\n",
	"typescript":    "interface A { b: number }\nconst c: A = { b: 1 };\n",
	"tsx":           "const x: JSX.Element = <div>{1}</div>;\n",
	"python":        "def f(x):\n    return 'a' + 1  # c\n",
	"json":          "{\"a\": [1, true, null]}\n",
	"jsonc":         "{\"a\": 1}\n",
	"html":          "<!-- c --><div class=\"a\">t</div>\n",
	"css":           ".a { color: red; /* c */ }\n",
	"bash":          "#!/bin/sh\nif [ -n \"$x\" ]; then echo 1; fi\n",
	"yaml":          "a: 1\nb: [x, \"y\"] # c\n",
	"dockercompose": "services:\n  web:\n    image: x\n",
	"lua":           "local function f(x) return 'a' .. 1 end -- c\n",
	"toml":          "[a]\nb = \"c\" # d\n",
	"svelte":        "<script>let x = 1;</script>\n<div>{x}</div>\n",
}

func TestAllGrammars(t *testing.T) {
	e := New()
	for _, lang := range Languages() {
		src, ok := samples[lang]
		if !ok {
			t.Errorf("no sample for %s", lang)
			continue
		}
		spans, err := e.Highlight(context.Background(), lang, []byte(src))
		if err != nil {
			t.Errorf("%s: %v", lang, err)
			continue
		}
		if len(spans) == 0 {
			t.Errorf("%s: no spans", lang)
		}
	}
}

func TestGoTokens(t *testing.T) {
	src := []byte(samples["go"])
	spans, err := New().Highlight(context.Background(), "go", src)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]highlight.Token{}
	for _, s := range spans {
		got[string(src[s.Start:s.End])] = s.Token
	}
	for w, tok := range map[string]highlight.Token{
		"package": highlight.Keyword, "// hi": highlight.Comment, "main": highlight.Function,
		"\\n": highlight.Escape, "42": highlight.Number, "func": highlight.Keyword,
	} {
		if got[w] != tok {
			t.Errorf("%q = %v, want %v", w, got[w], tok)
		}
	}
}

func TestTemplInheritsGo(t *testing.T) {
	src := []byte(samples["templ"])
	spans, _ := New().Highlight(context.Background(), "templ", src)
	got := map[string]highlight.Token{}
	for _, s := range spans {
		got[string(src[s.Start:s.End])] = s.Token
	}
	if got["package"] != highlight.Keyword || got["Hello"] != highlight.Function {
		t.Fatalf("templ tokens %v", got)
	}
}

func TestCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := New().Highlight(ctx, "go", bytes.Repeat([]byte("func f() {}\n"), 100000)); err == nil {
		t.Fatal("cancelled highlight returned no error")
	}
}

func BenchmarkHighlight(b *testing.B) {
	var src []byte
	files, _ := filepath.Glob("../../editor/*.go")
	for len(src) < 1<<20 {
		for _, f := range files {
			d, _ := os.ReadFile(f)
			src = append(src, d...)
		}
	}
	e := New()
	for _, size := range []int{10 << 10, 100 << 10, 1 << 20} {
		s := src[:size]
		b.Run(map[int]string{10 << 10: "10KB", 100 << 10: "100KB", 1 << 20: "1MB"}[size], func(b *testing.B) {
			b.SetBytes(int64(size))
			for b.Loop() {
				e.Highlight(context.Background(), "go", s)
			}
		})
	}
}

func TestSessionIncremental(t *testing.T) {
	e := New()
	s, err := e.NewSession("go")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	tx := text.FromBytes([]byte("package main\n\nfunc a() {}\n"))
	if err := s.Update(context.Background(), tx, nil); err != nil {
		t.Fatal(err)
	}
	// Insert a comment line; the reparse must see it.
	tx2 := tx.Insert(14, []byte("// note\n"))
	if err := s.Update(context.Background(), tx2, []text.Edit{{Off: 14, Ins: 8}}); err != nil {
		t.Fatal(err)
	}
	spans, _ := s.Spans(context.Background(), tx2, editor.Range{Start: 0, End: tx2.Size()})
	src := tx2.String()
	found := false
	for _, sp := range spans {
		if src[sp.Start:sp.End] == "// note" && sp.Token == highlight.Comment {
			found = true
		}
	}
	if !found {
		t.Fatalf("comment not highlighted after edit: %v", spans)
	}
}

func BenchmarkSession(b *testing.B) {
	var src []byte
	files, _ := filepath.Glob("../../editor/*.go")
	for len(src) < 1<<20 {
		for _, f := range files {
			d, _ := os.ReadFile(f)
			src = append(src, d...)
		}
	}
	for _, size := range []int{100 << 10, 1 << 20} {
		tx := text.FromBytes(src[:size])
		name := map[int]string{100 << 10: "100KB", 1 << 20: "1MB"}[size]
		b.Run("keystroke+visible/"+name, func(b *testing.B) {
			s, _ := New().NewSession("go")
			defer s.Close()
			s.Update(context.Background(), tx, nil)
			cur := tx
			off := int64(size / 2)
			for b.Loop() {
				cur = cur.Insert(off, []byte("x"))
				s.Update(context.Background(), cur, []text.Edit{{Off: off, Ins: 1}})
				s.Spans(context.Background(), cur, editor.Range{Start: off - 4000, End: off + 4000})
				off++
			}
		})
	}
}
