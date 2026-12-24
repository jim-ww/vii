package editor

import "testing"

func TestWindowVars(t *testing.T) {
	e := newEditor(t, "|a\n")
	type key struct{}
	e.Window().SetVar(key{}, 1)
	typeKeys(t, e, "<C-w>s")
	if v := e.Window().Var(key{}); v != 1 {
		t.Fatalf("split window var %v", v)
	}
	e.Window().SetVar(key{}, nil)
	if e.Window().Var(key{}) != nil {
		t.Fatal("SetVar nil kept the value")
	}
}
