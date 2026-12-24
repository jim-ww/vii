package filter

import (
	"strings"
	"testing"
	"time"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

func run(t *testing.T, in, keys string) string {
	t.Helper()
	e := editor.New(editor.NewBuffer("x", text.FromBytes([]byte(in))))
	cfg := Defaults()
	cfg.Shell = "sh"
	if err := e.Use(cfg.Bundle()); err != nil {
		t.Fatal(err)
	}
	ks, _ := editor.ParseKeys(keys)
	for _, k := range ks {
		e.Handle(k)
	}
	b := e.Window().Buffer()
	deadline := time.Now().Add(5 * time.Second)
	v := b.Version()
	for time.Now().Before(deadline) && b.Version() == v {
		select {
		case <-e.Wake():
			e.RunPosted()
		case <-time.After(10 * time.Millisecond):
		}
	}
	return b.Text().String()
}

func TestFilter(t *testing.T) {
	if got := run(t, "c\nb\na\n\nz\n", "!ipsort<CR>"); got != "a\nb\nc\n\nz\n" {
		t.Errorf("!ip sort: %q", got)
	}
	if got := run(t, "x\nb\na\n", ":2,3!sort<CR>"); got != "x\na\nb\n" {
		t.Errorf(":2,3!sort: %q", got)
	}
	if got := run(t, "a\n", ":r !echo hi<CR>"); got != "a\nhi\n" {
		t.Errorf(":r !echo: %q", got)
	}
	if got := run(t, "hello\n", "Vj!tr a-z A-Z<CR>"); got != "HELLO\n" {
		t.Errorf("visual filter: %q", got)
	}
}

func TestWriteCommand(t *testing.T) {
	e := editor.New(editor.NewBuffer("x", text.FromBytes([]byte("a\nb\nc\n"))))
	cfg := Defaults()
	cfg.Shell = "sh"
	if err := e.Use(cfg.Bundle()); err != nil {
		t.Fatal(err)
	}
	ks, _ := editor.ParseKeys(":2,3w !tr a-z A-Z<CR>")
	for _, k := range ks {
		e.Handle(k)
	}
	g := editor.NewGrid(40, 10)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-e.Wake():
			e.RunPosted()
		case <-time.After(10 * time.Millisecond):
		}
		e.Render(g)
		if s := g.String(); strings.Contains(s, "B") && strings.Contains(s, "C") {
			return
		}
	}
	t.Fatalf("no output shown:\n%s", g.String())
}
