// Package app starts vii: it reads the command line, opens the files,
// connects the file system, clipboard and terminal, installs packages and
// runs until the editor quits.
//
//	func main() {
//		app.Run(golang.Bundle(), git.Bundle())
//	}
//
// For full control, use New and Main, or skip this package and wire
// editor, osfs, osclip and term yourself.
package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/osclip"
	"github.com/jim-ww/vii/osfs"
	"github.com/jim-ww/vii/term"
	"github.com/jim-ww/vii/text"
)

// Run starts the editor with packages and the command line arguments,
// and exits the program when it quits (with status 1 on an error).
//
// With --check-config it only installs the packages and reports
// configuration errors.
func Run(pkgs ...editor.Package) {
	if len(os.Args) == 2 && os.Args[1] == "--check-config" {
		if err := Check(pkgs...); err != nil {
			fmt.Fprintln(os.Stderr, "vii:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	e, err := New(os.Args[1:], pkgs...)
	if err == nil {
		err = Main(e)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "vii:", err)
		os.Exit(1)
	}
	os.Exit(0)
}

const usage = "usage: vii [+line] [file ...]"

// New creates an editor for args — files to open, "+N" to start the first
// one at line N — with the real file system and clipboard, and installs
// pkgs.
func New(args []string, pkgs ...editor.Package) (*editor.Editor, error) {
	if err := errors.Join(configErrors...); err != nil {
		return nil, err
	}
	var files []string
	line := 0
	for i, a := range args {
		switch {
		case a == "--":
			files = append(files, args[i+1:]...)
			args = nil
		case a == "-h" || a == "--help":
			return nil, fmt.Errorf("%s", usage)
		case strings.HasPrefix(a, "+") && len(a) > 1:
			n, err := strconv.Atoi(a[1:])
			if err != nil {
				return nil, fmt.Errorf("bad line %q; %s", a, usage)
			}
			line = n
		case strings.HasPrefix(a, "-") && a != "-":
			return nil, fmt.Errorf("unknown option %s; %s", a, usage)
		default:
			files = append(files, a)
		}
		if args == nil {
			break
		}
	}
	fsys := osfs.FS{}
	b := editor.NewBuffer("", text.FromBytes(nil))
	if len(files) > 0 {
		var err error
		if b, err = editor.OpenBuffer(fsys, files[0]); err != nil {
			return nil, err
		}
	}
	e := editor.New(b)
	e.FS = fsys
	e.Home, _ = os.UserHomeDir()
	e.Open = openExternal
	e.Program = func(argv []string) func() error { return term.Program(exec.Command(argv[0], argv[1:]...)) }
	if c := osclip.Detect(); c != nil {
		c.Start()
		e.Registers.Clipboard = c
		e.Subscribe(func(_ *editor.Context, ev editor.Event) {
			if _, ok := ev.(editor.Closing); ok {
				c.Close() // finish writing what was copied last
			}
		})
	}
	for _, f := range files[min(1, len(files)):] {
		if _, err := e.OpenFile(f); err != nil {
			return nil, err
		}
	}
	e.SetArgList(files)
	if err := e.Use(pkgs...); err != nil {
		return nil, err
	}
	if line > 0 {
		e.Execute(strconv.Itoa(line))
	}
	return e, nil
}

// openExternal opens a URL or file with the system's handler, without
// waiting for it or letting it write to the terminal.
func openExternal(target string) error {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	cmd := exec.Command(name, target)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// Check reports settings errors (Configure) and installs pkgs in an
// editor without files, reporting conflicts.
func Check(pkgs ...editor.Package) error {
	if err := errors.Join(configErrors...); err != nil {
		return err
	}
	return editor.New(editor.NewBuffer("", text.FromBytes(nil))).Use(pkgs...)
}

// Main runs e in the terminal until it quits, then closes it.
func Main(e *editor.Editor) error {
	defer e.Close()
	return term.Run(e)
}
