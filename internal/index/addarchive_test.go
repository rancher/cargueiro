package index

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const realEntryFile = "elemental-110.0.0+up1.9.2.yaml"

// elementalRef is the version of the real entry in testdata.
func elementalRef() Ref {
	return Ref{Chart: "elemental", Version: "110.0.0+up1.9.2"}
}

// writeRealEntry puts the real legacy entry of production, as it is in testdata, into
// the repository dir, and returns its text.
func writeRealEntry(t *testing.T, repoDir string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("testdata", realEntryFile))
	require.NoError(t, err)
	writeFiles(t, repoDir, map[string]string{"legacy/elemental/110.0.0+up1.9.2.yaml": string(data)})
	return string(data)
}

func TestAddArchiveURLChangesNothingButTheURLs(t *testing.T) {
	repoDir := t.TempDir()
	old := writeRealEntry(t, repoDir)
	path := filepath.Join(repoDir, "legacy", "elemental", "110.0.0+up1.9.2.yaml")

	require.NoError(t, AddArchiveURL(repoDir, elementalRef()))

	got, err := os.ReadFile(path)
	require.NoError(t, err)
	line := "- assets/elemental/elemental-110.0.0+up1.9.2.tgz\n"
	require.Equal(t, strings.Replace(old, "urls:\n", "urls:\n"+line, 1), string(got), "the path of the archive is the first url, and nothing else is different")
	require.Equal(t, 1, strings.Count(string(got), line))

	t.Run("it is read as a legacy version that lists its archive", func(t *testing.T) {
		legacy, err := ReadLegacyVersion(repoDir, elementalRef())

		require.NoError(t, err)
		require.True(t, legacy.HasArchiveURL())
		require.Equal(t, "registry.suse.com", legacy.Registry.Ref.Host)
		require.Equal(t, "sha256:7c0a50e3206cc4254c66e7f3aa6da7f67d934640d9d4666bcb6ce7d34d629df4", legacy.Registry.ManifestDigest)
	})

	t.Run("a second time changes nothing", func(t *testing.T) {
		require.NoError(t, AddArchiveURL(repoDir, elementalRef()))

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
			require.NoError(t, os.WriteFile(path, []byte(changed), 0o600))

			err := AddArchiveURL(repoDir, elementalRef())

			require.ErrorContains(t, err, tt.wantErr)
			got, readErr := os.ReadFile(path)
			require.NoError(t, readErr)
			require.Equal(t, changed, string(got), "the file is as it was")
		})
	}

	t.Run("an entry that cannot be read as a legacy version", func(t *testing.T) {
		repoDir := t.TempDir()
		writeFiles(t, repoDir, map[string]string{"legacy/elemental/110.0.0+up1.9.2.yaml": "x"})

		err := AddArchiveURL(repoDir, elementalRef())

		require.ErrorContains(t, err, "legacy entry elemental/110.0.0+up1.9.2.yaml")
	})
}
