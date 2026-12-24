package editor

import (
	"errors"
	"path/filepath"
)

// WorkDirFS is an FS with a working directory that :cd changes.
type WorkDirFS interface {
	FS
	Getwd() (string, error)
	Chdir(dir string) error
}

func (e *Editor) workDirFS() (WorkDirFS, error) {
	if fs, ok := e.FS.(WorkDirFS); ok {
		return fs, nil
	}
	return nil, errors.New("no working directory here")
}

var (
	// CmdCd changes the working directory: to the home directory
	// without an argument, back with "-" (:cd; :lcd and :tcd too, for
	// the whole editor). Buffers keep their files: relative names
	// become absolute.
	CmdCd = cmd("cd", func(c *Context) error {
		e := c.e
		fs, err := e.workDirFS()
		if err != nil {
			return err
		}
		dir, err := c.FileArg()
		if err != nil {
			return err
		}
		switch dir {
		case "":
			dir = e.Home
		case "-":
			if e.prevDir == "" {
				return errors.New("no previous directory")
			}
			dir = e.prevDir
		}
		old, err := fs.Getwd()
		if err != nil {
			return err
		}
		if err := fs.Chdir(dir); err != nil {
			return err
		}
		for _, b := range e.buffers {
			if b.Path != "" && !filepath.IsAbs(b.Path) {
				b.Path = filepath.Join(old, b.Path)
			}
		}
		e.prevDir = old
		now, _ := fs.Getwd()
		c.Message("%s", now)
		return nil
	})
	// CmdPwd shows the working directory (:pwd).
	CmdPwd = cmd("pwd", func(c *Context) error {
		fs, err := c.e.workDirFS()
		if err != nil {
			return err
		}
		dir, err := fs.Getwd()
		if err != nil {
			return err
		}
		c.Message("%s", dir)
		return nil
	})
)
