package index

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/rancher/cargueiro/internal/oci"
)

const (
	legacyArchiveDigest  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	legacyManifestDigest = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	legacyPin            = "oci://registry.example.com/rancher/catalog/fleet:111.0.2_up0.17.1@" + legacyManifestDigest
	legacyArchivePath    = "assets/fleet/fleet-111.0.2+up0.17.1.tgz"
)

// legacyEntry returns the text of a legacy entry of fleet 111.0.2+up0.17.1 with the urls
// and the digest given, and the lines in extra added at the end.
func legacyEntry(digest string, urls []string, extra string) string {
	var b strings.Builder
	b.WriteString("apiVersion: v2\ndescription: A test chart\ndigest: " + digest + "\nname: fleet\n")
	if len(urls) > 0 {
		b.WriteString("urls:\n")
		for _, u := range urls {
			b.WriteString("- " + u + "\n")
		}
	}
	b.WriteString("version: 111.0.2+up0.17.1\n" + extra)
	return b.String()
}

func TestReadLegacyVersion(t *testing.T) {
	ref := Ref{Chart: "fleet", Version: "111.0.2+up0.17.1"}
	wantPin := RegistryPin{
		Ref:            oci.ChartRef{Host: "registry.example.com", Repository: "rancher/catalog/fleet", Tag: "111.0.2_up0.17.1"},
		ManifestDigest: legacyManifestDigest,
	}

	tests := map[string]struct {
		content        string
		files          map[string]string // replaces the entry file when set
		wantArchiveURL bool
		wantErr        string
	}{
		"the oci reference only, as the versions were imported": {
			content: legacyEntry(legacyArchiveDigest, []string{legacyPin}, ""),
		},
		"the path of the archive and then the oci reference": {
			content:        legacyEntry(legacyArchiveDigest, []string{legacyArchivePath, legacyPin}, ""),
			wantArchiveURL: true,
		},
		"the first url is the archive of another version": {
			content: legacyEntry(legacyArchiveDigest, []string{"assets/fleet/fleet-111.0.1+up0.17.0.tgz", legacyPin}, ""),
			wantErr: "the first url \"assets/fleet/fleet-111.0.1+up0.17.0.tgz\", but it must be the path of the archive",
		},
		"the oci reference first and the archive second": {
			content: legacyEntry(legacyArchiveDigest, []string{legacyPin, legacyArchivePath}, ""),
			wantErr: "but it must be the path of the archive",
		},
		"two oci references": {
			content: legacyEntry(legacyArchiveDigest, []string{legacyPin, legacyPin}, ""),
			wantErr: "but it must be the path of the archive",
		},
		"three urls": {
			content: legacyEntry(legacyArchiveDigest, []string{legacyArchivePath, legacyPin, legacyPin}, ""),
			wantErr: "has 3 urls",
		},
		"no urls": {
			content: legacyEntry(legacyArchiveDigest, nil, ""),
			wantErr: "has 0 urls",
		},
		"the reference is not oci": {
			content: legacyEntry(legacyArchiveDigest, []string{"https://registry.example.com/fleet-111.0.2.tgz"}, ""),
			wantErr: "is not an oci:// reference",
		},
		"the reference pins no digest": {
			content: legacyEntry(legacyArchiveDigest, []string{"oci://registry.example.com/rancher/catalog/fleet:111.0.2_up0.17.1"}, ""),
			wantErr: "does not pin the manifest by its sha256 digest",
		},
		"the reference pins a digest that is not a sha256": {
			content: legacyEntry(legacyArchiveDigest, []string{"oci://registry.example.com/rancher/catalog/fleet:111.0.2_up0.17.1@sha256:abc"}, ""),
			wantErr: "does not pin the manifest by its sha256 digest",
		},
		"the reference has no tag": {
			content: legacyEntry(legacyArchiveDigest, []string{"oci://registry.example.com/rancher/catalog/fleet@" + legacyManifestDigest}, ""),
			wantErr: "has no tag",
		},
		"the digest of the archive is not a sha256 in hex": {
			content: legacyEntry("sha256:"+legacyArchiveDigest, []string{legacyPin}, ""),
			wantErr: "must be the sha256 of the archive in hex",
		},
		"the entry is withdrawn": {
			content: legacyEntry(legacyArchiveDigest, []string{legacyPin}, "withdrawn: true\n"),
			wantErr: "cannot be withdrawn",
		},
		"a field the entry does not have": {
			content: legacyEntry(legacyArchiveDigest, []string{legacyPin}, "surprise: true\n"),
			wantErr: "unknown field",
		},
		"the file holds another chart": {
			content: strings.Replace(legacyEntry(legacyArchiveDigest, []string{legacyPin}, ""), "name: fleet", "name: fleet-crd", 1),
			wantErr: "is of chart \"fleet-crd\"",
		},
		"there is no file": {
			files:   map[string]string{},
			wantErr: "read entry",
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			files := tt.files
			if files == nil {
				files = map[string]string{"legacy/fleet/111.0.2+up0.17.1.yaml": tt.content}
			}
			writeFiles(t, dir, files)

			got, err := ReadLegacyVersion(dir, ref)

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				require.Nil(t, got)
				return
			}
			require.NoError(t, err)
			require.Equal(t, ref, got.Ref)
			require.Equal(t, wantPin, got.Registry)
			require.Equal(t, legacyArchivePath, got.ArchivePath())
			require.Equal(t, tt.wantArchiveURL, got.HasArchiveURL())
			require.Equal(t, legacyArchiveDigest, got.Entry.Digest)
		})
	}
}
