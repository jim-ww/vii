//go:build !unix

package osfs

import "os"

// writable reports whether path has its write permission set.
func writable(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().Perm()&0o200 != 0
}
