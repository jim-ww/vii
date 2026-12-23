package tabs

import (
	"strings"
	"testing"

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

func typeKeys(t *testing.T, e *editor.Editor, keys string) {
	t.Helper()
	ks, err := editor.ParseKeys(keys)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range ks {
		e.Handle(k)
	}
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
	typeKeys(t, e, ":tabnew<CR>")
	rows := screen(e)
	if !strings.Contains(rows[0], " 1 a.txt  2 a.txt") {
		t.Fatalf("tab line %q", rows[0])
	}
	// Splits belong to their tab.
	typeKeys(t, e, ":vsplit<CR>")
	if n := len(e.Windows()); n != 2 {
		t.Fatalf("%d windows in tab 2", n)
	}
	typeKeys(t, e, "gt")
	if n := len(e.Windows()); n != 1 {
		t.Fatalf("%d windows in tab 1", n)
	}
	typeKeys(t, e, "2gt")
	if n := len(e.Windows()); n != 2 {
		t.Fatalf("2gt: %d windows", n)
	}
	// :q closes windows, then the tab.
	typeKeys(t, e, ":q<CR>:q<CR>")
	if e.Quitting() {
		t.Fatal(":q in a tab quit the editor")
	}
	if rows := screen(e); strings.Contains(rows[0], " 2 ") {
		t.Fatalf("tab not closed: %q", rows[0])
	}
	typeKeys(t, e, ":q<CR>")
	if !e.Quitting() {
		t.Fatal(":q in the last tab's last window didn't quit")
	}
}

func TestTabOnlyAndClose(t *testing.T) {
	e := newEditor(t)
	typeKeys(t, e, ":tabnew<CR>:tabnew<CR>:tabnew<CR>2gt")
	typeKeys(t, e, ":tabonly<CR>")
	if rows := screen(e); strings.Contains(rows[0], " 2 ") {
		t.Fatalf("tabonly left %q", rows[0])
	}
	typeKeys(t, e, ":tabclose<CR>")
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
	typeKeys(t, e, ":tabnew<CR>")
	typeKeys(t, e, ":bd!<CR>")
	if first.Buffer() == b {
		t.Fatal("the hidden tab's window still shows the closed buffer")
	}
	typeKeys(t, e, "gt")
	if e.Window() != first {
		t.Fatal("tab 1's window not focused")
	}
}
