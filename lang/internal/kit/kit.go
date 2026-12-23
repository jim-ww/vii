// Package kit builds language packages from their parts.
package kit

import (
	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/format"
	"github.com/jim-ww/vii/lang"
	"github.com/jim-ww/vii/lint"
	"github.com/jim-ww/vii/lsp"
)

// Parts of a language package; nil entries are skipped (turned off).
type Parts struct {
	Languages  []string
	Servers    []*lsp.Server
	Formatters []*format.Formatter
	Linters    []*lint.Linter
	// Install, if set, adds anything else.
	Install func(e *editor.Editor) error
}

// Package returns a package registering the parts.
func Package(name string, p Parts) editor.Package {
	return editor.PackageFunc(name, func(e *editor.Editor) error {
		lang.Add(e, p.Languages...)
		for _, s := range p.Servers {
			if s != nil {
				lsp.Add(e, *s)
			}
		}
		for _, f := range p.Formatters {
			if f != nil {
				format.Add(e, *f)
			}
		}
		for _, l := range p.Linters {
			if l != nil {
				lint.Add(e, *l)
			}
		}
		if p.Install != nil {
			return p.Install(e)
		}
		return nil
	})
}
