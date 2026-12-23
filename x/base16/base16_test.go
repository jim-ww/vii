package base16

import (
	"testing"

	"github.com/jim-ww/vii/editor"
)

func TestTheme(t *testing.T) {
	cfg := Config{"#000000", "#111111", "#222222", "#333333", "#444444", "#555555", "#666666", "#777777",
		"#880000", "#990000", "#aa0000", "#bb0000", "#cc0000", "#dd0000", "#ee0000", "ff0000", true}
	th, err := cfg.Theme()
	if err != nil {
		t.Fatal(err)
	}
	if th.Syntax["keyword"].Fg != editor.RGB|0xee0000 || th.Text.Bg != editor.RGB|0 || th.Error.Fg != editor.RGB|0x880000 {
		t.Fatalf("%+v", th.Syntax["keyword"])
	}
	cfg.Base03 = "#12"
	if _, err := cfg.Theme(); err == nil {
		t.Fatal("bad color accepted")
	}
}
