package keys

import (
	"testing"

	"github.com/jim-ww/vii/internal/edtest"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

func TestKeys(t *testing.T) {
	e := editor.New(editor.NewBuffer("", text.FromBytes([]byte("a\nb\nc\n"))))
	cfg := Config{Normal: map[string]string{"<Space>j": "down", "Q": ":2", "x": ""}}
	if err := e.Use(cfg.Bundle()); err != nil {
		t.Fatal(err)
	}
	edtest.Press(e, "<Space>j")
	if h := e.Window().Selections()[0].Head; h != 2 {
		t.Fatalf("<Space>j moved to %d", h)
	}
	edtest.Press(e, "ggQ")
	if h := e.Window().Selections()[0].Head; h != 2 {
		t.Fatalf("Q (:2) moved to %d", h)
	}
	edtest.Press(e, "x")
	if e.Window().Buffer().Text().String() != "a\nb\nc\n" {
		t.Fatal("unbound x still deletes")
	}
}

func TestCommandOpeningPicker(t *testing.T) {
	e := editor.New(editor.NewBuffer("", text.FromBytes([]byte("a\n"))))
	if err := e.Use(Config{Normal: map[string]string{"<Space>?": ":keys"}}.Bundle()); err != nil {
		t.Fatal(err)
	}
	edtest.Press(e, "<Space>?")
	e.Render(editor.NewGrid(80, 20))
}
