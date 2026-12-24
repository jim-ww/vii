package editor

import (
	"strings"
	"testing"

	"github.com/jim-ww/vii/text"
)

func TestPackageSources(t *testing.T) {
	e := New(NewBuffer("", text.FromBytes([]byte("abc"))))
	a := &Action{Name: "a", Fn: func(c *Context, _ int) { c.Message("a") }}
	b := &Action{Name: "b", Fn: func(c *Context, _ int) { c.Message("b") }}
	pkgA := PackageFunc("pkg-a", func(e *Editor) error { return e.Normal.Keys.Bind("<Space>x", a) })
	pkgB := PackageFunc("pkg-b", func(e *Editor) error { return e.Normal.Keys.Bind("<Space>x", b) })
	if err := e.Use(pkgA); err != nil {
		t.Fatal(err)
	}
	err := e.Use(pkgB)
	if err == nil || !strings.Contains(err.Error(), "pkg-a") || !strings.Contains(err.Error(), "pkg-b") {
		t.Fatalf("conflict error %v", err)
	}
	// A package may replace core defaults.
	over := PackageFunc("pkg-x", func(e *Editor) error { return e.Normal.Keys.Bind("x", b) })
	if err := e.Use(over); err != nil {
		t.Fatalf("replacing a core binding: %v", err)
	}
	// main.go wins over packages, in either order.
	if err := e.Normal.Keys.Bind("<Space>x", b); err != nil {
		t.Fatal(err)
	}
	lateA := PackageFunc("pkg-a2", func(e *Editor) error { return e.Normal.Keys.Bind("<Space>x", a) })
	if err := e.Use(lateA); err != nil {
		t.Fatal(err)
	}
	typeKeys(t, e, "<Space>x")
	if e.Message() != "b" {
		t.Fatalf("main.go binding lost: %q", e.Message())
	}
	var src string
	for _, bi := range e.Normal.Keys.Bindings() {
		if bi.Keys == "<Space>x" {
			src = bi.Source
		}
	}
	if src != "main.go" {
		t.Fatalf("source %q", src)
	}
	// Commands follow the same rules.
	if err := e.Use(PackageFunc("cmd-a", func(e *Editor) error { return e.Command(a, "foo") })); err != nil {
		t.Fatal(err)
	}
	if err := e.Use(PackageFunc("cmd-b", func(e *Editor) error { return e.Command(b, "foo") })); err == nil {
		t.Fatal("command conflict: no error")
	}
}

func TestAsDefault(t *testing.T) {
	weak := PackageFunc("weak", func(e *Editor) error {
		return e.AsDefault(func() error {
			return e.Normal.Keys.Bind("K", &Action{Name: "weak", Fn: func(c *Context, _ int) { c.Message("weak") }})
		})
	})
	strong := PackageFunc("strong", func(e *Editor) error {
		return e.Normal.Keys.Bind("K", &Action{Name: "strong", Fn: func(c *Context, _ int) { c.Message("strong") }})
	})
	for _, order := range [][]Package{{weak, strong}, {strong, weak}} {
		e := newEditor(t, "|a\n")
		if err := e.Use(order...); err != nil {
			t.Fatal(err)
		}
		typeKeys(t, e, "K")
		if e.Message() != "strong" {
			t.Fatalf("%s first: %q", order[0].Name(), e.Message())
		}
	}
}
