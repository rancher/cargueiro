package fsutil

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMakeFolders(t *testing.T) {
	dir := t.TempDir()
	deep := filepath.Join(dir, "a", "b", "c")

	created, err := MakeFolders(deep)

	require.NoError(t, err)
	require.Equal(t, []string{filepath.Join(dir, "a"), filepath.Join(dir, "a", "b"), deep}, created, "the highest first")
	require.DirExists(t, deep)
}

func TestMakeFoldersKeepsWhatIsThere(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "a"), 0o750))

	created, err := MakeFolders(filepath.Join(dir, "a"))

	require.NoError(t, err)
	require.Empty(t, created)
}

func TestMakeFoldersFails(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "file"), nil, 0o600))

	created, err := MakeFolders(filepath.Join(dir, "file", "inside"))

	require.Error(t, err)
	require.Empty(t, created)
}

func TestWriteNewFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "new.txt")

	require.NoError(t, WriteNewFile(path, []byte("content")))

	got, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "content", string(got))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1, "no temporary file is left")
}

func TestWriteNewFileNeverReplaces(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "old.txt")
	require.NoError(t, os.WriteFile(path, []byte("old"), 0o600))

	err := WriteNewFile(path, []byte("new"))

	require.ErrorContains(t, err, "old.txt already exists")
	got, readErr := os.ReadFile(path)
	require.NoError(t, readErr)
	require.Equal(t, "old", string(got))
}

func TestWriteNewFileFails(t *testing.T) {
	err := WriteNewFile(filepath.Join(t.TempDir(), "missing", "new.txt"), []byte("x"))

	require.Error(t, err)
}

func TestIgnoreMissing(t *testing.T) {
	other := errors.New("other")

	require.NoError(t, IgnoreMissing(nil))
	require.NoError(t, IgnoreMissing(fs.ErrNotExist))
	require.NoError(t, IgnoreMissing(&fs.PathError{Op: "remove", Path: "x", Err: fs.ErrNotExist}))
	require.Equal(t, other, IgnoreMissing(other))
}

func TestBatch(t *testing.T) {
	dir := t.TempDir()
	var batch Batch

	require.NoError(t, batch.Write(filepath.Join(dir, "a", "one.txt"), []byte("one")))
	require.NoError(t, batch.Write(filepath.Join(dir, "a", "two.txt"), []byte("two")))
	require.NoError(t, batch.Write(filepath.Join(dir, "b", "c", "three.txt"), []byte("three")))

	require.FileExists(t, filepath.Join(dir, "a", "one.txt"))
	require.FileExists(t, filepath.Join(dir, "b", "c", "three.txt"))

	require.NoError(t, batch.Undo())

	require.NoDirExists(t, filepath.Join(dir, "a"), "a folder the batch made is taken away")
	require.NoDirExists(t, filepath.Join(dir, "b"))
	require.DirExists(t, dir, "the folder it started from stays")
}

func TestBatchUndoKeepsWhatWasThere(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "a"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a", "old.txt"), []byte("old"), 0o600))
	var batch Batch
	require.NoError(t, batch.Write(filepath.Join(dir, "a", "new.txt"), []byte("new")))

	require.NoError(t, batch.Undo())

	require.FileExists(t, filepath.Join(dir, "a", "old.txt"))
	require.NoFileExists(t, filepath.Join(dir, "a", "new.txt"))
}

func TestBatchUndoTwiceIsFine(t *testing.T) {
	dir := t.TempDir()
	var batch Batch
	require.NoError(t, batch.Write(filepath.Join(dir, "a", "one.txt"), []byte("one")))

	require.NoError(t, batch.Undo())
	require.NoError(t, batch.Undo())
}

func TestBatchWriteFailsOnAFileThatIsThere(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "b"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "b", "old.txt"), []byte("old"), 0o600))
	var batch Batch
	require.NoError(t, batch.Write(filepath.Join(dir, "a", "one.txt"), []byte("one")))

	err := batch.Write(filepath.Join(dir, "b", "old.txt"), []byte("new"))

	require.ErrorContains(t, err, "old.txt already exists")
	require.NoError(t, batch.Undo())
	require.NoDirExists(t, filepath.Join(dir, "a"), "what was written before the failure is taken away")
	got, readErr := os.ReadFile(filepath.Join(dir, "b", "old.txt"))
	require.NoError(t, readErr)
	require.Equal(t, "old", string(got), "what was there is untouched")
}

func TestBatchWriteFailsWhereAFolderCannotBeMade(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "file"), nil, 0o600))
	var batch Batch

	err := batch.Write(filepath.Join(dir, "file", "inside", "x.txt"), []byte("x"))

	require.Error(t, err)
	require.NoError(t, batch.Undo())
}

func TestReplaceFile(t *testing.T) {
	t.Run("the file has the new content and keeps its permissions", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "file")
		require.NoError(t, os.WriteFile(path, []byte("old"), 0o640))

		require.NoError(t, ReplaceFile(path, []byte("new")))

		got, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, "new", string(got))
		info, err := os.Stat(path)
		require.NoError(t, err)
		require.Equal(t, os.FileMode(0o640), info.Mode().Perm())
	})

	t.Run("no temporary file is left", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "file")
		require.NoError(t, os.WriteFile(path, []byte("old"), 0o600))

		require.NoError(t, ReplaceFile(path, []byte("new")))

		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		require.Len(t, entries, 1)
	})

	t.Run("a file that is not there is not made", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "file")

		err := ReplaceFile(path, []byte("new"))

		require.ErrorIs(t, err, fs.ErrNotExist)
		require.NoFileExists(t, path)
	})

	t.Run("a folder is not replaced", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "folder")
		require.NoError(t, os.Mkdir(path, 0o750))

		err := ReplaceFile(path, []byte("new"))

		require.ErrorContains(t, err, "is not a regular file")
		require.DirExists(t, path)
	})

	t.Run("a link is not followed", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "target")
		require.NoError(t, os.WriteFile(target, []byte("target"), 0o600))
		link := filepath.Join(dir, "link")
		require.NoError(t, os.Symlink(target, link))

		err := ReplaceFile(link, []byte("new"))

		require.ErrorContains(t, err, "is not a regular file")
		got, err := os.ReadFile(target)
		require.NoError(t, err)
		require.Equal(t, "target", string(got))
	})
}
