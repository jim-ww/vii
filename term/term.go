// Package term runs the editor in a terminal using tcell: it decodes
// input into editor events and paints the grids the editor renders.
package term

import (
	"strings"
	"time"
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
			r.prev = nil
		}
		if in := e.TakeInteractive(); in != nil {
			var err error
			if err = s.Suspend(); err == nil {
				err = in.Run()
				s.Resume()
				s.Sync()
			}
			e.InteractiveDone(in, err)
			r.prev = nil
			continue
		}
		sync := e.TakeRedraw()
		if sync {
			r.prev = nil
		}
		r.draw()
		if sync {
			s.Sync()
		}
		var batch []tcell.Event
		select {
		case ev, ok := <-q:
			if !ok {
				return nil
			}
			batch = append(batch, ev)
		case <-e.Wake():
		}
		// Input first: everything already queued, then background
		// results, then one redraw.
	drain:
		for {
			select {
			case ev, ok := <-q:
				if !ok {
					return nil
				}
				batch = append(batch, ev)
			default:
				break drain
			}
		}
		// A paste the terminal doesn't bracket arrives as a stream of
		// keys: a moment's wait after a typed key shows whether more
		// follow at once (unnoticeable after a keystroke).
		for len(batch) > 0 && len(batch) < pasteBurst && plainKey(batch[len(batch)-1]) {
			select {
			case ev, ok := <-q:
				if !ok {
					return nil
				}
				batch = append(batch, ev)
				continue
			case <-time.After(100 * time.Microsecond):
			}
			break
		}
		r.handleBatch(batch, q)
		e.RunPosted()
	}
	return nil
}

type runner struct {
	s    tcell.Screen
	e    *editor.Editor
	grid *editor.Grid
	prev *editor.Grid // what the screen shows; nil after a resize or sync
	// styles caches converted styles: building tcell styles is slow.
	styles map[editor.Style]tcell.Style
	paste  *strings.Builder // non-nil inside a bracketed paste
}

func (r *runner) handle(ev tcell.Event) {
	switch ev := ev.(type) {
	case *tcell.EventResize:
		r.s.Sync()
		r.prev = nil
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

// pasteBurst is how many plain keys arriving at once make a paste the
// terminal didn't bracket: typing never queues that many, and pasted
// text run as normal mode commands would wreak havoc.
const pasteBurst = 32

// pasteGap is how long a pause ends a paste the terminal didn't bracket.
// Terminals and tmux pass large pastes on in chunks; splitting one into
// several pastes reorders text in normal mode, where each goes before
// the cursor the previous one left on its last character.
const pasteGap = 100 * time.Millisecond

// handleBatch handles the events read together, turning a burst of
// plain keys outside a bracketed paste into a paste. A key held down
// while the editor was busy (one key repeated) stays keys.
func (r *runner) handleBatch(batch []tcell.Event, q <-chan tcell.Event) {
	for i := 0; i < len(batch); {
		if r.e.Quitting() {
			return
		}
		j := i
		for j < len(batch) && r.paste == nil && plainKey(batch[j]) {
			j++
		}
		if j-i < pasteBurst || sameKeys(batch[i:j]) {
			r.handle(batch[i])
			i++
			continue
		}
		var text strings.Builder
		for _, ev := range batch[i:j] {
			text.WriteString(pasteText(ev.(*tcell.EventKey)))
		}
		var rest []tcell.Event
		if j == len(batch) {
			// The rest of the paste may still be coming.
		more:
			for {
				select {
				case ev, ok := <-q:
					if !ok {
						break more
					}
					if !plainKey(ev) {
						rest = append(rest, ev)
						break more
					}
					text.WriteString(pasteText(ev.(*tcell.EventKey)))
				case <-time.After(pasteGap):
					break more
				}
			}
		}
		r.e.Handle(editor.Paste{Text: normalizeNewlines(text.String())})
		batch = append(batch, rest...) // j was the end: rest follows
		i = j
	}
}

// plainKey reports whether ev is a key that types text.
func plainKey(ev tcell.Event) bool {
	k, ok := ev.(*tcell.EventKey)
	if !ok || !k.Pressed() || k.Modifiers()&^tcell.ModShift != 0 {
		return false
	}
	return k.Key() == tcell.KeyRune || k.Key() == tcell.KeyEnter || k.Key() == tcell.KeyTab
}

func sameKeys(evs []tcell.Event) bool {
	for _, ev := range evs[1:] {
		if pasteText(ev.(*tcell.EventKey)) != pasteText(evs[0].(*tcell.EventKey)) {
			return false
		}
	}
	return true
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
		r.grid, r.prev = editor.NewGrid(w, h), nil
	}
	if r.styles == nil || len(r.styles) > 4096 {
		r.styles = map[editor.Style]tcell.Style{}
	}
	g := r.grid
	r.e.Render(g)
	// Only cells that changed since the last frame go to tcell.
	for i, c := range g.Cells {
		if c.Width == 0 || r.prev != nil && r.prev.Cells[i] == c {
			continue
		}
		st, ok := r.styles[c.Style]
		if !ok {
			st = style(c.Style)
			r.styles[c.Style] = st
		}
		r.s.Put(i%w, i/w, c.Str, st)
	}
	if r.prev == nil {
		r.prev = editor.NewGrid(w, h)
	}
	copy(r.prev.Cells, g.Cells)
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
