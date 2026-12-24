package lineundo_test

import (
	"strings"
	"testing"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/internal/vitest"
	"github.com/jim-ww/vii/lineundo"
)

func state(e *editor.Editor) string {
	w := e.Window()
	s := w.Buffer().Text().String()
	h := w.Selections()[w.Primary()].Head
	return s[:h] + "|" + s[h:]
}

func TestU(t *testing.T) {
	tests := []struct{ in, keys, want string }{
		{"abc\nxyz", "xxU", "|abc\nxyz"},
		{"abc\nxyz", "xxUU", "|c\nxyz"},
		{"abc\nxyz", "xjxkU", "bc\n|xyz"},   // the line changed last, from anywhere
		{"abc\nxyz", "xjxU", "bc\n|xyz"},    // the last line, before its changes
		{"abc\nxyz", "xxUu", "|c\nxyz"},     // U is undoable
		{"abc\nxyz", "xxuU", "|abc\nxyz"},   // and works after an undo
		{"abc\nxyz", "JU", "abc| xyz"},      // a join isn't one line's change
		{"abc\nxyz", "ddU", "|xyz"},         // nor a deleted line
		{"a b", "cwx<Esc>A!<Esc>U", "|a b"}, // insert sessions too
		{"abc\nxyz", "U", "|abc\nxyz"},
	}
	for _, tt := range tests {
		t.Run(tt.keys, func(t *testing.T) {
			e := vitest.Open(t, map[string]string{"f": tt.in}, "f", lineundo.Bundle())
			vitest.Keys(t, e, tt.keys)
			if got := state(e); got != tt.want {
				t.Errorf("%q + %s = %q, want %q", tt.in, tt.keys, got, tt.want)
			}
		})
	}
}

func TestAbsent(t *testing.T) {
	e := vitest.Open(t, map[string]string{"f": "abc"}, "f")
	vitest.Keys(t, e, "xU")
	if got := state(e); !strings.HasPrefix(got, "|bc") {
		t.Fatalf("U without the package: %q", got)
	}
}
