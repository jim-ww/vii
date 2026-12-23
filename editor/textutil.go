package editor

import (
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

// lineStart returns the offset of the start of the line containing off.
func lineStart(t text.Text, off int64) int64 {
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

// TabWidth is the display width of a tab stop.
const TabWidth = 8

// clusterWidth returns the display width of a grapheme cluster starting
// at display column col. Control characters show as ^X (2 cells) and
// invalid bytes as <xx> (4 cells).
func clusterWidth(c []byte, col int) int {
	if len(c) == 0 {
		return 0
	}
	switch r, size := utf8.DecodeRune(c); {
	case r == '\t':
		return TabWidth - col%TabWidth
	case r == utf8.RuneError && size <= 1:
		return 4
	case r < 0x20 || r == 0x7f:
		return 2
	}
	return max(uniseg.StringWidth(string(c)), 1)
}

// column returns the display column of off within its line.
func column(t text.Text, off int64) int {
	start := lineStart(t, off)
	b, err := t.Bytes(start, off-start)
	if err != nil {
		return 0
	}
	col, state := 0, -1
	for len(b) > 0 {
		var c []byte
		c, b, _, state = uniseg.FirstGraphemeCluster(b, state)
		col += clusterWidth(c, col)
	}
	return col
}

// atColumn returns the offset in the line starting at start whose cluster
// covers display column col, or the line end.
func atColumn(t text.Text, start int64, col int) int64 {
	end := lineEnd(t, start)
	b, err := t.Bytes(start, end-start)
	if err != nil {
		return start
	}
	off, c, state := start, 0, -1
	for len(b) > 0 {
		var cl []byte
		cl, b, _, state = uniseg.FirstGraphemeCluster(b, state)
		w := clusterWidth(cl, c)
		if c+w > col {
			return off
		}
		c += w
		off += int64(len(cl))
	}
	return end
}

// firstNonBlank returns the first non-blank offset in the line containing off.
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
