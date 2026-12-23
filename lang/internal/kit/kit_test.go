package kit_test

import (
	"testing"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/lang/docker"
	"github.com/jim-ww/vii/lang/golang"
	"github.com/jim-ww/vii/lang/lua"
	"github.com/jim-ww/vii/lang/nix"
	"github.com/jim-ww/vii/lang/python"
	"github.com/jim-ww/vii/lang/sql"
	"github.com/jim-ww/vii/lang/svelte"
	"github.com/jim-ww/vii/lang/tailwind"
	"github.com/jim-ww/vii/lang/templ"
	"github.com/jim-ww/vii/lang/typescript"
	"github.com/jim-ww/vii/lang/web"
	"github.com/jim-ww/vii/text"
)

// Every language package installs alongside the others, registers its
// languages, and a nil part is skipped.
func TestAll(t *testing.T) {
	e := editor.New(editor.NewBuffer("x.go", text.FromBytes(nil)))
	g := golang.Defaults()
	g.Lint = nil
	err := e.Use(g.Bundle(), templ.Bundle(), typescript.Bundle(), svelte.Bundle(), web.Bundle(), tailwind.Bundle(),
		nix.Bundle(), lua.Bundle(), python.Bundle(), sql.Bundle(), docker.Bundle())
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"go", "templ", "tsx", "svelte", "html", "json", "nix", "lua", "python", "sql", "dockerfile", "dockercompose"} {
		if e.Language(n) == nil {
			t.Errorf("language %s missing", n)
		}
	}
	if l := e.Window().Buffer().Language(); l == nil || l.Name != "go" {
		t.Fatalf("x.go detected as %v", l)
	}
}
