// Package lint runs external linters (golangci-lint, biome, ruff …) and
// reports their findings in the editor's diagnostics store.
package lint

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/internal/toolout"
	"github.com/jim-ww/vii/text"
)

// Issue is a finding of a linter. Lines and columns start at 1; zero
// means unknown.
type Issue struct {
	Path            string
	Line, Col       int
	EndLine, EndCol int
	Severity        editor.Severity
	Message, Code   string
}

// Linter describes a linter command.
type Linter struct {
	Name      string
	Languages []string
	// Command returns the command line for a file (absolute path).
	Command func(path string) []string
	// Stdin sends the buffer's text on stdin, so unsaved changes are
	// linted (and OnChange is possible).
	Stdin bool
	// TempFile is for tools that lint only files: the buffer's text is
	// written to a hidden file next to the original (same extension, so
	// project configuration applies), Command gets its path, and
	// findings in it count for the buffer.
	TempFile bool
	// Dir returns the working directory; the file's directory if nil.
	Dir func(path string) string
	// Parse turns the output (stdout, then stderr) into issues; nil
	// means nothing was understood, and a failing run then reports the
	// tool's error output.
	Parse func(out []byte) []Issue
	// When to run.
	OnOpen, OnSave, OnChange bool
	// Delay after the last change for OnChange.
	Delay time.Duration
	Env   []string
}

type sharedKey struct{}

// Add registers a linter.
func Add(e *editor.Editor, li Linter) {
	l := of(e)
	l.linters = append(l.linters, li)
	for _, b := range e.Buffers() {
		if li.OnOpen && l.applies(li, b) {
			l.runOne(e.Context(), b, li)
		}
	}
}

// Bundle adds linters (a shorthand for Add from a package).
func Bundle(linters ...Linter) editor.Package {
	return editor.PackageFunc("lint", func(e *editor.Editor) error {
		for _, li := range linters {
			Add(e, li)
		}
		return nil
	})
}

func of(e *editor.Editor) *linting {
	if !e.HasShared(sharedKey{}) {
		e.Use(editor.PackageFunc("lint", func(e *editor.Editor) error {
			l := &linting{}
			e.Shared(sharedKey{}, func() any { return l })
			e.AddHealthCheck("lint", func(c *editor.Context) []string {
				var lines []string
				for _, li := range l.linters {
					if l.applies(li, c.Buffer()) {
						lines = append(lines, fmt.Sprintf("%-20s %s", li.Name, toolout.Health(li.Command, c.Buffer().Path)))
					}
				}
				return lines
			})
			e.Subscribe(l.event)
			return e.Command(&editor.Action{Name: "lint", NoRepeat: true, Fn: func(c *editor.Context, _ int) {
				l.run(c, c.Buffer(), func(Linter) bool { return true })
			}}, "lint")
		}))
	}
	return e.Shared(sharedKey{}, nil).(*linting)
}

type linting struct{ linters []Linter }

func (l *linting) event(c *editor.Context, ev editor.Event) {
	switch ev := ev.(type) {
	case editor.BufferOpened:
		l.run(c, ev.Buffer, func(li Linter) bool { return li.OnOpen })
	case editor.BufferSaved:
		l.run(c, ev.Buffer, func(li Linter) bool { return li.OnSave })
	case editor.BufferChanged:
		b := ev.Buffer
		for _, li := range l.linters {
			if li.OnChange && (li.Stdin || li.TempFile) && l.applies(li, b) {
				c.Debounce("lint:"+li.Name, max(li.Delay, 200*time.Millisecond), func(c *editor.Context) {
					l.runOne(c, b, li)
				})
			}
		}
	}
}

func (l *linting) applies(li Linter, b *editor.Buffer) bool {
	return b.Path != "" && b.Language() != nil && slices.Contains(li.Languages, b.Language().Name)
}

func (l *linting) run(c *editor.Context, b *editor.Buffer, when func(Linter) bool) {
	for _, li := range l.linters {
		if when(li) && l.applies(li, b) {
			l.runOne(c, b, li)
		}
	}
}

// runOne lints b in the background; a newer run replaces an older one.
func (l *linting) runOne(c *editor.Context, b *editor.Buffer, li Linter) {
	abs, _ := filepath.Abs(b.Path)
	editor.Go(c, editor.TaskOptions{Name: "lint " + li.Name, Source: "lint", Buffer: b, Key: "lint:" + li.Name, Policy: editor.DiscardIfChanged},
		func(ctx context.Context, t text.Text) ([]Issue, error) {
			target := abs
			if li.TempFile {
				src, err := t.Bytes(0, t.Size())
				if err != nil {
					return nil, err
				}
				ext := filepath.Ext(abs)
				target = filepath.Join(filepath.Dir(abs), "."+strings.TrimSuffix(filepath.Base(abs), ext)+".vii-lint"+ext)
				if err := os.WriteFile(target, src, 0o600); err != nil {
					return nil, err
				}
				defer os.Remove(target)
			}
			argv := li.Command(target)
			if len(argv) == 0 {
				return nil, errors.New("no command")
			}
			cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
			cmd.Dir = filepath.Dir(abs)
			if li.Dir != nil {
				cmd.Dir = li.Dir(abs)
			}
			cmd.Env = append(os.Environ(), li.Env...)
			if li.Stdin {
				src, err := t.Bytes(0, t.Size())
				if err != nil {
					return nil, err
				}
				cmd.Stdin = bytes.NewReader(src)
			}
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			err := cmd.Run()
			if _, ok := err.(*exec.ExitError); err != nil && !ok {
				return nil, err // could not run; findings exit non-zero
			}
			issues := li.Parse(append(stdout.Bytes(), stderr.Bytes()...))
			if err != nil && issues == nil {
				// Failed with nothing understood: the tool's own error.
				if msg := toolout.Summary(stderr.String(), target); msg != "" {
					return nil, errors.New(msg)
				}
			}
			// Relative paths are relative to the working directory.
			for i := range issues {
				if issues[i].Path != "" && !filepath.IsAbs(issues[i].Path) {
					issues[i].Path = filepath.Join(cmd.Dir, issues[i].Path)
				}
				if issues[i].Path == target {
					issues[i].Path = abs
				}
			}
			return issues, nil
		},
		func(c *editor.Context, issues []Issue, err error) {
			if err != nil {
				c.Message("%s: %v", li.Name, err)
				return
			}
			t := b.Text()
			var ds []editor.Diagnostic
			for _, is := range issues {
				if is.Path != "" && filepath.Clean(is.Path) != abs {
					continue
				}
				ds = append(ds, toDiagnostic(t, is, li.Name))
			}
			b.SetDiagnostics("lint:"+li.Name, ds)
		})
}

func toDiagnostic(t text.Text, is Issue, source string) editor.Diagnostic {
	pos := func(line, col int) int64 {
		if line < 1 {
			return 0
		}
		start, err := t.LineStart(int64(line - 1))
		if err != nil {
			return t.Size()
		}
		return min(start+int64(max(col-1, 0)), editor.LineEnd(t, start))
	}
	start := pos(is.Line, is.Col)
	end := start
	if is.EndLine > 0 {
		end = max(pos(is.EndLine, is.EndCol), start)
	} else if is.Col == 0 {
		end = editor.LineEnd(t, start) // whole line
	}
	msg := is.Message
	if is.Code != "" {
		msg += " (" + is.Code + ")"
	}
	sev := is.Severity
	if sev == 0 {
		sev = editor.SeverityWarning
	}
	return editor.Diagnostic{Range: editor.Range{Start: start, End: end}, Severity: sev, Message: msg, Source: source}
}

var lineRE = regexp.MustCompile(`^(.+?):(\d+):(?:(\d+):)?\s*(?:(error|warning|info|note|hint)\s*:?\s*)?(.*)$`)

// ParseLines parses "path:line[:col]: [severity:] message" lines.
func ParseLines(out []byte) []Issue {
	var issues []Issue
	for line := range strings.Lines(string(out)) {
		m := lineRE.FindStringSubmatch(strings.TrimRight(line, "\r\n"))
		if m == nil {
			continue
		}
		ln, _ := strconv.Atoi(m[2])
		col, _ := strconv.Atoi(m[3])
		issues = append(issues, Issue{Path: m[1], Line: ln, Col: col, Severity: severity(m[4]), Message: m[5]})
	}
	return issues
}

func severity(s string) editor.Severity {
	switch strings.ToLower(s) {
	case "error", "fatal":
		return editor.SeverityError
	case "info", "note":
		return editor.SeverityInfo
	case "hint":
		return editor.SeverityHint
	}
	return editor.SeverityWarning
}

// ParseGolangci parses golangci-lint JSON output (--output.json.path stdout).
func ParseGolangci(out []byte) []Issue {
	i := bytes.IndexByte(out, '{')
	if i < 0 {
		return nil
	}
	var r struct {
		Issues []struct {
			FromLinter string `json:"FromLinter"`
			Text       string `json:"Text"`
			Severity   string `json:"Severity"`
			Pos        struct {
				Filename string `json:"Filename"`
				Line     int    `json:"Line"`
				Column   int    `json:"Column"`
			} `json:"Pos"`
		} `json:"Issues"`
	}
	dec := json.NewDecoder(bytes.NewReader(out[i:]))
	if dec.Decode(&r) != nil {
		return nil
	}
	issues := make([]Issue, 0, len(r.Issues)) // not nil: parsed, maybe empty
	for _, is := range r.Issues {
		if is.FromLinter == "typecheck" {
			continue // compile errors; the language server reports them
		}
		issues = append(issues, Issue{
			Path: is.Pos.Filename, Line: is.Pos.Line, Col: is.Pos.Column,
			Severity: severity(is.Severity), Message: is.Text, Code: is.FromLinter,
		})
	}
	return issues
}

var githubRE = regexp.MustCompile(`^::(error|warning|notice)\s+([^:]*)::(.*)$`)

// ParseGitHub parses GitHub annotation lines ("::error file=…,line=…::msg"),
// which biome prints with --reporter=github.
func ParseGitHub(out []byte) []Issue {
	var issues []Issue
	for line := range strings.Lines(string(out)) {
		m := githubRE.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		is := Issue{Severity: severity(m[1]), Message: m[3]}
		if m[1] == "notice" {
			is.Severity = editor.SeverityInfo
		}
		for kv := range strings.SplitSeq(m[2], ",") {
			k, v, _ := strings.Cut(kv, "=")
			n, _ := strconv.Atoi(v)
			switch strings.TrimSpace(k) {
			case "file":
				is.Path = v
			case "line":
				is.Line = n
			case "col":
				is.Col = n
			case "endLine":
				is.EndLine = n
			case "endColumn":
				is.EndCol = n
			case "title":
				is.Code = v
			}
		}
		issues = append(issues, is)
	}
	return issues
}
