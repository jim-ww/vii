package editor

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"regexp/syntax"
	"unicode"
	"unicode/utf8"

	"github.com/jim-ww/vii/text"
)

// Regex search over a text. Patterns are Go RE2 syntax, compiled in
// multi-line mode so ^ and $ match at line boundaries. The text is
// searched in windows of whole lines; a match longer than the overlap
// between windows can be missed at a window boundary.

const (
	searchWindow    = 1 << 20
	minSearchWindow = 16 << 10
	searchOverlap   = 4 << 10
)

// pattern is a compiled search pattern. When every match starts with a
// literal (optionally right after a line start) and no match can span
// lines, candidates are found with bytes.Index at memory speed and the
// regex only checks their lines.
type pattern struct {
	re   *regexp.Regexp
	lit  []byte // every match starts with lit; nil if unknown
	fold bool   // lit is matched ignoring ASCII case
	bol  bool   // every match starts at a line start
	// inLine: no match can span lines, so a line can be tested alone.
	inLine bool
}

// compilePattern compiles a search pattern in multi-line mode.
// compileSearch compiles a search pattern (/, ?, n, :s) with the
// editor's case settings.
// SearchRegexp compiles a pattern as / does: the last search pattern if
// p is empty, ignoring case as IgnoreCase and SmartCase say.
func (e *Editor) SearchRegexp(p string) (*regexp.Regexp, error) {
	if p == "" {
		p = e.lastPattern
	}
	if p == "" {
		return nil, fmt.Errorf("no previous pattern")
	}
	if e.IgnoreCase && !(e.SmartCase && hasUpper(p)) {
		p = "(?i)" + p
	}
	return regexp.Compile(p)
}

func (e *Editor) compileSearch(p string) (*pattern, error) {
	if e.IgnoreCase && !(e.SmartCase && hasUpper(p)) {
		p = "(?i)" + p
	}
	if c := e.searchCache; c != nil && c.src == p {
		return c.pt, c.err
	}
	pt, err := compilePattern(p)
	e.searchCache = &compiledSearch{p, pt, err}
	return pt, err
}

// compiledSearch caches the last compiled search pattern: the search
// highlight asks for it every frame.
type compiledSearch struct {
	src string
	pt  *pattern
	err error
}

func compilePattern(p string) (*pattern, error) {
	re, err := regexp.Compile("(?m)" + p)
	if err != nil {
		return nil, err
	}
	pt := &pattern{re: re}
	if ast, err := syntax.Parse(p, syntax.Perl&^syntax.OneLine); err == nil {
		ast = ast.Simplify()
		if !matchesNewline(ast) {
			pt.inLine = true
			pt.lit, pt.fold, pt.bol = literalStart(ast)
		}
	}
	return pt, nil
}

// literalStart returns the literal every match of re starts with, and
// whether matches start at line starts.
func literalStart(re *syntax.Regexp) ([]byte, bool, bool) {
	subs := []*syntax.Regexp{re}
	if re.Op == syntax.OpConcat {
		subs = re.Sub
	}
	bol := false
	if len(subs) > 0 && subs[0].Op == syntax.OpBeginLine {
		bol, subs = true, subs[1:]
	}
	if len(subs) == 0 || subs[0].Op != syntax.OpLiteral {
		return nil, false, bol
	}
	lit := string(subs[0].Rune)
	fold := subs[0].Flags&syntax.FoldCase != 0
	if fold {
		// Case folding beyond ASCII (k and the Kelvin sign) is left to the
		// regex.
		for i := 0; i < len(lit); i++ {
			if lit[i] >= utf8.RuneSelf || lit[i] == 'k' || lit[i] == 'K' || lit[i] == 's' || lit[i] == 'S' {
				return nil, false, bol
			}
		}
	}
	return []byte(lit), fold, bol
}

// matchesNewline reports whether re can match text containing a newline.
func matchesNewline(re *syntax.Regexp) bool {
	switch re.Op {
	case syntax.OpLiteral:
		for _, r := range re.Rune {
			if r == '\n' {
				return true
			}
		}
	case syntax.OpCharClass:
		for i := 0; i+1 < len(re.Rune); i += 2 {
			if re.Rune[i] <= '\n' && '\n' <= re.Rune[i+1] {
				return true
			}
		}
	case syntax.OpAnyChar:
		return true
	}
	for _, s := range re.Sub {
		if matchesNewline(s) {
			return true
		}
	}
	return false
}

// window reads the whole lines starting at the line containing from, up
// to about size bytes and not much past limit, into buf, and returns them
// with their start offset.
func window(t text.Text, from, size, limit int64, buf []byte) ([]byte, int64, error) {
	start := lineStart(t, from)
	end := min(start+size, limit+searchOverlap, t.Size())
	if end < t.Size() {
		end = lineEnd(t, end)
		if end < t.Size() {
			end = nextCluster(t, end)
		}
	}
	if n := int(end - start); cap(buf) < n {
		buf = make([]byte, n)
	}
	b := buf[:end-start]
	_, err := t.ReadAt(b, start)
	if err == io.EOF {
		err = nil
	}
	return b, start, err
}

// matches returns the matches in b (whole lines), in order.
func (p *pattern) matches(b []byte) [][]int {
	if p.lit == nil {
		return p.re.FindAllIndex(b, -1)
	}
	var out [][]int
	for i := 0; i < len(b); {
		var j int
		if p.fold {
			j = indexFold(b[i:], p.lit)
		} else {
			j = bytes.Index(b[i:], p.lit)
		}
		if j < 0 {
			break
		}
		c := i + j
		ls := bytes.LastIndexByte(b[:c], '\n') + 1
		if p.bol && ls != c {
			i = c + 1
			continue
		}
		le := len(b)
		if k := bytes.IndexByte(b[c:], '\n'); k >= 0 {
			le = c + k
		}
		// Check the candidate's line; matches can't span lines.
		next := le + 1
		for _, m := range p.re.FindAllIndex(b[ls:le], -1) {
			if ls+m[0] >= c {
				out = append(out, []int{ls + m[0], ls + m[1]})
			}
		}
		i = next
	}
	return out
}

// eachMatch calls fn with every match starting in [from, to), in order,
// until fn returns false.
func eachMatch(t text.Text, re *pattern, from, to int64, fn func(Range) bool) error {
	last := int64(-1) // end of the last reported match; matches don't overlap
	var buf []byte
	// Windows start small, so finding a near match or the matches on
	// screen reads little, and grow for long searches.
	size := int64(minSearchWindow)
	for pos := from; pos < to; {
		b, start, err := window(t, pos, size, to, buf)
		buf = b
		size = min(size*4, searchWindow)
		if err != nil {
			return err
		}
		end := start + int64(len(b))
		// Matches starting in the overlap are left to the next window,
		// which sees more of the text after them.
		limit := end
		if end < t.Size() {
			limit = max(end-searchOverlap, pos+1)
		}
		for _, m := range re.matches(b) {
			r := Range{start + int64(m[0]), start + int64(m[1])}
			if r.Start < pos || r.Start < last {
				continue
			}
			if r.Start >= to || r.Start >= limit {
				break
			}
			if !fn(r) {
				return nil
			}
			last = max(r.End, r.Start+1)
		}
		pos = limit
	}
	return nil
}

// searchFunc returns searchForward or searchBackward.
func searchFunc(forward bool) func(text.Text, *pattern, int64) (Range, bool, bool, error) {
	if forward {
		return searchForward
	}
	return searchBackward
}

// searchForward returns the first match starting after from, wrapping
// around to the start of the text.
func searchForward(t text.Text, re *pattern, from int64) (Range, bool, bool, error) {
	var found Range
	ok := false
	first := func(r Range) bool { found, ok = r, true; return false }
	if err := eachMatch(t, re, from+1, t.Size(), first); err != nil || ok {
		return found, ok, false, err
	}
	err := eachMatch(t, re, 0, min(from+1, t.Size()), first)
	return found, ok, ok, err
}

// searchBackward returns the last match starting before from, wrapping
// around to the end of the text.
func searchBackward(t text.Text, re *pattern, from int64) (Range, bool, bool, error) {
	var found Range
	ok := false
	last := func(r Range) bool { found, ok = r, true; return true }
	if err := eachMatch(t, re, 0, from, last); err != nil || ok {
		return found, ok, false, err
	}
	err := eachMatch(t, re, from, t.Size(), last)
	return found, ok, ok, err
}

// expandReplacement builds a :s replacement: & is the whole match, \1–\9
// groups, \n a newline, \& and \\ literal characters; \u and \l change
// the case of the next character, \U and \L of what follows until \E or
// \e (vim's).
func expandReplacement(tmpl string, src []byte, m []int) []byte {
	var out bytes.Buffer
	var once, mode byte // 'u' or 'l'; 'U' or 'L'
	write := func(b []byte) {
		if once == 0 && mode == 0 {
			out.Write(b)
			return
		}
		for len(b) > 0 {
			r, n := utf8.DecodeRune(b)
			switch {
			case r == utf8.RuneError && n <= 1:
			case once == 'u' || once == 0 && mode == 'U':
				r = unicode.ToUpper(r)
			case once == 'l' || once == 0 && mode == 'L':
				r = unicode.ToLower(r)
			}
			if r == utf8.RuneError && n <= 1 {
				out.Write(b[:n])
			} else {
				out.WriteRune(r)
			}
			once = 0
			b = b[n:]
		}
	}
	group := func(i int) {
		if 2*i+1 < len(m) && m[2*i] >= 0 {
			write(src[m[2*i]:m[2*i+1]])
		}
	}
	for i := 0; i < len(tmpl); i++ {
		c := tmpl[i]
		switch {
		case c == '&':
			group(0)
		case c == '\\' && i+1 < len(tmpl):
			i++
			switch d := tmpl[i]; {
			case '0' <= d && d <= '9':
				group(int(d - '0'))
			case d == 'n':
				write([]byte{'\n'})
			case d == 't':
				write([]byte{'\t'})
			case d == 'u' || d == 'l':
				once = d
			case d == 'U' || d == 'L':
				mode, once = d, 0
			case d == 'E' || d == 'e':
				mode, once = 0, 0
			default:
				write([]byte{d})
			}
		default:
			_, n := utf8.DecodeRuneInString(tmpl[i:])
			write([]byte(tmpl[i : i+n]))
			i += n - 1
		}
	}
	return out.Bytes()
}

// indexFold is bytes.Index ignoring ASCII case, for an ASCII lit. The
// next positions of the first byte's two cases are tracked separately,
// so each byte is scanned once per case.
func indexFold(b, lit []byte) int {
	if len(lit) == 0 {
		return 0
	}
	lo, up := lower(lit[0]), upper(lit[0])
	next := func(c byte, from int) int {
		if k := bytes.IndexByte(b[from:], c); k >= 0 {
			return from + k
		}
		return len(b)
	}
	nl := next(lo, 0)
	nu := nl
	if up != lo {
		nu = next(up, 0)
	}
	for {
		c := min(nl, nu)
		if c+len(lit) > len(b) {
			return -1
		}
		if bytes.EqualFold(b[c:c+len(lit)], lit) {
			return c
		}
		if nl == c {
			nl = next(lo, c+1)
		}
		if nu == c {
			nu = nl
			if up != lo {
				nu = next(up, c+1)
			}
		}
	}
}

func lower(c byte) byte {
	if 'A' <= c && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}

func upper(c byte) byte {
	if 'a' <= c && c <= 'z' {
		return c - ('a' - 'A')
	}
	return c
}
