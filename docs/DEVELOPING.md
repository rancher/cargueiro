# Developing

## Setup

Tool versions are pinned in `mise.toml`: Go, golangci-lint, dlv, helm, oras, crane and the Docker CLI.

1. Install [mise](https://mise.jdx.dev/).
2. Activate it in your shell (zsh shown; add after your `PATH` setup):
   ```
   eval "$(mise activate zsh)"
   ```
3. From the repo root, run `mise trust` and `mise install`.
4. Have a Docker daemon running. mise pins the Docker CLI only; the daemon comes from the host.

Check that the pinned tools win over anything else on your `PATH`:

```
mise doctor | grep activated   # activated: yes
mise which helm golangci-lint  # paths under ~/.local/share/mise/installs
```

If a pinned tool is shadowed, `mise which <tool>` shows the right one and `command -v <tool>` the one actually used. Two common causes:

- mise is not activated, so system or Homebrew binaries come first. Activate it as above.
- An editor installed a stale copy into `GOBIN`. `mise.toml` lists `go` last so pinned tools take precedence; remove the stale binary if it still wins.

The pinned `helm` must match `helm.sh/helm/v4` in `go.mod`.

## What a feature is

cargueiro follows the Unix philosophy: each command does one thing, does it well, and prints results that other tools can consume. A **feature** is one such command, delivered end to end. It is **feature complete** only when all five layers exist:

| # | Layer | Where | Done when |
|---|-------|-------|-----------|
| 1 | Command | `cmd/<name>.go` | The cobra command parses arguments and flags, calls the implementation and reports. |
| 2 | Implementation | `internal/<area>/` | The logic lives here, with no cobra and no printing. |
| 3 | Unit tests | next to the code | Every path is covered without external tools. |
| 4 | E2E tests | `tests/<name>/` | The real binary is proven correct on real data. |
| 5 | Documentation | `cmd/docs/<name>.md` | `--help`, the README table and the doc page agree. |

A change that skips a layer is not a finished feature, whatever the other layers look like.

### 1. Command

- One command, one job. If a command needs "and" to describe it, split it.
- One input. A command never takes several; a script calls it once per input.
- Keep it thin: validate arguments, call `internal/`, write results. No business logic.
- Results go to **stdout**, one item per line, so another command can read them. Logs and errors go to **stderr**.
- Return errors from `RunE` ([error handling](#error-handling)).
- Inject dependencies (the implementation as a function or small interface) so the command is testable without the real thing.

### 2. Implementation

- Put it under `internal/<area>/`. It must not import cobra.
- `context.Context` is the first parameter. Errors follow [Error handling](#error-handling).
- Follow the [Uber Go Style Guide](https://github.com/uber-go/guide/blob/master/style.md); `make lint` enforces most of it.
- Nothing is fetched or mutated beyond what the command's doc promises.

### 3. Unit tests

- Table-driven, next to the code (`*_test.go`), run by `make test-unit`.
- Cover success, every error path and the edge cases. Use fakes for boundaries (the command tests use a fake packager).
- No network, no Docker, no external binaries. Small fixtures go in a local `testdata/`.

### 4. E2E tests

- Live in `tests/<name>/`, behind the `e2e` build tag, run by `make test-e2e`.
- Run the **real binary** as a black box through `tests/internal/harness`: arguments in, stdout, stderr and exit code out.
- Use real data committed under `tests/data/` with a `PROVENANCE.md` saying where it came from. Never fetch data in a test.
- Compare against an independent source of truth wherever one exists. For packaging that is the `helm` CLI and the archives published in `rancher/charts`; comparing against our own output proves nothing.
- Cover the happy path, defaults, failures, that inputs are not modified, and determinism.
- Break something on purpose once to see the test fail, so you know it can.
- Features that need a registry get it from `registry:2`; tests read its address from the environment and never start it themselves.

### 5. Documentation

- Write `cmd/docs/<name>.md`: a title, a one-line summary, a longer description and an `## Examples` section. The layout is described in [Command documentation](#command-documentation).
- Mention every local flag of the command in that file. A test fails if one is missing.
- Run `make docs` to refresh the README table. A test fails if the table is stale.
- Update this file when the feature changes how people work: new tools go in `mise.toml` and in Setup, new test data in its `PROVENANCE.md`.

### Checklist

A feature is complete when all of this is true:

- [ ] The command, its implementation, unit tests, e2e tests and docs all exist.
- [ ] `make fmt`, `make lint` and `make vet` report nothing.
- [ ] `make test` passes (unit and e2e).
- [ ] `make docs` leaves no diff.
- [ ] New tools are pinned in `mise.toml`.
- [ ] A human reviewed it, as required by [AGENTS.md](AGENTS.md).

Commit by layer, with Conventional Commit messages, so the history reads like this list. For `package` that was `feat(chart)` for the implementation, `feat(cmd)` for the command, `test(e2e)` for the test data and tests, and `feat(docs)` for the documentation.

### What already exists

Later features reuse these and only add their own pieces:

- The docs pipeline: the `cmd/docs` loader, the guard tests and `make docs`.
- The e2e harness (`tests/internal/harness`): building and running the binary, running `helm`, comparing archives by content (`internal/chart/archivetest`).
- The tooling: mise pins, lint config, the lint hook and the Make targets.

## Error handling

| # | Rule |
|---|------|
| 1 | Wrap with context: `fmt.Errorf("verb noun: %w", err)`. Lowercase, no trailing punctuation. Add context only when the inner error lacks it. |
| 2 | Use `fmt.Errorf` or `errors.New`. Add an error type only when a caller must branch on it. |
| 3 | Sentinels (`var ErrX = errors.New(...)`, matched with `errors.Is`) name stable conditions. Declare them next to the code that returns them. |
| 4 | Custom types (matched with `errors.As`) only when the caller needs data from the error. |
| 5 | Handle an error once: log it or return it, never both. Only `main` prints errors and exits. |
| 6 | Do not leak internals: wrap with `%w` only where callers may depend on the cause, otherwise `%v`. |
| 7 | Advice for the user belongs in `cmd/`. `internal/` returns facts. |
| 8 | Exit codes: 0 success, 1 failure. |
| 9 | No package-wide `errors.go`. A dedicated file is only for an error type with methods. |

## Chart annotation rules

`rules.yaml` at the repository root lists every chart cargueiro checks, the kind of each, and the annotations each kind requires. `internal/rules` parses it and `internal/annotations` validates a chart's annotations against it. A chart the file does not list is an error. The validators take parsed data and do no file I/O.

The file is compiled into the binary: `main.go` embeds it with `//go:embed` and hands the bytes to `cmd`. Changing a rule means rebuilding and releasing cargueiro. `cargueiro check chart` is what runs the rules.

Every chart also has an `edition`, `rancher-charts` or `prime-charts`, which says which repository it is released from; the kinds mean the same in both. A family never mixes editions. The `registries` section names the chart repositories of each edition and the image repositories, as `host/path` with no scheme and no trailing slash, and the parser rejects a missing or malformed one.

`push` builds its guard from these. On the SUSE registries named there, a listed chart may only go to the repositories of its edition, anything else is an image dependency that may only go to the image path, and nothing that already exists is overwritten. The check and the upload are separate calls, so only the registry's own immutable tags could close the race between two pushes of the same new tag.

A family may be `deprecated: true`, which says that its charts are kept for the versions that were released and that no new one is expected. `Parse` sets `Family.Deprecated` and the `Deprecated` of each of its charts. It is only a marker: `stamp`, `package`, `push` and `chart-version` do not look at it.

A main chart may also have an `upstream`, the address of the repository that releases it, as `https://github.com/<organization>/<repository>`, with no trailing slash and no `.git`. It is optional, `Parse` refuses it on a `crd` or `extra` chart, which is released from the repository of its main chart, and `Chart.Upstream` has it, empty when the file does not say.

A family is the set of charts that are released together, at one version, such as `fleet`, `fleet-agent` and `fleet-crd`. It has exactly one `main` chart, which sets that version for the others, and `Config.Family` lists its charts with the main chart first. `internal/family.Resolve` takes what a command was given, folders or archives, checks that they are exactly the charts of one family, each once, and puts them in that order. A command that works on a family calls it first.

A chart version is `1XY.Z.W+upA.B.C`, with an optional prerelease after the `+up` part such as `-rc.1`; a chart marked `version: plain` is `1XY.Z.W` and has neither. The `versions` section of the file lists the prerelease names that are allowed and ties each Rancher version to the major (`1XY`) its charts carry. `internal/version` applies it: `Policy.Validate` checks the form, and `Policy.CheckMajor` compares the major with the lower bound of the chart's `rancher-version` annotation. The `check` commands call them.

| Kind | Chart | Required annotations (under `catalog.cattle.io/`) |
|------|-------|---------------------------------------------------|
| `main` | a product chart, with or without a `-crd` sibling | `release-name`, `certified`, `rancher-version`, `kube-version`, `permits-os` |
| `crd` | a CRD chart | `release-name`, `certified`, `hidden` |
| `extra` | a companion or add-on of a product chart | `certified`, `rancher-version`, `kube-version`, `permits-os` |

`namespace` is optional for every kind. Space around a value is ignored. Besides being present, a value must be well formed:

| Annotation | Valid value | Kinds |
|------------|-------------|-------|
| `certified` | `rancher` | all |
| `release-name` | the chart name, or the override in `rules.yaml` | `main`, `crd` |
| `hidden` | `true` | `crd` |
| `kube-version`, `rancher-version` | both bounds, written `>= X.Y.Z-0 < X.Y.Z-0`, lower below upper | `main`, `extra` |
| `permits-os` | `linux`, optionally with `windows`, comma separated | `main`, `extra` |

Each kind has one function in `internal/annotations` (`ValidateMainChart`, `ValidateCRD`, `ValidateExtraChart`) that lists its checks. Each annotation has its own file with a `check<Name>` function that reads the annotation and a function that validates the value. To change a rule, edit that file. To require another annotation of a kind, list it under that kind in `rules.yaml`; to also check its value, add a line to the kind's function.

### check chart

`cargueiro check chart <chart-dir>` ties the pieces together: `internal/chart` reads `Chart.yaml` and `values.yaml` into memory, and every subchart under `charts/` the same way, recursively, as `Dependencies` (nothing else in the directory is read; a chart with no `values.yaml` has no values and no images, and the same holds for a subchart), `internal/check` finds the chart in the rules and runs the annotation checks, the `helm.sh/images` checks and the version checks, and `cmd` prints the result.

| Outcome | stdout | stderr | Exit |
|---------|--------|--------|------|
| Valid chart | the result | | 0 |
| Violations | the result | `chart is not valid` | 1 |
| Only `helm.sh/images` violations, with `--no-error-hip-15` | the result, unchanged | `chart is not valid (HIP-15 errors ignored by --no-error-hip-15)` | 0 |
| Unreadable directory or file, bad YAML, chart not in `rules.yaml`, unknown `--output` | | the error | 1 |

The result has the same fields as text and as JSON (`--output json`): `valid`, three sections, `annotations`, `hip15-annotations` and `version`, each with its own `valid` and an `errors` list, and then the chart, its kind and family, and a few `Chart.yaml` fields. All sections always run. `version` holds the version rule errors: the form, and the major against the `rancher-version` annotation. `check oci` validates the version in the reference, and the other two the one in `Chart.yaml`. Annotation values are never printed, except `kubeVersion` in the metadata, which is the `catalog.cattle.io/kube-version` annotation and not Helm's own `kubeVersion` field. In `internal/check`, `Result` carries the JSON tags, and `Metadata` is its own struct so that the loader's type does not decide the output.

### check archive

`cargueiro check archive <chart.tgz>` checks a packaged chart with the same rules, output and exit codes as `check chart`. `chart.LoadArchive` takes `Chart.yaml` and `values.yaml` from the archive in memory, and the shared `report` does the rest, so the same files give the same report from an archive, a directory and a registry.

### check oci

`cargueiro check oci <registry/path/chart:tag>` checks a chart that is already in a registry, with the same rules, output and exit codes as `check chart`: only the source of `Chart.yaml` and `values.yaml` differs. `internal/oci` resolves the tag with the credentials it is given or anonymously, requires a Helm chart manifest with exactly one chart layer, reads that layer in full (at most 2 MB, verified against its size and digest), and `chart.LoadArchive` takes the two files from it. Reading the registry is untrusted input, so it is bounded. Every command that reads takes the credentials of `push` (`cmd.credentialFlags`), and they are asked for the host that is read. A failure to read the chart prints nothing on stdout and exits 1.

### list

`cargueiro list <registry/path/chart>` prints the versions of a chart that is in a registry, newest first. `internal/oci` reads every tag, anonymously or with credentials, following the registry's pages, and `cmd` turns each tag back into a version with `version.FromOCITag`. `version.Policy.SortNewestFirst` orders them: by `1XY.Z.W`, then by the upstream version after `+up`, then by the prerelease, where a release is newer than its prereleases. The numbers are compared with the semver library. The rank of the prerelease names is the order of `versions.prereleases` in `rules.yaml`, not an alphabetical one. The chart must be listed in `rules.yaml`, which says whether its versions have a `+up` part. A tag that is not a version that follows the rules is an error, and nothing is printed.

### stamp

`cargueiro stamp <chart-dir>` puts the final version and the `helm.sh/images` annotation on a chart before it is packaged. `internal/stamp` builds a plan that validates everything and writes nothing: the chart must be in `rules.yaml`, the version goes through the version policy, the chart must be for a Rancher version the new system supports, and the images in `values.yaml` become the annotation (`annotations.GenerateHelmImages`, which reuses the scan of the check commands). Only then does `Plan.Write` replace `Chart.yaml`, through a temporary file. `internal/chart` changes the version line and the annotation as text, so the rest of the file stays byte for byte. `--version` is required, and it is not compared with anything, so whoever gives it owns it. `stamp` never uses the network: `chart-version` works the version out. `--dry-run` prints `Plan.Diff` and writes nothing.

### chart-version

`cargueiro chart-version <chart-dir>` prints the final version of the next release of a chart, to give to `stamp --version`, and writes nothing. `internal/chartversion` works it out: the major comes from the `rancher-version` of the chart, the upstream part from its `appVersion`, and the release counter from the versions already released in the staging registry of the chart's edition, read the way `list` reads them (`version.Next`). It is the only place that reads that registry for a version; `stamp` reads nothing. A registry error, a tag that is not a version, or a version that is already released is an error.

With `--family`, `cmd` resolves the folders against the family in `rules.yaml` (`family.Resolve`, like `stamp --family`) and `chartversion.FamilyVersion` works the version out from the main chart only. It then reads the registries of the other charts, only to check that the latest version each of them has released is the one of the main chart, so that a family that drifted is refused.

### package

`cargueiro package <chart-dir>` makes the archive of a chart that was stamped before; it does not change the chart. It runs the check of `check chart` on the directory and builds nothing if the chart is not valid, nothing ignored. Then `internal/chart` packages it with Helm, the check of `check archive` runs on the archive, and the digest of each file is compared with the one in the directory (`internal/integrity`). An archive that is not valid, or that differs, is removed. The file lists come from `chart.DirManifest` and `chart.ArchiveManifest`, which read a chart the way Helm does: `.helmignore` applies, `Chart.yaml` is taken as the metadata because Helm writes it again, and a dependency, a directory or a packaged `.tgz`, is read as a chart of its own because Helm writes it as a directory. `integrity` itself only knows digests of files and manifests of names with digests, and how two of them differ. The digest of the archive file changes with the modification time of the files it was made from, so it is not compared between builds.

### check-pushed-dependencies

`cargueiro check-pushed-dependencies <chart-dir>` checks that the images a chart lists are in the staging images registry, so that a chart is never pushed before its images. `internal/annotations.HelmImages` reads the images of `helm.sh/images` as they are written, subchart images included, and `internal/imagecheck.Check` asks the registry for each one, once for an image that is listed twice and up to 8 at a time. It takes the lookup as a `Resolver`, so its tests need no network; `cmd` gives it `oci.ResolveDigestWithRetry`, which asks again on a network error or a registry that is busy, with the same patience as `push`, and not on a missing tag or a refusal. A chart with no `helm.sh/images` passes.

The registry is the host of `images.staging` in `rules.yaml`, and `--registry` takes only `host[:port]`: the images carry their own path, `rancher/...`, so a path would be taken twice and every image would be reported as missing. When every image is there the command prints their references in the order of the annotation; when some are not it prints nothing and fails with one error that lists all of them, sorted. It only looks that the image exists: not what is in it, nor its platforms.

### index

`cargueiro index --repo <dir>` builds `index.yaml` and `assets/<chart>/` of a charts repository from `entries/<chart>/<version>.yaml`. `internal/index.Write` works in an order that puts everything that needs no registry first, and writes nothing unless every step passed. `readEntries` reads each entry strictly, as Helm's index line plus `hide`, and needs the file to be called after its version, the folder after its chart, the chart to be in `rules.yaml`, and no version twice; the versions of a chart are ordered by `version.SortNewestFirst`, and `created` and `generated` are the zero time, so the same entries and archives give the same bytes. `readPublished` reads the committed `index.yaml` strictly and `archiveRefs` lists `assets/<chart>/<chart>-<version>.tgz`, where anything else is an error. `State.Plan` compares the entries, the index and the archives and decides which versions to add and which to hide, or fails naming every version at fault; the table is in `docs/INDEX.md`. `archiveDigests` takes the sha256 of every archive on disk, `checkArchivesUnchanged` fails with the archive and both digests when a published one is not the one in the index, and `checkUnchanged` compares each published entry with its line, written as YAML. For the new versions `checkURLs` wants one URL, `oci://<repository>:<tag>@sha256:<digest>`, where the tag is the version written as the registry stores it (`version.ToOCITag`, a `+` as a `_`; the `version` of the entry keeps its `+`) and the repository is `Config.StagingRepository` (the same one `stamp` reads, `--registry` replaces it), `checkIcons` wants a logo that exists unless the chart is exempt, and `checkCreated` wants the date the chart was pushed, which `ship` took from the `org.opencontainers.image.created` annotation of the manifest (`oci.ManifestCreated`). `readEntry` keeps that date, so it never changes, and `generated` is the newest one among the versions that are listed (`newestCreated`). Only then `pullAdded` reads each archive by the digest its URL pins with `oci.PullArchive`, and `checkArchive` compares the whole `Chart.yaml` in it, read by `chart.ArchiveChartYAML`, with the entry, icon aside. `writeArchives` writes the archives through `fsutil.Batch`, then the index is written, and if that fails the archives are taken back. A version with `hide: true` is left out of `entries.visible`, which is the only way a line leaves the index. `Plan.Report` prints what was done, and `--dry-run` stops before the pull. The versions of the old system are read from `legacy/<chart>/<version>.yaml` by `readLegacy`, which also checks that each has the digest of its archive and one `oci://` URL, and `mergeLegacy` puts them among the entries of their chart. `readState` gives them to `State` as `Legacy`, so `Plan` adds them as `AddLegacy`, reported as `add legacy`, and fails for a version that is also an entry or has an archive. `Write` runs the checks of the URL, the icon and the date, and the pull, only for `Plan.Add`, so nothing is checked or pulled for a legacy version, and `checkUnchanged` still holds a published legacy line to what it was.

### import

`cargueiro import --source <dir> --repo <dir> --family <name> --minor <2.N>` brings the versions of the old system into `legacy/`, and with `--dry-run` it only reports what it would do. `importer.MakePlan` reads the `index.yaml` of the source with `index.ReadPublished`, so the strict reader that the repositories use also reads the real one. `importer.Select` takes the versions of the charts of the family whose chart major is the one of the minor in `rules.yaml` (105 for 2.10 up to 110 for 2.15), newest first, and refuses a minor that the new system makes charts for (`version.SupportedRancher`). A version that is in `legacy/` already, found with `index.LegacyRefs`, is not imported again: `isComplete` reads it with `index.ReadLegacyVersion` and looks for its archive with `index.HasArchive`, and it is left alone when the archive is there and its entry lists it first. Otherwise it goes to `Plan.Archive`, which is the backfill. For each of the others, and for those, `makeItem` fails if it is also an entry of the new system, reads its archive from the path the source's index gives, which must stay inside `assets/`, and compares its sha256 with the `digest` of that index, because that digest is what the registry is checked against; every version at fault is named. The reference it is pushed to is the staging repository of the chart, `--registry` replacing it, with the tag the registry stores (`version.ToOCITag`). `planLogos` finds the logos the versions name, on `file://assets/logos/` or on the address they were served from, and says which the source has and the repository does not, which are copied and never replace one, and which the source does not have either.

`importer.Run` is what a run without `--dry-run` does, through an `importer.Registry` that `cmd` makes with `importer.NewRegistry` and the credentials of the other commands: `Inspect`, which is `oci.FetchManifestInfo`, one request for the digests of a tag, and `Push`, which is the `oci.Pusher` that `push` uses, with its guard. `look` goes first and changes nothing: the archive must hold the chart and the version of its entry (`oci.ReadIdentity`), and the tag must not be in the registry with a chart layer other than the sha256 of the archive, which is named for every version and stops the run, so a version is never overwritten. A tag that has the archive is adopted. Then `copyLogo` copies the logos, never replacing one, and `importVersion` does each version: push it if it was not there, read the registry again to check that the chart layer is the archive, copy the archive with `index.CopyArchive`, and only then `writeEntry`, which writes `legacy/<chart>/<version>.yaml` through `fsutil.Batch`, never replacing a file: the entry of the source index as it is, with two URLs, `index.ArchiveName` of the version and `oci://<reference>@<digest of the manifest>`. `CopyArchive` does nothing when the archive is there already and never replaces a file. The entry is the last thing done for a version, so a run that stops is run again, and a version that was pushed and has no entry is adopted. The versions are done one after the other, and the first failure stops the run, with what was done reported.

`Plan.Archive` is done after them by `backfill`, which needs no registry: `index.CopyArchive`, and then `index.AddArchiveURL`. That is the one place a legacy entry changes, and it changes only by the line of the archive. `AddArchiveURL` reads the entry with `ReadLegacyVersion` and does nothing when it lists the archive. It requires the file to be what `yaml.Marshal` writes for the entry it holds, byte for byte, which all the entries that an import wrote are, and requires the file it would write to be the old one with only that line added. Either one failing is an error and the file is not touched. The file is replaced with `fsutil.ReplaceFile`, through a temporary file and a rename, which keeps its permissions and refuses a file that is not there, a folder or a link. The entry is the last thing done, so a run that stops is run again.

### legacy-import.sh

`tools/scripts/legacy-import.sh --repo <charts repository>` is the migration: it runs `cargueiro import` for every family and every Rancher minor of the old system and commits the result, one commit for each family, with all its minors in it. The families are the ones of `rules.yaml` whose charts are released from the `rancher-charts` edition, deprecated ones included, and the minors are the ones of its `majors` before the first Rancher the new system makes charts for (`NEW_SYSTEM_FROM`, the same number as `MinRancherMinor`), oldest first, so the lists are not written in the script. When a family got versions it commits `legacy/` and `assets/`, the archives and the logos, as `legacy: import <family>`, with the number of versions of each minor in the message, and only those paths. After the last family it runs `cargueiro index`, which needs no registry for legacy versions, and commits `index.yaml`; `--no-index` leaves that out. It ends by running `import --dry-run` for every family and minor, which must all say there is nothing to import.

It can be run again at any point. A family that is done has nothing to import, so it gets no commit, and a tag that the registry has is adopted by `import`. It stops at the first failure, saying which family and minor, and leaves what that family did in the working tree, uncommitted, because the next run finishes it and commits it. It refuses to start when the repository has changes outside `legacy/`, `assets/` and `index.yaml`, so that a commit only has imported versions. `--dry-run` reports the versions of each family and minor and changes nothing, `--family` limits it to some families, `--registry` and `--plain-http` are the ones of `import`, and the credentials are the ones cargueiro reads. The commits use the git identity that is configured.

The old system is read from `release-v2.15` of `rancher/charts`, its `index.yaml` and `assets/`. Without `--source` the script clones that branch itself (`--source-url` and `--source-branch` change where from), with only those paths checked out and only the latest commit, which it fetches again on every run, so the migration reads what the branch has at that moment and nothing is pinned. The clone is kept in `$RUNNER_TEMP/legacy-source` when that is set, as it is in a workflow, and in `$XDG_CACHE_HOME/cargueiro/legacy-source` (`~/.cache/cargueiro`) otherwise, so the same command runs on a laptop and in a workflow, and `--source-cache` puts it elsewhere. `--source <dir>` uses a checkout that is already there and clones nothing, which is what a test of a fork or of an old state needs.

The script reads `rules.yaml` from the repository it is in, or from `--rules`, so a repository that runs it from a release takes the script and the `rules.yaml` of the same tag, for example from `raw.githubusercontent.com/rancher/cargueiro/<tag>/`. `legacy-import_test.sh` runs it with a fake `cargueiro` and a real git repository: the families and the minors it reads, the commits, a second run that does nothing, a new version that gives only its family a commit, a failure that is finished by the next run, the clone of the old system (only its two paths, the branch asked for, the latest commit on a second run, and where it is kept), the refusal on a dirty repository, `--family`, `--no-index` and the check that nothing is left. `tests/importing` runs it with the real binary and the local registry.

### withdraw

`cargueiro withdraw entries/<chart>/<version>.yaml` is `index.Withdraw`, which marks a published version as withdrawn. The repository is the folder that holds `entries/`, found from the path (`entryPath`), so a path under `legacy/` is not an entry and is refused. The entry is read with `readEntry`, as `index` reads it, and must hold the chart and version its path says. The version must be in the `index.yaml` of that repository (`ReadPublished`), because only a published version can be withdrawn, and one that is withdrawn already is refused. It then adds `withdrawn: true` to the text of the file, with a newline first when the file has none, and replaces the file whole through a temporary file in the same folder, so it keeps its mode. It never touches `index.yaml` or `assets/`: the next `index` run takes the version out, and `release` skips it. `--dry-run` does every check and writes nothing. `--family` is `index.WithdrawFamily`: the family of the chart of the path comes from `rules.yaml` (`Config.Find`, then `Config.Family`), and the entries of its charts are the ones at the same version in the same repository. Every entry is checked first (`checkWithdraw`) and the error names each one that is refused, so a family is withdrawn whole or not at all. Each repository is its own run, so a version that is in production is withdrawn there and in staging. `tests/indexing` runs it with the real binary, and then `index`.

### release

`cargueiro release --from <staging checkout> --repo <production checkout>` moves the new versions to production, and with `--legacy` the legacy ones. The two kinds never mix: a run reads the folder of its kind and not the other, in staging or in production. The legacy kind is described first, and the new kind after the legacy one, at the end of this section.

`--legacy` moves the legacy versions. `release.MakePlan` takes the versions that have an entry in the `legacy/` of staging, read by file name with `index.LegacyRefs`, and leaves out the ones production has in its `legacy/` or lists in its `index.yaml`, so what production has is what says a version is released. For each one it reads the URL of the entry, which pins the manifest in the staging registry as `oci://host/path/chart:tag@sha256:...`, and works out the destination, the production registry of the edition in `rules.yaml` (`Registries.ChartRepositories(edition)[1]`, or `--registry`) with the same tag. The source of a copy is the registry the entry says, never one that is configured. The entry is read by `legacyRegistryURL`, which takes the registry URL alone or the path of the archive of the version and then the registry URL, and names any other number or order of URLs. When the staging entry lists its archive, `makeItem` requires it in `assets/` of staging and puts its path in `Item.Archive`. It fails, naming every version at fault, for a version that is also an entry of the new system in production, or whose entry does not pin a manifest by its sha256. `Options.Families` limits the plan to the charts of some families (`inFamilies`, which takes their names from `rules.yaml`, and fails for a family it does not list): a release of everything copies more than a workflow run can do, so it is run a family at a time, and a version of another family is not even read.

`release.Run` handles each version on its own and keeps going after a failure, which is the difference with `import`, that stops: a run that is 98% done must not be lost for one error. The production registry is looked at first through `Registry.Inspect`. A tag that is not there is copied with `Registry.Copy`, which is `oci.Copy` behind the push guard, and read back, and its manifest digest must be the one of the entry. A tag with the same digest is adopted. A tag with another digest is a `Conflict`, left as it is and never replaced. Only a verified version gets its entry, written last with `fsutil.Batch`, which never replaces a file, so the entry in `legacy/` of production is complete and what was copied without an entry is adopted by the next run. `releaseVersion` copies `Item.Archive` with `index.CopyArchive` after the registry is checked and before `writeEntry`, which keeps the archive path where it is in the entry and changes only the registry URL, the last one. A version that production has in `legacy/` already is in `Plan.Archive` when the staging entry lists its archive and production has not got it in `assets/` or in its entry (`needsArchive`), and `archiveVersion` gives it the archive with `CopyArchive` and `index.AddArchiveURL`, as `import` does, with no registry. The logos that the versions use are copied before the versions, and a logo production has is never replaced. `Result.Summary` puts what did not go through last: `CONFLICT` for the tags with other content, which need a person, and `FAILED` for the ones a new run releases, and the command exits with 1 for either.

`oci.Copy` copies the manifest and what it names with `oras.Copy`, by the digest, so the destination tag names the same manifest, and checks it. Each side has its own credentials (`CopyOptions.From` and `.To`), and a copy that fails with a network error is tried again as `oci.Retry` says. The command reads the source credentials as the others do and the production ones from `--production-username` or `CARGUEIRO_PRODUCTION_USERNAME` and `CARGUEIRO_PRODUCTION_PASSWORD`; a release works between one registry and one registry. It writes `legacy/` and `assets/logos/` and leaves `index.yaml` to `cargueiro index`. Unit tests use a fake `Registry`; `tests/releasing` runs the real binary with a staging registry that asks for no password and a production one that does.

`release.MakeEntriesPlan` is the plan of the new versions. It reads the `entries/` of staging strictly (`readStagedEntries`: a file that is not `<version>.yaml`, or an entry that is not of its chart and version, is an error) and leaves out what production has in its `entries/` or lists in its `index.yaml`, and never looks at `legacy/`. A hidden version and a release candidate are not released and go to `Plan.Skipped` with their reason: a candidate is a version that ends in `-<name>.<number>` for a name of `versions.prereleases` that is not `rancher`, which is a flavor of a final version. The `helm.sh/images` annotation of each entry gives its `Image`s: `rancher/<name>:<tag>` goes from the staging images registry to the production one, both from `Registries.ImageRepositories()` or from `--staging-images-registry` and `--images-registry`; an image that is not of that form is an error that names the version, found before anything is copied.

`release.Run` does the same for a new version as for a legacy one, with three steps more, all before the chart is copied: the chart is read from staging and checked with `check.Chart` (`Registry.Validate`), and each image is made present (`releaseImage`). An image that production has is left as it is, whatever it holds, and counted as present; one that it does not have is copied by the digest of the staging one and read back, through `Guard.CheckImageRepository`, which only lets an image go to an images repository. Right after it is copied, `releaseSignatures` copies its signatures with `Registry.CopyImageSignatures`: a signature is a sigstore bundle that refers to the manifest, so the copy by digest does not bring it. `ociRegistry` counts the signatures in staging with `oci.CountSignatures`, which reads the referrers and the legacy `sha256-<hex>.sig` tag and counts only what is a signature, and copies them with the `SignatureCopier` it is given, which is `slsactl`'s `ImageAndSignature` and the one `charts-build-scripts` used, then counts again in production, so a copy that did nothing is an error. In the version of slsactl that cargueiro uses (v0.1.43) the copy is `crane.Copy` with no-clobber of the tag `sha256-<digest of the image>`, where a registry with no Referrers API keeps the list of what refers to the image, so it brings everything that tag lists, the SLSA provenance too, and it creates that tag and replaces nothing: a tag that is there is left as it is. A new version of slsactl can change that, so `tests/releasing` checks it. slsactl takes its credentials from the docker config, so the command gives it a config of its own, in a temporary folder, with the two pairs of the release (`useDockerConfig`), and removes it when the release ends. An image that production already has is never given signatures, and a failed copy fails the version with the command that copies them by hand. An image that is in neither registry fails the version. The entry is written from the bytes of the staging entry with its URL as the only change (`Item.Raw`), so nothing else of it can drift.

### audit

`cargueiro audit --repo <dir>` reports what is wrong in a charts repository, and writes nothing. `internal/audit.Run` reads the `index.yaml` once with `index.ReadPublished` into a `snapshot`, runs the checks that need nothing else (`localChecks`), calls `gather` to read the staging registry of each chart once for each version, at most `maxRequests` at a time, and then runs the checks that compare the two (`remoteChecks`). Each check is a function of the snapshot in one file of its own, `checkURLs`, `checkManifests` and `checkArchives`, that returns a sentence about what it looked at and an error that joins every problem it found, so none of them stops at the first. `runCheck` makes the `Result` of it: `Valid` and `NoError` when it passed, and when the repository could not be read, the reason and `Valid` false for every check. `gather` reads where `Config.StagingRepository` says (`--registry` replaces it), never where the url says, with `oci.FetchManifestInfo`, which asks for the manifest by its tag once, checks the bytes against the digest the registry gave (`readManifest`) and returns that digest and the one of the chart layer, without downloading the layer. A read that failed is kept in the snapshot, and a missing tag matches `oci.ErrNotFound`: `checkManifests` reports it, and `checkArchives` leaves such a version to it. `Options.Fetch` replaces the read in tests. `cmd` prints the report as text or JSON and returns an error, so the exit code is 1, when `Report.Valid` is false. `read` leaves out the versions that `index.LegacyRefs` finds in `legacy/`, which it takes from the names of the files, so a legacy version is not read from the registry, not held to the URL of its chart, and not counted, unless `Options.Legacy` is set (`--legacy`): then they are audited like any other, which a repository that only has legacy versions, such as production, needs. `Options.Production` (`--production`) makes the snapshot take the production repository of each chart from the rules, `Config.ProductionRepository`, instead of the staging one, for the URL check and the reads; `snapshot.repository` is the one place that chooses.

### ship

`cargueiro ship <registry/path/chart:tag> --repo <dir>` leaves the entry and the logo of a chart that is in a registry in a checkout of the charts repository. `cmd` first has `internal/checkout` verify the checkout, by running `git` for reads only: the root of a checkout that has a remote, on `staging` (or `--branch`), with nothing uncommitted, following that branch, and at the latest commit that `git ls-remote` gives for it, which does not need a fetch. Each failure says what to do about it, and a password in the address of a remote is never printed. Then `internal/ship.Prepare` works out a `Shipment` and writes nothing: `oci.ResolveDigest` turns the tag into the digest of the manifest, `oci.PullArchive` reads the archive by that digest, so the chart and the digest cannot disagree, and `check.Chart` applies the rules, as `check oci` does. A chart that fails is an `InvalidChartError`, which `cmd` prints as the same report. The icon is made local: an exempt chart (`crd`, `extra`, or `icon: skip` in `rules.yaml`) keeps it, any other uses the logo the repository has or the one `FetchLogo` downloads, whose extension comes from a fixed list of content types and which is at most 1 MiB, what Rancher reads. `BuildEntry` edits the text of `Chart.yaml` (`chart.SetIcon`, and a `urls` item at the end) and refuses what `index` would not read. `Shipment.Write` writes the entry and the logo through `fsutil.Batch`, both or neither, and replaces nothing. `ship` writes neither the index nor `assets/<chart>/`: `index` does that, by pulling the archive the URL of the entry pins. `--dry-run` prints the same files and writes nothing.

### helm.sh/images

The `helm.sh/images` annotation follows [Helm HIP-15](https://github.com/helm/community/blob/main/hips/hip-0015.md), a draft, and adds Rancher policy on top. `ValidateHelmImages(annotations, values, dependencies)` is meant to run for every kind, next to the kind's own validator, and takes the parsed `Chart.yaml` annotations, `values.yaml`, and the chart's subcharts under `charts/` (`chart.Files.Dependencies`, read recursively). A chart whose `values.yaml`, and whose subcharts' `values.yaml`, have no images needs no annotation.

| Rule | Source |
|------|--------|
| The value is a YAML list; each entry has a `name` and an `image`; other properties are allowed | HIP-15 |
| `dependency` is optional and names the subchart an image belongs to | HIP-15 |
| `name` is not reused for a different image; it may repeat for two tags of the same repository, as HIP-15's own Kafka example does | Rancher policy |
| `image` is written `repository:tag` | Rancher policy (HIP-15 only says "a location") |
| An image in `values.yaml` is a map with a `repository` key. It needs a non-empty string `repository` and `tag` (quote a numeric tag: `tag: 1.10` is rejected); both empty means no image | Rancher policy |
| A string value under any key, including one called `image`, is not an image and is ignored | Rancher policy |
| Every image in `values.yaml` and in every subchart's `values.yaml` is listed in the annotation, compared as `repository:tag` | Rancher policy |
| An entry that is not in `values.yaml` or a subchart's has a non-empty `dependency`, whose value is not checked | Rancher policy |

The `registry` key beside a `repository` in `values.yaml` is never part of a comparison, because the release process switches it between registries. An annotation image is compared as written, so `registry.suse.com/rancher/a:1` does not match `repository: rancher/a` with `tag: "1"`.

An image found in a subchart's `values.yaml` is named the same way a top-level one is (`GenerateHelmImages`), and gets a `dependency` naming the subchart it came from: its own chart name (from its `Chart.yaml`, not the name of its directory or `.tgz`), or `parent/child` for one nested further in. A subchart is read recursively, whether it is a directory or a packaged `.tgz`, in a source directory (`chart.Load`) or inside a chart archive (`chart.LoadArchive`, used by `check archive` and `check oci`), so the same chart gives the same `Dependencies`, and the same `helm.sh/images` checks, wherever it is read from. A `.tgz` inside another `.tgz` is never read, because Helm always writes a dependency as a directory when it packages a chart.

Known limits: a chart repository URL under a `repository` key is read as an image, and `repo@sha256:...` passes the image format. A subchart's `alias` in the parent's `Chart.yaml` `dependencies` list is not used; the `dependency` is always the subchart's own name.

## Linting

`.golangci.yml` is the single source of truth. Every runner (editor, agent hook, CI) uses the same config and the same pinned golangci-lint version from `mise.toml`.

| Runner | How |
|--------|-----|
| Local | `make lint` / `make fmt` |
| Editor (VSCode) | `go.lintTool: golangci-lint-v2`, picks up `.golangci.yml` |
| Agent hook | `tools/scripts/lint-hook.sh`, runs after every `.go` edit |
| CI (GHA) | `jdx/mise-action`, reads the same `mise.toml` |

### Version pinning

The version lives once, in `mise.toml` (`golangci-lint = "2.15.0"`). `make lint` and `make fmt` call `golangci-lint` from `PATH`, so they use whatever mise provides. To upgrade, change that line and run `mise install`.

The pinned binary is a prebuilt release built with a specific Go version. If `go.mod` moves to a newer Go minor before golangci-lint publishes a matching build, `make lint` fails with "the Go language version used to build golangci-lint is lower than the targeted Go version". Bump golangci-lint, or install it from source with mise's `go:` backend (`"go:github.com/golangci/golangci-lint/v2/cmd/golangci-lint"`).

### Linters

Uber's minimum set (`errcheck`, `goimports`, `revive`, `govet`, `staticcheck`) plus linters for the remaining [Uber Go Style Guide](https://github.com/uber-go/guide/blob/master/style.md) rules: `gochecknoinits`, `gochecknoglobals`, `errname`, `exhaustive`, `forcetypeassert`, `errorlint`, `predeclared`.

Suppress a finding only with a reason: `//nolint:gochecknoglobals // set via ldflags`.

### Agent hook

A `PostToolUse` hook on `Edit|Write|MultiEdit` runs `tools/scripts/lint-hook.sh`:

1. Reads the edited path from the hook's stdin JSON and skips non-`.go` files.
2. Runs `make fmt`, then lints only the edited package (`./<dir>`).
3. On findings, prints them to stderr and exits `2`, so the agent sees them and fixes them.

The script is committed. The hook registration lives in `.claude/settings.json`, which is gitignored, so each developer registers it locally:

```json
{
  "hooks": {
    "PostToolUse": [
      {
        "matcher": "Edit|Write|MultiEdit",
        "hooks": [{ "type": "command", "command": "tools/scripts/lint-hook.sh" }]
      }
    ]
  }
}
```

The hook is fast local feedback only. CI is the enforcing check.

## Command documentation

Each command is documented once, in `cmd/docs/<command>.md`. That file feeds `cargueiro <command> --help` and the commands table in `README.md`.

Layout of a command doc:

````markdown
# <command>

<first paragraph: short description>

<long description>

## Examples

```
cargueiro <command> ...
```
````

Flags stay defined in Go and show up in `--help` automatically. Mention each local flag (for example `--output-dir`) in the doc; a test fails if one is missing.

After changing a doc, run `make docs` to refresh the README table. `make test` fails if the table is stale, if a command has no doc, or if a doc has no command.

## Editor (VSCode)

The `settings.json` and `launch.json` to test, lint and debug from VSCode with the tools that mise pins are in [`DEV_ENV.md`](DEV_ENV.md).

## Testing

| Target | What it runs |
|--------|--------------|
| `make test-unit` | Unit tests (`go test -race ./...`), no external tools |
| `make test-e2e` | E2E tests under `tests/` (`-tags e2e`), against the real binary |
| `make test` | Both |
| `make test-release` | Builds every release target (`make release-build`), then checks the binaries (`-tags release`). Not part of `make test`, because a cross-build is slow |

E2E tests build `bin/cargueiro` themselves (or use the binary in `CARGUEIRO_BIN`) and run it as a black box.

`tests/packaging` packages the real SUSE fleet charts in `tests/data/charts/fleet` and compares three archives per chart by content (mode, owner, size, sha256 per file; gzip headers and mtimes ignored): the one built by cargueiro, the one built by the `helm` CLI, and the one published in `rancher/charts`. It needs the `helm` CLI from `mise.toml` on `PATH`, at the same version as `helm.sh/helm/v4` in `go.mod`; a test fails with a clear message if it is not.

`tests/pushing` pushes the published fleet archives to the local registries over HTTP and over TLS with a self-signed CA, then pulls them back with the `helm` CLI and compares the bytes. Each test logs in first, because `push` has no transport flags. It also covers a wrong explicit password, a push without any login, a corrupt archive, and `package` followed by `push`.

`tests/login` logs in and out of the local registries over HTTP and TLS and checks what `push` does with what was saved: a second login is refused until logout, explicit credentials win, a wrong password saves nothing, logout forgets everything, and the file is private.

`tests/checking` runs `check chart`, `check archive` and `check oci` on real SUSE charts and checks the exact output; `check oci` is run against the local registry that asks for no password, after pushing the charts to it, and its report must equal the one for the source directory. The fleet charts pass. `rancher-monitoring` (the largest `values.yaml`), `rancher-monitoring-crd`, `longhorn`, `rancher-webhook` and `system-upgrade-controller` fail, because they carry no `helm.sh/images` annotation, and `longhorn` and `rancher-webhook` also have a `kube-version` without both bounds. Their fixtures keep only `Chart.yaml` and `values.yaml`, the two files `check` reads. It also covers the text output and every case that prints nothing on stdout.

`tests/stamping` runs `stamp` on copies of two charts as their upstream keeps them, and follows the result through `check chart`, `package` and `check archive`. It also checks that `stamp` refuses to run without a version and never uses the network, behind a dead proxy.

`tests/versioning` follows a chart through its releases against the local registry that asks for no password: `chart-version` works out each version, `stamp`, `package` and `push` release it, and the next one must follow, for a first version, the candidates and the final of an upstream version, and the next upstream version. The same is done for the fleet family, whose version is the one of its main chart, and for a family that drifted because its main chart was released alone. It also checks that nothing is written, and the errors that need no registry, behind a dead proxy.

`tests/pusheddependencies` runs `check-pushed-dependencies` against the local registry that asks for no password, with images that the test pushes with oras under repositories no other run uses: every image is there, images that were never pushed are all reported together, the tag is what is looked for, an image of a subchart, an image by digest, and that the chart is not changed and the answer is the same twice. A registry that does not answer is left to the unit tests, because the retry takes minutes.

`tests/listing` builds its archives with the Helm CLI, because the versions it uses test the order and `package` refuses a version that does not match the `rancher-version` of the chart. It pushes real charts, with only the version changed, to the local registry that asks for no password, in an order that is not the right one, and checks that `list` puts them newest first, as text and JSON. It compares the tags with the ones the registry itself gives, and covers every case that prints nothing on stdout.

`tests/indexing` works on `tests/data/rancher-charts`, a charts repository of hand-written entries, logos and the expected `index.yaml`. The tests that do not pull use it as a repository that is already published: the committed index gets the digest of an empty archive, and every entry gets an empty archive of that name, because only the names and the digests are looked at. They cover each case of the table in `docs/INDEX.md`, withdrawing, an entry or an archive that changed, and the checks of the URL and the icon of a new version. The tests that pull build the chart of every entry with the Helm CLI, with the time of the files fixed so that the archive is the same on every run, push them to the local registry that asks for no password, and point each entry at what was pushed, with the manifest digest that `helm push` prints. They compare the result with the expected index, where each version has the digest of its archive and the URL it was pushed to, and check that a second run pulls nothing, by giving it a registry that does not exist.

`tests/indexing/audit_test.go` audits the repositories that those tests build, with the charts pushed to the same local registry: the repository that `index` wrote passes, and an url on another path, a digest that is not the archive's, a tag pushed again with other content and a registry without the versions each fail the check that owns them.

`tests/importing` makes a small checkout of the old system in each test, with real chart archives,  `import --dry-run` on it reports what it would do for two minors, with the logos to copy and the ones that are missing, writes nothing and leaves what is in `legacy/` alone, and refuses an archive that is not the one of the index, naming the version. Without `--dry-run` it pushes to the local registry that asks for no password, and the entry pins the manifest that the registry answers for the tag; `index` then lists the legacy versions without any registry and `audit` leaves them out; a second run has nothing to import; entries that are lost are adopted from the registry without pushing again; and a tag that has other content is refused, with nothing written. The real `release-v2.15` is not in the repository: the same command was run on it with and without `--dry-run`, and gives the 1,635 versions of 2.10 to 2.15.

`tests/shipping` makes a chart the way a chart owner does, with `stamp`, `package` and `push` to the local registry that asks for no password, and ships it with `ship` into a real git checkout built like the staging branch of `rancher/charts`: a clone of a bare repository with an empty `index.yaml`, in `harness.ChartsCheckout`. A small web server in the test serves the logo. It then runs `index` on what `ship` wrote, to show that the two commands agree. It covers an entry that is never replaced once merged, a logo the repository already has, a logo that answers 404, a version that is not in the registry, an exempt chart, a dry run, another branch, and every way the checkout can be wrong: uncommitted changes, a commit not pushed, behind the remote, another branch, no upstream, no remote and not a checkout.

Test data is committed by hand, never fetched by a script. See the `PROVENANCE.md` next to each chart in `tests/data/charts/` for where it came from. Nothing under `tests/` is embedded in the binary.

## Local registries

E2E tests use three throwaway `registry:2` containers, all bound to `127.0.0.1` only. Two require basic auth, like the production registries, and are used by `push`. The third needs no password and is used by the commands that read anonymously, such as `check oci`:

| Name | Address | Transport |
|------|---------|-----------|
| `cargueiro-registry` | `127.0.0.1:5050` | HTTP |
| `cargueiro-registry-tls` | `127.0.0.1:5051` | HTTPS, self-signed CA |
| `cargueiro-registry-open` | `127.0.0.1:5052` | HTTP, no password |

Credentials of the first two: `admin` / `cargueiro-test`. They are test-only; the htpasswd file is `tests/data/registry/htpasswd`.

```
make registry-up       # start them (needs a running Docker daemon)
make registry-down     # stop and remove them
make registry-status   # are they up? prints the credentials and the login commands
```

`make test-e2e` starts them and stops them again, even when tests fail. Run `make registry-up` yourself to run a single e2e test from the editor or with `go test -tags e2e`; the tests fail with a hint if the registries are not reachable.

The TLS certificates are generated by `tests/gencerts` on every `make registry-up` into `.tmp/registry/certs/` (gitignored); `ca.crt` there is the CA to save with `registry login --ca-file`. The registry image is pinned in the `Makefile` (`REGISTRY_IMAGE`) and the ports can be overridden (`REGISTRY_PORT`, `REGISTRY_TLS_PORT`, and `CARGUEIRO_TEST_REGISTRY_HTTP` / `CARGUEIRO_TEST_REGISTRY_TLS` for the tests). Port 5000 is deliberately not used.

To use them by hand, log in first. Only one login is kept, so log out before switching registries:

```
echo cargueiro-test | cargueiro registry login 127.0.0.1:5050 --username admin --password-stdin --plain-http
echo cargueiro-test | cargueiro registry login 127.0.0.1:5051 --username admin --password-stdin --ca-file .tmp/registry/certs/ca.crt
```

After that, `push` needs no credentials and no transport flags. How login works is described in `cmd/docs/registry-login.md`. The `helm` CLI needs its own `--plain-http` or `--ca-file`. Chart versions containing `+` are stored with `_` in the tag (`110.0.3_up0.16.3`).

E2E tests run every command with its own throwaway `CARGUEIRO_CONFIG_DIR`, so they never read or write your real saved login.

## Before pushing

```
make test
make vet
make lint
```
