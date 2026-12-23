// Package templ is the tree-sitter templ grammar
// (github.com/vrischmann/tree-sitter-templ v1.0.0, MIT), vendored because
// the upstream Go binding does not compile the grammar's external
// scanner.
package templ

// #cgo CFLAGS: -std=c11 -fPIC
// #include "src/parser.c"
// #include "src/scanner.c"
import "C"

import "unsafe"

// Language returns the grammar.
func Language() unsafe.Pointer { return unsafe.Pointer(C.tree_sitter_templ()) }
