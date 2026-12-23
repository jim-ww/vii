package osclip

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func script(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRoundTrip(t *testing.T) {
	dir := t.TempDir()
	store := filepath.Join(dir, "store")
	c := &Clipboard{
		Copy:  []string{script(t, dir, "copy", "cat > "+store)},
		Paste: []string{script(t, dir, "paste", "cat "+store)},
	}
	want := "line\n\xff bytes"
	if err := c.Write([]byte(want)); err != nil {
		t.Fatal(err)
	}
	got, err := c.Read()
	if err != nil || string(got) != want {
		t.Fatalf("Read = %q, %v", got, err)
	}
}

func TestError(t *testing.T) {
	dir := t.TempDir()
	c := &Clipboard{Paste: []string{script(t, dir, "paste", "echo 'no display' >&2; exit 1")}}
	_, err := c.Read()
	if err == nil || !strings.Contains(err.Error(), "no display") {
		t.Fatalf("err = %v", err)
	}
}
