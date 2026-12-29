# OpenSysML — Roadmap

Baseline: `v0.13.0` (`df402e904b`, `Merge pull request #2654 from
Open-MBEE/hotfix/syson-frontend-node-webstorage`, 2026-11-25 — the release pull request #2641 and
the two hotfixes merged to `main` after it the same day, #2653 and #2654; `CHANGELOG.md` dates
its section 2026-11-24), counted with Go 1.27.4, the toolchain `go.mod` pins. Before it `v0.12.1`
(`b2f0e9b802`, `Merge pull request #1949 from Open-MBEE/hotfix/0.12.1`, 2026-11-05 — the pin of
`v0.12.0`, #1897, and the hotfix release), `v0.12.0` (`760c4d1fc8`, `Merge pull request #1894
from Open-MBEE/hotfix/release-version-check-sigpipe`, 2026-11-03 — the release pull request #1856
and the hotfixes #1891 and #1894), `v0.11.0` (`ddf4df000`, `Merge pull request #1435 from
Open-MBEE/release/0.11.0`, 2026-10-23), `v0.10.1` (`1c45b6e17`, 2026-10-15), `v0.10.0`
(`08ef39784`, 2026-10-11), `v0.9.2` (`4226ad9a3`, 2026-10-05), then `v0.9.1` (`b9de3b070`,
2026-09-30), `v0.9.0` (`ee54ea03e`, 2026-09-24), `v0.8.1` (`e0ea34616`, 2026-09-16), `v0.8.0`
(`238aed650`, 2026-09-13) and `v0.7.0` (`e0fbfea5b`, 2026-09-09); how each of the tags up to
`v0.11.0` was assembled is in *What `v0.9.2`, `v0.10.0`, `v0.10.1` and `v0.11.0` released* below.
Counting the `Merge pull request` commits each tag reaches and its predecessor does not, `v0.12.0`
reaches 371 past `v0.11.0`, `v0.12.1` 2 more and `v0.13.0` 564 more, so every item the previous
refresh called *landed, unreleased* or *open against `develop`* is now in a tag but one pull
request that was closed unmerged (#1477, whose content landed as #1502). The
integration branch `develop` (`5636257e8b`, #2889, 2026-12-04) carries 187 pull requests past
`v0.13.0` (`git log --merges --first-parent v0.13.0..develop`, the back-merge of `main` #2692
among them) and nothing else is counted ahead of it: the .NET client and its NuGet publication
(#2728, #2852; I9), implied relationships as elements of the semantic model and of both export
forms (#2738, #2800, #2848), the NASA-STD-7009B library and its pass (#2542) with the NPR 7150.2D
and NASA-HDBK-1009A libraries beside it (`changes/unreleased/`), durable element ids, notation shapes and a projection
of the element form in structured renders and `Convert` (#2828), reusable FMI evaluation sessions,
a persistent parse cache for the service and a stricter redefinition rule (#2814), a WebAssembly
core without the language server's weight (#2833), and the fixes, records and tests the tracks
name below. Every status below is what `v0.13.0` carries unless the text names one of those; the
pull requests open against `develop` are named where they touch a roadmap item. A probe a track
quotes as run *at this baseline* or *against `bin/sysml`* was recorded when its item was last
walked and was not re-run by this refresh; what this refresh read or counted itself carries the
date 2026-12-04 or is in the gate table.
Read `AGENTS.md` first; it governs everything below.

> **Labels.** This is an engineering record. The RDF items keep the `D` numbers (`D1`, `D2`,
> `D3.4`, `D7`, `D8`, `D9`, `D10`, `D11`, `D12`, `D13`) that other records, the known-violations inventory
> and the ontology package's README cross-reference; `L` names the library items, `N` the native
> compilation track, `R` the release follow-through, `W` the diagram output formats a view
> rendering is written in, `F` the executor defects the conformance gate carried as
> known failures (closed), `S` the multiple-valid-executions work the executor needed before
> Track E (landed), `E` the behavior-execution semantics of the runtime; every item is now landed or
> closed by design record, and this section records how each was decided, `X` the expression forms it
> parses but does not evaluate, `Q` the runtime query surface, `A` analysis and simulation
> execution, `V` the validation census, `I` the language integrations, `B` the bindings from
> modeled elements to external data and services, `M` the embedded target, `P` the package
> layering of the Go module, and `T` the records the repository keeps — measurements, overlays
> and corpora that are neither features nor gates. Each is stated in
> full where it is introduced, and a reader who wants only the gap can ignore the label.
>
> **Status words.** *Landed* means in the tag named above, so a landed item is released; where a
> pull request merged to `develop` after the tag moved an item, the text names it and the item is
> landed but unreleased. *Open* names a pull request against `develop` that
> exists and is not merged; *conflicts* means it no longer merges cleanly onto `develop` and
> needs a rebase before review. *In progress* means the work is being implemented and has no
> pull request yet. *Not started* means exactly that. A status is taken from the pull request
> itself, never from a branch name or a commit message.

`v0.13.0`'s release carries `sysml`, `sysml-lsp`, `sysml-grpc`, `sysml-mcp` and
`sysml-jupyter-kernel` for five platforms (Linux and macOS on amd64 and arm64, Windows on amd64),
the `opensysml-<platform>` bundles, the WebAssembly modules (`sysml-wasm.wasm`, the production
`sysml-prod.wasm.gz`, `wasm_exec.js`), the Python client's wheel and source
distribution, the Jupyter kernel's wheels for the same five platforms and its source
distribution, the npm tarballs of the Node client and the MCP runner under both its names, the
VS Code extension `opensysml.vsix` (R5), the Cameo plugin `Magic_MDK.zip`, the SysON plugin's
backend jar and frontend tarball, the cosign-signed manifest, the SLSA provenance attestation
over the manifest's artifacts (`provenance.intoto.json` and its bundle, #606), the Windows
installer `opensysml-0.13.0-windows-amd64.msi` (R4) and, since `v0.12.0`, an SPDX software bill
of materials beside each asset (`<asset>.spdx.json`, #1592, #1596) — the GitHub release's 111
assets, read on 2026-12-04; none is a `*-signed*` file. The same tag publishes the clients (R2):
PyPI serves `opensysml` and `jupyter-opensysml-kernel` 0.13.0, npm `@openmbee/opensysml` 0.13.0,
crates.io `opensysml` 0.13.0 and Maven Central `org.openmbee:opensysml` 0.13.0 (each registry's
index, read 2026-12-04 — Maven Central's `maven-metadata.xml` answered this time, which closes
the check R2 carried forward); nuget.org lists no `OpenMBEE.OpenSysML` yet, since the .NET client
merged after the tag. `CHANGELOG.md`'s **0.13.0**, **0.12.1** and **0.12.0** sections are the
tags' content, and `changes/unreleased/` on `develop` holds 309 fragments merged after `v0.13.0`
(62 added, 34 changed, 205 fixed, 2 performance, 6 security).
Between releases `.github/workflows/nightly.yml` publishes the newest green `develop` as the
prerelease `nightly` (#284), with the VS Code extension as a `.vsix` beside it (#371, versioned as
a development build of the release it leads to since #1290), so an item
landed after the tag is unreleased but not unbuilt.
Since `v0.7.0` the repository works git-flow: `develop` is the integration branch, `main`
receives only `release/x.y.z` and `hotfix/` pull requests (#151), and the roadmap's baseline is
therefore the tag rather than `main`'s head.
Everything in "Release follow-through" is maintainer- or account-gated; everything after it is
ordinary engineering work.

**What closed between `v0.8.0` and `v0.9.0`** — 267 merged pull requests, in `CHANGELOG.md`'s
0.9.0 section for the detail, listed here because each retires or narrows a roadmap line. The
tracks below carry the detail and what each pull request deliberately leaves.

- *Execution.* Track E completed: `terminate` in a body (#335, #352, E1), interrupting an ongoing
  performance (#362, E2), streaming flows (#465, E4), dynamic object creation and destruction
  (#468), an addressed send to the object its receiver yields (#491, #492, E7), the
  run-to-completion redefinitions (#493, E8), and a braced state block read as one action (#466,
  #479). The state-executor fixes the PSSM referee adjudicated (#295, #297, #311, #313–#315,
  #317, #318, #322, #326, #336, #342, #456, #494, #527) and the region-order choice points
  (#384, #438, #513, #525) moved its baseline to 60 `pass` of 103; the fUML referee for actions
  and its emitter landed (#319, #321, #334, #413).
- *Queries and analysis.* Q2's query side (#267, #289, #293), Q3 and the page telling the query
  kinds apart (#359, #373), closing Track Q, with coverage, set and derivation operations beside
  it (#365, #366, #368); A7 (#263) and A4 (#296), closing Track A, and modeled randomness beside
  A3 (#344); L7's measured table (#292), closing Track L.
- *Interchange and migration.* D1 and D2 in one change (#509), D7's reference links and concrete
  metaclasses (#507), the API element form as the `api-json` format (#523, D11) and its normative
  element families (#539, #545, #550, #559); SysML v1 behavior migrated to executable actions and
  states (#378, #382, #383, #385, #481, #485, #487, #488), views, use cases and profiles (#514,
  #515, #516), every diagram as a view (#524) laid out from an MTIP export with `-layout` (#538,
  #546), Cameo tables and DocGen documents as document queries (#533, #553), and the migration
  documented across the API, the guide and D13 (#531).
- *Diagrams and editing.* W3's PDF rasterization and export of both forms (#356); the VS Code
  panel runs the behavior it draws (#294), opens several views (#349), lays unplaced nodes out
  with ELK (#535) and draws in the pilot's style (#390); diagram layout written into the document
  declaring its holder (#307); positioned labels fitted and symbol kinds drawn as their notation
  (#560).
- *Package layering.* Track P landed whole but P7: the tests tree (#392, #395, #397, #401, #427),
  the tools module (#394, #400, #404), the folds and helper homes (#411, #415, #417–#420, #422,
  #426, #430, #431), the runtime-free translation layer and the shared XMI reader (#412, #421,
  #423), the clients under `client/` (#435), the layer directories (#440–#449) and P7's design
  record (#451).
- *Scaling, release and site.* The large-model design and its first step, the persistent
  semantic model (#300, #316, over #299's stress workload); the nightly snapshot (#284, #371); the
  Python client on the core tag (#338); the MSI's setup wizard (#350, R4); the test-suite figures
  counted when the site is built (#291, #345); the browser build of the Legend of the Red Dragon
  model (#357).

**What closed between `v0.9.0` and `v0.9.1`** — 139 merged pull requests, in `CHANGELOG.md`'s
0.9.1 section for the detail, grouped as the paragraph above is.

- *Language integrations.* Thin Julia and MATLAB/Octave clients (#591, I3's first two packages);
  the Node, Java and Rust clients published from the core tag (#735, #738, #739, R2) and the
  editor versions locked to the core version (#745); a no-publish release rehearsal (#743) and the
  SLSA provenance attestation (#606).
- *Authoring.* The behavioral-editing proposal (#574) landed as operations on
  `opensysml/applyModelEdit` and the clients' `ApplyEdits`: connections (#609), member modifiers,
  satisfy usages and requirement constraints (#611), state transitions with trigger, guard and
  effect, substates and behavior parameters (#616), perform-action members (#659), imports
  (#677), constraint bodies, assert constraints, exhibited states and state subactions (#678),
  documentation (#679), action-body sequencing (#680), verification objectives and metadata usages
  (#681), reference assertions and result expressions (#690), comments and notes (#698), and
  action-body statements, guarded successions and source multiplicity (#700).
- *Scaling.* The large-model design's next steps: a load parsed, indexed and validated on a pool
  of workers (#312), each loaded file a workspace document of its own (#309), the satellite
  network generated as a fleet of occurrences (#308), closed documents held as interface records
  (#621) that hydrate and demote and are written from every analysis (#637), and the 0.9.1
  satisfaction, gRPC, migration and lint regressions attributed and fixed (#742).
- *Interchange and migration.* The normative export series — verify memberships, flow ends,
  message ends, payload features, owned annotations, transition triggers as metamodel structure,
  source ranges, positional identities (#655, #668, #682, #689, #691, #692, #705, #707, #708,
  #715–#717) — and the API element form written in half the time (#656); conforming SysML v2
  only under `-strict` (#625) and deferred signals written in standard SysML v2 in every mode
  (#632, #669), with the migration's accessibility and context fixes (#628, #629, #635, #665,
  #670–#675).
- *Diagrams, documents and targets.* Cameo behaviour notation for action and state views (#623),
  containment edges kept off compartment rows (#589), pictures pasted onto Cameo diagrams (#588),
  every migrated document rendered (#568, #571, #612, #622); the WebAssembly build target (#583,
  #640); a constraint asked whether it holds for all values or is satisfiable (#685, #712).

The previous baselines' retirements — the `v0.6.0`–`v0.8.0` closures recorded in
the 0.7.0 and 0.8.0 sections of `docs/project/archive/CHANGELOG-0.0-0.8.md`, native compilation's first phase, the wire contract,
L3–L6, the nested-action frames, D3, Q4, the changelog fragments, the census and its gate, the
enumeration rules (#907, #909) — stay retired and are not repeated.

## Where the repository stands

The full gate — `gofmt -l .` empty, `go build ./...`, `go vet ./...`, `go test ./...` and the
corpus gates — is what CI ran: every status the `v0.13.0` commit reports is green, and the
`develop` head named below reports every status green but CircleCI's `Go coverage shards` job
(read 2026-12-04; #2896, open, splits those shards). This refresh re-ran the counts in the table
and the standard-library conformance gate at both revisions, not the whole suite. Run locally,
the corpus gates need the pilot material re-fetched at its pin
(`./scripts/download-pilot-corpora.sh`, `./scripts/download-pilot-xpect.sh`). A stale local copy
of the pilot corpora fails `tools/cmd/pilot-diff`, `tools/cmd/pilot-xpect` and the
`TestPilotCorpora` gate with a provenance message naming the drift; that is the gate working, not
a regression — re-fetch before re-recording anything.

| Gate | Count at `develop` `5636257e8b` (2026-12-04, Go 1.27.4), nine days past `v0.13.0` (`df402e904b`, 2026-11-25); the previous table's figure — `develop` `76c98694c`, 2026-10-24, one day past `v0.11.0` — in brackets where it moved |
|---|---|
| OMG training corpus | **100/100 clean** — asserted, not ratcheted: no file reports a semantic error |
| OMG pilot corpora (ratchet) | 213 files; 11 report a diagnostic — 3 of 58 KerML examples, 7 of 99 SysML examples, 1 of 56 validation files — each adjudicated in [pilot-corpora.md](pilot-corpora.md) and [omg-issues.md](omg-issues.md) [16: 3, 11 and 2] |
| Stdlib parser conformance | 116/116 clean — 94 vendored OMG files and 22 non-normative OpenSysML extensions |
| Execution conformance cases | 2047, all run and pass, none skipped [1790] |
| Known execution-conformance failures | **0** — `known_failures.txt` holds no case |
| Cases admitting several outcomes | 178 `.expected.json` files list `outcomes`, each citing its derivation in the behavior semantic oracle; the harness explores every one of them under `explore` [164] |
| Trace partial orders | 15 `.trace.order` files, each a set of `a < b` lines the recorded trace must satisfy |
| Golden execution traces | 954 `.trace.golden` files: 658 under the default schedule and 296 per-policy goldens (`<case>.declared`, `<case>.seed-<n>`) [897: 627 and 270] |
| Runtime robustness cases | 2385 first-level subtests across the `TestRuntimeRobustness*` functions [1440] |
| gRPC conformance fixtures / robustness cases | 241 / 79 (`TestGRPCConformance`, first-level subtests across the `TestGRPCRobustness*` functions) [79 / 66] |
| Golden AST fixtures | 324 (`TestGolden`: 287 SysML, 37 KerML) [286: 252 and 34] |
| Negative parser subtests | 381 first-level subtests of `TestNegative` (566 across the `TestNegative*` functions, 631 across every `*Negative*` parser test) [352: 515 and 580] |
| Rejection oracle | 356 self-authored invalid models: 344 both reject by default and 346 when we are asked strictly, none the pilot alone, 10 ours alone [348: 331 and 336, 12 ours alone] |
| Validation census | 165 of 219 named constraints reported (160 faithful, 5 approximate), 0 not implemented, 8 deliberate, 0 known failure, 46 unknown [164 of 217: 157 faithful and 7 approximate, 4 deliberate, 49 unknown] |
| PSSM referee (advisory) | 103 tests: 56 `pass`, 6 `fail`, 34 `not-expressible`, 7 `differs-by-design` |
| Top-level `Test` functions | 17,598 across the module, 2,346 of them in `internal/exec/runtime` and `internal/exec/sweep` and 679 in `internal/frontend/lsp` [13,595; 2,013 and 497] |
| fUML referee (advisory) | 55 activities: 23 `pass`, 0 `fail`, 28 `not-expressible`, 4 `differs-by-design` |
| RDF corpus round trip | 897 models: 853 stable, 7 whitespace-only, 37 refused at the parser, none unwritable or graph-diff [876: 830 stable, 1 unwritable, 38 refused] |
| API element form corpus round trip | 897 models: 853 stable, 7 whitespace-only, 37 refused, none unwritable or graph-diff [876: 830 stable, 1 unwritable, 38 refused] |

The pilot differential, the Xpect oracle, the scope oracle and the rejection oracle are the
external conformance statement, and their figures are generated into `README.md` by `make
docs-counts` from the committed baselines; they are not repeated here.

The test-suite figures in the table are what `go run -C tools ./cmd/doc-counts -site-blocks`
counts from the `develop` tree the table names, the way the gates enumerate them. No committed
page carries them:
since #291 and #345 the site build counts them into the compliance map's test inventory
(`scripts/mkdocs_suite_figures.py`), the committed pages name what is counted without a figure,
and a branch adding a test rewrites no shared line.

The 187 pull requests between the `v0.13.0` tag and the `develop` head named above move ten
rows: at the tag (`go run -C tools ./cmd/doc-counts -site-blocks` in a checkout of `df402e904b`,
and the committed baselines there) the execution conformance cases are 2010, the golden AST
fixtures 314 (278 SysML, 36 KerML), the gRPC robustness cases 74, the negative parser subtests
362 (535 and 600), the runtime robustness cases 1719, the `Test` functions 16,175 (2,228 runtime,
564 LSP), the census 7 deliberate and 47 unknown, both round trips 893 models with 848 stable and
38 refused, and the standard library 112 files; every other row — the corpora, the referees, the
traces, the outcomes, the rejection oracle, the gRPC conformance fixtures — reads the same at the
tag. The PSSM and fUML figures have not moved since the previous table; the last PSSM movement
is recorded in [pssm-referee.md](pssm-referee.md).

Statement coverage is no longer tabulated here. The previous baseline's table counted only each
package's own tests, and since P2 moved the parser, corpus and gRPC suites under `tests/` that
figure understates exactly the packages those suites exercise (`internal/syntax/parser`,
`internal/translate/export`, `internal/frontend/grpc`), so its movements would read as
regressions that are not. The figure that means something is the one `make coverage` folds for
the SonarCloud scan: it builds the `sysml`, `sysml-grpc` and `sysml-lsp` binaries instrumented
and counts every suite the checks run (#142).

The corpus gate needs the corpus (`./scripts/download-training-examples.sh`) and never
re-baseline `tests/corpus/testdata/training_examples_expected.txt`: adjudicate each
drifted file and record the verdict in `docs/project/training-examples.md`.

A tag cannot be cut over a corpus regression. Pull requests run one CI, the GitHub Actions
workflow `.github/workflows/pr.yml`. Its `changes` job decides the tier — *quick* for a push to a pull
request, draft or ready; *queue* for a merge-queue commit; *full* for a pull request labelled
`ci:full` or a push touching an unclaimed path (`scripts/ci-changed-areas.sh`) — and which of the
client, editor and documentation jobs the diff touches. The Go suite runs in shards; quick runs
them race-free, and queue and full run the whole-corpus structure differential race-free in
the static gate. The suite runs with every corpus
required — `OPENSYSML_REQUIRE_TRAINING_CORPUS`, `_PILOT_CORPORA`, `_SPEC_EXAMPLES`, `_PSSM_SUITE`,
`_SYSML_V1TOV2`, `_FUML_SUITE`, `_PILOT_LIBRARY_XMI`, `_SMT`, `_WASM` and `_REFERENCE_FMUS` set to
`1`, the LLM-benchmark and PDF toolchains required where their jobs run — beside the
`static-and-integrity`, `wasm-gate`, `xpect-oracle`, `build` and `conformance-pkg` jobs on every
Go change, the `race-coverage` and `pdf-toolchain` jobs in the full tier only, and the
`build-and-test` aggregate every job reports to; the protobuf wire-compatibility check runs
against the branch the pull request merges into (#108). `.circleci/config.yml` runs on `main`,
on `develop` and on `v*` tags: `go-static`, `go-vulncheck`, `go-race-test` (sharded), `go-coverage` and its
merge, `go-gates` and the SonarCloud `scan`, each downloading the corpora it needs and requiring
them the same way, then the client, editor and plugin tests, the package builds and — on a tag
or under the `release_rehearsal` parameter (#743, #1443) — the publish jobs for PyPI, npm, Maven
Central, crates.io, the container image, the GitHub release, the Slack announcement (#1463) and
the release digest pins. Its wire-compatibility baseline is the merge's own first parent
(`HEAD^1`) on a branch and the previous release tag on a tag build, so the verdict cannot change
with what merges afterwards (#132).

---

# Release follow-through

Tagging a core release, publishing the clients and the Homebrew bump are all proven paths:
`v0.9.1` is tagged and its release published the full archive set, the MSI and the provenance,
as `v0.9.0`, `v0.8.0`, `v0.7.0` and `v0.6.0` did before it; the same tag published the Python
client to PyPI, as it has since #338, and the Node and Rust clients to npm and crates.io for the
first time; and the tap `Open-MBEE/homebrew-tap` bumps itself from its own scheduled workflow on
each tag, rendering the formula from this repository's `scripts/render-homebrew-formula.sh` and
template. Setting the CircleCI pipeline parameter `release_rehearsal` (#743) runs the release
workflow on a `release/X.Y.Z` branch with every irreversible step skipped, so a tag cannot fail on what a rehearsal
already ran. The procedure and its post-tag verification are in `docs/project/releasing.md`.

## R1 — the changelog agrees with the tags (done)

In `docs/project/archive/CHANGELOG-0.0-0.8.md`, the **0.4.3** section holds what `99e02003`
shipped (#877), its **0.5.0** section what `0fdeb11e` shipped (#894), its **0.5.1** section what
`d7b3eb45` shipped, its **0.6.0** section what `30f103bb9` shipped (#988), its **0.7.0** section
what `e0fbfea5b` shipped (#145, #154, #159) and its **0.8.0** section what `238aed650` shipped
(#268, #277); `CHANGELOG.md`'s **0.9.0** and **0.9.1** sections hold what `ee54ea03e` (#564) and
`b9de3b070` (#614) shipped, each dated to its tag; its **Unreleased** is empty in the file because since #852 a change adds a fragment under
`changes/unreleased/` instead, and `python3 scripts/changelog.py release X.Y.Z` folds the
fragments in at release time (`releasing.md`). The 0.5.0 fold was the first release cut that way
and every release since followed it; under git-flow the fold rides the `release/x.y.z` pull
request into `main` and returns to `develop` with the back-merge (#202 after `v0.7.0`, #286
after `v0.8.0`, #364 after `v0.8.1`, #754 after `v0.9.1`). Nothing remains here; the item is kept because the folds are the procedure's
proof.

## R2 — the Node, Java and Rust clients are published from the core tag

All three ship from the core `v*` tag's `release` workflow (`publish-npm`, `publish-maven` and
`publish-crates`, each in its own restricted context), and `v0.9.1` was the first tag to run
them (#735, #738, #739), and every tag since has: npm serves `@openmbee/opensysml` 0.13.0,
crates.io `opensysml` 0.13.0 and Maven Central `org.openmbee:opensysml` 0.13.0 (each registry's
index, read 2026-12-04), and PyPI `opensysml` and `jupyter-opensysml-kernel` 0.13.0 beside them.
The Maven Central check the two previous refreshes carried forward is closed: the repository's
`maven-metadata.xml` lists 0.13.0 as the latest release. The Java client's protobuf classes are
generated at build time rather than committed since `v0.11.0` (`CHANGELOG.md` **0.11.0**), and
the publish job waits for Central to list the artifact before the release goes on (#1449,
`v0.12.0`). The Node client installs from its lockfile between the version bump and the tag, when
its five platform packages are pinned at a version npm has not published yet (#1442), and
`sysml-mcp`'s npm runner is published as `@openmbee/sysml-mcp` and `@openmbee/opensysml-mcp`
(#1450, `v0.12.0`). The editor packages are locked to the core version (#745). The .NET client
joins the tag's publications on `develop`: `.github/workflows/release-nuget.yml` publishes
`OpenMBEE.OpenSysML` and its companion packages to nuget.org through trusted publishing (#2852),
so the first tag to run it is the next one, and nuget.org lists nothing until then. What remains
is that first NuGet publication to confirm and publishing the Julia, MATLAB and (once it exists)
R packages — the Julia General registry, File Exchange, CRAN — which is account-gated in the same
way and goes with I3.

## R3 — Homebrew: install it on a real Mac

Everything about the tap is automated and verified on Linux (install, `brew test`,
`brew audit --strict --online`), and the manual pages (#699, `packaging/man/man1/*.1`, generated from
`internal/frontend/usage` and drift-gated by `make man-check`) are in the bundles the formula installs. The
one thing never done is running the darwin bottle on macOS: the darwin archives' checksums match
the release manifest and nothing more.

`homebrew/core` — which would drop the tap and the trust step entirely — is gated on
[notability](https://docs.brew.sh/Package-Acceptance-Policy#notability) (75 stars / 30 forks /
30 watchers, or 225 / 90 / 90 self-submitted), so it is not a near-term option.

## R4 — code signing

macOS binaries are not Developer ID signed or notarized, so a browser download trips
Gatekeeper. Root-caused in `docs/project/macos-distribution.md`: it is `com.apple.quarantine`,
not a missing signature — Go's linker already ad-hoc signs darwin/arm64 — so ad-hoc `codesign`
in CI would change nothing. Notarization needs an Apple Developer account, a Developer ID
certificate, an App Store Connect API key in CI and a macOS runner: a purchase, not a task.

Windows Authenticode signing is prepared, pending approval by
[SignPath Foundation](https://signpath.org), which signs open-source Windows binaries for free
from a build it can verify the origin of. The repository side is done: the README carries the
[Code signing policy](../../README.md#code-signing-policy) the terms require, the three Windows
executables embed the `VERSIONINFO` SignPath enforces (`ProductName` `OpenSysML`,
`ProductVersion` from the tag), and `.github/workflows/release-windows.yml` rebuilds them on a
`v*` tag under GitHub Actions — a trusted build system for SignPath, which CircleCI is not —
submits them for signing, and publishes the signed files as `*-signed*` release assets beside
the unsigned ones that the cosign-signed manifest keeps covering. What remains is a
maintainer's application at <https://signpath.org/apply>, the SignPath project and policy
setup, the `SIGNPATH_*` secret and variables in GitHub, and one manual approval per release;
until then the workflow builds and stops — `v0.13.0`'s asset list (read 2026-12-04) carries no
`*-signed*` file. The consumers are ready for the day it does: the installers prefer a release's
signed build when it carries one and check its Authenticode signature (`CHANGELOG.md` **0.10.0**).
Procedure: `docs/project/releasing.md`, "Windows Authenticode signing".

Windows packaging is in place on the same workflow: a WiX v5 MSI (`packaging/msi`,
`scripts/build-msi.sh`) installing the three executables to `Program Files\OpenSysML` on `PATH`,
with the Z3 solver as an optional feature pinned by hash, published unsigned as
`opensysml-<x.y.z>-windows-amd64.msi`. `v0.6.0` shipped no `.msi`: its `msi` job failed with
`error: C:\Program is required`, because the script read the `wix` command from the `WIX`
environment variable, which the preinstalled WiX v3 on `windows-latest` exports as its
installation directory. #127 renamed the override to `WIX_CMD`, and every release since `v0.7.0`
has published its `.msi`. `v0.9.0`'s was the first with a setup wizard (#350) — destination
folder, the gRPC service and Z3 as selectable components, a confirmation and a completion page,
repair and remove on a second run — rather than Windows Installer's bare progress window.
Once SignPath is configured it is rebuilt from the signed executables and itself signed as
`*-signed.msi` (Z3 stays unsigned by SignPath's terms). Scoop,
winget and MSYS2 manifests that depend on Z3 rather than bundle it are maintained as templates
under `packaging/` with render scripts; what remains there is a maintainer submitting each to
its external repository (and, for winget, confirming the `OpenMBEE.OpenSysML` identifier and a
Z3 package to depend on). Procedure: `docs/project/releasing.md`, "The Windows installer".

## R5 — the VS Code extension is on the release, not on a marketplace

`editors/vscode` builds as a PR CI artifact, as a `.vsix` on the `nightly` prerelease since #371
(versioned as a development build of the release it leads to, #1290), and as `opensysml.vsix` on
the tagged release: `v0.13.0`'s asset list carries it (read 2026-12-04), which the previous
refresh's `v0.11.0` list did not. There is still no marketplace or Open VSX listing (neither
answers for `open-mbee.opensysml`, read 2026-12-04), so a user installs the `.vsix` from the
release or the nightly. Its version is locked to the core version since #745. The client
works against the shipped `sysml-lsp` (`--stdio` is accepted and `shutdown`/`exit` are honoured).
What remains is the listing alone: a publisher account and a PAT in CI — the same class of
account gate as R4.

## R6 — the release and nightly pipeline (landed)

A tag is cut by the procedure in [releasing.md](releasing.md) (#54 and every release since) and
built by CircleCI's tag workflow: the binaries, bundles and installers of every platform, the
WebAssembly modules (#875, `v0.10.0`), the Python, npm, Maven Central and crates.io packages
(#735, #738, #739), the Jupyter kernel wheels (#978), the container image (#1258, `v0.11.0`), the
cosign-signed `SHA256SUMS.txt` and the SLSA provenance attestation over it (#606, `v0.9.1`), with
the release's `sysml-grpc` and `sysml-jupyter-kernel` digests stamped into the clients so an
installed client downloads the service it was released with (#951, `v0.10.0`; `CHANGELOG.md`
**0.10.1**). The whole pipeline runs without publishing under the `release_rehearsal` parameter
(#743, `v0.9.1`), and since #1443 (`v0.11.0`) the rehearsal tests under the tag it would make, so
the stamped version is what the tag's binaries report. A tag's GitHub Actions side rebuilds the
Windows executables for signing (R4) and validates the install action against the installed-release
matrix when the action or the install scripts change (#1234, `v0.11.0`). Between tags,
[nightly.md](nightly.md) describes the `nightly` prerelease (#284, `v0.9.0`): the newest green
`develop`, with the `.vsix` (#371), the Python and Node client snapshots (#949, `v0.10.0`) and the
JupyterLab wheel (#1016) beside the binaries, each versioned as a development build of the release
it leads to (#1290). Since `v0.12.0` the release announces itself to Slack from the
changelog section it shipped (#1463, #1482) and publishes an SPDX bill of materials per asset
(#1592, #1596); since `v0.13.0` it carries the `.vsix`, the Cameo plugin and the SysON plugin and
publishes the TextMate grammars to their own repository (#1906). On `develop` past the tag: the
NuGet publication of the .NET client (#2852). Nothing in the pipeline is open; what the
maintainer still does by hand is listed under R2–R5.

## Upstream follow-through

Filed and waiting on the other side: the identity-annotation enhancement against SysML 2.0
(`INBOX-2510`, maintainer-approved 2026-09-01). Filed against the pilot and fixed there: the
`ownedDisjoining` EMF defect (`SysML-v2-Pilot-Implementation#790`, shipped in `2026-08`) and the
cross-subsetting validator throw (`#794`). Drafted and waiting on a maintainer to authorise
posting: the three dimensional-analysis errata in the pilot's example corpus, the question about
the `queryx/failing` Xpect fixtures, the unenforced control-node constraints, and the nine
dimension defects in the published `SI.sysml` and `USCustomaryUnits.sysml` — which #304 (in
`v0.9.0`) put under the declared errata overlay, so the bundled library reads with
the three that have one correction applied and the six that do not documented, the vendored bytes
untouched. Filed since and fixed on the other side: the pilot's multiplicity-domain delegate
(`SysML-v2-Pilot-Implementation#802`, confirmed and fixed upstream on 2026-10-02, shipped in
pilot release `2026-09`). All are in [omg-issues.md](omg-issues.md), body and status; none needs code here until
an answer arrives.

---

# Track L — the standard library at run time

Loading is closed: every library file is parsed and indexed on every load path, built once and
frozen, read through a per-model overlay (`libs.Loader`, `libs.SharedBase`, `symbols.NewOverlay`)
rather than copied per model, and the serialized snapshot brings a process up in under 20 ms.
Name resolution is closed too: a qualified name through a `public import` (`ISQ::speed` or any
user façade package) evaluates (#801), an unqualified library call resolves at evaluation exactly
as the checker resolved it (#816), and an overloaded name reaches the declaration the argument
types select (#825, #861). The library review after `v0.4.3` measured *evaluation* against the
Kernel Function Library's 279 declarations in 17 packages and against the domain libraries; of its
findings L3–L6 have landed and L7 — the analysis libraries — is what remains, and it is a Track X
item in library clothing.

## L3 — evaluation does not reach standard-library-inherited features (landed, #830)

A feature a user type inherits from the standard library has no value at run time. With `part def
Box :> Item; part b : Box;`, both `b.isSolid` (declared `isSolid = isEmpty(voids)` in `Systems
Library/Items.sysml`) and `b.voids` report `member … not found in instance`; the cause is
`runtime/shape.go` skipping every `libraryDeclared` feature when it lays out an object, so
`Model.Eval` never gets as far as folding the library's value expression. **Landed:**
[PR #830](https://github.com/JPL-Devin/OpenSysML/pull/830) materializes Systems and Domain library
features on objects in tiers (a feature's own value, then inherited value expressions); at this
baseline `%instantiate L::b; %eval in b : isSolid` answers `true` and `voids` `[]`. The solver has
the mirror gap and is not in that PR: its translatable subset does not take library-declared
conditions, and `solve`'s
differential harness still indexes the standard library as ordinary documents (`parseLibraries`)
to reach them. [lossless-library-records.md](lossless-library-records.md) records
what was measured.

## L4 — every Kernel Function Library declaration dispatches by name (landed, #821)

At the previous baseline ~135 runtime names were registered explicitly (`runtime/builtin_names.go`,
`library_functions.go`), operators and the core builtins were handled separately, and **12 of the
17 KFL packages had no dispatch gate**: a call to one of their ~38 named functions — every
`ToString`/`ToInteger`/`ToReal`/… conversion in `BaseFunctions`/`ScalarFunctions`, `Rational
floor/round/gcd`, `sum0`, the generic `max`/`min`, the explicit operator-call spellings `'+'(a, b)`
— fell through to `no result expression` naming the wrong thing, instead of either computing or
failing as `library function X is not implemented`. **Landed:**
[PR #821](https://github.com/JPL-Devin/OpenSysML/pull/821) adds the gate and implementations for
every KFL declaration; a call now either computes the library's stated result or is refused by
name (`ToString(42)` is `"42"`, `max(1, 2)` is `2`, `max(1.0, 2.5)` is `2.5` at this baseline).
`TestLibraryAndPrefixSweep` (#1244, `v0.11.0`) now reads every Systems and Domain library feature
on an object and calls every Kernel Function Library function as a gate, and a declaration the
runtime does not evaluate as a function (`'istype'`, `'hastype'`, `'@'`, `'as'`, `'meta'`,
`'all'`, `'['`) is refused with the library's name (`CHANGELOG.md` **0.11.0**).
The named-reducer forms (`->reduce '+'`) are the same mechanism read from a different position and
are X5 below; which overload a name reaches is L6.

## L5 — `QuantityCalculations`, unit canonicalization and domain failures (landed, #818)

`QuantityCalculations` (28 declarations) had no runtime registration at the previous baseline, and
a model that imported it lost `->sum()` over quantities (measured; the import brought a `sum`
declaration nothing dispatched into scope ahead of the scalar one). Composed units had no canonical
rendering. **Landed:** [PR #818](https://github.com/JPL-Devin/OpenSysML/pull/818) dispatches the
package and renders composed units canonically — with the import in scope, `(2 [kg], 3 [kg])->sum()`
is `5 [kg]` and `2 [m] * 3 [m]` is `6 [m**2]` at this baseline. What the same probe shows is L6's
gap: with `ScalarFunctions` and `QuantityCalculations` both imported, `ToReal("2.5")` reaches
`QuantityCalculations::ToReal` and is refused for its argument type instead of selecting the
scalar overload. Domain failures (`sqrt` of a negative quantity, a unit mismatch in `+`) must stay
typed errors naming the function and the units, as the scalar library's already do.

## L6 — invocation overloads selected by argument type (done)

The checker and the runtime used to pick a library overload by name and arity, so `max(1, 2)` and
`max(1.0, 2.0)` reached the same declaration and the result type was whatever that declaration
said. **Landed:** [PR #825](https://github.com/JPL-Devin/OpenSysML/pull/825) selects by argument
type with one selection shared between `semantics` and `runtime`, and
[PR #861](https://github.com/JPL-Devin/OpenSysML/pull/861) makes every reader of a call —
expression calls, document queries, `send` — use it; [PR #862](https://github.com/JPL-Devin/OpenSysML/pull/862)
keeps a calc that specializes a library function on its own signature. The `ToReal("2.5")` probe
under L5 reaches the scalar overload. On an ill-formed model the runtime package now agrees with
the checker about a named argument it cannot place (#904, #908): the label is kept as written and
refused as `errUnknownParameter` rather than bound by its last segment.

## L7 — the analysis libraries run in part, measured (landed)

What runs at this baseline, against `bin/sysml`: a domain library's calc executes from its own
text as a model's does (#133), so `SampledFunctions::Sample(Sq, (1.0, 2.0, 3.0))` with `Sq` a
user `calc def` samples it and constructs the `SampledFunction` (X6, #122 — at `v0.6.0` this was
refused `cannot evaluate definition Sq`), `Domain(sampled)` reads `[1.0, 2.0, 3.0]` off it, and
`TradeStudies::TradeStudy` runs as the library writes it — `evaluationFunction` bound as a
function value, `MinimizeObjective`/`MaximizeObjective` computing `best` over the alternatives,
`selectedAlternative` found by the inherited `->selectOne` (A2); and since #164
`interpolateLinear(sampled, 1.5)` runs inside the library's own `Linear` — its `f` subtracts
`lowerSample.domainValue`, a singleton read through a feature chain on an object, which at
`v0.6.0` arrived as the sequence `[1.0]` and was refused `operator '-' is not defined for a Real
and a sequence`. That was the chain-read half of X2, and it is closed: a `[0..*]` feature holding
one value denotes that value wherever one value is taken, read off the feature itself or through
a chain, and the conformance case `calc_sample_pair_arithmetic` pins the arithmetic over
`SamplePair::domainValue`/`rangeValue` and the interpolation (`5.0`). `spec-compliance.md` no
longer lists a `SampledFunctions` row as not implemented. `StateSpaceRepresentation` depends on
A4. The vector half moved earlier: since #883 a `NumericalVector` and a `VectorQuantity` are
value kinds of their own, `VectorFunctions` computes over them and `OccurrenceFunctions`
evaluates over lifetimes (#884), the 0.6.0 release added the tensor quantity, coordinate-frame
and measurement-scale values the measurement reference libraries declare, and #121 added the set
kind and tensor quantities of any rank, so no value kind the analysis libraries declare is
missing. The *measured per-library conformance table* — package → declarations → evaluated →
refused by name → wrong — **landed** in #292 (`v0.9.0`), so the library's status
stops being anecdotal: `TestAnalysisLibraryCensus` (`internal/exec/runtime`) enumerates every
public callable declaration of the six packages, invokes each through the runtime against a
representative model and records whether the value passed its check, which typed error refused
it, or what the value got wrong; the verdicts are committed to
`docs/project/analysis-library-census.json`, `make docs-counts` renders them as the table in
`spec-compliance.md` with every refusal listed by name and error, and `go run -C tools ./cmd/doc-counts
-check` fails when the table and the file disagree. At `develop`'s head it reads 76 declarations,
53 evaluated, 23 refused by name, 0 wrong: `SampledFunctions` 5 of 5, `TradeStudies` 6 of 7,
`VectorFunctions` 30 of 39, `OccurrenceFunctions` 6 of 8, `StateSpaceRepresentation` 6 of 17
(4 before A4 landed in #296; what stays refused there is the abstract protocol probed directly —
`getNextState`, `getOutput`, `getDerivative` and `getDifference` are undetermined until a model
specializes them, and `Integrate`, the two event definitions and `StateSpaceDynamics` itself
have no body of their own to run), and `AnalysisTooling` declares nothing callable. Nothing is
left in the track; a verdict that moves is adjudicated in the change that moves it.

## L8 — the Geometry domain library's derived shapes (landed, #505)

`ShapeItems` defines a shape's faces, edges and vertices through `bind` connectors with
multiplicities, and what those determine now evaluates. A `Box` answers `faces` (six), the
per-face `edges` (four each, with `length`/`width`), `edges` (twenty-four) and the per-face
`vertices` (eight); a `Cylinder` or `Cone` answers `faces` (three or two) and each `Disc`'s
`edges`, the ellipse; a `Cylinder` nested as a `Box`'s `voids` answers the same and makes `isSolid`
false. What made the curved shapes fail was the runtime reading `binding [1] bind [0..*]
base.edges = [0..*] be` as a whole binding, so `be [2]` was bound to the one edge and every read
through it was `ErrMultiplicityViolation`; a connector's own multiplicity is the number of links
it declares, so that binding is partial — it relates the disc's edge to some value of `be` — and
`runtime/binding.go` `partialBinding` now decides so from the declared bounds (`lower/binding.go`
`Binding.Multiplicity`). What stays a typed error is what the library leaves open, not a runtime
gap: the `[0..1]`-bound edge and vertex groups (`tfe`, `tflv`, and so `Box::vertices`), which no
binding pins to a member, are `errBindingEnd` naming the binding; `be`/`ae` and `Cylinder::edges`
reach `cf.edges` through `binding [1] bind [0..*] cf.edges = [0..*] be`, one link that pins no
member, and are `errBindingEnd` naming it; and `matingOccurrences`/`spaceBoundary` are frame features of `Occurrences.kerml`. See the
`ShapeItems` rows and Known Limitations in `spec-compliance.md` and the record in `omg-issues.md`.

---

# Track N — native compilation

The interpreter in `internal/exec/runtime` is the reference semantics and is fast in absolute terms
(about a microsecond per calc invocation after the September pass), but a compute-bound analysis —
a recursive calc, a long numeric loop — is still three orders of magnitude off native code. The
goal is that a calc, and eventually a whole analysis case, can be compiled ahead of time into a
standalone native program that computes exactly what `sysml -calc` computes, prints it the same
way and fails on the same inputs, or refuses to compile with a typed error naming the construct
outside the subset. Nothing is compiled approximately.

## N1 — scalar and collection calcs to C or Go (landed)

`sysml model.sysml -compile Pkg::Fib -o fib` translates a `calc def` (or a calc usage) into an
executable through C (`cc -O3 -flto`, the default) or Go, with `-source` writing the generated
source alone; the design, the measurements and the phase plan are in
[native-compilation.md](native-compilation.md). The pipeline is `parser → resolve → semantics`
plus `lower.CalcBody` into `codegen.Compiler`, a typed IR (`codegen.Program`), and
`EmitC`/`EmitGo`. Landed in four pull requests: #778 the scalar subset (`Integer`/`Natural`/
`Positive`/`Real`/`Boolean` parameters, literals, checked arithmetic and comparison, the logical
and conditional operators, body-local attributes and assignment, `if`/`while`/`loop … until`,
direct and mutual recursion); #796 statement bodies, redefined parameters, the scalar library
intrinsics and named arguments; #828 homogeneous sequences of the scalar types with any
multiplicity, the shape rules, `for`, the sequence and control libraries and the element budget;
and, on the interpreter side, #781's closure fast path for pure calc bodies, which is the tier
between interpreting and compiling. Everything outside the subset refuses with
`codegen.UnsupportedError` naming the construct; a differential test runs every compiled program
against the interpreter in both backends, and the gate stays green with `cc` absent (the C tests
skip; the Go ones do not).

Measured (Xeon 8559C, GCC 11.4, 2026-09-02): `Fib(25)` 261 ms interpreted, 919 µs as Go, 221 µs
as C; `SumTo(1000000)` 1216 ms / 764 µs / 379 µs; `Collatz(27)` 206 µs / 5.2 µs / 0.98 µs. C beats
Go by 2–5× on every loop or recursion, which is what justified keeping two backends: C is the
default and Go the fallback where no C compiler is installed.

## N2 — the rest of the value phase, and the whole-model phases

[native-compilation.md](native-compilation.md) states the target as a dependency-free executable
or a library with a small C API that runs a whole model, in seven phases: values, instances,
constraints and requirements, documents, actions, state machines, embedding. Phase 1 is half done
(the collection half above). In the order they matter:

1. **Records, enums and Strings — landed in part; quantities and the collection kinds remain.**
   `String` and `enum def` parameters, record types laid out from an `attribute def`'s features
   and record field access compile ([native-compilation.md](native-compilation.md), *Strings and
   enumerations* and *Records*), and `v0.13.0` closed two gaps between the backends: the C target
   computes Integers exactly at any size, as the interpreter and the Go target do (#2312), and
   keeps a String, a sequence or a function value in a closure or a record (#2296). What the
   compiler still refuses, by the same record: a record as the compiled calc's own parameter or
   result, a `TensorQuantityValue`, library
   functions over quantities and units, an enumeration that specializes another type, and the
   interpreter's `Array`/`NumericalVector`/`VectorQuantity` kinds (#883) until they have a native
   layout. A collection object compiles once its definition types its `elements`, a `Set`'s as a
   native set, a quantity with a unit as its magnitude and a tensor as its row-major components
   (X7). A quantity across the program's own boundary — a parameter of the compiled calc — is what
   still stands between "a calc compiles" and "an analysis case compiles" (A1).
2. **The step budget (landed).** A compiled program carries the interpreter's counter: the typed
   IR's `Steps` node spends, on each compiled node, the steps the interpreter spends on its source
   node, at the point the interpreter spends them relative to anything that can fail; the C and Go
   preludes read `OPENSYSML_MAX_STEPS` at start-up (`runtime.DefaultMaxSteps` otherwise), check
   each charge against the steps left, saturate one past the limit and fail with the interpreter's
   message and status at the same count. The element budget (#828) counts beside it. The contract
   is recorded in [native-compilation.md](native-compilation.md#step-budget); N2.4 and M1 no
   longer wait on it, and the embedded profile has no counterpart to it by design — a tick's work
   is bounded by construction ([embedded-target.md](../internals/design/embedded-target.md#the-freestanding-c-profile)).
3. **The rest of the library.** What L4 registers in the interpreter needs C and Go equivalents
   with the interpreter's exact results and failure behaviour (domain errors, Integer range) as
   each package is reached; the interpreted/compiled differential is the gate.
4. **A stable C ABI.** One entry point per compiled calc — typed arguments in, a typed result or a
   typed failure out, no allocation the caller does not control — would let the REPL and
   `sysml-grpc` call a compiled calc in place of interpreting it, is what I4 (the C client) links
   against, and is what M4 (the embedded host interface) is a restriction of. Design it once for
   all three; a linked-in calc honours the host's budget through the counter N2.2 landed.
5. **Packaging.** The C backend needs GNU C (`__int128`, `__builtin_*_overflow`,
   `setjmp`/`longjmp`); document the toolchain requirement in the install guide, and decide whether
   the release bundles should carry a prebuilt runtime shim.
6. **Phases 2–7** — instances, constraints, documents, actions, state machines, embedding — in the
   record's order. Actions and state machines are token and event semantics, not arithmetic, and
   the interpreter's trace is their contract; their closed IR is Track M's first item (M1), so the
   two tracks meet there rather than duplicating the work.

---

# Track D — model persistence and RDF interchange

Saving and SysML ↔ RDF Turtle conversion landed (`internal/translate/rdf`,
`internal/translate/export`, `%save`, `sysml -convert`, `-sync-diff`); see
[the RDF mapping](../reference/rdf-mapping.md).

The RDF direction ships **experimental**, because of D1 and D2 below: the one triplestore interop measured — Flexo — still
drops what those items carry. Its vocabulary is frozen and read forever from release 0.11.0 on
([Vocabulary versions](../reference/rdf-mapping.md#vocabulary-versions)). Every surface says so (`convert.ExperimentalNotice`), and promoting
it to stable is re-measuring the harness once those land, not a documentation change.

Measured by the per-file ratchet at this baseline (`TestCorpusRoundTrip`,
`tests/corpus/testdata/corpus_roundtrip_expected.txt`, then under `internal/translate/export/testdata/`), **all 358 models under
`examples/` convert** (the training corpus, the three pilot corpora and this repository's own
demos): 351 round-trip `notation → RDF → notation → RDF` byte-identically and 7 differ only in
whitespace, with no graph-diff, unwritable, unparseable or refused verdict left — each file is
pinned, so a movement in any direction has to be adjudicated
([rdf-corpus-roundtrip.md](rdf-corpus-roundtrip.md)). A model the mapping cannot write back is
still refused rather than converted lossily; the corpus simply no longer contains one. The
previous baseline's last refusal class — 40 declarations naming no element of their own (anonymous
`feature`, `event`, `snapshot`, `timeslice` and `assert`) — went in 0.6.0: the graph types the fact
the keyword states (`sysml:portionKind`, `sysml:EventOccurrenceUsage`, `sysml:AssertConstraintUsage`
with `sysml:isNegated`, the named occurrence or constraint as `sysml:references`) and records
`sysx:declaredKeyword`, so the decoder spells the head from the typed facts, and a graph whose
keyword contradicts its typing is refused naming the element. Before that, the 13
result-expression refusals went with #815 and #835 (a body's trailing `a - b` is a
`ResultExpressionMembership` owning the expression itself), the 19 prefix-metadata refusals
with #824 (metadata bodies and prefix metadata are owned `MetadataUsage`s), and the
duplicate-declaration refusals once the parser read the anonymous `connector a to b;` as ends
rather than as a connector named `a`. #827 spells a reference back so it re-resolves to the
element the graph named and #855 links a reference reached through an import or alias. Nothing is
in flight against these numbers.

## The target, stated precisely

The goal is that a graph OpenSysML writes can **stand in for the RDF
`flexo-mms-sysmlv2` produces**: loaded straight into `flexo-mms-layer1-service` as a
branch's model graph, and read back through the SysML v2 API surface as the same
elements, without that service having produced it. Two consequences shape D1–D3, and
both were read from the two services' sources rather than from our own docs:

- **Layer 1 imposes no vocabulary at all.** `routes/gsp/ModelLoad.kt` loads whatever
  triples the request body carries into a load graph, diffs it against staging and
  commits; sanitization (`sanitizeCrudObject`) applies to LDP CRUD objects — orgs,
  repos, branches, policies — not to model triples. So layer 1's requirements are
  transport-level: a Turtle body on `PUT .../branches/{branch}/graph` (or SPARQL update
  on `.../update`), the ETag precondition, an optional `?message=`, and the literal-size
  limit (`maximumLiteralSizeKib`). Named-graph layout, commits, locks and provenance are
  layer 1's own and are not ours to emit.
- **The vocabulary contract belongs to the reader in `flexo-mms-sysmlv2`.**
  `ElementApi.extractModelElementToJson` is what turns triples back into API payloads,
  and it is stricter than `Namespaces.kt` suggested. It keeps `sysml:` and
  `urn:sysmlv2:annotation:json:` predicates and **ignores everything else** (the
  unrecognized-predicate error is commented out), so every `sysx:` triple is dropped the moment
  a graph passes through that service. Whatever a model needs in order to survive has to be
  standard, which is what makes D1 and D2 part of the interop goal rather than refinements
  after it.

What matches today: `sysml:` = `https://www.omg.org/spec/SysML#` and `elmt:` =
`urn:sysmlv2:element:` are identical to `Namespaces.kt`; `rdf:type` plus `sysml:<property>` per
scalar field is the shape the reader expects; our typed literals fall in the datatypes it maps;
every element carries `sysml:elementId` equal to the id its IRI ends in, so listing by id and the
`@id` derivation agree; and ownership is materialized as the abstract syntax states it, so the
roots endpoint sees one root per document. Those were D3.1–D3.3 and D3.5, closed and now measured
rather than claimed — see the next section.

## D3 — make a converted graph readable through Flexo, and prove it

The harness is `tools/referee/flexo`, the `FLEXO_INTEROP` gate `TestFlexoInterop`, documented
in `.agents/skills/flexo-interop`; it brings up the published `openmbee/*` images, `PUT`s our
Turtle to a branch graph, reads every element back through `flexo-mms-sysmlv2` and compares with
what the service's own commit path stores for the same model. It measures the gap instead of
asserting the fix, so every item below shows up as movement in
`tools/referee/flexo/testdata/interop_expected.txt`. Keep it out of `go test ./...`. Since
`v0.11.0` the stack can also hold the library the converted models refer to: `sysml -stdlib
-convert ttl|api-json` writes the bundled standard library as one model to stdout, a file or the
Flexo MMS branch `-o` names (#1265).

What the current recording measures, for the reference fixture (re-recorded 2026-11-04 with the
named library members, #1915, `v0.13.0`; not re-run by this refresh): **318 of 318 elements
listed and 1620 of 1821 properties delivered** on the graph-load side, against 33 of 33 and 158 of
158 for the same model posted through the service's own commit path, and 78 of 78 and 2196 of 2361
for the API element form (its root `Namespace` and `OwningMembership` included); the 243 roots the
service reports are the 243 the graph states, the library elements the model names among them;
every element is readable directly by id; no subject of the graph is outside the element namespace.
**Every standard property is delivered, the 77 multi-valued ones included** — `connectorEnd`,
`ownedEndFeature`, `chainingFeature`, `ownedFeatureChaining`, `relatedElement`,
`ownedRelationship`, `ownedMembership`, `ownedMember`, `ownedFeature`,
`ownedFeatureMembership`, `specializes`, `ownedSpecialization`, `ownedSubclassification`
— since D3.4 landed; a connector end's feature chain reaches the service as one
`FeatureChaining` per link, owned through the end's `ReferenceSubsetting`. The 201 lost properties
are one thing:

- **The remaining loss is annotation vocabulary in `sysx:`** — thirteen predicates: source text,
  tail and position (`sourceLine`, `sourceColumn`, `sourceEndLine`, `sourceEndColumn`), notation
  spelling (`declaredKeyword`, `endForm`, `sourceLanguage`), body presence, member order, a
  positional name and a library member's path.
  `sysx:argumentIndex`, `sysx:endIndex` and `sysx:relatedFeature` no longer appear, because
  operand order and end targets are standard `sysml:` structure; the remaining `sysx:`
  annotations are intentionally documented in D1 and D2 below.

The commit path delivers 6 of 6 of its own multi-valued properties, because it stores each array
whole as a JSON annotation literal alongside the typed triples; the graph now carries the same
literal, and the two paths deliver every array alike. Two deployed behaviours differ
from the sources: the element listing ignores `pageSize`/`pageAfter` and returns every subject,
and project delete is a soft annotation that leaves the Layer 1 branch behind.

### D3.4 — collection-valued properties need the JSON annotation (done)

The reader **skips** a `sysml:` predicate with more than one object and prefers the
annotation literal at `urn:sysmlv2:annotation:json:<key>`, which it parses as JSON.
Anything multi-valued emitted as bare repeated triples alone is silently dropped on read.
[PR #850](https://github.com/JPL-Devin/OpenSysML/pull/850) closed it, and D3 with it: one
`json:<key>` literal per multi-valued `sysml:` property beside the typed triples (shape taken from
the service's `CommitApi.kt`, cited in `rdf-mapping.md` § Collections), a decoder that accepts
either spelling or both and refuses a graph whose two spellings disagree, and `reposync` keeping
the literal in step when it mints ids. Re-recorded against the live stack, the multi-valued
standard properties went from 0 of 14 to 14 of 14 delivered, and the total from 355/424 to 369/452
(the denominator moved with the source-text properties the mapping added since the previous
recording); the recording after D1 and D2 is 505/582, with the standard expression and end
structure delivered in full and the remaining source and ordering limitations recorded in D1 and
D2.

## D1 — expression trees have standard ownership and operand vocabulary (done)

**Landed in #509.**

Every expression-valued position — a feature value, a multiplicity bound, a guard, a filter, a
condition, a send payload — is now a **tree of typed nodes** in the `expr:` namespace
(`rdf-mapping.md` § Expressions): standard metaclasses (`OperatorExpression`,
`FeatureReferenceExpression`, `LiteralRational`, …), roots owned through
`OwningMembership`/`FeatureValue`, and operands owned through `ParameterMembership`, an `in`
`Feature` and its `FeatureValue`. The encoder writes `sysml:operator`, and a decoder reads a
foreign tree from its structure alone, without requiring `sysx:sourceText`. SPARQL can see inside
a value now; "every part whose mass exceeds 1000" is expressible.

What remains:

- named-argument redefinition remains represented by `sysx:argumentName`, because the metamodel
  has no notation-level name on an argument occurrence;
- source spelling and expression-body ordering remain annotations where the metamodel has no
  corresponding property; and
- ~~an expression standing as a body member~~ — done: a calc's trailing result expression is a
  `ResultExpressionMembership` owning the expression (#815, #835,
  [rdf-mapping.md § Result expressions](../reference/rdf-mapping.md#result-expressions)), and no
  file in the ratchet is refused for an expression.

## D2 — end bindings use standard connector ownership (done)

**Landed in #509.**

`connect`, `bind`, `flow`, `succession` and related heads now state their ends through
`sysml:connectorEnd`, `EndFeatureMembership` and end `ReferenceUsage`s marked with
`sysml:isEnd`, whose targets use owned `ReferenceSubsetting` relationships. Chained targets use an owned `Feature` and ordered
`sysml:chainingFeature`; binary connectors additionally carry `sysml:sourceFeature` and
`sysml:targetFeature`, while `sysml:relatedFeature` identifies related features at every arity.
`TransitionUsage` endpoints use `sysml:source` and `sysml:target`. The decoder still accepts the
earlier `sysx:` end shape and legacy transition predicates.

What remains:

- non-name end targets are retained as typed `sysx:Expression` literals rather than being
  fabricated as feature IRIs; and
- the `ReferenceSubsetting` relationship is emitted for end targets, while
  `sysml:references` remains accepted only for importing interim graphs.

## D7 — reference-valued properties are emitted as strings, and one metaclass is abstract (done)

The reader turns a resource-valued object into `{"@id": …}` and a literal into a string, so a
property the API defines as a reference has to be an element IRI in the graph. `imports.golden.ttl`
showed both halves of this gap: `sysml:importedNamespace "ISQ"` was a string where the API expects
a reference, and the metaclass was `sysml:Import`, which is abstract in KerML — the API's own
elements are `NamespaceImport` or `MembershipImport`.

**Landed.** A reference-valued property links the element its name resolves to, wherever that
element has an identity: an element of the graph by its own id, and a standard library element by
its normative id (D12) whether or not the library is in the graph — `attribute mass : MassValue`
links `<urn:sysmlv2:element:9cd0e404-…>`, an implied `first start then a` links the `start`
the action inherits from `Actions::Action`, and `import ISQ::MassValue` is a
`sysml:MembershipImport` whose `sysml:importedMembership` is the normative owning membership,
the metamodel's range. The converted properties are `type` on every usage, `importedNamespace`
(now on `NamespaceImport` only) and `importedMembership`, `sourceFeature` on `SuccessionAsUsage`
and `sysx:InitialNode`, `referent`, `targetFeature` and `function`. The literal is kept only for
a name that resolves to nothing the model declares (`attribute t : Missing::Kind`,
`->collect` without `ControlFunctions` in scope) and for a body parameter, which is no element of
the graph. The decoder reads both forms — a link or the legacy literal — and spells a link back
by the shortest name that resolves to that element from where it is written, so a graph from an
older release still converts and gains the links on its next hop.

Measured against the OWL ontology (D8) by `TestGoldenGraphsMatchOntology` (`tests/export`),
which checks every SysML-namespace triple in the 58 golden graphs against the metamodel's
declared domain and range: **464 triples in 79 distinct metaclass/property violations** before,
**411 triples in 76** after, with `domain-mismatch Import importedNamespace` and
`literal-for-object-property … sourceFeature` on `SuccessionAsUsage` and `sysx:InitialNode` off
the inventory in `tests/export/testdata/ontology-known-violations.txt`. The `type`, `referent`,
`function` and `targetFeature` keys stay listed for the fixtures' unresolvable names and body
parameters above; the parameters go when D1/D2 make expression bodies elements of the graph.

The abstract-metaclass half was checked by hand while the table came from `SysML.owl`, which
records no ecore abstractness: every metaclass the encoder writes (`kinds.go` and the constants in
`rdf_out.go`/`rdf_expr.go`) against the abstract classes of the pilot's `SysML.ecore` and
`kerml.ecore` — `ConnectorAsUsage`, `ControlNode`, `Element`, `Expose`, `Import`,
`InstantiationExpression`, `LoopActionUsage`, `Relationship`. Generated from the ecore (D8), the
table now records them, and the same gate reports a subject typed by one as `abstract-class`; no
golden graph has one. Two were written:
`Import`, now `NamespaceImport` / `MembershipImport` and, for an `expose`, `NamespaceExpose` /
`MembershipExpose` in place of an `sysx:isExpose` flag, and `ConnectorAsUsage` for a KerML
`connector`, now `Connector`. The decoder still accepts both abstract classes from older graphs.
The ratchets did not move: every model under `examples/` still round-trips, and the Flexo hop
still delivers every `type`, `referent` and `targetFeature` of its fixture.

## D8 — an optional second output profile: the Open-MBEE SysML v2 OWL ontology (the metaclass graph landed, #1259)

[`Open-MBEE/sysmlv2-rdf-ontology`](https://github.com/Open-MBEE/sysmlv2-rdf-ontology) renders the
OMG metamodel (from `SysML.ecore`) as OML and OWL, with `rdfs:domain`/`rdfs:range` on each
property. It was regenerated from version 20250201 on 2026-10-04
([its pull request 1](https://github.com/Open-MBEE/sysmlv2-rdf-ontology/pull/1), from the pilot's
`SysML.ecore` at tag `2026-08`): `SysML.owl` now holds 175 classes, 351 object properties and 64
datatype properties, where it held 172, 348 and 63 before. Those are the figures of the current
metamodel as the pinned pilot's `SysML.ecore` declares it, so the ontology and this tree's
metamodel table describe the same version. It uses the
*same* namespace we do and its class IRIs are the plain metaclass names we already emit; the
difference is the properties, each qualified by the metaclass that defines it
(`sysml:Element_declaredName`, `sysml:Element_owner` with range `OwningMembership`), and a
conformant instance graph therefore materializes the abstract syntax's relationship elements
rather than collapsing them. The vocabulary half is in the tree: `sysml -metaclass-graph`
(#1259, `v0.11.0`) writes the metaclass hierarchy of the pinned pilot metamodel as an RDF
vocabulary graph in Turtle — one `rdfs:Class` per metaclass, `rdfs:subClassOf` as the metamodel
specializes — without reading a model, committed as
`internal/translate/rdf/ontology/sysml-metaclasses.ttl` with a drift check, and the metamodel's
property table is regenerated byte for byte from the pinned `SysML.ecore` (#1414). The
instance-graph profile below is what remains.

So this is a **second profile selected by a flag, not a superset**: the property IRIs differ, so
one graph cannot satisfy both conventions, and Flexo's convention stays the default. The encoder
already separates the term layer (`rdf.SysMLTerm`, `internal/translate/rdf/vocab.go`) from the
structural decisions (`internal/translate/export/rdf_out.go`), so the profile is mostly a term-mapping
layer: property name → defining metaclass.

**Done:** the table and the gate. `internal/translate/rdf/ontology` holds the term table generated
by `tools/gen/ontology` from the pilot's `SysML.ecore` at the release `scripts/pilot-pin.sh` pins
(version `20250201`, pilot tag and commit in the generated header), naming each property by the
OWL rendering's `<DefiningClass>_<name>` IRI and recording its multiplicity, ordering, derivation,
redefinitions, subsettings and opposite; `make ontology-table-check` keeps it equal to the pin in
CI. It holds 415 properties spanning only **342 distinct unqualified
names — 58 names are declared by more than one metaclass** (`type`, `value`, `source`, `target`,
…), so the unqualified convention is genuinely lossy in the other direction and a profile encoder
has to pick by the subject's metaclass (`LookupProperty` returns every declaration;
`AmbiguousNames` reports the set). The gate is `TestGoldenGraphsMatchOntology`, whose inventory is
also the profile's work list, sorted into five causes: properties the metamodel declares on a
relationship or membership element that we collapse into the element (`value` → `FeatureValue`,
the multiplicity bounds → `MultiplicityRange`, `isNegated` → `Invariant`, a transition's ends →
`Connector`) — the same collapse D3.3 undid for ownership and D1/D2 will undo for expressions and
ends; names as literals (D7); metaclass names the metamodel does not have (none now: a KerML
`class`, `struct`, … is the `Class`, `Structure`, … it declares, where it was a `ClassUsage`, and the
`IndividualDefinition`/`IndividualUsage` of earlier releases are `OccurrenceDefinition`/
`OccurrenceUsage` with `isIndividual`); the metaclasses of our own
`sysx:` namespace; and the properties we write into the SysML namespace that no metaclass
declares, each either a relationship the metamodel reifies as an element (`specializes`,
`subsets`, `redefines`, `references`, `aliasedElement`, `via`) or a notation flag with no
metamodel property (`isAccept`, `isResult`, `isSnapshot`, `isTimeslice`, `isChain`) — arguably
those belong in `sysx:` regardless of this item.

**Not landed; no open pull request:** [PR #774](https://github.com/JPL-Devin/OpenSysML/pull/774)
on the previous repository (`JPL-Devin/OpenSysML`), which the `v0.6.0` baseline reported as open
with conflicts, is closed there unmerged, and no equivalent pull request has been opened on
`Open-MBEE/OpenSysML`. Nothing under `internal/translate/rdf/ontology` changed between `v0.6.0` and
this baseline other than #142's coverage wiring, and the tree has no `ontology/sysmlv2/`
directory, no `cmd/ontology-modules` and no `make ontology-modules-check`: the modules below
describe that pull request's content, which would have to be re-proposed against the current
`main` to land. It shipped the ontology itself as **41 leaf Turtle modules and 6 layer
ontologies** under `ontology/sysmlv2/`, cut along
the package hierarchy of the normative KerML/SysML XMI (`KerML/Root/Elements.ttl`,
`KerML/Kernel/Expressions.ttl`, `SysML/Systems/Requirements.ttl`, …) with a `catalog.tsv` from
term to declaring module and `owl:imports` computed from use. Its generator
erred rather than dropping data — every source triple landed in exactly one module and the union
was graph-isomorphic to upstream — and a CI check kept the committed output equal to the pinned
sources. None of that is in this tree: there is no modules generator, no download script for the
ontology sources and no such `make` target; what exists under `internal/translate/rdf/ontology` is
the metamodel term table and its validation (`table.go`, `validate.go`, `make ontology-table` and
`ontology-table-check`) and the metaclass hierarchy graph `sysml-metaclasses.ttl`
(`hierarchy.go`, #1259). The modules remain a proposal to re-make from that pull request's content. They would be
additive to the term table and the Flexo export;
once merged, the profile can import the module a metaclass lives in rather than the monolith, and
a consumer wanting only, say, the requirements vocabulary has a file to import.

**Not started:** the profile plumbing itself — about one session once the table, the gate and
the modules exist. Conformance beyond that is gated on D1 and D2 rather than on this item: `sysx:`
has no place in the ontology, so an ontology-profile graph is conformant only as far as those
have landed, and the profile's documentation should say so.

## D9 — Flexo as a place models live, not only a place graphs are tested (done)

What exists at the baseline, all landed: `-sync-diff <repo.ttl | endpoint>` computes an
identity-keyed change set between the model and a repository branch, reading the branch through
the SysML v2 API when given an endpoint and never writing; `-sync-apply <endpoint>` writes that
change set as one commit or a batched series through `flexo-mms-sysmlv2`, records the commit in
the sync state, refuses a set it cannot apply whole and leaves what did land committed (#791,
`internal/translate/interop/reposync`, `internal/translate/interop/flexo`); and the harness above loads a whole
converted graph into a Layer 1 branch by `PUT` and measures what the service reads back. Both
directions are refereed against the live stack, and both are element-keyed, which is what identity
bought.

The round trip a modeller expects from a repository is now in place; each piece landed small
now that D3.4 is in:

1. **Read a branch as notation** — landed. `sysml <branch-url> -convert sysml` (or `ttl`)
   reads a Flexo MMS project branch as its head commit's RDF graph — the read `-sync-diff`
   makes — and converts it through `convert.FromGraph`. The URL is the SysML v2 branch
   resource (`http(s)://host[:port][/base]/projects/{p}/branches/{b}`) or the
   `flexo://{p}/{b}` shorthand for the configured endpoint, parsed by
   `flexo.ParseBranchURL`; the head commit is recorded in the sync state
   (`-sync-state`, or `<output>.sync.json` beside `-o`).
2. **Push a whole graph** — landed. `sysml model.sysml -convert ttl -o <branch-url>`
   replaces the branch's model graph through Layer 1's `PUT .../branches/{b}/graph`
   (`flexo.PutGraph`, conditioned on the branch etag `flexo.BranchETag` reads; the
   harness's unconditional load stays as `LoadTurtle`), and `flexo.Repository.Push`
   refuses a moved head — one the sync state's last-seen commit does not name, or one
   that answers the write's `If-Match` with 412 — as `StaleBranchError` with nothing
   written. The commit Layer 1 makes is recorded in `<model>.sync.json`; the token is
   `flexo.EnvToken` as today.
3. **What survives the hop.** D2 and D1 decide how much of a pushed model the read path gets
   back; the harness's figure is re-measured, not asserted, after each. Re-recorded with the
   branch read and push in place: graph-load delivers 505 of 582 properties (59 of 59 elements
   listed), the 77 undelivered all in the `sysx:` extension namespace, and the element-wise
   apply now carries the `FeatureValue` memberships the standard vocabulary writes (17 of 17
   elements read back on the initial commit).

Nothing here was a new subsystem; the order was D9.1 → D9.2, and D9.3 is the RDF track's
existing order applied to this use.

## D10 — write-through from a view-only project to the projects it shows

A project under configuration management that consists entirely of views — `view` usages with
`expose` and `filter` over one or more imported projects, each bound by its own
`@ProjectRef` — owns no element worth editing: everything it shows is some other project's, and
with `@ElementId` on the materialized elements that ownership is explicit
([element-identity-annotations.md](element-identity-annotations.md), nested scopes). Today the
sync tooling stops at the document: `reposync.Diff` produces one `ChangeSet` for one project
scope, `GraphScope` refuses a graph carrying two, and an edit made to an element as it appears in
the view project has nowhere to go but the view project's own branch, which is the wrong owner.
The rendered artefacts (`-render`, `-doc`) stay one-way; the round trip in question is
notation-to-repository by id, and it needs three things:

1. **Per-scope fan-out.** A diff over a multi-scope document splits the local graph by enclosing
   `@ProjectRef`, diffs each part against its own branch (`Options.Base` per scope), and applies
   each as a commit to the owning project under its own `flexo.StaleBranchError` guard. No
   partial success across scopes: a set that is not appliable in one scope refuses the run before
   the first write, as `Appliable` does today within one. `-sync-state` records one last-seen
   commit per scope.
2. **Refusing the edit that would leave the view.** If a write-back would take an element outside
   the `filter` of every view that exposed it — dropping the `#systemRequirement` tag on a
   requirement shown only by `RequirementsView` — the element vanishes from the project the edit
   was made in. That is the classical view-update problem, and the answer is a typed refusal in
   the change set (the same tier as the existing *conflict* verdict), overridable only by an
   explicit confirmation like `ConfirmDeletes`. The resolver's inherited view conditions
   (`Resolver.inheritedViewConditions`) already compute the exposing filters, so the check is a
   re-admission test of the edited element against them.
3. **Variant-tagged edits under conditional configuration.** A view project whose exposure
   depends on a variant selection shows one variant's element at a time; an id says *which*
   element, not *under which selection it was shown*, so a write-back must carry the selection
   that was active and refuse when the target branch's selection differs. Elements with derived
   (name-keyed) identity are excluded from write-through altogether: a rename through a view
   would be a delete plus a create in the owner, which is the failure identity exists to prevent,
   so the path requires `@ElementId` and offers `-sync-mint-ids -sync-annotate` to get there.

The gate is the live-stack harness (`TestFlexoInterop`) with a two-project fixture: a view-only
project over two owned projects, an edit through the view lands as one commit in each owner and
nothing in the view project, the filter-violating edit and the variant mismatch are refused before
any write, and a re-run finds nothing to change. Depends on D9.1 (reading a branch as notation,
which is how the view project materializes what it exposes). D9.1 and D9.2 are landed; independent
of D1/D2, since it moves whole elements by id and never inspects their vocabulary.

## D11 — the SysML v2 API element form as a `Convert` format (done)

Before this item `Convert` wrote notation, `text` and Turtle, and read the same three. The OMG
SysML v2 API's own element form — JSON objects with `@type`, `@id` and the metamodel's properties
as keys — was read only as a *measurement*: `flexo.Elements` and `flexo.ElementByID` fetched what
the Flexo API serves after a Turtle load, so the harness could say what survived. Nothing produced
that form from a parsed model, and nothing parsed it into one. A framework that wants the
normalized abstract syntax without an RDF store in the middle — a tool exchanging elements over
the standard API, a client comparing two implementations element by element — had no format to
ask for.

What landed:

1. **The format.** `api-json` (alias `json`, extension `.json`) is a `Convert` format in both
   directions, on every surface that names formats: `sysml -convert`/`-from`, `%save model.json`,
   the service's `Convert` and the clients that name its formats (the Go and Python clients
   carry the constant, the rest pass the name through). It is the RDF mapping
   with a different serializer, not a second mapping: `export.WriteAPIJSON` walks the graph
   `ToRDF` builds — the metaclass as `@type`, the id as `@id`, `sysml:` properties as bare keys,
   `sysx:` ones with their prefix, IRIs as `{"@id": …}` spelled as the collection annotations
   spell them, the annotated collections (D3.4) as arrays, typed literals as JSON scalars — and
   `export.ReadAPIJSON` is `rdf_in.go`'s inverse over JSON, rebuilding the same triples and the
   same annotations, so `sysml`, `ttl` and `api-json` convert among themselves through one graph
   and the JSON of a model reads back to the Turtle of it triple for triple. What the mapping
   does not state is refused on both sides — an unannotated repeated property, a real JSON cannot
   spell, a document whose objects lack `@id` or `@type` or use a prefix the mapping does not
   define — rather than dropped. Reference-valued properties are `@id` objects, D7's question
   answered a second time; expression nodes are elements of the form with the ids the `expr:`
   IRIs already had, and the reader tells them from elements by that id grammar. Documented in
   [the RDF mapping](../reference/rdf-mapping.md), *The API element form*.
2. **The ratchet.** `TestCorpusAPIJSONRoundTrip` pins notation → `api-json` → notation →
   `api-json` per file over every model under `examples/`, sharing the Turtle gate's walk,
   verdicts and policy ([rdf-corpus-roundtrip.md](rdf-corpus-roundtrip.md)); CI runs both. At
   `v0.9.1` it reads 349 of 358 `stable`, 7 whitespace-only as in the Turtle gate, and 2
   `graph-diff` because JSON respells a `.1` real as `0.1` — the one place the two forms'
   verdicts differ (354 of 356 `stable` at `v0.8.0`). Adjudicating it found and fixed two
   reader defects at their root: a name literal on a property the encoder never writes expression
   text on was read as expression text, and a real spelled `.1` was refused rather than respelled.
3. **The live measurement.** `TestFlexoInterop` gained an `api-json-commit` side that posts the
   emitted elements to the Flexo API's own commit endpoint as `DataVersion` payloads, beside the
   Turtle graph-load and the hand-written JSON commit, and reports what each keeps. The service
   accepts the form wholesale: all 59 elements of the reference fixture are listed and readable
   by id, and the 505 properties it delivers are exactly the 505 the graph-load path delivers —
   no property survives one path and not the other. The 77 lost on both are the `sysx:`
   properties the service's reader ignores.

One reading is decided by the graph rather than the standard and is recorded as such: a
collection of one member is written as an object, since the graph carries no multiplicity and the
annotation that marks a collection is written from its second member; the standard API serves
every multi-valued property as an array, and the reader accepts both.

## D12 — the normative element ids of the standard library (done)

KerML fixes the `elementId` of every **named** standard-library element as a name-based UUID
(RFC 4122 version 5): the library package's id is `uuid5(NAMESPACE_URL, <prefix> + <escaped
name>)` with the prefix `https://www.omg.org/spec/KerML/` or `https://www.omg.org/spec/SysML/`
for the KerML and SysML halves of the library, a named descendant's id is `uuid5(<package id>,
<qualified name>)`, and its owning membership's is the same with `/owningMembership` appended.
The pilot's XMI carries exactly these — `ScalarValues::Real` is
`14c0aa22-5489-59b5-b438-ded26e83ba31` under `ScalarValues`'s
`40bb440c-5036-58e1-8675-5afccb8b8f1d` — and so does every SysML v2 API server that serves the
library, so a reference to a library element agrees across tools without either side having
seen the other's model.

Before this item a library element's id was `rdf.EncodeElementID` over its qualified name
(`ScalarValues__Real`), the same derivation user elements get when no
`@IdentityMetadata::ElementId` declares one ([the RDF mapping](../reference/rdf-mapping.md),
*Element identity*). Nothing was invalid — the encoded id is a legal IRI tail and the alphabet
Flexo's `requireValidId` accepts — but a graph, an API payload or an element-by-element comparison
that named `Integer`, `kg` or `Performances::Performance` named an element no other tool had,
and a project on Flexo that types its parts by the library's ids did not resolve against ours.
The encoded name is **reversible** (`rdf.DecodeElementID` recovers the qualified name exactly)
and a version-5 UUID is not, since it is a SHA-1; that is the trade, and the item keeps both: the
normative UUID is the library element's `elementId` and IRI tail, and `sysml:qualifiedName` —
which reading a graph back already takes the name from — stays the readable form.

What landed:

1. **The derivation.** `internal/semantic/identity` (`normative.go`) derives the element and owning
   membership UUIDs from a qualified name, with the pilot's quoting of names; `identity` maps the
   bundled library's tiers to the two prefixes (kernel libraries to KerML, systems and domain
   libraries to SysML) and catalogs every named, non-aliased, non-shadowed library symbol once
   per library index. `TestPilotLibraryXMI` asserts the catalog against the pilot's own
   `sysml.library.xmi` at the pinned release commit (`scripts/download-pilot-library-xmi.sh`,
   through the same `scripts/pilot-pin.sh` the corpora use): every id it derives is an element
   the XMI carries under the same owning membership, and every named XMI element is derived. The
   last to fall in line was the payload an `accept` trigger declares inside a transition
   (`Actions::AcceptAction::aState::aTransition::apayload`): the symbol index now holds it as a
   member of the transition, as the XMI does, so its qualified name — and the id derived from
   it — agree with the pilot's. The test keeps an exact list of pilot-only elements, empty now,
   so a divergence either way fails the gate. CI downloads the XMI and
   sets `OPENSYSML_REQUIRE_PILOT_LIBRARY_XMI=1`, so the test fails rather than skips there.
   Unnamed and implied library elements are out of scope by design — the norm gives them
   positional ids that depend on each implementation's implied-relationship closure, so they do
   not agree even between the pilot and other conforming tools.
2. **The consumers.** The RDF writer's IRI, `sysml:elementId` and owning-membership IRI take the
   normative id for a library element and the encoded name for everything else, and the reader
   does not re-materialize an `@ElementId` for a normative id; the Flexo sync classifies a
   normative id as neither declared nor mintable; `identity.Info` reports which of the three
   sources an id came from (declared, normative, derived) and the language, and the LSP hover
   says so (`Element id \`14c0aa22-…\` (normative, KerML)`) while the minting code action stays
   off library elements. User elements are unchanged: `@ElementId` when declared, the encoded
   name otherwise.
3. **The ratchets.** Neither `TestCorpusRoundTrip` nor the Flexo live-stack expectation moved:
   the corpora convert user models, whose references reach the library by `sysml:qualifiedName`,
   not by id, and the interop fixtures own no library element.

Extends D3's identity work; D11's `api-json` payloads are the first surface where a foreign
reader compares our library ids to its own.

## D13 — SysML v1 migration: units, the report on the wire, and lifting the notice (the `-migrate` verb and the report on the wire landed, #768)

`-migrate` reads a SysML v1 model — OMG UML XMI 2.5.1 with the SysML profile, an Eclipse UML2
`.uml` file, a `.mdzip` archive — and writes it as v2 notation or Turtle with an
element-by-element report; see [the migration reference](../reference/sysml-v1-migration.md) and
[guide chapter 11](../guide/11-migrating-from-sysml-v1.md). The mapping covers structure, ports
and connectors, requirements, constraints, instances, allocations, user profiles, and behavior:
activities run as `action def`s and state machines as `state def`s under the chapter 6
debuggers, operations and receptions are the actions their owner performs, opaque JavaScript and
English bodies are translated within the subset the reference lists, and a tool's run
configurations migrate with the results it stored (`-migration-results`, `-compare-results`,
`-clock-step`). Over the TMT model nine elements in ten map or are approximated
([measured baseline](tmt-migration.md)); the unmapped
rest is dominated by instance specifications with no classifier, the time and duration
observations and constraints of interactions, and simulation verdicts stored in constraint
slots. It still ships **experimental**, and
lifting that is closing the items below and then measuring, not a documentation change. Each is
its own pull request:

1. **Units and quantity kinds.** **Landed** for the units a document declares: a `«ValueType»`
   whose `«Unit»` is one the `SI` or `USCustomaryUnits` library declares is written over the
   `ISQ` quantity value that unit measures (`attribute def Mass :> ISQ::MassValue`, defaults as
   `1200.0 [SI::kg]`), the unit and quantity kind map to the library's own, and a unit that does
   not resolve keeps its comment with the reason in the report
   ([reference](../reference/sysml-v1-migration.md#mapping)). So is a value type of a
   quantity library the document only references: `ISO-80000::…::mass[kilogram]` is
   `ISQ::MassValue` with numbers in `SI::kg`, read from the kind and unit its name states. An
   expression bound to a quantity-typed feature, compared or assigned is read as v1 reads it,
   plain numbers in the type's unit: a number beside a quantity is stated in that quantity's
   unit (`mass + 5` is `mass + 5 [SI::kg]`), and one v2 would read otherwise (a mass added to
   a length, a number added to a product of quantities) is not written, with the reason in
   the report. A product, a quotient or a whole power of quantities is read as the unit it
   comes to: one of another dimension or scale than what it is bound to or set beside is not
   written, and one whose units cancel is a plain number. What a function, a remainder,
   another power or a product of units of dimension one (`rad`) makes of quantities is copied as written, with a note that its units are
   not checked. Over the TMT model no
   declared unit resolves (`km/hr`, and a unit the export only references), so the two value
   types' notes name the unit that was refused; its one value type of the referenced library,
   `length[nanometre]`, is `ISQ::LengthValue` with its numbers in `SI::nm`.
2. **The report and the results over gRPC and in the clients.** The report and the results
   sidecar exist only where the CLI writes them; `Convert` answers the migrated content, the
   canonical format names and the experimental notice, nothing more. Add the report to
   `ConvertResponse` as a repeated entry message with the fields of the JSON form (id, kind,
   name, verdict, target, note), populated only when the source is v1, and surface it as a
   `Conversion` attribute in the Python and Go clients, so a program can gate on verdicts as a
   script gates on the `.json` report. Node, Java and Rust read the field from the generated code
   without a wrapper, as they do the notice. A Track I change to the wire contract in the same
   pull request.
3. **Stable identity for a re-migration.** **Landed** for the command line and the service:
   `-project-id`, or `MigrateRequest.project_id` over gRPC and in every client, writes each v1
   `xmi:id` as the identity of the named declaration written for it, through
   [element identity annotations](element-identity-annotations.md), and the id follows a
   rename or a move ([reference](../reference/sysml-v1-migration.md#stable-identity-with--project-id)).
   **Open:** an element written without a name carries no identity, so an edit made in v2
   moves it; and nothing yet merges a later v1 export into a model edited in v2.
4. **Stable, then measured.** With 1–3 landed, re-run the TMT measurement the reference quotes
   and pin the per-verdict counts as the corpus ratchet pins round trips; what a verdict means,
   the report and identity become subject to the compatibility path that lifting the
   experimental notice promises, while the mapping's forms stay free to improve
   ([contract](../reference/sysml-v1-migration.md#compatibility-contract)), and
   the notice is removed from every surface at once (`convert.IsExperimental`, the Python warning,
   the Go `Conversion`).

Item 2 **landed** with the verb: #768 (`v0.10.0`) moves the SysML v1 reading to `-migrate`,
leaving `-convert` to the format conversions (which now refuse a v1 input by name), and gives the
service a `Migrate` RPC whose `MigrateResponse` carries the element-by-element `MigrationReport`,
the stored results and the migrated files beside the content and the experimental notice; the
Python client's `migrate()` answers it, and the other clients read the field from the generated
code. `-portable` makes the migration one self-contained file (`CHANGELOG.md` **0.10.0**). Item
3 landed in part, as it says above. Item 4 is measured and not lifted: the TMT and PSSM
figures are pinned ([TMT gate](tmt-migration.md), [PSSM gate](pssm-migration.md)), the forms
stay free to improve under the stable contract, and the notice stands. What the migration gained from `v0.9.0`
to `v0.11.0` — every diagram as a view, the `-layout` augment, Cameo tables and documents,
conforming SysML v2 under `-strict`, standard deferred signals, the collapsed compartments of a
Cameo symbol, owned rules as `constraint def`s asserted by a usage, operations in generic tables
(`CHANGELOG.md` **0.10.0**–**0.11.0**) — widened the mapping rather than closing one of
them. #763 (an initial written into an orthogonal region as that region's entry) and #761 (`first a
then b` owning its connector ends, against the export) both landed on 2026-10-01 and shipped in
`v0.9.2` (its `CHANGELOG.md` section names both; their `develop` merges are first reached by the
`v0.10.0` tag, since `release/0.9.2` was assembled by cherry-pick).

Independent of D1, D2 and D7, which concern the RDF form the migrated model may be written into,
not the migration.

---

# Track F — the executor defects the conformance gate carried (closed)

At `v0.6.0`, `internal/exec/runtime/testdata/conformance/known_failures.txt` named three cases
that `TestExecutionConformance` skipped rather than ran, each a fixture whose expectation is
derived from the Kernel Semantic Library in
[behavior-semantic-oracle.md](behavior-semantic-oracle.md) ("What the executor gets wrong") and
not met by `internal/exec/runtime/action_executor.go`. **All three landed** (#116, #120) and the
file now lists no case — its one remaining line of prose reads "The list is empty: every derived
case passes" — so the gate runs all 770 cases and skips none, and the three rows in
`spec-compliance.md` moved from *known failure* to *faithful*. The track is closed; the items
below record what each fix did and what it deliberately left as it was.

## F1 — a node reached over two successions is performed once, after both (landed)

Fixture `action_node_with_two_incoming_successions_runs_once` (`hits = 1`). **Landed** with F2
in #116: a plain action node two or more successions reach fires when every incoming succession has
delivered one token, the arrivals collapsing into the one token that performs it. A plain node in
a loop or behind a decision still re-performs once per pass — it awaits a succession only while
some token can still reach its source — so nothing that ran once per token by design now waits.

## F2 — a join counts one token per incoming succession (landed)

Fixture `action_join_one_token_per_incoming_succession` (`log = 12`). **Landed** in #116: a token
records the succession it travelled (`Token.Via`, the lowered `ActionEdge`), a join fires when
each incoming succession has delivered one token, a second token over an already-delivered
succession waits for the next firing instead of standing in for another, and a join one of whose
successions no token can travel deadlocks (`ErrActionDeadlock`) rather than firing on a count.
The REPL's `%tokens` says which succession a held token arrived over and which it awaits. #119
then made a breakpoint on such a node pause once, before its one performance, and made a step
move each token at most once, so traces of forks and joins gained a step boundary between the
last arrival and the node's performance — the same statements in the same order.

## F3 — a merge is re-entered on every traversal of a loop (landed)

Fixture `action_merge_loop_reenters` (`level = 100`, `passes = 3`). **Landed** in #120: a merge
is one `MergePerformance` per arrival, as `Actions::MergeAction` declares, so a loop re-enters it
as often as its guard sends the token back; a fork whose branches both reach a merge yields one
downstream token per branch (collapsing them is a join's job, and a merge is the one
multi-incoming node F2's synchronization does not wait at); and a merge's body runs before the
guard on its outgoing succession is read, so a write in the body decides its own guard. A loop
with no exit still ends on the action step budget (`ErrActionStepLimitExceeded`).

---

# Track S — multiple valid executions

The library states a **partial order** between performances and fixes some outcomes; it does not
order two steps no chain of `HappensBefore` connects, and it gives no conflict rule when two such
steps write one feature ([behavior-semantic-oracle.md](behavior-semantic-oracle.md), "What the
library fixes, and what a trace adds"). At `v0.6.0` the executor picked one linearization —
tokens stepped in descending index order within a step, a fork's branch declared last stepped
first — and every fixture pinned that one: `action_fork_branches_write_one_feature` recorded
`x = 1` as the executor's scheduling, not as a derived value, and its compliance row was
*approximate* for exactly that reason. A conformance case could not say "1 or 2", a trace could
not say where the executor chose, and nothing checked that the linearizations it did *not* take
would also have met the derivation. This track made the choice explicit and checkable. **All four items landed**
(#110, #123, #125, #134), with #141 and #138 as follow-ups; the fork case now admits both `x = 1`
and `x = 2`, 19 cases list `outcomes`, 5 carry a `.trace.order`, and the harness explores every
case that lists `outcomes`. What each leaves is stated under its item.

It was a **prerequisite to Track E**: E1–E7 edit the same executor loops
(`stepActionExecutionNode`, `stepJoinNode`, `stepMergeNode`, the fork and the token list) that
S1–S4 instrumented and parameterized, and a termination, interrupt or streaming semantics added
on top of an implicit scheduling order would have had to be re-derived once that order became a
policy. Track F's three fixes were the same loops again and came first, because a policy over a
join that miscounts is a policy over a defect. Both are in; E waits only on the release.

The unit these items are stated in is the **choice point** (#123): a pick among alternatives the
library leaves unordered — several steppable tokens in one action step, several holding guards
at a decision, several enabled transitions out of one state for one event or change, several
tokens writing one feature in one step, and since #136 and #141 the order several executors due
at one instant run in (`due order`) and the order orthogonal regions react to one event in. Each
is a `choice` trace line naming the alternatives and the one taken, an informational
`choice-point` diagnostic on `ExecuteAction`, `ExecuteState` and `RunAnalysis`, and a count after
`%step`, `%continue` and `%advance`. A guard that cannot be evaluated in the preview is not an
alternative and not an error but a `guard-unevaluable` diagnostic; the innermost-transition-wins
rule between a substate and its enclosing state is spec-defined order and is not reported.

## S1 — admissible outcomes in the conformance schema (landed)

**Landed** in #110. Where the library leaves more than one result open, `.expected.json` lists
every admissible result under `outcomes` and must cite, in `admissible`, the section of the
behavior semantic oracle deriving them — the run must match exactly one, and a missing or
unresolvable citation fails the case — and a `<case>.trace.order` file of `a < b` lines states
the partial order the recorded trace must satisfy, beside or instead of an exact golden. A case
with neither keeps its meaning; the default schedule and every exact golden were unchanged. What
it leaves: `outcomes` is a set of complete results, not a per-feature range, and a case that
lists it is graded by S4's exploration, not by one run.

## S2 — choice points in the execution trace (landed)

**Landed** in #123 as the choice point described above: each step where the library left a pick
open is recorded with the alternatives and the one taken, in the trace, on the wire and in the
REPL summary, while what the executor does — reverse token order, first holding guard, first
declared transition — is unchanged, so every existing result and trace is the same. The guards
and transitions after the first that holds are read in a preview that is undone. #141 added the
one kind the fixed policies had been silent about, the order orthogonal regions react to one
event in (`choice on <trigger>: states <a>, <b> react`), reported under every policy.

## S3 — a selectable scheduling policy, the default unchanged (landed)

**Landed** in #125. The policies are `reverse` (the default: reverse token order, first holding
guard, first enabled transition — every existing result and trace unchanged), `declared` (tokens
in spawn order, guards and transitions in declaration order) and `seed:<n>` (a pseudo-random order
the seed fixes, so one seed replays one run on every platform). One spelling everywhere: `sysml
-schedule <policy>` for `-action`, `-state` and `-analysis` (`-calc` has no choice to make),
`%schedule [<policy>]` in the REPL (applied to the runs started after it; a debugging session
under way keeps its own), a `schedule` field on the three execution requests advertised as the
`schedule` capability and taken as an option by the Go and Python clients, and a `schedule` pin
on a conformance case. A spelling naming no policy is refused before anything runs
(`INVALID_ARGUMENT` on the wire). The conformance suite also runs whole under `declared` and
`seed:1`, requiring every case that pins no policy and lists no `outcomes` to reproduce its
default outputs; that is where the 34 per-policy trace goldens come from. What it leaves: a send
to a same-named port pins `reverse` until the via-less accept that over-matches it is fixed, and
until #141 `seed:<n>` could not vary the order two regions react to one event in — it now draws
and replays it, while `reverse` and `declared` still take declaration order. A5's clock landed on
top of this as the `due order` choice point (#136), as this item said it would.

## S4 — bounded exhaustive exploration against the semantic oracle (landed)

**Landed** in #134. `sysml -schedule explore[:runs=N,depth=D]` runs a behavior once, then
replays it from the start on a fresh executor of the same loaded model, following the recorded
prefix and taking the next untried alternative at the frontier, the first run's choices varied
earliest first, until every choice sequence is spent or a budget is hit (1024 runs and 64 choice points per run by default; hitting
either is exit status `2`, never a silent truncation). Runs agreeing on the observables the
harness compares are one outcome; a run that fails under some order is an outcome of its own. The
responses gain repeated `outcomes` and an `exploration` status, advertised as `schedule_explore`;
the Go and Python clients gain `Explore*`/`explore_*` calls and the Node, Java and Rust clients
the capability name. The harness runs every conformance case that lists `outcomes` under
`explore` and fails when a listed outcome is unreachable or an unlisted one is reached, so the
list is exact; exploring the whole suite found one case pinning a scheduling artefact (two accepts
on one port addressed by two sends), restated as the two outcomes the oracle derives. What it
leaves, by design: the REPL refuses `%schedule explore` with a typed error naming the CLI and the
wire, since `%action` and `%state` step one run (confirmed against `bin/sysml` at this baseline);
cases without `outcomes` are not explored; and the budget is the author's to raise
(`"exploreBudget": {"runs": N, "depth": D}`), not the harness's to sample past. #138 wrote it
up: every open ordering in the oracle names the `outcomes` or `.trace.order` that encodes it and
the run and outcome counts `explore` reaches, and the behavior guide has a section on models with
more than one valid run. As landed, `explore` permuted the tokens of one lockstep step — every
steppable token moved once per step — so a branch of two nodes could never both run before a
concurrent branch's one, and a fork of `left1 { x := 1 } → left2 { y := x }` against
`right { x := 2 }` explored `complete` with two outcomes, missing `x = 2, y = 1`. An action step
under `explore` is now one token advancing one node, the tokens able to act are picked among
afresh after each move, and `complete` covers every interleaving at body granularity
(`action_explore_write_between_branch_nodes` pins the three); the fixed policies keep their
sweep, so no default trace moved, and the oracle's run counts were re-derived at the new
granularity (`action_merge_fork_branch_and_loop` now needs `explore:runs=10000` to complete).

The track's last mile: the open picks carry the odds a model states.
`Stochastic::Probability` weights a transition the way it already weighted a decision's
succession — one more choice-point kind drawn by weight under `seed:<n>`, enumerated by
`explore`, followed by `replay:` — among the transitions otherwise equally eligible for one
dispatch, so innermost-wins still resolves before any weighting. Exploration now reports
probability only for model-weighted draws: scheduling alternatives have no probability, and each
outcome's range is the minimum and maximum model-draw probability across schedulers. An
incomplete weighted exploration marks these lower bounds; an incomplete search with no weighted
draw does not. `check` continues reporting the probability mass of paths reaching each violation
with its existing semantics (`mass` beside `massLowerBound` in JSON and
`Outcome.probability` / `ExplorationStatus.probabilities_lower_bound` on the wire). The
conformance schema can state an exact `probability` or a `probabilityRange` for a weighted
exploration.

---

# Track E — behavior execution

The runtime executes actions, state machines, calculations and constraints against the lowered
IR (`internal/ir/lower` `ActionGraph`/`StateGraph`, `internal/exec/runtime`). The behavior-execution
items were once listed as unsupported or approximate; on this tree E1, E2, E4, E6, E7, E8, E9
and E10 are landed, while E3 and E5 are closed by design record, as is the compliance mapping's
last UML-referenced action item, exception handlers. The landed items have conformance
fixtures under `internal/exec/runtime/testdata/conformance/`, trace goldens, and robustness coverage;
the design closures are recorded in
[expansion-regions.md](expansion-regions.md), [protocol-state-machines.md](protocol-state-machines.md)
and [exception-handlers.md](exception-handlers.md).
The track records how each item was decided against the SysML v2 notation, the Kernel Semantic
Library, the Systems Library and the available execution evidence.

The UML comparison remains useful for explaining the closures: SysML v2 has no expansion-region,
protocol-state-machine or exception-handler notation, while its actions and states provide the
corresponding `for`, flow, acceptance, `terminate` and exhibited-state-machine forms. The proof
for landed execution items follows the four-layer contract in `AGENTS.md` §5.2, with the pinned
pilot used for expression-level adjudication rather than action or state execution.

**Landed ahead of E1–E7**, all merged: the one structural finding of the review
— nested action nodes shared the enclosing action's flat feature space, so `p.v` and `q.v`
collided and same-named outputs overwrote each other — is
[PR #823](https://github.com/JPL-Devin/OpenSysML/pull/823), which gives each performance its own
frame with the callee's pins, precedence-ordered binding (flow payload, then `bind`, then the
declared value) and block-flow nodes inside `if`/loop bodies as real nodes. Message delivery
through a binding connector between an assembly's boundary port and a part's port
([PR #839](https://github.com/JPL-Devin/OpenSysML/pull/839)) fixes `accept … via i` never firing
on the inner part. On the debugging surfaces, [PR #843](https://github.com/JPL-Devin/OpenSysML/pull/843)
makes every expression surface read the instantiated object after `-instantiate` (the stale `0`
beside `%features`' `1`, and `%eval in #1` being an unresolved reference),
[PR #805](https://github.com/JPL-Devin/OpenSysML/pull/805) reads a valueless feature as `<unset>`
in `%eval in` and lists behaviors, [PR #808](https://github.com/JPL-Devin/OpenSysML/pull/808) adds
`%send` and [PR #809](https://github.com/JPL-Devin/OpenSysML/pull/809) one object-reference grammar
for every REPL command, reconciled against #810. What the review found *after* #810 was that
`%state <machine>` in its one-argument form attached a fresh, detached performance rather than the
one materialized object that exhibits the machine (after `%instantiate TA::Sys; %state lp; %advance
2.5 [s]`, object `#1` still read `n = 1` where `%state #1` gave `n = 3`). The cause was a
`StateExecutor` built with no `self`, so `entry`/`do` writes landed in the executor's own frame;
[PR #845](https://github.com/JPL-Devin/OpenSysML/pull/845) makes the machine form walk the held
objects and attach to the single exhibitor's running machine, refuses with a typed error naming the
objects (or, before any object exists, the types) when there are zero or several, and leaves a
truly unbound `state def` running detached; re-run at this baseline the same probe reads `n = 4`
on object `#1` after `%advance 2.5 [s]` (entry, then the timed re-entries at 1 and 2). The double
initial-`do` the review first reported is not reproducible on `main` since #810 and is retired.
Since then: `%state <machine>` on a state machine with a typed body attaches the same way (#856);
the state executor refuses the trigger arguments validation refuses (`accept after 5` without a
unit, a conditional `when`) instead of running them (#833, #871); `send` arguments are validated
and `send new Def(args)` constructs the message it sends (#838, #875); and a message through a
binding connector at a boundary port routes in both directions (#839).

Between `v0.8.0` and `v0.9.1` the state-executor fixes adjudicated in the PSSM referee
([pssm-referee.md](pssm-referee.md)) moved its baseline from 36 `pass` / 23 `fail` /
39 `not-expressible` / 3 `terminate-gap` / 2 `differs-by-design` at the tag to 56 `pass` /
13 `fail` / 33 `not-expressible` / 1 `differs-by-design` of the suite's 103 tests, and then to
the 60 `pass` / 12 `fail` / 30 `not-expressible` / 1 `differs-by-design` `v0.9.1` pins in
`docs/project/pssm-referee-baseline.json`. The first eight moved it to 45 `pass`, the 3
`terminate-gap` tests (E1's) and 2 `differs-by-design` unchanged: a fork may enter orthogonal
regions that have no initial state (#297); a transition from a substate into its enclosing
composite does not re-enter it (#311); several completion transitions out of one state are one
choice point (#313); a junction with several enabled branches draws one as a choice point
(#318); a join runs the effect of every incoming segment, their order a region-order choice
(#317); a transition into a history pseudostate restores the configuration it is leaving (#295);
the referee's translation carries the values a test's constructor writes (#314) and refuses a
guard whose behavior acts on the model rather than dropping the call (#315); a join's segments
fire with their own trigger bound, and a refused join is undone whole (#322). E1 then landed:
the referee translates the terminate pseudostate, its `terminate-gap` bucket is retired, and the
baseline was 46 `pass` / 17 `fail` / 38 `not-expressible` / 2 `differs-by-design` — *Terminate
003* passes, *Terminate 001* and *002* failed on the region-entry order the open finding then
covered. The region-order choice points closed that finding (#384, then #438 and #513): the
order orthogonal regions are entered, exited and branch in, and a due `do` step against the
dispatch due at the same instant, are recorded choice points the fixed policies resolve one way
and `check`, `replay` and `explore` enumerate, which moved the baseline to 51 `pass` / 13 `fail`
/ 38 `not-expressible` / 1 `differs-by-design` and *Terminate 001* into `pass`; the referee's
own translation then moved five `not-expressible` rows into `pass` — the driver performs the
tester's steps in the tester's order, a synchronous call returns the operation's outputs and a
standalone state machine reads as the target class (#486); an entry, do or effect behavior's
parameters bind to the triggering event's data and a behavior producing the operation's result
is an `action def` with `out` parameters (#490) — giving the 56 / 13 / 33 / 1 above. The
do-step draw is at the grain of one token move of the do flow (#513) but is drawn only once a
region-entry move has settled, so a due `do` step is not yet drawn against a sibling region's
remaining entry units; #525 draws it there, and *Terminate 002* passes
([region-order-scheduling.md](../internals/design/region-order-scheduling.md)).
Every remaining `fail` at `v0.9.1` is attributed in [pssm-referee.md](pssm-referee.md): five to
a *differs, v2 silent* row of the alignment note; six to a finding of the record — *Entering
010*, *Entering 011* and *Junction 005* a translation limit; *Transition 017*, *History 001-C*
and *History 002-B* defects of the suite recorded in [omg-issues.md](omg-issues.md) — and
*Exiting 002* to a defect of the suite alone; none is a runtime gap. On `develop`, #694 removed
the `defer` state-body extension and the referee now writes a deferred signal as the SysML v1
migrator does, which reads 52 / 12 / 34 / 5, each movement adjudicated on the same page. The
object-model item E7 waits on also landed: a run creates
objects by `new T(…)` and destroys them by `destroy`, a context holds several objects of one
usage, and a destroyed object is released from `all T` with the behaviors it performed
terminated (below, *Dynamic object creation and destruction*).

## E1 — `terminate` in a body (landed)

**Landed** in two change sets, the action half and then the state and occurrence half (SM38 in
`docs/internals/design/precise-semantics-alignment.md`). The parser had accepted a terminate
action usage in every position the grammar allows and lowering carried it losslessly; the runtime
refused every one with `'terminate' in a body is not executable`. That refusal is gone from
`runtime/action_statements.go` and `runtime/state_statements.go`, and `lower.Effect` names the
terminated occurrence rather than leaving the executors to re-derive it: `Terminates` classifies
the target (`TerminateContaining` for a bare `terminate;`, `TerminateEnclosing` for a terminate
action usage `then stop;` reaches, `TerminateNode` for a name that is an action node of a flow
around the statement, `TerminateOccurrence` for `this` or a feature chain) and `Target`/
`TargetExpr` carry the expression, in the scope it is written in.

*Actions* (`runtime/action_terminate.go`): `then terminate;` ends the performance whose flow it
is a node of with the outputs assigned so far, dropping every other token of that performance —
a forked sibling still running, one parked at an `accept` — lowest token ID first, which the
trace records (`terminate <performance>: dropped tokens …`); `terminate;` in a nested node's body
ends that node and the parent goes on along its succession; `terminate <node>;` ends every
ongoing performance of the named node in the flow around it, earliest begun first, the one
running the statement included, and a performance whose step a parked token had yet to begin is
begun and ended in the same activation (`beginPending`/`endPending`, traced as `ended before it
began` or `ended waiting`) so the result does not depend on which fork branch the scheduler
stepped first. *Occurrences* (`runtime/occurrence_terminate.go` `terminateOccurrence`):
`terminate this;` in a part's behavior and `terminate <feature chain>;` evaluate the target and
end the occurrence's lifetime, with its owned parts, the behaviors it exhibits or performs and
every action or state executor running on it (`Context.endOccurrence`, `endBehaviorsWith`; an
executor whose performer ended between two of its runs ends as terminated at its next,
`performerEnded`). *States* (`runtime/state_statements.go`, `state_route.go` `terminateAt`,
`state_executor.go` `terminateMachine`): a `terminate;` in an `entry`, `do` or `exit` body ends
that behavior at the statement, the state stays active and dispatch goes on — and since #466
and #479 a braced `entry { … }`, `do { … }`, `exit { … }` or transition `do { … }` block is the one
anonymous action usage SysML.xtext reads it as (the same tree as `entry action { … }`), so the
`terminate;` ends the whole block rather than the one statement it was written in, a declaration
inside the block is local to it, a `do` block still runs one statement a round, and the RDF
mapping writes the block as that nested `ActionUsage` (a Turtle graph in the older
statement-by-statement shape is refused as unsupported); a transition whose
target is a terminate action usage (`accept Abort then stop; action stop terminate;`, §7.18.3)
exits its source and runs its effect, then ends the machine's performance with no further exit,
the running do behaviors abandoned (`abandonMachine`) and no state active — reached directly or
through a choice, junction or join, from a composite state or one region of an orthogonal one.
The outcome is `Outcome.Terminated` with an empty `FinalState`, the executor's state
`StateTerminated` (distinct from `StateCompleted`), the REPL's `State machine terminated` and
`Execution state: Terminated`, the LSP debug snapshot's `terminated`. A `terminate` naming a
performance that ended, a value that is no occurrence, or an occurrence `destroy` emptied is a
typed error (`errPerformanceEnded`, `errTerminateOccurrence`, `errTerminateTarget`,
`robustness_terminate_test.go`); in a calculation body it ends the calculation's steps
(`robustness_calc_invocation_test.go:calc_terminate_ends_its_steps`). The PSSM referee translates the suite's
terminate pseudostate to the same spelling, which retired its `terminate-gap` bucket
(`docs/project/pssm-referee.md`).

**What it leaves.** A fork branch of a state machine cannot target a terminate action: the
lowering's fork rule takes states as branch targets (`lower/fork_plan.go`), and the spelling
reported rather than routed. The training corpus's `19. Terminate Actions/Terminate Actions
Example-1.sysml` (`MonitoredActivity`) parses, every `terminate` it uses runs, and the model runs
to completion: subactions no succession orders now start with their owner's performance
(`lower/action_starts.go`), but the nested node `performCriticalActivity` holds only two
`perform`s, which are referential event occurrence usages rather than composite subactions, so
neither is performed and the `terminate` after `criticalActivity` is not reached.

## E2 — interrupting an ongoing performance ("interruptible regions") (landed)

**Landed.** An inline `do` body pauses after each statement, so a transition leaving the state
after `s1` leaves later statements such as `s2` and `s3` unrun. The body remains resumable through
loops, nested blocks and branches, and its trace and conformance fixtures cover the interruption.
Fixed scheduling policies finish a do round before they dispatch; under `check`, `replay` and
`explore` the dispatch is drawn against each token move of the body, so the round-first run is
one of the interleavings enumerated.

**Before it landed.** SysML v2 has no interruptible-region notation; the corresponding state
semantics interrupt a still-running `do` action when a transition leaves the state. The runtime
formerly advanced an inline body as one action and interrupted only between rounds, so the work,
target and proof were to add statement-boundary resumption and drop pending statements on exit.

## E3 — concurrent per-element performance ("expansion regions") (closed)

**Closed** by its design record, [expansion-regions.md](expansion-regions.md): **the iterative
form is `for`; the parallel form is not SysML v2.** SysML v2 has no expansion-region notation.
Its iterative half is the `for` loop (§7.17.12, `Actions::ForLoopAction`), which the runtime
executes in every body position (`runtime/action_statements.go`, `runtime/statements.go`
`forLoop`), one iteration after the other, with the step budget bounding it — sequential by
definition, `ForLoopAction` walking `seq` by an `index`. Its parallel half — the body performed
once per element of a collection, all performances ongoing at once — has no standard spelling.
The record adjudicates the candidate the item asked about, a multiplicity on a performed action
usage with a `flow` delivering the collection to its input, against the pinned specifications,
the bundled library, the four OMG corpora and the pilot, and finds every source silent on it:
§7.17.2 gives a usage's multiplicity no meaning beyond a count of performances, which KerML
§7.4.7 and Annex A.3.6 fix by the connectors attached to the step and never by a value's
elements; a `Transfer` delivers its whole payload to one target and partitions nothing;
`Performances.kerml`'s `performances`/`subperformances` are `[0..*]` and unordered; the corpora
write `[*]` for "any number of times over a lifetime" (`perform action takePicture[*]`) and `for`
for "once per element"; the pinned pilot performs no actions. Adopting the reading would be an
extension with nothing to adjudicate its rules against, so the runtime stays as it is: one
performance per token, a `fork` duplicating control and not a collection, and a collection
delivered to a one-valued pin the `ErrMultiplicityViolation` it is.

**No executor work follows.** The per-element performance, join on completion, ordering and
streaming interaction the item listed *if a spelling exists* are not designed, and the proof
fixtures it named (three elements performed concurrently with outputs collected, the interleaving
golden, the empty collection, a body failing on one element) are not written, since there is no
rule for them to prove. A model that needs per-element concurrency today writes the elements as
distinct nodes under a `fork`, or accepts the sequential `for`. Should someone need more — a
per-element behavior whose `for` result is wrong or too slow — the record's option (a) is the
starting point, as an explicitly non-standard extension the compliance mapping would have to flag,
or a later specification revision re-adjudicates the record. No other item depends on this one.

## E4 — streaming flows ("streaming pins") (landed, #465)

**Landed.** A `flow` between two action parameters is a *streaming* flow, and only the
`succession flow` spelling moves its value when the source completes. SysML v2 §7.16: "the input
and output parameters are streaming unless designated as succession flows" — a streaming `flow`
"can be ongoing while both the source and target action are being performed", while a
`succession flow` "cannot begin until the source completes" (`Flows::Flow :> Message,
FlowTransfer`; `Flows::SuccessionFlow :> Flow, FlowTransferBefore`). The parser had kept the
distinction (`ast.Usage.IsSuccessionFlow`) and the lowering lost it: `lower.ObjectFlow` now
carries it as `Kind` (`FlowStreaming`, the default, or `FlowSuccession`), `lowerFlow` sets it and
`succeedFlow` reads it for the succession edge a `succession flow` also states, so the runtime
re-derives nothing from the declaration.

*Streaming* (`runtime/action_frame.go` `streamFrom`, `streamFlow`): each write to the source
pin — an assignment in the source's body, a nested node's output carried back into it — is
carried at once along the streaming flows out of the node to the pin of every ongoing
performance of the target, found by E1's `ongoing`; a target that reads its pin between two
writes sees each. A value written while no performance of the target is under way waits at the
target's pin as a flow's value always has (`pending`), and a further write from the same source
performance replaces it (`stage`, `actionFrame.staged`), so a target that begins after the
source reads the pin as the source left it; the writes of distinct source performances wait one
per target performance, oldest first, so a stream inside a loop body — the value of one pass
taken by that pass's target — and fork/join around the two nodes all read what was written for them.
The source completing carries nothing more for a pin it streamed (`actionFrame.streamed`), so
no value arrives twice; a source that completes with the pin never written is `errFlowSource`.
A write after the target's last performance ended reaches no performance: it waits, the target's
next performance takes it (`takeDeliveries`), and the enclosing performance completing with it
still waiting is `errStreamUnreceived` (`actionFrame.unreceived`, `checkStreamsReceived`); a
stream to a pin the ongoing target does not declare is `errNodePin` at the write. *Succession*
(`runtime/action_executor.go` `applyDataFlows` → `deliverFlow`): unchanged — the value the pin
holds at completion moves, and the target begins after the source.

**Proof.** `lower/action_flow_kind_test.go` (the kind follows the spelling; only the succession
kind orders); conformance `action_flow_streaming_producer_consumer` (a producer loop writing 1, 2,
3 beside a consumer loop reading each: total 6) with its trace golden showing the writes and
reads interleaved, `action_flow_succession_producer_consumer` (the same nodes in sequence: the
consumer reads 3 three times, total 9) with its trace golden, `action_flow_streaming_before_target_begins`,
`action_flow_streaming_in_loop_body`; `robustness_streaming_flow_test.go` (a source that never
writes, a target over before its source wrote, a stream to an undeclared pin). The
`spec-compliance.md` Actions map's object-flow row is split by kind and the compliance row records the two flow kinds.

**What it leaves.** A source whose body writes its pin several times before any target
performance is under way leaves the target the pin's value — its latest write — as a target
performing beside each write would read; only a target performance under way sees every write.
E3's parallel form, when it has a spelling, decides the streaming consumer of its elements with it.

## E5 — protocol state machines (design record landed)

**Closed by its design record:** protocol state machines are not a SysML v2 construct; reception
ordering is an ordinary exhibited state machine. The record establishes that the legal order of
receptions on a port or part is expressed with `accept … via <port>` and runs on the exhibiting
object. Ordering operation calls, post-conditions, `ProtocolConformance` and static sequence
checking have no SysML v2 spelling and are not OpenSysML gaps.

**What it leaves.** The order the machine declares is enforced only for events a debugger injects
directly (`StateExecutor.sendSignal` → dispatched, dropped, reported in `AdvanceReport.Dropped`;
the REPL's `%send` refuses one by machine and state). A message a *model* sends that the active
state does not accept is not dropped: it waits on the context-wide bus and is taken by
the first later state that accepts it, so an out-of-order `Read` before `Open` is counted as if it
had come after (the record's second probe: `reads = 2`, nothing reported). A machine exhibited by a
**port definition** runs and answers the debugger's messages to the port object, but does not
take a model's messages routed to that port.

**Optional follow-up (not a spec gap).** A future opt-in policy may make a refused model arrival a
typed error and align port-definition routing with the direct-injection path.

## E6 — operation invocation with positional arguments (landed)

**Landed.** `Context.InvokeOperationWith(inst, name, OperationArguments{Positional, Named})`
(`runtime/invoke_operation.go`) takes the ordered list; `invokeOperation` keeps the named map and
delegates to it. A positional list binds to the operation's effective input parameters —
`semantics.Model.SignatureParametersOf`, the `in`/`inout` parameters `signatureOf` gives an
invocation expression in signature order, `out` and result excluded — so a trailing defaulted
parameter may be omitted, an `inout` parameter takes a position and comes back as a result, and an
`out` parameter takes none. Among same-named members, `operationOf` selects through
`semantics.Model.SelectAmongArguments`, the overload selection the expression evaluator uses, in
its `PerformsOperation` mode — every behavior admitted alike, an expression's preference for a
calc set aside — so two calcs of one name are told apart by arity, an action and a calc of one
name by the arguments' types, and a list none takes is refused. A surplus is
`errOperationArity` (`operation … takes N input parameter(s), got M argument(s)`), a list mixing
the two forms is `ErrMixedArguments`, and a required parameter left unbound is still
`errUnboundParameter`. The REPL's `%invoke <object> <op>` takes bare expressions or `<p>=<expr>`
pairs (`repl/meta.go` `parseInvokeArguments`), refusing a mixed list and a parameter named twice
before the object is reached. Proof: `runtime/classifier_behavior_test.go`
`TestInvokeOperationWithPositionalArguments`, `runtime/robustness_positional_invoke_test.go`,
`repl/classifier_behavior_test.go` `TestInvokeBindsPositionalArguments` and
`TestInvokeReportsItsFailureModes`; the bullet left the compliance list. The gRPC surface exposes
no operation invocation, so nothing there changed.

**Before it landed.** `Context.invokeOperation(inst, name, args map[string]Value)`
(`runtime/invoke_operation.go`) runs a member of an object's type with the object as performer,
whichever behavior the member is — an action through `ExecuteActionPerformedBy`, a calc through
the calc invocation with the object as its featuring object, a constraint through condition
evaluation — and `TestInvokeOperationPerformedByTheObject` (`runtime/classifier_behavior_test.go`)
covers all three. The compliance bullet used to name an operation "given as a `calc` or
`constraint`" beside the positional form; that half is closed by the Classifier Behaviors row that
says so, the bullet is re-worded to the positional form with this record, and this item is that
form only. Arguments bind by name and only by name: `operationInputs` takes a map, binds each
`in`/`inout` parameter by its name and refuses a missing one (`errUnboundParameter: parameter …
has no argument and no default`) and an unknown one (`errUnboundParameter: … is no input
parameter of operation …`). The REPL's `%invoke <object> <op> [<p>=<expr>]` (`repl/meta.go`
`operationArguments`) formerly required named arguments, while model invocation expressions already
supported positional binding. The target was to expose the same positional-or-named choice through
the API and REPL, never mixing the two forms; the implementation and proof then added the ordered
API list, bare REPL expressions, mixed-list and surplus-argument diagnostics.

## Dynamic object creation and destruction (landed)

**Landed** in one change set. Before it an object was materialized once, from its declaration,
and nothing destroyed it: `new T(…)` built a message-shaped value for `send`, an object written
into a feature was classified by it but owned by nothing, `destroy` refused an object whose state
machine was under way (`errOccurrenceLifetime`), and a destroyed object stayed in `all T`. Now an
object created while a behavior runs is a first-class occurrence of the run
(`runtime/signal.go` `evalConstructor` → `EvalContext.constructObject`): it has an identity of its own,
begins its life where it is made, is classified by the type it is created as, and starts the
behaviors its type exhibits or performs as an object materialized from a declaration does. The
spellings are the specifications': KerML §7.4.9's instantiation expression `new T(args)`, in any
expression position — an assignment, a feature value, an argument, `send new Data(…)` — and the
library's `create`/`addNew`/`addNewAt`; SysML v2 defines no other textual constructor for an
occurrence of a definition, and the compliance record says so. Writing an object into a feature
holds it (`runtime/classify.go` `holdWritten`, from `SetFeatureValue`): the feature's type
classifies it and, where the feature is composite and the object owns no whole yet, the object
becomes a portion of the owner, so `assign cars := (cars, new Car(n))` in a loop leaves the fleet
holding one car per iteration, each a distinct object `all Car`, feature chains, `%features`,
`isDuring`/`istype` and routing reach. `destroy` (`runtime/lifetimes.go`) ends the occurrence and
its portions, terminates the state machine it exhibits and the actions it performs where they
stand (`occurrence_terminate.go` `endBehaviorsWith`), and releases it from the extent
(`extent.go` `objectsOf`); a feature still naming it keeps the value and reading through it is
`errOccurrenceDestroyed`, the library declaring `destroy` over the occurrence and not over what
refers to it. Under `explore` creation and destruction are ordinary moves — identities are
allotted in run order, so every linearization of two creating branches reaches one outcome and a
destroy racing a read reaches exactly two — and a snapshot carries created objects, a destroyed
one with its behaviors terminated. Proof: conformance `object_created_by_constructor` and
`object_destroyed_at_runtime` with trace goldens, `robustness_object_lifecycle_test.go`
`TestRuntimeRobustnessObjectLifecycle`, `TestDestroyEndsTheMachinePerformed`; the compliance
record's *Dynamic object creation* row and its `create`/`destroy` row, and the "not supported"
bullet gone.

**What it leaves.** The RDF mapping is of the model and exports no run's objects. E7, the send
side, has landed (below).

## E7 — an addressed send to a second object of one usage (landed)

**Landed.** `lower.Send` carries the `to` expression (`TargetExpr`, `ReceiverExpr`) beside the
name it reduces to; a target that is neither a name nor a feature chain — `cars#(2)`,
`garage.cars#(2)`, `new Car()` — is evaluated in the sending performance
(`runtime/signal.go` `valuedTargetAddresses`, `receiverObjects`) and the message is addressed to
the identity of every live object it yields, while a plain name still resolves by usage as before.
In the `via` form a `to` that names no receiving node of the sender is evaluated the same way and
the routed copies are kept only where they reach one of those objects (`routedReceiverObjects`).
A receiver yielding no object or a data value is `errSendTargetNotObject`, a destroyed one
`errOccurrenceDestroyed`, a routed receiver no connection reaches `errUnreachableSendReceiver`.
Proof: conformance `send_to_second_object_of_usage` and `send_via_to_second_object_of_usage` with
trace goldens, `send_to_object_held_in_feature`, `send_to_object_through_chain`,
`signal_test.go` `TestSendToConstructedObjectReachesIt`,
`robustness_send_to_object_identity_test.go` `TestRuntimeRobustnessSendToObjectIdentity`; the
compliance record's send rows updated, the Known Limitations bullet and the "not supported" bullet
gone.

**Before it landed.** A send formerly resolved a named usage to the one occurrence held by the
context, so a second object of that usage was unreachable through the usage name. The target,
work and proof were to evaluate the receiver by value, address the resulting identity, and pin
the second object's acceptance with conformance and trace coverage.

## E8 — `isRunToCompletion` and `runToCompletionScope` redefinitions (landed)

**Landed.** Effective values and scopes are lowered into `StateGraph`; the state executor applies
held-entry boundaries, exposes the `entry step` choice point, and carries it through checking,
exploration, replay and snapshots. Conformance fixtures cover state, scoped and machine
redefinitions, with default twins preserving the default path; the two remaining invalid cases
are typed refusals for a missing occurrence scope and a scope that is not an ancestor of the
redefining state.

**Known limitations.** Fork/shared-path `enterLazily` entries are not split. The boundary applies
only to entry cascades; exit and effect sequences are unchanged. A parallel region owner stays
active during an intra-region transition, so its entry behavior does not re-run.

**Before it landed.** The library defaults held all entry transitions to the end of the machine
entry cascade, and redefinitions of `isRunToCompletion` or `runToCompletionScope` were rejected.
The target was to lower effective values and ancestor scopes into `StateGraph`, expose free versus
held dispatch as an `entry` choice point, and retain typed refusals for missing or non-ancestor
scopes. The proof covered default twins, state/scoped/machine redefinitions, invalid scopes, and
the resulting exploration and replay behavior.

## E9 — a composite state's completion fires its own completion transition (landed)

**Landed** with the state-machine rules of `docs/internals/design/precise-semantics-alignment.md`
(SM11). Before, a `then done;` in a composite state's body ended the whole machine
(`completeIfDone` → `machineComplete`) and a nil-trigger transition out of that composite was
never scheduled, so `state outer { … then done; } transition first outer then next;` never
reached `next`. `States.sysml` binds `done` to the `StatePerformance::endShot` of the state whose
body names it, and `TransitionPerformances.kerml` places a transition's effect and target after
its source's performance, so the machine's end there had no basis in the library. Now `done` in a
composite's body lowers to that composite's own completion vertex
(`lower/state_graph.go:completionOwner`); once its do behavior and every region have ended the
composite completes and `scheduleCompletedComposites` → `scheduleCompletionTransitions` queues its
nil-trigger transitions as completion events at the current instant, ordered as a leaf's are; and
`machineComplete` ends the machine only when its top-level regions are all at `done`. A completed
composite with no enabled completion transition stays completed and active — both PSSM
(§8.5.9, the completion event is lost) and SysML v2 §7.18.3 ("does not necessarily terminate
immediately") agree that nothing ends there, and neither says more. Pinned by
`state_outer_completion_to_next`, `state_composite_completion_then_machine_done`,
`state_composite_completion_nested`, `state_composite_completion_inside_region`,
`state_completion_nested_regions` and `state_entry_transition_nested_done` (each rewritten with a
completion transition out of the composite), their `_stay_active` siblings, and the unit tests in
`state_completion_test.go`; `spec-compliance.md`'s completion rows carry the rule.

## E10 — a choice's guards are read after the incoming effect; a junction's before (landed)

**Landed** with the same change set (SM30). `pseudostates.md` had always described a choice as a
dynamic branch whose guards are read when it is entered, while `resolveRoute` picked the branch
for choice and junction alike before the incoming transition's effect ran, and a code comment
called the two indistinguishable for a guard over state data. Now a route is settled before firing
only up to the first choice — junctions along it statically, as before, a junction with no
enabled branch still meaning the transition is not enabled — and firing exits the states every
branch of the choice leaves, runs the effects into it and only then reads its guards
(`state_route.go:travel` → `resolveChoice`); several enabled is the existing `ChoiceTransition`
point at `choice <name>`, enumerated by `explore`; none enabled is the typed
`errChoiceWithoutBranch`. On a chain each pseudostate follows its own rule at the point the route
reaches it. Pinned by `state_choice_after_incoming_effect` (`assign x := 1 then pick; … if x == 1
then seen` reaches `seen`), `state_choice_dynamic_conflict`, the three
`state_pseudostate_chain_*` fixtures, `TestExploreDynamicChoiceBranches` and
`robustness_state_transitions_test.go:state_choice_without_an_enabled_branch`; every other `state_choice_*` fixture
kept its outcome.

## Exception handlers (closed)

**Closed** by its design record, [exception-handlers.md](exception-handlers.md): **not a SysML v2
construct.** The compliance mapping had carried UML's `RaiseExceptionAction`/`ExceptionHandler`
as "spec exists, needs exception propagation", the last UML-referenced action item still
presented as implementable. The record finds no spelling for raising, catching or propagating in
SysML v2 §7.17 (the action kinds are `send`, `accept`, `assign`, `terminate`, `if`, the loops and
the control nodes), no metaclass in §8.3.17 or the reflective `SysML.sysml` metamodel, no base
type in `Actions.sysml`, and in KerML a `Performance` that ends but never fails
(`Performances.kerml`); no OMG corpus model writes one, and the pinned pilot's `SysML.ecore` (175
classes) has no such class — which is also why the [fUML referee](fuml-referee.md) files fUML's
exception model `not-expressible`. The need is met by constructs the runtime already executes: a
step reports its failure on an `out` parameter and a `decide` routes on it, or the step `send`s a
failure signal to an `accept` forked beside it whose branch `terminate`s the work — §7.17.10's
`MonitoredActivity` — both run to completion under `bin/sysml` in the record; a failure the model
does not spell is a typed error at the boundary (`ErrDivisionByZero`, `ErrAcceptDeadlock`,
`errTerminateTarget`, …), never a panic, and an `error` verdict under a verification case.
No AST, IR or runtime change follows; the behavior guide's *Terminate* section teaches the
by-signal shape. A later SysML v2 revision adding an action kind for exceptions reopens the item
with a spelling to implement.

---

# Track X — expression forms the evaluator did not reach

Expression evaluation is the most externally refereed part of the runtime: when
`tools/cmd/pilot-exec-diff` (then `cmd/pilot-exec-diff`) was re-run for the review (2026-09-02, at `1f136d27` — a snapshot of that
round, not the current baseline), 55 cases agreed with the pinned pilot, 1 agreed in kind only, 1
disagreement and 2 errors of ours were adjudicated, and 35 cases the pilot cannot evaluate; 70 of
the 71 grammar forms in `KerMLExpressions.xtext` have a corpus witness (only `%` lacks one).
Scalars, Booleans, strings, enumerations, quantities, `Complex` (#777, #788), arrays, vectors and
vector quantities (#883), rationals (#876), occurrence lifetimes (#884), collection bodies and the
named reducers (`->reduce '+'`, `builtinControlReduce`), indexing, qualified names, the lazy
conditionals, `??`, the Kernel Function Library with overloads by argument type, the step and
element budgets, RDF expression trees and the native scalar/collection fast path are done. The
review after `v0.4.3` found two defects, both landed (#794: `x @ T` on a value is `istype`, with
`@@` still the metadata classification; #795: a feature named `chain` resolves as a name where the
lookahead does not establish the `chain` modifier — `step chain …` still does not parse and is a
separate parser item). Since then the 0.6.0 release closed the first two items of this track:
constructors evaluate in a value position (X1, #981) and a singleton sequence takes part in
arithmetic as the scalar (X2, for a feature's own value), 0.7.0 closed five more — casts
(X3, #115), `*` and `.metadata` (X4, #113), function values (X6, #122), the set kind and rank-n tensor
quantities (X7's value half, #121) and the static type of a collection body (X8's typing
half, #112) — and 0.8.0 closed X2's chain-read half (#164), evaluated the `meta` cast (#212) and typed
a bare feature reference, an untyped collection body and an argument of unknown type statically
(#174, #213, #241), and the last operator the
evaluator refused outright — the unary `~` — was adjudicated abstract-only rather than given a
value, KerML 1.0 §8.2.5.8.1 marking it undefined and the checker now warning on its use
([bitwise-complement.md](bitwise-complement.md)). What follows is
measured against `runtime/eval.go` and `bin/sysml` at this baseline: each landed item is stated
with what it leaves. X7's native tensor layout landed with N2.1's quantities and units, which
closes the track.

## X1 — constructors: `new Pt(1, 2)` as a value (landed)

`ast.ConstructorExpr` parses with its positional and named arguments (#838, #875), types as the
definition it names with its arguments checked against that type, and since #981 evaluates in a
value position: `runtime/eval.go` dispatches it to `runtime/signal.go` `evalConstructor`, which
creates an object of the definition in the evaluating context with the arguments bound to its
features — positionally in declaration order (`new Pt(1.0, 2.0)`) or by name (`new Pt(y = 2.0,
x = 1.0)`), both reading back `p.x = 1.0`, `p.y = 2.0` — the same path `send new Def(args)` had
used for its payload. What depended on it moved: `new SampledFunction(samples = (new
SamplePair(…), …))` constructs and `Domain` reads it (L7), and an analysis case builds its own
records (A1). What remains is on the compiled side: the interpreted/native differential cannot
cover a constructor until N2.1 gives the compiled side a record type.

## X2 — a singleton sequence is the scalar (landed)

**Landed** in #164, completing what the feature's own value already did. KerML has no
scalar/sequence distinction: a one-element sequence *is* the value, and `[0..*]` features with
one value take part in arithmetic. Both directions hold for a feature read directly: `attribute
xs : Real[0..*] = (2.5);` gives `xs + 1.0 = 3.5`, and the mirror, `attribute ys : Real[0..*] =
one;` with `one : Real`, reads `1.0` where a sequence is expected. The half that was open at
`v0.6.0` — a singleton read *through a feature chain on an object*, `sp.domainValue` on a
constructed `SamplePair` (a feature redefined without its own multiplicity, so it inherits
`KeyValuePair::key`'s `[0..*]`), arriving as the sequence `[0.0]` and refused by every operator —
is closed by one binding rule serving every place one value is taken: an operator's operand, a
`[1]` parameter of a user calc or a library function, a cast or classification operand. A
collection of several stays what it is and is refused as before (`type mismatch`, `multiplicity
violation`), an empty one still holds no value, and the multiplicity checks are not weakened:
`attribute two : Real[2..*] = (1.0);` is still refused by the checker as `1 value(s) bound to a
feature with multiplicity lower bound 2` before anything evaluates. `calc_sample_pair_arithmetic`
pins the chain reads, and `interpolateLinear` runs (L7). What it leaves, by design: nothing — the
row in `spec-compliance.md` is faithful.

## X3 — casts: `r as Integer` (landed)

**Landed** in #115. `x as T` selects the values of `x` that `T` classifies, in order, and answers
the empty sequence when none does — against `bin/sysml` at this baseline `2.5 as Integer` is `()`
and `2.5 as Real` is `2.5` — with the semantics the metamodel gives: not a conversion
(`ToInteger` and its siblings remain the library functions that convert). Scalars are judged by
their magnitude against the `ScalarValues` hierarchy, quantities by whether their unit is
commensurable with the target's dimension, arrays, vectors, tensors, measurement references and
frames by shape, units and frame, objects and enumeration literals by the types they carry; a
composed target (union, intersection, difference, nested to any depth) classifies as its operands
do, and every type a value's feature is declared with counts among the types it is of, so a
custom scalar subtype keeps the values declared with it. `as`, `istype` and `hastype` are
model-level evaluable, so a metadata body may bind `x = 1 as Integer`. What it leaves, by design:
a target that neither a value's types nor its content settles is reported rather than the value
being silently dropped. Five cast cases were added to the pilot execution referee
(`tools/cmd/pilot-exec-diff`) with the change.

## X4 — `*` as a value, and `.metadata` (landed)

**Landed** in #113. `*` in an expression position evaluates to the unbounded value: it exceeds
every finite Integer, Real and Natural (`* > 1000000` is `true` against `bin/sysml`), equals
itself, prints as `*` in the REPL and in traces, and crosses gRPC on its own `Value.infinity` arm
under the `infinity_value` capability, never as the string `"*"`. `elem.metadata` yields the
metadata annotating the element as a sequence of metadata instances in declaration order, with
the values the annotation body binds and the metadata type's defaults where it binds none; an
element with no metadata yields the empty sequence. What it leaves, by design: arithmetic over
`*` is refused with a typed error naming the operation rather than answering an infinity or a
NaN, and reading `.metadata` off a value rather than an element is a typed error.

## X5 — `all` (landed)

**Landed** in #211, #238 and #239. `all T` (KerML `ExtentExpression`, `BaseFunctions::'all'`)
answers the instances of the named type as an ordered sequence, statically `T[0..*]`, over the
whole loaded model: every object the run holds and every namespace-level object usage of every
document that may hold a `T` — an imported package's, an un-imported one's and the standard
library's alike, so `all Clock` answers `Time::universalClock` — materialized as the extent is
taken, with a variation's extent its variants, an enumeration's its literals, and a usage of
several occurrences (`part wheels : Wheel[2];`) denoting its lower bound of objects. What it
leaves, by design: a data type's extent (`all Integer`, `all Point`) is refused with
`errUnboundedExtent`, since a run creates no data values to enumerate; a namespace-level port or
open-count collection that may hold a `T` refuses the extent with `errExtentUnavailable` naming
it rather than answering short; `all T` is never model-level evaluable; and the native compiler
keeps refusing `all`, a compiled program having no run whose extent it could report. The
named-reducer half landed earlier: `->reduce '+'` and the other named spellings resolve to the
library function by name through L4's dispatch (`runtime/collections.go` `builtinControlReduce`;
conformance `calc_library_complex_sum_real_axis` exercises the Real-axis case). The `extent_*`
conformance cases pin the operator; the query side of a runtime population is Q2's (#267).

## X6 — function values (landed)

**Landed** in #122. A calc definition, a calc usage awaiting an input, or an `in calc` parameter
named where a value is expected is a function value — the calc together with the scope and object
it was read in — invoked through a calc-typed parameter, passed positionally or by name, read off
a part, returned from a calc, compared and adopted: a model's own `Apply(Sq, 3.0)` with `in calc
f { in x : Real; return : Real; }` answers `9.0` against `bin/sysml`, `SampledFunctions::Sample`
samples a user calc (L7), `TradeStudies::evaluationFunction` binds one (A2), and a library
function the runtime implements (`RealFunctions::sqrt`) is a value too. A calc declared in a
behavior body closes over the innermost active run of that behavior alone, never a caller's
parameters. Calling a non-function, an arity mismatch and an unbound calc parameter are typed
errors. On the wire `Value.function` carries the calc's qualified name and the id of the object
it was read off, under the `function_values` capability the five clients expose as a typed value.
What it leaves: a function closing over a behavior body's bindings crosses the wire as an
unsupported null, since no name reconstructs it; one read off an object is refused as an argument
to a later call, since that object lived only within the response that sent it; and native
compilation refuses a calc that binds or applies a function value with a typed error (confirmed
against `bin/sysml -compile` at this baseline). It is not an arbitrary closure over statements,
and was not meant to be.

## X7 — tensors and set-producing expressions (landed: values, RDF, the native set and the native tensor)

The representation decisions are all taken. Since #883 a `Collections::Array` is a `ValArray`
with its dimensions and row-major elements, a `NumericalVectorValue` a `ValVector`, and a
`VectorQuantityValue` a `ValVectorQuantity` with a unit per axis. **Landed** in #121: where the
Kernel Data Type Library declares a collection's `elements` unique and unordered — `Set`,
`UniqueCollection`, `Map` — the runtime holds a set value, each member once, `size` counting
members, equality ignoring the order the members were written in (confirmed against `bin/sysml`),
`contains`/`containsAll` as membership, and one canonical enumeration order when an ordered
operation consumes it; what the library declares ordered or nonunique is unchanged. A
`TensorMeasurementReference` with three or more `dimensions` builds a tensor of that rank whose
`#` takes one index per dimension, with the wrong index count, an index out of range, a non-Integer
index, a component count off the flattened size and arithmetic between two shapes each a typed
error; the shape survives `+`, `-` and the scalar multiplications. Both cross gRPC whole on `set`
and `tensor_quantity` arms under the `set_values` and `tensor_values` capabilities, decoded by the
five clients into native types that check their own invariants. The **RDF half is resolved by
design**: the mapping states a model, never an evaluation of it, for every value kind — an `Array`,
a vector, a quantity with a unit and a scalar alike are written as the expression that values the
feature, and `internal/translate/export` does not reach the runtime at all
(`tests/hygiene/layering_test.go` forbids the import) — so a set or a tensor needs no literal form
either. A `Set`-, `UniqueCollection`- or `Map`-typed feature's `elements` and a rank-3 or rank-4
`TensorMeasurementReference` export as standard `OperatorExpression`/`LiteralExpression`/
`FeatureReferenceExpression`/`InvocationExpression` trees under `sysml:type`, round trip exactly
with `sysx:sourceText` stripped, the structural predicates carry the round trip (`operator`,
`function` and `referent` each break it when removed, as do both operand routes together), the
model read back evaluates to
sets equal regardless of the order their members were written in and to tensors of the same shape
and components, and no `sysx:` term beyond what every other expression already uses appears
(`set_tensor_rdf_test.go`). **The native set landed**: a definition specializing `Collection`, `OrderedCollection`,
`UniqueCollection`, `Bag`, `Set`, `OrderedSet` or `List` that types its `elements` compiles, a
`Set`'s and a `UniqueCollection`'s `elements` as a third shape of the compiled collection value
that holds each member once in the interpreter's canonical order, with membership, size, equality
by members and the set-to-sequence conversions at bindings agreeing with the interpreter on both
backends ([native-compilation.md](native-compilation.md), *Collections*). **The native tensor landed** with
N2.1's quantities and units: a quantity compiles to its magnitude with the unit fixed where the
calc is compiled, and a vector or tensor of any rank to its row-major components, each in its own
unit, agreeing with the interpreter on values, errors and steps on both backends
([native-compilation.md](native-compilation.md), *Quantities and tensors*, which also names what
is refused: a quantity as the compiled calc's own parameter, exact Rational magnitudes, tensor
products and non-literal indexes among them — N2.1's remainder). Also still
refused, each by name: a library collection type used directly or a specialization that leaves
`elements` untyped, a set of records, and `Map`/`Array` specializations.

## X8 — static element types through collection bodies, and the two harnesses (landed)

The typing half **landed** in #112: a collection operation's static type follows what its
declaration hands through, not the element type of the collection — `xs->collect { in x : C;
x.mass }` and `xs.{ in x : C; x.mass }` are typed by the body's result, a nested collect by its
innermost body, `xs->collect f` by the named function's result, `select`/`reject`/`selectOne`
keep the elements of `xs`, `reduce` follows its reducer (or the one element a one-element
collection hands back unreduced), `forAll`/`exists` stay `Boolean`, and a body whose result
cannot be typed keeps the library's `Anything`. Value conformance, bound values, invocation and
trigger arguments and enumerated values are judged by the specialized type, so `accept when
counts.{in n : Integer; n}` is refused where it was silent and `when counts.{in n; n > 3}` is
accepted where it was refused; `xs.?{…}` types as `xs->select {…}` does, and sibling element
types share their nearest common supertype. (#903 had made the typer terminate on the Apollo 11
mass rollup without changing what it answered; this changes the answer.)

Both harness halves are **in place**, so the item is closed. The pilot differential's first.
Interpreted and compiled evaluation are held equal by one differential over the compiled
subset, and the pilot differential (`tools/referee/exec`, run as `tools/cmd/pilot-exec-diff`)
compares the two tools' answers as values rather than as spellings — `normalize.go` reads each
side into a kind and a value, holds two reals equal when they round alike and an Integer beside a
Real of the same value in a bucket of its own — and reads its adjudications from the case files:
a `by-design:` line names the clause the cases after it differ under (`cases.go`), and a
disagreement on a case so marked is reported as by design under that clause; an unmarked one
stays `disagree`. The prose is in `pilot-execution-referee.md` beside it.

The RDF half **landed** in #2967: the expression trees have a round trip of their own in
`tests/export/rdf_expression_tree_roundtrip_test.go`. `TestEveryExpressionTreeFormRoundTrips`
takes a table of 70 forms, one model each, and holds each exact with the source text and carried
by the structure alone without it; `TestExpressionTreeFormsCoverTheMapping` holds the table to
the mapping, failing when a syntax node `expressionMetaclass` types (`rdf_expr.go`), a metaclass
it answers or an operator the syntax has is written by no form, so a new tree form cannot land
without its round trip. Beside it, `TestExpressionTreesKeepTheRoundTripExact` round trips
operators, invocations, collection bodies, and bounds and guards over whole models, and
`set_tensor_rdf_test.go` the set and rank-n tensor trees of #504's contract (X7).

---

# Track Q — queries over the running model

Four query surfaces exist and are landed: the standard API `Query` over a project's elements
(`internal/frontend/grpc`, the OSLC query grammar with its diagnostics — #798, #812), the native document
query (`query def` with parameters, planned by `internal/ir/queryplan` and run by
`internal/doc/queryexec`, from the CLI, the REPL and gRPC), `Evaluate`/`-eval`/`%eval in`, and the
solver's `solve`. Two of the four answer from the runtime: `Evaluate`/`-eval`/`%eval in` since 0.8.0 —
`all T` enumerates the objects a run holds (X5) and `%eval in #1` reads an object's current values
— and the document query since #267 and #293 on `develop`, whose rows may be the objects
`%instantiate`, `-instantiate` and the service's `Instantiate` create, whose operations read what
they hold now, and whose parameters bind to a held object from the REPL, the CLI and gRPC alike.
The API `Query` reads the *model* alone; the solver decides satisfiability rather than reading
what holds, though `%solve` pins the values a matching held object has before synthesising the
rest. The document query reaches the state a session's objects are in and the trace `-trace` prints
since #359 (Q3). Nothing of the track is open.

## Q1 — say which query is which (done)

One page distinguishing the four: document queries over elements, the API `Query` over a project,
`Evaluate` over one expression in one scope, and `solve` over constraints; what each returns, what
each cannot see, and where runtime queries (Q2–Q4) sit. **Done**: the document-generation manual's
[Which query is which](../manual/query-kinds.md) is that page — one row per surface with what it
reads, what it returns, what it cannot see and its entry points, then a section apiece — and the
manual's [interfaces](../manual/interfaces.md) and [outputs](../manual/outputs.md)
chapters carry the runtime side of the document query: a parameter bound to a held object by name,
`#id` or path from the CLI, the REPL and the Python client (`ObjectRef`), `-instantiate` beside
`-render-document`, `Verdicts` rows (`DocumentVerdict` in the Python client) and the `data-object`,
`data-verdict` and `data-path` attributes the HTML carries. Each later item points at that page
rather than re-explaining the boundary.

## Q2 — a runtime population: `all T`, and predicates over instances (landed)

`all Vehicle` (every object typed by `Vehicle` in the session), and the collection operations over
it — `all Vehicle->select { in v; v.mass > 1000 [kg] }` — are the expression form of a runtime
query, and that half **landed** with X5 (#211, #238, #239) in the tag: the extent is a value,
statically `T[0..*]`, the collection operations run over it, and it is taken over the whole loaded
model. The query side **landed** in #267 (`v0.9.0`): a document query's rows may
be the objects a session holds (`queryexec.ValueObject`, a `*runtime.Instance` under the path the
session reaches it by), every operation that takes an element row takes an object row and reads
what it holds now — `OwnedElements`/`Descendants`/`Ancestors` walk the objects held and holding,
`WhereType` tests the object's types, `WhereName` its path, `WhereFeature`/`Project`/`OrderBy`/
`Column` its current values — `DocumentQueries::Objects(type = T)` is the population as a query
operation, refused outside a session, `%run-query`/`-run-query` bind a parameter to the object held
under a usage's name, to `#id` or to a path (`car.wheels[2]`), `-instantiate` is accepted beside
`-render-document` so a document reports `car.wheels[2]`'s current value and not its declared
default, and objects render by path in Markdown, HTML (`span.sysml-object`, `data-object`) and PDF.
`RelatedElements` stays over elements and refuses an object row. Its companion #263 validates an
object as a whole (A7) over the same carrier walk, and #289 puts that sweep in a query:
`DocumentQueries::Verdicts(source, kind)` answers one row per assertion about each row's object —
the held object, or the element's declared one — and the objects it holds, the assertion as the
row's element with `kind`, `carrier`, `path`, `verdict`, `condition`, `reason` and `verification`
read by `WhereFeature`, `OrderBy`, `Project` and `Column`, so "which requirements does *this* car
violate" is a `WhereFeature` over `Verdicts` in a document; verdicts render in Markdown, HTML
(`span.sysml-verdict`) and PDF and cross `RunDocumentQuery` as the `verdict` arm of
`DocumentValue`. The last piece, the gRPC binding of a held object as a query parameter,
**landed** in #293 on `develop`: `Instantiate` keeps the object it creates, in one runtime per
cached model, for as long as the model stays cached (instantiating the same usage again denotes
the new object and keeps the earlier one by id); `RunDocumentQuery` binds a parameter to such an
object through the `object` arm of `DocumentValue` — a `DocumentObject` naming it by
`instance_id`, by `path` in `%run-query`'s grammar (`car`, `Garage::car`, `#2`, `car.wheels[2]`)
or by both — and answers an object row or an object-valued cell as the same arm with the
object's id, path and usage; `RenderDocument` renders over the same population; a binding while
nothing is held or naming an unknown object is `NOT_FOUND`, a path that reaches no object, an
out-of-range index or an id its path disagrees with `INVALID_ARGUMENT`;
`OPENSYSML_GRPC_MAX_HELD_OBJECTS` bounds what one model holds and an operation that would pass it
fails whole with `RESOURCE_EXHAUSTED`; the Go client binds with `ObjectByID`/`ObjectByPath` and
the Python client with `ObjectRef`, both decoding the object cell, and the Node, Java and Rust
clients carry the regenerated stubs. Nothing of Q2 is left; the rows in `spec-compliance.md` say
so.

## Q3 — state and event queries (landed)

"Which state is `#1.lp` in?", "which objects are in `run`?", "what did `#1` accept between
`t = 1 [s]` and `t = 2.5 [s]`?" — the state executor and the trace had the answers
(`StateExecutor.ActiveStates`, the event log `-trace` prints) and no query read them. Q3 is a
runtime query vocabulary over current state and over the trace as a time-ordered relation, with the
same filter forms as Q2, so the trace stops being something one reads by eye. **Landed** in #359
(`v0.9.0`), as three operations of `DocumentQueries` beside Q2's `Objects` and
`Verdicts`. `States(source)` answers **state rows**: one per active leaf of each source object's
machine, every orthogonal region included, with the object, the `machine`, the leaf's `name`, its
dotted `statePath` under the machine, the `region` it is active in and the `enclosing` composite
states, read from `StateExecutor.ActiveLeaves` as the configuration stands now. `InState(name)` is
the inverse — the held objects whose machine is in the named state, by leaf, by enclosing state or
by dotted path — over the same population `all T` and `Objects` read (X5, Q2). `Events(source,
kind, since, before)` answers **event rows**: the trace in the order the run made it — accepts,
sends, transitions, state entry, exit and do steps, `choice` draws with their alternatives and the
one taken (region order and due order among them), unevaluable guards and state-machine
termination — each with its instant on `Context.Clock()` (A5), its object and machine, the states it
touches, its payload and the line `-trace` prints; `kind` keeps one or several kinds and
`[since, before)` is inclusive at the start,
exclusive at the end, in the clock's unit or as a duration. The representation queried is the one
the runtime records: `runtime.TraceRecorder` keeps a typed `TraceRecord` per event and the printer
writes `-trace`'s lines from those records, so the two cannot disagree and the printed trace is
unchanged. `WhereFeature`, `WhereName`, `WhereType`, `Project`, `OrderBy` and `Column` read state
and event rows as they read object and verdict rows; a model-only operation given one, an object
exhibiting no machine, a state no machine declares, a session recording no trace, a bound that is
no instant, an empty or backwards interval, and an interval reaching records a bounded trace has
dropped are each a typed error. The rows cross every surface Q2 has: `%run-query` and `-run-query`
(which runs after `-state`, `-action` and `-advance`, so it reads the run's end), the Markdown, HTML
(`span.sysml-state`, `span.sysml-event`) and PDF renderers, and `RunDocumentQuery` as the `state`
and `event` arms of `DocumentValue`, decoded by the Go and Python clients and carried by the Node,
Java and Rust stubs; `OPENSYSML_GRPC_MAX_HELD_EVENTS` bounds the trace a served population keeps.
The manual's [Which query is which](../manual/query-kinds.md) and the query cookbook teach the
forms; the rows in `spec-compliance.md` carry the status. Nothing of Q3 is left.

## Q4 — document-query parameter defaults evaluate (done)

A `query def` parameter with a default (`in limit : Natural = 10;`) was refused at execution with
`relies on a default not retained in the plan` — the plan recorded `HasDefault` and not the
expression. [PR #849](https://github.com/JPL-Devin/OpenSysML/pull/849) (**landed**) keeps the
compiled default in the immutable plan with its declaring query, evaluates it in the declaring scope
once per execution (not per row), honours inheritance and redefinition (`in redefines threshold
default "5"`), lets an explicit binding override it, refuses an unrepresentable default at planning
and a self-referencing one as a composition cycle; `ErrorDefaultUnavailable` is gone. Verified at
this baseline over `docrender/testdata/defaulted_queries.sysml` through `-run-query` and
`-render-document`. One adjacent rough edge, not a defaults defect: `-run-query "Q threshold=1"`
types the bare `1` as an integer and is refused against a `String` parameter — quote it
(`threshold="1"`).

## Q5 — Markdown and AsciiDoc prose in documents (landed, `v0.12.0`)

A document's prose was written as `Paragraph` parts with `Text` runs, one element per sentence
the renderer should see. KerML's textual representation gives the notation a place for prose in
another language, and `internal/ir/docplan/markup` now expands it: a `rep language "markdown"
/* … */` directly inside a `Document` or `Section` expands in declaration order into paragraphs
and lists, and one inside a `part : Paragraph` is that paragraph's content, the part keeping its
name as `Ref` target and anchor — emphasis, strong, code spans, links, `[label](sysml:<target>)`
references under the `Ref::target` resolution rules and `$…$` inline mathematics map onto the
runs the document IR already has (#1453). The AsciiDoc form (#1454) does the same over
Asciidoctor's structure — paragraphs, admonitions, bullet and numbered lists, tables of text
cells under a header row, `[stem]` blocks and block images — parsed by the pinned Asciidoctor.js
that `./scripts/download-doc-pdf-toolchain.sh` installs (`scripts/asciidoc/asciidoctor-json.js`),
with the planner's tests running against recorded converter answers. The output side landed
first: `-doc-form asciidoc` renders a compiled document as AsciiDoc (#1451). The two halves the
previous refresh named as open landed beside them: a prose body reads model values through
`[label](sysml:value:<target>)` and `sysml:value[<target>, label]` runs (#1476), and a whole
document body may carry headings, which open `Section`s nested by level (#1502, in place
of #1477, closed unmerged). All of it shipped in `v0.12.0`; nothing is open in the item.

---

# Track A — analysis and simulation execution

The Systems Library's analysis vocabulary loads and type-checks — `AnalysisCases`, `TradeStudies`,
`StateSpaceRepresentation`, `SampledFunctions`, `VerificationCases` — and the runtime executes
calcs, constraints, requirements, actions, state machines and, since 0.6.0, an *analysis case*
(A1, the keystone the review after `v0.4.3` found missing). Each simulation capability people
expect from "SysML v2 execution" hangs off that keystone, and `v0.7.0` shipped four of the five:
verification verdicts (A6, #117), parameter sweeps (A3, #118), the trade study (A2, #133) and the
shared clock (A5, #136). The two that were open at the tag landed on `develop` after it: A7, one
verdict for every assertion an object carries, in #263, and A4, the state-space runner A5
unblocked, in #296. Nothing in the track is open. Every item below is self-assessed (the pilot
executes none of this); the runner's two stated limitations are its own.

## A1 — an analysis case runs (landed)

**Landed** in [PR #979](https://github.com/JPL-Devin/OpenSysML/pull/979), shipped in 0.6.0. An
analysis definition or usage runs as the calculation it is: the `subject` is an `in` parameter
(bound by the usage, by the object the run is asked on, or from the enclosing case; a run with no
subject is refused naming it), the body's `action`/`perform`/nested `analysis` steps are one
`lower.Block` over the action graph they state (`then`, `first`, forks, joins, decisions, merges;
declaration order where none is stated) run by the action executor, `out` and `return` are
evaluated in the case's frame with their units, and the `objective` and every `assert constraint`
are checked afterwards by the requirement engine as satisfied / not satisfied / undecided.
`-analysis Pkg::Case`/`%analysis` beside `-calc` and `-action`, the `RunAnalysis` RPC with
Connect, Go and Python clients, and reads of an analysis usage's outputs as features
(`An::shipCost.total`, `holder.inner.total`, `attribute :>> x = a.result;`) with memoization and
invalidation are in; the follow-ups in the same release bind an objective's requirement subject by
keyword alone, read a case's result by its qualified name, report a recursive step once, keep
later objectives in position and hold an actor bound without `:>>` to the actor it inherits.

What A1 deliberately leaves, each stated where it is owned: `-calc`/`%calc`/`EvaluateCalc` still
refuse an analysis *by kind* and say to run it as one — that is the contract, not a gap; the
training corpus's `33. Analysis` fuel-economy cases and the `Analysis Examples` corpus state their
step outputs only through `assert constraint` (`solveForPower.power` has no computation to run),
so they end in the typed `no value for feature` refusal — the solver's territory, not the
executor's. Two of the things it left at 0.6.0 have since landed: a verification case body is run
and its verdict reported (A6, #117), and a `calc` named as the value of an `in calc` parameter is
a function value (X6, #122), which is what `10c-Fuel Economy Analysis.sysml` needed admitted for
its bodiless `calc cityScenario` (whether that case's steps then run to a value has not been
re-measured at this baseline); a trade study's iteration over its alternatives is A2 (#133). What
the corpora answer today: the pilot's `10d-Dynamics Analysis.sysml` runs
on a supplied subject and inputs (`accelerationProfile = [0.01, 0.01998…]`), and
`10a-Analysis.sysml` binds an untyped `part vehicle` to a `Vehicle` subject and states no mass
values, so it is refused at the binding (typed) and a copy with typed, valued parts answers
`200 [kg]`. Compiling a case (N2.1) was never part of this item.

## A2 — a trade study iterates, evaluates and selects (landed)

**Landed** in #133, on X6's function values. A `TradeStudies::TradeStudy` definition or usage run
through `-analysis`, `%analysis`, `RunAnalysis` or a sweep executes the library's own expressions
rather than a special case: the subject binds `studyAlternatives`, the case's `evaluationFunction`
binds `tradeStudyObjective.eval` as a function value, `MinimizeObjective`/`MaximizeObjective`
compute `best` with `->minimize {in x; eval(x)}`/`->maximize`, the inherited `require constraint
{ eval(selectedAlternative) == best }` is checked as the objective's condition, and
`selectedAlternative` is the first alternative `->selectOne` finds it holding for. Four general
rules carried it and are now the runtime's: a domain library's calc executes from its text as a
model's does; an inherited expression reads a feature through the running case's redefinition of
it; a requirement usage applies as a predicate with its subject as its first parameter; and a
redefinition stating no multiplicity inherits the redefined feature's. Every application of the
case's calc is reported with the run, in subject order, marked `[selected]` and `[tied]`, and
crosses gRPC as `RunAnalysisResponse.evaluations`/`SweepRow.evaluations` under the
`case_evaluations` capability, read by the Go (`Analysis.Evaluations`/`Selected()`), Python
(`AnalysisResult.evaluations`/`.selected`), Node, Java and Rust clients. What it leaves, by
design: an alternative whose evaluation fails, an `evaluationFunction` without a body and a
subject listing no alternative are typed errors that leave the objective undecided, never a
fabricated pick; and `%optimize <case>` (the z3 `(minimize …)`/`(maximize …)`
search over the *constraint* model) now refuses an objective whose `eval` is bound to the case's
own calc and points at the analysis run — a study whose alternatives are enumerated by a solver
rather than a list stays `%optimize`'s.

## A3 — parameter sweeps, Monte Carlo and result tables (landed)

**Landed** in #118. `sysml -sweep "<param>=<from>..<to>[:<step>]"` runs the `-analysis` case or
the `-calc` once per value of the range — several `-sweep` flags run their cartesian product, the
first varying slowest — and prints one row per run (the inputs bound, what it computed, the
objective's verdict, the wall time) as a text table or inside `-json`; `-samples <n> -seed <s>`
draws `n` uniform values from each range deterministically from the seed and echoes the seed with
the table; `%sweep` and `%samples` do the same in the REPL, `RunSweep` over gRPC, `Model.run_sweep`
in the Python client. A run that fails is a row carrying its error, not the end of the table, and
`OPENSYSML_MAX_SWEEP_RUNS` bounds a table. What it leaves, by design: a range between Reals with
no step, a step of zero or of the wrong sign, a parameter the target does not declare or the
arguments already bind, and a distribution asked for by name (only the uniform draw exists) are
typed refusals. Orchestration over A1 with no new semantics, as planned; a document query over the
table is Track Q's. #344 (`v0.9.0`) adds what the item left out: a model states
its own odds through two non-normative libraries (`Stochastic::Probability` weighting the
successions out of a decision, validated at lowering; `RandomFunctions` for `uniform`,
`uniformInteger`, `triangular` and `normal`), on a random stream of its own apart from the
token-shuffle stream, every draw recorded in the witness so `%replay` reproduces a run, and
`%runs` / `-runs <n> -seed <s>` run an action `n` times on the sweep machinery and report each
observable's min, mean, max, percentiles and histogram. The scheduling choice points stay
unweighted and `explore` still enumerates weighted branches as a set.

## A4 — continuous time: a state-space runner (landed)

`StateSpaceRepresentation` declares the protocol (a state vector, its derivative, an output) and
at the tag nothing integrates it: no time-stepping runner, no integrator (the RK4 lunar-descent
conformance case is a calc that hand-rolls its stages), no zero-crossing detection to hand an
event to a state machine. **Landed** in #296 (`v0.9.0`), on A5's clock. An action
specializing `ContinuousStateSpaceDynamics` or `DiscreteStateSpaceDynamics` runs as a fixed-step
state-space simulation: the bundled `StateSpaceIntegration` library adds `FixedStepDynamics`
(`timeStep`, an optional `stopTime`, the `time` the run writes), the integrators `Euler` and `RK4`
that a model binds to `getNextState`'s `integrate` (RK4 when it binds none — the integrator is
the model's choice, not a run option) and the `ZeroCrossing` event; discrete dynamics step by
`getDifference`. Each step advances the shared clock, so a state machine exhibited beside the
dynamics sees the same time, its `accept after`/`at` triggers fire in step order, and a step and
a trigger due together are a `due order` choice point the scheduling policy decides. An `event
occurrence` typed by `ZeroCrossing` posts an event of its type when its `guard` changes sign at a
step, which a machine's `accept` takes, and ends the dynamics when `terminal`. The trace records
`state: <action> t=<instant> x=<state> y=<output>` per step and the run reports `stateSpace`,
`output` and `time` as the action's outputs. What the runner refuses, typed and naming the action
and the member at fault: a state, input, derivative or output that is not a vector, a protocol
calc left abstract, an integrator the runtime does not provide, a step absent, zero or negative,
a state a step leaves non-finite. Its stated limitations: a crossing was located to the step
boundary and not bisected within the step (since closed: crossings are bracketed and bisected
inside the step). Since then an event occurrence typed by `ZeroCrossingEventDef` itself occurs where
the derivative crosses zero, and a `flow` between the output and input of two dynamics that
objects perform is carried; one between two dynamics that are steps of one action body is not. The OMG example `State Space Representation Examples/EVSample1.sysml` runs through the
runner once a model of its shape also states a `timeStep`, the library itself stating none. L7's
census reads `StateSpaceRepresentation` at 6 of 17 with the runner in, the rest the abstract
protocol probed directly. The lunar-descent case stands as it was.

## A5 — one clock for actions and states (landed)

**Landed** in #136. Simulation time is a property of the runtime context, no longer of one state
machine's executor: every state machine and action a context runs reads the same clock
(`Context.Clock()`, in `SI::s`), so two machines materialized in one context share time and a
nested performance runs on the enclosing clock. An action body waits on it — `accept after
<duration>` parks the token until the clock has moved that far, `accept at <instant>` until it
reads the instant — where before the ordinary action path refused a time trigger (`a
time-triggered accept with no clock`; that robustness case is replaced by `action_accept_time_waits`
and `clock_advance`). `Context.Advance(duration)` runs every state event, action token,
change-condition poll and do round due up to the new instant, instant by instant, within the
budgets; `-advance` no longer needs `-state` and runs the invocation's `-action` and `-state`
behaviors together on one clock; `%advance` moves the session runtime's clock, so an `%action`
and a `%state` debugger both move. Which executor runs first when several are due at one instant
is a choice point, `due order`, drawn by the scheduling policy (S3) — the executor started last
first under `reverse`, the first started under `declared`, a draw under `seed:<n>` — so it is
enumerated by `explore` (S4) and one executor alone due is no choice and is not reported, leaving
every single-behavior result and trace unchanged. `ExecuteActionResponse` and
`ExecuteStateResponse` report `final_time` under the `final_time` capability. What it leaves:
A4's runner is not yet on the clock, since it does not exist; Q3's queries over the trace it
changed landed in #359.

## A6 — verification cases give verdicts from their bodies (landed)

**Landed** in #117. `sysml -analysis`, `%analysis` and the `RunAnalysis` RPC accept a
`verification def` or `verification` usage and run it as they run an analysis case — the same
lowering, subject and input binding, and step execution — and report the `VerdictKind` the body
produced: `pass` or `fail` as the library's own `VerificationCases::PassIf` computes it, a
`VerdictKind` literal the body binds as it stands, `inconclusive` for a body that produced no
verdict, `error` with the message for a body whose run failed. The body verdict is reported
*beside* requirement satisfaction, not instead of it: `-requirement`, `-satisfy`, `%requirement`,
`%satisfy` and the `VerifyRequirement`/`VerifySatisfaction` RPCs add one line per verification
case verifying the requirement, and what the requirement engine decided and the exit status are
unchanged. Over gRPC the verdicts are `verification_verdicts` fields under the
`verification_verdicts` capability, each carrying the `requirement_id` it was reported for;
`-json` reports them under `verifications`; the Go and Python clients expose them as
`Verifications`/`verifications`. What it leaves, by design: a case performed as a step of another
is reported on its own, marked as a subcase, since the library states no roll-up.

## A7 — an object validates as a whole: every assertion it carries, in one verdict (landed)

**Landed** in #263 (`v0.9.0`), as written below. `runtime.Context.ValidateObject`
walks an object's part tree — the composite features `Instantiate` materialized, collections
included, one-based paths such as `wheels[2]` — and reports one `ObjectVerdict` per (assertion,
carrier): the asserted constraints and invariants the carrier's type declares or inherits, the
requirement usages it carries and the `satisfy` assertions whose subject it is, each `holds`,
`violated` or `undecided` with the reason, then one verdict about the object itself, `valid` only
when every line holds *and* the walk was complete — a tree cut at the depth bound, a value that
could not be read, or an object no assertion is about leaves it not shown valid. Surfaces:
`-validate=<object>` (bare `-validate` keeps its meaning), `%validate <object>`, the
`ValidateInstance` RPC under the `verification` capability with `Verdict.instance_path` and a
`summary` verdict of kind `object`, and `ValidateInstance`/`validate_instance` in the Go and Python
clients. The evidence is the `instance_validate_*` conformance fixtures: three depths and a
collection part, a violated nested assertion, a same-type pair disambiguated by carrier, a
`satisfy` whose subject is a nested part, an undecidable condition, a shared object, an optional
recursion and a bounded walk. The rows in `spec-compliance.md` say so. The text below is the
design as it stood before the work began.

An object is checked today one assertion at a time. `-instantiate car -constraint C`,
`%constraint C`, `%requirement R`, `%satisfy` and the `VerifyConstraint`/`VerifyRequirement`/
`VerifySatisfaction` RPCs each name the element to judge, and the runtime finds the object that
carries it (`Context.conditionSubject`, `carriersUnder`): the constraint's or requirement's
conditions are then read from that object's feature values — `car`'s 1800 kg, not `Vehicle`'s
default — and structural conformance (multiplicity, type, uniqueness, binding conflicts) is
refused at materialization and on every write (`checkAdmits`, `write_conformance.go`). What no
surface offers is the question a modeler asks first: *is this object valid?* — every `assert
constraint` declared on the object's type or on any part nested under it, every requirement usage
it or its parts carry, and every `satisfy` assertion whose subject lies in the tree, judged on the
object that carries each and reported together. `-validate` is not that: it reports only that the
model analysed cleanly and that the objects `-instantiate` asked for could be built, and the CLI
reference says so. Reaching the whole set today means knowing every assertion's name, one command
each, and `%constraint C` refuses when two nested parts both carry `C` ("check it on one of
them"), so a `part wheels : Wheel[4]` with an asserted constraint cannot be judged on all four in
one step at all.

The semantics are already the runtime's. An `assert constraint` is KerML's `Invariant`
(`AssertConstraintUsage`, SysML v2 §8.3.19.2; `Invariant::isNegated`, §8.3.21.10): a Boolean
expression that must be true of every instance of its featuring type, negated by `assert not`,
which is exactly what `CheckConstraintOn` evaluates for one carrier; requirements and `satisfy`
assertions have `CheckRequirementOn` and `CheckSatisfactionOn` likewise. A7 is the sweep over
them: walk the object's part tree (the composite features `Instantiate` materialized, collections
included), collect on each object the invariants and requirement usages its type declares or
inherits and the `satisfy` assertions whose subject it is, evaluate each on that object, and
report one verdict per (assertion, carrier) — `holds`, `violated` with the condition, or
`undecided` with the reason, each with the object's path (`car.wheels[2]`) — beside one overall
verdict, `valid` only when every line holds. Surfaces: `-validate <object>` (the flag already
exists; given an object reference it does this and keeps its present meaning bare),
`%validate <object>`, a `ValidateInstance` RPC under its own capability, `-json` under
`validation`, and the
Go and Python clients. Unasserted constraints (`constraint c { … }` with no `assert`) are declared,
not asserted, and are left out — they are what `%constraint` is for — and the verification-case
verdicts A6 reports beside a requirement are reported beside it here too. The pilot cannot referee
any of this, so the evidence is the conformance fixtures: one object with asserted constraints at
three depths and a collection part, a violated nested assertion, an ambiguous-by-name pair that
this sweep disambiguates by carrier, and a `satisfy` whose subject is a nested part. Depends on
nothing open; the population `all T` from X5 lets the same sweep run over every object of a
type rather than one tree, and it should share Q2's carrier walk rather than add one — which is
what #263 did, and #267 (Q2's query side) shares the walk.

## A8 — FMI: an FMU as a calc, and a reference runner (landed, #663)

`-convert` accepts `fmu` as an input format (#663, `v0.9.1`): the archive's `modelDescription.xml`
(FMI 1.0, 2.0 or 3.0) is read and the FMU becomes a `calc def` whose parameters carry the model's
variables, experiment times and outputs, annotated `ToolExecution` with `toolName = "fmi"`;
evaluating it runs the FMU through the `tool:fmi` engine and an external runner — a
one-request/one-reply JSON subprocess the site grants with `OPENSYSML_FMI_RUNNER`.
`internal/translate/fmi` is the reader, [fmi.md](../reference/fmi.md) the reference, and `pip
install opensysml[fmi]` installs the reference runner `opensysml-fmi-runner` over FMPy, for
co-simulation and model-exchange FMUs alike. The gate is the Modelica Reference-FMUs:
`./scripts/download-reference-fmus.sh` fetches them at their pin and `tests/fmi`
(`TestReferenceFMUs`) runs each through the conversion and the runner; CI sets
`OPENSYSML_REQUIRE_REFERENCE_FMUS=1`, so an absent corpus fails there rather than skips. The
Python-only runner is one of the per-client conveniences the parity paragraph above judges per
client rather than ports by default.

---

# Track V — validation against the constraints the specifications state

The denominator is the pilot's 217 named `validate*` constraints, read from the pinned jar by the
census [validation-constraints.md](validation-constraints.md) (#822) and re-audited row by row
against the code and the corpus (#900, whose gate now also checks that the function each row cites
exists and that each cited case belongs to its row). With #900 the census read **148 of 217
reported — 137 faithful, 11 approximate — 6 not implemented, 0 deliberate, 0 known failure and 63
unknown**, against 143 / 133 / 10 / 68 at the tag; the adjudication of the unknown KerML rows then
moved it to 156 reported, and at `v0.9.1` the census reads **164 of 217 reported — 158 faithful,
6 approximate, 0 not implemented, 1 deliberate, 0 known failure and 52 unknown**, with the last
not-implemented row, `validateFeatureMultiplicityDomain`, now landed and each remaining unknown row
citing why the pilot never reports it.
The oracle at the other end agrees: of 310
self-authored invalid models, the pinned pilot and we both reject 301 (4 of them only in strict
mode, by design), the pilot alone rejects 0 strictly, and of the 9 only we reject eight are control-node
succession rules the pinned pilot leaves unimplemented and one is a non-Boolean guard on an action
body's succession that the pilot's check leaves silent once the library types the guard
([pilot-rejection.md](pilot-rejection.md)). Everything the previous baselines listed as open here
has landed:

- **The census and its gate** (#822, #900); **negative cases**, one minimal pilot-refereed invalid
  model per SysML constraint name the corpus owns or a stated reason none can exist (#831), and
  the KerML rejection cases (#817).
- **The rules the sample found missing**: overriding a bound (`=`) feature value (#826, which also
  carries the `=`/`default =` distinction through the AST); control-node succession counts and
  placement (#832); trigger arguments — `after` a duration, `at` an instant, `when` a Boolean —
  in validation and in the state executor (#833, #871); `send` payload, `via` and `to` typing and
  constructor arguments (#838, #875); `enum def F :> E` — an enumeration definition is a
  variation (#811) and an enumerated value is typed only by its enumeration (#907, with the cast
  and body-expression positions in #909).
- **Rows the census audit itself moved**: cross-subsetting (#872), duplicate parameter bindings
  (#875), owning-body membership (#874), initial values and `constant` on variable features (#873),
  metadata typing and `annotatedElement` conformance (#881, #901, #905, #906), association arity
  and the type of a multiplicity bound (#882), requirement-member prefix metadata and short names
  (#868, #880), a chained generalization under the cycle guard (#902).
- **Adjudicated as not a defect**: the inherited-name warning beside a typing error stays (#837);
  the pilot reports both.

**The census's own tail is closed by record, and no work follows it**: the 46 rows marked
*unknown* (49 at the previous refresh, 47 at `v0.13.0`; the denominator is now the 219 constraints
the 2026-10 pin names) stay *unknown*. A row is unknown when no textual model was found that
makes the pilot report the constraint — most are structural constraints on the abstract syntax
that the notation cannot violate, or ones whose violation is a syntax error in both tools before
either validator runs — so working a row down adds evidence and no check a modeller can meet. No
row is marked *not implemented*. #748 (landed 2026-10-01, shipped in `v0.9.2`) makes an implicit
subsetting's conformance a checked rule. The 5 *approximate* rows (a check under our own wording
that covers the pilot's constraint without matching it) are honest as they stand and become
faithful one at a time as their wording is aligned.

**The second denominator is closed too**:
[validation-constraints.md](validation-constraints.md) counts the 449 constraints the pinned
documents state that no pilot validator names — 443 implemented, 6 deliberate and **none not
implemented** (42 at the `v0.13.0` refresh, 9 `check*` and 33 `derive*`, after #2965 corrected
the manifest from the 136 it had recorded). The 9 `check*` constraints, implied specializations
and bindings, are now given by the side tables, and the 33 `derive*` ones are served by the
metamodel evaluator, each probed over a model under `tools/census/validation/testdata/formal/`;
the last two were `deriveAllocationDefinitionAllocation` and
`deriveRenderingDefinitionRendering`. The 6 *deliberate* rows each state their reason and stay
as recorded. Of the 443, 228 are *faithful* and 215 *approximate*: an approximate `derive*` row
is served but was not compared with the document's OCL or the pinned pilot, and moves to
faithful when that comparison is recorded. Nothing in this track is open; a constraint a later
pin of the documents adds enters the manifest as a row and is worked there.

---

# Track I — language integrations

`sysml-grpc` speaks gRPC, Connect and Connect-JSON over one port, with optional TLS, exact-origin
CORS, a health port and stdio; there are clients in Go (the public API), Python (`opensysml` on
PyPI), Node (`@openmbee/opensysml` on npm), Java (`org.openmbee:opensysml`), Rust (`opensysml` on
crates.io), .NET (`OpenMBEE.OpenSysML`, on `develop`; on NuGet from the next tag), Julia and
MATLAB/Octave, each with a worked tour. Plain HTTP/1.1 + JSON reaches every
method (`ParseSources` takes `documents`, not `sources`; `Evaluate` on `2 * 1500` answers
`{"result":{"realValue":3000}}`), which is how the Julia and MATLAB packages integrate with no
generated code, and how R and C can. What is missing is the R package and the C client.

**Client parity (landed, `v0.12.0`).** The Python client grew past the others in `v0.9.0` and
`v0.9.1` — the model-edit operations, the verification and coverage calls, the conversion and
identity options — and each other client was brought to the same service surface: Java's
in #762 (`v0.10.0`), Node's (#1753), Rust's (#1756, #1768), Julia's (#1758) and MATLAB's
(#1757, #1772) in `v0.12.0`, with symbol members, element properties, instance paths and exploration
coverage following in `v0.13.0` (#2041, #2073, #2087). The statement of how much each client
carries is [client-parity.md](../reference/client-parity.md) (#1759): RPC wrapper gaps,
and one row per capability the service announces against the eight clients, held to the
clients' capability modules in both directions by `TestClientCapabilityChecklist` in
`tests/hygiene`, so a gap is a stated cell rather than a silent one. On `develop` the table
states 53 *not bound* cells across 18 capabilities (`query_result_view` in five clients, `symbol_members` in Julia and
MATLAB, `engines_external` in all but Rust and .NET, among them) and one open gap, an in-process
engine without a service, which only Node's `connectWasm` has. The Python-only conveniences
built on the Go client (typed class generation, the FMI runner, the release-digest check) are
judged per client rather than ported by default, and the Go API is the parity's reference rather
than a target, since the Python service calls are built on it.

## I1 — the wire contract, written down (landed, #848)

There was no page a hand-written client can be built from: which field names (proto3
lowerCamelCase), which `Value` arm is which (`intValue` as a JSON *string* for 64-bit,
`realValue`, `boolValue`, `stringValue`, quantity with unit, enumeration by identity not display
name, instance references, `Complex`), how *unset* differs from *absent* and from *no result*, how a
diagnostic and a Connect error arrive, the model-hash lifetime, and how a behavior call and a query
are made. [wire-contract.md](../reference/wire-contract.md) is that page (#848, **landed**): every
example captured from the running service, every `Value` arm (eleven when it was written; the
`infinity` (#113), `function` (#122), `set` and `tensorQuantity` (#121) arms added since `v0.6.0`
are on the page), the Connect code table, the
`Instantiate`/`ExecuteState`/`Verify*`/`Query` answer shapes, and R, Julia, MATLAB and C
illustrations marked untested, linked from the transports, clients and API pages. Everything else
in the track reads from it.

## I2 — shared conformance fixtures for handwritten clients (landed)

One directory of request/response pairs — every `Value` arm, a diagnostic, a Connect error, a
behavior call, a document query — that the existing clients and any new one replay, so "the
client decodes the contract" is a test and not a claim. **Landed:** `conformance/` is that
directory (23 scenario files over its `fixtures/`), and the Go API (`make conformance-pkg`), Node,
Java, Rust, Julia, MATLAB and .NET runners replay it and write the shared report format, each in CI.
The Python client is the one that does not replay it; its tests are its own, and they stay its
own: bringing it under the same runner would move no capability of the client, so that remainder
is withdrawn and the item is closed. An R package starts from the fixtures.

## I3 — thin R, Julia and MATLAB packages (Julia and MATLAB landed, #591; R open)

Each is a few hundred lines over the language's HTTP+JSON: connect, parse, evaluate, query, run a
behavior, decode `Value` by the I1 rules (64-bit integers, quantities, enumerations, unset), and
surface diagnostics as the language's errors. Each ships with the I2 fixtures as its tests and a
page on starting `sysml-grpc` (binary provisioning from the release, the flags, TLS, the health
check).

The Julia and MATLAB packages are **landed** (#591, in `v0.9.1`): `client/julia/OpenSysML`
(JSON over HTTP.jl + JSON.jl, Julia >= 1.10) and `client/matlab` (`+opensysml`, MATLAB R2019b+ and
GNU Octave 7+, the Octave path over curl since an Octave built without Java (the snap and the
CI build) cannot spawn a private child). Both drive every conformance
scenario through the public `call`/`callRaw` and write the shared report
format; `make conformance-julia` and `make conformance-matlab` run them, and CI has
a `julia-client` and a `matlab-client` job. Julia is not in the General registry; MATLAB is
distributed as source files. Any future registry or File Exchange publication is account-gated
and goes with R2. The R package is **not started**.

## I4 — a C client, and the C ABI

C is two different things. A **C client** is I3 for C — an HTTP+JSON client over `libcurl` and a
JSON library, and the natural base for anything that embeds by FFI. A **C ABI** is in-process:
calling a compiled calc (N2.4) or, later, an embedded state machine (M4) through a stable header
with no service. The client depends only on I1/I2; the ABI depends on N2.4's design and is the same
artifact as M4's host interface, so design it once and let the three consumers (host tools, the C
client's optional in-process mode, the embedded target) restrict it. The client comes first.

## I5 — the conformance suite as a kernel contract (withdrawn)

`conformance/` is written as the contract between `sysml-grpc` and its clients, and that is the
only direction its runner exercises: `tools/cmd/conformance` builds `./cmd/sysml-grpc` (or takes
`-binary`), starts the process itself and drives it over the three protocols. Nothing runs it
against a service that is *not* this repository's Go binary, so a second implementation of
`sysml.proto` — a kernel in another language behind the same clients — has no way to state how
conformant it is. Two changes make the suite that statement. First, an `-address` mode that
speaks to a service already listening rather than spawning one, reporting the capabilities it
advertised and skipping by `requires_capabilities` exactly as the client runs do (`-allow-skips`
already decides whether a skip is a pass) — not started: the MATLAB runner's own `--address`
mode is the client side of the same idea. Second, a wider corpus: the twenty-three scenario files
cover one or two calls per RPC, which is enough to prove a client decodes the answer and far too
little to prove a kernel computes it. The execution conformance cases under
`internal/exec/runtime/testdata/conformance/` — a model, a call, an expected result — are the same
shape as a scenario and are the deepest semantic oracle the repository has; generating scenarios
from them (the `.expected.json` becomes the `response`) turns the wire suite into a kernel suite
without writing a second corpus, and any implementation's report then reads as a fraction of the
same cases the interpreter passes. Depends on I1 and I2; the generator is a session, and it is
refereed by running the generated scenarios against `sysml-grpc` itself, which must pass them all.

**Withdrawn; nothing was started.** Both changes serve a second implementation of `sysml.proto`,
and there is none: every client speaks to this repository's `sysml-grpc`, which the runner
already spawns and drives. The item is kept as the statement of what such a kernel would need,
to be reopened when one exists.

## I6 — `sysml-mcp`, a Model Context Protocol server for coding agents (landed, #1097)

`cmd/sysml-mcp` (#1097, `v0.11.0`) gives an MCP host — OpenCode, Claude Code, Cursor, Codex,
VS Code, Gemini, Devin — OpenSysML as tools over the project directory it is started in. The
tool groups are the language server's workspace over the documents under the root (#1100), the
one-shot service as one tool per RPC with the RPC's contract — `parse`, `symbol`, `evaluate`,
`instantiate`, `execute_action`, `execute_state`, `evaluate_calc`, `verify_constraint` and the
rest (#1098) — a persistent REPL session as typed tools with structured results, confined to the
workspace root on every path (#1099, #1260, #1295), and the documentation catalog
(#1103, #1263). One catalog names every tool, its group, the `sysml-grpc` RPC and `sysml` flag it stands
for, and the `tool_catalog` tool answers it (#1140); the conformance suite drives the server as
it drives the clients (#1269). It ships as a release binary for the five platforms, as the npm
package `@openmbee/sysml-mcp` with its platform packages (#1273) and in the MCP registry
(#1274); `-print-config <host>` writes the host's configuration block (`CHANGELOG.md`
**0.11.0**). `-http ADDR` serves the Streamable HTTP transport for remote agents or several
agents over one workspace (#1275), refused on a non-loopback address unless a bearer token is
configured (`-token-file`, `-token`, `OPENSYSML_MCP_TOKEN`; #1373). Since `v0.12.0` the npm
runner is also published as `@openmbee/opensysml-mcp` (#1450); since `v0.13.0` the HTTP transport
authorizes every tool call by scope, takes minted API keys and an OpenID provider's access tokens
(#2107) and keeps a workspace per principal (#2461). Nothing is open in the item; the LLM benchmark (T5) measures what the
tools buy an agent.

## I7 — a Jupyter kernel (landed, #978)

`cmd/sysml-jupyter-kernel` (#978, `v0.10.0`) is the REPL as a Jupyter kernel: `pip install
jupyter-opensysml-kernel` installs the kernel spec and provisions the kernel binary from the release
as the Python client provisions `sysml-grpc`, and from `v0.10.0` a release pins both digests
(`CHANGELOG.md` **0.10.1**). The pip package carries `jupyterlab-opensysml`, a prebuilt JupyterLab 4
/ Notebook 7 extension for SysML syntax highlighting (#1003); `%load` reads a notebook's code cells
in order (`CHANGELOG.md` **0.10.0**); the kernel and the REPL read and write a SysML v2 API
repository with the OMG pilot kernel's four commands (`%repo`, `%projects`, `%load
--id|--name|--branch`, `%publish`; `CHANGELOG.md` **0.10.0**); the Windows build carries its version
resource (#988); and the nightly publishes the JupyterLab wheel (#1016). The kernel's wheels for the
five platforms and its source distribution are on every tag since (R6). Nothing is open in the item.

## I8 — the WebAssembly builds: `sysml-engine`, `sysml-core`, `sysml-syntax`, `sysml-wasm` (landed, #772)

Four commands under `cmd/` build for `js/wasm` and `wasip1`: `sysml-engine` (#772, `v0.10.0`)
is the evaluation and execution JSON-RPC surface, rendering a view over it too (#888);
`sysml-core` and `sysml-syntax` (#787) are the parsing, symbol and
validation surfaces, and `sysml-wasm` (#870) combines them in one module with one
standard-library snapshot, routing parsing and symbol facts to the core and evaluation to the
engine. The Node client defaults to a worker thread over the module and the browser entry
`@openmbee/opensysml/browser` connects to it inline or in a worker, with no service (#872,
`v0.10.0`); the modules are release assets (#875) and the npm package carries them (#1189,
`v0.11.0`), and the documentation homepage's stack diagram is drawn, instantiated and run
through `connectWasm` over `sysml-wasm.wasm.gz` built from the tree (#1230). The gate is
`tests/wasm`: both targets compile and vet the whole tree (`OPENSYSML_REQUIRE_WASM=1`), the
gzipped sizes are bounded against gross growth (#970, #975; `sysml-core`'s budget #1278 and
`sysml-syntax`'s #1283) over the build embedding the library snapshot, which the gate
generates for its own run rather than inheriting from the tree (#2058), the `-tags sysml_re` build drops the optional features for the
production module (`CHANGELOG.md` **0.10.0**), and the gate's own timeout fits a slow runner
(#1334). `v0.10.1` was cut for the budget alone (#1185). What remains is in *Scaling to very
large models* under *Proposed*: the module's size against a browser's patience.

---

## I9 — a .NET client (landed on `develop`, #2728; NuGet from the next tag, #2852)

`client/dotnet` is an asynchronous C# client for .NET 10, `OpenMBEE.OpenSysML`, published to
NuGet by the core `v*` tag with its metamodel, its generator as a .NET tool and the release's
`sysml-grpc` in per-platform packages the client starts after checking their digest. The typed
API wraps every RPC except `GetInstance`, which requires `Connection.CallAsync`. The conformance
run drives the typed API and fails on a scenario it skips unless
`client/dotnet/test/testdata/expected-skips.json` lists it. It speaks gRPC by
default and Connect with protobuf or JSON bodies on request, starts private services that end with
their process under the shared cache's cross-client lock, downloads releases its checkout pins
(without verifying the manifest's Sigstore signature, so an unpinned release is refused), and runs
the conformance suite through its public API on all three protocols and with capabilities withheld,
compared scenario by scenario with the reference runner (`make conformance-dotnet`,
`make conformance-dotnet-check`). The [.NET client guide](../clients/dotnet.md) is the runnable
sample the client's tests execute. Its checkout's generator (`OpenMBEE.OpenSysML.Generate`, `make
dotnet-generate`) writes typed C# interfaces and classes over a model's definitions, refusing what
it cannot type soundly. The standalone `OpenMBEE.OpenSysML.Metamodel` assembly holds the metamodel
as C# types generated from the metamodel table (`make dotnet-metamodel`), and reads exported JSON
into them without a service, as the Python client's reader does (`MetamodelGraph.ReadJson`). Out of scope, and
stated as such: Native AOT and trimming, browser hosts and synchronous mirrors.

# Track B — bindings from modeled elements to external data and services

Every value the runtime produces comes from the model text and the bundled library. A calc
evaluates from its own body; a bodiless library function reaches a Go implementation only through
`builtinFor` (`internal/exec/runtime/builtins.go`), which requires the symbol to be
*library-declared* (`libraryDeclared` in `library_functions.go` asks the index) and then looks the
qualified name up in a table compiled into the binary. A feature without a value expression is
unset, and stays unset. An `accept` fires only for events the model itself sends, or that a host
injects by hand through `StateExecutor.sendSignal`, the REPL's `%state` commands or the
`ExecuteState` request's event list. The arguments to `Evaluate`, `EvaluateCalc`, `ExecuteAction`
and `RunAnalysis` are the entire surface through which anything outside the model reaches inside
it, and none of it survives the call. There is, in short, no way for a model to say *this function
is computed elsewhere*, *this value is read from there*, or *these events arrive from that*, and
no way for a host — the Go API, a service client, a REPL session — to supply the elsewhere.

That is the gap between an execution engine and a digital-twin substrate. The identity metadata
(`ElementId`, `ProjectRef`) says *where an element lives*; the Flexo interop says where a *graph*
is stored; neither says where a value comes from or who computes a function. The track adds that:
a notation for declaring an element externally bound, a provider contract the runtime consults at
the points it already dispatches, and the same contract over the service boundary so a client in
any language can be the provider. It deliberately does not add a scripting language, a plugin
loader or a foreign-function interface to the interpreter: the model names the binding, the host
supplies it, and the seam is the one the runtime already has.

## B1 — the binding vocabulary in the notation

A `Bindings` package under `OpenSysML Libraries/` — the extension libraries now maintained upstream at [Open-MBEE/OpenSysML-Extensions-Library](https://github.com/Open-MBEE/OpenSysML-Extensions-Library) and vendored here pinned — beside `IdentityMetadata`, as standard
user-defined metadata so every conforming tool reads a bound model as an annotated one: an
`@External` on a calc or function definition whose body is absent (the host computes it), an
`@ExternalValue` on an attribute or item usage with no value expression (the host supplies it,
once or on every read), and an `@ExternalEvent` on an event or signal definition (the host posts
it). Each carries a `binding : String` the host resolves and nothing else — the notation says
*that* and *which*, never *how*. A constraint-tier pass checks the annotated element is bindable:
the function has no body, the feature has no value, every parameter and result type has a
`Value` arm on the wire (I1), and an `@External` function is not also implemented by the library
table. The RDF mapping carries the metadata as it carries `ElementId` today, so a bound model
round-trips. Not started; the design record states the metadata, the pass and the refusals
before any of it is written.

## B2 — the provider contract in the runtime and the Go API

One interface, consulted at the three points the runtime already dispatches. Before `builtinFor`,
a function marked `@External` resolves to the host's `Call(binding, args)`; when a feature marked
`@ExternalValue` is first read (its `Materialized` flag is the existing seam), the host's
`Read(binding)` supplies it; a state executor whose machine accepts an `@ExternalEvent` drains the
host's `Events(binding)` into its `EventQueue` under the clock it already runs on. The bundled
builtin table becomes the first provider of that interface rather than a parallel path, so there
is one dispatch and not two that drift. A bound element with no provider is a typed refusal
naming the element and its binding, never an unset value; a provider's error is the calc's error,
with the binding in the message; every host call is a traced step, and the trace records the
value returned so a golden replays without the provider. On the Go API, `opensysml.WithProvider`
on the model handle, and a `Provider` interface a Go host implements in a page of code. Depends on
B1. Two sessions, refereed by conformance fixtures whose expected results only a fixture provider
can produce.

## B3 — providers over the service boundary

A Python, Node, Java or Rust process must be able to be the provider, not only the caller, or the
Go API is the only host that can bind anything. The direct shape is a bidirectional stream the
client opens (`BindProvider`), on which the service sends `Call`/`Read` requests and the client
answers; [service-transports.md](../reference/service-transports.md) records that bidirectional
streaming needs HTTP/2 end to end and, in a browser, TLS, which is acceptable for a provider and
not for a page. The alternative — the service dialling a Connect endpoint the client hosts — has
no such constraint and no such streaming, at the cost of the client running a listener. Decide by
prototyping both against the Python client; either way the request and answer messages are
defined once in `sysml.proto`, the capability is `bindings`, `GetServerInfo` advertises it, and a
service without it refuses `BindProvider` as `UNIMPLEMENTED` like every other capability. The
conformance suite gains scenarios with a fixture provider the runner hosts, and the I2 fixtures
gain the provider messages. Depends on B2 and I1; a session for the transport decision and a
session for the clients.

## B4 — data sources without code

B2 and B3 make a program the provider. Most values a twin reads are in a table, a file or a
service with a URL, and asking for a program to read them is asking for the same fifty lines in
every host. A small set of built-in providers, selected by the `binding` string's scheme — a CSV
or JSON file keyed by element, an HTTP endpoint returning JSON decoded by the I1 rules, and a
Flexo project's element values now that D9.2 reads one — configured on the `sysml` and `sysml-grpc`
command lines and refused by name when the scheme is unknown. This is the item that makes a model
with `@ExternalValue` runnable from the REPL against a spreadsheet with no host program at all.
Depends on B2; each provider is small and independent, and the Flexo provider is no longer gated
by D9.2, which is landed.

## B5 — bindings as a query, and in the REPL

`Query` answers *what is bound* — every annotated element, its binding string, whether a
provider currently satisfies it and, from the trace, what it last returned — so a document or a
client can report a twin's wiring rather than infer it. The REPL shows the same through a
`%bindings` command and marks an unbound external element in `%instantiate` output instead of
showing it unset. Small; after B2, and it belongs with Q1's page that says which query is which.

---

# Track W — diagram output formats

A view's rendering is a `view.Rendering` — typed nodes (`part def`, `state`, `fork`,
`decision`, a lifeline), edges with labels, notices for what was not represented — and a
**form** is only a writer over it: `text`, `markdown`, `mermaid` and, since W1, W2 and W4 landed,
`dot`, `plantuml` and `d2`, chosen by `-render-form`, `%render <name> <form>`, the `opensysml/render` request the VS Code
panel makes, and the document renderer, which embeds the Mermaid form in HTML and rasterizes it
through `mmdc` for PDF. The tree, interconnection, state, action, case, mixed and sequence kinds all render — the
state rendering from the lowered `StateGraph` (regions, entry transitions, triggers, guards,
effects), the action rendering from the `ActionGraph`, the sequence rendering as lifelines and
ordered messages — so what is missing is not a diagram kind but the **formats** a rendering can
be written in, and the fidelity the one machine form allows.

Mermaid was chosen because it draws where the models are read, with no installation. The cost
is what its grammars cannot say: a `flowchart` has no fork or join bar, no swimlane, no pin, and
names a decision only by the diamond shape the writer does not yet ask for; `stateDiagram-v2` has
no history pseudostate, no entry/exit/do compartments and no orthogonal-region separator beyond
`--`; `sequenceDiagram` has no found or lost message and no timing. Every one of those is a
notice in the rendering today rather than a drawing. Graphviz DOT and PlantUML both draw them,
both lay out large graphs Mermaid cannot, and both are what the documentation and publishing
pipelines this project is meant to feed already consume.

## W1 — a `dot` form (landed)

**Landed** — see [view rendering forms](view-rendering-forms.md). A DOT writer over `Rendering`
(`internal/ir/view/dot.go`): a rendering is a `digraph`, a node with children a `subgraph
"cluster_*"` (a tree keeps containment as edges, as its Mermaid form does), direction maps onto
`rankdir`, the `EdgeKind` styles parallel the Mermaid arrows, and a state rendering draws its
states as rounded boxes with `point`/`circle`/`doublecircle` pseudo-states. Every identifier and
label is quoted through one helper; a `// layout:` header names the engine the file is written
for. The DiagramLayout geometry the rendering carries is written as Graphviz reads it — a
positioned node pinned with `pos="x,y!"` at its centre and sized in inches, a route as a `pos`
spline, the canvas as the graph's `size`, y flipped from the library's y-down pixels — and the
header then names `neato` (`neato -n` when every node is placed, `-n2` when every edge is
routed too). The goldens beside every
`*.mermaid.golden` are checked by an in-test DOT syntax walker rather than by running `dot
-Tsvg`, so no Graphviz installation is involved anywhere.

Still open from the original sketch, each a writer change and nothing else: the shape per action
node kind (`diamond` for a decision, a filled bar for fork and join), `record` or HTML-like labels
for a part with its compartments, `note` for a notice, and `URL=`/`tooltip=` from the origin every
node carries so an SVG rendered from the DOT links back to the declaration the way the LSP panel
does. The node and edge attribute lists are each written by one method (`dotNodeAttributes`,
`dotEdgeAttributes`), where the position and the route already join the label and style.

## W2 — a `plantuml` form (landed, #264)

**Landed** — see [view rendering forms](view-rendering-forms.md#plantuml). A PlantUML writer over
`Rendering` (`internal/ir/view/plantuml.go`), one grammar per kind: a tree is a class diagram
with containment as edges (as its Mermaid and DOT forms draw it), an interconnection nested
`rectangle` blocks with the Pilot's `-[thickness=3]-` connectors and dashed flows, a state
rendering the `state` grammar with composite states, `[*]` starts and PlantUML's pseudostate
stereotypes, and a sequence — the kind DOT has no grammar for — `participant`s and `->` messages
one for one with the Mermaid form. The action rendering takes the **state grammar too**, not the
activity syntax the sketch named: activity syntax is procedural and cannot hold an arbitrary
graph of successions and flows without inventing structure, so one grammar draws every action
golden losslessly, control nodes as pseudostates and flows dashed. Every file carries the Pilot's
Standard B&W style inline in a `<style>` block — the released PlantUML does not ship the
`sysmlbw` skin — honouring the three rules DOT could not (the usage corner radius, shadows off,
`wrapWidth 300`); the named palettes fill nodes with the same hex per node as the DOT form;
DiagramLayout geometry is kept as `'` comments (PlantUML pins no position — `dot` does), through
the geometry-comment helpers the Mermaid form shares. Goldens beside every `*.mermaid.golden` are
walked by an in-test PlantUML syntax check; a PlantUML jar is never needed — `OPENSYSML_PLANTUML_JAR`
turns on an extra `-checkonly` pass when one is at hand.

Still open from the sketch, each a writer change: `[H]`/`[H*]` history where the rendering
produces a history pseudostate (today drawn by stereotype), `state X : entry / …` compartments,
notes for notices, and `[[url]]` hyperlinks from the origin — to land with the DOT `URL=` once a
writer has a stable URL for an `Origin`.

## W3 — the forms where renderings surface (landed, #356)

`dot`, `plantuml` and `d2` join `text`, `markdown` and `mermaid` everywhere a form is chosen:
`-render-form`, `%render`, the `opensysml/render` request (the VS Code panel keeps Mermaid, which
it can draw in-process, and offers the others as *save as*), and the document renderer. **Landed**
— for `dot` with W1, for `plantuml` with W2, and the PDF rasterization and the panel's export
in #356 (`v0.9.0`): `-render-form dot|plantuml`
(`-render-all` writes `.dot` and `.puml` files), `%render <name> dot|plantuml [palette]`,
`"form"` on `opensysml/render`, and `-diagram-form dot|plantuml` on `-render-document`
(`%render-document <name> dot|plantuml`, `diagramForm` on `opensysml/renderDocument`), which
writes every graph-shaped diagram block as a ` ```dot ` or ` ```plantuml ` fence in Markdown and
`<pre class="dot">` or `<pre class="plantuml">` in HTML — a render-time choice, not a model
attribute. The form lists in the CLI help and man pages, the REPL's completion
and the LSP's errors derive from `Forms()`, so the form reached every one. The gRPC
surface has no view-render RPC — only `RenderDocument`, to Markdown — so
the wire contract did not change; if one is added later it takes the form as a string the same
way `-render-form` does.

The PDF backend draws a DOT block through Graphviz (`OPENSYSML_DOT`, `-Tsvg`, honoring the writer's
`// layout:` line) and a PlantUML block through the jar (`OPENSYSML_PLANTUML_JAR`) as it draws
Mermaid through `mmdc`: optional tools located by environment variable, a block kept as source under
a notice when its tool is absent, the tests skipping with the reason where the tool is missing and
CI's `pdf-toolchain` job running them with the toolchain installed and reading the rendered PDFs
back (#477). The VS Code panel's *export* picks among the forms the server advertises, so `dot` and
`plantuml` are saved as `.dot` and `.puml` beside Mermaid. What [W1](#w1--a-dot-form-landed) and
[W2](#w2--a-plantuml-form-landed-264) listed as writer changes — richer node shapes and compartments
— landed with the view work rather than as items of their own: symbol kinds drawn as their notation
and labels fitted to a stated box (#560, `v0.9.0`), containment kept off compartment rows (#589) and
Cameo behaviour notation for action and state views in the DOT writer (#623), both `v0.9.1`, as
[view-rendering-forms.md](view-rendering-forms.md) records row by row. #757 (`v0.10.0`) draws a
part's typed ports on the interconnection view with connectors ended at them. The `d2` form of
[W4](#w4--a-d2-form-landed-887) took the same route the day it landed: `-render-form d2`
(`-render-all` writes `.d2`), `%render <name> d2 [palette]`, `"form": "d2"`, `-diagram-form d2`
(` ```d2 ` fences, `<pre class="d2">`), the PDF backend drawing a block through the `d2`
executable
`OPENSYSML_D2` names and keeping the source under a notice without one, the toolchain script
provisioning a pinned release, and the panel's export saving `.d2`. Nothing else is open in the
track.

## W4 — a `d2` form (landed, #887)

**Landed** — see [view rendering forms](view-rendering-forms.md#d2). A D2 writer over
`Rendering` (`internal/ir/view/d2.go`) for [D2](https://d2lang.com), the declarative diagram
language whose containers nest to any depth: a tree is flat nodes joined by containment lines (as
every other form draws it), an interconnection nested containers with a drawn port a small node
inside the part that owns it and connectors between the ports' full paths, a state or action
rendering nested containers with its control nodes as pseudostate glyphs — a filled dot, a
double-bordered dot, a bar, a diamond, an `H` circle — and a sequence D2's own
`shape: sequence_diagram`, so every kind the PlantUML form writes, D2 writes too. The Pilot's B&W
look is one `classes` block each node and edge names; the named palettes fill nodes with the same
hex per node as DOT; every direction is drawn (`direction: down|right|up|left`), where PlantUML
reverses none; DiagramLayout geometry is kept as `#` comments through the helpers the Mermaid and
PlantUML forms share, D2 laying the diagram out itself. Goldens beside every `*.mermaid.golden`
are walked by an in-test D2 syntax check; a `d2` executable is never needed — one found through
`OPENSYSML_D2` or `PATH` turns on an extra compile of every golden.

Writing D2 in-process was considered — D2 is a Go library — and not taken: the layout engines and
font bundles it brings would weigh on every binary for the PDF backend's sake alone, so the PDF
backend runs the `d2` executable as it runs Graphviz and the PlantUML jar, an optional tool
located by environment variable.

W1 landed first, being the smaller grammar and the one Graphviz-based pipelines want; W2 followed
over the same node kinds and the sequence; W4 over the same again; W3 landed with each.
Independent of every other track: nothing here touched the rendering model, only writers over it.

## W5 — the VS Code diagram panel (landed)

The panel (`editors/vscode/src/webview`, since #59) draws a view's rendering in the editor
with its own layout and has grown by release: libavoid 0.4.5 bundled as WebAssembly routes the edges
(`CHANGELOG.md` **0.10.0**), with orthogonal re-routing on drag (#883) and a drawn port on the
part that owns it (#890, both `v0.10.0`); navigation between views and to the elements they show
(#1318), *show related elements* for a selection (#1320), the neighbourhood's relations drawn
when a related element is added (#1336), a routing pop-out (#1317), the add menu on drop (#1316),
routing that follows a drag in flight (#1330) and automatic compartment folding with its notice
(#1421; #1439, `v0.12.0`), all `v0.11.0` unless marked. In `v0.12.0`: collapsed
ports (#1458) and sized owner children (#1480), with the expectations the testing skill checks
(#1483). The panel keeps Mermaid for what it can draw in-process and offers W1–W4's forms as
*save as* (W3). The behavioural editing it does — moving, adding and connecting — is the
*Proposed* item below; nothing else is open in the item.

---

## W6 — a `drawio` form (landed)

A view is written as an uncompressed diagrams.net file that draw.io desktop, the diagrams.net
editor and the VS Code draw.io extension open and edit: the §8.2.3 notation's node and edge
glyphs, nested parts and regions as container children, ports on the border, stated positions,
routes, colours and fonts, notes and pictures, every unrouted edge routed in-process by the
diagram panel's libavoid router so the file carries its bends, each cell tagged with its element's qualified name
and declaration so a reader can match an edited file back to the model. Unplaced views sit on a
grid for draw.io's layout to arrange. Offered by `-render-form drawio`, `%render`, `%viz`, the
LSP and MCP `render` requests and the VS Code export picker; tree, interconnection, state, action,
case, mixed, requirement, definition and package renderings, not sequence
([the draw.io form](view-rendering-forms.md#drawio)). The round trip landed next: a file edited
in draw.io is read back — compressed or not, matched to the model by the stamped names and
diffed against a fresh export, so only what moved becomes `DiagramLayout` metadata written
through the model editor — by `sysml -import-diagram` (with `-dry-run`), `opensysml/importDiagram`,
the MCP `import_diagram` tool and the VS Code *Import from draw.io…* command
([the round trip](view-rendering-forms.md#round-trip)). A document figure in that form and an
*open in draw.io* editor command are the open follow-ons.

---

# Track M — an embedded, RTOS-compatible target

The question was whether OpenSysML models could run on a microcontroller under an RTOS, and what
"embedded SysML v2" would mean. The review's answer, from the code: not by shrinking the interpreter
— `internal/exec/runtime` depends on maps, allocation, `big.Rat`, and the parser and semantic
packages, and `lower.ActionGraph`/`lower.StateGraph` reference AST nodes, symbol scopes and
expression trees, so they are not closed artifacts that can leave the process (TinyGo is therefore
not a route). The route is Track N's discipline applied to behavior: a **closed, serializable
behavior IR**, an **AOT C backend** that emits static tables and no allocation, and a refusal —
typed, naming the construct — for any model the target cannot bound. What the runtime can promise
is *bounded and reproducible* execution; hard real-time guarantees (WCET) are properties of the
target, the compiler and the RTOS configuration, and the documentation must say so rather than
imply them. The design record for the track at the highest software class —
[docs/internals/design/embedded-target.md](../internals/design/embedded-target.md) — fixes the
freestanding C profile M2 emits, makes a Lean model of the IR's semantics (M1L, in a new
Open-MBEE repository, proposed name `behavior-ir.lean`) rather than the interpreter the
requirement basis, with the written semantics derived from it, turns every admissible scheduling
choice into a static refusal, lists the artifacts under configuration control and restates
M1–M6 as stages with exit criteria. The compiled slice of a model is validated against that
formalization: the differential that proves M2 has three legs — the interpreter's trace, the
compiled C's trace and the Lean replay of the IR — and the IR's canonical form and the trace
record are documented schemas with the Lean decoder as their first consumer outside Go.

## M1 — a closed behavior IR

The lowered graphs, made self-contained: nodes, successions, guards, triggers, effects, states,
transitions, regions, pins and connections with every reference resolved to an index and every
expression carried as N2's typed IR, with no pointer into the AST or the symbol tables — so it can
be serialized, diffed, and handed to a backend or a checker in another process. Lowering to it must
be lossless over the existing conformance corpus (the interpreter can run *from* it, which is the
proof), and it is the meeting point with N2.6: the native track's action and state phases start
here rather than duplicating it. Its canonical serialization (`<model>.ir.json`) and the trace
record format (the interpreter's golden trace and the binary trace the compiled C emits) are
documented schemas (`behavior-ir-schema.md`, proposed, beside the design record) consumed outside
Go — the Lean decoder of M1L is the first such consumer — so byte-stability alone is not the exit
criterion: every fixture's IR and trace validate against the schema. This item gates everything
else in the track.

**Landed so far:** the tables (`internal/ir/bir`), the canonical form at version 1 with its
encoder, decoder and digest, the lowering of an action or state machine graph to it,
byte-stable over the execution conformance corpus, the form's machine-readable schema, which
every form of that corpus validates against, and the per-model document, which holds a model's
behaviors over shared tables with the shape and the relations (what it specializes, references
and redefines, and its members by name) and the traits (direction, abstractness, variants,
effective types and the other classifications a run asks) of every element they name, and
the ends each connector among them attaches and the metadata annotating each
([the canonical form](../internals/design/behavior-ir-schema.md)). **Remaining:** the rest of
the content of the elements a record names (its reflective metaobject, a package's members and
imports), so that the form is enough to run from; the interpreter entry that
runs from a decoded artifact, with the corpus and its golden traces through it; calculation
bodies; the machine-readable schemas of the trace record and the trace map; and the
written semantics with its rule-to-case table.

## M1L — a Lean model of the IR, and the replay checker

In a new Open-MBEE repository to be created (generic-named, proposed `behavior-ir.lean`; not inside
this repository, not OpenSysML-branded, not inside `mars.lean` or the F´ example): the closed IR's
semantics as an executable Lean model under the `declared` policy — the master definition, from
which `behavior-ir-semantics.md` is derived, its rule → case trace table pointing at the Lean
definitions — a decoder of M1's schema, a trace emitter in the schema's record format, the
theorems the gate requires (a deterministic step function, a sound replay, bounded queues that
never overwrite; no `sorry`, the standard axiom profile) and `behavior-ir-check`, which decodes an
IR, replays it and compares against a trace. In this repository: the pin and download script in
the pattern of the pilot's (`scripts/behavior-ir-lean-pin.sh`, `scripts/download-behavior-ir-lean.sh`),
and a CI job that replays every conformance case's IR against the interpreter's golden trace. It
is a semantics of the IR, not of SysML v2 text — resolution, typing and lowering stay outside it,
covered by the conformance corpus — and it is not a proof about arbitrary models: one slice, one
policy, M2's refusal list unchanged, the prelude outside it. Depends on M1's schema; M2's
differential depends on it.

## M2 — a state and action C backend over static tables

From M1: state and transition tables, a static succession scheduler for the action graph
(a token count per node, no dynamic node creation), fixed-size event queues sized from the model,
static port/connection routing, expression evaluation through N2's C emitter, and no `malloc`
after initialization. A model that cannot be bounded — unbounded multiplicity, recursion the
compiler cannot bound, `all T`, dynamic `new` — is refused by name. The differential over the
state and action conformance corpus has three legs: for every case the interpreter's trace, the
compiled C's trace and M1L's Lean replay of the IR agree record for record. A disagreement is a
defect in the generator, the interpreter or the formalization, adjudicated by the formalization's
soundness theorems — never settled by moving a golden — and the Lean replay runs in CI as a gate
on the same corpus, with the formalization pinned by tag and commit as the pilot is.

## M3 — a resource report, and refusal of the unbounded

Every compiled model states its RAM (tables, queues, the state vector), its stack bound per entry
point and its code size, before it is flashed; a budget file the model must fit is a build error
when exceeded. This is what makes the target honest: the report is part of the artifact.

## M4 — the host interface: `init`, `tick(dt)`, `post(event)`, `read(feature)`

A generated model is a library the RTOS task calls: initialise, advance by `dt` (the shared clock of
A5, restricted to a fixed step), post an event into the fixed-size queue, read a feature. This is
the embedded restriction of the C ABI in N2.4/I4 — same header shape, no allocation, no callbacks
into the host except the ones the model declares. Designed with N2.4 and I4, implemented here.

## M5 — Zephyr on QEMU as the proof

One state machine and one action from the conformance corpus, compiled by M2, linked into a Zephyr
application, run under QEMU (`qemu_cortex_m3`) with the trace read back over the serial console and
compared with the interpreter's trace golden. CI runs it in a container with the Zephyr SDK; a
maintainer runs it on hardware — an ARM Cortex-M Arduino-compatible board that is an upstream Zephyr
board and the QEMU proof's architecture family: the Uno R4 Minima is the named board, the Nano 33
BLE where M6's `Real` path wants an FPU; the 8-bit AVR boards (Uno R3, Nano classic, Mega) are out
of scope for the track as written and a possible M6 stretch only under a narrowed-`Integer` policy,
the design record's open question 2. The claim "runs under an RTOS" is made only once this passes.

## M6 — embedded metadata and library definitions

`EmbeddedTarget` metadata (the MCU, the step, the queue depths, the budget), and a small library
package of fixed-width numeric types and bounded collections the compiler recognises, so a model
says what it is for and the checker can refuse a `Real` where the target has no FPU. Declared in
the notation, checked by the existing passes, read by M2/M3. Last, because it depends on knowing
what M2 needs.

---

# Track T — the records the repository keeps

Measurements, overlays and corpora that are neither features nor gates, kept as documents under
`docs/project/` and regenerated by the tools under `tools/`. None is open; each is listed so a
reader knows the record exists and what regenerates it.

## T1 — release-gate performance records (landed, #1337; the `0.13.0` record in #2974)

Every release is measured against the previous tag before it is cut: every benchmark on both
revisions under `benchstat`, the startup and the memory of the stress profiles, with the candidate's
head named. The record of `develop` before `0.14.0` against `0.13.0`
([performance-release-0.14.0-vs-0.13.0.md](performance-release-0.14.0-vs-0.13.0.md)) is the newest,
the `0.13.0` against `0.12.1` record
(`performance-release-0.13.0-vs-0.12.1.md`, landed in #2974) the one before it,
[performance-release-0.12.0-vs-0.11.0.md](performance-release-0.12.0-vs-0.11.0.md),
[performance-release-0.11.0-vs-0.10.1.md](performance-release-0.11.0-vs-0.10.1.md)
(#1337, re-measured at the final cut in #1371, #1400 and #1445) and
[performance-release-0.10.1-vs-0.10.0.md](performance-release-0.10.1-vs-0.10.0.md) the ones before
that, and the `0.10.0` against `0.9.2` record (#1015) is under [`docs/project/archive/`](archive/)
with the older ones (#1221). The method is the previous record's, so the series is comparable, and
each record names every movement with its cause. The `0.13.0` record was
measured after its tag was cut, so `v0.13.0` itself does not carry it; it landed in #2974 and
the series has no gap at the current baseline.

## T2 — the declared errata overlay (landed, #304)

The published OMG corpora and the vendored standard library are never edited. Where a published file
is wrong — the nine dimension defects in `SI.sysml` and `USCustomaryUnits.sysml`, the
dimensional-analysis errata in the pilot's examples — [errata-overlay.md](errata-overlay.md) records
the entry, `internal/workspace/libs/errata` applies the library corrections when the bundled library
is read (#304, `v0.9.0`), `tools/oracle/errata` is the registry the referees read so the pilot
re-runs over the corrected copy, and the `Flows::Message` repair the pilot applies for OMG issue
SYSML21-681 (`CHANGELOG.md` **0.11.0**) is the newest entry. Each entry is filed upstream under
*Upstream follow-through*.

## T3 — the extension libraries (landed, #881)

The twenty-two non-normative libraries under `OpenSysML Libraries/` — `OOSEM` (#103), `MOSA`
(#200, `v0.8.0`), `DiagramLayout`, `IdentityMetadata`, `MigrationMetadata`, `SysMLValidation`
and the rest — are maintained upstream at Open-MBEE/OpenSysML-Extensions-Library and pinned
here: [extension-libraries.md](extension-libraries.md) states the pin, the sync and the engine
contract (#881, `v0.10.0`), a scheduled workflow runs the suite against the upstream head
(#1299, `v0.11.0`), each is declared a non-standard library package (`CHANGELOG.md`
**0.10.0**), and [oosem-library.md](oosem-library.md) and [mosa-library.md](mosa-library.md)
audit the two methodology libraries against their sources. The pilot differential hands the
reference the same libraries (`--extension-library`, `CHANGELOG.md` **0.10.0**), so a model
using them is refereed rather than skipped.

## T4 — the satellite-network stress test (landed, #299)

[satellite-network-stress-test.md](satellite-network-stress-test.md) measures how many
spacecraft, modeled down to components with budgets, requirements and a mode machine, `sysml`
holds, at what cost in time and memory, and where each way of using it stops being practical;
`tools/cmd/stress-model` generates the model at any size (#299, `v0.9.0`; the fleet mode #308,
`v0.9.1`), `tests/stressmodel` drives the incremental tests from it, and T1's records reuse its
profiles. The design it motivated is *Scaling to very large models* under *Proposed*.

## T5 — the LLM authoring benchmark (landed, #1248)

[llm-benchmark.md](llm-benchmark.md) asks how well a language model writes SysML v2 with
OpenSysML as the compiler in the loop, and whether `sysml-mcp`'s tools (I6) improve it: fifty
natural-language tasks with gold models under `tools/bench/llm/corpus/`, a
generate–compile–repair loop with the diagnostics fed back verbatim, a scorer and a structural
extraction, run by `go run -C tools ./cmd/llm-bench` (#1248, `v0.11.0`), with one results file
per model run beside the page. Advisory only: CI runs the loop through the `replay` provider
over recorded answers (#1300), and nothing in it gates.

---

# Proposed

Five pieces of work proposed outside the tracks. The first two landed in `v0.9.0`; the third
has its design and three of its four steps landed; the fourth landed in `v0.9.0`; the fifth
landed in `v0.9.1` but for in-place rewriting.

**The PDF path onto the HTML backend (landed, #358).** The backend
[html-document-backend.md](html-document-backend.md) designs is implemented: `docrender.HTML`
renders `-doc-form html` straight from the document IR, with the semantic structure, the `sysml-`
classes and `data-` model facts, the default stylesheet in a cascade layer that reader CSS
overrides without specificity fights, `-html-css`, `-html-no-default-css`, `-html-default-css`,
`-html-fragment`, and linked HTML sets sharing one `sysml-document.css`. The migration designed
alongside it landed in #358: `-doc-form pdf` hands WeasyPrint and Prince the same semantic HTML
`-doc-form html` writes, under a shared `print.css` in its own cascade layer, so `-html-theme`,
`-html-css` and `-html-no-default-css` reach the PDF and a relative `url()` or `@import` in a
reader's sheet resolves for the PDF engines as it does for HTML; `internal/doc/docpdf`'s Markdown
re-parse and its own HTML writer are gone. Pandoc keeps reading the Markdown (the caption marker
it needed is a Lua filter now), and `-doc-form markdown` is unaffected. Prince is commercial and
not provisioned by the PDF toolchain script, so its path is exercised only on the input prepared
for it and its tests skip where the engine is absent.

**The pilot as an execution referee (landed, #319, #321, #334, #413).**
[pilot-execution-referee.md](pilot-execution-referee.md)
established that the pinned pilot evaluates model-level expressions and nothing else, so
`tools/cmd/pilot-exec-diff` can adjudicate the expression rows of `spec-compliance.md` and no external
implementation adjudicates actions or state machines. Widening that referee means finding one,
not more harness work. For state machines the OMG PSSM suite is that referee (#230, advisory);
for actions the fUML reference implementation is, in three changes modelled on the PSSM referee
and all in `v0.9.0`: #319 provisions the pinned implementation and commits what
it computes over its own test models, #321 reads and classifies the activities, and #334
translates every expressible one to a `fuml::<Activity>` action definition by rule, runs it
under every schedule the explorer reaches and requires the values left in its output parameters
to be the reference's. #413 then widened the emitter to the constructs the first cut refused:
classes and generalizations, object creation, structural-feature actions, signals and
`SendSignalAction`, `AcceptEventAction`, active classes with their classifier behavior and
`StartObjectBehaviorAction` — and fixed the runtime and the SMT encoding it uncovered, where two
`flow`s from one source pin were staged as one delivery (each `flow` declaration is its own
transfer now, so a fork duplicating a token down two flows delivers two values). `tools/cmd/fuml-referee`
files 55 activities as 23 `pass` / 0 `fail` / 28 `not-expressible` / 4 `differs-by-design` (an
action the reference fires once per object token), pinned in
`docs/project/fuml-referee-baseline.json` and checked in CI by
`go run -C tools ./cmd/fuml-referee -check`; [fuml-referee.md](fuml-referee.md) records the translation
rules and every row. What remains in the `not-expressible` bucket is recorded there: the rows
the classifier files against constructs the translation does not spell, and the emitter's own
typed refusals of an expressible activity — a `ReadSelfAction` in an activity performed on its
own, a start passing arguments, an edge weight other than 1, an object-flow cycle through
control nodes.

**Scaling to very large models.** [large-model-scaling-design.md](large-model-scaling-design.md)
(#300, `v0.9.0`) starts from the satellite-network stress test's profiles
([satellite-network-stress-test.md](satellite-network-stress-test.md), #299: about 55 µs and
8.5 KB per element to load, 16 µs per element in the workspace per keystroke) and separates the
four costs a model of millions of elements pays — per element once, per workspace per edit, per
process on one core, and per modeled object by construction — designing one approach against
each: a persistent resolver and semantic model owned by the workspace and invalidated through a
document dependency relation; closed documents held as interface records that hydrate to a tree
only when opened or queried, generalizing the standard library's snapshot and index cache;
parallel per-document analysis over a read-only index; and one definition with many occurrences
in the runtime, with sparse per-occurrence values. Each names its differential test against the
unoptimized path and the measurement that decides it. The first **landed** in #316: a
`model.Workspace` keeps its resolver and semantic model for its lifetime, records which documents
each analysis read, and drops on an edit only the edited document's frame and its dependents',
`TestIncrementalEqualsFresh` replaying edit sequences against a fresh workspace (a two-line edit
beside 512 satellites from 861 ms and 327 MiB to 8.7 ms and 2.0 MiB; a one-shot `-validate` about
a sixth slower for the recording it never uses). `v0.9.1` carries the next two: parallel batch
analysis (#312, a load's files parsed, indexed and validated on a pool of workers, with #309 the
REPL analyzing each loaded file as a document of its own), and interface records (#621, a closed
document held as the record of what it declares, hydrated to a tree when opened or queried and
demoted when closed, written from every analysis by #637). #308 generates the satellite network
as a fleet of occurrences, the workload the fourth step is measured on; the fourth itself — one
definition with many occurrences in the runtime, with sparse per-occurrence values — is **not
started**. Beside the design, the WebAssembly build's size (#583): the production build under
`-tags sysml_re` is the split's first half (`v0.10.0`), the gate bounds every module's gzipped
size (I8), and on `develop` #2833 builds a WebAssembly core without the language server's weight.
Independent of every track above; the design's own sequence orders it.

**An MTIP export as an optional layout augment to a SysML v1 migration (landed).** A
Cameo/MagicDraw export migrates through `sysml <model>.mdzip -migrate sysml`
([the mapping](../reference/sysml-v1-migration.md)), and #524 writes each of its diagrams as a
`view` usage exposing the elements the diagram shows and rendered by the diagram's kind. What
the XMI does not carry is where the diagram draws them: the tool keeps its diagram geometry
outside the XMI, so the migrated views are auto-laid-out like any other and the arrangement an
engineer settled on is lost. Open-MBEE's MTIP plugin (`Open-MBEE/mtip-cameo`) reads that geometry
through the tool's own API and writes it into its HUDS XML — per diagram, the shown elements
with their bounds, connector breakpoints, colors, fonts and images, each keyed by the element's
identifier — so an MTIP export of the same project holds exactly the layer the migration lacks.
`sysml <model>.mdzip -migrate sysml -layout <mtip-export.xml>` now reads it as an **augment,
not a second input format**: `internal/translate/mtip` keeps the diagram/presentation layer of
the HUDS file and nothing else, and the migration joins each record to the migrated view and the
exposed element or connector by the element identifier MTIP records — confirmed on a real
export (the OpenMBEE TMT model and its MTIP export): the record id is the `xmi:id` the migration
already resolves, all 721 diagram records joining, with the geometry written the way
[diagram-layout-annotations.md](diagram-layout-annotations.md) already carries it — `metadata
Layout about … { x; y; width; height; }` and `metadata Route about … { points = (…); }` in the
view usage's body, with `@Canvas` for the diagram's extent — so the result is standard metadata
every conforming tool preserves and every OpenSysML rendering honors, not a sidecar and not
comments. Geometry is written only for what the view exposes; what `DiagramLayout` has no
attribute for (colors, fonts, images) is reported and dropped rather than invented into the
library — extending `DiagramLayout` for it is a separate decision. A record whose identifier
matches no migrated element, a diagram MTIP exports that the migration skipped, and a malformed
or partial record are each a named row in the migration report, never silently lost; and a
`-layout` file written against a different project than the model refuses with the mismatch
stated rather than annotating nothing. Without `-layout` the output is byte-identical to today's.
Open follow-up: most placed elements are not exposed because activity and state nodes have no
name of their own outside their body — naming them so a view can expose (and so lay out) them
is a separate migration item. Builds on #524's view usages and the landed `DiagramLayout`
library; independent of every track.

**Behavioral editing through the diagram (landed in `v0.9.1`; in-place rewriting not
started).** Proposed in #574: before it `opensysml/applyModelEdit` over `internal/check/edit`
wrote the *structure* of a behavior — states, actions and control nodes as members, transitions
and successions as connections — but none of the text its semantics live in. `v0.9.1` writes
that text, each as one operation with the same source-preserving discipline (only the bytes the
parse says carry the clause are written; the result is re-parsed and re-analyzed and refused
when it would not read): a transition with its `accept` trigger, `if` guard and `do` effect,
substates and an action's `in`/`out`/`inout` parameters (#616); `flow` and `binding` between
pins as `addConnection` writes a `succession` (#609); a state's `entry`, `do` and `exit` actions
(#678); action-body sequencing, statements and guarded successions (#680, #700); and perform,
exhibit, satisfy, verify, constraint, import, documentation, comment and metadata members
(#611, #659, #677, #679, #681, #690, #698). What the proposal named and no operation does is
rewriting a clause of an *existing* declaration in place — setting or clearing a transition's
trigger, guard or effect, retyping or removing a parameter — which today is a `delete` and a
re-add. That remainder is **not started**; it is one `kind` per clause on the same request and
independent of every track.

# Track P — package layering (landed in 0.9.0; P7 in part)

At the `v0.9.0` baseline this track measured, the module was one Go module of 72 packages under
`internal/`, 49 of them under `internal/core/` (a directory P1 removed; the layers of the repository
map in `AGENTS.md` are its packages' homes now).
The import graph is acyclic, as Go requires, but it is not layered: the runtime imports the
validation suite and the parser, the RDF exporter imports the runtime, the REPL imports the gRPC
service, and test-only and referee packages sit beside the product packages with nothing telling
them apart. Nothing here changes what any binary does; the track is the separation of the
parser, the semantic engine, the runtime and the translation utilities into layers that can each
be built, tested and reasoned about without the layers above them, whether or not they ever ship
separately. It was deliberately **not started** before the 0.9.0 cycle: the moves touch files
every open pull request touches, so the track waited for the pull requests open against
`develop` at this baseline to land, with the small items first and the two large ones last; the
track then landed whole in `v0.9.0` — P1 through P6 — and P7's design record with it (#451).
P7 has landed in part since, and its remaining steps are the track's one open item. The figures
below are the baseline the track started from.
Measured at `develop` `530c04667` (#354), non-test lines and `go list` import edges; the
binary, test and directory figures below at `develop` `206760826` (#384), where the module has
70 packages under `internal/`.

## Where the module stands

Transitive dependencies on other packages of the module: `internal/syntax/parser` 4 (`source`,
`lexer`, `ast`, `quickfix`) — the parser is separable today; `semantics` 9; `lower` 10;
`passes` 19; `runtime` 22, including `parser` and all of `passes`; `export` 29, including
`runtime`, `lower`, `migrate`, `parser` and `libs`; `model` 32. `internal/exec/runtime` is
71,520 non-test lines, 29% of the module's non-test code, and 84 of its 138 non-test files import
`internal/syntax/ast`.

The edges that break the layering, each with the files that carry it:

- **Runtime → validation.** `internal/exec/runtime` imports `internal/check/passes` in seven
  files, for two things: `passes.Diagnostic` and `passes.Severity*` as the runtime's own
  diagnostic type (`choice.go`, `tool.go`, `modeled.go`), and the invocation selection in
  `passes/invocation.go` — `SelectInvocation`, `ChainCallee`, `NewArgumentTyper`,
  `InvocationArgs` — which both the type checker and the evaluator need (`eval.go`, `holders.go`,
  `binding_reads.go`, `model.go`). Because `passes` itself imports `docplan`, `queryplan`, `view`,
  `rdf`, `identity` and `lower`, executing a model links document planning, diagram layout and
  the RDF vocabulary.
- **Runtime → parser.** `runtime/tool.go` calls `parser.New` to parse text at execution time; the
  runtime should receive a tree, not build one.
- **Translation → execution.** `internal/translate/export` imports `runtime` and `lower` in
  `graphs.go`, `graphs_action.go` and `graphs_state.go` for the `graphs:1` form, and `migrate`
  and `parser` in `convert.go` because `sysml -convert` was implemented inside the exporter. In
  the other direction `internal/exec/analysis` imports `export` (`engine_entry.go`,
  `external_question.go`) for the same form, so execution and translation depend on each other
  through two packages. An RDF exporter cannot be built without the runtime.
- **Validation → execution IR.** `passes` imports `lower` (`send_action.go`,
  `action_endpoint.go`, `state_transition.go`, `w8d_assignment_referent.go`, `typecheck.go`).
  [architecture.md](../internals/architecture.md) describes `lower` as "AST → execution IR for the
  runtime"; validation consuming it means it is a semantic IR shared by both, and the layering
  should say so rather than place it under the runtime alone.
- **Frontends sideways.** `internal/frontend/repl` imports `internal/frontend/grpc` for `InstanceGraphToProto` and
  `GraphBounds` (`repl/features.go`), so the terminal REPL links the Connect service layer;
  `cmd/sysml` imports nineteen `internal` packages directly rather than through `repl` or
  `model`; `internal/frontend/lsp` imports `internal/translate/interop/reposync`.
- **Type system → scanner.** `internal/semantic/semantics` imports `internal/syntax/lexer` for its
  notation-text helpers (`NameText`, `UnrestrictedNameText`, `StringValue`, `CommentBody`,
  `IsIdentifier`, `IsKeyword`) in `documentation.go`, `units.go`, `unit_product.go`,
  `annotations.go` and `filter.go`.

What is in `internal/` that is not product code, or is in the wrong place:

- `internal/hygiene` and `internal/perfbench` had no non-test files; they existed to host
  `TestNoProductionCodeImportsTesting` and the benchmarks (now `tests/hygiene` and `tests/perf`).
- `internal/baseline`, `internal/fixtures`, `internal/junit`, `internal/doccounts`,
  `internal/stressmodel`, `internal/fuml`, `internal/pssm` and `internal/testutil` were reached
  only from `cmd/pilot-*`, `cmd/pssm-referee`, `cmd/fuml-referee`, `cmd/stress-model`,
  `cmd/doc-counts` and `cmd/validation-census`, never from `sysml`, `sysml-lsp` or `sysml-grpc`
  (the commands are under `tools/cmd/` now; the packages are `tools/oracle/baseline`,
  `tests/fixtures`, `internal/frontend/report/junit`, `tools/census/doccounts`,
  `tests/stressmodel`, `tools/referee/fuml`, `tools/referee/pssm` and `tests/testutil`).
- `internal/errata` was both: `core/libs/source.go` applied its overlay to the bundled standard
  library (product), and the pilot tools read its registry (tooling). It could only move once the
  overlay was split from the oracle bookkeeping (it is: `internal/workspace/libs/errata` and
  `tools/oracle/errata`).
- `internal/xmi` (the XMI 2.5 reader of the UML test suites, for `fuml` and `pssm`) and
  `internal/translate/xmi` (the XMI reader of SysML v1 exports, for `migrate`) read the same format
  into two element trees (one reader now, `internal/translate/xmi`, which the referees import).
- `internal/workspace/envvar` and `internal/workspace/project` are process configuration, not language
  core; `internal/doc/docpdf` is the PDF backend of the `core/docrender` pipeline and the only part of
  it outside `core/`.

### What the binaries carry

`sysml` built by `make build` on linux/amd64 is 50.0 MB (`sysml-grpc` 49.0 MB, `sysml-lsp`
29.0 MB). Of its symbol bytes 66% are `internal/*` code, 15.5% are gRPC-go, Connect, protobuf,
`net/http` and `crypto/tls`, and the rest is the Go runtime and standard library; the embedded
standard library is 5.4 MB of data (the 1.8 MB source tree and the 3.6 MB parsed snapshot).
Three things follow:

- **Test code is not in the binaries.** Go compiles no `_test.go` file into a non-test build,
  and `go list -deps` shows none of `hygiene`, `perfbench`, `testutil/*`, `fixtures`,
  `doccounts/doccountstest`, `junit` or `baseline` linked into `sysml`, `sysml-lsp` or
  `sysml-grpc`. Moving tests out of `internal/` tidies the tree; it changes no binary.
- **Debug data was.** The Makefile's `LDFLAGS` stamped versions and nothing else, so the
  binaries shipped their symbol table and DWARF; `-s -w` drops both and takes `sysml` to
  37.2 MB with the version stamps, build info and stack traces intact. That is a build-flag
  change, made outside this track.
- **The service edge cost almost nothing.** A probe linking every `internal` package `sysml`
  reaches except `repl` and `grpc` is 17.6 MB and the same probe plus `internal/frontend/grpc` is 30.3 MB,
  which suggested the `repl → grpc` edge above cost a quarter of the terminal binary. Removing
  it did not: the linker was already dropping the unreachable service, and the unstripped
  `sysml` on `develop` carried 450 KB of gRPC-go and 2.6 KB of Connect symbols. Moving the
  conversion to `internal/frontend/protoconv` took `sysml` from 37,224,632 to 37,220,536 bytes and its
  transitive gRPC-go and Connect packages from 53 to 51: Connect and `internal/frontend/grpc` are gone,
  and the 51 are gRPC-go, reached through `api/proto` itself, because the generated
  `sysml_grpc.pb.go` shares the Go package with the message types. Taking the count to 0 is a
  codegen change — the service stubs generated into a Go package of their own, with a
  `go_package` of its own and every generated client updated — and is the follow-up of P1, not a
  move. `net/http` stays because `interop/flexo` and `interop/reposync` are HTTP clients.

### What is test code

346k lines of the module are tests, against 304k lines of product, in 1,289 `_test.go` files;
1,207 of them declare the package they test (white-box, reaching unexported identifiers) and 82
declare an external `_test` package. 114 test files walk a `testdata` directory; the 22
`testdata` directories under `internal/` and `cmd/` hold 19 MB, 11 MB of it the runtime's
conformance and trace fixtures, and add 32 directories to the tree. Go requires a white-box test
to sit in its package's directory, so the unit tests stay where they are; what can move is the
black-box suites, every `testdata` tree, the two test-only packages and the four test-support
packages.

### What is duplicated

Identically named unexported helpers defined in four or more non-test packages at the baseline,
each a copy, and where each lives now (P4):

| helper | copies | where | home now |
|---|---|---|---|
| `qualifiedNameText(*ast.QualifiedName) string` | 4 | `docplan`, `lower`, `runtime`, `symbols` | `ast.QualifiedName.Text` |
| `ownerOf(*symbols.Symbol) *symbols.Symbol` | 6 | `codegen`, `edit`, `passes`, `resolve`, `semantics`, `view` | `symbols.Symbol.Owner` |
| `declMembers` | 4 | `lower`, `passes`, `runtime`, `semantics` | `ast.DeclMembers`; see below |
| `lastSegment`, `qualifiedName` | 5 each | `export`, `queryexec`, `runtime`, `symbols`, `repl`; `export`, `migrate`, `queryplan`, `rename`, `solve` | `symbols.LastSegment`, `ast.QualifiedNameOf`; see below |
| `sortedKeys` | 6 | across the module | `slices.Sorted(maps.Keys(m))` |
| `moduleRoot`, `writeReports`, `classify` | 5, 4, 5 | `cmd/pilot-diff`, `pilot-reject`, `pilot-xpect`, `grammar-coverage`, `validation-census` (now under `tools/cmd/`) | `tools/oracle/repo`, `tools/oracle/report` (P3) |

The name-sharing was wider than the copying. Of the `declMembers` four, three were the same
function (a definition's or usage's `Members`) and are `ast.DeclMembers`; the runtime's also
walked owned-constraint bodies and unwrapped `Membership`, so it stays as
`runtime.unwrappedDeclMembers`, and `semantics`' takes a symbol and adds `AssumeMember` bodies,
so it stays too. Of the `lastSegment` five, `symbols` and `suggest` split a `::` name and are
`symbols.LastSegment`; `runtime`'s splits a dotted feature path, `queryexec`'s an object label
at `.` or `::` outside quotes, `repl`'s returns four values for completion, and `export`'s
takes a string — different functions under one name, kept. Of the `qualifiedName` five,
`solve`'s built an `*ast.QualifiedName` from segments and is `ast.QualifiedNameOf`,
`queryplan`'s and `rename`'s rendered one and are `QualifiedName.Text`, `migrate`'s reads an
XMI element, and `export`'s stays until the exporter's own track touches `graphs.go`.

The larger reuse gaps are the ones the edges above already name: two XMI readers, calc lowering
in `runtime` rather than `lower`, invocation selection in `passes` reused by `runtime`, and the
REPL reaching into `grpc` for a conversion.

## The syntax layer against the instance layer

The instance model is clean: `runtime.Instance` is an id, a `*symbols.Symbol` and a map of
`FeatureValue`s over `EffectiveFeature`s, `Value` wraps `semantics.Value`, instance ids,
collections and symbols, and `instance.go`, `value.go` and `features.go` together name `ast.`
24 times, all for the expression payload of a `valExpr` or function value. There is no
execution-owned layer between it and the syntax tree, though: the lowered graphs in
`internal/ir/lower` are side tables keyed by AST nodes (`ActionGraph.Nodes []ast.Node`,
`Edges map[ast.Node][]ActionEdge`, `StateGraph.Behaviors map[*ast.StateNode]*StateBehaviors`,
`Transition{Source, Target, Trigger, Guard ast.Node}`), so a node's identity is its AST pointer
and `state_executor.go` alone names `ast.StateNode` 211 times; expressions are never lowered,
`runtime/eval.go` interpreting `ast.OperatorExpr`, `ast.InvocationExpr` and `ast.FeatureChainExpr`
directly and `compile.go` compiling the same tree into closures held in a side table; and calc
lowering (`calcShape` and its `Steps`) lives in `runtime/invoke_calc.go`, not in `lower`. This
is the immutable-AST, side-table design `AGENTS.md` §4 requires and is not a defect, but it is
why the runtime cannot be exercised without real trees, why a change to an AST node type reaches
`lower`, `passes`, `runtime` and `export/graphs_*` at once, and why a compiled tier would have
to introduce the missing layer first.

## The target

A package imports only the layers below it:

| layer | packages |
|---|---|
| foundation | `source` (with the notation-text helpers and `ReplaceFile`), `ast`, `ast/astcodec`, `pack`, `diag` (with the quick fixes and `ConformanceMode`) |
| syntax | `lexer`, `parser`, `format` |
| semantics | `symbols` (with `Origin`), `suggest`, `resolve`, `semantics` (with invocation selection), `identity` (with the normative ids) |
| semantic IR | `lower`, `queryplan`, `docplan` |
| validation | `passes` (the root registers; `passes/kit`, `passes/behavior`, `passes/document`, `passes/diagram`, `passes/identity`), `edit` (with the rename conflict check) |
| execution | `runtime`, `solve`, `smt`, `analysis`, `engines`, `objref`, the `graphs:1` form |
| translation | `rdf`, `export`, `migrate`, `simresults` (the migration's result sidecar), `convert` (the conversion entry point), one `xmi`, `codegen`, `interop/*` |
| documents | `queryexec`, `docir`, `docrender`, `docpdf` |
| workspace | `model`, `libs`, `project`, `envvar` |
| frontends | `protoconv`, `repl`, `lsp`, `grpc`, `stdiorpc`, `usage`, `cmd/*` |
| tooling | `baseline`, the errata registry, `junit`, `doccounts`, `fuml`, `pssm` under `tools/`; `fixtures`, `stressmodel`, `perf`, `hygiene`, `testutil` under `tests/`; never linked by a shipped binary |

The tree says the same thing as the table. `internal/` today is 121 directories: 70 packages,
32 `testdata` subtrees, the 17 data directories of the bundled standard library and two grouping
directories, with 21 entries at the top and 41 under `core/`. The target is nine directories under
`internal/`, one per layer — `syntax`, `semantic`, `ir`, `check`, `exec`, `translate`, `doc`,
`workspace`, `frontend` — holding about 45 packages; a `tests/` tree at the repository root for
the black-box suites and every fixture; and a `tools/` tree, a nested Go module of the same
repository, for the eleven `cmd/` programs that are never released (`conformance`, `doc-counts`,
`fuml-referee`, `grammar-coverage`, `pilot-diff`, `pilot-exec-diff`, `pilot-reject`,
`pilot-xpect`, `pssm-referee`, `stress-model`, `validation-census`) and the ten packages only they
link. The product `go.mod` then lists the product's dependencies and `go build ./...` at the root
builds the product.

A layering test beside `TestNoProductionCodeImportsTesting` — a table of layer → permitted layers
checked against `go list -f '{{.Imports}}'` — pins each edge as it is removed; `make lint` is
staticcheck and gosec and checks no import boundary today.

## P1 — the small moves (landed)

Each landed as a pull request of its own, cut from `develop`:

1. `semantics → lexer`: the notation-text helpers (`NameText`, `UnrestrictedNameText`,
   `StringValue`, `CommentBody`, `IsIdentifier`, `IsKeyword`) live in `source`; `lexer` and
   `semantics` both import them from there.
2. `runtime → passes` for diagnostics: `Diagnostic` and `Severity` live in `internal/syntax/diag`,
   a leaf package `passes` and `runtime` both import.
3. `runtime → passes` for invocation selection: the runtime selects through
   `semantics.Model.SelectCall`, and `ChainCallee` and `InvocationArgs` live in `semantics`. The
   checker's argument typing stays in `passes` — it is the whole expression checker — and the
   code that builds a model for execution installs it with `SetArgumentTyper`; a runtime that
   reaches selection with no typer installed returns `errNoArgumentTyper` rather than
   selecting with weaker typing than validation used, and a hygiene test checks every product
   construction site installs it.
4. `runtime → parser`: the runtime parses notation text through an `ExpressionParser` the model's
   builder installs with `SetExpressionParser`, and returns `errNoExpressionParser` without one.
   `go list -deps ./internal/exec/runtime` names neither `passes` nor `parser`.
5. `repl → grpc`: the value and instance-graph conversion lives in `internal/frontend/protoconv`, which
   depends on `api/proto`, `internal/*` and the protobuf runtime; `repl`, `grpc` and the Go
   client import it, and `sysml` no longer links `internal/frontend/grpc` or Connect. The gRPC-go packages
   still linked, and the codegen follow-up that removes them, are measured under "What the
   binaries carry" above.
6. `export → migrate, parser`: the conversion entry point is `internal/translate/convert` — the
   formats, `Convert`, `ConvertTolerant`, `SysMLElement`, `Migrate`, `SysMLToRDF` and
   `SyntaxError` — and `cmd/sysml`, `repl`, `grpc` and `interop/flexo` call it. `export` keeps
   `ToRDF` and `ToSysML` and no longer imports `migrate`; it still imports `parser`, because the
   graph → notation decoder parses by nature (it re-parses preserved source text to check it still
   encodes to the graph, parses an expression to judge its binding, and parses names), and
   translation sits above syntax in the table.

The layering test beside `TestNoProductionCodeImportsTesting` pins the layer table and the
removed edges, alongside per-edge tests of the runtime's parser and typer seams, `protoconv`'s
dependencies and the conversion entry point's ownership of migration.

## P2 — the tests tree (landed)

`tests/` at the repository root holds the black-box suites, one package per suite, each with its
fixtures beside it (#392, #397, #395, #401): `TestNoProductionCodeImportsTesting` (`tests/hygiene`,
where the layering test goes too); the benchmarks (`tests/perf`); the parser's golden ASTs and
negative cases (`tests/parser`); the four OMG corpus gates and the RDF round-trip ratchet
(`tests/corpus`); the gRPC conformance suite (`tests/grpc`); 81 of the 82 external test files, by
package (`tests/export`, `resolve`, `semantics`, `migrate`, `reposync`, `suggest`, `identity`,
`model`, `queryplan`, `ontology`); the top-level `testdata/` as `tests/testdata`; and `gobuild` and
`graphcmp` as `tests/testutil`. The drivers that reached into their package's unexported identifiers
were rewritten against the exported surface — the gRPC suite against `grpc.NewService` with its own
unit-term formatter, the export suite with its own pilot-corpus loader — not given an export shim.
The corpus policies did not move: the training corpus is an assertion, the pilot roots and the round
trip per-file ratchets, and the download scripts and require-variables are as `AGENTS.md` §2 states
them. Measured at the track's baseline `206760826` and after the four pull requests: `testdata`
subtrees under `internal/` 32 → 22, packages 70 → 66, entries at the top 21 → 18 (`hygiene`,
`perfbench` and `testutil` gone), external test files beside a product package 82 → 1; 34
directories and 17 packages under `tests/`. With P3's moves the tree under `internal/` is 121
directories → 97.

What stayed, and why. The runtime's execution conformance and trace suites
(`TestExecutionConformance`, `TestExecutionTrace`, `conformance_test.go`, `trace_test.go` and the 11
MB under `internal/exec/runtime/testdata`) are white-box in fact, not only by location: sixteen
runtime-internal test files run the same cases through the driver's schema types, loaders and case
runner, eleven of them reaching unexported `Context` state (snapshots, held images, replay, the
explore queue), and about 1,700 of the 2,300 lines of `conformance_test.go` depend on the runtime. A
`package runtime` test cannot import a package that imports `internal/exec/runtime` — Go rejects it
as an import cycle in test — so a shared harness under `tests/` cannot be reached from those files,
and a copy of the runner in each tree is the duplication this track removes. The driver and its
fixtures stay beside the runtime, and the census reads them there. The LSP and REPL suites stay too:
the files that touch no unexported identifier still share package-local helpers with the white-box
ones (`mustDebug`, `render` and `openRenameDoc` in `lsp`; `meta`, `submitModel` and `evalOK` in
`repl`), and moving them would copy those rather than share them;
`internal/frontend/grpc/oslc_query_repl_test.go` is the one external file left, reaching `mustNewService` and
`queryModel` through `export_test.go`. And the thirteen `testdata` trees still under `internal/`
belong to white-box drivers, so they sit beside them — a fixture moves with its driver, not on its
own. Of the support packages the plan named, `doccountstest` went to `tools/census/doccounts`
with its owner, as P3 records, and `fixtures` to `tests/fixtures` under P4.

## P3 — the tooling module (landed)

The eleven unreleased `cmd/` programs and the packages only they link — `baseline`, `junit`,
`fuml`, `pssm`, `xmi`, `doccounts`, `core/libs/gensnapshot`, `core/rdf/ontology/gen` — are in
`tools/`, a nested Go module of the repository (`tools/go.mod`, `replace … => ../`), laid out
by what each tool does rather than one directory per OMG artefact, which is how `fuml`, `pssm`,
`xmi`, `baseline` and `junit` came to sit as five siblings of the compiler (#394, #400, #404):

```text
tools/
  referee/    fuml pssm xpect diff reject exec   the oracles, one package each
  oracle/     xmi baseline junit errata report repo    what every referee shares
  census/     validation grammar doccounts       the counting gates
  gen/        snapshot ontology                  generators
  cmd/        one main per program
```

Every program runs as `go run -C tools ./cmd/<name>`, and because `-C` starts it inside the
tools module, a relative path given to any of its flags (`-out`, `-baseline`, `-junit`, …) counts
from the repository root, which `repo.Resolve` applies; `report` took `writeReports` and the
four verdict buckets the fUML and PSSM referees share, `repo` took `moduleRoot`, and the copies
are gone. `errata` is split: the overlay the standard library applies is
`internal/workspace/libs/errata` (product), the registry the oracles read is `tools/oracle/errata`.
There is no `go.work`: `go build ./...` and `go test ./...` at the root are product-only, and
`make test` and `make lint` run both modules. Two of the listed packages could not follow the
tools into the nested module, because product tests import them and a test cannot import the
nested module without a cyclic requirement: `fixtures`, which also took the analysis-library
census schema that the runtime's own test writes and `tools/census/doccounts` counts, and
`stressmodel`, whose generator `internal/workspace/model`'s incremental test drives (only
`cmd/stress-model` moved, to `tools/cmd/stress-model`). They stayed under `internal/` at first; P4 moved them to `tests/`,
which both the root module's tests and the tools module can import.
`docpdf` is `internal/doc/docpdf`, beside `docrender`; `envvar` and `project` already sat beside
`model`, and whether they fold into it is P4's question. Measured at `develop` `1e44c746c`
before and after the four pull requests: `go list -deps ./cmd/sysml` 368 → 368 (nothing moved
was on a shipped binary's path, and `go list -deps` of the three binaries names no package of
`tools/`); directories under `internal/` 119 → 110, 21 → 13 entries at the top and 70 → 61
packages. The validation-pass split is recorded below, with registration left central.

`passes` is split by domain, in five pull requests stacked bottom-up. `passes/kit` is the
framework every check is written against — `Pass`, `PassLevel`, `Context`, `Options`, `Gathers`
and the symbol and member walkers — a leaf the root re-exports as type aliases so `passes.Context`
and `passes.NewContext` read as before. `passes/document` holds the document-plan and
document-query checks, `passes/diagram` the layout and view-rendering checks, `passes/identity`
the identity-metadata check with the workspace-wide identity gather, and `passes/behavior` the
state-transition, succession-endpoint and control-node checks. Registration is unchanged and
stays central: `passes.DefaultRegistry` is the one place a check is registered, in the same order
as before, so the root imports every domain package and the layering test pins that no domain
package imports the root. The remainder of the root is the core: the registry, the static
expression typer and the checks that call into it — among them the three behavior checks
`send_action.go`, `transition_guard.go` and `typecheck_trigger.go`, which follow the typer when it
moves — the constraint checker and the structural rules, and the OOSEM and MOSA audits. Every
diagnostic code, message, range and quick fix is byte-identical; the corpus gates, the golden
tests and the validation census are the assertion, and statement coverage over the tree is unchanged. Measured before and after the five pull requests:
`go list -deps ./cmd/sysml` 363 → 368, `go list ./internal/...` 54 → 59 packages, directories
under `internal/` 95 → 100 — the five new packages and nothing else; 82 non-test files in one
package become 71 in the root, 5 in `kit`, 4 in `behavior` and 3 in each of `document`, `diagram`
and `identity`.

## P4 — one-file packages and shared helpers (landed)

The helpers first, one pull request per family, each deleting every copy and routing the
callers to one home: `ast.QualifiedName.Text` and `ast.DeclMembers` (#411);
`symbols.Symbol.Owner` (#415, which also retired the `fqnOf`, `elementID` and `contentName`
wrappers of `symbols.FQNOf` whose fallback could not fire); `symbols.LastSegment` and
`ast.QualifiedNameOf` (#418, on #415); and `slices.Sorted(maps.Keys(m))` for the `sortedKeys`
copies of `passes`, `symbols`, `interop/flexo` and `interop/reposync` (#417, cut from
`develop` on its own). The table under "What is duplicated" records which same-named functions
were not copies and stayed.

Then the one-file packages, each into the package that owns the concept, with the layering
table consulted first so no fold adds an edge: `quickfix` into `diag` as `diag.Fix`, `Edit`,
`Replace` and `InsertLine` (#419) — both are foundation, and every importer of one already
imported the other; `conformance` into `diag` as `diag.ConformanceMode`, `ConformanceDefault`,
`ConformanceStrict`, `ConformanceModeOf` and `ParseConformanceMode` (#430), the mode being the
switch that decides a finding's severity; `fsutil` into `source` as `source.ReplaceFile`
(#431), the one filesystem write the product does atomically; `identity/normative` into
`identity` as `normative.go` (#420), which was its only importer; `provenance` into `symbols` as
`symbols.Origin`, `Symbol.Origin`, `NodeOrigin` and `OriginAt` (#426), the symbol table being
where a declaration's location already lives; and `rename` into `edit` as `edit.CheckRename`,
`RenameConflict` and `RenameOccurrence` (#422), beside the layout edits that apply a rename.
Where a fold moved a self-model unit, `examples/self-model/surfaces.sysml` names the new
package, and the pilot differential baseline records the examples digest that follows.

The test-support packages P3 could not take into the tools module moved to `tests/` (#427):
`internal/fixtures` became `tests/fixtures` and `internal/stressmodel` `tests/stressmodel`, both
still in the root module, so `tests/model`, the census in `tools/census/doccounts` and
`tools/cmd/stress-model` import them from there. `go list -deps` of `sysml`, `sysml-lsp` and
`sysml-grpc` names neither before nor after, and the layering test pins that no production
package imports anything under `tests/`.

Three of the folds the plan named did not happen, each for a reason the import graph gives:

- `engines → analysis` is a cycle. `engines` imports `analysis` and `smt`, and `smt` imports
  `analysis`; folding the registry into `analysis` would make `analysis` import `smt`, which
  imports it. `engines` stays as the leaf that links the engines to the framework.
- `envvar → model` is a cycle too: `runtime` imports `envvar` (the tolerated edge the layering
  test lists), and `model` imports `runtime`. `project → model` was left on ownership: `model` is
  the workspace, with no filesystem or input-discovery surface, and `project` is the command
  line's input discovery, used by `cmd/sysml` and `repl` only. Both stay beside `model` in the
  workspace layer.
- `enginewire → analysis` is not a package move. Eight of the wire's types — `Question`,
  `Model`, `Result`, `Budget`, `Bound`, `Witness`, `Input`, `Description` — carry the names of
  the framework's own types in `analysis`, deliberately: the wire's vocabulary is the external
  engine protocol's, not the framework's, and it is what the schema test and the stand-in engine
  under `testdata/` speak. Folding would rename the protocol to fit beside the framework, so
  `analysis/enginewire` stays a package of its own, and the layering test keeps its row and its
  `export` edge.

Measured at `develop` `b270ebbc9` before and with the eleven pull requests applied:
`go list -deps ./cmd/sysml` 367 → 361; packages under `internal/` 60 → 52; directories under
`internal/` 100 → 92, entries at the top 11 → 8 (`fsutil`, `fixtures` and `stressmodel` gone)
and under `core/` 44 → 40. The remaining distance to the target's 45 is the three packages
above and `passes` split by domain, which P3 records as still to do.

The pull requests land in this order, each cut from the one before it except where
said: #411 → #415 → #418 → #419 → #430 → #431 → #420 → #426 → #427 → #422, and then this
document's update; #417 is cut from `develop` and merges anywhere in the sequence.

## P5 — a runtime-free translation module (landed)

Three pull requests, each stacked on the one before (#412, #421, #423, all `v0.9.0`):

1. `analysis → export`: the `graphs:1` and `sources` forms an external engine receives —
   `GraphsVersion`, `Graphs`, `GraphsOf`, `MarshalGraphs`, `Sources`, `SourcesOf` and their
   refusals — live in `internal/exec/analysis/modelform`, in the execution layer, with a golden
   per graph kind pinning the emitted bytes. `export` keeps `ToRDF` and `ToSysML` and names no
   runtime type: `go list -deps ./internal/translate/export` (141 → 135 packages) lists neither
   `runtime` nor `lower`, so the audit of `graphs_*.go` had nothing left to move.
2. One XMI reader: `internal/translate/xmi` is the generic XMI 2.5 element tree (moved from the
   tooling module, where the fUML and PSSM referees still import it), and
   `internal/translate/xmi/sysmlv1` is the SysML v1 interpretation `migrate` reads — stereotype
   applications, href proxies, MagicDraw archives — as a walk over that tree rather than a
   second parser. The one reader rejects an `xmi:id` declared twice, as the referees' reader
   always had.
3. The layering test pins `analysis → export`, `export → runtime` and `export → lower` as
   removed edges.

## P6 — the layer directories (landed)

Every package under `internal/` sits in one of the nine layer directories of the target —
`syntax`, `semantic`, `ir`, `check`, `exec`, `translate`, `doc`, `workspace`, `frontend` — and
the layering test names every layer with the layers it may import; `internal/core/` is gone.
The item was written above as one pull request; it landed as a stack of nine, one directory per
pull request in the table's order (#440 syntax, #441 semantic, #442 ir, #443 check, #444
exec, #445 translate, #446 doc, #447 workspace, #448 frontend), each based on the one before it and
rewriting only the import paths its own move forces, root module and `tools/` module alike,
followed by this documentation pull request. Every package keeps its last path element; nothing
was renamed, merged or split, and no behavior changed. Three packages the target table did not
name are placed by their imports: `highlight` and `query` under `semantic`, `view` under `ir`;
`analysis/enginewire` stays nested under `exec/analysis`. The one edit beyond paths is
`semantic/query`, which declares the three namespace IRIs its OSLC prefix map needs rather than
importing `translate/rdf`, so the semantic layer no longer reaches translation; the layering test
pins that edge as removed. The edges the test tolerates are the seven `develop` carried into the
stack, path-rewritten, and `exec/runtime` still receives its parser and argument typer from the
caller.

Measured at `refactor/layer-frontend` `e0ecd2069` against `develop` `659391162`:
`go list ./internal/...` 59 packages before and after; `internal/` is 108 directories
(was 100); `go list -deps ./cmd/sysml` 368 before and after; 9006 `Test`
functions and <OK> packages reporting `ok` before and after; no shipped binary links `tests/`,
`stressmodel` or `fixtures`. The `examples` digest of the pilot differential and the errata
registry digest of the pilot baselines moved because the self-model's `goPackage` strings and
`libs/errata`'s `LibraryRoot` embed package paths; no count moved.

## P7 — an execution-owned IR (in part landed)

Give `lower`'s graphs their own node identities (an opaque id with the originating `ast.Node`
kept for diagnostics), lower expressions once rather than interpreting the tree in two
evaluators, and move `calcShape` lowering from `runtime` into `lower`. This is the item that
creates a layer between the syntax tree and the instances; it is feature-sized work under
`AGENTS.md` §8 and goes last, when the graph the layering test guards is otherwise clean.

**In part landed; the rest is open, last in the track.** Steps 1–6 of the design record's
migration stack (#2137, #2144, #2145, #2146, #2156, #2212, #2218, #2225, #2249, #2252) and 7a–7f
of step 7 (#2253, #2257, #2264, #2335, #2982, #2983) are merged into `develop` and in use:
`internal/ir/program` holds the graph-local ids, `Origin` and the lowered calc and expression
records, and the layering test forbids it the syntax tree; `lower.ToCalc` builds the
`program.Calc` the runtime holds (`calc_usage.go`), so calc lowering is in `lower`; the
evaluator and the calc compiler read lowered expressions
(`tests/hygiene/runtime_evaluator_test.go` keeps `eval.go` and `compile.go` off
`internal/syntax/ast`); `exec/smt`, `exec/solve`, `exec/analysis/modelform` and `exec/sweep`
no longer import the tree (`tests/hygiene/layering_test.go`); the debugger, the gRPC
session, the REPL and the document query read a run and its graphs by id; and the code
generator and the step-multiplicity check read a flow by id.

Three steps remain, in the design record's order (`docs/internals/execution-ir-design.md`, #451):

- **8** — the tree fields leave the graphs (`lower/action_graph.go` still carries its nodes
  beside the ids) and the layering test forbids `exec/runtime` the syntax tree, which the rest
  of that package still imports.
- **9** — the canonical form and `GraphID`, whose encoder is not written (`program/program.go`).
- **10** — the workspace graph cache and breakpoint re-anchoring by `Origin.Path`.

It ranks last in the track and behind every other open item because step 8 is a
restructuring of the executor's internals: no model evaluates, executes or reports differently
once it is done. Only the last two reach a user, and both wait on it: step 9 makes
restoring a snapshot against a graph it was not taken from a typed error, and step 10 lets a
debug session continue across an edit with its breakpoints re-anchored, where an edit to what
the session reads ends it today (`frontend/lsp/debug.go`).

# Suggested sequencing

Two orders, because there are two kinds of item. The **track-local** orders say where to start
inside a track; the **cross-cutting** order says which tracks' first items go first when a session
must choose. The order agreed at the `v0.8.0` baseline had Track I's packages first, D2 and D1,
X8's harnesses, Track B and the embedded target after them; D2 and D1 landed (#509), Track I's
Julia and MATLAB packages landed (#591), and `v0.9.0` and `v0.9.1` shipped both, so both orders
below are rewritten around what remains.

The pull requests the earlier refreshes listed here as open or in progress have all merged or
been superseded; what is open against `develop` now is listed under *What remains open*, and
only #2910 there touches a roadmap item.

## What `v0.9.0` and `v0.9.1` released

Everything the previous baseline listed as unreleased is in a tag. By track, with the pull
requests the tracks cite; the two closed-work summaries at the top of the page list the rest.

- **Track E** — complete since `v0.9.0`: E1 (#335, #352), E2 (#362), E4 (#465), E7 (#468, #491,
  #492), E8 (#493) landed; E3 and E5 closed by record. The PSSM referee reads 60 `pass` / 12
  `fail` / 30 `not-expressible` / 1 `differs-by-design` at `v0.9.1`, every `fail` attributed and
  none a runtime gap; #525 drew *Terminate 002*'s last trace.
- **Track Q** — complete: Q2's query side (#267, #289, #293) and Q3 (#359), `v0.9.0`.
- **Track A** — complete: A7 (#263) and A4 (#296), with modeled randomness beside A3 (#344),
  `v0.9.0`.
- **Track L** — complete: L7 (#292) and L8 (#505), `v0.9.0`.
- **Track D** — D1 and D2 (#509), D7's reference links (#507), D11 (#523) and its normative
  families (#539, #545, #550, #559) in `v0.9.0`; the normative export series (#655, #668, #682,
  #689, #691, #692, #705, #707, #708, #715–#717) in `v0.9.1`. D3's Flexo harness reads 505 of 582 properties delivered; D8, D10 and D13 remain.
- **Track W** — W3's rasterization and export (#356) and the richer DOT and PlantUML shapes and
  compartments (#560, #589, #623).
- **Track I** — the Julia and MATLAB/Octave packages (#591), and the Node, Java and Rust clients
  published from the core tag (#735, #738, #739).
- **Track P** — P1–P6 and P7's design record (#451), `v0.9.0`.
- **Proposed** — the PDF path onto the HTML backend (#358), the fUML referee (#319, #321, #334,
  #413), the MTIP layout augment (#538, #546), the large-model design's first three steps (#316,
  #312, #309, #621, #637) and behavioral editing's insertion operations (#609, #611, #616, #659, #677–#681,
  #690, #698, #700).
- **Release follow-through** — R2's three registries (#735, #738, #739), R4's wizard (#350), the
  rehearsal (#743) and the provenance attestation (#606).

## What `v0.9.2`, `v0.10.0`, `v0.10.1` and `v0.11.0` released

The same pattern for the four tags since, by track with the pull requests the tracks cite; the
entry counts are `CHANGELOG.md`'s sections, which are the tags' content.

- **`v0.9.2`** (2026-10-05; 27 entries) — a release branch assembled on `main` from `develop`'s
  fixes: the export's `first a then b` owning its connector ends (#761, Track D), uniqueness and
  constancy conformance of an implicit subsetting (#748, Track V), the migrator's orthogonal
  initial (#763, D13), the `elementId` query (#747), the service's `Convert` id form, the
  metamodel table at version 20250201, stamped Rust digests and the wheel's digest verification
  (Release follow-through), and the Windows MSI hotfixes (#752, #753, #930, #931).
- **`v0.10.0`** (2026-10-08 by the changelog, tagged 2026-10-11; 336 entries: 94 added, 74
  changed, 154 fixed, 10 performance, 1 deprecated, 1 removed, 2 security) — **Track L**: L3
  (#830), L4 (#821), L5 (#818). **Track D**: the `-migrate` verb with the `Migrate` RPC and its
  report (#768, D13) and `-portable`. **Track I**: the Java client's parity (#762), the wire
  contract (#848, I1), the Jupyter kernel (#978, #988, #1003; I7), the WebAssembly builds, the
  browser client and their budgets (#772, #787, #870, #872, #875, #888, #970, #975; I8). **Track
  W**: typed ports on the interconnection view (#757), the panel's orthogonal re-routing and
  ports (#883, #890; W5). **Track T**: the pinned extension libraries (#881). **Release
  follow-through**: the nightly client snapshots (#949), the stamped Node and Java digests
  (#951), the nightly JupyterLab wheel (#1016), the install and packaging audit (#1070), the
  Cameo plugin as OpenSysML MDK (#759) and the SysON packaging (#483). Beside the tracks,
  `CHANGELOG.md` **0.10.0** carries unbounded `Integer`s, the agent skills under
  `packaging/agent-skills/`, the `-tags sysml_re` production build and the `GeneralView`
  filters.
- **`v0.10.1`** (2026-10-14 by the changelog, tagged 2026-10-15; 31 entries: 1 added, 4 changed,
  26 fixed) — the hotfix release #1143: the migrator's layout for association and connector
  ends, the `export` race shard's timeout, the client suites accepting a release that pins the
  Jupyter kernel digests, the `0.10.1` against `0.10.0` performance record (T1); and the
  WebAssembly size-budget hotfix #1185 the tag sits on (I8).
- **`v0.11.0`** (2026-10-23; 336 entries: 77 added, 75 changed, 184 fixed) — **Track I**:
  `sysml-mcp` (#1097, #1098, #1099, #1100, #1103, #1140, #1269, #1273, #1274, #1275, #1373; I6),
  the WebAssembly package's site assets and the homepage on the module (#1189, #1230), the
  `sysml-core` and `sysml-syntax` budgets and the gate's timeout (#1278, #1283, #1334). **Track
  D**: the metaclass graph (#1259, D8), the standard library into Flexo (#1265, D3), the
  specification examples as a round-trip oracle (#1302), the layered API JSON derived properties
  (#1232). **Track L**: the library and prefix sweep gate (#1244). **Track W**: the panel's
  navigation, related elements, neighbourhood relations, routing pop-out, drop menu, mid-drag
  routing and automatic compartment folding (#1316, #1317, #1318, #1320, #1330, #1336, #1421;
  W5). **Track V**: the census triage (#1303). **Track T**: the LLM benchmark (#1248, #1300),
  the extension libraries' upstream workflow (#1299), the performance records (#1015, #1221,
  #1337, #1371, #1400, #1445). **Release follow-through**: pull-request CI in two tiers
  (`CHANGELOG.md` **0.11.0**), the container image (#1258), the install action's validation
  (#1234), the rehearsal under the tag (#1443), the nightly `.vsix` version (#1290). Beside the
  tracks: the project is named OpenSysML MDK, and the SonarCloud findings were worked off package
  by package (#1339–#1346, #1428–#1434).

## What `v0.12.0`, `v0.12.1` and `v0.13.0` released

The same pattern for the three tags since, by track with the pull requests the tracks cite; the
entry counts are `CHANGELOG.md`'s sections, which are the tags' content.

- **`v0.12.0`** (2026-11-03; 338 entries: 75 added, 70 changed, 185 fixed, 4 removed, 4
  security) — **Track I**: client parity for Node, Rust, Julia and MATLAB (#1753, #1756, #1757,
  #1758, #1768, #1772) and the parity page that states it (#1759); the MCP toolkit's UTF-16
  columns (#1488) and the runner's second npm name (#1450). **Track Q**: Q5 whole — Markdown and
  AsciiDoc prose bodies (#1453, #1454), the AsciiDoc output form (#1451), values read into prose
  (#1476) and headings opening sections (#1502). **Track W**: the `drawio` form with in-process
  routing, and an edited draw.io file read back as `DiagramLayout` edits (#1679, #1695; W6); the
  panel's collapsed ports and sized children (#1458, #1480; W5). **Track D**: a conjugated port's
  subsetting in the RDF form (#1485), `sysml -metamodel-table` (#1609). **Track E** (closed, but
  the runtime moved): running occurrences as members (#1464), loop-body performances (#1481),
  `satisfy … by` an expression (#1466), implicit specializations' runtime objects (#1492).
  **Track T**: the `0.12.0` against `0.11.0` performance record. **Release follow-through**: an
  SPDX bill of materials per asset (#1592, #1596), a dependency audit that fails CI on a finding
  (#1593), the security policy (#1469, #1591), bearer-token authentication on `sysml-grpc` and in
  every client, the Maven Central publish wait (#1449), the Slack announcement (#1463, #1482).
  Beside the tracks: the QVTS outcome record and examples (#1574, #1822), workspace imports
  (#1441), and the SonarCloud refactors and security findings (#1486, #1487, #1489–#1491,
  #1494–#1500).
- **`v0.12.1`** (2026-11-05; 14 entries: 3 changed, 11 fixed) — the hotfix release #1949 on
  `main`, with the pin of `v0.12.0` (#1897).
- **`v0.13.0`** (2026-11-24 by the changelog, tagged 2026-11-25; 533 entries: 69 added, 75
  changed, 328 fixed, 52 performance, 9 security) — **Track I**: `GetElementProperties`, an
  element's metamodel properties by their specification names (#2042), bound in the clients with
  symbol members, instance paths and exploration coverage (#2041, #2073, #2087); `sysml-mcp`'s
  API keys and tool scopes (`CHANGELOG.md` **0.13.0**), OpenID sign-on (#2107) and a workspace
  per principal (#2461); an Emacs package (#2015). **Track N**: exact Integers of any size and Strings, collections and functions
  kept in closures and records in the C target (#2312, #2296; N2.1). **Track D**: the Flexo
  statement re-recorded with the named library members (#1915; D3), and the API element form's
  derived properties of the kernel, imports and inherited members (`CHANGELOG.md` **0.13.0**).
  **Track Q**: a document query written in place of a name on every surface (#2026), every query
  surface writing its answer as a `QVTS::QueryResult` view (#2116). **Track W**: perform-action
  swimlanes (#2301), the §8.2.3 annotation nodes and view frame, and the graphical-notation
  census (`CHANGELOG.md` **0.13.0**). **Track A**: state-space dynamics connected by a flow and
  zero crossings located inside the step (#2285, #2295); coordinate frames as `Value` arms
  (#2396). **Track T**: the NPR 7123.1D library and its pass (#1928), the cross-MDK conformance
  suite as a daily advisory ratchet ([hideo-suite.md](hideo-suite.md)). **Release
  follow-through**: the `.vsix`, the Cameo plugin and the SysON plugin as release assets, the
  TextMate grammars published to their own repository (#1906), both plugins publishing a project
  to a SysML v2 API server (#2382, #2405). Beside the tracks: 52 performance entries, and
  `tests/hygiene` holding the CI images, the toolchain and the tool pins together.

## What remains open

The open items, by track, with the item that gates each where one does. Tracks F, S, E, L, Q, A, W
and P (but P7's remaining steps) are closed; every pull request the previous refresh listed as open
against `develop` has merged and shipped, but #1477, closed for #1502.

- **Track I** — the R package (I3, not started); the C client (I4, not started); the .NET
  client's first NuGet publication, which the next tag
  makes (I9, #2852); and the cells [client-parity.md](../reference/client-parity.md) states *not
  bound*, worked per client as a program needs them. Client parity itself is closed.
- **Track X** — closed. X7's native set, collection and tensor layouts landed, the tensor with
  N2.1's quantities and units, and X8 is closed: both harness halves are in place, the RDF
  expression-tree round trip in #2967.
- **Track N** — N2.1's remainder (a record or a quantity as a compiled calc's parameter or a
  record as its result, exact Rational magnitudes, the quantity and tensor forms
  [native-compilation.md](native-compilation.md) refuses, the remaining collection kinds), N2.3 (the rest of the library), N2.4 (the C ABI),
  N2.5 (packaging) and the whole-model phases.
- **Track D** — D8's instance-graph profile and ontology modules, D10's write-through, D13's
  items 1, 3 and 4 (units, re-migration identity, the measurement that lifts the notice).
  Nothing moved in the three since the previous refresh.
- **Track V** — nothing open: the 42 constraints the specifications state, no pilot validator
  names and nothing computed at `v0.13.0` are all implemented (443 of 449, 6 deliberate). The
  census's 46 *unknown* rows are closed by record.
- **Track T** — nothing open: T1's `0.13.0` performance record landed in #2974.
- **Track P** — P7's remaining steps, 8 through 10 of its design record (#451); the earlier
  steps are merged. Last in its track and behind every other open item.
- **Tracks M, B** — as the tracks state them; no code has landed in either.
- **Release follow-through** — R2's first NuGet publication and the Julia, MATLAB and R
  registries; R3 (a real Mac), R4 (the SignPath application), R5 (a marketplace publisher), each
  account- or hardware-gated. R2's Maven Central check and R5's `.vsix` on the release are done.
- **Proposed** — the large-model design's fourth step (one definition with many occurrences, not
  started); behavioral editing's in-place rewriting (not started); naming activity and state
  nodes so a migrated view can expose them (the MTIP augment's follow-up).
- **Open against `develop`** — model authoring on a draw.io import (#2910), which extends W6's
  import; and, touching no roadmap item, the element form and the semantic model (#2780, #2804,
  #2849, #2851, #2864, #2872, #2878, #2902), the runtime and its tests (#2869, #2906, #2907),
  the service's instance graph, symbol facts and positional ids (#2895, #2913, #2914), view
  naming (#2904), migration-report acceptance checks (#2899, a draft), the WebAssembly budgets
  (#2912) and CI (#2896, #2905, #2909, #2911) — twenty-two, seven of which no longer merge
  cleanly onto `develop` (#2780, #2804, #2851, #2864, #2872, #2878, #2895).

## Cross-cutting order

The previous order's step 1 opened with client parity, which landed in `v0.12.0`; nothing else
in the six steps has started, so the order stands with that step shortened.

1. **Track I: I3's R package, then I4's client** — the R package first, replaying `conformance/`
   as Julia and MATLAB do; then the C client over `libcurl`. The C *ABI* half of I4 is not
   here — it is step 6.
2. **X7's native layout (landed)** — the tensor's native layout with N2.1's quantities, after
   the set's. X8's round trip over every RDF expression-tree form landed (#2967), so every later
   expression item is measured.
3. **D13's items 1, 3 and 4, then D8's instance profile** — the migration's units (L5's symbol
   table is in place), stable re-migration identity over the element identity annotations, then
   the TMT re-measurement that lifts its notice; the instance-graph profile over the metaclass
   graph once D1 and D2's standard vocabulary is what it profiles.
4. **B1, then B2** — the binding vocabulary, then the provider contract in the runtime and Go
   API. Neither depends on anything outstanding and both touch only the metadata library (now
   maintained upstream, T3), one pass and the runtime's dispatch, so they can run beside steps
   1–3; B1 needs its design record before code. **B3** follows the transport decision, and
   **B4**/**B5** come whenever a model needs them.
5. **M1, then M1L, then M2 (with N2.6)** — the closed behavior IR and its schemas, then the Lean
   model of the IR and its replay checker in the new repository, then the state and action C
   backend over static tables. Embedded behavior compilation depends on the closed IR; the native
   track's action and state phases start from the same IR rather than a second one; M2's
   three-legged differential cannot be stated before M1L's checker exists. M3 and M5 prove it;
   M6 last.
6. **The shared C ABI** — N2.4 / I4 / M4 designed once, after M1 fixes what an embedded entry
   point looks like (N2.2, the budget, has landed and no longer gates it), so a stable
   native/embedded calling contract exists to design against rather than three.

Beside the order, whenever a session has room: N2.1's remainder, the large-model design's fourth
step, behavioral editing's in-place rewriting, and the open pull requests above to review. The
next release cuts from
`develop`, which carries 309 fragments under `changes/unreleased/` past `v0.13.0` (62 added, 34
changed, 205 fixed, 2 performance, 6 security) and will be the first to publish the .NET client;
which segment it bumps is the release checklist's decision, recorded there (`CONTRIBUTING.md`
§ Versioning).

## Track-local orders

- **Release follow-through.** **R1** is done and **R6** landed; **R2**'s four registries are
  live from the core tag and confirmed at 0.13.0, with NuGet's first publication to confirm on
  the next tag and the Julia, MATLAB and R registries to come with I3; **R3** as a real Mac
  appears; **R5**'s `.vsix` is on the release and its marketplace listing waits on a publisher
  account; **R4**'s Windows path builds on every tag and waits on the SignPath application, its
  macOS half on an Apple Developer account. None gates the others or anything below.
- **Track L.** L3–L8 landed and #1244 gates them. Nothing remains in the track; its census moves
  with the runtime, adjudicated per change.
- **Track N.** N2.1's remainder first — a quantity and a record across the compiled calc's
  boundary, quantities and units having landed with X7's tensor — since compiling an analysis case and the differential's record and
  constructor coverage both need it; N2.2 (the budget) landed, so N2.4 waits only on M1; N2.3
  tracks L4 package by package; N2.6's actions and states are Track M's M1/M2.
- **Track D.** Both ratchets read 853 of 897 stable with 7 whitespace-only and 37 refused at the
  parser, every refusal a specification example, no unwritable and no graph-diff case. **D1**,
  **D2**, **D7**, **D9.1**, **D9.2**, **D11** and **D12** are done, **D3** is measured and
  **D13**'s verb and report and **D8**'s metaclass graph landed; **D8**'s instance profile,
  **D10** and **D13**'s items 1, 3 and 4 remain, in the order they list — step 3 above.
- **Track F, S, E.** Closed. `known_failures.txt` has no line; the region-order choice points
  are recorded; E3 and E5 are closed by record and no work follows them.
- **Track X.** X2–X6, X7's values and X8 whole landed: its typing, the pilot differential and
  the round trip over every RDF expression-tree form (#2967), and X7's native tensor layout
  with the quantities it needs. Nothing remains in the track.
- **Track A, Q.** Closed: A7, A4 and A8 and Q2's query side, Q3 and Q5 all landed, Q5 whole in
  `v0.12.0`.
- **Track V.** Closed: none of the 449 specification-stated constraints is not implemented,
  and the census's 46 *unknown* rows are closed by record.
- **Track I.** The R package, then the C client — step 1 above. Client parity
  and I6–I8 are closed, I2's Python remainder and I5 are withdrawn, and I9 waits only on the
  next tag's NuGet publication.
- **Track B.** B1, B2, then B3 — step 4 above; B4's file and HTTP providers whenever asked, its
  Flexo provider unblocked since D9.2 landed; B5 with Q1.
- **Track W.** W1–W6 are released; the one open pull request is #2910, model authoring on a
  draw.io import (W6).
- **Track T.** T1's `0.13.0` record landed in #2974; every other record is regenerated by its
  tool when its subject moves.
- **Track P.** P1–P6 landed. P7's remaining steps (8, 9, 10), last, in the order its
  design record (#451) gives them.
- **Track M.** Entirely given by the cross-cutting order above; M1L is the one item whose
  deliverable is mostly in another repository, and it gates M2's differential.
