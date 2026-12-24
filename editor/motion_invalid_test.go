package editor

import (
	"testing"
	"time"
)

// TestInvalidBytesDontHang moves over invalid UTF-8 (binary files keep
// it as it is): every motion must end.
func TestInvalidBytesDontHang(t *testing.T) {
	for _, src := range []string{"\xacx|y", "\xac\xac|y", "a\xe6\x9c|y", "\xe6\x9c\xac\xac|y", "\r|x", "\xff\n\xfe|x"} {
		for _, k := range []string{"F\"", "Fa", "T\"", "b", "B", "ge", "h", "0", "^", "F\xac"} {
			e := newEditor(t, src)
			done := make(chan bool)
			go func() { typeKeys(t, e, k); done <- true }()
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatalf("%q %q hangs", src, k)
			}
		}
	}
}
