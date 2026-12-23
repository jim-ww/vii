package term

import (
	"os"
	"os/exec"
)

// Program returns a function running cmd on the terminal (its standard
// streams, unless set), for editor.Context.RunInteractive.
func Program(cmd *exec.Cmd) func() error {
	return func() error {
		if cmd.Stdin == nil {
			cmd.Stdin = os.Stdin
		}
		if cmd.Stdout == nil {
			cmd.Stdout = os.Stdout
		}
		if cmd.Stderr == nil {
			cmd.Stderr = os.Stderr
		}
		return cmd.Run()
	}
}
