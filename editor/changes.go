package editor

import (
	"github.com/jim-ww/vii/text"
)

// The '[ and '] marks around the last change.

// changedSpan returns the span edits (applied in order) changed, in the
// final text's coordinates.
func changedSpan(edits []text.Edit) (lo, hi int64) {
	lo, hi = edits[0].Off, edits[0].Off+edits[0].Ins
	for _, e := range edits[1:] {
		shift := func(p int64) int64 {
			switch {
			case p >= e.Off+e.Del:
				return p + e.Ins - e.Del
			case p > e.Off:
				return e.Off
			}
			return p
		}
		lo, hi = min(shift(lo), e.Off), max(shift(hi), e.Off+e.Ins)
	}
	return lo, hi
}

// recordChange sets the '[ and '] marks to the span of edits.
func (b *Buffer) recordChange(edits []text.Edit) {
	if len(edits) == 0 {
		return
	}
	lo, hi := changedSpan(edits)
	t := b.text
	lo, hi = min(lo, t.Size()), min(hi, t.Size())
	if c := byteAt(t, lo); lo < hi && (c == '\n' || c == '\r') {
		lo = min(nextCluster(t, lo), hi) // lines added after a last line: their start
	}
	b.setMark('[', lo)
	b.setMark(']', max(prevCluster(t, hi), lo))
}
