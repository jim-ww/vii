// Package fuzz drives the editor with packages installed by random keys,
// checking it never panics and cursors stay inside the text.
package fuzz

import (
	"unicode/utf8"

	"github.com/jim-ww/vii/x/tabs"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/jim-ww/vii/arglist"
	"github.com/jim-ww/vii/changelist"
	"github.com/jim-ww/vii/comment"
	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/fold"
	"github.com/jim-ww/vii/gotofile"
	"github.com/jim-ww/vii/increment"
	"github.com/jim-ww/vii/inspect"
	"github.com/jim-ww/vii/keys"
	"github.com/jim-ww/vii/keywordprg"
	"github.com/jim-ww/vii/lang"
	"github.com/jim-ww/vii/lineundo"
	"github.com/jim-ww/vii/loclist"
	"github.com/jim-ww/vii/options"
	"github.com/jim-ww/vii/pairs"
	"github.com/jim-ww/vii/reindent"
	"github.com/jim-ww/vii/surround"
	"github.com/jim-ww/vii/text"
	"github.com/jim-ww/vii/textformat"
	"github.com/jim-ww/vii/vimex"
	"github.com/jim-ww/vii/vimgrep"
	"github.com/jim-ww/vii/x/cursorline"
	"github.com/jim-ww/vii/x/pathcomplete"
	"github.com/jim-ww/vii/x/readline"
	"github.com/jim-ww/vii/x/ruler"
	"github.com/jim-ww/vii/x/statusline"
	"github.com/jim-ww/vii/x/trailing"
	"github.com/jim-ww/vii/x/wordcomplete"
	"github.com/jim-ww/vii/x/yankflash"
)

var tokens = strings.Fields(`h j k l ./ ~/ ab fun /x w b e 0 $ gg G % f( ; x dd yy p P u <C-r> . a i A o O <Esc> <Esc> <Esc> <BS> <CR> v V <C-v>
	d c y gc gcc ds( ds" cs([ cs"' S( S" ( ) [ ] { } " ' \x60 <M-b> <M-f> <M-BS> iw i( a( i" 2
	<C-n> <C-x> <C-j> <C-k> <C-w>v <C-w>s <C-w>w <C-w>q <C-w>o 5<C-w>+ <C-w>- <C-w><lt> 3<C-w>> <C-w>_ <C-w>| <C-w>= :bn<CR> :e<Space>other.go<CR> <C-^>
	/a<CR> n :s/a/b/g<CR> é 日 \t <Space>q :tabnew<CR> gt gT :tabclose<CR> :q<CR> :tabo<CR>
	]l [l :ll<CR> :lopen<CR> :ldo\ norm\ x<CR> :n<CR> :N<CR> :args<CR> :argdo\ norm\ x<CR> :vim\ /a/\ *<CR> :lv\ /b/\ *<CR> K 3K
	zfj zfip zF 3zF zo zO zc zC za zA zv zx zM zR zm zr zn zN zi zd zD zE zj zk [z ]z :fold<CR> :%foldc<CR> :foldo!<CR> :set\ fdm=indent<CR> :set\ fdm=manual<CR>
	U ga :reg<CR> :marks<CR> :ju<CR> :undol<CR> :mes<CR> :2ma\ a<CR> :delm!<CR> :pu<CR> :1pu!<CR> :%ret<CR> :ret\ 3<CR> :bufdo\ norm\ x<CR> :windo\ norm\ x<CR> = == =ip =G
	<C-a> 5<C-x> v<C-a> Vjg<C-a> Vg<C-x> g; g, 2g; :changes<CR> gf <C-w>f gx vgx gqq gwip gqG :set\ tw=12<CR> :set\ tw=0<CR>`)

func TestFuzzPackages(t *testing.T) {
	runs := 2000
	if n, err := strconv.Atoi(os.Getenv("VII_FUZZ")); err == nil {
		runs = n
	}
	first, _ := strconv.Atoi(os.Getenv("VII_FUZZ_SEED")) // to explore new inputs
	for i := range runs {
		seed := first + i
		r := rand.New(rand.NewPCG(uint64(seed), 11))
		parts := []string{"func f() {", "}", "\n", "\t", "x := \"s\"", " ", "// c", "(a, b)", "日本", "\r\n", "'q'", "\xff", "\xe6\x9c"}
		var src strings.Builder
		for range r.IntN(30) {
			src.WriteString(parts[r.IntN(len(parts))])
		}
		e := editor.New(editor.NewBuffer("f.go", text.FromBytes([]byte(src.String()))))
		loclist.Set(e.Window(), []editor.ListItem{{Text: "f", Loc: &editor.Location{Path: "f.go", Line: 2, Col: 3}}, {Text: "g", Loc: &editor.Location{Path: "f.go", Line: 1}}})
		err := e.Use(options.Bundle(), lang.Bundle(), comment.Bundle(), pairs.Bundle(), surround.Bundle(),
			readline.Bundle(), pathcomplete.Config{Delay: 1}.Bundle(), wordcomplete.Config{MinLength: 1, Delay: 1}.Bundle(), statusline.Bundle(), cursorline.Bundle(), trailing.Bundle(), ruler.Bundle(), yankflash.Bundle(), tabs.Bundle(),
			loclist.Bundle(), arglist.Bundle(), vimgrep.Bundle(), keywordprg.Bundle(), fold.Bundle(), inspect.Bundle(), lineundo.Bundle(), reindent.Bundle(), vimex.Bundle(), changelist.Bundle(), gotofile.Bundle(), increment.Bundle(), textformat.Config{Width: 20}.Bundle(), keys.Config{Normal: map[string]string{"<Space>q": "line-diagnostics"}}.Bundle())
		if err != nil {
			t.Fatal(err)
		}
		g := editor.NewGrid(40, 10)
		var ks []string
		func() {
			defer func() {
				if p := recover(); p != nil {
					if os.Getenv("VII_FUZZ_STACK") != "" {
						panic(p)
					}
					t.Fatalf("seed %d: panic %v\ntext %q\nkeys %q", seed, p, src.String(), strings.Join(ks, " "))
				}
			}()
			for range 50 {
				tok := tokens[r.IntN(len(tokens))]
				ks = append(ks, tok)
				seq, err := editor.ParseKeys(tok)
				if err != nil {
					continue
				}
				for _, k := range seq {
					e.Handle(k)
				}
				e.RunPosted()
				e.Render(g)
				if e.Quitting() {
					return
				}
				valid := utf8.ValidString(src.String())
				for _, w := range e.Windows() {
					if b := w.Buffer(); valid && b.Path == "f.go" {
						all, _ := b.Text().Bytes(0, b.Text().Size())
						if !utf8.Valid(all) {
							t.Fatalf("seed %d: valid text became invalid UTF-8\ntext %q\nkeys %q", seed, src.String(), strings.Join(ks, " "))
						}
					}
					size := w.Buffer().Text().Size()
					for _, s := range w.Selections() {
						if s.Head < 0 || s.Head > size || s.Anchor < 0 || s.Anchor > size {
							t.Fatalf("seed %d: selection %+v outside %d\nkeys %q", seed, s, size, strings.Join(ks, " "))
						}
					}
				}
			}
		}()
	}
}
