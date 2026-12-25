package wordcomplete_test

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/internal/vitest"
	"github.com/jim-ww/vii/x/wordcomplete"
)

func menu(e *editor.Editor) string {
	g := editor.NewGrid(30, 6)
	e.Render(g)
	return g.String()
}

func TestComplete(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := vitest.Open(t, map[string]string{"f": "fooBar fooBaz other\n"}, "f", wordcomplete.Bundle())
		type_ := func(keys string) {
			vitest.Keys(t, e, keys)
			time.Sleep(time.Second)
			vitest.Settle(e)
		}
		type_("Ofo")
		if strings.Contains(menu(e), "word") {
			t.Fatal("menu before 3 characters")
		}
		type_("o")
		if m := menu(e); strings.Count(m, "word") != 2 || strings.Contains(m, "other word") {
			t.Fatalf("menu:\n%s", m)
		}
		type_("Bar<CR><Esc>")
		if got := e.Window().Buffer().Text().String(); got != "fooBar\nfooBar fooBaz other\n" {
			t.Fatalf("accepted: %q", got)
		}
	})
}
