package index

import (
	"bytes"
	"errors"
	"fmt"
	"slices"

	repo "helm.sh/helm/v4/pkg/repo/v1"
	"sigs.k8s.io/yaml"
)

// changedRefs returns the versions of published whose entry in regenerated is
// not exactly the same, sorted by chart and then by version. A published version
// never changes, so any of them is an error.
//
// A version that regenerated does not have is not reported: State.Plan does.
func changedRefs(published, regenerated *repo.IndexFile) ([]Ref, error) {
	if published == nil {
		return nil, nil
	}

	now := versionsByRef(regenerated)

	var changed []Ref
	for name, versions := range published.Entries {
		for _, before := range versions {
			ref := Ref{Chart: name, Version: before.Version}
			after, found := now[ref]
			if !found {
				continue
			}
			same, err := sameEntry(before, after)
			if err != nil {
				return nil, fmt.Errorf("compare %s %s: %w", ref.Chart, ref.Version, err)
			}
			if !same {
				changed = append(changed, ref)
			}
		}
	}
	slices.SortFunc(changed, compareRefs)
	return changed, nil
}

// sameEntry reports whether a and b are written the same in an index.yaml.
func sameEntry(a, b *repo.ChartVersion) (bool, error) {
	x, err := yaml.Marshal(a)
	if err != nil {
		return false, err
	}
	y, err := yaml.Marshal(b)
	if err != nil {
		return false, err
	}
	return bytes.Equal(x, y), nil
}

// checkUnchanged fails when an entry no longer matches the line the published
// index has for its version, naming every version that does not.
//
// Only change allowed is the `withdrawn: true` field to remove the entry from the index.yaml
//
// The other is for the legacy versions, which are the refs in legacy: a line published
// with the url of the registry only may get the path of its archive as its first url,
// once. Nothing else in the line may change.
func checkUnchanged(published, regenerated *repo.IndexFile, legacy []Ref) error {
	changed, err := changedRefs(published, regenerated)
	if err != nil {
		return err
	}
	if len(changed) == 0 {
		return nil
	}

	isLegacy := refSet(legacy)
	before, after := versionsByRef(published), versionsByRef(regenerated)

	problems := make([]error, 0, len(changed))
	for _, ref := range changed {
		if _, ok := isLegacy[ref]; ok {
			gotArchive, err := addsArchiveURL(before[ref], after[ref], ref)
			if err != nil {
				return fmt.Errorf("compare %s %s: %w", ref.Chart, ref.Version, err)
			}
			if gotArchive {
				continue
			}
		}
		problems = append(problems, fmt.Errorf("%s %s is in index.yaml and its entry no longer matches it: a published version never changes", ref.Chart, ref.Version))
	}
	return errors.Join(problems...)
}

// addsArchiveURL reports whether after is before with one more url, the path of the
// archive of ref, put first, and with nothing else different.
func addsArchiveURL(before, after *repo.ChartVersion, ref Ref) (bool, error) {
	if len(before.URLs) != 1 || len(after.URLs) != 2 || after.URLs[0] != ArchiveName(ref) || after.URLs[1] != before.URLs[0] {
		return false, nil
	}
	withoutIt := *after
	withoutIt.URLs = before.URLs
	return sameEntry(before, &withoutIt)
}

// versionsByRef returns the versions listed in idx, by chart and version.
func versionsByRef(idx *repo.IndexFile) map[Ref]*repo.ChartVersion {
	byRef := make(map[Ref]*repo.ChartVersion)
	for name, versions := range idx.Entries {
		for _, v := range versions {
			byRef[Ref{Chart: name, Version: v.Version}] = v
		}
	}
	return byRef
}
