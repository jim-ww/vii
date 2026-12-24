package editor

import (
	"testing"

	"github.com/jim-ww/vii/text"
)

func TestSetHistory(t *testing.T) {
	e := newEditor(t, "|one\n")
	typeKeys(t, e, "xxAtwo<Esc>")
	b := e.Window().Buffer()
	b.MarkSaved()
	st, err := b.History().Store()
	if err != nil {
		t.Fatal(err)
	}
	e2 := newEditor(t, "|"+b.Text().String())
	b2 := e2.Window().Buffer()
	h, err := text.Restore(b2.Text(), st)
	if err != nil {
		t.Fatal(err)
	}
	if err := b2.SetHistory(h); err != nil {
		t.Fatal(err)
	}
	typeKeys(t, e2, "uu")
	if got := b2.Text().String(); got != "ne\n" {
		t.Fatalf("after uu: %q", got)
	}
	typeKeys(t, e2, "u")
	if got := b2.Text().String(); got != "one\n" || !b2.Modified() {
		t.Fatalf("after u: %q", got)
	}
	b2.Insert(0, []byte("x"))
	if b2.SetHistory(h) == nil {
		t.Fatal("set a history over a changed buffer")
	}
}
