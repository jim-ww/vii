// Package comment toggles line comments with a gc operator (gcc for a
// line, gcip for a paragraph, gc in visual mode), using each language's
// comment syntax.
package comment

import (
	"bytes"
	"cmp"
	"slices"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

// Config configures the package.
type Config struct {
	// Key is the operator's key.
	Key string
}

// Defaults binds gc.
func Defaults() Config { return Config{Key: "gc"} }

// Bundle installs the operator under gc.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs the operator under cfg.Key.
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("comment", func(e *editor.Editor) error {
		return e.Operator(cfg.Key, Operator)
	})
}

// Operator toggles comments on the lines of its ranges: if every
// non-blank line is commented they are uncommented, else all are
// commented at the smallest indentation.
var Operator = &editor.Operator{Name: "comment", Fn: func(c *editor.Context, ranges []editor.Range, _ bool) {
	b := c.Buffer()
	open, close := "#", ""
	if l := b.Language(); l != nil {
		switch {
		case l.Comment != "":
			open = l.Comment
		case l.Block[0] != "":
			open, close = l.Block[0], l.Block[1]
		}
	}
	t := b.Text()
	var all []editor.Change
	for _, r := range ranges {
		all = append(all, toggle(t, r, open, close)...)
	}
	slices.SortFunc(all, func(x, y editor.Change) int { return cmp.Compare(x.Off, y.Off) })
	b.ReplaceMany(all)
	// The cursor goes to the first line's first non-blank.
	if len(ranges) > 0 {
		start := editor.LineStart(b.Text(), min(ranges[0].Start, b.Text().Size()))
		c.Window().SetSelections([]editor.Selection{editor.Cursor(start)}, 0)
	}
}}

type line struct {
	start, end int64 // without the line break
	body       []byte
}

func toggle(t text.Text, r editor.Range, open, close string) []editor.Change {
	var lines []line
	for off := editor.LineStart(t, r.Start); off < max(r.End, r.Start+1) && off <= t.Size(); {
		end := editor.LineEnd(t, off)
		body, _ := t.Bytes(off, end-off)
		lines = append(lines, line{off, end, body})
		if end >= t.Size() {
			break
		}
		next, err := t.LineStart(lineOf(t, off) + 1)
		if err != nil || next <= off {
			break
		}
		off = next
	}
	commented, indent := true, -1
	for _, l := range lines {
		trimmed := bytes.TrimLeft(l.body, " \t")
		if len(trimmed) == 0 {
			continue
		}
		ind := len(l.body) - len(trimmed)
		if indent < 0 || ind < indent {
			indent = ind
		}
		if !bytes.HasPrefix(trimmed, []byte(open)) || close != "" && !bytes.HasSuffix(bytes.TrimRight(trimmed, " \t"), []byte(close)) {
			commented = false
		}
	}
	if indent < 0 {
		return nil // only blank lines
	}
	var cs []editor.Change
	for _, l := range lines {
		trimmed := bytes.TrimLeft(l.body, " \t")
		if len(trimmed) == 0 {
			continue
		}
		ind := int64(len(l.body) - len(trimmed))
		if commented {
			n := int64(len(open))
			if bytes.HasPrefix(trimmed[len(open):], []byte(" ")) {
				n++
			}
			cs = append(cs, editor.Change{Off: l.start + ind, Del: n})
			if close != "" {
				body := bytes.TrimRight(l.body, " \t")
				n := int64(len(close))
				if bytes.HasSuffix(body[:len(body)-len(close)], []byte(" ")) {
					n++
				}
				cs = append(cs, editor.Change{Off: l.start + int64(len(body)) - n, Del: n})
			}
			continue
		}
		cs = append(cs, editor.Change{Off: l.start + int64(indent), Ins: []byte(open + " ")})
		if close != "" {
			cs = append(cs, editor.Change{Off: l.end, Ins: []byte(" " + close)})
		}
	}
	return cs
}

func lineOf(t text.Text, off int64) int64 {
	l, _ := t.LineOf(off)
	return l
}
