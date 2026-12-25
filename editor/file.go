package editor

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/jim-ww/vii/text"
)

// FS is the editor's access to files.
type FS interface {
	// Open opens a file for reading. A missing file returns an error
	// matching fs.ErrNotExist.
	Open(path string) (File, error)
	// Save replaces the file atomically with what write produces.
	Save(path string, write func(io.Writer) error) error
}

// ErrNoFS is returned when the editor has no FS to reach files with.
var ErrNoFS = errors.New("no file access")

// ErrReadOnly is returned by FS.Save for a file the user may not write;
// :w! saves anyway through a ForceFS.
var ErrReadOnly = errors.New("file is read-only (add ! to override)")

// ForceFS is an FS that can replace read-only files (for :w!).
type ForceFS interface {
	FS
	SaveForce(path string, write func(io.Writer) error) error
}

// StatFS is an FS that can report a file's size and modification time,
// so buffers notice changes made by other programs.
type StatFS interface {
	FS
	Stat(path string) (fs.FileInfo, error)
}

// diskState identifies a version of a file on disk.
type diskState struct {
	size  int64
	mtime int64
	ok    bool
}

func statOf(fsys FS, path string) diskState {
	sfs, ok := fsys.(StatFS)
	if !ok {
		return diskState{}
	}
	fi, err := sfs.Stat(path)
	if err != nil {
		return diskState{}
	}
	return diskState{fi.Size(), fi.ModTime().UnixNano(), true}
}

// ChangedOnDisk reports whether the file was changed (or created) by
// something else since the buffer last read or wrote it. It needs an
// FS implementing StatFS.
func (b *Buffer) ChangedOnDisk(fsys FS) bool {
	if b.Path == "" {
		return false
	}
	now := statOf(fsys, b.Path)
	return now.ok && now != b.disk
}

// Reload replaces the text with the file's current contents as one
// undoable edit covering only what differs, so marks and cursors outside
// the change keep their places.
func (b *Buffer) Reload(fsys FS) error {
	f, err := fsys.Open(b.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	state := statOf(fsys, b.Path)
	nt := text.New(f, 0)
	ot := b.Text()
	pre := commonPrefix(ot, nt)
	suf := commonSuffix(ot, nt, pre)
	ins, err := nt.Bytes(pre, nt.Size()-suf-pre)
	if err != nil {
		return err
	}
	if del := ot.Size() - suf - pre; del > 0 || len(ins) > 0 {
		b.Replace(pre, del, ins)
		b.Commit()
	}
	b.newFile = false
	b.MarkSaved()
	b.disk = state
	return nil
}

func commonPrefix(a, b text.Text) int64 {
	var ba, bb [32 << 10]byte
	n := min(a.Size(), b.Size())
	var off int64
	for off < n {
		k := min(int64(len(ba)), n-off)
		a.ReadAt(ba[:k], off)
		b.ReadAt(bb[:k], off)
		for i := int64(0); i < k; i++ {
			if ba[i] != bb[i] {
				return off + i
			}
		}
		off += k
	}
	return n
}

// commonSuffix returns the length of the common suffix not overlapping
// the first pre bytes.
func commonSuffix(a, b text.Text, pre int64) int64 {
	var ba, bb [32 << 10]byte
	n := min(a.Size(), b.Size()) - pre
	var done int64
	for done < n {
		k := min(int64(len(ba)), n-done)
		a.ReadAt(ba[:k], a.Size()-done-k)
		b.ReadAt(bb[:k], b.Size()-done-k)
		for i := k - 1; i >= 0; i-- {
			if ba[i] != bb[i] {
				return done + (k - 1 - i)
			}
		}
		done += k
	}
	return n
}

// File is an open file. It must keep serving the bytes it had when
// opened, even after the file is replaced on disk (an open handle to the
// old file does this).
type File interface {
	text.Source
	Close() error
}

// readFile returns the content of the file at path.
func readFile(fsys FS, path string) ([]byte, error) {
	f, err := fsys.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.NewSectionReader(f, 0, f.Size()))
}

// CheckOverwrite fails if a file exists at path, unless the command has
// a bang (:w! file).
func (c *Context) CheckOverwrite(path string) error {
	if c.e.FS == nil {
		return ErrNoFS
	}
	f, err := c.e.FS.Open(path)
	switch {
	case err == nil:
		f.Close()
		if !c.Bang() {
			return fmt.Errorf("%s exists (add ! to override)", path)
		}
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	return nil
}

// OpenBuffer opens path as a buffer. A missing file gives an empty
// buffer that creates the file on save.
func OpenBuffer(fsys FS, path string) (*Buffer, error) {
	f, err := fsys.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		b := NewBuffer(path, text.FromBytes(nil))
		b.newFile = true
		return b, nil
	}
	if err != nil {
		return nil, err
	}
	b := NewBuffer(path, text.New(f, 0))
	b.files = append(b.files, f)
	b.disk = statOf(fsys, path)
	return b, nil
}

// Save writes the buffer to its path through fsys.
func (b *Buffer) Save(fsys FS) error { return b.save(fsys, false) }

func (b *Buffer) save(fsys FS, force bool) error {
	if b.Path == "" {
		return errors.New("no file name")
	}
	t := b.Text()
	write := func(w io.Writer) error {
		_, err := io.Copy(w, io.NewSectionReader(t, 0, t.Size()))
		return err
	}
	var err error
	if ffs, ok := fsys.(ForceFS); ok && force {
		err = ffs.SaveForce(b.Path, write)
	} else {
		err = fsys.Save(b.Path, write)
	}
	if err != nil {
		return err
	}
	b.newFile = false
	b.MarkSaved()
	b.disk = statOf(fsys, b.Path)
	return nil
}

// WriteTo writes the buffer to path without changing its file name or
// saved state.
func (b *Buffer) WriteTo(fsys FS, path string) error {
	t := b.Text()
	return fsys.Save(path, func(w io.Writer) error {
		_, err := io.Copy(w, io.NewSectionReader(t, 0, t.Size()))
		return err
	})
}

// Close releases the buffer's files. The buffer must not be used after.
func (b *Buffer) Close() error {
	var errs []error
	for _, f := range b.files {
		errs = append(errs, f.Close())
	}
	b.files = nil
	return errors.Join(errs...)
}

// FindFile resolves a file name from a buffer at from: absolute, next to
// it, or relative to the working directory, checking existence when the
// file system can.
func (e *Editor) FindFile(name, from string) (string, error) {
	name = e.ExpandHome(name)
	if strings.HasPrefix(name, "~/") {
		return "", errors.New("~ paths need Editor.Home")
	}
	var candidates []string
	if filepath.IsAbs(name) {
		candidates = []string{name}
	} else {
		if from != "" {
			candidates = append(candidates, filepath.Join(filepath.Dir(from), name))
		}
		candidates = append(candidates, name)
	}
	sfs, ok := e.FS.(StatFS)
	if !ok {
		return candidates[0], nil
	}
	for _, p := range candidates {
		if fi, err := sfs.Stat(p); err == nil && !fi.IsDir() {
			return p, nil
		}
	}
	return "", errors.New("no file " + name)
}
