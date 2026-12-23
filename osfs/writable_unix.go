//go:build unix

package osfs

import "syscall"

// writable reports whether the user may write path.
func writable(path string) bool { return syscall.Access(path, 2) == nil } // W_OK
