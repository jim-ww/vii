// Package base16 themes the editor from a base16 palette (as produced by
// stylix and most base16 tools): base00–base07 from background to
// foreground, base08–base0F the accents.
package base16

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/jim-ww/vii/editor"
)

// Config is the palette, colors as "#rrggbb" (or "rrggbb").
type Config struct {
	Base00, Base01, Base02, Base03, Base04, Base05, Base06, Base07 string
	Base08, Base09, Base0A, Base0B, Base0C, Base0D, Base0E, Base0F string
	// Background paints the text area with base00. Leave it off when the
	// terminal already uses the same background.
	Background bool
}

// Bundle installs the theme.
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("base16", func(e *editor.Editor) error {
		th, err := cfg.Theme()
		if err != nil {
			return err
		}
		e.Theme = th
		return nil
	})
}

func parse(name, s string) (editor.Color, error) {
	v, err := strconv.ParseUint(strings.TrimPrefix(s, "#"), 16, 32)
	if err != nil || len(strings.TrimPrefix(s, "#")) != 6 {
		return 0, fmt.Errorf("base16: %s: bad color %q", name, s)
	}
	return editor.RGB | editor.Color(v), nil
}

// Theme returns the editor theme for the palette.
func (cfg Config) Theme() (editor.Theme, error) {
	var b [16]editor.Color
	for i, s := range []string{cfg.Base00, cfg.Base01, cfg.Base02, cfg.Base03, cfg.Base04, cfg.Base05, cfg.Base06, cfg.Base07,
		cfg.Base08, cfg.Base09, cfg.Base0A, cfg.Base0B, cfg.Base0C, cfg.Base0D, cfg.Base0E, cfg.Base0F} {
		c, err := parse(fmt.Sprintf("base%02X", i), s)
		if err != nil {
			return editor.Theme{}, err
		}
		b[i] = c
	}
	fg := func(i int) editor.Style { return editor.Style{Fg: b[i]} }
	text := editor.Style{Fg: b[5]}
	if cfg.Background {
		text.Bg = b[0]
	}
	return editor.Theme{
		Text:              text,
		Selection:         editor.Style{Bg: b[2]},
		Special:           fg(3),
		StatusLine:        editor.Style{Fg: b[5], Bg: b[2], Bold: true},
		StatusLineNC:      editor.Style{Fg: b[4], Bg: b[1]},
		Separator:         fg(2),
		Popup:             editor.Style{Fg: b[5], Bg: b[1]},
		PopupSelected:     editor.Style{Fg: b[6], Bg: b[2], Bold: true},
		PopupBorder:       fg(3),
		Detail:            fg(4),
		LineNumber:        fg(3),
		CurrentLineNumber: editor.Style{Fg: b[10], Bg: b[1]},
		Search:            editor.Style{Fg: b[0], Bg: b[10]},
		CurSearch:         editor.Style{Fg: b[0], Bg: b[9], Bold: true},
		MatchingBracket:   editor.Style{Bold: true, Underline: editor.UnderlineSolid},
		CursorLine:        editor.Style{Bg: b[1]},
		ColorColumn:       editor.Style{Bg: b[1]},
		Whitespace:        editor.Style{Bg: b[8]},
		Flash:             editor.Style{Fg: b[0], Bg: b[13]},
		Invisible:         fg(2),
		Hint:              editor.Style{Fg: b[3], Italic: true},
		Error:             fg(8),
		Warning:           fg(10),
		Info:              fg(12),
		Note:              fg(12),
		Added:             fg(11),
		Changed:           fg(10),
		Deleted:           fg(8),
		Syntax: map[string]editor.Style{
			"keyword":   fg(14),
			"type":      fg(10),
			"function":  fg(13),
			"string":    fg(11),
			"number":    fg(9),
			"constant":  fg(9),
			"comment":   fg(3),
			"operator":  fg(12),
			"builtin":   fg(12),
			"tag":       fg(8),
			"attribute": fg(9),
			"namespace": fg(10),
			"preproc":   fg(15),
			"escape":    fg(12),
			"regexp":    fg(12),
			"heading":   {Fg: b[13], Bold: true},
			"emphasis":  {Italic: true},
			"strong":    {Bold: true},
			"link":      {Fg: b[12], Underline: editor.UnderlineSolid},
			"code":      fg(11),
			"added":     fg(11),
			"deleted":   fg(8),
			"changed":   fg(10),
			"error":     {Fg: b[8], Italic: true},
		},
	}, nil
}
