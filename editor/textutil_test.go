package editor

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/jim-ww/vii/text"
)

// TestLineBoundsShortcut checks lineStart and lineEnd (which read a
// little around off first) against the line index.
func TestLineBoundsShortcut(t *testing.T) {
	r := rand.New(rand.NewPCG(13, 14))
	parts := []string{"a", "bc", "\n", "\r\n", "\r", strings.Repeat("x", 300), "日"}
	for range 200 {
		var sb strings.Builder
		for range r.IntN(40) {
			sb.WriteString(parts[r.IntN(len(parts))])
		}
		tx := text.FromBytes([]byte(sb.String()))
		for off := int64(0); off <= tx.Size(); off++ {
			line, _ := tx.LineOf(off)
			wantStart, _ := tx.LineStart(line)
			wantEnd := tx.Size()
			if next, err := tx.LineStart(line + 1); err == nil {
				wantEnd = next - 1
				if wantEnd-1 >= wantStart && byteAt(tx, wantEnd-1) == '\r' {
					wantEnd--
				}
			}
			if got := lineStart(tx, off); got != wantStart {
				t.Fatalf("%q: lineStart(%d) = %d, want %d", sb.String(), off, got, wantStart)
			}
			if got := lineEnd(tx, off); got != wantEnd {
				t.Fatalf("%q: lineEnd(%d) = %d, want %d", sb.String(), off, got, wantEnd)
			}
		}
	}
}
