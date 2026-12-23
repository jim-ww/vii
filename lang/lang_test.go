package lang

import (
	"testing"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

func TestDetection(t *testing.T) {
	e := editor.New(editor.NewBuffer("", text.FromBytes(nil)))
	if err := e.Use(Bundle()); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"a/main.go": "go", "go.mod": "gomod", "x.templ": "templ", "app.tsx": "tsx",
		"tsconfig.json": "jsonc", "p.json": "json", "docker-compose.yml": "dockercompose",
		"ci.yaml": "yaml", "flake.nix": "nix", "Makefile": "make", "Dockerfile": "dockerfile",
		"README.md": "markdown", "x.svelte": "svelte", "notes.md.age": "markdown", "page.gohtml": "html", ".md": "",
	} {
		l := e.DetectLanguage(path, nil)
		if want == "" {
			if l != nil {
				t.Errorf("%s: %v, want none", path, l.Name)
			}
			continue
		}
		if l == nil || l.Name != want {
			t.Errorf("%s: %v, want %s", path, l, want)
		}
	}
	if l := e.DetectLanguage("run", []byte("#!/bin/sh\necho")); l == nil || l.Name != "bash" {
		t.Errorf("sh shebang: %v", l)
	}
	if l := e.DetectLanguage("tool", []byte("#!/usr/bin/env python3\n")); l == nil || l.Name != "python" {
		t.Errorf("python shebang: %v", l)
	}
}
