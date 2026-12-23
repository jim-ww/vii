// Package term runs the editor in a terminal using tcell: it decodes
// input into editor events and paints the grids the editor renders.
package term

import (
	"strings"
	"unicode/utf8"

	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/color"

	"github.com/jim-ww/vii/editor"
)

// Run runs e in the terminal until it quits. tcell negotiates the kitty
// keyboard protocol where the terminal supports it and falls back to
// legacy decoding otherwise.
func Run(e *editor.Editor) error {
	s, err := tcell.NewScreen()
	if err != nil {
		return err
	}
	if err := s.Init(); err != nil {
		return err
	}
	defer func() {
		s.SetCursorStyle(tcell.CursorStyleDefault)
		s.Fini()
	}()
	s.EnablePaste()
	s.EnableFocus()

	r := runner{s: s, e: e}
	q := s.EventQ()
	for !e.Quitting() {
		if e.TakeSuspend() {
			suspend(s)
		}
		if in := e.TakeInteractive(); in != nil {
			var err error
			if err = s.Suspend(); err == nil {
				err = in.Run()
				s.Resume()
				s.Sync()
			}
			e.InteractiveDone(in, err)
			continue
		}
		r.draw()
		select {
		case ev, ok := <-q:
			if !ok {
				return nil
			}
			r.handle(ev)
		case <-e.Wake():
		}
		// Input first: everything already queued, then background
		// results, then one redraw.
	drain:
		for !e.Quitting() {
			select {
			case ev, ok := <-q:
				if !ok {
					return nil
				}
				r.handle(ev)
			default:
				break drain
			}
		}
		e.RunPosted()
	}
	return nil
}

type runner struct {
	s     tcell.Screen
	e     *editor.Editor
	grid  *editor.Grid
	paste *strings.Builder // non-nil inside a bracketed paste
}

func (r *runner) handle(ev tcell.Event) {
	switch ev := ev.(type) {
	case *tcell.EventResize:
		r.s.Sync()
		w, h := ev.Size()
		r.e.Handle(editor.Resize{Width: w, Height: h})
	case *tcell.EventFocus:
		r.e.Handle(editor.Focus{In: ev.Focused})
	case *tcell.EventPaste:
		if ev.Start() {
			r.paste = &strings.Builder{}
			return
		}
		if r.paste != nil {
			r.e.Handle(editor.Paste{Text: normalizeNewlines(r.paste.String())})
			r.paste = nil
		}
	case *tcell.EventKey:
		if !ev.Pressed() {
			return
		}
		if r.paste != nil {
			r.paste.WriteString(pasteText(ev))
			return
		}
		if k, ok := translateKey(ev); ok {
			r.e.Handle(k)
		}
	}
}

// pasteText returns the text a key event carries inside a paste.
func pasteText(ev *tcell.EventKey) string {
	switch ev.Key() {
	case tcell.KeyRune:
		return ev.Str()
	case tcell.KeyEnter:
		return "\r"
	case tcell.KeyLF:
		return "\n"
	case tcell.KeyTab:
		return "\t"
	}
	return ""
}

// normalizeNewlines turns the \r terminals send for line breaks in a
// paste into \n.
func normalizeNewlines(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

var keyCodes = map[tcell.Key]editor.KeyCode{
	tcell.KeyEnter: editor.KeyEnter, tcell.KeyEsc: editor.KeyEsc,
	tcell.KeyBackspace: editor.KeyBackspace, tcell.KeyBackspace2: editor.KeyBackspace,
	tcell.KeyTab: editor.KeyTab, tcell.KeyDelete: editor.KeyDelete, tcell.KeyInsert: editor.KeyInsert,
	tcell.KeyUp: editor.KeyUp, tcell.KeyDown: editor.KeyDown,
	tcell.KeyLeft: editor.KeyLeft, tcell.KeyRight: editor.KeyRight,
	tcell.KeyHome: editor.KeyHome, tcell.KeyEnd: editor.KeyEnd,
	tcell.KeyPgUp: editor.KeyPageUp, tcell.KeyPgDn: editor.KeyPageDown,
}

func init() {
	for i := range 12 {
		keyCodes[tcell.KeyF1+tcell.Key(i)] = editor.KeyF1 + editor.KeyCode(i)
	}
}

func translateKey(ev *tcell.EventKey) (editor.Key, bool) {
	var mods editor.Mod
	m := ev.Modifiers()
	if m&tcell.ModShift != 0 {
		mods |= editor.ModShift
	}
	if m&tcell.ModCtrl != 0 {
		mods |= editor.ModCtrl
	}
	if m&tcell.ModAlt != 0 {
		mods |= editor.ModAlt
	}
	if m&tcell.ModMeta != 0 {
		mods |= editor.ModSuper
	}
	k := ev.Key()
	switch {
	case k == tcell.KeyRune:
		r, _ := utf8.DecodeRuneInString(ev.Str())
		if r == utf8.RuneError {
			return editor.Key{}, false
		}
		// Shift is part of the character ("A", "?").
		return editor.Key{Code: editor.KeyRune, Rune: r, Mods: mods &^ editor.ModShift}, true
	case k >= tcell.KeyCtrlA && k <= tcell.KeyCtrlZ:
		return editor.Key{Code: editor.KeyRune, Rune: rune('a' + k - tcell.KeyCtrlA), Mods: mods | editor.ModCtrl}, true
	case k == tcell.KeyBacktab:
		return editor.Key{Code: editor.KeyTab, Mods: mods | editor.ModShift}, true
	}
	if code, ok := keyCodes[k]; ok {
		return editor.Key{Code: code, Mods: mods}, true
	}
	return editor.Key{}, false
}

func (r *runner) draw() {
	w, h := r.s.Size()
	if r.grid == nil || r.grid.W != w || r.grid.H != h {
		r.grid = editor.NewGrid(w, h)
	}
	g := r.grid
	r.e.Render(g)
	for y := range h {
		for x := range w {
			c := g.Cell(x, y)
			if c.Width == 0 {
				continue
			}
			r.s.Put(x, y, c.Str, style(c.Style))
		}
	}
	if g.CursorX >= 0 {
		r.s.ShowCursor(g.CursorX, g.CursorY)
	} else {
		r.s.HideCursor()
	}
	r.s.SetCursorStyle(cursorStyles[g.Cursor])
	r.s.Show()
}

var cursorStyles = map[editor.CursorShape]tcell.CursorStyle{
	editor.CursorBlock:     tcell.CursorStyleSteadyBlock,
	editor.CursorBar:       tcell.CursorStyleSteadyBar,
	editor.CursorUnderline: tcell.CursorStyleSteadyUnderline,
}

func style(s editor.Style) tcell.Style {
	st := tcell.StyleDefault.
		Foreground(toColor(s.Fg)).
		Background(toColor(s.Bg)).
		Bold(s.Bold).Dim(s.Dim).Italic(s.Italic).Reverse(s.Reverse)
	if s.Underline != editor.NoUnderline {
		st = st.Underline(tcell.UnderlineStyle(s.Underline))
		if s.UnderlineColor != 0 {
			st = st.Underline(toColor(s.UnderlineColor))
		}
	}
	return st
}

func toColor(c editor.Color) color.Color {
	switch {
	case c == 0:
		return color.Default
	case c&editor.RGB != 0:
		return color.NewHexColor(int32(c &^ editor.RGB))
	default:
		return color.PaletteColor(int(c - 1))
	}
}
