// Package reindent adds vim's = operator: it reindents lines with their
// language's rules, by nesting of brackets for the languages of package
// lang. Formatting whole files with external programs is package format.
package reindent

import (
	"errors"
	"strings"

	"github.com/jim-ww/vii/editor"
)

// Reindenter computes the indentation of lines. before holds the lines
// above them, nearest last (a few hundred at most); lines are returned
// with their indentation replaced, unit being one level.
type Reindenter interface {
	Reindent(before, lines []string, unit string, tabWidth int) []string
}

// Config maps language names to their rules; languages without any
// aren't reindented.
type Config struct {
	Languages map[string]Reindenter
}

// Defaults: bracket nesting for the brace languages of package lang.
func Defaults() Config {
	slashes := BraceIndent{Comment: "//"}
	m := map[string]Reindenter{
		"go":  BraceIndent{Comment: "//", Dedent: []string{"case ", "default:"}},
		"css": BraceIndent{}, "json": BraceIndent{},
	}
	for _, l := range []string{"typescript", "tsx", "javascript", "jsx", "scss", "jsonc", "c", "cpp", "rust", "zig", "java"} {
		m[l] = slashes
	}
	return Config{Languages: m}
}

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

type key struct{}

func of(e *editor.Editor) map[string]Reindenter {
	return e.Shared(key{}, func() any { return map[string]Reindenter{} }).(map[string]Reindenter)
}

// Add sets the rules of language lang.
func Add(e *editor.Editor, lang string, r Reindenter) { of(e)[lang] = r }

// Bundle binds = with this configuration.
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("reindent", func(e *editor.Editor) error {
		m := of(e)
		for l, r := range cfg.Languages {
			if _, ok := m[l]; !ok {
				m[l] = r
			}
		}
		return e.Operator("=", operator)
	})
}

// maxContext is how many lines above a range = reads.
const maxContext = 200

var operator = &editor.Operator{Name: "reindent", Fn: func(c *editor.Context, ranges []editor.Range, _ bool) {
	b := c.Buffer()
	var r Reindenter
	if l := b.Language(); l != nil {
		r = of(c.Editor())[l.Name]
	}
	if r == nil {
		c.Fail(errNoRules)
		return
	}
	unit := b.Indent
	if unit == "" {
		unit = c.Editor().Indent
	}
	t := b.Text()
	var changes []editor.Change
	var starts []int64 // of the changed lines, in the new text
	var shift int64
	prevEnd := int64(-1)
	for _, rg := range ranges {
		start := editor.LineStart(t, rg.Start)
		end := editor.LineEnd(t, max(rg.End-1, rg.Start))
		if start <= prevEnd {
			continue
		}
		prevEnd = end
		first, _ := t.LineOf(start)
		ctxStart, _ := t.LineStart(max(first-maxContext, 0))
		var before []string
		if ctxStart < start {
			ctx, err := t.Bytes(ctxStart, start-ctxStart)
			if err != nil {
				c.Fail(err)
				return
			}
			before = splitLines(strings.TrimSuffix(strings.TrimSuffix(string(ctx), "\n"), "\r"))
		}
		src, err := t.Bytes(start, end-start)
		if err != nil {
			c.Fail(err)
			return
		}
		brk := "\n"
		if strings.Contains(string(src), "\r\n") {
			brk = "\r\n"
		}
		out := strings.Join(r.Reindent(before, splitLines(string(src)), unit, b.TabWidth()), brk)
		changes = append(changes, editor.Change{Off: start, Del: end - start, Ins: []byte(out)})
		starts = append(starts, start+shift)
		shift += int64(len(out)) - (end - start)
	}
	if len(changes) == 0 {
		return
	}
	b.ReplaceMany(changes)
	t = b.Text()
	sels := make([]editor.Selection, len(starts))
	for i, p := range starts {
		sels[i] = editor.Cursor(editor.FirstNonBlank(t, p))
	}
	w := c.Window()
	w.SetSelections(sels, min(w.Primary(), len(sels)-1))
}}

var errNoRules = errors.New("no indentation rules for this file")

// width is the display width of the blanks in s.
func width(s string, tabWidth int) int {
	w := 0
	for _, ch := range s {
		if ch == '\t' && tabWidth > 0 {
			w += tabWidth - w%tabWidth
		} else {
			w++
		}
	}
	return w
}

// splitLines splits s at line breaks (\n or \r\n).
func splitLines(s string) []string {
	return strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
}

// BraceIndent indents by nesting of (), [] and {}: a line is one level
// deeper than the brackets open before it, less those closed at its
// start. Strings, and comments starting with Comment, are skipped;
// lines starting with a Dedent prefix (Go's "case ") go one level out.
type BraceIndent struct {
	Comment string
	Dedent  []string
}

// Reindent implements Reindenter.
func (bi BraceIndent) Reindent(before, lines []string, unit string, tabWidth int) []string {
	unitW := max(width(unit, tabWidth), 1)
	// The depth after the nearest line with text above.
	depth := 0
	for i := len(before) - 1; i >= 0; i-- {
		body := strings.TrimLeft(before[i], " \t")
		if body == "" {
			continue
		}
		indent := before[i][:len(before[i])-len(body)]
		lead, opens, closes := bi.count(body)
		depth = (width(indent, tabWidth)+unitW-1)/unitW + lead + bi.dedented(body) + opens - closes
		break
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		body := strings.TrimLeft(l, " \t")
		if body == "" {
			out[i] = ""
			continue
		}
		lead, opens, closes := bi.count(body)
		level := max(depth-lead-bi.dedented(body), 0)
		out[i] = strings.Repeat(unit, level) + body
		depth = max(depth+opens-closes, 0)
	}
	return out
}

// dedented is 1 if the line starts with a Dedent prefix.
func (bi BraceIndent) dedented(body string) int {
	for _, p := range bi.Dedent {
		if strings.HasPrefix(body, p) {
			return 1
		}
	}
	return 0
}

// count returns the closing brackets at the start of body, and all the
// opening and closing ones outside strings and comments.
func (bi BraceIndent) count(body string) (lead, opens, closes int) {
	leading := true
	var quote byte
	for i := 0; i < len(body); i++ {
		c := body[i]
		if quote != 0 {
			switch {
			case c == '\\':
				i++
			case c == quote:
				quote = 0
			}
			continue
		}
		if bi.Comment != "" && strings.HasPrefix(body[i:], bi.Comment) {
			break
		}
		if strings.HasPrefix(body[i:], "/*") {
			if end := strings.Index(body[i+2:], "*/"); end >= 0 {
				i += end + 3
				continue
			}
			break
		}
		switch c {
		case '"', '\'', '`':
			quote = c
		case '(', '[', '{':
			opens++
		case ')', ']', '}':
			closes++
			if leading {
				lead++
			}
			continue
		case ' ', '\t':
			continue
		}
		leading = false
	}
	return lead, opens, closes
}
