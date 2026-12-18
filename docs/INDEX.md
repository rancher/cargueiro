# The index of a charts repository

`cargueiro index` keeps three places of a charts repository in agreement. This page explains the rule it applies to them. The command itself is described in `cmd/docs/index.md`.

## The three places

Every version of a chart is seen from three places. The entry, `entries/<chart>/<version>.yaml`, says the version is meant to be published. The index, the committed `index.yaml`, says it is published. The archive, `assets/<chart>/<chart>-<version>.tgz`, is the chart itself. A version is complete when it is in all three, and the index is only ever extended by versions that are entries and not yet published.

## What is decided for each version

| Entry | Withdrawn | In the index | Archive | Result |
|-------|--------|--------------|---------|--------|
| yes | no | no | no | new: to be published |
| yes | no | yes | yes | published: nothing to do |
| yes | no | yes | no | error: the index lists it but the archive is missing |
| yes | no | no | yes | error: a new entry must not have an archive yet |
| yes | yes | yes | yes | to be withdrawn: taken out of the index |
| yes | yes | no | yes | withdrawn: nothing to do |
| yes | yes | yes | no | error: the index lists it but the archive is missing |
| yes | yes | no | no | error: only a published version can be withdrawn |
| no | | yes | any | error: entries are never removed |
| no | | no | yes | error: an archive with no entry |

Nothing else is possible, because a version in none of the three places does not exist. When any version is an error, every version at fault is reported and nothing is decided, so a repository is never half processed.

## Legacy versions

The versions of the old system are not made by the new one: they are imported as they were published. Each is an entry in `legacy/<chart>/<version>.yaml`, which is the entry of the old index with the `digest` of its archive and a URL that points to the registry. A legacy version has its archive in `assets/`, as the old system had, so that a client that reads only the first URL of an entry can fetch it from the index's own address. Nothing is pulled for it, and none of the checks above that need the registry apply to it.

| Legacy entry | In the index | Archive | Result |
|--------------|--------------|---------|--------|
| yes | no | yes | new: to be published, with nothing pulled |
| yes | yes | yes | published: nothing to do |
| yes | any | no | error: a legacy version must have its archive |

A version that is in `entries/` and in `legacy/` is an error. A legacy entry is read strictly, must be called after its version, and must have the `digest` of its archive and its URLs: an `oci://` reference alone, as it was imported, or the path of its archive and then the `oci://` reference. Any other URL, order or number of them is an error. It cannot be withdrawn. The chart must be in `rules.yaml`, so that its versions can be put in order. The versions of the two folders are listed together in the index, newest first, and a published legacy line never changes, like any other, with one exception. A line published with the URL of the registry only may get the path of its archive, `assets/<chart>/<chart>-<version>.tgz`, as its first URL, with the URL of the registry second. That is a change from one URL to two, once, for a legacy version only, and nothing else in the line may differ. The other way round, or any other change to the URLs, is refused.

## The digest

Every line of the index has a `digest`: the sha256 of the archive of its version. It is worked out from the file in `assets/` every time, for a new version from the archive that was pulled. A legacy line has the `digest` that its entry gives, and the archive next to it does not change it. A published archive is never allowed to change, so when the digest of a published line is not the one of its file, `index` fails and says which archive changed and what the two digests are.

## Order of work

The checks that need no registry come first: the table above, the digest of every published archive, that no published entry changed, and the URL and icon of every new version. Only then are the new versions pulled, each from the manifest its URL pins, and checked to be the chart its entry describes. The archives are written to `assets/` and the index is written last. If a pull or a check fails nothing is written, and if the index cannot be written the archives are taken back. With `--dry-run` it stops after the checks that need no registry.

## Withdrawing

An entry with `withdrawn: true` is a version that has been published and must no longer be offered, for example because of a critical CVE. It is taken out of the index and nothing else is removed: the entry and the archive stay. Withdrawing is the only way a line leaves the index, and it is one way. Taking `withdrawn: true` off an entry does not publish the version again: the version is then a new entry that already has an archive, which is an error.

## Permanence

A version that has been published is never removed, and the line it has in the index never changes, its `created` date included, except that withdrawing it takes it out. Its archive never changes either. This is why a published version without its entry is an error and not a cleanup, and why a new entry that already has an archive is refused instead of being overwritten.
