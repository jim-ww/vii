package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNew(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	os.WriteFile(a, []byte("1\n2\n3\n"), 0o644)
	e, err := New([]string{"+3", a, b})
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Buffers()) != 2 || e.Window().Buffer().Path != a {
		t.Fatalf("buffers %d, showing %s", len(e.Buffers()), e.Window().Buffer().Path)
	}
	if head := e.Window().Selections()[0].Head; head != 4 {
		t.Fatalf("+3 put the cursor at %d", head)
	}
	if !e.Buffers()[1].NewFile() {
		t.Fatal("missing file should open as new")
	}
	for _, bad := range [][]string{{"-x"}, {"+x"}, {"--help"}} {
		if _, err := New(bad); err == nil {
			t.Errorf("%v: no error", bad)
		}
	}
	if e, err := New([]string{"--", "-weird"}); err != nil || e.Window().Buffer().Path != "-weird" {
		t.Fatalf("-- : %v", err)
	}
}
