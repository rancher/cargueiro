package index

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCopyArchive(t *testing.T) {
	ref := Ref{Chart: "fleet", Version: "111.0.2+up0.17.1"}
	target := func(dir string) string { return filepath.Join(dir, "assets", "fleet", "fleet-111.0.2+up0.17.1.tgz") }

	t.Run("the archive is copied as it is, with the folders it needs", func(t *testing.T) {
		from, repoDir := t.TempDir(), t.TempDir()
		src := filepath.Join(from, "source.tgz")
		require.NoError(t, os.WriteFile(src, []byte("archive"), 0o600))

		require.NoError(t, CopyArchive(src, repoDir, ref))

		got, err := os.ReadFile(target(repoDir))
		require.NoError(t, err)
		require.Equal(t, "archive", string(got))
	})

	t.Run("an archive that is there is not replaced and not compared", func(t *testing.T) {
		from, repoDir := t.TempDir(), t.TempDir()
		src := filepath.Join(from, "source.tgz")
		require.NoError(t, os.WriteFile(src, []byte("archive"), 0o600))
		writeFiles(t, repoDir, map[string]string{"assets/fleet/fleet-111.0.2+up0.17.1.tgz": "left by a run that was cut off"})

		require.NoError(t, CopyArchive(src, repoDir, ref))

		got, err := os.ReadFile(target(repoDir))
		require.NoError(t, err)
		require.Equal(t, "left by a run that was cut off", string(got))
	})

	t.Run("a source that is not there is named", func(t *testing.T) {
		repoDir := t.TempDir()

		err := CopyArchive(filepath.Join(t.TempDir(), "gone.tgz"), repoDir, ref)

		require.ErrorContains(t, err, "fleet 111.0.2+up0.17.1: read the archive")
		require.NoFileExists(t, target(repoDir))
	})

	t.Run("something that is not a file where the archive goes stops it", func(t *testing.T) {
		from, repoDir := t.TempDir(), t.TempDir()
		src := filepath.Join(from, "source.tgz")
		require.NoError(t, os.WriteFile(src, []byte("archive"), 0o600))
		require.NoError(t, os.MkdirAll(target(repoDir), 0o750))

		err := CopyArchive(src, repoDir, ref)

		require.ErrorContains(t, err, "is not a regular file")
	})
}
