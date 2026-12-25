// Package edtest has helpers for tests driving an editor.
package edtest

import "github.com/jim-ww/vii/editor"

// Press handles keys (vim notation). It panics on invalid notation.
func Press(e *editor.Editor, keys string) {
	ks, err := editor.ParseKeys(keys)
	if err != nil {
		panic(err)
	}
	for _, k := range ks {
		e.Handle(k)
	}
}
