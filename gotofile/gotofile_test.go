package gotofile_test

import (
	"strings"
	"testing"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/gotofile"
	"github.com/jim-ww/vii/internal/vitest"
)

// open puts the cursor at the | in in.
func open(t *testing.T, in string, files map[string]string) *editor.Editor {
	i := strings.Index(in, "|")
	if files == nil {
		files = map[string]string{}
	}
	files["f"] = in[:i] + in[i+1:]
	e := vitest.Open(t, files, "f", gotofile.Bundle())
	e.Window().SetSelections([]editor.Selection{editor.Cursor(int64(i))}, 0)
	return e
}

func TestOpenExternal(t *testing.T) {
	var opened []string
	tests := []struct{ in, keys, want string }{
		{"see https://exa|mple.com/a?b=c. ok", "gx", "https://example.com/a?b=c"},
		{"(|http://x.org/p)", "lgx", "http://x.org/p"},
		{"open |README.md now", "gx", "README.md"},
		{"|foo bar", "vegx", "foo"},
	}
	for _, tt := range tests {
		opened = nil
		e := open(t, tt.in, nil)
		e.Open = func(s string) error { opened = append(opened, s); return nil }
		vitest.Keys(t, e, tt.keys)
		if len(opened) != 1 || opened[0] != tt.want {
			t.Errorf("%q + %s: opened %q, want %q (%s)", tt.in, tt.keys, opened, tt.want, e.Message())
		}
		if e.Mode() != e.Normal {
			t.Errorf("%q + %s: in %s", tt.in, tt.keys, e.Mode().Name)
		}
	}
	e := open(t, "|x", nil)
	vitest.Keys(t, e, "gx")
	if e.Message() != "gx: no way to open things here" {
		t.Errorf("without Open: %q", e.Message())
	}
}

func TestGotoFile(t *testing.T) {
	e := open(t, "see |dir/g.txt:2:3 here", map[string]string{"dir/g.txt": "a\nbcdef\n"})
	vitest.Keys(t, e, "gf")
	w := e.Window()
	if w.Buffer().Path != "dir/g.txt" || w.Selections()[0].Head != 4 {
		t.Fatalf("gf: %s at %d (%s)", w.Buffer().Path, w.Selections()[0].Head, e.Message())
	}
	vitest.Keys(t, e, "<C-^>0f gf")
	if e.Message() != "no file name under cursor" {
		t.Fatalf("gf on a blank: %q", e.Message())
	}
	e = open(t, "|g.txt", map[string]string{"g.txt": "x\n"})
	vitest.Keys(t, e, "<C-w>f")
	if len(e.Windows()) != 2 || e.Window().Buffer().Path != "g.txt" {
		t.Fatalf("<C-w>f: %d windows, %s", len(e.Windows()), e.Window().Buffer().Path)
	}
}

func TestNextToBuffer(t *testing.T) {
	files := map[string]string{"dir/a.txt": "see b.go:3:2 here\n", "dir/b.go": "one\ntwo\nthree\n"}
	e := vitest.Open(t, files, "dir/a.txt", gotofile.Bundle())
	vitest.Keys(t, e, "wwgf")
	w := e.Window()
	if w.Buffer().Path != "dir/b.go" || w.Selections()[0].Head != 9 {
		t.Fatalf("gf: %s at %d (%s)", w.Buffer().Path, w.Selections()[0].Head, e.Message())
	}
}
