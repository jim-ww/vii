// Package vimgrep adds vim's :vimgrep, searching files for a pattern
// into the quickfix list in the background, and :lvimgrep, into the
// window's location list (package loclist). Open buffers are searched as
// they are, not as saved.
package vimgrep

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/glob"
	"github.com/jim-ww/vii/loclist"
	"github.com/jim-ww/vii/text"
)

const (
	maxMatches = 100000
	maxFile    = 64 << 20
)

// Bundle installs :vimgrep (:vim) and :lvimgrep (:lv).
func Bundle() editor.Package {
	return editor.PackageFunc("vimgrep", func(e *editor.Editor) error {
		if err := e.Command(cmdVimgrep, "vimgrep", "vim"); err != nil {
			return err
		}
		if err := e.Command(cmdLocVimgrep, "lvimgrep", "lv"); err != nil {
			return err
		}
		e.CompleteArgs(editor.CompleteFiles, "vimgrep", "vim", "lvimgrep", "lv")
		return nil
	})
}

// parseGrepArgs splits ":vimgrep /pat/gj files" (or "pat files") into the
// pattern, its flags and the file patterns.
func parseGrepArgs(arg string) (pat, flags string, files []string, err error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return "", "", nil, fmt.Errorf("usage: vimgrep /pattern/[g][j] files")
	}
	r := arg[0]
	if r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= 0x80 {
		pat, rest, _ := strings.Cut(arg, " ")
		return pat, "", strings.Fields(rest), nil
	}
	end := -1
	for i := 1; i < len(arg); i++ {
		if arg[i] == '\\' {
			i++
			continue
		}
		if arg[i] == r {
			end = i
			break
		}
	}
	if end < 0 {
		return "", "", nil, fmt.Errorf("missing %c after the pattern", r)
	}
	pat = strings.ReplaceAll(arg[1:end], `\`+string(r), string(r))
	rest := arg[end+1:]
	i := 0
	for i < len(rest) && (rest[i] == 'g' || rest[i] == 'j') {
		i++
	}
	return pat, rest[:i], strings.Fields(rest[i:]), nil
}

// grepText appends the matches of re in data, from path, to items.
func grepText(items []editor.ListItem, re *regexp.Regexp, path string, data []byte, all bool) []editor.ListItem {
	if bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0 {
		return items // binary
	}
	for n := 1; len(data) > 0 && len(items) < maxMatches; n++ {
		line := data
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			line, data = data[:i], data[i+1:]
		} else {
			data = nil
		}
		line = bytes.TrimSuffix(line, []byte("\r"))
		var ms [][]int
		if all {
			ms = re.FindAllIndex(line, -1)
		} else if m := re.FindIndex(line); m != nil {
			ms = [][]int{m}
		}
		for _, m := range ms {
			items = append(items, editor.ListItem{
				Text: fmt.Sprintf("%s:%d: %s", path, n, strings.TrimSpace(string(line))),
				Loc:  &editor.Location{Path: path, Line: n, Col: m[0] + 1},
			})
		}
	}
	return items
}

// cmdVimgrep searches files into the quickfix list and goes to the first
// match, unless the j flag is given; g lists every match of a line.
var cmdVimgrep = editor.NewCommand("vimgrep", func(c *editor.Context) error {
	return search(c, func(c *editor.Context, items []editor.ListItem, jump bool) {
		c.Editor().SetQuickfix(items)
		if jump {
			editor.QuickfixCommands.GoTo(c, 0)
		} else {
			c.Message("%d matches in the quickfix list", len(items))
		}
	})
})

// cmdLocVimgrep is :vimgrep into the window's location list.
var cmdLocVimgrep = editor.NewCommand("lvimgrep", func(c *editor.Context) error {
	w := c.Window()
	return search(c, func(c *editor.Context, items []editor.ListItem, jump bool) {
		loclist.Set(w, items)
		if jump && c.Window() == w {
			loclist.Commands.GoTo(c, 0)
		} else {
			c.Message("%d matches in the location list", len(items))
		}
	})
})

// search runs a :vimgrep search and gives its matches to done.
func search(c *editor.Context, done func(c *editor.Context, items []editor.ListItem, jump bool)) error {
	e := c.Editor()
	pat, flags, files, err := parseGrepArgs(c.Args())
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("no files to search")
	}
	re, err := e.SearchRegexp(pat)
	if err != nil {
		return err
	}
	if e.FS == nil {
		return fmt.Errorf("no file access")
	}
	for i, f := range files {
		files[i] = e.ExpandHome(f)
	}
	fsys := e.FS
	open := map[string]text.Text{}
	for _, b := range e.Buffers() {
		if b.Path != "" {
			open[b.Path] = b.Text()
		}
	}
	all, jump := strings.Contains(flags, "g"), !strings.Contains(flags, "j")
	editor.Go(c, editor.TaskOptions{Name: "vimgrep", Source: "vimgrep", Key: "vimgrep", Timeout: -1},
		func(ctx context.Context, _ text.Text) ([]editor.ListItem, error) {
			var items []editor.ListItem
			seen := map[string]bool{}
			for _, f := range files {
				for _, path := range glob.Expand(fsys, f) {
					if seen[path] || len(items) >= maxMatches {
						continue
					}
					seen[path] = true
					if err := ctx.Err(); err != nil {
						return nil, err
					}
					var data []byte
					if t, ok := open[path]; ok {
						data, _ = t.Bytes(0, t.Size())
					} else {
						src, err := fsys.Open(path)
						if err != nil {
							continue
						}
						if src.Size() <= maxFile {
							data, _ = io.ReadAll(io.NewSectionReader(src, 0, src.Size()))
						}
						src.Close()
					}
					items = grepText(items, re, path, data, all)
				}
			}
			return items, nil
		},
		func(c *editor.Context, items []editor.ListItem, err error) {
			switch {
			case err != nil:
				c.Message("vimgrep: %v", err)
			case len(items) == 0:
				c.Message("no match: %s", pat)
			default:
				done(c, items, jump)
			}
		})
	return nil
}
