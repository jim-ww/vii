//go:build unix

package term

import (
	"syscall"

	"github.com/gdamore/tcell/v3"
)

// suspend restores the terminal and stops the process group, like a
// shell's job control; the terminal is taken back after the shell
// resumes it.
func suspend(s tcell.Screen) {
	if err := s.Suspend(); err != nil {
		return
	}
	syscall.Kill(0, syscall.SIGTSTP)
	s.Resume()
}
