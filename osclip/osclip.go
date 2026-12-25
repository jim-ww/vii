// Package osclip implements editor.Clipboard with the platform's
// clipboard tools.
//
// The tools take milliseconds per run, so they stay off the keystroke
// path: writes happen in the background (a read meanwhile returns what is
// being written), and where the platform can report changes (wl-paste
// --watch) reads come from a copy refreshed in the background.
package osclip

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"time"

	"github.com/jim-ww/vii/editor"
)

// Timeout bounds every clipboard operation.
const Timeout = time.Second

// Clipboard runs external commands to copy and paste.
type Clipboard struct {
	Copy, Paste []string
	// Watch, if set, is a command printing a line whenever the clipboard
	// changes; reads are then served from a copy kept up to date.
	Watch []string

	mu      sync.Mutex
	pending []byte // being written; nil if no write is waiting or running
	writing bool   // the writer goroutine is running
	written chan struct{}
	err     error // from the last background write, reported once

	watching bool // the watcher runs: cache is current unless stale
	cache    []byte
	stale    bool // changed since cache was read
	watchCmd *exec.Cmd
}

var _ editor.Clipboard = (*Clipboard)(nil)

// Detect returns a clipboard for the current environment, or nil if no
// supported tool is available.
func Detect() *Clipboard {
	var candidates []*Clipboard
	switch {
	case runtime.GOOS == "darwin":
		candidates = append(candidates, &Clipboard{Copy: []string{"pbcopy"}, Paste: []string{"pbpaste"}})
	case os.Getenv("WAYLAND_DISPLAY") != "":
		candidates = append(candidates, &Clipboard{
			Copy: []string{"wl-copy"}, Paste: []string{"wl-paste", "--no-newline"},
			Watch: []string{"wl-paste", "--watch", "echo"},
		})
		fallthrough
	case os.Getenv("DISPLAY") != "":
		candidates = append(candidates,
			&Clipboard{Copy: []string{"xclip", "-selection", "clipboard", "-in"}, Paste: []string{"xclip", "-selection", "clipboard", "-out"}},
			&Clipboard{Copy: []string{"xsel", "--clipboard", "--input"}, Paste: []string{"xsel", "--clipboard", "--output"}},
		)
	}
	for _, c := range candidates {
		if _, err := exec.LookPath(c.Copy[0]); err != nil {
			continue
		}
		if _, err := exec.LookPath(c.Paste[0]); err != nil {
			continue
		}
		return c
	}
	return nil
}

// Start begins watching for changes, if the clipboard has a Watch
// command. Without it, every Read runs the paste command.
func (c *Clipboard) Start() {
	if len(c.Watch) == 0 {
		return
	}
	cmd := exec.Command(c.Watch[0], c.Watch[1:]...)
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return
	}
	c.mu.Lock()
	c.watchCmd, c.watching, c.stale = cmd, true, true
	c.mu.Unlock()
	go func() {
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			c.mu.Lock()
			c.stale = true
			c.mu.Unlock()
			go c.refresh()
		}
		cmd.Wait()
		c.mu.Lock()
		c.watching = false // reads go back to running the paste command
		c.mu.Unlock()
	}()
	go c.refresh()
}

// refresh reads the clipboard into the cache.
func (c *Clipboard) refresh() {
	var out bytes.Buffer
	err := c.run(c.Paste, nil, &out)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err == nil {
		c.cache, c.stale = out.Bytes(), false
	}
}

// Close finishes a pending write, so text copied just before quitting
// isn't lost, and stops the watcher.
func (c *Clipboard) Close() {
	c.mu.Lock()
	done := c.written
	busy := c.writing
	cmd := c.watchCmd
	c.watchCmd, c.watching = nil, false
	c.mu.Unlock()
	if busy && done != nil {
		select {
		case <-done:
		case <-time.After(Timeout):
		}
	}
	if cmd != nil && cmd.Process != nil {
		cmd.Process.Kill()
	}
}

// Read returns the clipboard content.
func (c *Clipboard) Read() ([]byte, error) {
	c.mu.Lock()
	if c.pending != nil {
		b := bytes.Clone(c.pending)
		c.mu.Unlock()
		return b, nil
	}
	if err := c.err; err != nil {
		c.err = nil
		c.mu.Unlock()
		return nil, err
	}
	if c.watching && !c.stale {
		b := bytes.Clone(c.cache)
		c.mu.Unlock()
		return b, nil
	}
	c.mu.Unlock()
	var out bytes.Buffer
	err := c.run(c.Paste, nil, &out)
	if err == nil {
		c.mu.Lock()
		if c.watching && c.pending == nil {
			c.cache, c.stale = out.Bytes(), false
		}
		c.mu.Unlock()
	}
	return out.Bytes(), err
}

// Write sets the clipboard content in the background. An error shows up
// on the next Read or Write.
func (c *Clipboard) Write(b []byte) error {
	b = bytes.Clone(b)
	if b == nil {
		b = []byte{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	err := c.err
	c.err = nil
	c.pending = b
	if c.watching {
		c.cache = b
	}
	if !c.writing {
		c.writing = true
		c.written = make(chan struct{})
		go c.writer(c.written)
	}
	return err
}

// writer writes the pending content until none is left; a newer write
// replaces one not yet started.
func (c *Clipboard) writer(done chan struct{}) {
	defer close(done)
	for {
		c.mu.Lock()
		b := c.pending
		if b == nil {
			c.writing = false
			c.mu.Unlock()
			return
		}
		c.mu.Unlock()
		err := c.run(c.Copy, bytes.NewReader(b), nil)
		c.mu.Lock()
		if err != nil {
			c.err = err
		}
		if bytes.Equal(c.pending, b) {
			c.pending = nil
		}
		c.mu.Unlock()
	}
}

func (c *Clipboard) run(argv []string, in *bytes.Reader, out *bytes.Buffer) error {
	if len(argv) == 0 {
		return errors.New("no clipboard command")
	}
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	if in != nil {
		cmd.Stdin = in
	}
	if out != nil {
		cmd.Stdout = out
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	// Copy tools may leave a process holding the selection; don't wait
	// for its output pipes.
	cmd.WaitDelay = 100 * time.Millisecond
	err := cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("%s: timed out", argv[0])
	}
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		if msg := bytes.TrimSpace(stderr.Bytes()); len(msg) > 0 {
			return fmt.Errorf("%s: %s", argv[0], msg)
		}
		return fmt.Errorf("%s: %w", argv[0], err)
	}
	return nil
}
