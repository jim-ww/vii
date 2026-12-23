package readline

import (
	"testing"

	"github.com/jim-ww/vii/editor"

	"github.com/jim-ww/vii/text"
)

func TestWords(t *testing.T) {
	tx := text.FromBytes([]byte("foo.bar  baz"))
	if got := wordForward(tx, 0); got != 3 {
		t.Errorf("forward from 0: %d", got)
	}
	if got := wordForward(tx, 4); got != 9 {
		t.Errorf("forward from 4: %d", got)
	}
	if got := wordBack(tx, 9); got != 4 {
		t.Errorf("back from 9: %d", got)
	}
	if got := wordBack(tx, 4); got != 3 {
		t.Errorf("back from 4: %d", got)
	}
}

func TestKeys(t *testing.T) {
	e := editor.New(editor.NewBuffer("", text.FromBytes([]byte("foo bar"))))
	if err := e.Use(Bundle()); err != nil {
		t.Fatal(err)
	}
	ks, err := editor.ParseKeys("A<M-b><M-BS>x<Esc>")
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range ks {
		e.Handle(k)
	}
	if got := e.Window().Buffer().Text().String(); got != "xbar" {
		t.Fatalf("got %q", got)
	}
}
