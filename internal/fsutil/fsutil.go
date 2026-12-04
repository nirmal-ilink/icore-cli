// Package fsutil writes files safely: through a new temporary file in the same folder,
// flushed to disk and renamed into place, so a reader never sees half a file and a
// crash never leaves an empty one. It never writes through a link.
package fsutil

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

var (
	// ErrExists: the file exists and overwrite was not allowed.
	ErrExists = errors.New("already exists")
	// ErrNotRegular: the path is a link, folder or device, which is never replaced.
	ErrNotRegular = errors.New("is not a regular file")
)

// WriteAtomic writes data to path with the given permissions. An existing regular
// file is replaced only when overwrite is set; anything else at path is refused.
func WriteAtomic(path string, data []byte, mode os.FileMode, overwrite bool) error {
	if st, err := os.Lstat(path); err == nil {
		if st.Mode()&os.ModeSymlink != 0 || !st.Mode().IsRegular() {
			return fmt.Errorf("%s %w", path, ErrNotRegular)
		}
		if !overwrite {
			return fmt.Errorf("%s %w", path, ErrExists)
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".icore-tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	fail := func(err error) error {
		_ = os.Remove(name)
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fail(err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		return fail(err)
	}
	if err := os.Chmod(name, mode); err != nil {
		return fail(err)
	}
	if err := os.Rename(name, path); err != nil {
		return fail(err)
	}
	return nil
}
