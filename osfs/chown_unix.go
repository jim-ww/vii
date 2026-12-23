//go:build unix

package osfs

import (
	"io/fs"
	"os"
	"syscall"
)

// chown gives f the owner of the file it replaces, when permitted.
func chown(f *os.File, st fs.FileInfo) {
	if s, ok := st.Sys().(*syscall.Stat_t); ok {
		f.Chown(int(s.Uid), int(s.Gid))
	}
}
