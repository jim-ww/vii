// Package osfs implements editor.FS on the operating system's files.
package osfs

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/jim-ww/vii/editor"
)

// FS is the real filesystem.
type FS struct{}

var _ editor.FS = FS{}

type file struct {
	*os.File
	size int64
}

func (f file) Size() int64 { return f.size }

// WholeLimit is the largest file read into memory at open. Larger files
// are read lazily through the open handle: instant to open, but a program
// rewriting such a file in place (rather than replacing it) changes what
// the buffer reads.
var WholeLimit int64 = 16 << 20

type memFile struct{ *bytes.Reader }

func (memFile) Close() error { return nil }

// Open opens path for reading. The size is fixed at open time; reads
// beyond what the file still has fail instead of returning wrong data.
func (FS) Open(path string) (editor.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if st.IsDir() {
		f.Close()
		return nil, &fs.PathError{Op: "open", Path: path, Err: errors.New("is a directory")}
	}
	if st.Size() <= WholeLimit {
		defer f.Close()
		data := make([]byte, st.Size())
		if _, err := io.ReadFull(f, data); err != nil {
			return nil, err
		}
		return memFile{bytes.NewReader(data)}, nil
	}
	return file{f, st.Size()}, nil
}

// Stat returns the file's information.
func (FS) Stat(path string) (fs.FileInfo, error) { return os.Stat(path) }

// ReadDir lists a directory (for completing file names).
func (FS) ReadDir(path string) ([]fs.DirEntry, error) { return os.ReadDir(path) }

// Getwd returns the working directory.
func (FS) Getwd() (string, error) { return os.Getwd() }

// Chdir changes the working directory.
func (FS) Chdir(dir string) error { return os.Chdir(dir) }

// Save writes a temporary file next to the target, syncs it and renames
// it over the target, so the file is never left half-written. A symlink
// is followed and its target replaced. An existing file's permissions are
// kept (and its owner, where allowed); a new file gets 0666 minus umask.
// Hard links to the old file keep the old content.
func (FS) Save(path string, write func(io.Writer) error) error { return save(path, write, false) }

// SaveForce is Save that also replaces files the user may not write (the
// directory must allow it), for :w!.
func (FS) SaveForce(path string, write func(io.Writer) error) error { return save(path, write, true) }

func save(path string, write func(io.Writer) error, force bool) (err error) {
	target, err := resolve(path)
	if err != nil {
		return err
	}
	perm := fs.FileMode(0o666)
	st, statErr := os.Stat(target)
	if statErr == nil {
		perm = st.Mode().Perm()
		if !force && !writable(target) {
			return editor.ErrReadOnly
		}
	} else if !errors.Is(statErr, fs.ErrNotExist) {
		return statErr
	}
	dir := filepath.Dir(target)
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return fmt.Errorf("can't write %s: no directory %s", path, filepath.Dir(path))
	}
	tmp, err := createTemp(dir, filepath.Base(target), perm)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	if statErr == nil {
		if err := tmp.Chmod(st.Mode().Perm()); err != nil {
			return err
		}
		chown(tmp, st)
	}
	if err := write(tmp); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), target); err != nil {
		return err
	}
	syncDir(dir)
	return nil
}

// resolve follows symlinks in path; a missing final file is fine.
func resolve(path string) (string, error) {
	for range 40 {
		fi, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return path, nil
		}
		if err != nil {
			return "", err
		}
		if fi.Mode()&fs.ModeSymlink == 0 {
			return path, nil
		}
		link, err := os.Readlink(path)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(link) {
			link = filepath.Join(filepath.Dir(path), link)
		}
		path = link
	}
	return "", &fs.PathError{Op: "save", Path: path, Err: errors.New("too many symlinks")}
}

func createTemp(dir, base string, perm fs.FileMode) (*os.File, error) {
	for {
		var r [6]byte
		rand.Read(r[:])
		name := filepath.Join(dir, "."+base+".vii-"+hex.EncodeToString(r[:]))
		f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		return f, err
	}
}

func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
}
