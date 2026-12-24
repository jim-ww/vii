package editor

import (
	"io/fs"
	"path"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
)

// treeFS is a memFS whose names may hold directories.
type treeFS struct{ memFS }

func (t treeFS) ReadDir(dir string) ([]fs.DirEntry, error) {
	dir = path.Clean(dir)
	seen := map[string]bool{}
	var out []fs.DirEntry
	for name := range t.memFS {
		rel := name
		if dir != "." {
			if !strings.HasPrefix(name, dir+"/") {
				continue
			}
			rel = name[len(dir)+1:]
		}
		first, _, isDir := strings.Cut(rel, "/")
		if seen[first] {
			continue
		}
		seen[first] = true
		out = append(out, fs.FileInfoToDirEntry(dirInfo{fakeInfo{first}, isDir}))
	}
	if len(out) == 0 {
		return nil, fs.ErrNotExist
	}
	return out, nil
}

type dirInfo struct {
	fakeInfo
	dir bool
}

func (d dirInfo) IsDir() bool { return d.dir }

func TestVimgrep(t *testing.T) { synctest.Test(t, testVimgrep) }

func testVimgrep(t *testing.T) {
	fsys := treeFS{memFS{"a.go": []byte("foo\nbar foo foo\n"), "x/b.go": []byte("nothing\nfoo\n"), "c.txt": []byte("foo\n")}}
	e := openTest(t, fsys.memFS, "a.go")
	e.FS = fsys
	typeKeys(t, e, "dd:vimgrep /foo/ **/*.go<CR>")
	settle(e)
	var got []string
	for _, it := range e.Quickfix() {
		got = append(got, it.Text)
	}
	if want := []string{"a.go:1: bar foo foo", "x/b.go:2: foo"}; !slices.Equal(got, want) {
		t.Fatalf("matches %q, want %q (%s)", got, want, e.Message())
	}
	if l := e.Quickfix()[0].Loc; l.Col != 5 {
		t.Errorf("col %d", l.Col)
	}
	if e.Message() != "(1 of 2) a.go:1: bar foo foo" {
		t.Errorf("jump: %q", e.Message())
	}
	typeKeys(t, e, ":vim /foo/gj *.go x/*<CR>")
	settle(e)
	if n := len(e.Quickfix()); n != 3 || e.Message() != "3 matches in the quickfix list" {
		t.Errorf("gj: %d, %q", n, e.Message())
	}
	typeKeys(t, e, ":vim zzz *.go<CR>")
	settle(e)
	if e.Message() != "no match: zzz" {
		t.Errorf("no match: %q", e.Message())
	}
}
