package editor

// Theme is how the editor and packages look. Packages leave their own
// style settings empty to use the theme's slots, so one theme (see
// x/base16) restyles everything.
type Theme struct {
	// Text is the default style of everything drawn; colors left empty
	// by other styles come from it (the terminal's colors if empty).
	Text Style
	// Selection styles selected text; Special shows things that are not
	// text (^X, <xx>, the ~ of lines past the end).
	Selection, Special Style
	// StatusLine is the current window's status line, StatusLineNC the
	// others'; Separator divides windows side by side.
	StatusLine, StatusLineNC, Separator Style
	// Popup, PopupSelected, PopupBorder style menus and pickers; Detail
	// is their secondary text.
	Popup, PopupSelected, PopupBorder, Detail Style
	// LineNumber and CurrentLineNumber style line number gutters.
	LineNumber, CurrentLineNumber Style
	// Search and MatchingBracket style those decorators, CurSearch the
	// match a search being typed is at; CursorLine, ColorColumn,
	// Whitespace and Flash the x/ extras of those names.
	Search, CurSearch, MatchingBracket, CursorLine, ColorColumn, Whitespace, Flash Style
	// Invisible styles markers for invisible characters (tabs, see
	// Editor.TabMarker).
	Invisible Style
	// Hint styles inlay hints.
	Hint Style
	// Folded is the row of a closed fold; its line count shows in it, or
	// in Special if it is unset.
	Folded Style
	// Error, Warning, Info and Note color diagnostics (see
	// DiagnosticStyle).
	Error, Warning, Info, Note Style
	// Added, Changed and Deleted style change signs.
	Added, Changed, Deleted Style
	// Syntax maps highlight token names (keyword, string, comment …) to
	// styles.
	Syntax map[string]Style
}

// DefaultTheme uses the terminal's 16 colors and attributes, so it
// follows the terminal's theme.
func DefaultTheme() Theme {
	c := func(n int) Color { return Color(n + 1) }
	return Theme{
		Selection:         Style{Reverse: true},
		Special:           Style{Dim: true},
		StatusLine:        Style{Reverse: true},
		StatusLineNC:      Style{Reverse: true, Dim: true},
		Separator:         Style{Dim: true},
		Popup:             Style{Reverse: true, Dim: true},
		PopupSelected:     Style{Reverse: true, Bold: true},
		PopupBorder:       Style{Dim: true},
		Detail:            Style{Dim: true},
		LineNumber:        Style{Dim: true},
		CurrentLineNumber: Style{Bold: true},
		Search:            Style{Reverse: true, Dim: true},
		CurSearch:         Style{Reverse: true, Bold: true},
		MatchingBracket:   Style{Bold: true, Underline: UnderlineSolid},
		CursorLine:        Style{Bg: Color(237)},
		ColorColumn:       Style{Bg: Color(53)},
		Whitespace:        Style{Bg: c(1)},
		Flash:             Style{Reverse: true},
		Invisible:         Style{Dim: true},
		Hint:              Style{Fg: c(8), Italic: true},
		Error:             Style{Fg: c(1)},
		Warning:           Style{Fg: c(3)},
		Info:              Style{Fg: c(4)},
		Note:              Style{Fg: c(8)},
		Added:             Style{Fg: c(2)},
		Changed:           Style{Fg: c(3)},
		Deleted:           Style{Fg: c(1)},
		Syntax: map[string]Style{
			"keyword":   {Fg: c(5)},
			"type":      {Fg: c(3)},
			"function":  {Fg: c(4)},
			"string":    {Fg: c(2)},
			"number":    {Fg: c(9)},
			"constant":  {Fg: c(9)},
			"comment":   {Fg: c(8), Italic: true},
			"builtin":   {Fg: c(6)},
			"tag":       {Fg: c(1)},
			"attribute": {Fg: c(3)},
			"namespace": {Fg: c(3)},
			"preproc":   {Fg: c(5)},
			"escape":    {Fg: c(6)},
			"regexp":    {Fg: c(6)},
			"heading":   {Fg: c(4), Bold: true},
			"emphasis":  {Italic: true},
			"strong":    {Bold: true},
			"link":      {Fg: c(4), Underline: UnderlineSolid},
			"code":      {Fg: c(2)},
			"added":     {Fg: c(2)},
			"deleted":   {Fg: c(1)},
			"changed":   {Fg: c(3)},
			"error":     {Fg: c(1)},
		},
	}
}

// Or returns s, or fallback if s is empty: packages use it for style
// settings that default to a theme slot.
func Or(s, fallback Style) Style {
	if s == (Style{}) {
		return fallback
	}
	return s
}
