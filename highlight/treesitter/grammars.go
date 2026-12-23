//go:build cgo

package treesitter

import (
	"unsafe"

	tstempl "github.com/jim-ww/vii/highlight/treesitter/internal/templ"
	tslua "github.com/tree-sitter-grammars/tree-sitter-lua/bindings/go"
	tssvelte "github.com/tree-sitter-grammars/tree-sitter-svelte/bindings/go"
	tstoml "github.com/tree-sitter-grammars/tree-sitter-toml/bindings/go"
	tsyaml "github.com/tree-sitter-grammars/tree-sitter-yaml/bindings/go"
	tsbash "github.com/tree-sitter/tree-sitter-bash/bindings/go"
	tscss "github.com/tree-sitter/tree-sitter-css/bindings/go"
	tsgo "github.com/tree-sitter/tree-sitter-go/bindings/go"
	tshtml "github.com/tree-sitter/tree-sitter-html/bindings/go"
	tsjs "github.com/tree-sitter/tree-sitter-javascript/bindings/go"
	tsjson "github.com/tree-sitter/tree-sitter-json/bindings/go"
	tspython "github.com/tree-sitter/tree-sitter-python/bindings/go"
	tsts "github.com/tree-sitter/tree-sitter-typescript/bindings/go"
)

// grammars maps language names (package lang) to a grammar and the
// query languages whose highlights apply, in order.
var grammars = map[string]struct {
	lang    func() unsafe.Pointer
	queries []string
}{
	"go":            {tsgo.Language, []string{"go"}},
	"templ":         {tstempl.Language, []string{"templ"}},
	"javascript":    {tsjs.Language, []string{"javascript", "jsx"}},
	"jsx":           {tsjs.Language, []string{"javascript", "jsx"}},
	"typescript":    {tsts.LanguageTypescript, []string{"typescript", "javascript"}},
	"tsx":           {tsts.LanguageTSX, []string{"typescript", "javascript", "jsx"}},
	"python":        {tspython.Language, []string{"python"}},
	"json":          {tsjson.Language, []string{"json"}},
	"jsonc":         {tsjson.Language, []string{"json"}},
	"html":          {tshtml.Language, []string{"html"}},
	"css":           {tscss.Language, []string{"css"}},
	"bash":          {tsbash.Language, []string{"bash"}},
	"yaml":          {tsyaml.Language, []string{"yaml"}},
	"dockercompose": {tsyaml.Language, []string{"yaml"}},
	"lua":           {tslua.Language, []string{"lua"}},
	"toml":          {tstoml.Language, []string{"toml"}},
	"svelte":        {tssvelte.Language, []string{"svelte"}},
}
