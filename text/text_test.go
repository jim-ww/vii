package text

import (
	"bytes"
	"errors"
	"math/bits"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
)

// memSource is a Source over a byte slice that can be truncated.
type memSource struct {
	mu    sync.Mutex
	b     []byte
	reads int
}

func (s *memSource) ReadAt(p []byte, off int64) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reads++
	if off >= int64(len(s.b)) {
		return 0, nil
	}
	return copy(p, s.b[off:]), nil
}

func (s *memSource) Size() int64 { return int64(len(s.b)) }

func (s *memSource) truncate(n int) {
	s.mu.Lock()
	s.b = s.b[:n]
	s.mu.Unlock()
}

// checkModel compares every query on t with the model.
func checkModel(t *testing.T, tx Text, model []byte) {
	t.Helper()
	// A treap is about 2-3 times log2(pieces) deep; far more means
	// priorities stopped being random.
	if n, d := count(tx.root), depth(tx.root); d > 4*bits.Len(uint(n))+10 {
		t.Fatalf("depth %d with %d pieces", d, n)
	}
	if got := tx.Size(); got != int64(len(model)) {
		t.Fatalf("size = %d, want %d", got, len(model))
	}
	if got := tx.String(); got != string(model) {
		t.Fatalf("content = %q, want %q", got, model)
	}
	lines, err := tx.Lines()
	if err != nil {
		t.Fatal(err)
	}
	if want := int64(bytes.Count(model, nl)) + 1; lines != want {
		t.Fatalf("lines = %d, want %d", lines, want)
	}
	start := int64(0)
	for line := int64(0); line < lines; line++ {
		got, err := tx.LineStart(line)
		if err != nil || got != start {
			t.Fatalf("LineStart(%d) = %d, %v; want %d", line, got, err, start)
		}
		if i := bytes.IndexByte(model[start:], '\n'); i >= 0 {
			start += int64(i) + 1
		}
	}
	if _, err := tx.LineStart(lines); err == nil {
		t.Fatalf("LineStart(%d) past end: no error", lines)
	}
	for off := int64(0); off <= int64(len(model)); off++ {
		got, err := tx.LineOf(off)
		want := int64(bytes.Count(model[:off], nl))
		if err != nil || got != want {
			t.Fatalf("LineOf(%d) = %d, %v; want %d", off, got, err, want)
		}
	}
}

func randomEdits(t *testing.T, r *rand.Rand, tx Text, model []byte, steps int) (Text, []byte) {
	t.Helper()
	alphabet := []byte("ab\n\ncdé")
	for range steps {
		size := len(model)
		if size == 0 || r.IntN(3) > 0 {
			off := r.IntN(size + 1)
			p := make([]byte, r.IntN(8)+1)
			for i := range p {
				p[i] = alphabet[r.IntN(len(alphabet))]
			}
			// Sometimes type right after the previous insert to exercise
			// in-place extension of the last piece.
			tx = tx.Insert(int64(off), p)
			model = append(model[:off:off], append(p, model[off:]...)...)
		} else {
			off := r.IntN(size)
			n := r.IntN(size - off + 1)
			tx = tx.Delete(int64(off), int64(n))
			model = append(model[:off:off], model[off+n:]...)
		}
		checkModel(t, tx, model)
	}
	return tx, model
}

func TestRandomEdits(t *testing.T) {
	for seed := range uint64(20) {
		r := rand.New(rand.NewPCG(seed, 1))
		orig := []byte(strings.Repeat("line one\nline two é\n\n", 5))
		src := &memSource{b: bytes.Clone(orig)}
		tx := New(src, int64(r.IntN(16)+1))
		checkModel(t, tx, orig)
		randomEdits(t, r, tx, bytes.Clone(orig), 200)
	}
}

func TestSnapshotsUnchanged(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 7))
	tx := FromBytes([]byte("hello\nworld\n"))
	type snap struct {
		tx    Text
		model []byte
	}
	var snaps []snap
	model := []byte(tx.String())
	for range 50 {
		snaps = append(snaps, snap{tx, bytes.Clone(model)})
		tx, model = randomEdits(t, r, tx, model, 5)
	}
	for _, s := range snaps {
		checkModel(t, s.tx, s.model)
	}
	// Editing an old snapshot (an undo branch) must not disturb others.
	for i, s := range snaps {
		b := s.tx.Insert(0, []byte("x"))
		checkModel(t, b, append([]byte("x"), s.model...))
		for _, o := range snaps[i:] {
			checkModel(t, o.tx, o.model)
		}
	}
}

func TestTypingCoalesces(t *testing.T) {
	tx := FromBytes([]byte("ab"))
	off := int64(1)
	for _, c := range []byte("hello") {
		tx = tx.Insert(off, []byte{c})
		off++
	}
	if got := tx.String(); got != "ahellob" {
		t.Fatalf("got %q", got)
	}
	if n := count(tx.root); n > 3 {
		t.Fatalf("pieces = %d, want at most 3 (a, hello, b)", n)
	}
}

// TestTypingAtManyPlaces checks typing at several places at once (one
// character per cursor, the last cursor first) keeps the piece count
// bounded and the text right.
func TestTypingAtManyPlaces(t *testing.T) {
	model := bytes.Repeat([]byte("0123456789\n"), 100)
	tx := FromBytes(model)
	var cursors []int
	for line := 0; line < 100; line += 10 {
		cursors = append(cursors, line*11)
	}
	for range 200 {
		for i := len(cursors) - 1; i >= 0; i-- {
			off := cursors[i]
			tx = tx.Insert(int64(off), []byte{'x'})
			model = append(model[:off:off], append([]byte{'x'}, model[off:]...)...)
		}
		for i := range cursors {
			cursors[i] += i + 1
		}
	}
	checkModel(t, tx, model)
	if n := count(tx.root); n > 200 {
		t.Fatalf("%d pieces after 2000 one-byte inserts at 10 places", n)
	}
}

func count(n *node) int {
	if n == nil {
		return 0
	}
	return count(n.left) + 1 + count(n.right)
}

func TestLazy(t *testing.T) {
	src := &memSource{b: bytes.Repeat([]byte("0123456789abcde\n"), 1<<12)}
	tx := New(src, 1024)
	if src.reads != 0 {
		t.Fatalf("New read the source %d times", src.reads)
	}
	if off, err := tx.LineStart(3); err != nil || off != 48 {
		t.Fatalf("LineStart(3) = %d, %v", off, err)
	}
	if src.reads > 2 {
		t.Fatalf("LineStart near the start read %d times", src.reads)
	}
	// Line counts are memoized and shared with derived texts.
	if _, err := tx.Lines(); err != nil {
		t.Fatal(err)
	}
	reads := src.reads
	tx2 := tx.Insert(5, []byte("x"))
	if n, err := tx2.Lines(); err != nil || n != 1<<12+1 {
		t.Fatalf("Lines = %d, %v", n, err)
	}
	if src.reads-reads > 2 {
		t.Fatalf("Lines after edit reread the source (%d reads)", src.reads-reads)
	}
}

func TestSourceChanged(t *testing.T) {
	src := &memSource{b: bytes.Repeat([]byte("x\n"), 100)}
	tx := New(src, 16)
	src.truncate(50)
	if _, err := tx.Bytes(0, tx.Size()); !errors.Is(err, ErrSourceChanged) {
		t.Fatalf("Bytes err = %v, want ErrSourceChanged", err)
	}
	if _, err := tx.Lines(); !errors.Is(err, ErrSourceChanged) {
		t.Fatalf("Lines err = %v, want ErrSourceChanged", err)
	}
	if b, err := tx.Bytes(0, 10); err != nil || string(b) != "x\nx\nx\nx\nx\n" {
		t.Fatalf("intact prefix: %q, %v", b, err)
	}
}

// TestConcurrentReaders checks with -race that snapshots can be read in
// the background while the owner keeps editing.
func TestConcurrentReaders(t *testing.T) {
	src := &memSource{b: bytes.Repeat([]byte("abc\n"), 1000)}
	tx := New(src, 64)
	var wg sync.WaitGroup
	for i := range 4 {
		snap := tx
		want := snap.String()
		wg.Go(func() {
			for range 50 {
				if snap.String() != want {
					t.Errorf("reader %d: snapshot changed", i)
					return
				}
				if _, err := snap.Lines(); err != nil {
					t.Error(err)
				}
			}
		})
		for j := range 200 {
			tx = tx.Insert(int64(j), []byte("y"))
		}
	}
	wg.Wait()
}

func FuzzEdits(f *testing.F) {
	f.Add(uint64(1), uint8(3))
	f.Fuzz(func(t *testing.T, seed uint64, chunk uint8) {
		r := rand.New(rand.NewPCG(seed, 2))
		orig := []byte("a\nbc\n\ndef\n")
		tx := New(&memSource{b: bytes.Clone(orig)}, int64(chunk%8)+1)
		randomEdits(t, r, tx, bytes.Clone(orig), 50)
	})
}

func BenchmarkTyping(b *testing.B) {
	src := &memSource{b: bytes.Repeat([]byte("some text in a line\n"), 1<<16)}
	tx := New(src, 0)
	off := tx.Size() / 2
	for b.Loop() {
		tx = tx.Insert(off, []byte("x"))
		off++
	}
}

func BenchmarkScatteredEdits(b *testing.B) {
	src := &memSource{b: bytes.Repeat([]byte("some text in a line\n"), 1<<16)}
	tx := New(src, 0)
	r := rand.New(rand.NewPCG(1, 1))
	for b.Loop() {
		tx = tx.Insert(r.Int64N(tx.Size()), []byte("x"))
	}
}

// TestLineIndex checks line lookups inside pieces holding thousands of
// lines, where the sparse newline index is used.
func TestLineIndex(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 5))
	var model []byte
	for i := range 20000 {
		model = append(model, bytes.Repeat([]byte("x"), r.IntN(10))...)
		if i%7 != 0 {
			model = append(model, '\n')
		}
	}
	tx := New(&memSource{b: bytes.Clone(model)}, 1<<15)
	tx = tx.Insert(int64(len(model)/2), []byte("a\nb\n"))
	model = append(model[:len(model)/2:len(model)/2], append([]byte("a\nb\n"), model[len(model)/2:]...)...)
	starts := []int64{0}
	for i, c := range model {
		if c == '\n' {
			starts = append(starts, int64(i+1))
		}
	}
	for range 2000 {
		line := r.Int64N(int64(len(starts)))
		if got, err := tx.LineStart(line); err != nil || got != starts[line] {
			t.Fatalf("LineStart(%d) = %d, %v; want %d", line, got, err, starts[line])
		}
		off := r.Int64N(int64(len(model)) + 1)
		want := int64(bytes.Count(model[:off], nl))
		if got, err := tx.LineOf(off); err != nil || got != want {
			t.Fatalf("LineOf(%d) = %d, %v; want %d", off, got, err, want)
		}
	}
}

func depth(n *node) int {
	if n == nil {
		return 0
	}
	return 1 + max(depth(n.left), depth(n.right))
}

// TestBalancedAfterEditingManyPlaces types and deletes a character at
// many places at once (several cursors), repeatedly; the tree must stay
// shallow.
func TestBalancedAfterEditingManyPlaces(t *testing.T) {
	model := bytes.Repeat([]byte("0123456789\n"), 10000)
	tx := FromBytes(model)
	for range 30 {
		for i := 999; i >= 0; i-- {
			tx = tx.Insert(int64(i*100+5), []byte("x"))
		}
		for i := 999; i >= 0; i-- {
			tx = tx.Delete(int64(i*101+5), 1)
		}
	}
	if d := depth(tx.root); d > 80 {
		t.Fatalf("depth %d with %d pieces", d, count(tx.root))
	}
	checkModel(t, tx, model)
}

// TestReplaceAll checks batches of changes, rebuilt or applied one by
// one, against a byte slice model.
func TestReplaceAll(t *testing.T) {
	r := rand.New(rand.NewPCG(9, 9))
	for round := range 300 {
		model := []byte(strings.Repeat("abc\ndef ", 50+r.IntN(200)))
		var tx Text
		if round%2 == 0 {
			tx = FromBytes(model)
		} else {
			tx = New(&memSource{b: append([]byte(nil), model...)}, int64(1+r.IntN(64)))
			// Some edits first, so pieces are mixed.
			tx = tx.Insert(int64(r.IntN(len(model))), []byte("zz"))
			model = []byte(tx.String())
		}
		var cs []Change
		var off int64
		for off < int64(len(model)) && len(cs) < 600 {
			off += int64(r.IntN(6))
			if off > int64(len(model)) {
				break
			}
			del := min(int64(r.IntN(4)), int64(len(model))-off)
			if r.IntN(10) == 0 {
				del = min(int64(r.IntN(200)), int64(len(model))-off) // across pieces
			}
			ins := []byte(strings.Repeat("Q", r.IntN(3)))
			cs = append(cs, Change{off, del, ins})
			off += del + 1
		}
		if r.IntN(4) == 0 {
			cs = append(cs, Change{int64(len(model)), 0, []byte("END")})
		}
		got := tx.ReplaceAll(cs)
		want := append([]byte(nil), model...)
		for i := len(cs) - 1; i >= 0; i-- {
			c := cs[i]
			want = append(want[:c.Off:c.Off], append(append([]byte(nil), c.Ins...), want[c.Off+c.Del:]...)...)
		}
		checkModel(t, got, want)
		checkModel(t, tx, model) // the old text is untouched
	}
}

// TestPartialIndex queries lines of a large piece, edited at random
// places, against a model: indexes cover only what lookups needed.
func TestPartialIndex(t *testing.T) {
	r := rand.New(rand.NewPCG(11, 12))
	var sb strings.Builder
	for i := range 40000 {
		sb.WriteString(strings.Repeat("x", i%50))
		sb.WriteByte('\n')
	}
	model := []byte(sb.String())
	tx := New(&memSource{b: append([]byte(nil), model...)}, 4<<20)
	lineStarts := func() []int64 {
		out := []int64{0}
		for i, c := range model {
			if c == '\n' {
				out = append(out, int64(i+1))
			}
		}
		return out
	}
	starts := lineStarts()
	for step := range 400 {
		if step%4 == 0 {
			off := int64(r.IntN(len(model)))
			ins := []byte("ab\ncd")
			tx = tx.Insert(off, ins)
			model = append(model[:off:off], append(append([]byte(nil), ins...), model[off:]...)...)
			starts = lineStarts()
		}
		l := int64(r.IntN(len(starts)))
		if got, err := tx.LineStart(l); err != nil || got != starts[l] {
			t.Fatalf("step %d: LineStart(%d) = %d, %v; want %d", step, l, got, err, starts[l])
		}
		off := int64(r.IntN(len(model) + 1))
		want := int64(0)
		for want+1 < int64(len(starts)) && starts[want+1] <= off {
			want++
		}
		if got, err := tx.LineOf(off); err != nil || got != want {
			t.Fatalf("step %d: LineOf(%d) = %d, %v; want %d", step, off, got, err, want)
		}
	}
	if n, _ := tx.Lines(); n != int64(len(starts)) {
		t.Fatalf("Lines = %d, want %d", n, len(starts))
	}
}
