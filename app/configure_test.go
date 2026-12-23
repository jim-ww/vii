package app

import (
	"testing"
)

type part struct{ Command []string }

type cfg struct {
	Name  string
	Part  *part
	Other *part
	Map   map[string]any
}

func TestConfigure(t *testing.T) {
	configErrors = nil
	def := func() cfg {
		return cfg{Name: "x", Part: &part{[]string{"a"}}, Other: &part{[]string{"b"}}, Map: map[string]any{"keep": 1}}
	}
	c := Configure(def(), `{"name": "y", "part": {"command": ["c"]}, "other": null, "map": {"add": true}}`)
	if c.Name != "y" || c.Part.Command[0] != "c" || c.Other != nil || c.Map["keep"] != 1 || c.Map["add"] != true {
		t.Fatalf("%+v", c)
	}
	// Nested maps merge.
	d := def()
	d.Map["gopls"] = map[string]any{"gofumpt": true, "hints": map[string]any{"a": true}}
	c = Configure(d, `{"map": {"gopls": {"staticcheck": false, "hints": {"b": true}}}}`)
	g := c.Map["gopls"].(map[string]any)
	if g["gofumpt"] != true || g["staticcheck"] != false || g["hints"].(map[string]any)["a"] != true || g["hints"].(map[string]any)["b"] != true {
		t.Fatalf("nested merge: %v", g)
	}
	if d.Map["gopls"].(map[string]any)["staticcheck"] != nil {
		t.Fatal("defaults mutated")
	}
	if len(configErrors) != 0 {
		t.Fatal(configErrors)
	}
	Configure(def(), `{"nmae": 1}`)
	if err := Check(); err == nil {
		t.Fatal("unknown field accepted")
	}
	configErrors = nil
}
