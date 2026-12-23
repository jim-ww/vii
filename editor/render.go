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
)

// Render draws the editor into g: the window, then a status line and a
// message line at the bottom.
func (e *Editor) Render(g *Grid) {
	g.Clear()
	if g.H < 3 || g.W < 1 {
		return
	}
	textH := g.H - 2
	w := e.win
	w.scroll(g.W, textH)
	e.renderText(g, textH)
	e.renderStatus(g, textH)
	g.Cursor = e.Mode().Cursor
	if p := e.prompt; p != nil {
		e.renderPrompt(g, p)
		return
	}
	g.put(0, g.H-1, g.W, e.msg, Style{})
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

// scroll keeps the primary cursor visible in a w×h text area.
func (w *Window) scroll(width, height int) {
	t := w.buf.Text()
	head := w.Selections()[w.primary].Head
	line, err := t.LineOf(head)
	if err != nil {
		return
	}
	if line < w.top {
		w.top = line
	} else if line >= w.top+int64(height) {
		w.top = line - int64(height) + 1
	}
	col := column(t, head)
	if col < w.left {
		w.left = col
	} else if col >= w.left+width {
		w.left = col - width + 1
	}
}

func (e *Editor) renderText(g *Grid, height int) {
	w := e.win
	t := w.buf.Text()
	sels := w.Selections()
	hl := sels
	if e.mode == e.VisualLine {
		hl = make([]Selection, len(sels))
		for i, s := range sels {
			hl[i] = Selection{lineStart(t, s.Start()), lineEnd(t, s.End())}
		}
	}
	last := lastLine(t)
	for y := range height {
		line := w.top + int64(y)
		if line > last {
			g.put(0, y, g.W, "~", styleSpecial)
			continue
		}
		start, err := t.LineStart(line)
		if err != nil {
			g.put(0, y, g.W, fmt.Sprintf("<%v>", err), styleSpecial)
			continue
		}
		e.renderLine(g, t, y, start, sels[w.primary].Head, hl)
	}
}

// renderLine draws the line starting at start, from column w.left, and
// places the cursor. Only the visible part of the line is read.
func (e *Editor) renderLine(g *Grid, t text.Text, y int, start, primary int64, sels []Selection) {
	w := e.win
	end := lineEnd(t, start)
	col := 0
	off := start
	state := -1
	back := make([]byte, 4096)
	var buf []byte
	for off <= end {
		if col >= w.left+g.W {
			return
		}
		x := col - w.left
		if off == end {
			// The line break (or the end of the text): only a cursor
			// or selection can be shown here.
			if off == primary {
				g.CursorX, g.CursorY = max(x, 0), y
			} else if x >= 0 && isSelected(sels, off) {
				g.put(x, y, g.W, " ", styleSelection)
			}
			return
		}
		if len(buf) < maxCluster && off+int64(len(buf)) < end {
			buf = back[:min(int64(len(back)), end-off)]
			m, err := t.ReadAt(buf, off)
			if err != nil && m == 0 {
				g.put(max(x, 0), y, g.W, "<read error>", styleSpecial)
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
				g.CursorX, g.CursorY = max(x, 0), y
			}
			drawCluster(g, max(x, 0), y, c, cw-max(-x, 0), st)
		}
		col += cw
		off += int64(len(c))
		buf = buf[len(c):]
	}
}

// drawCluster draws one cluster taking w cells: tabs as spaces, control
// characters as ^X, invalid bytes as <xx>.
func drawCluster(g *Grid, x, y int, c []byte, w int, st Style) {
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
	limit := min(g.W, x+w)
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

func (e *Editor) renderStatus(g *Grid, y int) {
	for x := range g.W {
		*g.Cell(x, y) = Cell{" ", 1, styleStatus}
	}
	b := e.win.buf
	name := b.Path
	if name == "" {
		name = "[No Name]"
	}
	if b.Modified() {
		name += " [+]"
	}
	left := fmt.Sprintf(" %s  %s", e.Mode().Name, name)
	if e.macroReg != 0 {
		left += "  recording @" + string(e.macroReg)
	}
	t := b.Text()
	head := e.win.Selections()[e.win.primary].Head
	line, _ := t.LineOf(head)
	right := fmt.Sprintf("%s  %d:%d ", e.PendingKeys(), line+1, column(t, head)+1)
	if n := len(e.win.sels); n > 1 {
		right = fmt.Sprintf("%d/%d  %s", e.win.primary+1, n, right)
	}
	g.put(0, y, g.W, left, styleStatus)
	g.put(max(g.W-uniseg.StringWidth(right), 0), y, g.W, right, styleStatus)
}
