# Build Infrastructure, CI, Packaging, Tooling, and Editor Integration Review

Date: 2026-12-16  
Area: `Makefile`, `go.mod`/`go.sum`, `Dockerfile`, `install.sh`/`install.ps1`, `deploy/`,
`packaging/` (non-binding internals), `action.yml`, `.github/workflows/**`,
`.github/actions/**`, `.circleci/**`, `ci/**`, `scripts/**`, `tools/**`,
`editors/vscode/**`, `.gitignore`/`.gitattributes`, `sonar-project.properties`,
`opencode.json`, and root build artifacts. Language-binding source internals were not
reviewed; only CI consistency around them was checked.

## Coverage summary

Reviewed:

- All GitHub Actions workflows and composite actions, `.circleci/config.yml` (workflows,
  jobs, release/signing/publish ordering, cache keys, condition/needs gates, path filters).
- `scripts/ci-*.sh`, `scripts/race-shard.sh`, `scripts/build-*.sh`,
  `scripts/download-*.sh`, `scripts/render-*.sh`, `scripts/ci-verified-tree.py`,
  `scripts/release-*.py`, `scripts/changelog.py`, `scripts/spec_compliance.py`,
  `scripts/check-doc-*.py`, MkDocs hooks, and `ci/` operator tools.
- `Makefile` targets, build flags, snapshot generation, coverage/shard plumbing, release
  artifacts, install script behavior.
- `Dockerfile`/`.dockerignore`, `install.sh`/`install.ps1`/`scripts/install-test.sh`/
  `scripts/install-test.ps1`, `action.yml`, `packaging/` recipes/manifests/windows
  resources/Z3 pin, `deploy/` examples, `editors/vscode/` packaging/tooling, VS Code
  third-party notices, `.gitignore`/`.gitattributes`.
- `tests/hygiene` and other tests that mechanically guard CI/pins/paths, to identify both
  enforced invariants and gaps.

Commands run (all read-only or temp-only):

```text
go test -count=1 ./tests/hygiene                         -> ok (91s)
bash scripts/ci-changed-areas-test.sh                   -> all cases passed
bash scripts/install-test.sh                            -> all cases passed
                                                            (install.ps1 skipped: no pwsh)
python3 scripts/changelog-test.py                       -> 30 tests OK
python3 scripts/ci-verified-tree-test.py                -> 20 tests OK
python3 scripts/release-sbom-test.py                    -> 47 tests OK
python3 -c 'ast.parse...' scripts/ci/tools python       -> no parse errors
bash -n scripts/*.sh ci/*.sh                            -> no syntax errors
go run -C tools ./cmd/doc-counts -check                 -> doc-counts: already current
go run -C tools ./cmd/validation-census -check           -> 219 constraints agree
go run -C tools ./cmd/transformation-census -check       -> 783 mapping classes agree
CGO_ENABLED=0 go build -o /tmp/opencode/sysml-lsp-trimprobe ./cmd/sysml-lsp
  && strings ... | grep '/home/fernando/Build/OpenSysML'  -> absolute builder paths present
git check-ignore --no-index -v src/foo.py                -> NOT IGNORED
bash review/repros/build-ci/verify-all.sh                -> all 18 findings reproduced
```

## Reproduction harness

Every finding below has a runnable, deterministic reproducer under
`review/repros/build-ci/`. Run them from the repository root:

```sh
bash review/repros/build-ci/verify-all.sh
```

Each `bcNN_*.py` script exits **0 when the reported defect is reproduced** and
nonzero when the tree has been fixed or the check cannot run; `verify-all.sh`
requires all 18 scripts. They inspect the tree read-only or use temporary
directories that are deleted on exit; none needs network access, credentials, or
modifies tracked files. CI/config findings (BC-1, BC-2, BC-3, BC-4, BC-6, BC-7,
BC-8, BC-9, BC-14, BC-16, BC-17, BC-18) use deterministic static or simulated
verification, and where relevant the script prints the exact wrong lines.
BC-6 also runs the real release-gate script against a fake `gh`; BC-5 runs the
real changed-areas script; BC-10 builds a temporary `sysml-lsp`; BC-11 and BC-13
run copied scripts against temporary fixtures; BC-12 replays the POSIX-sh
pipeline check; BC-15 runs `git check-ignore --no-index`. Exact per-script
instructions and expected outputs are in `review/repros/build-ci/README.md` and
in each script’s docstring.

## Findings

### BC-1 — Critical — CircleCI release pipeline omits Brotli WebAssembly assets, and `publish-npm` will fail on every tag release

- **Confidence:** Confirmed
- **Location:** `.circleci/config.yml:2909-2910,3005,3074,3094-3095,3254,3837`;
  `client/node/scripts/build-platform-packages.mjs:222-238`;
  `docs/reference/wasm.md:7-10`; `docs/project/releasing.md:434`;
  `docs/project/nightly.md:78`; `changes/unreleased/release-wasm-brotli.added.md:1`;
  `Makefile:254-263`; `scripts/build-release-artifacts.sh:73,135-136`
- **Description:** `make build-release-wasm` and the nightly script now create
  `sysml-wasm.wasm.br` and `sysml-prod.wasm.br`, and the Node package generator requires
  them, but the CircleCI tag-release pipeline still moves, verifies, hashes, signs, and
  attests only the three original wasm assets.
- **Evidence:**
  - `build-release-binaries` runs `make build-release-wasm` then line 2910 moves only
    `sysml-wasm.wasm`, `sysml-prod.wasm.gz`, `wasm_exec.js` into `dist/wasm/`, leaving both
    `.br` files in `bin/wasm/release/`.
  - `build-release` line 3074 creates wasm SBOMs only for the two uncompressed/gzip modules;
    lines 3094-3095 fold only the three old files into `SHA256SUMS.txt` and sidecars; line
    3254 verifies provenance subjects for only `wasm/sysml-wasm.wasm`.
  - `publish-npm` line 3837 runs `npm run platform-packages -- --binaries ../../dist/grpc
    --mcp ../../dist/mcp --wasm ../../dist/wasm`. `buildWasmPackage` lists five assets
    including `sysml-wasm.wasm.br` and `sysml-prod.wasm.br` and calls `fail()` when one is
    absent, so the npm publication job aborts.
  - This contradicts `docs/reference/wasm.md:7-10` (“Stable releases ship … their Brotli
    forms … and list all of them in the signed `SHA256SUMS.txt`”) and the changelog
    fragment; `releasing.md:434` and `nightly.md:78` still list only three wasm assets.
  - `scripts/release-sbom.py` also only recognizes `.wasm` and `.wasm.gz`
    (`WASM_SUFFIXES`), so wiring `.br` into SBOM generation needs explicit handling.
- **Impact:** A stable tag release publishes an incomplete wasm asset set and `publish-npm`
  aborts in `buildWasmPackage` on the missing `.br` files; the signed manifest and SLSA
  provenance also contradict the published release contract in `docs/reference/wasm.md`.
- **Reproduction:** `python3 review/repros/build-ci/bc01_brotli_release.py`. Expected (defect present):
  exits 0 and prints `BC-1 REPRODUCED`, the four CircleCI lines at 2910/3094/3074/3254/3837
  with no `.br`, the five Node-required assets, and `Missing from CircleCI wasm release
  assets: sysml-wasm.wasm.br, sysml-prod.wasm.br`.
- **Verification result:** (2026-12-16) Verified; script exits 0 and reports exactly those
  missing assets and the simulated `publish-npm` failure.
- **Suggested fix:** Make `build-release-binaries` move and verify both `.br` files, add
  them to `SHA256SUMS.txt` and `.sha256` sidecars, include them in `build-release`’s
  manifest/provenance checks, and add release-config hygiene tests for all wasm assets;
  decide whether `.br` assets get SBOMs (extend `release-sbom.py` to decompress/describe
  Brotli) or document the exemption. Update `releasing.md` and `nightly.md`. Prefer making
  CircleCI call `scripts/build-release-artifacts.sh` (or a shared helper) so the nightly
  and tag paths cannot drift again.

### BC-2 — High — `rebaseline.yml` runs PR-head-controlled scripts/actions in a write-capable `pull_request_target` job

- **Confidence:** Confirmed (structural; dynamic exploit not run)
- **Location:** `.github/workflows/rebaseline.yml:6-9,62-66,74-91,102-117,138-169`
  and local `uses: ./.github/actions/...` steps (`pip-install`, `pilot-validator`,
  `corpora`, `rebaseline-record`)
- **Description:** The `pull_request_target` job checks out the PR head SHA with
  `actions/checkout`, passing `token: ${{ secrets.REBASELINE_TOKEN || github.token }}`
  and default credential persistence, and then executes scripts/actions from that checkout
  under `contents: write`, `pull-requests: write`, and `statuses: write`.
- **Evidence:** When a maintainer applies the `ci:rebaseline` label to a same-repository
  PR, the job runs `scripts/ci-install-buf.sh`, `download-pilot-json-exporter.sh`,
  `download-pssm-suite.sh`, and local composite actions from the PR tree, plus `tools/`
  recorders. Although the checkout uses `head.sha` (fixing the earlier mutable-ref TOCTOU),
  a same-repo branch can modify those files to execute arbitrary commands with the job
  token and, when set, the `REBASELINE_TOKEN` secret. The persisted checkout credential is
  also readable from `.git/config` by that code.
- **Impact:** A contributor able to push a same-repository branch can modify any executed
  script or local action; when a maintainer applies `ci:rebaseline`, that code runs with
  write-capable repository tokens and, when configured, the `REBASELINE_TOKEN` secret.
- **Reproduction:** `python3 review/repros/build-ci/bc02_rebaseline_privileged.py` (deterministic
  static workflow audit; no workflow dispatch or credentials used). Expected (defect present):
  exits 0, prints `BC-2 REPRODUCED`, the `pull_request_target` label trigger and write
  permissions, the PR-head checkout/token lines, and the four PR-tree composite actions plus
  three PR-tree scripts.
- **Verification result:** (2026-12-16) Verified; script exits 0 and reports the checkout at
  `rebaseline.yml:75`, token at `:81`, permissions at `:65-68`, and PR-tree actions/scripts.
- **Suggested fix:** Do not execute PR-head code in the privileged context. Check out and
  run all scripts/actions from the trusted base (`develop`/default branch), read the PR
  tree only as data for merge/recording, use `persist-credentials: false`, and push with a
  narrowly scoped token/App in a dedicated final step. Alternatively require an explicit
  reviewed action/trusted workflow.

### BC-3 — Medium — Committed `doc-counts` figures have no CI freshness gate

- **Confidence:** Confirmed
- **Location:** `Makefile:949-956`; `.github/actions/rebaseline-record/action.yml:57`;
  `.github/workflows/pr.yml` docs/static jobs (no invocation); `.circleci/config.yml`
  `go-static` (no invocation); `scripts/check-doc-figures.py:45-46`
- **Description:** `make docs-counts` runs `go run -C tools ./cmd/doc-counts -check`, but
  the only CI invocation is inside the manually labeled rebaseline action. PR and
  CircleCI static jobs run `check-doc-figures.py`, which intentionally skips everything
  inside `doc-counts:begin`/`doc-counts:end` markers.
- **Evidence:** `grep -rn 'doc-counts -check' .github .circleci` finds no workflow step;
  `docs/project/spec-compliance/...` explicitly says `go run -C tools ./cmd/doc-counts
  -check` fails in CI when rendered blocks disagree; `go run -C tools ./cmd/doc-counts
  -check` exits 0 on the current tree. Stale `analysis-libraries` and
  `validation-census-summary` blocks (and generated figure blocks not separately checked
  by `tools/referee/diff`) can merge.
- **Impact:** A pull request can merge with stale generated `doc-counts` blocks, including
  `analysis-libraries` and `validation-census-summary`, so published documentation figures
  disagree with the committed baselines; the freshness gate exists but is never exercised
  on PRs or branch builds.
- **Reproduction:** `python3 review/repros/build-ci/bc03_doc_counts_ci.py` (deterministic scan
  of workflow/action/CircleCI config files; comment lines ignored). Expected (defect
  present): exits 0, prints `BC-3 REPRODUCED`, no matching CI invocation, only the
  label-triggered `rebaseline-record` caller of `make docs-counts`, and the other census
  checks in `pr.yml`.
- **Verification result:** (2026-12-16) Verified; script exits 0 and reports zero CI
  `doc-counts -check` invocations; the only `make docs-counts` caller is
  `.github/actions/rebaseline-record/action.yml:57`.
- **Suggested fix:** Add `go run -C tools ./cmd/doc-counts -check` to
  `pr.yml`’s `static-and-integrity` job and `.circleci/config.yml`’s `go-static` job
  (gated on the same service/project inputs as other Go gates; no network required), and
  add a hygiene test asserting the wiring.

### BC-4 — Medium — Metamodel generation checks run only post-merge, not on pull requests

- **Confidence:** Confirmed
- **Location:** `.circleci/config.yml:1008-1049` (`go-gates`, in CircleCI's
  `build-test`/release workflows); `.github/workflows/pr.yml` (no `ontology-table-check`,
  `python-metamodel-check`, or `dotnet-metamodel-check`); `Makefile:636-663`;
  `tests/ontology/ontology_test.go:198-215`
- **Description:** `make ontology-table-check` (downloads pinned `SysML.ecore` and runs
  `tools/gen/ontology -check`), `make python-metamodel-check`, and
  `make dotnet-metamodel-check` are absent from the PR workflow (and from the merge-queue
  run of it). The Go test only checks that `table.go`’s recorded tag/commit matches
  `scripts/pilot-pin.sh`; it does not verify the table content against the metamodel or the
  derived Python/C# files against the table.
- **Evidence:** `grep` shows the three checks only at `.circleci/config.yml:1040,1044,1048`;
  `pr.yml` has no matching step. A PR changing `internal/translate/rdf/ontology/table.go`
  without regenerating `client/python/opensysml/metamodel/_generated.py` or
  `client/dotnet/src/OpenMBEE.OpenSysML.Metamodel/Generated.cs` can pass PR and queue
  checks until the next branch build/release.
- **Impact:** A PR changing the ontology table or its generators can merge while the
  generated Python and .NET metamodel sources are stale; the mismatch is only detected
  later on CircleCI branch/tag runs, delaying feedback and potentially shipping an
  inconsistent generated client surface.
- **Reproduction:** `python3 review/repros/build-ci/bc04_metamodel_ci.py`. Expected (defect
  present): exits 0, prints `BC-4 REPRODUCED`, no PR-workflow matches, all three checks at
  `.circleci/config.yml:1040,1044,1048`, and that `ontology_test.go` checks only the pin
  tag/commit, not generated Python/.NET files.
- **Verification result:** (2026-12-16) Verified; script exits 0 with the three CircleCI
  `go-gates` commands and PR matches `none`.
- **Suggested fix:** Add all three checks to `pr.yml`’s static/derived job (cache
  `build/pilot-metamodel` keyed on the download script + `pilot-pin.sh`), and include
  `ontology-table-check`, `python-metamodel-check`, `dotnet-metamodel-check` in the
  `rebaseline-record` recorder list if those generated files are allowed to move.

### BC-5 — Medium — `api/proto/**` changes run only Go stub checks in quick/queue tiers; client stub-freshness gates are skipped

- **Confidence:** Confirmed
- **Location:** `scripts/ci-changed-areas.sh:26,99-122`; `.github/workflows/pr.yml:191-203`
  (Go stubs check), `:1752-1758` (TS), `:1902-1918` (Python), `:2003-2010` (Rust),
  `:2056-2063` (C#); `scripts/ci-changed-areas-test.sh:171,225`
- **Description:** A change to `api/proto/sysml.proto` matches `service_pattern`
  (`api/proto/`) and sets `go=true`, but `client_fanout` is false on the quick tier
  (PR push) and the queue tier (merge queue), and the node/python/rust/dotnet area emits
  do not include `api/proto/`. Only the Go tests job’s `rest` shard regenerates and diffs
  `api/proto` (Go stubs); the TypeScript, Python, Rust, and C# stub regeneration/diff
  checks live only in the per-client jobs.
- **Evidence:** Running the changed-areas script for `api/proto/sysml.proto` with
  `CI_TIER=quick` emits only `go=true`; with `CI_TIER=queue` it emits `go=true` and
  `docs=true`, with `node`/`python`/`rust`/`dotnet` all false. The area test explicitly
  asserts `quick_case_ proto go api/proto/sysml.proto`, and it has no queue case. A stale
  generated client stub can pass both required PR checks and the merge queue, and only
  fail in the nightly/full tier or on a release tag.
- **Impact:** A schema-only PR can pass quick checks and the merge queue with stale
  TypeScript, Python, Rust, or C# generated stubs; the drift is only caught by the full
  tier or at release time, after the schema change has landed.
- **Reproduction:** `python3 review/repros/build-ci/bc05_proto_changed_areas.py` (runs the real
  `scripts/ci-changed-areas.sh` on synthetic input `api/proto/sysml.proto` in quick, queue,
  and full tiers; no tree changes). Expected (defect present): exits 0, prints
  `BC-5 REPRODUCED`, quick `go=true` with all clients false, queue `go=true docs=true` with
  all four clients false, full with all clients true, and the five stub-check lines.
- **Verification result:** (2026-12-16) Verified; script exits 0 and reports the quick/queue
  client omissions exactly as above.
- **Suggested fix:** Route `api/proto/**` changes to the client areas whose stubs derive
  from it (or move all four buf checks into the Go static job with the pinned buf binary
  and required tooling), and update `scripts/ci-changed-areas-test.sh` and the CI
  coverage tests accordingly.

### BC-6 — Medium — Release gate waits only on `SHA256SUMS.txt.bundle` presence while CircleCI uploads all assets in one `ghr` invocation

- **Confidence:** Suspected (structural ordering issue; race not dynamically exercised)
- **Location:** `scripts/wait-for-release-gate.sh:14-27`;
  `.circleci/config.yml:4620-4666`; `.github/workflows/release-pypi.yml:146-203`;
  `.github/workflows/release-windows.yml:307,348`
- **Description:** The gate script’s header claims CircleCI publishes
  `SHA256SUMS.txt.bundle` last, but `publish-github-release` moves every asset into
  `dist/release/` and uploads them with a single `ghr` invocation; there is no separate
  final upload of the manifest/bundle. The tiny `.bundle` can become visible before the
  larger wheels/sdists/archives finish, so `release-pypi` can pass the gate and then fail
  or see an incomplete `gh release download`, and `release-windows` can start publishing
  signed assets alongside an unfinished release.
- **Evidence:** `wait-for-release-gate.sh:18-27` checks only `.assets[].name` contains
  `SHA256SUMS.txt.bundle`; `release-pypi.yml:152` waits and `:161-168` immediately downloads
  the wheel, sdist, and five kernel wheels. `ghr` has no `--draft`/publish-last sequencing
  here (the release is created/updated before the `ghr` upload finishes).
- **Impact:** If the small bundle becomes visible before the larger wheel/sdist/archive
  uploads finish, `release-pypi` can immediately start `gh release download` and fail or
  fetch incomplete distributions; `release-windows` can likewise publish signed assets
  beside an unfinished release. The structural race is confirmed; an actual intermittent
  upload failure was not observed live.
- **Reproduction:** `python3 review/repros/build-ci/bc06_release_gate.py`. This deterministically
  audits the single `ghr ... dist/release/` upload, then executes the real
  `scripts/wait-for-release-gate.sh` with a temporary fake `gh` that advertises only
  `SHA256SUMS.txt.bundle` and the matching commit. Expected (defect present): exits 0, prints
  `BC-6 REPRODUCED`, one `ghr` line, simulated asset list `['SHA256SUMS.txt.bundle']`, and
  gate exit status 0 / `Release v1.2.3 is published...`.
- **Verification result:** (2026-12-16) Verified deterministically; gate accepted the
  bundle-only release and printed its success message. The upload-order race itself is
  inferred from the single-upload ordering and not reproduced against GitHub.
- **Suggested fix:** Upload the manifest/bundle/provenance in a separate final step after
  the bulk assets, or create/upload as a draft and publish the release last; alternatively
  make the gate wait until every required asset name is present and the release is not a
  draft. Add a check to `tests/hygiene/release_config_test.go` holding the ordering.

### BC-7 — Medium — Dockerfile base images use mutable tags

- **Confidence:** Confirmed
- **Location:** `Dockerfile:12,42`; `tests/hygiene/container_image_test.go:15-45`
- **Description:** The builder stage uses `golang:1.27.4-alpine` and the runtime stage uses
  `gcr.io/distroless/static-debian12:nonroot`; both are tag references without image
  digests. The hygiene test only compares the builder tag text to `go.mod`’s toolchain, so
  either registry tag can be retargeted without a repository change. This contrasts with
  the project’s digest/commit pinning of actions, buf, cvc5, syft, and cosign.
- **Evidence:** `grep -n '^FROM' Dockerfile` shows no `@sha256:`; `publish-docker`
  checks built binary versions/health but builds from those mutable tags. `make docker`
  likewise uses the same tags.
- **Impact:** A registry tag can be retargeted to different compiler or runtime contents
  without any repository change; release and local images then silently change
  reproducibility and supply-chain inputs despite the repository’s digest pinning elsewhere.
- **Reproduction:** `python3 review/repros/build-ci/bc07_docker_tags.py`. Expected (defect
  present): exits 0, prints `BC-7 REPRODUCED` and `Dockerfile:12` /
  `Dockerfile:42` without `@sha256:`, plus that the hygiene test has no digest assertion.
- **Verification result:** (2026-12-16) Verified; script exits 0 and lists both tag-only
  `FROM` lines.
- **Suggested fix:** Pin both base images by `@sha256:` digest (keeping the readable tag
  in a comment), update `tests/hygiene/container_image_test.go` to assert the digest pins,
  and add a note/maintenance command for bumping them. Also consider pinning/reproducing
  `apk add make` or installing a pinned make binary.

### BC-8 — Medium — Toolchain provisioning scripts advertise digest pinning but install unpinned resolved dependency trees

- **Confidence:** Confirmed
- **Location:** `scripts/download-doc-pdf-toolchain.sh:15,74-80,91-94,120-121,137`;
  `scripts/download-sca-tools.sh:6,40-43,75-81,92-95`;
  `.github/workflows/pr.yml:1220`; `.github/actions/pip-install/action.yml:69`;
  `scripts/ci-pip-install.sh:89-105`; `.circleci/config.yml:1578`
- **Description:** `download-doc-pdf-toolchain.sh` installs `weasyprint==70.0` with pip
  without hashes and creates minimal `package.json` files for `@mermaid-js/mermaid-cli`
  and `katex` and runs `npm install`, resolving transitive npm dependencies fresh (no
  committed lockfile). `download-sca-tools.sh` claims “Every download is pinned and
  SHA-256 verified” but installs `pip-audit==2.10.1` with pip without hash verification
  and lets pip resolve its dependency tree. The GitHub workflows pass a `pip-install`
  wheelhouse to pip-audit and WeasyPrint, but that wheelhouse is itself resolved fresh from
  PyPI; `ci-pip-install.sh` records SHA256SUMS only after download for cache reuse, not
  against a pre-pinned hash set. CircleCI (`python-test`), `make sca-tools`, and local PDF
  toolchain runs call pip directly. The mermaid/katex npm trees have no lockfile, and the
  PDF cache key hashes only the script and Python version, so a restored entry can carry
  whatever transitive set was resolved at save time.
- **Evidence:** See lines above; `fetch()` verifies cargo-audit/osv-scanner only;
  `install_pip_audit` passes no `--require-hashes`; `pip-install` action keys its wheel
  cache on package specifiers/requirement files, not wheel hashes; CircleCI
  `.circleci/config.yml:1578` calls `scripts/download-sca-tools.sh pip-audit` without a
  wheelhouse; mermaid/katex use handwritten one-line package.json and `npm install`,
  unlike `scripts/asciidoc` which has a committed lockfile and `npm ci`.
- **Impact:** The same direct version pins can resolve different transitive pip/npm
  dependency trees over time, so local PDF assets, SCA tool environments, and cached CI
  entries are not reproducible or protected by pre-pinned hashes; a compromised/moved
  transitive release enters on the next fresh resolution.
- **Reproduction:** `python3 review/repros/build-ci/bc08_unpinned_provisioning.py` (deterministic
  static audit; network installs are intentionally not run, because they would fetch
  mutable trees and need Python/Node registries). Expected (defect present): exits 0, prints
  `BC-8 REPRODUCED`, the two `npm install` calls with no lockfile, `weasyprint`/`pip-audit`
  pip lines without `--require-hashes`, the script/cache-key lines, and CircleCI’s direct
  pip-audit call. This is why no live install test is needed: the defect is the absence of
  hash/lockfile enforcement in the provisioning commands.
- **Verification result:** (2026-12-16) Verified statically; script exits 0 and reports all
  unpinned commands and cache-key evidence.
- **Suggested fix:** Commit lockfiles (with npm integrity hashes) for mermaid-cli and katex
  and use `npm ci`, or generate a wheelhouse with hashes and install with
  `--require-hashes`; pin/verify pip-audit wheels (or route it through the existing
  `pip-install` action/wheelhouse in CI and document the local fallback). Include the
  lockfile/wheel hashes in cache keys.

### BC-9 — Medium — `dotnet-test` floats `ubuntu-latest` and uses older action majors

- **Confidence:** Confirmed
- **Location:** `.github/workflows/pr.yml:2024,2034,2041,2067,2152,2159,2183`;
  `.github/workflows/upstream-drift.yml:34`; `ci/config.example.json:16`
- **Description:** Every other Linux job in `pr.yml` pins `ubuntu-24.04`, while
  `dotnet-test` uses `ubuntu-latest`; `upstream-drift` also floats `ubuntu-latest`. The
  `ci/config.example.json` `runner_pin` check is configured to require `ubuntu-24.04` and
  forbid `ubuntu-latest` in `.github/workflows/pr.yml`; using the example config as
  documented makes the watcher reject every PR close/reopen because the file contains
  `ubuntu-latest`. The dotnet jobs also pin `actions/checkout@v4.4.0` (both jobs),
  `download-artifact@v4.3.0` (`dotnet-test`), and `setup-python@v5.6.0` (`dotnet-native`)
  while the rest of the workflow uses checkout v7.0.1, download-artifact v8.0.2, and
  setup-python v7.1.0; Dependabot’s minor/patch grouping will not move these majors.
- **Evidence:** `grep -n ubuntu-latest` and action pin counts above; `tests/hygiene`
  passes because no test holds non-setup action pins to one SHA or forbids `ubuntu-latest`
  in `pr.yml`.
- **Impact:** With the repository’s example `ci` watcher config, `pin_ok()` returns false
  because `pr.yml:2024` contains `ubuntu-latest`, so automated close/reopen authorization is
  blocked for every PR; the dotnet jobs also drift with hosted-runner updates and remain on
  older action majors that the Dependabot grouping will not upgrade.
- **Reproduction:** `python3 review/repros/build-ci/bc09_runner_action_pins.py`. Expected
  (defect present): exits 0, prints `BC-9 REPRODUCED`, `pin_ok() result ...: False`, the
  `pr.yml:2024` and `upstream-drift.yml:34` `ubuntu-latest` lines, and three actions with
  mixed versions (`checkout`, `download-artifact`, `setup-python`).
- **Verification result:** (2026-12-16) Verified; script exits 0 and reports the false
  watcher predicate and the version counts (e.g. checkout v4.4.0 x4 / v7.0.1 x77).
- **Suggested fix:** Set `dotnet-test` to `runs-on: ubuntu-24.04` (or update the
  `runner_pin` policy and docs consistently), align the action pins or document why the
  dotnet jobs need older majors, and add a hygiene test that all uses of each action share
  one pinned SHA and that `runner_pin`’s forbidden string is absent.

### BC-10 — Low — Native builds omit `-trimpath`, embedding builder paths in released binaries

- **Confidence:** Confirmed
- **Location:** `Makefile:19-20` (`GO_BUILD`/`GO_INSTALL`); native build targets at
  `Makefile:167,177,184,191,212,219,227,233,239,268`; contrast wasm builds at
  `Makefile:257,259,282,292,301,302,1007,1010`;
  `docs/project/performance-release-0.10.1-vs-0.10.0.md:128` claims `make build` uses
  `-trimpath`
- **Description:** `GO_BUILD := CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)"` has no
  `-trimpath`, so native release/Docker binaries embed absolute checkout paths in their
  Go pclntab/build info. This leaks build-machine paths and makes artifacts depend on the
  builder directory; `release-sbom.py` rejects builder paths in SBOM text but not in the
  binaries.
- **Evidence:** A fresh `CGO_ENABLED=0 go build` of `./cmd/sysml-lsp` contains
  `/home/fernando/Build/OpenSysML/internal/syntax/source/...` (see repro notes); the
  existing `bin/sysml` has 760 occurrences of the builder path. The wasm targets already
  pass `-trimpath`, while the current performance release note and archived notes claim
  `make build*` uses it.
- **Impact:** Release and Docker binaries embed the builder checkout path, leaking
  build-machine layout and making binaries depend on the builder directory; the
  performance documentation also claims `-trimpath` that native builds do not pass.
- **Reproduction:** `python3 review/repros/build-ci/bc10_trimpath.py` (builds `./cmd/sysml-lsp`
  with `CGO_ENABLED=0` into a temporary directory, scans the binary for the checkout path,
  and deletes the temporary directory). Expected (defect present): exits 0, prints
  `BC-10 REPRODUCED`, the two `GO_BUILD`/`GO_INSTALL` lines without `-trimpath`, sample
  embedded paths, and the performance-note line.
- **Verification result:** (2026-12-16) Verified dynamically; the fresh probe binary contained
  `/home/fernando/Build/OpenSysML` 876 times (existing `bin/sysml`: 760 times), including
  `internal/syntax/source/...` paths.
- **Suggested fix:** Add `-trimpath` to `GO_BUILD` and `GO_INSTALL`, verify in
  release-artifact checks that no builder path appears (e.g. `strings` test), and fix the
  documentation claims.

### BC-11 — Low — SysIDE provisioning cache ignores pin changes and clones mutable refs

- **Confidence:** Confirmed
- **Location:** `scripts/download-syside.sh:48-52,70-74,106-110`
- **Description:** The fast path returns “already built” whenever `validate-syside`,
  `syside-pin.txt`, and `sysml.library` exist, without comparing `syside-pin.txt` with the
  current pin. Both `git clone` commands use mutable tags/branches (`$SYSIDE_TAG`,
  `$SYSIDE_STDLIB_BRANCH`) and never assert a commit hash, despite the script’s “Everything
  is pinned” comment. Changing `SYSIDE_TAG`/`SYSIDE_SPEC` on a host with an old build
  silently keeps the old tools; a retargeted tag is not detected.
- **Evidence:** `scripts/download-syside.sh:48-52` exits 0 when launcher, pin, and library
  exist without comparing the pin; `:76` and `:107` clone by `--branch` and the script has
  no `rev-parse`/commit assertion. The reproducer accepted a stale `0.0.0/1999-01` stamp
  for a `9.9.9/2099-01` request with exit 0.
- **Impact:** Re-pinning SysIDE on a developer or CI host that already has `build/syside/`
  silently keeps the old toolchain and reports success, so differential results are
  attributed to the wrong pin; mutable tags/branches can also be retargeted without a
  repository change.
- **Reproduction:** `python3 review/repros/build-ci/bc11_syside_cache.py` (copies the script
  into a temporary fake repository with stale `syside-pin.txt` = 0.0.0/1999-01 and runs it
  with `SYSIDE_TAG=9.9.9 SYSIDE_SPEC=2099-01`; no network or repo writes). Expected (defect
  present): exits 0, prints `BC-11 REPRODUCED`, exit status 0, `SysIDE already built at
  /tmp/.../build/syside`, and the two mutable `git clone --branch` lines with no commit
  assertion.
- **Verification result:** (2026-12-16) Verified dynamically against the copied script; it
  accepted the stale pin and exited 0. The upstream tag/branch pinning gap is confirmed by
  static inspection (no `rev-parse`/commit assertion in the script).
- **Suggested fix:** Compare the stamp with the current pin (including `SYSIDE_SPEC` and
  stdlib branch/commit), pin both repositories by commit and assert `HEAD^{commit}` after
  clone, as `scripts/pilot-pin.sh` does.

### BC-12 — Low — `install.sh` masks a failing binary in its post-install run check, especially for `nightly`

- **Confidence:** Confirmed
- **Location:** `install.sh:615-626`
- **Description:** `reported=$("$bin_dir/$tool$exe" --version 2>&1 | head -n 1) || fail ...`
  uses a pipeline under POSIX `sh` with no `pipefail`: the pipeline status is `head`’s
  (success), so `|| fail` never runs when the binary fails. For `--version nightly`, the
  tag comparison is skipped as well, so an installed nightly binary that exits non-zero
  with no output is reported as an empty line and the install succeeds.
- **Evidence:** `install.sh:617` uses `reported=$(... --version 2>&1 | head -n 1) || fail`;
  the shebang is POSIX `/bin/sh` and `pipefail` is absent; nightly skips the tag comparison.
  Replaying that pipeline with a binary exiting 7 produced shell exit 0 and
  `check completed; reported=<broken binary>`.
- **Impact:** Installation can report success even when the installed tool cannot execute
  (`--version` exits nonzero); the nightly path skips the tag comparison as well, leaving
  users with a silently broken installation.
- **Reproduction:** `python3 review/repros/build-ci/bc12_install_version_check.py`. It checks
  the exact `install.sh:617` pipeline and replays it under `/bin/sh` with a temporary fake
  binary that prints `broken binary` and exits 7 while `version=nightly`. Expected (defect
  present): exits 0, prints `BC-12 REPRODUCED`, the `install.sh:617` line, and the replicated
  check’s exit status 0 with `check completed; reported=<broken binary>`.
- **Verification result:** (2026-12-16) Verified dynamically; the replicated POSIX-sh
  pipeline reported success despite the fake binary’s exit 7.
- **Suggested fix:** Capture the binary’s output and exit status without a pipe
  (`reported=$("$bin_dir/$tool$exe" --version 2>&1); status=$?`) or explicitly take the
  first line in shell, and/or run the same check for nightly (require a non-empty version
  line and exit status 0). Add an `install-test.sh` case with a nightly tool that exits
  non-zero.

### BC-13 — Low — Internal-label checker does not scan several published documentation trees

- **Confidence:** Confirmed
- **Location:** `scripts/check-doc-ids.py:22-35`; `mkdocs.yml:235-256` (published
  `docs/clients/**`, `docs/cli.md`, `docs/manual/**`, etc.)
- **Description:** `READER_FACING` omits `docs/clients/**`, `docs/cli.md`,
  `docs/clients.md`, `docs/community.md`, `docs/documentation.md`, `docs/downloads.md`, and
  `docs/manual/**` even though these are published pages. `check-doc-ids.py` therefore
  silently accepts internal work-item labels in those reader-facing pages.
- **Evidence:** `scripts/check-doc-ids.py:22-35` lists only `docs/index.md`, `docs/guide`,
  `docs/reference`, `docs/internals`, `docs/tutorials`; the fixture run accepted `wave 12A`
  in `docs/clients/example.md` with exit 0 and rejected the same text under `docs/guide`.
- **Impact:** Internal work-item labels can be published in unchecked reader-facing pages
  (`docs/clients/**`, `docs/cli.md`, `docs/manual/**`, and others), exposing bookkeeping
  that readers cannot resolve.
- **Reproduction:** `python3 review/repros/build-ci/bc13_doc_ids_scope.py` (copies the checker
  into a temporary fixture, places `wave 12A` in `docs/clients/example.md` and then in
  `docs/guide/example.md`). Expected (defect present): exits 0, prints `BC-13 REPRODUCED`,
  run 1 exit 0 with `No internal work-item labels...` despite the `docs/clients` label, and
  run 2 exit 1 catching the same text under `docs/guide`.
- **Verification result:** (2026-12-16) Verified dynamically; the checker silently accepted
  the omitted tree and caught the identical label in a scanned tree.
- **Suggested fix:** Derive the scanned set from `docs/**` minus the explicitly exempt
  engineering records (`docs/project/**` except the archived changelog), or add the
  missing paths to `READER_FACING`, and add a test with a label in `docs/clients/**`.

### BC-14 — Low — WebAssembly build help/docs say seven commands; the build produces nine

- **Confidence:** Confirmed
- **Location:** `Makefile:141-145,275`; `docs/reference/wasm.md:24,28-31`; vs
  `bin/wasm/js` (ignored build output)
- **Description:** `COMMANDS` has five commands and `WASM_COMMANDS` adds four, yielding nine
  (`sysml`, `sysml-lsp`, `sysml-grpc`, `sysml-jupyter-kernel`, `sysml-mcp`, `sysml-engine`,
  `sysml-syntax`, `sysml-core`, `sysml-wasm`). The Makefile help text and the wasm reference
  list only seven (omitting `sysml-jupyter-kernel` and `sysml-mcp`), while `make
  build-wasm` builds all nine.
- **Evidence:** `Makefile:141` lists five `COMMANDS`, `Makefile:145` expands
  `WASM_COMMANDS` to nine, `Makefile:275` says “seven commands”; `docs/reference/wasm.md:24`
  says “seven commands each” and lists seven names. Parse output confirmed missing
  `sysml-jupyter-kernel` and `sysml-mcp`.
- **Impact:** Users reading the Makefile help or wasm reference get an incomplete build
  contract (seven commands) while `make build-wasm` actually produces modules for nine
  commands, omitting `sysml-jupyter-kernel` and `sysml-mcp`.
- **Reproduction:** `python3 review/repros/build-ci/bc14_wasm_command_count.py`. Expected
  (defect present): exits 0, prints `BC-14 REPRODUCED`, the five `COMMANDS`, all nine
  expanded `WASM_COMMANDS`, the seven documented commands, and `Missing from docs:
  sysml-jupyter-kernel, sysml-mcp`.
- **Verification result:** (2026-12-16) Verified statically; script exits 0 and reports the
  9-vs-7 mismatch.
- **Suggested fix:** Update the Makefile target comment and `docs/reference/wasm.md` to
  list all nine commands (or explicitly split shipped vs internal commands with a
  consistent list).

### BC-15 — Low — `.gitignore` `/src/` rule is malformed and ineffective

- **Confidence:** Confirmed
- **Location:** `.gitignore:37`
- **Description:** The line `/src/  # Legacy Python layout shadow directory (superseded by
  client/python/)` puts an inline comment on a gitignore pattern. Git does not strip inline
  `#` comments; `git check-ignore --no-index src/foo.py` reports not ignored. The legacy
  `/src/` shadow directory would not be ignored.
- **Evidence:** `.gitignore:37` is `/src/  # Legacy Python layout shadow directory ...`;
  `git check-ignore --no-index -q src/foo.py` exits 1 (not ignored).
- **Impact:** The intended ignore rule for the legacy `/src/` shadow directory is
  ineffective; files created there would be untracked but not ignored, risking accidental
  commits or noisy `git status`.
- **Reproduction:** `python3 review/repros/build-ci/bc15_gitignore_src.py` (runs read-only
  `git check-ignore --no-index -q src/foo.py` and prints `.gitignore:37`). Expected (defect
  present): exits 0, prints `BC-15 REPRODUCED`, the inline-comment line, and check-ignore
  exit status 1 (not ignored).
- **Verification result:** (2026-12-16) Verified dynamically; `git check-ignore` returns 1
  for `src/foo.py`.
- **Suggested fix:** Move the comment to its own line (`# ...`) or remove the trailing
  comment; add a test/probe if this path is expected to stay ignored.

### BC-16 — Low — Packaging, editor, and service metadata drift from current sources

- **Confidence:** Confirmed
- **Location:** `editors/vscode/THIRD_PARTY_NOTICES.md:5-6`;
  `editors/vscode/package.json:399`; `editors/vscode/package-lock.json:2243-2245`;
  `packaging/msi/opensysml.wxs:40`; `packaging/winget/OpenMBEE.OpenSysML/OpenMBEE.OpenSysML.locale.en-US.yaml:29`;
  `deploy/sysml-mcp/systemd/sysml-mcp.service:5`; `packaging/msi/README.md:49`
- **Description:** The shipped VS Code third-party notice names `elkjs` 0.12.1 while the
  extension declares and locks `elkjs` 0.13.0. The current documentation site is
  `https://runtime.opensysml.org/` (`mkdocs.yml:6`, `docs/CNAME`), but the MSI help link,
  Winget `DocumentUrl`, and the systemd unit's `Documentation=` link still use the old
  `https://open-mbee.github.io/OpenSysML/` host. The MSI README also lists only `Core`,
  `GrpcService`, and `Z3` as feature ids even though the WXS defines `McpServer` and the
  table above it documents the MCP server.
- **Evidence:** `editors/vscode/THIRD_PARTY_NOTICES.md:5` says elkjs 0.12.1 while
  `package.json:399`/`package-lock.json:2243-2245` say 0.13.0; old host appears at
  `packaging/msi/opensysml.wxs:40`, `packaging/winget/.../OpenMBEE.OpenSysML.locale.en-US.yaml:29`,
  and `deploy/sysml-mcp/systemd/sysml-mcp.service:5`; WXS defines `McpServer` but
  `packaging/msi/README.md:49` lists only `Core`, `GrpcService`, `Z3`.
- **Impact:** The shipped VS Code notice misstates the bundled elkjs version, Windows
  installer/Winget help links point at the old documentation host instead of the canonical
  site, and the MSI README omits the `McpServer` feature id.
- **Reproduction:** `python3 review/repros/build-ci/bc16_metadata_drift.py`. Expected (defect
  present): exits 0, prints `BC-16 REPRODUCED`, notice `0.12.1` vs manifest/lock `0.13.0`,
  the three old-host lines, WXS feature ids including `McpServer`, and README ids missing it.
- **Verification result:** (2026-12-16) Verified statically; script exits 0 and prints all
  three metadata drifts with exact file:line locations.
- **Suggested fix:** Update the elkjs version, the packaged URLs (check whether the old
  host redirects intentionally and still point user-visible links at the canonical site),
  and the MSI README feature-id list; add a packaging/docs test for current direct
  dependency versions and the canonical URL where practical.

### BC-17 — Info — `go mod verify` is not part of any CI gate

- **Confidence:** Confirmed
- **Location:** `.github/workflows/pr.yml`, `.circleci/config.yml`, `Makefile`,
  `Dockerfile` (only `go mod download` appears)
- **Description:** CI downloads modules with `go mod download`, which checks hashes for
  downloaded modules, but no job runs `go mod verify` (and `go mod verify -C tools`) to
  verify the module cache. Low practical risk because caches are per-job/fresh, but it is
  the one module-integrity command omitted from the static gate.
- **Evidence:** Scanning `.github/workflows/**`, `.github/actions/**`,
  `.circleci/config.yml`, `Makefile`, and `Dockerfile` finds zero `go mod verify`
  invocations; the four `pr.yml` `go mod download` lines and `Dockerfile:30` are the only
  module-cache commands.
- **Impact:** Module downloads are hash-checked when first downloaded, but no CI job
  explicitly verifies the populated module cache; a corrupted or unexpectedly changed cache
  entry lacks the `go mod verify` static gate.
- **Reproduction:** `python3 review/repros/build-ci/bc17_gomodverify.py` (deterministic scan
  of workflows, actions, CircleCI, Makefile, Dockerfile). Expected (defect present): exits
  0, prints `BC-17 REPRODUCED`, no `go mod verify` matches, and lists the `go mod download`
  commands instead. Why not dynamic: the finding is a CI wiring omission; running
  `go mod verify` manually succeeds locally and cannot demonstrate absence from CI.
- **Verification result:** (2026-12-16) Verified statically; no CI/build file invokes
  `go mod verify`; both `go mod verify` and `go -C tools mod verify` pass when run manually.
- **Suggested fix:** Add `go mod verify` and `go mod verify -C tools` to
  `pr.yml`’s `static-and-integrity` job and CircleCI `go-static`.

### BC-18 — Info — Two fetch scripts allow HTTP redirects unlike the repository HTTPS-only helper

- **Confidence:** Confirmed
- **Location:** `scripts/download-omg-json-schema.sh:32`;
  `scripts/check-upstream-drift.sh:124`; contrast `scripts/fetch-https.sh:13-15` and
  `scripts/build-msi.sh:116`
- **Description:** `download-omg-json-schema.sh` and `check-upstream-drift.sh` invoke
  `curl --location` without `--proto '=https' --proto-redir '=https'`, so a redirect from
  the remote host can downgrade to plain HTTP. The schema download still verifies its
  pinned SHA-256, so integrity is protected; the upstream-drift report compares
  unauthenticated HTTP-fetched page text if such a downgrade occurs.
- **Evidence:** `scripts/download-omg-json-schema.sh:32` uses `curl ... --location` and
  `scripts/check-upstream-drift.sh:124` uses `curl -fsSL --max-time 60`, both without
  `--proto '=https'`/`--proto-redir '=https'`; `scripts/fetch-https.sh:13` and
  `scripts/build-msi.sh:116` include both flags.
- **Impact:** A remote redirect could downgrade the transfer to plain HTTP. The schema
  fetch still verifies its pinned SHA-256, so tampering fails closed, but the
  upstream-drift report trusts unauthenticated page text and could be fed tampered
  version data over an intermediate HTTP hop.
- **Reproduction:** `python3 review/repros/build-ci/bc18_curl_redirects.py`. Expected (defect
  present): exits 0, prints `BC-18 REPRODUCED`, the two `curl` lines missing
  `--proto '=https' --proto-redir '=https'`, and contrasts `fetch-https.sh:13` /
  `build-msi.sh:116` which include both. Why not dynamic: redirect behavior depends on a
  live remote server; the missing curl flags are deterministic static evidence of the
  permitted downgrade.
- **Verification result:** (2026-12-16) Verified statically; script exits 0 and prints both
  vulnerable lines and the HTTPS-only contrast lines.
- **Suggested fix:** Route both through `scripts/fetch-https.sh` where its retry/timeout
  behavior fits, or add `--proto '=https' --proto-redir '=https'` to the direct `curl`
  invocations and test the arguments in shell tests.

## Additional observations (non-findings / low priority)

- `make docs-check` does not include `make man-check`; the PR docs job runs `make
  man-lint`, while `make man-check` (Go tests + lint) runs in CircleCI `go-static`; PR Go
  tests also run the `cmd/*` man-page tests, so coverage exists.
- Changes to an *unclaimed* root file (`Dockerfile`, `docs-requirements.txt`,
  `sonar-project.properties`, `deploy/**`) trigger the full tier because the changed-areas
  script turns all areas on; this is safe (over-testing) but expensive.
- `scripts/mcp-registry-txt-record.sh` prints a *command* that derives the seed rather than
  the seed itself; it was probed with a temporary key and matches its “never written to the
  terminal” comment.
- `scripts/install-test.sh` and `scripts/ci-changed-areas-test.sh` passed locally;
  `install.ps1` tests are skipped on hosts without `pwsh`.

## Positive observations

- Action SHA pinning is consistent across all workflows (all third-party actions use full
  40-char SHAs; `tests/hygiene` checks cache-action pins and setup-go v6 pinning).
- Release integrity is otherwise strong: Linux static-link checks, tag stamps verified in
  built binaries/VERSIONINFO, disk checksums cross-checked against client digest tables,
  cosign keyless signing verified under pinned identities, SLSA provenance subject
  verification, and release rehearsal coverage.
- `tests/hygiene` is extensive and load-bearing: shard partitions across Makefile,
  `scripts/race-shard.sh`, CircleCI, and PR matrices; `workflow` job timeout checks; path
  mapping for packaging subtrees; container image/setup-go/buf/grpcio/cvc5/pip-cache
  lockstep checks; rebaseline/workflow guards; no production imports of `testing`.
- Shell/Python scripts checked are syntactically clean, use `set -euo pipefail` widely,
  clean temp directories with traps, and verify downloaded release/suite/tool assets by
  SHA-256 in the pilot/tool installers. The `release-sbom.py`, `ci-verified-tree.py`,
  install-script, and changed-areas tests all pass locally.
- No issue found with `install.sh`/`install.ps1` release tag resolution, manifest
  checksum verification, latest-release fallback, or Windows signed release selection in
  the local offline fixture tests.
