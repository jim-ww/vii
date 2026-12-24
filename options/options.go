// Package options sets the editor's basic behavior and look in one
// configuration: gutter, search, wrapping, scrolling, indentation,
// diagnostics and the always-on decorators.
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
	// IgnoreCase and SmartCase for searches; IncSearch moves to the
	// first match while a pattern is typed.
	IgnoreCase, SmartCase, IncSearch bool
	// TabMarker is shown in each tab's first cell ("" for none).
	TabMarker string
	// SearchHighlight highlights matches of the last search;
	// MatchingBracket the bracket matching the one under the cursor.
	SearchHighlight, MatchingBracket bool
	// Wrap wraps long lines (vim's wrap); WrapWords breaks them after a
	// blank (linebreak); BreakIndent indents the continuation rows
	// (breakindent).
	Wrap, WrapWords, BreakIndent bool
	// ScrollOff is how many lines stay visible above and below the
	// cursor (scrolloff); SideScrollOff how many columns left and right
	// of it when lines aren't wrapped (sidescrolloff).
	ScrollOff, SideScrollOff int
	// TextWidth breaks lines typed past it and is the width gq formats
	// to (textwidth); 0 for none.
	TextWidth int
	// Indent is one level of indentation in files whose indentation
	// is neither detected nor set by their language.
	Indent string
	// KeywordPrg looks up the word under the cursor with K when no
	// language server does (keywordprg): a program, or an ex command
	// starting with ":".
	KeywordPrg string
	// FoldMethod is where folds come from: "manual" (zf), "indent", or
	// "lsp" or "treesitter" with those packages; FoldLevel is the depth
	// past which found folds start closed (foldlevel).
	FoldMethod string
	FoldLevel  int
	// MessageLine reserves the bottom row for messages and the prompt;
	// without it they cover the status line while shown.
	MessageLine bool
	// DiagnosticText shows the first line of errors and warnings at the
	// end of their line (toggle-diagnostic-text switches it).
	DiagnosticText bool
	// DiagnosticSigns are the sign column's marks for each severity.
	DiagnosticSigns DiagnosticSigns
}

// DiagnosticSigns are a sign per diagnostic severity.
type DiagnosticSigns struct {
	Error, Warning, Info, Hint string
}

// Defaults: relative numbers, a sign column, smart-case search, search
// and bracket highlights, lines wrapped at words with their indentation,
// 5 lines of scrolloff (vim's defaults.vim), tab indentation, man for K and
// diagnostic text with E, W, I and H signs.
func Defaults() Config {
	return Config{
		Numbers: true, Relative: true, Signs: true,
		IgnoreCase: true, SmartCase: true, IncSearch: true, SearchHighlight: true, MatchingBracket: true,
		Wrap: true, WrapWords: true, BreakIndent: true, ScrollOff: 5, Indent: "\t", KeywordPrg: "man",
		DiagnosticText:  true,
		DiagnosticSigns: DiagnosticSigns{Error: "E", Warning: "W", Info: "I", Hint: "H"},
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
		e.IgnoreCase, e.SmartCase, e.IncSearch = cfg.IgnoreCase, cfg.SmartCase, cfg.IncSearch
		e.TabMarker = cfg.TabMarker
		e.Wrap, e.WrapWords, e.BreakIndent = cfg.Wrap, cfg.WrapWords, cfg.BreakIndent
		e.ScrollOff, e.SideScrollOff = max(cfg.ScrollOff, 0), max(cfg.SideScrollOff, 0)
		if cfg.Indent != "" {
			e.Indent = cfg.Indent
		}
		if cfg.KeywordPrg != "" {
			e.KeywordPrg = cfg.KeywordPrg
		}
		if cfg.FoldMethod != "" {
			e.FoldMethod = cfg.FoldMethod
		}
		e.FoldLevel = max(cfg.FoldLevel, 0)
		e.MessageLine = cfg.MessageLine
		e.TextWidth = max(cfg.TextWidth, 0)
		ds := &e.DiagnosticStyle
		ds.EOL = cfg.DiagnosticText
		ds.Signs[editor.SeverityError] = cfg.DiagnosticSigns.Error
		ds.Signs[editor.SeverityWarning] = cfg.DiagnosticSigns.Warning
		ds.Signs[editor.SeverityInfo] = cfg.DiagnosticSigns.Info
		ds.Signs[editor.SeverityHint] = cfg.DiagnosticSigns.Hint
		if cfg.SearchHighlight {
			e.AddDecorator("search", editor.SearchHighlight(editor.Style{}))
		}
		if cfg.MatchingBracket {
			e.AddDecorator("brackets", editor.MatchingBracket(editor.Style{}))
		}
		return nil
	})
}
