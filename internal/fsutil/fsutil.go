// Package fsutil holds the few file operations that cargueiro commands share
// when they write into a repository: folders made one at a time, so that what
// was made can be taken back, and files that are never replaced.
package fsutil

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// MakeFolders creates dir and the folders above it that are missing, and returns
// the ones it created, the highest first.
func MakeFolders(dir string) ([]string, error) {
	var missing []string
	for path := dir; ; path = filepath.Dir(path) {
		_, err := os.Stat(path)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		missing = append(missing, path)
	}

	var created []string
	for _, path := range slices.Backward(missing) {
		if err := os.Mkdir(path, 0o750); err != nil {
			return created, err
		}
		created = append(created, path)
	}
	return created, nil
}

// WriteNewFile writes data to path, through a temporary file so that the file is
// there whole or not at all. It fails if path exists.
func WriteNewFile(path string, data []byte) error {
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("%s already exists", path)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".new-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		return errors.Join(err, IgnoreMissing(os.Remove(tmp.Name())))
	}
	return nil
}

// ReplaceFile replaces the file at path with data, through a temporary file in the same
// folder, so that the file is the old one or the new one and never half of either. The
// file must exist, and it keeps its permissions. It is for the rare file that is allowed
// to change: WriteNewFile is for everything else.
func ReplaceFile(path string, data []byte) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".replace-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), info.Mode().Perm())
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		return errors.Join(err, IgnoreMissing(os.Remove(tmp.Name())))
	}
	return nil
}

// IgnoreMissing returns err, unless it says that something was not there.
func IgnoreMissing(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Batch writes new files and can take every one of them back, with the folders
// it made for them. The zero value is ready to use.
type Batch struct {
	files   []string
	folders []string
}

// Write writes data to path as WriteNewFile does, after making the folders it
// needs. When it fails, what it wrote before stays recorded: call Undo to take
// it back.
func (b *Batch) Write(path string, data []byte) error {
	created, err := MakeFolders(filepath.Dir(path))
	b.folders = append(b.folders, created...)
	if err != nil {
		return err
	}
	if err := WriteNewFile(path, data); err != nil {
		return err
	}
	b.files = append(b.files, path)
	return nil
}

// Undo removes the files the batch wrote, then the folders it made, newest
// first. A folder that has something else in it stays. Calling it again does
// nothing.
func (b *Batch) Undo() error {
	var problems []error
	for _, file := range slices.Backward(b.files) {
		problems = append(problems, IgnoreMissing(os.Remove(file)))
	}
	for _, folder := range slices.Backward(b.folders) {
		problems = append(problems, IgnoreMissing(os.Remove(folder)))
	}
	b.files, b.folders = nil, nil
	return errors.Join(problems...)
}
