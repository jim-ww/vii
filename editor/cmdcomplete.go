package editor

import (
	"errors"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Completion on the command line: <Tab> and <S-Tab> complete command
// names, and arguments of commands that register a completer (files for
// :e, buffers for :b). While a command name is typed, the matching
// commands show above the line.

// DirFS is an FS that can list directories, for completing file names.
type DirFS interface {
	ReadDir(path string) ([]fs.DirEntry, error)
}

// ArgCompleter returns the completions of a command argument that starts
// with prefix: whole replacements for it.
type ArgCompleter func(c *Context, prefix string) []string

// CompleteArgs sets the completer of the named commands' arguments.
func (e *Editor) CompleteArgs(fn ArgCompleter, names ...string) {
	if e.argComplete == nil {
		e.argComplete = map[string]ArgCompleter{}
	}
	for _, n := range names {
		e.argComplete[n] = fn
	}
}

// CompleteFiles completes file and directory names (directories end in
// /), through the editor's FS when it can list directories.
func CompleteFiles(c *Context, prefix string) []string {
	dfs, ok := c.e.FS.(DirFS)
	if !ok {
		return nil
	}
	dir, base := filepath.Split(prefix)
	list := c.e.ExpandHome(dir)
	if list == "" {
		list = "."
	}
	entries, err := dfs.ReadDir(list)
	if err != nil {
		return nil
	}
	var out []string
	for _, en := range entries {
		name := en.Name()
		if !strings.HasPrefix(name, base) || strings.HasPrefix(name, ".") && !strings.HasPrefix(base, ".") {
			continue
		}
		if en.IsDir() {
			name += "/"
		}
		out = append(out, dir+name)
	}
	slices.Sort(out)
	return out
}

// ExpandHome replaces a leading ~ in a file name with Editor.Home.
func (e *Editor) ExpandHome(path string) string {
	if e.Home == "" {
		return path
	}
	if path == "~" {
		return e.Home
	}
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return filepath.Join(e.Home, rest)
	}
	return path
}

// FileArg returns the command's argument with file name expansions, as
// vim's: % is the current file and # the alternate one, with modifiers
// :h (directory), :t (name), :r (without extension) and :e (extension);
// \% and \# are plain; a leading ~ is the home directory.
func (c *Context) FileArg() (string, error) {
	alt := ""
	if a := c.Window().alt; a != nil {
		alt = a.Path
	}
	return c.e.expandFileName(c.Args(), c.Buffer().Path, alt)
}

func (e *Editor) expandFileName(s, cur, alt string) (string, error) {
	if !strings.ContainsAny(s, "%#") {
		return e.ExpandHome(s), nil
	}
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\' && i+1 < len(s) && (s[i+1] == '%' || s[i+1] == '#'):
			out.WriteByte(s[i+1])
			i++
		case s[i] == '%' || s[i] == '#':
			p := cur
			if s[i] == '#' {
				p = alt
			}
			if p == "" {
				if s[i] == '#' {
					return "", errors.New("no alternate file name for #")
				}
				return "", errors.New("no file name for %")
			}
			for i+2 < len(s) && s[i+1] == ':' && strings.IndexByte("htre", s[i+2]) >= 0 {
				switch s[i+2] {
				case 'h':
					p = filepath.Dir(p)
				case 't':
					p = filepath.Base(p)
				case 'r':
					p = strings.TrimSuffix(p, filepath.Ext(p))
				case 'e':
					p = strings.TrimPrefix(filepath.Ext(p), ".")
				}
				i += 2
			}
			out.WriteString(p)
		default:
			out.WriteByte(s[i])
		}
	}
	return e.ExpandHome(out.String()), nil
}

// CompleteBuffers completes the names of open buffers.
func CompleteBuffers(c *Context, prefix string) []string {
	var out []string
	for _, b := range c.e.buffers {
		if n := b.DisplayName(); strings.HasPrefix(n, prefix) || prefix != "" && strings.Contains(n, prefix) {
			out = append(out, n)
		}
	}
	return out
}

var cmdRange = regexp.MustCompile(`^(?:[0-9%.,;$+\-]|'[a-z<>])*`)

// completeCommandLine returns where the completed part of text starts
// (in runes) and its completions.
func (e *Editor) completeCommandLine(c *Context, text string) (int, []string) {
	r := cmdRange.FindString(text)
	rest := text[len(r):]
	name, arg, hasArg := strings.Cut(rest, " ")
	if !hasArg {
		// One name per command: the longest that matches (no
		// abbreviations in the list).
		best := map[*Action]string{}
		for n, a := range e.commands {
			if strings.HasPrefix(n, name) && n != name && len(n) > 1 && len(n) > len(best[a]) {
				best[a] = n
			}
		}
		var out []string
		for _, n := range best {
			out = append(out, n)
		}
		slices.SortFunc(out, func(a, b string) int {
			// Shorter names (the usual abbreviations' full forms) first.
			if len(a) != len(b) {
				return len(a) - len(b)
			}
			return strings.Compare(a, b)
		})
		return len([]rune(r)), out
	}
	fn := e.argComplete[strings.TrimSuffix(name, "!")]
	if fn == nil {
		return 0, nil
	}
	// The last argument is completed.
	i := strings.LastIndexByte(arg, ' ') + 1
	start := len(text) - len(arg) + i
	return len([]rune(text[:start])), fn(c, arg[i:])
}

// stringsPrefix returns the longest common prefix of items.
func stringsPrefix(items []string) string {
	p := items[0]
	for _, s := range items[1:] {
		for !strings.HasPrefix(s, p) {
			p = p[:len(p)-1]
		}
	}
	return p
}

// promptCompletion is a completion in progress on a prompt.
type promptCompletion struct {
	start int      // rune index where the completed part starts
	items []string // the candidates
	sel   int      // the one shown, -1 for none
	text  string   // the prompt's text when last completed
}

func completeAction(name string, step int) *Action {
	return promptAction(name, func(c *Context, p *prompt) {
		if p.complete == nil {
			return
		}
		text := string(p.text[:p.cursor])
		pc := p.comp
		if pc == nil || pc.text != string(p.text) {
			start, items := p.complete(c, text)
			if len(items) == 0 {
				p.comp = nil
				c.Message("no completions")
				return
			}
			pc = &promptCompletion{start: start, items: items, sel: -1}
			p.comp = pc
			if len(items) == 1 {
				p.replaceFrom(start, items[0])
				p.comp = nil
				return
			}
			if cp := stringsPrefix(items); len([]rune(cp)) > p.cursor-start {
				p.replaceFrom(start, cp)
				pc.text = string(p.text)
				return
			}
		}
		if pc.sel < 0 && step < 0 {
			pc.sel = len(pc.items) - 1
		} else {
			pc.sel = ((pc.sel+step)%len(pc.items) + len(pc.items)) % len(pc.items)
		}
		p.replaceFrom(pc.start, pc.items[pc.sel])
		pc.text = string(p.text)
	})
}

// replaceFrom replaces the text from rune index start to the cursor.
func (p *prompt) replaceFrom(start int, s string) {
	r := []rune(s)
	p.text = append(append(append([]rune{}, p.text[:start]...), r...), p.text[p.cursor:]...)
	p.cursor = start + len(r)
}

var (
	// ActionPromptComplete completes at the cursor, then cycles (<Tab>).
	ActionPromptComplete = completeAction("prompt-complete", 1)
	// ActionPromptCompletePrev cycles backwards (<S-Tab>).
	ActionPromptCompletePrev = completeAction("prompt-complete-prev", -1)
)

// suggestions returns what to show above the prompt: the completion in
// progress, or the commands matching a command name being typed.
func (e *Editor) suggestions(p *prompt) ([]string, int) {
	if pc := p.comp; pc != nil && pc.text == string(p.text) {
		return pc.items, pc.sel
	}
	if p.complete == nil || p.prefix != ":" || len(p.text) == 0 || strings.Contains(string(p.text), " ") {
		return nil, -1
	}
	_, items := p.complete(e.ctx(), string(p.text[:p.cursor]))
	return items, -1
}

func installCommandComplete(e *Editor, must func(error)) {
	must(e.Prompt.Keys.Bind("<Tab>", ActionPromptComplete))
	must(e.Prompt.Keys.Bind("<S-Tab>", ActionPromptCompletePrev))
	e.CompleteArgs(CompleteFiles, "e", "edit", "w", "write", "r", "read", "sp", "split", "vs", "vsplit", "new", "vnew", "vne", "wq", "x", "xit", "exit")
	e.CompleteArgs(CompleteBuffers, "b", "buffer")
}
