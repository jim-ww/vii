package editor

import (
	"errors"
	"strings"
	"testing"

	"github.com/jim-ww/vii/text"
)

// Headless harness: a buffer state is written as text with "|" before
// each cursor.

func parseState(t *testing.T, s string) (string, []Selection) {
	t.Helper()
	var sels []Selection
	var b strings.Builder
	for i := range len(s) {
		if s[i] == '|' {
			sels = append(sels, Cursor(int64(b.Len())))
			continue
		}
		b.WriteByte(s[i])
	}
	if len(sels) == 0 {
		t.Fatalf("state %q has no cursor", s)
	}
	return b.String(), sels
}

func formatState(e *Editor) string {
	s := e.Window().Buffer().Text().String()
	sels := e.Window().Selections()
	var b strings.Builder
	for i := len(sels) - 1; i >= 0; i-- {
		h := sels[i].Head
		s = s[:h] + "|" + s[h:]
	}
	b.WriteString(s)
	return b.String()
}

func newEditor(t *testing.T, state string) *Editor {
	t.Helper()
	content, sels := parseState(t, state)
	e := New(NewBuffer("test", text.FromBytes([]byte(content))))
	e.MessageLine = true // the layouts in tests count on it
	e.Window().SetSelections(sels, 0)
	return e
}

func typeKeys(t *testing.T, e *Editor, keys string) {
	t.Helper()
	seq, err := ParseKeys(keys)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range seq {
		e.Handle(k)
	}
}

// checkText types keys in state in, checks the text is want and
// returns the editor.
func checkText(t *testing.T, in, keys, want string) *Editor {
	t.Helper()
	e := newEditor(t, in)
	typeKeys(t, e, keys)
	if got := e.Window().Buffer().Text().String(); got != want {
		t.Errorf("%q + %s = %q, want %q (%s)", in, keys, got, want, e.Message())
	}
	return e
}

// checkState types keys in state in, checks the state is want and
// returns the editor.
func checkState(t *testing.T, in, keys, want string) *Editor {
	t.Helper()
	e := newEditor(t, in)
	typeKeys(t, e, keys)
	if got := formatState(e); got != want {
		t.Errorf("%q + %s = %q, want %q (%s)", in, keys, got, want, e.Message())
	}
	return e
}

func TestEditing(t *testing.T) {
	tests := []struct {
		name, in, keys, want string
	}{
		// motions
		{"l", "|abc", "l", "a|bc"},
		{"l stops at line end", "a|bc\nd", "5l", "ab|c\nd"},
		{"h", "ab|c", "2h", "|abc"},
		{"h stays in line", "a\n|b", "h", "a\n|b"},
		{"j keeps column", "ab|cd\nx\nabcd", "jj", "abcd\nx\nab|cd"},
		{"j to short line", "ab|cd\nx\nabcd", "j", "abcd\n|x\nabcd"},
		{"k", "abcd\nab|cd", "k", "ab|cd\nabcd"},
		{"j counts", "|a\nb\nc\nd", "2j", "a\nb\n|c\nd"},
		{"j at last line", "a\n|b\n", "j", "a\n|b\n"},
		{"$ and j", "|abcd\nab\nabcdef", "$jj", "abcd\nab\nabcde|f"},
		{"0", "ab|c", "0", "|abc"},
		{"^", "  a|b", "^", "  |ab"},
		{"w", "|foo bar", "w", "foo |bar"},
		{"w punct", "|foo.bar", "w", "foo|.bar"},
		{"w across lines", "foo |bar\n  baz", "w", "foo bar\n  |baz"},
		{"w empty line", "|foo\n\nbar", "w", "foo\n|\nbar"},
		{"W", "|foo.bar baz", "W", "foo.bar |baz"},
		{"b", "foo bar|baz", "b", "foo |barbaz"},
		{"b across lines", "foo\n|bar", "b", "|foo\nbar"},
		{"e", "|foo bar", "e", "fo|o bar"},
		{"e next", "fo|o bar", "e", "foo ba|r"},
		{"gg", "a\nb\n|c", "gg", "|a\nb\nc"},
		{"G", "|a\nb\nc\n", "G", "a\nb\n|c\n"},
		{"count G", "|a\n  b\nc", "2G", "a\n  |b\nc"},
		{"unicode", "|éa", "l", "é|a"},
		{"grapheme", "|éa", "l", "é|a"},
		{"wide", "|日本\nabcd", "lj", "日本\nab|cd"},
		{"crlf line end", "|ab\r\ncd", "$", "a|b\r\ncd"},
		// operators
		{"dw", "|foo bar", "dw", "|bar"},
		{"dw last word", "foo |bar\nbaz", "dw", "foo| \nbaz"},
		{"cw", "|foo bar", "cwx<Esc>", "|x bar"},
		{"de", "|foo bar", "de", "| bar"},
		{"d$", "a|bc\nd", "d$", "|a\nd"},
		{"D", "a|bc", "D", "|a"},
		{"db", "foo |bar", "db", "|bar"},
		{"dd", "a\n|b\nc", "dd", "a\n|c"},
		{"dd last line", "a\n|b", "dd", "|a"},
		{"dd keeps indent pos", "|a\n  b", "dd", "  |b"},
		{"3dd", "|a\nb\nc\nd", "3dd", "|d"},
		{"d2d", "|a\nb\nc", "d2d", "|c"},
		{"dj", "|a\nb\nc", "dj", "|c"},
		{"dk", "a\nb\n|c", "dk", "|a"},
		{"dG", "a\n|b\nc", "dG", "|a"},
		{"diw", "foo b|ar baz", "diw", "foo | baz"},
		{"daw", "foo b|ar baz", "daw", "foo |baz"},
		{"cc", "a\n  b|c\nd", "ccx<Esc>", "a\n  |x\nd"},
		{"x", "a|bc", "x", "a|c"},
		{"x at end", "ab|c", "x", "a|b"},
		{"3x", "|abcd", "3x", "|d"},
		{"X", "ab|c", "X", "a|c"},
		{"esc cancels operator", "|ab", "d<Esc>x", "|b"},
		// insert
		{"i", "a|b", "ixy<Esc>", "ax|yb"},
		{"a", "a|b", "ax<Esc>", "ab|x"},
		{"A", "|ab\nc", "Ax<Esc>", "ab|x\nc"},
		{"I", "  a|b", "Ix<Esc>", "  |xab"},
		{"o", "  |a\nb", "ox<Esc>", "  a\n  |x\nb"},
		{"O", "  |a", "Ox<Esc>", "  |x\n  a"},
		{"o crlf", "|a\r\nb", "ox<Esc>", "a\r\n|x\r\nb"},
		{"backspace", "ab|c", "i<BS><BS><Esc>", "|c"},
		{"backspace joins", "a\n|b", "i<BS><Esc>", "|ab"},
		{"enter", "a|b", "i<CR><Esc>", "a\n|b"},
		{"multi cursor insert", "|a |b", "ix<Esc>", "|xa |xb"},
		{"multi cursor dw", "|aa bb |cc dd", "dw", "|bb |dd"},
		{"multi cursor x", "|ab|cd", "x", "|b|d"},
		// undo
		{"undo insert", "a|b", "ixyz<Esc>u", "a|b"},
		{"undo dd", "a\n|b\nc", "ddu", "a\n|b\nc"},
		{"redo", "a|b", "ix<Esc>u<C-r>", "a|xb"},
		{"undo twice", "|a", "x" + "ib<Esc>" + "uu", "|a"},
		{"g-", "|ab", "xu$x" + "g-", "|b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := checkState(t, tt.in, tt.keys, tt.want)
			if e.Mode() != e.Normal {
				t.Errorf("mode %s, want NORMAL", e.Mode().Name)
			}
		})
	}
}

func TestInsertIsOneUndoStep(t *testing.T) {
	e := newEditor(t, "|")
	typeKeys(t, e, "ihello<CR>world<Esc>")
	if got := formatState(e); got != "hello\nworl|d" {
		t.Fatalf("got %q", got)
	}
	typeKeys(t, e, "u")
	if got := formatState(e); got != "|" {
		t.Fatalf("after undo %q", got)
	}
}

func TestPaste(t *testing.T) {
	e := newEditor(t, "a|b")
	e.Handle(Paste{Text: "x<Esc>y"})
	if got := formatState(e); got != "ax<Esc>|yb" {
		t.Fatalf("got %q", got)
	}
	typeKeys(t, e, "u")
	if got := e.Window().Buffer().Text().String(); got != "ab" {
		t.Fatalf("undo paste: %q", got)
	}
}

func TestPendingKeys(t *testing.T) {
	e := newEditor(t, "|abc")
	typeKeys(t, e, "2d3")
	if got := e.PendingKeys(); got != "6d" {
		t.Fatalf("pending %q", got)
	}
	if e.Mode() != e.Pending {
		t.Fatalf("mode %s", e.Mode().Name)
	}
}

func TestUnknownKey(t *testing.T) {
	e := newEditor(t, "|abc")
	typeKeys(t, e, "dq")
	if !strings.Contains(e.Message(), "unknown key") {
		t.Fatalf("message %q", e.Message())
	}
	typeKeys(t, e, "x")
	if got := formatState(e); got != "|bc" {
		t.Fatalf("state after unknown key: %q", got)
	}
}

func TestKeymapConflicts(t *testing.T) {
	var m Keymap
	a := &Action{Name: "a"}
	if err := m.Bind("gx", a); err != nil {
		t.Fatal(err)
	}
	if err := m.Bind("g", a); err == nil {
		t.Error("binding a prefix of gx: no error")
	}
	if err := m.Bind("gxy", a); err == nil {
		t.Error("extending gx: no error")
	}
	if err := m.Bind("gx", &Action{Name: "b"}); err != nil {
		t.Errorf("rebinding gx: %v", err)
	}
	m.Unbind("gx")
	if err := m.Bind("g", a); err != nil {
		t.Errorf("binding g after unbinding gx: %v", err)
	}
}

// A text object added by a package composes with every operator.
func TestPackageTextObject(t *testing.T) {
	e := newEditor(t, "(a |b c)")
	inner := &TextObject{Name: "inner-paren", Fn: func(c *Context, s Selection, _ int) (Range, bool) {
		str := c.Text().String()
		open := strings.LastIndexByte(str[:s.Head], '(')
		cl := strings.IndexByte(str[s.Head:], ')')
		if open < 0 || cl < 0 {
			return Range{}, false
		}
		return Range{int64(open + 1), s.Head + int64(cl)}, true
	}}
	if err := e.TextObject("i(", inner); err != nil {
		t.Fatal(err)
	}
	typeKeys(t, e, "ci(x<Esc>")
	if got := formatState(e); got != "(|x)" {
		t.Fatalf("got %q", got)
	}
}

func TestRunInteractive(t *testing.T) {
	e := newEditor(t, "|x")
	var got error = errors.New("not run")
	focused := false
	e.Subscribe(func(c *Context, ev Event) {
		if _, ok := ev.(FocusGained); ok {
			focused = true
		}
	})
	e.Context().RunInteractive(func() error { return nil }, func(c *Context, err error) { got = err })
	in := e.TakeInteractive()
	if in == nil || e.TakeInteractive() != nil {
		t.Fatal("interactive request not taken once")
	}
	e.InteractiveDone(in, in.Run())
	if got != nil || !focused {
		t.Fatalf("done %v, focus event %v", got, focused)
	}
}
