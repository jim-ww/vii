package editor

import (
	"context"
	"slices"
	"strings"

	"github.com/jim-ww/vii/text"
	"github.com/rivo/uniseg"
)

// Popups: a small fixed set of primitives that packages fill with data.
//
//   - Picker: choose from a fuzzy-filtered list, with a query line and an
//     optional preview (files, grep results, symbols, buffers).
//   - Menu: completion candidates at the cursor in insert mode, filtered
//     by the word being typed.
//   - Info: text near the cursor or centered (hover, docs, listings);
//     the next key closes it.

// ListItem is an entry of a picker or menu.
type ListItem struct {
	Text   string // matched and shown
	Detail string // shown dimmed after Text
	// DetailSpans, if set, is shown instead of Detail, in its styles (a
	// highlighted signature).
	DetailSpans []Span
	// Mark, if set, is a short marker before Text (a completion's kind),
	// in MarkStyle.
	Mark      string
	MarkStyle Style
	Value     any
	// Loc, if set, is the place the item stands for: <C-q> in a picker
	// sends the items with one to the quickfix list.
	Loc *Location
}

// Location is a place in a file: 1-based line and column (bytes), 0 for
// the start.
type Location struct {
	Path      string
	Line, Col int
}

// Picker describes a list to choose from.
type Picker struct {
	Title string
	// Items is a fixed list, filtered by the query.
	Items []ListItem
	// Source, if set, computes the items for each query in the
	// background (live grep); emit may be called several times, each
	// call adding items. A newer query cancels the older one.
	Source func(ctx context.Context, query string, emit func([]ListItem)) error
	// Preview returns the lines to show for an item and the line to
	// highlight (-1 for none).
	Preview func(it ListItem) (lines []string, highlight int)
	// Accept runs with the chosen item.
	Accept func(c *Context, it ListItem)
	// Query is the initial query.
	Query string
}

type pickerState struct {
	p       *Picker
	items   []ListItem // all items (for Source: those received so far)
	matches []match
	sel     int
	query   string // the query matches and items are for
	gen     int    // Source generation
	from    *Mode
	masks   []uint64 // charMask of each item, made on first filtering
}

// Pick opens a picker.
func (c *Context) Pick(p *Picker) {
	e := c.e
	from := e.mode
	if from == e.PickerMode || from == e.Prompt {
		from = e.Normal
	}
	e.closeMenu()
	e.info = nil
	e.picker = &pickerState{p: p, items: p.Items, from: from, query: "\x00"}
	e.prompt = &prompt{prefix: "> ", text: []rune(p.Query), cursor: len([]rune(p.Query)), from: from}
	e.mode = e.PickerMode
	e.refreshPicker()
}

// refreshPicker refilters after the query changed (or starts a Source
// query).
func (e *Editor) refreshPicker() {
	ps := e.picker
	if ps == nil || e.prompt == nil {
		return
	}
	q := string(e.prompt.text)
	if q == ps.query {
		return
	}
	prev := ps.query
	ps.query, ps.sel = q, 0
	if ps.p.Source == nil {
		if len(ps.items) > 1000 && ps.masks == nil {
			ps.masks = make([]uint64, len(ps.items)) // filled while filtering
		}
		// A query extending the previous one matches a subset of its
		// matches.
		var among []int
		if strings.TrimSpace(prev) != "" && strings.HasPrefix(q, prev) {
			among = make([]int, len(ps.matches))
			for i, m := range ps.matches {
				among[i] = m.item // any order: the result is sorted
			}
		}
		ps.matches = fuzzyFilterIn(q, ps.items, ps.masks, among)
		return
	}
	ps.gen++
	gen := ps.gen
	ps.items, ps.matches = nil, nil
	Stream(e.ctx(), TaskOptions{Name: "picker " + ps.p.Title, Source: "picker", Key: "picker"},
		func(ctx context.Context, emit func([]ListItem)) error {
			return ps.p.Source(ctx, q, emit)
		},
		func(c *Context, items []ListItem) {
			if e.picker != ps || ps.gen != gen {
				return
			}
			for i := range items {
				ps.matches = append(ps.matches, match{len(ps.items) + i, 0})
			}
			ps.items = append(ps.items, items...)
		}, nil)
}

func (e *Editor) closePicker() *pickerState {
	ps := e.picker
	if ps == nil {
		return nil
	}
	e.picker = nil
	e.prompt = nil
	e.mode = ps.from
	return ps
}

func (ps *pickerState) selected() (ListItem, bool) {
	if ps.sel < 0 || ps.sel >= len(ps.matches) {
		return ListItem{}, false
	}
	return ps.items[ps.matches[ps.sel].item], true
}

func pickerAction(name string, fn func(c *Context, ps *pickerState)) *Action {
	return &Action{Name: name, NoRepeat: true, Fn: func(c *Context, _ int) {
		if c.e.picker != nil {
			fn(c, c.e.picker)
		}
	}}
}

var (
	ActionPickerAccept = pickerAction("picker-accept", func(c *Context, ps *pickerState) {
		it, ok := ps.selected()
		c.e.closePicker()
		if ok && ps.p.Accept != nil {
			ps.p.Accept(c, it)
		}
	})
	ActionPickerCancel = pickerAction("picker-cancel", func(c *Context, _ *pickerState) { c.e.closePicker() })
	ActionPickerNext   = pickerAction("picker-next", func(c *Context, ps *pickerState) {
		if len(ps.matches) > 0 {
			ps.sel = (ps.sel + 1) % len(ps.matches)
		}
	})
	ActionPickerPrev = pickerAction("picker-prev", func(c *Context, ps *pickerState) {
		if n := len(ps.matches); n > 0 {
			ps.sel = (ps.sel - 1 + n) % n
		}
	})
)

// Menu is a list of completion candidates at the cursor.
type Menu struct {
	Items []ListItem
	// Source names where the items come from ("lsp", "buffer"…). A menu
	// with a source joins the one shown, replacing that source's items;
	// one without replaces the whole menu.
	Source string
	// Priority orders the sources of a joined menu, lowest first; items
	// with the text of an earlier source's are left out.
	Priority int
	// Start is where the completed word starts; the text from Start to
	// the cursor filters the items.
	Start int64
	// Accept inserts the chosen item; nil replaces the word with
	// item.Text.
	Accept func(c *Context, it ListItem, start int64)
	// Doc returns documentation shown next to the selected item.
	Doc func(it ListItem) []string
	// DocStyle, if set, colors line i of the documentation (as Info.Style).
	DocStyle func(i int, text string) []Span
}

type menuState struct {
	menus   []*Menu // by priority
	matches []menuMatch
	sel     int
	query   string
}

// menuMatch is item of menus[menu].
type menuMatch struct{ menu, item int }

func (ms *menuState) item(i int) (*Menu, ListItem) {
	m := ms.menus[ms.matches[i].menu]
	return m, m.Items[ms.matches[i].item]
}

// ShowMenu opens a completion menu (in insert mode), or joins the shown
// one if m has a Source.
func (c *Context) ShowMenu(m *Menu) {
	ms := c.e.menu
	if ms == nil || m.Source == "" {
		c.e.menu = &menuState{menus: []*Menu{m}, query: "\x00"}
		c.e.refreshMenu()
		return
	}
	var keep *Menu // the selected item stays selected
	keepItem := -1
	if ms.sel < len(ms.matches) {
		keep, keepItem = ms.menus[ms.matches[ms.sel].menu], ms.matches[ms.sel].item
	}
	ms.menus = slices.DeleteFunc(ms.menus, func(o *Menu) bool { return o.Source == m.Source })
	i := len(ms.menus)
	for i > 0 && ms.menus[i-1].Priority > m.Priority {
		i--
	}
	ms.menus = slices.Insert(ms.menus, i, m)
	ms.query = "\x00"
	c.e.refreshMenu()
	if ms = c.e.menu; ms != nil {
		for j, mm := range ms.matches {
			if ms.menus[mm.menu] == keep && mm.item == keepItem {
				ms.sel = j
			}
		}
	}
}

// MenuOpen reports whether a completion menu is shown.
func (c *Context) MenuOpen() bool { return c.e.menu != nil }

// MenuShows reports whether the shown menu has items from source ("" for
// a menu without one).
func (c *Context) MenuShows(source string) bool {
	if c.e.menu == nil {
		return false
	}
	return slices.ContainsFunc(c.e.menu.menus, func(m *Menu) bool { return m.Source == source })
}

func (e *Editor) closeMenu() { e.menu = nil }

// refreshMenu refilters by the typed word; the menu closes when the
// cursor leaves the word or nothing matches.
func (e *Editor) refreshMenu() {
	ms := e.menu
	if ms == nil {
		return
	}
	if !e.inserting() {
		e.menu = nil
		return
	}
	t := e.win.buf.Text()
	head := e.win.Selections()[e.win.primary].Head
	// Each menu filters by the text from its start; one the cursor left
	// goes.
	queries := make([]string, 0, len(ms.menus))
	ms.menus = slices.DeleteFunc(ms.menus, func(m *Menu) bool {
		if head < m.Start || head-m.Start > 256 {
			return true
		}
		b, _ := t.Bytes(m.Start, head-m.Start)
		if strings.ContainsAny(string(b), " \t\n") {
			return true
		}
		queries = append(queries, string(b))
		return false
	})
	if len(ms.menus) == 0 {
		e.menu = nil
		return
	}
	key := strings.Join(queries, "\x00")
	if key == ms.query {
		return
	}
	ms.query, ms.sel, ms.matches = key, 0, ms.matches[:0]
	seen := map[string]bool{}
	for i, m := range ms.menus {
		for _, mt := range fuzzyFilter(queries[i], m.Items) {
			txt := m.Items[mt.item].Text
			if len(ms.menus) > 1 && seen[txt] {
				continue
			}
			seen[txt] = true
			ms.matches = append(ms.matches, menuMatch{i, mt.item})
		}
	}
	if len(ms.matches) == 0 {
		e.menu = nil
	}
}

func menuAction(name string, fn func(c *Context, ms *menuState)) *Action {
	return &Action{Name: name, Fn: func(c *Context, _ int) {
		if c.e.menu != nil {
			fn(c, c.e.menu)
		}
	}}
}

var (
	ActionMenuNext = menuAction("menu-next", func(c *Context, ms *menuState) { ms.sel = (ms.sel + 1) % len(ms.matches) })
	ActionMenuPrev = menuAction("menu-prev", func(c *Context, ms *menuState) {
		ms.sel = (ms.sel - 1 + len(ms.matches)) % len(ms.matches)
	})
	ActionMenuAccept = menuAction("menu-accept", func(c *Context, ms *menuState) {
		m, it := ms.item(ms.sel)
		c.e.menu = nil
		if m.Accept != nil {
			m.Accept(c, it, m.Start)
			return
		}
		head := c.Window().Selections()[c.Window().primary].Head
		c.Buffer().Replace(m.Start, head-m.Start, []byte(it.Text))
	})
	ActionMenuClose = menuAction("menu-close", func(c *Context, _ *menuState) { c.e.menu = nil })
)

// Info is text shown in a box.
type Info struct {
	Lines []string
	// Style, if set, colors line i (shown as text, possibly a wrapped
	// part of it); nil spans show it plain.
	Style func(i int, text string) []Span
	// Center shows the box in the middle of the screen instead of at
	// the cursor.
	Center bool
	Title  string
	// Top is the first line shown; scrolling moves it.
	Top int
	// rows is how many lines fit, as last drawn.
	rows int
}

// ShowInfo shows text in a box; <C-d>, <C-u>, <C-e> and <C-y> scroll it,
// any other key closes it and is then handled normally.
func (c *Context) ShowInfo(in *Info) { c.e.info = in }

// Popup rendering.

// box draws a bordered box and returns its inner area.
func box(g *Grid, r Rect, title string, border Style) Rect {
	if r.W < 3 || r.H < 3 {
		return Rect{r.X, r.Y, 0, 0}
	}
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			var s string
			switch {
			case y == r.Y && x == r.X:
				s = "╭"
			case y == r.Y && x == r.X+r.W-1:
				s = "╮"
			case y == r.Y+r.H-1 && x == r.X:
				s = "╰"
			case y == r.Y+r.H-1 && x == r.X+r.W-1:
				s = "╯"
			case y == r.Y || y == r.Y+r.H-1:
				s = "─"
			case x == r.X || x == r.X+r.W-1:
				s = "│"
			default:
				s = " "
			}
			*g.Cell(x, y) = Cell{s, 1, border}
			if s == " " {
				g.Cell(x, y).Style = Style{}
			}
		}
	}
	if title != "" {
		g.put(r.X+2, r.Y, r.X+r.W-2, " "+title+" ", Style{Bold: true})
	}
	return Rect{r.X + 1, r.Y + 1, r.W - 2, r.H - 2}
}

// renderPopups draws the picker, menu or info box over the windows.
func (e *Editor) renderPopups(g *Grid, area Rect) {
	switch {
	case e.picker != nil:
		e.renderPicker(g, area)
	case e.menu != nil:
		e.renderMenu(g, area)
	case e.info != nil:
		e.renderInfo(g, area)
	}
}

func (e *Editor) renderPicker(g *Grid, area Rect) {
	ps := e.picker
	w := max(area.W*9/10, min(area.W, 20))
	h := max(area.H*8/10, min(area.H, 6))
	r := Rect{area.X + (area.W-w)/2, area.Y + (area.H-h)/2, w, h}
	title := ps.p.Title
	if ps.p.Source == nil {
		title += "  " + itoa(len(ps.matches)) + "/" + itoa(len(ps.items))
	} else {
		title += "  " + itoa(len(ps.matches))
	}
	in := box(g, r, title, e.Theme.PopupBorder)
	if in.W <= 0 {
		return
	}
	listW := in.W
	if ps.p.Preview != nil && in.W >= 60 {
		listW = in.W * 2 / 5
	}
	// Query line at the bottom of the list.
	qy := in.Y + in.H - 1
	p := e.prompt
	if p == nil {
		return
	}
	before := p.prefix + string(p.text[:p.cursor])
	g.put(in.X, qy, in.X+listW, p.prefix+string(p.text), Style{Bold: true})
	g.CursorX, g.CursorY = in.X+min(uniseg.StringWidth(before), listW-1), qy
	rows := in.H - 1
	// Scroll so the selection is visible; best matches at the top.
	first := max(0, ps.sel-rows+1)
	for i := 0; i < rows && first+i < len(ps.matches); i++ {
		it := ps.items[ps.matches[first+i].item]
		y := in.Y + i
		st := Style{}
		if first+i == ps.sel {
			st = e.Theme.PopupSelected
			for x := in.X; x < in.X+listW; x++ {
				*g.Cell(x, y) = Cell{" ", 1, st}
			}
		}
		x := g.put(in.X, y, in.X+listW, it.Text, st)
		if it.Detail != "" {
			g.put(x+1, y, in.X+listW, it.Detail, mergeStyle(st, e.Theme.Detail))
		}
	}
	if listW == in.W {
		return
	}
	px := in.X + listW
	for y := in.Y; y < in.Y+in.H; y++ {
		*g.Cell(px, y) = Cell{"│", 1, e.Theme.PopupBorder}
	}
	it, ok := ps.selected()
	if !ok {
		return
	}
	lines, hl := ps.p.Preview(it)
	pw := in.W - listW - 1
	start := 0
	if hl >= in.H/2 {
		start = hl - in.H/2
	}
	for i := 0; i < in.H && start+i < len(lines); i++ {
		st := Style{}
		if start+i == hl {
			st = Style{Reverse: true}
		}
		drawTextLine(g, px+1, in.Y+i, pw, lines[start+i], st)
	}
}

// drawTextLine draws one line of file text (tabs expanded, control
// characters shown) clipped to width.
func drawTextLine(g *Grid, x, y, width int, s string, st Style) {
	b := []byte(s)
	col, state := 0, -1
	for len(b) > 0 && col < width {
		var c []byte
		c, b, state = firstCluster(b, state)
		cw := clusterWidth(c, col, 4)
		if col+cw > width {
			break
		}
		g.put(x+col, y, x+width, clusterText(c, cw), clusterStyle(c, cw, st, Style{Dim: true}))
		col += cw
	}
	if st.Reverse {
		for ; col < width; col++ {
			*g.Cell(x+col, y) = Cell{" ", 1, st}
		}
	}
}

// cursorScreen returns the screen position of the current window's
// primary cursor at the last render.
func (e *Editor) cursorScreen(g *Grid) (int, int) {
	if g.CursorX >= 0 {
		return g.CursorX, g.CursorY
	}
	r := e.win.rect
	return r.X, r.Y
}

// menuDetailMax caps the width of a menu item's detail (and a third of
// the screen).
const menuDetailMax = 60

// spansWidth returns the width of an item's detail.
func spansWidth(it ListItem) int {
	if len(it.DetailSpans) == 0 {
		return uniseg.StringWidth(it.Detail)
	}
	w := 0
	for _, sp := range it.DetailSpans {
		w += uniseg.StringWidth(sp.Text)
	}
	return w
}

func (e *Editor) renderMenu(g *Grid, area Rect) {
	ms := e.menu
	cx, cy := e.cursorScreen(g)
	n := min(len(ms.matches), 12)
	first := max(0, ms.sel-n+1)
	shown := ms.matches[first:min(first+n, len(ms.matches))]
	// Columns: mark, text, detail; sized by the items shown.
	markW, textW, detailW := 0, 0, 0
	for j := range shown {
		_, it := ms.item(first + j)
		markW = max(markW, uniseg.StringWidth(it.Mark))
		textW = max(textW, uniseg.StringWidth(it.Text))
		detailW = max(detailW, min(spansWidth(it), menuDetailMax, area.W/3))
	}
	w := 1 + textW + 1
	if markW > 0 {
		w += markW + 1
	}
	if detailW > 0 {
		w += detailW + 1
	}
	w = min(max(w, 12), area.W)
	// Below the cursor if it fits, else above, else on the larger side
	// with fewer rows.
	below, above := area.Y+area.H-(cy+1), cy-area.Y
	y := cy + 1
	switch {
	case n <= below:
	case n <= above:
		y = cy - n
	case below >= above:
		n = below
	default:
		n, y = above, area.Y
	}
	if n <= 0 || w <= 0 {
		return
	}
	x := min(cx, area.X+area.W-w)
	first = max(0, ms.sel-n+1)
	for i := 0; i < n && first+i < len(ms.matches); i++ {
		_, it := ms.item(first + i)
		st := e.Theme.Popup
		if first+i == ms.sel {
			st = e.Theme.PopupSelected
		}
		for xx := x; xx < x+w; xx++ {
			*g.Cell(xx, y+i) = Cell{" ", 1, st}
		}
		tx := x + 1
		if markW > 0 {
			g.put(tx, y+i, x+w-1, it.Mark, mergeStyle(st, it.MarkStyle))
			tx += markW + 1
		}
		end := g.put(tx, y+i, x+w-1, it.Text, st)
		// The detail goes right-aligned in its column, cut on the right.
		dx := max(end+1, x+w-1-min(spansWidth(it), detailW))
		if len(it.DetailSpans) > 0 {
			for _, sp := range it.DetailSpans {
				dx = g.put(dx, y+i, x+w-1, sp.Text, mergeStyle(st, sp.Style))
			}
		} else if it.Detail != "" {
			g.put(dx, y+i, x+w-1, it.Detail, mergeStyle(st, Style{Dim: true}))
		}
	}
	// Documentation of the selected item beside the menu.
	m, it := ms.item(ms.sel)
	if m.Doc == nil {
		return
	}
	doc := m.Doc(it)
	if len(doc) == 0 {
		return
	}
	dx := x + w + 1
	if dx+20 > area.X+area.W {
		return
	}
	bw := min(area.X+area.W-dx, 82)
	rows, origin := wrapOrigin(expandTabs(doc), bw-2)
	e.drawInfoBox(g, Rect{dx, y, bw, min(len(rows)+2, area.Y+area.H-y)}, rows, origin, "", m.DocStyle)
}

func (e *Editor) renderInfo(g *Grid, area Rect) {
	in := e.info
	lines := expandTabs(in.Lines)
	w := uniseg.StringWidth(in.Title) + 4
	for _, l := range lines {
		w = max(w, uniseg.StringWidth(l)+2)
	}
	w = min(w, area.W, 100)
	lines, origin := wrapOrigin(lines, w-2)
	h := min(len(lines)+2, area.H)
	in.rows = max(h-2, 1)
	in.Top = min(in.Top, max(len(lines)-in.rows, 0))
	lines, origin = lines[in.Top:], origin[in.Top:]
	var r Rect
	if in.Center {
		w = max(w, min(area.W, 40))
		r = Rect{area.X + (area.W-w)/2, area.Y + (area.H-h)/2, w, h}
	} else {
		cx, cy := e.cursorScreen(g)
		y := cy + 1
		if y+h > area.Y+area.H {
			y = max(cy-h, area.Y)
		}
		r = Rect{min(cx, area.X+area.W-w), y, w, h}
	}
	e.drawInfoBox(g, r, lines, origin, in.Title, in.Style)
}

// wrapOrigin wraps lines to width, returning the rows and the line each
// comes from.
func wrapOrigin(lines []string, width int) ([]string, []int) {
	var rows []string
	var origin []int
	for i, l := range lines {
		for _, r := range WrapLines([]string{l}, width) {
			rows = append(rows, r)
			origin = append(origin, i)
		}
	}
	return rows, origin
}

// expandTabs replaces tabs with spaces to 4-column stops, so widths can
// be measured.
func expandTabs(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		if !strings.Contains(l, "\t") {
			out[i] = l
			continue
		}
		var b strings.Builder
		col := 0
		for _, r := range l {
			if r == '\t' {
				n := 4 - col%4
				b.WriteString(strings.Repeat(" ", n))
				col += n
				continue
			}
			b.WriteRune(r)
			col += uniseg.StringWidth(string(r))
		}
		out[i] = b.String()
	}
	return out
}

// WrapLines word-wraps lines to width display columns; words longer than
// the width are broken.
func WrapLines(lines []string, width int) []string {
	if width < 1 {
		return lines
	}
	var out []string
	for _, l := range lines {
		if uniseg.StringWidth(l) <= width {
			out = append(out, l)
			continue
		}
		indent := l[:len(l)-len(strings.TrimLeft(l, " "))]
		cur, curW := "", 0
		flush := func() {
			out = append(out, strings.TrimRight(cur, " "))
			cur, curW = indent, uniseg.StringWidth(indent)
		}
		cur, curW = "", 0
		for _, word := range strings.SplitAfter(l, " ") {
			ww := uniseg.StringWidth(word)
			if curW+ww > width && strings.TrimSpace(cur) != "" {
				flush()
			}
			for ww > width-curW && width-curW > 0 && uniseg.StringWidth(strings.TrimRight(word, " ")) > width-curW {
				// A word longer than a line: break it.
				head, rest := splitWidth(word, width-curW)
				cur += head
				flush()
				word, ww = rest, uniseg.StringWidth(rest)
			}
			cur += word
			curW += ww
		}
		if strings.TrimSpace(cur) != "" {
			out = append(out, strings.TrimRight(cur, " "))
		}
	}
	return out
}

// splitWidth splits s after at most w display columns.
func splitWidth(s string, w int) (string, string) {
	col, state := 0, -1
	rest := s
	for len(rest) > 0 {
		c, r, cw, st := uniseg.FirstGraphemeClusterInString(rest, state)
		if col+cw > w {
			break
		}
		col += cw
		rest, state = r, st
		_ = c
	}
	return s[:len(s)-len(rest)], rest
}

func (e *Editor) drawInfoBox(g *Grid, r Rect, lines []string, origin []int, title string, style func(int, string) []Span) {
	in := box(g, r, title, e.Theme.PopupBorder)
	for i := 0; i < in.H && i < len(lines); i++ {
		var spans []Span
		if style != nil {
			spans = style(origin[i], lines[i])
		}
		if spans == nil {
			drawTextLine(g, in.X, in.Y+i, in.W, lines[i], Style{})
			continue
		}
		x := in.X
		for _, sp := range spans {
			x = g.put(x, in.Y+i, in.X+in.W, sp.Text, sp.Style)
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// FilePreview reads lines around line (0-based) of t for a picker preview.
func FilePreview(t text.Text, line int64, context int) ([]string, int) {
	first := max(line-int64(context), 0)
	var lines []string
	for l := first; l <= line+int64(context); l++ {
		start, err := t.LineStart(l)
		if err != nil || !lineExists(t, l) {
			break
		}
		end := lineEnd(t, start)
		b, _ := t.Bytes(start, min(end-start, 512))
		lines = append(lines, string(b))
	}
	return lines, int(line - first)
}
