package importer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/rancher/cargueiro/internal/index"
)

const realEntryFile = "elemental-110.0.0+up1.9.2.yaml"

// elementalRef is the version of the real entry in testdata.
func elementalRef() index.Ref {
	return index.Ref{Chart: "elemental", Version: "110.0.0+up1.9.2"}
}

// writeRealEntry puts the real legacy entry of production, as it is in testdata, into
// the repository dir, and returns its text.
func writeRealEntry(t *testing.T, repoDir string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("testdata", realEntryFile))
	require.NoError(t, err)
	writeFile(t, filepath.Join(repoDir, "legacy", "elemental", "110.0.0+up1.9.2.yaml"), string(data))
	return string(data)
}

func TestAddArchiveURLChangesNothingButTheURLs(t *testing.T) {
	repoDir := t.TempDir()
	old := writeRealEntry(t, repoDir)
	path := filepath.Join(repoDir, "legacy", "elemental", "110.0.0+up1.9.2.yaml")

	require.NoError(t, addArchiveURL(repoDir, elementalRef()))

	got, err := os.ReadFile(path)
	require.NoError(t, err)
	line := "- assets/elemental/elemental-110.0.0+up1.9.2.tgz\n"
	require.Equal(t, strings.Replace(old, "urls:\n", "urls:\n"+line, 1), string(got), "the path of the archive is the first url, and nothing else is different")
	require.Equal(t, 1, strings.Count(string(got), line))

	t.Run("it is read as a legacy version that lists its archive", func(t *testing.T) {
		legacy, err := index.ReadLegacyVersion(repoDir, elementalRef())

		require.NoError(t, err)
		require.True(t, legacy.HasArchiveURL())
		require.Equal(t, "registry.suse.com", legacy.Registry.Ref.Host)
		require.Equal(t, "sha256:7c0a50e3206cc4254c66e7f3aa6da7f67d934640d9d4666bcb6ce7d34d629df4", legacy.Registry.ManifestDigest)
	})

	t.Run("a second time changes nothing", func(t *testing.T) {
		require.NoError(t, addArchiveURL(repoDir, elementalRef()))

		again, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, string(got), string(again))
	})
}

func TestAddArchiveURLRefusesWhatItDoesNotWriteItself(t *testing.T) {
	tests := []struct {
		name    string
		change  func(string) string
		wantErr string
	}{
		{
			name: "a key out of order",
			change: func(s string) string {
				return strings.Replace(s, "appVersion: 1.9.2\ncreated:", "created:", 1) + "appVersion: 1.9.2\n"
			},
			wantErr: "is not written as an import writes it",
		},
		{
			name:    "a comment",
			change:  func(s string) string { return "# a note\n" + s },
			wantErr: "is not written as an import writes it",
		},
		{
			name: "a line that is wrapped",
			change: func(s string) string {
				return strings.Replace(s, "description: Elemental provides", "description: >-\n  Elemental provides", 1)
			},
			wantErr: "is not written as an import writes it",
		},
		{
			name:    "no new line at the end",
			change:  func(s string) string { return strings.TrimSuffix(s, "\n") },
			wantErr: "is not written as an import writes it",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repoDir := t.TempDir()
			entry := writeRealEntry(t, repoDir)
			path := filepath.Join(repoDir, "legacy", "elemental", "110.0.0+up1.9.2.yaml")
			changed := tt.change(entry)
			writeFile(t, path, changed)

			err := addArchiveURL(repoDir, elementalRef())

			require.ErrorContains(t, err, tt.wantErr)
			got, readErr := os.ReadFile(path)
			require.NoError(t, readErr)
			require.Equal(t, changed, string(got), "the file is as it was")
		})
	}

	t.Run("an entry that cannot be read as a legacy version", func(t *testing.T) {
		repoDir := t.TempDir()
		writeFile(t, filepath.Join(repoDir, "legacy", "elemental", "110.0.0+up1.9.2.yaml"), "x")

		err := addArchiveURL(repoDir, elementalRef())

		require.ErrorContains(t, err, "legacy entry elemental/110.0.0+up1.9.2.yaml")
	})
}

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
