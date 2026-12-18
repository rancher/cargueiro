package importer

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	chart "helm.sh/helm/v4/pkg/chart/v2"
	repo "helm.sh/helm/v4/pkg/repo/v1"
)

// writeSource makes a checkout of the old system with the versions of each chart:
// an archive for each, and an index that has the sha256 of the archive.
func writeSource(t *testing.T, versions map[string][]string) string {
	t.Helper()

	return writeSourceWithIcons(t, versions, nil)
}

// writeSourceWithIcons is writeSource with the icon of each chart.
func writeSourceWithIcons(t *testing.T, versions map[string][]string, icons map[string]string) string {
	t.Helper()

	dir := t.TempDir()
	idx := &repo.IndexFile{APIVersion: "v1", Entries: map[string]repo.ChartVersions{}}
	for name, vs := range versions {
		for _, v := range vs {
			rel := "assets/" + name + "/" + name + "-" + v + ".tgz"
			data := []byte("archive of " + name + " " + v)
			writeFile(t, filepath.Join(dir, rel), string(data))
			sum := sha256.Sum256(data)
			idx.Entries[name] = append(idx.Entries[name], &repo.ChartVersion{
				Metadata: &chart.Metadata{Name: name, Version: v, Icon: icons[name]},
				URLs:     []string{rel},
				Digest:   hex.EncodeToString(sum[:]),
			})
		}
	}
	require.NoError(t, idx.WriteFile(filepath.Join(dir, "index.yaml"), 0o600))
	return dir
}

// writeLegacyEntry writes the legacy entry of a version into the repository dir, as the
// import wrote it: with the url of the registry, and with the path of the archive
// first when archiveURL is set. archive says whether the archive is in assets/ too.
func writeLegacyEntry(t *testing.T, repoDir, name, version string, archiveURL, archive bool) {
	t.Helper()

	urls := "\nurls:\n"
	if archiveURL {
		urls += "- assets/" + name + "/" + name + "-" + version + ".tgz\n"
	}
	urls += "- oci://stgregistry.suse.com/rancher/catalog/" + name + ":" + strings.ReplaceAll(version, "+", "_") +
		"@sha256:1111111111111111111111111111111111111111111111111111111111111111\n"
	entry := "apiVersion: v2\ndigest: " + strings.Repeat("a", 64) + "\nname: " + name + urls + "version: " + version + "\n"
	writeFile(t, filepath.Join(repoDir, "legacy", name, version+".yaml"), entry)
	if archive {
		writeFile(t, filepath.Join(repoDir, "assets", name, name+"-"+version+".tgz"), "archive")
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()

	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

// itemNames returns "chart version" for each item of the plan, in order.
func itemNames(plan Plan) []string {
	out := make([]string, 0, len(plan.Import))
	for _, item := range plan.Import {
		out = append(out, item.Chart+" "+item.Entry.Version)
	}
	return out
}

func TestMakePlan(t *testing.T) {
	source := writeSource(t, map[string][]string{
		"fleet":     {"110.0.3+up0.16.3", "110.0.4+up0.16.4"},
		"fleet-crd": {"110.0.3+up0.16.3"},
	})
	repoDir := t.TempDir()
	cfg := loadRules(t)

	plan, err := MakePlan(cfg, Options{Source: source, Repo: repoDir}, "fleet", "2.15")

	require.NoError(t, err)
	require.Equal(t, []string{"fleet 110.0.4+up0.16.4", "fleet 110.0.3+up0.16.3", "fleet-crd 110.0.3+up0.16.3"}, itemNames(plan))
	require.Equal(t, "stgregistry.suse.com/rancher/catalog/fleet:110.0.3_up0.16.3", plan.Import[1].Reference, "the staging registry of the edition, with the tag as the registry stores it")
	require.Equal(t, filepath.Join(source, "assets", "fleet", "fleet-110.0.3+up0.16.3.tgz"), plan.Import[1].Archive)
	require.Equal(t, "import fleet 110.0.4+up0.16.4\nimport fleet 110.0.3+up0.16.3\nimport fleet-crd 110.0.3+up0.16.3\n", plan.Report())

	t.Run("the registry given replaces the staging one", func(t *testing.T) {
		plan, err := MakePlan(cfg, Options{Source: source, Repo: repoDir, Registry: "127.0.0.1:5052/e2e"}, "fleet", "2.15")

		require.NoError(t, err)
		require.Equal(t, "127.0.0.1:5052/e2e/fleet-crd:110.0.3_up0.16.3", plan.Import[2].Reference)
	})

	t.Run("a version that is in legacy/ already is left alone", func(t *testing.T) {
		writeLegacyEntry(t, repoDir, "fleet", "110.0.3+up0.16.3", true, true)
		writeLegacyEntry(t, repoDir, "fleet-crd", "110.0.3+up0.16.3", true, true)

		plan, err := MakePlan(cfg, Options{Source: source, Repo: repoDir}, "fleet", "2.15")

		require.NoError(t, err)
		require.Equal(t, []string{"fleet 110.0.4+up0.16.4"}, itemNames(plan))
		require.Empty(t, plan.Archive)
	})

	t.Run("and when everything is there, there is nothing to import", func(t *testing.T) {
		writeLegacyEntry(t, repoDir, "fleet", "110.0.4+up0.16.4", true, true)

		plan, err := MakePlan(cfg, Options{Source: source, Repo: repoDir}, "fleet", "2.15")

		require.NoError(t, err)
		require.Empty(t, plan.Import)
		require.Empty(t, plan.Archive)
		require.Equal(t, "nothing to import\n", plan.Report())
	})
}

func TestMakePlanOfVersionsThatAreNotComplete(t *testing.T) {
	const (
		one = "110.0.3+up0.16.3"
		two = "110.0.4+up0.16.4"
	)
	source := writeSource(t, map[string][]string{"fleet": {one, two}, "fleet-crd": {one}})
	cfg := loadRules(t)

	tests := []struct {
		name        string
		prepare     func(t *testing.T, repoDir string)
		wantImport  []string
		wantArchive []string
		wantReport  string
	}{
		{
			name: "an imported version with no archive and no url for it",
			prepare: func(t *testing.T, repoDir string) {
				writeLegacyEntry(t, repoDir, "fleet", one, false, false)
				writeLegacyEntry(t, repoDir, "fleet", two, true, true)
				writeLegacyEntry(t, repoDir, "fleet-crd", one, true, true)
			},
			wantArchive: []string{"fleet " + one},
			wantReport:  "archive fleet " + one + "\n",
		},
		{
			name: "an archive that is there while the entry does not list it, as a run cut off leaves it",
			prepare: func(t *testing.T, repoDir string) {
				writeLegacyEntry(t, repoDir, "fleet", one, false, true)
				writeLegacyEntry(t, repoDir, "fleet", two, true, true)
				writeLegacyEntry(t, repoDir, "fleet-crd", one, true, true)
			},
			wantArchive: []string{"fleet " + one},
			wantReport:  "archive fleet " + one + "\n",
		},
		{
			name: "an entry that lists its archive while it is not there",
			prepare: func(t *testing.T, repoDir string) {
				writeLegacyEntry(t, repoDir, "fleet", one, true, false)
				writeLegacyEntry(t, repoDir, "fleet", two, true, true)
				writeLegacyEntry(t, repoDir, "fleet-crd", one, true, true)
			},
			wantArchive: []string{"fleet " + one},
			wantReport:  "archive fleet " + one + "\n",
		},
		{
			name: "versions to import and versions to complete, in the order of the family",
			prepare: func(t *testing.T, repoDir string) {
				writeLegacyEntry(t, repoDir, "fleet", one, false, false)
				writeLegacyEntry(t, repoDir, "fleet-crd", one, false, false)
			},
			wantImport:  []string{"fleet " + two},
			wantArchive: []string{"fleet " + one, "fleet-crd " + one},
			wantReport:  "import fleet " + two + "\narchive fleet " + one + "\narchive fleet-crd " + one + "\n",
		},
		{
			name: "everything complete",
			prepare: func(t *testing.T, repoDir string) {
				writeLegacyEntry(t, repoDir, "fleet", one, true, true)
				writeLegacyEntry(t, repoDir, "fleet", two, true, true)
				writeLegacyEntry(t, repoDir, "fleet-crd", one, true, true)
			},
			wantReport: "nothing to import\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repoDir := t.TempDir()
			tt.prepare(t, repoDir)

			plan, err := MakePlan(cfg, Options{Source: source, Repo: repoDir}, "fleet", "2.15")

			require.NoError(t, err)
			require.Len(t, plan.Import, len(tt.wantImport))
			if len(tt.wantImport) > 0 {
				require.Equal(t, tt.wantImport, itemNames(plan))
			}
			var names []string
			for _, item := range plan.Archive {
				names = append(names, item.Chart+" "+item.Entry.Version)
				require.Equal(t, filepath.Join(source, "assets", item.Chart, item.Chart+"-"+item.Entry.Version+".tgz"), item.Archive, "from the source")
			}
			require.Equal(t, tt.wantArchive, names)
			require.Equal(t, tt.wantReport, plan.Report())
			for _, name := range []string{"fleet", "fleet-crd"} {
				require.NoFileExists(t, filepath.Join(repoDir, "assets", "logos", name), "no logo is planned for them")
			}
		})
	}

	t.Run("an archive in the source that is not the one of its index is named", func(t *testing.T) {
		repoDir := t.TempDir()
		writeLegacyEntry(t, repoDir, "fleet", one, false, false)
		writeLegacyEntry(t, repoDir, "fleet", two, true, true)
		writeLegacyEntry(t, repoDir, "fleet-crd", one, true, true)
		writeFile(t, filepath.Join(source, "assets", "fleet", "fleet-"+one+".tgz"), "changed")

		_, err := MakePlan(cfg, Options{Source: source, Repo: repoDir}, "fleet", "2.15")

		require.ErrorContains(t, err, "fleet "+one+": the archive")
		require.ErrorContains(t, err, "but the index of the source says")
	})

	t.Run("an entry in legacy/ that is not valid is named", func(t *testing.T) {
		repoDir := t.TempDir()
		writeLegacyEntry(t, repoDir, "fleet", one, true, true)
		writeLegacyEntry(t, repoDir, "fleet", two, true, true)
		writeFile(t, filepath.Join(repoDir, "legacy", "fleet-crd", one+".yaml"), "x")

		_, err := MakePlan(cfg, Options{Source: writeSource(t, map[string][]string{"fleet": {one, two}, "fleet-crd": {one}}), Repo: repoDir}, "fleet", "2.15")

		require.ErrorContains(t, err, "legacy entry fleet-crd/"+one+".yaml")
	})

	t.Run("a path where the archive is that is not a file is named", func(t *testing.T) {
		repoDir := t.TempDir()
		writeLegacyEntry(t, repoDir, "fleet", one, true, false)
		require.NoError(t, os.MkdirAll(filepath.Join(repoDir, "assets", "fleet", "fleet-"+one+".tgz"), 0o750))

		_, err := MakePlan(cfg, Options{Source: source, Repo: repoDir}, "fleet", "2.15")

		require.ErrorContains(t, err, "is not a regular file")
	})
}

func TestMakePlanFails(t *testing.T) {
	const version = "110.0.3+up0.16.3"
	good := func(t *testing.T) string { return writeSource(t, map[string][]string{"fleet": {version}}) }
	tests := []struct {
		name    string
		source  func(t *testing.T) string
		prepare func(t *testing.T, source, repoDir string)
		wantErr string
	}{
		{
			name:    "a source with no index",
			source:  func(t *testing.T) string { return t.TempDir() },
			wantErr: "source: there is no index.yaml in ",
		},
		{
			name:   "an archive that is missing",
			source: good,
			prepare: func(t *testing.T, source, _ string) {
				require.NoError(t, os.Remove(filepath.Join(source, "assets", "fleet", "fleet-"+version+".tgz")))
			},
			wantErr: "fleet " + version + ": read the archive",
		},
		{
			name:   "an archive that is not the one of the index",
			source: good,
			prepare: func(t *testing.T, source, _ string) {
				writeFile(t, filepath.Join(source, "assets", "fleet", "fleet-"+version+".tgz"), "another archive")
			},
			wantErr: "but the index of the source says",
		},
		{
			name:   "a version that is an entry of the new system already",
			source: good,
			prepare: func(t *testing.T, _, repoDir string) {
				writeFile(t, filepath.Join(repoDir, "entries", "fleet", version+".yaml"), "x")
			},
			wantErr: "fleet " + version + " is an entry of the new system already: entries/fleet/" + version + ".yaml",
		},
		{
			name: "a url that leaves assets/",
			source: func(t *testing.T) string {
				source := good(t)
				idx, err := os.ReadFile(filepath.Join(source, "index.yaml"))
				require.NoError(t, err)
				changed := []byte(strings.Replace(string(idx), "assets/fleet/fleet-"+version+".tgz", "../outside.tgz", 1))
				writeFile(t, filepath.Join(source, "index.yaml"), string(changed))
				return source
			},
			wantErr: `the url "../outside.tgz" is not a path inside assets/`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := tt.source(t)
			repoDir := t.TempDir()
			if tt.prepare != nil {
				tt.prepare(t, source, repoDir)
			}

			plan, err := MakePlan(loadRules(t), Options{Source: source, Repo: repoDir}, "fleet", "2.15")

			require.ErrorContains(t, err, tt.wantErr)
			require.Empty(t, plan.Import)
		})
	}
}

func TestMakePlanNamesEveryVersionAtFault(t *testing.T) {
	source := writeSource(t, map[string][]string{"fleet": {"110.0.3+up0.16.3", "110.0.4+up0.16.4", "110.0.5+up0.16.5"}})
	writeFile(t, filepath.Join(source, "assets", "fleet", "fleet-110.0.3+up0.16.3.tgz"), "changed")
	writeFile(t, filepath.Join(source, "assets", "fleet", "fleet-110.0.5+up0.16.5.tgz"), "changed too")

	_, err := MakePlan(loadRules(t), Options{Source: source, Repo: t.TempDir()}, "fleet", "2.15")

	require.ErrorContains(t, err, "fleet 110.0.3+up0.16.3: the archive")
	require.ErrorContains(t, err, "fleet 110.0.5+up0.16.5: the archive")
	require.NotContains(t, err.Error(), "fleet 110.0.4+up0.16.4")
}

func TestMakePlanLogos(t *testing.T) {
	source := writeSourceWithIcons(t,
		map[string][]string{
			"fleet":       {"110.0.3+up0.16.3", "110.0.4+up0.16.4"},
			"fleet-agent": {"110.0.3+up0.16.3"},
			"fleet-crd":   {"110.0.3+up0.16.3"},
		},
		map[string]string{
			"fleet":       "file://assets/logos/fleet.svg",
			"fleet-agent": "https://charts.rancher.io/assets/logos/fleet-agent.png",
			"fleet-crd":   "https://avatars2.githubusercontent.com/u/1?s=200&v=4",
		})
	writeFile(t, filepath.Join(source, "assets", "logos", "fleet.svg"), "the logo")
	repoDir := t.TempDir()
	cfg := loadRules(t)

	t.Run("a logo is copied once, a missing one is named, and another address is left alone", func(t *testing.T) {
		plan, err := MakePlan(cfg, Options{Source: source, Repo: repoDir}, "fleet", "2.15")

		require.NoError(t, err)
		require.Equal(t, []Logo{{Name: "fleet.svg", From: filepath.Join(source, "assets", "logos", "fleet.svg")}}, plan.Logos)
		require.Equal(t, []string{"fleet-agent.png"}, plan.MissingLogos)
		require.Contains(t, plan.Report(), "copy logo fleet.svg\nmissing logo fleet-agent.png\n")
	})

	t.Run("a logo the repository has is never replaced", func(t *testing.T) {
		writeFile(t, filepath.Join(repoDir, "assets", "logos", "fleet.svg"), "another logo")

		plan, err := MakePlan(cfg, Options{Source: source, Repo: repoDir}, "fleet", "2.15")

		require.NoError(t, err)
		require.Empty(t, plan.Logos)
		require.Equal(t, []string{"fleet-agent.png"}, plan.MissingLogos)
	})
}

func TestLogoName(t *testing.T) {
	tests := map[string]struct {
		icon string
		want string
		ok   bool
	}{
		"a local logo":           {icon: "file://assets/logos/fleet.svg", want: "fleet.svg", ok: true},
		"a logo that was served": {icon: "https://charts.rancher.io/assets/logos/fleet.svg", want: "fleet.svg", ok: true},
		"another address":        {icon: "https://avatars2.githubusercontent.com/u/1", ok: false},
		"no icon":                {icon: "", ok: false},
		"a folder":               {icon: "file://assets/logos/a/b.svg", ok: false},
		"a parent":               {icon: "file://assets/logos/..", ok: false},
		"no name":                {icon: "file://assets/logos/", ok: false},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, ok := logoName(tt.icon)

			require.Equal(t, tt.ok, ok)
			require.Equal(t, tt.want, got)
		})
	}
}
