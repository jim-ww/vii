package editor

import (
	"bytes"
	"unicode"
	"unicode/utf8"

	"github.com/jim-ww/vii/text"
	"github.com/rivo/uniseg"
)

// Helpers for navigating a text by runes, grapheme clusters and lines.
// Read errors (a source changed on disk) are treated as the end of the
// text; the buffer reports them elsewhere.

// runeAt returns the rune at off and its size; -1 at the end or on error.
// Invalid bytes are returned as utf8.RuneError with size 1.
func runeAt(t text.Text, off int64) (rune, int) {
	var b [utf8.UTFMax]byte
	n, _ := t.ReadAt(b[:], off)
	if n == 0 {
		return -1, 0
	}
	return utf8.DecodeRune(b[:n])
}

// runeBefore returns the rune ending at off and its size; -1 at the start.
func runeBefore(t text.Text, off int64) (rune, int) {
	start := max(0, off-utf8.UTFMax)
	var b [utf8.UTFMax]byte
	n, _ := t.ReadAt(b[:off-start], start)
	if n == 0 {
		return -1, 0
	}
	return utf8.DecodeLastRune(b[:n])
}

func byteAt(t text.Text, off int64) int {
	var b [1]byte
	if n, _ := t.ReadAt(b[:], off); n == 0 {
		return -1
	}
	return int(b[0])
}

// LineStart returns the offset of the start of the line containing off.
func LineStart(t text.Text, off int64) int64 { return lineStart(t, off) }

// LineEnd returns the offset of the line break ending the line
// containing off, or the text size.
func LineEnd(t text.Text, off int64) int64 { return lineEnd(t, off) }

// lineStart returns the offset of the start of the line containing off.
func lineStart(t text.Text, off int64) int64 {
	// Most lines are short: their start is found reading back a little,
	// without the line index.
	if off > 0 && off <= t.Size() {
		var buf [256]byte
		from := max(off-int64(len(buf)), 0)
		b := buf[:off-from]
		if n, _ := t.ReadAt(b, from); n == len(b) {
			if i := bytes.LastIndexByte(b, '\n'); i >= 0 {
				return from + int64(i) + 1
			}
			if from == 0 {
				return 0
			}
		}
	}
	line, err := t.LineOf(off)
	if err != nil {
		return off
	}
	s, err := t.LineStart(line)
	if err != nil {
		return off
	}
	return s
}

// lineEnd returns the offset of the line break ending the line containing
// off ("\n", or the "\r" of "\r\n"), or the text size for an unterminated
// last line.
func lineEnd(t text.Text, off int64) int64 {
	if off >= 0 && off <= t.Size() {
		var buf [256]byte
		b := buf[:min(int64(len(buf)), t.Size()-off)]
		if n, _ := t.ReadAt(b, off); n == len(b) {
			if i := bytes.IndexByte(b, '\n'); i >= 0 {
				if i > 0 && b[i-1] == '\r' {
					return off + int64(i) - 1
				}
				if i == 0 && off > 0 && byteAt(t, off-1) == '\r' {
					return off - 1
				}
				return off + int64(i)
			}
			if off+int64(len(b)) == t.Size() {
				return t.Size()
			}
		}
	}
	line, err := t.LineOf(off)
	if err != nil {
		return t.Size()
	}
	next, err := t.LineStart(line + 1)
	if err != nil {
		return t.Size()
	}
	start, _ := t.LineStart(line)
	if next-2 >= start && byteAt(t, next-2) == '\r' {
		return next - 2
	}
	return next - 1
}

// lastLine returns the index of the last line. A final newline ends the
// last line rather than starting an empty one.
func lastLine(t text.Text) int64 {
	n, _ := t.Lines()
	if n > 1 && byteAt(t, t.Size()-1) == '\n' {
		n--
	}
	return n - 1
}

// maxCluster bounds how far grapheme navigation reads; longer clusters
// are split.
const maxCluster = 256

// nextCluster returns the offset after the grapheme cluster at off.
func nextCluster(t text.Text, off int64) int64 {
	if off >= t.Size() {
		return off
	}
	b := make([]byte, min(maxCluster, t.Size()-off))
	n, _ := t.ReadAt(b, off)
	if n == 0 {
		return off
	}
	c, _, _, _ := uniseg.FirstGraphemeCluster(b[:n], -1)
	return off + int64(max(len(c), 1))
}

// prevCluster returns the start of the grapheme cluster ending at off.
// It never crosses a newline backwards except to step over one.
func prevCluster(t text.Text, off int64) int64 {
	if off <= 0 {
		return 0
	}
	if byteAt(t, off-1) == '\n' {
		if off >= 2 && byteAt(t, off-2) == '\r' {
			return off - 2
		}
		return off - 1
	}
	start := max(lineStart(t, off-1), off-maxCluster)
	// Align to a rune start so decoding begins in sync.
	for start < off && !utf8.RuneStart(byte(byteAt(t, start))) {
		start++
	}
	if start == off {
		return off - 1 // stray continuation bytes: one byte each
	}
	b := make([]byte, off-start)
	n, _ := t.ReadAt(b, start)
	b = b[:n]
	last, state := 0, -1
	for i := 0; i < len(b); {
		c, _, _, st := uniseg.FirstGraphemeCluster(b[i:], state)
		state = st
		last = i
		i += max(len(c), 1)
	}
	return start + int64(last)
}

// firstCluster splits the first grapheme cluster off b, like
// uniseg.FirstGraphemeCluster, with a fast path: ASCII followed by ASCII
// is always a one-byte cluster (except \r\n).
func firstCluster(b []byte, state int) (cluster, rest []byte, newState int) {
	if b[0] < 0x80 && (len(b) == 1 || b[1] < 0x80) && !(b[0] == '\r' && len(b) > 1 && b[1] == '\n') {
		return b[:1], b[1:], -1
	}
	c, rest, _, st := uniseg.FirstGraphemeCluster(b, state)
	if len(c) == 0 {
		return b[:1], b[1:], -1
	}
	return c, rest, st
}

// TabWidth is the default display width of a tab stop (see
// Buffer.TabWidth).
const TabWidth = 8

// clusterWidth returns the display width of a grapheme cluster starting
// at display column col. Control characters show as ^X (2 cells) and
// invalid bytes as <xx> (4 cells).
func clusterWidth(c []byte, col, tw int) int {
	if len(c) == 0 {
		return 0
	}
	if len(c) == 1 && c[0] >= 0x20 && c[0] < 0x7f {
		return 1
	}
	switch r, size := utf8.DecodeRune(c); {
	case r == '\t':
		return tw - col%tw
	case r == utf8.RuneError && size <= 1:
		return 4
	case r < 0x20 || r == 0x7f:
		return 2
	}
	return max(uniseg.StringWidth(string(c)), 1)
}

// LongLine is the length in bytes beyond which a line is shown as
// segments of this size, each starting a new row. Only visible segments
// are laid out, and columns count from the segment start, so the cost of
// drawing and moving never depends on how long a line is.
var LongLine int64 = 16 << 10

// segment returns the bounds of the display segment containing off in
// the line [ls, le). Segment boundaries are rune starts.
func segment(t text.Text, ls, le, off int64) (int64, int64) {
	if le-ls <= LongLine {
		return ls, le
	}
	k := (off - ls) / LongLine
	start := segAt(t, ls, le, k)
	if off < start && k > 0 {
		k--
		start = segAt(t, ls, le, k)
	}
	return start, segAt(t, ls, le, k+1)
}

// segAt returns the start of segment k of the line [ls, le).
func segAt(t text.Text, ls, le int64, k int64) int64 {
	s := ls + k*LongLine
	if s >= le {
		return le
	}
	for s > ls && s < le && !utf8.RuneStart(byte(byteAt(t, s))) {
		s++
	}
	return s
}

// segments returns the number of display segments of the line [ls, le).
func segments(ls, le int64) int64 {
	if le-ls <= LongLine {
		return 1
	}
	return (le - ls + LongLine - 1) / LongLine
}

// Column returns the display column of off within its line (its row
// segment, for lines longer than LongLine), with tabs tabWidth wide.
func Column(t text.Text, off int64, tabWidth int) int { return column(t, off, tabWidth) }

// column returns the display column of off within its row segment (its
// line, for lines up to LongLine).
func column(t text.Text, off int64, tw int) int {
	ls := lineStart(t, off)
	start, _ := segment(t, ls, lineEnd(t, ls), off)
	b, err := t.Bytes(start, off-start)
	if err != nil {
		return 0
	}
	col, state := 0, -1
	for len(b) > 0 {
		var c []byte
		c, b, state = firstCluster(b, state)
		col += clusterWidth(c, col, tw)
	}
	return col
}

// atColumn returns the offset in the line starting at start whose cluster
// covers display column col, or the line end. It reads only as far as
// needed.
func atColumn(t text.Text, start int64, col, tw int) int64 {
	end := lineEnd(t, start)
	off, c, state := start, 0, -1
	var buf [4096]byte
	for off < end {
		n, _ := t.ReadAt(buf[:min(int64(len(buf)), end-off)], off)
		if n == 0 {
			return off
		}
		b := buf[:n]
		for len(b) > 0 {
			var cl []byte
			cl, b, state = firstCluster(b, state)
			if len(b) == 0 && off+int64(len(cl)) < end && n == len(buf) {
				break // cluster may continue in the next block
			}
			w := clusterWidth(cl, c, tw)
			if c+w > col {
				return off
			}
			c += w
			off += int64(len(cl))
		}
		state = -1
	}
	return end
}

// FirstNonBlank returns the first non-blank offset in the line
// containing off.
func FirstNonBlank(t text.Text, off int64) int64 { return firstNonBlank(t, off) }

func firstNonBlank(t text.Text, off int64) int64 {
	pos, end := lineStart(t, off), lineEnd(t, off)
	for pos < end {
		if b := byteAt(t, pos); b != ' ' && b != '\t' {
			break
		}
		pos++
	}
	return pos
}

type charClass int

const (
	classSpace charClass = iota
	classWord
	classPunct
)

func class(r rune) charClass {
	switch {
	case r < 0 || unicode.IsSpace(r):
		return classSpace
	case r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r):
		return classWord
	}
	return classPunct
}

// StringWidth is the display width of s starting at column col, with tabs
// tw wide.
func StringWidth(s string, col, tw int) int {
	w := col
	for s != "" {
		var cluster string
		cluster, s, _, _ = uniseg.FirstGraphemeClusterInString(s, -1)
		if cluster == "\t" {
			w += tw - w%tw
			continue
		}
		w += uniseg.StringWidth(cluster)
	}
	return w - col
}
