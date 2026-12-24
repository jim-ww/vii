// Package lang defines common languages: detection, comment syntax and
// default indentation. Highlighting, servers and formatters are
// contributed by other packages.
package lang

import "github.com/jim-ww/vii/editor"

// All returns the language definitions.
func All() []*editor.Language {
	tab, two, four := "\t", "  ", "    "
	slashes := editor.BraceIndent{Comment: "//"}
	goIndent := editor.BraceIndent{Comment: "//", Dedent: []string{"case ", "default:"}}
	return []*editor.Language{
		{Name: "go", Extensions: []string{".go"}, Comment: "//", Indent: tab, TabWidth: 4, Reindent: goIndent},
		{Name: "gomod", Filenames: []string{"go.mod", "go.work"}, Comment: "//", Indent: tab, TabWidth: 4},
		{Name: "gosum", Filenames: []string{"go.sum", "go.work.sum"}},
		{Name: "templ", Extensions: []string{".templ"}, Comment: "//", Indent: tab, TabWidth: 4},
		{Name: "typescript", Extensions: []string{".ts", ".mts", ".cts"}, Comment: "//", Indent: tab, TabWidth: 2, Reindent: slashes},
		{Name: "tsx", Extensions: []string{".tsx"}, Comment: "//", Indent: tab, TabWidth: 2, Reindent: slashes},
		{Name: "javascript", Extensions: []string{".js", ".mjs", ".cjs"}, Shebangs: []string{"node"}, Comment: "//", Indent: tab, TabWidth: 2, Reindent: slashes},
		{Name: "jsx", Extensions: []string{".jsx"}, Comment: "//", Indent: tab, TabWidth: 2, Reindent: slashes},
		{Name: "svelte", Extensions: []string{".svelte"}, Block: [2]string{"<!--", "-->"}, Indent: tab, TabWidth: 2},
		{Name: "html", Extensions: []string{".html", ".htm", ".tmpl", ".gohtml"}, Block: [2]string{"<!--", "-->"}, Indent: tab, TabWidth: 2},
		{Name: "css", Extensions: []string{".css"}, Block: [2]string{"/*", "*/"}, Indent: tab, TabWidth: 2, Reindent: editor.BraceIndent{}},
		{Name: "scss", Extensions: []string{".scss"}, Comment: "//", Indent: two, Reindent: slashes},
		{Name: "json", Extensions: []string{".json"}, Indent: tab, TabWidth: 2, Reindent: editor.BraceIndent{}},
		{Name: "jsonc", Extensions: []string{".jsonc"}, Filenames: []string{"tsconfig.json", "jsconfig.json", ".eslintrc.json"}, Comment: "//", Indent: tab, TabWidth: 2, Reindent: slashes},
		{Name: "dockercompose", Filenames: []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"}, Comment: "#", Indent: two},
		{Name: "yaml", Extensions: []string{".yaml", ".yml"}, Comment: "#", Indent: two},
		{Name: "toml", Extensions: []string{".toml"}, Comment: "#", Indent: two},
		{Name: "nix", Extensions: []string{".nix"}, Comment: "#", Indent: two},
		{Name: "python", Extensions: []string{".py", ".pyi"}, Shebangs: []string{"python"}, Comment: "#", Indent: four},
		{Name: "lua", Extensions: []string{".lua"}, Shebangs: []string{"lua"}, Comment: "--", Indent: tab, TabWidth: 4},
		{Name: "markdown", Extensions: []string{".md", ".markdown", ".md.age"}, Block: [2]string{"<!--", "-->"}, Indent: two},
		{Name: "bash", Extensions: []string{".sh", ".bash"}, Filenames: []string{".bashrc", ".bash_profile", ".profile"}, Shebangs: []string{"sh", "bash", "dash"}, Comment: "#", Indent: tab},
		{Name: "zsh", Extensions: []string{".zsh"}, Filenames: []string{".zshrc", ".zshenv"}, Shebangs: []string{"zsh"}, Comment: "#", Indent: tab},
		{Name: "fish", Extensions: []string{".fish"}, Shebangs: []string{"fish"}, Comment: "#", Indent: four},
		{Name: "sql", Extensions: []string{".sql"}, Comment: "--", Indent: two},
		{Name: "dockerfile", Filenames: []string{"Dockerfile", "Containerfile"}, Extensions: []string{".dockerfile"}, Comment: "#", Indent: four},
		{Name: "make", Filenames: []string{"Makefile", "makefile", "GNUmakefile"}, Extensions: []string{".mk"}, Comment: "#", Indent: tab, TabWidth: 8},
		{Name: "c", Extensions: []string{".c", ".h"}, Comment: "//", Indent: tab, Reindent: slashes},
		{Name: "cpp", Extensions: []string{".cpp", ".cc", ".cxx", ".hpp", ".hh"}, Comment: "//", Indent: four, Reindent: slashes},
		{Name: "rust", Extensions: []string{".rs"}, Comment: "//", Indent: four, Reindent: slashes},
		{Name: "zig", Extensions: []string{".zig"}, Comment: "//", Indent: four, Reindent: slashes},
		{Name: "java", Extensions: []string{".java"}, Comment: "//", Indent: four, Reindent: slashes},
		{Name: "xml", Extensions: []string{".xml", ".svg"}, Block: [2]string{"<!--", "-->"}, Indent: two},
		{Name: "diff", Extensions: []string{".diff", ".patch"}},
		{Name: "gitcommit", Filenames: []string{"COMMIT_EDITMSG", "MERGE_MSG", "TAG_EDITMSG"}, Comment: "#"},
		{Name: "ini", Extensions: []string{".ini", ".cfg", ".conf"}, Filenames: []string{".editorconfig", ".gitconfig"}, Comment: "#"},
		{Name: "text", Extensions: []string{".txt"}},
	}
}

// Get returns the definition of a language by name, or nil.
func Get(name string) *editor.Language {
	for _, l := range All() {
		if l.Name == name {
			return l
		}
	}
	return nil
}

// Add registers the named languages with the editor (language packages
// call it for the languages they serve).
func Add(e *editor.Editor, names ...string) {
	for _, n := range names {
		if e.Language(n) != nil {
			continue
		}
		if l := Get(n); l != nil {
			e.AddLanguage(l)
		}
	}
}

// Bundle installs every language definition.
func Bundle() editor.Package {
	return editor.PackageFunc("lang", func(e *editor.Editor) error {
		for _, l := range All() {
			e.AddLanguage(l)
		}
		return nil
	})
}
