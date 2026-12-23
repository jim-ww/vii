package session

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/osfs"
)

func TestPositions(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f.txt")
	os.WriteFile(file, []byte("one\ntwo\nthree\n"), 0o644)
	cfg := Defaults()
	cfg.Dir = dir
	open := func() *editor.Editor {
		b, err := editor.OpenBuffer(osfs.FS{}, file)
		if err != nil {
			t.Fatal(err)
		}
		e := editor.New(b)
		e.FS = osfs.FS{}
		if err := e.Use(cfg.Bundle()); err != nil {
			t.Fatal(err)
		}
		return e
	}
	e := open()
	ks, _ := editor.ParseKeys("2jl")
	for _, k := range ks {
		e.Handle(k)
	}
	e.Close()
	e = open()
	if head := e.Window().Selections()[0].Head; head != 9 {
		t.Fatalf("restored cursor %d, want 9", head)
	}
	if _, err := os.Stat(filepath.Join(dir, "session.json")); err != nil {
		t.Fatal(err)
	}
}
