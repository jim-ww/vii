// Package format runs external formatters (gofumpt, biome, nixfmt, ruff
// …) on save and on demand, and trims trailing whitespace. Results are
// applied as a minimal line diff, so cursors, marks and undo history stay
// meaningful.
package format

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

// Formatter is a command reading the text on stdin and writing the
// formatted text on stdout.
type Formatter struct {
	Name      string
	Languages []string
	// Command returns the command line for a file (absolute path), so
	// tools that take the file name for configuration get it.
	Command func(path string) []string
	Env     []string
	// When, if set, decides per file.
	When func(path string) bool
}

// Config configures formatting.
type Config struct {
	// Formatters run in order; every one matching the language applies.
	Formatters []Formatter
	// OnSave formats before writing.
	OnSave bool
	// TrimTrailingSpace removes blanks at line ends on save;
	// TrimFinalNewlines removes extra newlines at the end.
	TrimTrailingSpace bool
	TrimFinalNewlines bool
	// Key formats the buffer without saving.
	Key string
}

// Defaults formats on save and trims, with no formatters.
func Defaults() Config {
	return Config{OnSave: true, TrimTrailingSpace: true, TrimFinalNewlines: true, Key: ""}
}

// Bundle installs formatting.
func Bundle(cfg Config) editor.Package {
	return editor.PackageFunc("format", func(e *editor.Editor) error {
		f := &formatter{cfg}
		if cfg.OnSave || cfg.TrimTrailingSpace || cfg.TrimFinalNewlines {
			e.AddSaveHook("format", f.saveHook)
		}
		run := func(c *editor.Context, _ int) { f.format(c, c.Buffer(), func() {}) }
		if err := e.Command(&editor.Action{Name: "fmt", Fn: run}, "fmt"); err != nil {
			return err
		}
		if cfg.Key != "" {
			return e.Normal.Keys.Bind(cfg.Key, &editor.Action{Name: "fmt", Fn: run})
		}
		return nil
	})
}

type formatter struct{ cfg Config }

func (f *formatter) formatters(b *editor.Buffer) []Formatter {
	if b.Language() == nil || b.Path == "" {
		return nil
	}
	abs, _ := filepath.Abs(b.Path)
	var out []Formatter
	for _, fm := range f.cfg.Formatters {
		if slices.Contains(fm.Languages, b.Language().Name) && (fm.When == nil || fm.When(abs)) {
			out = append(out, fm)
		}
	}
	return out
}

func (f *formatter) saveHook(c *editor.Context, b *editor.Buffer, done func()) {
	f.trim(b)
	if !f.cfg.OnSave {
		done()
		return
	}
	f.format(c, b, done)
}

// format runs the buffer's formatters one after another in the
// background and applies each result if the buffer did not change
// meanwhile.
func (f *formatter) format(c *editor.Context, b *editor.Buffer, done func()) {
	fms := f.formatters(b)
	abs, _ := filepath.Abs(b.Path)
	var next func(c *editor.Context, i int)
	next = func(c *editor.Context, i int) {
		if i == len(fms) {
			done()
			return
		}
		fm := fms[i]
		version := b.Version()
		editor.Go(c, editor.TaskOptions{Name: "format " + fm.Name, Source: "format", Buffer: b},
			func(ctx context.Context, t text.Text) ([]byte, error) {
				src, err := t.Bytes(0, t.Size())
				if err != nil {
					return nil, err
				}
				return run(ctx, fm, abs, src)
			},
			func(c *editor.Context, out []byte, err error) {
				if err != nil {
					c.Message("%s: %v", fm.Name, err)
				} else if b.Version() == version {
					apply(b, out)
				}
				next(c, i+1)
			})
	}
	next(c, 0)
}

func run(ctx context.Context, fm Formatter, path string, src []byte) ([]byte, error) {
	argv := fm.Command(path)
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = filepath.Dir(path)
	cmd.Env = append(os.Environ(), fm.Env...)
	cmd.Stdin = bytes.NewReader(src)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			first, _, _ := strings.Cut(msg, "\n")
			return nil, fmt.Errorf("%s", first)
		}
		return nil, err
	}
	if len(out) == 0 && len(src) > 0 {
		return nil, fmt.Errorf("no output")
	}
	return out, nil
}

// apply changes b to new using a minimal line diff.
func apply(b *editor.Buffer, new []byte) {
	old, err := b.Text().Bytes(0, b.Text().Size())
	if err != nil || bytes.Equal(old, new) {
		return
	}
	b.ReplaceMany(Diff(old, new))
	b.Commit()
}

// trim removes trailing blanks on each line and extra final newlines.
func (f *formatter) trim(b *editor.Buffer) {
	if !f.cfg.TrimTrailingSpace && !f.cfg.TrimFinalNewlines {
		return
	}
	t := b.Text()
	if t.Size() > 64<<20 {
		return
	}
	src, err := t.Bytes(0, t.Size())
	if err != nil {
		return
	}
	var cs []editor.Change
	if f.cfg.TrimTrailingSpace {
		var off int64
		for line := range bytes.Lines(src) {
			body := bytes.TrimRight(line, "\r\n")
			trimmed := bytes.TrimRight(body, " \t")
			if len(trimmed) < len(body) {
				cs = append(cs, editor.Change{Off: off + int64(len(trimmed)), Del: int64(len(body) - len(trimmed))})
			}
			off += int64(len(line))
		}
	}
	if f.cfg.TrimFinalNewlines {
		end := len(src)
		for end > 1 && src[end-1] == '\n' && (src[end-2] == '\n' || src[end-2] == '\r' && end > 2 && src[end-3] == '\n') {
			if src[end-2] == '\r' {
				end -= 2
			} else {
				end--
			}
		}
		if end < len(src) {
			start := int64(end)
			// Don't overlap a trailing-space change on the last line.
			if n := len(cs); n > 0 && cs[n-1].Off+cs[n-1].Del > start {
				cs = cs[:n-1]
			}
			cs = append(cs, editor.Change{Off: start, Del: int64(len(src)) - start})
		}
	}
	if len(cs) > 0 {
		b.ReplaceMany(cs)
		b.Commit()
	}
}

// Diff returns the changes turning old into new, line by line (Myers'
// algorithm), as non-overlapping changes in ascending order.
func Diff(old, new []byte) []editor.Change {
	a, b := splitLines(old), splitLines(new)
	// Common prefix and suffix first: most formatting is local.
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	ops := myers(a[pre:len(a)-suf], b[pre:len(b)-suf])
	// Offsets of old lines.
	offs := make([]int64, len(a)+1)
	for i, l := range a {
		offs[i+1] = offs[i] + int64(len(l))
	}
	var cs []editor.Change
	i, j := pre, pre
	for k := 0; k < len(ops); {
		if ops[k] == 'e' {
			i++
			j++
			k++
			continue
		}
		// A run of deletions and insertions becomes one change.
		start := i
		var ins bytes.Buffer
		for k < len(ops) && ops[k] != 'e' {
			if ops[k] == 'd' {
				i++
			} else {
				ins.WriteString(b[j])
				j++
			}
			k++
		}
		cs = append(cs, editor.Change{Off: offs[start], Del: offs[i] - offs[start], Ins: ins.Bytes()})
	}
	return cs
}

func splitLines(s []byte) []string {
	var out []string
	for line := range bytes.Lines(s) {
		out = append(out, string(line))
	}
	return out
}

// myers returns an edit script: 'e' keep, 'd' delete from a, 'i' insert
// from b. Beyond maxD differences it gives up on minimality and replaces
// the rest, bounding the cost. Each step keeps only the diagonals it
// reached, so memory grows with the square of the differences, not with
// the file size.
func myers(a, b []string) []byte {
	n, m := len(a), len(b)
	if n == 0 && m == 0 {
		return nil
	}
	const maxD = 4096
	limit := min(n+m, maxD)
	off := limit + 1
	v := make([]int, 2*limit+3)
	var trace [][]int // trace[d] holds v[off-d-1 : off+d+2] before step d
	for d := 0; d <= limit; d++ {
		trace = append(trace, slices.Clone(v[off-d-1:off+d+2]))
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || k != d && v[off+k-1] < v[off+k+1] {
				x = v[off+k+1]
			} else {
				x = v[off+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[off+k] = x
			if x >= n && y >= m {
				return backtrack(trace, n, m, d)
			}
		}
	}
	// Too different: delete all, insert all.
	out := make([]byte, 0, n+m)
	for range n {
		out = append(out, 'd')
	}
	for range m {
		out = append(out, 'i')
	}
	return out
}

func backtrack(trace [][]int, n, m, d int) []byte {
	x, y := n, m
	var rev []byte
	for ; d > 0; d-- {
		saved := trace[d] // diagonal k is at index k+d+1
		at := func(k int) int { return saved[k+d+1] }
		k := x - y
		var pk int
		if k == -d || k != d && at(k-1) < at(k+1) {
			pk = k + 1
		} else {
			pk = k - 1
		}
		px := at(pk)
		py := px - pk
		for x > px && y > py {
			rev = append(rev, 'e')
			x--
			y--
		}
		if x == px {
			rev = append(rev, 'i')
		} else {
			rev = append(rev, 'd')
		}
		x, y = px, py
	}
	for x > 0 && y > 0 {
		rev = append(rev, 'e')
		x--
		y--
	}
	slices.Reverse(rev)
	return rev
}
