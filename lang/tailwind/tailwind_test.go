package tailwind

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/format"
	"github.com/jim-ww/vii/lang"
	"github.com/jim-ww/vii/osfs"
)

// save writes a.html with classes in a project with package.json and
// returns the file once written.
func save(t *testing.T, packageJSON string) string {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "package.json"), []byte(packageJSON), 0o644)
	path := filepath.Join(dir, "a.html")
	os.WriteFile(path, []byte(`<div class="p-4 flex m-2"></div>`+"\n"), 0o644)
	old := time.Now().Add(-time.Hour)
	os.Chtimes(path, old, old)
	b, err := editor.OpenBuffer(osfs.FS{}, path)
	if err != nil {
		t.Fatal(err)
	}
	e := editor.New(b)
	e.FS = osfs.FS{}
	if err := e.Use(lang.Bundle(), format.Defaults().Bundle(), Config{Sort: Defaults().Sort}.Bundle()); err != nil {
		t.Fatal(err)
	}
	ks, _ := editor.ParseKeys(":w<CR>")
	for _, k := range ks {
		e.Handle(k)
	}
	deadline := time.Now().Add(10 * time.Second)
	for written(path, old) == "" {
		if time.Now().After(deadline) {
			t.Fatalf("not saved (message %q)", e.Message())
		}
		select {
		case <-e.Wake():
			e.RunPosted()
		case <-time.After(10 * time.Millisecond):
		}
	}
	return written(path, old)
}

// written returns the file's content once modified after old.
func written(path string, old time.Time) string {
	if fi, err := os.Stat(path); err != nil || !fi.ModTime().After(old) {
		return ""
	}
	data, _ := os.ReadFile(path)
	return string(data)
}

func TestSortClasses(t *testing.T) {
	if _, err := exec.LookPath("biome"); err != nil {
		t.Skip("biome not in PATH")
	}
	if got, want := save(t, `{"devDependencies": {"tailwindcss": "4"}}`), `<div class="m-2 flex p-4"></div>`+"\n"; got != want {
		t.Errorf("with tailwind: %q, want %q", got, want)
	}
	if got, want := save(t, `{}`), `<div class="p-4 flex m-2"></div>`+"\n"; got != want {
		t.Errorf("without tailwind: %q, want %q", got, want)
	}
}
