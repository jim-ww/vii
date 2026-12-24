package editor

import (
	"strings"
	"testing"
)

type dirFS struct {
	memFS
	wd string
}

func (d *dirFS) Getwd() (string, error) { return d.wd, nil }
func (d *dirFS) Chdir(dir string) error {
	if !strings.HasPrefix(dir, "/") {
		dir = d.wd + "/" + dir
	}
	d.wd = dir
	return nil
}

func TestCd(t *testing.T) {
	fsys := &dirFS{memFS{"a.txt": []byte("a\n")}, "/p"}
	b, _ := OpenBuffer(fsys, "a.txt")
	e := New(b)
	e.FS = fsys
	e.Home = "/home/u"
	typeKeys(t, e, ":cd sub<CR>")
	if fsys.wd != "/p/sub" || e.Message() != "/p/sub" || b.Path != "/p/a.txt" {
		t.Fatalf(":cd sub: wd %q msg %q path %q", fsys.wd, e.Message(), b.Path)
	}
	typeKeys(t, e, ":cd -<CR>")
	if fsys.wd != "/p" {
		t.Fatalf(":cd -: %q", fsys.wd)
	}
	typeKeys(t, e, ":lcd<CR>:pwd<CR>")
	if fsys.wd != "/home/u" || e.Message() != "/home/u" {
		t.Fatalf(":lcd, :pwd: %q %q", fsys.wd, e.Message())
	}
	e = newEditor(t, "|x")
	typeKeys(t, e, ":pwd<CR>")
	if e.Message() != "no working directory here" {
		t.Fatalf("without a WorkDirFS: %q", e.Message())
	}
}
