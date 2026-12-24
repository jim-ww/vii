// Package undofile keeps undo history across sessions (vim's undofile):
// a buffer's history is written when it is saved and read back when the
// file is opened again, if the file still has the content it was saved
// with. Both happen in the background.
package undofile

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/text"
)

// Config configures the undo files.
type Config struct {
	// Dir holds the undo files; $XDG_STATE_HOME/vii/undo if empty.
	Dir string
}

// Defaults returns the default configuration.
func Defaults() Config { return Config{} }

// Bundle installs the package with the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// version changes when the file format does.
const version = 1

// record is an undo file.
type record struct {
	Version int
	Path    string // the file's absolute path
	Hash    [sha256.Size]byte
	History text.Stored
}

type undo struct {
	dir string
	wg  sync.WaitGroup
	mu  sync.Mutex
	gen map[string]uint64 // newest write started per file
}

// Bundle installs the package with this configuration.
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("undofile", func(e *editor.Editor) error {
		u := &undo{dir: cfg.Dir, gen: map[string]uint64{}}
		if u.dir == "" {
			u.dir = stateDir()
		}
		for _, b := range e.Buffers() {
			u.load(e.Context(), b)
		}
		e.Subscribe(func(c *editor.Context, ev editor.Event) {
			switch ev := ev.(type) {
			case editor.BufferOpened:
				u.load(c, ev.Buffer)
			case editor.BufferSaved:
				u.save(c, ev.Buffer)
			case editor.Closing:
				u.wg.Wait() // finish writing after :wq
			}
		})
		return nil
	})
}

func stateDir() string {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "vii", "undo")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "vii", "undo")
}

func abs(path string) string {
	if a, err := filepath.Abs(path); err == nil {
		return a
	}
	return path
}

// file returns the undo file of the file at path (absolute).
func (u *undo) file(path string) string {
	sum := sha256.Sum256([]byte(path))
	return filepath.Join(u.dir, hex.EncodeToString(sum[:16]))
}

func hash(t text.Text) ([sha256.Size]byte, error) {
	h := sha256.New()
	if _, err := io.Copy(h, io.NewSectionReader(t, 0, t.Size())); err != nil {
		return [sha256.Size]byte{}, err
	}
	return [sha256.Size]byte(h.Sum(nil)), nil
}

// load restores b's history from its undo file.
func (u *undo) load(c *editor.Context, b *editor.Buffer) {
	if b.Path == "" || b.NewFile() {
		return
	}
	path := abs(b.Path)
	file := u.file(path)
	editor.Go(c, editor.TaskOptions{Name: "read undo file", Source: "undofile", Buffer: b, Key: "undofile-read", Policy: editor.DiscardIfChanged},
		func(ctx context.Context, t text.Text) (*text.History, error) {
			data, err := os.ReadFile(file)
			if errors.Is(err, os.ErrNotExist) {
				return nil, nil
			} else if err != nil {
				return nil, err
			}
			var r record
			if gob.NewDecoder(bytes.NewReader(data)).Decode(&r) != nil || r.Version != version || r.Path != path {
				return nil, nil // another format or file: start over
			}
			if sum, err := hash(t); err != nil || sum != r.Hash {
				return nil, err // changed since: the history doesn't apply
			}
			return text.Restore(t, r.History)
		},
		func(c *editor.Context, h *text.History, err error) {
			if err != nil {
				c.Message("undo file: %v", err)
				return
			}
			if h != nil {
				b.SetHistory(h) // fails only if b changed meanwhile
			}
		})
}

// save writes b's history to its undo file.
func (u *undo) save(c *editor.Context, b *editor.Buffer) {
	if b.Path == "" {
		return
	}
	h := b.History()
	if h.Seq() != h.Saved() {
		return // edited since the save
	}
	path := abs(b.Path)
	file := u.file(path)
	u.mu.Lock()
	u.gen[path]++
	gen := u.gen[path]
	u.mu.Unlock()
	// Done once, whether the work runs or the task can't start.
	u.wg.Add(1)
	var once sync.Once
	release := func() { once.Do(u.wg.Done) }
	editor.Go(c, editor.TaskOptions{Name: "write undo file", Source: "undofile", Buffer: b, Timeout: -1},
		func(_ context.Context, t text.Text) (struct{}, error) {
			defer release()
			sum, err := hash(t)
			if err != nil {
				return struct{}{}, err
			}
			st, err := h.Store()
			if err != nil {
				return struct{}{}, err
			}
			var buf bytes.Buffer
			if err := gob.NewEncoder(&buf).Encode(record{Version: version, Path: path, Hash: sum, History: st}); err != nil {
				return struct{}{}, err
			}
			u.mu.Lock()
			defer u.mu.Unlock()
			if u.gen[path] != gen {
				return struct{}{}, nil // a newer save writes it
			}
			return struct{}{}, write(file, buf.Bytes())
		},
		func(c *editor.Context, _ struct{}, err error) {
			release()
			if err != nil {
				c.Message("undo file: %v", err)
			}
		})
}

// write replaces file with data atomically, readable only by the user.
func write(file string, data []byte) error {
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), file)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}
