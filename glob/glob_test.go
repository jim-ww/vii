package glob_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jim-ww/vii/glob"
	"github.com/jim-ww/vii/osfs"
)

func TestExpand(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for _, f := range []string{"a.go", "b.txt", ".h.go", "x/c.go", "x/y/d.go", ".git/e.go"} {
		os.MkdirAll(filepath.Dir(f), 0o755)
		os.WriteFile(f, nil, 0o644)
	}
	for _, tt := range []struct {
		pat  string
		want []string
	}{
		{"*.go", []string{"a.go"}},
		{"**/*.go", []string{"a.go", "x/c.go", "x/y/d.go"}},
		{"x/*.go", []string{"x/c.go"}},
		{"*/*/*.go", []string{"x/y/d.go"}},
		{".*.go", []string{".h.go"}},
		{"nope*", nil},
		{"plain.txt", []string{"plain.txt"}},
	} {
		if got := glob.Expand(osfs.FS{}, tt.pat); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %q, want %q", tt.pat, got, tt.want)
		}
	}
}
