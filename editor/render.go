package editor

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jim-ww/vii/text"
	"github.com/rivo/uniseg"
)

// Color is a terminal color: 0 is the terminal default, 1–256 are the
// palette colors 0–255, and RGB values have the RGB flag set.
type Color uint32

// RGB marks a Color as 24-bit 0xRRGGBB.
const RGB Color = 1 << 24

// Style is how a cell is drawn.
type Style struct {
	Fg, Bg  Color
	Bold    bool
	Dim     bool
	Reverse bool
}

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
	for i := range g.Cells {
		g.Cells[i] = Cell{Str: " ", Width: 1}
	}
	g.CursorX, g.CursorY = -1, -1
}

// Cell returns the cell at x, y.
func (g *Grid) Cell(x, y int) *Cell { return &g.Cells[y*g.W+x] }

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

var (
	styleSelection = Style{Reverse: true}
	styleSpecial   = Style{Dim: true}
	styleStatus    = Style{Reverse: true}
	styleStatusNC  = Style{Reverse: true, Dim: true}
	styleSeparator = Style{Dim: true}
)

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
	area := Rect{0, top, g.W, g.H - top - 1}
	rects := make(map[*Window]Rect)
	e.layout.place(area, rects)
	for _, w := range e.layout.Windows() {
		r := rects[w]
		w.rect = r
		e.renderWindow(g, w, r)
		if x := r.X + r.W; x < area.X+area.W {
			for y := r.Y; y < r.Y+r.H; y++ {
				*g.Cell(x, y) = Cell{"│", 1, styleSeparator}
			}
		}
	}
	g.Cursor = e.Mode().Cursor
	if p := e.prompt; p != nil {
		e.renderPrompt(g, p)
		return
	}
	g.put(0, g.H-1, g.W, e.msg, Style{})
}

// renderWindow draws w's text and status line in r.
func (e *Editor) renderWindow(g *Grid, w *Window, r Rect) {
	if r.W < 1 || r.H < 1 {
		return
	}
	textH := max(r.H-1, 1)
	w.scroll(r.W, textH)
	e.renderText(g, w, Rect{r.X, r.Y, r.W, textH})
	if r.H < 2 {
		return
	}
	st := styleStatus
	if w != e.win {
		st = styleStatusNC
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
	x := r.X
	for _, s := range spans {
		if !s.Right {
			x = g.put(x, r.Y, rx, s.Text, mergeStyle(base, s.Style))
		}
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
	base.Reverse = base.Reverse != s.Reverse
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
	g.put(0, g.H-1, g.W, line, Style{})
	g.CursorX, g.CursorY = min(uniseg.StringWidth(before[skip:]), g.W-1), g.H-1
}

// scroll keeps the primary cursor visible in a width×height text area.
func (w *Window) scroll(width, height int) {
	w.rows = height
	w.followCursor()
	t := w.buf.Text()
	head := w.Selections()[w.primary].Head
	col := column(t, head)
	if col < w.left {
		w.left = col
	} else if col >= w.left+width {
		w.left = col - width + 1
	}
}

func (e *Editor) renderText(g *Grid, w *Window, r Rect) {
	t := w.buf.Text()
	sels := w.Selections()
	hl := sels
	if w == e.win && e.mode == e.VisualLine {
		hl = make([]Selection, len(sels))
		for i, s := range sels {
			hl[i] = Selection{lineStart(t, s.Start()), lineEnd(t, s.End())}
		}
	}
	primary := int64(-1) // only the current window shows the cursor
	if w == e.win {
		primary = sels[w.primary].Head
	}
	last := lastLine(t)
	for y := range r.H {
		line := w.top + int64(y)
		if line > last {
			g.put(r.X, r.Y+y, r.X+r.W, "~", styleSpecial)
			continue
		}
		start, err := t.LineStart(line)
		if err != nil {
			g.put(r.X, r.Y+y, r.X+r.W, fmt.Sprintf("<%v>", err), styleSpecial)
			continue
		}
		e.renderLine(g, w, r, t, r.Y+y, start, primary, hl)
	}
}

// renderLine draws the line starting at start in row y of r, from column
// w.left, and places the cursor. Only the visible part is read.
func (e *Editor) renderLine(g *Grid, w *Window, r Rect, t text.Text, y int, start, primary int64, sels []Selection) {
	end := lineEnd(t, start)
	col := 0
	off := start
	state := -1
	back := make([]byte, 4096)
	var buf []byte
	limit := r.X + r.W
	for off <= end {
		if col >= w.left+r.W {
			return
		}
		x := col - w.left
		if off == end {
			// The line break (or the end of the text): only a cursor
			// or selection can be shown here.
			if off == primary {
				g.CursorX, g.CursorY = r.X+max(x, 0), y
			} else if x >= 0 && isSelected(sels, off) {
				g.put(r.X+x, y, limit, " ", styleSelection)
			}
			return
		}
		if len(buf) < maxCluster && off+int64(len(buf)) < end {
			buf = back[:min(int64(len(back)), end-off)]
			m, err := t.ReadAt(buf, off)
			if err != nil && m == 0 {
				g.put(r.X+max(x, 0), y, limit, "<read error>", styleSpecial)
				return
			}
			buf = buf[:m]
		}
		var c []byte
		c, _, _, state = uniseg.FirstGraphemeCluster(buf, state)
		if len(c) == 0 {
			c = buf[:1]
		}
		cw := clusterWidth(c, col)
		if x >= 0 || x+cw > 0 {
			st := Style{}
			if off != primary && isSelected(sels, off) {
				st = styleSelection
			}
			if off == primary {
				g.CursorX, g.CursorY = r.X+max(x, 0), y
			}
			drawCluster(g, r.X+max(x, 0), y, limit, c, cw-max(-x, 0), st)
		}
		col += cw
		off += int64(len(c))
		buf = buf[len(c):]
	}
}

// drawCluster draws one cluster taking w cells, clipped at limit: tabs as
// spaces, control characters as ^X, invalid bytes as <xx>.
func drawCluster(g *Grid, x, y, limit int, c []byte, w int, st Style) {
	s := string(c)
	switch {
	case c[0] == '\t':
		s = strings.Repeat(" ", w)
	case w == 4 && len(c) == 1 && c[0] >= 0x80:
		s = fmt.Sprintf("<%02x>", c[0])
		st.Dim = true
	case c[0] < 0x20:
		s = "^" + string(rune(c[0]+'@'))
		st.Dim = true
	case c[0] == 0x7f:
		s = "^?"
		st.Dim = true
	}
	limit = min(limit, x+w)
	if g.put(x, y, limit, s, st) < limit && st.Reverse {
		g.put(x, y, limit, strings.Repeat(" ", w), st)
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
		left = " " + e.Mode().Name + "  " + name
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
	right += fmt.Sprintf("%d:%d ", line+1, column(t, head)+1)
	return []Span{{Text: left}, {Text: right, Right: true}}
}
