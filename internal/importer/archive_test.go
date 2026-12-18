package importer

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/rancher/cargueiro/internal/index"
)

func TestHasArchive(t *testing.T) {
	ref := index.Ref{Chart: "fleet", Version: "111.0.2+up0.17.1"}

	tests := map[string]struct {
		setup   func(t *testing.T, dir string)
		want    bool
		wantErr string
	}{
		"the archive is there": {
			setup: func(t *testing.T, dir string) {
				writeFile(t, filepath.Join(dir, "assets/fleet/fleet-111.0.2+up0.17.1.tgz"), "archive")
			},
			want: true,
		},
		"there is no assets folder": {
			setup: func(*testing.T, string) {},
		},
		"the chart has no folder in assets": {
			setup: func(t *testing.T, dir string) {
				writeFile(t, filepath.Join(dir, "assets/fleet-crd/fleet-crd-111.0.2+up0.17.1.tgz"), "archive")
			},
		},
		"only another version of the chart is there": {
			setup: func(t *testing.T, dir string) {
				writeFile(t, filepath.Join(dir, "assets/fleet/fleet-111.0.1+up0.17.0.tgz"), "archive")
			},
		},
		"the path of the archive is a folder": {
			setup: func(t *testing.T, dir string) {
				require.NoError(t, os.MkdirAll(filepath.Join(dir, "assets/fleet/fleet-111.0.2+up0.17.1.tgz"), 0o750))
			},
			wantErr: "is not a regular file",
		},
		"the path of the archive is a link": {
			setup: func(t *testing.T, dir string) {
				writeFile(t, filepath.Join(dir, "elsewhere.tgz"), "archive")
				require.NoError(t, os.MkdirAll(filepath.Join(dir, "assets/fleet"), 0o750))
				require.NoError(t, os.Symlink(filepath.Join(dir, "elsewhere.tgz"), filepath.Join(dir, "assets/fleet/fleet-111.0.2+up0.17.1.tgz")))
			},
			wantErr: "is not a regular file",
		},
		"a file is where the folder of the chart should be": {
			setup: func(t *testing.T, dir string) {
				writeFile(t, filepath.Join(dir, "assets/fleet"), "not a folder")
			},
			wantErr: "look for the archive",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			tt.setup(t, dir)

			got, err := hasArchive(dir, ref)

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				require.ErrorContains(t, err, "fleet 111.0.2+up0.17.1")
				require.False(t, got)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}
