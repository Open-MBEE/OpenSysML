# Performance: release 0.13.0 against release 0.12.1

The release-gate measurement of 0.13.0 against 0.12.1, taken after the
release: `v0.13.0` (`df402e904b2d227aef4718b908adcf3630241706`,
2026-11-25) against `v0.12.1`
(`b2f0e9b802a334369da94312c35cefbd8726d3bf`, 2026-11-05, which is also
the merge base of the two tags). 0.13.0 was cut without this record, so
nothing here gated the release and nothing was fixed before it; the
record states what the release ships. It follows the method of the
[0.12.0 against 0.11.0](performance-release-0.12.0-vs-0.11.0.md) record:
every benchmark on both revisions, `benchstat` over six interleaved
rounds, a quiet re-run of the rows the loaded machine leaves in doubt,
whole-binary timings on generated and real models, the process floor
and resident memory, and the `tests/stressmodel` constellation. See
[performance](../internals/performance.md) for what the figures mean.

`develop` carried 565 first-parent commits from `v0.12.1` to the release
branch point `b8f14f1c4ac81bf3b1991fc459501dc8d02b787b`; `v0.13.0` adds
the release merge (#2641) and two hotfixes (#2653, #2654) whose diff
against `b8f14f1c4` is `.circleci/config.yml` and
`editors/syson/frontend/vite.config.ts`, no Go. Bisects therefore run
over the first-parent line `v0.12.1..b8f14f1c4`.

## Three columns

`v0.12.1` builds with `go1.27.3` and `v0.13.0` with `go1.27.4`
(`go.mod` `toolchain`), so three binaries are measured:

1. **0.12.1 as released** — the `v0.12.1` source built with `go1.27.3`.
2. **0.12.1 rebuilt** — the same source built with `go1.27.4`.
3. **0.13.0** — the `v0.13.0` source built with `go1.27.4`.

A source regression or improvement is column 2 against column 3. What a
user upgrading feels is column 1 against 3. Column 1 against 2 is the
toolchain alone, and here it is nothing: `go1.27.4` is a patch release,
and no row's bytes or allocations per operation differ between columns
1 and 2 by more than the row's own run-to-run spread. The largest
differences, 1.6–7.3 %, are on rows that are not deterministic to begin
with (`ExecuteAction`, `BatchConstraints`, `CompiledCalc/Fib(25)`,
`FleetInstantiate`, at spreads of 4–38 %); the next are 1.2 % and under
on rows with a spread of 1–7 % (`StateLoop/count50`,
`ActionChain/chain10`, `GRPCEvaluate`, `InstantiateWarmModel`), and
every other row agrees to within 0.5 %. The only
timing rows whose six samples do not overlap between columns 1 and 2
are the three 2 ns `StartFailures/plain=*` rows. Every percentage below
is column 2 → 3 unless it says otherwise.

## Method

Three detached worktrees, one per configuration, built with
`make build`, with the pilot and training corpora copied in so the
corpus-backed rows run on every side. Every package that declares a
benchmark is run with `-run '^$' -bench . -benchmem -count 1`, six
rounds, the three configurations interleaved within each round; each
round appends to its own file, which records the configuration, the
toolchain, `GOMAXPROCS`, the UTC time and `/proc/loadavg`, and
`benchstat` compares the six files per configuration.
`tests/stressmodel` runs the same way with
`ConvertAPIJSON/satellites=512` skipped, as the previous records did.
The machine is an 8-vCPU `Intel(R) Xeon(R) Processor` (31 GiB, Linux
amd64), `GOMAXPROCS=8`; sec/op is comparable only between the columns
of this record, never with the earlier records. The six rounds ran on
2026-12-08 between 17:51 and 22:22 UTC at a load average of 1.0–6.7.

A row's bytes and allocations per operation are exact for a binary
(`± 0 %` over six rounds unless a table says otherwise) and decide a
movement on their own. A sec/op movement is reported only when the six
samples of one column do not overlap the six of the other, or when the
quiet re-run confirms it; anything else is called undecided. This
machine does not give tight timings even when idle (see
[Re-runs](#re-runs)), so most timing rows are undecided and the record
says so rather than quoting a median as a result.

### Scope: rows only 0.13.0 has

0.12.1 has 128 benchmark rows in the main packages and 0.13.0 has 180
(768 and 1 080 result lines over six rounds); `tests/stressmodel` has
38 on both. The 52 rows 0.12.1 lacks are new benchmarks, not
regressions, and carry no comparison: `AppendUnique/*`,
`HTMLNestedSections/*`, `HideImportCollisions/*`,
`ImportCollisionScale/*`, `ToActionGraphStarOfSuccessions/*`,
`UnionSourceReadAll/*`, `ContentChanges/*`, `DiscoveryAround/*`,
`ParseSourcesRecorded/*`, `RepeatedModelExport/*`, `ByteOffset`,
`OffsetPosition`, `Encode`, `FromProtocol`, `ModelKey`,
`PrivateImportVisibility`, `Reachable`, `SignatureHelpLarge`,
`WhereNameMatches`, `AnalyzeManyDiagnostics/*`, `FormattingEdits/*`,
`OSLCQuery/*`, `StandingWritesReading/*`, and the two `CompiledCalc`
C-target rows that fail on 0.12.1 and run on 0.13.0 (below).

### Rows that fail on the baseline

Recorded before measuring, so none is read as a regression:

| Row | 0.12.1 (both builds) | 0.13.0 |
|---|---|---|
| `tests/codegen` `CompiledCalc/Fib(25)/c`, `Collatz(27)/c` | fail: the C target does not take the interpreter's unbounded Integers | run (new rows) |
| `tests/codegen` `CompiledCalc/SumTo(1000000)/interpreted`, `/c`, `/go` | fail: the evaluation step limit (10 000 000) is exceeded; `/c` is not compilable | fail: the step limit, on all three |
| `tests/perf` `Analyze/vehicle` | fails: unresolved reference `vehicle_b` | fails the same way |
| `tests/stressmodel` `AnalyzeSplitPerDocument/*` (6 rows) | fail: the Real-literal rounding diagnostics | fail the same way |
| `tests/stressmodel` `PlaneResidency/*` (4 rows) | fail: `workspace: the interface record was written among other documents: plane000.sysml` | fail the same way |

Those packages exit non-zero on every configuration; every other row of
theirs is measured.

## Summary

One regression matters to a user: **`-convert api-json` costs about
twice as much in 0.13.0 as in 0.12.1**, in time and in memory, and the
writer alone allocates 2.4–8 times the bytes on the benchmark models.
It is stated with its measured cause in
[The `api-json` regression](#the-api-json-regression). No fix was opened
under this record.

Everything else is small in either direction. Validation takes 9 MiB
more resident memory at the process floor and 26–39 MiB more on the
largest models, with the same reports byte for byte. Lowering an action
or state graph allocates about twice as much per call, loading the
bundled library 14–18 % more bytes. State machines, the cached parse
paths, unresolved-reference analysis and the fleet instantiation
allocate much less.

### Source regressions (column 2 → 3)

"Bisected" means a first-parent bisect over `v0.12.1..b8f14f1c4` on the
named metric, whose two endpoints reproduce the six-round medians; see
[Attribution](#attribution) for what a bisect does and does not show.

| Row | Metric | 0.12.1 rebuilt | 0.13.0 | 2 → 3 | Cause |
|---|---|---|---|---|---|
| export `WriteAPIJSON/*` (6 rows) | B/op | 21.9–391.7 Mi | 175.2 Mi–1.391 Gi | +137…+699 % | #1915 (bisected), see below |
| stress `ConvertAPIJSON/satellites=128/elements=24167` | sec/op · B/op · allocs | 60.8 s · 32.68 Gi · 161.6 M | 117 s · 59.72 Gi · 248.1 M | +92 % · +83 % · +54 % | the same path, timed end to end |
| whole binary, `-convert api-json` of 12 086 generated elements | wall · peak RSS | 31.9 s · 4 957 MiB | 59.7 s · 8 291 MiB | +87 % · +67 % | the same path |
| perf `LowerActionGraph` · `LowerStateGraph` · `LowerChain/*` | B/op | 3.66 Ki · 12.44 Ki · 12.4 Ki–1.57 Mi | 7.51 Ki · 22.77 Ki · 25.1 Ki–2.68 Mi | +105 % · +83 % · +71…+107 % | #2249 (bisected on `LowerActionGraph` and `LowerStateGraph` allocs/op): lowered payloads are evaluated by expression id |
| runtime `BehaviorOrdersLibraryModel` | allocs/op | 2 431 | 2 940 | +20.9 % (B/op +24.4 %) | #2282 (bisected): a type inherits what its supertypes pass on |
| libs `DecodeSnapshot` · `IndexLibrary` · `SetDigest` · `ExpandModelImports` | B/op | 39.28 · 14.09 · 1.753 · 4.376 Mi | 46.06 · 16.57 · 1.998 · 5.127 Mi | +14…+18 % | the bundled library grew (the snapshot is 4.11 MB in 0.12.1 and 4.79 MB in 0.13.0): #1928 (bisected on `IndexLibrary` and `SetDigest`), the NPR 7123.1D library; #2297 (bisected on `DecodeSnapshot` and `ExpandModelImports`) |
| repl `LoadModel/elements=0` | B/op · allocs | 238.5 Ki · 2 039 | 269.2 Ki · 2 160 | +12.9 % · +5.9 % | #2042 (bisected) |
| repl `LoadModel/elements=1000` (and /250, /4000) | B/op | 57.64 Mi | 59.52 Mi | +3.3 % | #1912 (bisected): an imported name collision is hidden, not reported |
| perf `GRPCVerifyConstraint` | B/op | 769.9 Ki | 873.4 Ki | +13.4 % | #1979 (bisected): every path to an instance is listed |
| perf `ExecuteActionFreshContext` · `GRPCEvaluate` | allocs/op | 426 · 129 | 459 · 137 | +7.7 % · +6.2 % | #2212 (bisected on both): literals, references and operators evaluate from lowered expressions |
| perf `WorkspaceEdit/vehicle` · `WorkspaceEditSmallDocBesideLarge` | B/op · allocs/op | 14.59 Mi · 114.7 k | 16.43 Mi · 122.8 k | +12.6 % · +7.0 % | #2297 (bisected on both) |
| perf `ImportValues/flat/*` | B/op | 13.04–404.1 Mi | 13.92–425.6 Mi | +5.0…+6.8 % | #2282 (bisected) |
| perf `BatchSatisfy` | B/op | 474.7 Mi | 504.5 Mi | +6.3 % | #1912 (bisected) |
| perf `FQNOf` | allocs/op | 41 000 | 44 000 | +7.3 % | #2143 (bisected) |
| export `DecodePre1855Turtle/n=50` | allocs/op | 165.3 k | 206.3 k | +24.8 % (B/op −12.8 %) | #1930 (bisected) for the allocations, an owned Multiplicity per usage; #2353 (bisected) for the bytes |
| stress `OpenSplit/*/warm` | B/op | 81.8–918.4 Mi | 88.9–978.1 Mi | +6.5…+8.6 % | #2258 (bisected on `satellites=32`) |
| stress `EditBeside/*` | allocs/op | 4.6–41.8 k | 4.8–44.4 k | +3.5…+6.3 % | #2297 and #2289 (two bisects on `satellites=128`, one step each) |
| whole binary, process floor `-e 1` | peak RSS | 75 MiB | 84 MiB | +9 MiB | not attributed; see [Whole binary](#whole-binary) |
| whole binary, `-validate` of 12 086 generated elements · Apollo 11 | peak RSS | 159 · 172 MiB | 198 · 198 MiB | +39 · +26 MiB | the floor, plus a heap that is 7–10 MiB larger, plus collector pacing; see [Whole binary](#whole-binary) |

### Source improvements (column 2 → 3)

| Row | Metric | 0.12.1 rebuilt | 0.13.0 | 2 → 3 | Cause |
|---|---|---|---|---|---|
| repl `RunStateMachine/*` | sec/op · B/op · allocs | 14.0–14.5 µs · 16.79 Ki · 234 | 6.8–7.9 µs · 6.80 Ki · 128 | −46…−51 % · −59.5 % · −45.3 % | #2527 (bisected): a state machine is lowered once per runtime model |
| stress `FleetInstantiate/*` | allocs/op | 15.7–234.9 k | 9.5–135.5 k | −40…−42 % | #2527 (bisected on `satellites=32`) |
| perf `GRPCParseFileCached` | B/op · allocs | 218.2 Ki · 24 | 5.84 Ki · 14 | −97.3 % · −41.7 % | #2488 (bisected) |
| perf `ConnectParseFileHTTPCached` | sec/op · B/op · allocs | 1.06 ms · 492.9 Ki · 1 149 | 594 µs · 151.2 Ki · 303 | −44 % · −69 % · −74 % | not attributed |
| model `AnalyseUnresolved` | B/op · allocs | 13.89 Mi · 152.2 k | 5.80 Mi · 23.4 k | −58 % · −85 % | not attributed |
| perf `WorkspaceEdit/vehicle/reindex+diagnostics` | B/op · allocs | 176.4 Mi · 921.1 k | 126.3 Mi · 651.4 k | −28 % · −29 % | #2160 (bisected) |
| perf `GRPCParseFileUncached` | B/op · allocs | 217.7 Mi · 1.031 M | 169.4 Mi · 751.1 k | −22 % · −27 % | not attributed |
| lsp `WorkspaceUpdate` · `RenameWarm` | allocs/op | 710.6 k · 3 700 | 520.5 k · 2 739 | −26.7 % · −26.0 % | #2297 (bisected) · not attributed |
| lsp `FormatEdits` | sec/op · B/op | 1.30 ms · 1 008 Ki | 724 µs · 743 Ki | −44 % (quiet re-run) · −26 % | #2237 (bisected): formatting edits in one pass |
| perf `FeaturesOf` | B/op · allocs | 265.7 Mi · 2.163 M | 237.4 Mi · 1.787 M | −10.7 % · −17.4 % | #2195 (bisected) |
| runtime `SetFeatureValueNoDependents` · `DerivedReadWriteRead` | allocs/op | 9 · 69 | 6 · 57 | −33 % · −17 % | #2388 (bisected on `DerivedReadWriteRead`): less is allocated to bracket a feature read |
| runtime `MaterializePlainAttributes` | allocs/op | 621 | 423 | −31.9 % | not attributed |
| libs `ExpandWildcardImports` | allocs/op | 145.7 k | 118.0 k | −19.0 % | #2297 (bisected) |
| stress `Load/*`, `ValidateSplit/*`, `OpenSplit/*/cold` | B/op · allocs | | | −3…−6 % · −8.5…−10 % | #2181 (bisected on `ValidateSplit/satellites=32/files=6/jobs=1`): a base feature's types are memoized |
| perf `ImportValues/nested/*` | allocs/op | 253.4 k–6.459 M | 227.8 k–5.975 M | −7.5…−10.5 % | #2181 (bisected) |
| stress `Satisfy/*` · `FleetSatisfy/*` | allocs/op | | | −9.5…−10.4 % | not attributed |
| perf `ExploreDueOrder` | B/op | 15.28 Mi | 12.78 Mi | −16.3 % | not attributed |

## The `api-json` regression

### What is measured

`tests/export` `WriteAPIJSON` times the writer alone over a graph built
once outside the timed region. Six rounds, medians, column 2 → 3;
`p=0.002`, `n=6` on every sec/op line, and no sample of one column
overlaps the other:

| Row | sec/op | B/op | allocs/op |
|---|---|---|---|
| `ISQAtomicNuclear/standard` | 445 ms → 1.18 s, +164.6 % | 246.8 → 584.3 Mi, +136.8 % | 1.694 → 3.040 M, +79.5 % |
| `ISQAtomicNuclear/compact` | 409 ms → 1.07 s, +161.5 % | 188.8 → 583.6 Mi, +209.1 % | 1.750 → 3.105 M, +77.4 % |
| `SimpleVehicleModel/standard` | 688 ms → 2.22 s, +222.2 % | 391.7 Mi → 1.391 Gi, +263.5 % | 2.082 → 4.777 M, +129.5 % |
| `SimpleVehicleModel/compact` | 558 ms → 2.23 s, +300.8 % | 297.4 Mi → 1.364 Gi, +369.8 % | 2.149 → 4.894 M, +127.8 % |
| `then_after_members/standard` | 43.4 → 245 ms, +463.1 % | 27.87 → 179.9 Mi, +545.4 % | 199.4 → 521.6 k, +161.6 % |
| `then_after_members/compact` | 41.2 → 249 ms, +504.6 % | 21.93 → 175.2 Mi, +699.0 % | 204.2 → 530.3 k, +159.7 % |

The output is larger too, because 0.13.0 writes derived properties
0.12.1 left out: `then_after_members/standard` writes 961 423 bytes on
0.12.1 and 1 897 520 on 0.13.0, `SimpleVehicleModel/standard`
16 455 110 and 26 385 834.

`tests/stressmodel` `ConvertAPIJSON` times the whole conversion, notation
to element array:

| Row | 0.12.1 | 0.12.1 rebuilt | 0.13.0 | 2 → 3 |
|---|---|---|---|---|
| `satellites=32/elements=6227` | 14.7 s · 8.388 Gi · 41.28 M allocs | 15.4 s · 8.386 Gi · 41.28 M | 28.4 s · 15.16 Gi · 63.82 M | +84.8 % · +80.7 % · +54.6 % |
| `satellites=128/elements=24167` | 58.3 s · 32.68 Gi · 161.6 M allocs | 60.8 s · 32.68 Gi · 161.6 M | 117 s · 59.72 Gi · 248.1 M | +92.0 % · +82.8 % · +53.5 % |

The whole binary, `sysml -convert api-json -o <file> <model>` with no
other flag, on the generated models of [Whole binary](#whole-binary)
(`-planes 2` and `-planes 8`), three interleaved runs each, medians of
wall time and peak resident set:

| Model | 0.12.1 | 0.12.1 rebuilt | 0.13.0 | Output |
|---|---|---|---|---|
| 3 254 elements | 7.6 s · 1 436 MiB | 7.6 s · 1 332 MiB | 16.0 s · 2 311 MiB | |
| 12 086 elements | 31.2 s · 4 608 MiB | 31.9 s · 4 957 MiB | 59.7 s · 8 291 MiB | 337 728 688 → 517 700 580 bytes |

The wall-time ranges of 0.12.1 (both builds) and 0.13.0 do not overlap:
7.1–10.6 s against 13.7–16.5 s, and 30.0–39.3 s against 59.7–69.0 s.

`develop` still carries it: at `775c462106` (2026-12-08), one run,
`then_after_members/standard` allocates 190 528 456 B/op against
0.13.0's 188 601 520.

### Cause

A first-parent bisect over `v0.12.1..b8f14f1c4` on the B/op of
`WriteAPIJSON/then_after_members/standard` (one iteration per step; the
metric is exact, and the endpoints, 29 223 448 and 188 603 000, are the
six-round medians) lands on **`940061a5e4`, the merge of #1915**
(`feat(export): complete the inherited-member derived properties from
the semantic inheritance table`, 2026-11-05). The merge before it
allocates 46 214 704 B/op and writes 1 450 095 bytes; #1915 allocates
512 895 560 B/op and writes 9 298 216.

That is the largest step, not the only one. Sampling the same row at
every 25th first-parent commit and bisecting each interval in which it
moved gives the path the row took to the release:

| First-parent commit | Merge | B/op before → after | Output bytes after |
|---|---|---|---|
| 11 | #1911 `736d42e677`, the element form completes `isLibraryElement` from the metamodel evaluator | 29.2 → 40.6 MB | 1 368 853 |
| 45 | **#1915 `940061a5e4`**, the inherited-member derived properties | 46.2 → 512.9 MB | 9 298 216 |
| 226 | #2179 `67a6c4cee4`, memoized structure lists served without copying | 565.5 → 316.8 MB | 9 874 906 |
| 305 | #2318 `6786f39631`, `api-json` streamed, carrying owned structure; `-inherited-members` restores the inherited lists | 318.9 → 166.3 MB | 1 866 300 |
| 360 | #2251 `8a873dae86`, a member's direction relative to the type it is read through | 159.0 → 871.0 MB | 1 866 354 |
| 371 | #2379 `17df9739f8`, general types and feature directions derived once per element | 871.1 → 179.6 MB | 1 866 354 |
| 392 | #2309 `313b12dfe6`, a stated library type completes the inherited family | 177.8 → 253.5 MB | 1 876 435 |
| 512 | #2532 `01442c2483`, an element's general types computed once | 254.6 → 188.6 MB | 1 877 400 |
| 565 | `b8f14f1c4` (the Go of `v0.13.0`) | 188.6 MB | 1 897 520 |

So #1915 introduced the cost; #2179, #2318, #2379 and #2532 gave part of
it back, #2251 and #2309 added to it, and the release keeps 6.5 times
the bytes of 0.12.1 on this row for twice the output. The intervals
25–45 (40.6 → 46.2 MB), 50–225 (514.9 → 565.5 MB) and 325–350
(166.3 → 159.0 MB) hold smaller movements that were not bisected.

Where the bytes go is a profile, not a bisect, and it is given as
corroboration only. An allocation profile of the six `WriteAPIJSON` rows
on `v0.13.0` (one iteration each, including the untimed graph
construction) puts 75.5 % of all allocated bytes under
`metamodel.(*Evaluator).PropertyReadOnlyUncached`. Its two callers are
the writer's `completeDerived` (53.2 % of all bytes), which evaluates
each completed derived property of each element, and
`nameInheritedLibraryMembers` (24.6 %), which evaluates the same
properties while the graph is built to name the library members they
reference. The benchmark rows time the first; `-convert api-json` and
`ConvertAPIJSON` pay both.

### Disposition

No fix was opened under this record, and none is sized here: the
profile says where the bytes are allocated, not how many of them a
change would save, and the four fixes already on the path (#2179,
#2318, #2379, #2532) each needed its own measurement. A fix is its own
piece of work, with the rows above as its acceptance rows.

## Package benchmarks

Column 2 → 3, medians of six. The rows of
[Summary](#summary) are not repeated; the complete list is
[Every moved benchmark metric](#every-moved-benchmark-metric).

| Package · row | Metric | 0.12.1 rebuilt | 0.13.0 | Δ |
|---|---|---|---|---|
| grpc `ParseFileColdInline` · `ParseFileColdShared` | allocs/op | 31.76 k · 31.33 k | 28.98 k · 28.39 k | −8.7 % · −9.4 % |
| grpc `InstantiateWarmModel` | B/op | 120.5 Ki | 136.1 Ki | +12.9 % (spread 5 · 3 %) |
| repl `Instantiate/*` · `RunCalc/*` | allocs/op | 59 · 80 | 53 · 74 | −10.2 % · −7.5 % |
| repl `Diagnostics/attributes=50` | allocs/op | 670 | 712 | +6.3 % (+42 per call at every size) |
| perf `ActionChain/chain1000` | B/op | 6.174 Mi | 6.499 Mi | +5.3 % |
| perf `AnalyzeRequirementGroup/members=8` · `/members=64` | B/op · allocs/op | 304.9 Ki · 15.38 k | 331.3 Ki · 14.42 k | +8.7 % · −6.2 % |
| perf `IndexAddExpand/vehicle` | B/op · allocs | 15.28 Mi · 138.1 k | 17.00 Mi · 125.8 k | +11.3 % · −8.9 % |
| perf `IndexAddExpand/synthetic` · `IndexAddOnly/synthetic` | B/op | 43.45 · 41.17 Mi | 45.68 · 43.34 Mi | +5.1 % · +5.3 % |
| perf `REPLEvalExpr` | allocs/op | 110 | 120 | +9.1 % |
| perf `SameConstraintManyInstances` | B/op · allocs | 1.539 Ki · 38 | 1.695 Ki · 32 | +10.2 % · −15.8 % |
| perf `Instantiate`, pinned at two iterations | B/op · allocs | 210.1 Mi · 1.758 M | 226.6 Mi · 1.743 M | +7.9 % · −0.9 % |
| perf `Analyze/synthetic` | allocs/op | 5.648 M | 5.857 M | +3.7 % |
| perf `REPLLoadFile` · `REPLSubmitSnippet` | allocs/op | 6.260 M · 6.616 M | 6.441 M · 6.451 M | +2.9 % · −2.5 % |
| codegen `CompiledCalc/Hypot(3.0,4.0)/go` · `/c` | sec/op | 53.3 · 13.5 ns | 39.9 · 17.3 ns | −25 % · +29 % (quiet re-run) |

`Instantiate` runs one iteration by default and the single iteration is
cold: the six default rounds read 209.9 Mi and 1.758 M allocations on
0.12.1 rebuilt (spread 45 %) and 325.1 Mi and 2.468 M on 0.13.0, which
is the cold start, not the instantiation. Pinned at `-benchtime 2x` on
the quiet machine it is the row above.

`Analyze/vehicle`, the `CompiledCalc` rows and the two stress families
named in [Method](#rows-that-fail-on-the-baseline) carry no figure.

## The stress constellation

`tests/stressmodel`, column 2 → 3, medians of six. Loading and
validating allocate 3–6 % fewer bytes and 8.5–10 % fewer allocations;
the warm reopen and the hydrate allocate 6–11 % more bytes; conversion
to `api-json` doubles. Of the sec/op, only `ConvertAPIJSON` and
`FleetInstantiate/satellites=128` have samples that do not overlap; the
other times are shown for scale and are undecided.

| Row | 0.12.1 rebuilt | 0.13.0 | 2 → 3 |
|---|---|---|---|
| `Load/satellites=512/elements=95927` | 10.14 s · 2.582 Gi · 41.02 M allocs | 11.17 s · 2.443 Gi · 37.47 M | time undecided (p=0.13) · −5.4 % · −8.7 % |
| `Load/satellites=128/elements=24167` | 2.42 s · 673.8 Mi | 2.57 s · 638.9 Mi | time undecided · −5.2 % |
| `LoadFiles/satellites=512/files=6` | 11.63 s | 12.40 s | undecided (p=0.24) |
| `OpenSplit/satellites=512/files=6/cold` | 4.54 s · 2.872 Gi · 45.55 M allocs | 4.87 s · 2.686 Gi · 41.28 M | time undecided · −6.5 % · −9.4 % |
| `OpenSplit/satellites=512/files=6/warm` | 1.29 s · 918.4 Mi · 5.993 M allocs | 1.21 s · 978.1 Mi · 6.638 M | time undecided · +6.5 % · +10.8 % |
| `ValidateSplit/satellites=512/files=6/jobs=1` · `/jobs=8` | 12.14 s · 4.93 s · 3.174 Gi | 12.77 s · 4.72 s · 2.988 Gi | time undecided · −5.9 % |
| `EditImported/satellites=512/files=6` | 11.57 s | 12.33 s | undecided (p=0.07) |
| `EditBeside/satellites=512` | 17.6 ms · 41.79 k allocs | 17.6 ms · 44.41 k | time undecided · +6.3 % |
| `HydratePlane/satellites=512/files=6` | 923 ms · 232.7 Mi | 1.02 s · 248.3 Mi | time undecided · +6.7 % |
| `FleetInstantiate/satellites=128/elements=1715` | 17.0 ms · 59.47 k allocs | 14.4 ms · 34.64 k | −15.4 % · −41.7 % |
| `FleetInstantiate/satellites=512/elements=3947` | 74.2 ms · 234.9 k allocs | 63.9 ms · 135.5 k | time undecided (−13.8 %, p=0.004, one sample overlaps; not re-run) · −42.3 % |
| `FleetSatisfy/satellites=512/assertions=108` | 7.57 ms · 50.71 k allocs | 7.30 ms · 45.42 k | time undecided · −10.4 % |
| `Satisfy/satellites=512/assertions=1536` | 155.8 ms · 628.7 k allocs | 149.9 ms · 568.3 k | time undecided · −9.6 % |
| `ConvertAPIJSON/satellites=128/elements=24167` | 60.8 s · 161.6 M allocs | 117 s · 248.1 M | +92.0 % · +53.5 % |
| `ConvertAPIJSON/satellites=32/elements=6227` | 15.4 s | 28.4 s | +84.8 % |

## Whole binary

`bin/sysml` from each configuration, nine interleaved runs each, medians
of wall time and peak resident set (`/usr/bin/time`), one process at a
time. The workloads other than the floor are `-validate`. The generated
models come from `tools/cmd/stress-model` with `-satellites 8
-ground-stations 3` and `-planes 2`, `4` and `8`, which declare 3 254,
6 198 and 12 086 elements, the sizes of the previous records; the
generator of both releases writes the same bytes for them. Apollo 11 is `airbus/apollo-11-sysml-v2` at
`6e9c93f`, 28 files, read where it was cloned and not copied into this
repository. All 189 runs exit 0, and the output of every workload is
byte-identical across the three binaries.

| Workload | 0.12.1 | 0.12.1 rebuilt | 0.13.0 |
|---|---|---|---|
| binary size, `sysml` · `sysml-lsp` | 60.2 · 37.0 MB | 60.2 · 36.9 MB | 64.1 · 40.0 MB |
| process floor, `-e 1` | 0.03 s · 75 MiB | 0.03 s · 75 MiB | 0.04 s · 84 MiB |
| `examples/action-executor-demo.sysml` | 0.03 s · 76 MiB | 0.03 s · 76 MiB | 0.04 s · 86 MiB |
| `examples/disposal-robot-demo/robot.sysml` | 0.10 s · 83 MiB | 0.09 s · 83 MiB | 0.11 s · 92 MiB |
| generated, 3 254 elements | 0.10 s · 106 MiB | 0.10 s · 106 MiB | 0.11 s · 123 MiB |
| generated, 6 198 elements | 0.16 s · 128 MiB | 0.16 s · 128 MiB | 0.17 s · 144 MiB |
| generated, 12 086 elements | 0.26 s · 160 MiB | 0.27 s · 159 MiB | 0.30 s · 198 MiB |
| Apollo 11, 28 files | 0.33 s · 172 MiB | 0.34 s · 172 MiB | 0.37 s · 198 MiB |

Every workload takes 0.01–0.03 s longer and 9–39 MiB more. The floor's
9 MiB is in every row: the binary is 3.9 MB larger and the bundled
library snapshot it decodes at start is 0.69 MB larger. The floor is
not attributed to a merge. A first-parent bisect of its peak (median of
five runs per step, threshold 80 MiB) stopped at `e1e28290ac`, the
merge of #1928 (the NPR 7123.1D library), which reads 83.4 MiB against
78.3 MiB at the merge before it; but later commits on the same line
read below the threshold again (79.6 and 79.9 MiB), so the floor does
not rise in one step and the bisect's answer is not taken as the
cause.

The default-GC peak of the larger models varies between runs (the
0.13.0 runs of the 12 086-element model range 176–305 MiB, the 0.12.1
runs 157–273 as released and 157–176 rebuilt), because the peak depends on where the collector's cycles
fall. Bounding the collector separates what the process holds from how
it is paced. On the quiet machine, five interleaved runs each, medians:

| Setting | Workload | 0.12.1 rebuilt | 0.13.0 |
|---|---|---|---|
| `GOGC=25` | floor | 0.03 s · 75.8 MiB | 0.03 s · 84.6 MiB |
| `GOGC=25` | generated, 12 086 | 0.26 s · 150.2 MiB | 0.29 s · 165.9 MiB |
| `GOGC=25` | Apollo 11 | 0.32 s · 154.5 MiB | 0.36 s · 173.2 MiB |
| `GOMEMLIMIT=120MiB` | floor | 0.02 s · 74.6 MiB | 0.03 s · 83.5 MiB |
| `GOMEMLIMIT=120MiB` | generated, 12 086 | 0.26 s · 143.6 MiB | 0.46 s · 152.7 MiB |
| `GOMEMLIMIT=120MiB` | Apollo 11 | 0.31 s · 142.6 MiB | 0.62 s · 154.6 MiB |

Under `GOGC=25`, which keeps the resident set near the live heap,
0.13.0 holds 15.7 MiB more on the generated model and 18.7 MiB more on
Apollo 11, of which 8.8 MiB is the floor: the model-dependent growth is
7–10 MiB, not the 26–39 MiB of the default-GC peak, the rest of which
is pacing. Under a 120 MiB limit, which is below what either release
needs for these models, 0.13.0 spends 0.46 s where 0.12.1 spends 0.26 s
on the generated model and 0.62 s against 0.31 s on Apollo 11 (the
ranges, 0.43–0.49 against 0.26–0.26 and 0.58–0.67 against 0.31–0.32, do
not overlap): the larger heap leaves the collector less room under the
same limit. A deployment that caps memory near the 0.12.1 footprint
pays that. The model-dependent 7–10 MiB was not bisected.

## Re-runs

The six rounds ran while the machine also bisected, so the rows whose
only movement is in time were re-run once every other job had stopped:
six rounds, columns 2 and 3 interleaved, on 2026-12-09 from 03:17 UTC
at a load average of 1.0–4.1 (the first round started while the load of
the bisects was still decaying). The machine is a shared virtual
machine and its timings are wide even then: spreads of 5–128 % on the
runtime package, 6–106 % on `LoadModel`. What the re-run decides:

| Row | 0.12.1 rebuilt | 0.13.0 | Verdict |
|---|---|---|---|
| repl `RunStateMachine/elements=250` · `/1000` · `/4000` | 13.2 · 13.8 · 13.0 µs | 6.37 · 6.55 · 6.74 µs | −48…−52 %, p=0.002: confirmed |
| lsp `FormatEdits` | 1.30 ms ± 3 % | 724 µs ± 11 % | −44 %, p=0.002: confirmed |
| perf `ConnectParseFileHTTPCached` | 975 µs | 554 µs | −43 %, p=0.002: confirmed |
| perf `GRPCParseFileCached` | 172.6 µs ± 6 % | 153.5 µs ± 6 % | −11 %, p=0.004: confirmed |
| perf `LowerActionGraph` | 3.04 µs ± 48 % | 4.81 µs ± 20 % | +58 %, p=0.004: slower, as its allocations say; the size is loose |
| perf `LowerStateGraph` | 9.19 µs ± 85 % | 15.59 µs ± 30 % | +70 %, p=0.026: slower; the size is loose |
| perf `Instantiate`, two iterations | 607 ms ± 12 % | 737 ms ± 5 % | +21 %, p=0.002: confirmed |
| runtime `BehaviorOrdersLibraryModel` | 363 µs ± 33 % | 499 µs ± 128 % | +37 %, p=0.004, with +21 % allocations: slower; the size is loose |
| libs `IndexLibrary` · `DecodeSnapshot` · `ExpandModelImports` · `SetDigest` | 13.9 · 12.1 · 6.21 · 1.17 ms | 16.4 · 13.4 · 6.71 · 1.28 ms | +18 % · +11 % · +8 % · +10 %, p≤0.015, with +14…+18 % bytes: slower |
| lsp `WorkspaceUpdate` · `ReferencesCold` | 216.5 · 189.0 ms | 260.1 · 201.1 ms | +20 % (p=0.009, spread 38 %) · +6 % (p=0.015): slower by an amount this machine does not fix |
| codegen `CompiledCalc/Hypot(3.0,4.0)/go` · `/c` | 53.3 ns ± 5 % · 13.5 ns ± 7 % | 39.9 ns ± 9 % · 17.3 ns ± 6 % | −25 % · +29 %, p=0.002: confirmed; 4 ns on a compiled call |
| runtime `SetFeatureValueNoDependents` | 414 ns | 357 ns | −14 %, p=0.026, with −33 % allocations: faster |
| runtime `AssignmentLoopStep`, the `Integer*Loop` rows and `RationalDecimalLoop` | 1.77–5.24 ms | 1.96–5.68 ms | +6…+11 %, p=0.041 each, spreads 8–103 %: undecided |
| repl `LoadModel/elements=250` | 30.6 ms ± 12 % | 34.3 ms ± 6 % | +12 %, p=0.015; `/0`, `/1000`, `/4000` at p=0.18–0.70: undecided as a family, with +3.2…+3.5 % bytes |
| perf `ImportValues/flat/*` | 27.0–975 ms | 32.0 ms–1.05 s | +14…+18 % at p=0.041 on two sizes, p>0.05 on two: undecided, with +5.0…+6.8 % bytes |
| perf `Analyze/synthetic`, `REPLLoadFile`, `REPLSubmitSnippet`, `GRPCVerifyConstraint`, `BatchConstraints`, `ExecuteAction`, `ActionChain/*`, `Lex/*`, `FeaturesOf`; repl `Diagnostics/*`; lsp `RenameWarm`, `ReferencesWarm` | | | undecided (p>0.05, or p≥0.04 with spreads above 15 %) |

No timing row that the six loaded rounds showed moving is contradicted
by the re-run; the ones it could not confirm are undecided, not clean.

## Attribution

A bisect here is `git bisect --first-parent` over
`v0.12.1..b8f14f1c4`, built with `go1.27.4`, testing one exact metric
(bytes or allocations per operation) of one row against the midpoint of
its two endpoints. It shows that the row crosses that midpoint at the
named merge. It does not show that the merge is the only contributor: a
row that moved in several steps has others the bisect does not name
(the `api-json` row above has eight). An attribution is given only where
the bisect's endpoints reproduce the six-round medians of columns 2 and
3. Where they do not, the bisect measured something else, usually a
cold first iteration, and the row is "not attributed" in the tables
above. Those are: `Instantiate`, `IndexAddOnly/*`,
`IndexAddExpand/vehicle`, `Analyze/synthetic`, `BatchConstraints`,
`REPLLoadFile`, `REPLEvalExpr`,
`AnalyzeRequirementGroup/members=8`, `AnalyseResolved`,
`AnalyseUnresolved`, `GRPCParseFileUncached`, `ParseFileColdInline`,
`ParseFileColdShared`, `ConnectParseFileHTTPCached`, `RenameWarm`,
`MaterializePlainAttributes`, `SetFeatureValueNoDependents`,
`ExploreDueOrder`, `FleetSatisfy`,
`InstantiateWarmModel`, `OpenSplit/*/cold` and
`CompiledCalc/Hypot/interpreted`. Three more are withheld for a
different reason: two bisects of `Diagnostics/attributes=50` name
different merges (#2277, #2329), so neither is taken; the bisect of
`HydratePlane/satellites=32` B/op lands on a merge that changes only
`tools/` (#2316), on a metric that varies 1 % between runs; and
`SameConstraintManyInstances` (B/op at #2245) moves bytes and
allocations in opposite directions, which one bisect does not explain.

The attributions that stand, by merge:

| Merge | Rows (metric bisected) |
|---|---|
| #1915 `940061a5e4` | `WriteAPIJSON/then_after_members/standard` (B/op) |
| #1912 `4ca2467c07` | `BatchSatisfy` (B/op), `LoadModel/elements=1000` (B/op) |
| #1928 `e1e28290ac` | `IndexLibrary` (allocs/op), `SetDigest` (B/op) |
| #1930 `708c70b77e` | `DecodePre1855Turtle/n=50` (allocs/op) |
| #1979 `16ff78fc12` | `GRPCVerifyConstraint` (B/op) |
| #2042 `2d8bbc7a96` | `LoadModel/elements=0` (B/op) |
| #2076 `89ea214a68` | `StateLoop/count500` (allocs/op, +3.6 %) |
| #2143 `b5dd4d3b4b` | `FQNOf` (allocs/op) |
| #2160 `9bc43a82df` | `WorkspaceEdit/vehicle/reindex+diagnostics` (allocs/op) |
| #2181 `bc95b41c47` | `ImportValues/nested/parts=100/attrs=3`, `ValidateSplit/satellites=32/files=6/jobs=1`, `EditImported/satellites=32/files=6` (allocs/op) |
| #2195 `99be50bfb7` | `FeaturesOf` (allocs/op) |
| #2212 `c02239ce21` | `GRPCEvaluate`, `ExecuteActionFreshContext` (allocs/op) |
| #2237 `173b694ce3` | `FormatEdits` (B/op) |
| #2249 `e46f8f1da5` | `LowerActionGraph`, `LowerStateGraph` (allocs/op), `ActionChain/chain1000` (B/op) |
| #2258 `04f0cb1f28` | `OpenSplit/satellites=32/files=6/warm` (B/op) |
| #2282 `82299467fc` | `BehaviorOrdersLibraryModel` (allocs/op), `ImportValues/flat/parts=100/attrs=3` (B/op) |
| #2289 `01714b8a83` | `EditBeside/satellites=128` (allocs/op), one of two steps |
| #2297 `33b3dde092` | `DecodeSnapshot`, `ExpandWildcardImports`, `WorkspaceUpdate`, `WorkspaceEditSmallDocBesideLarge` (allocs/op), `ExpandModelImports`, `WorkspaceEdit/vehicle` (B/op), `EditBeside/satellites=128` (allocs/op), one of two steps |
| #2311 `19a9be9a31` | `WorkspaceEdit/synthetic` (B/op, +1.4 %) |
| #2353 `06cd1dc514` | `DecodePre1855Turtle/n=50` (B/op) |
| #2388 `6ceafd610f` | `RunCalc/elements=250`, `DerivedReadWriteRead` (allocs/op) |
| #2488 `fd45ea0963` | `GRPCParseFileCached` (B/op) |
| #2527 `17e359dafd` | `RunStateMachine/elements=250`, `FleetInstantiate/satellites=32/elements=1179` (allocs/op) |

## What this record does not measure

- **A gate.** The release was cut first; nothing here was fixed before
  it, and the `api-json` regression ships in 0.13.0.
- **Tight timings.** The host is a shared 8-vCPU virtual machine. Bytes
  and allocations are exact; most sec/op movements under about 20 % are
  undecided here and are said to be.
- **`ConvertAPIJSON/satellites=512`**, skipped as in every earlier
  record.
- **The rows that fail on the baseline**
  ([above](#rows-that-fail-on-the-baseline)).
- **Every contributor to a multi-step row.** A bisect names one merge.
  Only the `api-json` row was walked step by step.
- **The cause of the resident-memory growth.** The floor's 9 MiB and
  the model-dependent 7–10 MiB are measured and not attributed.
- **`develop` after the release**, beyond the one `WriteAPIJSON` probe
  at `775c462106`.
- **A fix.** None was opened.

## Reading the rows

Medians of six rounds unless a section says otherwise. "2 → 3" is
0.12.1 rebuilt against 0.13.0, the same toolchain. "spread 2 · 3" in the
tables below is (max − min) / median over the six samples of each
column; `0 · 0 %` on B/op or allocs/op means the figure is exact, and a
timing row is listed there only when its samples do not overlap. `Ki`,
`Mi`, `Gi` are binary; MB is decimal.

## Every moved benchmark metric

Every row of the six rounds whose bytes or allocations per operation
move by 5 % or more (3 % in `tests/stressmodel`), and every sec/op
movement of 5 % or more whose samples do not overlap, column 2 → 3.
`Instantiate` in `tests/perf` is the cold single iteration discussed
under [Package benchmarks](#package-benchmarks); `Lex/vehicle` B/op is
12–16 bytes of noise.

#### `internal/exec/runtime`

| Row | Metric | 0.12.1 | 0.12.1 rebuilt | 0.13.0 | 2 → 3 | spread 2 · 3 |
|---|---|---:|---:|---:|---:|---:|
| `BehaviorOrdersLibraryModel` | sec/op | 411 µs | 412 µs | 554 µs | +34.4 % | 11 · 18 % |
| `BehaviorOrdersLibraryModel` | B/op | 185.5 Ki | 185.5 Ki | 230.8 Ki | +24.4 % | 0 · 0 % |
| `BehaviorOrdersLibraryModel` | allocs/op | 2.431 k | 2.431 k | 2.94 k | +20.9 % | 0 · 0 % |
| `DerivedReadWriteRead` | allocs/op | 69 | 69 | 57 | -17.4 % | 0 · 0 % |
| `MaterializePlainAttributes` | B/op | 51.2 Ki | 51.2 Ki | 45.58 Ki | -11.0 % | 0 · 0 % |
| `MaterializePlainAttributes` | allocs/op | 621 | 621 | 423 | -31.9 % | 0 · 0 % |
| `RationalDecimalLoop` | sec/op | 4.3 ms | 4.2 ms | 4.71 ms | +12.2 % | 9 · 54 % |
| `SetFeatureValueNoDependents` | sec/op | 469 ns | 459 ns | 388 ns | -15.3 % | 15 · 16 % |
| `SetFeatureValueNoDependents` | B/op | 416 B | 416 B | 328 B | -21.2 % | 0 · 0 % |
| `SetFeatureValueNoDependents` | allocs/op | 9 | 9 | 6 | -33.3 % | 0 · 0 % |

#### `internal/frontend/grpc`

| Row | Metric | 0.12.1 | 0.12.1 rebuilt | 0.13.0 | 2 → 3 | spread 2 · 3 |
|---|---|---:|---:|---:|---:|---:|
| `InstantiateWarmModel` | B/op | 119.7 Ki | 120.5 Ki | 136.1 Ki | +12.9 % | 5 · 3 % |
| `ParseFileColdInline` | allocs/op | 31.77 k | 31.76 k | 28.98 k | -8.7 % | 0 · 1 % |
| `ParseFileColdShared` | allocs/op | 31.33 k | 31.33 k | 28.39 k | -9.4 % | 0 · 0 % |

#### `internal/frontend/lsp`

| Row | Metric | 0.12.1 | 0.12.1 rebuilt | 0.13.0 | 2 → 3 | spread 2 · 3 |
|---|---|---:|---:|---:|---:|---:|
| `FormatEdits` | B/op | 1008 Ki | 1008 Ki | 743.1 Ki | -26.2 % | 0 · 0 % |
| `RenameWarm` | B/op | 936.8 Ki | 939.2 Ki | 873.1 Ki | -7.0 % | 3 · 1 % |
| `RenameWarm` | allocs/op | 3.7 k | 3.7 k | 2.739 k | -26.0 % | 0 · 0 % |
| `WorkspaceUpdate` | allocs/op | 710.6 k | 710.6 k | 520.5 k | -26.7 % | 0 · 0 % |

#### `internal/frontend/repl`

| Row | Metric | 0.12.1 | 0.12.1 rebuilt | 0.13.0 | 2 → 3 | spread 2 · 3 |
|---|---|---:|---:|---:|---:|---:|
| `Diagnostics/attributes=50` | allocs/op | 670 | 670 | 712 | +6.3 % | 0 · 0 % |
| `Instantiate/elements=1000` | allocs/op | 59 | 59 | 53 | -10.2 % | 0 · 0 % |
| `Instantiate/elements=250` | sec/op | 7.93 µs | 8.36 µs | 7.94 µs | -5.1 % | 10 · 4 % |
| `Instantiate/elements=250` | allocs/op | 59 | 59 | 53 | -10.2 % | 0 · 0 % |
| `Instantiate/elements=4000` | allocs/op | 59 | 59 | 53 | -10.2 % | 0 · 0 % |
| `LoadModel/elements=0` | B/op | 238.4 Ki | 238.5 Ki | 269.2 Ki | +12.9 % | 0 · 0 % |
| `LoadModel/elements=0` | allocs/op | 2.039 k | 2.039 k | 2.16 k | +5.9 % | 0 · 0 % |
| `LoadModel/elements=1000` | sec/op | 133 ms | 135 ms | 148 ms | +9.8 % | 8 · 8 % |
| `RunCalc/elements=1000` | allocs/op | 80 | 80 | 74 | -7.5 % | 0 · 0 % |
| `RunCalc/elements=250` | allocs/op | 80 | 80 | 74 | -7.5 % | 0 · 0 % |
| `RunCalc/elements=4000` | allocs/op | 80 | 80 | 74 | -7.5 % | 0 · 0 % |
| `RunStateMachine/elements=1000` | sec/op | 14.8 µs | 14.4 µs | 7.87 µs | -45.5 % | 21 · 41 % |
| `RunStateMachine/elements=1000` | B/op | 16.79 Ki | 16.79 Ki | 6.797 Ki | -59.5 % | 0 · 0 % |
| `RunStateMachine/elements=1000` | allocs/op | 234 | 234 | 128 | -45.3 % | 0 · 0 % |
| `RunStateMachine/elements=250` | sec/op | 14.5 µs | 14 µs | 6.83 µs | -51.2 % | 8 · 10 % |
| `RunStateMachine/elements=250` | B/op | 16.79 Ki | 16.79 Ki | 6.797 Ki | -59.5 % | 0 · 0 % |
| `RunStateMachine/elements=250` | allocs/op | 234 | 234 | 128 | -45.3 % | 0 · 0 % |
| `RunStateMachine/elements=4000` | sec/op | 15 µs | 14.5 µs | 7.69 µs | -46.9 % | 13 · 72 % |
| `RunStateMachine/elements=4000` | B/op | 16.79 Ki | 16.79 Ki | 6.797 Ki | -59.5 % | 0 · 0 % |
| `RunStateMachine/elements=4000` | allocs/op | 234 | 234 | 128 | -45.3 % | 0 · 0 % |

#### `internal/translate/export`

| Row | Metric | 0.12.1 | 0.12.1 rebuilt | 0.13.0 | 2 → 3 | spread 2 · 3 |
|---|---|---:|---:|---:|---:|---:|
| `DecodePre1855Turtle/n=100` | B/op | 63.08 Mi | 63.04 Mi | 52.75 Mi | -16.3 % | 0 · 0 % |
| `DecodePre1855Turtle/n=100` | allocs/op | 326.9 k | 326.9 k | 388.8 k | +19.0 % | 0 · 0 % |
| `DecodePre1855Turtle/n=200` | B/op | 129.6 Mi | 129.7 Mi | 105.9 Mi | -18.3 % | 0 · 0 % |
| `DecodePre1855Turtle/n=200` | allocs/op | 649.7 k | 649.7 k | 753.7 k | +16.0 % | 0 · 0 % |
| `DecodePre1855Turtle/n=50` | B/op | 30.12 Mi | 30.12 Mi | 26.27 Mi | -12.8 % | 0 · 0 % |
| `DecodePre1855Turtle/n=50` | allocs/op | 165.3 k | 165.3 k | 206.3 k | +24.8 % | 0 · 0 % |

#### `internal/workspace/libs`

| Row | Metric | 0.12.1 | 0.12.1 rebuilt | 0.13.0 | 2 → 3 | spread 2 · 3 |
|---|---|---:|---:|---:|---:|---:|
| `DecodeSnapshot` | B/op | 39.28 Mi | 39.28 Mi | 46.06 Mi | +17.3 % | 0 · 0 % |
| `DecodeSnapshot` | allocs/op | 72.1 k | 72.1 k | 86.93 k | +20.6 % | 0 · 0 % |
| `ExpandModelImports` | B/op | 4.376 Mi | 4.376 Mi | 5.127 Mi | +17.2 % | 0 · 0 % |
| `ExpandWildcardImports` | allocs/op | 145.7 k | 145.7 k | 118 k | -19.0 % | 0 · 0 % |
| `IndexLibrary` | B/op | 14.09 Mi | 14.09 Mi | 16.57 Mi | +17.6 % | 0 · 0 % |
| `IndexLibrary` | allocs/op | 108.2 k | 108.2 k | 128 k | +18.3 % | 0 · 0 % |
| `SetDigest` | B/op | 1.753 Mi | 1.753 Mi | 1.998 Mi | +14.0 % | 0 · 0 % |

#### `internal/workspace/model`

| Row | Metric | 0.12.1 | 0.12.1 rebuilt | 0.13.0 | 2 → 3 | spread 2 · 3 |
|---|---|---:|---:|---:|---:|---:|
| `AnalyseUnresolved` | B/op | 13.89 Mi | 13.89 Mi | 5.801 Mi | -58.2 % | 0 · 0 % |
| `AnalyseUnresolved` | allocs/op | 152.2 k | 152.2 k | 23.43 k | -84.6 % | 0 · 0 % |

#### `tests/codegen`

| Row | Metric | 0.12.1 | 0.12.1 rebuilt | 0.13.0 | 2 → 3 | spread 2 · 3 |
|---|---|---:|---:|---:|---:|---:|
| `CompiledCalc/Collatz(27)/go` | sec/op | 8.7 µs | 9.33 µs | 8.26 µs | -11.4 % | 20 · 8 % |
| `CompiledCalc/Fib(25)/interpreted` | allocs/op | 327.5 | 318.5 | 302.5 | -5.0 % | 8 · 13 % |
| `CompiledCalc/Hypot(3.0,4.0)/go` | sec/op | 55.2 ns | 56.1 ns | 41.9 ns | -25.3 % | 10 · 29 % |
| `CompiledCalc/Hypot(3.0,4.0)/interpreted` | allocs/op | 93 | 93 | 87 | -6.5 % | 0 · 0 % |

#### `tests/export`

| Row | Metric | 0.12.1 | 0.12.1 rebuilt | 0.13.0 | 2 → 3 | spread 2 · 3 |
|---|---|---:|---:|---:|---:|---:|
| `WriteAPIJSON/ISQAtomicNuclear/compact` | sec/op | 391 ms | 409 ms | 1.07 s | +161.5 % | 17 · 15 % |
| `WriteAPIJSON/ISQAtomicNuclear/compact` | B/op | 188.8 Mi | 188.8 Mi | 583.6 Mi | +209.1 % | 0 · 0 % |
| `WriteAPIJSON/ISQAtomicNuclear/compact` | allocs/op | 1.75 M | 1.75 M | 3.105 M | +77.4 % | 0 · 0 % |
| `WriteAPIJSON/ISQAtomicNuclear/standard` | sec/op | 407 ms | 445 ms | 1.18 s | +164.6 % | 33 · 43 % |
| `WriteAPIJSON/ISQAtomicNuclear/standard` | B/op | 246.7 Mi | 246.8 Mi | 584.3 Mi | +136.8 % | 0 · 0 % |
| `WriteAPIJSON/ISQAtomicNuclear/standard` | allocs/op | 1.694 M | 1.694 M | 3.04 M | +79.5 % | 0 · 0 % |
| `WriteAPIJSON/SimpleVehicleModel/compact` | sec/op | 557 ms | 558 ms | 2.23 s | +300.8 % | 29 · 33 % |
| `WriteAPIJSON/SimpleVehicleModel/compact` | B/op | 297.4 Mi | 297.4 Mi | 1.364 Gi | +369.8 % | 0 · 0 % |
| `WriteAPIJSON/SimpleVehicleModel/compact` | allocs/op | 2.149 M | 2.149 M | 4.894 M | +127.8 % | 0 · 0 % |
| `WriteAPIJSON/SimpleVehicleModel/standard` | sec/op | 621 ms | 688 ms | 2.22 s | +222.2 % | 30 · 37 % |
| `WriteAPIJSON/SimpleVehicleModel/standard` | B/op | 391.8 Mi | 391.7 Mi | 1.391 Gi | +263.5 % | 0 · 0 % |
| `WriteAPIJSON/SimpleVehicleModel/standard` | allocs/op | 2.082 M | 2.082 M | 4.777 M | +129.5 % | 0 · 0 % |
| `WriteAPIJSON/then_after_members/compact` | sec/op | 41.5 ms | 41.2 ms | 249 ms | +504.6 % | 41 · 19 % |
| `WriteAPIJSON/then_after_members/compact` | B/op | 21.93 Mi | 21.93 Mi | 175.2 Mi | +699.0 % | 0 · 0 % |
| `WriteAPIJSON/then_after_members/compact` | allocs/op | 204.2 k | 204.2 k | 530.3 k | +159.7 % | 0 · 0 % |
| `WriteAPIJSON/then_after_members/standard` | sec/op | 42.2 ms | 43.4 ms | 245 ms | +463.1 % | 25 · 34 % |
| `WriteAPIJSON/then_after_members/standard` | B/op | 27.87 Mi | 27.87 Mi | 179.9 Mi | +545.4 % | 0 · 0 % |
| `WriteAPIJSON/then_after_members/standard` | allocs/op | 199.4 k | 199.4 k | 521.6 k | +161.6 % | 0 · 0 % |

#### `tests/perf`

| Row | Metric | 0.12.1 | 0.12.1 rebuilt | 0.13.0 | 2 → 3 | spread 2 · 3 |
|---|---|---:|---:|---:|---:|---:|
| `ActionChain/chain10` | B/op | 204 Ki | 206.1 Ki | 187.7 Ki | -8.9 % | 8 · 18 % |
| `ActionChain/chain1000` | B/op | 6.173 Mi | 6.174 Mi | 6.499 Mi | +5.3 % | 0 · 0 % |
| `AnalyzeRequirementGroup/members=64` | allocs/op | 15.38 k | 15.38 k | 14.42 k | -6.2 % | 0 · 0 % |
| `AnalyzeRequirementGroup/members=8` | B/op | 304.9 Ki | 304.9 Ki | 331.3 Ki | +8.7 % | 0 · 0 % |
| `BatchConstraints` | B/op | 3.865 Mi | 3.659 Mi | 4.656 Mi | +27.3 % | 14 · 20 % |
| `BatchSatisfy` | B/op | 474.5 Mi | 474.7 Mi | 504.5 Mi | +6.3 % | 0 · 0 % |
| `ConnectParseFileHTTPCached` | sec/op | 1.02 ms | 1.06 ms | 594 µs | -43.9 % | 8 · 47 % |
| `ConnectParseFileHTTPCached` | B/op | 493.7 Ki | 492.9 Ki | 151.2 Ki | -69.3 % | 3 · 1 % |
| `ConnectParseFileHTTPCached` | allocs/op | 1.149 k | 1.149 k | 303 | -73.6 % | 0 · 0 % |
| `ExecuteAction` | B/op | 232.6 Ki | 215.6 Ki | 228.6 Ki | +6.0 % | 32 · 28 % |
| `ExecuteActionFreshContext` | B/op | 47.9 Ki | 47.89 Ki | 53.61 Ki | +11.9 % | 0 · 0 % |
| `ExecuteActionFreshContext` | allocs/op | 426 | 426 | 459 | +7.7 % | 0 · 0 % |
| `ExploreDueOrder` | B/op | 15.28 Mi | 15.28 Mi | 12.78 Mi | -16.3 % | 0 · 0 % |
| `FQNOf` | B/op | 725.6 Ki | 725.6 Ki | 779.5 Ki | +7.4 % | 0 · 0 % |
| `FQNOf` | allocs/op | 41 k | 41 k | 44 k | +7.3 % | 0 · 0 % |
| `FeaturesOf` | B/op | 265.6 Mi | 265.7 Mi | 237.4 Mi | -10.7 % | 0 · 0 % |
| `FeaturesOf` | allocs/op | 2.163 M | 2.163 M | 1.787 M | -17.4 % | 0 · 0 % |
| `GRPCEvaluate` | B/op | 10.27 Ki | 10.19 Ki | 11.42 Ki | +12.1 % | 2 · 0 % |
| `GRPCEvaluate` | allocs/op | 129 | 129 | 137 | +6.2 % | 0 · 0 % |
| `GRPCParseFileCached` | B/op | 218.2 Ki | 218.2 Ki | 5.844 Ki | -97.3 % | 0 · 0 % |
| `GRPCParseFileCached` | allocs/op | 24 | 24 | 14 | -41.7 % | 0 · 0 % |
| `GRPCParseFileUncached` | B/op | 217.7 Mi | 217.7 Mi | 169.4 Mi | -22.2 % | 2 · 2 % |
| `GRPCParseFileUncached` | allocs/op | 1.031 M | 1.031 M | 751.1 k | -27.1 % | 1 · 1 % |
| `GRPCVerifyConstraint` | B/op | 769.9 Ki | 769.9 Ki | 873.4 Ki | +13.4 % | 0 · 0 % |
| `ImportValues/flat/parts=100/attrs=3` | sec/op | 28.8 ms | 30.6 ms | 34.7 ms | +13.3 % | 9 · 60 % |
| `ImportValues/flat/parts=100/attrs=3` | B/op | 13.04 Mi | 13.04 Mi | 13.92 Mi | +6.8 % | 0 · 0 % |
| `ImportValues/flat/parts=2000/attrs=5` | B/op | 404.1 Mi | 404.1 Mi | 425.6 Mi | +5.3 % | 0 · 0 % |
| `ImportValues/flat/parts=500/attrs=3` | sec/op | 144 ms | 148 ms | 179 ms | +20.9 % | 11 · 35 % |
| `ImportValues/flat/parts=500/attrs=3` | B/op | 68.49 Mi | 68.49 Mi | 72.12 Mi | +5.3 % | 0 · 0 % |
| `ImportValues/nested/parts=100/attrs=3` | allocs/op | 253.4 k | 253.4 k | 227.8 k | -10.1 % | 0 · 0 % |
| `ImportValues/nested/parts=2000/attrs=3` | allocs/op | 4.83 M | 4.83 M | 4.324 M | -10.5 % | 0 · 0 % |
| `ImportValues/nested/parts=2000/attrs=5` | allocs/op | 6.459 M | 6.459 M | 5.975 M | -7.5 % | 0 · 0 % |
| `ImportValues/nested/parts=500/attrs=3` | allocs/op | 1.216 M | 1.216 M | 1.09 M | -10.4 % | 0 · 0 % |
| `IndexAddExpand/synthetic` | B/op | 43.33 Mi | 43.45 Mi | 45.68 Mi | +5.1 % | 1 · 1 % |
| `IndexAddExpand/synthetic` | allocs/op | 323.6 k | 324.7 k | 342.9 k | +5.6 % | 1 · 1 % |
| `IndexAddExpand/vehicle` | B/op | 15.29 Mi | 15.28 Mi | 17 Mi | +11.3 % | 0 · 0 % |
| `IndexAddExpand/vehicle` | allocs/op | 138.1 k | 138.1 k | 125.8 k | -8.9 % | 0 · 0 % |
| `IndexAddOnly/synthetic` | B/op | 41.23 Mi | 41.17 Mi | 43.34 Mi | +5.3 % | 1 · 1 % |
| `IndexAddOnly/synthetic` | allocs/op | 314.5 k | 314.4 k | 332 k | +5.6 % | 2 · 1 % |
| `Instantiate` | sec/op | 700 ms | 708 ms | 1.17 s | +64.5 % | 51 · 32 % |
| `Instantiate` | B/op | 210.2 Mi | 209.9 Mi | 325.1 Mi | +54.9 % | 45 · 0 % |
| `Instantiate` | allocs/op | 1.758 M | 1.758 M | 2.468 M | +40.4 % | 41 · 0 % |
| `Lex/vehicle` | sec/op | 266 µs | 277 µs | 214 µs | -22.6 % | 16 · 11 % |
| `Lex/vehicle` | B/op | 16 B | 16 B | 12.5 B | -21.9 % | 19 · 16 % |
| `LowerActionGraph` | sec/op | 3.34 µs | 3.45 µs | 5.19 µs | +50.4 % | 24 · 28 % |
| `LowerActionGraph` | B/op | 3.664 Ki | 3.664 Ki | 7.508 Ki | +104.9 % | 0 · 0 % |
| `LowerActionGraph` | allocs/op | 36 | 36 | 61 | +69.4 % | 0 · 0 % |
| `LowerChain/chain10` | B/op | 12.38 Ki | 12.38 Ki | 25.06 Ki | +102.5 % | 0 · 0 % |
| `LowerChain/chain10` | allocs/op | 109 | 109 | 206 | +89.0 % | 0 · 0 % |
| `LowerChain/chain100` | B/op | 113 Ki | 113 Ki | 233.8 Ki | +106.9 % | 0 · 0 % |
| `LowerChain/chain100` | allocs/op | 613 | 613 | 1.515 k | +147.1 % | 0 · 0 % |
| `LowerChain/chain1000` | B/op | 1.57 Mi | 1.57 Mi | 2.677 Mi | +70.5 % | 0 · 0 % |
| `LowerChain/chain1000` | allocs/op | 5.223 k | 5.223 k | 14.21 k | +172.1 % | 0 · 0 % |
| `LowerStateGraph` | sec/op | 9.49 µs | 9.46 µs | 17.2 µs | +81.5 % | 67 · 34 % |
| `LowerStateGraph` | B/op | 12.44 Ki | 12.44 Ki | 22.77 Ki | +83.1 % | 0 · 0 % |
| `LowerStateGraph` | allocs/op | 153 | 153 | 241 | +57.5 % | 0 · 0 % |
| `REPLEvalExpr` | allocs/op | 110 | 110 | 120 | +9.1 % | 0 · 0 % |
| `SameConstraintManyInstances` | B/op | 1.539 Ki | 1.539 Ki | 1.695 Ki | +10.2 % | 0 · 0 % |
| `SameConstraintManyInstances` | allocs/op | 38 | 38 | 32 | -15.8 % | 0 · 0 % |
| `WorkspaceEdit/vehicle` | B/op | 14.59 Mi | 14.59 Mi | 16.43 Mi | +12.6 % | 0 · 0 % |
| `WorkspaceEdit/vehicle/reindex+diagnostics` | B/op | 176.5 Mi | 176.4 Mi | 126.3 Mi | -28.4 % | 0 · 0 % |
| `WorkspaceEdit/vehicle/reindex+diagnostics` | allocs/op | 921.1 k | 921.1 k | 651.4 k | -29.3 % | 0 · 0 % |
| `WorkspaceEditSmallDocBesideLarge` | allocs/op | 114.7 k | 114.7 k | 122.8 k | +7.0 % | 0 · 0 % |

#### `tests/stressmodel`

| Row | Metric | 0.12.1 | 0.12.1 rebuilt | 0.13.0 | 2 → 3 | spread 2 · 3 |
|---|---|---:|---:|---:|---:|---:|
| `ConvertAPIJSON/satellites=128/elements=24167` | sec/op | 58.3 s | 60.8 s | 117 s | +92.0 % | 31 · 14 % |
| `ConvertAPIJSON/satellites=128/elements=24167` | B/op | 32.68 Gi | 32.68 Gi | 59.72 Gi | +82.8 % | 0 · 0 % |
| `ConvertAPIJSON/satellites=128/elements=24167` | allocs/op | 161.6 M | 161.6 M | 248.1 M | +53.5 % | 0 · 0 % |
| `ConvertAPIJSON/satellites=32/elements=6227` | sec/op | 14.7 s | 15.4 s | 28.4 s | +84.8 % | 27 · 20 % |
| `ConvertAPIJSON/satellites=32/elements=6227` | B/op | 8.388 Gi | 8.386 Gi | 15.16 Gi | +80.7 % | 0 · 0 % |
| `ConvertAPIJSON/satellites=32/elements=6227` | allocs/op | 41.28 M | 41.28 M | 63.82 M | +54.6 % | 0 · 0 % |
| `EditBeside/satellites=128` | allocs/op | 12.08 k | 12.08 k | 12.73 k | +5.4 % | 0 · 0 % |
| `EditBeside/satellites=32` | allocs/op | 4.636 k | 4.636 k | 4.796 k | +3.5 % | 0 · 0 % |
| `EditBeside/satellites=512` | allocs/op | 41.79 k | 41.79 k | 44.41 k | +6.3 % | 0 · 0 % |
| `EditImported/satellites=32/files=6` | allocs/op | 2.731 M | 2.731 M | 2.643 M | -3.2 % | 0 · 0 % |
| `FleetInstantiate/satellites=128/elements=1715` | sec/op | 18 ms | 17 ms | 14.4 ms | -15.4 % | 16 · 8 % |
| `FleetInstantiate/satellites=128/elements=1715` | B/op | 32.24 Mi | 32.24 Mi | 30.18 Mi | -6.4 % | 25 · 6 % |
| `FleetInstantiate/satellites=128/elements=1715` | allocs/op | 59.47 k | 59.47 k | 34.64 k | -41.7 % | 0 · 0 % |
| `FleetInstantiate/satellites=32/elements=1179` | B/op | 8.49 Mi | 8.622 Mi | 8.954 Mi | +3.8 % | 7 · 21 % |
| `FleetInstantiate/satellites=32/elements=1179` | allocs/op | 15.69 k | 15.69 k | 9.47 k | -39.6 % | 0 · 0 % |
| `FleetInstantiate/satellites=512/elements=3947` | allocs/op | 234.9 k | 234.9 k | 135.5 k | -42.3 % | 0 · 0 % |
| `FleetSatisfy/satellites=128/assertions=36` | allocs/op | 16.49 k | 16.49 k | 14.83 k | -10.1 % | 0 · 0 % |
| `FleetSatisfy/satellites=32/assertions=24` | allocs/op | 10.66 k | 10.66 k | 9.59 k | -10.0 % | 0 · 0 % |
| `FleetSatisfy/satellites=512/assertions=108` | allocs/op | 50.72 k | 50.71 k | 45.42 k | -10.4 % | 0 · 0 % |
| `HydratePlane/satellites=128/files=6` | B/op | 63 Mi | 63.19 Mi | 68.03 Mi | +7.7 % | 1 · 1 % |
| `HydratePlane/satellites=32/files=6` | B/op | 22.11 Mi | 22.06 Mi | 24.42 Mi | +10.7 % | 1 · 0 % |
| `HydratePlane/satellites=512/files=6` | B/op | 232.7 Mi | 232.7 Mi | 248.3 Mi | +6.7 % | 1 · 1 % |
| `Load/satellites=128/elements=24167` | B/op | 673.6 Mi | 673.8 Mi | 638.9 Mi | -5.2 % | 0 · 0 % |
| `Load/satellites=128/elements=24167` | allocs/op | 10.34 M | 10.34 M | 9.452 M | -8.6 % | 0 · 0 % |
| `Load/satellites=32/elements=6227` | B/op | 180 Mi | 179.9 Mi | 172 Mi | -4.4 % | 0 · 0 % |
| `Load/satellites=32/elements=6227` | allocs/op | 2.675 M | 2.675 M | 2.448 M | -8.5 % | 0 · 0 % |
| `Load/satellites=512/elements=95927` | B/op | 2.581 Gi | 2.582 Gi | 2.443 Gi | -5.4 % | 0 · 0 % |
| `Load/satellites=512/elements=95927` | allocs/op | 41.02 M | 41.02 M | 37.47 M | -8.7 % | 0 · 0 % |
| `OpenSplit/satellites=128/files=6/cold` | B/op | 758.8 Mi | 758.8 Mi | 716.9 Mi | -5.5 % | 0 · 0 % |
| `OpenSplit/satellites=128/files=6/cold` | allocs/op | 11.74 M | 11.75 M | 10.63 M | -9.5 % | 0 · 0 % |
| `OpenSplit/satellites=128/files=6/warm` | B/op | 216.9 Mi | 216.9 Mi | 235.3 Mi | +8.5 % | 0 · 0 % |
| `OpenSplit/satellites=128/files=6/warm` | allocs/op | 1.766 M | 1.766 M | 1.879 M | +6.4 % | 0 · 0 % |
| `OpenSplit/satellites=32/files=6/cold` | allocs/op | 3.292 M | 3.293 M | 2.97 M | -9.8 % | 0 · 3 % |
| `OpenSplit/satellites=32/files=6/warm` | B/op | 81.76 Mi | 81.8 Mi | 88.87 Mi | +8.6 % | 0 · 0 % |
| `OpenSplit/satellites=512/files=6/cold` | B/op | 2.871 Gi | 2.872 Gi | 2.686 Gi | -6.5 % | 0 · 0 % |
| `OpenSplit/satellites=512/files=6/cold` | allocs/op | 45.55 M | 45.55 M | 41.28 M | -9.4 % | 0 · 0 % |
| `OpenSplit/satellites=512/files=6/warm` | B/op | 919.1 Mi | 918.4 Mi | 978.1 Mi | +6.5 % | 0 · 0 % |
| `OpenSplit/satellites=512/files=6/warm` | allocs/op | 5.993 M | 5.993 M | 6.638 M | +10.8 % | 0 · 0 % |
| `Satisfy/satellites=128/assertions=384` | allocs/op | 157.4 k | 157.4 k | 142.3 k | -9.6 % | 0 · 0 % |
| `Satisfy/satellites=32/assertions=96` | allocs/op | 39.54 k | 39.54 k | 35.76 k | -9.5 % | 0 · 0 % |
| `Satisfy/satellites=512/assertions=1536` | allocs/op | 628.7 k | 628.7 k | 568.3 k | -9.6 % | 0 · 0 % |
| `ValidateSplit/satellites=128/files=6/jobs=1` | B/op | 834.6 Mi | 834.8 Mi | 793.1 Mi | -5.0 % | 0 · 0 % |
| `ValidateSplit/satellites=128/files=6/jobs=1` | allocs/op | 12.26 M | 12.26 M | 11.15 M | -9.1 % | 0 · 0 % |
| `ValidateSplit/satellites=128/files=6/jobs=8` | B/op | 836.3 Mi | 836.6 Mi | 794.3 Mi | -5.1 % | 0 · 0 % |
| `ValidateSplit/satellites=128/files=6/jobs=8` | allocs/op | 12.27 M | 12.27 M | 11.16 M | -9.1 % | 0 · 0 % |
| `ValidateSplit/satellites=32/files=6/jobs=1` | allocs/op | 3.412 M | 3.412 M | 3.087 M | -9.5 % | 0 · 0 % |
| `ValidateSplit/satellites=32/files=6/jobs=8` | B/op | 248.1 Mi | 248.4 Mi | 240.9 Mi | -3.0 % | 0 · 0 % |
| `ValidateSplit/satellites=32/files=6/jobs=8` | allocs/op | 3.427 M | 3.429 M | 3.099 M | -9.6 % | 0 · 0 % |
| `ValidateSplit/satellites=512/files=6/jobs=1` | B/op | 3.173 Gi | 3.174 Gi | 2.988 Gi | -5.9 % | 0 · 0 % |
| `ValidateSplit/satellites=512/files=6/jobs=1` | allocs/op | 47.65 M | 47.65 M | 43.38 M | -9.0 % | 0 · 0 % |
| `ValidateSplit/satellites=512/files=6/jobs=8` | B/op | 3.174 Gi | 3.175 Gi | 2.988 Gi | -5.9 % | 0 · 0 % |
| `ValidateSplit/satellites=512/files=6/jobs=8` | allocs/op | 47.65 M | 47.65 M | 43.38 M | -9.0 % | 0 · 0 % |
