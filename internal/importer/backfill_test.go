package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/rancher/cargueiro/internal/index"
)

func TestRunBackfillsWhatWasImportedBefore(t *testing.T) {
	source := realSource(t,
		map[string][]string{"fleet": {"110.0.3+up0.16.3", "110.0.4+up0.16.4"}, "fleet-crd": {"110.0.3+up0.16.3"}},
		map[string]string{"fleet": "file://assets/logos/fleet.svg"},
		"fleet.svg")
	reg := newFakeRegistry()

	// What a fresh import writes, which is what the backfill must end up with.
	fresh := importRepo(t)
	_, err := runImport(t, source, fresh, reg)
	require.NoError(t, err)

	// A repository imported before archives came back: the entries list the registry
	// only, and there is no archive.
	repoDir := importRepo(t)
	require.NoError(t, os.CopyFS(repoDir, os.DirFS(fresh)))
	require.NoError(t, os.RemoveAll(filepath.Join(repoDir, "assets", "fleet")))
	require.NoError(t, os.RemoveAll(filepath.Join(repoDir, "assets", "fleet-crd")))
	for _, ref := range []index.Ref{
		{Chart: "fleet", Version: "110.0.4+up0.16.4"},
		{Chart: "fleet", Version: "110.0.3+up0.16.3"},
		{Chart: "fleet-crd", Version: "110.0.3+up0.16.3"},
	} {
		path := filepath.Join(repoDir, "legacy", ref.Chart, ref.Version+".yaml")
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(path, []byte(strings.Replace(string(data), "- "+index.ArchiveName(ref)+"\n", "", 1)), 0o600))
	}
	reg.pushes, reg.inspects = nil, nil

	report, err := runImport(t, source, repoDir, reg)

	require.NoError(t, err)
	require.Equal(t, "archived fleet 110.0.4+up0.16.4\narchived fleet 110.0.3+up0.16.3\narchived fleet-crd 110.0.3+up0.16.3\n", report)
	require.Empty(t, reg.pushes, "nothing is pushed")
	require.Empty(t, reg.inspects, "and the registry is not read")
	requireSameFiles(t, fresh, repoDir)

	t.Run("a second run has nothing to do", func(t *testing.T) {
		report, err := runImport(t, source, repoDir, reg)

		require.NoError(t, err)
		require.Equal(t, "nothing to import\n", report)
	})
}

func TestRunBackfillsAnArchiveThatIsThereAlready(t *testing.T) {
	source := realSource(t, map[string][]string{"fleet": {"110.0.3+up0.16.3"}}, nil)
	reg := newFakeRegistry()
	fresh := importRepo(t)
	_, err := runImport(t, source, fresh, reg)
	require.NoError(t, err)

	// A run that was cut off after the archive was copied and before the entry was changed.
	repoDir := importRepo(t)
	require.NoError(t, os.CopyFS(repoDir, os.DirFS(fresh)))
	ref := index.Ref{Chart: "fleet", Version: "110.0.3+up0.16.3"}
	path := filepath.Join(repoDir, "legacy", "fleet", ref.Version+".yaml")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte(strings.Replace(string(data), "- "+index.ArchiveName(ref)+"\n", "", 1)), 0o600))

	report, err := runImport(t, source, repoDir, reg)

	require.NoError(t, err)
	require.Equal(t, "archived fleet 110.0.3+up0.16.3\n", report)
	requireSameFiles(t, fresh, repoDir)
}

func TestRunBackfillsAnEntryThatListsAnArchiveThatIsGone(t *testing.T) {
	source := realSource(t, map[string][]string{"fleet": {"110.0.3+up0.16.3"}}, nil)
	reg := newFakeRegistry()
	fresh := importRepo(t)
	_, err := runImport(t, source, fresh, reg)
	require.NoError(t, err)
	repoDir := importRepo(t)
	require.NoError(t, os.CopyFS(repoDir, os.DirFS(fresh)))
	require.NoError(t, os.RemoveAll(filepath.Join(repoDir, "assets", "fleet")))

	report, err := runImport(t, source, repoDir, reg)

	require.NoError(t, err)
	require.Equal(t, "archived fleet 110.0.3+up0.16.3\n", report)
	requireSameFiles(t, fresh, repoDir)
}

func TestRunBackfillStopsBeforeTheEntryWhenTheArchiveCannotBeCopied(t *testing.T) {
	source := realSource(t, map[string][]string{"fleet": {"110.0.3+up0.16.3"}}, nil)
	reg := newFakeRegistry()
	fresh := importRepo(t)
	_, err := runImport(t, source, fresh, reg)
	require.NoError(t, err)
	repoDir := importRepo(t)
	require.NoError(t, os.CopyFS(repoDir, os.DirFS(fresh)))
	ref := index.Ref{Chart: "fleet", Version: "110.0.3+up0.16.3"}
	archive := filepath.Join(repoDir, filepath.FromSlash(index.ArchiveName(ref)))
	require.NoError(t, os.Remove(archive))
	require.NoError(t, os.MkdirAll(archive, 0o750))
	path := filepath.Join(repoDir, "legacy", "fleet", ref.Version+".yaml")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	old := strings.Replace(string(data), "- "+index.ArchiveName(ref)+"\n", "", 1)
	require.NoError(t, os.WriteFile(path, []byte(old), 0o600))

	_, err = runImport(t, source, repoDir, reg)

	require.ErrorContains(t, err, "is not a regular file")
	got, readErr := os.ReadFile(path)
	require.NoError(t, readErr)
	require.Equal(t, old, string(got), "the entry is as it was")
}

// requireSameFiles fails unless the folders a and b have the same files with the same
// content.
func requireSameFiles(t *testing.T, a, b string) {
	t.Helper()

	files := func(dir string) map[string]string {
		out := map[string]string{}
		require.NoError(t, filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			require.NoError(t, err)
			if d.IsDir() {
				return nil
			}
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			rel, err := filepath.Rel(dir, path)
			require.NoError(t, err)
			out[rel] = string(data)
			return nil
		}))
		return out
	}
	require.Equal(t, files(a), files(b))
}
