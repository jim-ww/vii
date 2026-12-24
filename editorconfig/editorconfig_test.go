package editorconfig

import (
	"bytes"
	"io"
	"io/fs"
	"regexp"
	"testing"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/format"
	"github.com/jim-ww/vii/text"
)

type memFile struct{ *bytes.Reader }

func (memFile) Close() error { return nil }

type memFS map[string]string

func (m memFS) Open(path string) (editor.File, error) {
	s, ok := m[path]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return memFile{bytes.NewReader([]byte(s))}, nil
}

func (m memFS) Save(string, func(io.Writer) error) error { return nil }

func TestGlobs(t *testing.T) {
	for _, tt := range []struct {
		glob, path string
		want       bool
	}{
		{"*", "a.go", true},
		{"*", "x/a.go", true},
		{"*.go", "x/y/a.go", true},
		{"*.go", "a.goo", false},
		{"*.{js,ts}", "src/a.ts", true},
		{"*.{js,ts}", "src/a.go", false},
		{"lib/*.c", "lib/a.c", true},
		{"lib/*.c", "lib/x/a.c", false},
		{"/lib/**.c", "lib/x/a.c", true},
		{"src/**/x.go", "src/x.go", true},
		{"src/**/x.go", "src/a/b/x.go", true},
		{"[Mm]akefile", "Makefile", true},
		{"[!M]akefile", "Makefile", false},
		{"file{1..3}.txt", "file2.txt", true},
		{"file{1..3}.txt", "file4.txt", false},
		{"a?c", "abc", true},
		{"{single}", "{single}", true},
	} {
		re := regexp.MustCompile(globRegexp(tt.glob))
		if got := re.MatchString(tt.path); got != tt.want {
			t.Errorf("%q ~ %q = %v, want %v (%s)", tt.glob, tt.path, got, tt.want, re)
		}
	}
}

func TestApply(t *testing.T) {
	fsys := memFS{
		"/p/.editorconfig":     "root = true\n[*]\nindent_style = space\nindent_size = 2\n[*.go]\nindent_style = tab\ntab_width = 4\n[Makefile]\nindent_style = tab\n",
		"/p/sub/.editorconfig": "# nearer wins\n[*.md]\nmax_line_length = 80\nindent_size = 3\n",
		"/.editorconfig":       "[*]\nindent_size = 8\n", // above root: ignored
	}
	open := func(path, content string) *editor.Buffer {
		b := editor.NewBuffer(path, text.FromBytes([]byte(content)))
		e := editor.New(b)
		e.FS = fsys
		if err := e.Use(Bundle()); err != nil {
			t.Fatal(err)
		}
		return b
	}
	if b := open("/p/a.js", "x\n"); b.Indent != "  " {
		t.Errorf("a.js indent %q", b.Indent)
	}
	if b := open("/p/x/a.go", "    x\n"); b.Indent != "\t" || b.TabWidth() != 4 {
		t.Errorf("a.go indent %q tabs %d", b.Indent, b.TabWidth())
	}
	if b := open("/p/sub/README.md", ""); b.Indent != "   " {
		t.Errorf("README.md indent %q", b.Indent)
	}
	if b := open("/q/other.js", "\tx\n"); b.Indent != "\t" {
		t.Errorf("outside: indent %q", b.Indent)
	}
}

func TestTrim(t *testing.T) {
	fsys := memFS{"/p/.editorconfig": "root = true\n[*.md]\ntrim_trailing_whitespace = false\n[*.txt]\ninsert_final_newline = false\n"}
	save := func(path, content string) string {
		b := editor.NewBuffer(path, text.FromBytes([]byte(content)))
		e := editor.New(b)
		e.FS = fsys
		if err := e.Use(format.Bundle(), Bundle()); err != nil {
			t.Fatal(err)
		}
		done := false
		e.Context().Save(func(*editor.Context, error) { done = true })
		if !done {
			t.Fatal("save didn't finish")
		}
		return b.Text().String()
	}
	if got := save("/p/a.md", "x  \n"); got != "x  \n" {
		t.Errorf("a.md: %q", got)
	}
	if got := save("/p/a.go", "x  \n"); got != "x\n" {
		t.Errorf("a.go: %q", got)
	}
	if got := save("/p/a.txt", "x"); got != "x" {
		t.Errorf("a.txt: %q", got)
	}
}
