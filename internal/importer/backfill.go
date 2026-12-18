package importer

import (
	"github.com/rancher/cargueiro/internal/index"
)

// backfill completes a version that is in legacy/ already: it copies its archive into
// assets/ when that is not there, and then puts the path of the archive first in its
// entry when the entry does not list it. The entry is the last thing done, so a run that
// stops is run again to finish. It needs no registry: the entry has its url already.
func backfill(repoDir string, item Item) error {
	ref := index.Ref{Chart: item.Chart, Version: item.Entry.Version}
	if err := index.CopyArchive(item.Archive, repoDir, ref); err != nil {
		return err
	}
	return index.AddArchiveURL(repoDir, ref)
}
