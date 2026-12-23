package editor

import (
	"strings"
	"testing"

	"github.com/jim-ww/vii/text"
)

func TestLanguages(t *testing.T) {
	fsys := memFS{
		"main.go":         []byte("package main\n\tx\n"),
		"Makefile":        []byte("all:\n\techo\n"),
		"script":          []byte("#!/usr/bin/env python3\n    pass\n"),
		"web/app.ts":      []byte("let x = 1\n  y\n"),
		"web/tailwind.ts": []byte("x"),
	}
	e := openTest(t, fsys, "main.go")
	e.AddLanguage(&Language{Name: "go", Extensions: []string{".go"}, Comment: "//", Indent: "\t"})
	e.AddLanguage(&Language{Name: "make", Filenames: []string{"Makefile"}, Comment: "#"})
	e.AddLanguage(&Language{Name: "python", Extensions: []string{".py"}, Shebangs: []string{"python"}, Comment: "#", Indent: "    "})
	e.AddLanguage(&Language{Name: "typescript", Extensions: []string{".ts"}, Comment: "//", Indent: "  "})
	var attached []string
	e.Use(PackageFunc("lsp", func(e *Editor) error {
		e.Contribute(Contribution{Name: "gopls", Languages: []string{"go"}, Attach: func(c *Context, b *Buffer) {
			attached = append(attached, "gopls:"+b.Path)
		}})
		e.Contribute(Contribution{Name: "tailwind", Languages: []string{"typescript"},
			When: func(b *Buffer) bool { return strings.Contains(b.Path, "tailwind") },
			Attach: func(c *Context, b *Buffer) {
				attached = append(attached, "tailwind:"+b.Path)
			}})
		return nil
	}))
	// The first buffer was opened before the language existed: re-detect.
	e.detect(e.Window().Buffer())
	for _, path := range []string{"Makefile", "script", "web/app.ts", "web/tailwind.ts"} {
		typeKeys(t, e, ":e "+path+"<CR>")
	}
	want := map[string]string{"main.go": "go", "Makefile": "make", "script": "python", "web/app.ts": "typescript"}
	for path, lang := range want {
		b := e.FindBuffer(path)
		if b.Language() == nil || b.Language().Name != lang {
			t.Errorf("%s: language %v, want %s", path, b.Language(), lang)
		}
	}
	if got := strings.Join(attached, " "); got != "gopls:main.go tailwind:web/tailwind.ts" {
		t.Fatalf("attached %q", got)
	}
	if got := e.FindBuffer("main.go").Attached(); len(got) != 1 || got[0] != "gopls (lsp)" {
		t.Fatalf("Attached() = %q", got)
	}
	if ind := e.FindBuffer("script").Indent; ind != "    " {
		t.Fatalf("script indent %q", ind)
	}
	if ind := e.FindBuffer("web/app.ts").Indent; ind != "  " {
		t.Fatalf("ts indent %q", ind)
	}
}

func TestDetectIndent(t *testing.T) {
	for in, want := range map[string]string{
		"a\n\tb\n\t\tc\n":            "\t",
		"a\n  b\n    c\n  d\n":       "  ",
		"a\n    b\n        c\n":      "    ",
		"no indentation\n":           "",
		"/*\n * comment\n */\n  x\n": "  ",
		"a\n\tb\n  c\n\td\n":         "\t",
	} {
		if got := detectIndent(text.FromBytes([]byte(in))); got != want {
			t.Errorf("detectIndent(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBufferChangedEvent(t *testing.T) {
	e := newEditor(t, "|ab cd")
	var evs []BufferChanged
	e.Subscribe(func(_ *Context, ev Event) {
		if bc, ok := ev.(BufferChanged); ok {
			evs = append(evs, bc)
		}
	})
	typeKeys(t, e, "xu")
	if len(evs) != 2 {
		t.Fatalf("%d events", len(evs))
	}
	if evs[0].Old.String() != "ab cd" || evs[0].New.String() != "b cd" || evs[0].Edits[0] != (text.Edit{Off: 0, Del: 1}) {
		t.Fatalf("delete event %+v", evs[0])
	}
	if evs[1].New.String() != "ab cd" {
		t.Fatalf("undo event %q", evs[1].New.String())
	}
}
