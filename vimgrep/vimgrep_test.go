package vimgrep_test

import (
	"slices"
	"testing"
	"testing/synctest"

	"github.com/jim-ww/vii/internal/vitest"
	"github.com/jim-ww/vii/loclist"
	"github.com/jim-ww/vii/vimgrep"
)

func TestVimgrep(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		files := map[string]string{"a.go": "foo\nbar foo foo\n", "x/b.go": "nothing\nfoo\n", "c.txt": "foo\n"}
		e := vitest.Open(t, files, "a.go", vimgrep.Bundle())
		vitest.Keys(t, e, "dd:vimgrep /foo/ **/*.go<CR>")
		vitest.Settle(e)
		var got []string
		for _, it := range e.Quickfix() {
			got = append(got, it.Text)
		}
		if want := []string{"a.go:1: bar foo foo", "x/b.go:2: foo"}; !slices.Equal(got, want) {
			t.Fatalf("matches %q, want %q (%s)", got, want, e.Message())
		}
		if l := e.Quickfix()[0].Loc; l.Col != 5 {
			t.Errorf("col %d", l.Col)
		}
		if e.Message() != "(1 of 2) a.go:1: bar foo foo" {
			t.Errorf("jump: %q", e.Message())
		}
		vitest.Keys(t, e, ":vim /foo/gj *.go x/*<CR>")
		vitest.Settle(e)
		if n := len(e.Quickfix()); n != 3 || e.Message() != "3 matches in the quickfix list" {
			t.Errorf("gj: %d, %q", n, e.Message())
		}
		vitest.Keys(t, e, ":vim zzz *.go<CR>")
		vitest.Settle(e)
		if e.Message() != "no match: zzz" {
			t.Errorf("no match: %q", e.Message())
		}
	})
}

func TestLocVimgrep(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := vitest.Open(t, map[string]string{"a.go": "foo\nfoo\n", "b.go": "x foo\n"}, "a.go", vimgrep.Bundle(), loclist.Bundle())
		vitest.Keys(t, e, ":lvimgrep /foo/j *.go<CR>")
		vitest.Settle(e)
		if l := loclist.Of(e.Window()); l == nil || len(l.Items) != 3 || len(e.Quickfix()) != 0 {
			t.Fatalf("loclist %v, quickfix %d (%s)", l, len(e.Quickfix()), e.Message())
		}
		vitest.Keys(t, e, "]l]l]l")
		if e.Window().Buffer().Path != "b.go" {
			t.Fatalf("]l: %s (%s)", e.Window().Buffer().Path, e.Message())
		}
	})
}
