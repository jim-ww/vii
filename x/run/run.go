// Package run binds keys to programs that take over the terminal: a
// shell, a file manager, git tools, an AI agent. Arguments can name the
// current file, its directory, the project root and the cursor line, and
// a file manager's choice can be opened.
package run

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/term"
)

// Command is a program to run.
type Command struct {
	// Args is the command line. {file}, {dir}, {root} and {line} are
	// replaced by the current file (the project root if none), its
	// directory, the project root (the nearest directory with .git, else
	// the working directory) and the cursor line.
	Args []string
	// Dir is where it runs: "root" (default), "dir" or "cwd".
	Dir string
	// Open opens the file named by the first line of the program's
	// standard output (a file manager's selection), which is then not
	// shown on the terminal.
	Open bool
	// Wait asks for Enter before returning to the editor, so output
	// stays readable.
	Wait bool
	// Save writes the buffer first if it is modified.
	Save bool
}

// Config maps keys (vim notation, normal mode) to commands.
type Config struct {
	Commands map[string]Command
}

// Defaults: a shell on <Space>t.
func Defaults() Config {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "sh"
	}
	return Config{Commands: map[string]Command{"<Space>t": {Args: []string{shell}}}}
}

// Bundle installs the defaults.
func Bundle() editor.Package { return Defaults().Bundle() }

// Bundle installs this configuration.
func (cfg Config) Bundle() editor.Package {
	return editor.PackageFunc("run", func(e *editor.Editor) error {
		keys := make([]string, 0, len(cfg.Commands))
		for k := range cfg.Commands {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			cmd := cfg.Commands[k]
			if len(cmd.Args) == 0 {
				return fmt.Errorf("run: %s: no command", k)
			}
			name := "run " + filepath.Base(cmd.Args[0])
			if err := e.Normal.Keys.Bind(k, &editor.Action{Name: name, NoRepeat: true, Fn: func(c *editor.Context, _ int) { Run(c, cmd) }}); err != nil {
				return err
			}
		}
		return nil
	})
}

// Root returns the project root for path: the nearest directory with
// .git, else the working directory.
func Root(path string) string {
	wd, _ := os.Getwd()
	if path == "" {
		path = filepath.Join(wd, "x")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return wd
	}
	for d := filepath.Dir(abs); ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		if filepath.Dir(d) == d {
			return wd
		}
	}
}

// Run runs cmd for the current buffer.
func Run(c *editor.Context, cmd Command) {
	b := c.Buffer()
	if cmd.Save && b.Modified() && b.Path != "" {
		// Saved as :w does, with the save hooks (formatting), then run.
		c.Save(func(c *editor.Context, err error) {
			if err != nil {
				c.Message("%v", err)
				return
			}
			run(c, cmd)
		})
		return
	}
	run(c, cmd)
}

func run(c *editor.Context, cmd Command) {
	if len(cmd.Args) == 0 {
		c.Message("run: no command")
		return
	}
	b := c.Buffer()
	root := Root(b.Path)
	file := root
	if b.Path != "" {
		file, _ = filepath.Abs(b.Path)
	}
	dir := root
	if b.Path != "" {
		dir = filepath.Dir(file)
	}
	line, _ := b.Text().LineOf(c.Window().Selections()[c.Window().Primary()].Head)
	r := strings.NewReplacer("{file}", file, "{dir}", dir, "{root}", root, "{line}", strconv.FormatInt(line+1, 10))
	args := make([]string, len(cmd.Args))
	for i, a := range cmd.Args {
		args[i] = r.Replace(a)
	}
	x := exec.Command(args[0], args[1:]...)
	switch cmd.Dir {
	case "dir":
		x.Dir = dir
	case "cwd":
	default:
		x.Dir = root
	}
	var out bytes.Buffer
	if cmd.Open {
		x.Stdout = &out
	}
	run := term.Program(x)
	c.RunInteractive(func() error {
		err := run()
		if cmd.Wait {
			code := 0
			if x.ProcessState != nil {
				code = x.ProcessState.ExitCode()
			}
			fmt.Printf("\n[exit %d] press Enter", code)
			bufio.NewReader(os.Stdin).ReadString('\n')
			return nil
		}
		return err
	}, func(c *editor.Context, err error) {
		if err != nil && !cmd.Wait {
			c.Message("%s: %v", args[0], err)
		}
		if !cmd.Open {
			return
		}
		first, _, _ := strings.Cut(strings.TrimSpace(out.String()), "\n")
		if first == "" {
			return
		}
		if !filepath.IsAbs(first) {
			first = filepath.Join(x.Dir, first)
		}
		nb, err := c.Editor().OpenFile(first)
		if err != nil {
			c.Message("%v", err)
			return
		}
		c.Editor().Show(c.Window(), nb)
	})
}
