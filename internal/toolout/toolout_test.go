package toolout

import "testing"

func TestSummary(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{"\x1b[33mWarning: Bare invocation of nixfmt is deprecated.\x1b[39m\n/x/flake.nix:2:1:\n  |\n2 | <empty line>\n  | ^\nunexpected end of input\nexpecting expression\n", "/x/flake.nix:2:1: unexpected end of input expecting expression"},
		{"\x1b[33mWarning: only a warning\x1b[39m\n", "Warning: only a warning"},
		{"error: x\n", "error: x"},
	} {
		if got := Summary(tt.in); got != tt.want {
			t.Errorf("Summary(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
