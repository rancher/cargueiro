package audit

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/rancher/cargueiro/internal/oci"
)

const (
	manifestA = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	manifestB = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	archiveC  = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	archiveD  = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
)

// fleetVersion is a version of the fleet chart in an index.yaml: a manifest
// digest pinned by its url, and the digest of its archive.
func fleetVersion(version, pinned, archive string) string {
	tag := strings.ReplaceAll(version, "+", "_")
	return "  - apiVersion: v2\n    name: fleet\n    version: " + version +
		"\n    digest: " + archive +
		"\n    urls:\n    - oci://stgregistry.suse.com/rancher/catalog/fleet:" + tag + "@" + pinned + "\n"
}

// fleetLegacyVersion is a legacy version of the fleet chart in an index.yaml: the
// path of its archive first, and then what fleetVersion has.
func fleetLegacyVersion(version, pinned, archive string) string {
	tag := strings.ReplaceAll(version, "+", "_")
	return "  - apiVersion: v2\n    name: fleet\n    version: " + version +
		"\n    digest: " + archive +
		"\n    urls:\n    - assets/fleet/fleet-" + version +
		".tgz\n    - oci://stgregistry.suse.com/rancher/catalog/fleet:" + tag + "@" + pinned + "\n"
}

// fleetIndex is an index.yaml with the versions of the fleet chart given.
func fleetIndex(versions ...string) string {
	return "apiVersion: v1\nentries:\n  fleet:\n" + strings.Join(versions, "")
}

// registryStub is a registry that answers from memory, and records what it was asked.
type registryStub struct {
	mu       sync.Mutex
	tags     map[string]oci.ManifestInfo
	requests []string
	active   int
	peak     int
	delay    time.Duration
	// failWith is what every other read gets, when set.
	failWith error
}

// fetch is the FetchFunc of the stub, which keys its tags by "repository:tag".
func (r *registryStub) fetch(_ context.Context, ref oci.ChartRef, _ oci.FetchOptions) (oci.ManifestInfo, error) {
	r.mu.Lock()
	r.requests = append(r.requests, ref.Host+"/"+ref.Repository+":"+ref.Tag)
	r.active++
	r.peak = max(r.peak, r.active)
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.active--
		r.mu.Unlock()
	}()

	time.Sleep(r.delay)
	if r.failWith != nil {
		return oci.ManifestInfo{}, r.failWith
	}
	info, found := r.tags[ref.Host+"/"+ref.Repository+":"+ref.Tag]
	if !found {
		return oci.ManifestInfo{}, fmt.Errorf("%s was not found in the registry: %w", ref, oci.ErrNotFound)
	}
	return info, nil
}

func TestRunAsksTheRegistryOnceForEachVersion(t *testing.T) {
	var versions []string
	stub := &registryStub{tags: map[string]oci.ManifestInfo{}, delay: 5 * time.Millisecond}
	for i := range 30 {
		v := fmt.Sprintf("111.0.%d+up0.17.%d", i, i)
		versions = append(versions, fleetVersion(v, manifestA, archiveC))
		stub.tags[fmt.Sprintf("stgregistry.suse.com/rancher/catalog/fleet:111.0.%d_up0.17.%d", i, i)] = oci.ManifestInfo{ManifestDigest: manifestA, ChartDigest: "sha256:" + archiveC}
	}

	report := run(t, Options{Dir: writeIndex(t, fleetIndex(versions...)), Fetch: stub.fetch})

	require.True(t, report.Valid(), report)
	require.Len(t, stub.requests, 30, "the two checks share one read of each version")
	require.LessOrEqual(t, stub.peak, maxRequests)
	require.Greater(t, stub.peak, 1, "versions are read in parallel")
}

func TestRunReadsWhereTheRulesSayAndNotWhereTheUrlSays(t *testing.T) {
	stub := &registryStub{tags: map[string]oci.ManifestInfo{}}
	text := "apiVersion: v1\nentries:\n  fleet:\n  - apiVersion: v2\n    name: fleet\n    version: 111.0.3+up0.17.3\n    digest: " + archiveC +
		"\n    urls:\n    - oci://evil.example.com/fleet:111.0.3_up0.17.3@" + manifestA + "\n"

	run(t, Options{Dir: writeIndex(t, text), Fetch: stub.fetch})

	require.Equal(t, []string{"stgregistry.suse.com/rancher/catalog/fleet:111.0.3_up0.17.3"}, stub.requests)
}

func TestRunReadsTheRegistryGiven(t *testing.T) {
	stub := &registryStub{tags: map[string]oci.ManifestInfo{}}
	dir := writeIndex(t, fleetIndex(fleetVersion("111.0.3+up0.17.3", manifestA, archiveC)))

	run(t, Options{Dir: dir, Registry: "127.0.0.1:5052/e2e", Fetch: stub.fetch})

	require.Equal(t, []string{"127.0.0.1:5052/e2e/fleet:111.0.3_up0.17.3"}, stub.requests)
}

func TestRunGivesTheCredentialsOfTheRegistry(t *testing.T) {
	var host string
	creds := func(h string) (string, string, error) {
		host = h
		return "user", "secret", nil
	}
	var got oci.FetchOptions
	fetch := func(_ context.Context, _ oci.ChartRef, opts oci.FetchOptions) (oci.ManifestInfo, error) {
		got = opts
		return oci.ManifestInfo{}, nil
	}
	dir := writeIndex(t, fleetIndex(fleetVersion("111.0.3+up0.17.3", manifestA, archiveC)))

	run(t, Options{Dir: dir, PlainHTTP: true, Credentials: creds, Fetch: fetch})

	require.Equal(t, "stgregistry.suse.com", host)
	require.Equal(t, oci.FetchOptions{Username: "user", Password: "secret", PlainHTTP: true}, got)
}

func TestRunLeavesTheLegacyVersionsOut(t *testing.T) {
	const legacyVersion = "110.0.3+up0.16.3"
	stub := &registryStub{tags: map[string]oci.ManifestInfo{
		"stgregistry.suse.com/rancher/catalog/fleet:111.0.3_up0.17.3": {ManifestDigest: manifestA, ChartDigest: "sha256:" + archiveC},
	}}
	text := fleetIndex(
		fleetVersion("111.0.3+up0.17.3", manifestA, archiveC),
		// A legacy version, with a url that is not the staging registry, a digest that
		// is not in the registry and a chart that is not even in the rules.
		strings.Replace(fleetVersion(legacyVersion, manifestB, archiveD), "stgregistry.suse.com/rancher/catalog", "registry.example.com/elsewhere", 1),
	) + "  old-chart:\n  - apiVersion: v2\n    name: old-chart\n    version: 1.0.0\n    digest: " + archiveD + "\n    urls:\n    - oci://registry.example.com/old-chart:1.0.0@" + manifestB + "\n"
	dir := writeIndex(t, text)
	writeLegacy(t, dir, "fleet/"+legacyVersion+".yaml", "old-chart/1.0.0.yaml")

	report := run(t, Options{Dir: dir, Fetch: stub.fetch})

	require.True(t, report.Valid(), report)
	require.Equal(t, []string{"stgregistry.suse.com/rancher/catalog/fleet:111.0.3_up0.17.3"}, stub.requests, "only the new version is read from the registry")
	require.Contains(t, report[0].Description, "1 versions", "and only it is counted")
}

func TestRunFailsWhenLegacyHasSomethingThatIsNotAnEntry(t *testing.T) {
	dir := writeIndex(t, fleetIndex(fleetVersion("111.0.3+up0.17.3", manifestA, archiveC)))
	writeLegacy(t, dir, "fleet/notes.txt")

	report := run(t, Options{Dir: dir})

	require.False(t, report.Valid())
	require.Contains(t, report[0].Error, "legacy/fleet/notes.txt is not an entry")
}

// writeLegacy creates the files of legacy/ that are given, relative to it.
func writeLegacy(t *testing.T, dir string, files ...string) {
	t.Helper()

	for _, file := range files {
		path := filepath.Join(dir, "legacy", file)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte("x"), 0o600))
	}
}

func TestRunAuditsTheLegacyVersionsWhenAskedTo(t *testing.T) {
	const legacyVersion = "110.0.3+up0.16.3"
	stub := &registryStub{tags: map[string]oci.ManifestInfo{
		"stgregistry.suse.com/rancher/catalog/fleet:111.0.3_up0.17.3": {ManifestDigest: manifestA, ChartDigest: "sha256:" + archiveC},
		"stgregistry.suse.com/rancher/catalog/fleet:110.0.3_up0.16.3": {ManifestDigest: manifestA, ChartDigest: "sha256:" + archiveC},
	}}
	dir := writeIndex(t, fleetIndex(
		fleetVersion("111.0.3+up0.17.3", manifestA, archiveC),
		// A legacy version whose tag holds another manifest than its url pins.
		fleetLegacyVersion(legacyVersion, manifestB, archiveC),
	))
	writeLegacy(t, dir, "fleet/"+legacyVersion+".yaml")

	report := run(t, Options{Dir: dir, Fetch: stub.fetch, Legacy: true})

	require.False(t, report.Valid(), "the legacy version is held to the registry like any other")
	require.Len(t, stub.requests, 2, "both are read from the registry")
	require.Contains(t, report[0].Description, "2 versions")
	require.Contains(t, report[1].Error, "fleet "+legacyVersion)
	require.NotContains(t, report[1].Error, "fleet 111.0.3+up0.17.3", "and the other one is not blamed")

	t.Run("a legacy version that agrees with the registry passes", func(t *testing.T) {
		good := &registryStub{tags: map[string]oci.ManifestInfo{
			"stgregistry.suse.com/rancher/catalog/fleet:110.0.3_up0.16.3": {ManifestDigest: manifestB, ChartDigest: "sha256:" + archiveD},
		}}
		dir := writeIndex(t, fleetIndex(fleetLegacyVersion(legacyVersion, manifestB, archiveD)))
		writeLegacy(t, dir, "fleet/"+legacyVersion+".yaml")

		report := run(t, Options{Dir: dir, Fetch: good.fetch, Legacy: true})

		require.True(t, report.Valid(), report)
		require.Len(t, good.requests, 1)
	})

	t.Run("a legacy version that lists only the registry fails the urls", func(t *testing.T) {
		good := &registryStub{tags: map[string]oci.ManifestInfo{
			"stgregistry.suse.com/rancher/catalog/fleet:110.0.3_up0.16.3": {ManifestDigest: manifestB, ChartDigest: "sha256:" + archiveD},
		}}
		dir := writeIndex(t, fleetIndex(fleetVersion(legacyVersion, manifestB, archiveD)))
		writeLegacy(t, dir, "fleet/"+legacyVersion+".yaml")

		report := run(t, Options{Dir: dir, Fetch: good.fetch, Legacy: true})

		require.False(t, report.Valid())
		require.Contains(t, report[0].Error, "fleet "+legacyVersion+" is a legacy version and has 1 urls: it must have two")
		require.Equal(t, "no-error", report[1].Error, "the registry is still read, and agrees")
	})

	t.Run("a version that is not legacy cannot list an archive", func(t *testing.T) {
		good := &registryStub{tags: map[string]oci.ManifestInfo{
			"stgregistry.suse.com/rancher/catalog/fleet:110.0.3_up0.16.3": {ManifestDigest: manifestB, ChartDigest: "sha256:" + archiveD},
		}}
		dir := writeIndex(t, fleetIndex(fleetLegacyVersion(legacyVersion, manifestB, archiveD)))

		report := run(t, Options{Dir: dir, Fetch: good.fetch, Legacy: true})

		require.False(t, report.Valid())
		require.Contains(t, report[0].Error, "fleet "+legacyVersion+" has 2 urls: it must have exactly one")
		require.Contains(t, report[1].Error, "its url pins no digest to compare with")
	})
}

func TestRunAuditsAgainstTheProductionRegistry(t *testing.T) {
	production := func(text string) string {
		return strings.ReplaceAll(text, "stgregistry.suse.com", "registry.suse.com")
	}
	stub := &registryStub{tags: map[string]oci.ManifestInfo{
		"registry.suse.com/rancher/catalog/fleet:111.0.3_up0.17.3": {ManifestDigest: manifestA, ChartDigest: "sha256:" + archiveC},
	}}
	dir := writeIndex(t, production(fleetIndex(fleetVersion("111.0.3+up0.17.3", manifestA, archiveC))))

	report := run(t, Options{Dir: dir, Fetch: stub.fetch, Production: true})

	require.True(t, report.Valid(), report)
	require.Equal(t, []string{"registry.suse.com/rancher/catalog/fleet:111.0.3_up0.17.3"}, stub.requests, "it reads the production registry")
	require.Contains(t, report[0].Description, "production registry")

	t.Run("a url that points to staging is not valid in production", func(t *testing.T) {
		dir := writeIndex(t, fleetIndex(fleetVersion("111.0.3+up0.17.3", manifestA, archiveC)))

		report := run(t, Options{Dir: dir, Fetch: stub.fetch, Production: true})

		require.False(t, report.Valid())
		require.Contains(t, report[0].Error, "fleet")
	})

	t.Run("staging is the default", func(t *testing.T) {
		dir := writeIndex(t, fleetIndex(fleetVersion("111.0.3+up0.17.3", manifestA, archiveC)))

		report := run(t, Options{Dir: dir, Fetch: (&registryStub{tags: map[string]oci.ManifestInfo{
			"stgregistry.suse.com/rancher/catalog/fleet:111.0.3_up0.17.3": {ManifestDigest: manifestA, ChartDigest: "sha256:" + archiveC},
		}}).fetch})

		require.True(t, report.Valid(), report)
		require.Contains(t, report[0].Description, "staging registry")
	})
}
