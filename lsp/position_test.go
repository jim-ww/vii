package lsp

import (
	"strings"
	"testing"

	"github.com/jim-ww/vii/text"
)

func TestPositionLongLine(t *testing.T) {
	for _, unit := range []string{"a", "é", "日b", "a😀", "\xff\xf0"} {
		line := strings.Repeat(unit, 50000)
		tx := text.FromBytes([]byte("x\n" + line + "\n"))
		for _, n := range []int{0, 1, 10923, 32768, 50000} {
			off := int64(2 + n*len(unit))
			want := Position{Line: 1, Character: utf16Len([]byte(line[:n*len(unit)]))}
			if got := toPosition(tx, off, utf16); got != want {
				t.Errorf("%q x %d: %+v, want %+v", unit, n, got, want)
			}
		}
	}
}
