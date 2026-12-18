// Package release moves the legacy versions of the staging charts repository to the
// production one: it copies each chart between the registries, by the digest of its
// manifest, and writes its entry in the production repository.
package release

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"sigs.k8s.io/yaml"

	repo "helm.sh/helm/v4/pkg/repo/v1"

	"github.com/rancher/cargueiro/internal/index"
	"github.com/rancher/cargueiro/internal/oci"
	"github.com/rancher/cargueiro/internal/rules"
)

// Options say where to release from and to.
type Options struct {
	// From is a checkout of the staging charts repository.
	From string
	// Repo is the checkout of the production charts repository to release into.
	Repo string
	// Registry replaces the production registry of the edition of each chart that
	// the charts are copied to, as host[:port]/path. The name of the chart is added.
	Registry string
	// Families limits the release to the charts of these families, by their names
	// in rules.yaml. None means every version staging has.
	Families []string
	// ImageRegistry and StagingImageRegistry replace the production and the staging
	// registry of the images of the charts, as host[:port]/path, for local registries.
	// They are only used when the new versions are released.
	ImageRegistry        string
	StagingImageRegistry string
}

// Image is an image that a chart needs, and that is copied with it.
type Image struct {
	// Name is the entry of helm.sh/images that lists it.
	Name string
	// Source is where it is in the staging registry, and Destination where it goes in
	// the production one, both as host/path/image:tag.
	Source, Destination oci.ChartRef
}

// Item is a version to release.
type Item struct {
	Chart string
	// Entry is the legacy entry of the version in the staging repository.
	Entry *repo.ChartVersion
	// Source is where the chart is in the staging registry, which the URL of its
	// entry says.
	Source oci.ChartRepo
	// ManifestDigest is the digest of the manifest the URL of the entry pins, as
	// sha256:<hex>. The copy in the production registry must have the same one.
	ManifestDigest string
	// Destination is where the chart is copied to, host/path/chart:tag.
	Destination oci.ChartRef
	// Dir is the folder of the production repository that gets the entry: legacy/ for a
	// legacy version, entries/ for a new one.
	Dir string
	// Raw is the file of the staging entry, for a new version. The entry that is written
	// is these bytes with the URL changed, so nothing else in it changes. A legacy entry
	// is written from Entry.
	Raw []byte
	// Images are the images the chart lists, for a new version.
	Images []Image
	// Archive is the archive of the version in the staging repository, when its entry
	// lists it, and is empty when it does not. It is copied to the production
	// repository before the entry is written.
	Archive string
	// Validate says that the chart is checked against the rules before anything is copied:
	// a new version is, a legacy one is not, since it was imported as it was published.
	Validate bool
}

// Logo is a logo of the staging repository that the production one does not have.
type Logo struct {
	Name string
	// From is the file in the staging repository.
	From string
}

// Skipped is a version that staging has and that is not released, and why.
type Skipped struct {
	Chart, Version, Reason string
}

// Plan is what a release would do.
type Plan struct {
	// Release are the versions that production does not have, by chart and version.
	Release []Item
	// Archive are the legacy versions that production has an entry for already but not
	// complete, while the staging entry lists its archive: the archive is not in
	// assets/ of production, or its entry does not list it. They need no registry.
	Archive []Item
	// Skipped are the versions that production does not have and that are not released:
	// the withdrawn ones and the release candidates. Only a release of new versions has any.
	Skipped []Skipped
	// Logos are the logos of those versions that staging has and production does
	// not, sorted by name. A logo production has is never replaced.
	Logos []Logo
	// MissingLogos are the logos that those versions name and staging does not
	// have, sorted.
	MissingLogos []string
}

// Report says what the plan does, one line each: the versions to release, the logos
// to copy and the logos that are missing, or that there is nothing to do.
func (p Plan) Report() string {
	var report strings.Builder
	for _, skip := range p.Skipped {
		fmt.Fprintf(&report, "skip %s %s: %s\n", skip.Chart, skip.Version, skip.Reason)
	}
	if len(p.Release) == 0 && len(p.Archive) == 0 {
		report.WriteString("nothing to release\n")
		return report.String()
	}
	for _, item := range p.Release {
		fmt.Fprintf(&report, "release %s %s\n", item.Chart, item.Entry.Version)
		for _, image := range item.Images {
			fmt.Fprintf(&report, "  image %s\n", image.Source.String())
		}
	}
	for _, item := range p.Archive {
		fmt.Fprintf(&report, "archive %s %s\n", item.Chart, item.Entry.Version)
	}
	for _, logo := range p.Logos {
		fmt.Fprintf(&report, "copy logo %s\n", logo.Name)
	}
	for _, name := range p.MissingLogos {
		fmt.Fprintf(&report, "missing logo %s\n", name)
	}
	return report.String()
}

// MakePlan works out what releasing the legacy versions would do: the ones in the
// legacy/ of the staging repository that the production repository has neither in
// its legacy/ nor in its index.yaml. A version that production has is left alone,
// because a legacy entry never changes, unless the staging entry lists its archive and
// production's does not, or its archive is not in assets/: that version is in
// Plan.Archive and gets them.
//
// It fails, naming every version at fault, when a version is also an entry of the
// new system in production, or when its entry cannot be read or does not pin a
// manifest in a registry. Nothing is read from a registry and nothing is written.
func MakePlan(cfg *rules.Config, opts Options) (Plan, error) {
	staged, err := index.LegacyRefs(opts.From)
	if err != nil {
		return Plan{}, fmt.Errorf("staging: %w", err)
	}
	if staged, err = inFamilies(cfg, staged, opts.Families); err != nil {
		return Plan{}, err
	}
	released, err := releasedRefs(opts.Repo)
	if err != nil {
		return Plan{}, err
	}
	inProduction, err := index.LegacyRefs(opts.Repo)
	if err != nil {
		return Plan{}, fmt.Errorf("production: %w", err)
	}
	hasEntry := make(map[index.Ref]struct{}, len(inProduction))
	for _, ref := range inProduction {
		hasEntry[ref] = struct{}{}
	}

	slices.SortFunc(staged, func(a, b index.Ref) int {
		return cmp.Or(cmp.Compare(a.Chart, b.Chart), cmp.Compare(a.Version, b.Version))
	})
	var plan Plan
	var problems []error
	for _, ref := range staged {
		_, done := released[ref]
		_, hasLegacy := hasEntry[ref]
		if done && !hasLegacy {
			continue
		}
		item, err := makeItem(cfg, opts, ref)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		if !done {
			plan.Release = append(plan.Release, item)
			continue
		}
		// Production has the version in legacy/. It is left alone, unless it lacks what the
		// staging one has.
		incomplete, err := needsArchive(opts, item)
		if err != nil {
			problems = append(problems, fmt.Errorf("%s %s: %w", ref.Chart, ref.Version, err))
			continue
		}
		if incomplete {
			plan.Archive = append(plan.Archive, item)
		}
	}
	if len(problems) > 0 {
		return Plan{}, errors.Join(problems...)
	}
	plan.Logos, plan.MissingLogos, err = planLogos(opts, plan.Release)
	if err != nil {
		return Plan{}, err
	}
	return plan, nil
}

// needsArchive says whether a version that production has in legacy/ lacks what its
// staging entry has, which is the archive: it is in the item when staging lists it. It is
// when the archive is not in assets/ of production, or its entry does not list it.
func needsArchive(opts Options, item Item) (bool, error) {
	if item.Archive == "" {
		return false, nil
	}
	ref := index.Ref{Chart: item.Chart, Version: item.Entry.Version}
	archived, err := index.HasArchive(opts.Repo, ref)
	if err != nil {
		return false, err
	}
	entry, err := readLegacyEntry(opts.Repo, ref)
	if err != nil {
		return false, fmt.Errorf("production: %w", err)
	}
	return !archived || len(entry.URLs) != 2, nil
}

// inFamilies keeps the versions of the charts of the families. No families keeps
// them all, and a family that rules.yaml does not list is an error.
func inFamilies(cfg *rules.Config, refs []index.Ref, families []string) ([]index.Ref, error) {
	if len(families) == 0 {
		return refs, nil
	}
	charts := make(map[string]struct{})
	for _, name := range families {
		family, err := cfg.Family(name)
		if err != nil {
			return nil, err
		}
		for _, chart := range family.Names() {
			charts[chart] = struct{}{}
		}
	}
	return slices.DeleteFunc(slices.Clone(refs), func(ref index.Ref) bool {
		_, wanted := charts[ref.Chart]
		return !wanted
	}), nil
}

// releasedRefs returns the versions the production repository has: the ones with an
// entry in its legacy/ and the ones its index.yaml lists.
func releasedRefs(dir string) (map[index.Ref]struct{}, error) {
	legacy, err := index.LegacyRefs(dir)
	if err != nil {
		return nil, fmt.Errorf("production: %w", err)
	}
	published, err := index.ReadPublished(dir)
	if err != nil {
		return nil, fmt.Errorf("production: %w", err)
	}

	released := make(map[index.Ref]struct{}, len(legacy))
	for _, ref := range legacy {
		released[ref] = struct{}{}
	}
	if published != nil {
		for chart, versions := range published.Entries {
			for _, v := range versions {
				released[index.Ref{Chart: chart, Version: v.Version}] = struct{}{}
			}
		}
	}
	return released, nil
}

// makeItem checks a version that is to be released and says where it is copied from
// and to.
func makeItem(cfg *rules.Config, opts Options, ref index.Ref) (Item, error) {
	name := fmt.Sprintf("%s %s", ref.Chart, ref.Version)

	entry := filepath.Join(opts.Repo, index.EntriesDir, ref.Chart, ref.Version+".yaml")
	if _, err := os.Stat(entry); err == nil {
		return Item{}, fmt.Errorf("%s is an entry of the new system in production already: %s/%s/%s.yaml", name, index.EntriesDir, ref.Chart, ref.Version)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return Item{}, fmt.Errorf("%s: %w", name, err)
	}

	chartVersion, err := readLegacyEntry(opts.From, ref)
	if err != nil {
		return Item{}, fmt.Errorf("%s: %w", name, err)
	}
	registryURL, err := legacyRegistryURL(chartVersion, ref)
	if err != nil {
		return Item{}, fmt.Errorf("%s: %w", name, err)
	}
	// The archive is copied when the staging entry lists it, and it must be there.
	var archive string
	if len(chartVersion.URLs) == 2 {
		there, err := index.HasArchive(opts.From, ref)
		if err != nil {
			return Item{}, fmt.Errorf("staging: %w", err)
		}
		if !there {
			return Item{}, fmt.Errorf("%s: the entry lists its archive, but staging has none in %s", name, index.ArchiveName(ref))
		}
		archive = filepath.Join(opts.From, filepath.FromSlash(index.ArchiveName(ref)))
	}
	source, manifestDigest, err := pinnedManifestOf(registryURL)
	if err != nil {
		return Item{}, fmt.Errorf("%s: %w", name, err)
	}

	rule, err := cfg.Find(ref.Chart)
	if err != nil {
		return Item{}, err
	}
	repository, err := cfg.ProductionRepository(rule, opts.Registry)
	if err != nil {
		return Item{}, fmt.Errorf("%s: %w", name, err)
	}
	destination, err := oci.ParseChartRef(repository + ":" + tagOfURL(registryURL))
	if err != nil {
		return Item{}, fmt.Errorf("%s: %w", name, err)
	}
	return Item{Chart: ref.Chart, Entry: chartVersion, Source: source, ManifestDigest: manifestDigest, Destination: destination, Dir: index.LegacyDir, Archive: archive}, nil
}

// readLegacyEntry reads the legacy entry of ref in the repository dir.
func readLegacyEntry(dir string, ref index.Ref) (*repo.ChartVersion, error) {
	data, err := os.ReadFile(filepath.Join(dir, index.LegacyDir, ref.Chart, ref.Version+".yaml"))
	if err != nil {
		return nil, fmt.Errorf("read the legacy entry: %w", err)
	}
	var entry repo.ChartVersion
	if err := yaml.UnmarshalStrict(data, &entry); err != nil {
		return nil, fmt.Errorf("read the legacy entry: %w", err)
	}
	if entry.Metadata == nil || entry.Name != ref.Chart || entry.Version != ref.Version {
		return nil, fmt.Errorf("the legacy entry is not of %s %s", ref.Chart, ref.Version)
	}
	return &entry, nil
}

// legacyRegistryURL returns the URL of the registry of a legacy entry. A legacy entry
// has the URL of the registry only, as it was imported, or the path of the archive of
// its version first and then the URL of the registry. Nothing else is a legacy entry.
func legacyRegistryURL(entry *repo.ChartVersion, ref index.Ref) (string, error) {
	switch len(entry.URLs) {
	case 1:
		return entry.URLs[0], nil
	case 2:
		if want := index.ArchiveName(ref); entry.URLs[0] != want {
			return "", fmt.Errorf("the entry has the first url %q, and it must be the path of the archive, %s", entry.URLs[0], want)
		}
		return entry.URLs[1], nil
	}
	return "", fmt.Errorf("the entry has %d urls, and it must have one or two", len(entry.URLs))
}

// pinnedManifest returns where the chart of an entry is in the registry and the
// digest of its manifest, from its only URL: oci://host/path/chart:tag@sha256:<hex>.
func pinnedManifest(entry *repo.ChartVersion) (oci.ChartRepo, string, error) {
	if len(entry.URLs) != 1 {
		return oci.ChartRepo{}, "", fmt.Errorf("the entry has %d urls, and it must have one", len(entry.URLs))
	}
	return pinnedManifestOf(entry.URLs[0])
}

// pinnedManifestOf is pinnedManifest for the URL of the registry itself.
func pinnedManifestOf(url string) (oci.ChartRepo, string, error) {
	address, manifestDigest, pinned := strings.Cut(url, "@")
	if !pinned || !strings.HasPrefix(manifestDigest, "sha256:") {
		return oci.ChartRepo{}, "", fmt.Errorf("the url %q does not pin a manifest by its sha256 digest", url)
	}
	ref, err := oci.ParseChartRef(address)
	if err != nil {
		return oci.ChartRepo{}, "", fmt.Errorf("the url %q: %w", url, err)
	}
	return oci.ChartRepo{Host: ref.Host, Repository: ref.Repository}, manifestDigest, nil
}

// tagOf returns the tag the entry of a version has in the registry, which its only
// url says.
func tagOf(entry *repo.ChartVersion) string {
	return tagOfURL(entry.URLs[0])
}

// tagOfURL returns the tag of the URL of the registry.
func tagOfURL(url string) string {
	address, _, _ := strings.Cut(url, "@")
	ref, err := oci.ParseChartRef(address)
	if err != nil {
		return ""
	}
	return ref.Tag
}

// logoName returns the name of the logo an icon points to, when it is one that is
// kept in a charts repository. An icon on any other address is left as it is.
func logoName(icon string) (string, bool) {
	name, found := strings.CutPrefix(icon, "file://"+index.AssetsDir+"/logos/")
	if !found || name == "" || name == "." || name == ".." || strings.Contains(name, "/") {
		return "", false
	}
	return name, true
}

// planLogos works out which logos of the versions to release are to be copied from
// the staging repository, and which ones it does not have. A logo that production
// has already is not copied again.
func planLogos(opts Options, items []Item) ([]Logo, []string, error) {
	names := make(map[string]struct{})
	for _, item := range items {
		if name, ok := logoName(item.Entry.Icon); ok {
			names[name] = struct{}{}
		}
	}

	var logos []Logo
	var missing []string
	for _, name := range slices.Sorted(maps.Keys(names)) {
		_, err := os.Lstat(filepath.Join(opts.Repo, index.AssetsDir, "logos", name))
		if err == nil {
			continue
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, nil, fmt.Errorf("logo %s: %w", name, err)
		}

		from := filepath.Join(opts.From, index.AssetsDir, "logos", name)
		info, err := os.Lstat(from)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			missing = append(missing, name)
		case err != nil:
			return nil, nil, fmt.Errorf("logo %s: %w", name, err)
		case !info.Mode().IsRegular():
			return nil, nil, fmt.Errorf("logo %s: %s is not a regular file", name, from)
		default:
			logos = append(logos, Logo{Name: name, From: from})
		}
	}
	return logos, missing, nil
}
