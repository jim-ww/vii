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

The root `main.go` is the minimal default. For your own setup, write a `main.go` that imports the packages you want:

| Package | What |
|---|---|
| `editor` | the core: buffers, windows, modes, grammar, commands, rendering, tasks |
| `text` | persistent piece tree, marks, undo tree |
| `term`, `osfs`, `osclip` | terminal, files and clipboard |
| `lang` | language definitions |
| `highlight`, `highlight/treesitter`, `highlight/chroma` | syntax highlighting (tree-sitter needs cgo; chroma is pure Go) |
| `lsp` | language server client |
| `format`, `lint` | external formatters and linters |
| `pick` | file, grep, buffer and line pickers |
| `git` | change signs, hunks, blame |
| `session` | cursor positions and recent files |
| `comment`, `pairs`, `surround` | editing helpers |

## Performance

Measured with a 200×50 screen on a laptop CPU:

| | |
|---|---|
| keystroke + full redraw | 0.3–0.5ms, independent of file size (1KB to 10GB) |
| open a 10GB file and draw | 11ms |
| open a 1GB file from disk and draw | 2ms; first `G` (counts lines) 0.16s |
| search a 1GB file | 0.8s |
| keystroke in a 10MB single-line file | 1ms (wrapped) |
| tree-sitter highlighting while typing | 2ms (100KB file), 7ms (1MB), in the background |
| fuzzy filter 100k items | 3–9ms |

`go test -bench . ./...` runs the benchmarks.

## License

Copyright (C) 2026 jim-ww

This program is free software: you can redistribute it and/or modify it under the terms of the GNU General Public License, version 3, as published by the Free Software Foundation.

This program is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See [LICENSE](LICENSE) for details.

SPDX-License-Identifier: GPL-3.0-only
