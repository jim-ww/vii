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
	b, _ := t.Bytes(start, off-start)
	return Position{Line: int(line), Character: utf16Len(b)}
}

func utf16Len(b []byte) int {
	n := 0
	for len(b) > 0 {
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
	return Range{toPosition(t, start, enc), toPosition(t, end, enc)}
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
