// Package osclip implements editor.Clipboard with the platform's
// clipboard tools.
package osclip

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"time"

	"github.com/jim-ww/vii/editor"
)

// Timeout bounds every clipboard operation.
const Timeout = time.Second

// Clipboard runs external commands to copy and paste.
type Clipboard struct {
	Copy, Paste []string
}

var _ editor.Clipboard = (*Clipboard)(nil)

// Detect returns a clipboard for the current environment, or nil if no
// supported tool is available.
func Detect() *Clipboard {
	var candidates []Clipboard
	switch {
	case runtime.GOOS == "darwin":
		candidates = append(candidates, Clipboard{[]string{"pbcopy"}, []string{"pbpaste"}})
	case os.Getenv("WAYLAND_DISPLAY") != "":
		candidates = append(candidates, Clipboard{[]string{"wl-copy"}, []string{"wl-paste", "--no-newline"}})
		fallthrough
	case os.Getenv("DISPLAY") != "":
		candidates = append(candidates,
			Clipboard{[]string{"xclip", "-selection", "clipboard", "-in"}, []string{"xclip", "-selection", "clipboard", "-out"}},
			Clipboard{[]string{"xsel", "--clipboard", "--input"}, []string{"xsel", "--clipboard", "--output"}},
		)
	}
	for _, c := range candidates {
		if _, err := exec.LookPath(c.Copy[0]); err != nil {
			continue
		}
		if _, err := exec.LookPath(c.Paste[0]); err != nil {
			continue
		}
		return &c
	}
	return nil
}

// Read returns the clipboard content.
func (c *Clipboard) Read() ([]byte, error) {
	var out bytes.Buffer
	err := c.run(c.Paste, nil, &out)
	return out.Bytes(), err
}

// Write sets the clipboard content.
func (c *Clipboard) Write(b []byte) error {
	return c.run(c.Copy, bytes.NewReader(b), nil)
}

func (c *Clipboard) run(argv []string, in *bytes.Reader, out *bytes.Buffer) error {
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
