package tabs

import (
	"strings"
	"testing"

	"github.com/jim-ww/vii/internal/edtest"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

func newEditor(t *testing.T) *editor.Editor {
	t.Helper()
	e := editor.New(editor.NewBuffer("a.txt", text.FromBytes([]byte("aaa\n"))))
	if err := e.Use(Bundle()); err != nil {
		t.Fatal(err)
	}
	return e
}

func screen(e *editor.Editor) []string {
	g := editor.NewGrid(40, 6)
	e.Render(g)
	return strings.Split(g.String(), "\n")
}

func TestTabs(t *testing.T) {
	e := newEditor(t)
	if rows := screen(e); strings.Contains(rows[0], " 1 ") {
		t.Fatalf("tab line with one tab: %q", rows[0])
	}
	edtest.Press(e, ":tabnew<CR>")
	rows := screen(e)
	if !strings.Contains(rows[0], " 1 a.txt  2 a.txt") {
		t.Fatalf("tab line %q", rows[0])
	}
	// Splits belong to their tab.
	edtest.Press(e, ":vsplit<CR>")
	if n := len(e.Windows()); n != 2 {
		t.Fatalf("%d windows in tab 2", n)
	}
	edtest.Press(e, "gt")
	if n := len(e.Windows()); n != 1 {
		t.Fatalf("%d windows in tab 1", n)
	}
	edtest.Press(e, "2gt")
	if n := len(e.Windows()); n != 2 {
		t.Fatalf("2gt: %d windows", n)
	}
	// :q closes windows, then the tab.
	edtest.Press(e, ":q<CR>:q<CR>")
	if e.Quitting() {
		t.Fatal(":q in a tab quit the editor")
	}
	if rows := screen(e); strings.Contains(rows[0], " 2 ") {
		t.Fatalf("tab not closed: %q", rows[0])
	}
	edtest.Press(e, ":q<CR>")
	if !e.Quitting() {
		t.Fatal(":q in the last tab's last window didn't quit")
	}
}

func TestTabOnlyAndClose(t *testing.T) {
	e := newEditor(t)
	edtest.Press(e, ":tabnew<CR>:tabnew<CR>:tabnew<CR>2gt")
	edtest.Press(e, ":tabonly<CR>")
	if rows := screen(e); strings.Contains(rows[0], " 2 ") {
		t.Fatalf("tabonly left %q", rows[0])
	}
	edtest.Press(e, ":tabclose<CR>")
	if e.Message() != "cannot close the last tab" {
		t.Fatalf("message %q", e.Message())
	}
}

// TestClosedBufferLeavesHiddenTabs checks a window in another tab stops
// showing a buffer closed meanwhile.
func TestClosedBufferLeavesHiddenTabs(t *testing.T) {
	e := newEditor(t)
	first := e.Window()
	b := first.Buffer()
	other := editor.NewBuffer("b.txt", text.FromBytes([]byte("bbb\n")))
	e.AddBuffer(other)
	edtest.Press(e, ":tabnew<CR>")
	edtest.Press(e, ":bd!<CR>")
	if first.Buffer() == b {
		t.Fatal("the hidden tab's window still shows the closed buffer")
	}
	edtest.Press(e, "gt")
	if e.Window() != first {
		t.Fatal("tab 1's window not focused")
	}
}
