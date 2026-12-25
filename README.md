# vii

A modal terminal editor written in Go. The editor is a library; your configuration is a Go program that imports it.

- vim grammar (operators, motions, text objects, counts, registers, dot-repeat, macros) with vis-style multiple selections and structural regex
- buffers, splits and a layout that packages can swap (tabs as a package)
- declarative decorations: highlights, inline and end-of-line virtual text, virtual lines, concealment, gutter signs
- files of any size open instantly; editing, moving and drawing cost the same in a 1KB and a 10GB file
- background work on snapshots with cancellation, timeouts and panic isolation

## Usage

```sh
go run . file.txt                       # in the repo
go install github.com/jim-ww/vii@latest # minimal default editor
```

The root `main.go` is the minimal default. For your own setup, write a `main.go` passing the packages you want to `app.Run`; nothing is enabled unless you add it. Each package installs with `Bundle()` for its defaults, or `Defaults()` changed and then `.Bundle()`. See [examples](examples): a minimal setup, an IDE, and adding a language of your own.

| Package | What |
|---|---|
| `app` | starting the editor: arguments, files, clipboard, terminal |
| `editor` | the core: buffers, windows, modes, grammar, commands, rendering, tasks, theme |
| `text` | persistent piece tree, marks, undo tree |
| `term`, `osfs`, `osclip` | terminal, files and clipboard |
| `options` | numbers, signs, search case, tab marker, search and bracket highlights, wrapping, scrolloff, indentation, diagnostic text and signs |
| `lang` | language definitions |
| `lang/golang`, `templ`, `typescript`, `svelte`, `web`, `tailwind`, `nix`, `lua`, `python`, `sql`, `docker` | languages with their servers, formatters and linters |
| `highlight`, `highlight/treesitter`, `highlight/chroma` | syntax highlighting (tree-sitter needs cgo; chroma is pure Go) |
| `lsp`, `format`, `lint` | language server client, external formatters and linters |
| `pick` | file, grep, buffer and line pickers |
| `git` | change signs, hunks, blame |
| `session`, `autoreload`, `editorconfig`, `undofile` | cursor positions and recent files; reloading files changed elsewhere; `.editorconfig` indentation and widths; undo history across sessions |
| `comment`, `pairs`, `surround` | editing helpers |
| `fold`, `loclist`, `arglist`, `vimgrep`, `keywordprg`, `inspect`, `vimex`, `lineundo`, `reindent`, `changelist`, `gotofile`, `increment`, `textformat` | vim habits: folds (by hand, indentation, `lsp` or `treesitter`); per-window location lists; the argument list; `:vimgrep`; `K` with `man`; `ga`, `:registers`, `:marks`, `:jumps`, `:messages`; `:put`, `:retab`, `:update`, `:saveas`, `:bufdo`, `:windo`; `U`; `=`; `g;` `g,`; `gf` `gx`; `<C-a>` `<C-x>`; `gq` and textwidth |
| `keys` | binding keys to actions and commands by name |
| `x/…` | extras: `base16` (themes), `statusline`, `lspstatus`, `cursorline`, `ruler`, `trailing`, `yankflash`, `readline`, `run` (shell, file manager), `delve` (Go breakpoints, debugging, tests), `markdown` (rendering in place), `filter` (`!`, `:\|`, `:r !`, `:w !` through shell commands, `:make`), `tabs` (tab pages), `wordcomplete` and `pathcomplete` (buffer words and file paths joining the completion menu while typing) |

### Nix

The flake's home-manager module, `programs.vii`, configures vii from Nix: enable languages and packages, change their settings, theme it (from stylix if enabled), bind keys. It generates the `main.go`, builds it, and puts the tools each package runs on vii's PATH. Settings apply over the Go defaults and are checked at build time. For anything else, add Go files (`extraGo`) or use your own `main.go` (`configFile`). See [examples/home-manager](examples/home-manager/vii.nix).

The first build compiles all of vii into a Go build cache (about a minute); after that, configuration changes rebuild in seconds.

## License

Copyright (C) 2026 jim-ww

This program is free software: you can redistribute it and/or modify it under the terms of the GNU General Public License, version 3, as published by the Free Software Foundation.

This program is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See [LICENSE](LICENSE) for details.

SPDX-License-Identifier: GPL-3.0-only
