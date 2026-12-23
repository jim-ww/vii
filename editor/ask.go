package editor

// keyQuestion is a pending AskKey.
type keyQuestion struct {
	prompt string
	fn     func(c *Context, k Key)
}

// AskKey shows prompt and passes the next key to fn instead of the
// current mode; fn may ask again. Bindings don't apply to that key.
func (c *Context) AskKey(prompt string, fn func(c *Context, k Key)) {
	c.e.askKey = &keyQuestion{prompt, fn}
	c.e.msg = prompt
}

// Asking reports whether a key question is pending.
func (e *Editor) Asking() bool { return e.askKey != nil }
