package editor

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/jim-ww/vii/text"
)

// :vimgrep searches files for a pattern into the quickfix list, in the
// background. Open buffers are searched as they are, not as saved.

const (
	maxGrepMatches = 100000
	maxGrepFile    = 64 << 20
)

// parseGrepArgs splits ":vimgrep /pat/gj files" (or "pat files") into the
// pattern, its flags and the file patterns.
func parseGrepArgs(arg string) (pat, flags string, files []string, err error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return "", "", nil, errorf("usage: vimgrep /pattern/[g][j] files")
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
		return "", "", nil, errorf("missing %c after the pattern", r)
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
func grepText(items []ListItem, re *regexp.Regexp, path string, data []byte, all bool) []ListItem {
	if bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0 {
		return items // binary
	}
	for n := 1; len(data) > 0 && len(items) < maxGrepMatches; n++ {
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
			items = append(items, ListItem{
				Text: fmt.Sprintf("%s:%d: %s", path, n, strings.TrimSpace(string(line))),
				Loc:  &Location{Path: path, Line: n, Col: m[0] + 1},
			})
		}
	}
	return items
}

// CmdVimgrep searches files into the quickfix list and goes to the first
// match, unless the j flag is given; g lists every match of a line.
var CmdVimgrep = cmd("vimgrep", func(c *Context) error {
	return c.vimgrep(func(c *Context, items []ListItem, jump bool) {
		c.e.SetQuickfix(items)
		if jump {
			quickfixKind.goTo(c, 0)
		} else {
			c.Message("%d matches in the quickfix list", len(items))
		}
	})
})

// vimgrep runs a :vimgrep search and gives its matches to done.
func (c *Context) vimgrep(done func(c *Context, items []ListItem, jump bool)) error {
	e := c.e
	pat, flags, files, err := parseGrepArgs(c.Args())
	if err != nil {
		return err
	}
	if pat == "" {
		pat = e.lastPattern
	}
	if pat == "" {
		return errorf("no previous pattern")
	}
	if len(files) == 0 {
		return errorf("no files to search")
	}
	if e.IgnoreCase && !(e.SmartCase && hasUpper(pat)) {
		pat = "(?i)" + pat
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		return err
	}
	if e.FS == nil {
		return errorf("no file access")
	}
	for i, f := range files {
		files[i] = e.ExpandHome(f)
	}
	fsys := e.FS
	open := map[string]text.Text{}
	for _, b := range e.buffers {
		if b.Path != "" {
			open[b.Path] = b.Text()
		}
	}
	all, jump := strings.Contains(flags, "g"), !strings.Contains(flags, "j")
	Go(c, TaskOptions{Name: "vimgrep", Source: "vimgrep", Key: "vimgrep", Timeout: -1},
		func(ctx context.Context, _ text.Text) ([]ListItem, error) {
			var items []ListItem
			seen := map[string]bool{}
			for _, f := range files {
				for _, path := range globFS(fsys, f) {
					if seen[path] || len(items) >= maxGrepMatches {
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
						if src.Size() <= maxGrepFile {
							data, _ = io.ReadAll(io.NewSectionReader(src, 0, src.Size()))
						}
						src.Close()
					}
					items = grepText(items, re, path, data, all)
				}
			}
			return items, nil
		},
		func(c *Context, items []ListItem, err error) {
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

// CmdLocVimgrep is :vimgrep into the window's location list.
var CmdLocVimgrep = cmd("lvimgrep", func(c *Context) error {
	w := c.Window()
	return c.vimgrep(func(c *Context, items []ListItem, jump bool) {
		w.SetLocList(items)
		if jump && c.Window() == w {
			locListKind.goTo(c, 0)
		} else {
			c.Message("%d matches in the location list", len(items))
		}
	})
})

func installVimgrep(e *Editor, must func(error)) {
	must(e.Command(CmdVimgrep, "vimgrep", "vim"))
	must(e.Command(CmdLocVimgrep, "lvimgrep", "lv"))
	e.CompleteArgs(CompleteFiles, "vimgrep", "vim", "lvimgrep", "lv")
}
