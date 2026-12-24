package editor

import "testing"

func TestObjects2(t *testing.T) {
	tests := []struct{ in, keys, want string }{
		{"a foo.b|ar c", "diW", "a | c"},
		{"a foo.b|ar c", "daW", "a |c"},
		{"One two. Th|ree four! Five.", "dis", "One two. | Five."},
		{"One two. Th|ree four! Five.", "das", "One two. |Five."},
		{"One two. Three four! Fi|ve.", "das", "One two. Three four|!"},
		{"One (two.) Th|ree", "dis", "One (two.)| "},
		{"<a><b>x|y</b></a>", "dit", "<a><b>|</b></a>"},
		{"<a><b>x|y</b></a>", "dat", "<a>|</a>"},
		{"<a><b>x|y</b></a>", "d2it", "<a>|</a>"},
		{"<div class=\"a>b\"><br>t|ext</div>", "dit", "<div class=\"a>b\">|</div>"},
		{"<p>a<!-- </p> -->|b</p>", "dit", "<p>|</p>"},
		{"|x", "dit", "|x"},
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

func TestSentenceMotions(t *testing.T) {
	tests := []struct{ in, keys, want string }{
		{"|One. Two. Three.", ")", "One. |Two. Three."},
		{"|One. Two. Three.", "2)", "One. Two. |Three."},
		{"One. Two. |Three.", "(", "One. |Two. Three."},
		{"One. Two. Th|ree.", "(", "One. Two. |Three."},
		{"|One.\n\nTwo.", ")", "One.\n|\nTwo."},
		{"|One.\n\nTwo.", "))", "One.\n\n|Two."},
		{"One.\n\n|Two.", "(", "One.\n|\nTwo."},
		{"One.\n\n|Two.", "((", "|One.\n\nTwo."},
		{"|a\nb. c", ")", "a\nb. |c"},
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
