//go:build e2e

package indexing

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/rancher/cargueiro/tests/internal/harness"
)

const legacyEntry = `annotations:
  catalog.cattle.io/certified: rancher
apiVersion: v2
appVersion: 0.16.3
created: "2025-10-20T11:00:00Z"
description: Fleet Controller
digest: 0eb3e36bfb24dcd9bb1d1bece1531216b59539a8fde17ee80224af0653c92aa3
icon: file://assets/logos/fleet.svg
name: fleet
urls:
- oci://stgregistry.suse.com/rancher/catalog/fleet:110.0.3_up0.16.3@sha256:1111111111111111111111111111111111111111111111111111111111111111
version: 110.0.3+up0.16.3
`

// legacyArchiveURL is where the archive of the legacy version is in the repository.
const legacyArchiveURL = "assets/fleet/fleet-110.0.3+up0.16.3.tgz"

// legacyOnlyRepo returns a charts repository whose only version is a legacy one,
// with its archive in assets/ when archive is set.
func legacyOnlyRepo(t *testing.T, archive bool) string {
	t.Helper()

	return legacyRepoWith(t, legacyEntry, archive)
}

// legacyRepoWith is legacyOnlyRepo with the text of the entry given.
func legacyRepoWith(t *testing.T, entry string, archive bool) string {
	t.Helper()

	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "entries"), 0o750))
	path := filepath.Join(dir, "legacy", "fleet", "110.0.3+up0.16.3.yaml")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, os.WriteFile(path, []byte(entry), 0o600))
	if archive {
		file := filepath.Join(dir, filepath.FromSlash(legacyArchiveURL))
		require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o750))
		require.NoError(t, os.WriteFile(file, []byte("archive"), 0o600))
	}
	return dir
}

func TestIndexListsALegacyVersionWithoutTheRegistry(t *testing.T) {
	repo := legacyOnlyRepo(t, true)

	res := harness.Cargueiro(t, t.TempDir(), "index", "--repo", repo)

	require.Zero(t, res.ExitCode, res.Stderr)
	require.Equal(t, "add legacy fleet 110.0.3+up0.16.3\n", res.Stdout)
	index := readIndex(t, repo)
	require.Contains(t, index, "digest: 0eb3e36bfb24dcd9bb1d1bece1531216b59539a8fde17ee80224af0653c92aa3\n", "the digest of the entry")
	require.Contains(t, index, "fleet:110.0.3_up0.16.3@sha256:1111")
	require.FileExists(t, filepath.Join(repo, filepath.FromSlash(legacyArchiveURL)))

	res = harness.Cargueiro(t, t.TempDir(), "index", "--repo", repo)
	require.Zero(t, res.ExitCode, res.Stderr)
	require.Equal(t, "nothing to change\n", res.Stdout, "a second run changes nothing")
}

func TestIndexListsALegacyVersionWithItsArchiveFirst(t *testing.T) {
	entry := strings.Replace(legacyEntry, "urls:\n- ", "urls:\n- "+legacyArchiveURL+"\n- ", 1)
	repo := legacyRepoWith(t, entry, true)

	res := harness.Cargueiro(t, t.TempDir(), "index", "--repo", repo)

	require.Zero(t, res.ExitCode, res.Stderr)
	require.Equal(t, "add legacy fleet 110.0.3+up0.16.3\n", res.Stdout)
	require.Contains(t, readIndex(t, repo), "    urls:\n    - "+legacyArchiveURL+"\n    - oci://stgregistry.suse.com/rancher/catalog/fleet:110.0.3_up0.16.3@sha256:1111")

	t.Run("an entry that lists an archive that is not there is refused", func(t *testing.T) {
		repo := legacyRepoWith(t, entry, false)

		res := harness.Cargueiro(t, t.TempDir(), "index", "--repo", repo)

		require.NotZero(t, res.ExitCode)
		require.Contains(t, res.Stderr, "is a legacy version and has no archive in assets/")
	})
}

func TestAuditLeavesALegacyVersionOut(t *testing.T) {
	repo := legacyOnlyRepo(t, true)
	require.Zero(t, harness.Cargueiro(t, t.TempDir(), "index", "--repo", repo).ExitCode)

	// No registry is given, and the version would not be found in the staging
	// one: nothing is read for a legacy version.
	res := harness.Cargueiro(t, t.TempDir(), "audit", "--repo", repo)

	require.Zero(t, res.ExitCode, res.Stdout+res.Stderr)
	require.NotContains(t, res.Stdout, "valid: false")
	require.Contains(t, res.Stdout, "0 versions")
}

func TestIndexRefusesALegacyVersionThatHasNoArchive(t *testing.T) {
	repo := legacyOnlyRepo(t, false)

	res := harness.Cargueiro(t, t.TempDir(), "index", "--repo", repo)

	require.NotZero(t, res.ExitCode)
	require.Contains(t, res.Stderr, "fleet 110.0.3+up0.16.3 is a legacy version and has no archive in assets/")
	require.NoFileExists(t, filepath.Join(repo, "index.yaml"))
}
