package editor

import (
	"errors"
	"io"
	"io/fs"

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

// File is an open file. It must keep serving the bytes it had when
// opened, even after the file is replaced on disk (an open handle to the
// old file does this).
type File interface {
	text.Source
	Close() error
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
	return b, nil
}

// Save writes the buffer to its path through fsys.
func (b *Buffer) Save(fsys FS) error {
	if b.Path == "" {
		return errors.New("no file name")
	}
	t := b.Text()
	err := fsys.Save(b.Path, func(w io.Writer) error {
		_, err := io.Copy(w, io.NewSectionReader(t, 0, t.Size()))
		return err
	})
	if err != nil {
		return err
	}
	b.newFile = false
	b.MarkSaved()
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
