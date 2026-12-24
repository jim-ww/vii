// Package editor is the core of the vii editor: buffers, windows,
// selections, modes and commands. It performs no I/O; the outside world
// is reached through interfaces implemented by other packages.
package editor

import (
	"cmp"
	"errors"
	"slices"

	"github.com/jim-ww/vii/text"
)

// Buffer is an open text with its undo history and marks.
//
// Edits apply immediately and are grouped until Commit, which records
// them as one undo state. An insert session or a normal-mode command is
// one group.
type Buffer struct {
	// Path is the file the buffer is saved to; empty for scratch buffers.
	Path string

	// files stay open while any undo state may read from them; a saved
	// file replaced on disk keeps serving its old bytes.
	files   []File
	hold    int // while positive, Commit waits (one undo state for :g, :normal)
	newFile bool

	text    text.Text
	hist    *text.History
	pending []text.Edit
	marks   text.Marks
	named   map[rune]text.Mark // a–z and special marks
	lineU   *lineUndo          // U
	// changes is the changelist (g;), oldest first; changeIdx the
	// position in it.
	changes   []text.Mark
	changeIdx int
	hidden    func() *HiddenLines // SetHidden
	saved     *view               // the last window's view, while hidden
	// Indent is the buffer's indentation unit: detected from its
	// content, else its language's, else the editor's.
	Indent      string
	lang        *Language
	attached    []string
	attachedSet map[*contribution]bool
	onChange    func(old, new text.Text, edits []text.Edit)
	decor       map[string][]storedDecoration
	decorCache  map[string]*resolvedDecorations
	decorOrder  map[string][]int // stored decorations by position
	decorReach  map[string]decorReach
	inserted    int64 // bytes inserted over the buffer's life (decoration look-back)
	diags       map[string][]storedDiagnostic
	diagStyle   *DiagnosticStyle // the editor's DiagnosticStyle
	tabWidth    int
	textWidth   int
	disk        diskState // the file as last read or written
	theme       *Theme
	id          int
	version     uint64
}

// NewBuffer returns a buffer holding t, saved to path.
func NewBuffer(path string, t text.Text) *Buffer {
	return &Buffer{Path: path, text: t, hist: text.NewHistory(t)}
}

// ID returns the buffer's number in the buffer list (from 1).
func (b *Buffer) ID() int { return b.id }

// dropView releases a saved view's marks.
func (b *Buffer) dropView() {
	if b.saved == nil {
		return
	}
	for _, m := range b.saved.sels {
		b.marks.Remove(m.anchor)
		b.marks.Remove(m.head)
	}
	b.saved = nil
}

// NewFile reports whether the buffer's file did not exist when opened
// and has not been saved yet.
func (b *Buffer) NewFile() bool { return b.newFile }

// Text returns the current content, including uncommitted edits.
func (b *Buffer) Text() text.Text { return b.text }

// Version increases with every change, including undo and redo. Results
// computed from an older version are stale.
func (b *Buffer) Version() uint64 { return b.version }

// Marks returns the buffer's marks, which follow every change.
func (b *Buffer) Marks() *text.Marks { return &b.marks }

// Replace replaces n bytes at off with p.
func (b *Buffer) Replace(off, n int64, p []byte) {
	if n == 0 && len(p) == 0 {
		return
	}
	old := b.text
	t := b.text
	if n > 0 {
		t = t.Delete(off, n)
	}
	b.text = t.Insert(off, p)
	ed := text.Edit{Off: off, Del: n, Ins: int64(len(p))}
	b.changed(ed)
	b.pending = append(b.pending, ed)
	b.setMark('.', off)
	if b.onChange != nil {
		b.onChange(old, b.text, []text.Edit{ed})
	}
}

// Change is one replacement for ReplaceMany.
type Change struct {
	Off, Del int64
	Ins      []byte
}

// ReplaceMany applies non-overlapping changes given in ascending order
// with offsets in the current text, as one batch: marks are moved once
// for all of them, so editing at many cursors costs little more than at
// one.
func (b *Buffer) ReplaceMany(cs []Change) {
	cs = sanitizeChanges(cs, b.text.Size())
	edits := make([]text.Edit, 0, len(cs))
	for _, c := range cs {
		if c.Del > 0 || len(c.Ins) > 0 {
			edits = append(edits, text.Edit{Off: c.Off, Del: c.Del, Ins: int64(len(c.Ins))})
		}
	}
	if len(edits) == 0 {
		return
	}
	old := b.text
	tc := make([]text.Change, len(cs))
	for i, c := range cs {
		tc[i] = text.Change{Off: c.Off, Del: c.Del, Ins: c.Ins}
	}
	b.text = b.text.ReplaceAll(tc)
	b.marks.ApplyBatch(edits)
	for _, e := range edits {
		b.inserted += e.Ins
	}
	b.version++
	for i := len(edits) - 1; i >= 0; i-- {
		b.pending = append(b.pending, edits[i])
	}
	b.setMark('.', edits[0].Off)
	if b.onChange != nil {
		seq := make([]text.Edit, len(edits))
		for i := range edits {
			seq[i] = edits[len(edits)-1-i]
		}
		b.onChange(old, b.text, seq)
	}
}

// Insert inserts p at off.
func (b *Buffer) Insert(off int64, p []byte) { b.Replace(off, 0, p) }

// Delete removes n bytes at off.
func (b *Buffer) Delete(off, n int64) { b.Replace(off, n, nil) }

// Commit records the pending edits as one undo state.
func (b *Buffer) Commit() {
	if b.hold > 0 {
		return
	}
	b.trackLine(b.hist.Text(), b.pending)
	b.recordChange(b.pending)
	b.hist.Commit(b.text, b.pending)
	b.pending = nil
}

// Undo commits pending edits, then moves to the previous state. It
// returns the edits applied, or false if there is nothing to undo.
func (b *Buffer) Undo() ([]text.Edit, bool) { return b.move(b.hist.Undo) }

// Redo moves to the next state on the current branch.
func (b *Buffer) Redo() ([]text.Edit, bool) { return b.move(b.hist.Redo) }

// Back moves to the previous state in time, across branches (g-).
func (b *Buffer) Back() ([]text.Edit, bool) { return b.move(b.hist.Back) }

// Forward moves to the next state in time, across branches (g+).
func (b *Buffer) Forward() ([]text.Edit, bool) { return b.move(b.hist.Forward) }

// holdCommits makes the edits until the returned release one undo state.
func (b *Buffer) holdCommits() (release func()) {
	b.hold++
	return func() { b.hold-- }
}

func (b *Buffer) move(f func() ([]text.Edit, bool)) ([]text.Edit, bool) {
	b.hist.Commit(b.text, b.pending) // an undo inside a held group ends it
	b.pending = nil
	b.dropLineUndo()
	old := b.text
	edits, ok := f()
	if ok {
		b.text = b.hist.Text()
		b.changed(edits...)
		if b.onChange != nil {
			b.onChange(old, b.text, edits)
		}
	}
	return edits, ok
}

// History returns a copy of the undo history, to store in the background
// (edits not yet committed are left out).
func (b *Buffer) History() *text.History { return b.hist.Clone() }

// SetHistory replaces the undo history with h, whose current state must
// be the buffer's text (text.Restore around Text()). It fails when the
// buffer changed meanwhile.
func (b *Buffer) SetHistory(h *text.History) error {
	if len(b.pending) > 0 || !h.Text().Same(b.text) {
		return errors.New("buffer changed")
	}
	b.dropLineUndo()
	b.hist = h
	return nil
}

// Modified reports whether the content differs from the saved state.
func (b *Buffer) Modified() bool { return len(b.pending) > 0 || b.hist.Modified() }

// MarkSaved records the current content as saved.
func (b *Buffer) MarkSaved() {
	b.Commit()
	b.hist.MarkSaved()
}

func (b *Buffer) changed(edits ...text.Edit) {
	b.marks.Apply(edits...)
	for _, e := range edits {
		b.inserted += e.Ins
	}
	b.version++
}

// TabWidth returns the display width of tabs: set with SetTabWidth, else
// the language's, else TabWidth.
func (b *Buffer) TabWidth() int {
	switch {
	case b.tabWidth > 0:
		return b.tabWidth
	case b.lang != nil && b.lang.TabWidth > 0:
		return b.lang.TabWidth
	}
	return TabWidth
}

// SetTabWidth sets the display width of tabs; 0 returns to the default.
func (b *Buffer) SetTabWidth(n int) { b.tabWidth = max(n, 0) }

// sanitizeChanges returns cs in ascending order without changes out of
// range or overlapping an earlier one (from a misbehaving package or
// language server), which would otherwise corrupt the text or panic.
func sanitizeChanges(cs []Change, size int64) []Change {
	ok := true
	var end int64
	for _, c := range cs {
		if c.Off < end || c.Del < 0 || c.Off+c.Del > size {
			ok = false
			break
		}
		end = c.Off + c.Del
	}
	if ok {
		return cs
	}
	sorted := slices.Clone(cs)
	slices.SortStableFunc(sorted, func(a, b Change) int { return cmp.Compare(a.Off, b.Off) })
	out := sorted[:0]
	end = 0
	for _, c := range sorted {
		if c.Off < end || c.Off < 0 || c.Del < 0 || c.Off+c.Del > size {
			continue
		}
		out = append(out, c)
		end = c.Off + c.Del
	}
	return out
}
