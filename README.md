# vii

A modal terminal editor written in Go. The editor is a library; your configuration is a Go program that imports it.

## Usage

```sh
go run . file.txt                       # in the repo
go install github.com/jim-ww/vii@latest # minimal default editor
```

The root `main.go` is the minimal default. For your own setup, write a `main.go` that imports the editor packages and wires what you want.

## License

Copyright (C) 2026 jim-ww

This program is free software: you can redistribute it and/or modify it under the terms of the GNU General Public License, version 3, as published by the Free Software Foundation.

This program is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See [LICENSE](LICENSE) for details.

SPDX-License-Identifier: GPL-3.0-only
