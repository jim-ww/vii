// The editor with sane basics: numbers, signs, smart-case search,
// syntax highlighting. Build with: go build -o vii .
package main

import (
	"github.com/jim-ww/vii/app"
	"github.com/jim-ww/vii/highlight"
	"github.com/jim-ww/vii/highlight/chroma"
	"github.com/jim-ww/vii/lang"
	"github.com/jim-ww/vii/options"
)

func main() {
	app.Run(
		options.Bundle(),
		lang.Bundle(),
		highlight.Bundle(chroma.Engine{}), // pure Go; see ide for tree-sitter
	)
}
