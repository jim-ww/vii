package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/osfs"
)

func TestSigns(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init", "-q")
	path := filepath.Join(dir, "f.txt")
	os.WriteFile(path, []byte("one\ntwo\nthree\nfour\n"), 0o644)
	run("add", "f.txt")
	run("commit", "-qm", "init")
	os.WriteFile(path, []byte("one\nTWO\nthree\nfour\nfive\n"), 0o644)

	b, err := editor.OpenBuffer(osfs.FS{}, path)
	if err != nil {
		t.Fatal(err)
	}
	e := editor.New(b)
	e.FS = osfs.FS{}
	e.Gutter = []editor.GutterColumn{editor.Signs{Sources: []string{Source}}}
	if err := e.Use(Defaults().Bundle()); err != nil {
		t.Fatal(err)
	}
	waitFor := func(what string, cond func() bool) {
		deadline := time.Now().Add(5 * time.Second)
		for !cond() {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s (msg %q)", what, e.Message())
			}
			select {
			case <-e.Wake():
				e.RunPosted()
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	rows := func() []string {
		g := editor.NewGrid(20, 8)
		e.Render(g)
		return strings.Split(g.String(), "\n")
	}
	waitFor("signs", func() bool { r := rows(); return strings.HasPrefix(r[1], "▎") && strings.HasPrefix(r[4], "▎") })
	if r := rows(); strings.HasPrefix(r[0], "▎") {
		t.Fatalf("unchanged line has a sign: %q", r)
	}
	press := func(keys string) {
		ks, _ := editor.ParseKeys(keys)
		for _, k := range ks {
			e.Handle(k)
		}
	}
	press("]c")
	if line, _ := b.Text().LineOf(e.Window().Selections()[0].Head); line != 1 {
		t.Fatalf("]c went to line %d", line)
	}
	press("<Space>hr")
	if got := b.Text().String(); got != "one\ntwo\nthree\nfour\nfive\n" {
		t.Fatalf("reset hunk: %q", got)
	}
	waitFor("updated signs", func() bool { return !strings.HasPrefix(rows()[1], "▎") })
	press("gg<Space>hb")
	waitFor("blame", func() bool { return strings.Contains(e.Message(), "t, ") && strings.Contains(e.Message(), "init") })
}
