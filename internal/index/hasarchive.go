package index

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// HasArchive says whether the charts repository in repoDir has the archive of a
// version: assets/<chart>/<chart>-<version>.tgz. A version without it is not an
// error, it is false. Something that is not a regular file at that path is an
// error, because it cannot be the archive and nothing should be written over it.
func HasArchive(repoDir string, ref Ref) (bool, error) {
	file := filepath.Join(repoDir, filepath.FromSlash(ArchiveName(ref)))

	info, err := os.Lstat(file)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("%s %s: look for the archive: %w", ref.Chart, ref.Version, err)
	case !info.Mode().IsRegular():
		return false, fmt.Errorf("%s %s: %s is not a regular file", ref.Chart, ref.Version, file)
	}
	return true, nil
}
