// Command vii is the editor with minimal defaults. Personal setups write
// their own main.go importing the editor packages.
package main

import (
	"fmt"
	"os"

	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/osclip"
	"github.com/jim-ww/vii/osfs"
	"github.com/jim-ww/vii/term"
	"github.com/jim-ww/vii/text"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "vii:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fsys := osfs.FS{}
	b := editor.NewBuffer("", text.FromBytes(nil))
	if len(args) > 0 {
		var err error
		if b, err = editor.OpenBuffer(fsys, args[0]); err != nil {
			return err
		}
	}
	e := editor.New(b)
	e.FS = fsys
	for _, path := range args[1:] {
		if _, err := e.OpenFile(path); err != nil {
			return err
		}
	}
	defer func() {
		for _, b := range e.Buffers() {
			b.Close()
		}
	}()
	if c := osclip.Detect(); c != nil {
		e.Registers.Clipboard = c
	}
	return term.Run(e)
}
