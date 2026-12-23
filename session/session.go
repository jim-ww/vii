// Package session remembers the cursor position of every file across
// sessions and keeps a list of recently opened files with a picker.
package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"

	"github.com/jim-ww/vii/editor"
)

// Config configures the session.
type Config struct {
	// Dir holds the state file; $XDG_STATE_HOME/vii if empty.
	Dir string
	// Recent is how many recent files are kept.
	Recent int
	// Key opens the recent files picker.
	Key string
}

// Defaults returns the default configuration.
func Defaults() Config { return Config{Recent: 200, Key: "<Space>sr"} }

type position struct {
	Line, Col int64
}

type state struct {
	Positions map[string]position `json:"positions"`
	Recent    []string            `json:"recent"`
}

type session struct {
	cfg   Config
	path  string
	st    state
	shown map[*editor.Buffer]bool
}

func stateDir(cfg Config) string {
	if cfg.Dir != "" {
		return cfg.Dir
	}
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "vii")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "vii")
}

// Bundle installs the session.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs the package with this configuration.
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("session", func(e *editor.Editor) error {
		s := &session{cfg: cfg, path: filepath.Join(stateDir(cfg), "session.json"), shown: map[*editor.Buffer]bool{}}
		if data, err := os.ReadFile(s.path); err == nil {
			json.Unmarshal(data, &s.st)
		}
		if s.st.Positions == nil {
			s.st.Positions = map[string]position{}
		}
		e.Subscribe(s.event)
		for _, b := range e.Buffers() {
			s.opened(b)
		}
		for _, w := range e.Windows() {
			s.restore(w, w.Buffer())
		}
		recent := &editor.Action{Name: "recent", NoRepeat: true, Fn: func(c *editor.Context, _ int) { s.pick(c) }}
		if err := e.Command(recent, "recent"); err != nil {
			return err
		}
		if cfg.Key != "" {
			return e.Normal.Keys.Bind(cfg.Key, recent)
		}
		return nil
	})
}

func abs(path string) string {
	a, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return a
}

func (s *session) event(c *editor.Context, ev editor.Event) {
	switch ev := ev.(type) {
	case editor.BufferOpened:
		s.opened(ev.Buffer)
	case editor.BufferShown:
		s.restore(ev.Window, ev.Buffer)
	case editor.BufferClosed:
		s.remember(c.Editor(), ev.Buffer)
	case editor.Closing:
		e := c.Editor()
		for _, b := range e.Buffers() {
			s.remember(e, b)
		}
		s.save()
	}
}

func (s *session) opened(b *editor.Buffer) {
	if b.Path == "" {
		return
	}
	p := abs(b.Path)
	s.st.Recent = slices.DeleteFunc(s.st.Recent, func(x string) bool { return x == p })
	s.st.Recent = append([]string{p}, s.st.Recent...)
	if len(s.st.Recent) > s.cfg.Recent {
		s.st.Recent = s.st.Recent[:s.cfg.Recent]
	}
}

// restore puts the cursor where it was last time, the first time a
// buffer is shown.
func (s *session) restore(w *editor.Window, b *editor.Buffer) {
	if b.Path == "" || s.shown[b] {
		return
	}
	s.shown[b] = true
	pos, ok := s.st.Positions[abs(b.Path)]
	if !ok {
		return
	}
	if head := w.Selections()[w.Primary()].Head; head != 0 {
		return // already placed (a jump)
	}
	t := b.Text()
	start, err := t.LineStart(pos.Line)
	if err != nil {
		return
	}
	w.SetSelections([]editor.Selection{editor.Cursor(min(start+pos.Col, editor.LineEnd(t, start)))}, 0)
}

// remember records b's cursor: from a window showing it, or where it was
// when hidden.
func (s *session) remember(e *editor.Editor, b *editor.Buffer) {
	if b.Path == "" {
		return
	}
	off, ok := b.LastCursor()
	for _, w := range e.Windows() {
		if w.Buffer() == b {
			off, ok = w.Selections()[w.Primary()].Head, true
		}
	}
	if !ok {
		return
	}
	t := b.Text()
	line, _ := t.LineOf(off)
	start, _ := t.LineStart(line)
	s.st.Positions[abs(b.Path)] = position{line, off - start}
}

// save writes the state atomically.
func (s *session) save() {
	data, err := json.Marshal(s.st)
	if err != nil {
		return
	}
	os.MkdirAll(filepath.Dir(s.path), 0o755)
	tmp := s.path + ".tmp"
	if os.WriteFile(tmp, data, 0o644) == nil {
		os.Rename(tmp, s.path)
	}
}

func (s *session) pick(c *editor.Context) {
	wd, _ := os.Getwd()
	var items []editor.ListItem
	for _, p := range s.st.Recent {
		if _, err := os.Stat(p); err != nil {
			continue
		}
		shown := p
		if r, err := filepath.Rel(wd, p); err == nil && len(r) < len(p) {
			shown = r
		}
		items = append(items, editor.ListItem{Text: shown, Value: p})
	}
	// Files of the current project first.
	slices.SortStableFunc(items, func(a, b editor.ListItem) int {
		ia, ib := !filepath.IsAbs(a.Text), !filepath.IsAbs(b.Text)
		switch {
		case ia && !ib:
			return -1
		case ib && !ia:
			return 1
		}
		return 0
	})
	c.Pick(&editor.Picker{
		Title: "recent",
		Items: items,
		Accept: func(c *editor.Context, it editor.ListItem) {
			b, err := c.Editor().OpenFile(it.Text)
			if err != nil {
				c.Message("%v", err)
				return
			}
			c.Editor().Show(c.Window(), b)
		},
	})
}
