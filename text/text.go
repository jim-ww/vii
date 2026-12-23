// Package text implements the editor's text storage: a persistent piece
// tree over a read-only original source and an append-only add buffer.
//
// A Text is an immutable value. Edits return a new Text and leave the old
// one intact, so snapshots for background work and undo states cost
// nothing beyond the changed tree path. A Text may be read from any
// goroutine; edits that share an add buffer must come from one goroutine.
package text

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"sync"
)

// Source is read-only original content, such as an open file.
// It must not change while any Text refers to it; if it does, reads
// return errors instead of wrong data where the change is detectable.
type Source interface {
	ReadAt(p []byte, off int64) (int, error)
	Size() int64
}

// ErrSourceChanged is returned when the source no longer has the bytes a
// piece refers to (for example, a file truncated by another program).
var ErrSourceChanged = errors.New("text: source changed")

// mergeLimit is the size up to which an insert next to added text copies
// that text into one piece with it.
const mergeLimit = 64

// DefaultChunk is the size of the source pieces created by New.
// Line counts are memoized per piece, so this is the granularity of
// lazy line indexing.
const DefaultChunk = 1 << 20

// Text is an immutable sequence of bytes.
type Text struct {
	root *node
	src  Source
	add  *addBuf
}

// New returns a Text with the content of src, split into pieces of
// chunk bytes. Nothing is read until needed. A chunk <= 0 means
// DefaultChunk. src may be nil for an empty text.
func New(src Source, chunk int64) Text {
	if chunk <= 0 {
		chunk = DefaultChunk
	}
	t := Text{src: src, add: &addBuf{}}
	if src == nil {
		return t
	}
	size := src.Size()
	for off := int64(0); off < size; off += chunk {
		t.root = merge(t.root, newNode(piece{off: off, n: min(chunk, size-off)}))
	}
	return t
}

// FromBytes returns a Text holding a copy of b.
func FromBytes(b []byte) Text {
	return New(nil, 0).Insert(0, b)
}

// Size returns the length in bytes.
func (t Text) Size() int64 { return t.root.sz() }

// Insert returns a Text with p inserted at off.
// It panics if off is out of range.
func (t Text) Insert(off int64, p []byte) Text {
	t.check(off, 0)
	if len(p) == 0 {
		return t
	}
	if t.add == nil {
		t.add = &addBuf{}
	}
	l, r := split(t.root, off)
	if l2, ok := extendLast(l, t.add, p); ok {
		t.root = merge(l2, r)
		return t
	}
	// A small added piece before off is copied together with p, so
	// typing at many places (several cursors) doesn't leave one piece
	// per keystroke.
	if l2, last, ok := takeLast(l); ok && last.data != nil && last.n+int64(len(p)) <= mergeLimit {
		joined := make([]byte, 0, int(last.n)+len(p))
		joined = append(append(joined, last.data...), p...)
		data := t.add.append(joined)
		t.root = merge(merge(l2, newNode(piece{data: data, n: int64(len(data))})), r)
		return t
	}
	data := t.add.append(p)
	t.root = merge(merge(l, newNode(piece{data: data, n: int64(len(data))})), r)
	return t
}

// Delete returns a Text with n bytes removed at off.
// It panics if the range is out of bounds.
func (t Text) Delete(off, n int64) Text {
	t.check(off, n)
	if n == 0 {
		return t
	}
	l, rest := split(t.root, off)
	_, r := split(rest, n)
	t.root = merge(l, r)
	return t
}

func (t Text) check(off, n int64) {
	if off < 0 || n < 0 || off+n > t.Size() {
		panic(fmt.Sprintf("text: range [%d,%d) out of bounds (size %d)", off, off+n, t.Size()))
	}
}

// ReadAt implements io.ReaderAt.
func (t Text) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("text: negative offset")
	}
	if off >= t.Size() {
		if len(p) == 0 {
			return 0, nil
		}
		return 0, io.EOF
	}
	n := 0
	var err error
	t.root.walk(off, func(pc piece, skip int64) bool {
		var m int
		m, err = pc.read(t.src, p[n:], skip)
		n += m
		return err == nil && n < len(p)
	})
	if err == nil && n < len(p) {
		err = io.EOF
	}
	return n, err
}

// Bytes returns a copy of n bytes at off.
func (t Text) Bytes(off, n int64) ([]byte, error) {
	t.check(off, n)
	b := make([]byte, n)
	if n == 0 {
		return b, nil
	}
	_, err := t.ReadAt(b, off)
	return b, err
}

// String returns the whole content. It is meant for tests and small
// texts; read errors are rendered inline.
func (t Text) String() string {
	b, err := t.Bytes(0, t.Size())
	if err != nil {
		return fmt.Sprintf("%s<%v>", b, err)
	}
	return string(b)
}

// Lines returns the number of lines: newlines plus one. Line counts are
// computed on demand and memoized in the tree, shared with every Text
// derived from the same pieces.
func (t Text) Lines() (int64, error) {
	nl, err := t.root.newlines(t.src)
	return nl + 1, err
}

// LineStart returns the offset of the first byte of line (0-based).
// It panics if line is negative and returns an error if it does not exist.
func (t Text) LineStart(line int64) (int64, error) {
	if line < 0 {
		panic("text: negative line")
	}
	if line == 0 {
		return 0, nil
	}
	pos, _, found, err := t.root.nth(t.src, line)
	if err != nil {
		return 0, err
	}
	if !found {
		return 0, fmt.Errorf("text: line %d out of range", line)
	}
	return pos + 1, nil
}

// LineOf returns the line (0-based) containing off. off may equal Size.
func (t Text) LineOf(off int64) (int64, error) {
	t.check(off, 0)
	var line int64
	n := t.root
	for n != nil {
		ls := n.left.sz()
		if off < ls {
			n = n.left
			continue
		}
		lnl, err := n.left.newlines(t.src)
		if err != nil {
			return 0, err
		}
		line += lnl
		off -= ls
		if off <= n.p.n {
			c, err := n.countBefore(t.src, off)
			return line + c, err
		}
		pnl, err := n.pieceNewlines(t.src)
		if err != nil {
			return 0, err
		}
		line += pnl
		off -= n.p.n
		n = n.right
	}
	return line, nil
}

// piece is a run of bytes: data for added text, or a range of the source
// when data is nil.
type piece struct {
	data []byte
	off  int64
	n    int64
}

func (p piece) sub(from, n int64) piece {
	if p.data != nil {
		return piece{data: p.data[from : from+n], n: n}
	}
	return piece{off: p.off + from, n: n}
}

func (p piece) read(src Source, dst []byte, skip int64) (int, error) {
	if p.data != nil {
		return copy(dst, p.data[skip:]), nil
	}
	want := min(int64(len(dst)), p.n-skip)
	m, err := src.ReadAt(dst[:want], p.off+skip)
	if int64(m) < want {
		if err == nil || err == io.EOF {
			err = ErrSourceChanged
		}
		return m, err
	}
	return m, nil
}

const scanBuf = 256 << 10

// scan calls fn with consecutive blocks of the piece's bytes in [from, to).
func (p piece) scan(src Source, from, to int64, fn func(b []byte, at int64) bool) error {
	if p.data != nil {
		fn(p.data[from:to], from)
		return nil
	}
	bp := scanPool.Get().(*[scanBuf]byte)
	defer scanPool.Put(bp)
	// The first read is small: most scans stop within a few lines.
	n := int64(firstScan)
	for at := from; at < to; {
		b := bp[:min(n, to-at)]
		m, err := p.read(src, b, at)
		if err != nil {
			return err
		}
		if !fn(b[:m], at) {
			return nil
		}
		at += int64(m)
		n = scanBuf
	}
	return nil
}

const firstScan = 4 << 10

var scanPool = sync.Pool{New: func() any { return new([scanBuf]byte) }}

func (p piece) countNewlines(src Source, from, to int64) (int64, error) {
	var c int64
	err := p.scan(src, from, to, func(b []byte, _ int64) bool {
		c += int64(bytes.Count(b, nl))
		return true
	})
	return c, err
}

var nl = []byte{'\n'}

// addBuf is the append-only store for inserted bytes. Pieces hold slices
// into its blocks; appending only writes beyond every existing slice, so
// readers of older pieces never race with appends.
type addBuf struct {
	block []byte
}

const minBlock = 64 << 10

func (a *addBuf) append(p []byte) []byte {
	if cap(a.block)-len(a.block) < len(p) {
		a.block = make([]byte, 0, max(minBlock, len(p)))
	}
	start := len(a.block)
	a.block = append(a.block, p...)
	return a.block[start:len(a.block):len(a.block)]
}

// extend appends p to d in place if d ends exactly at the end of the
// current block and the block has room; it reports success.
func (a *addBuf) extend(d, p []byte) ([]byte, bool) {
	if len(d) == 0 || cap(a.block)-len(a.block) < len(p) {
		return nil, false
	}
	end := len(a.block)
	if end == 0 || &d[len(d)-1] != &a.block[end-1] {
		return nil, false
	}
	start := end - len(d)
	a.block = append(a.block, p...)
	return a.block[start:len(a.block):len(a.block)], true
}
