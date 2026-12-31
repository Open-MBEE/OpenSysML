# Test-suite review reproducers

All commands run from the repository root and are read-only (they do not modify tracked files).
Scripts that execute a failing gate exit nonzero; static probes exit 0 after confirming the defect
condition and print `DEFECT CONFIRMED`. Any scratch output is printed to stdout only.

| Script | Finding | Run | Expected output / status |
|---|---|---|---|
| `stale_size_allowlist.py` | #2 stale size allowlist | `python3 review/repros/tests/stale_size_allowlist.py` | Lists 8 stale entries (e.g. `tests/export/export_test.go: recorded 4258, actual 4241 (slack 17 lines)`); exits **1** |
| `require_var_whitespace.sh` | #3 require semantics | `bash review/repros/tests/require_var_whitespace.sh` | `OPENSYSML_REQUIRE_TRAINING_CORPUS` = `" "`, `"0"`, `"false"` each fail `TestTrainingExamplesSemanticErrors` (`exit status: 1`); script exits **1** |
| `corpus_sweep_partial.sh` | #1 partial-corpus sweep failure | `bash review/repros/tests/corpus_sweep_partial.sh` | ~2 min; prints GATE NOT RUN banners then `no example converts to api-json (0 models, 0 elements)` and `--- FAIL: TestExamplesSweepCorpora`; exits **1** |
| `silent_skips.sh` | #4 silent gate skips | `bash review/repros/tests/silent_skips.sh` | `ok ... tests/export` and `ok ... tests/fmi` with **no** `GATE NOT RUN`; only `-v` shows `fmpy not installed`; exits **0** |
| `probe_api_json_writers_vacuity.py` | #5 writers sweep vacuity | `python3 review/repros/tests/probe_api_json_writers_vacuity.py` | Prints four `t.Skipf` lines, `assertions on converted counts: NONE`, `zero-conversion floor check: NONE`, `DEFECT CONFIRMED`; exits **0** |
| `probe_subset_scope_silent.py` | #6 unannounced subset sweeps | `python3 review/repros/tests/probe_subset_scope_silent.py` | Shows `tests/model` / `tests/export` subset users have no scope log/banner and hygiene globs only `tests/corpus`; `DEFECT CONFIRMED`; exits **0** |
| `probe_benchmark_analyze_timing.py` | #7 BenchmarkAnalyze timing | `python3 review/repros/tests/probe_benchmark_analyze_timing.py` | Prints lines 120–140, confirms index build precedes `AnalyzeWithOptions` inside the timed loop and dead `StopTimer`/`StartTimer`; `DEFECT CONFIRMED`; exits **0** |
| `skip_known_bug.sh` | #8 permanently skipped test | `bash review/repros/tests/skip_known_bug.sh` | Prints `--- SKIP: TestSubsettingTargetIsTheInheritedFeature` with `known bug: ...`; `DEFECT CONFIRMED`; exits **0** |
| `construct_cover_banner.sh` | #9 item 1 construct banner | `bash review/repros/tests/construct_cover_banner.sh` | (Requires training/spec-examples absent, as in this checkout) prints `GATE NOT RUN: the round-trip ratchets of TestConstructCover SKIPPED` and `go test ... -run TestExamplesSweep`; `DEFECT CONFIRMED`; exits **0** |
| `probe_minor_source_checks.py` | #9 items 2–6 (duplicate keys, negative assertion, golden guard, literal scan, synthetic model 3 vs 1000) | `python3 review/repros/tests/probe_minor_source_checks.py` | Prints five `[OK]` checks and `ALL MINOR DEFECT OBSERVATIONS CONFIRMED FROM SOURCE`; exits **0** |

## Preconditions and why some repros are static probes

- Current checkout has `examples/pilot-corpora/` but **not** `examples/sysml-v2-training` or
  `examples/spec-examples`, has no `build/omg-json-schema/SysML.json`, and `python3 -c 'import fmpy'`
  fails. The scripts are deterministic for this state (and for any fresh checkout missing corpora).
- Findings #5, #6, #7, #9 (items 2–6) are absent assertions/logic/structure defects in test files.
  Triggering #5's runtime failure (making every example fail conversion or every writer refuse) would
  require editing tracked production/test code or fixtures, which this review is forbidden to do;
  the Python probes deterministically read the exact tracked source and assert the defect condition,
  printing the relevant `file:line` evidence. For #6 the optional runtime observation is documented
  in the probe output (`OPENSYSML_CORPUS_SUBSET=construct-cover go test ./tests/model -run
  '^TestIncrementalEqualsFresh$' -v`), which would be slow and still cannot show an absent log line
  except by its absence; the source probe is exact and fast.
- #2, #3, #4, #8, #9 item 1, and #1 execute the real repository tests/helpers.
