package editor

import (
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// maxGlob bounds how many names a pattern expands to.
const maxGlob = 10000

// hasGlob reports whether pattern has wildcards.
func hasGlob(pattern string) bool { return strings.ContainsAny(pattern, "*?[") }

// Glob expands a file pattern through the editor's FS: * ? and [...]
// match within a name, ** any number of directories. Names starting with
// a dot match only a pattern that does. A pattern without wildcards is
// returned as it is; one matching nothing gives nothing.
func (e *Editor) Glob(pattern string) []string { return globFS(e.FS, e.ExpandHome(pattern)) }

// globFS expands pattern through fsys; it may run in the background.
func globFS(fsys FS, pattern string) []string {
	if !hasGlob(pattern) {
		return []string{pattern}
	}
	dfs, ok := fsys.(DirFS)
	if !ok {
		return nil
	}
	root := ""
	rest := filepath.ToSlash(pattern)
	if strings.HasPrefix(rest, "/") {
		root, rest = "/", rest[1:]
	}
	var out []string
	var walk func(dir string, segs []string)
	walk = func(dir string, segs []string) {
		if len(out) >= maxGlob {
			return
		}
		if len(segs) == 0 {
			out = append(out, dir)
			return
		}
		seg := segs[0]
		if !hasGlob(seg) {
			next := path.Join(dir, seg)
			if dir == "" {
				next = seg
			}
			if len(segs) == 1 {
				if f, err := fsys.Open(next); err == nil {
					f.Close()
				} else if _, err := dfs.ReadDir(next); err != nil {
					return
				}
			}
			walk(next, segs[1:])
			return
		}
		list := dir
		if list == "" {
			list = "."
		}
		entries, err := dfs.ReadDir(list)
		if err != nil {
			return
		}
		join := func(name string) string {
			if dir == "" {
				return name
			}
			return path.Join(dir, name)
		}
		if seg == "**" {
			walk(dir, segs[1:])
			for _, en := range entries {
				if en.IsDir() && !strings.HasPrefix(en.Name(), ".") {
					walk(join(en.Name()), segs)
				}
			}
			return
		}
		for _, en := range entries {
			name := en.Name()
			if strings.HasPrefix(name, ".") && !strings.HasPrefix(seg, ".") {
				continue
			}
			if ok, _ := path.Match(seg, name); !ok {
				continue
			}
			if len(segs) > 1 && !en.IsDir() {
				continue
			}
			walk(join(name), segs[1:])
		}
	}
	var segs []string
	for s := range strings.SplitSeq(rest, "/") {
		if s != "" {
			segs = append(segs, s)
		}
	}
	walk(root, segs)
	out = slices.DeleteFunc(out, func(s string) bool { return s == "" })
	slices.Sort(out)
	return slices.Compact(out)
}
