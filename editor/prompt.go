package editor

import (
	"unicode"
)

// prompt is a one-line input shown on the message line (":", "/", or a
// package's own prompt).
type prompt struct {
	prefix  string
	text    []rune
	cursor  int
	history *[]string
	histIdx int
	submit  func(c *Context, text string)
	from    *Mode // mode to return to
	// complete, if set, gives completions of the text before the
	// cursor: where they start (in runes) and the candidates.
	complete func(c *Context, text string) (int, []string)
	comp     *promptCompletion
	// change, if set, runs after each change of the text; done when the
	// prompt closes (before submit runs, on <CR>).
	change func(c *Context, text string)
	done   func(c *Context)
	last   string // the text change last saw
}

// promptChanged runs the prompt's change function if its text changed.
func (e *Editor) promptChanged() {
	p := e.prompt
	if p == nil || p.change == nil {
		return
	}
	if t := string(p.text); t != p.last {
		p.last = t
		p.change(e.ctx(), t)
	}
}

// Prompt asks for a line of input on the message line. submit runs with
// the text on <CR>; <Esc> cancels. history, if not nil, is navigated
// with <Up>/<Down> and extended on submit.
func (c *Context) Prompt(prefix string, history *[]string, submit func(c *Context, text string)) {
	e := c.e
	from := e.mode
	if from == e.Prompt {
		from = e.Normal
	}
	e.prompt = &prompt{prefix: prefix, history: history, submit: submit, from: from}
	if history != nil {
		e.prompt.histIdx = len(*history)
	}
	e.mode = e.Prompt
}

// PromptText is Prompt with initial text and no history.
func (c *Context) PromptText(prefix, initial string, submit func(c *Context, text string)) {
	c.Prompt(prefix, nil, submit)
	c.e.prompt.text = []rune(initial)
	c.e.prompt.cursor = len(c.e.prompt.text)
}

// InInsert reports whether insert mode is active.
func (c *Context) InInsert() bool { return c.e.inserting() }

// PromptFrom returns the mode the current prompt was opened from.
func (c *Context) PromptFrom() *Mode {
	if c.e.prompt == nil {
		return nil
	}
	return c.e.prompt.from
}

func promptKey(c *Context, k Key) {
	p := c.e.prompt
	if p == nil || k.Code != KeyRune || k.Mods&^ModShift != 0 {
		c.Message("unknown key %s", k)
		return
	}
	p.insert(string(k.Rune))
}

func (p *prompt) insert(s string) {
	r := []rune(s)
	p.text = append(p.text[:p.cursor], append(r, p.text[p.cursor:]...)...)
	p.cursor += len(r)
}

func promptAction(name string, fn func(c *Context, p *prompt)) *Action {
	return &Action{Name: name, NoRepeat: true, Fn: func(c *Context, _ int) {
		if c.e.prompt != nil {
			fn(c, c.e.prompt)
		}
	}}
}

// closePrompt returns to the mode the prompt was opened from.
func (e *Editor) closePrompt() *prompt {
	p := e.prompt
	e.prompt = nil
	e.mode = p.from
	if p.done != nil {
		p.done(e.ctx())
	}
	return p
}

var (
	ActionPromptSubmit = promptAction("prompt-submit", func(c *Context, p *prompt) {
		text := string(p.text)
		c.e.closePrompt()
		if p.history != nil && text != "" {
			h := *p.history
			if len(h) == 0 || h[len(h)-1] != text {
				*p.history = append(h, text)
			}
		}
		p.submit(c, text)
	})
	ActionPromptCancel = promptAction("prompt-cancel", func(c *Context, _ *prompt) {
		c.e.closePrompt()
	})
	ActionPromptBackspace = promptAction("prompt-backspace", func(c *Context, p *prompt) {
		if len(p.text) == 0 {
			if c.e.picker == nil {
				c.e.closePrompt()
			}
			return
		}
		if p.cursor > 0 {
			p.text = append(p.text[:p.cursor-1], p.text[p.cursor:]...)
			p.cursor--
		}
	})
	ActionPromptDelete = promptAction("prompt-delete", func(c *Context, p *prompt) {
		if p.cursor < len(p.text) {
			p.text = append(p.text[:p.cursor], p.text[p.cursor+1:]...)
		}
	})
	ActionPromptDeleteWord = promptAction("prompt-delete-word", func(c *Context, p *prompt) {
		i := p.cursor
		for i > 0 && unicode.IsSpace(p.text[i-1]) {
			i--
		}
		for i > 0 && !unicode.IsSpace(p.text[i-1]) {
			i--
		}
		p.text = append(p.text[:i], p.text[p.cursor:]...)
		p.cursor = i
	})
	ActionPromptClear = promptAction("prompt-clear", func(c *Context, p *prompt) {
		p.text = p.text[p.cursor:]
		p.cursor = 0
	})
	ActionPromptLeft  = promptAction("prompt-left", func(c *Context, p *prompt) { p.cursor = max(p.cursor-1, 0) })
	ActionPromptRight = promptAction("prompt-right", func(c *Context, p *prompt) { p.cursor = min(p.cursor+1, len(p.text)) })
	ActionPromptHome  = promptAction("prompt-home", func(c *Context, p *prompt) { p.cursor = 0 })
	ActionPromptEnd   = promptAction("prompt-end", func(c *Context, p *prompt) { p.cursor = len(p.text) })
	ActionPromptPrev  = promptAction("prompt-history-prev", func(c *Context, p *prompt) { p.historyMove(-1) })
	ActionPromptNext  = promptAction("prompt-history-next", func(c *Context, p *prompt) { p.historyMove(1) })
	// ActionPromptRegister inserts a register's content (<C-r>x).
	ActionPromptRegister = &Action{Name: "prompt-register", Arg: true, NoRepeat: true, Fn: func(c *Context, _ int) {
		if c.e.prompt == nil {
			return
		}
		r, err := c.GetRegister(c.Arg())
		if err != nil {
			c.Message("clipboard: %v", err)
		}
		c.e.prompt.insert(string(r.Joined()))
	}}
)

func (p *prompt) historyMove(d int) {
	if p.history == nil {
		return
	}
	h := *p.history
	i := min(max(p.histIdx+d, 0), len(h))
	if i == p.histIdx {
		return
	}
	p.histIdx = i
	if i == len(h) {
		p.text = nil
	} else {
		p.text = []rune(h[i])
	}
	p.cursor = len(p.text)
}

func installPrompt(e *Editor, must func(error)) {
	editing := map[string]*Action{
		"<BS>": ActionPromptBackspace, "<Del>": ActionPromptDelete,
		"<C-w>": ActionPromptDeleteWord, "<C-u>": ActionPromptClear,
		"<Left>": ActionPromptLeft, "<Right>": ActionPromptRight,
		"<Home>": ActionPromptHome, "<End>": ActionPromptEnd, "<C-a>": ActionPromptHome, "<C-e>": ActionPromptEnd,
		"<C-r>": ActionPromptRegister,
	}
	for keys, a := range editing {
		must(e.Prompt.Keys.Bind(keys, a))
		must(e.PickerMode.Keys.Bind(keys, a))
	}
	for keys, a := range map[string]*Action{
		"<CR>": ActionPromptSubmit, "<Esc>": ActionPromptCancel, "<C-c>": ActionPromptCancel,
		"<Up>": ActionPromptPrev, "<Down>": ActionPromptNext,
	} {
		must(e.Prompt.Keys.Bind(keys, a))
	}
	for keys, a := range map[string]*Action{
		"<CR>": ActionPickerAccept, "<Esc>": ActionPickerCancel, "<C-c>": ActionPickerCancel,
		"<Down>": ActionPickerNext, "<C-n>": ActionPickerNext, "<C-j>": ActionPickerNext, "<Tab>": ActionPickerNext,
		"<Up>": ActionPickerPrev, "<C-p>": ActionPickerPrev, "<C-k>": ActionPickerPrev, "<S-Tab>": ActionPickerPrev,
		"<C-q>": ActionPickerQuickfix,
	} {
		must(e.PickerMode.Keys.Bind(keys, a))
	}
	for keys, a := range map[string]*Action{
		"<C-n>": ActionMenuNext, "<Down>": ActionMenuNext, "<C-p>": ActionMenuPrev, "<Up>": ActionMenuPrev,
		"<CR>": ActionMenuAccept, "<C-y>": ActionMenuAccept, "<Tab>": ActionMenuAccept, "<C-e>": ActionMenuClose,
	} {
		must(e.MenuKeys.Bind(keys, a))
	}
}
