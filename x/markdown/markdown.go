// Package markdown renders markdown in place: on lines without a cursor,
// heading marks, list bullets, emphasis and code markers and link
// targets are concealed or drawn as symbols, and fence and rule lines
// become lines. The text itself is never changed; a line with a cursor
// shows as written.
package markdown

import (
	"regexp"
	"strings"
	"unicode/utf8"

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
	lines   map[int64]bool // fence lines
	inside  map[int64]bool // lines inside fenced code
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

var fenceRe = regexp.MustCompile("^\\s{0,3}(```+|~~~+)\\s*([\\w+-]*)")

// scanFences finds fence lines and the lines between them.
func scanFences(t text.Text, version uint64) *fences {
	f := &fences{version: version, lines: map[int64]bool{}, inside: map[int64]bool{}}
	src, err := t.Bytes(0, t.Size())
	if err != nil {
		return f
	}
	var open string
	line := int64(0)
	for l := range strings.Lines(string(src)) {
		if m := fenceRe.FindStringSubmatch(l); m != nil && (open == "" || strings.HasPrefix(m[1], open[:1]) && len(m[1]) >= len(open)) {
			f.lines[line] = true
			if open == "" {
				open = m[1]
			} else {
				open = ""
			}
		} else if open != "" {
			f.inside[line] = true
		}
		line++
	}
	return f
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
		case f.lines[line]:
			m := fenceRe.FindStringSubmatch(s)
			label := "──"
			if len(m) > 2 && m[2] != "" {
				label += " " + m[2] + " "
			}
			fill := max(width-1-utf8.RuneCountInString(label), 0)
			conceal(ls, le, label+strings.Repeat("─", fill), style("comment"))
			continue
		case f.inside[line]:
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
