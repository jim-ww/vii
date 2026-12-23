package osfs

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jim-ww/vii/editor"
)

func TestReadOnlySave(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes anything")
	}
	path := filepath.Join(t.TempDir(), "ro.txt")
	os.WriteFile(path, []byte("a\n"), 0o444)
	b, err := editor.OpenBuffer(FS{}, path)
	if err != nil {
		t.Fatal(err)
	}
	e := editor.New(b)
	e.FS = FS{}
	press := func(s string) {
		ks, _ := editor.ParseKeys(s)
		for _, k := range ks {
			e.Handle(k)
		}
	}
	press("ix<Esc>:w<CR>")
	if data, _ := os.ReadFile(path); string(data) != "a\n" || !strings.Contains(e.Message(), "read-only") {
		t.Fatalf("read-only file written: %q, message %q", data, e.Message())
	}
	press(":w!<CR>")
	if data, _ := os.ReadFile(path); string(data) != "xa\n" {
		t.Fatalf(":w! did not write: %q (%q)", data, e.Message())
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o444 {
		t.Fatalf("permissions changed to %v", fi.Mode().Perm())
	}
	if !strings.Contains(e.Message(), "written") {
		t.Fatalf("message %q", e.Message())
	}
	err = FS{}.Save(filepath.Join(t.TempDir(), "nodir", "x"), nil)
	if err == nil || !strings.Contains(err.Error(), "no directory") {
		t.Fatalf("missing directory: %v", err)
	}
	_ = errors.Is
}
