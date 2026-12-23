package editor

// Interactive is a program that takes over the terminal (a file manager,
// a shell, a debugger): the shell running the editor releases the
// terminal, runs it, and takes the terminal back.
type Interactive struct {
	Run  func() error
	Done func(c *Context, err error)
}

// RunInteractive runs run with the terminal released (see term.Program
// for running a command), then calls done (if not nil) on the main loop.
// Subscribers get FocusGained afterwards.
func (c *Context) RunInteractive(run func() error, done func(c *Context, err error)) {
	c.e.interactive = &Interactive{Run: run, Done: done}
}

// TakeInteractive returns the program waiting to run, clearing it. The
// terminal shell runs it with the terminal released and then calls
// InteractiveDone.
func (e *Editor) TakeInteractive() *Interactive {
	in := e.interactive
	e.interactive = nil
	return in
}

// InteractiveDone reports that in finished with err.
func (e *Editor) InteractiveDone(in *Interactive, err error) {
	if in.Done != nil {
		e.runCallback("interactive", "", func(c *Context) { in.Done(c, err) })
	}
	e.emit(FocusGained{})
}
