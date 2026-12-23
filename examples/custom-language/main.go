// Adding a language vii has no package for: Zig with zls and zig fmt.
// The same pattern replaces a bundled package when you want it done
// differently.
package main

import (
	"github.com/jim-ww/vii/app"
	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/format"
	"github.com/jim-ww/vii/lang"
	"github.com/jim-ww/vii/lsp"
	"github.com/jim-ww/vii/options"
)

func zig() editor.Package {
	return editor.PackageFunc("zig", func(e *editor.Editor) error {
		lang.Add(e, "zig") // the definition (extensions, comments) from package lang
		lsp.Add(e, lsp.Server{Name: "zls", Command: []string{"zls"}, Languages: []string{"zig"}, Roots: []string{"build.zig", ".git"}})
		format.Add(e, format.Formatter{Name: "zig fmt", Languages: []string{"zig"}, Command: func(string) []string {
			return []string{"zig", "fmt", "--stdin"}
		}})
		return nil
	})
}

func main() {
	app.Run(options.Bundle(), zig())
}
