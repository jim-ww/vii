package delve

import (
	"os"
	"strings"
	"testing"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

func TestBreakpoints(t *testing.T) {
	src := "package p\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) {\n\tx := 1\n\t_ = x\n}\n"
	e := editor.New(editor.NewBuffer("/tmp/p/p_test.go", text.FromBytes([]byte(src))))
	d := newDebugger(Defaults())
	if err := e.Use(d.pkg()); err != nil {
		t.Fatal(err)
	}
	press := func(s string) {
		ks, _ := editor.ParseKeys(s)
		for _, k := range ks {
			e.Handle(k)
		}
	}
	b := e.Window().Buffer()
	press("6G<Space>b")
	if n := len(b.Decorations(Source)); n != 1 {
		t.Fatalf("%d signs", n)
	}
	// The breakpoint follows edits above it.
	press("ggO// moved<Esc>")
	script, err := d.script(e)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(script)
	os.Remove(script)
	if !strings.Contains(string(data), "break /tmp/p/p_test.go:7\n") || !strings.HasSuffix(string(data), "continue\n") {
		t.Fatalf("script %q", data)
	}
	if got := enclosingTest(b.Text(), int64(strings.Index(b.Text().String(), "x := 1"))); got != "TestX" {
		t.Fatalf("enclosing test %q", got)
	}
	press("7G<Space>b")
	if n := len(b.Decorations(Source)); n != 0 {
		t.Fatalf("toggled off: %d signs", n)
	}
}
