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
	// Signs shows sign columns: one for these decoration sources (e.g.
	// "git"), and one for diagnostics.
	Signs       []string
	Diagnostics bool
	// IgnoreCase and SmartCase for searches.
	IgnoreCase, SmartCase bool
	// TabMarker is shown in each tab's first cell ("" for none).
	TabMarker string
	// SearchHighlight highlights matches of the last search;
	// MatchingBracket the bracket matching the one under the cursor.
	SearchHighlight, MatchingBracket bool
}

// Defaults: relative numbers, git and diagnostic signs, smart-case
// search, search and bracket highlights.
func Defaults() Config {
	return Config{
		Numbers: true, Relative: true, Signs: []string{"git"}, Diagnostics: true,
		IgnoreCase: true, SmartCase: true, SearchHighlight: true, MatchingBracket: true,
	}
}

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs this configuration.
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("options", func(e *editor.Editor) error {
		var gutter []editor.GutterColumn
		if len(cfg.Signs) > 0 {
			gutter = append(gutter, editor.Signs{Cells: 1, Sources: cfg.Signs})
		}
		if cfg.Diagnostics {
			gutter = append(gutter, editor.Signs{Cells: 2, Sources: []string{"diagnostics"}})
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
