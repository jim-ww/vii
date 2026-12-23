package run

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/osfs"
	"github.com/jim-ww/vii/text"
)

func TestOpenSelection(t *testing.T) {
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, ".git"), 0o755)
	target := filepath.Join(dir, "chosen.txt")
	os.WriteFile(target, []byte("hi\n"), 0o644)
	e := editor.New(editor.NewBuffer(filepath.Join(dir, "a.txt"), text.FromBytes(nil)))
	e.FS = osfs.FS{}
	cfg := Config{Commands: map[string]Command{"\\": {Args: []string{"sh", "-c", "echo chosen.txt; test \"$PWD\" = {root}"}, Open: true}}}
	if err := e.Use(cfg.Bundle()); err != nil {
		t.Fatal(err)
	}
	ks, _ := editor.ParseKeys("\\")
	e.Handle(ks[0])
	in := e.TakeInteractive()
	if in == nil {
		t.Fatal("nothing to run")
	}
	e.InteractiveDone(in, in.Run())
	if p := e.Window().Buffer().Path; p != target {
		t.Fatalf("showing %s", p)
	}
}
