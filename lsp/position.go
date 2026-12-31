package lsp

import (
	"net/url"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/jim-ww/vii/text"
)

// Positions: LSP counts characters in UTF-16 code units unless UTF-8
// was negotiated.

type encoding int

const (
	utf16 encoding = iota
	utf8enc
)

// toPosition converts a byte offset to an LSP position.
func toPosition(t text.Text, off int64, enc encoding) Position {
	off = min(max(off, 0), t.Size())
	line, _ := t.LineOf(off)
	start, _ := t.LineStart(line)
	if enc == utf8enc {
		return Position{Line: int(line), Character: int(off - start)}
	}
	return Position{Line: int(line), Character: utf16Units(t, start, off)}
}

// utf16Units counts the UTF-16 code units of [start, end), in blocks: a
// minified file is one line of megabytes.
func utf16Units(t text.Text, start, end int64) int {
	buf := make([]byte, min(end-start, 32<<10))
	n := 0
	for start < end {
		k, _ := t.ReadAt(buf[:min(int64(len(buf)), end-start)], start)
		if k == 0 {
			break
		}
		b := buf[:k]
		// A character cut at the block's end waits for the next one.
		if start+int64(k) < end {
			for i := 1; i < utf8.UTFMax && i < k; i++ {
				if utf8.RuneStart(b[k-i]) {
					if !utf8.FullRune(b[k-i:]) {
						b = b[:k-i]
					}
					break
				}
			}
		}
		n += utf16Len(b)
		start += int64(len(b))
	}
	return n
}

func utf16Len(b []byte) int {
	n := 0
	for len(b) > 0 {
		k := 0
		for k < len(b) && b[k] < utf8.RuneSelf {
			k++
		}
		n += k
		if b = b[k:]; len(b) == 0 {
			break
		}
		r, size := utf8.DecodeRune(b)
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
		b = b[size:]
	}
	return n
}

// toOffset converts an LSP position to a byte offset, clamping to the
// line and the text.
func toOffset(t text.Text, p Position, enc encoding) int64 {
	if p.Line < 0 {
		return 0
	}
	start, err := t.LineStart(int64(p.Line))
	if err != nil {
		return t.Size()
	}
	end := t.Size()
	if next, err := t.LineStart(int64(p.Line) + 1); err == nil {
		end = next - 1
	}
	if enc == utf8enc {
		return min(start+int64(p.Character), end)
	}
	b, _ := t.Bytes(start, end-start)
	units := 0
	i := 0
	for i < len(b) && units < p.Character {
		r, size := utf8.DecodeRune(b[i:])
		if r >= 0x10000 {
			units += 2
		} else {
			units++
		}
		i += size
	}
	return start + int64(i)
}

func toRange(t text.Text, start, end int64, enc encoding) Range {
	s := toPosition(t, start, enc)
	if start == end {
		return Range{s, s}
	}
	return Range{s, toPosition(t, end, enc)}
}

// pathToURI and uriToPath convert between file paths and file URIs.
func pathToURI(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	return (&url.URL{Scheme: "file", Path: abs}).String()
}

func uriToPath(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return strings.TrimPrefix(uri, "file://")
	}
	return u.Path
}
