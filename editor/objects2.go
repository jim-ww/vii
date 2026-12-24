package editor

import (
	"strings"

	"github.com/jim-ww/vii/text"
)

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
		if strings.HasPrefix(string(b[i:min(i+4, len(b))]), "<!--") {
			if end := strings.Index(string(b[i:]), "-->"); end >= 0 {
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

func installObjects2(e *Editor, must func(error)) {
	must(e.TextObject("iW", TextObjectInnerWORD))
	must(e.TextObject("aW", TextObjectAWORD))
	must(e.TextObject("is", TextObjectInnerSentence))
	must(e.TextObject("as", TextObjectASentence))
	must(e.TextObject("it", TextObjectInnerTag))
	must(e.TextObject("at", TextObjectATag))
	must(e.Motion(")", MotionSentenceForward))
	must(e.Motion("(", MotionSentenceBackward))
}
