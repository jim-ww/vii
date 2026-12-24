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

func TestOptionsEditorSettings(t *testing.T) {
	e := editor.New(editor.NewBuffer("", text.FromBytes(nil)))
	cfg := Defaults()
	cfg.Wrap, cfg.ScrollOff, cfg.Indent, cfg.MessageLine = false, 8, "  ", true
	cfg.DiagnosticText = false
	cfg.DiagnosticSigns.Error = "●"
	if err := e.Use(cfg.Bundle()); err != nil {
		t.Fatal(err)
	}
	ds := e.DiagnosticStyle
	if e.Wrap || !e.WrapWords || e.ScrollOff != 8 || e.Indent != "  " || !e.MessageLine || ds.EOL ||
		ds.Signs[editor.SeverityError] != "●" || ds.Signs[editor.SeverityWarning] != "W" {
		t.Fatalf("wrap %v words %v scrolloff %d indent %q messageline %v eol %v signs %q",
			e.Wrap, e.WrapWords, e.ScrollOff, e.Indent, e.MessageLine, ds.EOL, ds.Signs)
	}
}

// The defaults keep the core's behavior apart from scrolloff.
func TestOptionsDefaultsMatchCore(t *testing.T) {
	core := editor.New(editor.NewBuffer("", text.FromBytes(nil)))
	e := editor.New(editor.NewBuffer("", text.FromBytes(nil)))
	if err := e.Use(Bundle()); err != nil {
		t.Fatal(err)
	}
	if e.Wrap != core.Wrap || e.IncSearch != core.IncSearch || e.WrapWords != core.WrapWords || e.BreakIndent != core.BreakIndent ||
		e.Indent != core.Indent || e.MessageLine != core.MessageLine || e.DiagnosticStyle.EOL != core.DiagnosticStyle.EOL ||
		e.DiagnosticStyle.Signs != core.DiagnosticStyle.Signs {
		t.Fatal("options defaults differ from the core's")
	}
}
