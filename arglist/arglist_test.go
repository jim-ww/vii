package arglist_test

import (
	"strings"
	"testing"

	"github.com/jim-ww/vii/arglist"
	"github.com/jim-ww/vii/internal/vitest"
)

func TestArgList(t *testing.T) {
	e := vitest.Open(t, map[string]string{"a.go": "a\n", "b.go": "b\n", "c.txt": "c\n"}, "a.go", arglist.Bundle())
	vitest.Keys(t, e, ":args<CR>")
	if e.Message() != "[a.go]" {
		t.Fatalf(":args: %q", e.Message())
	}
	vitest.Keys(t, e, ":args *.go<CR>:n<CR>")
	if e.Window().Buffer().Path != "b.go" {
		t.Fatalf(":n: %s (%s)", e.Window().Buffer().Path, e.Message())
	}
	vitest.Keys(t, e, ":n<CR>")
	if e.Message() != "no more files" {
		t.Fatalf("past the end: %q", e.Message())
	}
	vitest.Keys(t, e, ":argadd c.txt<CR>:last<CR>")
	if e.Window().Buffer().Path != "c.txt" {
		t.Fatalf(":last: %s", e.Window().Buffer().Path)
	}
	vitest.Keys(t, e, ":N 2<CR>")
	if e.Window().Buffer().Path != "a.go" {
		t.Fatalf(":N 2: %s", e.Window().Buffer().Path)
	}
	vitest.Keys(t, e, ":argdo s/$/!/<CR>")
	for _, f := range []string{"a.go", "b.go", "c.txt"} {
		if got := e.FindBuffer(f).Text().String(); !strings.HasSuffix(got, "!\n") {
			t.Errorf("argdo %s: %q", f, got)
		}
	}
	vitest.Keys(t, e, ":args<CR>")
	if got := e.Message(); got != "a.go b.go [c.txt]" {
		t.Errorf("list %q", got)
	}
}
