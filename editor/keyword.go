package editor

import (
	"strconv"
	"strings"
)

// K looks up the word under the cursor with KeywordPrg (vim's
// keywordprg): a program run on the terminal through Program, or an ex
// command when it starts with ":". A count is passed before the word, as
// a man section.

var ActionKeyword = &Action{Name: "keyword-lookup", NoRepeat: true, Fn: func(c *Context, n int) {
	e := c.e
	t := c.Text()
	r := wordObject(t, c.Window().Selections()[c.Window().Primary()].Head, false)
	w, err := t.Bytes(r.Start, r.End-r.Start)
	word := strings.TrimSpace(string(w))
	if err != nil || word == "" {
		c.Message("no word under cursor")
		return
	}
	prg := strings.TrimSpace(e.KeywordPrg)
	if prg == "" {
		c.Message("no keywordprg")
		return
	}
	if cmd, ok := strings.CutPrefix(prg, ":"); ok {
		if n > 0 {
			cmd += " " + strconv.Itoa(n)
		}
		e.Execute(cmd + " " + word)
		return
	}
	if e.Program == nil {
		c.Message("can't run %s", prg)
		return
	}
	argv := strings.Fields(prg)
	if n > 0 {
		argv = append(argv, strconv.Itoa(n))
	}
	argv = append(argv, word)
	c.RunInteractive(e.Program(argv), func(c *Context, err error) {
		if err != nil {
			c.Message("%s: %v", argv[0], err)
		}
	})
}}
