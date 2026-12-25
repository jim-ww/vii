// Package pathcomplete completes file paths while typing (after a /), as
// a source of the completion menu joined with others (lsp, words).
// Relative paths are from the buffer's directory.
package pathcomplete

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

// Source is the menu source name.
const Source = "paths"

// Config configures completion.
type Config struct {
	// Delay is how long typing must pause.
	Delay time.Duration
	// Priority places the paths among the menu's sources (lsp is 0).
	Priority int
	// FromCwd takes relative paths from the working directory instead
	// of the buffer's.
	FromCwd bool
}

// Defaults: after lsp, before words.
func Defaults() Config { return Config{Delay: 30 * time.Millisecond, Priority: 10} }

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs this configuration.
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("pathcomplete", func(e *editor.Editor) error {
		e.Subscribe(func(c *editor.Context, ev editor.Event) {
			ch, ok := ev.(editor.BufferChanged)
			if !ok || ch.Buffer != c.Buffer() || !c.InInsert() || len(ch.Edits) != 1 || ch.Edits[0].Ins != 1 || ch.Edits[0].Del != 0 {
				return
			}
			typed, _ := ch.New.Bytes(ch.Edits[0].Off, 1)
			if typed[0] != '/' && c.MenuShows(Source) {
				return // the open menu filters as you type
			}
			b := ch.Buffer
			c.Debounce("pathcomplete", cfg.Delay, func(c *editor.Context) {
				if c.InInsert() && c.Buffer() == b {
					cfg.complete(c)
				}
			})
		})
		return nil
	})
}

// pathBefore returns the path typed before head: its directory part
// (up to the last /) and where the name after it starts. ok is false
// without a /, and for // (comments) and URLs.
func pathBefore(t text.Text, head int64) (dir string, start int64, ok bool) {
	from := max(head-1024, 0)
	b, _ := t.Bytes(from, head-from)
	i := len(b)
	for i > 0 {
		r, n := utf8.DecodeLastRune(b[:i])
		if !isPathRune(r) {
			break
		}
		i -= n
	}
	tok := string(b[i:])
	slash := strings.LastIndexByte(tok, '/')
	if slash < 0 || tok == "/" || strings.HasPrefix(tok, "//") || strings.Contains(tok, "://") {
		return "", 0, false
	}
	return tok[:slash+1], from + int64(i+slash+1), true
}

func isPathRune(r rune) bool {
	return r == '/' || r == '.' || r == '_' || r == '-' || r == '~' || r == '+' || r == '@' || r == '%' || r == ',' ||
		'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' || r >= utf8.RuneSelf
}

// complete lists the directory of the path before the cursor in the
// background and shows its entries.
func (cfg Config) complete(c *editor.Context) {
	e := c.Editor()
	dfs, ok := e.FS.(editor.DirFS)
	if !ok {
		return
	}
	b := c.Buffer()
	head := c.Window().Selections()[c.Window().Primary()].Head
	dir, start, ok := pathBefore(c.Text(), head)
	if !ok {
		return
	}
	list := e.ExpandHome(dir)
	if !filepath.IsAbs(list) && !cfg.FromCwd && b.Path != "" {
		list = filepath.Join(filepath.Dir(b.Path), list)
	}
	b1, _ := c.Text().Bytes(start, head-start)
	hidden := strings.HasPrefix(string(b1), ".")
	editor.Go(c, editor.TaskOptions{Name: "path completion", Source: "pathcomplete", Buffer: b, Key: "pathcomplete"},
		func(context.Context, text.Text) ([]editor.ListItem, error) {
			entries, err := dfs.ReadDir(list)
			if err != nil {
				return nil, err
			}
			var items []editor.ListItem
			for _, en := range entries {
				name := en.Name()
				if strings.HasPrefix(name, ".") && !hidden {
					continue
				}
				it := editor.ListItem{Text: name, Detail: "file"}
				if en.IsDir() {
					it.Text, it.Detail = name+"/", "dir"
				}
				items = append(items, it)
			}
			// Directories first, each by name.
			slices.SortFunc(items, func(x, y editor.ListItem) int {
				return cmp.Or(strings.Compare(x.Detail, y.Detail), strings.Compare(x.Text, y.Text))
			})
			return items, nil
		},
		func(c *editor.Context, items []editor.ListItem, err error) {
			if err != nil || len(items) == 0 || !c.InInsert() || c.Buffer() != b {
				return
			}
			head := c.Window().Selections()[c.Window().Primary()].Head
			if d, s, ok := pathBefore(c.Text(), head); !ok || d != dir || s != start {
				return // typed on to another directory
			}
			c.ShowMenu(&editor.Menu{Items: items, Source: Source, Priority: cfg.Priority, Start: start,
				Accept: func(c *editor.Context, it editor.ListItem, start int64) {
					head := c.Window().Selections()[c.Window().Primary()].Head
					c.Buffer().Replace(start, head-start, []byte(it.Text))
					if strings.HasSuffix(it.Text, "/") {
						cfg.complete(c) // on into the directory
					}
				}})
		})
}
