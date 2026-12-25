// Package format runs external formatters (gofumpt, biome, nixfmt, ruff
// …) on save and on demand, and trims trailing whitespace. Results are
// applied as a minimal line diff, so cursors, marks and undo history stay
// meaningful.
package format

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"

	"github.com/jim-ww/vii/diff"
	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/internal/toolout"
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

// Config configures formatting. Formatters are added with Add, usually
// by language packages.
type Config struct {
	// OnSave formats before writing.
	OnSave bool
	// TrimTrailingSpace removes blanks at line ends on save;
	// TrimFinalNewlines removes extra newlines at the end; FinalNewline
	// adds one where a non-empty file has none (vim's fixeol).
	TrimTrailingSpace bool
	TrimFinalNewlines bool
	FinalNewline      bool
	// Key formats the buffer without saving.
	Key string
}

// Defaults formats on save and trims, with no formatters.
func Defaults() Config {
	return Config{OnSave: true, TrimTrailingSpace: true, TrimFinalNewlines: true, FinalNewline: true, Key: ""}
}

type sharedKey struct{}

// Trim overrides the trimming settings for one buffer (.editorconfig's
// trim_trailing_whitespace and insert_final_newline); nil fields keep
// the Config's.
type Trim struct {
	TrimTrailingSpace, TrimFinalNewlines, FinalNewline *bool
}

type trimKey struct{}

// trims holds the buffers' Trim overrides, whether or not the package is
// installed yet.
func trims(e *editor.Editor) map[*editor.Buffer]Trim {
	return e.Shared(trimKey{}, func() any {
		m := map[*editor.Buffer]Trim{}
		e.Subscribe(func(_ *editor.Context, ev editor.Event) {
			if ev, ok := ev.(editor.BufferClosed); ok {
				delete(m, ev.Buffer)
			}
		})
		return m
	}).(map[*editor.Buffer]Trim)
}

// SetTrim sets b's trimming overrides.
func SetTrim(e *editor.Editor, b *editor.Buffer, t Trim) { trims(e)[b] = t }

// Bundle sets up formatting with cfg. It is only needed to change the
// defaults, and must come before packages that add formatters.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs the package with this configuration.
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("format", func(e *editor.Editor) error {
		if e.HasShared(sharedKey{}) {
			return errors.New("already set up with defaults: put format.Bundle before packages adding formatters")
		}
		return install(e, cfg)
	})
}

// Add registers a formatter. Formatters run in the order added; every one
// matching a buffer's language applies.
func Add(e *editor.Editor, f Formatter) {
	of(e).formatters = append(of(e).formatters, f)
}

func of(e *editor.Editor) *formatter {
	if !e.HasShared(sharedKey{}) {
		e.Use(editor.PackageFunc("format", func(e *editor.Editor) error { return install(e, Defaults()) }))
	}
	return e.Shared(sharedKey{}, nil).(*formatter)
}

func install(e *editor.Editor, cfg Config) error {
	f := &formatter{cfg: cfg, trims: trims(e)}
	e.Shared(sharedKey{}, func() any { return f })
	e.AddHealthCheck("format", func(c *editor.Context) []string {
		var lines []string
		for _, fm := range f.matching(c.Buffer()) {
			lines = append(lines, fmt.Sprintf("%-20s %s", fm.Name, toolout.Health(fm.Command, c.Buffer().Path)))
		}
		if len(lines) > 0 && !cfg.OnSave {
			lines = append(lines, "(not on save: format OnSave is off)")
		}
		return lines
	})
	e.AddSaveHook("format", f.saveHook)
	run := func(c *editor.Context, _ int) { f.format(c, c.Buffer(), func() {}) }
	if err := e.Command(&editor.Action{Name: "fmt", Fn: run}, "fmt"); err != nil {
		return err
	}
	if cfg.Key != "" {
		return e.Normal.Keys.Bind(cfg.Key, &editor.Action{Name: "fmt", Fn: run})
	}
	return nil
}

type formatter struct {
	cfg        Config
	formatters []Formatter
	trims      map[*editor.Buffer]Trim
}

// trimFor returns the trimming settings for b: the Config's with b's
// overrides.
func (f *formatter) trimFor(b *editor.Buffer) (space, finals, final bool) {
	space, finals, final = f.cfg.TrimTrailingSpace, f.cfg.TrimFinalNewlines, f.cfg.FinalNewline
	t := f.trims[b]
	if t.TrimTrailingSpace != nil {
		space = *t.TrimTrailingSpace
	}
	if t.TrimFinalNewlines != nil {
		finals = *t.TrimFinalNewlines
	}
	if t.FinalNewline != nil {
		final = *t.FinalNewline
	}
	return
}

func (f *formatter) matching(b *editor.Buffer) []Formatter {
	if b.Language() == nil || b.Path == "" {
		return nil
	}
	abs, _ := filepath.Abs(b.Path)
	var out []Formatter
	for _, fm := range f.formatters {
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
	fms := f.matching(b)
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
	if len(argv) == 0 {
		return nil, errors.New("no command")
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = filepath.Dir(path)
	cmd.Env = append(os.Environ(), fm.Env...)
	cmd.Stdin = bytes.NewReader(src)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := toolout.Summary(stderr.String(), path); msg != "" {
			return nil, errors.New(msg)
		}
		return nil, fmt.Errorf("could not format (%v)", err)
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
	space, finals, final := f.trimFor(b)
	if !space && !finals && !final {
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
	if space {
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
	if finals {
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
	if final && len(src) > 0 && src[len(src)-1] != '\n' {
		nl := "\n"
		if i := bytes.IndexByte(src, '\n'); i > 0 && src[i-1] == '\r' {
			nl = "\r\n"
		}
		cs = append(cs, editor.Change{Off: int64(len(src)), Ins: []byte(nl)})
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
	ops := diff.Ops(a[pre:len(a)-suf], b[pre:len(b)-suf])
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
