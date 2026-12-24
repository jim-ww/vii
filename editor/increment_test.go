package editor

import "testing"

func TestIncrement(t *testing.T) {
	tests := []struct{ in, keys, want string }{
		{"|x 7 y", "<C-a>", "x |8 y"},
		{"x |7 y", "5<C-x>", "x |2 y"},
		{"|x 1", "<C-x><C-x>", "x -|1"},
		{"|-1", "<C-a><C-a>", "|1"},
		{"|9", "<C-a>", "1|0"},
		{"|10", "<C-x>", "|9"},
		{"|007", "<C-a>", "00|8"},
		{"|099", "<C-a>", "10|0"},
		{"|0xff", "<C-a>", "0x10|0"},
		{"|0xFE", "<C-a>", "0xF|F"},
		{"|0x0f", "<C-a>", "0x1|0"},
		{"|0x0", "<C-x>", "0xfffffffffffffff|f"},
		{"|0b101", "<C-a>", "0b11|0"},
		{"a1 |b c", "<C-a>", "a1 |b c"},
		{"|99999999999999999999", "<C-a>", "10000000000000000000|0"},
		{"|1 2", "<C-a>.", "|3 2"},
		{"|1\n2", "<C-j><C-a>", "|2\n|3"},
	}
	for _, tt := range tests {
		t.Run(tt.in+" "+tt.keys, func(t *testing.T) {
			e := newEditor(t, tt.in)
			typeKeys(t, e, tt.keys)
			if got := formatState(e); got != tt.want {
				t.Errorf("%q + %s = %q, want %q", tt.in, tt.keys, got, tt.want)
			}
		})
	}
}

func TestVisualIncrement(t *testing.T) {
	tests := []struct{ in, keys, want string }{
		{"|1\n1\n1", "Vjj<C-a>", "|2\n2\n2"},
		{"|0\n0\n0", "Vjjg<C-a>", "|1\n2\n3"},
		{"|0\n0\n0", "Vjj2g<C-a>", "|2\n4\n6"},
		{"|9\n9", "Vjg<C-x>", "|8\n7"},
		{"1 |2 3", "v<C-a>", "1 |3 3"},
		{"|a1 b2\nc3", "Vj<C-a>", "|a2 b2\nc4"},
	}
	for _, tt := range tests {
		t.Run(tt.in+" "+tt.keys, func(t *testing.T) {
			e := newEditor(t, tt.in)
			typeKeys(t, e, tt.keys)
			if got := formatState(e); got != tt.want || e.Mode() != e.Normal {
				t.Errorf("%q + %s = %q (%s), want %q", tt.in, tt.keys, got, e.Mode().Name, tt.want)
			}
		})
	}
}
