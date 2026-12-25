// Package pick provides pickers: files, live grep (ripgrep), the word
// under the cursor, buffers and lines, each with a preview.
package pick

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

// Keys are the default bindings; empty leaves a picker unbound.
type Keys struct {
	Files, Grep, Word, Buffers, Lines string
}

// Config configures the pickers.
type Config struct {
	Keys Keys
	// Rg is the ripgrep command; Git the git command.
	Rg, Git string
	// Ignore lists directory names skipped when listing files outside
	// git.
	Ignore []string
	// PreviewLines is how many lines around a match the preview reads.
	PreviewLines int
}

// Defaults returns the default configuration.
func Defaults() Config {
	return Config{
		Keys:         Keys{Files: "<Space>sf", Grep: "<Space>sg", Word: "<Space>sw", Buffers: "<Space>sb", Lines: "<Space>/"},
		Rg:           "rg",
		Git:          "git",
		Ignore:       []string{".git", "node_modules", ".direnv", "result", "vendor", "target", "dist", "build"},
		PreviewLines: 40,
	}
}

type picker struct{ cfg Config }

// Bundle installs the pickers.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs the package with this configuration.
func (cfg Config) Bundle() editor.Package {
	p := &picker{cfg}
	return editor.PackageFunc("pick", func(e *editor.Editor) error {
		// Each picker is an action named pick-<name>, a command <name>
		// and optionally a key.
		for _, pk := range []struct {
			name, keys string
			fn         func(*editor.Context)
		}{
			{"files", cfg.Keys.Files, p.files}, {"grep", cfg.Keys.Grep, p.grep}, {"word", cfg.Keys.Word, p.word},
			{"buffers", cfg.Keys.Buffers, p.buffers}, {"lines", cfg.Keys.Lines, p.lines},
		} {
			fn := pk.fn
			a := &editor.Action{Name: "pick-" + pk.name, NoRepeat: true, Fn: func(c *editor.Context, _ int) { fn(c) }}
			if err := e.Command(a, pk.name); err != nil {
				return err
			}
			if pk.keys != "" {
				if err := e.Normal.Keys.Bind(pk.keys, a); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// root returns the project root: the git top level, else the working
// directory.
func (p *picker) root() string {
	out, err := exec.Command(p.cfg.Git, "rev-parse", "--show-toplevel").Output()
	if err == nil {
		return strings.TrimSpace(string(out))
	}
	wd, _ := os.Getwd()
	return wd
}

// listFiles returns paths relative to root: tracked and untracked
// non-ignored files from git, or a directory walk.
func (p *picker) listFiles(ctx context.Context, root string) ([]string, error) {
	cmd := exec.CommandContext(ctx, p.cfg.Git, "-C", root, "ls-files", "--cached", "--others", "--exclude-standard", "-z")
	if out, err := cmd.Output(); err == nil {
		var files []string
		for f := range bytes.SplitSeq(out, []byte{0}) {
			if len(f) > 0 {
				files = append(files, string(f))
			}
		}
		return files, nil
	}
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() {
			for _, ig := range p.cfg.Ignore {
				if d.Name() == ig && path != root {
					return filepath.SkipDir
				}
			}
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		files = append(files, rel)
		return nil
	})
	return files, err
}

// rel returns path relative to the working directory when inside it.
func rel(path string) string {
	wd, _ := os.Getwd()
	if r, err := filepath.Rel(wd, path); err == nil && !strings.HasPrefix(r, "..") {
		return r
	}
	return path
}

// preview reads lines around line (0-based) of a file, from its buffer
// if open.
func (p *picker) preview(e *editor.Editor, path string, line int64) ([]string, int) {
	if b := e.FindBuffer(rel(path)); b != nil {
		return editor.FilePreview(b.Text(), line, p.cfg.PreviewLines/2)
	}
	f, err := os.Open(path)
	if err != nil {
		return []string{err.Error()}, -1
	}
	defer f.Close()
	// Read up to the lines needed, at most 1MB.
	var buf bytes.Buffer
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	want := line + int64(p.cfg.PreviewLines)
	for n := int64(0); n <= want && sc.Scan() && buf.Len() < 1<<20; n++ {
		buf.Write(sc.Bytes())
		buf.WriteByte('\n')
	}
	return editor.FilePreview(text.FromBytes(buf.Bytes()), line, p.cfg.PreviewLines/2)
}

func (p *picker) open(c *editor.Context, path string, line, col int64) {
	b, err := c.Editor().OpenFile(rel(path))
	if err != nil {
		c.Message("%v", err)
		return
	}
	t := b.Text()
	off, err := t.LineStart(line)
	if err != nil {
		off = 0
	}
	c.Jump(b, min(off+col, editor.LineEnd(t, off)))
}

func (p *picker) files(c *editor.Context) {
	editor.Go(c, editor.TaskOptions{Name: "list files", Source: "pick", Key: "pick-files"},
		func(ctx context.Context, _ text.Text) ([]editor.ListItem, error) {
			root := p.root()
			files, err := p.listFiles(ctx, root)
			items := make([]editor.ListItem, len(files))
			for i, f := range files {
				items[i] = editor.ListItem{Text: f, Value: filepath.Join(root, f)}
			}
			return items, err
		},
		func(c *editor.Context, items []editor.ListItem, err error) {
			if err != nil {
				c.Message("files: %v", err)
				return
			}
			c.Pick(&editor.Picker{
				Title:   "files",
				Items:   items,
				Preview: func(it editor.ListItem) ([]string, int) { return p.preview(c.Editor(), it.Value.(string), 0) },
				Accept:  func(c *editor.Context, it editor.ListItem) { p.open(c, it.Value.(string), 0, 0) },
			})
		})
}

type match struct {
	path      string
	line, col int64
}

// grepPicker runs ripgrep for each query.
func (p *picker) grepPicker(c *editor.Context, title, query string, fixed bool) {
	root := sync.OnceValue(p.root) // found off the main loop
	c.Pick(&editor.Picker{
		Title: title,
		Query: query,
		Source: func(ctx context.Context, q string, emit func([]editor.ListItem)) error {
			if strings.TrimSpace(q) == "" {
				return nil
			}
			root := root()
			args := []string{"--vimgrep", "--smart-case", "--max-columns", "300", "--max-columns-preview"}
			if fixed {
				args = append(args, "--fixed-strings", "--word-regexp")
			}
			args = append(args, "--", q, root)
			cmd := exec.CommandContext(ctx, p.cfg.Rg, args...)
			out, err := cmd.StdoutPipe()
			if err != nil {
				return err
			}
			if err := cmd.Start(); err != nil {
				return err
			}
			sc := bufio.NewScanner(out)
			sc.Buffer(make([]byte, 64<<10), 1<<20)
			var batch []editor.ListItem
			for sc.Scan() {
				if it, ok := parseVimgrep(sc.Text(), root); ok {
					batch = append(batch, it)
				}
				if len(batch) == 256 {
					emit(batch)
					batch = nil
				}
			}
			if len(batch) > 0 {
				emit(batch)
			}
			cmd.Wait()
			return nil
		},
		Preview: func(it editor.ListItem) ([]string, int) {
			m := it.Value.(match)
			return p.preview(c.Editor(), m.path, m.line)
		},
		Accept: func(c *editor.Context, it editor.ListItem) {
			m := it.Value.(match)
			p.open(c, m.path, m.line, m.col)
		},
	})
}

// parseVimgrep parses "path:line:col:text".
func parseVimgrep(s, root string) (editor.ListItem, bool) {
	parts := strings.SplitN(s, ":", 4)
	if len(parts) < 4 {
		return editor.ListItem{}, false
	}
	line, err1 := strconv.ParseInt(parts[1], 10, 64)
	col, err2 := strconv.ParseInt(parts[2], 10, 64)
	if err1 != nil || err2 != nil {
		return editor.ListItem{}, false
	}
	path := parts[0]
	shown := path
	if r, err := filepath.Rel(root, path); err == nil {
		shown = r
	}
	return editor.ListItem{
		Text:  fmt.Sprintf("%s:%d: %s", shown, line, strings.TrimSpace(parts[3])),
		Value: match{path, line - 1, col - 1},
		Loc:   &editor.Location{Path: path, Line: int(line), Col: int(col)},
	}, true
}

func (p *picker) grep(c *editor.Context) { p.grepPicker(c, "grep", "", false) }

func (p *picker) word(c *editor.Context) {
	t := c.Text()
	r := editor.WordAt(t, c.Window().Selections()[c.Window().Primary()].Head)
	w, _ := t.Bytes(r.Start, r.End-r.Start)
	if len(w) == 0 {
		c.Message("no word under cursor")
		return
	}
	p.grepPicker(c, "grep word", string(w), true)
}

func (p *picker) buffers(c *editor.Context) {
	var items []editor.ListItem
	for _, b := range c.Editor().Buffers() {
		detail := ""
		if b.Modified() {
			detail = "[+]"
		}
		items = append(items, editor.ListItem{Text: b.DisplayName(), Detail: detail, Value: b})
	}
	c.Pick(&editor.Picker{
		Title: "buffers",
		Items: items,
		Preview: func(it editor.ListItem) ([]string, int) {
			return editor.FilePreview(it.Value.(*editor.Buffer).Text(), 0, p.cfg.PreviewLines/2)
		},
		Accept: func(c *editor.Context, it editor.ListItem) { c.Editor().Show(c.Window(), it.Value.(*editor.Buffer)) },
	})
}

// lines picks a line of the current buffer (up to 200k lines).
func (p *picker) lines(c *editor.Context) {
	b := c.Buffer()
	t := b.Text()
	data, err := t.Bytes(0, min(t.Size(), 64<<20))
	if err != nil {
		c.Message("%v", err)
		return
	}
	var items []editor.ListItem
	var off int64
	for i, line := range bytes.Split(data, []byte("\n")) {
		if i >= 200000 {
			break
		}
		if len(bytes.TrimSpace(line)) > 0 {
			it := editor.ListItem{Text: fmt.Sprintf("%d: %s", i+1, bytes.TrimSpace(line)), Value: off}
			if b.Path != "" {
				it.Loc = &editor.Location{Path: b.Path, Line: i + 1}
			}
			items = append(items, it)
		}
		off += int64(len(line)) + 1
	}
	c.Pick(&editor.Picker{
		Title: "lines",
		Items: items,
		Preview: func(it editor.ListItem) ([]string, int) {
			line, _ := t.LineOf(it.Value.(int64))
			return editor.FilePreview(t, line, p.cfg.PreviewLines/2)
		},
		Accept: func(c *editor.Context, it editor.ListItem) { c.Jump(b, it.Value.(int64)) },
	})
}
