# Performance, Memory, and Scalability Review

Review area: production Go under `internal/**` and `cmd/**`, with emphasis on hot
paths, large-model behavior, caches, allocations, nested walks, benchmarks, and
resource retention. Bindings were out of scope.

Environment: Linux x86_64, AMD Ryzen 7 7840HS (16 logical CPUs), Go 1.27.5.
Other review agents were running full test suites during part of this review, so
wall-clock numbers are conservative/noisy; allocation figures and scaling ratios
are stable. Reproducers are in `review/repros/perf/` with their own `README.md`.
No tracked repository file was modified.

---

## Findings

### P1. High — API JSON interchange export spends megabytes per element and gigabytes on moderate models
**Confidence:** measured/confirmed  
**Locations:** `internal/translate/export/api_json_derived.go:284-359`,
`internal/translate/export/api_json_interchange.go:69-125`,
`internal/semantic/metamodel/evaluator.go:112-116`,
`internal/semantic/metamodel/structure_rules.go:5373-5415, 7031-7180`,
`tests/perf/interchange_bench_test.go:12-40`

**Description.** The normative/interchange API JSON writer evaluates every
completed derived property of every element through
`Evaluator.PropertyReadOnlyUncached` (`store=false`), and the structure rules
below it rebuild several large projections on each element (e.g.
`structureNamespaceMembers` builds a fresh `values` slice and
`uniqueOwnedStructureValues` map for every call; `structureInheritedValues` and
`structureMembershipsProperty` repeat work for each projection). The result is
not a subtle factor: writing a small model allocates roughly 1.3 MB per simple
independent feature, and roughly 4.4 MB per binding in the existing cycle/binding
chain benchmark.

**Reproduction / Evidence.** Runnable benchmark:
`review/repros/perf/api_json_interchange_test.go` (`BenchmarkAPIJSONInterchangeCycleBindingChain`,
`BenchmarkAPIJSONInterchangeIndependentFeatures`). Commands and expected output are also
recorded in `review/repros/perf/README.md`.

```bash
go test ./review/repros/perf -run '^$' \
  -bench 'BenchmarkAPIJSONInterchange(CycleBindingChain|IndependentFeatures)' \
  -benchtime=1x -benchmem
```

| model | time/op | alloc/op |
| --- | ---: | ---: |
| cycle + binding chain, 50 bindings | 0.46 s | 218.7 MB |
| cycle + binding chain, 100 bindings | 0.59 s | 440.6 MB |
| cycle + binding chain, 200 bindings | 1.19 s | 871.9 MB |
| independent features, 1 | 3.5 ms | 2.65 MB |
| independent features, 10 | 16.0 ms | 14.97 MB |
| independent features, 50 | 71.5 ms | 67.02 MB |

The committed benchmark at 1600 bindings took ~36.2 s and allocated ~6.8 GB for
one write (measured while running `tests/perf`; the 3200-binding case was stopped
after minutes). `go tool pprof -alloc_space` on a 3x50-independent-feature run
attributes ~162 MB of 281 MB inside `WriteAPIJSONTo` to
`PropertyReadOnlyUncached` / `completeDerived`, with top sites
`structureInheritedValues` (~56 MB), `seenValues`/`uniqueOwnedStructureValues`
(~46 MB), `structureNamespaceMemberships`/`structureNamespaceMembers`
(~40 MB), and `structureMembershipsProperty` (~28 MB).

**Verification result:** reproduced/measured. The reproducer compiled and ran on
the current tree; the table above and the committed benchmark output were observed.
`go tool pprof` output was collected from a temporary profile (`/tmp/opencode/memind.out`,
removed after measurement) with the command listed at the end of this report.

**Suggested fix direction.** Stop treating per-element top-level derivations as
uncached on the interchange path (or cache them in a per-write/per-graph memo
with the same lifetime as the `apiJSONEvaluation`), memoize
`structureNamespaceMembers` and similar list projections, and remove repeated
allocation of `values`/seen sets (`structureMembershipsProperty` can size from
the membership count and avoid a second uniqueness pass where membership values
already carry identity). Add a benchmark ceiling/regression check so a
multi-megabyte-per-element regression fails CI rather than merely producing large
numbers.

---

### P2. High — `symbols.Index` wildcard-import bookkeeping is quadratic across documents
**Confidence:** measured/confirmed  
**Locations:** `internal/semantic/symbols/index.go:464-468, 1012-1050, 1187-1203`,
`internal/semantic/symbols/index.go:592-621`, `internal/semantic/symbols/layer.go:103-116`

**Description.** `AddDocument` calls `removeDocument(name, false)`, which calls
`knows(name)`. `knows` scans every namespace in `wildcardMeta` by calling
`idx.wildcardMeta.keys()`, which allocates a fresh `[]string` snapshot of all
keys; it then looks up each namespace's map for `name`. `removeDocument` also
iterates all `wildcardMeta.keys()` to drop a document's imports. Consequently
adding N files that each declare a wildcard import costs O(N²) map probes plus
O(N²) key-slice allocation, even when each document's imports belong only to its
own namespace. `importersToRefresh` (`index.go:592-621`) similarly snapshots and
sorts every importer on every `ExpandWildcardImports` call (including each
workspace edit), resolving all imports even when only one namespace changed.

**Reproduction / Evidence.** Runnable benchmark:
`review/repros/perf/symbol_index_test.go` (`BenchmarkIndexAddSplitPackages`). Exact
commands and table are also in `review/repros/perf/README.md`.

```bash
GOMAXPROCS=1 go test ./review/repros/perf -run '^$' \
  -bench BenchmarkIndexAdd -benchtime=5x -count=1 -benchmem
```

| files | no imports (time / alloc) | one wildcard import each (time / alloc) |
| ---: | ---: | ---: |
| 100 | 127 µs / 107 KB | 305 µs / 245 KB |
| 200 | 204 µs / 213 KB | 1.45 ms / 658 KB |
| 400 | 440 µs / 430 KB | 4.65 ms / 2.01 MB |
| 800 | 1.18 ms / 871 KB | 28.4 ms / 6.72 MB |

Allocations grow ~2x per doubling without imports (linear) but 2.7–3.35x per
doubling with imports (O(N²)); at 800 documents the extra ~5.8 MB matches the
sum of key-slice allocations (800²/2 × 16 bytes). This hits batch loading
(`OpenAll`/`SetOnDiskAll`) and repeated `Workspace.Update` edits, which call
`ExpandWildcardImports` after reindexing.

**Verification result:** reproduced/measured on the current tree. The
`imports=true` rows run in the same command as the linear `imports=false` control
rows; time and allocation growth are super-linear only with wildcard imports.

**Suggested fix direction.** Maintain a reverse `doc -> []pkgFQN` (or document
membership) index for wildcard imports and namespace filters so `knows` and
`removeDocument` are O(imports of that document) instead of O(all namespaces);
add a removed `wildcardMeta` key only when that document's last import goes.
Track dirty namespaces' readers from the existing import graph so
`importersToRefresh` visits only reachable/affected importers rather than
re-sorting and re-resolving every importer on every edit.

---

### P3. Medium — REPL `Session.Submit` reparses and reanalyzes the entire transcript, making sessions quadratic
**Confidence:** measured/confirmed  
**Locations:** `internal/frontend/repl/session.go:775-829, 1112-1181, 1184-1202`,
`internal/frontend/repl/session.go:1028-1031`; benchmark
`tests/perf/perf_test.go:299-308`

**Description.** `Session.Submit` appends a snippet to `s.snippets`, then
`rebuildOver` -> `openDocuments` joins every snippet into the single `<repl>`
document (`joined`/`transcript`) and calls `ws.OpenAll(inputs)`. `OpenAll`
re-parses the whole transcript and, when diagnostics are requested,
analyzes the whole transcript. Each submission therefore costs O(session length)
and the total work over N submissions is O(N²), including re-reading and
re-stringifying the whole buffer and re-creating AST/scope trees for every
earlier snippet.

**Reproduction / Evidence.** Runnable benchmark:
`review/repros/perf/repl_submit_test.go` (`BenchmarkREPLSubmitSequence`), plus
`TestREPLBenchmarkPatternAccumulates` for the benchmark-accumulation shape below.

```bash
go test ./review/repros/perf -run '^$' -bench BenchmarkREPLSubmitSequence \
  -benchtime=1x -benchmem
```

| submissions in one session | batch total time | time/submission | batch alloc | alloc/submission |
| ---: | ---: | ---: | ---: | ---: |
| 10 | 9.4 ms | 0.94 ms | 3.94 MB | 394 KB |
| 20 | 28.4 ms | 1.42 ms | 11.19 MB | 559 KB |
| 40 | 85.1 ms | 2.13 ms | 35.60 MB | 890 KB |

The committed `BenchmarkREPLSubmitSnippet` compounds this: it appends a new
`Snip%d` package on every iteration, so its session grows with `b.N` and the
benchmark measures an ever-growing model rather than a steady-state submission
(see P10).

**Verification result:** reproduced/measured on the current tree; table above from
`BenchmarkREPLSubmitSequence` with `-benchtime=1x`. Per-submission allocations and
time both rise with session length.

**Suggested fix direction.** Avoid rebuilding the transcript document from
scratch for each submission: either keep each submission as its own workspace
document and map offsets across documents, or maintain an incremental transcript
representation (append-only document/rope with offset map) and reanalyze only
the new snippet plus dependents. For the benchmark, submit a snippet that
replaces the same named package (or remove it after each iteration) so iterations
are comparable.

---

### P4. Medium — LSP incremental `didChange` copies the whole document once per content change
**Confidence:** measured/confirmed  
**Locations:** `internal/frontend/lsp/sync.go:42-57, 59-101`,
`internal/syntax/source/lineindex.go:71-87`

**Description.** `DidChange` copies the document once (`append([]byte(nil), ...)`)
and then `contentChanges.apply` allocates a brand-new `out := make([]byte, ...)`
and copies the entire remaining document for every entry in `params.ContentChanges`.
`LineIndex.Splice` also shifts the line-start tail in place for each change. A
multi-cursor edit notification with K changes on an N-byte document therefore
allocates ~K×N bytes and does K line-index shifts, even though only one final
document is needed.

**Reproduction / Evidence.** Runnable benchmark:
`review/repros/perf/lsp_incremental_test.go` (`BenchmarkLSPDidChangeManyChanges`,
200 KiB comment document, 1 vs 100 single-character partial changes).

```bash
go test ./review/repros/perf -run '^$' -bench BenchmarkLSPDidChangeManyChanges \
  -benchtime=1x -benchmem
```

- 1 change: 0.46 ms/op, 658,904 B/op, 382 allocs/op
- 100 changes: 6.45 ms/op, 20,934,088 B/op, 480 allocs/op

The ~20 MB is ~100 × 200 KiB document copies (plus the initial copy).

**Verification result:** reproduced/measured on the current tree with
`-benchtime=1x -benchmem` (observed 658,904 B/op for 1 change and 20,934,088 B/op
for 100 changes).

**Suggested fix direction.** Apply all changes in one pass: map each change to
its offset in the original document (LSP changes are sequential, so track the
running offset delta), sort/splice into a single output buffer of the final size,
and rebuild/splice the line index once. This reduces O(K×N) to O(N + K log K).

---

### P5. Medium — LSP hover/definition/references/rename/signature-help rebuild all document references on every request
**Confidence:** measured/confirmed  
**Locations:** `internal/frontend/lsp/hover.go:32`, `definition.go:21`,
`references.go:68`, `rename.go:127`, `signaturehelp.go:30`,
`internal/frontend/lsp/walk.go:10-14`,
`internal/frontend/lsp/references.go:31-55`

**Description.** Every position query calls `collectRefs(doc.AST, doc.Scope)`,
which invokes `resolve.References` to walk the whole AST and allocate a slice of
all `resolve.Reference` values for the document. Only the reference containing
the cursor offset is used. On a large model document this makes hover and
goto-definition O(document size) per request; the workspace already has a
generation-aware per-document `refIndex` for reverse lookups, but there is no
cached forward reference list reused by these LSP handlers.

**Reproduction / Evidence.** Runnable benchmark:
`review/repros/perf/lsp_hover_test.go` (`BenchmarkLSPHoverLargeDoc`, document with
500 vs 2000 `part ... : Target;` references, hover at the last reference).

```bash
go test ./review/repros/perf -run '^$' -bench BenchmarkLSPHoverLargeDoc \
  -benchtime=1x -benchmem
```

- 500 parts: 1.19 ms/op, 365,144 B/op, 2,065 allocs/op
- 2000 parts: 9.68 ms/op, 1,249,736 B/op, 4,952 allocs/op

Allocations grow with the document's reference count on every hover; on a large
model document the latency is noticeable per mouse move.

**Verification result:** reproduced/measured on the current tree with
`-benchtime=1x -benchmem` (500 parts: 365,144 B/op; 2000 parts: 1,249,736 B/op).

**Suggested fix direction.** Memoize the forward `[]resolve.Reference` list per
document and generation (in `Workspace`/LSP cache, invalidated on document
version change) and locate references by span/offset (e.g. binary search or
offset index) instead of re-walking the AST. Reuse the same cache for completion
or diagnostic paths that call `collectRefs` indirectly.

---

### P6. Medium — MCP session manager retains open REPL sessions for the process lifetime
**Confidence:** confirmed (code + reproducer)  
**Locations:** `internal/frontend/mcp/sessiontools/manager.go:24-34, 72-142, 144-190, 231-236`,
`internal/frontend/mcp/server.go:87-102, 180-190, 344-345`

**Description.** `sessiontools.Manager` stores sessions in a plain
`map[Key]*held` and only removes an entry on explicit `Close`, `CloseAll`, or
server shutdown. `get` auto-creates a default session for any new principal and
`OpenIn` creates named sessions without a cap, idle timeout, or eviction. MCP
transport sessions have a timeout in `internal/frontend/mcp/http.go`, but no
callback closes the sessions owned by that transport; abandoned sessions keep
their full REPL workspace, ASTs, runtime context, held objects and instances
indefinitely. That is unbounded memory growth for a long-lived multi-principal
MCP server.

**Reproduction / Evidence.** Runnable test:
`review/repros/perf/mcp_sessions_test.go` (`TestMCPManagerRetainsAbandonedSessions`).

```bash
go test ./review/repros/perf -run TestMCPManagerRetainsAbandonedSessions -v
```

The test performs 1000 `Use(ctx, "principal-i", "", ...)` calls and observes
`len(Manager.Keys()) == 1000`; all 1000 sessions remain until `CloseAll`/exit.

**Verification result:** reproduced/reproved on the current tree:
`go test ./review/repros/perf -run TestMCPManagerRetainsAbandonedSessions -count=1 -v`
logs `manager retains all 1000 abandoned default sessions` and passes.

**Suggested fix direction.** Add a per-owner and global session bound, idle
expiry based on last use (evicting `held.sess.Clear()`), and close sessions when
the owning MCP transport/session ends or its timeout fires. Expose config or
document the bound.

---

### P7. Low — Sorted child-slice insertion is quadratic for large flat namespaces
**Confidence:** measured/confirmed (quadratic term; wall-clock noisy under load)  
**Locations:** `internal/semantic/symbols/layer.go:197-216`,
`internal/semantic/symbols/index.go:850-859`

**Description.** Every indexed symbol calls `insertSorted(idx.children, parent,
fqn)`, which binary-searches a sorted slice and uses `slices.Insert`, shifting
the tail when declarations are not in sorted leaf-name order. A package with k
flat declarations in arbitrary order performs O(k²) string moves. The repo's own
performance notes mention generated models with scopes reaching 16,000 named
members.

**Reproduction / Evidence.** Runnable benchmark:
`review/repros/perf/symbol_index_test.go` (`BenchmarkIndexAddFlatPackage`,
declarations emitted in reverse name order).

```bash
GOMAXPROCS=1 go test ./review/repros/perf -run '^$' \
  -bench BenchmarkIndexAddFlatPackage -benchtime=5x -count=1 -benchmem
```

1000 members: 3.7 ms/op, 703 KB; 2000: 4.9 ms/op, 1.48 MB; 4000: 8.3 ms/op,
3.05 MB; 8000: 18.5 ms/op, 6.13 MB. Allocations are linear while time grows
faster than linear (constant factor from the quadratic memmove is modest at
these sizes but grows with k²).

**Verification result:** reproduced/measured on the current tree with
`GOMAXPROCS=1 ... -benchtime=5x -count=1`. The quadratic term is visible in the
time trend; wall-clock timing was noisy under concurrent review load, so the
deterministic evidence is the reverse-order declaration pattern plus
`layer.go:197-216` shifting the sorted slice on each insertion.

**Suggested fix direction.** Append children while indexing a document/scope and
sort/merge once per scope (or keep an unsorted slice with a lazily sorted cache
on first read) rather than maintaining a sorted slice via repeated inserts.
This also avoids clearing/re-inserting children on document replacement.

---

### P8. Low — LSP folder `Rescan` clones every held file before comparing bytes
**Confidence:** measured/confirmed  
**Locations:** `internal/frontend/lsp/files.go:338-387`,
`internal/workspace/model/workspace.go:434-439`

**Description.** `Rescan` walks every model file and calls `changedOnDisk`, which
calls `ws.OnDisk(path)`. `OnDisk` does `bytes.Clone(content)` before returning,
so a rescan of an unchanged workspace allocates and copies the entire model
content (once per file) just to compare it with `project.ReadFile(path)`'s fresh
bytes. On large workspaces this is avoidable peak allocation and GC pressure.

**Reproduction / Evidence.** Runnable benchmark:
`review/repros/perf/lsp_rescan_test.go` (`BenchmarkLSPRescanUnchanged`). Command
and expected result are in `review/repros/perf/README.md`.

```bash
go test ./review/repros/perf -run '^$' -bench BenchmarkLSPRescanUnchanged \
  -benchtime=3x -benchmem
```

Observed: 266,145 ns/op, **563,432 B/op**, 100 allocs/op for an unchanged
workspace holding 4 files × 64 KiB = 262,144 bytes of model text. That is
~2.15× the model text, because `Rescan` reads every file and `OnDisk` clones the
held bytes; removing the clone should bring the model-text share near 1×.

**Verification result:** reproduced/measured on the current tree with the command
above.

**Suggested fix direction.** Add a read-only `OnDiskBytes(name)`/`OnDiskEquals`
or compare through a digest stored with the `onDisk` entry without copying;
keep the defensive clone only for the public `OnDisk` API callers that need to
own bytes.

---

### P9. Low — `Workspace.cachedRecords` holds the workspace write lock across parallel disk cache reads
**Confidence:** confirmed static / suspected lock-contention impact  
**Locations:** `internal/workspace/model/batch.go:140-164`

**Description.** `cachedRecords` takes `w.mu.Lock()` and defers unlock, then runs
`ParallelFor(w.workers, ...)` loading and gob-decoding interface records from
disk (`w.records.LoadInterface`). Disk I/O and decoding are independent of the
workspace tables, but all other workspace operations (LSP reads, edits,
diagnostics) are blocked for the duration of the batch's cache reads. For a
large batch over a warm record cache, this serializes the workspace behind I/O.

**Reproduction / Evidence.** A runnable contention repro is not deterministic:
`Workspace.records` is a concrete `*libs.Cache` with no injectable loader, and
timing a real gob/file-cache decode is environment-dependent. Deterministic
static evidence is provided by `review/repros/perf/static_evidence.sh`:

```bash
./review/repros/perf/static_evidence.sh
```

Observed output (P9 section): `internal/workspace/model/batch.go` lines 140-164
show `w.mu.Lock()` on line 143 and `defer w.mu.Unlock()` on line 144 enclosing
the whole `ParallelFor(w.workers, len(inputs), ...)` block (line 153) whose body
calls `w.records.LoadInterface(keys[i])` (line 157). There is no unlock before
the disk/cache reads. Impact on blocking time is suspected from that lock scope
(not independently timed).

**Verification result:** static source inspection verified by running
`./review/repros/perf/static_evidence.sh`; the script runs and prints the lock
scope above. The contention impact is labeled suspected per the confidence line.

**Suggested fix direction.** Compute keys and snapshot the cache pointer/state
under the lock, release the lock before `ParallelFor`, then reacquire to validate
and install accepted records (rechecking `recordAcceptedLocked` under lock as
the commit path already does).

---

### P10. Low — Benchmark quality issues
**Confidence:** confirmed / measured  
**Locations:** `tests/perf/perf_test.go:299-308`; `tests/perf/interchange_bench_test.go:12-40`

- **`BenchmarkREPLSubmitSnippet` accumulates state.** It submits a fresh
  `package Snip%d ...` on every iteration into one session. Because `Submit`
  rebuilds the whole transcript (P3), the benchmark's time/alloc per iteration
  grows with `b.N`, and with the default benchmark duration it can build a very
  large transcript; the measurement is neither steady-state nor a fixed-size
  model. Submit a single package that is replaced (same name) or remove the
  snippet after each iteration.

  **Reproduction / Evidence.** Deterministic pattern test
  `review/repros/perf/repl_submit_test.go`:
  `TestREPLBenchmarkPatternAccumulates` (`go test ./review/repros/perf -run
  TestREPLBenchmarkPatternAccumulates -v`) logs `unique package names grew
  transcript by 380 bytes over 5 submissions` and `same package name transcript
  length: 74 -> 74`. The existing benchmark itself is also runnable:
  `timeout 60s go test ./tests/perf -run '^$' -bench BenchmarkREPLSubmitSnippet
  -benchtime=2x -benchmem` observed `3,989,079,602 ns/op`, `663,441,140 B/op`
  per iteration; `-benchtime=10x` within 90s observed `7,071,656,527 ns/op`,
  `752,133,348 B/op` per iteration (average per-iteration cost rose with `b.N`).
  Source evidence is also printed by `./review/repros/perf/static_evidence.sh`.

- **`BenchmarkAPIJSONInterchangeCycleBindingChain` is impractically large and
  unasserted.** Its 1600-binding case costs ~36 s and ~6.8 GB allocated per write
  (P1), and its 3200-binding case is worse; `go test ./tests/perf -bench .`
  becomes a multi-GB, minutes-long run. The comment says time must grow linearly,
  but a benchmark cannot fail on superlinear time by itself; add a smaller
  benchmark with a reported `B/binding` metric and/or a scaling test/ceiling.

  **Reproduction / Evidence.** Smaller runnable benchmarks in
  `review/repros/perf/api_json_interchange_test.go` (see P1 above) establish the
  same cost curve; the committed benchmark source is printed by
  `./review/repros/perf/static_evidence.sh`. Observed output from the committed
  1600-binding case while running `tests/perf`:
  `BenchmarkAPIJSONInterchangeCycleBindingChain/bindings=1600-16  3  36178378118 ns/op  6814929370 B/op  29114921 allocs/op`;
  our probe at 200 bindings is already 1.19 s / 871.9 MB per write.

- Good: parser/repl benchmarks vary model size, report allocations and derived
  metrics (`B/element`, `ns/step`, `live-B/op`), and the env-gated model
  benchmarks skip with an explicit reason rather than silently passing.

**Verification result for P10:** both runnable benchmark patterns and the
deterministic accumulation test were run on the current tree; the static
evidence script was executed and printed the expected lines.

---

### Positive observations / bounded resources checked

- **Worker/job bounds are present in the major parallel paths:** `Workspace`
  batches use `DefaultWorkers`/`ParallelFor`; `runtime.ExploreWith` caps jobs by
  `min(jobs, runs, MaxExploreJobs=256)`; `analysis` derives jobs from CPUs and a
  512 MiB/job memory budget (`jobs_memory.go`); `stdiorpc` bounds in-flight
  frames and refused-frame queue; solver stderr is bounded to 64 KiB
  (`solve/solver.go:573-610`); MCP HTTP has a default 30-minute session timeout;
  project archive cache is bounded (1 GiB native, 64 MiB wasm) with LRU
  eviction; gRPC parsed-model cache is an LRU and lineages are capped at 4.
- **Allocation-aware code is common and effective in parsing/indexing**:
  keyword interning, cached `SourceFile.Text` copy/line index, singleton
  qualified names, lazy scope member/child indexes above thresholds, no-clone
  `ForEachMember`, shared frozen library overlay, GC-paused snapshot decode.
- **Document/render tree walking** now uses shallow `slices.Clone` for
  `Content.Children()` and memoizes relationship tables/reflections; the
  `docrender` nested-section regression benchmark exists and is meaningful.
- **Runtime event/state paths** use reusable buffers, memoized lowering/graphs
  per `Model`, snapshots via journal, and explicit step/element/instance budgets.
- **Historical persistent caches** that remain global (`libraryGraphNames`,
  `propertyOfCache`, `ancestorCache`, `occurrenceNameCache`, `apiJSON*` tables)
  are keyed by fixed library documents/metaclasses or the shared frozen index and
  are effectively bounded; I did not find an unbounded per-request leak there.

---

## Coverage summary

Inspected production code in: `internal/syntax/{source,lexer,parser,ast,pack}`,
`internal/semantic/{symbols,resolve,semantics,metamodel,identity}`, `internal/check/{passes,edit}`,
`internal/ir/{lower,view,queryplan}`, `internal/exec/{runtime,analysis,solve,sweep}`,
`internal/doc/{docir,docrender,queryexec}`, `internal/translate/{export,convert,rdf,migrate}`,
`internal/workspace/{model,libs,project}`, `internal/frontend/{repl,lsp,grpc,mcp}`,
and benchmark suites under `tests/perf`, `tests/stressmodel`, and package-local
benchmarks.

Profile/measurement performed: `go tool pprof -alloc_space` on interchange
benchmark (50 independent features, 3 iterations); targeted benchmarks for API
JSON, symbol indexing, REPL submissions, LSP didChange/hover, MCP session
retention; timed runs of selected `tests/perf` benchmarks (many were affected by
concurrent full-suite runs; see numbers in finding evidence).

## Commands run (representative)

```bash
go test ./review/repros/perf -run '^$' -bench 'BenchmarkREPLSubmitSequence|BenchmarkLSPDidChangeManyChanges|BenchmarkLSPHoverLargeDoc' -benchtime=1x -benchmem
GOMAXPROCS=1 go test ./review/repros/perf -run '^$' -bench 'BenchmarkIndexAdd' -benchtime=5x -count=1 -benchmem
go test ./review/repros/perf -run '^$' -bench 'BenchmarkAPIJSONInterchangeCycleBindingChain|BenchmarkAPIJSONInterchangeIndependentFeatures' -benchtime=1x -benchmem
go test ./review/repros/perf -run TestMCPManagerRetainsAbandonedSessions -count=1 -v
go test ./review/repros/perf -run TestREPLBenchmarkPatternAccumulates -v
go test ./review/repros/perf -run '^$' -bench BenchmarkLSPRescanUnchanged -benchtime=3x -benchmem
./review/repros/perf/static_evidence.sh
timeout 60s go test ./tests/perf -run '^$' -bench BenchmarkREPLSubmitSnippet -benchtime=2x -benchmem
timeout 90s go test ./tests/perf -run '^$' -bench BenchmarkREPLSubmitSnippet -benchtime=10x -benchmem
go test ./internal/frontend/repl -run '^$' -bench 'BenchmarkLoadModel|BenchmarkDiagnostics' -benchmem -benchtime=3x
go test ./internal/workspace/libs -run '^$' -bench 'ExpandWildcardImports|DecodeSnapshot' -benchmem -benchtime=3x
go test ./review/repros/perf -run '^$' -bench BenchmarkAPIJSONInterchangeIndependentFeatures/features=50 -benchtime=3x -memprofile /tmp/opencode/memind.out
go tool pprof -top -alloc_space -focus=WriteAPIJSONTo -nodecount=60 /tmp/opencode/memind.out
```
