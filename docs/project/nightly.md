# Nightly snapshots

[![Nightly snapshot](https://github.com/Open-MBEE/OpenSysML/actions/workflows/nightly.yml/badge.svg?branch=develop)](https://github.com/Open-MBEE/OpenSysML/actions/workflows/nightly.yml)

Every night the newest green commit on `develop` is built into the same binaries,
WebAssembly assets and Python distribution a release ships, plus the npm packages, and
published as the prerelease **`nightly-<yyyymmdd>-<commit>`**, kept for 14 days, with
**[`nightly`](https://github.com/Open-MBEE/OpenSysML/releases/tag/nightly)** as the moving
alias of the newest night. The Python, Node and .NET clients built from the same commit go to
PyPI, npm and NuGet as development versions. It is a development build: what a change looks like the day
it lands, before the next stable release
([latest](https://github.com/Open-MBEE/OpenSysML/releases/latest), installed as described in
the [install guide](../guide/01-install.md)) carries it.

| | Where |
|---|---|
| The newest snapshot | [github.com/Open-MBEE/OpenSysML/releases/tag/nightly](https://github.com/Open-MBEE/OpenSysML/releases/tag/nightly) — assets, the commit it was built from, and a line per unreleased changelog entry it contains |
| The last 14 nights | the [releases page](https://github.com/Open-MBEE/OpenSysML/releases?q=nightly-&expanded=true), one `nightly-<yyyymmdd>-<commit>` prerelease each |
| The Python client | [PyPI](https://pypi.org/project/opensysml/#history), as `opensysml` `<next>.dev<yyyymmdd>` versions; `pip install opensysml` ignores them |
| The Node client | [npm](https://www.npmjs.com/package/@openmbee/opensysml?activeTab=versions), as `<next>-nightly.<yyyymmdd>.g<commit>` versions under the `nightly` dist-tag; `latest` is the stable release |
| The .NET client | [nuget.org](https://www.nuget.org/packages/OpenMBEE.OpenSysML#versions-body-tab), as `<next>-nightly.<yyyymmdd>.g<commit>` pre-releases of `OpenMBEE.OpenSysML` and its eight sibling packages; a stable install never selects one |
| Whether last night's run passed | the badge above, and the [workflow runs](https://github.com/Open-MBEE/OpenSysML/actions/workflows/nightly.yml) |
| What has landed since the last release | [`develop`'s changelog fragments](https://github.com/Open-MBEE/OpenSysML/tree/develop/changes/unreleased), or the compare link in the release notes |

## What a snapshot is

- **Built from the newest green `develop` commit.** The workflow walks `develop`'s own
  commits (its first-parent history, one per merged pull request) from the head and takes the
  first whose CircleCI `build-test` workflow — the Go suite, the
  corpus gates and the client tests, or the coverage and scan jobs alone on a commit
  the merge queue already proved (`verify-tree`) — passed. The merge queue runs the queue tier
  (no race detector over the `examples/` sweeps, which walk the construct-cover subset); the
  full tier runs over develop's head every night at 12:07 UTC
  ([`.github/workflows/full-scan.yml`](../../.github/workflows/full-scan.yml), which dispatches
  `pr.yml` with `tier=full` unless the head already has a full-tier run), and its `Build and
  test` check lands on that commit — see
  [CONTRIBUTING.md § GitHub Actions](../../CONTRIBUTING.md#github-actions). A red head is skipped, so a snapshot can be a
  few commits behind `develop`; the release notes name the commit and link the
  compare against the last stable tag. The walk ends at the commit the current snapshot was
  built from, so the snapshot never moves backwards, and a green commit that predates
  `scripts/build-release-artifacts.sh`, `client/python/scripts/snapshot_version.py` or
  `.github/actions/pip-install`, which installs the build's Python tooling, is
  skipped, since the workflow cannot build it.
  Snapshots built from commits predating the WASM build do not include WebAssembly assets.
- **Kept for 14 days, under two names.** Each night publishes its own prerelease,
  `nightly-<yyyymmdd>-<commit>`, and recreates the alias `nightly` at the same commit with
  the same assets. A link to `releases/tag/nightly` always names the newest night; a link to
  an asset of a particular night is stable under that night's own tag until the workflow
  deletes it, tag and all, 14 days after it was published. The client packages pin the
  night they were built from by its own tag, so they keep working for those 14 days
  however many nights follow. A night on which no commit newer than the snapshot is green
  publishes nothing and the previous snapshot stands; the night the alias stands at is
  never deleted, however old.
- **Never the latest release.** Every snapshot is a prerelease and is not marked latest, so
  `releases/latest`, `go install …@latest`, the Homebrew tap and the Windows installer all
  keep following the stable `v*` line. On PyPI the snapshot is a development version, which
  `pip install opensysml` skips unless asked for it by exact version or with `--pre`; on npm
  it is published under the `nightly` dist-tag, and `latest` stays where the release left
  it. Maven Central and crates.io get no snapshot at all. Nothing on the stable release
  path changes because a snapshot exists.
- **Identified by its version.** Every binary reports `nightly-<yyyymmdd>-<commit>` from
  `--version`, with the commit and build time on the following lines, and the release title
  and tag carry the same string; the VS Code extension shows it after the clients' development
  version. The clients report the development version of the release the snapshot leads to —
  `0.9.3.dev20261006` from `opensysml.__version__`, `0.9.3-nightly.20261006.gabc1234` from
  the npm manifest — whose date and commit name the night. Quote it when reporting a
  problem.

## What it contains

The assets are the ones a stable release ships, laid out the same way (see
[the release procedure's asset list](releasing.md#what-circleci-publishes)):

- `opensysml-<os>-<arch>.tar.gz` (`.zip` on Windows) — `sysml` and `sysml-lsp` under their
  plain names, with their manual pages, for linux/amd64, linux/arm64, darwin/amd64,
  darwin/arm64 and windows/amd64;
- `sysml-<os>-<arch>.tar.gz` and `sysml-lsp-<os>-<arch>.tar.gz` — each binary on its own;
- `sysml-grpc-<os>-<arch>` with a `.sha256` sidecar — the gRPC service, raw;
- `wasm/sysml-wasm.wasm`, `wasm/sysml-prod.wasm.gz`, their Brotli forms
  (`sysml-wasm.wasm.br`, `sysml-prod.wasm.br`) and `wasm/wasm_exec.js` with `.sha256`
  sidecars — the combined WebAssembly module, the gzip-compressed browser build of
  the `sysml` REPL and the matching Go runtime;
- `opensysml-<version>-py3-none-any.whl` and `opensysml-<version>.tar.gz` — the Python
  client, the same files published to PyPI, with that night's `sysml-grpc` digests pinned
  inside;
- `SHA256SUMS.txt` over all of the above and its cosign bundle `SHA256SUMS.txt.bundle`.

The nightly checksum manifest is cosign-signed; nightly assets do not have SLSA
provenance, just like the other assets in the snapshot.

And the VS Code extension, which a stable release ships under the same name:

- `opensysml.vsix` — the [VS Code extension](../guide/08-editors.md#vs-code) packaged
  from the same commit (as `make vscode-package` does). The extension is side-loaded rather than
  published to a marketplace, so a release's asset or a snapshot's is where a build of it is picked up. Its
  version is the clients' development version with the snapshot version appended as the
  pre-release part — `0.9.3-nightly-<yyyymmdd>-<commit>` — so VS Code tells one night's build
  from the next, installs a later night over an earlier one without `--force`, ranks every
  night above the `0.9.2` it builds on, and ranks the stable `0.9.3` above them all when it
  ships. It is in `SHA256SUMS.txt` with the rest.

The npm packages are not release assets: the fourteen tarballs go to the registry, where npm
verifies them against the registry's integrity hashes and the provenance the workflow signs.

Two more a stable release ships as well, under the same names, built in the same job around
the five `sysml-grpc` the night just built and listed in `SHA256SUMS.txt` before it is
checked and signed (the [downloads page](../downloads.md#editor-plugins) links them):

- `Magic_MDK.zip` — the [Cameo plugin](../../editors/mdk/README.md) in its Resource Manager
  layout, built after the plugin's own suite ran against the night's service; the zip's
  `bin/DIGESTS` lists the digests the manifest lists for the five binaries. It is what
  `mvn -f editors/mdk/pom.xml -Dopensysml.version=<version> package` produces for a
  release, with the night's binaries in place of a release's (`-Dopensysml.binaries=<dir>`),
  versioned as the `.vsix` is — `0.9.3-nightly-<yyyymmdd>-<commit>` — and its descriptor's
  internal version places it above the previous release and below the one it leads to and
  that release's candidates, nights ordered by the day they were built (two nights of one
  day, a forced rebuild, rank equal);
- `syson-mdk-backend.jar` and `syson-mdk-frontend.tgz` — the SysON MDK backend jar and the
  `@openmbee/syson-mdk` frontend tarball (`npm pack`), the two pieces a
  [SysON build consumes](../../editors/syson/README.md). The backend is compiled against the
  repository's API stubs, as the PR gate compiles it; the jar and tarball carry the version
  the tree declares, not the snapshot's.

Both are left out, not failed, on a night whose commit predates the plugin's packaging (for
the Cameo plugin, its staging of binaries from a directory).

Not in a snapshot: the Windows installer, the Authenticode-signed Windows binaries, the
Homebrew formula, and the Maven and crates.io client packages. Those belong to the
stable release.

## Installing one

The archives install like a release's: unpack `opensysml-<os>-<arch>` and put `sysml` and
`sysml-lsp` on your `PATH`. On macOS, Gatekeeper treats a snapshot exactly as it treats a
direct release download — fetch it with `curl`, not a browser, and see
[macOS: Gatekeeper](../guide/01-install.md#macos-gatekeeper).

```bash
curl -fsSLO https://github.com/Open-MBEE/OpenSysML/releases/download/nightly/opensysml-linux-amd64.tar.gz
curl -fsSLO https://github.com/Open-MBEE/OpenSysML/releases/download/nightly/SHA256SUMS.txt
sha256sum -c --ignore-missing SHA256SUMS.txt
tar xzf opensysml-linux-amd64.tar.gz
./sysml --version
```

To hold on to a particular night, use its own tag in place of `nightly` in those URLs — the
version the binary prints is the tag.

The [install script](../guide/01-install.md#with-the-install-script) does the same for the
platform it runs on, into a directory of your choosing:

```bash
curl -fsSL https://opensysml.org/install.sh | sh -s -- --version nightly --bin-dir ~/opensysml-nightly
```
```powershell
irm https://opensysml.org/install.ps1 | iex   # after: $env:OPENSYSML_VERSION = 'nightly'
```

Keep a snapshot beside your installed release rather than over it: the version string tells
the two apart, and the release is the one to go back to when the snapshot breaks.

The extension installs from its `.vsix` and finds the snapshot's `sysml-lsp` on your `PATH`
or at the path `opensysml.server.path` names (a checkout's `bin/sysml-lsp` is found on its
own, see [the editors guide](../guide/08-editors.md#vs-code)):

```bash
curl -fsSLO https://github.com/Open-MBEE/OpenSysML/releases/download/nightly/opensysml.vsix
sha256sum -c --ignore-missing SHA256SUMS.txt
code --install-extension opensysml.vsix
```

VS Code installs a later night over an earlier one as an update, and the release the nights
lead to over the last of them. To go back to an earlier night, or from a snapshot to the
stable build of the extension it builds on, whose version is lower, add `--force`.

The Cameo plugin and the SysON pieces download and verify the same way (`Magic_MDK.zip`,
`syson-mdk-backend.jar`, `syson-mdk-frontend.tgz` in place of the `.vsix`); the
[downloads page](../downloads.md#editor-plugins) says how each is installed. Cameo's Resource
Manager, like VS Code, installs a later night over an earlier one and the release over the
last of them.

### The client packages

The clients are versioned as development builds of the release `develop` is heading for:
the release segment of the version the tree declares
(`client/python/opensysml/_version.py`, matched by `client/node/package.json`), bumped to
the next patch once that release is tagged, with the night appended. With `0.9.2` released
and declared, the night of 2026-10-06 built from commit `abc1234` is:

| | Version | Install |
|---|---|---|
| PyPI | `0.9.3.dev20261006` | `pip install opensysml==0.9.3.dev20261006` |
| npm | `0.9.3-nightly.20261006.gabc1234` | `npm install @openmbee/opensysml@nightly`, or that exact version |
| NuGet | `0.9.3-nightly.20261006.gabc1234` | `dotnet add package OpenMBEE.OpenSysML --version 0.9.3-nightly.20261006.gabc1234` |
| GitHub | `nightly-20261006-abc1234` | the release the packages were built with |

Every package version ranks below `0.9.3` and any `0.9.3` release candidate, so the next
release supersedes every snapshot before it. A NuGet pre-release is installed only by its exact
version or with `--prerelease`. `pip install opensysml` and
`pip install --upgrade opensysml` never select a development version — only an exact pin,
or `--pre`, does — and `npm install @openmbee/opensysml` installs `latest`, which no
snapshot moves. A PyPI version is immutable and the date is the version, so a day's first
snapshot of the Python client is the one PyPI keeps if the workflow is run again that day;
the npm version carries the commit, so a rerun publishes a new one under `nightly`.

Each package starts the `sysml-grpc` of its own night. The npm platform packages carry the
binaries, as they do for a release. The wheel pins the digests of that night's five
`sysml-grpc` assets under its `nightly-<yyyymmdd>-<commit>` tag, the same way a release's
wheel pins its release, so `opensysml.connect()` downloads and verifies the matching
service with no environment variables set — the pin, not the signed manifest, is what
admits it, since the nightly manifest is signed by the workflow's GitHub identity rather
than the CircleCI identity the client trusts for a release. That download stops working
when the night's release is deleted 14 days on; by then a newer snapshot exists, and a
`sysml-grpc` already cached stays in use. To pair an older snapshot of the client with
another service, put a `sysml-grpc` on your `PATH` or point `OPENSYSML_BINARY` at it, as
the [service guide](../clients/python/service.md) describes.

The nine NuGet packages are the ones a release publishes
([Releasing the .NET client to NuGet](releasing.md#releasing-the-net-client-to-nuget)), packed
from the night's binaries. The .NET client reads the night's release off its own version
(`0.9.3-nightly.20261006.gabc1234` was built with `nightly-20261006-abc1234`) and pins that
release's five digests, so it starts the `sysml-grpc` an `OpenMBEE.OpenSysML.Service` package
of the same version put beside the application, or downloads the night's while its release
exists.

Snapshots of the clients are for trying what has landed, not for depending on: the next
night's build may change behavior without a changelog entry, and a published snapshot is
never republished or fixed in place. Pin the exact version in a lockfile only for as long
as you mean to.

## Verifying one

`SHA256SUMS.txt` is signed keylessly with cosign by the workflow that built the snapshot, so
a download can be checked back to that run. The identity is the workflow file on `develop`,
not the CircleCI identity a stable release is signed with:

```bash
cosign verify-blob SHA256SUMS.txt --bundle SHA256SUMS.txt.bundle \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity https://github.com/Open-MBEE/OpenSysML/.github/workflows/nightly.yml@refs/heads/develop
sha256sum -c --ignore-missing SHA256SUMS.txt
```

The wheel and sdist on PyPI are the files in that manifest, so a downloaded wheel checks the
same way. The npm packages carry provenance attestations signed from the same workflow run,
which `npm audit signatures` verifies.

## What to expect

A snapshot passed the same suite a release does before it was built, but it has not been
through the [pre-tag gate](releasing.md#before-tagging):
no performance record, no recount of the figures a release quotes, no adjudication of what
moved. Behavior can change between nights without a changelog entry until the fragment for it
lands, and a snapshot may carry a defect the next night's build fixes. Report one as an issue naming
the `nightly-…` version it printed; a snapshot never becomes a release, so nothing is
re-published under its name.

## How it is produced

The same workflow runs the dependency audits over `develop` every night, in a job of its
own that needs no snapshot: `make vulncheck`, `make audit-npm`, `make audit-python`,
`make audit-rust` and `make audit-java`, the five `make audit` runs and every pull request's
CI runs on the paths it changes (see
[CONTRIBUTING.md § CI/CD](../../CONTRIBUTING.md#cicd)). An advisory published against an
unchanged `develop` therefore fails the next night's run, and each audit runs even when an
earlier one failed, so one night reports every tree. The publish job needs the audit job, so a
night whose audit fails publishes nothing: no snapshot ships a known vulnerability.

[`.github/workflows/nightly.yml`](../../.github/workflows/nightly.yml)
runs at 08:23 UTC and on demand (`workflow_dispatch`, with a `force` input that publishes
the same commit again as a new night, under today's date — for instance after the workflow
itself changed). A night already published, the same commit under the same date, is never
rebuilt, forced or not: the packages on PyPI and npm pin the digests of its binaries, which
a rebuild would not reproduce byte for byte, so the run publishes nothing. To retry a
night's PyPI or npm publication, re-run the failed jobs of the run that published it; they
publish from the night's release and the tarballs that run kept. The workflow picks the commit as described
above and, in one job, derives the versions with the commit's own
[`client/python/scripts/snapshot_version.py`](../../client/python/scripts/snapshot_version.py)
and stamps them into the checkout's `_version.py` and `package.json` (nothing is
committed); builds the assets with
[`scripts/build-release-artifacts.sh`](../../scripts/build-release-artifacts.sh)
— the same targets, platforms, layout and version check as the CircleCI `build-release`
job; packages the VS Code extension with its own `npm run package` stamped with the
clients' development version and the snapshot version (not through the Makefile, which the
older selected commit may lack the knob for) and checks the `.vsix` carries them; pins the digests of the `sysml-grpc` binaries
it just built under the night's tag in the wheel's table with
`pin_release_checksums.py --from-binaries`, builds the wheel and sdist, and checks the
installed wheel reports the snapshot version, names the night's release as the one it was
built against and pins all five digests, as the release pipeline checks a release's wheel;
builds the platform and WASM packages from the same binaries and packs all fourteen npm
tarballs; builds, tests and packages the Cameo plugin around the night's five `sysml-grpc`
(checking the zip's `DIGESTS` against the manifest) and the SysON backend jar and frontend
tarball, listing the three in the manifest; signs the manifest, which now lists the wheel and
the plugins, with its own GitHub OIDC identity; keeps the tarballs as workflow artifacts; and publishes the per-night release
with the repository's own `GITHUB_TOKEN`, at a tag it pushes with git first: the Releases API refuses that token a new tag
at a commit that itself changes a workflow file. Three further jobs publish the clients, and
a last job, once all three have succeeded, recreates the
alias at the same commit from the night's own assets, title and notes, then deletes the
per-night releases published more than 14 days ago: a night whose PyPI, npm or NuGet upload fails
keeps its per-night release, but the alias stays at the previous night and nothing is pruned
until the failed jobs are re-run. Of the three client jobs, one
runs [`release-pypi.yml`](../../.github/workflows/release-pypi.yml) on the night's tag and
waits for it: that workflow takes the wheel, sdist and kernel package from the release,
checks them against the manifest and publishes them to PyPI as it does a stable release's
([Releasing opensysml to PyPI](releasing.md#releasing-opensysml-to-pypi)) — so a snapshot
and a release name one publisher, PyPI marks no *Change of provenance* between them, and
an upload that fails fails the night. Another runs
[`release-nuget.yml`](../../.github/workflows/release-nuget.yml) on the night's tag the same
way: that workflow packs the nine .NET packages from the release's five `sysml-grpc`, checked
against the manifest the nightly signed, at the snapshot of the core version the night's wheel
carries, runs the packed client against the packaged service and publishes them
([Releasing the .NET client to NuGet](releasing.md#releasing-the-net-client-to-nuget)). The
packages are packed by the selected commit's own `pack-nuget.py`, so a green commit whose
script predates snapshots is passed over when the commit is picked. The third, in the `nightly` GitHub environment,
publishes the fourteen tarballs to npm under the `nightly` dist-tag — platform and WASM
packages first, then the client, `@openmbee/sysml-mcp` and its alias, as the release does —
and checks afterwards that `latest` still names the stable release. It skips a version the
registry already has rather than fail, since a version can never be replaced; the PyPI
workflow does the same
for a day's second snapshot, whose version is the first's. The release notes are generated: the commit, the count since
the last `v*` tag, the install lines for the packages, the verification commands, one linked
line per pull request merged since the previous snapshot (`python3 scripts/changelog.py
pull-requests <commit>`, read from the first-parent merge commits; since the last `v*` tag when
no snapshot precedes the commit), and one
line per unreleased changelog entry (`python3 scripts/changelog.py summary`) — the lead
sentence of each `changes/unreleased/` fragment as it stands at that commit.

There is no secret to configure. The releases are made with the repository's `GITHUB_TOKEN`,
and the registries accept a workflow's short-lived OIDC token through trusted publishing,
registered once by a maintainer:

- **PyPI** — nothing of the nightly's own: the Python distributions are published by
  `release-pypi.yml` in the `pypi` environment, the stable release's trusted publisher
  (see [Releasing](releasing.md#what-the-publication-needs)). An entry for `nightly.yml`,
  environment `nightly`, left from when the nightly uploaded them itself, is unused and
  can be removed.
- **NuGet** — nothing of the nightly's own either: the packages are published by
  `release-nuget.yml` in the `nuget` environment, under the trusted-publishing policy a
  release uses (see [Releasing](releasing.md#what-the-publication-needs-1)).
- **npm** — for each of the fourteen packages — `@openmbee/opensysml`, the five
  `@openmbee/opensysml-sysml-grpc-*` packages, `@openmbee/opensysml-wasm`,
  `@openmbee/sysml-mcp`, the five `@openmbee/sysml-mcp-*` packages and
  `@openmbee/opensysml-mcp` — open the package's settings on npmjs.com, choose GitHub
  Actions under *Trusted Publisher*, and enter organization `Open-MBEE`, repository
  `OpenSysML`, workflow filename `nightly.yml` and environment `nightly`. A package
  configured for trusted publishing still accepts the release's token publish from
  CircleCI. A package the job adds later needs the same entry once the release has created
  it: trusted publishing cannot create a package, and until the entry exists the job stops
  at that package with `404 Not Found - PUT`, after publishing the ones before it.
- **GitHub** — the `nightly` environment is created on the workflow's first run; nothing
  need be added to it. Protection rules on it (required reviewers, a wait timer) gate the
  npm job without affecting the GitHub release.

Until a publisher is registered, its job fails with the registry's authentication error
and nothing else changes: the release is already published by then, and the other registries'
jobs run on their own.

The `nightly` and `nightly-<yyyymmdd>-<commit>` tags are the only tags that are not versions.
The Makefile's default `VERSION` describes a checkout against `v*` tags only, so a fetched
snapshot tag does not turn a local build's version into `nightly-…`, and neither the CircleCI
`release` workflow (tags `v*`) nor the Windows signing workflow reacts to one.
