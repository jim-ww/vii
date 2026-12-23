// Package templ adds templ: its language server, templ fmt, and templ
// generate after saving so the generated Go code stays current.
package templ

import (
	"context"
	"fmt"
	_ "github.com/jim-ww/vii/highlight/treesitter/grammars/templ"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/format"
	"github.com/jim-ww/vii/lang/internal/kit"
	"github.com/jim-ww/vii/lsp"
	"github.com/jim-ww/vii/text"
)

// Config configures the package; a nil part is turned off.
type Config struct {
	LSP    *lsp.Server
	Format *format.Formatter
	// Generate runs templ generate for a saved file.
	Generate bool
}

// Defaults returns templ from PATH.
func Defaults() Config {
	return Config{
		LSP: &lsp.Server{Name: "templ", Command: []string{"templ", "lsp"}, Languages: []string{"templ"}, Roots: []string{"go.mod", ".git"}},
		Format: &format.Formatter{Name: "templ", Languages: []string{"templ"}, Command: func(path string) []string {
			return []string{"templ", "fmt", "-stdin-filepath", path}
		}},
		Generate: true,
	}
}

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs this configuration.
func (c Config) Bundle() editor.Package {
	p := kit.Parts{
		Languages:  []string{"templ"},
		Servers:    []*lsp.Server{c.LSP},
		Formatters: []*format.Formatter{c.Format},
	}
	if c.Generate {
		p.Install = func(e *editor.Editor) error { e.Subscribe(generate); return nil }
	}
	return kit.Package("templ", p)
}

func generate(c *editor.Context, ev editor.Event) {
	saved, ok := ev.(editor.BufferSaved)
	if !ok || saved.Buffer.Language() == nil || saved.Buffer.Language().Name != "templ" {
		return
	}
	path, _ := filepath.Abs(saved.Buffer.Path)
	editor.Go(c, editor.TaskOptions{Name: "templ generate", Source: "templ", Key: "templ-generate"},
		func(ctx context.Context, _ text.Text) (string, error) {
			out, err := exec.CommandContext(ctx, "templ", "generate", "-f", path).CombinedOutput()
			if err != nil {
				return "", fmt.Errorf("%s", strings.TrimSpace(string(out)))
			}
			return "", nil
		},
		func(c *editor.Context, _ string, err error) {
			if err != nil {
				first, _, _ := strings.Cut(err.Error(), "\n")
				c.Message("templ generate: %s", first)
				return
			}
			// gopls learns about the regenerated Go file.
			lsp.FilesChanged(c.Editor(), strings.TrimSuffix(path, ".templ")+"_templ.go")
		})
}
