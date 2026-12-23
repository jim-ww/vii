// Package options sets the editor's basic behavior and look in one
// configuration: gutter, search, tabs and the always-on decorators.
package options

import (
	"github.com/jim-ww/vii/editor"
)

// Config is the editor's basic settings.
type Config struct {
	// Numbers shows line numbers; Relative shows them relative to the
	// cursor line.
	Numbers, Relative bool
	// Signs shows a one-cell sign column for git, diagnostics and any
	// other sign source; where several mark a line, the one with the
	// highest priority (a diagnostic) shows.
	Signs bool
	// IgnoreCase and SmartCase for searches.
	IgnoreCase, SmartCase bool
	// TabMarker is shown in each tab's first cell ("" for none).
	TabMarker string
	// SearchHighlight highlights matches of the last search;
	// MatchingBracket the bracket matching the one under the cursor.
	SearchHighlight, MatchingBracket bool
}

// Defaults: relative numbers, a sign column, smart-case
// search, search and bracket highlights.
func Defaults() Config {
	return Config{
		Numbers: true, Relative: true, Signs: true,
		IgnoreCase: true, SmartCase: true, SearchHighlight: true, MatchingBracket: true,
	}
}

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs this configuration.
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("options", func(e *editor.Editor) error {
		var gutter []editor.GutterColumn
		if cfg.Signs {
			gutter = append(gutter, editor.Signs{Cells: 1})
		}
		if cfg.Numbers {
			gutter = append(gutter, editor.LineNumbers{Relative: cfg.Relative})
		}
		e.Gutter = gutter
		e.IgnoreCase, e.SmartCase = cfg.IgnoreCase, cfg.SmartCase
		e.TabMarker = cfg.TabMarker
		if cfg.SearchHighlight {
			e.AddDecorator("search", editor.SearchHighlight(editor.Style{}))
		}
		if cfg.MatchingBracket {
			e.AddDecorator("brackets", editor.MatchingBracket(editor.Style{}))
		}
		return nil
	})
}
