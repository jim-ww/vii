package autoreload

import (
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/osfs"
)

func TestReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	os.WriteFile(path, []byte("a\n"), 0o644)
	b, err := editor.OpenBuffer(osfs.FS{}, path)
	if err != nil {
		t.Fatal(err)
	}
	e := editor.New(b)
	e.FS = osfs.FS{}
	if err := e.Use(Config{}.Bundle()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	os.WriteFile(path, []byte("b\n"), 0o644)
	e.Handle(editor.Focus{In: true})
	if got := b.Text().String(); got != "b\n" {
		t.Fatalf("after focus: %q", got)
	}
	// Unsaved changes are kept.
	ks, _ := editor.ParseKeys("ix<Esc>")
	for _, k := range ks {
		e.Handle(k)
	}
	time.Sleep(10 * time.Millisecond)
	os.WriteFile(path, []byte("c\n"), 0o644)
	e.Handle(editor.Focus{In: true})
	if got := b.Text().String(); got != "xb\n" { // the cursor stayed at 1:1
		t.Fatalf("modified buffer reloaded: %q", got)
	}
}

func TestInterval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "f")
		os.WriteFile(path, []byte("a\n"), 0o644)
		b, err := editor.OpenBuffer(osfs.FS{}, path)
		if err != nil {
			t.Fatal(err)
		}
		e := editor.New(b)
		e.FS = osfs.FS{}
		if err := e.Use(Config{Interval: time.Second}.Bundle()); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"b\n", "c\n"} {
			os.WriteFile(path, []byte(want), 0o644)
			time.Sleep(1500 * time.Millisecond)
			synctest.Wait()
			e.RunPosted()
			if got := b.Text().String(); got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		}
	})
}
