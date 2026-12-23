package editor

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"github.com/jim-ww/vii/text"
)

// CmdNormal runs keys as typed in normal mode on every line of the range,
// or the cursor line (:normal A;). Keys use vim notation; insert or
// visual mode is left after each line.
var CmdNormal = cmd("normal", func(c *Context) error {
	keys, err := ParseKeys(strings.TrimPrefix(c.cmd.raw, " ")) // the separating space only
	if err != nil {
		return err
	}
	if len(keys) == 0 {
		return errorf("usage: normal keys")
	}
	e := c.e
	t := c.Text()
	var first, last int64
	if r, ok := c.Lines(); ok {
		first, last = r.First, r.Last
	} else {
		l, _ := t.LineOf(c.Window().Selections()[c.Window().Primary()].Head)
		first, last = l, l
	}
	// Marks keep each line's start as earlier lines change.
	b := c.Buffer()
	var marks []text.Mark
	for l := first; l <= last; l++ {
		start, err := b.Text().LineStart(l)
		if err != nil {
			break
		}
		marks = append(marks, b.Marks().Add(start, text.Left))
	}
	defer func() {
		for _, m := range marks {
			b.Marks().Remove(m)
		}
	}()
	e.mode = e.Normal
	esc := Key{Code: KeyEsc}
	for _, m := range marks {
		off, ok := b.Marks().Get(m)
		if !ok {
			continue
		}
		c.Window().SetSelections([]Selection{Cursor(off)}, 0)
		e.reset() // no state left from the command line
		for _, k := range keys {
			e.handleInput(k)
		}
		for e.mode != e.Normal {
			before := e.mode
			e.handleInput(esc)
			if e.mode == before {
				break
			}
		}
	}
	return nil
})

// CmdSort sorts the lines of the range, or the whole text (:sort). Flags:
// n numeric (by the first number in each line), i ignoring case, u
// dropping duplicates; ! reverses.
var CmdSort = cmd("sort", func(c *Context) error {
	flags := c.Args()
	t := c.Text()
	first, last := int64(0), lastLine(t)
	if r, ok := c.Lines(); ok {
		first, last = r.First, r.Last
	}
	start, err := t.LineStart(first)
	if err != nil {
		return err
	}
	end := t.Size()
	if next, err := t.LineStart(last + 1); err == nil {
		end = next
	}
	b, err := t.Bytes(start, end-start)
	if err != nil {
		return err
	}
	src := string(b)
	final := strings.HasSuffix(src, "\n")
	lines := strings.Split(strings.TrimSuffix(src, "\n"), "\n")
	key := func(s string) string {
		if strings.Contains(flags, "i") {
			return strings.ToLower(s)
		}
		return s
	}
	num := func(s string) (float64, bool) {
		i := strings.IndexAny(s, "-0123456789")
		if i < 0 {
			return 0, false
		}
		j := i + 1
		for j < len(s) && (s[j] >= '0' && s[j] <= '9' || s[j] == '.') {
			j++
		}
		v, err := strconv.ParseFloat(s[i:j], 64)
		return v, err == nil
	}
	slices.SortStableFunc(lines, func(a, b string) int {
		if strings.Contains(flags, "n") {
			x, okx := num(a)
			y, oky := num(b)
			switch {
			case !okx && oky:
				return -1
			case okx && !oky:
				return 1
			case okx && oky && x != y:
				return cmp.Compare(x, y)
			}
			return 0
		}
		return strings.Compare(key(a), key(b))
	})
	if c.Bang() {
		slices.Reverse(lines)
	}
	if strings.Contains(flags, "u") {
		lines = slices.CompactFunc(lines, func(a, b string) bool { return key(a) == key(b) })
	}
	out := strings.Join(lines, "\n")
	if final {
		out += "\n"
	}
	if out != src {
		c.Buffer().Replace(start, end-start, []byte(out))
	}
	c.Window().SetSelections([]Selection{Cursor(start)}, 0)
	return nil
})

func installExCommands(e *Editor, must func(error)) {
	must(e.Command(CmdNormal, "normal", "norm"))
	must(e.Command(CmdSort, "sort", "sor"))
}
