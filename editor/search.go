package editor

import (
	"bytes"
	"io"
	"regexp"
	"regexp/syntax"

	"github.com/jim-ww/vii/text"
)

// Regex search over a text. Patterns are Go RE2 syntax, compiled in
// multi-line mode so ^ and $ match at line boundaries. The text is
// searched in windows of whole lines; a match longer than the overlap
// between windows can be missed at a window boundary.

const (
	searchWindow  = 1 << 20
	searchOverlap = 4 << 10
)

// pattern is a compiled search pattern. When every match starts with a
// literal (optionally right after a line start) and no match can span
// lines, candidates are found with bytes.Index at memory speed and the
// regex only checks their lines.
type pattern struct {
	re  *regexp.Regexp
	lit []byte // every match starts with lit; nil if unknown
	bol bool   // every match starts at a line start
}

// compilePattern compiles a search pattern in multi-line mode.
// compileSearch compiles a search pattern (/, ?, n, :s) with the
// editor's case settings.
func (e *Editor) compileSearch(p string) (*pattern, error) {
	if e.IgnoreCase && !(e.SmartCase && hasUpper(p)) {
		p = "(?i)" + p
	}
	return compilePattern(p)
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
			pt.lit, pt.bol = literalStart(ast)
		}
	}
	return pt, nil
}

// literalStart returns the literal every match of re starts with, and
// whether matches start at line starts.
func literalStart(re *syntax.Regexp) ([]byte, bool) {
	subs := []*syntax.Regexp{re}
	if re.Op == syntax.OpConcat {
		subs = re.Sub
	}
	bol := false
	if len(subs) > 0 && subs[0].Op == syntax.OpBeginLine {
		bol, subs = true, subs[1:]
	}
	if len(subs) == 0 || subs[0].Op != syntax.OpLiteral || subs[0].Flags&syntax.FoldCase != 0 {
		return nil, bol
	}
	return []byte(string(subs[0].Rune)), bol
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
// to about searchWindow bytes, into buf, and returns them with their
// start offset.
func window(t text.Text, from int64, buf []byte) ([]byte, int64, error) {
	start := lineStart(t, from)
	end := min(start+searchWindow, t.Size())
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
		j := bytes.Index(b[i:], p.lit)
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
	for pos := from; pos < to; {
		b, start, err := window(t, pos, buf)
		buf = b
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
// groups, \n a newline, \& and \\ literal characters.
func expandReplacement(tmpl string, src []byte, m []int) []byte {
	var out bytes.Buffer
	group := func(i int) {
		if 2*i+1 < len(m) && m[2*i] >= 0 {
			out.Write(src[m[2*i]:m[2*i+1]])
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
				out.WriteByte('\n')
			case d == 't':
				out.WriteByte('\t')
			default:
				out.WriteByte(d)
			}
		default:
			out.WriteByte(c)
		}
	}
	return out.Bytes()
}
