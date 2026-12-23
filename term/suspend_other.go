//go:build !unix

package term

import "github.com/gdamore/tcell/v3"

func suspend(tcell.Screen) {}
