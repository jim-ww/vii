// Command vii is the editor with minimal defaults: syntax highlighting
// with chroma (pure Go), nothing else. Personal setups write their own
// main.go, adding packages to app.Run (see examples).
package main

import (
	"github.com/jim-ww/vii/app"
	"github.com/jim-ww/vii/highlight"
	"github.com/jim-ww/vii/highlight/chroma"
	"github.com/jim-ww/vii/lang"
)

func main() {
	app.Run(lang.Bundle(), highlight.Bundle(chroma.Engine{}))
}
