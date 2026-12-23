package editor

import (
	"strings"
	"testing"
)

func TestDiagnosticsStore(t *testing.T) {
	e := newEditor(t, "|ok\nbad one\nok\nbad two\n")
	b := e.Window().Buffer()
	b.SetDiagnostics("lint", []Diagnostic{{Range: Range{3, 6}, Severity: SeverityError, Message: "first", Source: "lint"}})
	b.SetDiagnostics("lsp", []Diagnostic{{Range: Range{14, 17}, Severity: SeverityWarning, Message: "second\nmore", Source: "lsp"}})
	if c := b.DiagnosticCounts(); c[1] != 1 || c[2] != 1 {
		t.Fatalf("counts %v", c)
	}
	g := render(e, 30, 7)
	if !strings.Contains(strings.Split(g.String(), "\n")[1], "■ first") || g.Cell(0, 1).Style.Underline != UnderlineCurly {
		t.Fatalf("render:\n%s", g)
	}
	// Diagnostics follow edits.
	typeKeys(t, e, "Ox<Esc>")
	if d := b.Diagnostics(); d[0].Range.Start != 5 {
		t.Fatalf("after insert: %+v", d[0].Range)
	}
	typeKeys(t, e, "gg]d")
	if head := e.Window().Selections()[0].Head; head != 5 || e.Message() != "lint: first" {
		t.Fatalf("]d: %d %q", head, e.Message())
	}
	typeKeys(t, e, "]d]d")
	if head := e.Window().Selections()[0].Head; head != 5 {
		t.Fatalf("]d wraps: %d", head)
	}
	typeKeys(t, e, "[d")
	if head := e.Window().Selections()[0].Head; head != 16 {
		t.Fatalf("[d: %d", head)
	}
	b.SetDiagnostics("lsp", nil)
	if len(b.Diagnostics()) != 1 {
		t.Fatal("clearing a source")
	}
}
