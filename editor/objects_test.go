package editor

import "testing"

func TestMotionsAndObjects(t *testing.T) {
	tests := []struct {
		name, in, keys, want string
	}{
		{"f", "|a,b,c", "f,", "a|,b,c"},
		{"2f", "|a,b,c", "2f,", "a,b|,c"},
		{"f fails", "|abc", "fx", "|abc"},
		{"F", "a,b,|c", "F,", "a,b|,c"},
		{"t adjacent stays", "|a,b,c", "t,", "|a,b,c"},
		{"t from distance", "|ab,c", "t,", "a|b,c"},
		{"T", "a,bc|d", "T,", "a,|bcd"},
		{"; repeats", "|a,b,c", "f,;", "a,b|,c"},
		{", reverses", "|a,b,c", "f,;,", "a|,b,c"},
		{"t; skips adjacent", "|a,b,c", "t,;", "a,|b,c"},
		{"df", "|a,b,c", "df,", "|b,c"},
		{"dt", "|a,b,c", "dt,", "|,b,c"},
		{"dF", "a,b|,c", "dF,", "a|,c"},
		{"% forward", "|(a [b] c)", "%", "(a [b] c|)"},
		{"% back", "(a [b] c|)", "%", "|(a [b] c)"},
		{"% next on line", "|x = f(a)", "%", "x = f(a|)"},
		{"% multiline", "|{\n  a\n}", "%", "{\n  a\n|}"},
		{"d%", "x|(a)y", "d%", "x|y"},
		{"}", "|a\nb\n\nc\n\nd", "}", "a\nb\n|\nc\n\nd"},
		{"2}", "|a\n\nb\n\nc", "2}", "a\n\nb\n|\nc"},
		{"} at end", "a\n\n|b", "}", "a\n\n|b"},
		{"{", "a\n\nb\n|c", "{", "a\n|\nb\nc"},
		{"di\"", `x = "a|bc" y`, `di"`, `x = "|" y`},
		{"da\"", `x = "a|bc" y`, `da"`, `x = |y`},
		{"ci\" before quotes", `|x = "abc"`, `ci"z<Esc>`, `x = "|z"`},
		{"di' escaped", `'a\'|b'`, "di'", `'|'`},
		{"di(", "f(a, |b)", "di(", "f(|)"},
		{"dib", "f(a, |b)", "dib", "f(|)"},
		{"da(", "f(a, |b)", "da(", "|f"},
		{"di( on paren", "f|(a)", "di(", "f(|)"},
		{"di( nested", "(a (b|) c)", "di(", "(a (|) c)"},
		{"2di(", "(a (b|) c)", "2di(", "(|)"},
		{"di{ multiline", "f {\n  a|\n  b\n}", "di{", "f {\n|}"},
		{"ci{ empty", "{|}", "ci{x<Esc>", "{|x}"},
		{"di<", "<a|b>", "di<", "<|>"},
		{"di[", "[a|b]", "di]", "[|]"},
		{"dip", "a\n|b\n\nc", "dip", "|\nc"},
		{"dap", "a\n|b\n\nc", "dap", "|c"},
		{"dap last paragraph", "a\n\n|b", "dap", "|a"},
		{"yip p", "|a\nb\n\nc", "yipGp", "a\nb\n\nc\n|a\nb"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newEditor(t, tt.in)
			typeKeys(t, e, tt.keys)
			if got := formatState(e); got != tt.want {
				t.Errorf("%q + %s = %q, want %q", tt.in, tt.keys, got, tt.want)
			}
		})
	}
}

func TestParagraphWhitespaceLines(t *testing.T) {
	e := newEditor(t, "|a\n  \nb\n")
	typeKeys(t, e, "dap")
	if got := e.Window().Buffer().Text().String(); got != "b\n" {
		t.Fatalf("dap: %q", got)
	}
}

func TestBracketObjectAhead(t *testing.T) {
	e := newEditor(t, "|x\nf(a, b) g(c)\n")
	typeKeys(t, e, "ci(z<Esc>")
	if got := e.Window().Buffer().Text().String(); got != "x\nf(z) g(c)\n" {
		t.Fatalf("ci( ahead: %q", got)
	}
	// An unmatched one is skipped; of nested ones, the outer.
	for in, want := range map[string]string{
		"|x ( (a) b\n":   "x ( (z) b\n",
		"|x ((a) b) c\n": "x (z) c\n",
		"|x ) (a)\n":     "x ) (z)\n",
	} {
		e := newEditor(t, in)
		typeKeys(t, e, "ci(z<Esc>")
		if got := e.Window().Buffer().Text().String(); got != want {
			t.Fatalf("ci( ahead in %q: %q", in, got)
		}
	}
	e = newEditor(t, "|x (a)\n")
	typeKeys(t, e, "ya(")
	if h := e.Window().Selections()[0].Head; h != 2 {
		t.Fatalf("ya( ahead left the cursor at %d", h)
	}
}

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
