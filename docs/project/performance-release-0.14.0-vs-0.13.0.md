# Performance: `develop` before 0.14.0 against release 0.13.0

The release-gate measurement for 0.14.0, taken before the cut: `develop`
at `9189e4d17119a65e556ded834268b80c82c68bce` (2026-12-14) against
`v0.13.0` (`df402e904b2d227aef4718b908adcf3630241706`, 2026-11-25).
Unlike the [0.13.0 against 0.12.1](performance-release-0.13.0-vs-0.12.1.md)
record, whose method it follows, this one gated work: five regressions
it found were fixed on `develop` before the release (#3069, #3071,
#3073, #3075, #3082), and a fourth column measures `develop` with those
fixes. What the fixes do not recover is stated in the
[Summary](#summary), and the set of pull requests going into 0.14.0
was measured again at the
[cutoff](#reassessment-at-the-0140-cutoff). See [performance](../internals/performance.md) for
what the figures mean.

`develop` carried 331 first-parent commits from `v0.13.0` to the
measured head. Bisects run over that first-parent line.

## Four columns

`v0.13.0` builds with `go1.27.4` and `develop` with `go1.27.5` (`go.mod`
`toolchain`), so three binaries are measured over the whole benchmark
set, and a fourth over the rows that moved:

1. **0.13.0 as released** — the `v0.13.0` source built with `go1.27.4`.
2. **0.13.0 rebuilt** — the same source built with `go1.27.5`.
3. **`develop`** — `9189e4d171` built with `go1.27.5`, before any fix.
4. **`develop` with the five fixes** — `9c278df017` (`develop` seven
   first-parent commits later, #3069 included) with the heads of #3071,
   #3073, #3075 and #3082 merged in, built with `go1.27.5`. It is a
   local merge, not a commit of `develop`. When this record was written
   #3069, #3071, #3073 and #3075 had merged and #3082 was open.

A source regression or improvement is column 2 against column 3; what
0.14.0 would ship is column 2 against column 4. Column 1 against 2 is
the toolchain alone, and it is nothing: outside rows that are not
deterministic to begin with (`CompiledCalc/Fib(25)/*`,
`ActionChain/chain10`, `StandingWritesReading/writes=160`,
`ParseFileColdInline`, `InstantiateWarmModel`, `ExecuteAction`,
`Lex/vehicle`, `StateLoop/count50`, `BatchConstraints`, at spreads of
11–187 % on one column or the other), no row's bytes or allocations per operation differ between columns 1
and 2 by more than its own spread. Four timing rows have samples that do
not overlap between columns 1 and 2 (`InstantiateWarmModel`,
`FormattingEdits/library-x8`, `Lex/vehicle`,
`StandingWritesReading/writes=10`); on a machine this loaded that is
not evidence of a toolchain effect. Every percentage below is column
2 → 3 unless it says otherwise.

## Method

Three detached worktrees, one per configuration, with the pilot and
training corpora copied in so the corpus-backed rows run on every side.
Every package that declares a benchmark is run with
`-run '^$' -bench . -benchmem -count 1`, six rounds, the three
configurations interleaved within each round; each round appends to its
own file, which records the configuration, the toolchain,
`GOMAXPROCS`, the UTC time and `/proc/loadavg`, and `benchstat`
compares the six files per configuration. `tests/stressmodel` runs the
same way with `ConvertAPIJSON/satellites=512` skipped, as the previous
records did. The machine is an 8-vCPU `Intel(R) Xeon(R) Processor`
(31 GiB, Linux amd64), `GOMAXPROCS=8`; sec/op is comparable only
between the columns of this record. The six rounds ran from
2026-12-14 16:52 to 2026-12-15 01:52 UTC at a load average of 1.4–22.9:
the bisects and the builds of the five fixes ran on the same machine
at the same time.

A row's bytes and allocations per operation are exact for a binary and
decide a movement on their own. A sec/op movement is reported only when
the six samples of one column do not overlap the six of the other in
the quiet re-run; anything else is undecided. Given the load, no sec/op
figure of the six main rounds is quoted as a result.

Column 4 was measured in the [quiet re-run](#re-runs) only, on the rows
listed there, against column 2.

### Scope: rows only `develop` has

Two packages declare benchmarks on `develop` and not on 0.13.0
(`internal/frontend/symbolfacts`, `tests/model`). The rows 0.13.0 lacks
are new benchmarks and carry no comparison:
`APIJSONInterchangeCycleBindingChain`, `AnalyzeImportRing`,
`EngineElementLookupCold`, `EngineElementLookupWarm`,
`ExploreSpacecraftRace`, `FootprintsOfUnconnectedPins`,
`LibraryClassificationDepth`, `ListDeclarationsCold`,
`ListDeclarationsWarm`, `PersistentParseCache`,
`PersistentParseCacheRestoreRealModel`, `REPLPrintCold`,
`REPLPrintWarm`, `SymbolRead`, `ViewExposingAliasedPackages`,
`WrittenFacts`.

### Rows that fail

Recorded before measuring, so none is read as a performance regression:

| Row | 0.13.0 (both builds) | `develop` |
|---|---|---|
| `tests/codegen` `CompiledCalc/Fib(25)/interpreted`, `/c`, `/go` | run | fail: `evaluation step limit exceeded (650000 steps)`. #2823 lowered the default step budget from 10 000 000 to 650 000 (`changes/unreleased/check-property-run-state.changed.md`); the benchmark does not raise `OPENSYSML_MAX_STEPS` |
| `tests/codegen` `CompiledCalc/SumTo(1000000)/interpreted`, `/c`, `/go` | fail: the evaluation step limit is exceeded | fail the same way |
| `tests/perf` `Analyze/vehicle` | fails: unresolved reference `vehicle_b` | fails the same way |
| `tests/stressmodel` `AnalyzeSplitPerDocument/*` (6 rows) | fail: the Real-literal rounding diagnostics | fail the same way |
| `tests/stressmodel` `PlaneResidency/*` (4 rows) | fail: `workspace: the interface record was written among other documents` | fail the same way |

Those packages exit non-zero on every configuration; every other row of
theirs is measured. The three `Fib(25)` rows are a behaviour change with
a changelog entry, not a measurement: a calculation that spends more
than 650 000 evaluation steps now needs `OPENSYSML_MAX_STEPS` raised.

## Summary

Of the 197 rows both revisions report allocations for, 119 allocate at
least 5 % more per operation on `develop` than on 0.13.0, 16 at least
5 % less, and 62 are within 5 %.

**Five fixes went in before the release**, for the regressions large
enough to act on. Allocations per operation, columns 2 and 3 from the
six rounds, column 4 and its percentage from the quiet re-run against
its own column 2:

| Row | 0.13.0 rebuilt | `develop` | with the five fixes | Introduced by | Fixed by |
|---|---:|---:|---:|---|---|
| perf `WorkspaceEditSmallDocBesideLarge` | 122.8 k | 3.655 M (+2 876 %) | 132.8 k (+8.1 %) | #2922, #3026 | #3069 |
| perf `OSLCQuery/basic/select-name`, B/op | 291.7 Ki | 1.139 Mi (+300 %) | 254.6 Ki (−12.7 %) | #2777 | #3071 |
| grpc `ParseSourcesRecorded/recorded` | 79.19 k | 509.4 k (+543 %) | 135.6 k (+71.2 %) | #2814, #2922, #3028 | #3073 |
| lsp `WorkspaceUpdate` | 521.6 k | 1.498 M (+187 %) | 631.8 k (+21.2 %) | #2672 | #3075 |
| stressmodel `EditBeside/satellites=32` | 4 796 | 11.67 k (+143 %) | 7 023 (+46.4 %) | #2672 | #3075 |
| runtime `MaterializePlainAttributes` | 424 | 748 (+76.5 %) | 428 (+0.9 %) | #2757 | #3082 |
| grpc `InstantiateWarmModel` | 2 114 | 3 246 (+53.5 %) | 2 378 (+15.6 %) | #2757 | #3082 |
| stressmodel `FleetInstantiate/satellites=32` | 9 469 | 15.86 k (+67.5 %) | 11.40 k (+20.4 %) | #2757 | #3082 |

**The fixes do not return `develop` to 0.13.0.** With all five applied,
loading and analysing a model still allocates 15–50 % more than 0.13.0
and, where this machine can decide a timing, takes 30–55 % longer:

- **Loading**: repl `LoadModel/elements=1000` +25.6 % allocations,
  perf `REPLLoadFile` +28.2 % (2.53 s → 3.90 s, samples do not
  overlap), `GRPCParseFileUncached` +19.7 %, stressmodel `Load/*`
  +14.7 %.
- **Analysis**: perf `Analyze/synthetic` +30.5 % allocations (2.68 s →
  3.55 s, no overlap), `AnalyzeManyDiagnostics/*` +24…+30 % (no
  overlap), model `AnalyseUnresolved` +17.6 % allocations and +51.8 %
  bytes (no overlap).
- **The bundled library**: libs `IndexLibrary` +37.8 % allocations and
  +52.4 % bytes, `DecodeSnapshot` +18.4 % and +36.4 %,
  `ExpandWildcardImports` +28.3 %.
- **Queries and execution**: perf `OSLCQuery/pipeline/where-default`
  +52.0 % allocations (189 ms → 290 ms, no overlap), `Instantiate`
  +23.9 %, `BatchSatisfy` +18.7 %; reading a plain attribute allocates
  as 0.13.0 does but `MaterializePlainAttributes` still takes 188 µs
  against 76.8 µs (no overlap), because the #2757 checks still run on
  each first read.
- **Whole binary**: `sysml` starts at 104 MiB resident against 83 MiB,
  validates a 12 086-element model in 0.45 s against 0.37 s and
  Apollo 11 in 0.59 s against 0.47 s; `sysml` is 10 MB and `sysml-lsp`
  11 MB larger. The five fixes change none of these.

No single merge carries this. The bisects
([Attribution](#attribution)) put it on two new bundled libraries
(#2545, #2542), which every load indexes, and on a series of
correctness merges that each add 4–14 % to some row (#2924, #2938,
#2922, #3009, #2804, #2854). None of it was fixed under this record,
and whether 0.14.0 ships with it is the release owner's decision.

### Source improvements (column 2 → 3)

| Row | Change |
|---|---|
| libs `UnionSourceReadAll/files=50`, `/400` | −57…−58 % allocations, −55 % bytes |
| export `WriteAPIJSON/*` | −36…−42 % bytes, −8…−12 % allocations: the `api-json` regression the 0.13.0 record reported |
| stressmodel `ConvertAPIJSON/satellites=32`, `/128` | −30…−31 % bytes; allocations +17.5…+17.7 % |
| perf `FormattingEdits/library-x1`, `-x8` | −30…−31 % bytes, −22 % allocations |
| stressmodel `FleetInstantiate/*` | −16…−28 % bytes (allocations rise, above) |
| lsp `ReferencesCold` | −16 % allocations, −14 % bytes |
| export `RepeatedModelExport/prepared`, `/fresh` | −18 %, −13 % bytes |
| runtime `IntegerArithmeticLoop`, `RationalDecimalLoop`, `RealDecimalLoop` | −11 % allocations |

## Reassessment at the 0.14.0 cutoff

Measured again on 2026-12-15 and 2026-12-16, once the set of pull
requests going into 0.14.0 was fixed, over the whole benchmark set and
with the method above. Four configurations, all built with `go1.27.5`,
each with its own bundled-library snapshot:

1. **0.13.0 rebuilt** — `v0.13.0`, column 2 above.
2. **`develop` at `b02d470f35`** — 29 first-parent commits after
   `9189e4d171`, the five fixes included.
3. **`b02d470f35` with #3096, #3097, #3098 and #3101** merged in
   locally, the internal pull requests open when the run started.
4. **The cutoff** — `develop` at `09bc054919` with the heads of #3102,
   #3105 and #3106 merged in locally (`5f0759f3d5`). #3086, #3096,
   #3097, #3098, #3100, #3101 and #3103 had merged into `develop` by
   then. #3102 and #3105 merged while it ran, so the measured tree is
   `develop` at `ae12fc21aa` plus #3106, which was still open. #3099,
   #3104, #3107 and #3108 are outside the cutoff and were not measured
   in it; #3107 and #3112 merged before the release branch was cut and
   are measured [after the cutoff](#reassessment-at-the-0140-cutoff).

Configurations 1–3 ran six rounds interleaved, 22:23 to 05:50 UTC;
configuration 4 ran its six rounds alone afterwards, 05:50 to 08:46
UTC. Nothing else ran on the machine: the load average recorded at the
start of each package was 1.0–3.6. The rows that fail are the ones
[listed above](#rows-that-fail), on the same sides.

**Against 0.13.0 the cutoff stands where `develop` stood.** Of the 197
rows both report non-zero allocations for, 116 allocate at least 5 %
more per operation at the cutoff, 16 at least 5 % less and 65 are
within 5 %; configuration 2 gives the same three counts.

**The pull requests add no regression and #3098 recovers part of the
load and analysis rise.** From configuration 2 to the cutoff no row
allocates 1 % more per operation, 50 rows allocate at least 2 % less
and 24 of those at least 5 % less. Allocations per operation, medians
of six rounds:

| Row | 0.13.0 rebuilt | `b02d470f35` | cutoff |
|---|---:|---:|---:|
| perf `REPLLoadFile` | 6.441 M | 8.261 M (+28.2 %) | 7.773 M (+20.7 %) |
| perf `REPLSubmitSnippet` | 6.451 M | 8.790 M (+36.3 %) | 8.302 M (+28.7 %) |
| perf `Analyze/synthetic` | 5.854 M | 7.638 M (+30.5 %) | 7.150 M (+22.1 %) |
| perf `WorkspaceEdit/synthetic/reindex+diagnostics` | 6.287 M | 8.151 M (+29.7 %) | 7.663 M (+21.9 %) |
| perf `ImportValues/flat/parts=100/attrs=3` | 176.2 k | 210.8 k (+19.6 %) | 198.6 k (+12.7 %) |
| perf `AnalyzeRequirementGroup/members=64` | 14.42 k | 17.89 k (+24.1 %) | 16.34 k (+13.3 %) |
| repl `LoadModel/elements=1000` | 614.4 k | 771.6 k (+25.6 %) | 718.8 k (+17.0 %) |
| model `AnalyseResolved` | 8 406 | 10.10 k (+20.1 %) | 9 498 (+13.0 %) |
| grpc `ImportCollisionScale/1024` | 143.5 k | 178.0 k (+24.1 %) | 159.8 k (+11.4 %) |
| grpc `ParseSourcesRecorded/analyzed` | 989.8 k | 1.409 M (+42.4 %) | 1.364 M (+37.8 %) |
| stressmodel `Load/satellites=128` | 9.452 M | 10.85 M (+14.8 %) | 10.43 M (+10.4 %) |
| stressmodel `EditImported/satellites=128` | 9.391 M | 10.30 M (+9.7 %) | 9.883 M (+5.2 %) |
| stressmodel `ValidateSplit/satellites=128/files=6/jobs=1` | 11.15 M | 12.34 M (+10.7 %) | 11.92 M (+6.9 %) |

Configuration 3 already shows these figures, and one run of three
iterations on either side of the #3098 merge (`1fb6037256`,
`84d124bd4a`) reproduces the step: `REPLLoadFile` 8 260 878 →
7 772 895, `Analyze/synthetic` 7 442 118 → 6 954 118,
`ImportCollisionScale/256` 77 815 → 73 207. Between configuration 3
and the cutoff one row's allocations move by 1 % or more: libs
`SetDigest`, 1 062 → 1 035 (0.13.0: 1 030), which steps at the #3102
merge. #3106 changes no Go package that declares a benchmark.

**What the fixes did not recover is still there.** The rows #3098 does
not reach read at the cutoff as in the [Summary](#summary): libs
`IndexLibrary` +37.8 %, `ExpandWildcardImports` +28.3 %,
`DecodeSnapshot` +18.4 %; perf `OSLCQuery/pipeline/where-default`
+51.9 %, `AnalyzeManyDiagnostics/*` +24.0…+29.9 %, `Instantiate`
+23.8 %, `GRPCParseFileUncached` +21.7 %, `BatchSatisfy` +18.7 %;
queryexec `WhereNameMatches` +101.3 %; grpc
`ParseSourcesRecorded/recorded` +71.2 %; lsp `WorkspaceUpdate`
+21.2 %; stressmodel `EditBeside/satellites=32` +46.1 %,
`FleetInstantiate/*` +20.4…+21.8 %.

**Timings.** A timing is given where the six samples of 0.13.0 overlap
neither the six of configuration 3, which ran interleaved with it, nor
the six of the cutoff, which did not. That holds for 54 rows; the
cutoff is slower on 52 of them, and the two faster ones are libs
`UnionSourceReadAll/files=50` and `/files=400`. Among them:

| Row | 0.13.0 rebuilt | cutoff |
|---|---:|---:|
| perf `REPLLoadFile` | 1.88 s | 2.93 s |
| perf `Analyze/synthetic` | 1.75 s | 2.54 s |
| perf `Instantiate` | 1.01 s | 1.41 s |
| perf `OSLCQuery/pipeline/where-default` | 150 ms | 257 ms |
| grpc `ParseSourcesRecorded/analyzed` | 257 ms | 495 ms |
| libs `IndexLibrary` | 17.0 ms | 28.9 ms |
| stressmodel `Load/satellites=32` | 588 ms | 792 ms |
| runtime `MaterializePlainAttributes` | 55.6 µs | 143 µs |

No row's timing separates configuration 2 from both configuration 3
and the cutoff, so the allocations #3098 saves are not shown to save
time on this machine.

**Whole binary.** `sysml` built as `make build` does (`-s -w`,
`CGO_ENABLED=0`) from configurations 1, 2 and 4, nine runs each under
`/usr/bin/time`, interleaved; median wall time and median maximum
resident set, over the cutoff tree's demo files and the same
generated models as above. Every run exits zero. Apollo 11 and the collector-bound
runs were not repeated.

| Workload | 0.13.0 rebuilt | `b02d470f35` | cutoff |
|---|---:|---:|---:|
| process floor (`-e 1`) | 0.02 s · 83.5 MiB | 0.03 s · 104.4 MiB | 0.03 s · 104.4 MiB |
| action executor demo (`-validate`) | 0.03 s · 85.2 MiB | 0.04 s · 107.9 MiB | 0.04 s · 107.4 MiB |
| disposal robot demo (`-validate`) | 0.05 s · 91.9 MiB | 0.06 s · 115.4 MiB | 0.06 s · 115.0 MiB |
| generated, 3 254 elements | 0.11 s · 120.0 MiB | 0.13 s · 155.2 MiB | 0.13 s · 152.1 MiB |
| generated, 6 198 elements | 0.21 s · 142.6 MiB | 0.26 s · 165.2 MiB | 0.23 s · 163.4 MiB |
| generated, 12 086 elements | 0.27 s · 183.8 MiB | 0.33 s · 213.1 MiB | 0.33 s · 210.6 MiB |

`sysml` is 64.2 MB on 0.13.0 and 74.3 MB at the cutoff, `sysml-lsp`
40.1 MB and 51.5 MB; the bundled library snapshot is still 6 672 332
bytes.

**After the cutoff.** `release/0.14.0` was cut at `e44ad7b5d6` and
took 31 more first-parent commits up to `1560d5b6cf`. That head was
measured against `v0.13.0` on 2026-12-18 with `go1.27.5` and the
method above: six rounds, the two trees alternated, the order reversed
every round, 13:44 to 19:55 UTC. The release tree ran those rounds
without the downloaded pilot and training corpora, which lost it 15
rows in `internal/frontend/grpc`, `tests/export` and `tests/perf`, so
both trees ran those three packages again with the corpora present,
six further alternated rounds, 20:31 to 22:22 UTC; the figures for the
three packages are from the second run. The load average recorded at
the start of each package was 1.0–3.6. The rows that fail are the ones
[listed above](#rows-that-fail), on the same sides. The cutoff tree
(`a390a6b55f`) was not run again: its figures below are the medians of
two rounds run alone on 2026-12-17, so only allocations, which do not
depend on the day, are compared with it.

Against 0.13.0 the release head stands where the cutoff stood: of the
197 rows both report non-zero allocations for, 117 allocate at least
5 % more per operation, 16 at least 5 % less and 64 are within 5 %
(cutoff: 116, 16 and 65).

One pull request after the cutoff regressed and was fixed before this
measurement. #3137 ran the pass behind the opt-in lint
`redefinition-outside-inheritance` over every workspace document
whether or not the lint was selected; at `706426d630` stressmodel
`Load/satellites=512` allocated 4.47 GB per operation against 2.81 GB
at the cutoff and perf `ImportValues/nested/parts=2000/attrs=5`
1 067 MB against 586 MB. #3168 runs the pass only while the lint is
selected. Six alternated rounds of `f7bae3d8e9` against #3168 give
`Load/satellites=128` 1 081.4 → 707.6 MiB and 4.47 → 3.16 s
(p = 0.004), and the same bytes and allocations as the parent of
#3137.

From the cutoff to the release head, of the 223 rows both trees
allocate in, none allocates 1 % less per operation, 36 allocate at
least 1 % more and 5 at least 5 % more; in bytes per operation 28 of
225 rows rise by 5 % or more. Medians, allocations and bytes per
operation:

| Row | 0.13.0 rebuilt | cutoff | `1560d5b6cf` |
|---|---:|---:|---:|
| perf `REPLLoadFile` | 6.441 M · 656.9 MB | 7.773 M · 760.7 MB | 7.937 M · 794.4 MB |
| perf `Analyze/synthetic` | 5.854 M · 563.7 MB | 7.150 M · 646.6 MB | 7.266 M · 671.3 MB |
| perf `Instantiate` | 2.468 M · 340.7 MB | 3.054 M · 392.6 MB | 3.122 M · 394.2 MB |
| perf `Parse/synthetic` | 293.2 k · 40.83 MB | 293.2 k · 41.01 MB | 307.2 k · 42.13 MB |
| perf `ImportValues/flat/parts=100/attrs=3` | 176.2 k · 14.59 MB | 198.6 k · 15.90 MB | 201.6 k · 16.99 MB |
| perf `ImportValues/nested/parts=2000/attrs=5` | 5.975 M · 529.7 MB | 6.836 M · 586.1 MB | 6.934 M · 622.3 MB |
| repl `LoadModel/elements=1000` | 614.4 k · 62.38 MB | 718.8 k · 71.98 MB | 725.3 k · 76.00 MB |
| repl `Diagnostics/attributes=200` | 1 774 · 367.1 kB | 1 804 · 369.2 kB | 1 806 · 467.5 kB |
| grpc `ParseSourcesRecorded/analyzed` | 989.8 k · 99.73 MB | 1.364 M · 155.5 MB | 1.427 M · 172.2 MB |
| lsp `FormatEdits` | 596 · 760.9 kB | 679 · 981.3 kB | 778 · 1 048 kB |
| stressmodel `Load/satellites=128` | 9.452 M · 669.7 MB | 10.43 M · 718.9 MB | 10.46 M · 741.6 MB |
| stressmodel `Load/satellites=512` | 37.47 M · 2 624 MB | 41.35 M · 2 814 MB | 41.47 M · 2 906 MB |
| stressmodel `EditImported/satellites=512` | 36.38 M · 2 250 MB | 38.26 M · 2 281 MB | 38.32 M · 2 374 MB |

One run at a fixed iteration count at each of the 35 first-parent
commits from `a390a6b55f` to `1560d5b6cf` places the steps:

- #3138 adds 2.8–4.1 % to the bytes of the load, import and analysis
  rows and no allocations (`Load/satellites=32` +2.8 %,
  `LoadModel/elements=1000` +3.8 %).
- #3139 adds 2.6 % bytes and 1.5 % allocations to
  `ImportValues/*`.
- #3134 adds 4.8 % allocations to `Parse/synthetic`; #3135 adds 3.7 %
  to `Instantiate` and 1.0 % to `Analyze/synthetic`.
- #3108 adds 14.6 % allocations and 6.8 % bytes to lsp `FormatEdits`,
  and a cost paid once per run to codegen
  `CompiledCalc/Collatz(27)/interpreted`: 4 329 → 8 021 allocations
  per operation at 20 iterations, +3.0 % at the count the harness
  chooses.
- #3137 leaves, after #3168, +26.6 % bytes and two allocations on repl
  `Diagnostics/attributes=*`, and +8.9 % bytes and +3.8 % allocations
  on grpc `ParseSourcesRecorded/analyzed`, where the service judges
  every lint and filters per request.

Other rows read 5 % or more above the cutoff and follow the
iteration count, which was lower on 2026-12-18, not the tree: perf
`BatchConstraints` and `GRPCParseFileUncached`, model
`ViewExposingAliasedPackages/packages=100`, grpc
`InstantiateWarmModel`, `ParseFileColdInline` and
`ImportCollisionScale/*`, stressmodel `Satisfy/satellites=512`. At a
fixed count each moves by less than 2 % in bytes and allocations
between `a390a6b55f` and `1560d5b6cf` (`BatchConstraints` 151 690 →
151 688 allocations at four iterations). Not run at a fixed count:
perf `IndexAddExpand/synthetic` (+4.6 % allocations),
`StandingWritesReading/writes=160` (4 → 7 bytes) and `Lex/vehicle`
(12 → 18 bytes), and lsp `RenameWarm`, whose bytes alternate by
1.6 % from commit to commit.

**Timings at the release head.** The six samples of 0.13.0 and of
`1560d5b6cf` do not overlap on 52 rows; the release head is slower on
49 of them, and the three faster ones are runtime
`IntegerArithmeticLoopBeyondInt64` and `RationalDecimalLoop` and
export `WriteAPIJSON/ISQAtomicNuclear/compact`. The machine was
slower that day than on 2026-12-16 (perf `REPLLoadFile` on 0.13.0:
3.22 s against 1.88 s), so these timings compare the two trees with
each other and not with the tables above: `REPLLoadFile` 3.22 →
4.64 s, `Analyze/synthetic` 3.09 → 4.21 s, `Instantiate` 1.66 →
2.18 s, `OSLCQuery/pipeline/where-default` 221 → 348 ms, libs
`IndexLibrary` 27.9 → 42.1 ms, runtime `MaterializePlainAttributes`
84.3 → 235 µs. No timing was taken that separates the release head
from the cutoff.

**MCP sessions.** Eight `sysml-mcp` stdio sessions alive together
over the 397 example models, at `706426d630` and at `3d6eecf560`,
which has neither #3136 nor #3138; median resident set per session:

| State | `3d6eecf560` | `706426d630` |
|---|---:|---:|
| idle after start | 441.0 MiB | 45.6 MiB |
| after `workspace_diagnostics` | 1 763.6 MiB · 29.0 s | 812.0 MiB · 5.6 s |
| after `evaluate` | 1 749.6 MiB | 840.2 MiB |

This was not repeated at `1560d5b6cf`.

## Whole binary

`sysml` built from each configuration, nine runs each under
`/usr/bin/time`; median wall time and maximum resident set. The
generated models come from `tools/cmd/stress-model` (`-satellites 8
-ground-stations 3 -planes 2|4|8`) and are byte-identical across the
configurations; Apollo 11 is the 28 `.sysml` files of the public model
at `6e9c93f`. Every run exits zero.

| Workload | 0.13.0 rebuilt | `develop` | with the five fixes |
|---|---:|---:|---:|
| process floor (`-e 1`) | 0.04 s · 83.4 MiB | 0.05 s · 104.8 MiB | 0.05 s · 104.4 MiB |
| action executor demo | 0.04 s · 85.6 MiB | 0.06 s · 107.8 MiB | 0.06 s · 108.2 MiB |
| disposal robot demo | 0.06 s · 91.9 MiB | 0.09 s · 115.5 MiB | 0.09 s · 115.5 MiB |
| generated, 3 254 elements | 0.14 s · 121.8 MiB | 0.19 s · 152.2 MiB | 0.19 s · 152.4 MiB |
| generated, 6 198 elements | 0.22 s · 143.0 MiB | 0.28 s · 164.1 MiB | 0.27 s · 164.8 MiB |
| generated, 12 086 elements | 0.37 s · 178.0 MiB | 0.45 s · 210.8 MiB | 0.46 s · 212.6 MiB |
| Apollo 11 | 0.47 s · 193.1 MiB | 0.59 s · 232.8 MiB | 0.59 s · 233.0 MiB |

0.13.0 as released (`go1.27.4`) is within 0.01 s and 5 MiB of column 2
on every workload. Under a collector bound the difference stays:

| Workload | Setting | 0.13.0 rebuilt | `develop` | with the five fixes |
|---|---|---:|---:|---:|
| Apollo 11 | `GOGC=25` | 0.51 s · 173.2 MiB | 0.62 s · 200.0 MiB | 0.61 s · 198.5 MiB |
| generated, 12 086 | `GOGC=25` | 0.41 s · 165.3 MiB | 0.48 s · 189.4 MiB | 0.49 s · 190.1 MiB |
| Apollo 11 | `GOMEMLIMIT=120MiB` | 1.18 s · 154.3 MiB | 2.00 s · 176.0 MiB | 1.53 s · 176.1 MiB |
| generated, 12 086 | `GOMEMLIMIT=120MiB` | 0.67 s · 152.2 MiB | 1.08 s · 174.3 MiB | 1.04 s · 174.5 MiB |

The `GOMEMLIMIT` times range over 0.6–2.1 s per column and are not a
result. The bundled library snapshot is 4 794 204 bytes on 0.13.0 and
6 672 332 on `develop`.

The process floor was walked along the first-parent line, each point
built with `go1.27.5` and its own snapshot, five runs, median (a
different build from the table above, so its end points read 1–2 MiB
higher):

| First-parent point | Floor | Snapshot |
|---|---:|---:|
| `v0.13.0` | 84.8 MiB | 4 794 204 |
| #2715 (commit 73), before the first library | 85.4 MiB | 4 794 204 |
| #2545, the NPR 7150 library | 90.9 MiB | 5 362 818 |
| #2848 (commit 144) | 93.0 MiB | 5 476 790 |
| #2542, the NASA-STD-7009 library | 103.5 MiB | 6 393 452 |
| #2938 (commit 220) | 103.8 MiB | 6 398 000 |
| #2922 | 106.9 MiB | 6 672 332 |
| `9189e4d171` | 106.6 MiB | 6 672 332 |

Of the 21.8 MiB the floor gained, 5.5 MiB arrive with #2545 and
10.5 MiB with #2542; the other 5.8 MiB are spread over the commits
between the walked points and were not narrowed further.

## Re-runs

The six rounds ran under load, so the rows that moved were re-run once
every other job had stopped: six rounds, column 2 then column 4 per
row group, on 2026-12-15 from 05:27 to 06:40 UTC. A first attempt was
discarded: its column-4 worktree had no bundled-library snapshot, which
inflated every row that loads the library. The machine's timings are
wide even when idle (spreads of 5–130 %), so the table gives a timing
only where the six samples of the two columns do not overlap.

| Row | Allocations 2 → 4 | Time 2 → 4, where the samples do not overlap |
|---|---|---|
| libs `IndexLibrary` | 128.0 k → 176.4 k, +37.8 % | 22.3 → 34.4 ms |
| libs `DecodeSnapshot` | 86.93 k → 103.0 k, +18.4 % | 16.8 → 22.6 ms |
| libs `ExpandWildcardImports` | 118.0 k → 151.4 k, +28.3 % | undecided |
| model `AnalyseUnresolved` | 23.43 k → 27.56 k, +17.6 % | 25.7 → 38.8 ms |
| model `AnalyseResolved` | 8 406 → 10.10 k, +20.1 % | undecided |
| perf `Analyze/synthetic` | 5.859 M → 7.648 M, +30.5 % | 2.68 → 3.55 s |
| perf `AnalyzeManyDiagnostics/diagnostics=100` · `=400` · `=1600` | +24.0 % · +26.7 % · +29.9 % | 60.1 → 93.0 ms · 221 → 338 ms · 0.908 → 1.32 s |
| perf `REPLLoadFile` | 6.441 M → 8.261 M, +28.2 % | 2.53 → 3.90 s |
| perf `REPLSubmitSnippet` | 6.451 M → 8.790 M, +36.3 % | 2.20 → 3.34 s |
| perf `Instantiate` | 2.468 M → 3.057 M, +23.9 % | 1.45 → 1.80 s |
| perf `BatchSatisfy` | 4.358 M → 5.173 M, +18.7 % | undecided |
| perf `GRPCParseFileUncached` | 758.8 k → 908.4 k, +19.7 % | undecided |
| perf `GRPCVerifyConstraint` | 15.11 k → 16.83 k, +11.4 % (`develop`: +40 %) | undecided |
| perf `FeaturesOf` | 1.787 M → 2.043 M, +14.3 % | undecided |
| perf `LowerChain/chain10` · `/100` · `/1000` | +18.9 % · +20.4 % · +21.2 % | undecided |
| perf `OSLCQuery/pipeline/where-default` | 550.3 k → 836.2 k, +52.0 % | 189 → 290 ms |
| perf `OSLCQuery/pipeline/select-name` · `/where-type` | +9.4 % · +13.6 % | 136 → 164 ms · undecided |
| perf `OSLCQuery/basic/select-name` · `/where-type` | −9.3 % · −11.8 % | undecided |
| perf `WorkspaceEdit/synthetic/reindex+diagnostics` | 6.287 M → 8.151 M, +29.7 % | undecided |
| perf `WorkspaceEdit/vehicle` | 162.3 k → 190.2 k, +17.2 % (`develop`: +27 %) | undecided |
| perf `WorkspaceEditSmallDocBesideLarge` | 122.8 k → 132.8 k, +8.1 % | undecided |
| queryexec `WhereNameMatches` | 4 169 → 8 389, +101.2 % | 1.91 → 2.37 ms |
| runtime `MaterializePlainAttributes` | 424 → 428, +0.9 % | 76.8 → 188 µs |
| runtime `DerivedReadWriteRead` | 57 → 65, +14.0 % (`develop`: +37 %) | 10.9 → 17.8 µs |
| grpc `InstantiateWarmModel` | 2 058 → 2 378, +15.6 % | 424 → 694 µs |
| grpc `ImportCollisionScale/256` … `/2048` | +24.1…+25.0 % | 38.8 → 53.7 ms at `/1024` |
| grpc `ParseSourcesRecorded/analyzed` | 989.8 k → 1.409 M, +42.4 % | 342 → 539 ms |
| grpc `ParseSourcesRecorded/recorded` | 79.19 k → 135.6 k, +71.2 % | undecided |
| lsp `WorkspaceUpdate` | 521.1 k → 631.8 k, +21.2 % | undecided |
| lsp `FormatEdits` | 596 → 679, +13.9 % | undecided |
| repl `LoadModel/elements=250` · `/1000` · `/4000` | +24.9 % · +25.6 % · +25.8 % | 48.1 → 65.0 ms at `/250` |
| repl `RunStateMachine/*` | 128 → 164, +28.1 % | 9.7 → 13.0 µs at `/1000` |
| repl `Instantiate/*` | 53 → 67, +26.4 % | undecided |
| stressmodel `Load/satellites=32` · `=128` | +14.7 % · +14.8 % | undecided |
| stressmodel `EditBeside/satellites=32` · `=128` | +46.4 % · +21.4 % | 1.85 → 3.69 ms · 5.61 → 7.53 ms |
| stressmodel `EditImported/satellites=32` · `=128` | +9.5 % · +9.7 % | 1.01 → 1.40 s · 3.74 → 5.21 s |
| stressmodel `HydratePlane/satellites=32` · `=128` | +9.9 % · +11.5 % (`develop`: +30 % · +37 %) | 119 → 166 ms at `=32` |
| stressmodel `OpenSplit/*` | +9.6…+11.0 % | 1.17 → 1.82 s at `=128/cold` |
| stressmodel `FleetInstantiate/satellites=32` · `=128` | +20.4 % · +21.3 % | 5.14 → 6.56 ms · 18.5 → 24.1 ms |
| stressmodel `Satisfy/*` | +12.3…+14.7 % | undecided |

## Attribution

A first-parent bisect over `v0.13.0..9189e4d171` on allocs/op (B/op for
`OSLCQuery/basic/select-name`), one row per family. Each point is one
run of three iterations (`-benchtime 3x`), so a row whose first
iteration does work the later ones reuse reads higher per operation
than in the six rounds, and the bisect's own rise ("bisect") differs
from the six-round one ("2 → 3") on those rows. Each entry is a merge
at which the row steps, with the step as a share of the bisect's
0.13.0 value; steps under 3 % are left out. A bisect finds
transitions, not causes: a merge named here is where the row moved, and
the rows not walked merge by merge show their remaining rise as sampled
intervals, omitted below.

| Row | 2 → 3 | bisect | Steps |
|---|---:|---:|---|
| libs `IndexLibrary` | +37.8 % | +37.8 % | #2545 +15.5 %, #2542 +20.3 % |
| libs `DecodeSnapshot` | +18.4 % | +18.4 % | #2545 +5.4 %, #2542 +10.5 % |
| export `RepeatedModelExport/fresh` | +17.3 % | +31.7 % | #2545 +8.4 %, #2542 +12.2 %, #2924 +5.0 % |
| perf `AnalyzeManyDiagnostics/diagnostics=400` | +26.7 % | +26.7 % | #3009 +13.7 %, #2542 +4.4 %, #2924 +4.3 %, #2545 +3.3 % |
| perf `Analyze/synthetic` | +23.1 % | +20.6 % | #2938 +7.1 %, #2924 +5.8 % |
| repl `LoadModel/elements=250` | +24.4 % | +23.3 % | #2924 +6.9 %, #2922 +5.8 %, #2938 +5.2 % |
| perf `ImportValues/flat/parts=100` | +23.0 % | +22.9 % | #2922 +7.3 %, #2938 +5.8 %, #2924 +4.9 % |
| stressmodel `Load/satellites=32` | +17.3 % | +20.4 % | #2938 +9.1 %, #2922 +5.0 % |
| stressmodel `HydratePlane/satellites=32` | +30.4 % | +30.3 % | #2922 +17.9 %, #2672 +6.4 % |
| model `AnalyseResolved` | +19.8 % | +18.7 % | #2804 +11.9 %, #2924 +11.6 %, #2922 +4.1 %, #2971 −10.4 %, #2672 −7.6 % |
| perf `AnalyzeRequirementGroup/members=8` | +18.2 % | +17.7 % | #2804 +26.9 %, #2971 −23.4 %, #2924 +6.9 % |
| grpc `ParseSourcesRecorded/analyzed` | +37.6 % | +36.3 % | #2922 +9.5 %, #3028 +7.3 %, #2924 +4.4 %, #2938 +3.8 % |
| grpc `ParseSourcesRecorded/recorded` | +543 % | +540 % | #2814 +326 %, #2922 +124 %, #3028 +36 %, #3026 +20 %; fixed by #3073 |
| perf `WorkspaceEditSmallDocBesideLarge` | +2 876 % | +2 876 % | #2922 +2 640 %, #3026 +217 %, #2672 +11 %; fixed by #3069 |
| perf `WorkspaceEdit/vehicle` | +26.8 % | +31.0 % | #2922 +28.2 %, #3009 +7.6 %, #2672 −9.4 %; partly fixed by #3069 |
| lsp `WorkspaceUpdate` | +187 % | +182 % | #2672 +179 %; fixed by #3075 |
| stressmodel `EditBeside/satellites=32` | +143 % | +142 % | #2672 +133 %; partly fixed by #3075 |
| perf `OSLCQuery/basic/select-name`, B/op | +300 % | +297 % | #2777 +273 %, #2542 +38 %, #2672 −17 %; fixed by #3071 |
| perf `OSLCQuery/pipeline/where-default` | +44.8 % | +44.1 % | #2777 +20.7 %, #2854 +11.6 %, #2672 +4.9 % |
| queryexec `WhereNameMatches` | +101 % | +96.0 % | #2777 +45.2 %, #2854 +45.2 % |
| runtime `MaterializePlainAttributes` | +76.5 % | +57.6 % | #2757 +54.2 %; fixed by #3082 |
| stressmodel `FleetInstantiate/satellites=32` | +67.5 % | +65.7 % | #2757 +55.3 %; partly fixed by #3082 |
| perf `GRPCVerifyConstraint` | +40.3 % | +40.3 % | #2757 +32.1 %, #2924 +4.1 %; partly fixed by #3082 |
| grpc `InstantiateWarmModel` | +53.5 % | +22.5 % | #2757 +13.9 %; partly fixed by #3082 |
| perf `LowerChain/chain100` | +20.4 % | +20.3 % | #3033 +20.3 % |
| repl `RunStateMachine/elements=250` | +28.1 % | +25.2 % | #3000 +10.7 %, #2672 +8.4 %, #2823 +7.6 %, #3045 −4.6 % |


What the merges are, by their own titles:

- **#2545, #2542** add the NPR 7150.2D and NASA-STD-7009B libraries
  and their checks to the bundle. Every row that reads the bundled
  library pays for its size, and so does the process floor
  ([Whole binary](#whole-binary)).
- **#2757** "avoid false subsetted feature cycles". #3082 removes its
  allocations for a feature nothing subsets; its checks still run on
  each first read.
- **#2672** "find an enclosing namespace's import before an outer
  member". #3075 shares the importer-independent part of that reading.
- **#2922** "add opt-in model hygiene lints with quick fixes". #3069
  confines the `unused-definition` gather to when the lint is
  selected; the rest of what #2922 adds to load rows remains.
- **#2777, #2854** "add metadata, activity and bound-subject
  properties" to queries and "read annotations through a declared
  member path". #3071 removes a per-query sort;
  `WhereNameMatches` and `OSLCQuery/pipeline/where-default` keep their
  rise.
- **#2924, #2938, #2804** are name-resolution and typing fixes
  (library members under a model package, features typed through the
  library features they specialize, standalone featuring
  declarations); **#3009** closes review findings; **#3033, #3000**
  store lowered flows and state machines by id; **#2823** reads
  properties against the run; **#3028, #3026, #2814** are features.
  Each is a measured transition; none was examined for a cheaper form.

`develop` moved seven first-parent commits between columns 3 and 4.
One run per point, with the snapshot: `Analyze/synthetic` allocates
7.32 M at `9189e4d171`, 7.14 M after #3052, 7.63 M after #3054 and
7.75 M after #3059; at #3059 `OSLCQuery/pipeline/where-default` goes
from 797 k to 836 k and perf `Instantiate` from 3.28 M to 3.41 M.
Column 4 includes these and column 3 does not. #3054 is a refactor
"address SonarCloud findings in internal/semantic"; its +6.8 % on
`Analyze/synthetic` was not examined.

## What this record does not measure

- **0.14.0 itself.** Column 4 is a local merge at `9c278df017`, and
  the [cutoff](#reassessment-at-the-0140-cutoff) a local merge of
  `develop` at `09bc054919` with #3102, #3105 and #3106; neither is the
  release head. The run [after the cutoff](#reassessment-at-the-0140-cutoff)
  measures `release/0.14.0` at `1560d5b6cf`. The seven commits from
  there to `9367594554` change no Go file outside tests and were not
  measured.
- **Column 4 over the whole benchmark set.** It was run on the rows of
  the [quiet re-run](#re-runs) only.
- **Tight timings.** The host is a shared 8-vCPU virtual machine that
  was busy throughout the six main rounds. Bytes and allocations are
  exact; a timing is given only where six quiet samples do not overlap.
- **`ConvertAPIJSON/satellites=512`**, skipped as in every earlier
  record.
- **The rows that fail** ([above](#rows-that-fail)), including the three
  `Fib(25)` rows that 0.13.0 ran.
- **Every contributor to a multi-step row.** The bisects sample the
  first-parent line and walk the large steps; the small steps between
  sampled points are not attributed.
- **All of the resident-memory growth.** 16.0 of the floor's 21.8 MiB
  arrive with the two libraries; the rest is not attributed, and the
  model-dependent part was not walked.
- **Binary size by cause.** `sysml` grows from 64.2 MB to 74.2 MB and
  `sysml-lsp` from 40.1 MB to 51.4 MB; not attributed.
- **A fix for the residual rise.** Only the five named regressions were
  fixed.

## Reading the rows

Medians of six rounds unless a section says otherwise. "2 → 3" is
0.13.0 rebuilt against `develop` at `9189e4d171`, the same toolchain.
"spread 2 · 3" is (max − min) / median over the six samples of each
column; `0 · 0 %` on B/op or allocs/op means the figure is exact, and a
timing row is listed only when its samples do not overlap, which under
the load of the main rounds marks a row for the re-run and decides
nothing. The last column is the quiet re-run's column 4 against its
own column 2, where the row was re-run. `Ki`, `Mi`, `Gi` are binary; MB
is decimal.

## Every moved benchmark metric

Every row of the six rounds whose bytes or allocations per operation
move by 5 % or more (3 % in `tests/stressmodel`), and every sec/op
movement of 5 % or more whose samples do not overlap, column 2 → 3.

#### `internal/doc/queryexec`

| Row | Metric | 0.13.0 | 0.13.0 rebuilt | `develop` | 2 → 3 | spread 2 · 3 | with the five fixes (against 2) |
|---|---|---:|---:|---:|---:|---:|---:|
| `WhereNameMatches` | allocs/op | 4 174 | 4 170 | 8 390 | +101.2 % | 0 · 0 % | 8 389 (+101.2 %) |

#### `internal/exec/runtime`

| Row | Metric | 0.13.0 | 0.13.0 rebuilt | `develop` | 2 → 3 | spread 2 · 3 | with the five fixes (against 2) |
|---|---|---:|---:|---:|---:|---:|---:|
| `AssignmentLoopStep` | B/op | 934.3 Ki | 934.2 Ki | 1008 Ki | +7.9 % | 0 · 0 % |  |
| `DerivedReadWriteRead` | B/op | 2.953 Ki | 2.953 Ki | 3.961 Ki | +34.1 % | 0 · 0 % | 3.523 Ki (+19.3 %) |
| `DerivedReadWriteRead` | allocs/op | 57 | 57 | 78 | +36.8 % | 0 · 0 % | 65 (+14.0 %) |
| `IntegerArithmeticLoop` | B/op | 296.6 Ki | 296.6 Ki | 273.7 Ki | -7.7 % | 1 · 0 % |  |
| `IntegerArithmeticLoop` | allocs/op | 9 080 | 9 079 | 8 080 | -11.0 % | 0 · 0 % |  |
| `IntegerArithmeticLoopBeyondInt64` | allocs/op | 13.08 k | 13.08 k | 12.08 k | -7.6 % | 0 · 0 % |  |
| `MaterializePlainAttributes` | sec/op | 78.2 µs | 80.9 µs | 239 µs | +195.6 % | 107 · 40 % | 188 µs (+144.6 %) |
| `MaterializePlainAttributes` | B/op | 45.68 Ki | 45.67 Ki | 69.92 Ki | +53.1 % | 0 · 4 % | 57.87 Ki (+26.7 %) |
| `MaterializePlainAttributes` | allocs/op | 424 | 424 | 748 | +76.5 % | 0 · 0 % | 428 (+0.9 %) |
| `RationalDecimalLoop` | B/op | 296.5 Ki | 296.6 Ki | 273.6 Ki | -7.7 % | 0 · 0 % |  |
| `RationalDecimalLoop` | allocs/op | 9 077 | 9 078 | 8 079 | -11.0 % | 0 · 0 % |  |
| `RealDecimalLoop` | B/op | 296.6 Ki | 296.6 Ki | 273.7 Ki | -7.7 % | 0 · 0 % |  |
| `RealDecimalLoop` | allocs/op | 9 078 | 9 078 | 8 080 | -11.0 % | 0 · 0 % |  |

#### `internal/frontend/grpc`

| Row | Metric | 0.13.0 | 0.13.0 rebuilt | `develop` | 2 → 3 | spread 2 · 3 | with the five fixes (against 2) |
|---|---|---:|---:|---:|---:|---:|---:|
| `ImportCollisionScale/1024` | B/op | 19.23 Mi | 19.4 Mi | 22.63 Mi | +16.6 % | 8 · 6 % | 23.97 Mi (+26.1 %) |
| `ImportCollisionScale/1024` | allocs/op | 143.9 k | 144 k | 167.5 k | +16.3 % | 1 · 1 % | 178.8 k (+24.4 %) |
| `ImportCollisionScale/2048` | B/op | 38.17 Mi | 39.1 Mi | 45.94 Mi | +17.5 % | 14 · 9 % | 48.92 Mi (+28.8 %) |
| `ImportCollisionScale/2048` | allocs/op | 280.7 k | 280 k | 323.2 k | +15.4 % | 1 · 0 % | 348.4 k (+24.1 %) |
| `ImportCollisionScale/256` | B/op | 4.735 Mi | 4.805 Mi | 5.813 Mi | +21.0 % | 9 · 8 % | 6.06 Mi (+29.4 %) |
| `ImportCollisionScale/256` | allocs/op | 38.27 k | 38.38 k | 46.37 k | +20.8 % | 2 · 1 % | 47.74 k (+25.0 %) |
| `ImportCollisionScale/512` | B/op | 9.478 Mi | 9.709 Mi | 11.19 Mi | +15.2 % | 13 · 7 % | 11.89 Mi (+27.1 %) |
| `ImportCollisionScale/512` | allocs/op | 73.71 k | 74.01 k | 86.89 k | +17.4 % | 2 · 1 % | 91.65 k (+24.6 %) |
| `InstantiateWarmModel` | B/op | 144.4 Ki | 152.6 Ki | 230.8 Ki | +51.3 % | 53 · 23 % | 191.1 Ki (+33.3 %) |
| `InstantiateWarmModel` | allocs/op | 2 064 | 2 114 | 3 246 | +53.5 % | 26 · 11 % | 2 378 (+15.6 %) |
| `ParseSourcesRecorded/analyzed` | B/op | 95.11 Mi | 95.09 Mi | 147.3 Mi | +54.9 % | 0 · 0 % | 152.4 Mi (+60.2 %) |
| `ParseSourcesRecorded/analyzed` | allocs/op | 989.8 k | 989.8 k | 1.362 M | +37.6 % | 0 · 0 % | 1.409 M (+42.4 %) |
| `ParseSourcesRecorded/recorded` | sec/op | 31 ms | 51.6 ms | 220 ms | +326.5 % | 164 · 71 % | 48.1 ms (+74.9 %) |
| `ParseSourcesRecorded/recorded` | B/op | 12.05 Mi | 12.05 Mi | 77.78 Mi | +545.5 % | 0 · 0 % | 29.01 Mi (+140.9 %) |
| `ParseSourcesRecorded/recorded` | allocs/op | 79.19 k | 79.19 k | 509.4 k | +543.2 % | 0 · 0 % | 135.6 k (+71.2 %) |

#### `internal/frontend/lsp`

| Row | Metric | 0.13.0 | 0.13.0 rebuilt | `develop` | 2 → 3 | spread 2 · 3 | with the five fixes (against 2) |
|---|---|---:|---:|---:|---:|---:|---:|
| `FormatEdits` | B/op | 743.1 Ki | 743.1 Ki | 958.3 Ki | +29.0 % | 0 · 0 % | 958.3 Ki (+29.0 %) |
| `FormatEdits` | allocs/op | 596 | 596 | 679 | +13.9 % | 0 · 0 % | 679 (+13.9 %) |
| `ReferencesCold` | B/op | 145 Mi | 145.1 Mi | 124.7 Mi | -14.0 % | 1 · 0 % |  |
| `ReferencesCold` | allocs/op | 127.7 k | 127.9 k | 107.2 k | -16.2 % | 0 · 0 % |  |
| `ReferencesWarm` | B/op | 335.3 Ki | 335.3 Ki | 364.3 Ki | +8.7 % | 0 · 0 % |  |
| `RenameWarm` | B/op | 923.4 Ki | 945.9 Ki | 1.108 Mi | +19.9 % | 24 · 2 % |  |
| `WorkspaceUpdate` | B/op | 58.14 Mi | 58.14 Mi | 210.3 Mi | +261.8 % | 1 · 1 % | 78.29 Mi (+34.4 %) |
| `WorkspaceUpdate` | allocs/op | 521.6 k | 521.6 k | 1.498 M | +187.2 % | 0 · 0 % | 631.8 k (+21.2 %) |

#### `internal/frontend/repl`

| Row | Metric | 0.13.0 | 0.13.0 rebuilt | `develop` | 2 → 3 | spread 2 · 3 | with the five fixes (against 2) |
|---|---|---:|---:|---:|---:|---:|---:|
| `Instantiate/elements=1000` | B/op | 8.046 Ki | 8.068 Ki | 8.516 Ki | +5.5 % | 1 · 2 % | 8.538 Ki (+6.2 %) |
| `Instantiate/elements=1000` | allocs/op | 53 | 53 | 67 | +26.4 % | 0 · 1 % | 67 (+26.4 %) |
| `Instantiate/elements=250` | B/op | 8.056 Ki | 8.13 Ki | 8.543 Ki | +5.1 % | 2 · 0 % | 8.549 Ki (+5.5 %) |
| `Instantiate/elements=250` | allocs/op | 53 | 53 | 67 | +26.4 % | 0 · 1 % | 67 (+26.4 %) |
| `Instantiate/elements=4000` | B/op | 8.042 Ki | 8.032 Ki | 8.486 Ki | +5.7 % | 1 · 2 % | 8.501 Ki (+5.8 %) |
| `Instantiate/elements=4000` | allocs/op | 53 | 53 | 67 | +26.4 % | 0 · 1 % | 67 (+26.4 %) |
| `LoadModel/elements=0` | allocs/op | 2 164 | 2 164 | 2 005 | -7.3 % | 0 · 0 % | 1 982 (-8.4 %) |
| `LoadModel/elements=1000` | B/op | 59.51 Mi | 59.53 Mi | 76.98 Mi | +29.3 % | 0 · 0 % | 73.49 Mi (+23.4 %) |
| `LoadModel/elements=1000` | allocs/op | 614.4 k | 614.4 k | 767.8 k | +25.0 % | 0 · 0 % | 771.6 k (+25.6 %) |
| `LoadModel/elements=250` | B/op | 15.06 Mi | 15.06 Mi | 19.24 Mi | +27.8 % | 0 · 0 % | 18.59 Mi (+23.4 %) |
| `LoadModel/elements=250` | allocs/op | 159.3 k | 159.3 k | 198.1 k | +24.4 % | 0 · 0 % | 198.9 k (+24.9 %) |
| `LoadModel/elements=4000` | B/op | 237.8 Mi | 237.9 Mi | 316 Mi | +32.8 % | 0 · 0 % | 294.3 Mi (+23.7 %) |
| `LoadModel/elements=4000` | allocs/op | 2.434 M | 2.434 M | 3.046 M | +25.1 % | 0 · 0 % | 3.062 M (+25.8 %) |
| `RunStateMachine/elements=1000` | B/op | 6.797 Ki | 6.797 Ki | 8.18 Ki | +20.3 % | 0 · 0 % | 8.18 Ki (+20.3 %) |
| `RunStateMachine/elements=1000` | allocs/op | 128 | 128 | 164 | +28.1 % | 0 · 0 % | 164 (+28.1 %) |
| `RunStateMachine/elements=250` | B/op | 6.797 Ki | 6.797 Ki | 8.18 Ki | +20.3 % | 0 · 0 % | 8.18 Ki (+20.3 %) |
| `RunStateMachine/elements=250` | allocs/op | 128 | 128 | 164 | +28.1 % | 0 · 0 % | 164 (+28.1 %) |
| `RunStateMachine/elements=4000` | B/op | 6.797 Ki | 6.797 Ki | 8.18 Ki | +20.3 % | 0 · 0 % | 8.18 Ki (+20.3 %) |
| `RunStateMachine/elements=4000` | allocs/op | 128 | 128 | 164 | +28.1 % | 0 · 0 % | 164 (+28.1 %) |

#### `internal/ir/lower`

| Row | Metric | 0.13.0 | 0.13.0 rebuilt | `develop` | 2 → 3 | spread 2 · 3 | with the five fixes (against 2) |
|---|---|---:|---:|---:|---:|---:|---:|
| `ToActionGraphStarOfSuccessions/successions=200` | B/op | 4.282 Mi | 4.282 Mi | 4.706 Mi | +9.9 % | 0 · 0 % |  |
| `ToActionGraphStarOfSuccessions/successions=200` | allocs/op | 74.22 k | 74.22 k | 80.43 k | +8.4 % | 0 · 0 % |  |
| `ToActionGraphStarOfSuccessions/successions=50` | B/op | 1.074 Mi | 1.074 Mi | 1.18 Mi | +9.9 % | 0 · 0 % |  |
| `ToActionGraphStarOfSuccessions/successions=50` | allocs/op | 18.69 k | 18.69 k | 20.25 k | +8.4 % | 0 · 0 % |  |
| `ToActionGraphStarOfSuccessions/successions=800` | B/op | 17.11 Mi | 17.11 Mi | 18.79 Mi | +9.9 % | 0 · 0 % |  |
| `ToActionGraphStarOfSuccessions/successions=800` | allocs/op | 296.3 k | 296.3 k | 321.2 k | +8.4 % | 0 · 0 % |  |

#### `internal/syntax/ast/astcodec`

| Row | Metric | 0.13.0 | 0.13.0 rebuilt | `develop` | 2 → 3 | spread 2 · 3 | with the five fixes (against 2) |
|---|---|---:|---:|---:|---:|---:|---:|
| `Encode` | B/op | 267.5 Ki | 267.5 Ki | 285.7 Ki | +6.8 % | 0 · 0 % |  |
| `Reachable` | B/op | 99.69 Ki | 99.69 Ki | 105.6 Ki | +5.9 % | 0 · 0 % |  |

#### `internal/translate/export`

| Row | Metric | 0.13.0 | 0.13.0 rebuilt | `develop` | 2 → 3 | spread 2 · 3 | with the five fixes (against 2) |
|---|---|---:|---:|---:|---:|---:|---:|
| `DecodePre1855Turtle/n=100` | B/op | 52.75 Mi | 52.75 Mi | 55.63 Mi | +5.5 % | 0 · 0 % |  |
| `DecodePre1855Turtle/n=100` | allocs/op | 388.8 k | 388.8 k | 416.7 k | +7.2 % | 0 · 0 % |  |
| `DecodePre1855Turtle/n=200` | B/op | 105.9 Mi | 105.9 Mi | 111.7 Mi | +5.5 % | 0 · 0 % |  |
| `DecodePre1855Turtle/n=200` | allocs/op | 753.7 k | 753.7 k | 808.8 k | +7.3 % | 0 · 0 % |  |
| `DecodePre1855Turtle/n=50` | B/op | 26.27 Mi | 26.27 Mi | 27.71 Mi | +5.5 % | 0 · 0 % |  |
| `DecodePre1855Turtle/n=50` | allocs/op | 206.3 k | 206.3 k | 220.7 k | +7.0 % | 0 · 0 % |  |
| `RepeatedModelExport/fresh` | B/op | 41.9 Mi | 41.9 Mi | 36.51 Mi | -12.9 % | 0 · 0 % |  |
| `RepeatedModelExport/fresh` | allocs/op | 181.8 k | 181.8 k | 213.3 k | +17.3 % | 0 · 0 % |  |
| `RepeatedModelExport/prepared` | B/op | 39.9 Mi | 39.9 Mi | 32.87 Mi | -17.6 % | 0 · 0 % |  |
| `RepeatedModelExport/prepared` | allocs/op | 164.2 k | 164.2 k | 188.1 k | +14.5 % | 0 · 0 % |  |

#### `internal/workspace/libs`

| Row | Metric | 0.13.0 | 0.13.0 rebuilt | `develop` | 2 → 3 | spread 2 · 3 | with the five fixes (against 2) |
|---|---|---:|---:|---:|---:|---:|---:|
| `DecodeSnapshot` | B/op | 46.06 Mi | 46.06 Mi | 62.81 Mi | +36.4 % | 0 · 0 % | 62.81 Mi (+36.4 %) |
| `DecodeSnapshot` | allocs/op | 86.93 k | 86.93 k | 103 k | +18.4 % | 0 · 0 % | 103 k (+18.4 %) |
| `ExpandWildcardImports` | B/op | 15.93 Mi | 15.93 Mi | 21.15 Mi | +32.7 % | 0 · 1 % | 21.09 Mi (+32.4 %) |
| `ExpandWildcardImports` | allocs/op | 118 k | 118 k | 151.4 k | +28.3 % | 0 · 0 % | 151.4 k (+28.3 %) |
| `IndexLibrary` | B/op | 16.57 Mi | 16.58 Mi | 25.27 Mi | +52.5 % | 0 · 0 % | 25.27 Mi (+52.4 %) |
| `IndexLibrary` | allocs/op | 128 k | 128 k | 176.4 k | +37.8 % | 0 · 0 % | 176.4 k (+37.8 %) |
| `SetDigest` | B/op | 1.998 Mi | 1.998 Mi | 2.48 Mi | +24.1 % | 0 · 0 % |  |
| `UnionSourceReadAll/files=400` | B/op | 1.525 Mi | 1.525 Mi | 698.3 Ki | -55.3 % | 0 · 0 % |  |
| `UnionSourceReadAll/files=400` | allocs/op | 18.48 k | 18.48 k | 7 683 | -58.4 % | 0 · 0 % |  |
| `UnionSourceReadAll/files=50` | B/op | 194.9 Ki | 194.9 Ki | 87.04 Ki | -55.3 % | 0 · 0 % |  |
| `UnionSourceReadAll/files=50` | allocs/op | 2 362 | 2 362 | 1 012 | -57.2 % | 0 · 0 % |  |

#### `internal/workspace/model`

| Row | Metric | 0.13.0 | 0.13.0 rebuilt | `develop` | 2 → 3 | spread 2 · 3 | with the five fixes (against 2) |
|---|---|---:|---:|---:|---:|---:|---:|
| `AnalyseResolved` | sec/op | 3.06 ms | 2.68 ms | 3.48 ms | +29.9 % | 24 · 274 % | 2.85 ms (+17.0 %) |
| `AnalyseResolved` | B/op | 682.8 Ki | 682.8 Ki | 804.9 Ki | +17.9 % | 0 · 0 % | 787.2 Ki (+15.3 %) |
| `AnalyseResolved` | allocs/op | 8 406 | 8 406 | 10.07 k | +19.8 % | 0 · 0 % | 10.1 k (+20.1 %) |
| `AnalyseUnresolved` | B/op | 5.801 Mi | 5.801 Mi | 8.882 Mi | +53.1 % | 0 · 1 % | 8.808 Mi (+51.8 %) |
| `AnalyseUnresolved` | allocs/op | 23.43 k | 23.43 k | 27.82 k | +18.8 % | 0 · 0 % | 27.56 k (+17.6 %) |

#### `tests/codegen`

| Row | Metric | 0.13.0 | 0.13.0 rebuilt | `develop` | 2 → 3 | spread 2 · 3 | with the five fixes (against 2) |
|---|---|---:|---:|---:|---:|---:|---:|
| `CompiledCalc/Hypot(3.0,4.0)/interpreted` | B/op | 8.303 Ki | 8.296 Ki | 10.8 Ki | +30.1 % | 0 · 2 % |  |
| `CompiledCalc/Hypot(3.0,4.0)/interpreted` | allocs/op | 87 | 87 | 96 | +10.3 % | 0 · 1 % |  |

#### `tests/export`

| Row | Metric | 0.13.0 | 0.13.0 rebuilt | `develop` | 2 → 3 | spread 2 · 3 | with the five fixes (against 2) |
|---|---|---:|---:|---:|---:|---:|---:|
| `WriteAPIJSON/ISQAtomicNuclear/compact` | B/op | 583.8 Mi | 583.3 Mi | 359.2 Mi | -38.4 % | 0 · 0 % |  |
| `WriteAPIJSON/ISQAtomicNuclear/standard` | B/op | 584.5 Mi | 584.4 Mi | 360.3 Mi | -38.3 % | 0 · 0 % |  |
| `WriteAPIJSON/SimpleVehicleModel/compact` | B/op | 1.364 Gi | 1.364 Gi | 896.9 Mi | -35.8 % | 0 · 0 % |  |
| `WriteAPIJSON/SimpleVehicleModel/compact` | allocs/op | 4.894 M | 4.894 M | 4.491 M | -8.2 % | 0 · 0 % |  |
| `WriteAPIJSON/SimpleVehicleModel/standard` | B/op | 1.391 Gi | 1.391 Gi | 924.9 Mi | -35.1 % | 0 · 0 % |  |
| `WriteAPIJSON/SimpleVehicleModel/standard` | allocs/op | 4.777 M | 4.777 M | 4.374 M | -8.4 % | 0 · 0 % |  |
| `WriteAPIJSON/then_after_members/compact` | B/op | 175.2 Mi | 175.2 Mi | 101.8 Mi | -41.9 % | 0 · 0 % |  |
| `WriteAPIJSON/then_after_members/compact` | allocs/op | 530.3 k | 530.3 k | 470.1 k | -11.3 % | 0 · 0 % |  |
| `WriteAPIJSON/then_after_members/standard` | B/op | 179.9 Mi | 179.9 Mi | 106.4 Mi | -40.8 % | 0 · 0 % |  |
| `WriteAPIJSON/then_after_members/standard` | allocs/op | 521.6 k | 521.6 k | 461.4 k | -11.5 % | 0 · 0 % |  |

#### `tests/perf`

| Row | Metric | 0.13.0 | 0.13.0 rebuilt | `develop` | 2 → 3 | spread 2 · 3 | with the five fixes (against 2) |
|---|---|---:|---:|---:|---:|---:|---:|
| `ActionChain/chain10` | B/op | 177.6 Ki | 160.6 Ki | 187.6 Ki | +16.8 % | 33 · 23 % |  |
| `ActionChain/chain10` | allocs/op | 667 | 667 | 735 | +10.2 % | 0 · 0 % |  |
| `ActionChain/chain100` | B/op | 677.8 Ki | 677.1 Ki | 784.2 Ki | +15.8 % | 1 · 0 % |  |
| `ActionChain/chain100` | allocs/op | 5 900 | 5 900 | 6 341 | +7.5 % | 0 · 0 % |  |
| `ActionChain/chain1000` | B/op | 6.551 Mi | 6.569 Mi | 7.681 Mi | +16.9 % | 2 · 1 % |  |
| `ActionChain/chain1000` | allocs/op | 59.01 k | 59.15 k | 63.32 k | +7.1 % | 2 · 1 % |  |
| `ActionLoop/for10` | B/op | 21.65 Ki | 21.65 Ki | 24.13 Ki | +11.5 % | 0 · 0 % |  |
| `ActionLoop/for10` | allocs/op | 208 | 208 | 232 | +11.5 % | 0 · 0 % |  |
| `Analyze/synthetic` | sec/op | 2.76 s | 2.97 s | 3.61 s | +21.8 % | 18 · 20 % | 3.55 s (+32.5 %) |
| `Analyze/synthetic` | B/op | 537.6 Mi | 537.7 Mi | 605 Mi | +12.5 % | 0 · 0 % | 666.8 Mi (+23.2 %) |
| `Analyze/synthetic` | allocs/op | 5.854 M | 5.854 M | 7.206 M | +23.1 % | 0 · 0 % | 7.648 M (+30.5 %) |
| `AnalyzeManyDiagnostics/diagnostics=100` | sec/op | 85.9 ms | 61.3 ms | 100 ms | +63.5 % | 22 · 54 % | 93 ms (+54.7 %) |
| `AnalyzeManyDiagnostics/diagnostics=100` | B/op | 5.925 Mi | 5.925 Mi | 9.081 Mi | +53.2 % | 0 · 1 % | 9.05 Mi (+52.7 %) |
| `AnalyzeManyDiagnostics/diagnostics=100` | allocs/op | 25.8 k | 25.8 k | 31.99 k | +24.0 % | 0 · 0 % | 31.99 k (+24.0 %) |
| `AnalyzeManyDiagnostics/diagnostics=1600` | sec/op | 1.05 s | 960 ms | 1.34 s | +39.5 % | 15 · 36 % | 1.32 s (+45.1 %) |
| `AnalyzeManyDiagnostics/diagnostics=1600` | B/op | 17.34 Mi | 17.29 Mi | 22.4 Mi | +29.6 % | 1 · 0 % | 22.32 Mi (+28.9 %) |
| `AnalyzeManyDiagnostics/diagnostics=1600` | allocs/op | 126.4 k | 126.4 k | 164.1 k | +29.9 % | 0 · 0 % | 164.1 k (+29.9 %) |
| `AnalyzeManyDiagnostics/diagnostics=400` | sec/op | 246 ms | 215 ms | 337 ms | +56.7 % | 11 · 36 % | 338 ms (+53.1 %) |
| `AnalyzeManyDiagnostics/diagnostics=400` | B/op | 7.995 Mi | 7.995 Mi | 11.69 Mi | +46.2 % | 0 · 2 % | 11.72 Mi (+46.6 %) |
| `AnalyzeManyDiagnostics/diagnostics=400` | allocs/op | 46.91 k | 46.91 k | 59.44 k | +26.7 % | 0 · 0 % | 59.44 k (+26.7 %) |
| `AnalyzeRequirementGroup/members=16` | B/op | 498.5 Ki | 498.5 Ki | 547.6 Ki | +9.8 % | 0 · 0 % |  |
| `AnalyzeRequirementGroup/members=16` | allocs/op | 5 417 | 5 417 | 6 347 | +17.2 % | 0 · 0 % |  |
| `AnalyzeRequirementGroup/members=32` | B/op | 790 Ki | 790 Ki | 866.7 Ki | +9.7 % | 0 · 0 % |  |
| `AnalyzeRequirementGroup/members=32` | allocs/op | 8 461 | 8 461 | 9 870 | +16.7 % | 0 · 0 % |  |
| `AnalyzeRequirementGroup/members=64` | B/op | 1.36 Mi | 1.36 Mi | 1.486 Mi | +9.2 % | 0 · 0 % |  |
| `AnalyzeRequirementGroup/members=64` | allocs/op | 14.42 k | 14.42 k | 16.77 k | +16.3 % | 0 · 0 % |  |
| `AnalyzeRequirementGroup/members=8` | B/op | 331.3 Ki | 331.3 Ki | 370.6 Ki | +11.9 % | 0 · 0 % |  |
| `AnalyzeRequirementGroup/members=8` | allocs/op | 3 771 | 3 771 | 4 456 | +18.2 % | 0 · 0 % |  |
| `BatchConstraints` | B/op | 4.992 Mi | 5.186 Mi | 5.839 Mi | +12.6 % | 17 · 123 % |  |
| `BatchConstraints` | allocs/op | 74.27 k | 75.42 k | 80.17 k | +6.3 % | 7 · 58 % |  |
| `BatchSatisfy` | sec/op | 2.28 s | 2.45 s | 2.98 s | +21.9 % | 18 · 67 % | 2.81 s (+24.2 %) |
| `BatchSatisfy` | B/op | 504.6 Mi | 504.2 Mi | 562.5 Mi | +11.6 % | 0 · 0 % | 588 Mi (+13.3 %) |
| `BatchSatisfy` | allocs/op | 4.127 M | 4.127 M | 4.869 M | +18.0 % | 0 · 0 % | 5.173 M (+18.7 %) |
| `ConnectEvaluateHTTP` | allocs/op | 217 | 217 | 229 | +5.5 % | 0 · 0 % |  |
| `ExecuteAction` | allocs/op | 198 | 198 | 222 | +12.1 % | 0 · 0 % | 222 (+12.1 %) |
| `ExecuteActionFreshContext` | B/op | 53.89 Ki | 53.93 Ki | 58.49 Ki | +8.5 % | 1 · 3 % |  |
| `ExecuteActionFreshContext` | allocs/op | 459 | 459 | 504 | +9.8 % | 0 · 0 % |  |
| `ExploreDueOrder` | B/op | 12.78 Mi | 12.78 Mi | 14.21 Mi | +11.2 % | 0 · 0 % |  |
| `ExploreDueOrder` | allocs/op | 106.3 k | 106.3 k | 125.7 k | +18.3 % | 0 · 0 % |  |
| `FeaturesOf` | B/op | 237.9 Mi | 238.4 Mi | 260.3 Mi | +9.2 % | 0 · 0 % | 260.9 Mi (+9.9 %) |
| `FeaturesOf` | allocs/op | 1.789 M | 1.792 M | 2.036 M | +13.7 % | 0 · 0 % | 2.043 M (+14.3 %) |
| `FormattingEdits/library-x1` | B/op | 46.58 Mi | 46.58 Mi | 32.32 Mi | -30.6 % | 0 · 0 % |  |
| `FormattingEdits/library-x1` | allocs/op | 62.39 k | 62.39 k | 48.88 k | -21.7 % | 0 · 0 % |  |
| `FormattingEdits/library-x8` | B/op | 390.1 Mi | 390.1 Mi | 272.9 Mi | -30.0 % | 0 · 0 % |  |
| `FormattingEdits/library-x8` | allocs/op | 497.3 k | 497.3 k | 389.6 k | -21.7 % | 0 · 0 % |  |
| `GRPCEvaluate` | B/op | 11.42 Ki | 11.42 Ki | 12 Ki | +5.1 % | 0 · 0 % |  |
| `GRPCEvaluate` | allocs/op | 137 | 137 | 149 | +8.8 % | 0 · 0 % |  |
| `GRPCParseFileCached` | B/op | 5.844 Ki | 5.844 Ki | 6.344 Ki | +8.6 % | 0 · 0 % |  |
| `GRPCParseFileCached` | allocs/op | 14 | 14 | 15 | +7.1 % | 0 · 0 % |  |
| `GRPCParseFileUncached` | B/op | 173.5 Mi | 173.5 Mi | 221.3 Mi | +27.6 % | 5 · 5 % | 216.1 Mi (+24.6 %) |
| `GRPCParseFileUncached` | allocs/op | 758.8 k | 758.8 k | 912.8 k | +20.3 % | 2 · 2 % | 908.4 k (+19.7 %) |
| `GRPCVerifyConstraint` | B/op | 873.4 Ki | 873.4 Ki | 1.185 Mi | +38.9 % | 0 · 0 % | 1.032 Mi (+21.0 %) |
| `GRPCVerifyConstraint` | allocs/op | 15.11 k | 15.11 k | 21.21 k | +40.3 % | 0 · 0 % | 16.83 k (+11.4 %) |
| `ImportValues/flat/parts=100/attrs=3` | sec/op | 52 ms | 45.3 ms | 63.6 ms | +40.5 % | 9 · 34 % |  |
| `ImportValues/flat/parts=100/attrs=3` | B/op | 13.92 Mi | 13.92 Mi | 16.4 Mi | +17.8 % | 0 · 0 % |  |
| `ImportValues/flat/parts=100/attrs=3` | allocs/op | 176.2 k | 176.2 k | 216.8 k | +23.0 % | 0 · 0 % |  |
| `ImportValues/flat/parts=2000/attrs=3` | sec/op | 1.12 s | 1.07 s | 1.41 s | +32.0 % | 31 · 23 % |  |
| `ImportValues/flat/parts=2000/attrs=3` | B/op | 300.8 Mi | 300.8 Mi | 368.4 Mi | +22.5 % | 0 · 0 % |  |
| `ImportValues/flat/parts=2000/attrs=3` | allocs/op | 3.317 M | 3.317 M | 4.132 M | +24.6 % | 0 · 0 % |  |
| `ImportValues/flat/parts=2000/attrs=5` | B/op | 425.6 Mi | 425.6 Mi | 521.1 Mi | +22.5 % | 0 · 0 % |  |
| `ImportValues/flat/parts=2000/attrs=5` | allocs/op | 4.983 M | 4.983 M | 6.251 M | +25.4 % | 0 · 0 % |  |
| `ImportValues/flat/parts=500/attrs=3` | sec/op | 284 ms | 234 ms | 334 ms | +42.5 % | 25 · 62 % |  |
| `ImportValues/flat/parts=500/attrs=3` | B/op | 72.12 Mi | 72.12 Mi | 87.47 Mi | +21.3 % | 0 · 0 % |  |
| `ImportValues/flat/parts=500/attrs=3` | allocs/op | 836.8 k | 836.8 k | 1.04 M | +24.3 % | 0 · 0 % |  |
| `ImportValues/nested/parts=100/attrs=3` | sec/op | 71.5 ms | 63 ms | 84.1 ms | +33.6 % | 23 · 50 % |  |
| `ImportValues/nested/parts=100/attrs=3` | B/op | 18.5 Mi | 18.5 Mi | 21.51 Mi | +16.3 % | 0 · 0 % |  |
| `ImportValues/nested/parts=100/attrs=3` | allocs/op | 227.8 k | 227.8 k | 274.9 k | +20.7 % | 0 · 0 % |  |
| `ImportValues/nested/parts=2000/attrs=3` | B/op | 367.2 Mi | 367.2 Mi | 445.8 Mi | +21.4 % | 0 · 0 % |  |
| `ImportValues/nested/parts=2000/attrs=3` | allocs/op | 4.324 M | 4.324 M | 5.269 M | +21.9 % | 0 · 0 % |  |
| `ImportValues/nested/parts=2000/attrs=5` | B/op | 505.2 Mi | 504.9 Mi | 616.4 Mi | +22.1 % | 0 · 0 % |  |
| `ImportValues/nested/parts=2000/attrs=5` | allocs/op | 5.975 M | 5.975 M | 7.285 M | +21.9 % | 0 · 0 % |  |
| `ImportValues/nested/parts=500/attrs=3` | B/op | 89.01 Mi | 89.01 Mi | 105 Mi | +18.0 % | 0 · 0 % |  |
| `ImportValues/nested/parts=500/attrs=3` | allocs/op | 1.09 M | 1.09 M | 1.326 M | +21.7 % | 0 · 0 % |  |
| `IndexAddExpand/vehicle` | B/op | 17.01 Mi | 17.02 Mi | 19.22 Mi | +12.9 % | 0 · 0 % |  |
| `IndexAddExpand/vehicle` | allocs/op | 125.9 k | 125.9 k | 141.1 k | +12.1 % | 0 · 0 % |  |
| `Instantiate` | B/op | 325.1 Mi | 325.1 Mi | 362.7 Mi | +11.6 % | 0 · 0 % | 374.6 Mi (+15.2 %) |
| `Instantiate` | allocs/op | 2.468 M | 2.468 M | 3.018 M | +22.3 % | 0 · 0 % | 3.057 M (+23.9 %) |
| `LookupQualified` | sec/op | 1.9 ms | 1.96 ms | 6.82 ms | +248.1 % | 28 · 145 % |  |
| `LowerActionGraph` | B/op | 7.508 Ki | 7.508 Ki | 8.93 Ki | +18.9 % | 0 · 0 % |  |
| `LowerActionGraph` | allocs/op | 61 | 61 | 73 | +19.7 % | 0 · 0 % |  |
| `LowerChain/chain10` | B/op | 25.06 Ki | 25.06 Ki | 29.77 Ki | +18.8 % | 0 · 0 % | 29.77 Ki (+18.8 %) |
| `LowerChain/chain10` | allocs/op | 206 | 206 | 245 | +18.9 % | 0 · 0 % | 245 (+18.9 %) |
| `LowerChain/chain100` | B/op | 233.8 Ki | 233.8 Ki | 268.5 Ki | +14.9 % | 0 · 0 % | 268.5 Ki (+14.9 %) |
| `LowerChain/chain100` | allocs/op | 1 515 | 1 515 | 1 824 | +20.4 % | 0 · 0 % | 1 824 (+20.4 %) |
| `LowerChain/chain1000` | B/op | 2.678 Mi | 2.678 Mi | 3.011 Mi | +12.4 % | 0 · 0 % | 3.01 Mi (+12.4 %) |
| `LowerChain/chain1000` | allocs/op | 14.21 k | 14.21 k | 17.22 k | +21.2 % | 0 · 0 % | 17.22 k (+21.2 %) |
| `LowerStateGraph` | B/op | 22.79 Ki | 22.79 Ki | 24.68 Ki | +8.3 % | 0 · 0 % |  |
| `OSLCQuery/basic/select-name` | sec/op | 624 µs | 733 µs | 18.1 ms | +2373.2 % | 152 · 58 % | 530 µs (-4.3 %) |
| `OSLCQuery/basic/select-name` | B/op | 291.7 Ki | 291.7 Ki | 1.139 Mi | +300.0 % | 0 · 0 % | 254.6 Ki (-12.7 %) |
| `OSLCQuery/basic/select-name` | allocs/op | 2 853 | 2 853 | 2 587 | -9.3 % | 0 · 0 % | 2 589 (-9.3 %) |
| `OSLCQuery/basic/where-default` | sec/op | 1.11 ms | 1.06 ms | 19 ms | +1693.9 % | 92 · 17 % | 1.12 ms (+15.0 %) |
| `OSLCQuery/basic/where-default` | B/op | 708 Ki | 708 Ki | 1.609 Mi | +132.6 % | 0 · 0 % | 735 Ki (+3.8 %) |
| `OSLCQuery/basic/where-type` | sec/op | 630 µs | 650 µs | 18.1 ms | +2681.1 % | 79 · 11 % | 517 µs (-5.4 %) |
| `OSLCQuery/basic/where-type` | B/op | 293.6 Ki | 293.6 Ki | 1.139 Mi | +297.4 % | 0 · 0 % | 254.5 Ki (-13.3 %) |
| `OSLCQuery/basic/where-type` | allocs/op | 2 766 | 2 766 | 2 437 | -11.9 % | 0 · 0 % | 2 439 (-11.8 %) |
| `OSLCQuery/pipeline/select-name` | B/op | 51.45 Mi | 51.42 Mi | 55.42 Mi | +7.8 % | 0 · 0 % | 54.76 Mi (+6.5 %) |
| `OSLCQuery/pipeline/select-name` | allocs/op | 630.5 k | 630.5 k | 682.3 k | +8.2 % | 0 · 0 % | 689.5 k (+9.4 %) |
| `OSLCQuery/pipeline/where-default` | B/op | 61.37 Mi | 61.39 Mi | 81.99 Mi | +33.6 % | 0 · 0 % | 82.02 Mi (+33.6 %) |
| `OSLCQuery/pipeline/where-default` | allocs/op | 550.4 k | 550.5 k | 797.3 k | +44.8 % | 0 · 0 % | 836.2 k (+52.0 %) |
| `OSLCQuery/pipeline/where-type` | B/op | 20.99 Mi | 21 Mi | 23.51 Mi | +12.0 % | 0 · 0 % | 22.86 Mi (+8.9 %) |
| `OSLCQuery/pipeline/where-type` | allocs/op | 216.3 k | 216.4 k | 238.4 k | +10.2 % | 0 · 0 % | 245.7 k (+13.6 %) |
| `REPLLoadFile` | sec/op | 3.2 s | 2.88 s | 5.24 s | +82.0 % | 12 · 57 % | 3.9 s (+54.1 %) |
| `REPLLoadFile` | B/op | 626.4 Mi | 626.6 Mi | 819.2 Mi | +30.7 % | 0 · 0 % | 770.3 Mi (+23.0 %) |
| `REPLLoadFile` | allocs/op | 6.441 M | 6.441 M | 8.163 M | +26.7 % | 0 · 0 % | 8.261 M (+28.2 %) |
| `REPLSubmitSnippet` | B/op | 611.8 Mi | 612 Mi | 849.8 Mi | +38.9 % | 0 · 0 % | 785.2 Mi (+28.3 %) |
| `REPLSubmitSnippet` | allocs/op | 6.451 M | 6.451 M | 8.873 M | +37.5 % | 0 · 0 % | 8.79 M (+36.3 %) |
| `SameConstraintManyInstances` | sec/op | 8.72 µs | 9.41 µs | 11 µs | +17.0 % | 16 · 50 % |  |
| `StandingWritesReading/writes=160` | B/op | 7 B | 7.5 B | 7 B | -6.7 % | 187 · 43 % |  |
| `WorkspaceEdit/synthetic/reindex+diagnostics` | sec/op | 3.24 s | 3.29 s | 5.27 s | +60.0 % | 38 · 46 % | 4.33 s (+48.8 %) |
| `WorkspaceEdit/synthetic/reindex+diagnostics` | B/op | 571.1 Mi | 571.1 Mi | 754.4 Mi | +32.1 % | 0 · 0 % | 710.6 Mi (+24.5 %) |
| `WorkspaceEdit/synthetic/reindex+diagnostics` | allocs/op | 6.287 M | 6.287 M | 8.058 M | +28.2 % | 0 · 0 % | 8.151 M (+29.7 %) |
| `WorkspaceEdit/vehicle` | B/op | 16.37 Mi | 16.38 Mi | 21.36 Mi | +30.4 % | 0 · 0 % | 19.12 Mi (+16.8 %) |
| `WorkspaceEdit/vehicle` | allocs/op | 162.3 k | 162.3 k | 205.8 k | +26.8 % | 0 · 0 % | 190.2 k (+17.2 %) |
| `WorkspaceEdit/vehicle/reindex+diagnostics` | sec/op | 442 ms | 406 ms | 527 ms | +29.8 % | 13 · 117 % | 401 ms (+16.6 %) |
| `WorkspaceEdit/vehicle/reindex+diagnostics` | B/op | 126.3 Mi | 126.3 Mi | 170.9 Mi | +35.3 % | 0 · 0 % | 135.3 Mi (+7.1 %) |
| `WorkspaceEdit/vehicle/reindex+diagnostics` | allocs/op | 651.4 k | 651.4 k | 854 k | +31.1 % | 0 · 0 % | 675.7 k (+3.7 %) |
| `WorkspaceEditSmallDocBesideLarge` | sec/op | 111 ms | 96.7 ms | 2.39 s | +2372.5 % | 112 · 38 % | 82 ms (+6.2 %) |
| `WorkspaceEditSmallDocBesideLarge` | B/op | 27.89 Mi | 27.89 Mi | 365.2 Mi | +1209.6 % | 0 · 0 % | 28.41 Mi (+1.9 %) |
| `WorkspaceEditSmallDocBesideLarge` | allocs/op | 122.8 k | 122.8 k | 3.655 M | +2876.3 % | 0 · 0 % | 132.8 k (+8.1 %) |

#### `tests/stressmodel`

| Row | Metric | 0.13.0 | 0.13.0 rebuilt | `develop` | 2 → 3 | spread 2 · 3 | with the five fixes (against 2) |
|---|---|---:|---:|---:|---:|---:|---:|
| `ConvertAPIJSON/satellites=128/elements=24167` | B/op | 59.72 Gi | 59.72 Gi | 41.12 Gi | -31.1 % | 0 · 0 % |  |
| `ConvertAPIJSON/satellites=128/elements=24167` | allocs/op | 248.1 M | 248.1 M | 291.5 M | +17.5 % | 0 · 0 % |  |
| `ConvertAPIJSON/satellites=32/elements=6227` | B/op | 15.16 Gi | 15.16 Gi | 10.67 Gi | -29.6 % | 0 · 0 % |  |
| `ConvertAPIJSON/satellites=32/elements=6227` | allocs/op | 63.82 M | 63.82 M | 75.15 M | +17.7 % | 0 · 0 % |  |
| `EditBeside/satellites=128` | B/op | 2.054 Mi | 2.054 Mi | 2.894 Mi | +40.9 % | 0 · 0 % | 2.413 Mi (+17.4 %) |
| `EditBeside/satellites=128` | allocs/op | 12.73 k | 12.73 k | 20.09 k | +57.9 % | 0 · 0 % | 15.45 k (+21.4 %) |
| `EditBeside/satellites=32` | B/op | 647.1 Ki | 647 Ki | 1.473 Mi | +133.1 % | 0 · 0 % | 1015 Ki (+56.8 %) |
| `EditBeside/satellites=32` | allocs/op | 4 796 | 4 796 | 11.67 k | +143.3 % | 0 · 0 % | 7 023 (+46.4 %) |
| `EditBeside/satellites=512` | B/op | 7.829 Mi | 7.828 Mi | 8.724 Mi | +11.5 % | 0 · 0 % |  |
| `EditBeside/satellites=512` | allocs/op | 44.41 k | 44.41 k | 53.74 k | +21.0 % | 0 · 0 % |  |
| `EditImported/satellites=128/files=6` | B/op | 544.8 Mi | 544.3 Mi | 657.7 Mi | +20.8 % | 0 · 0 % | 591.9 Mi (+8.7 %) |
| `EditImported/satellites=128/files=6` | allocs/op | 9.391 M | 9.391 M | 10.46 M | +11.4 % | 0 · 0 % | 10.3 M (+9.7 %) |
| `EditImported/satellites=32/files=6` | B/op | 162.6 Mi | 162.6 Mi | 189.4 Mi | +16.5 % | 0 · 0 % | 176.9 Mi (+8.8 %) |
| `EditImported/satellites=32/files=6` | allocs/op | 2.643 M | 2.643 M | 2.942 M | +11.3 % | 0 · 0 % | 2.893 M (+9.5 %) |
| `EditImported/satellites=512/files=6` | B/op | 2.096 Gi | 2.095 Gi | 2.569 Gi | +22.6 % | 0 · 0 % |  |
| `EditImported/satellites=512/files=6` | allocs/op | 36.38 M | 36.38 M | 40.55 M | +11.5 % | 0 · 0 % |  |
| `FleetInstantiate/satellites=128/elements=1715` | B/op | 30.18 Mi | 30.18 Mi | 24.92 Mi | -17.4 % | 50 · 50 % | 28.83 Mi (-4.5 %) |
| `FleetInstantiate/satellites=128/elements=1715` | allocs/op | 34.64 k | 34.64 k | 58.12 k | +67.8 % | 0 · 0 % | 42.02 k (+21.3 %) |
| `FleetInstantiate/satellites=32/elements=1179` | B/op | 7.279 Mi | 7.266 Mi | 6.093 Mi | -16.1 % | 37 · 32 % | 5.897 Mi (-12.8 %) |
| `FleetInstantiate/satellites=32/elements=1179` | allocs/op | 9 470 | 9 469 | 15.86 k | +67.5 % | 0 · 0 % | 11.4 k (+20.4 %) |
| `FleetInstantiate/satellites=512/elements=3947` | B/op | 125.8 Mi | 127.5 Mi | 91.54 Mi | -28.2 % | 58 · 27 % |  |
| `FleetInstantiate/satellites=512/elements=3947` | allocs/op | 135.5 k | 135.5 k | 229.2 k | +69.1 % | 0 · 0 % |  |
| `FleetSatisfy/satellites=128/assertions=36` | B/op | 970.1 Ki | 970.1 Ki | 1015 Ki | +4.6 % | 0 · 0 % |  |
| `FleetSatisfy/satellites=128/assertions=36` | allocs/op | 14.84 k | 14.84 k | 15.97 k | +7.6 % | 0 · 0 % |  |
| `FleetSatisfy/satellites=32/assertions=24` | B/op | 629.1 Ki | 629.1 Ki | 661.1 Ki | +5.1 % | 0 · 0 % |  |
| `FleetSatisfy/satellites=32/assertions=24` | allocs/op | 9 593 | 9 594 | 10.42 k | +8.6 % | 0 · 0 % |  |
| `FleetSatisfy/satellites=512/assertions=108` | B/op | 2.903 Mi | 2.903 Mi | 3.03 Mi | +4.4 % | 1 · 0 % |  |
| `FleetSatisfy/satellites=512/assertions=108` | allocs/op | 45.55 k | 45.55 k | 48.63 k | +6.7 % | 1 · 0 % |  |
| `HydratePlane/satellites=128/files=6` | sec/op | 444 ms | 366 ms | 628 ms | +71.4 % | 33 · 134 % | 521 ms (+56.0 %) |
| `HydratePlane/satellites=128/files=6` | B/op | 67.93 Mi | 68.14 Mi | 105.4 Mi | +54.7 % | 1 · 0 % | 71.44 Mi (+5.3 %) |
| `HydratePlane/satellites=128/files=6` | allocs/op | 795 k | 795 k | 1.092 M | +37.3 % | 0 · 0 % | 886.3 k (+11.5 %) |
| `HydratePlane/satellites=32/files=6` | sec/op | 236 ms | 136 ms | 233 ms | +71.8 % | 56 · 139 % | 166 ms (+38.8 %) |
| `HydratePlane/satellites=32/files=6` | B/op | 24.49 Mi | 24.46 Mi | 34.33 Mi | +40.4 % | 0 · 0 % | 26.01 Mi (+6.5 %) |
| `HydratePlane/satellites=32/files=6` | allocs/op | 286.4 k | 286.4 k | 373.5 k | +30.4 % | 0 · 0 % | 314.9 k (+9.9 %) |
| `HydratePlane/satellites=512/files=6` | sec/op | 1.66 s | 1.34 s | 2.51 s | +87.9 % | 14 · 37 % |  |
| `HydratePlane/satellites=512/files=6` | B/op | 247.5 Mi | 247.7 Mi | 401.4 Mi | +62.0 % | 1 · 1 % |  |
| `HydratePlane/satellites=512/files=6` | allocs/op | 2.828 M | 2.828 M | 3.962 M | +40.1 % | 0 · 0 % |  |
| `Load/satellites=128/elements=24167` | B/op | 638.4 Mi | 638.9 Mi | 798.2 Mi | +24.9 % | 0 · 0 % | 723.5 Mi (+13.2 %) |
| `Load/satellites=128/elements=24167` | allocs/op | 9.452 M | 9.452 M | 11.1 M | +17.4 % | 0 · 0 % | 10.85 M (+14.8 %) |
| `Load/satellites=32/elements=6227` | B/op | 172.3 Mi | 172.3 Mi | 210.7 Mi | +22.3 % | 0 · 0 % | 194.6 Mi (+13.0 %) |
| `Load/satellites=32/elements=6227` | allocs/op | 2.448 M | 2.448 M | 2.871 M | +17.3 % | 0 · 0 % | 2.809 M (+14.7 %) |
| `Load/satellites=512/elements=95927` | B/op | 2.443 Gi | 2.445 Gi | 3.067 Gi | +25.5 % | 0 · 0 % |  |
| `Load/satellites=512/elements=95927` | allocs/op | 37.47 M | 37.47 M | 44 M | +17.4 % | 0 · 0 % |  |
| `LoadFiles/satellites=128/files=6` | B/op | 662.8 Mi | 662.8 Mi | 771.8 Mi | +16.4 % | 0 · 0 % |  |
| `LoadFiles/satellites=128/files=6` | allocs/op | 9.451 M | 9.451 M | 10.38 M | +9.8 % | 0 · 0 % |  |
| `LoadFiles/satellites=32/files=6` | B/op | 198.1 Mi | 198 Mi | 222.7 Mi | +12.4 % | 0 · 0 % |  |
| `LoadFiles/satellites=32/files=6` | allocs/op | 2.603 M | 2.603 M | 2.851 M | +9.5 % | 0 · 0 % |  |
| `LoadFiles/satellites=512/files=6` | B/op | 2.517 Gi | 2.517 Gi | 2.979 Gi | +18.3 % | 0 · 0 % |  |
| `LoadFiles/satellites=512/files=6` | allocs/op | 36.84 M | 36.84 M | 40.48 M | +9.9 % | 0 · 0 % |  |
| `OpenSplit/satellites=128/files=6/cold` | B/op | 717.5 Mi | 717.5 Mi | 861.7 Mi | +20.1 % | 1 · 0 % | 785.7 Mi (+9.4 %) |
| `OpenSplit/satellites=128/files=6/cold` | allocs/op | 10.63 M | 10.64 M | 11.98 M | +12.7 % | 0 · 0 % | 11.81 M (+11.0 %) |
| `OpenSplit/satellites=128/files=6/warm` | B/op | 235.4 Mi | 235.5 Mi | 263 Mi | +11.7 % | 0 · 0 % | 267 Mi (+13.4 %) |
| `OpenSplit/satellites=128/files=6/warm` | allocs/op | 1.879 M | 1.879 M | 2.037 M | +8.4 % | 0 · 0 % | 2.082 M (+10.8 %) |
| `OpenSplit/satellites=32/files=6/cold` | B/op | 222.6 Mi | 222.4 Mi | 252.6 Mi | +13.6 % | 4 · 1 % | 239.7 Mi (+7.8 %) |
| `OpenSplit/satellites=32/files=6/cold` | allocs/op | 2.976 M | 2.974 M | 3.316 M | +11.5 % | 3 · 1 % | 3.278 M (+10.2 %) |
| `OpenSplit/satellites=32/files=6/warm` | B/op | 88.87 Mi | 88.8 Mi | 97.97 Mi | +10.3 % | 0 · 0 % | 98.14 Mi (+10.4 %) |
| `OpenSplit/satellites=32/files=6/warm` | allocs/op | 688.6 k | 688.6 k | 750.2 k | +8.9 % | 0 · 0 % | 754.9 k (+9.6 %) |
| `OpenSplit/satellites=512/files=6/cold` | B/op | 2.686 Gi | 2.686 Gi | 3.286 Gi | +22.3 % | 0 · 0 % |  |
| `OpenSplit/satellites=512/files=6/cold` | allocs/op | 41.28 M | 41.28 M | 46.65 M | +13.0 % | 0 · 0 % |  |
| `OpenSplit/satellites=512/files=6/warm` | B/op | 978.2 Mi | 977.6 Mi | 1.039 Gi | +8.8 % | 0 · 0 % |  |
| `OpenSplit/satellites=512/files=6/warm` | allocs/op | 6.638 M | 6.638 M | 7.182 M | +8.2 % | 0 · 0 % |  |
| `Satisfy/satellites=128/assertions=384` | B/op | 9.324 Mi | 9.324 Mi | 10.27 Mi | +10.2 % | 0 · 1 % | 10.23 Mi (+9.7 %) |
| `Satisfy/satellites=128/assertions=384` | allocs/op | 142.3 k | 142.3 k | 163.7 k | +15.1 % | 0 · 1 % | 163.1 k (+14.7 %) |
| `Satisfy/satellites=32/assertions=96` | B/op | 2.332 Mi | 2.332 Mi | 2.503 Mi | +7.3 % | 0 · 0 % | 2.499 Mi (+7.2 %) |
| `Satisfy/satellites=32/assertions=96` | allocs/op | 35.76 k | 35.76 k | 40.21 k | +12.4 % | 0 · 0 % | 40.17 k (+12.3 %) |
| `Satisfy/satellites=512/assertions=1536` | B/op | 37.29 Mi | 37.29 Mi | 49.2 Mi | +31.9 % | 0 · 13 % |  |
| `Satisfy/satellites=512/assertions=1536` | allocs/op | 568.4 k | 568.4 k | 766.3 k | +34.8 % | 0 · 13 % |  |
| `ValidateSplit/satellites=128/files=6/jobs=1` | B/op | 793 Mi | 793.3 Mi | 939.3 Mi | +18.4 % | 0 · 0 % |  |
| `ValidateSplit/satellites=128/files=6/jobs=1` | allocs/op | 11.15 M | 11.15 M | 12.51 M | +12.3 % | 0 · 0 % |  |
| `ValidateSplit/satellites=128/files=6/jobs=8` | B/op | 796.4 Mi | 794.9 Mi | 939.3 Mi | +18.2 % | 1 · 0 % |  |
| `ValidateSplit/satellites=128/files=6/jobs=8` | allocs/op | 11.17 M | 11.16 M | 12.51 M | +12.2 % | 0 · 0 % |  |
| `ValidateSplit/satellites=32/files=6/jobs=1` | B/op | 239.2 Mi | 239 Mi | 272.4 Mi | +14.0 % | 0 · 0 % |  |
| `ValidateSplit/satellites=32/files=6/jobs=1` | allocs/op | 3.087 M | 3.087 M | 3.451 M | +11.8 % | 0 · 0 % |  |
| `ValidateSplit/satellites=32/files=6/jobs=8` | B/op | 242.3 Mi | 242.2 Mi | 272.7 Mi | +12.6 % | 3 · 3 % |  |
| `ValidateSplit/satellites=32/files=6/jobs=8` | allocs/op | 3.109 M | 3.109 M | 3.452 M | +11.1 % | 4 · 4 % |  |
| `ValidateSplit/satellites=512/files=6/jobs=1` | B/op | 2.988 Gi | 2.988 Gi | 3.589 Gi | +20.1 % | 0 · 0 % |  |
| `ValidateSplit/satellites=512/files=6/jobs=1` | allocs/op | 43.38 M | 43.38 M | 48.75 M | +12.4 % | 0 · 0 % |  |
| `ValidateSplit/satellites=512/files=6/jobs=8` | B/op | 2.99 Gi | 2.989 Gi | 3.589 Gi | +20.1 % | 0 · 0 % |  |
| `ValidateSplit/satellites=512/files=6/jobs=8` | allocs/op | 43.39 M | 43.39 M | 48.75 M | +12.4 % | 0 · 0 % |  |
