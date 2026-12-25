// Package git shows changes against HEAD as gutter signs, updated while
// typing, with hunk navigation, preview and reset, and line blame.
package git

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/jim-ww/vii/diff"
	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

// Keys are the default bindings; empty leaves one unbound.
type Keys struct {
	NextHunk, PrevHunk, Preview, Reset, Blame string
}

// Config configures the git package.
type Config struct {
	Keys Keys
	Git  string
	// Signs for added, changed and deleted lines, and their styles
	// (the theme's Added, Changed and Deleted if empty).
	Added, Changed, Deleted                string
	AddedStyle, ChangedStyle, DeletedStyle editor.Style
	// Delay after typing before signs update.
	Delay time.Duration
}

// Defaults returns the default configuration.
func Defaults() Config {
	return Config{
		Keys:  Keys{NextHunk: "]c", PrevHunk: "[c", Preview: "<Space>hp", Reset: "<Space>hr", Blame: "<Space>hb"},
		Git:   "git",
		Added: "▎", Changed: "▎", Deleted: "▁",
		Delay: 100 * time.Millisecond,
	}
}

// Source is the name git signs are set under, for editor.Signs{Sources}.
const Source = "git"

type state struct {
	base  []string // HEAD version, lines with their breaks; nil if untracked
	hunks []diff.Hunk
}

type gitPkg struct {
	cfg    Config
	states map[*editor.Buffer]*state
}

// Bundle installs git signs and commands.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs the package with this configuration.
func (cfg Config) Bundle() editor.Package {
	g := &gitPkg{cfg: cfg, states: map[*editor.Buffer]*state{}}
	return editor.PackageFunc("git", func(e *editor.Editor) error {
		e.Subscribe(g.event)
		for _, b := range e.Buffers() {
			g.load(e.Context(), b)
		}
		for _, a := range []struct {
			name, keys string
			fn         func(*editor.Context)
		}{
			{"next-hunk", cfg.Keys.NextHunk, func(c *editor.Context) { g.gotoHunk(c, true) }},
			{"prev-hunk", cfg.Keys.PrevHunk, func(c *editor.Context) { g.gotoHunk(c, false) }},
			{"preview-hunk", cfg.Keys.Preview, g.preview},
			{"reset-hunk", cfg.Keys.Reset, g.reset},
			{"blame", cfg.Keys.Blame, g.blame},
		} {
			if a.keys == "" {
				continue
			}
			fn := a.fn
			if err := e.Normal.Keys.Bind(a.keys, &editor.Action{Name: "git-" + a.name, NoRepeat: true, Fn: func(c *editor.Context, _ int) { fn(c) }}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (g *gitPkg) event(c *editor.Context, ev editor.Event) {
	switch ev := ev.(type) {
	case editor.BufferOpened:
		g.load(c, ev.Buffer)
	case editor.BufferSaved:
		g.load(c, ev.Buffer) // the file may now be tracked, or HEAD moved
	case editor.BufferClosed:
		delete(g.states, ev.Buffer)
	case editor.BufferChanged:
		if st := g.states[ev.Buffer]; st != nil && st.base != nil {
			b := ev.Buffer
			c.Debounce("git-signs", g.cfg.Delay, func(c *editor.Context) { g.update(c, b) })
		}
	}
}

// load reads the HEAD version of b's file in the background.
func (g *gitPkg) load(c *editor.Context, b *editor.Buffer) {
	if b.Path == "" {
		return
	}
	abs, _ := filepath.Abs(b.Path)
	dir, name := filepath.Split(abs)
	editor.Go(c, editor.TaskOptions{Name: "git show", Source: "git", Buffer: b, Key: "git-load"},
		func(ctx context.Context, _ text.Text) ([]byte, error) {
			full, err := exec.CommandContext(ctx, g.cfg.Git, "-C", dir, "ls-files", "--full-name", "--", name).Output()
			if err != nil || len(bytes.TrimSpace(full)) == 0 {
				return nil, nil // not in a repository, or untracked
			}
			out, err := exec.CommandContext(ctx, g.cfg.Git, "-C", dir, "show", "HEAD:"+strings.TrimSpace(string(full))).Output()
			if err != nil {
				return nil, nil // new file not committed yet
			}
			return out, nil
		},
		func(c *editor.Context, head []byte, err error) {
			if head == nil {
				delete(g.states, b)
				b.ClearDecorations(Source)
				return
			}
			g.states[b] = &state{base: lines(head)}
			g.update(c, b)
		})
}

func lines(b []byte) []string {
	var out []string
	for l := range bytes.Lines(b) {
		out = append(out, string(l))
	}
	return out
}

// update diffs the buffer against HEAD in the background and sets signs.
func (g *gitPkg) update(c *editor.Context, b *editor.Buffer) {
	st := g.states[b]
	if st == nil {
		return
	}
	base := st.base
	editor.Go(c, editor.TaskOptions{Name: "git diff", Source: "git", Buffer: b, Key: "git-diff", Policy: editor.DiscardIfChanged},
		func(ctx context.Context, t text.Text) ([]diff.Hunk, error) {
			src, err := t.Bytes(0, t.Size())
			if err != nil {
				return nil, err
			}
			return diff.Lines(base, lines(src)), nil
		},
		func(c *editor.Context, hunks []diff.Hunk, err error) {
			if err != nil || g.states[b] != st {
				return
			}
			st.hunks = hunks
			g.signs(c.Editor(), b, hunks)
		})
}

func (g *gitPkg) signs(e *editor.Editor, b *editor.Buffer, hunks []diff.Hunk) {
	t := b.Text()
	th := &e.Theme
	var decs []editor.Decoration
	sign := func(line int, s string, st editor.Style) {
		off, err := t.LineStart(int64(line))
		if err != nil {
			off = t.Size()
		}
		decs = append(decs, editor.Decoration{Kind: editor.Sign, Range: editor.Range{Start: off, End: off}, Text: s, Style: st})
	}
	for _, h := range hunks {
		switch {
		case h.NewLines == 0:
			sign(max(h.NewStart-1, 0), g.cfg.Deleted, editor.Or(g.cfg.DeletedStyle, th.Deleted))
		case h.OldLines == 0:
			for l := range h.NewLines {
				sign(h.NewStart+l, g.cfg.Added, editor.Or(g.cfg.AddedStyle, th.Added))
			}
		default:
			for l := range h.NewLines {
				sign(h.NewStart+l, g.cfg.Changed, editor.Or(g.cfg.ChangedStyle, th.Changed))
			}
		}
	}
	b.SetDecorations(Source, decs)
}

// hunkAt returns the hunk covering the cursor line.
func (g *gitPkg) hunkAt(c *editor.Context) (*state, diff.Hunk, bool) {
	st := g.states[c.Buffer()]
	if st == nil {
		return nil, diff.Hunk{}, false
	}
	line, _ := c.Text().LineOf(c.Window().Selections()[c.Window().Primary()].Head)
	for _, h := range st.hunks {
		end := h.NewStart + max(h.NewLines, 1)
		if int(line) >= h.NewStart-boolInt(h.NewLines == 0) && int(line) < end {
			return st, h, true
		}
	}
	return st, diff.Hunk{}, false
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (g *gitPkg) gotoHunk(c *editor.Context, forward bool) {
	st := g.states[c.Buffer()]
	if st == nil || len(st.hunks) == 0 {
		c.Message("no changes")
		return
	}
	t := c.Text()
	line, _ := t.LineOf(c.Window().Selections()[c.Window().Primary()].Head)
	target := -1
	if forward {
		for i, h := range st.hunks {
			if h.NewStart > int(line) {
				target = i
				break
			}
		}
		if target < 0 {
			target = 0
		}
	} else {
		for i := len(st.hunks) - 1; i >= 0; i-- {
			if st.hunks[i].NewStart < int(line) {
				target = i
				break
			}
		}
		if target < 0 {
			target = len(st.hunks) - 1
		}
	}
	off, err := t.LineStart(int64(st.hunks[target].NewStart))
	if err != nil {
		off = t.Size()
	}
	c.Jump(c.Buffer(), off)
}

func (g *gitPkg) preview(c *editor.Context) {
	st, h, ok := g.hunkAt(c)
	if !ok {
		c.Message("no change here")
		return
	}
	t := c.Text()
	var out []string
	for _, l := range st.base[h.OldStart : h.OldStart+h.OldLines] {
		out = append(out, "-"+strings.TrimRight(l, "\n"))
	}
	for l := h.NewStart; l < h.NewStart+h.NewLines; l++ {
		start, _ := t.LineStart(int64(l))
		b, _ := t.Bytes(start, editor.LineEnd(t, start)-start)
		out = append(out, "+"+string(b))
	}
	c.ShowInfo(&editor.Info{Lines: out, Title: fmt.Sprintf("hunk -%d,%d +%d,%d", h.OldStart+1, h.OldLines, h.NewStart+1, h.NewLines)})
}

// reset replaces the hunk under the cursor with the HEAD version.
func (g *gitPkg) reset(c *editor.Context) {
	st, h, ok := g.hunkAt(c)
	if !ok {
		c.Message("no change here")
		return
	}
	b := c.Buffer()
	t := b.Text()
	start, err := t.LineStart(int64(h.NewStart))
	if err != nil {
		start = t.Size()
	}
	end := start
	if h.NewLines > 0 {
		if e, err := t.LineStart(int64(h.NewStart + h.NewLines)); err == nil {
			end = e
		} else {
			end = t.Size()
		}
	}
	old := strings.Join(st.base[h.OldStart:h.OldStart+h.OldLines], "")
	b.Replace(start, end-start, []byte(old))
	b.Commit()
}

func (g *gitPkg) blame(c *editor.Context) {
	b := c.Buffer()
	if b.Path == "" {
		return
	}
	line, _ := c.Text().LineOf(c.Window().Selections()[c.Window().Primary()].Head)
	abs, _ := filepath.Abs(b.Path)
	dir, name := filepath.Split(abs)
	n := fmt.Sprint(line + 1)
	editor.Go(c, editor.TaskOptions{Name: "git blame", Source: "git", Buffer: b},
		func(ctx context.Context, t text.Text) (string, error) {
			src, err := t.Bytes(0, t.Size())
			if err != nil {
				return "", err
			}
			cmd := exec.CommandContext(ctx, g.cfg.Git, "-C", dir, "blame", "--porcelain", "-L", n+","+n, "--contents", "-", "--", name)
			cmd.Stdin = bytes.NewReader(src)
			out, err := cmd.Output()
			if err != nil {
				return "", fmt.Errorf("not tracked")
			}
			return blameSummary(out), nil
		},
		func(c *editor.Context, s string, err error) {
			if err != nil {
				c.Message("blame: %v", err)
				return
			}
			c.Message("%s", s)
		})
}

// blameSummary formats porcelain blame output as "hash author, date:
// summary".
func blameSummary(out []byte) string {
	var hash, author, summary string
	var when time.Time
	for i, l := range strings.Split(string(out), "\n") {
		switch {
		case i == 0:
			hash, _, _ = strings.Cut(l, " ")
		case strings.HasPrefix(l, "author "):
			author = strings.TrimPrefix(l, "author ")
		case strings.HasPrefix(l, "author-time "):
			var sec int64
			fmt.Sscan(strings.TrimPrefix(l, "author-time "), &sec)
			when = time.Unix(sec, 0)
		case strings.HasPrefix(l, "summary "):
			summary = strings.TrimPrefix(l, "summary ")
		}
	}
	if strings.Trim(hash, "0") == "" {
		return "not committed yet"
	}
	return fmt.Sprintf("%s %s, %s: %s", hash[:min(8, len(hash))], author, when.Format("2006-01-02"), summary)
}
