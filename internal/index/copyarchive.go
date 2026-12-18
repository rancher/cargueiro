package index

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/rancher/cargueiro/internal/fsutil"
)

// CopyArchive copies the archive file from, which is the archive of ref in another
// charts repository, into assets/ of the charts repository in repoDir, where the index
// serves it from. It does nothing when the archive is there already, and it never
// replaces a file.
func CopyArchive(from, repoDir string, ref Ref) error {
	name := fmt.Sprintf("%s %s", ref.Chart, ref.Version)

	there, err := HasArchive(repoDir, ref)
	if err != nil {
		return err
	}
	if there {
		return nil
	}
	data, err := os.ReadFile(from)
	if err != nil {
		return fmt.Errorf("%s: read the archive: %w", name, err)
	}
	var batch fsutil.Batch
	if err := batch.Write(filepath.Join(repoDir, filepath.FromSlash(ArchiveName(ref))), data); err != nil {
		return fmt.Errorf("%s: copy the archive: %w", name, err)
	}
	return nil
}
