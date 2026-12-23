// Package markdown renders markdown in place: on lines without a cursor,
// heading marks, list bullets, emphasis and code markers and link
// targets are concealed or drawn as symbols, fence and rule lines become
// lines, and pipe tables are aligned in boxes. The text itself is never
// changed; a line with a cursor shows as written.
package markdown

import (
	"regexp"
	"slices"
	"strings"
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
	off := false
	return editor.PackageFunc("markdown", func(e *editor.Editor) error {
		if cfg.Key != "" {
			toggle := &editor.Action{Name: "markdown-toggle", NoRepeat: true, Fn: func(c *editor.Context, _ int) { off = !off }}
			if err := e.Normal.Keys.Bind(cfg.Key, toggle); err != nil {
				return err
			}
		}
		e.Subscribe(func(c *editor.Context, ev editor.Event) {
			if closed, ok := ev.(editor.BufferClosed); ok {
				delete(cache, closed.Buffer)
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
			return render(c, b.Text(), vis, f, width)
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
		w := uniseg.StringWidth(shown(row[r[0]:r[1]]))
		if i < len(tb.widths) {
			tb.widths[i] = max(tb.widths[i], w)
		} else {
			tb.widths = append(tb.widths, w)
		}
	}
}

// renderRow draws a table row's pipes as box lines and pads its cells
// to the column widths.
func renderRow(s string, ls, le int64, line int64, tb *table, style func(string) editor.Style,
	conceal func(int64, int64, string, editor.Style), high func(int64, int64, editor.Style)) {
	border := style("comment")
	if isDelim(s) {
		var out strings.Builder
		out.WriteString(s[:strings.IndexByte(s, '|')])
		for i, w := range tb.widths {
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
	// Each conceal covers a pipe with the blanks around it.
	// left is the padding a cell gets before its text (right and centered
	// columns), drawn by the conceal before it.
	left := func(i int) string {
		if i >= len(tb.widths) || i >= len(tb.align) || tb.align[i] == 'l' {
			return ""
		}
		free := max(tb.widths[i]-uniseg.StringWidth(shown(s[rs[i][0]:rs[i][1]])), 0)
		if tb.align[i] == 'c' {
			free /= 2
		}
		return strings.Repeat(" ", free)
	}
	conceal(at(strings.IndexByte(s, '|')), at(rs[0][0]), "│ "+left(0), border)
	for i, r := range rs {
		if line == tb.header {
			high(at(r[0]), at(r[1]), editor.Style{Bold: true})
		}
		inline(s[:r[1]], r[0], ls, style, conceal, high)
		if i == len(rs)-1 && !closed {
			return
		}
		pad := " "
		if i < len(tb.widths) {
			pad = strings.Repeat(" ", max(tb.widths[i]-uniseg.StringWidth(shown(s[r[0]:r[1]]))-len(left(i)), 0)+1)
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

func render(c *editor.Context, t text.Text, vis editor.Range, f *fences, width int) []editor.Decoration {
	th := &c.Editor().Theme
	style := func(tok string) editor.Style { return th.Syntax[tok] }
	var ds []editor.Decoration
	conceal := func(start, end int64, s string, st editor.Style) {
		ds = append(ds, editor.Decoration{Kind: editor.Conceal, Range: editor.Range{Start: start, End: end}, Text: s, Style: st, Priority: 50})
	}
	high := func(start, end int64, st editor.Style) {
		if end > start {
			ds = append(ds, editor.Decoration{Kind: editor.Highlight, Range: editor.Range{Start: start, End: end}, Style: st, Priority: 5})
		}
	}
	first, _ := t.LineOf(vis.Start)
	last, _ := t.LineOf(min(vis.End, t.Size()))
	for line := first; line <= last; line++ {
		ls, err := t.LineStart(line)
		if err != nil {
			break
		}
		le := editor.LineEnd(t, ls)
		if le-ls > 4096 {
			continue
		}
		b, _ := t.Bytes(ls, le-ls)
		s := string(b)
		switch {
		case f.kind(line) == fenceLine:
			_, info, _ := fence(s)
			label := "──"
			if info != "" {
				label += " " + info + " "
			}
			fill := max(width-1-utf8.RuneCountInString(label), 0)
			conceal(ls, le, label+strings.Repeat("─", fill), style("comment"))
			continue
		case f.kind(line) == insideFence:
			continue
		case f.tables[line] != nil && isRow(s):
			f.tables[line].measure(t)
			renderRow(s, ls, le, line, f.tables[line], style, conceal, high)
			continue
		case ruleRe.MatchString(s):
			conceal(ls, le, strings.Repeat("─", max(width-1, 1)), style("comment"))
			continue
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
	}
	return ds
}

// inline renders code spans, links, emphasis and strikethrough in s
// from byte from on; nothing inside a code span is touched.
func inline(s string, from int, base int64, style func(string) editor.Style,
	conceal func(int64, int64, string, editor.Style), high func(int64, int64, editor.Style)) {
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
