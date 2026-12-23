package editor

import (
	"slices"
	"testing"

	"github.com/jim-ww/vii/text"
)

func TestBufferGroupsAndUndo(t *testing.T) {
	b := NewBuffer("x", text.FromBytes([]byte("hello")))
	w := NewWindow(b)
	w.SetSelections([]Selection{Cursor(5)}, 0)
	b.Insert(5, []byte(" wor"))
	b.Insert(9, []byte("ld"))
	b.Commit()
	if got := b.Text().String(); got != "hello world" {
		t.Fatalf("got %q", got)
	}
	if got := w.Selections()[0]; got != Cursor(11) {
		t.Fatalf("cursor after typing = %v, want 11", got)
	}
	if !b.Modified() {
		t.Fatal("not modified")
	}
	b.Undo()
	if got := b.Text().String(); got != "hello" {
		t.Fatalf("undo: %q", got)
	}
	if got := w.Selections()[0]; got != Cursor(5) {
		t.Fatalf("cursor after undo = %v, want 5", got)
	}
	if b.Modified() {
		t.Fatal("modified after undo")
	}
	b.Redo()
	if got := b.Text().String(); got != "hello world" {
		t.Fatalf("redo: %q", got)
	}
}

func TestUndoCommitsPending(t *testing.T) {
	b := NewBuffer("x", text.FromBytes(nil))
	b.Insert(0, []byte("a"))
	if _, ok := b.Undo(); !ok || b.Text().String() != "" {
		t.Fatalf("undo of pending edit: %q", b.Text())
	}
}

func TestSelectionsMerge(t *testing.T) {
	w := NewWindow(NewBuffer("x", text.FromBytes([]byte("0123456789"))))
	w.SetSelections([]Selection{{6, 8}, {0, 1}, {7, 9}, {1, 3}, {5, 5}}, 2)
	want := []Selection{{0, 3}, {5, 5}, {6, 9}}
	if got := w.Selections(); !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if w.Primary() != 2 {
		t.Fatalf("primary = %d, want 2", w.Primary())
	}
	if n := w.Buffer().Marks().Len(); n != 6 {
		t.Fatalf("marks = %d, want 6 (old ones released)", n)
	}
}

func TestParseKeys(t *testing.T) {
	tests := map[string]string{
		"dd":         "dd",
		"<C-w>v":     "<C-w>v",
		"<space>f":   "<Space>f",
		"<lt>":       "<lt>",
		"<esc><CR>":  "<Esc><CR>",
		"<C-S-Left>": "<C-S-Left>",
		"<M-x>é":     "<M-x>é",
		"<F12>":      "<F12>",
		"a<b":        "a<lt>b",
	}
	for in, want := range tests {
		keys, err := ParseKeys(in)
		if err != nil {
			t.Errorf("ParseKeys(%q): %v", in, err)
			continue
		}
		var got string
		for _, k := range keys {
			got += k.String()
		}
		if got != want {
			t.Errorf("ParseKeys(%q) = %q, want %q", in, got, want)
		}
	}
	if _, err := ParseKeys("<X-a>"); err == nil {
		t.Error("<X-a>: no error")
	}
}
