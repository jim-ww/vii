package editor

import (
	"fmt"
	"strings"
	"testing"
)

// lines100 is "0\n1\n…99\n".
func lines100() string {
	var b strings.Builder
	for i := range 100 {
		fmt.Fprintf(&b, "%d\n", i)
	}
	return b.String()
}

func cursorLine(e *Editor) int64 {
	l, _ := e.Window().Buffer().Text().LineOf(e.Window().Selections()[0].Head)
	return l
}

func TestScrolling(t *testing.T) {
	tests := []struct {
		keys      string
		top, line int64
	}{
		{"<C-e>", 1, 1},            // cursor pushed down with the view
		{"<C-e><C-e>j<C-y>", 1, 3}, // cursor stays when visible
		{"<C-d>", 5, 5},
		{"<C-d><C-u>", 0, 0},
		{"<C-f>", 8, 8},
		{"<C-f><C-b>", 0, 0},
		{"G", 90, 99},
		{"Gzt", 99, 99},
		{"50Gzz", 45, 49},
		{"50Gzb", 40, 49},
		{"L", 0, 9},
		{"M", 0, 4},
		{"3H", 0, 2},
		{"<C-e><C-e>H", 2, 2},
		{"G<C-d>", 90, 99},
	}
	for _, tt := range tests {
		t.Run(tt.keys, func(t *testing.T) {
			e := newEditor(t, "|"+lines100())
			render(e, 20, 12) // 10 text rows
			typeKeys(t, e, tt.keys)
			render(e, 20, 12)
			if top := e.Window().top; top != tt.top {
				t.Errorf("top %d, want %d", top, tt.top)
			}
			if l := cursorLine(e); l != tt.line {
				t.Errorf("cursor line %d, want %d", l, tt.line)
			}
		})
	}
}
