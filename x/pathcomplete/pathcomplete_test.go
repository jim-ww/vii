package pathcomplete_test

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/internal/vitest"
	"github.com/jim-ww/vii/x/pathcomplete"
)

func menu(e *editor.Editor) string {
	g := editor.NewGrid(30, 8)
	e.Render(g)
	return g.String()
}

func TestComplete(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		files := map[string]string{"src/f.go": "\n", "src/lib/a.go": "", "src/lib/b.go": "", "src/lib/.hidden": "", "src/lib/sub/c": ""}
		e := vitest.Open(t, files, "src/f.go", pathcomplete.Bundle())
		type_ := func(keys string) {
			vitest.Keys(t, e, keys)
			time.Sleep(time.Second)
			vitest.Settle(e)
			vitest.Settle(e) // the listing the debounced call started
		}
		type_("i// x/")
		if strings.Contains(menu(e), "dir") {
			t.Fatal("menu after //")
		}
		type_("<Esc>Sload ./lib/")
		m := menu(e)
		if !strings.Contains(m, "sub/") || !strings.Contains(m, "a.go") || strings.Contains(m, ".hidden") {
			t.Fatalf("menu:\n%s", m)
		}
		if strings.Index(m, "sub/") > strings.Index(m, "a.go") {
			t.Fatalf("directories not first:\n%s", m)
		}
		type_("<CR>") // into sub/
		if !strings.Contains(menu(e), "c ") {
			t.Fatalf("menu in sub/:\n%s", menu(e))
		}
		type_("<CR><Esc>")
		if got := e.Window().Buffer().Text().String(); got != "load ./lib/sub/c\n" {
			t.Fatalf("accepted: %q", got)
		}
	})
}
