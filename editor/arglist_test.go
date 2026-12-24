package editor

import (
	"io/fs"
	"path"
	"slices"
	"strings"
	"testing"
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

func TestGlob(t *testing.T) {
	fsys := treeFS{memFS{"a.go": nil, "b.txt": nil, ".h.go": nil, "x/c.go": nil, "x/y/d.go": nil, ".git/e.go": nil}}
	e := openTest(t, fsys.memFS, "a.go")
	e.FS = fsys
	for _, tt := range []struct {
		pat  string
		want []string
	}{
		{"*.go", []string{"a.go"}},
		{"**/*.go", []string{"a.go", "x/c.go", "x/y/d.go"}},
		{"x/*.go", []string{"x/c.go"}},
		{"*/*/*.go", []string{"x/y/d.go"}},
		{"nope*", nil},
		{"plain.txt", []string{"plain.txt"}},
	} {
		if got := e.Glob(tt.pat); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %q, want %q", tt.pat, got, tt.want)
		}
	}
}

func TestArgList(t *testing.T) {
	fsys := treeFS{memFS{"a.go": []byte("a\n"), "b.go": []byte("b\n"), "c.txt": []byte("c\n")}}
	e := openTest(t, fsys.memFS, "a.go")
	e.FS = fsys
	e.SetArgList([]string{"a.go"})
	typeKeys(t, e, ":args<CR>")
	if e.Message() != "[a.go]" {
		t.Fatalf(":args: %q", e.Message())
	}
	typeKeys(t, e, ":args *.go<CR>:n<CR>")
	if e.Window().Buffer().Path != "b.go" {
		t.Fatalf(":n: %s (%s)", e.Window().Buffer().Path, e.Message())
	}
	typeKeys(t, e, ":n<CR>")
	if e.Message() != "no more files" {
		t.Fatalf("past the end: %q", e.Message())
	}
	typeKeys(t, e, ":argadd c.txt<CR>:last<CR>")
	if e.Window().Buffer().Path != "c.txt" {
		t.Fatalf(":last: %s", e.Window().Buffer().Path)
	}
	typeKeys(t, e, ":N 2<CR>")
	if e.Window().Buffer().Path != "a.go" {
		t.Fatalf(":N 2: %s", e.Window().Buffer().Path)
	}
	typeKeys(t, e, ":argdo s/$/!/<CR>")
	for _, f := range []string{"a.go", "b.go", "c.txt"} {
		if got := e.FindBuffer(f).Text().String(); !strings.HasSuffix(got, "!\n") {
			t.Errorf("argdo %s: %q", f, got)
		}
	}
	if got := e.argListText(); got != "a.go b.go [c.txt]" {
		t.Errorf("list %q", got)
	}
}
