# Contributing to the OpenSysML MDK

Thank you for your interest in contributing to the OpenSysML Runtime Environment and Development
Kit (MDK). This document describes how to set up a
development environment, the standards a change is expected to meet, and how contributions are
reviewed and released.

## Development Setup

### Prerequisites

- Go 1.26 or later
- Git
- Make (recommended for build automation)

### Clone and Build

```bash
git clone https://github.com/Open-MBEE/OpenSysML.git
cd OpenSysML
make build  # builds bin/sysml, bin/sysml-lsp, bin/sysml-grpc, bin/sysml-jupyter-kernel and bin/sysml-mcp with version info
make test   # runs all tests
make lint   # runs staticcheck and gosec, as CI does

./scripts/download-training-examples.sh   # fetch the OMG training corpus
./scripts/download-pilot-corpora.sh       # fetch the three OMG pilot corpora
./scripts/download-spec-examples.sh       # extract the specification examples (needs pdftotext)
./scripts/download-pilot-library-xmi.sh   # fetch the pilot's XMI of the standard library
./scripts/download-pssm-suite.sh          # fetch the OMG PSSM test suite
./scripts/download-omg-json-schema.sh     # fetch the normative OMG SysML.json
```

The gates over those downloads (`tests/corpus/training_examples_test.go`,
`tests/corpus/pilot_corpora_test.go`, `tests/corpus/spec_examples_test.go`,
`tests/identity/pilot_library_xmi_test.go`, `tests/corpus/pssm_migration_test.go`)
skip while their corpus is absent, so run the six scripts once before trusting a local
`make test`; a corpus already at the pin is left alone. CI runs the scripts itself and sets
`OPENSYSML_REQUIRE_TRAINING_CORPUS=1`, `OPENSYSML_REQUIRE_PILOT_CORPORA=1`,
`OPENSYSML_REQUIRE_SPEC_EXAMPLES=1`, `OPENSYSML_REQUIRE_PILOT_LIBRARY_XMI=1`,
`OPENSYSML_REQUIRE_PSSM_SUITE=1` and `OPENSYSML_REQUIRE_OMG_JSON_SCHEMA=1`, which make a missing corpus a failure there instead of a skip;
an environment that sets any of them must run the matching script first. See
[docs/project/pilot-corpora.md](docs/project/pilot-corpora.md),
[docs/project/spec-examples.md](docs/project/spec-examples.md)
and [docs/project/pssm-migration.md](docs/project/pssm-migration.md).

## Development Workflow

For an implementation-focused tour of the core pipeline and practical recipes
for changing syntax, semantics, lowering, and runtime behavior, read
[DEVELOPING.md](DEVELOPING.md). It is repository-only developer documentation
and is not published on the website.

### Building

```bash
# Build all binaries with version info
make build

# Build specific binary
make build-sysml
make build-lsp
make build-grpc

# Build all WebAssembly commands for both targets; see docs/reference/wasm.md
make build-wasm

# Install to $GOBIN, or $GOPATH/bin when GOBIN is unset
make install

# Protobuf schema (api/proto/sysml.proto), all codegen driven by buf
make proto           # regenerate the Go, Python, TypeScript, Rust and C# stubs
make proto-buf       # Go stubs only (the Java client generates its classes at Maven build time)
make python-proto    # Python stubs only (needs grpcio-tools; PYTHON=... picks the interpreter)
make proto-lint      # lint the schema, as CI does
make proto-breaking  # reject wire-breaking changes against develop, as CI does

# Python gRPC bindings
make python-install  # install opensysml package
make python-test     # run Python binding tests

# Clean build artifacts
make clean
```

### Running Tests

```bash
# All tests (using Makefile)
make test

# All tests (direct)
go test ./...

# With coverage
go test -coverprofile=coverage.out ./...
go tool cover -html=coverage.out

# With race detector
go test -race ./...

# Short tests (faster, no race detector)
make test-short

# Specific package
go test ./internal/syntax/parser

# The WebAssembly gate: compiles and vets both wasm targets, links the commands
# and runs them under Node (docs/reference/wasm.md)
make wasm-check
```

**Parser-specific tests:** When modifying the parser, ensure the four-layer test contract passes:

1. **Conformance gate:** `go test -run TestStdlibConformance ./internal/workspace/libs`
2. **Golden ASTs:** `go test -run TestGolden ./tests/parser`
3. **Negative tests:** `go test -run TestNegative ./tests/parser ./internal/syntax/parser`
4. **Update goldens** (after intentional changes): `go test -run TestGolden -update ./tests/parser`

See [docs/internals/architecture.md](docs/internals/architecture.md#parser-test-contract) for full details on the parser testing contract.

**Size caps on tests and fixtures:** `go test ./tests/hygiene` fails when a `_test.go` file is over
2,000 lines or a fixture (a file under a `testdata/` directory or named `*.golden.*`) is over
200 KiB. Split a test file along its feature seams (see AGENTS.md §5.2) and shrink the model a
fixture is generated from, or digest its output, rather than growing either further. The files
that predate the caps are allowlisted in `tests/hygiene/size_test.go` at their current size with a
one-line reason (lines for a test file, bytes for a fixture); an allowlisted file may not grow, and its entry is removed once it is back under
the cap. A new entry needs a reason a reviewer accepts.

### Static Analysis

`make lint` runs the same two checks CI gates on, at the versions pinned in the
Makefile:

- **staticcheck** — must report nothing. Unused code is deleted rather than left
  behind; if a helper is genuinely needed by work in flight, land it with its
  caller.
- **gosec** — must report nothing. Generated protobuf code is excluded
  (`-exclude-generated`). Suppress a finding with `#nosec <rule>` **only** with a
  comment saying why it is safe; do not widen the exclusion list.

### Code Style

- Use `gofmt` (enforced by CI)
- Follow [Effective Go](https://go.dev/doc/effective_go)
- Write tests for new functionality
- Document exported types and functions

### Commit Messages

Follow conventional commits format:

```
<type>(<scope>): <description>

[optional body]

[optional footer]
```

**Types:**
- `feat`: New feature
- `fix`: Bug fix
- `docs`: Documentation changes
- `test`: Test additions/changes
- `refactor`: Code refactoring
- `chore`: Build/tooling changes

**Examples:**
```
feat(parser): add support for state machine transitions
fix(runtime): handle null values in expression evaluation
docs: update Quick Start guide with new commands
test(semantics): add conformance checking test cases
```

## Branches

The repository follows git-flow with two long-lived branches:

- `develop` is the integration branch and the default branch. Every `feature/`, `fix/`, `docs/`,
  `ci/` and `test/` branch is cut from `develop`, and its pull request targets `develop`.
- `main` is the release branch. It receives only `release/x.y.z` pull requests (cut from
  `develop`, with the changelog fragments folded in) and `hotfix/` pull requests. Release tags —
  `v*` and the client package tags — are created on `main`. After a release is tagged, `main`
  is merged back into `develop` (a plain merge, no rebase) so hotfixes and the folded changelog
  flow down. See [docs/project/releasing.md](docs/project/releasing.md).

## Pull Request Process

1. **Fork** the repository
2. **Create a branch** from `develop`: `git checkout -b feat/my-feature`
3. **Make changes** with clear commit messages
4. **Run tests**: `go test ./...`
5. **Push** to your fork
6. **Open a Pull Request** targeting `develop`, ready for review (a draft is only for work you do
   not yet want reviewed; see [CI tiers](#github-actions))

### PR Guidelines

- Include tests for new features
- Update documentation as needed
- Update the architecture self-model (`examples/self-model/`) in the same pull request when the change adds, removes or renames a Go package, a validation pass, an RPC, an MCP tool, or a flag or environment variable of a command; `scripts/self-model-change-gate.sh origin/develop` tells you whether it did, and CI fails a change that did without a model edit
- Ensure CI passes (build + tests)
- Keep PRs focused (one feature/fix per PR)
- Respond to review feedback

## Release Process

**For maintainers:**

### Creating a Release

1. **Update version** (if needed in code)
2. **Merge the `release/x.y.z` pull request** into `main` (see
   [docs/project/releasing.md](docs/project/releasing.md))
3. **Tag the release** on `main`:
   ```bash
   git tag -a v0.1.0 -m "Release v0.1.0: Initial public release"
   git push origin v0.1.0
   ```
4. **CI automatically:**
   - Builds binaries for all platforms
   - Publishes to GitHub Releases
5. **Merge `main` back into `develop`**

### Release Checklist

- [ ] All tests pass
- [ ] Documentation updated
- [ ] Changelog fragments folded in (`python3 scripts/changelog.py release X.Y.Z`)
- [ ] Version tag follows semver (`vX.Y.Z`)
- [ ] Version bump (patch or minor) justified against [§ Versioning](#versioning)
- [ ] The first release carrying the analysis engines' `-json` additions — the `plan` and
      `results[]` keys of each check and the standing line ending its `lines` — decides whether
      they are patch (new keys beside the existing ones, no existing key changed: the rule's
      "new wire fields are patch material") or minor (the rule's "the shape of a `-json` report"
      changing so that a consumer validating the report against a closed schema fails), and
      records the decision here
- [ ] Release notes prepared

### Versioning

Versions are `0.MINOR.PATCH` until 1.0 and follow
[Semantic Versioning](https://semver.org/spec/v2.0.0.html), whose §4 leaves the meaning of the
segments open while the major version is zero. This project decides the segment by **model
compatibility**, not by the size of the release or the number of features it carries.

A release is a **PATCH** when everything the previous release accepted still behaves the same:

- Every model the previous release accepted is still accepted, with the same diagnostics.
- A model that ran gives the same results. The one exception is a bug fix that turns a wrong
  result into the one the Kernel Semantic Library derives; that is compatible and is listed under
  *Fixed*.
- No CLI flag, REPL command, RPC or wire field is removed or renamed. The protobuf
  wire-compatibility check passes against the previous release's schema:
  `make proto-breaking BUF_BREAKING_REF=origin/main` on the release branch.

New features, new flags, new capabilities and new wire fields are all patch material.

A release is **MINOR** when any of that does not hold:

- A construct the previous release accepted is refused.
- A result the previous release derived correctly changes.
- A flag, command, RPC or wire field is removed or renamed.
- A fixture or output format changes so that existing user artifacts fail — an `.expected.json`
  schema, the trace goldens, the shape of a `-json` report.

**MAJOR** is reserved for 1.0; from 1.0 on, the conventional rule applies — MAJOR for breaking
changes, MINOR for features, PATCH for fixes.

The changelog entry for a release says nothing about which segment was bumped or why; the
decision is recorded through the Release Checklist item above.

## CI/CD

### GitHub Actions

`.github/workflows/pr.yml` is the only CI a pull request runs, in one of three tiers. Its
`Build and test` job aggregates whichever tier ran, so that is the one check branch protection
needs to require.

| Event | Tier | Race detector | Corpus the `examples/` sweeps walk | Derived-property differential |
|---|---|---|---|---|
| A push to a pull request | quick | none | whole | on what can move its baseline |
| The merge queue's commit (`merge_group`) | queue | every shard but the sweeps and `translate-structure` | the committed construct-cover subset for the sweeps | no |
| The label `ci:full`, an unclaimed path, the nightly full scan, `workflow_dispatch` | full | every shard but `translate-structure` | whole | on what can move its baseline (everything on an unclaimed path) |

The QVTS gates (`.github/workflows/qvts-gates.yml`, [QVTS gates](docs/project/qvts-gates.md)) are
outside the three tiers and outside `Build and test`: they run each night over `develop` and are
not a required check. A pull request and the merge queue never run them.

The derived-property differential (`Derived-property differential reproduces its baseline`,
`go run -C tools ./cmd/pilot-apijson-diff -check -pilot-record build/pilot-apijson-record`: Java and
the pinned pilot jar for any root whose pilot export the nightly has not recorded for the current
pin, bridge, corpus and libraries; our side alone otherwise)
runs on a pull-request push whose diff can move the api-json baseline — the writer, the
referees, the pilot bridge and pin, the baseline, the corpora action, not the workflow file —
and under the full tier, so the baseline is also reproduced every night over `develop`. The
queue tier skips it: the merge group's diff is the one the pull request's push already ran it
over, and the nightly catches a baseline that `develop` moved under it, which is then
re-recorded through the `ci:rebaseline` workflow (`.github/workflows/rebaseline.yml`).

The reference differential (`Reference differential reproduces its baseline`,
`go run -C tools ./cmd/pilot-diff -check`: Java and the pinned pilot validators, about three
minutes beside the Go shards) runs on a pull-request push whose diff can move its baseline — the
layers its referee imports (`internal/syntax`, `semantic`, `check`, `ir`, `workspace`), the
referee, the validators and pin, a compared root (`examples/`, `tests/testdata/`), the baseline —
and under the full tier. The queue tier skips it, adding nothing to a merge group, and the
nightly oracle-reproduction workflow reproduces it over `develop`.

The derived census (`Derived census reproduces its baseline`,
`go run -C tools ./cmd/derived-census -check -recorded-pilot`) runs on every Go change: it
re-measures our columns against the pilot column the records hold, without Java. The nightly
oracle-reproduction workflow re-exports the pilot's side of both and holds the baselines to it.

The cross-MDK conformance suite (`Cross-MDK conformance suite reproduces its baseline`,
`go run -C tools ./cmd/hideo-suite -check`) runs on every Go or Python-client change: it needs
neither Java nor the pilot, and a case that moves is recorded with `-update` in the change that
moved it (`docs/project/hideo-suite.md`).

The `examples/` sweeps are the tests that parse and export every model under `examples/` (the
committed models, the OMG training and pilot corpora and the specification examples, some 920
files); `scripts/race-shard.sh --sweeps` prints the shards that hold them, and the queue tier
reads that list rather than naming it. Under `OPENSYSML_CORPUS_SUBSET=construct-cover` they walk
`tests/corpus/testdata/construct_cover.txt`, the regenerable subset of models that exhibits every
syntactic construct the whole corpus does; unset, they walk the whole corpus.

**The quick tier** is what every push to a pull request gets, draft or ready, in about half the
runner time of the full tier and a third of its wall time: the binaries, the same Go suite without
`-race` in nine groups of the race shards (`make test-quick`), the cheap static checks
(gofmt, vet, `make lint`, the production build, grpc imports, proto lint and breaking), the WebAssembly, Xpect
and conformance gates, and only the clients, editors and docs whose own paths changed, plus the Node, Python, Rust and
.NET clients when `api/proto/` changed, because each regenerates the stubs it commits and fails on a difference. The
corpus and solver gates, the PDF toolchain and the fan-out from a service change to every
client wait for the full tier. Only a push touching a path no area claims escalates itself to
the full tier (`scripts/ci-changed-areas.sh`, and its test pins it).

**The queue tier** runs on the merge queue's commit (below). It runs every job and gate of the
full tier — gofmt, `go vet`, `make lint`, the test suite (`make test-queue` and the static gates),
the binaries, the conformance suite over each transport, the
protobuf lint and wire-compatibility checks, the documentation hygiene checks (`make docs-check`,
`make man-check` and the census check), the site build, the PDF toolchain, and in each client's
job the release-digest copy it ships and the stubs it commits — with three economies. Two are on
the `examples/` sweeps alone: those shards run without the race detector, and over the
construct-cover subset rather than the whole corpus (in the shards and in the static job's two
round-trip gate steps). The third is the clients, editors and plugins: as in the quick tier, a
group runs only those whose own paths changed (and the four stub-committing clients on a schema
change), not the fan-out from a service change to every
client, because every client job fetches its toolchain and dependencies from a registry (PyPI,
Maven Central, npm, crates.io, the Julia registry, ftp.gnu.org) and one registry timeout fails
the whole group. Apart from the sweeps and `translate-structure`, shards run under `-race`.
The structure differential runs race-free over the whole corpus in the queue and full static
gates. Locally, `make test-queue SHARDS=translate-structure` runs that same test race-free, as
does the quick tier's Go matrix.

**The full tier** runs on any pull request carrying the label `ci:full` (adding it re-runs the
current head), on an unclaimed-path push, on develop's head every night
(`.github/workflows/full-scan.yml`, 12:07 UTC, the hour the runner pool is idlest; it skips a
head that already has a full-tier run) and on demand (`workflow_dispatch` of `pr.yml` on any
ref, with a `tier` input that defaults to full). It is the queue tier without the economies:
the race-enabled suite over the whole corpus (`make test-shard`), with the race-free structure
differential in the static gate, and it downloads the OMG
corpora before the suite and runs each corpus gate as its own step, so those gates are required
rather than skipped. CircleCI's `go-race-test`, `go-coverage` and the release workflow are the
full scan too: a push to `main`, and a `v*` tag whose commit has no full-tier run, run
everything there, over the whole corpus, with `-race`.

**The corpus subset.** The tests that sweep every model under `examples/` (the committed models
and the downloaded OMG corpora) honour `OPENSYSML_CORPUS_SUBSET`: unset, they iterate the whole
corpus; `OPENSYSML_CORPUS_SUBSET=construct-cover` makes each iterate only the files of
`tests/corpus/testdata/construct_cover.txt`, which between them exhibit every syntactic feature
the whole corpus exhibits, and any other value fails the sweep. `TestConstructCover`
(`tests/corpus`) re-derives the features over the whole corpus on every run and fails, naming
them, when the committed list no longer covers it; re-record with
`go test ./tests/corpus -run TestConstructCover -update-construct-cover`. No recorder flag runs
while the variable is set, so an expectation file is never recorded from a partial sweep.
[docs/project/construct-cover-subset.md](docs/project/construct-cover-subset.md) records the
measured subset size and feature count and says what the switch does to each sweep.

**Running the whole gate locally.** Several worktrees on one host should not each run `go test ./...` with a private build cache: the recompilations, temporary files and concurrent test processes contend for CPU and RAM and make wall-clock deadlines unreliable. Use the bounded, shard-aware runner (`go run -C tools ./cmd/gate-runner`), sharing one warm cache where several lanes compete; see [test gate throughput](docs/project/test-gate-throughput.md). The opt-in `OPENSYSML_TEST_BUDGET_SCALE` stretches only wall-clock deadlines on a contended host. CI leaves it unset.

Open a pull request ready for review rather than as a draft: both run the same tier, and a draft
is not considered until it is marked ready. The queue tier is what a pull request has to pass to
merge, and `ci:full` runs the full tier early when a change warrants it (a new goroutine, a
shared cache, anything the race detector should see over the whole corpus before the nightly
does).

**The merge queue**, when the `develop` ruleset has one, runs the queue tier on the commit it
builds for each queued pull request (`refs/heads/gh-readonly-queue/develop/...`, the
`merge_group` event): the diff runs from the group's merge base with `develop` to its `head_sha`
(never from its `base_sha`, which is the entry queued ahead), the run is never a draft, and
`Build and test` reporting on that commit is what lets the entry merge. A queue commit therefore
gets at least the checks a ready pull request with the same diff gets. The Go
test jobs are named by tier — `Go tests (…)`, `Go queue tests (…)`, `Go race tests (…)` — and
`scripts/ci-verified-tree.py` reads the names back: CircleCI's `build-test` on `develop` skips
the suite over a commit with a queue-tier or full-tier run, while `build-test` on `main` and a
tag's `release` workflow accept only a full-tier run (a tag also a green `build-test` of `main`
on the same commit); see [releasing](docs/project/releasing.md).

A merge-queue Go shard whose runner died under it (GitHub fails the job with no failed step and the
annotation "runner lost communication with the server") says nothing about the commit, so the
build gives it one more run: `Go shards that lost their runner` (`scripts/ci-lost-runner-shards.py`)
names such shards once all have finished, `Go queue tests (…) retry` runs them, and `Build and test`
accepts a pass there in place of the lost job. A shard that failed a step, was cancelled or timed
out is never retried, and neither is a lost one beside it; a retry that fails or is lost again
fails the build. The workflow run itself still ends as failed, because the lost job did.

The first job, `Changed areas`, runs `scripts/ci-changed-areas.sh`, which decides the tier from
the event, the label `ci:full` and the paths (`CI_TIER=quick|queue|full` forces it), and the
areas from the pull request's files; the rest of the jobs are gated on what it reports: a
change confined to one client runs that client's job alone, while a change to the Go sources,
the proto, `conformance/`, the workflows or a composite action under `.github/actions/` runs
everything (under the queue and full tiers; `CI_TIER=quick` keeps the clients and docs to their
own paths, and an action's push also runs the jobs that use that action). The repository
metadata under `.github` (`CODEOWNERS`, `FUNDING.yml`, the issue templates) runs no area. A path no area claims turns
every area on, so a new directory is over-tested rather than untested — teach the script about
it, and add a case to `scripts/ci-changed-areas-test.sh`, which the same job runs.

When the Go jobs will run, that job also fills the fUML suite's cache
(`.github/actions/fuml-suite` with `warm-only`) before they start: on a cold cache the parallel
jobs would each fetch the suite's jars from Maven Central, which answers that with HTTP 429.
The download scripts fetch through `scripts/fetch-https.sh`, which backs off and retries.

Maven is held to the same policy. Each Maven tree (`client/java`, `editors/mdk`, `editors/syson`)
carries a `.mvn/maven.config` that raises the resolver's retries on a 429 or 503 from three to
eight, about three minutes of backoff, or as long as the server's `Retry-After` asks. It names the
count twice because Maven 3.9 (Wagon) reads only `aether.connector.http.retryHandler.count` and
Maven 3.10 (the Apache transport) only `aether.transport.http.retryHandler.count`. A third line,
`aether.remoteRepositoryFilter.prefixes.resolvePrefixFiles=false`, stops Maven 3.10 asking each
remote repository for its prefix file (`.meta/prefixes.txt`) in every run: it asks for that file
even when the cache holds every artifact, and a 429 to it costs each `mvn` call the whole backoff
per repository. Run `mvn` with
`-f <tree>/pom.xml` so the file applies. `.github/workflows/maven-cache.yml` resolves the three
trees on every push to `develop` that changes a `pom.xml`, and daily, and saves `~/.m2/repository`
keyed on the hash of every `pom.xml` and of that workflow. It runs the tests and ignores their
result, because Surefire resolves its provider and the JUnit launcher only when tests run; deletes
every `*.lastUpdated` marker of a failed download; and then builds the three trees again with
`mvn -o`, so an entry that lacks an artifact is not saved. It runs
`editors/mdk/scripts/compile-against-cameo-test.sh` in both passes too, whose helper calls the
dependency plugin, which no tree's build binds. A job that runs Maven restores that entry with
`.github/actions/maven-cache` after `actions/setup-java` (`nightly.yml`, which builds a commit that
may predate the action, by the same key), and does not set `cache: maven` there: a
pull request's or merge group's own cache is private to its ref, and one saved by a single job
holds a single tree's dependencies. A pull request that changes a `pom.xml` restores the newest
earlier entry.

The cache holds what the builds resolve, which leaves out the CycloneDX plugin `make audit-java`
runs, so the audit is the one Maven step that fetches from a remote repository in every job. It runs the plugin
through `scripts/maven-sbom.sh`, which makes up to four attempts (`MAVEN_SBOM_ATTEMPTS`) when Maven
reports an artifact it could not fetch: the first and third read
`scripts/maven-central-mirror-settings.xml` as Maven's global settings (`-gs`, so a user's own
`settings.xml` and its proxy still apply), which sends `central` to Google's mirror of it, so the
audit asks Maven Central only when the mirror refuses, and
every attempt after the first passes `-U` so that Maven asks again for what it was just refused.
Any other Maven failure fails the audit on the first attempt, and osv-scanner scans only an SBOM
Maven wrote. Each attempt runs under GNU `timeout` for 90 seconds (`MAVEN_SBOM_TIMEOUT_SECONDS`),
because the resolver's own backoff from a 429 can last minutes and a stalled transfer has no end;
a `timeout` that knows no `-k`, as BusyBox 1.30's, bounds it without the kill;
an attempt cut there is retried as a refusal is, so a tree's SBOM takes under eight minutes or
fails. In `pr.yml` the audit step has `timeout-minutes: 10` and follows the job's Maven tests and
conformance run, so its wait for Maven Central is never taken from them.
`scripts/maven-sbom-test.sh` plays the outage and the stall on every pull request.

The pinned pilot validator, which `scripts/download-pilot-validator.sh` builds with Maven from a
clone outside those trees, has a cache of its own: `.github/actions/pilot-validator` restores
`build/pilot-validator` and `~/.m2/repository` under `pilot-validator-<hash of the script and
scripts/pilot-pin.sh>`, runs the script, and with `save: 'true'` saves the entry at once when the
exact key was absent. `.github/workflows/pilot-validator-cache.yml` saves it on every push to
`develop` and the nightly oracle reproduction on its schedule, because a pull request, a merge group
and `rebaseline.yml` can restore only an entry saved on `develop` (or their own ref). A run whose
pin moved restores the newest earlier entry by the `pilot-validator-` prefix; the script rebuilds
the stale copy, but from the Maven repository that entry holds rather than from Maven Central.
`rebaseline.yml` never saves it, since it runs a pull request's recorders in `develop`'s cache scope,
and for the same reason provisions the corpora with `save: 'false'`, which restores their caches
and the apt archives of `poppler-utils` without saving one, and sets up Go with `cache: false` and Node with `package-manager-cache: false`. `tests/hygiene`
walks every local action that job reaches and fails on a step that can save a cache.

The derived-property differential's recorded pilot export (`build/pilot-apijson-record`, restored by
the `pilot-apijson-record-` prefix) is saved on `develop` the same way: by the nightly oracle
reproduction, which exports every root afresh, and by `.github/workflows/pilot-export-record.yml` on
each push to `develop` that changes an input of a root's record key (the libraries, a corpus root or
the script that provisions it, the errata, the pin or the bridge), which exports only the roots that push moved. Without the second
a pull request exported every such root itself until the next night.

Python packages are held to the same policy. No workflow or action runs `pip install` against PyPI:
each names its pins to `.github/actions/pip-install` (`packages`, a pinned `requirements` file, or
`projects`, whose build requirements and dependencies join the set without being installed), which
restores a directory of exactly those wheels, keyed on the request and the interpreter, and installs
from it with `--no-index`. On a miss `scripts/ci-pip-install.sh` downloads the set wheel-only in up
to four bounded attempts, because pip's own `--retries` covers a connection it could not make but
not an index page or a wheel that arrived truncated; it reads every wheel back, records their
checksums, and installs only from a complete set, so a run fails with nothing installed rather than
half-installed. A step that must run pip itself (`make python-install`, a virtualenv a release
check builds, a script that installs a pinned tool into one: `scripts/download-sca-tools.sh`,
`scripts/download-doc-pdf-toolchain.sh`) sets `PIP_NO_INDEX: '1'` and `PIP_FIND_LINKS` to the
action's `wheels` output, which for a script holds the script's own pin.
`.github/workflows/pip-cache.yml` alone saves the entries, on every push to `develop` that changes a
workflow, an action or a pinned file, and daily; its matrix lists every request with the Python its
job sets up, and it installs each a second time with the index unreachable. A new or changed pin
therefore changes the call site and the matrix together; `tests/hygiene/pip_install_test.go` fails
on a direct `pip install`, and on a request the matrix does not warm.

cvc5, which has no apt package, is installed from its release zip by `.github/actions/cvc5`: the zip
is restored under `cvc5-<os>-<arch>-<version>-<sha256>` from `scripts/cvc5-pin.sh`, and
`scripts/ci-cvc5-install.sh` verifies it against that digest before installing, so a run with the
entry never asks GitHub. Without it the script downloads through `scripts/fetch-https.sh`, verifies,
and the action saves the zip; a zip that is not the pinned one fails the step, unretried and unkept.
A pull request and a merge group restore only an entry saved on `develop`, which the nightly full
scan and the extension-libraries run save. `tests/hygiene/cvc5_install_test.go` covers both paths.

The dependency audit is the one step that cannot run from the wheels: `pip-audit` asks PyPI which
versions an install would resolve today and which of them are vulnerable, and it gives up on the
first read that takes 15 seconds. `make audit-python` therefore runs it through
`scripts/pip-audit-retry.sh`, which gives each read 60 seconds, for the vulnerability feed and for
the pip that resolves alike, and repeats an audit that did not complete, up to four bounded
attempts. An audit that reports a vulnerability is not repeated: it fails at once.
The script passes both retry property names on its command line, the clone having no
`.mvn/maven.config`, and logs `mvn --version`: the `ubuntu-24.04` image ships Maven 3.10.

Every job that needs Go takes it from `actions/setup-go` v6 with `go-version-file: go.mod`, which
installs the release the `toolchain` line names and sets `GOTOOLCHAIN=local`. Do not set
`GOTOOLCHAIN` in a workflow: the action then installs the `go` line's release instead, and a
toolchain downloaded into the module cache makes the action's cache restore fail.

Every third-party action a workflow or composite action `uses:` is pinned to a full commit SHA
with the release that commit is as a trailing comment (`actions/checkout@<sha> # v7.0.1`); a new
step takes the same form, and the comment is what lets the pin be moved by version.

**Dependency audits** run in both tiers, each in the job whose ecosystem it covers and gated
by the same `Changed areas` output as that job: `make vulncheck` (govulncheck over both Go
modules, failing on a vulnerability the code reaches) in the Go static job, `make audit-npm`
(`npm audit --omit=dev --audit-level=moderate` over every `package-lock.json`) in each Node job,
`make audit-python` (`pip-audit --strict` over `client/python`, `client/jupyter-kernel`,
`packaging/pypi-pysysml` and `docs-requirements.txt`) in the Python job, `make audit-rust`
(`cargo audit`) in the Rust job and `make audit-java` (a CycloneDX SBOM of each Maven tree —
`client/java`, `editors/syson`, `editors/mdk` — scanned by osv-scanner, test scope excluded) in
the Java, SysON and MDK jobs. The tools come pinned
and SHA-256 verified from `scripts/download-sca-tools.sh` (`make sca-tools`); `make audit` runs
all five locally. A finding fails the job: fix it by bumping the dependency (a Dependabot pull
request may already exist), never by lowering a level or ignoring an advisory. The same audits
run every night over `develop` ([nightly snapshots](docs/project/nightly.md)), so an advisory
published against an unchanged tree is seen within a day and no snapshot is published over a
failed audit, and before a release
([releasing](docs/project/releasing.md#before-tagging)). The npm level is `moderate`, the
lowest `npm audit` ranks a real advisory at; `low` is not used because npm reports it for
advisories without a fix.

### Dependabot pull requests

[`.github/dependabot.yml`](.github/dependabot.yml) opens at most one grouped pull request a week
per ecosystem (both Go modules, every npm lockfile, the Python packages, the Rust client, the
three Maven trees, and the GitHub Actions the workflows and composite actions pin), against
`develop`, with minor and patch updates in one group and a Conventional Commits title
(`chore(deps): …`). Major versions
are not offered at all (`open-pull-requests-limit: 1` and a `version-update:semver-major` ignore
in every entry): the workflows pin actions to commit SHAs and the TypeScript and Node majors
break the builds, so a maintainer takes each major by hand. Dependabot alerts and security
updates are repository settings that this file does not affect. Such a pull request is
handled like any other: it opens ready for review, so the full tier runs on it with `Changed
areas` scoping the jobs to the lockfile it touched, Devin Review and the dependency audits run on
it, and a maintainer merges it once green; rebase it with a `@dependabot rebase` comment, never
by hand. A security update Dependabot opens outside the weekly schedule follows the same path.
The one dependency it leaves alone is `editors/vscode`'s `@types/vscode`, pinned at the
extension's `engines.vscode` floor because `vsce package` refuses a newer typing: raise the two
together, and `tests/hygiene` fails when the typing exceeds the floor or the ignore rule is gone.
`editors/vscode`'s `libavoid-js` gets patch updates only: its 0.5 changes the router API the
diagram's edge routing is written against and generates JavaScript at load, which the webview's
content security policy refuses, so that minor is taken by hand together with the routing adapter.
The npm entry updates with `versioning-strategy: increase-if-necessary`, so a `package.json`
requirement is rewritten only when the new version falls outside it: the exact pins of
`client/node`, `editors/vscode`, `editors/syson/frontend`, `scripts/asciidoc`, `scripts/mermaid` and
`scripts/katex` still move with every update, while `editors/jupyterlab`'s `^4.0.0` ranges on `@jupyterlab/application` and
`@jupyterlab/codemirror` — the JupyterLab 4 hosts the extension supports, not what it is built
against; the lockfile and the `jupyterlab==` pins of the workflows decide that — stay as written.
`jupyterlab.sharedPackages` in that `package.json` repeats each runtime range as the version the
built bundle asks its host for, which the builder would otherwise take from the lockfile's
`@jupyterlab/core-meta`; the extension's `manifest.test.ts` fails when the two disagree.
Dependabot alerts and security updates are repository settings a maintainer switches on; the
configuration file only schedules version updates.

### Pinned Python packages and base images

The tooling CI and the provisioning scripts install from PyPI, and the backends the distributions
are built with, are held to the digests in `scripts/pip-lock.txt`, dependencies included. After
changing a pin in a workflow, a script, `docs-requirements.txt` or a `client/` project, make the
same change in `scripts/pip-lock.in` when the package is listed there and run `make pip-lock` (it
needs [uv](https://docs.astral.sh/uv/)); `tests/hygiene` fails while the lock does not answer a pin.
`make pip-lock PIP_LOCK_ARGS=--upgrade` moves the unpinned dependencies to their current releases.

The `Dockerfile` names each base image by tag and digest. To move one, change the tag and take the
digest of its multi-platform index from `docker buildx imagetools inspect <image>:<tag>`.

### CircleCI

`.circleci/config.yml` runs after a merge and on tags, never on a pull request branch:

**On every push to `main` or `develop`:**
- The same suite, gates, client tests and conformance runs as the pull-request workflow, over
  the merged tree, plus the host binaries
- SonarCloud scan, fed by the Go and client coverage reports

The conformance job stores its JSON report as an artifact and its JUnit XML
(`bin/conformance-report.xml`) as test results, so a failing scenario is named in the Tests tab
rather than only in the log. The README badge tracks this workflow.

**On tags (`v*`, and the client package tags):**
- Run the suite again on the tagged revision
- Build release binaries (all platforms)
- Create GitHub Release and upload binaries
- Publish the client packages

### Required Checks

PRs must pass the GitHub Actions `Build and test` check under the queue tier (the merge queue's
run; the full tier adds the race detector over the `examples/` sweeps and the whole corpus),
which requires:
- [ ] Build succeeds
- [ ] All tests pass
- [ ] No race conditions
- [ ] Code formatted (`gofmt`)
- [ ] Static analysis clean (`make lint`: staticcheck and gosec)
- [ ] Dependency audits clean (`make audit`: govulncheck, npm audit, pip-audit, cargo audit, osv-scanner)
- [ ] OMG corpus gates run (not skipped) and match their expectations
- [ ] Protobuf schema lints and is wire-compatible with the base branch
- [ ] Documentation checks pass (`make docs-check`, `make man-check`) and the site builds

## Project Structure

```
github.com/Open-MBEE/OpenSysML
├── cmd/                   # Native binaries and opt-in JSON-RPC builds
├── internal/              # One directory per layer; a package imports only the layers below it
│   ├── syntax/            # source, diag, lexer, parser, ast, pack, format
│   ├── semantic/          # symbols, resolve, suggest, semantics, identity, highlight, query
│   ├── ir/                # lower, queryplan, docplan, view
│   ├── check/             # passes, edit
│   ├── exec/              # runtime, solve, smt, analysis, engines, objref
│   ├── translate/         # rdf, export, xmi, migrate, convert, codegen, interop
│   ├── doc/               # queryexec, docir, docrender, docpdf
│   ├── workspace/         # model, libs, project, envvar
│   └── frontend/          # usage, repl, lsp, grpc, protoconv, mcp, jupyter, jsonrpc, stdiorpc, engine, syntax, core, combined
├── client/                # Go, Python, Node, Java, Rust, .NET, Julia and MATLAB clients; Jupyter kernel packaging
│   ├── python/            # Python client bindings (opensysml)
│   ├── rust/              # Rust client (opensysml/) and its conformance runner (conformance/)
│   └── dotnet/            # .NET client (src/OpenMBEE.OpenSysML) and its conformance runner (src/OpenMBEE.OpenSysML.Conformance)
├── docs/                  # Documentation
│   ├── guide/             # The handbook, in reading order
│   ├── reference/         # CLI, REPL, environment, APIs, RDF mapping
│   ├── internals/         # Architecture, testing, performance, design notes
│   └── project/           # Compliance, roadmap, releasing, measurements
├── tests/                 # Black-box suites, benchmarks, shared fixtures (tests/parser, tests/testdata, …)
└── .circleci/             # CI configuration
```

## Documentation

Documentation is organized by what a reader wants, not by the feature that landed. Six areas,
mapped in [docs/README.md](docs/README.md) and published as
<https://runtime.opensysml.org/>:

- **[docs/guide/](docs/guide/)** — *how do I use it?* A numbered handbook read in order.
- **[docs/manual/](docs/manual/)** — *how do I generate documents from a model?*
- **[Client guides](docs/clients.md)** — *how do I call OpenSysML from my application?*
- **[docs/reference/](docs/reference/)** — *what does this flag, command, API or triple mean?*
  Look-up material, exhaustive rather than narrative.
- **[docs/internals/](docs/internals/)** — *how is it built?* For someone changing the code.
- **[docs/project/](docs/project/)** — *where does the project stand?* Compliance, roadmap,
  release and testing process, and measured counts.

When a change needs documenting:

- **Extend the chapter that already covers the surface** rather than adding a page per feature —
  a new REPL command belongs in [reference/repl-commands.md](docs/reference/repl-commands.md) and
  the chapter that teaches the workflow, not in a new `MY_FEATURE.md`.
- **Explain in the guide, enumerate in the reference.** Do not repeat a flag table in both; link to it.
- **Measured numbers have one home** (fixture, corpus and conversion counts live in
  [docs/project/](docs/project/)); elsewhere, link to it instead of restating a number that
  will drift. Two release-gate surfaces are the deliberate exception, because
  [docs/project/releasing.md](docs/project/releasing.md) checks the numbers they print: the gate
  tables in [docs/project/roadmap.md](docs/project/roadmap.md) and
  [docs/project/training-examples.md](docs/project/training-examples.md). Recount both together,
  in one commit.
- **The test-suite figures are counted at build time, never committed.** The conformance-case,
  golden-AST, golden-trace, negative-parser, robustness, gRPC and `Test`-function counts in the
  compliance map's test inventory are `<!-- doc-counts:begin inventory-… -->` blocks whose
  committed text names what is counted and states no figure; the site build
  (`scripts/mkdocs_suite_figures.py`, run by `make docs`) splices in the figures from
  `go run -C tools ./cmd/doc-counts -site-blocks`, which counts the tree the way the gates enumerate it.
  `go run -C tools ./cmd/doc-counts -check` refuses a figure typed into one of those blocks, so adding a
  test or a fixture is the whole change and two branches cannot conflict on a count. The api-json
  differential record (`docs/project/api-json-differential.md`) carries its scorecard headline,
  per-root table and the figure columns of its gap tables the same way, as `apijson-…` blocks the
  hook fills from `go run -C tools ./cmd/pilot-apijson-diff -site-blocks` (the committed baseline);
  the committed rows hold only the (metaclass, property) key and the adjudication, so re-recording
  the baseline never rewrites the page, and `TestRecordStatesTheBaselinesFigures` (`tools/referee/apijson`)
  refuses a figure typed into a block. `README.md`
  names the gates without their counts; the one suite figure still committed there is whether
  every conformance case passes, which moves with `known_failures.txt` alone.
- **Robustness cases are registered per feature.** A runtime failure-mode subtest goes in
  `internal/exec/runtime/robustness_<feature>_test.go` under a `TestRuntimeRobustness<Feature>`
  function (gRPC: `internal/frontend/grpc/robustness_<feature>_test.go`, `TestGRPCRobustness<Feature>`),
  a new file for a new feature; `robustness_test.go` holds only the shared helpers and is not where new
  ones go. `go test` discovers them like any test, and the build-time counters sum every
  `TestRuntimeRobustness*` and `TestGRPCRobustness*` function, so two branches adding cases never
  edit one registry.
- **The compliance-row census is counted at build time, never committed.** Adding or changing a
  `✅`/`⚠️`/`❌`/`⛔` row in the area's source under
  [docs/project/spec-compliance/](docs/project/spec-compliance/) is the
  whole change: no header, `README.md` line or `docs/internals/architecture.md` line restates the
  count, so two branches that both add rows cannot conflict on one. The site build
  (`scripts/mkdocs_census.py`, run by `make docs`) counts the rows into the
  `<!-- doc-counts:begin census -->` block and refuses a `🚧` row, as do `make docs-counts` and
  `go test -C tools ./referee/diff`. `make docs-counts` still restates the externally refereed oracle
  numbers from the baseline JSONs (and the README's conformance-passing sentence); run it only
  when a baseline or `known_failures.txt` moved.
- **A baseline conflict with `develop` is re-recorded by a label, not by hand.** When a
  branch and `develop` both re-recorded a generated baseline (the api-json differential, the
  derived census, the structure differential, the library/prefix sweep, the corpus and round-trip
  expectations, the conversion and parser goldens, the proto stubs), apply the `ci:rebaseline`
  label to the pull request. [.github/workflows/rebaseline.yml](.github/workflows/rebaseline.yml)
  merges `origin/develop` into the branch — the count baselines cell by cell
  (`tools/oracle/cellmerge`, the merge driver `./scripts/install-baseline-merge-driver.sh` configures
  in a clone; the element-property agreement ratchets under
  `tests/corpus/testdata/element_properties_agreement/` (one directory per sweep part, so each
  `TestExamplesSweep*` test holds and re-records its own) merge that way too, but are not a generated
  path: a conflict in them fails the run, and `-update-agreement-ratchet` re-records them by hand), taking `develop`'s side of the remaining conflicts confined to the
  generated paths it lists (a conflict anywhere else fails the run) — keeps a merged api-json
  differential or derived census that its check reproduces against the recorded pilot side and
  re-records one that does not, re-runs every other recorder on the merged tree, refuses a movement the merge does not explain
  (`scripts/rebaseline-movement.py`: a verdict that moved for a record neither side moved), commits
  the result with the movement in its message, pushes to the branch, removes the label,
  comments the movement for adjudication and sets the `ci:rebaseline` status on the branch's head
  (the run itself is listed under Actions and under the head it started from, not the one it
  pushes). It never touches
  `tests/corpus/testdata/training_examples_expected.txt`, which is asserted clean rather than
  ratcheted, and it needs the label applied to the branch's current head (a push between the label
  and the checkout stops it). A branch pushed to while the recorders run is not pushed over, and a
  `develop` that moved into a new conflict with the result is not left unmerged: the run starts again
  from the branch's head, merging and re-recording once more, and stops if the branch moves again.
  The push is the `REBASELINE_TOKEN` secret's when it is set; without it the push is the Actions
  token's and CI on the pushed head waits for a maintainer's approval, which the comment says. Only a branch of this repository can be re-recorded, not a fork's.
  The recorders are the labelled branch's code, so the jobs that run them hold a read-only token and
  no secret: they hand what they recorded to a second job as a patch. That job alone holds the token
  that pushes. It checks out `develop`, runs `develop`'s scripts and nothing of the branch's tree,
  fetches the patch with `scripts/rebaseline-fetch.sh` (which refuses an artifact or a file of it
  over 256 MiB and extracts nothing it was not asked for),
  makes the same merge again, refuses one whose tree is not the one the recorders ran over, and applies the patch as data (`scripts/rebaseline-apply.sh`), refusing
  one that changes a file outside the generated paths or adds anything but a regular file; a third
  job removes the label, comments and sets the status. The scripts and local actions the recording
  job provisions its corpora and tools with are `develop`'s too: after the merge
  `scripts/rebaseline-scripts.sh` makes
  `scripts/` and `.github/actions` in the working tree those of the `develop` merged, and puts the
  branch's back for the commit once the last of them has run. A branch that changes a download
  script, a pin under `scripts/` or one of those actions is therefore re-recorded with `develop`'s
  copy; re-record such a branch by hand. The recorders themselves (the `make` targets, the Go tests
  and tools) are the merged tree's, since the branch's behavior is what they record.
- **Changelog entries are fragments, not edits to `CHANGELOG.md`.** A change that a user
  should read about adds one file, `changes/unreleased/<slug>.<section>.md`, holding the list
  item(s) for that section (`added`, `changed`, `fixed`, …); see the README there. Two branches
  then never touch the same changelog lines. `python3 scripts/changelog.py check` validates the
  fragments and runs in CI; the release procedure folds them into `CHANGELOG.md`.
- **Internal work-item labels stay out of what a reader reads.** Waves and slices (`wave 12A`,
  `W8G`), follow-up rows (`F4`), adjudication probes (`P1`) and diagnostic classes (`K5`, `S10`)
  have no public referent, so `CHANGELOG.md`, `README.md`, the guide, the reference, the internals
  pages — and PR bodies and release notes — say what the change did instead. `python3
  scripts/check-doc-ids.py` fails on one and runs in CI. The `docs/project/` conformance records
  are the exception: they cross-reference each other by these labels and each defines them in a
  note at the top. A real keyboard shortcut is not an internal label; spell it `<kbd>F2</kbd>`.
- **An oracle total quoted outside the generated block is a snapshot, and says so.** The totals of
  the differential, Xpect and rejection oracles move with every rule, fixture and pin change, so
  only the `doc-counts` block states the current ones. A page that quotes a figure from the round it
  documents must say it is not the current baseline; `python3 scripts/check-doc-figures.py` fails on
  one that does not, and runs in CI.
- **A new page goes in the `nav:` of [mkdocs.yml](mkdocs.yml)**, in the reading order of its
  area, or it is published but unreachable from the site's navigation. `make docs-install`
  once, then `make docs` builds the site the way CI does and `make docs-serve` previews it.
- **Moving or renaming a page means updating its inbound links.** Run
  `python3 scripts/check-doc-links.py` — it fails on a link to a missing file or heading and
  runs in CI. Where a released `README.md` linked the old path, leave a one-paragraph pointer
  behind there (`docs/ARCHITECTURE.md` and friends are such pointers); a page only ever linked
  from inside `docs/` is moved outright.

## Architecture

See [ARCHITECTURE.md](docs/internals/architecture.md) for detailed design.

**Key principles:**
- **Immutable AST:** Syntax-only, never mutated
- **Side tables:** Semantic info keyed by node/symbol
- **Lazy evaluation:** Compute on-demand, memoize
- **Incremental:** Invalidate only affected parts

## Testing Philosophy

- **Unit tests:** Per-package (`*_test.go`)
- **Integration tests:** Cross-package scenarios
- **Fixtures:** Real SysML v2 models in `tests/testdata/`
- **Golden files:** Expected outputs (where applicable)

## Getting Help

- **GitHub Issues:** three forms, picked when you open one — a **tool bug** (OpenSysML does
  something other than what it documents), a **spec conformance gap** (it disagrees with SysML v2
  or KerML, so name the clause), or an **objection to a ruling** (the behavior is deliberate and
  the report argues that the interpretation is wrong). Check
  [spec compliance](https://runtime.opensysml.org/project/spec-compliance/) and
  [omg-issues.md](docs/project/omg-issues.md) first: a known divergence is usually already a row
  there with the reasoning behind it.
- **Discussions:** questions, ideas, feature requests
- **Pull Requests:** code contributions. The template asks for the specification basis of a
  behavior change and how it was verified.

## Code of Conduct

- Be respectful and inclusive
- Focus on constructive feedback
- Help others learn and grow
- Follow project conventions

## License

By contributing, you agree that your contributions will be licensed under the same license as the project (see [LICENSE](LICENSE)).

---

**Thank you for contributing to OpenSysML.**
