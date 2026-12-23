// Package delve debugs and tests Go code: breakpoints kept with the text
// as you edit, delve started on them, and go test for the test at the
// cursor or the whole project. Delve and go test take over the terminal
// while they run.
package delve

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
	"github.com/jim-ww/vii/x/run"
)

// Keys are the bindings; empty leaves one unbound.
type Keys struct {
	Toggle, Condition, Debug, Test, TestAll string
}

// Config configures the package.
type Config struct {
	Keys Keys
	// Dlv and Go are the commands.
	Dlv, Go string
	// Sign marks breakpoint lines; Style is the theme's Error if empty.
	Sign  string
	Style editor.Style
}

// Defaults: <Space>b toggles a breakpoint, <Space>B sets a condition,
// <F5> debugs, <Space>gt tests at the cursor, <Space>gT tests all.
func Defaults() Config {
	return Config{
		Keys: Keys{Toggle: "<Space>b", Condition: "<Space>B", Debug: "<F5>", Test: "<Space>gt", TestAll: "<Space>gT"},
		Dlv:  "dlv", Go: "go", Sign: "●",
	}
}

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

type breakpoint struct {
	mark text.Mark
	cond string
}

type debugger struct {
	cfg Config
	bps map[*editor.Buffer][]*breakpoint
}

// Source is the decoration source of breakpoint signs.
const Source = "breakpoints"

// Bundle installs this configuration.
func (cfg Config) Bundle() editor.Package { return newDebugger(cfg).pkg() }

func newDebugger(cfg Config) *debugger {
	return &debugger{cfg: cfg, bps: map[*editor.Buffer][]*breakpoint{}}
}

func (d *debugger) pkg() editor.Package {
	cfg := d.cfg
	return editor.PackageFunc("delve", func(e *editor.Editor) error {
		e.Subscribe(func(c *editor.Context, ev editor.Event) {
			if closed, ok := ev.(editor.BufferClosed); ok {
				delete(d.bps, closed.Buffer)
			}
		})
		for keys, a := range map[string]*editor.Action{
			cfg.Keys.Toggle:    {Name: "breakpoint-toggle", NoRepeat: true, Fn: func(c *editor.Context, _ int) { d.toggle(c, "") }},
			cfg.Keys.Condition: {Name: "breakpoint-condition", NoRepeat: true, Fn: func(c *editor.Context, _ int) { d.condition(c) }},
			cfg.Keys.Debug:     {Name: "debug", NoRepeat: true, Fn: func(c *editor.Context, _ int) { d.debug(c) }},
			cfg.Keys.Test:      {Name: "go-test", NoRepeat: true, Fn: func(c *editor.Context, _ int) { d.test(c, false) }},
			cfg.Keys.TestAll:   {Name: "go-test-all", NoRepeat: true, Fn: func(c *editor.Context, _ int) { d.test(c, true) }},
		} {
			if keys == "" {
				continue
			}
			if err := e.Normal.Keys.Bind(keys, a); err != nil {
				return err
			}
		}
		return nil
	})
}

func isGo(b *editor.Buffer) bool {
	return b.Path != "" && strings.HasSuffix(b.Path, ".go")
}

// line returns the line start of off.
func lineOf(t text.Text, off int64) int64 {
	l, _ := t.LineOf(off)
	return l
}

// find returns the index of the breakpoint on line, or -1.
func (d *debugger) find(b *editor.Buffer, line int64) int {
	t := b.Text()
	for i, bp := range d.bps[b] {
		if off, ok := b.Marks().Get(bp.mark); ok && lineOf(t, off) == line {
			return i
		}
	}
	return -1
}

// toggle adds a breakpoint on the cursor line (with cond), or removes it.
func (d *debugger) toggle(c *editor.Context, cond string) {
	b := c.Buffer()
	if !isGo(b) {
		c.Message("breakpoints are for Go files")
		return
	}
	t := b.Text()
	line := lineOf(t, c.Window().Selections()[c.Window().Primary()].Head)
	if i := d.find(b, line); i >= 0 {
		if cond == "" {
			b.Marks().Remove(d.bps[b][i].mark)
			d.bps[b] = slices.Delete(d.bps[b], i, i+1)
		} else {
			d.bps[b][i].cond = cond
		}
	} else {
		start, _ := t.LineStart(line)
		d.bps[b] = append(d.bps[b], &breakpoint{mark: b.Marks().Add(start, text.Left), cond: cond})
	}
	d.show(c, b)
}

func (d *debugger) condition(c *editor.Context) {
	c.Prompt("break if: ", nil, func(c *editor.Context, cond string) {
		if strings.TrimSpace(cond) != "" {
			d.toggle(c, strings.TrimSpace(cond))
		}
	})
}

// show sets the breakpoint signs.
func (d *debugger) show(c *editor.Context, b *editor.Buffer) {
	st := editor.Or(d.cfg.Style, c.Editor().Theme.Error)
	var ds []editor.Decoration
	for _, bp := range d.bps[b] {
		if off, ok := b.Marks().Get(bp.mark); ok {
			ds = append(ds, editor.Decoration{Kind: editor.Sign, Range: editor.Range{Start: off, End: off}, Text: d.cfg.Sign, Style: st, Priority: 20})
		}
	}
	b.SetDecorations(Source, ds)
}

var testFunc = regexp.MustCompile(`^func (Test\w*)\(`)

// enclosingTest returns the name of the test function around off.
func enclosingTest(t text.Text, off int64) string {
	for line := lineOf(t, off); line >= 0; line-- {
		start, err := t.LineStart(line)
		if err != nil {
			break
		}
		end := editor.LineEnd(t, start)
		b, _ := t.Bytes(start, min(end-start, 512))
		if m := testFunc.FindSubmatch(b); m != nil {
			return string(m[1])
		}
	}
	return ""
}

// script writes delve's init script: the breakpoints of the open Go
// buffers, then continue.
func (d *debugger) script(e *editor.Editor) (string, error) {
	var sb strings.Builder
	n := 0
	for _, b := range e.Buffers() {
		abs, _ := filepath.Abs(b.Path)
		t := b.Text()
		for _, bp := range d.bps[b] {
			off, ok := b.Marks().Get(bp.mark)
			if !ok {
				continue
			}
			n++
			fmt.Fprintf(&sb, "break %s:%d\n", abs, lineOf(t, off)+1)
			if bp.cond != "" {
				fmt.Fprintf(&sb, "condition %d %s\n", n, bp.cond)
			}
		}
	}
	sb.WriteString("continue\n")
	// Left in the temporary directory: delve reads it after starting.
	f, err := os.CreateTemp("", "vii-dlv-*.init")
	if err != nil {
		return "", err
	}
	defer f.Close()
	_, err = f.WriteString(sb.String())
	return f.Name(), err
}

func (d *debugger) debug(c *editor.Context) {
	b := c.Buffer()
	if !isGo(b) {
		c.Message("debugging is for Go files")
		return
	}
	script, err := d.script(c.Editor())
	if err != nil {
		c.Message("%v", err)
		return
	}
	args := []string{d.cfg.Dlv, "debug", "--init", script, "{dir}"}
	if strings.HasSuffix(b.Path, "_test.go") {
		args = []string{d.cfg.Dlv, "test", "--init", script, "{dir}"}
		if name := enclosingTest(b.Text(), c.Window().Selections()[c.Window().Primary()].Head); name != "" {
			args = append(args, "--", "-test.run", "^"+name+"$")
		}
	}
	run.Run(c, run.Command{Args: args, Dir: "dir", Save: true})
}

func (d *debugger) test(c *editor.Context, all bool) {
	b := c.Buffer()
	if all {
		run.Run(c, run.Command{Args: []string{d.cfg.Go, "test", "./..."}, Dir: "root", Wait: true, Save: true})
		return
	}
	if !isGo(b) {
		c.Message("go test needs a Go file")
		return
	}
	args := []string{d.cfg.Go, "test", "-v"}
	if name := enclosingTest(b.Text(), c.Window().Selections()[c.Window().Primary()].Head); name != "" {
		args = append(args, "-run", "^"+name+"$")
	}
	run.Run(c, run.Command{Args: append(args, "."), Dir: "dir", Wait: true, Save: true})
}
