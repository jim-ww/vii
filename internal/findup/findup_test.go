package findup

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDir(t *testing.T) {
	root := t.TempDir()
	deep := filepath.Join(root, "a", "b")
	os.MkdirAll(deep, 0o755)
	os.WriteFile(filepath.Join(root, "go.mod"), nil, 0o644)
	if d, ok := Dir(deep, "x", "go.mod"); !ok || d != root {
		t.Fatalf("Dir = %q, %v", d, ok)
	}
	if _, ok := Dir(deep, "no-such-marker-anywhere"); ok {
		t.Fatal("found a missing marker")
	}
}
