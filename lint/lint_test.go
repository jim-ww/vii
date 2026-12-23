package lint

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/lang"
	"github.com/jim-ww/vii/osfs"
)

func TestParsers(t *testing.T) {
	is := ParseLines([]byte("a.py:3:5: E501 line too long\nb.go:7: error: bad\nnoise\n"))
	if len(is) != 2 || is[0].Line != 3 || is[0].Col != 5 || is[0].Message != "E501 line too long" || is[1].Severity != editor.SeverityError || is[1].Col != 0 {
		t.Fatalf("lines: %+v", is)
	}
	gl := ParseGolangci([]byte(`level=info {"Issues":[{"FromLinter":"errcheck","Text":"unchecked","Severity":"","Pos":{"Filename":"m.go","Line":4,"Column":2}}]}`))
	if len(gl) != 1 || gl[0].Code != "errcheck" || gl[0].Line != 4 {
		t.Fatalf("golangci: %+v", gl)
	}
	gh := ParseGitHub([]byte("::error title=lint/x,file=/p/a.ts,line=2,endLine=2,col=3,endColumn=6::Avoid this\n"))
	if len(gh) != 1 || gh[0].Path != "/p/a.ts" || gh[0].EndCol != 6 || gh[0].Severity != editor.SeverityError {
		t.Fatalf("github: %+v", gh)
	}
}

func TestLintOnOpenAndSave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.py")
	os.WriteFile(path, []byte("x = 1\nTODO = 2\n"), 0o644)
	b, err := editor.OpenBuffer(osfs.FS{}, path)
	if err != nil {
		t.Fatal(err)
	}
	e := editor.New(b)
	e.FS = osfs.FS{}
	// A "linter" reporting lines containing TODO, via grep -n on stdin.
	li := Linter{
		Name: "todo", Languages: []string{"python"}, Stdin: true, OnOpen: true, OnSave: true,
		Command: func(path string) []string {
			return []string{"sh", "-c", `grep -n TODO | sed "s|^\([0-9]*\):.*|` + path + `:\1:1: warning: todo found|"`}
		},
		Parse: ParseLines,
	}
	if err := e.Use(lang.Bundle(), Bundle(li)); err != nil {
		t.Fatal(err)
	}
	wait := func(want int) {
		deadline := time.Now().Add(5 * time.Second)
		for len(b.Diagnostics()) != want {
			if time.Now().After(deadline) {
				t.Fatalf("want %d diagnostics, have %+v (msg %q)", want, b.Diagnostics(), e.Message())
			}
			select {
			case <-e.Wake():
				e.RunPosted()
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	wait(1)
	if d := b.Diagnostics()[0]; d.Range.Start != 6 || d.Source != "todo" {
		t.Fatalf("diagnostic %+v", d)
	}
	ks, _ := editor.ParseKeys("jdd:w<CR>")
	for _, k := range ks {
		e.Handle(k)
	}
	wait(0)
}
