//go:build cgo

package templ

// #cgo CFLAGS: -std=c11 -fPIC
// #include "src/parser.c"
// #include "src/scanner.c"
import "C"

import (
	"unsafe"

	"github.com/jim-ww/vii/highlight/treesitter"
)

func init() {
	treesitter.Register("templ", func() unsafe.Pointer { return unsafe.Pointer(C.tree_sitter_templ()) }, "templ")
}
