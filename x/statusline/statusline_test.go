package statusline

import (
	"strings"
	"testing"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

func TestLine(t *testing.T) {
	e := editor.New(editor.NewBuffer("f.go", text.FromBytes([]byte("ab\ncd\n"))))
	if err := e.Use(Bundle()); err != nil {
		t.Fatal(err)
	}
	ks, _ := editor.ParseKeys("jlix")
	for _, k := range ks {
		e.Handle(k)
	}
	g := editor.NewGrid(60, 5)
	e.Render(g)
	status := strings.Split(g.String(), "\n")[3]
	if !strings.HasPrefix(status, " INSERT » f.go [+]") || !strings.HasSuffix(strings.TrimRight(status, " "), "« 2, 3") {
		t.Fatalf("%q", status)
	}
}
