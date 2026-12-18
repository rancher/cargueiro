package importer

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"sigs.k8s.io/yaml"

	"github.com/rancher/cargueiro/internal/fsutil"
	"github.com/rancher/cargueiro/internal/index"
)

// backfill completes a version that is in legacy/ already: it copies its archive into
// assets/ when that is not there, and then puts the path of the archive first in its
// entry when the entry does not list it. The entry is the last thing done, so a run that
// stops is run again to finish. It needs no registry: the entry has its url already.
func backfill(repoDir string, item Item) error {
	if err := copyArchive(repoDir, item); err != nil {
		return err
	}
	return addArchiveURL(repoDir, index.Ref{Chart: item.Chart, Version: item.Entry.Version})
}

// addArchiveURL puts the path of the archive of a legacy version in front of the url of
// its entry. An entry that lists it already is left as it is. It is the one change
// that a legacy entry gets, and it is made only when it is exactly that change:
//
//   - the entry in the file is what yaml writes for the entry it holds, byte for byte,
//     so that marshaling it again changes nothing else, and
//   - the new file is the old one with the one line of the url added.
//
// Anything else leaves the file as it is and is an error.
func addArchiveURL(repoDir string, ref index.Ref) error {
	name := fmt.Sprintf("%s %s", ref.Chart, ref.Version)
	path := filepath.Join(repoDir, index.LegacyDir, ref.Chart, ref.Version+".yaml")

	legacy, err := index.ReadLegacyVersion(repoDir, ref)
	if err != nil {
		return err
	}
	if legacy.HasArchiveURL() {
		return nil
	}
	old, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("%s: read the entry: %w", name, err)
	}

	again, err := yaml.Marshal(legacy.Entry)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if !bytes.Equal(old, again) {
		return fmt.Errorf("%s: %s is not written as an import writes it, so its url is not changed", name, path)
	}

	entry := *legacy.Entry
	entry.URLs = []string{legacy.ArchivePath(), legacy.Entry.URLs[0]}
	data, err := yaml.Marshal(&entry)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	line := "- " + legacy.ArchivePath() + "\n"
	if strings.Count(string(data), line) != 1 || strings.Replace(string(data), line, "", 1) != string(old) {
		return fmt.Errorf("%s: adding the archive to %s would change more than its url, so it is not changed", name, path)
	}

	if err := fsutil.ReplaceFile(path, data); err != nil {
		return fmt.Errorf("%s: write the entry: %w", name, err)
	}
	return nil
}
