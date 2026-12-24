package inspect_test

import (
	"strings"
	"testing"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/inspect"
	"github.com/jim-ww/vii/internal/vitest"
)

func screen(e *editor.Editor) string {
	g := editor.NewGrid(60, 12)
	e.Render(g)
	return g.String()
}

func TestCommands(t *testing.T) {
	e := vitest.Open(t, map[string]string{"f": "aé\n\tx\n"}, "f", inspect.Bundle())
	vitest.Keys(t, e, "ga")
	if e.Message() != "<a> 97, Hex 61, Oct 141" {
		t.Errorf("ga: %q", e.Message())
	}
	vitest.Keys(t, e, "lga")
	if e.Message() != "<é> 233, Hex 00e9, Oct 351, UTF-8 c3 a9" {
		t.Errorf("ga on é: %q", e.Message())
	}
	vitest.Keys(t, e, "\"ayyjmbmC:reg<CR>")
	if g := screen(e); !strings.Contains(g, `l  "a   aé^J`) {
		t.Errorf(":reg shows\n%s", g)
	}
	vitest.Keys(t, e, "<Esc>:marks<CR>")
	g := screen(e)
	if !strings.Contains(g, " b      2    0 ^Ix") || !strings.Contains(g, " C      2    0 f") {
		t.Errorf(":marks shows\n%s", g)
	}
	vitest.Keys(t, e, "<Esc>xxuxu:undolist<CR>")
	if g := screen(e); !strings.Contains(g, "     3       2  just now") || !strings.Contains(g, "current: 1") {
		t.Errorf(":undolist shows\n%s", g)
	}
	vitest.Keys(t, e, "<Esc>ggG:jumps<CR>")
	if g := screen(e); !strings.Contains(g, "   1     1    0 aé") {
		t.Errorf(":jumps shows\n%s", g)
	}
}

func TestMessages(t *testing.T) {
	e := vitest.Open(t, map[string]string{"f": "x\n"}, "f", inspect.Bundle())
	vitest.Keys(t, e, ":nosuch<CR>")
	screen(e)
	vitest.Keys(t, e, "j")
	screen(e)
	vitest.Keys(t, e, ":messages<CR>")
	if g := screen(e); !strings.Contains(g, "not a command: nosuch") {
		t.Fatalf(":messages shows\n%s", g)
	}
}
