//go:build !unix

package osfs

import (
	"io/fs"
	"os"
)

func chown(*os.File, fs.FileInfo) {}
