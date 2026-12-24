// Package vitest helps test packages: an editor on files in a temporary
// directory, typing keys, and finishing background work.
package vitest

import (
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/osfs"
)

// Open writes files into a new working directory and returns an editor
// on open (one of them) with pkgs installed.
func Open(t *testing.T, files map[string]string, open string, pkgs ...editor.Package) *editor.Editor {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	for name, data := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := editor.OpenBuffer(osfs.FS{}, open)
	if err != nil {
		t.Fatal(err)
	}
	e := editor.New(b)
	e.FS = osfs.FS{}
	if err := e.Use(pkgs...); err != nil {
		t.Fatal(err)
	}
	return e
}

// Keys types keys in vim notation.
func Keys(t *testing.T, e *editor.Editor, keys string) {
	t.Helper()
	ks, err := editor.ParseKeys(keys)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range ks {
		e.Handle(k)
	}
}

// Settle finishes background work and applies its results; the test
// must run in a synctest bubble.
func Settle(e *editor.Editor) {
	synctest.Wait()
	e.RunPosted()
}

// Line returns the cursor's line, from 1.
func Line(e *editor.Editor) int {
	w := e.Window()
	l, _ := w.Buffer().Text().LineOf(w.Selections()[w.Primary()].Head)
	return int(l) + 1
}
