package editor

import "testing"

func TestUndoLine(t *testing.T) {
	tests := []struct{ in, keys, want string }{
		{"|abc\nxyz", "xxU", "|abc\nxyz"},
		{"|abc\nxyz", "xxUU", "|c\nxyz"},
		{"|abc\nxyz", "xjxkU", "bc\n|xyz"},   // the line changed last, from anywhere
		{"|abc\nxyz", "xjxU", "bc\n|xyz"},    // the last line, before its changes
		{"|abc\nxyz", "xxUu", "|c\nxyz"},     // U is undoable
		{"|abc\nxyz", "Jx", "abc|xyz"},       // setup check
		{"|abc\nxyz", "JU", "abc| xyz"},      // a join isn't one line's change
		{"|abc\nxyz", "ddU", "|xyz"},         // nor a deleted line
		{"|a b", "cwx<Esc>A!<Esc>U", "|a b"}, // insert sessions too
	}
	for _, tt := range tests {
		t.Run(tt.keys, func(t *testing.T) {
			e := newEditor(t, tt.in)
			typeKeys(t, e, tt.keys)
			if got := formatState(e); got != tt.want {
				t.Errorf("%q + %s = %q, want %q", tt.in, tt.keys, got, tt.want)
			}
		})
	}
}
