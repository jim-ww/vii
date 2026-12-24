// Package markdown renders markdown in place: on lines without a cursor,
// heading marks, list bullets, emphasis and code markers and link
// targets are concealed or drawn as symbols, fence and rule lines become
// lines, and pipe tables are aligned in boxes. The text itself is never
// changed; a line with a cursor shows as written.
package markdown

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/rivo/uniseg"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

// Config configures rendering.
type Config struct {
	// Languages rendered (package lang names).
	Languages []string
	// MaxSize is the largest file rendered.
	MaxSize int64
	// Key toggles rendering.
	Key string
}

// Defaults renders markdown files up to 4MB.
func Defaults() Config {
	return Config{Languages: []string{"markdown"}, MaxSize: 4 << 20, Key: "<Space>m"}
}

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

type fences struct {
	version uint64
	kinds   []uint8 // per line: fenceLine, insideFence or 0
	tables  map[int64]*table
}

// table is a pipe table; rows start with |.
const (
	fenceLine = 1 + iota
	insideFence
)

// kind returns a line's kind.
func (f *fences) kind(line int64) uint8 {
	if line < int64(len(f.kinds)) {
		return f.kinds[line]
	}
	return 0
}

type table struct {
	header, last int64  // the header line (the delimiter row follows) and the last row
	widths       []int  // shown width of each column's widest cell; measured when first drawn
	align        []byte // per column: 'l', 'r' or 'c', from the delimiter row
}

// Bundle installs this configuration.
func (cfg Config) Bundle() editor.Package {
	cache := map[*editor.Buffer]*fences{}
	lines := &lineCache{}
	off := false
	return editor.PackageFunc("markdown", func(e *editor.Editor) error {
		if cfg.Key != "" {
			toggle := &editor.Action{Name: "markdown-toggle", NoRepeat: true, Fn: func(c *editor.Context, _ int) { off = !off }}
			if err := e.Normal.Keys.Bind(cfg.Key, toggle); err != nil {
				return err
			}
		}
		e.Subscribe(func(c *editor.Context, ev editor.Event) {
			switch ev := ev.(type) {
			case editor.BufferClosed:
				delete(cache, ev.Buffer)
			case editor.BufferChanged:
				// Typing in prose can't change fences or tables: the scan
				// stays valid for the new version.
				if f := cache[ev.Buffer]; f != nil && f.version+1 == ev.Buffer.Version() && keepsStructure(ev) {
					f.version++
				}
			}
		})
		e.AddDecorator("markdown", func(c *editor.Context, w *editor.Window, vis editor.Range) []editor.Decoration {
			b := w.Buffer()
			l := b.Language()
			if off || l == nil || !contains(cfg.Languages, l.Name) || b.Text().Size() > cfg.MaxSize {
				return nil
			}
			f := cache[b]
			if f == nil || f.version != b.Version() {
				f = scanFences(b.Text(), b.Version())
				cache[b] = f
			}
			width := w.TextWidth()
			if width <= 0 {
				width = 60
			}
			return lines.render(c, b.Text(), vis, f, width)
		})
		return nil
	})
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// fence parses a fence line: up to three spaces, three or more backticks
// or tildes, and an optional language word.
func fence(s string) (marker, info string, ok bool) {
	t := strings.TrimLeft(s, " ")
	if len(s)-len(t) > 3 || len(t) < 3 || t[0] != '`' && t[0] != '~' {
		return "", "", false
	}
	n := 0
	for n < len(t) && t[n] == t[0] {
		n++
	}
	if n < 3 {
		return "", "", false
	}
	rest := strings.TrimLeft(t[n:], " \t")
	i := 0
	for i < len(rest) && (rest[i] == '_' || rest[i] == '+' || rest[i] == '-' || rest[i] >= '0' && rest[i] <= '9' || rest[i]|0x20 >= 'a' && rest[i]|0x20 <= 'z') {
		i++
	}
	return t[:n], rest[:i], true
}

// keepsStructure reports whether edits leave fences and tables as they
// were: no line breaks, backticks, tildes or pipes come or go, and the
// edited lines don't start with one.
func keepsStructure(ev editor.BufferChanged) bool {
	if len(ev.Edits) != 1 { // several cursors: just scan again
		return false
	}
	e := ev.Edits[0]
	if e.Del > 4096 || e.Ins > 4096 {
		return false
	}
	const special = "\n`~|"
	del, err1 := ev.Old.Bytes(e.Off, e.Del)
	ins, err2 := ev.New.Bytes(e.Off, e.Ins)
	if err1 != nil || err2 != nil || bytes.ContainsAny(del, special) || bytes.ContainsAny(ins, special) {
		return false
	}
	for _, t := range []text.Text{ev.Old, ev.New} {
		ls := editor.LineStart(t, min(e.Off, t.Size()))
		head, _ := t.Bytes(ls, min(t.Size()-ls, 256))
		if first := bytes.TrimLeft(head, " \t"); len(first) > 0 && bytes.IndexByte([]byte("`~|"), first[0]) >= 0 {
			return false
		}
	}
	return true
}

// scanFences finds fence lines and the lines between them.
func scanFences(t text.Text, version uint64) *fences {
	f := &fences{version: version, tables: map[int64]*table{}}
	src, err := t.Bytes(0, t.Size())
	if err != nil {
		return f
	}
	var open string
	line := int64(0)
	var tb *table
	var prev string
	for l := range strings.Lines(string(src)) {
		if open == "" {
			row := strings.TrimRight(l, "\r\n")
			switch {
			case tb != nil && isRow(row):
				f.tables[line], tb.last = tb, line
			case isRow(prev) && isDelim(row):
				tb = &table{header: line - 1, last: line}
				f.tables[line-1], f.tables[line] = tb, tb
			default:
				tb = nil
			}
			prev = row
		} else {
			prev, tb = "", nil
		}
		marker, _, isFence := fence(l)
		if !isFence {
			if open != "" {
				f.kinds = append(f.kinds, insideFence)
			} else {
				f.kinds = append(f.kinds, 0)
			}
			line++
			continue
		}
		if open == "" || marker[0] == open[0] && len(marker) >= len(open) {
			f.kinds = append(f.kinds, fenceLine)
			if open == "" {
				open = marker
			} else {
				open = ""
			}
		} else if open != "" {
			f.kinds = append(f.kinds, insideFence)
		} else {
			f.kinds = append(f.kinds, 0)
		}
		line++
	}
	return f
}

// isDelim reports whether s is a table's delimiter row: pipes, dashes,
// colons and blanks, starting with a pipe.
func isDelim(s string) bool {
	return isRow(s) && strings.Contains(s, "-") && strings.Trim(s, "|-: \t") == ""
}

func isRow(s string) bool { return strings.HasPrefix(strings.TrimLeft(s, " "), "|") }

// cells returns the byte ranges of a row's cell contents, trimmed, and
// whether the row ends with a pipe. Escaped pipes don't separate.
func cells(s string) (rs [][2]int, closed bool) {
	start := strings.IndexByte(s, '|') + 1
	for i := start; i <= len(s); i++ {
		if i < len(s) && s[i] == '\\' {
			i++
			continue
		}
		if i == len(s) || s[i] == '|' {
			a, b := start, i
			for a < b && s[a] == ' ' {
				a++
			}
			for b > a && s[b-1] == ' ' {
				b--
			}
			if i == len(s) {
				if a < b {
					rs = append(rs, [2]int{a, b})
				}
				return rs, false
			}
			rs = append(rs, [2]int{a, b})
			start = i + 1
			if strings.TrimSpace(s[start:]) == "" {
				return rs, true
			}
		}
	}
	return rs, false
}

// shown returns how s looks with its inline markup rendered.
func shown(s string) string {
	type cut struct {
		a, b int
		text string
	}
	if !strings.ContainsAny(s, "`*_~[") {
		return s
	}
	var cuts []cut
	inline(s, 0, 0, func(string) editor.Style { return editor.Style{} },
		func(a, b int64, t string, _ editor.Style) { cuts = append(cuts, cut{int(a), int(b), t}) },
		func(int64, int64, editor.Style) {})
	if len(cuts) == 0 {
		return s
	}
	slices.SortFunc(cuts, func(x, y cut) int { return x.a - y.a })
	var out strings.Builder
	at := 0
	for _, c := range cuts {
		if c.a < at {
			continue
		}
		out.WriteString(s[at:c.a])
		out.WriteString(c.text)
		at = c.b
	}
	out.WriteString(s[at:])
	return out.String()
}

// widthCache remembers shown widths of table cells, which are measured
// again after every edit.
var widthCache struct {
	sync.Mutex
	m map[string]int
}

// shownWidth returns the width of s with its inline markup rendered.
func shownWidth(s string) int {
	widthCache.Lock()
	defer widthCache.Unlock()
	if w, ok := widthCache.m[s]; ok {
		return w
	}
	if widthCache.m == nil || len(widthCache.m) > 16384 {
		widthCache.m = map[string]int{}
	}
	w := uniseg.StringWidth(shown(s))
	widthCache.m[s] = w
	return w
}

// measure finds the column widths, once.
func (tb *table) measure(t text.Text) {
	if tb.widths != nil {
		return
	}
	tb.widths = []int{}
	for line := tb.header; line <= tb.last; line++ {
		ls, err := t.LineStart(line)
		if err != nil {
			return
		}
		b, _ := t.Bytes(ls, min(editor.LineEnd(t, ls)-ls, 4096))
		tb.measureRow(string(b))
	}
}

func (tb *table) measureRow(row string) {
	if isDelim(row) {
		rs, _ := cells(row)
		for _, r := range rs {
			c := row[r[0]:r[1]]
			switch {
			case strings.HasPrefix(c, ":") && strings.HasSuffix(c, ":") && len(c) > 1:
				tb.align = append(tb.align, 'c')
			case strings.HasSuffix(c, ":"):
				tb.align = append(tb.align, 'r')
			default:
				tb.align = append(tb.align, 'l')
			}
		}
		return
	}
	rs, _ := cells(row)
	for i, r := range rs {
		w := shownWidth((row[r[0]:r[1]]))
		if i < len(tb.widths) {
			tb.widths[i] = max(tb.widths[i], w)
		} else {
			tb.widths = append(tb.widths, w)
		}
	}
}

// fit shrinks column widths so a row of them, with its borders, takes at
// most avail columns: the widest columns are cut to a common width, and
// none goes below a few columns.
func fit(widths []int, avail int) []int {
	const least = 3
	avail -= 3*len(widths) + 1 // "│ " before each cell, " " after, and the last "│"
	sum := 0
	for _, w := range widths {
		sum += w
	}
	if sum <= avail {
		return widths
	}
	// The largest cap c with sum(min(w, c)) <= avail.
	lo, hi := least, slices.Max(widths)
	for lo < hi {
		c := (lo + hi + 1) / 2
		n := 0
		for _, w := range widths {
			n += min(w, c)
		}
		if n <= avail {
			lo = c
		} else {
			hi = c - 1
		}
	}
	out := make([]int, len(widths))
	used := 0
	for i, w := range widths {
		out[i] = max(min(w, lo), min(w, least))
		used += out[i]
	}
	// Hand what's left to the cut columns, left to right.
	for i, w := range widths {
		if used >= avail {
			break
		}
		if w > out[i] {
			out[i]++
			used++
		}
	}
	return out
}

// truncate cuts s to width w, ending it with an ellipsis.
func truncate(s string, w int) string {
	var out strings.Builder
	at := 0
	g := uniseg.NewGraphemes(s)
	for g.Next() {
		cw := g.Width()
		if at+cw > w-1 {
			break
		}
		out.WriteString(g.Str())
		at += cw
	}
	return strings.TrimRight(out.String(), " ") + "…"
}

// renderRow draws a table row's pipes as box lines and pads its cells
// to the column widths; cells wider than theirs are cut.
func renderRow(s string, ls, le int64, header bool, tb *table, widths []int, style func(string) editor.Style,
	conceal func(int64, int64, string, editor.Style), high func(int64, int64, editor.Style)) {
	border := style("comment")
	if isDelim(s) {
		var out strings.Builder
		out.WriteString(s[:strings.IndexByte(s, '|')])
		for i, w := range widths {
			if i == 0 {
				out.WriteString("├")
			} else {
				out.WriteString("┼")
			}
			out.WriteString(strings.Repeat("─", w+2))
		}
		out.WriteString("┤")
		conceal(ls, le, out.String(), border)
		return
	}
	rs, closed := cells(s)
	if len(rs) == 0 {
		return
	}
	at := func(i int) int64 { return ls + int64(i) }
	// cut returns cell i cut to its column, if it doesn't fit.
	cut := func(i int) (string, bool) {
		c := s[rs[i][0]:rs[i][1]]
		if i < len(widths) && shownWidth(c) > widths[i] {
			return truncate(shown(c), widths[i]), true
		}
		return "", false
	}
	// cellW is the width cell i takes.
	cellW := func(i int) int {
		if c, ok := cut(i); ok {
			return uniseg.StringWidth(c)
		}
		return shownWidth(s[rs[i][0]:rs[i][1]])
	}
	// Each conceal covers a pipe with the blanks around it.
	// left is the padding a cell gets before its text (right and centered
	// columns), drawn by the conceal before it.
	left := func(i int) string {
		if i >= len(widths) || i >= len(tb.align) || tb.align[i] == 'l' {
			return ""
		}
		free := max(widths[i]-cellW(i), 0)
		if tb.align[i] == 'c' {
			free /= 2
		}
		return strings.Repeat(" ", free)
	}
	conceal(at(strings.IndexByte(s, '|')), at(rs[0][0]), "│ "+left(0), border)
	for i, r := range rs {
		var st editor.Style
		if header {
			st.Bold = true
		}
		if c, ok := cut(i); ok {
			conceal(at(r[0]), at(r[1]), c, st)
		} else {
			if header {
				high(at(r[0]), at(r[1]), st)
			}
			inline(s[:r[1]], r[0], ls, style, conceal, high)
		}
		if i == len(rs)-1 && !closed {
			return
		}
		pad := " "
		if i < len(widths) {
			pad = strings.Repeat(" ", max(widths[i]-cellW(i)-len(left(i)), 0)+1)
		}
		if i == len(rs)-1 {
			conceal(at(r[1]), le, pad+"│", border)
			return
		}
		conceal(at(r[1]), at(rs[i+1][0]), pad+"│ "+left(i+1), border)
	}
}

var (
	headingRe = regexp.MustCompile(`^(#{1,6})\s+`)
	ruleRe    = regexp.MustCompile(`^\s{0,3}([-*_])(\s*[-*_]){2,}\s*$`)
	bulletRe  = regexp.MustCompile(`^(\s*)([-*+])\s+(\[[ xX]\]\s+)?`)
	quoteRe   = regexp.MustCompile(`^\s{0,3}>\s?`)
	codeRe    = regexp.MustCompile("(`+)([^`]|[^`].*?[^`])(`+)")
	linkRe    = regexp.MustCompile(`(!?)\[([^\]]*)\]\(([^)]*)\)`)
	strongRe  = regexp.MustCompile(`(\*\*|__)([^*_\s](?:.*?[^*_\s])?)(\*\*|__)`)
	emRe      = regexp.MustCompile(`(^|[^\w*])(\*|_)([^*_\s](?:.*?[^*_\s])?)(\*|_)($|[^\w*])`)
	strikeRe  = regexp.MustCompile(`(~~)([^~\s](?:.*?[^~\s])?)(~~)`)
)

var headingTokens = []string{"heading", "keyword", "builtin", "type", "number", "tag"}

// lineCache keeps each line's decorations (relative to the line start)
// by the line's text and what else they depend on, so a frame or an edit
// elsewhere doesn't run the regexps again.
type lineCache struct {
	m     map[string][]editor.Decoration
	theme [3]editor.Style // styles the entries were made with
}

func (lc *lineCache) render(c *editor.Context, t text.Text, vis editor.Range, f *fences, width int) []editor.Decoration {
	th := &c.Editor().Theme
	style := func(tok string) editor.Style { return th.Syntax[tok] }
	if theme := [3]editor.Style{style("comment"), style("keyword"), style("heading")}; lc.m == nil || len(lc.m) > 8192 || theme != lc.theme {
		lc.m, lc.theme = map[string][]editor.Decoration{}, theme
	}
	var ds []editor.Decoration
	first, _ := t.LineOf(vis.Start)
	last, _ := t.LineOf(min(vis.End, t.Size()))
	var key strings.Builder
	for line := first; line <= last; line++ {
		ls, err := t.LineStart(line)
		if err != nil {
			break
		}
		le := editor.LineEnd(t, ls)
		if le-ls > 4096 || f.kind(line) == insideFence {
			continue
		}
		b, _ := t.Bytes(ls, le-ls)
		s := string(b)
		tb := f.tables[line]
		var widths []int
		if tb != nil && isRow(s) {
			tb.measure(t)
			indent := uniseg.StringWidth(s[:strings.IndexByte(s, '|')])
			widths = fit(tb.widths, width-indent)
		} else {
			tb = nil
		}
		key.Reset()
		fmt.Fprintf(&key, "%d %d %v", f.kind(line), width, tb != nil && line == tb.header)
		if tb != nil {
			fmt.Fprintf(&key, " %v %s", widths, tb.align)
		}
		key.WriteByte(0)
		key.WriteString(s)
		decs, ok := lc.m[key.String()]
		if !ok {
			decs = renderLine(s, f.kind(line), tb, widths, tb != nil && line == tb.header, width, style)
			lc.m[key.String()] = decs
		}
		for _, d := range decs {
			d.Range.Start += ls
			d.Range.End += ls
			ds = append(ds, d)
		}
	}
	return ds
}

// renderLine returns the decorations of one line, at offsets within it.
func renderLine(s string, kind uint8, tb *table, widths []int, header bool, width int, style func(string) editor.Style) []editor.Decoration {
	var ds []editor.Decoration
	conceal := func(start, end int64, s string, st editor.Style) {
		ds = append(ds, editor.Decoration{Kind: editor.Conceal, Range: editor.Range{Start: start, End: end}, Text: s, Style: st, Priority: 50})
	}
	high := func(start, end int64, st editor.Style) {
		if end > start {
			ds = append(ds, editor.Decoration{Kind: editor.Highlight, Range: editor.Range{Start: start, End: end}, Style: st, Priority: 5})
		}
	}
	ls, le := int64(0), int64(len(s))
	switch {
	case kind == fenceLine:
		_, info, _ := fence(s)
		label := "──"
		if info != "" {
			label += " " + info + " "
		}
		fill := max(width-1-utf8.RuneCountInString(label), 0)
		conceal(ls, le, label+strings.Repeat("─", fill), style("comment"))
		return ds
	case tb != nil:
		renderRow(s, ls, le, header, tb, widths, style, conceal, high)
		return ds
	case ruleRe.MatchString(s):
		conceal(ls, le, strings.Repeat("─", max(width-1, 1)), style("comment"))
		return ds
	}
	body := 0 // where inline content starts
	if m := headingRe.FindStringSubmatchIndex(s); m != nil {
		level := m[3] - m[2]
		conceal(ls, ls+int64(m[1]), "▎"+strings.Repeat(" ", level-1), style(headingTokens[level-1]))
		st := style(headingTokens[level-1])
		st.Bold = true
		high(ls+int64(m[1]), le, st)
		body = m[1]
	} else if m := bulletRe.FindStringSubmatchIndex(s); m != nil {
		depth := (m[3] - m[2]) / 2
		sym := []string{"•", "◦", "▪"}[depth%3]
		conceal(ls+int64(m[4]), ls+int64(m[5]), sym, style("keyword"))
		if m[6] >= 0 {
			box := "☐ "
			if strings.ContainsAny(s[m[6]:m[7]], "xX") {
				box = "☑ "
			}
			conceal(ls+int64(m[6]), ls+int64(m[7]), box, style("keyword"))
		}
		body = m[1]
	} else if m := quoteRe.FindStringIndex(s); m != nil {
		conceal(ls+int64(m[0]), ls+int64(m[1]), "▎ ", style("comment"))
		high(ls+int64(m[1]), le, editor.Style{Italic: true})
		body = m[1]
	}
	inline(s, body, ls, style, conceal, high)
	return ds
}

// inline renders code spans, links, emphasis and strikethrough in s
// from byte from on; nothing inside a code span is touched.
func inline(s string, from int, base int64, style func(string) editor.Style,
	conceal func(int64, int64, string, editor.Style), high func(int64, int64, editor.Style)) {
	if !strings.ContainsAny(s[from:], "`*_~[") {
		return // no markup: skip the regexps
	}
	used := make([]bool, len(s)+1)
	free := func(a, b int) bool {
		for i := a; i < b; i++ {
			if used[i] {
				return false
			}
		}
		return true
	}
	take := func(a, b int) {
		for i := a; i < b; i++ {
			used[i] = true
		}
	}
	at := func(i int) int64 { return base + int64(i) }
	for _, m := range codeRe.FindAllStringSubmatchIndex(s[from:], -1) {
		for i := range m {
			m[i] += from
		}
		if m[3]-m[2] != m[7]-m[6] { // unbalanced backticks
			continue
		}
		conceal(at(m[2]), at(m[3]), "", editor.Style{})
		conceal(at(m[6]), at(m[7]), "", editor.Style{})
		high(at(m[4]), at(m[5]), style("code"))
		take(m[0], m[1])
	}
	for _, m := range linkRe.FindAllStringSubmatchIndex(s[from:], -1) {
		for i := range m {
			m[i] += from
		}
		if !free(m[0], m[1]) {
			continue
		}
		if m[3] > m[2] { // image
			conceal(at(m[0]), at(m[4]), "▣ ", style("comment"))
		} else {
			conceal(at(m[0]), at(m[4]), "", editor.Style{})
		}
		conceal(at(m[5]), at(m[1]), "", editor.Style{})
		high(at(m[4]), at(m[5]), style("link"))
		take(m[0], m[1])
	}
	pair := func(re *regexp.Regexp, open, inner, close int, st editor.Style) {
		for _, m := range re.FindAllStringSubmatchIndex(s[from:], -1) {
			for i := range m {
				if m[i] >= 0 {
					m[i] += from
				}
			}
			if !free(m[2*open], m[2*close+1]) || s[m[2*open]:m[2*open+1]] != s[m[2*close]:m[2*close+1]] {
				continue
			}
			conceal(at(m[2*open]), at(m[2*open+1]), "", editor.Style{})
			conceal(at(m[2*close]), at(m[2*close+1]), "", editor.Style{})
			high(at(m[2*inner]), at(m[2*inner+1]), st)
			take(m[2*open], m[2*close+1])
		}
	}
	pair(strongRe, 1, 2, 3, editor.Style{Bold: true})
	pair(strikeRe, 1, 2, 3, editor.Style{Dim: true})
	pair(emRe, 2, 3, 4, editor.Style{Italic: true})
}
