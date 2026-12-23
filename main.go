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
	var b *editor.Buffer
	switch len(args) {
	case 0:
		b = editor.NewBuffer("", text.FromBytes(nil))
	case 1:
		var err error
		if b, err = editor.OpenBuffer(fsys, args[0]); err != nil {
			return err
		}
	default:
		return fmt.Errorf("usage: vii [file]")
	}
	defer b.Close()
	e := editor.New(b)
	e.FS = fsys
	if c := osclip.Detect(); c != nil {
		e.Registers.Clipboard = c
	}
	return term.Run(e)
}
