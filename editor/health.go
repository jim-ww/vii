package editor

import (
	"fmt"
	"slices"
)

// :health shows what is set up for the current buffer and whether it
// works: the buffer, the contributions for its language (servers,
// formatters, linters) with their state, and sections packages add.

type healthCheck struct {
	name string
	fn   func(c *Context) []string
}

// AddHealthCheck adds a section to :health; fn returns its lines.
func (e *Editor) AddHealthCheck(name string, fn func(c *Context) []string) {
	e.health = append(e.health, healthCheck{name, fn})
}

// CmdHealth shows the health report (:health).
var CmdHealth = cmd("health", func(c *Context) error {
	e := c.e
	b := c.Buffer()
	lang := "none"
	if b.lang != nil {
		lang = b.lang.Name
	}
	lines := []string{
		"buffer",
		"  " + b.DisplayName(),
		fmt.Sprintf("  language %s, %d bytes, indent %q", lang, b.Text().Size(), b.Indent),
	}
	if e.FS == nil {
		lines = append(lines, "  ✗ no file access")
	}
	if e.Registers.Clipboard == nil {
		lines = append(lines, "  ✗ no system clipboard tool (wl-copy, xclip, xsel or pbcopy)")
	} else {
		lines = append(lines, "  ✓ system clipboard")
	}
	// Contributions for this language: their state, or why they're off.
	var contrib []string
	for _, ct := range e.contributions {
		if len(ct.Languages) == 0 || b.lang == nil || !slices.Contains(ct.Languages, b.lang.Name) {
			continue
		}
		state := "not used here (its When is false)"
		if b.attachedSet[ct] {
			state = "attached"
			if ct.Health != nil {
				state = ct.Health(c, b)
			}
		}
		contrib = append(contrib, fmt.Sprintf("  %-28s %s", ct.Name+" ("+ct.source+")", state))
	}
	if len(contrib) > 0 {
		lines = append(lines, "", "for "+lang)
		lines = append(lines, contrib...)
	}
	for _, h := range e.health {
		if hl := h.fn(c); len(hl) > 0 {
			lines = append(lines, "", h.name)
			for _, l := range hl {
				lines = append(lines, "  "+l)
			}
		}
	}
	c.ShowInfo(&Info{Lines: lines, Title: "health", Center: true})
	return nil
})

func installHealth(e *Editor, must func(error)) {
	must(e.Command(CmdHealth, "health", "checkhealth"))
}
