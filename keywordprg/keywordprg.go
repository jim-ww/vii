// Package keywordprg makes K look up the word under the cursor with a
// program (vim's keywordprg), man by default, run on the terminal; a
// count is passed before the word, as a man section. A language server's
// hover (package lsp) takes K over where one runs.
package keywordprg

import (
	"strconv"
	"strings"

	"github.com/jim-ww/vii/editor"
)

// Config configures the lookup.
type Config struct {
	// Program and its arguments get the word; one starting with ":" is
	// an ex command instead (":help").
	Program string
}

// Defaults: man.
func Defaults() Config { return Config{Program: "man"} }

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

type key struct{}

type state struct {
	installed bool
	prg       string
}

func of(e *editor.Editor) *state {
	return e.Shared(key{}, func() any { return &state{} }).(*state)
}

// Bundle binds K and adds :set keywordprg (kp).
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("keywordprg", func(e *editor.Editor) error {
		s := of(e)
		s.installed, s.prg = true, cfg.Program
		e.AddSetting(editor.Setting{
			Names: []string{"keywordprg", "kp"},
			Get:   func(*editor.Context) any { return s.prg },
			Set:   func(_ *editor.Context, v string) error { s.prg = v; return nil },
		})
		return e.AsDefault(func() error { return e.Normal.Keys.Bind("K", action) })
	})
}

var action = &editor.Action{Name: "keyword-lookup", NoRepeat: true, Fn: func(c *editor.Context, n int) { Lookup(c, n) }}

// Lookup looks up the word under the cursor, n (if not 0) going before
// it. It reports false if the package isn't installed.
func Lookup(c *editor.Context, n int) bool {
	e := c.Editor()
	s := of(e)
	if !s.installed {
		return false
	}
	w := c.Window()
	t := c.Text()
	r := editor.WordAt(t, w.Selections()[w.Primary()].Head)
	b, err := t.Bytes(r.Start, r.End-r.Start)
	word := string(b)
	if err != nil || word == "" {
		c.Message("no word under cursor")
		return true
	}
	prg := strings.TrimSpace(s.prg)
	if prg == "" {
		c.Message("no keywordprg")
		return true
	}
	if cmd, ok := strings.CutPrefix(prg, ":"); ok {
		if n > 0 {
			cmd += " " + strconv.Itoa(n)
		}
		e.Execute(cmd + " " + word)
		return true
	}
	if e.Program == nil {
		c.Message("can't run %s", prg)
		return true
	}
	argv := strings.Fields(prg)
	if n > 0 {
		argv = append(argv, strconv.Itoa(n))
	}
	argv = append(argv, word)
	c.RunInteractive(e.Program(argv), func(c *editor.Context, err error) {
		if err != nil {
			c.Message("%s: %v", argv[0], err)
		}
	})
	return true
}
