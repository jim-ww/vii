package editor

import "testing"

func TestOpenExternal(t *testing.T) {
	var opened []string
	open := func(s string) error { opened = append(opened, s); return nil }
	tests := []struct{ in, keys, want string }{
		{"see https://exa|mple.com/a?b=c. ok", "gx", "https://example.com/a?b=c"},
		{"(|http://x.org/p)", "lgx", "http://x.org/p"},
		{"open |README.md now", "gx", "README.md"},
		{"|foo bar", "vegx", "foo"},
	}
	for _, tt := range tests {
		opened = nil
		e := newEditor(t, tt.in)
		e.Open = open
		typeKeys(t, e, tt.keys)
		if len(opened) != 1 || opened[0] != tt.want {
			t.Errorf("%q + %s: opened %q, want %q (%s)", tt.in, tt.keys, opened, tt.want, e.Message())
		}
	}
	e := newEditor(t, "|x")
	typeKeys(t, e, "gx")
	if e.Message() != "gx: no way to open things here" {
		t.Errorf("without Open: %q", e.Message())
	}
}
