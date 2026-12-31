# Test suites and gates review

Area: `tests/**` (all suites: codegen, corpus, diagnostics, export, fixtures, fmi, grpc, hygiene,
identity, kpar, migrate, model, ontology, parser, perf, queryplan, qvts, reposync, resolve, scripts,
semantics, stressmodel, suggest, testutil, wasm), plus the corpus gate mechanism, expectations/
ratchets, golden files, hygiene rules, size caps, test isolation/cleanup/env handling, and test
effectiveness (silent skips, GATE NOT RUN banners, require variables, allowlists, benchmark
correctness). Language bindings (`client/*`) and production code fixes are out of scope.

All reproducers live under `review/repros/tests/`; see `review/repros/tests/README.md` for the
index with exact run commands and expected output/exit status. The repository's tracked files were
not modified.

## Coverage summary

- 463 Go files / 112,530 lines under `tests/`, 2,371 files, ~22 MiB; ~1,925 top-level `Test*`
  functions and ~57 benchmarks.
- Read in depth: the shared corpus gate (`tests/corpus/corpus_gate_test.go`), corpus expectations
  and ratchets (training, pilot, spec-examples, PSSM, construct-cover, round-trip, element-properties
  agreement), `tests/testutil/{gobuild,corpussubset,testbudget,constructcover,enginecontract,graphcmp}`,
  the hygiene suite (`size_test.go`, `require_variables_test.go`, `test_budget_test.go`,
  `gate_runner_test.go`, `race_shards_test.go`, `build_tags_test.go`, `layering/imports/export`,
  workflow/release tests), golden/negative harnesses (`tests/parser`, `tests/export`,
  `tests/migrate`, `tests/qvts`), gRPC conformance driver, perf benchmarks, FMI/identity/wasm skip
  paths, and the opt-in corpus gates in `tests/model`.
- Ran the Definition-of-Done build/vet/format gates and targeted suites (not the multi-hour full
  `-race` suite); see Commands run and Verification under each finding.

## Findings

### 1. High — `TestExamplesSweepCorpora` fails when the non-pilot corpora are absent (including a fresh checkout)

- **Confidence:** confirmed
- **Location:** `tests/corpus/examples_sweep_test.go:363-365` (context `:239-379`,
  `tests/corpus/roundtrip_test.go:129-143`)
- **What/Where:** `TestExamplesSweepCorpora` / `examplesSweep(t, sweepCorpora)` announces
  per-root `GATE NOT RUN` banners for absent corpus downloads and defers the per-file round-trip
  ratchets, but then unconditionally executes:
  `if total.converted == 0 || total.elements == 0 { t.Errorf("no example converts to api-json ...") }`.
  `total.converted` and `total.elements` are incremented only for non-pilot models in
  `sweepProperties` (`tests/corpus/examples_sweep_test.go:402-409` explicitly excludes
  `pilot-corpora/`). A fresh checkout (no corpora downloaded) or a checkout with only the pilot
  corpora (the state of this working tree) therefore has `converted == 0` and fails.
- **Impact / why it matters:** Every other corpus gate skips locally when the corpus is absent and
  only fails when the corresponding `OPENSYSML_REQUIRE_*` variable is set. This test instead fails
  on a clean or partially provisioned checkout, so `go test ./...` does not satisfy the stated
  Definition of Done without all three downloaded OMG corpora, and the failure message contradicts
  the GATE NOT RUN banner printed immediately before it. In CI with all corpora mounted, the
  conversion floor is meaningful, so the fix must preserve a non-vacuous check there.
- **Evidence:** `go test -count=1 ./tests/corpus -run '^TestExamplesSweepCorpora$' -v` (113.50s):
  ```
  !!! GATE NOT RUN: the round-trip ratchets of TestExamplesSweepCorpora SKIPPED - ../../examples/sysml-v2-training is missing.
  ... (spec-examples/kerml and spec-examples/sysml likewise)
      examples_sweep_test.go:359: 185 models checked
      examples_sweep_test.go:364: no example converts to api-json (0 models, 0 elements)
      examples_sweep_test.go:366: 0 of 0 examples convert; 0 elements, 0 (element, property) pairs agree
      examples_sweep_test.go:374: round-trip ratchets not checked: a corpus is absent
  --- FAIL: TestExamplesSweepCorpora (113.50s)
  ```
  Contrast `TestExamplesSweepCommitted`, which passed in 140.27s on the same tree: 71/71 examples
  convert; both round-trip ratchets 71/71 stable; 1,736,386 property pairs agree; 847 disagreement
  classes.
- **Reproduction:** `bash review/repros/tests/corpus_sweep_partial.sh` (runs the test command above;
  precondition: `examples/sysml-v2-training` and `examples/spec-examples` absent, as in this
  checkout; expected exit 1 with the failure above). See `review/repros/tests/README.md`.
- **Verification:** Reproducer script run; exit status 1, output `no example converts to api-json
  (0 models, 0 elements)` / `--- FAIL: TestExamplesSweepCorpora` as expected (verified; ~2 minutes).
- **Suggested fix direction:** Only assert the conversion/element floor for a sweep that actually
  iterates non-pilot corpora: count non-pilot wanted models loaded and return/skip (after
  announcing) when that count is zero, or guard the assertion with a flag set when a non-pilot
  corpus root is present and visited. When all required corpora are present, retain a non-vacuous
  assertion (e.g. expected minimum converted/elements or expected corpus counts) and add a test for
  the absent-corpora path.

### 2. Medium — Size-cap allowlist ratchet permits stale entries and lets allowlisted files grow into undocumented slack

- **Confidence:** confirmed
- **Location:** `tests/hygiene/size_test.go:31-44`, `:152-159`
- **What/Where:** `oversizeTestFiles` is documented as recording each file "at its current size"
  (`:21`), and `ratchet` fails a listed file that grows beyond `entry.size` or falls to/below the
  cap, but it has no branch for `listed && size < entry.size`. A file that shrinks leaves its stale
  recorded size in the allowlist, and the file can then grow back into that slack without failing.
- **Impact / why it matters:** The size cap ratchet is less strict than its contract: 8 of 12
  allowlist entries already have stale sizes, giving 3–92 lines of unreported growth headroom on
  exactly the largest test files the cap is supposed to bound (e.g. `tests/export/export_test.go`,
  `internal/exec/runtime/classifier_behavior_test.go`). The allowlist also misstates current sizes.
- **Evidence:** `python3 review/repros/tests/stale_size_allowlist.py`:
  ```
  tests/export/export_test.go: recorded 4258, actual 4241 (slack 17 lines)
  internal/exec/runtime/classifier_behavior_test.go: recorded 3442, actual 3350 (slack 92 lines)
  internal/exec/runtime/classify_test.go: recorded 2720, actual 2686 (slack 34 lines)
  internal/exec/runtime/conformance_test.go: recorded 2714, actual 2708 (slack 6 lines)
  tests/migrate/behavior_more_test.go: recorded 2465, actual 2441 (slack 24 lines)
  internal/frontend/lsp/debug_test.go: recorded 2127, actual 2105 (slack 22 lines)
  internal/doc/queryexec/execute_test.go: recorded 2114, actual 2079 (slack 35 lines)
  internal/exec/runtime/debug_api_test.go: recorded 2094, actual 2091 (slack 3 lines)
  8 stale allowlist entries
  ```
  `TestTestFilesStayUnderTheLineCap` passes despite these mismatches.
- **Reproduction:** `python3 review/repros/tests/stale_size_allowlist.py` (expected exit 1 when
  stale entries exist). See README.
- **Verification:** Reproducer run; exit status 1, 8 stale entries printed as above.
- **Suggested fix direction:** Flag `listed && size < entry.size` (or require exact equality with
  the recorded size) so neither shrink nor growth silently moves away from the entry; update the 8
  entries to their actual sizes.

### 3. Medium — Require-variable semantics are untrimmed and treat any non-empty value as truthy, diverging from AGENTS §11.5 and the .NET client

- **Confidence:** confirmed (behavior); policy conflict confirmed against `AGENTS.md` §11.5 and
  `client/dotnet/test/OpenMBEE.OpenSysML.Tests/SolverGate.cs:31-45`
- **Location:** `tests/corpus/corpus_gate_test.go:92-96`, `tests/corpus/roundtrip_test.go:131-136`,
  `tests/fmi/reference_fmus_test.go:56-72`, `tests/export/api_json_normative_schema_test.go:276-278`,
  `tests/hygiene/require_variables_test.go:12-30` (and the other `tests/` / `internal/` Go gates
  reading `os.Getenv("OPENSYSML_REQUIRE_...") != ""`).
- **What/Where:** `AGENTS.md` §11.5 states "A require variable either fails or is not a gate.
  Accept common truthy spellings, trim whitespace, and fail on an absent corpus when the variable is
  set." The Go gates compare `os.Getenv(...) != ""` without trimming; and
  `TestRequireVariablesAreSetOrUnset` enforces the opposite policy ("any non-empty value requires",
  while forbidding comparisons to `"1"`). Thus whitespace-only `" "` and falsey spellings
  `"0"`/`"false"` require a gate in Go, while the repository's .NET `SolverGate.Required` trims and
  treats `0`/`false`/`no` as off (and `.github/workflows/pr.yml:2145` sets
  `OPENSYSML_REQUIRE_SMT: "0"` relying on that .NET semantics).
- **Impact / why it matters:** A developer with `OPENSYSML_REQUIRE_*=0` or `=false` (or a
  whitespace-polluted environment/CI file) gets hard failures for absent optional tools/corpora
  instead of local skips, and the same variable has different meanings across Go and .NET surfaces.
  The hygiene test codifies the divergent semantics, so a fix requires changing both the helper
  policy and its test.
- **Evidence:** `bash review/repros/tests/require_var_whitespace.sh` (training corpus absent here):
  ```
  === OPENSYSML_REQUIRE_TRAINING_CORPUS=\  ===
  --- FAIL: TestTrainingExamplesSemanticErrors (0.00s)
      training_examples_test.go:33: OPENSYSML_REQUIRE_TRAINING_CORPUS=  but ../../examples/sysml-v2-training is missing: ...
  exit status: 1
  === OPENSYSML_REQUIRE_TRAINING_CORPUS=0 ===
  ... exit status: 1
  === OPENSYSML_REQUIRE_TRAINING_CORPUS=false ===
  ... exit status: 1
  DEFECT CONFIRMED: whitespace/'0'/'false' all fail the gate as if required
  ```
- **Reproduction:** `bash review/repros/tests/require_var_whitespace.sh` (expected exit 1).
  Precondition: training corpus absent, true in this checkout. See README.
- **Verification:** Reproducer run; exit status 1; all three non-truthy values produced `FAIL` with
  `exit status: 1` as expected.
- **Suggested fix direction:** Add one shared helper (e.g. under `tests/testutil`) that trims the
  value and parses truthy/falsey spellings (`1/true/yes/on` vs unset/whitespace/`0/false/no/off`);
  use it for every `OPENSYSML_REQUIRE_*` gate (corpus, roundtrip, FMI, normative schema, wasm,
  identity, model, internal gates). Rewrite `TestRequireVariablesAreSetOrUnset` to require the
  shared helper rather than forbidding all value comparisons, and keep `pr.yml:2145` consistent.

### 4. Medium — Several opt-in gates skip silently under default `go test` output (no `GATE NOT RUN` banner)

- **Confidence:** confirmed
- **Location:** `tests/export/api_json_normative_schema_test.go:271-280`,
  `tests/fmi/reference_fmus_test.go:56-72`, `tests/model/incremental_test.go:478-482`,
  `tests/model/interface_record_test.go:263-267` (also optional-tool skips:
  `tests/migrate/ape_reference_model_test.go:21-22`,
  `tests/migrate/table_figures_test.go:298-303`, `tests/grpc/conformance_test.go:1705-1713`).
  Contrast the banner contract in `tests/corpus/corpus_gate_test.go:92-104`,
  `tests/corpus/roundtrip_test.go:131-143`, `tests/identity/pilot_library_xmi_test.go:178-186`,
  `tests/wasm/wasm_run_test.go:46-55`.
- **What/Where:** `AGENTS.md` §11.5 warns "A green suite can be misleading. Check for 'GATE NOT RUN'
  banners, silent skips...". The corpus/wasm/identity gates print a stderr banner naming the skipped
  gate and fetch command; the normative OMG JSON schema gate and FMI gate (both backed by required
  CI variables) only call `t.Skip` (or `t.Skipf`), which default `go test` output suppresses. The
  model corpus replay gates likewise call `t.Skipf` with only the path.
- **Impact / why it matters:** A developer running `go test ./...` sees `ok` in 0.02–0.3s with no
  indication that `TestAPIJSONNormativeSchema*`, `TestReferenceFMUs*`, `TestReferenceFMUArrays`,
  `TestIncrementalEqualsFreshCorpora`, and `TestInterfaceRecordDifferentialCorpora` never executed.
  This defeats the project's stated defense against misleading green suites.
- **Evidence:** `bash review/repros/tests/silent_skips.sh`:
  ```
  --- normative schema gate (SysML.json absent) ---
  ok   github.com/Open-MBEE/OpenSysML/tests/export 0.049s
  --- FMI gate (fmpy absent) ---
  ok   github.com/Open-MBEE/OpenSysML/tests/fmi 0.561s
  --- verbose FMI skip reason ---
      reference_fmus_test.go:152: fmpy not installed (pip install opensysml[fmi])
  --- SKIP: TestReferenceFMUs (0.20s)
      reference_fmus_test.go:252: fmpy not installed (pip install opensysml[fmi])
  --- SKIP: TestReferenceFMUArrays (0.18s)
  DEFECT CONFIRMED: both gates report ok with no GATE NOT RUN banner (skip reason only with -v)
  ```
- **Reproduction:** `bash review/repros/tests/silent_skips.sh` (runs the real tests; expected exit 0
  showing defect output). Preconditions: `build/omg-json-schema/SysML.json` absent and fmpy not
  installed, both true in this checkout. See README.
- **Verification:** Reproducer run; exit status 0; both gates reported `ok` with no `GATE NOT RUN`
  text, and `-v` showed the skip reasons.
- **Suggested fix direction:** Route all optional-gate skips through a shared helper that prints the
  `GATE NOT RUN` banner on stderr and fails when the require variable is truthy (per finding 3);
  apply it to normative schema, FMI, model corpus replays, and optional tool gates.

### 5. Medium — API JSON writers sweep skips conversion/refusal failures and asserts nothing about how much it checked

- **Confidence:** confirmed (source-level; runtime all-skip scenario is not constructible without
  modifying tracked files)
- **Location:** `tests/export/api_json_test.go:271-288`, `:297-355`
- **What/Where:** `TestAPIJSONWritersNeverEmitNameReferences` calls `t.Skipf` for any example whose
  `sysMLToRDF` conversion fails (`:300`), or whose semantic/standard/compact API JSON writer returns
  an `UnsupportedError` (`:307`, `:317`, `:351`). On success it only records counts and logs them in
  `t.Cleanup` (`:282-287`). It never asserts a floor on `convertedFiles`, `convertedFixtures`, or
  `convertedExamples`, nor ratchets the skipped/refused counts. The sibling
  `TestAPIJSONInverseOverAllFixtures` does have a guard (`if refused == len(apiJSONModels(t))`,
  line 113).
- **Impact / why it matters:** A regression in ToRDF or any API JSON writer that makes every example
  fail conversion / every writer return `UnsupportedError` would skip every subtest and leave this
  parent test passing (`ok`), checking nothing while reporting green. Newly skipped fixtures also go
  unrecorded, unlike the corpus ratchets. This is a silent coverage-loss hole in the main API JSON
  writer contract test.
- **Evidence:** `python3 review/repros/tests/probe_api_json_writers_vacuity.py`:
  ```
  function TestAPIJSONWritersNeverEmitNameReferences starts at line 258 and ends at line 400
    skip at line 300: t.Skipf("example does not convert: %v", err)
    skip at line 307: t.Skipf("semantic API JSON refuses this model: %v", err)
    skip at line 317: t.Skipf("standard API JSON refuses this graph: %v", err)
    skip at line 351: t.Skipf("compact API JSON refuses this graph: %v", err)
    cleanup logs counts only: True
    assertions on converted counts: NONE
    zero-conversion floor check: NONE
  contrast: TestAPIJSONInverseOverAllFixtures has refusal guard: True
  DEFECT CONFIRMED: refusals/conversion failures skip subtests, counts are only logged, no floor/ratchet assertion
  ```
- **Reproduction:** `python3 review/repros/tests/probe_api_json_writers_vacuity.py` (runnable
  deterministic source probe; exits 0 when defect confirmed). Why not a runtime failing test:
  triggering the all-refused state requires editing tracked production/test code or fixtures to
  force every conversion/refusal, which is forbidden in this read-only review; the probe verifies
  the missing assertion directly from the exact tracked source.
- **Verification:** Static probe run; exit status 0; printed four skip lines, `NONE` for both
  assertion checks, and `DEFECT CONFIRMED`.
- **Suggested fix direction:** Count skipped/refused files per class and require either a recorded
  ratchet (like the corpus expectation files) or a minimum converted count; fail when
  `convertedFiles == 0` / `convertedFixtures == 0`; do not skip unexpected conversion failures for
  fixtures that are expected to convert.

### 6. Low/Medium — `OPENSYSML_CORPUS_SUBSET` sweeps outside `tests/corpus` do not announce their scope, and the hygiene check only covers `tests/corpus`

- **Confidence:** confirmed (source-level)
- **Location:** `tests/model/incremental_test.go:359-375`, `:484-490`;
  `tests/model/interface_record_test.go:258-270` (uses `corpusRoots` from the same package);
  `tests/export/api_json_mapping_qualified_name_test.go:189-201`;
  `tests/corpus/ratchet_coverage_test.go:56-80`
- **What/Where:** `AGENTS.md` §11.5 requires a subset run to print the scope and announce what it did
  not check. `TestSubsetScopedGatesAnnounce` globs only `*_test.go` in `tests/corpus` (line 57), so
  subset readers in `tests/model` and `tests/export` are not held to that rule. `fixtureSets()`,
  `TestIncrementalEqualsFreshCorpora`, `TestInterfaceRecordDifferentialCorpora`, and
  `apiJSONQualifiedNamePaths` filter `examples/` by `corpussubset` with no log of the subset name or
  count of omitted files, and no unchecked banner.
- **Impact / why it matters:** Under a queue-tier subset run (`OPENSYSML_CORPUS_SUBSET=construct-
  cover`), these model/export sweeps silently test a small fraction of the corpus with ordinary
  PASS output; a reader cannot tell that most models were not checked, and the hygiene guard gives
  false assurance that all subset-scoped gates account for omissions.
- **Evidence:** `python3 review/repros/tests/probe_subset_scope_silent.py`:
  ```
  tests/model/incremental_test.go: uses subset marker 'corpussubset.Must('=True, subset-related log=False, announcement markers=[]
  tests/model/interface_record_test.go: uses subset marker 'corpusRoots'=True, subset-related log=False, announcement markers=[]
  tests/export/api_json_mapping_qualified_name_test.go: uses subset marker 'corpussubset.Must('=True, subset-related log=False, announcement markers=[]
  tests/corpus/ratchet_coverage_test.go: TestSubsetScopedGatesAnnounce globs "*_test.go" in its own dir: True
    sources, err := filepath.Glob("*_test.go")
  tests/** files using corpussubset: ... tests/export/api_json_mapping_qualified_name_test.go, tests/model/incremental_test.go, tests/model/interface_record_test.go
  DEFECT CONFIRMED: no subset scope/unchecked announcement in tests/model or tests/export readers; hygiene only scans tests/corpus
  ```
- **Reproduction:** `python3 review/repros/tests/probe_subset_scope_silent.py` (deterministic source
  probe; exits 0 when defect confirmed). Runtime alternative documented in the probe:
  `OPENSYSML_CORPUS_SUBSET=construct-cover go test ./tests/model -run '^TestIncrementalEqualsFresh$' -v`
  (slow, and the wrong output is the absence of any subset scope line; not run for this report).
  Why static: proving a missing log line by running the test corpus is slower and still only shows
  its absence, whereas the probe deterministically verifies all three readers and the hygiene glob.
- **Verification:** Static probe run; exit status 0; printed the three reader facts, glob line,
  corpus subset users, and `DEFECT CONFIRMED`.
- **Suggested fix direction:** Extend the subset-coverage check beyond `tests/corpus` (e.g. over
  `tests/**`), and have each subset-scoped sweep log
  `OPENSYSML_CORPUS_SUBSET=<name>: N of M files` and call the shared unchecked-banner helper; fail
  when a whole-corpus gate is combined with a subset it cannot satisfy.

### 7. Low — `BenchmarkAnalyze` times index construction and retains dead `StopTimer`/`StartTimer` calls

- **Confidence:** confirmed (source-level)
- **Location:** `tests/perf/perf_test.go:119-140`
- **What/Where:** `BenchmarkAnalyze` is documented as "Full analysis (all passes) over an indexed
  model", but inside each `for i := 0; i < b.N; i++` iteration it constructs a fresh
  `libs.NewModelIndex()`, calls `idx.AddDocument("m.sysml", root)`, and calls
  `idx.ExpandWildcardImports()` before `passes.AnalyzeWithOptions`. Lines 129-130 contain a
  `b.StopTimer()` / `b.StartTimer()` pair with no statement between them—a leftover from an
  intended exclusion that was not moved outside the timed loop.
- **Impact / why it matters:** Reported time and allocations for "Analyze" include index creation
  and wildcard-import expansion (already separately benchmarked by `BenchmarkIndexAddExpand`),
  conflating phases and potentially attributing index cost to analysis (or masking analysis
  regressions). The dead timer pair is misleading to readers and benchmark maintainers.
- **Evidence:** `python3 review/repros/tests/probe_benchmark_analyze_timing.py` prints lines
  120–140 and confirms:
  ```
  index construction precedes AnalyzeWithOptions inside timed loop: True
  dead StopTimer(); StartTimer() pair with no work between: True
  DEFECT CONFIRMED: BenchmarkAnalyze measures index add/expand + analysis, not analysis alone
  ```
- **Reproduction:** `python3 review/repros/tests/probe_benchmark_analyze_timing.py` (runnable
  deterministic source probe; exits 0 when defect confirmed). Optional runtime command documented
  in output: `go test ./tests/perf -run '^$' -bench '^BenchmarkAnalyze/synthetic$' -benchtime=1x`
  (the benchmark produces a timing number; it does not by itself print which phase was included, so
  the source probe is the deterministic repro).
- **Verification:** Static probe run; exit status 0; printed source lines and `DEFECT CONFIRMED`.
- **Suggested fix direction:** Hoist index creation/expansion before the timed loop (or bracket only
  the setup with `b.StopTimer()`/`b.StartTimer()` where it cannot be hoisted), remove the empty
  timer pair, and keep analysis-only timing separate from `BenchmarkIndexAddExpand`.

### 8. Low — Known-bug test is permanently skipped

- **Confidence:** confirmed
- **Location:** `tests/resolve/inherited_names_test.go:138-141`
- **What/Where:** `TestSubsettingTargetIsTheInheritedFeature` starts with an unconditional
  `t.Skip("known bug: a same-named subsetting target binds to the subsetting feature itself")`.
  The test body that would resolve the same-named subsetting target and guard the invariant is
  dead (never executed).
- **Impact / why it matters:** The test encodes a real language bug but contributes zero runtime
  coverage: it neither fails while the bug exists nor detects a change/fix/regression. Without a
  tracked known-failure mechanism, the skipped assertion can silently drift or be forgotten.
- **Evidence:** `bash review/repros/tests/skip_known_bug.sh`:
  ```
  === RUN   TestSubsettingTargetIsTheInheritedFeature
      inherited_names_test.go:141: known bug: a same-named subsetting target binds to the subsetting feature itself
  --- SKIP: TestSubsettingTargetIsTheInheritedFeature (0.00s)
  PASS
  ok  	github.com/Open-MBEE/OpenSysML/tests/resolve	0.021s
  DEFECT CONFIRMED (test command exit=0): known-bug test is skipped and its assertions never run
  ```
- **Reproduction:** `bash review/repros/tests/skip_known_bug.sh` (runs the actual test; expected
  exit 0 with SKIP output). See README.
- **Verification:** Reproducer run; exit status 0; observed `--- SKIP:
  TestSubsettingTargetIsTheInheritedFeature` and matching skip reason.
- **Suggested fix direction:** Fix the resolver bug and enable the test, or move the case to the
  project's tracked known-failure mechanism (e.g. an xfail/skip registry with an owner and a
  guard that asserts the known failure still occurs) so behavior changes are visible.

### 9. Info — Minor test-quality observations

- **9.1 `TestConstructCover` skip message conflates unrelated gates** — `tests/corpus/construct_cover_test.go:26-29`
  calls `corpusRoundTripFiles(t, sweepWhole)`, whose `corpusRoundTripRoot.absent`
  (`tests/corpus/roundtrip_test.go:137-142`) prints `GATE NOT RUN: the round-trip ratchets of
  TestConstructCover SKIPPED ...` and recommends `go test ... -run TestExamplesSweep`. The actual
  test is parse-only construct coverage over the whole corpus; the suggested command runs a
  different test and the banner names a ratchet it does not perform. Misleading diagnostics can send
  a developer to the wrong gate.
  - **Reproduction:** `bash review/repros/tests/construct_cover_banner.sh` (runs the actual test;
    precondition training/spec-examples absent as in this checkout; expected exit 0 showing the
    mismatched banner and `TestExamplesSweep` command).
  - **Verification:** Reproducer run; exit status 0; output contained
    `GATE NOT RUN: the round-trip ratchets of TestConstructCover SKIPPED` and
    `go test -count=1 ./tests/corpus -run TestExamplesSweep`, plus `--- SKIP: TestConstructCover`.
  - **Fix direction:** Give `corpusRoundTripFiles`/`absent` a caller-specific gate name/command, or
    print the construct-cover skip notice directly and recommend `-run TestConstructCover`.

- **9.2 Duplicate expectation keys are silently overwritten by the corpus gate** —
  `tests/corpus/corpus_gate_test.go:350-359` assigns `want[path] = n` without checking duplicates,
  whereas `tests/corpus/roundtrip_test.go:404-406` rejects duplicates (`recorded twice`). A
  duplicate line in a corpus expectation file silently discards the earlier count instead of failing
  per the adjudication contract.
  - **Reproduction:** `python3 review/repros/tests/probe_minor_source_checks.py` section
    `corpusGate.readExpected overwrites duplicate paths` (deterministic source probe, no tracked
    file mutation; actual duplicate file not present in committed expectations). Why not inject a
    duplicate line: that would edit a tracked expectation file, forbidden in this review.
  - **Verification:** Static probe run; exit status 0; printed `[OK] corpusGate.readExpected
    overwrites duplicate paths` with `corpus_gate_test.go: ['want[path] = n']` and the contrast
    duplicate checks from `roundtrip_test.go`.
  - **Fix direction:** Track seen paths in `corpusGate.readExpected` and `t.Fatalf` on duplicate
    record lines, mirroring `roundTripGate.readExpected`.

- **9.3 Parser negative tests only require `len(p.Diagnostics) > 0`** —
  `tests/parser/negative_test.go:809-817` accepts any diagnostic (including a warning) for malformed
  input; it never asserts an error severity. A parser regression that downgrades a rejection to a
  warning (or emits an unrelated warning while accepting garbage) could satisfy these negative
  cases.
  - **Reproduction:** `python3 review/repros/tests/probe_minor_source_checks.py` section
    `TestNegative asserts only len(p.Diagnostics) != 0` (source probe extracts the test loop; no
    tracked edit). Infeasible as runtime mutation without altering parser or fixtures.
  - **Verification:** Static probe run; exit status 0; printed `[OK] TestNegative asserts only
    len(p.Diagnostics) != 0` with `if len(p.Diagnostics) == 0` and the error message, and no
    severity check.
  - **Fix direction:** Require at least one `SeverityError` diagnostic (and optionally assert the
    expected diagnostic code) in the negative-case loop.

- **9.4 `TestGolden` has no fixture-count guard** — `tests/parser/golden_test.go:19-31` passes
  vacuously if `testdata/parse` contains no `.sysml`/`.kerml` fixtures (e.g. a bad checkout/sparse
  tree or accidental deletion of all fixtures); other suites in this area guard against empty
  fixture sets.
  - **Reproduction:** `python3 review/repros/tests/probe_minor_source_checks.py` section
    `TestGolden has no fixture-count/non-vacuity guard` (deterministic source probe; deleting
    fixtures would modify tracked files, forbidden).
  - **Verification:** Static probe run; exit status 0; printed `[OK] TestGolden has no
    fixture-count/non-vacuity guard` with `no guard over entries; loop only skips non-model entries`.
  - **Fix direction:** Track fixtures visited in `TestGolden` and fail when zero `.sysml`/`.kerml`
    fixtures are found (and optionally assert an expected minimum).

- **9.5 Diagnostic-code "named by production source" check is a broad literal scan** —
  `tests/diagnostics/codes_test.go:137-159` (regex at `:163` currently) accepts any matching string
  literal anywhere in production Go source, not tied to an emitter call. A registered code whose
  spelling happens to appear in an unrelated message/string passes as "named by production sources."
  This can let a registered-but-unemitted diagnostic code stay green.
  - **Reproduction:** `python3 review/repros/tests/probe_minor_source_checks.py` section
    `productionLiterals matches any production string literal` (deterministic source probe; building
    a false-positive code requires editing production source/registry, forbidden). Infeasible as a
    runtime repro without modifying tracked code.
  - **Verification:** Static probe run; exit status 0; printed `[OK] productionLiterals matches any
    production string literal` with the regex and `FindAllSubmatch` collection lines.
  - **Fix direction:** Restrict the fallback evidence to `codes` emission helpers/AST call sites
    (or a declared list of emitters), rather than any string literal in the module.

- **9.6 `TestSyntheticModelValidates` checks 3 blocks while benchmarks use 1000** —
  `tests/perf/workload_test.go:153-160` validates `syntheticModel(3)`, whereas the shared benchmark
  model uses `syntheticBlocks = 1000` (`:12`). A grammar/validation regression that only appears at
  the larger generated size (or a generator change conditional on `n`) would not be caught before
  running benchmarks.
  - **Reproduction:** `python3 review/repros/tests/probe_minor_source_checks.py` section
    `TestSyntheticModelValidates validates fewer blocks than benchmarks use` (deterministic source
    probe; generating/validating 1000 blocks is slow but not needed to prove the mismatch).
  - **Verification:** Static probe run; exit status 0; printed `[OK] TestSyntheticModelValidates
    validates fewer blocks than benchmarks use` with `syntheticBlocks = 1000` and
    `TestSyntheticModelValidates calls syntheticModel(3)`.
  - **Fix direction:** Validate `syntheticBlocks` (or a bounded parse/analysis smoke check over the
    same generator) so benchmark model generation is covered by a normal test.

## Commands run and results

- `go build ./...` → clean (exit 0; first run downloaded modules, then cached).
- `go vet ./...` → clean (no output).
- `gofmt -l .` → empty (clean).
- `go test -count=1 ./tests/hygiene ./tests/testutil/...` → all pass (`hygiene` ~102s, testutil
  packages pass).
- `go test -count=1 -short ./tests/parser ./tests/suggest ./tests/ontology ./tests/queryplan
  ./tests/scripts ./tests/reposync ./tests/kpar ./tests/identity ./tests/fixtures ./tests/semantics
  ./tests/resolve` → all pass (kpar ~105s, others 0.02–16s).
- `go test -count=1 ./tests/diagnostics ./tests/fixtures` → pass (diagnostics ~66s, fixtures 0.02s).
- `go test -count=1 ./tests/corpus -run 'TestTrainingExamplesSemanticErrors|TestPilotCorporaDiagnostics|TestSpecExamplesDiagnostics|TestConstructCover' -v`
  → `TestPilotCorporaDiagnostics` pass (5.43s); training/spec skip with `GATE NOT RUN` banners;
  `TestConstructCover` skips with the mismatched banner documented in 9.1.
- `go test -count=1 ./tests/corpus -run '^TestExamplesSweepCommitted$' -v` → pass (140.27s; 71
  examples, both round-trip ratchets 71/71 stable, 1,736,386 property pairs agree, 847 disagreement
  classes).
- `go test -count=1 ./tests/corpus -run '^TestExamplesSweepCorpora$' -v` → **FAIL** (113.50s) as
  documented in finding 1; re-verified through `corpus_sweep_partial.sh` (exit 1, 135.47s).
- `go test -count=1 ./tests/export -run '^TestAPIJSONNormativeSchema' -v` and `./tests/fmi` /
  `./tests/fmi -v` → pass/skip silently as documented in finding 4 (fmpy absent; SysML.json absent).
- `go test -count=1 ./tests/identity -run '^TestPilotLibraryXMI$' -v` → skip with `GATE NOT RUN`
  banner (pilot library XMI absent).
- Reproducer verification runs (all after final edits):
  - `python3 review/repros/tests/stale_size_allowlist.py` → exit 1, 8 stale entries.
  - `python3 review/repros/tests/probe_api_json_writers_vacuity.py` → exit 0, `DEFECT CONFIRMED`.
  - `python3 review/repros/tests/probe_subset_scope_silent.py` → exit 0, `DEFECT CONFIRMED`.
  - `python3 review/repros/tests/probe_benchmark_analyze_timing.py` → exit 0, `DEFECT CONFIRMED`.
  - `python3 review/repros/tests/probe_minor_source_checks.py` → exit 0, five `[OK]` checks,
    `ALL MINOR DEFECT OBSERVATIONS CONFIRMED FROM SOURCE`.
  - `bash review/repros/tests/require_var_whitespace.sh` → exit 1, three FAILs as expected.
  - `bash review/repros/tests/silent_skips.sh` → exit 0, two `ok` with no `GATE NOT RUN`.
  - `bash review/repros/tests/skip_known_bug.sh` → exit 0, observed `--- SKIP`.
  - `bash review/repros/tests/construct_cover_banner.sh` → exit 0, observed mismatched banner.
  - `bash review/repros/tests/corpus_sweep_partial.sh` → exit 1, observed
    `no example converts to api-json (0 models, 0 elements)` and `--- FAIL: TestExamplesSweepCorpora`.

Full `go test ./...` / `make test` (race) was not run because of runtime/memory; the targeted
suites above plus both corpus sweep parts cover the relevant gates. Note that full `go test ./...`
would currently fail in a fresh or partial-corpus checkout due to finding 1.

## Positive observations

- The build/vet/gofmt baseline is clean; the `tests/hygiene` suite (169 test functions) passes and
  pins a remarkably broad set of invariants across Makefile/CI/workflows, shard matrices, import
  layering, release config, required-variable policy, gate runner planning, and test budget rules.
- Corpus gates use a shared mechanism with explicit `GATE NOT RUN` stderr banners, require-variable
  escalation, per-file counts, file-count checks against expectations, duplicate/removed file
  detection, and refusal to regenerate under a subset (`Recording`). The training gate correctly
  asserts cleanliness and refuses to record errors.
- Golden comparison (`tests/export/golden_test.go`) includes digest, byte/line count and stale-head
  checks; round-trip verdicts normalize only documented layout fields and separately compare notes.
- Test helpers are generally well isolated: `gobuild.Scratch` cleans directories on interrupt and
  abandons stale PID-scoped dirs; `testbudget` rejects invalid/overflowing scales and proves the
  overrun failure in a child process; `corpussubset` rejects unsorted/empty lists and invalid names;
  no leaked fixed temp paths or process-global `os.Setenv` mutations were found in `tests/`
  (`gobuild.exportDir` runs in `init` before tests for coverage, by design).
- Sibling guards against vacuous gates exist in several places (e.g. `TestAPIJSONInverseOverAllFixtures`,
  `TestRuntimeModelsCarryArgumentTyping`, `TestRequireVariables...`, `TestConstructCover`
  feature-universe check) and the `tests/hygiene` workflow tests prevent many silent-green CI
  regressions.
