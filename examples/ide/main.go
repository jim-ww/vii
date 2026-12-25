// An IDE setup: languages with their servers, formatters and linters,
// tree-sitter highlighting, git, pickers and editing helpers. The tools
// (gopls, biome, …) must be on PATH.
package main

import (
	"github.com/jim-ww/vii/app"
	"github.com/jim-ww/vii/arglist"
	"github.com/jim-ww/vii/autoreload"
	"github.com/jim-ww/vii/changelist"
	"github.com/jim-ww/vii/comment"
	"github.com/jim-ww/vii/editor"
	"github.com/jim-ww/vii/editorconfig"
	"github.com/jim-ww/vii/fold"
	"github.com/jim-ww/vii/git"
	"github.com/jim-ww/vii/gotofile"
	"github.com/jim-ww/vii/highlight"
	"github.com/jim-ww/vii/highlight/chroma"
	"github.com/jim-ww/vii/highlight/treesitter"
	"github.com/jim-ww/vii/increment"
	"github.com/jim-ww/vii/inspect"
	"github.com/jim-ww/vii/keywordprg"
	"github.com/jim-ww/vii/lang"
	"github.com/jim-ww/vii/lang/golang"
	"github.com/jim-ww/vii/lang/nix"
	"github.com/jim-ww/vii/lang/typescript"
	"github.com/jim-ww/vii/lang/web"
	"github.com/jim-ww/vii/lineundo"
	"github.com/jim-ww/vii/loclist"
	"github.com/jim-ww/vii/options"
	"github.com/jim-ww/vii/pairs"
	"github.com/jim-ww/vii/pick"
	"github.com/jim-ww/vii/reindent"
	"github.com/jim-ww/vii/session"
	"github.com/jim-ww/vii/surround"
	"github.com/jim-ww/vii/textformat"
	"github.com/jim-ww/vii/undofile"
	"github.com/jim-ww/vii/vimex"
	"github.com/jim-ww/vii/vimgrep"
	"github.com/jim-ww/vii/x/pathcomplete"
	"github.com/jim-ww/vii/x/run"
	"github.com/jim-ww/vii/x/statusline"
	"github.com/jim-ww/vii/x/wordcomplete"
	"github.com/jim-ww/vii/x/yankflash"
)

func main() {
	// Tweak a default: no golangci-lint, gopls without staticcheck.
	goCfg := golang.Defaults()
	goCfg.Lint = nil
	goCfg.LSP.Settings["gopls"].(map[string]any)["staticcheck"] = false

	// A file manager on \ that opens what you choose.
	runCfg := run.Defaults()
	runCfg.Commands[`\`] = run.Command{Args: []string{"lf", "-selection-path=/dev/stdout", "{file}"}, Open: true}

	app.Run(
		options.Bundle(),
		lang.Bundle(),
		highlight.Bundle(treesitter.New(), chroma.Engine{}),
		treesitter.Folds(),
		goCfg.Bundle(),
		typescript.Bundle(),
		web.Bundle(),
		nix.Bundle(),
		git.Bundle(),
		pick.Bundle(),
		session.Bundle(),
		autoreload.Bundle(),
		editorconfig.Bundle(),
		undofile.Bundle(),
		fold.Config{Method: "treesitter", Level: 99}.Bundle(),
		keywordprg.Bundle(),
		arglist.Bundle(),
		loclist.Bundle(),
		vimgrep.Bundle(),
		inspect.Bundle(),
		vimex.Bundle(),
		lineundo.Bundle(),
		reindent.Bundle(),
		changelist.Bundle(),
		gotofile.Bundle(),
		increment.Bundle(),
		textformat.Bundle(),
		comment.Bundle(),
		pairs.Bundle(),
		surround.Bundle(),
		runCfg.Bundle(),
		statusline.Bundle(),
		yankflash.Bundle(),
		wordcomplete.Bundle(),
		pathcomplete.Bundle(),
		windowKeys(),
	)
}

// windowKeys is a package of your own: <C-j>/<C-k> move between windows.
func windowKeys() editor.Package {
	return editor.PackageFunc("window-keys", func(e *editor.Editor) error {
		if err := e.Normal.Keys.Bind("<C-j>", editor.ActionWindowNext); err != nil {
			return err
		}
		return e.Normal.Keys.Bind("<C-k>", editor.ActionWindowPrev)
	})
}
