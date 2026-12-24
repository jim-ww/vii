package editor

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// :set changes options for the session, as in vim: boolean options with
// "name", "noname", "invname" or "name!", numbers and strings with
// "name=value", and "name?" shows a value. Settings made in main.go are
// the starting values; nothing is saved.

// setOption is an option :set knows: its names and how to read and
// change it.
type setOption struct {
	names []string
	// get returns the value: a bool for boolean options, else a string.
	get func(c *Context) any
	set func(c *Context, v string) error
}

// Setting is an option a package adds to :set.
type Setting struct {
	// Names are its name and abbreviations ("foldmethod", "fdm").
	Names []string
	// Get returns the value: a bool makes it a boolean option, anything
	// else is shown with %v.
	Get func(c *Context) any
	// Set changes it: v is "true" or "false" for a boolean option, else
	// the text after "=". An error is shown and leaves it unchanged.
	Set func(c *Context, v string) error
}

// AddSetting adds an option to :set.
func (e *Editor) AddSetting(s Setting) {
	e.settings = append(e.settings, setOption{names: s.Names, get: s.Get, set: s.Set})
}

// allOptions returns the core's options and the packages'.
func (e *Editor) allOptions() []setOption {
	return append(slices.Clip(setOptions), e.settings...)
}

func boolOption(get func(c *Context) *bool, names ...string) setOption {
	return setOption{names: names,
		get: func(c *Context) any { return *get(c) },
		set: func(c *Context, v string) error { *get(c) = v == "true"; return nil },
	}
}

func intOption(get func(c *Context) *int, names ...string) setOption {
	return setOption{names: names,
		get: func(c *Context) any { return strconv.Itoa(*get(c)) },
		set: func(c *Context, v string) error {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return fmt.Errorf("invalid number: %s", v)
			}
			*get(c) = n
			return nil
		},
	}
}

// lineNumbers returns the gutter's line number column, if any.
func lineNumbers(e *Editor) (int, *LineNumbers) {
	for i, g := range e.Gutter {
		switch n := g.(type) {
		case LineNumbers:
			return i, &n
		case *LineNumbers:
			return i, n
		}
	}
	return -1, nil
}

// setNumbers shows or hides line numbers, absolute or relative.
func setNumbers(e *Editor, on, relative bool) {
	i, n := lineNumbers(e)
	switch {
	case !on && i >= 0:
		e.Gutter = append(e.Gutter[:i:i], e.Gutter[i+1:]...)
	case on && i >= 0:
		n.Relative = relative
		e.Gutter[i] = *n
	case on:
		e.Gutter = append(e.Gutter, LineNumbers{Relative: relative})
	}
}

// indentOf describes an indentation unit as vim's expandtab and
// shiftwidth.
func indentOf(unit string, tabWidth int) (expand bool, width int) {
	if strings.HasPrefix(unit, " ") {
		return true, len(unit)
	}
	return false, tabWidth
}

func (c *Context) indentUnit() string {
	if u := c.Buffer().Indent; u != "" {
		return u
	}
	return c.e.Indent
}

var setOptions = []setOption{
	boolOption(func(c *Context) *bool { return &c.e.Wrap }, "wrap"),
	boolOption(func(c *Context) *bool { return &c.e.WrapWords }, "linebreak", "lbr"),
	boolOption(func(c *Context) *bool { return &c.e.BreakIndent }, "breakindent", "bri"),
	boolOption(func(c *Context) *bool { return &c.e.IgnoreCase }, "ignorecase", "ic"),
	boolOption(func(c *Context) *bool { return &c.e.SmartCase }, "smartcase", "scs"),
	boolOption(func(c *Context) *bool { return &c.e.IncSearch }, "incsearch", "is"),
	boolOption(func(c *Context) *bool { return &c.e.HLSearch }, "hlsearch", "hls"),
	intOption(func(c *Context) *int { return &c.e.ScrollOff }, "scrolloff", "so"),
	intOption(func(c *Context) *int { return &c.e.SideScrollOff }, "sidescrolloff", "siso"),
	intOption(func(c *Context) *int { return &c.e.TextWidth }, "textwidth", "tw"),
	intOption(func(c *Context) *int { return &c.e.FoldLevel }, "foldlevel", "fdl"),
	{
		names: []string{"foldmethod", "fdm"},
		get: func(c *Context) any {
			if c.e.FoldMethod == "" {
				return "manual"
			}
			return c.e.FoldMethod
		},
		set: func(c *Context, v string) error {
			if _, ok := c.e.foldSources[v]; !ok && v != "manual" && v != "indent" {
				return fmt.Errorf("unknown foldmethod: %s", v)
			}
			c.e.FoldMethod = v
			for _, b := range c.e.buffers {
				b.folds.found, b.folds.askedAny = false, false
			}
			c.e.checkFolds()
			return nil
		},
	},
	{
		names: []string{"foldenable", "fen"},
		get:   func(c *Context) any { return !c.Buffer().folds.disabled },
		set: func(c *Context, v string) error {
			c.Buffer().folds.disabled = v != "true"
			c.Buffer().folds.changed()
			return nil
		},
	},
	{
		names: []string{"keywordprg", "kp"},
		get:   func(c *Context) any { return c.e.KeywordPrg },
		set:   func(c *Context, v string) error { c.e.KeywordPrg = v; return nil },
	},
	// Line numbers: number shows them, relativenumber makes them
	// relative (the cursor line's stays absolute, like vim's nu+rnu).
	{
		names: []string{"number", "nu"},
		get:   func(c *Context) any { _, n := lineNumbers(c.e); return n != nil },
		set: func(c *Context, v string) error {
			_, n := lineNumbers(c.e)
			switch {
			case v == "true" && n == nil:
				setNumbers(c.e, true, false)
			case v != "true" && n != nil && !n.Relative:
				setNumbers(c.e, false, false)
			}
			return nil
		},
	},
	{
		names: []string{"relativenumber", "rnu"},
		get:   func(c *Context) any { _, n := lineNumbers(c.e); return n != nil && n.Relative },
		set: func(c *Context, v string) error {
			_, n := lineNumbers(c.e)
			switch {
			case v == "true":
				setNumbers(c.e, true, true)
			case n != nil:
				setNumbers(c.e, true, false)
			}
			return nil
		},
	},
	{
		names: []string{"tabstop", "ts"},
		get:   func(c *Context) any { return strconv.Itoa(c.Buffer().TabWidth()) },
		set: func(c *Context, v string) error {
			n, err := strconv.Atoi(v)
			if err != nil || n <= 0 {
				return fmt.Errorf("invalid number: %s", v)
			}
			c.Buffer().SetTabWidth(n)
			return nil
		},
	},
	{
		names: []string{"shiftwidth", "sw"},
		get: func(c *Context) any {
			_, w := indentOf(c.indentUnit(), c.Buffer().TabWidth())
			return strconv.Itoa(w)
		},
		set: func(c *Context, v string) error {
			n, err := strconv.Atoi(v)
			if err != nil || n <= 0 {
				return fmt.Errorf("invalid number: %s", v)
			}
			if expand, _ := indentOf(c.indentUnit(), c.Buffer().TabWidth()); expand {
				c.Buffer().Indent = strings.Repeat(" ", n)
			} else {
				c.Buffer().SetTabWidth(n)
			}
			return nil
		},
	},
	{
		names: []string{"expandtab", "et"},
		get: func(c *Context) any {
			expand, _ := indentOf(c.indentUnit(), c.Buffer().TabWidth())
			return expand
		},
		set: func(c *Context, v string) error {
			expand, w := indentOf(c.indentUnit(), c.Buffer().TabWidth())
			switch {
			case v == "true" && !expand:
				c.Buffer().Indent = strings.Repeat(" ", w)
			case v != "true" && expand:
				c.Buffer().Indent = "\t"
			}
			return nil
		},
	},
	{
		names: []string{"filetype", "ft"},
		get: func(c *Context) any {
			if l := c.Buffer().Language(); l != nil {
				return l.Name
			}
			return ""
		},
		set: func(c *Context, v string) error {
			var l *Language
			if v != "" {
				if l = c.e.Language(v); l == nil {
					return fmt.Errorf("unknown language: %s", v)
				}
			}
			c.e.setLanguage(c.Buffer(), l)
			return nil
		},
	},
}

func findOption(c *Context, name string) (setOption, bool) {
	for _, o := range c.e.allOptions() {
		for _, n := range o.names {
			if n == name {
				return o, true
			}
		}
	}
	return setOption{}, false
}

func optionValue(o setOption, c *Context) string {
	switch v := o.get(c).(type) {
	case bool:
		if v {
			return "  " + o.names[0]
		}
		return "no" + o.names[0]
	default:
		return fmt.Sprintf("  %s=%v", o.names[0], v)
	}
}

// CmdSet changes or shows options (:set, :setlocal).
var CmdSet = cmd("set", func(c *Context) error {
	args := strings.Fields(c.Args())
	if len(args) == 0 {
		var lines []string
		for _, o := range c.e.allOptions() {
			lines = append(lines, optionValue(o, c))
		}
		c.ShowInfo(&Info{Lines: lines, Title: "options", Center: true})
		return nil
	}
	var shown []string
	for _, a := range args {
		name, value, hasValue := strings.Cut(a, "=")
		if !hasValue {
			name, value, hasValue = strings.Cut(a, ":")
		}
		query := strings.HasSuffix(name, "?")
		name = strings.TrimSuffix(name, "?")
		toggle := strings.HasSuffix(name, "!")
		name = strings.TrimSuffix(name, "!")
		o, ok := findOption(c, name)
		off, inv := false, false
		if !ok {
			if n, cut := strings.CutPrefix(name, "no"); cut {
				o, ok, off = findOptionOK(c, n)
			} else if n, cut := strings.CutPrefix(name, "inv"); cut {
				o, ok, inv = findOptionOK(c, n)
			}
		}
		if !ok {
			return fmt.Errorf("unknown option: %s", name)
		}
		cur := o.get(c)
		_, isBool := cur.(bool)
		switch {
		case query || !isBool && !hasValue:
			shown = append(shown, strings.TrimSpace(optionValue(o, c)))
			continue
		case isBool && hasValue:
			return fmt.Errorf("%s takes no value", o.names[0])
		case !isBool && (off || inv || toggle):
			return fmt.Errorf("%s is not a boolean option", o.names[0])
		}
		v := value
		if isBool {
			on := !off
			if inv || toggle {
				on = !cur.(bool)
			}
			v = strconv.FormatBool(on)
		}
		if err := o.set(c, v); err != nil {
			return err
		}
	}
	if len(shown) > 0 {
		c.Message("%s", strings.Join(shown, " "))
	}
	return nil
})

func findOptionOK(c *Context, name string) (setOption, bool, bool) {
	o, ok := findOption(c, name)
	return o, ok, ok
}

// CompleteOptions completes option names for :set.
func CompleteOptions(c *Context, prefix string) []string {
	var out []string
	for _, o := range c.e.allOptions() {
		if strings.HasPrefix(o.names[0], prefix) {
			out = append(out, o.names[0])
		}
	}
	return out
}
