# Combined differential-provenance follow-up

Two merged changes each add a regression fixture to `tests/testdata`: the strict
redefinition case (`tests/testdata/passes/strict_redefinition_resolves_to_nothing.sysml`)
and the bound-subject case (`tests/testdata/bound-subject/verification_subjects.sysml`).
`tests/testdata` is an input root of the advisory differential baselines, whose
committed provenance still records the pre-merge tree.

| Baseline | Committed `testdata` provenance | Merged tree |
|---|---|---|
| `docs/project/pilot-differential-baseline.json` | `files: 42`, digest of the old root | two new files, both digests moved |
| `docs/project/api-json-differential/index.json` | `files: 42`, digest of the old root | two new files, both digests moved |
| `docs/project/grammar-coverage-baseline.json` | `files: 40`, `lines: 623` for the same root | the input root grew; its figures need re-extraction |

### Structure differential (re-recorded here)

`TestSymbolStructureMatchesGraphStructure` sweeps both roots with no pilot tool
and no Java, so its expectation is re-recorded here with
`-update-structure-differential` and reviewed cell by cell:

- `examples`: `models 69` unchanged, `matched 54061 → 54071`. The self-model now
  declares one more constraint pass (`passCount 66 → 67` and a
  `StrictRedefinitionPass` part), so the graph and symbol structures compare ten
  more elements. All 63 `equal` movements are increases; the only disagreement
  movements are one `different` on `Feature::type` and `symbol-extra` on
  `Feature::isConstant` (+4) and `Usage::mayTimeVary` (+2). No property was
  added or removed.
- `tests/testdata`: `models 42 → 44`, `matched 2631 → 2747`. The two new fixtures
  account for every disagreement movement: their isolated differential counts,
  summed, reproduce all 13 changed disagreement bucket lines (seven `different`
  and six `symbol-extra` across ten properties) exactly. The other 56 moved
  buckets are new agreeing comparisons. No property was added or removed and no
  `symbol-missing` bucket moved.

The movement is a larger compared input, not a change in how the two structures
agree on existing models: no disagreement count fell, and no new disagreeing
property appeared. The gate passes with the re-recorded expectation; the pilot
baselines are re-recorded below.

The fixture added here is recorded in
[the bound-subject record](case-bound-subject-query.md). It takes the recorded
`testdata` count from 42 to 43. `TestCommittedBaselineStatesThisRepositorysProvenance` in
`tools/referee/diff` and `tools/referee/apijson`, and the grammar-coverage
provenance guard, therefore failed on provenance until the baselines were
re-recorded. No baseline was edited by hand here.

### Pilot and api-json differentials (re-recorded here)

Both recorders were run on this tree with a Java 21 JDK and the pinned pilot
tools (`2026-09.1`): `go run -C tools ./cmd/pilot-diff -update` and
`go run -C tools ./cmd/pilot-apijson-diff -update`.
The figures below are that recording, not the current baseline.

- `docs/project/pilot-differential-baseline.json`: `tests/testdata` now records
  43 files and the totals read 940 files, 543 fully agreeing. Each new
  fixture agrees in full, and no diagnostic bucket of any root moved.
- `docs/project/api-json-differential/index.json`: 951 files and 117619
  matched elements. Every moved cell is in the `tests/testdata` root and comes
  from the new fragments; the other roots reproduce cell for cell.

`TestCommittedBaselineStatesThisRepositorysProvenance` passes in
`tools/referee/diff` and `tools/referee/apijson`, and `make docs-counts`
restated the figure blocks. The grammar-coverage baseline is advisory and has no
provenance gate; its root figures were already behind `develop` before this
change, so it is left for a re-extraction of its own.
