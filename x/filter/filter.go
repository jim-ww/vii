// Package filter runs text through shell commands, as vim's ! does:
// !{motion} and visual ! prompt for a command and replace the text with
// its output, :{range}!cmd filters lines, and :!cmd without a range runs
// a command and shows what it printed. :|cmd filters each selection
// (vis), :r !cmd and :w !cmd read from and write to commands, and :make
// puts the places in a build's output in the quickfix list.
package filter

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

// Config configures the package.
type Config struct {
	// Key is the filter operator; empty leaves it unbound.
	Key string
	// Make is the command :make runs, with its arguments after it.
	Make string
	// Shell runs the commands ($SHELL -c, or sh).
	Shell string
	// Timeout bounds a command.
	Timeout time.Duration
}

// Defaults binds ! and runs commands with $SHELL for up to 30 seconds.
func Defaults() Config {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "sh"
	}
	return Config{Key: "!", Make: "make", Shell: shell, Timeout: 30 * time.Second}
}

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs this configuration.
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("filter", func(e *editor.Editor) error {
		var history []string
		op := &editor.Operator{Name: "filter", Fn: func(c *editor.Context, ranges []editor.Range, linewise bool) {
			c.Prompt("!", &history, func(c *editor.Context, cmd string) {
				if strings.TrimSpace(cmd) != "" {
					cfg.filter(c, ranges, cmd)
				}
			})
		}}
		if cfg.Key != "" {
			if err := e.Operator(cfg.Key, op); err != nil {
				return err
			}
		}
		e.SetReadCommand(func(c *editor.Context, cmd string) error {
			cfg.read(c, cmd)
			return nil
		})
		e.SetWriteCommand(func(c *editor.Context, cmd string, r editor.Range) error {
			cfg.write(c, cmd, r)
			return nil
		})
		// :|cmd filters each selection, or the range's lines, or the
		// whole text, through cmd (vis).
		if err := e.Command(&editor.Action{Name: "pipe", NoRepeat: true, Fn: func(c *editor.Context, _ int) {
			cmd, err := c.FileArg()
			if err != nil || strings.TrimSpace(cmd) == "" {
				c.Message("usage: :|command")
				return
			}
			var ranges []editor.Range
			if c.FromVisual() {
				ranges = c.TakeSelections()
			} else {
				t := c.Text()
				first, last := int64(0), int64(-1)
				if r, ok := c.Lines(); ok {
					first, last = r.First, r.Last
				}
				start, _ := t.LineStart(first)
				end := t.Size()
				if last >= 0 {
					if next, err := t.LineStart(last + 1); err == nil {
						end = next
					}
				}
				ranges = []editor.Range{{Start: start, End: end}}
			}
			cfg.filter(c, ranges, cmd)
		}}, "|"); err != nil {
			return err
		}
		if err := e.Command(&editor.Action{Name: "make", NoRepeat: true, Fn: func(c *editor.Context, _ int) {
			cfg.make(c, c.Args(), c.Bang())
		}}, "make", "mak"); err != nil {
			return err
		}
		return e.Command(&editor.Action{Name: "shell", NoRepeat: true, Fn: func(c *editor.Context, _ int) {
			cmd, err := c.FileArg() // :!go run %
			if err != nil {
				c.Message("%v", err)
				return
			}
			if cmd == "" {
				c.Message("usage: :!command, or :range!command to filter lines")
				return
			}
			if r, ok := c.Lines(); ok {
				t := c.Text()
				start, _ := t.LineStart(r.First)
				end := t.Size()
				if next, err := t.LineStart(r.Last + 1); err == nil {
					end = next
				}
				cfg.filter(c, []editor.Range{{Start: start, End: end}}, cmd)
				return
			}
			cfg.show(c, cmd)
		}}, "!")
	})
}

func (cfg Config) run(ctx context.Context, cmd string, stdin []byte) ([]byte, error) {
	x := exec.CommandContext(ctx, cfg.Shell, "-c", cmd)
	x.Stdin = bytes.NewReader(stdin)
	var stderr bytes.Buffer
	x.Stderr = &stderr
	out, err := x.Output()
	if err != nil && stderr.Len() > 0 {
		first, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\n")
		return out, &cmdError{err, first}
	}
	return out, err
}

type cmdError struct {
	err error
	msg string
}

func (e *cmdError) Error() string { return e.msg + " (" + e.err.Error() + ")" }

// filter replaces each range with the command's output for it, in the
// background; the buffer must not change meanwhile.
func (cfg Config) filter(c *editor.Context, ranges []editor.Range, cmd string) {
	b := c.Buffer()
	version := b.Version()
	editor.Go(c, editor.TaskOptions{Name: "filter " + cmd, Source: "filter", Buffer: b, Timeout: cfg.Timeout},
		func(ctx context.Context, t text.Text) ([][]byte, error) {
			outs := make([][]byte, len(ranges))
			for i, r := range ranges {
				in, err := t.Bytes(r.Start, r.End-r.Start)
				if err != nil {
					return nil, err
				}
				out, err := cfg.run(ctx, cmd, in)
				if err != nil {
					return nil, err
				}
				// A filtered block keeps its final line break.
				if bytes.HasSuffix(in, []byte("\n")) && !bytes.HasSuffix(out, []byte("\n")) {
					out = append(out, '\n')
				}
				outs[i] = out
			}
			return outs, nil
		},
		func(c *editor.Context, outs [][]byte, err error) {
			if err != nil {
				c.Message("!%s: %v", cmd, err)
				return
			}
			if b.Version() != version {
				c.Message("!%s: the buffer changed meanwhile; nothing replaced", cmd)
				return
			}
			cs := make([]editor.Change, len(ranges))
			for i, r := range ranges {
				cs[i] = editor.Change{Off: r.Start, Del: r.End - r.Start, Ins: outs[i]}
			}
			b.ReplaceMany(cs)
			b.Commit()
			c.Window().SetSelections([]editor.Selection{editor.Cursor(ranges[0].Start)}, 0)
		})
}

// show runs a command and shows its output.
func (cfg Config) show(c *editor.Context, cmd string) {
	editor.Go(c, editor.TaskOptions{Name: "!" + cmd, Source: "filter", Timeout: cfg.Timeout},
		func(ctx context.Context, _ text.Text) ([]byte, error) {
			x := exec.CommandContext(ctx, cfg.Shell, "-c", cmd)
			return x.CombinedOutput()
		},
		func(c *editor.Context, out []byte, err error) {
			lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
			if err != nil {
				lines = append(lines, "", err.Error())
			}
			c.ShowInfo(&editor.Info{Lines: lines, Title: "!" + cmd})
		})
}

// write runs a command with the text of r as its input and shows its
// output (:w !cmd).
func (cfg Config) write(c *editor.Context, cmd string, r editor.Range) {
	editor.Go(c, editor.TaskOptions{Name: "w !" + cmd, Source: "filter", Buffer: c.Buffer(), Timeout: cfg.Timeout},
		func(ctx context.Context, t text.Text) ([]byte, error) {
			in, err := t.Bytes(r.Start, r.End-r.Start)
			if err != nil {
				return nil, err
			}
			x := exec.CommandContext(ctx, cfg.Shell, "-c", cmd)
			x.Stdin = bytes.NewReader(in)
			return x.CombinedOutput()
		},
		func(c *editor.Context, out []byte, err error) {
			lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
			if err != nil {
				lines = append(lines, "", err.Error())
			}
			c.ShowInfo(&editor.Info{Lines: lines, Title: "w !" + cmd})
		})
}

// errorLine matches compiler and linter output: file:line[:col]: text.
var errorLine = regexp.MustCompile(`^\s*([^\s:][^:]*):(\d+):(?:(\d+):)?\s*(.*)$`)

// make runs cfg.Make with args and puts the places in its output in the
// quickfix list, going to the first unless bang (:make).
func (cfg Config) make(c *editor.Context, args string, bang bool) {
	cmd := strings.TrimSpace(cfg.Make + " " + args)
	c.Message(":!%s", cmd)
	editor.Go(c, editor.TaskOptions{Name: "make", Source: "filter", Key: "make", Timeout: cfg.Timeout},
		func(ctx context.Context, _ text.Text) ([]byte, error) {
			x := exec.CommandContext(ctx, cfg.Shell, "-c", cmd)
			return x.CombinedOutput()
		},
		func(c *editor.Context, out []byte, err error) {
			var items []editor.ListItem
			for _, l := range strings.Split(string(out), "\n") {
				m := errorLine.FindStringSubmatch(l)
				if m == nil {
					continue
				}
				line, _ := strconv.Atoi(m[2])
				col, _ := strconv.Atoi(m[3])
				items = append(items, editor.ListItem{
					Text: fmt.Sprintf("%s:%d: %s", m[1], line, m[4]),
					Loc:  &editor.Location{Path: m[1], Line: line, Col: col},
				})
			}
			if len(items) == 0 {
				if err != nil {
					lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
					c.ShowInfo(&editor.Info{Lines: append(lines, "", err.Error()), Title: cmd})
					return
				}
				c.Message("%s: done", cmd)
				return
			}
			c.Editor().SetQuickfix(items)
			if !bang {
				c.Execute("cfirst")
			}
			c.Message("%s: %d places in the quickfix list", cmd, len(items))
		})
}

// read inserts a command's output below the cursor line (:r !cmd).
func (cfg Config) read(c *editor.Context, cmd string) {
	editor.Go(c, editor.TaskOptions{Name: "r !" + cmd, Source: "filter", Timeout: cfg.Timeout},
		func(ctx context.Context, _ text.Text) ([]byte, error) {
			return cfg.run(ctx, cmd, nil)
		},
		func(c *editor.Context, out []byte, err error) {
			if err != nil {
				c.Message("r !%s: %v", cmd, err)
				return
			}
			if err := c.InsertBelow(string(out)); err != nil {
				c.Message("%v", err)
			}
			c.Buffer().Commit()
		})
}
