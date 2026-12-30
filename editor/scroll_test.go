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

func TestScrollOff(t *testing.T) {
	tests := []struct {
		keys      string
		top, line int64
	}{
		{"7j", 0, 7},
		{"8j", 1, 8}, // 2 lines kept below
		{"20j k", 13, 19},
		{"20j 8k", 10, 12}, // 2 lines kept above
		{"G", 90, 99},      // not past the end
		{"Gk", 90, 98},
		{"<C-e>", 1, 3},
		{"20j 9<C-y>", 4, 11},
		{"7j 9<C-y>", 0, 7}, // already at the top
		{"7j 2<C-b>", 0, 0},
		{"H", 0, 0}, // at the start
		{"<C-e>H", 1, 3},
		{"L", 0, 7},
		{"GH", 90, 92},
		{"GL", 90, 99},
		{"50Gzt", 47, 49},
		{"50Gzb", 42, 49},
		{"50Gzz", 45, 49},
	}
	for _, tt := range tests {
		t.Run(tt.keys, func(t *testing.T) {
			e := newEditor(t, "|"+lines100())
			e.ScrollOff = 2
			render(e, 20, 12) // 10 text rows
			for _, k := range strings.Fields(tt.keys) {
				typeKeys(t, e, k)
				render(e, 20, 12)
			}
			if top := e.Window().top; top != tt.top {
				t.Errorf("top %d, want %d", top, tt.top)
			}
			if l := cursorLine(e); l != tt.line {
				t.Errorf("cursor line %d, want %d", l, tt.line)
			}
		})
	}
}

func TestScrollOffWrapped(t *testing.T) {
	// Lines 0-19, line 10 wrapping to 3 rows in a 10-column text area.
	var b strings.Builder
	for i := range 20 {
		if i == 10 {
			b.WriteString(strings.Repeat("x", 25) + "\n")
			continue
		}
		fmt.Fprintf(&b, "%d\n", i)
	}
	e := newEditor(t, "|"+b.String())
	e.ScrollOff = 2
	e.Gutter = nil
	render(e, 10, 7) // 5 text rows
	typeKeys(t, e, "8j")
	render(e, 10, 7)
	// Line 8 with rows of lines 9 and 10 below it.
	w := e.Window()
	if w.top != 6 || w.topRow != 0 {
		t.Errorf("top %d row %d, want 6 row 0", w.top, w.topRow)
	}
	typeKeys(t, e, "j")
	render(e, 10, 7)
	// Line 9, then the first two rows of line 10.
	if w.top != 7 || w.topRow != 0 {
		t.Errorf("top %d row %d, want 7 row 0", w.top, w.topRow)
	}
	typeKeys(t, e, "j$")
	render(e, 10, 7)
	// The last row of line 10 with lines 11 and 12 below it.
	if w.top != 10 || w.topRow != 0 {
		t.Errorf("top %d row %d, want 10 row 0", w.top, w.topRow)
	}
}

func TestSideScrollOff(t *testing.T) {
	e := newEditor(t, "|"+strings.Repeat("abcdefghij", 5))
	e.Wrap, e.Gutter, e.SideScrollOff = false, nil, 3
	render(e, 20, 5)
	typeKeys(t, e, "16l")
	render(e, 20, 5)
	if w := e.Window(); w.left != 0 {
		t.Fatalf("left %d at column 16, want 0", w.left)
	}
	typeKeys(t, e, "l")
	render(e, 20, 5)
	if w := e.Window(); w.left != 1 {
		t.Fatalf("left %d at column 17, want 1 (3 columns kept right)", w.left)
	}
	typeKeys(t, e, "$")
	render(e, 20, 5)
	typeKeys(t, e, "10h")
	render(e, 20, 5)
	// $ at column 49 scrolled to 33; column 39 is still 3 columns in.
	if w := e.Window(); w.left != 33 {
		t.Fatalf("left %d at column 39 coming from the end, want 33", w.left)
	}
	typeKeys(t, e, "8h")
	render(e, 20, 5)
	if w := e.Window(); w.left != 28 {
		t.Fatalf("left %d at column 31, want 28", w.left)
	}
}
