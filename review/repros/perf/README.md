# Performance reproducers

Temporary, read-only reproducers for the findings in `review/reports/perf.md`.
All files are under `review/` and no tracked repository file was modified.

Environment: Linux x86_64, AMD Ryzen 7 7840HS, Go 1.27.5, 16 logical CPUs.
Other review agents were running full suites concurrently, so wall-clock
figures are noisy/conservative; allocation counts and ratios are stable.

## API JSON interchange (`api_json_interchange_test.go`)

Benchmarks the interchange writer on the same cycle+binding-chain shape as
`tests/perf/interchange_bench_test.go`, at smaller sizes, plus independent
features with no cycles or bindings.

```bash
go test ./review/repros/perf -run '^$' \
  -bench 'BenchmarkAPIJSONInterchange(CycleBindingChain|IndependentFeatures)' \
  -benchtime=1x -benchmem
```

Observed (one write per op):

| case | time | alloc |
| --- | ---: | ---: |
| binding chain, 50 bindings | 0.46 s | 218.7 MB |
| binding chain, 100 bindings | 0.59 s | 440.6 MB |
| binding chain, 200 bindings | 1.19 s | 871.9 MB |
| independent features, 1 | 3.5 ms | 2.65 MB |
| independent features, 10 | 16.0 ms | 14.97 MB |
| independent features, 50 | 71.5 ms | 67.02 MB |

The committed benchmark at `tests/perf/interchange_bench_test.go` reports
~36 s and 6.8 GB allocated for its 1600-binding case (we terminated its
3200-binding case after minutes). `go tool pprof` of a 3x 50-feature run puts
~162 MB of 281 MB allocated in `PropertyReadOnlyUncached`/`completeDerived`
(`structureInheritedValues`, `structureNamespaceMembers`,
`structureMembershipsProperty`, `seenValues`).

## Symbol index wildcard bookkeeping (`symbol_index_test.go`)

Adds n documents in one batch to a fresh `symbols.Index`, with and without a
wildcard import per package.

```bash
GOMAXPROCS=1 go test ./review/repros/perf -run '^$' \
  -bench 'BenchmarkIndexAdd' -benchtime=5x -count=1 -benchmem
```

Observed:

| files | no imports (time / alloc) | one wildcard import each (time / alloc) |
| ---: | ---: | ---: |
| 100 | 127 µs / 107 KB | 305 µs / 245 KB |
| 200 | 204 µs / 213 KB | 1.45 ms / 658 KB |
| 400 | 440 µs / 430 KB | 4.65 ms / 2.01 MB |
| 800 | 1.18 ms / 871 KB | 28.4 ms / 6.72 MB |

Without imports growth is linear (2x per doubling). With imports time grows
3–6x and allocations 2.7–3.35x per doubling because `addDocument` calls
`removeDocument` -> `knows`, which snapshots and scans every
`wildcardMeta` key and allocates a new key slice each time.

`BenchmarkIndexAddFlatPackage` additionally shows a growing quadratic term
from sorted-slice insertion (`insertSorted`) for unsorted members:
1000 -> 8000 members takes 3.7 ms -> 18.5 ms (allocations stay linear).

## REPL submission (`repl_submit_test.go`)

Submits n small packages into one session after a warm-up submission.

```bash
go test ./review/repros/perf -run '^$' -bench BenchmarkREPLSubmitSequence \
  -benchtime=1x -benchmem
```

Observed:

| submissions | total time | time/submit | total alloc | alloc/submit |
| ---: | ---: | ---: | ---: | ---: |
| 10 | 9.4 ms | 0.94 ms | 3.94 MB | 394 KB |
| 20 | 28.4 ms | 1.42 ms | 11.19 MB | 559 KB |
| 40 | 85.1 ms | 2.13 ms | 35.60 MB | 890 KB |

`Session.Submit` joins every snippet and calls `OpenAll` on the whole
transcript, reparsing and reanalyzing it each time (quadratic total cost).
`BenchmarkREPLSubmitSnippet` in `tests/perf/perf_test.go` also appends a unique
`Snip%d` package per iteration, so its measured session grows with `b.N`.

## LSP incremental edits (`lsp_incremental_test.go`)

Applies 1 vs 100 incremental changes in one `didChange` to a 200 KiB document.

```bash
go test ./review/repros/perf -run '^$' -bench BenchmarkLSPDidChangeManyChanges \
  -benchtime=1x -benchmem
```

Observed: 1 change = 0.46 ms / 659 KB; 100 changes = 6.45 ms / 20.93 MB.
Each change copies the entire document in `contentChanges.apply`, so a
multi-cursor edit notification costs O(changes × document size).

## LSP hover on a large document (`lsp_hover_test.go`)

```bash
go test ./review/repros/perf -run '^$' -bench BenchmarkLSPHoverLargeDoc \
  -benchtime=1x -benchmem
```

Observed: 500 parts = 1.19 ms / 365 KB per hover; 2000 parts = 9.68 ms /
1.25 MB per hover. `Hover`/`Definition`/`References`/`Rename`/`SignatureHelp`
all call `collectRefs`, walking the whole AST on every request.

## MCP retained sessions (`mcp_sessions_test.go`)

```bash
go test ./review/repros/perf -run TestMCPManagerRetainsAbandonedSessions -v
```

Opens one default REPL session for each of 1000 principals and shows all 1000
remain in `Manager.Keys()`; there is no cap, idle timeout, or cleanup when an
MCP transport session ends.

## LSP rescan unchanged (`lsp_rescan_test.go`)

```bash
go test ./review/repros/perf -run '^$' -bench BenchmarkLSPRescanUnchanged \
  -benchtime=3x -benchmem
```

The workspace holds 4 files × 64 KiB = 262,144 bytes of model text. An
unchanged `Rescan` allocates 563,432 B/op (~2.15× the model text): one read per
file plus the `Workspace.OnDisk` `bytes.Clone` copy that is used only for the
comparison in `changedOnDisk`.

## Benchmark quality (`repl_submit_test.go`, `static_evidence.sh`)

```bash
go test ./review/repros/perf -run TestREPLBenchmarkPatternAccumulates -v
./review/repros/perf/static_evidence.sh
# Existing benchmarks (slow; run with a timeout):
timeout 60s go test ./tests/perf -run '^$' -bench BenchmarkREPLSubmitSnippet -benchtime=2x -benchmem
timeout 90s go test ./tests/perf -run '^$' -bench BenchmarkREPLSubmitSnippet -benchtime=10x -benchmem
```

`TestREPLBenchmarkPatternAccumulates` shows unique package names grow the
transcript (+380 bytes over 5 submissions), while resubmitting the same package
name keeps it at 74 bytes. The existing `BenchmarkREPLSubmitSnippet` uses unique
`Snip%d` names: observed average per iteration was 3.99 s / 663 MB at
`-benchtime=2x`, and 7.07 s / 752 MB at `-benchtime=10x` (average per-iteration
cost grows with `b.N`). For the API JSON benchmark, see P1 above and the output
of `static_evidence.sh`; its 1600-binding case took ~36 s / 6.8 GB for one write.

`static_evidence.sh` also prints the exact source lines for P9
(`Workspace.cachedRecords` holds `w.mu.Lock()` across the `ParallelFor` that
calls `w.records.LoadInterface`). A runnable lock-contention repro is not
deterministic because `Workspace.records` is a concrete `*libs.Cache` with no
injection hook for a blocking loader; the script gives deterministic static
evidence instead.
