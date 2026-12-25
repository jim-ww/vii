package editor

import (
	"bytes"
	"strings"

	"github.com/jim-ww/vii/text"
)

// Character search, bracket matching, paragraphs, and text objects for
// quotes, brackets and paragraphs.

type find struct {
	r       rune
	forward bool
	till    bool
}

// findChar moves to the count-th r in the line, forward or backward;
// till stops one character before it.
func findChar(t text.Text, off int64, f find, count int, repeat bool) (int64, bool) {
	start, end := lineStart(t, off), lineEnd(t, off)
	pos := off
	// Repeating t with ; must not find the character it stopped before.
	if repeat && f.till {
		if f.forward && pos < end {
			pos = nextCluster(t, pos)
		} else if !f.forward && pos > start {
			pos = prevCluster(t, pos)
		}
	}
	for count > 0 {
		if f.forward {
			if pos = nextCluster(t, pos); pos >= end {
				return off, false
			}
		} else {
			if pos <= start {
				return off, false
			}
			pos = prevCluster(t, pos)
		}
		if r, _ := runeAt(t, pos); r == f.r {
			count--
		}
	}
	if f.till {
		if f.forward {
			pos = prevCluster(t, pos)
		} else {
			pos = nextCluster(t, pos)
		}
	}
	return pos, true
}

func findMotion(name string, forward, till bool) *Motion {
	return &Motion{Name: name, Arg: true, Inclusive: forward, Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		f := find{c.Arg(), forward, till}
		c.e.lastFind = f
		off, ok := findChar(c.Text(), p.Off, f, n, false)
		return Pos{off, -1}, ok
	}}
}

func repeatFind(name string, reverse bool) *Motion {
	return &Motion{Name: name, Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		f := c.e.lastFind
		if f.r == 0 {
			return p, false
		}
		if reverse {
			f.forward = !f.forward
		}
		off, ok := findChar(c.Text(), p.Off, f, n, true)
		return Pos{off, -1}, ok
	}}
}

var (
	MotionFindForward  = findMotion("find-forward", true, false)
	MotionFindBackward = findMotion("find-backward", false, false)
	MotionTillForward  = findMotion("till-forward", true, true)
	MotionTillBackward = findMotion("till-backward", false, true)
	MotionRepeatFind   = repeatFind("repeat-find", false)
	MotionReverseFind  = repeatFind("reverse-find", true)

	MotionMatchBracket = &Motion{Name: "match-bracket", Inclusive: true, Jump: true, Fn: func(c *Context, p Pos, _ int) (Pos, bool) {
		t := c.Text()
		// The bracket under the cursor or the next one on the line.
		end := lineEnd(t, p.Off)
		for off := p.Off; off < end; off++ {
			b := byte(byteAt(t, off))
			if _, ok := brackets[b]; ok {
				m, ok := matchBracket(t, off)
				return Pos{m, -1}, ok
			}
		}
		return p, false
	}}
	MotionParagraphForward  = paragraphMotion("paragraph-forward", true)
	MotionParagraphBackward = paragraphMotion("paragraph-backward", false)
)

// brackets maps each bracket to its partner and direction.
var brackets = map[byte]struct {
	other   byte
	forward bool
}{
	'(': {')', true}, '[': {']', true}, '{': {'}', true},
	')': {'(', false}, ']': {'[', false}, '}': {'{', false},
}

// matchBracket returns the bracket matching the one at off.
func matchBracket(t text.Text, off int64) (int64, bool) {
	b := byte(byteAt(t, off))
	br, ok := brackets[b]
	switch {
	case !ok:
		return off, false
	case br.forward:
		return unmatched(t, off, b, br.other, true)
	}
	return unmatched(t, off, br.other, b, false)
}

// maxUnmatched bounds how far bracket matching looks.
const maxUnmatched = 1 << 20

// unmatched returns the first close bracket after off (forward) or open
// bracket before it that isn't paired with one in between, within
// maxUnmatched bytes. The byte at off doesn't count.
func unmatched(t text.Text, off int64, open, close byte, forward bool) (int64, bool) {
	want, nest, from, limit := close, open, off+1, off+maxUnmatched
	if !forward {
		want, nest, from, limit = open, close, off-1, off-maxUnmatched
	}
	depth := 0
	found := int64(-1)
	scan(t, from, forward, func(pos int64, b byte) bool {
		if forward && pos > limit || !forward && pos < limit {
			return false
		}
		switch b {
		case nest:
			depth++
		case want:
			if depth == 0 {
				found = pos
				return false
			}
			depth--
		}
		return true
	})
	return found, found >= 0
}

// scan calls fn for each byte from off (inclusive) to the end or start
// of the text, until fn returns false. It reads in blocks.
func scan(t text.Text, off int64, forward bool, fn func(int64, byte) bool) {
	const block = 4096
	buf := make([]byte, block)
	if forward {
		for pos := off; pos < t.Size(); {
			n, _ := t.ReadAt(buf, pos)
			if n == 0 {
				return
			}
			for i := range n {
				if !fn(pos+int64(i), buf[i]) {
					return
				}
			}
			pos += int64(n)
		}
		return
	}
	for end := off + 1; end > 0; {
		start := max(end-block, 0)
		n, _ := t.ReadAt(buf[:end-start], start)
		for i := n - 1; i >= 0; i-- {
			if !fn(start+int64(i), buf[i]) {
				return
			}
		}
		end = start
	}
}

func isBlankLine(t text.Text, off int64) bool {
	return lineStart(t, off) == lineEnd(t, off)
}

// paragraphMotion moves to the next (or previous) empty line after a
// non-empty one, or to the end (start) of the text.
func paragraphMotion(name string, forward bool) *Motion {
	return &Motion{Name: name, Jump: true, Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		t := c.Text()
		line, err := t.LineOf(p.Off)
		if err != nil {
			return p, false
		}
		step := int64(1)
		if !forward {
			step = -1
		}
		for range n {
			// Skip empty lines, then non-empty ones.
			for lineExists(t, line+step) && blankLine(t, line) {
				line += step
			}
			for lineExists(t, line+step) && !blankLine(t, line+step) {
				line += step
			}
			line += step
			if !lineExists(t, line) {
				off := int64(0)
				if forward {
					off = prevCluster(t, t.Size()) // the last character
				}
				return Pos{off, -1}, off != p.Off
			}
		}
		off, err := t.LineStart(line)
		return Pos{off, -1}, err == nil && off != p.Off
	}}
}

// whiteLine reports whether a line holds nothing or only blanks: the
// paragraph boundary of ip and ap (the { } motions need empty lines).
func whiteLine(t text.Text, line int64) bool {
	off, err := t.LineStart(line)
	return err == nil && firstNonBlank(t, off) == lineEnd(t, off)
}

func blankLine(t text.Text, line int64) bool {
	off, err := t.LineStart(line)
	return err == nil && isBlankLine(t, off)
}

// quoteObject selects the quoted string around or after the cursor on
// its line. Quotes preceded by a backslash don't count.
func quoteObject(q byte, around bool) *TextObject {
	name := "inner-quote"
	if around {
		name = "a-quote"
	}
	return &TextObject{Name: name + string(q), Fn: func(c *Context, s Selection, _ int) (Range, bool) {
		t := c.Text()
		start, end := lineStart(t, s.Head), lineEnd(t, s.Head)
		line, err := t.Bytes(start, end-start)
		if err != nil {
			return Range{}, false
		}
		var quotes []int64
		for i := 0; i < len(line); i++ {
			if line[i] == '\\' {
				i++
				continue
			}
			if line[i] == q {
				quotes = append(quotes, start+int64(i))
			}
		}
		for i := 0; i+1 < len(quotes); i += 2 {
			a, b := quotes[i], quotes[i+1]
			if s.Head > b {
				continue
			}
			if !around {
				return Range{a + 1, b}, true
			}
			r := Range{a, b + 1}
			// Include trailing blanks, or leading ones if there are none.
			for r.End < end && isBlank(byteAt(t, r.End)) {
				r.End++
			}
			if r.End == b+1 {
				for r.Start > start && isBlank(byteAt(t, r.Start-1)) {
					r.Start--
				}
			}
			return r, true
		}
		return Range{}, false
	}}
}

func isBlank(b int) bool { return b == ' ' || b == '\t' }

// QuoteObject returns the text object for a quote character.
func QuoteObject(q byte, around bool) *TextObject { return quoteObject(q, around) }

// BracketObject returns the text object for the bracket pair around the
// cursor (the core's i( and a( also take the next pair when not inside
// one).
func BracketObject(open, close byte, around bool) *TextObject {
	return bracketObject(open, close, around, false)
}

// bracketObject selects the count-th enclosing pair of open/close, or
// with ahead the next pair when the cursor is in none. Inner objects
// spanning lines leave the brackets' own lines intact.
func bracketObject(open, close byte, around, ahead bool) *TextObject {
	name := "inner-"
	if around {
		name = "a-"
	}
	return &TextObject{Name: name + string(open) + string(close), Fn: func(c *Context, s Selection, n int) (Range, bool) {
		t := c.Text()
		pos := s.Head
		var o int64 = -1
		for i := range n {
			o = enclosingOpen(t, pos, open, close)
			if o < 0 && i == 0 && ahead {
				// Not inside a pair: the next one, as in vim.
				o = nextOpen(t, s.Head, open, close)
			}
			if o < 0 {
				return Range{}, false
			}
			pos = o - 1
			if pos < 0 && n > 1 {
				break
			}
		}
		cl, ok := unmatched(t, o, open, close, true)
		if !ok {
			return Range{}, false
		}
		if around {
			return Range{o, cl + 1}, true
		}
		r := Range{o + 1, cl}
		if b := byteAt(t, r.Start); b == '\n' || b == '\r' {
			r.Start = nextCluster(t, r.Start)
			if ls := lineStart(t, cl); firstNonBlank(t, cl) == cl && ls > r.Start {
				r.End = ls
			}
		}
		return r, r.Start <= r.End
	}}
}

// nextOpen returns the first open bracket from off that has a match,
// within maxUnmatched bytes, or -1.
func nextOpen(t text.Text, off int64, open, close byte) int64 {
	var opens []int64
	first := int64(-1)
	scan(t, off, true, func(pos int64, b byte) bool {
		switch {
		case pos > off+maxUnmatched:
			return false
		case b == open:
			opens = append(opens, pos)
		case b == close && len(opens) > 0:
			o := opens[len(opens)-1]
			opens = opens[:len(opens)-1]
			if first < 0 || o < first {
				first = o
			}
			// Once none is left open, no earlier one can match.
			return len(opens) > 0
		}
		return true
	})
	return first
}

// enclosingOpen returns the unmatched open bracket at or before off, or
// -1. A cursor on a close bracket belongs to the pair it closes.
func enclosingOpen(t text.Text, off int64, open, close byte) int64 {
	if off < 0 {
		return -1
	}
	switch byte(byteAt(t, off)) {
	case open:
		return off
	case close:
	default:
		off++ // the byte at off counts
	}
	if m, ok := unmatched(t, off, open, close, false); ok {
		return m
	}
	return -1
}

// paragraphObject selects the lines of the paragraph (or run of blank
// lines) at the cursor; around adds the blank lines after it, or before
// it if there are none.
func paragraphObject(around bool) *TextObject {
	name := "inner-paragraph"
	if around {
		name = "a-paragraph"
	}
	return &TextObject{Name: name, Linewise: true, Fn: func(c *Context, s Selection, _ int) (Range, bool) {
		t := c.Text()
		line, err := t.LineOf(s.Head)
		if err != nil {
			return Range{}, false
		}
		blank := whiteLine(t, line)
		first, end := line, line
		for first > 0 && whiteLine(t, first-1) == blank {
			first--
		}
		for lineExists(t, end+1) && whiteLine(t, end+1) == blank {
			end++
		}
		if around {
			if lineExists(t, end+1) {
				for lineExists(t, end+1) && whiteLine(t, end+1) != blank {
					end++
				}
			} else {
				for first > 0 && whiteLine(t, first-1) != blank {
					first--
				}
			}
		}
		a, _ := t.LineStart(first)
		b, _ := t.LineStart(end)
		return Range{a, b}, true
	}}
}

// WORD, sentence and tag text objects, and sentence motions.

// wordObjectClass is wordObject with the character classes of cls.
func wordObjectClass(t text.Text, off int64, around bool, cls func(rune) charClass) Range {
	r, _ := runeAt(t, off)
	k := cls(r)
	start, end := off, off
	for start > 0 {
		r, sz := runeBefore(t, start)
		if r == '\n' || cls(r) != k {
			break
		}
		start -= int64(sz)
	}
	for end < t.Size() {
		r, sz := runeAt(t, end)
		if r == '\n' || cls(r) != k {
			break
		}
		end += int64(sz)
	}
	if !around || k == classSpace {
		return Range{start, end}
	}
	ws := end
	for ws < t.Size() {
		if r, sz := runeAt(t, ws); r != '\n' && cls(r) == classSpace {
			ws += int64(sz)
			continue
		}
		break
	}
	if ws > end {
		return Range{start, ws}
	}
	for start > 0 {
		if r, sz := runeBefore(t, start); r != '\n' && cls(r) == classSpace {
			start -= int64(sz)
			continue
		}
		break
	}
	return Range{start, end}
}

// maxParagraph bounds how much of a paragraph sentence objects and
// motions read around the cursor.
const maxParagraph = 64 << 10

// paragraphSpan returns the paragraph (lines between blank lines) at
// off, or the blank lines there, at most maxParagraph around off.
func paragraphSpan(t text.Text, off int64) (start, end int64, blank bool) {
	line, err := t.LineOf(off)
	if err != nil {
		return off, off, false
	}
	blank = whiteLine(t, line)
	first, last := line, line
	for first > 0 && whiteLine(t, first-1) == blank {
		ls, _ := t.LineStart(first - 1)
		if off-ls > maxParagraph {
			break
		}
		first--
	}
	for lineExists(t, last+1) && whiteLine(t, last+1) == blank {
		ls, _ := t.LineStart(last + 1)
		if ls-off > maxParagraph {
			break
		}
		last++
	}
	start, _ = t.LineStart(first)
	ls, _ := t.LineStart(last)
	return start, lineEnd(t, ls), blank
}

// sentence is a sentence's text and the blanks after it.
type sentence struct{ start, end, blanksEnd int64 }

// sentences splits the paragraph at off into sentences: each ends with
// '.', '!' or '?', then any of ')', ']', '"' and '\”, then a blank or
// the paragraph's end.
func sentences(t text.Text, off int64) ([]sentence, int64, int64, bool) {
	start, end, blank := paragraphSpan(t, off)
	if blank {
		return nil, start, end, true
	}
	b, err := t.Bytes(start, end-start)
	if err != nil {
		return nil, start, end, false
	}
	isBlank := func(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }
	var out []sentence
	i := 0
	for i < len(b) && isBlank(b[i]) {
		i++
	}
	for i < len(b) {
		s := i
		j := i
		for ; j < len(b); j++ {
			if c := b[j]; c != '.' && c != '!' && c != '?' {
				continue
			}
			k := j + 1
			for k < len(b) && strings.IndexByte(")]\"'", b[k]) >= 0 {
				k++
			}
			if k == len(b) || isBlank(b[k]) {
				j = k
				break
			}
		}
		e := min(j, len(b))
		w := e
		for w < len(b) && isBlank(b[w]) {
			w++
		}
		out = append(out, sentence{start + int64(s), start + int64(e), start + int64(w)})
		i = w
	}
	return out, start, end, false
}

// sentenceObject selects the sentence at the cursor; around adds the
// blanks after it, or before it if there are none.
func sentenceObject(around bool) *TextObject {
	name := "inner-sentence"
	if around {
		name = "a-sentence"
	}
	return &TextObject{Name: name, Fn: func(c *Context, s Selection, _ int) (Range, bool) {
		t := c.Text()
		ss, _, _, blank := sentences(t, s.Head)
		if blank || len(ss) == 0 {
			return Range{}, false
		}
		k := 0
		for i, x := range ss {
			if s.Head >= x.start {
				k = i
			}
		}
		x := ss[k]
		if s.Head >= x.end && !around {
			return Range{x.end, x.blanksEnd}, x.blanksEnd > x.end // on the blanks: those
		}
		if !around {
			return Range{x.start, x.end}, true
		}
		if x.blanksEnd > x.end {
			return Range{x.start, x.blanksEnd}, true
		}
		start := x.start
		if k > 0 {
			start = ss[k-1].end
		}
		return Range{start, x.end}, true
	}}
}

// sentenceMotion moves to the start of the next (or previous) sentence;
// blank lines between paragraphs count as one.
func sentenceMotion(name string, forward bool) *Motion {
	return &Motion{Name: name, Jump: true, Fn: func(c *Context, p Pos, n int) (Pos, bool) {
		t := c.Text()
		off := p.Off
		for range max(n, 1) {
			next, ok := sentenceStep(t, off, forward)
			if !ok {
				break
			}
			off = next
		}
		if off == p.Off {
			return p, false
		}
		return Pos{off, -1}, true
	}}
}

func sentenceStep(t text.Text, off int64, forward bool) (int64, bool) {
	ss, start, end, blank := sentences(t, off)
	if forward {
		for _, x := range ss {
			if x.start > off {
				return x.start, true
			}
		}
		// The next paragraph, or the blank line before it.
		if end >= t.Size() {
			if off < t.Size() && !blank {
				return lineStart(t, t.Size()), lineStart(t, t.Size()) > off
			}
			return off, false
		}
		next := nextCluster(t, end)
		if blank {
			if next >= t.Size() {
				return off, false
			}
			nss, _, _, _ := sentences(t, next)
			if len(nss) > 0 {
				return nss[0].start, true
			}
		}
		return next, true
	}
	for i := len(ss) - 1; i >= 0; i-- {
		if ss[i].start < off {
			return ss[i].start, true
		}
	}
	if start == 0 {
		return 0, off > 0
	}
	prev := prevCluster(t, start)
	if !blank {
		return lineStart(t, prev), true // the blank line before the paragraph
	}
	pss, _, _, _ := sentences(t, prev)
	if len(pss) > 0 {
		return pss[len(pss)-1].start, true
	}
	return lineStart(t, prev), true
}

// tag is an HTML or XML tag found in text.
type tag struct {
	start, end int64 // <…>
	name       string
	closing    bool
}

// voidElements have no closing tag.
var voidElements = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true, "img": true,
	"input": true, "link": true, "meta": true, "source": true, "track": true, "wbr": true,
}

// scanTags returns the tags in b, which starts at base; self-closing
// and void ones are left out, as are comments.
func scanTags(b []byte, base int64) []tag {
	var out []tag
	for i := 0; i < len(b); i++ {
		if b[i] != '<' {
			continue
		}
		if bytes.HasPrefix(b[i:], []byte("<!--")) {
			if end := bytes.Index(b[i:], []byte("-->")); end >= 0 {
				i += end + 2
				continue
			}
			break
		}
		j := i + 1
		closing := j < len(b) && b[j] == '/'
		if closing {
			j++
		}
		k := j
		for k < len(b) && (isAlnum(b[k]) || b[k] == '-' || b[k] == ':' || b[k] == '.' || b[k] == '_') {
			k++
		}
		if k == j {
			continue
		}
		name := strings.ToLower(string(b[j:k]))
		// The tag's end, skipping quoted attribute values.
		var quote byte
		end := -1
		for m := k; m < len(b); m++ {
			switch c := b[m]; {
			case quote != 0:
				if c == quote {
					quote = 0
				}
			case c == '"' || c == '\'':
				quote = c
			case c == '>':
				end = m
			}
			if end >= 0 {
				break
			}
		}
		if end < 0 {
			break
		}
		if !closing && (b[end-1] == '/' || voidElements[name]) {
			i = end
			continue
		}
		out = append(out, tag{base + int64(i), base + int64(end) + 1, name, closing})
		i = end
	}
	return out
}

// maxTagScan bounds how much text tag objects read around the cursor.
const maxTagScan = 256 << 10

// tagObject selects the count'th tag pair around the cursor: its content,
// or with around the tags too.
func tagObject(around bool) *TextObject {
	name := "inner-tag"
	if around {
		name = "a-tag"
	}
	return &TextObject{Name: name, Fn: func(c *Context, s Selection, count int) (Range, bool) {
		t := c.Text()
		from := max(s.Head-maxTagScan, 0)
		to := min(s.Head+maxTagScan, t.Size())
		b, err := t.Bytes(from, to-from)
		if err != nil {
			return Range{}, false
		}
		type pair struct{ open, close tag }
		var stack []tag
		var arounds []pair // pairs around the cursor, innermost first
		for _, tg := range scanTags(b, from) {
			if !tg.closing {
				stack = append(stack, tg)
				continue
			}
			// Close the nearest open tag of this name.
			for i := len(stack) - 1; i >= 0; i-- {
				if stack[i].name != tg.name {
					continue
				}
				open := stack[i]
				stack = stack[:i]
				if open.start <= s.Head && s.Head < tg.end {
					arounds = append(arounds, pair{open, tg})
				}
				break
			}
		}
		// Pairs close innermost first.
		k := max(count, 1) - 1
		if k >= len(arounds) {
			return Range{}, false
		}
		p := arounds[k]
		if around {
			return Range{p.open.start, p.close.end}, true
		}
		return Range{p.open.end, p.close.start}, true
	}}
}

var (
	TextObjectInnerWORD = &TextObject{Name: "inner-WORD", Fn: func(c *Context, s Selection, _ int) (Range, bool) {
		return wordObjectClass(c.Text(), s.Head, false, bigClass), true
	}}
	TextObjectAWORD = &TextObject{Name: "a-WORD", Fn: func(c *Context, s Selection, _ int) (Range, bool) {
		return wordObjectClass(c.Text(), s.Head, true, bigClass), true
	}}
	TextObjectInnerSentence = sentenceObject(false)
	TextObjectASentence     = sentenceObject(true)
	TextObjectInnerTag      = tagObject(false)
	TextObjectATag          = tagObject(true)
	MotionSentenceForward   = sentenceMotion("sentence-forward", true)
	MotionSentenceBackward  = sentenceMotion("sentence-backward", false)
)

func installObjects(e *Editor, must func(error)) {
	must(e.TextObject("iW", TextObjectInnerWORD))
	must(e.TextObject("aW", TextObjectAWORD))
	must(e.TextObject("is", TextObjectInnerSentence))
	must(e.TextObject("as", TextObjectASentence))
	must(e.TextObject("it", TextObjectInnerTag))
	must(e.TextObject("at", TextObjectATag))
	must(e.Motion(")", MotionSentenceForward))
	must(e.Motion("(", MotionSentenceBackward))
}
