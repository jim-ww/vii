package pick

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/osfs"
	"github.com/jim-ww/vii/text"
)

func run(t *testing.T, e *editor.Editor, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out (message %q)", e.Message())
		}
		select {
		case <-e.Wake():
			e.RunPosted()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func press(e *editor.Editor, keys string) {
	ks, _ := editor.ParseKeys(keys)
	for _, k := range ks {
		e.Handle(k)
	}
}

func setup(t *testing.T) *editor.Editor {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "sub"), 0o755)
	os.WriteFile(filepath.Join(dir, "sub", "needle.go"), []byte("package sub\n\nfunc Needle() {}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "other.txt"), []byte("hay\n"), 0o644)
	wd, _ := os.Getwd()
	os.Chdir(dir)
	t.Cleanup(func() { os.Chdir(wd) })
	e := editor.New(editor.NewBuffer("", text.FromBytes(nil)))
	e.FS = osfs.FS{}
	cfg := Defaults()
	cfg.Git = "git-not-installed" // walk the directory
	if err := e.Use(cfg.Bundle()); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestFiles(t *testing.T) {
	e := setup(t)
	press(e, "<Space>sf")
	run(t, e, func() bool { return e.Mode() == e.PickerMode })
	press(e, "needle<CR>")
	if got := e.Window().Buffer().Path; got != filepath.Join("sub", "needle.go") {
		t.Fatalf("opened %q", got)
	}
}

func TestGrep(t *testing.T) {
	if _, err := os.Stat("/run/current-system/sw/bin/rg"); err != nil {
		t.Skip("no ripgrep")
	}
	e := setup(t)
	press(e, "<Space>sg")
	press(e, "Needle")
	time.Sleep(200 * time.Millisecond)
	run(t, e, func() bool {
		g := editor.NewGrid(100, 20)
		e.Render(g)
		return strings.Contains(g.String(), "needle.go:3")
	})
	press(e, "<CR>")
	b := e.Window().Buffer()
	if b.Path != filepath.Join("sub", "needle.go") {
		t.Fatalf("opened %q", b.Path)
	}
	head := e.Window().Selections()[0].Head
	if w, _ := b.Text().Bytes(head, 6); string(w) != "Needle" {
		t.Fatalf("cursor at %q", w)
	}
}

func TestParseVimgrep(t *testing.T) {
	it, ok := parseVimgrep("/r/a/b.go:12:5:  x := y:z", "/r")
	if !ok || it.Text != "a/b.go:12: x := y:z" || it.Value.(match).line != 11 || it.Value.(match).col != 4 {
		t.Fatalf("%+v %v", it, ok)
	}
}
