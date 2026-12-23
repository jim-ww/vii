package editor

import (
	"os/exec"
	"strings"
	"testing"
)

// corePackages perform no I/O of their own.
var corePackages = []string{".", "../text"}

var forbiddenImports = []string{"os", "os/exec", "os/signal", "net", "syscall"}

// TestCoreHasNoIO checks that no non-standard package reachable from the
// core imports I/O packages, and that the terminal library is not
// reachable at all. Standard packages are trusted (fmt imports os for
// Println; that is not I/O by the core).
func TestCoreHasNoIO(t *testing.T) {
	args := append([]string{"list", "-deps", "-f", "{{.ImportPath}} {{.Standard}} {{join .Imports \" \"}}"}, corePackages...)
	out, err := exec.Command("go", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, out)
	}
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		pkg, std, imports := f[0], f[1] == "true", f[2:]
		if strings.Contains(pkg, "tcell") {
			t.Errorf("core depends on terminal library %s", pkg)
		}
		if std {
			continue
		}
		for _, imp := range imports {
			for _, bad := range forbiddenImports {
				if imp == bad || (bad == "net" && strings.HasPrefix(imp, "net/")) {
					t.Errorf("%s imports %s", pkg, imp)
				}
			}
		}
	}
}
