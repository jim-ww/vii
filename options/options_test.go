package options

import (
	"testing"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

func TestOptions(t *testing.T) {
	e := editor.New(editor.NewBuffer("", text.FromBytes(nil)))
	cfg := Defaults()
	cfg.TabMarker = "›"
	if err := e.Use(cfg.Bundle()); err != nil {
		t.Fatal(err)
	}
	if len(e.Gutter) != 2 || !e.IgnoreCase || e.TabMarker != "›" {
		t.Fatalf("gutter %d, ignorecase %v, marker %q", len(e.Gutter), e.IgnoreCase, e.TabMarker)
	}
}
