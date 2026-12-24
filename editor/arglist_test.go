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

func TestLocList(t *testing.T) { synctest.Test(t, testLocList) }

func testLocList(t *testing.T) {
	fsys := treeFS{memFS{"a.go": []byte("foo\nfoo\n"), "b.go": []byte("x foo\n")}}
	e := openTest(t, fsys.memFS, "a.go")
	e.FS = fsys
	typeKeys(t, e, ":lvimgrep /foo/j *.go<CR>")
	settle(e)
	if n := len(e.Window().LocList()); n != 3 || len(e.Quickfix()) != 0 {
		t.Fatalf("loclist %d, quickfix %d (%s)", n, len(e.Quickfix()), e.Message())
	}
	typeKeys(t, e, "]l]l]l")
	if e.Window().Buffer().Path != "b.go" || cursorOf(e.Window()) != 2 {
		t.Fatalf("]l: %s %d (%s)", e.Window().Buffer().Path, cursorOf(e.Window()), e.Message())
	}
	typeKeys(t, e, ":lfirst<CR>")
	if e.Message() != "(1 of 3) a.go:1: foo" {
		t.Fatalf(":lfirst: %q", e.Message())
	}
	typeKeys(t, e, ":split<CR>")
	if len(e.Window().LocList()) != 3 {
		t.Fatal("split didn't copy the location list")
	}
	e.Window().SetLocList(nil)
	typeKeys(t, e, ":lnext<CR>")
	if e.Message() != "location list is empty" {
		t.Fatalf("empty: %q", e.Message())
	}
	typeKeys(t, e, "<C-w>w:ll 3<CR>")
	if e.Window().Buffer().Path != "b.go" {
		t.Fatalf(":ll 3 in the first window: %s (%s)", e.Window().Buffer().Path, e.Message())
	}
}
