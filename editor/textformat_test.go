package editor

import (
	"strings"
	"testing"
)

func TestFormatLines(t *testing.T) {
	tests := []struct {
		in      []string
		width   int
		comment string
		want    []string
	}{
		{[]string{"aaa bbb", "ccc ddd eee"}, 11, "", []string{"aaa bbb ccc", "ddd eee"}},
		{[]string{"aaa", "", "bbb", "ccc"}, 20, "", []string{"aaa", "", "bbb ccc"}},
		{[]string{"  aaa bbb ccc"}, 9, "", []string{"  aaa bbb", "  ccc"}},
		{[]string{"\taaa bbb"}, 10, "", []string{"\taaa", "\tbbb"}},
		{[]string{"// aaa bbb", "// ccc"}, 10, "//", []string{"// aaa bbb", "// ccc"}},
		{[]string{"// aaa", "// bbb ccc"}, 20, "//", []string{"// aaa bbb ccc"}},
		{[]string{"//aaa bbb"}, 8, "//", []string{"// aaa", "// bbb"}},
		{[]string{"// aaa", "//", "// bbb"}, 20, "//", []string{"// aaa", "//", "// bbb"}},
		{[]string{"x := 1 // c", "// d"}, 40, "//", []string{"x := 1 // c", "// d"}},
		{[]string{"averyveryverylongword x"}, 5, "", []string{"averyveryverylongword", "x"}},
	}
	for _, tt := range tests {
		got := formatLines(tt.in, tt.width, 8, tt.comment)
		if strings.Join(got, "|") != strings.Join(tt.want, "|") {
			t.Errorf("%q at %d: %q, want %q", tt.in, tt.width, got, tt.want)
		}
	}
}

func TestFormatOperator(t *testing.T) {
	tests := []struct{ in, keys, want string }{
		{"|aaa bbb\nccc ddd eee\n\nzzz", "gqip", "aaa bbb ccc\n|ddd eee\n\nzzz"},
		{"aaa |bbb\nccc ddd eee\n\nzzz", "gwip", "aaa |bbb ccc\nddd eee\n\nzzz"},
		{"|aaa bbb ccc ddd", "gqq", "aaa bbb ccc\n|ddd"},
		{"|aaa\nbbb\nccc", "Vjgq", "|aaa bbb\nccc"},
		{"|a\r\nb\r\nc d e f g h", "gqG", "a b c d e f\r\n|g h"},
	}
	for _, tt := range tests {
		t.Run(tt.keys, func(t *testing.T) {
			e := newEditor(t, tt.in)
			e.TextWidth = 11
			typeKeys(t, e, tt.keys)
			if got := formatState(e); got != tt.want {
				t.Errorf("%q + %s = %q, want %q", tt.in, tt.keys, got, tt.want)
			}
		})
	}
	e := newEditor(t, "|"+strings.Repeat("word ", 20))
	typeKeys(t, e, "gqq")
	if lines := strings.Split(e.Window().Buffer().Text().String(), "\n"); len(lines) != 2 || len(lines[0]) > 79 {
		t.Errorf("default width: %q", lines)
	}
}

func TestAutoWrap(t *testing.T) {
	tests := []struct{ in, keys, want string }{
		{"|", "iaaa bbb ccc<Esc>", "aaa bbb\ncc|c"},
		{"|", "i  aaa bbb ccc<Esc>", "  aaa bbb\n  cc|c"},
		{"|", "i// aaa bbb ccc<Esc>", "// aaa\n// bbb\n// cc|c"},
		{"|", "iaaaaaaaaaaaa<Esc>", "aaaaaaaaaaa|a"},
		{"|x", "iaaa bbb cc <Esc>", "aaa bbb\ncc| x"},
	}
	for _, tt := range tests {
		t.Run(tt.keys, func(t *testing.T) {
			e := newEditor(t, tt.in)
			e.TextWidth = 9
			if strings.Contains(tt.keys, "//") {
				e.Window().Buffer().lang = &Language{Name: "go", Comment: "//"}
			}
			typeKeys(t, e, tt.keys)
			if got := formatState(e); got != tt.want {
				t.Errorf("%q + %s = %q, want %q", tt.in, tt.keys, got, tt.want)
			}
		})
	}
	e := newEditor(t, "|")
	typeKeys(t, e, "i"+strings.Repeat("ab ", 40)+"<Esc>")
	if strings.Contains(e.Window().Buffer().Text().String(), "\n") {
		t.Error("wrapped without a text width")
	}
}
