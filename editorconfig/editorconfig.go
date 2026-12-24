// Package editorconfig applies .editorconfig files to buffers as they
// open: indent_style, indent_size, tab_width and max_line_length, and
// for the format package's save hook trim_trailing_whitespace and
// insert_final_newline (false only stops adding one). The
// files are looked up from the buffer's directory up to the one marked
// root, nearer ones and later sections winning; they come before the
// indentation detected from the text.
package editorconfig

import (
	"bufio"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/format"
	"github.com/jim-ww/vii/textformat"
)

// Bundle installs the package.
func Bundle() editor.Package {
	return editor.PackageFunc("editorconfig", func(e *editor.Editor) error {
		cache := map[string]*file{}
		for _, b := range e.Buffers() {
			apply(e, b, cache)
		}
		e.Subscribe(func(c *editor.Context, ev editor.Event) {
			switch ev := ev.(type) {
			case editor.BufferOpened:
				apply(e, ev.Buffer, cache)
			case editor.BufferSaved:
				if filepath.Base(ev.Buffer.Path) == ".editorconfig" {
					clear(cache)
				}
			}
		})
		return nil
	})
}

// file is a parsed .editorconfig.
type file struct {
	root     bool
	sections []section
}

type section struct {
	match *regexp.Regexp
	props map[string]string
}

// properties returns the properties for path, from the .editorconfig
// files above it read through fsys.
func properties(fsys editor.FS, path string, cache map[string]*file) map[string]string {
	abs := path
	if !filepath.IsAbs(abs) {
		if wd, ok := fsys.(interface{ Getwd() (string, error) }); ok {
			if dir, err := wd.Getwd(); err == nil {
				abs = filepath.Join(dir, path)
			}
		}
	}
	abs = filepath.Clean(abs)
	// Nearest last, so it wins.
	var files []*file
	var dirs []string
	for dir := filepath.Dir(abs); ; dir = filepath.Dir(dir) {
		f := load(fsys, filepath.Join(dir, ".editorconfig"), cache)
		if f != nil {
			files = append([]*file{f}, files...)
			dirs = append([]string{dir}, dirs...)
			if f.root {
				break
			}
		}
		if parent := filepath.Dir(dir); parent == dir {
			break
		}
	}
	props := map[string]string{}
	for i, f := range files {
		rel, err := filepath.Rel(dirs[i], abs)
		if err != nil {
			continue
		}
		rel = filepath.ToSlash(rel)
		for _, s := range f.sections {
			if s.match.MatchString(rel) {
				for k, v := range s.props {
					props[k] = v
				}
			}
		}
	}
	return props
}

func load(fsys editor.FS, path string, cache map[string]*file) *file {
	if f, ok := cache[path]; ok {
		return f
	}
	cache[path] = nil
	src, err := fsys.Open(path)
	if err != nil {
		return nil
	}
	defer src.Close()
	f := parse(io.NewSectionReader(src, 0, src.Size()))
	cache[path] = f
	return f
}

// parse reads an .editorconfig file: key = value lines, before any
// section (root) or in [glob] sections; ; and # start comments.
func parse(r io.Reader) *file {
	f := &file{}
	var cur *section
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if line[0] == '[' {
			end := strings.LastIndexByte(line, ']')
			if end < 0 {
				continue
			}
			re, err := regexp.Compile(globRegexp(line[1:end]))
			if err != nil {
				cur = nil
				continue
			}
			f.sections = append(f.sections, section{match: re, props: map[string]string{}})
			cur = &f.sections[len(f.sections)-1]
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		switch {
		case cur != nil:
			cur.props[k] = strings.ToLower(v)
		case k == "root":
			f.root = strings.EqualFold(v, "true")
		}
	}
	return f
}

var numRange = regexp.MustCompile(`^(-?\d+)\.\.(-?\d+)$`)

// globRegexp turns an editorconfig glob into a regular expression
// matching paths relative to the file's directory: a glob without / is
// matched against the name in any directory.
func globRegexp(glob string) string {
	if !strings.Contains(glob, "/") {
		glob = "**/" + glob
	}
	glob = strings.TrimPrefix(glob, "/")
	var b strings.Builder
	b.WriteString("^")
	depth := 0 // inside {…}
	for i := 0; i < len(glob); i++ {
		switch c := glob[i]; c {
		case '\\':
			if i+1 < len(glob) {
				i++
				b.WriteString(regexp.QuoteMeta(glob[i : i+1]))
			}
		case '*':
			if i+1 < len(glob) && glob[i+1] == '*' {
				i++
				if i+1 < len(glob) && glob[i+1] == '/' {
					i++
					b.WriteString("(?:.*/)?")
				} else {
					b.WriteString(".*")
				}
				continue
			}
			b.WriteString("[^/]*")
		case '?':
			b.WriteString("[^/]")
		case '[':
			end := strings.IndexByte(glob[i+1:], ']')
			if end < 0 {
				b.WriteString(`\[`)
				continue
			}
			class := glob[i+1 : i+1+end]
			if strings.HasPrefix(class, "!") {
				class = "^" + class[1:]
			}
			b.WriteString("[" + strings.ReplaceAll(class, `\`, `\\`) + "]")
			i += end + 1
		case '{':
			end := strings.IndexByte(glob[i+1:], '}')
			if end >= 0 {
				if m := numRange.FindStringSubmatch(glob[i+1 : i+1+end]); m != nil {
					b.WriteString(numberRange(m[1], m[2]))
					i += end + 1
					continue
				}
				if !strings.Contains(glob[i+1:i+1+end], ",") {
					b.WriteString(regexp.QuoteMeta(glob[i : i+end+2]))
					i += end + 1
					continue
				}
			}
			depth++
			b.WriteString("(?:")
		case '}':
			if depth > 0 {
				depth--
				b.WriteString(")")
			} else {
				b.WriteString(`\}`)
			}
		case ',':
			if depth > 0 {
				b.WriteString("|")
			} else {
				b.WriteString(",")
			}
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	return b.String()
}

// numberRange matches the integers from a to b.
func numberRange(a, b string) string {
	lo, _ := strconv.Atoi(a)
	hi, _ := strconv.Atoi(b)
	if lo > hi {
		lo, hi = hi, lo
	}
	if hi-lo > 1000 {
		return `-?\d+`
	}
	var alts []string
	for n := lo; n <= hi; n++ {
		alts = append(alts, strconv.Itoa(n))
	}
	return "(?:" + strings.Join(alts, "|") + ")"
}

// apply sets b's indentation, tab width and text width from its
// .editorconfig properties.
func apply(e *editor.Editor, b *editor.Buffer, cache map[string]*file) {
	if b.Path == "" || e.FS == nil {
		return
	}
	p := properties(e.FS, b.Path, cache)
	if len(p) == 0 {
		return
	}
	size, sizeErr := strconv.Atoi(p["indent_size"])
	tab, tabErr := strconv.Atoi(p["tab_width"])
	if tabErr == nil && tab > 0 {
		b.SetTabWidth(tab)
	} else if sizeErr == nil && size > 0 && p["indent_style"] == "tab" {
		b.SetTabWidth(size)
	}
	switch p["indent_style"] {
	case "tab":
		b.Indent = "\t"
	case "space":
		if sizeErr != nil || size <= 0 {
			switch {
			case p["indent_size"] == "tab" || tabErr == nil:
				size = b.TabWidth()
			case strings.HasPrefix(b.Indent, " "):
				size = len(b.Indent)
			default:
				size = 4
			}
		}
		b.Indent = strings.Repeat(" ", size)
	default:
		if sizeErr == nil && size > 0 && strings.HasPrefix(b.Indent, " ") {
			b.Indent = strings.Repeat(" ", size)
		}
	}
	if n, err := strconv.Atoi(p["max_line_length"]); err == nil && n > 0 {
		textformat.SetWidth(e, b, n)
	}
	var trim format.Trim
	flag := func(key string) *bool {
		switch p[key] {
		case "true":
			v := true
			return &v
		case "false":
			v := false
			return &v
		}
		return nil
	}
	trim.TrimTrailingSpace = flag("trim_trailing_whitespace")
	trim.FinalNewline = flag("insert_final_newline")
	if trim.TrimTrailingSpace != nil || trim.FinalNewline != nil {
		format.SetTrim(e, b, trim)
	}
}
