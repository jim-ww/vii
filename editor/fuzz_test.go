package editor

import (
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/jim-ww/vii/text"
)

// fuzzTokens are key sequences the fuzzer combines: motions, operators,
// text objects, modes, multi-cursor, registers, undo, typing.
var fuzzTokens = strings.Fields(`h j k l w b e W B E 0 ^ $ gg G H M L % f( t) F" T, ; , n N * # } { ( )
	x X dd yy p P D C J u <C-r> . ~ r a i A I o O R gi gp g_ ge <Esc> <Esc> <BS> <CR> <Tab> v V <C-v> gv
	d c y > < = gU gu iw aw i( a( i" a" ip ap 2 3 iX ab <Del>
	<C-n> <C-x> <C-p> <C-j> <C-k> "a "+ "- qa q @a @@ m a 'a \x60a <C-o> <C-i> <C-d> <C-u> <C-e> <C-y> zz zt
	/x<CR> ?a<CR> :s/a/b/g<CR> :%s/x/yy/g<CR> :2<CR> :x/a/<CR> :undo<CR> :s/ab*//g<CR> :%s/[a-c]/\n/g<CR> :g/a/norm Ax<CR> :g/b/d<CR> :v/a/m0<CR> :g/^/m0<CR>
	:sort<CR> :m0<CR> :m$<CR> :t.<CR> :j<CR> :2,3j!<CR> :><CR> :%<lt><CR> :norm dw<CR> :%norm .<CR> :%s/a/b/gc<CR> y n a é 日 \t
	<C-a> 3<C-x> g<C-a> 1 9 -1 0x9 <C-t> U "1p mA \x60A gj gk 2gk i<C-o> a<C-o> /a ?b /( gqip gww gqq <C-v> O $A diW das dit it is aW 5| 3go 50% gm gM [[ ]] [( ]} zl zh zs ze g; g, \x60[ \x60] ]p [p i<C-a> a<C-e> a<C-y> :undo<CR> :undo\ 1<CR> :retab<CR> :put<CR> :delm!<CR> <C-w>x <C-w>r <C-w>K <C-w>L :res<CR> <Tab> <S-Tab> g+ g- g) g( [m ]m [M ]M i<C-x><C-l> i<C-x><C-f> =ip == =G :set nowrap<CR> wrap<CR> so=2<CR> :d<CR> :s<CR> & @: :2,3w x<CR> :n<CR> :N<CR> :argdo norm x<CR> :args<CR> :vim /a/ *<CR> :lv /b/ *<CR> ]l [l :ll<CR> :ldo norm x<CR> K 3K zfj zfip zF 3zF zo zO zc zC za zA zv zx zM zR zm zr zn zN zi zd zD zE zj zk [z ]z :fold<CR> :%foldc<CR> :foldo!<CR> :set\ fdm=indent<CR> :set\ fdm=manual<CR>`)

func fuzzText(r *rand.Rand) string {
	parts := []string{"abc", " ", "\n", "\t", "(x)", "\"q\"", "日本", "é", "\r\n", "  ", "foo bar", "\n\n", "{", "}", "\xff", "\xe6\x9c", "\xac"}
	var b strings.Builder
	for range r.IntN(40) {
		b.WriteString(parts[r.IntN(len(parts))])
	}
	return b.String()
}

func checkInvariants(t *testing.T, e *Editor, ctx string) {
	t.Helper()
	for _, w := range e.Windows() {
		size := w.Buffer().Text().Size()
		sels := w.Selections()
		if len(sels) == 0 {
			t.Fatalf("%s: no selections", ctx)
		}
		if w.Primary() < 0 || w.Primary() >= len(sels) {
			t.Fatalf("%s: primary %d of %d", ctx, w.Primary(), len(sels))
		}
		for _, s := range sels {
			if s.Head < 0 || s.Anchor < 0 || s.Head > size || s.Anchor > size {
				t.Fatalf("%s: selection %+v outside text of %d", ctx, s, size)
			}
		}
	}
}

func TestFuzzKeys(t *testing.T) {
	runs := fuzzRuns
	if testing.Short() {
		runs = 300
	}
	for i := range runs {
		seed := fuzzSeed + i
		if os.Getenv("VII_FUZZ_TRACE") != "" {
			fmt.Fprintln(os.Stderr, "seed", seed)
		}
		r := rand.New(rand.NewPCG(uint64(seed), 7))
		src := fuzzText(r)
		e := New(NewBuffer("f.go", text.FromBytes([]byte(src))))
		e.MessageLine = true
		e.ScrollOff = int(seed % 4)
		e.TextWidth = int(seed%3) * 8
		g := NewGrid(30, 8)
		var keys []string
		func() {
			defer func() {
				if p := recover(); p != nil {
					t.Fatalf("seed %d: panic %v\ntext %q\nkeys %q", seed, p, src, strings.Join(keys, ""))
				}
			}()
			for range 60 {
				tok := fuzzTokens[r.IntN(len(fuzzTokens))]
				keys = append(keys, tok)
				if os.Getenv("VII_FUZZ_TRACE") != "" {
					fmt.Fprintf(os.Stderr, "%q\n", tok)
				}
				ks, err := ParseKeys(tok)
				if err != nil {
					continue
				}
				for _, k := range ks {
					e.Handle(k)
				}
				e.RunPosted()
				if r.IntN(8) == 0 {
					e.Render(NewGrid(1+r.IntN(40), 1+r.IntN(10))) // tiny screens too
				}
				e.Render(g)
				checkInvariants(t, e, fmt.Sprintf("seed %d text %q keys %q", seed, src, strings.Join(keys, "")))
				if utf8.ValidString(src) && !utf8.Valid(mustAll(e.Window().Buffer().Text())) {
					t.Fatalf("seed %d: valid text became invalid UTF-8\ntext %q\nkeys %q", seed, src, strings.Join(keys, ""))
				}
				if e.Quitting() {
					return
				}
				if e.Window().Buffer().Text().Size() > 1<<20 {
					return // repeated :%norm doubling the text: slow, not wrong
				}
			}
			// Undo everything: the text must come back.
			for _, k := range []string{"<Esc>", "<Esc>"} {
				ks, _ := ParseKeys(k)
				e.Handle(ks[0])
			}
			b := e.Window().Buffer()
			for range 500 {
				if _, ok := b.Undo(); !ok {
					break
				}
			}
			if got := b.Text().String(); got != src {
				t.Fatalf("seed %d: undo all gives %q, want %q\nkeys %q", seed, got, src, strings.Join(keys, ""))
			}
		}()
	}
}

// fuzzSeed (VII_FUZZ_SEED) is the first seed, to explore new inputs.
var fuzzSeed, _ = strconv.Atoi(os.Getenv("VII_FUZZ_SEED"))

var fuzzRuns = func() int {
	if n, err := strconv.Atoi(os.Getenv("VII_FUZZ")); err == nil {
		return n
	}
	return 3000
}()

func mustAll(t text.Text) []byte {
	b, _ := t.Bytes(0, t.Size())
	return b
}
