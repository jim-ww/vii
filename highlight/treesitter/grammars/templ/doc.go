// Package templ registers the tree-sitter templ grammar
// (github.com/vrischmann/tree-sitter-templ v1.0.0, MIT), vendored because
// the upstream Go binding does not compile the grammar's external
// scanner. Needs cgo; without it it registers nothing. Import it for its
// side effect.
package templ
