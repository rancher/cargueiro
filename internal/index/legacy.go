package index

import (
	"fmt"
	"path/filepath"
	"strings"

	repo "helm.sh/helm/v4/pkg/repo/v1"

	"github.com/rancher/cargueiro/internal/oci"
)

// RegistryPin is where the chart of a legacy version is in the registry: the
// oci:// URL of its entry, oci://<host>/<path>/<chart>:<tag>@sha256:<digest>.
type RegistryPin struct {
	// Ref is host/path/chart:tag, with the tag as the registry stores it.
	Ref oci.ChartRef
	// ManifestDigest is the digest of the manifest the tag names, as sha256:<hex>.
	ManifestDigest string
}

// LegacyVersion is a version of the old system, imported as it was published. It is
// not a new version and it is never treated as one: it is read from legacy/, it has
// no rules, and it is always served the way the old system served it, from an
// archive in assets/, with its chart in the registry as well.
//
// The URLs of its entry say the same in one of two shapes:
//
//   - the oci:// reference of its chart in the registry, which is how the versions
//     were imported, and
//   - the path of its archive in the repository, followed by that reference.
//
// A client takes the first URL, so the second shape is the one that serves the
// archive. Which shape an entry has is what the entry says, never what is on disk.
type LegacyVersion struct {
	Ref
	// Entry is the entry as it is in legacy/: what the old index listed for the
	// version, with the digest of its archive and its URLs as they are written.
	Entry *repo.ChartVersion
	// Registry is the reference in the last URL of the entry.
	Registry RegistryPin
}

// ReadLegacyVersion reads the legacy entry of ref in the charts repository in dir.
// It fails when the file is not the entry of that version, written the way the
// importer writes it, or when the entry is withdrawn, has no digest of its archive,
// or has URLs that are not in one of the two shapes of a legacy version.
func ReadLegacyVersion(dir string, ref Ref) (*LegacyVersion, error) {
	file := ref.Version + ".yaml"
	entry, err := readEntry(filepath.Join(dir, LegacyDir, ref.Chart, file), ref.Chart, file)
	if err != nil {
		return nil, fmt.Errorf("legacy %w", err)
	}

	where := fmt.Sprintf("legacy entry %s/%s/%s", LegacyDir, ref.Chart, file)
	switch {
	case entry.Withdrawn:
		return nil, fmt.Errorf("%s cannot be withdrawn", where)
	case !archiveDigestForm.MatchString(entry.Digest):
		return nil, fmt.Errorf("%s has the digest %q, but it must be the sha256 of the archive in hex", where, entry.Digest)
	}

	v := &LegacyVersion{Ref: ref, Entry: &entry.ChartVersion}
	switch len(entry.URLs) {
	case 1:
		// The shape the versions were imported in.
	case 2:
		if entry.URLs[0] != v.ArchivePath() {
			return nil, fmt.Errorf("%s has the first url %q, but it must be the path of the archive, %s", where, entry.URLs[0], v.ArchivePath())
		}
	default:
		return nil, fmt.Errorf("%s has %d urls, but it must have the oci:// reference of its chart, or the path of its archive and then that reference", where, len(entry.URLs))
	}

	pin, err := parseRegistryPin(entry.URLs[len(entry.URLs)-1])
	if err != nil {
		return nil, fmt.Errorf("%s: %w", where, err)
	}
	v.Registry = pin
	return v, nil
}

// ArchivePath returns where the archive of the version is in the repository,
// assets/<chart>/<chart>-<version>.tgz.
func (v *LegacyVersion) ArchivePath() string {
	return ArchiveName(v.Ref)
}

// HasArchiveURL reports whether the entry already lists the path of the archive as
// its first URL, the second shape of a legacy version.
func (v *LegacyVersion) HasArchiveURL() bool {
	return len(v.Entry.URLs) == 2
}

// parseRegistryPin reads the oci:// URL of a legacy entry, which must pin the
// manifest of the chart by its sha256 digest.
func parseRegistryPin(url string) (RegistryPin, error) {
	if !strings.HasPrefix(url, "oci://") {
		return RegistryPin{}, fmt.Errorf("the url %q is not an oci:// reference", url)
	}
	address, manifestDigest, pinned := strings.Cut(url, "@")
	if !pinned || !digestForm.MatchString(manifestDigest) {
		return RegistryPin{}, fmt.Errorf("the url %q does not pin the manifest by its sha256 digest", url)
	}
	ref, err := oci.ParseChartRef(address)
	if err != nil {
		return RegistryPin{}, fmt.Errorf("the url %q: %w", url, err)
	}
	return RegistryPin{Ref: ref, ManifestDigest: manifestDigest}, nil
}
