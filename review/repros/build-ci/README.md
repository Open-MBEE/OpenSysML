# Build / CI / Packaging Review Reproducers

Every finding BC-1 through BC-18 in `review/reports/build-ci.md` has a runnable
script in this directory. Run all of them from the repository root:

```sh
bash review/repros/build-ci/verify-all.sh
```

Expected on the reviewed tree: each script exits 0 and prints `BC-<n> REPRODUCED`,
followed by the deterministic evidence or simulated wrong output, and the run ends
with `All 18 findings reproduced.` (exit 0). If a defect is fixed, its script exits
nonzero and `verify-all.sh` reports `VERIFY FAILED`.

No script needs network access, credentials, or GitHub Actions; none modifies tracked
files. Temporary directories are created under `/tmp/opencode` (created if absent) and
removed on exit. The conventions are:

- **Exit 0 = finding reproduced** on the current tree; **nonzero = fixed or check
  could not run**.
- CI/config findings use deterministic static inspection of the checked-in workflow,
  config, or script lines, or a simulated execution of the real gate/script.
- Where a live test would be infeasible or undesirable (network dependency
  resolution, redirect behavior from a live server, GitHub upload ordering, remote
  tag retargeting), the section states why and the static/simulated proof is the
  deterministic reproduction.

---

## BC-1 — CircleCI release omits Brotli wasm assets

**Run:** `python3 review/repros/build-ci/bc01_brotli_release.py`

**Expected wrong output (exit 0):** `BC-1 REPRODUCED`; `.circleci/config.yml:2910`
moves only `sysml-wasm.wasm`, `sysml-prod.wasm.gz`, `wasm_exec.js`; lines `3094`,
`3074`, `3254` likewise omit `.br`; `buildWasmPackage` requires all five assets
including both `.br` files; prints `Missing from CircleCI wasm release assets:
sysml-wasm.wasm.br, sysml-prod.wasm.br` and the expected `publish-npm` failure message.
The script also confirms `Makefile:254-263` produces the `.br` files and
`scripts/build-release-artifacts.sh:73,135-136` includes them in the nightly path.

## BC-2 — Privileged `pull_request_target` runs PR-head code

**Run:** `python3 review/repros/build-ci/bc02_rebaseline_privileged.py`

**Expected wrong output (exit 0):** `BC-2 REPRODUCED`; `.github/workflows/rebaseline.yml:7`
shows `pull_request_target` label trigger; `:65-68` job permissions are
`contents/PR/statuses: write`; `:75` checks out
`github.event.pull_request.head.sha`; `:81` uses
`secrets.REBASELINE_TOKEN || github.token` with default credential persistence; `:63`
only guards same-repository heads; lists PR-tree composite actions
(`corpora`, `pilot-validator`, `pip-install`, `rebaseline-record`) and PR-tree scripts
(`scripts/ci-install-buf.sh:138`, `download-pilot-json-exporter.sh:151`,
`download-pssm-suite.sh:157`). This is a static workflow audit: no workflow dispatch,
label, exploit, or secret is used; the privilege hazard is structural in the YAML.

## BC-3 — No CI freshness gate for committed `doc-counts` blocks

**Run:** `python3 review/repros/build-ci/bc03_doc_counts_ci.py`

**Expected wrong output (exit 0):** `BC-3 REPRODUCED`; zero matches for
`doc-counts -check` or a `go run ... cmd/doc-counts` invocation across
`.github/workflows/**`, `.github/actions/**`, and `.circleci/config.yml`; the only
`make docs-counts` CI caller is `.github/actions/rebaseline-record/action.yml:57`;
lists the PR census/doc checks that do run (`check-doc-figures.py`,
`validation-census`, `transformation-census`, `notation-census`) and
`scripts/check-doc-figures.py:80` skipping `doc-counts` blocks. Deterministic static
coverage-gap verification; `go run -C tools ./cmd/doc-counts -check` passing locally
does not prove CI runs it.

## BC-4 — Metamodel generation checks only post-merge

**Run:** `python3 review/repros/build-ci/bc04_metamodel_ci.py`

**Expected wrong output (exit 0):** `BC-4 REPRODUCED`; `.github/workflows/pr.yml`
matches none of `ontology-table-check`, `python-metamodel-check`,
`dotnet-metamodel-check`; CircleCI `go-gates` lines `1040/1044/1048` run all three;
`tests/ontology/ontology_test.go` checks `SourceTag`/`SourceCommit` against
`scripts/pilot-pin.sh` (`True`) but not generated Python/.NET files (`False`).
Deterministic static verification of workflow coverage.

## BC-5 — Proto-only changes skip client stub checks in quick/queue

**Run:** `python3 review/repros/build-ci/bc05_proto_changed_areas.py`

**Expected wrong output (exit 0):** `BC-5 REPRODUCED`; runs the real
`scripts/ci-changed-areas.sh HEAD HEAD` with synthetic input
`api/proto/sysml.proto` per tier and prints:

```text
quick: go=true docs=false node=false python=false rust=false dotnet=false
queue: go=true docs=true  node=false python=false rust=false dotnet=false
full : go=true docs=true  node=true  python=true  rust=true  dotnet=true
```

Also lists the five stub-check lines in `.github/workflows/pr.yml` (`201`, `1756`,
`1916`, `2008`, `2063`). No tree changes; real script, deterministic.

## BC-6 — Release gate accepts only the bundle as complete

**Run:** `python3 review/repros/build-ci/bc06_release_gate.py`

**Expected wrong output (exit 0):** `BC-6 REPRODUCED`; confirms a single
`.circleci/config.yml:4660` `ghr ... dist/release/` upload with no final bundle step;
then runs the real `scripts/wait-for-release-gate.sh` with a temporary fake `gh` that
advertises only `SHA256SUMS.txt.bundle` and a matching commit. The real gate exits 0
and prints `Release v1.2.3 is published with its signed manifest and matches ...`
even though the simulated release has no wheel, sdist, or archives.

The live upload-order race is **not** reproduced against GitHub (that would require a
release run); it is inferred from the confirmed single upload invocation, while the
gate's acceptance of an incomplete asset list is reproduced dynamically.

## BC-7 — Mutable Dockerfile base image tags

**Run:** `python3 review/repros/build-ci/bc07_docker_tags.py`

**Expected wrong output (exit 0):** `BC-7 REPRODUCED`; prints `.circleci`-independent
`Dockerfile:12: FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine AS build` and
`Dockerfile:42: FROM gcr.io/distroless/static-debian12:nonroot` with no `@sha256:`;
notes `tests/hygiene/container_image_test.go` compares only the tag text. Deterministic
static verification; no Docker pull or registry query needed.

## BC-8 — Unpinned transitive provisioning trees

**Run:** `python3 review/repros/build-ci/bc08_unpinned_provisioning.py`

**Expected wrong output (exit 0):** `BC-8 REPRODUCED`; prints
`scripts/download-doc-pdf-toolchain.sh:15` reproducibility claim;
`:80` `pip install weasyprint==70.0` with no `--require-hashes`; `:91` and `:120`
minimal package.json lines plus `:94`/`:121` `npm install` with no committed
lockfile (contrast `:137` asciidoctor `npm ci` with `package-lock.json`);
`scripts/download-sca-tools.sh:6` “Every download is pinned…” claim and `:94`
pip-audit install with no `--require-hashes`; `:56`/`:81` digest-verified executable
downloads only; `.github/workflows/pr.yml:1220` cache key hashing the script and
Python version; `.github/actions/pip-install/action.yml:69` cache-key hash; notes
`scripts/ci-pip-install.sh` records hashes after download rather than requiring a
pre-pinned hash set; `.circleci/config.yml:1578` calls pip-audit directly.

A live install test is intentionally **infeasible/undesirable** here: it would need
network/PyPI/npm access and would resolve whatever mutable transitive versions exist
today, while the finding is the deterministic absence of lockfiles/hash enforcement
in the scripts.

## BC-9 — Runner pin conflict and older action pins

**Run:** `python3 review/repros/build-ci/bc09_runner_action_pins.py`

**Expected wrong output (exit 0):** `BC-9 REPRODUCED`; prints the
`ci/config.example.json` `runner_pin` config (`require=ubuntu-24.04`,
`forbid=ubuntu-latest`, file `.github/workflows/pr.yml`); evaluates the watcher logic
`pin_ok()` and prints `False`; prints `pr.yml:2024: runs-on: ubuntu-latest` and
`upstream-drift.yml:34`; lists cross-workflow action version counts including
`actions/checkout` v4.4.0 x4 / v7.0.1 x77, `download-artifact` v4.3.0 x1 / v8.0.2 x21,
`setup-python` v5.6.0 x1 / v7.1.0 x12. Deterministic static verification; no Actions
run or watcher invocation.

## BC-10 — Native builds omit `-trimpath`

**Run:** `python3 review/repros/build-ci/bc10_trimpath.py`

**Expected wrong output (exit 0):** `BC-10 REPRODUCED`; prints `Makefile` `GO_BUILD`
and `GO_INSTALL` lines without `-trimpath`, builds `./cmd/sysml-lsp` with
`CGO_ENABLED=0` into a temporary directory, reports the absolute checkout path
`/home/fernando/Build/OpenSysML` (876 occurrences on the reviewed tree) with sample
embedded source paths, and prints the performance note at
`docs/project/performance-release-0.10.1-vs-0.10.0.md:128` claiming `-trimpath`.
Temporary binary/directory are removed on exit.

## BC-11 — SysIDE cache ignores changed pins and clones mutable refs

**Run:** `python3 review/repros/build-ci/bc11_syside_cache.py`

**Expected wrong output (exit 0):** `BC-11 REPRODUCED`; copies the real script into a
temporary fake repository containing an executable launcher, stale
`syside-pin.txt` (`SYSIDE_VERSION=0.0.0`, `SYSIDE_SPEC=1999-01`) and a library
directory; runs it with `SYSIDE_TAG=9.9.9 SYSIDE_SPEC=2099-01`. It exits 0 and prints
`SysIDE already built at /tmp/.../build/syside`, proving the cache fast path ignores
the pin; also prints the two `git clone --branch` lines (`:76`, `:107`) with no commit
assertion. No network access or repository writes. The upstream mutable tag/branch
risk is statically confirmed (no commit verification in the script) because cloning
and testing remote tags would need network access and could be retargeted meanwhile.

## BC-12 — `install.sh` masks a failing binary

**Run:** `python3 review/repros/build-ci/bc12_install_version_check.py`

**Expected wrong output (exit 0):** `BC-12 REPRODUCED`; prints
`install.sh:617: reported=$("$bin_dir/$tool$exe" --version 2>&1 | head -n 1) ||`,
confirms POSIX `#!/bin/sh` with no `pipefail`, and replays the exact pipeline under
`/bin/sh` with a temporary fake binary that prints `broken binary` and exits 7 while
`version=nightly`. The replicated check exits 0 and prints
`check completed; reported=<broken binary>`, demonstrating the `|| fail` branch is
unreachable and nightly skips the tag comparison.

## BC-13 — Internal-label checker skips published docs trees

**Run:** `python3 review/repros/build-ci/bc13_doc_ids_scope.py`

**Expected wrong output (exit 0):** `BC-13 REPRODUCED`; lists the omitted
`READER_FACING` paths (`docs/clients`, `docs/cli.md`, `docs/clients.md`,
`docs/community.md`, `docs/documentation.md`, `docs/downloads.md`, `docs/manual`);
copies the real checker into a temporary fixture and runs it twice:

```text
Fixture run 1 (docs/clients/example.md contains 'wave 12A'):
  exit status: 0
  output: No internal work-item labels in reader-facing documentation
Fixture run 2 (same text moved to docs/guide/example.md):
  exit status: 1
  output: docs/guide/example.md:1: internal label ... in reader-facing docs ...
```

Demonstrates the checker’s pattern works but the published tree is not scanned.

## BC-14 — WASM help/docs count seven commands; build produces nine

**Run:** `python3 review/repros/build-ci/bc14_wasm_command_count.py`

**Expected wrong output (exit 0):** `BC-14 REPRODUCED`; parses `Makefile`
`COMMANDS` (5) and `WASM_COMMANDS` (9), prints the `build-wasm:` help line saying
`seven commands`, the 7 commands documented in `docs/reference/wasm.md`, and
`Missing from docs: sysml-jupyter-kernel, sysml-mcp`. Deterministic static parse.

## BC-15 — `.gitignore` `/src/` rule is ineffective

**Run:** `python3 review/repros/build-ci/bc15_gitignore_src.py`

**Expected wrong output (exit 0):** `BC-15 REPRODUCED`; prints `.gitignore:37` with
the inline comment and runs read-only `git check-ignore --no-index -q src/foo.py`,
printing exit status 1 (not ignored). No temporary files or index modifications.

## BC-16 — Packaging/editor/service metadata drift

**Run:** `python3 review/repros/build-ci/bc16_metadata_drift.py`

**Expected wrong output (exit 0):** `BC-16 REPRODUCED`; prints
`editors/vscode/THIRD_PARTY_NOTICES.md:5` elkjs 0.12.1 vs manifest/lock 0.13.0;
`mkdocs.yml` site_url and `docs/CNAME` `runtime.opensysml.org` vs old
`open-mbee.github.io/OpenSysML/` in `packaging/msi/opensysml.wxs:40`,
`packaging/winget/.../OpenMBEE.OpenSysML.locale.en-US.yaml:29`, and
`deploy/sysml-mcp/systemd/sysml-mcp.service:5`; WXS feature ids `Core, GrpcService,
McpServer, Z3` vs `packaging/msi/README.md:49` missing `McpServer`. Deterministic
static parse.

## BC-17 — No CI gate runs `go mod verify`

**Run:** `python3 review/repros/build-ci/bc17_gomodverify.py`

**Expected wrong output (exit 0):** `BC-17 REPRODUCED`; scans
`.github/workflows/**`, `.github/actions/**`, `.circleci/config.yml`, `Makefile`, and
`Dockerfile`, finds no `go mod verify` invocation, and prints the four `go mod
download` lines in `pr.yml` (`188`, `280`, `1001`, `2525`) plus `Dockerfile:30`.
Deterministic static coverage-gap verification; running `go mod verify` manually
succeeds but cannot demonstrate absence from CI.

## BC-18 — Two fetch scripts allow HTTP redirects

**Run:** `python3 review/repros/build-ci/bc18_curl_redirects.py`

**Expected wrong output (exit 0):** `BC-18 REPRODUCED`; prints
`scripts/download-omg-json-schema.sh:32` and `scripts/check-upstream-drift.sh:124`
with missing `--proto '=https' --proto-redir '=https'`, contrasted with
`scripts/fetch-https.sh:13` and `scripts/build-msi.sh:116` which include both flags.
No network access is needed: the missing curl flags are deterministic static
evidence that a redirect downgrade is permitted. The schema digest protects its
integrity; the upstream-drift page text is not integrity-checked.

---

## Full verification record

On 2026-12-16, `bash review/repros/build-ci/verify-all.sh` was run from the
repository root and all 18 scripts exited 0, printing their `BC-<n> REPRODUCED`
diagnostics and ending with:

```text
All 18 findings reproduced.
```

Temporary directories and binaries created by BC-6, BC-10, BC-11, BC-12, and
BC-13 were deleted on exit; no tracked files were modified.
