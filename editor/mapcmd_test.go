package editor

import "testing"

func TestMapCommands(t *testing.T) {
	e := newEditor(t, "|a\nb\nc\nd")
	typeKeys(t, e, ":nnoremap Q dd<CR>Q")
	if got := formatState(e); got != "|b\nc\nd" {
		t.Fatalf("Q -> dd: %q (%s)", got, e.Message())
	}
	typeKeys(t, e, "u:nnoremap j k<CR>Gj")
	if got := formatState(e); got != "a\nb\n|c\nd" {
		t.Fatalf("j -> k: %q", got)
	}
	// noremap: the mapped j isn't used by mappings.
	typeKeys(t, e, ":nnoremap X j<CR>X")
	if got := formatState(e); got != "a\nb\nc\n|d" {
		t.Fatalf("X -> j (noremap): %q", got)
	}
	// map: it is.
	typeKeys(t, e, ":nmap Y j<CR>Y")
	if got := formatState(e); got != "a\nb\n|c\nd" {
		t.Fatalf("Y -> j (map): %q", got)
	}
	typeKeys(t, e, ":nunmap j<CR>ggj")
	if got := formatState(e); got != "a\n|b\nc\nd" {
		t.Fatalf("after :nunmap j: %q", got)
	}
	// Counts and dot.
	typeKeys(t, e, "gg2Q.")
	if got := formatState(e); got != "" && got != "|" {
		t.Fatalf("2Q.: %q", got)
	}
	// Insert mode and recursion.
	e = newEditor(t, "|")
	typeKeys(t, e, ":inoremap jk <lt>Esc><CR>ixjk")
	if got := formatState(e); got != "|x" || e.Mode() != e.Normal {
		t.Fatalf("jk -> <Esc>: %q %s", got, e.Mode().Name)
	}
	typeKeys(t, e, ":nmap - -<CR>-")
	if e.Message() != "mapping recursion too deep" {
		t.Fatalf("recursion: %q", e.Message())
	}
	typeKeys(t, e, ":nmap Q<CR>")
	if e.Message() != "no mapping for Q" {
		t.Fatalf(":nmap Q: %q", e.Message())
	}
	typeKeys(t, e, ":nmap g x<CR>")
	if e.Message() == "" {
		t.Fatal("mapping a prefix: no error")
	}
	typeKeys(t, e, ":nnoremap K <lt>Nop><CR>K")
	if e.Message() != "" {
		t.Fatalf("<Nop>: %q", e.Message())
	}
}

// TestCoreModesTagged: every core mode's bindings come from the core.
func TestCoreModesTagged(t *testing.T) {
	e := newEditor(t, "|a")
	for _, m := range e.modes() {
		for _, b := range m.Keys.Bindings() {
			if b.Source != "core" {
				t.Fatalf("%s %s: source %q", m.Name, b.Keys, b.Source)
			}
		}
	}
}
