package editor

import (
	"bytes"
	"regexp"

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

// compilePattern compiles a search pattern in multi-line mode.
func compilePattern(p string) (*regexp.Regexp, error) {
	return regexp.Compile("(?m)" + p)
}

// window reads the whole lines starting at the line containing from, up
// to about searchWindow bytes, and returns them with their start offset.
func window(t text.Text, from int64) ([]byte, int64, error) {
	start := lineStart(t, from)
	end := min(start+searchWindow, t.Size())
	if end < t.Size() {
		end = lineEnd(t, end)
		if end < t.Size() {
			end = nextCluster(t, end)
		}
	}
	b, err := t.Bytes(start, end-start)
	return b, start, err
}

// eachMatch calls fn with every match starting in [from, to), in order,
// until fn returns false.
func eachMatch(t text.Text, re *regexp.Regexp, from, to int64, fn func(Range) bool) error {
	last := int64(-1) // end of the last reported match; matches don't overlap
	for pos := from; pos < to; {
		b, start, err := window(t, pos)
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
		for _, m := range re.FindAllIndex(b, -1) {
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
func searchForward(t text.Text, re *regexp.Regexp, from int64) (Range, bool, bool, error) {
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
func searchBackward(t text.Text, re *regexp.Regexp, from int64) (Range, bool, bool, error) {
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
