package toolout

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Health reports for :health whether the tool command runs for path
// is found: "✓ /its/path" or "✗ name not found in PATH".
func Health(command func(path string) []string, path string) string {
	abs, _ := filepath.Abs(path)
	argv := command(abs)
	if len(argv) == 0 {
		return "✗ no command"
	}
	p, err := exec.LookPath(argv[0])
	if err != nil {
		return "✗ " + argv[0] + " not found in PATH"
	}
	return "✓ " + ShortPath(p)
}

// RelPath returns path relative to the working directory when inside it.
func RelPath(path string) string {
	wd, _ := os.Getwd()
	if r, err := filepath.Rel(wd, path); err == nil && !strings.HasPrefix(r, "..") {
		return r
	}
	return path
}

// ShortPath shortens a path for display: a Nix store path to its
// package ("golangci-lint-2.16.0"), the home directory to ~.
func ShortPath(p string) string {
	if rest, ok := strings.CutPrefix(p, "/nix/store/"); ok {
		pkg, _, _ := strings.Cut(rest, "/")
		if _, name, ok := strings.Cut(pkg, "-"); ok {
			return name
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if p == home {
			return "~"
		}
		if rest, ok := strings.CutPrefix(p, home+"/"); ok {
			return "~/" + rest
		}
	}
	return p
}
