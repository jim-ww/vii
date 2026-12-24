package editor

import (
	"io/fs"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jim-ww/vii/text"
)

func TestCommandLine(t *testing.T) {
	tests := []struct {
		name, in, keys, want string
	}{
		{"goto line", "|a\nb\n  c", ":3<CR>", "a\nb\n  |c"},
		{"s", "|foo foo\nfoo", ":s/foo/bar/<CR>", "|bar foo\nfoo"},
		{"s g", "|foo foo\nfoo", ":s/foo/bar/g<CR>", "|bar bar\nfoo"},
		{"%s", "|foo\nx\nfoo", ":%s/foo/bar/<CR>", "bar\nx\n|bar"},
		{"range s", "|a\na\na", ":2,3s/a/b/<CR>", "a\nb\n|b"},
		{"s groups", "|key=value", `:s/(\w+)=(\w+)/\2=\1 &/<CR>`, "|value=key key=value"},
		{"s delimiter", "|a/b", ":s#/#-#<CR>", "|a-b"},
		{"s newline", "|a,b", `:s/,/\n/<CR>`, "|a\nb"},
		{"s visual", "|a\na\na", "Vj:s/a/b/<CR>", "b\n|b\na"},
		{"s visual charwise", "|aaa aaa", "vll:s/a/b/g<CR>", "|bbb aaa"},
		{"d range", "|a\nb\nc", ":1,2d<CR>", "|c"},
		{"d current", "a\n|b\nc", ":d<CR>", "a\n|c"},
		{"relative range", "|a\nb\nc\nd", ":.,+2d<CR>", "|d"},
		{"$", "|a\nb\nc", ":$<CR>", "a\nb\n|c"},
		{"cancel", "|a", ":s/a/b/<Esc>", "|a"},
		{"backspace closes", "|a", ":<BS>x", "|"},
		{"search", "|foo bar foo", "/foo<CR>", "foo bar |foo"},
		{"search wraps", "foo bar |foo", "/foo<CR>", "|foo bar foo"},
		{"n", "|a x a x a", "/x<CR>n", "a x a |x a"},
		{"N", "|a x a x a", "/x<CR>nN", "a |x a x a"},
		{"?", "a x a x |a", "?x<CR>", "a x a |x a"},
		{"regex", "|foo1 foo22", `/o\d{2}<CR>`, "foo1 fo|o22"},
		{"line anchor", "|xa\na", "/^a<CR>", "xa\n|a"},
		{"*", "|foo foobar foo", "*", "foo foobar |foo"},
		{"#", "foo foobar |foo", "#", "|foo foobar foo"},
		{"d/", "|abc def", "/d<CR>d0", "|def"},
		{"search history", "|a b a b", "/b<CR>/<Up><CR>", "a b a |b"},
		{"v search extends", "|abc", "v/c<CR>d", "|"},
		{"<C-r> register", "|foo bar", `yiw:s/<C-r>"/x/<CR>`, "|x bar"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEditor(t, tt.in)
			typeKeys(t, e, tt.keys)
			if got := formatState(e); got != tt.want {
				t.Errorf("%q + %s = %q, want %q (msg %q)", tt.in, tt.keys, got, tt.want, e.Message())
			}
			if e.Mode() != e.Normal {
				t.Errorf("mode %s, want NORMAL", e.Mode().Name)
			}
		})
	}
}

func TestCommandErrors(t *testing.T) {
	e := newEditor(t, "|a")
	typeKeys(t, e, ":nope<CR>")
	if !strings.Contains(e.Message(), "not a command") {
		t.Fatalf("message %q", e.Message())
	}
	typeKeys(t, e, "x:q<CR>")
	if e.Quitting() || !strings.Contains(e.Message(), "unsaved") {
		t.Fatalf("quit with changes: quitting=%v msg=%q", e.Quitting(), e.Message())
	}
	typeKeys(t, e, ":q!<CR>")
	if !e.Quitting() {
		t.Fatal(":q! did not quit")
	}
	e = newEditor(t, "|a")
	typeKeys(t, e, "/zzz<CR>")
	if !strings.Contains(e.Message(), "not found") {
		t.Fatalf("message %q", e.Message())
	}
	typeKeys(t, e, ":s/(/x/<CR>")
	if !strings.Contains(e.Message(), "error parsing") {
		t.Fatalf("message %q", e.Message())
	}
}

func TestCommandRegistration(t *testing.T) {
	e := New(NewBuffer("", text.FromBytes(nil)))
	called := ""
	a := &Action{Name: "hello", Fn: func(c *Context, _ int) { called = c.Args() + "|" + map[bool]string{true: "!"}[c.Bang()] }}
	if err := e.Command(a, "hello"); err != nil {
		t.Fatal(err)
	}
	e.Execute("hello! world")
	if called != "world|!" {
		t.Fatalf("called %q", called)
	}
}

func TestPromptRender(t *testing.T) {
	e := newEditor(t, "|a")
	typeKeys(t, e, ":abc<Left>")
	g := render(e, 20, 4)
	if got := strings.Split(g.String(), "\n")[3]; got != ":abc" {
		t.Fatalf("prompt row %q", got)
	}
	if g.CursorX != 3 || g.CursorY != 3 {
		t.Fatalf("cursor %d,%d", g.CursorX, g.CursorY)
	}
}

func TestKeysRuns(t *testing.T) {
	e := newEditor(t, "|a\nb\n")
	typeKeys(t, e, ":keys<CR>")
	var j ListItem
	for _, it := range e.picker.items {
		if v, _ := it.Value.(string); v == "j" {
			j = it
		}
	}
	p := e.picker.p
	e.closePicker()
	p.Accept(e.Context(), j)
	e.RunPosted()
	if h := e.Window().Selections()[0].Head; h != 2 {
		t.Fatalf("running j from :keys: head %d", h)
	}
}

func TestPatternAddress(t *testing.T) {
	e := newEditor(t, "|a\nfoo\nb\nfoo2\n")
	typeKeys(t, e, ":/foo<CR>")
	if h := e.Window().Selections()[0].Head; h != 2 {
		t.Fatalf(":/foo went to %d", h)
	}
	typeKeys(t, e, ":/foo/d<CR>")
	if got := e.Window().Buffer().Text().String(); got != "a\nfoo\nb\n" {
		t.Fatalf(":/foo/d: %q", got)
	}
	e = newEditor(t, "|a\nb\nc\nd\n")
	typeKeys(t, e, "jmaj:'a,.d<CR>")
	if got := e.Window().Buffer().Text().String(); got != "a\nd\n" {
		t.Fatalf(":'a,.d: %q", got)
	}
}

func TestHyphenatedCommands(t *testing.T) {
	e := newEditor(t, "|a-b\n")
	ran := false
	if err := e.Command(&Action{Name: "x-y", Fn: func(c *Context, _ int) { ran = true }}, "foo-bar"); err != nil {
		t.Fatal(err)
	}
	typeKeys(t, e, ":foo-bar<CR>")
	if !ran {
		t.Fatalf(":foo-bar not run (%q)", e.Message())
	}
	typeKeys(t, e, ":s-a-x-<CR>")
	if got := e.Window().Buffer().Text().String(); got != "x-b\n" {
		t.Fatalf(":s-a-x-: %q", got)
	}
}

func TestNormalCommand(t *testing.T) {
	e := newEditor(t, "|a\nb\nc\n")
	typeKeys(t, e, ":%norm A;<CR>")
	if got := e.Window().Buffer().Text().String(); got != "a;\nb;\nc;\n" {
		t.Fatalf(":%%norm A;: %q", got)
	}
	typeKeys(t, e, ":2norm dd<CR>")
	if got := e.Window().Buffer().Text().String(); got != "a;\nc;\n" {
		t.Fatalf(":2norm dd: %q", got)
	}
	typeKeys(t, e, "u")
	if got := e.Window().Buffer().Text().String(); got != "a;\nb;\nc;\n" {
		t.Fatalf("undo :norm: %q", got)
	}
}

func TestSortCommand(t *testing.T) {
	for _, tt := range []struct{ in, cmd, want string }{
		{"|c\nb\na\n", ":sort<CR>", "a\nb\nc\n"},
		{"|c\nb\na\n", ":sort!<CR>", "c\nb\na\n"},
		{"|x10\nx9\nx100\n", ":sort n<CR>", "x9\nx10\nx100\n"},
		{"|b\nA\na\nB\n", ":sort iu<CR>", "A\nb\n"},
		{"|z\nc\nb\na\n", ":2,3sort<CR>", "z\nb\nc\na\n"},
	} {
		e := newEditor(t, tt.in)
		typeKeys(t, e, tt.cmd)
		if got := e.Window().Buffer().Text().String(); got != tt.want {
			t.Errorf("%q %s: %q, want %q", tt.in, tt.cmd, got, tt.want)
		}
	}
}

func TestMoveCopyLines(t *testing.T) {
	for _, tt := range []struct{ in, cmd, want string }{
		{"a\n|b\nc\n", ":m0<CR>", "b\na\nc\n"},
		{"|a\nb\nc\n", ":m$<CR>", "b\nc\na\n"},
		{"|a\nb\nc\n", ":m+1<CR>", "b\na\nc\n"},
		{"|a\nb\nc\n", ":1,2t$<CR>", "a\nb\nc\na\nb\n"},
		{"a\n|b\nc\n", ":t.<CR>", "a\nb\nb\nc\n"},
		{"|a\nb\nc", ":m$<CR>", "b\nc\na"},
	} {
		e := newEditor(t, tt.in)
		typeKeys(t, e, tt.cmd)
		if got := e.Window().Buffer().Text().String(); got != tt.want {
			t.Errorf("%q %s: %q, want %q (%s)", tt.in, tt.cmd, got, tt.want, e.Message())
		}
	}
}

func TestReadFile(t *testing.T) {
	fsys := memFS{"a.txt": []byte("one\ntwo\n"), "b.txt": []byte("x\ny")}
	e := openTest(t, fsys, "a.txt")
	typeKeys(t, e, ":r b.txt<CR>")
	if got := e.Window().Buffer().Text().String(); got != "one\nx\ny\ntwo\n" {
		t.Fatalf(":r: %q (%s)", got, e.Message())
	}
}

func TestGlobalEx(t *testing.T) {
	for _, tt := range []struct{ in, cmd, want string }{
		{"|a1\nb\na2\n", ":g/a/norm A;<CR>", "a1;\nb\na2;\n"},
		{"|a1\nb\na2\n", ":g/a/s/\\d/X/<CR>", "aX\nb\naX\n"},
		{"|a\nb\nc\n", ":g/^/m0<CR>", "c\nb\na\n"},
		{"|a\nb\na\n", ":v/a/norm dd<CR>", "a\na\n"},
		{"|a\na\nb\n", ":g/a/norm dd<CR>", "b\n"},
		{"|a\nb\na\n", ":g/a/d<CR>", "b\n"},
	} {
		e := newEditor(t, tt.in)
		typeKeys(t, e, tt.cmd)
		if got := e.Window().Buffer().Text().String(); got != tt.want {
			t.Errorf("%q %s: %q, want %q (%s)", tt.in, tt.cmd, got, tt.want, e.Message())
		}
		typeKeys(t, e, "u")
		if got := e.Window().Buffer().Text().String(); got != strings.ReplaceAll(tt.in, "|", "") {
			t.Errorf("%s: undo gave %q", tt.cmd, got)
		}
	}
}

func TestShiftJoinCommands(t *testing.T) {
	for _, tt := range []struct{ in, cmd, want string }{
		{"|a\nb\nc\n", ":2,3><CR>", "a\n\tb\n\tc\n"},
		{"|a\n", ":>><CR>", "\t\ta\n"},
		{"|\t\ta\n", ":<lt><CR>", "\ta\n"},
		{"|a\nb\nc\n", ":j<CR>", "a b\nc\n"},
		{"|a\nb\nc\n", ":1,3j<CR>", "a b c\n"},
		{"|a\n  b\n", ":j!<CR>", "a  b\n"},
	} {
		e := newEditor(t, tt.in)
		e.Indent = "\t"
		typeKeys(t, e, tt.cmd)
		if got := e.Window().Buffer().Text().String(); got != tt.want {
			t.Errorf("%q %s: %q, want %q (%s)", tt.in, tt.cmd, got, tt.want, e.Message())
		}
	}
}

func TestSubstituteFlags(t *testing.T) {
	for _, tt := range []struct{ in, cmd, want, msg string }{
		{"|Foo foo\n", ":s/foo/x/gi<CR>", "x x\n", "2 substitutions"},
		{"|Foo foo\n", ":s/foo/x/gI<CR>", "Foo x\n", ""},
		{"|a a\na\n", ":%s/a/x/gn<CR>", "a a\na\n", "3 matches on 2 lines"},
		{"|a\n", ":s/z/x/e<CR>", "a\n", ""},
	} {
		e := newEditor(t, tt.in)
		typeKeys(t, e, tt.cmd)
		if got := e.Window().Buffer().Text().String(); got != tt.want || e.Message() != tt.msg {
			t.Errorf("%q %s: %q (%q), want %q (%q)", tt.in, tt.cmd, got, e.Message(), tt.want, tt.msg)
		}
	}
}

func TestSubstituteShorterTwicePerLine(t *testing.T) {
	e := newEditor(t, "|foo foo\nfoo\n")
	typeKeys(t, e, ":%s/foo//g<CR>")
	if got := e.Window().Buffer().Text().String(); got != " \n\n" {
		t.Fatalf("%q", got)
	}
}

func TestRangeSemicolonAndOffsets(t *testing.T) {
	for _, tt := range []struct{ in, cmd, want string }{
		{"|a\nb\nc\nd\ne\n", ":2;+1d<CR>", "a\nd\ne\n"},
		{"a\n|b\nc\nd\n", ":.,+1d<CR>", "a\nd\n"},
		{"a\nb\n|c\nd\n", ":-1d<CR>", "a\nc\nd\n"},
	} {
		e := newEditor(t, tt.in)
		typeKeys(t, e, tt.cmd)
		if got := e.Window().Buffer().Text().String(); got != tt.want {
			t.Errorf("%q %s: %q, want %q (%s)", tt.in, tt.cmd, got, tt.want, e.Message())
		}
	}
}

func TestSubstituteConfirm(t *testing.T) {
	for _, tt := range []struct{ answers, want string }{
		{"ynyy", "X a X\nX\n"},
		{"nyq", "a X a\na\n"},
		{"na", "a X X\nX\n"},
		{"l", "X a a\na\n"},
		{"<Esc>", "a a a\na\n"},
	} {
		e := newEditor(t, "|a a a\na\n")
		typeKeys(t, e, ":%s/a/X/gc<CR>")
		if !strings.HasPrefix(e.Message(), "replace with X") {
			t.Fatalf("prompt %q", e.Message())
		}
		typeKeys(t, e, tt.answers)
		if got := e.Window().Buffer().Text().String(); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.answers, got, tt.want)
		}
		if e.Asking() {
			t.Errorf("%s: still asking", tt.answers)
		}
		typeKeys(t, e, "u")
		if got := e.Window().Buffer().Text().String(); got != "a a a\na\n" {
			t.Errorf("%s: undo gave %q", tt.answers, got)
		}
	}
}

func TestSubstituteConfirmInGlobal(t *testing.T) {
	e := newEditor(t, "|a\na\n")
	typeKeys(t, e, ":g/a/s/a/X/c<CR>")
	typeKeys(t, e, "y")
	if e.Asking() {
		t.Fatal("still asking")
	}
	typeKeys(t, e, "ix<Esc>u")
	if got := e.Window().Buffer().Text().String(); got != "X\na\n" {
		t.Fatalf("undo after :g with c: %q", got)
	}
}

func TestInspectCommands(t *testing.T) {
	e := newEditor(t, "|aé\n\tx\n")
	typeKeys(t, e, "ga")
	if e.Message() != "<a> 97, Hex 61, Oct 141" {
		t.Errorf("ga: %q", e.Message())
	}
	typeKeys(t, e, "lga")
	if e.Message() != "<é> 233, Hex 00e9, Oct 351, UTF-8 c3 a9" {
		t.Errorf("ga on é: %q", e.Message())
	}
	typeKeys(t, e, "\"ayyjmb:reg<CR>")
	g := render(e, 60, 12).String()
	if !strings.Contains(g, `l  "a   aé^J`) {
		t.Errorf(":reg shows\n%s", g)
	}
	typeKeys(t, e, "<Esc>:marks<CR>")
	g = render(e, 60, 12).String()
	if !strings.Contains(g, " b      2    0 ^Ix") {
		t.Errorf(":marks shows\n%s", g)
	}
}

func TestHealth(t *testing.T) {
	e := newEditor(t, "|x\n")
	e.AddHealthCheck("extra", func(c *Context) []string { return []string{"all good"} })
	typeKeys(t, e, ":health<CR>")
	g := render(e, 80, 20).String()
	for _, want := range []string{"health", "buffer", "extra", "all good"} {
		if !strings.Contains(g, want) {
			t.Errorf("no %q in\n%s", want, g)
		}
	}
}

func TestMessages(t *testing.T) {
	e := newEditor(t, "|x\n")
	typeKeys(t, e, ":nosuch<CR>")
	render(e, 60, 10)
	typeKeys(t, e, "j")
	render(e, 60, 10)
	typeKeys(t, e, ":messages<CR>")
	if g := render(e, 60, 10).String(); !strings.Contains(g, "not a command: nosuch") {
		t.Fatalf(":messages shows\n%s", g)
	}
}

func TestCommandCompletion(t *testing.T) {
	e := newEditor(t, "|x\n")
	typeKeys(t, e, ":sor<Tab>")
	if got := string(e.prompt.text); got != "sort" {
		t.Fatalf(":sor<Tab> gave %q", got)
	}
	typeKeys(t, e, "<Esc>:%no")
	if items, _ := e.suggestions(e.prompt); len(items) == 0 || !slices.Contains(items, "normal") || !slices.Contains(items, "nohlsearch") {
		t.Fatalf("suggestions %q", items)
	}
	// Several: the common prefix, then cycling.
	typeKeys(t, e, "<Tab>")
	first := string(e.prompt.text)
	typeKeys(t, e, "<Tab>")
	second := string(e.prompt.text)
	if first == second || !strings.HasPrefix(second, "%no") {
		t.Fatalf("cycling: %q then %q", first, second)
	}
	g := render(e, 60, 6).String()
	if !strings.Contains(g, "normal") {
		t.Fatalf("no suggestion row:\n%s", g)
	}
	typeKeys(t, e, "<Esc>")

	fsys := memFS{"alpha.txt": nil, "beta.txt": nil}
	e2 := openTest(t, fsys, "alpha.txt")
	e2.FS = dirMemFS{fsys}
	typeKeys(t, e2, ":e be<Tab>")
	if got := string(e2.prompt.text); got != "e beta.txt" {
		t.Fatalf(":e be<Tab> gave %q", got)
	}
	typeKeys(t, e2, "<C-u>b al<Tab>")
	if got := string(e2.prompt.text); got != "b alpha.txt" {
		t.Fatalf(":b al<Tab> gave %q", got)
	}
}

// dirMemFS lists a memFS as one directory.
type dirMemFS struct{ memFS }

func (d dirMemFS) ReadDir(string) ([]fs.DirEntry, error) {
	var out []fs.DirEntry
	for name := range d.memFS {
		out = append(out, fs.FileInfoToDirEntry(fakeInfo{name}))
	}
	return out, nil
}

type fakeInfo struct{ name string }

func (f fakeInfo) Name() string       { return f.name }
func (f fakeInfo) Size() int64        { return 0 }
func (f fakeInfo) Mode() fs.FileMode  { return 0o644 }
func (f fakeInfo) ModTime() time.Time { return time.Time{} }
func (f fakeInfo) IsDir() bool        { return false }
func (f fakeInfo) Sys() any           { return nil }

func TestSubstituteMultiLineAndRepeat(t *testing.T) {
	e := newEditor(t, "|ab\ncd\nab ab\n")
	typeKeys(t, e, ":%s/b\\ncd\\na/X/<CR>")
	if got := e.Window().Buffer().Text().String(); got != "aXb ab\n" {
		t.Fatalf("multi-line: %q", got)
	}
	typeKeys(t, e, ":%s/b/Y/<CR>")
	if got := e.Window().Buffer().Text().String(); got != "aXY ab\n" {
		t.Fatalf("first per line: %q", got)
	}
}

// TestNormalManyLines runs :normal over more lines than its mark window.
func TestNormalManyLines(t *testing.T) {
	var src, want strings.Builder
	for range 700 {
		src.WriteString("l\n")
		want.WriteString("l;\n")
	}
	e := newEditor(t, "|"+src.String())
	typeKeys(t, e, ":%norm A;<CR>")
	if got := e.Window().Buffer().Text().String(); got != want.String() {
		t.Fatalf(":%%norm A; over 700 lines: %d bytes, want %d", len(got), want.Len())
	}
	typeKeys(t, e, "u")
	if got := e.Window().Buffer().Text().String(); got != src.String() {
		t.Fatal("undo didn't restore the text")
	}
}

// TestMoveLastLineWithoutBreak moves and copies lines around a last line
// without a final break, with \n and \r\n line ends.
func TestMoveLastLineWithoutBreak(t *testing.T) {
	for _, tt := range []struct{ in, cmd, want string }{
		{"|a\nb日本", ":g/^/m0<CR>", "b日本\na"},
		{"|a\nb\nc", ":g/^/m0<CR>", "c\nb\na"},
		{"|a\r\nb\r\nc", ":g/^/m0<CR>", "c\r\nb\r\na"},
		{"|a\r\nb\r\nc", ":1m$<CR>", "b\r\nc\r\na"},
		{"|a\r\nb\r\nc", ":$t0<CR>", "c\r\na\r\nb\r\nc"},
		{"|a\r\nb\r\nc", ":1t$<CR>", "a\r\nb\r\nc\r\na"},
	} {
		e := newEditor(t, tt.in)
		typeKeys(t, e, tt.cmd)
		if got := e.Window().Buffer().Text().String(); got != tt.want {
			t.Errorf("%q %s: %q, want %q", tt.in, tt.cmd, got, tt.want)
		}
	}
}

func TestHomeInFileNames(t *testing.T) {
	fsys := memFS{"a.txt": []byte("a\n"), "/home/u/notes.md": []byte("n\n")}
	e := openTest(t, fsys, "a.txt")
	e.Home = "/home/u"
	typeKeys(t, e, ":e ~/notes.md<CR>")
	if b := e.Window().Buffer(); b.Path != "/home/u/notes.md" || b.Text().String() != "n\n" {
		t.Fatalf(":e ~/notes.md opened %q (%s)", b.Path, e.Message())
	}
}

func TestFileNameExpansion(t *testing.T) {
	e := newEditor(t, "|x\n")
	for _, tt := range []struct{ in, want string }{
		{"%", "/p/dir/main.go"},
		{"%:h/other.go", "/p/dir/other.go"},
		{"%:t", "main.go"},
		{"%:r.bak", "/p/dir/main.bak"},
		{"%:e", "go"},
		{"%:t:r", "main"},
		{`100\%`, "100%"},
		{"go run %", "go run /p/dir/main.go"},
		{"#", "/p/dir/alt.go"},
		{"#:t:r", "alt"},
		{`\#1`, "#1"},
	} {
		got, err := e.expandFileName(tt.in, "/p/dir/main.go", "/p/dir/alt.go")
		if err != nil || got != tt.want {
			t.Errorf("%q: %q, %v; want %q", tt.in, got, err, tt.want)
		}
	}
	if _, err := e.expandFileName("%", "", ""); err == nil {
		t.Error("% without a file name: no error")
	}
	if _, err := e.expandFileName("#", "/a", ""); err == nil {
		t.Error("# without an alternate file: no error")
	}
}

func TestSubstituteRepeat(t *testing.T) {
	for _, tt := range []struct{ in, keys, want string }{
		{"|a a\na a\n", ":s/a/b/<CR>j:s<CR>", "b a\nb a\n"},
		{"|a a\na a\n", ":s/a/b/g<CR>j:s<CR>", "b b\nb a\n"},
		{"|a a\na a\n", ":s/a/b/g<CR>j:s&<CR>", "b b\nb b\n"},
		{"|a a\na a\n", ":s/a/b/<CR>j:s g<CR>", "b a\nb b\n"},
		{"|a a\na a\n", ":s/a/b/g<CR>j&", "b b\nb a\n"},
		{"|a a\na a\n", ":s/a/b/g<CR>g&", "b b\nb b\n"},
		{"|x/y\nx/y\n", ":s#/#-#<CR>j&", "x-y\nx-y\n"},
	} {
		e := newEditor(t, tt.in)
		typeKeys(t, e, tt.keys)
		if got := e.Window().Buffer().Text().String(); got != tt.want {
			t.Errorf("%q %s: %q, want %q (%s)", tt.in, tt.keys, got, tt.want, e.Message())
		}
	}
	e := newEditor(t, "|a\n")
	typeKeys(t, e, ":s<CR>")
	if e.Message() != "no previous substitute" {
		t.Errorf("message %q", e.Message())
	}
}

func TestSubstituteCase(t *testing.T) {
	for _, tt := range []struct{ in, cmd, want string }{
		{"|foo bar\n", `:s/\w+/\u&/g<CR>`, "Foo Bar\n"},
		{"|foo bar\n", `:s/(\w+) (\w+)/\U\1\E \2/<CR>`, "FOO bar\n"},
		{"|FOO\n", `:s/FOO/\L&/<CR>`, "foo\n"},
		{"|FOO\n", `:s/FOO/\l&/<CR>`, "fOO\n"},
		{"|äb\n", `:s/äb/\U&/<CR>`, "ÄB\n"},
		{"|x\n", `:s/x/\uä/<CR>`, "Ä\n"},
		{"|ab\n", `:s/ab/\L\uAB/<CR>`, "Ab\n"},
	} {
		e := newEditor(t, tt.in)
		typeKeys(t, e, tt.cmd)
		if got := e.Window().Buffer().Text().String(); got != tt.want {
			t.Errorf("%q %s: %q, want %q (%s)", tt.in, tt.cmd, got, tt.want, e.Message())
		}
	}
}

func TestDeleteYankArguments(t *testing.T) {
	for _, tt := range []struct{ in, keys, want string }{
		{"|a\nb\nc\nd\n", ":d 2<CR>", "c\nd\n"},
		{"|a\nb\nc\nd\n", ":2d 9<CR>", "a\n"},
		{"|a\nb\nc\n", ":2d x<CR>gg\"xP", "b\na\nc\n"},
		{"|a\nb\nc\nd\n", ":1,2d x 2<CR>gg\"xP", "b\nc\na\nd\n"},
		{"|a\nb\n", ":y q 2<CR>G\"qp", "a\nb\na\nb\n"},
	} {
		e := newEditor(t, tt.in)
		typeKeys(t, e, tt.keys)
		if got := e.Window().Buffer().Text().String(); got != tt.want {
			t.Errorf("%q %s: %q, want %q (%s)", tt.in, tt.keys, got, tt.want, e.Message())
		}
	}
}
