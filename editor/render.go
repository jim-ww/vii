package editor

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/rivo/uniseg"
)

// Color is a terminal color: 0 is the terminal default, 1–256 are the
// palette colors 0–255, and RGB values have the RGB flag set.
type Color uint32

// RGB marks a Color as 24-bit 0xRRGGBB.
const RGB Color = 1 << 24

// Style is how a cell is drawn.
type Style struct {
	Fg, Bg    Color
	Bold      bool
	Dim       bool
	Italic    bool
	Reverse   bool
	Underline Underline
	// UnderlineColor colors the underline where the terminal supports it.
	UnderlineColor Color
}

// Underline is an underline shape.
type Underline uint8

const (
	NoUnderline Underline = iota
	UnderlineSolid
	UnderlineDouble
	UnderlineCurly
	UnderlineDotted
	UnderlineDashed
)

// Cell is one screen cell. A wide character's cell has Width 2 and is
// followed by a cell with Width 0.
type Cell struct {
	Str   string
	Width int
	Style Style
}

// CursorShape is the terminal cursor's shape.
type CursorShape uint8

const (
	CursorBlock CursorShape = iota
	CursorBar
	CursorUnderline
)

// Grid is a rendered screen.
type Grid struct {
	W, H    int
	Cells   []Cell
	CursorX int // -1 hides the cursor
	CursorY int
	Cursor  CursorShape
}

// NewGrid returns a blank grid.
func NewGrid(w, h int) *Grid {
	g := &Grid{W: w, H: h, Cells: make([]Cell, w*h)}
	g.Clear()
	return g
}

// Clear blanks every cell.
func (g *Grid) Clear() {
	if len(g.Cells) > 0 {
		// Doubling copies: bulk moves instead of a write per cell.
		g.Cells[0] = Cell{Str: " ", Width: 1}
		for n := 1; n < len(g.Cells); n *= 2 {
			copy(g.Cells[n:], g.Cells[:n])
		}
	}
	g.CursorX, g.CursorY = -1, -1
}

// Cell returns the cell at x, y.
func (g *Grid) Cell(x, y int) *Cell { return &g.Cells[y*g.W+x] }

// set writes one already segmented cell of width w at x, y. ASCII
// expansions (a tab's spaces, ^X, <xx>) become one cell per character:
// a terminal paints only a cell's first character.
func (g *Grid) set(x, y int, s string, w int, st Style) {
	i := y*g.W + x
	if w > 1 && len(s) == w && s[0] < utf8.RuneSelf {
		for j := 0; j < w; j++ {
			g.Cells[i+j] = Cell{asciiStrings[s[j]&0x7f], 1, st}
		}
		return
	}
	// A one-cell marker followed by ASCII padding (a marked tab).
	if w > 1 && s[0] >= utf8.RuneSelf {
		if _, size := utf8.DecodeRuneInString(s); len(s)-size == w-1 {
			g.Cells[i] = Cell{s[:size], 1, st}
			for j := 1; j < w; j++ {
				g.Cells[i+j] = Cell{asciiStrings[s[size+j-1]&0x7f], 1, st}
			}
			return
		}
	}
	g.Cells[i] = Cell{s, w, st}
	for j := 1; j < w; j++ {
		g.Cells[i+j] = Cell{Width: 0, Style: st}
	}
}

// put writes s at x, y and returns the column after it; output is
// clipped at limit.
func (g *Grid) put(x, y, limit int, s string, st Style) int {
	state := -1
	for len(s) > 0 && x < limit {
		var c string
		var w int
		c, s, w, state = uniseg.FirstGraphemeClusterInString(s, state)
		w = max(w, 1)
		if x+w > limit {
			break
		}
		*g.Cell(x, y) = Cell{c, w, st}
		for i := 1; i < w; i++ {
			*g.Cell(x+i, y) = Cell{Width: 0, Style: st}
		}
		x += w
	}
	return x
}

// String returns the grid's text, one line per row with trailing spaces
// removed. Meant for tests.
func (g *Grid) String() string {
	var b strings.Builder
	for y := range g.H {
		var line strings.Builder
		for x := range g.W {
			line.WriteString(g.Cell(x, y).Str)
		}
		b.WriteString(strings.TrimRight(line.String(), " "))
		b.WriteByte('\n')
	}
	return b.String()
}

// Bar draws one row of text: a top bar (window nil) or a window's status
// line. Spans are drawn left to right; spans marked Right are aligned to
// the right edge.
type Bar func(c *Context, w *Window, width int) []Span

// Span is a piece of a bar.
type Span struct {
	Text  string
	Style Style
	Right bool
}

// Render draws the editor into g: an optional top bar, the windows of
// the layout with their status lines, and the message line.
func (e *Editor) Render(g *Grid) {
	g.Clear()
	if g.H < 3 || g.W < 1 {
		return
	}
	top := 0
	if e.TopBar != nil {
		e.drawBar(g, Rect{0, 0, g.W, 1}, e.TopBar(e.ctx(), nil, g.W), Style{})
		top = 1
	}
	bottom := 0
	if e.MessageLine {
		bottom = 1
	}
	area := Rect{0, top, g.W, g.H - top - bottom}
	e.area = area
	rects := make(map[*Window]Rect)
	e.layout.place(area, rects)
	for _, w := range e.layout.Windows() {
		r := rects[w]
		w.rect = r
		e.renderWindow(g, w, r)
		if x := r.X + r.W; x < area.X+area.W {
			for y := r.Y; y < r.Y+r.H; y++ {
				*g.Cell(x, y) = Cell{"│", 1, e.Theme.Separator}
			}
		}
	}
	g.Cursor = e.Mode().Cursor
	e.renderPopups(g, area)
	defer applyBase(g, e.Theme.Text)
	if p := e.prompt; p != nil && e.picker == nil {
		e.renderPrompt(g, p)
		return
	}
	e.announceMessage()
	if e.msg != "" || e.MessageLine {
		// Without a message line, a message covers the bottom status
		// line until the next key.
		for x := 0; x < g.W; x++ {
			*g.Cell(x, g.H-1) = Cell{" ", 1, Style{}}
		}
		g.put(0, g.H-1, g.W, e.msg, Style{})
	}
}

// renderWindow draws w's text and status line in r.
func (e *Editor) renderWindow(g *Grid, w *Window, r Rect) {
	if r.W < 1 || r.H < 1 {
		return
	}
	textH := max(r.H-1, 1)
	w.rows = textH
	e.renderText(g, w, Rect{r.X, r.Y, r.W, textH})
	if r.H < 2 {
		return
	}
	st := e.Theme.StatusLine
	if w != e.win {
		st = e.Theme.StatusLineNC
	}
	sl := e.StatusLine
	if sl == nil {
		sl = DefaultStatusLine
	}
	e.drawBar(g, Rect{r.X, r.Y + r.H - 1, r.W, 1}, sl(e.ctx(), w, r.W), st)
}

// drawBar fills r's row with base and draws the spans. Right-aligned
// spans take precedence; left spans are clipped before them.
func (e *Editor) drawBar(g *Grid, r Rect, spans []Span, base Style) {
	for x := r.X; x < r.X+r.W; x++ {
		*g.Cell(x, r.Y) = Cell{" ", 1, base}
	}
	end := r.X + r.W
	rx := end
	for i := len(spans) - 1; i >= 0; i-- {
		if s := spans[i]; s.Right {
			rx = max(rx-uniseg.StringWidth(s.Text), r.X)
			g.put(rx, r.Y, end, s.Text, mergeStyle(base, s.Style))
		}
	}
	// The left part ends a cell before the right one, with "…" where it
	// doesn't fit.
	limit := rx
	if rx < end {
		limit = max(rx-1, r.X)
	}
	leftW := 0
	for _, s := range spans {
		if !s.Right {
			leftW += uniseg.StringWidth(s.Text)
		}
	}
	cut := r.X+leftW > limit
	if cut {
		limit = max(limit-1, r.X)
	}
	x := r.X
	for _, s := range spans {
		if !s.Right {
			x = g.put(x, r.Y, limit, s.Text, mergeStyle(base, s.Style))
		}
	}
	if cut && limit < end {
		g.put(limit, r.Y, limit+1, "…", base)
	}
}

// mergeStyle draws s over base: colors and attributes set in s win.
func mergeStyle(base, s Style) Style {
	if s.Fg != 0 {
		base.Fg = s.Fg
	}
	if s.Bg != 0 {
		base.Bg = s.Bg
	}
	base.Bold = base.Bold || s.Bold
	base.Dim = base.Dim || s.Dim
	base.Italic = base.Italic || s.Italic
	base.Reverse = base.Reverse != s.Reverse
	if s.Underline != NoUnderline {
		base.Underline = s.Underline
	}
	if s.UnderlineColor != 0 {
		base.UnderlineColor = s.UnderlineColor
	}
	return base
}

// renderPrompt draws the prompt on the message line, scrolled so its
// cursor is visible, and puts the terminal cursor there.
func (e *Editor) renderPrompt(g *Grid, p *prompt) {
	before := p.prefix + string(p.text[:p.cursor])
	w := uniseg.StringWidth(before)
	skip := 0
	for w >= g.W && skip < len(before) {
		_, size := utf8.DecodeRuneInString(before[skip:])
		skip += size
		w = uniseg.StringWidth(before[skip:])
	}
	line := (p.prefix + string(p.text))[skip:]
	for x := 0; x < g.W; x++ {
		*g.Cell(x, g.H-1) = Cell{" ", 1, Style{}}
	}
	g.put(0, g.H-1, g.W, line, Style{})
	g.CursorX, g.CursorY = min(uniseg.StringWidth(before[skip:]), g.W-1), g.H-1
	if items, sel := e.suggestions(p); len(items) > 0 && g.H > 2 {
		e.renderSuggestions(g, items, sel)
	}
}

// renderSuggestions shows completions in the row above the prompt, the
// selected one highlighted and in view.
func (e *Editor) renderSuggestions(g *Grid, items []string, sel int) {
	y := g.H - 2
	st := e.Theme.Popup
	for x := 0; x < g.W; x++ {
		*g.Cell(x, y) = Cell{" ", 1, st}
	}
	// Start late enough that the selected item fits.
	first := 0
	if sel > 0 {
		w := 0
		for i := sel; i >= 0; i-- {
			w += uniseg.StringWidth(items[i]) + 2
			if w > g.W {
				first = i + 1
				break
			}
		}
	}
	x := 1
	for i := first; i < len(items) && x < g.W; i++ {
		s := e.Theme.Popup
		if i == sel {
			s = e.Theme.PopupSelected
		}
		x = g.put(x, y, g.W, items[i], s) + 2
	}
}

func isSelected(sels []Selection, off int64) bool {
	for _, s := range sels {
		if s.Start() <= off && off <= s.End() {
			return true
		}
	}
	return false
}

// DefaultStatusLine shows the mode (in the current window), the file
// name with a modified flag, macro recording, pending keys, the
// selection count and the cursor position.
func DefaultStatusLine(c *Context, w *Window, _ int) []Span {
	e := c.Editor()
	b := w.Buffer()
	name := b.DisplayName()
	if b.Modified() {
		name += " [+]"
	}
	left := " " + name
	right := ""
	if w == e.win {
		left = " " + e.ModeName() + "  " + name
		if e.macroReg != 0 {
			left += "  recording @" + string(e.macroReg)
		}
		right = e.PendingKeys() + "  "
	}
	t := b.Text()
	sels := w.Selections()
	head := sels[w.primary].Head
	line, _ := t.LineOf(head)
	if len(sels) > 1 {
		right += fmt.Sprintf("%d/%d  ", w.primary+1, len(sels))
	}
	right += fmt.Sprintf("%d:%d ", line+1, column(t, head, w.buf.TabWidth())+1)
	return []Span{{Text: left}, {Text: right, Right: true}}
}

// applyBase fills in the colors and attributes cells leave empty from
// base (Theme.Text).
func applyBase(g *Grid, base Style) {
	if base == (Style{}) {
		return
	}
	// Neighbouring cells mostly share a style: merge once per run.
	var in, out Style
	in = Style{Underline: 255} // matches no cell
	for i := range g.Cells {
		st := &g.Cells[i].Style
		if *st != in {
			in, out = *st, mergeStyle(base, *st)
		}
		*st = out
	}
}
