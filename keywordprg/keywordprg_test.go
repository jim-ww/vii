package keywordprg_test

import (
	"strings"
	"testing"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/internal/vitest"
	"github.com/jim-ww/vii/keywordprg"
)

func TestLookup(t *testing.T) {
	e := vitest.Open(t, map[string]string{"a": "see printf here\n"}, "a", keywordprg.Bundle())
	var got []string
	e.Program = func(argv []string) func() error { got = argv; return func() error { return nil } }
	vitest.Keys(t, e, "wlK")
	if in := e.TakeInteractive(); in == nil || strings.Join(got, " ") != "man printf" {
		t.Fatalf("K ran %q", got)
	}
	vitest.Keys(t, e, "3K")
	e.TakeInteractive()
	if strings.Join(got, " ") != "man 3 printf" {
		t.Fatalf("3K ran %q", got)
	}
	vitest.Keys(t, e, ":set kp=:e<CR>K")
	if e.Window().Buffer().Path != "printf" {
		t.Fatalf(":e: %q (%s)", e.Window().Buffer().Path, e.Message())
	}
}

func TestYields(t *testing.T) {
	other := editor.PackageFunc("other", func(e *editor.Editor) error {
		return e.Normal.Keys.Bind("K", &editor.Action{Name: "other", Fn: func(c *editor.Context, _ int) { c.Message("other") }})
	})
	e := vitest.Open(t, map[string]string{"a": "x\n"}, "a", other, keywordprg.Bundle())
	vitest.Keys(t, e, "K")
	if e.Message() != "other" {
		t.Fatalf("K: %q", e.Message())
	}
}
