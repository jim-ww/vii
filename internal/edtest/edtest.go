// Package edtest has helpers for tests driving an editor.
package edtest

import (
	"time"

	"github.com/jim-ww/vii/editor"
)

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

// Until runs posted callbacks until cond holds, and reports whether it
// did within five seconds.
func Until(e *editor.Editor, cond func() bool) bool {
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-e.Wake():
			e.RunPosted()
		case <-time.After(10 * time.Millisecond):
		}
	}
	return true
}
