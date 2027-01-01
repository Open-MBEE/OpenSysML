# Review report: Workspace and standard library (`internal/workspace/**`)

All behavioral reproducers live in `review/repros/workspace/` and run with
`go test ./review/repros/workspace -v`; the static-evidence observations run
with `bash review/repros/workspace/static_evidence.sh`. The reproducer README
lists each test's exact command and expected failure line.

## Findings

### 1. Medium — `project.Bundle` silently drops symlinked model files and fails on a symlinked project directory

- **Severity:** Medium
- **Confidence:** confirmed
- **Location:** `internal/workspace/project/bundle.go:174-207` (`modelMembers`), specifically `filepath.WalkDir` at `:176` and `!d.Type().IsRegular()` at `:193`
- **What / why it matters:** `Bundle` walks a project with `filepath.WalkDir`, which does not follow symlinks at all: `d.Type().IsRegular()` is false for a symlinked file, so a symlinked `.sysml`/`.kerml` file is silently omitted from the generated archive (no error, no note). The directory loader `ModelFiles`/`Expand` and `Interchange.Files` deliberately follow symlinked files and directories (`project/project.go:212-248`, `project/interchange.go:105-118`: "Symlinked directories are walked — a project may keep a shared library as a link"). Bundling a project therefore produces an archive that no longer contains everything the project loads, silently changing the project's meaning. The same cause makes `Bundle(dir)` fail confusingly when `dir` itself is a symlink to a project directory: `WalkDir` sees the root as a symlink, descends into nothing, emits an archive holding only `.meta.json`, and `ParseArchive` rejects it with `no .project.json at the top level of the archive` even though `ReadInterchange` succeeded through the link. The stricter `recordedMembers` path (`bundle.go:141-168`) rejects links with an error naming the file; `modelMembers` chooses neither to include nor to report them.
- **Reproduction:** `review/repros/workspace/bundle_symlinks_test.go` (two tests):
  - `go test ./review/repros/workspace -run '^TestBundleDoesNotSilentlyDropASymlinkedModelFile$' -v`
  - `go test ./review/repros/workspace -run '^TestBundleFollowsASymlinkedProjectDirectory$' -v`
- **Expected failing output:**
  ```
  --- FAIL: TestBundleDoesNotSilentlyDropASymlinkedModelFile
      Bundle silently omitted the symlinked model file Linked.sysml: archive members are [.meta.json .project.json Own.sysml]
  --- FAIL: TestBundleFollowsASymlinkedProjectDirectory
      Bundle of a symlinked project directory failed: no .project.json at the top level of the archive
  ```
  In the first case `project.ModelFiles(proj)` returns `[proj/Linked.sysml]` (it follows the link), while `Bundle` omits it.
- **Verification:** ran both tests individually on the current tree; both FAIL with the outputs above (confirmed).
- **Suggested fix:** Resolve the root directory with `filepath.EvalSymlinks` before walking, and define one explicit policy for symlinked entries under the project: either follow links whose targets stay inside the project (matching `project.walk`) and include them, or reject any symlink with an error naming it (as `recordedMembers` already does at `bundle.go:157-161`) — never silently skip it. Add tests for a symlinked model file, a symlinked subdirectory, and a symlinked project root.

### 2. Medium — Cached library and archive sources return internal byte slices, so a caller's mutation corrupts shared process state

- **Severity:** Medium
- **Confidence:** confirmed
- **Location:** `internal/workspace/libs/snapshotsource.go:40-45` (`snapshotSource.Read` returns `f.content`); `internal/workspace/project/archive.go:507-512` (`Archive.Read` returns `a.members[member]`); exposed through `internal/workspace/project/read.go:29-31` (`ReadFile` on an archive member) and `libs.SharedLibrary` (`internal/workspace/libs/shared.go:38-53`)
- **What / why it matters:** Two cached byte sources hand out their stored slice instead of a copy. `snapshotSource` holds the bytes the whole shared library index (and all its spans) was built from, is shared by every model in the process through `SharedLibrary`, and seals the set; a caller that edits the slice returned by `Read` changes the text every later `Read`/`Text`/workspace sees, and the served bytes no longer match the index's spans. Likewise `Archive.Read` returns the cached member slice of the process-wide archive cache (`project/archive.go:577-634`), so `project.ReadFile("x.kpar/M.sysml")` returning that slice lets one consumer's in-place edit corrupt every later load of the same archive member (`openCached` keeps serving the corrupted bytes). Other `Source` implementations (`embedSource`, `dirSource`) return freshly read/copied bytes, so the aliasing is an inconsistency of the cached implementations.
- **Reproduction:** `review/repros/workspace/snapshot_source_alias_test.go` and `archive_read_alias_test.go`:
  - `go test ./review/repros/workspace -run '^TestSharedLibrarySourceReadOwnsItsBytes$' -v`
  - `go test ./review/repros/workspace -run '^TestArchiveMemberReadOwnsItsBytes$' -v`
- **Expected failing output:**
  ```
  --- FAIL: TestSharedLibrarySourceReadOwnsItsBytes
      SharedLibrary source.Read returned an internal slice: after mutating the first result, re-read is "Xackage Lib { part def A; }\n", want "package Lib { part def A; }\n"
  --- FAIL: TestArchiveMemberReadOwnsItsBytes
      ReadFile returned the cached archive member slice: after mutating the first result, second read is "Xackage P { part def A; }\n", want "package P { part def A; }\n"
  ```
- **Verification:** ran both tests individually on the current tree; both FAIL with the outputs above (confirmed).
- **Suggested fix:** `snapshotSource.Read` should return `bytes.Clone(f.content)` (or `append([]byte(nil), ...)`), and `Archive.Read` should return a copy as well (or `ReadFile` should clone before returning). Add regression tests asserting that mutating a returned read does not change the next read for both shared sources. (The same pattern should be audited in any other cache-backed `Source` added later.)

### 3. Medium — `Workspace.HighlightTokens` silently drops all reference tokens for a document held as its interface record

- **Severity:** Medium
- **Confidence:** confirmed
- **Location:** `internal/workspace/model/highlight.go:15-30`
- **What / why it matters:** Unlike every other body-reading workspace API (`ReferencesTo`/`NameReferencesTo` hydrate at `refindex.go:84-85`, `Views`/`AllViews` hydrate at `render.go:58-68`, `RenderView` hydrates at `render.go:248-251`, `ApplyEdit` at `edit.go:73`), `HighlightTokens` passes the recorded document's `AST` (which is `nil`) straight to `highlight.Tokens`, which therefore emits lexical and declaration tokens only; all reference tokens written in the document's body are missing. A client requesting semantic tokens for an indexed closed/recorded document sees highlights disappear for every reference, while the loaded document has them. The same function also passes `name` (possibly a library URI path converted to the forward-slash form) to `queryLocked(name, ...)` instead of `doc.Name`, so a library document reached by an alternate spelling owns its resolver queries under a name that is not the indexed document.
- **Reproduction:** `review/repros/workspace/highlight_recorded_test.go`:
  - `go test ./review/repros/workspace -run '^TestHighlightTokensAgreeOnRecordedDocument$' -v`
- **Expected failing output:**
  ```
  --- FAIL: TestHighlightTokensAgreeOnRecordedDocument
      recorded document highlighted 10 tokens, loaded document 12 token(s):
       got: [... {{41 4} keyword unknown} {{46 1} variable declaration}]
      want: [... {{38 1} class unknown} {{41 4} keyword unknown} {{46 1} variable declaration} {{50 1} class unknown}]
  ```
  The two missing tokens are the `class` reference tokens for `A` in `part def B :> A` and `part b : A`.
- **Verification:** ran on the current tree; FAILS with the output above (confirmed; exact token dump is in the test output).
- **Suggested fix:** Hydrate the recorded document first, as `ReferencesTo`/`Views`/`RenderView` do (holding the write lock for the whole lookup so content and tokens stay paired), or explicitly return a `NeedsHydration` error/empty result instead of a partial answer; the existing `HighlightTokens` signature returns no error, so current callers (LSP `semanticTokens`) expect a complete answer and hydration matches the other readers. Pass `doc.Name` to `queryLocked`. Add a cold/warm token-equality test analogous to the existing `allviews_test.go` recorded test.

### 4. Low — `Workspace.DocumentNames` and `OpenNames` return Go map iteration order, making workspace-symbol and diagnostics ordering nondeterministic

- **Severity:** Low
- **Confidence:** confirmed
- **Location:** `internal/workspace/model/workspace.go:460-468` (`OpenNames`) and `:914-922` (`DocumentNames`)
- **What / why it matters:** Both functions iterate `w.open` / `w.docs` maps without sorting. Go randomizes map iteration, so successive calls with the same workspace return different rotations of the same names. `internal/frontend/lsp/symbols.go:80` (`workspace/symbol`) walks `DocumentNames()` to emit `SymbolInformation` in that order, so a client's symbol list can reorder between identical requests; `files.go:519,561,657` and `conformance.go:216` publish per-document results in the same unstable order. The `names_test.go` test sorts the result itself, so it never catches the nondeterminism. (AGENTS.md §11.1: "Map iteration is not an order.")
- **Reproduction:** `review/repros/workspace/document_names_order_test.go`:
  - `go test ./review/repros/workspace -run '^TestWorkspaceNamesHaveAStableOrder$' -v`
- **Expected failing output (rotation varies per run):**
  ```
  --- FAIL: TestWorkspaceNamesHaveAStableOrder
      DocumentNames() = [f4.sysml f5.sysml f0.sysml f1.sysml f2.sysml f3.sysml], want sorted [f0.sysml f1.sysml f2.sysml f3.sysml f4.sysml f5.sysml] (call 0)
  ```
  The test checks 100 successive calls, so a sorted permutation on one call cannot mask the nondeterminism. An earlier standalone probe over 50 calls observed all 6 cyclic rotations (each 5–16 times).
- **Verification:** ran on the current tree multiple times; FAILS every time with rotated orders (confirmed).
- **Suggested fix:** Return `slices.Sorted(maps.Keys(...))` from both methods (imports `maps`/`slices` are already used in `workspace.go`). If any caller wants insertion/open order instead, give that separate state; do not expose map order. Update `names_test.go` to assert sorted order without sorting the result.

### 5. Low — `Workspace.sourceText` re-reads non-snapshot library files on every call (no per-workspace text cache)

- **Severity:** Low (performance; production `NewWorkspace` uses `snapshotSource`, which `libs.Text` special-cases and caches internally, so the cost is seen with `NewWorkspaceWithIndex(... WithLibrarySource(non-snapshot))` and custom consumers of the package)
- **Confidence:** confirmed
- **Location:** `internal/workspace/model/render.go:399-404` (`sourceText` calls `libs.Text(w.libSource)` on each invocation); `internal/workspace/libs/text.go:11-19` (only `*snapshotSource` reuses its cache; every other source constructs a new `libraryText`)
- **What / why it matters:** `sourceText()` is called from `sharedLocked` (every analysis), `resolverOver`/`sem.setSourceText`, `batch` preparation, `rendererLocked` (every view render) and `Reading.TextAt`. For any `libs.Source` that is not the sealed `*snapshotSource` (e.g. a caller passing a directory source through `WithLibrarySource`, as `lineage.go`/custom integrations can), each call creates a brand-new `libraryText` whose `files` map starts empty; any span lookup then re-opens and re-reads the library file from the source instead of serving the bytes once read. The comment on `libraryText` ("Each file is read once") is true only within one `Text` lookup.
- **Reproduction:** `review/repros/workspace/source_text_rereads_test.go`:
  - `go test ./review/repros/workspace -run '^TestSourceTextReadsLibraryFileOnce$' -v`
- **Expected failing output:**
  ```
  --- FAIL: TestSourceTextReadsLibraryFileOnce
      library source was read 5 times for 5 reads of one document, want it read once and cached
  ```
  A counting `libs.Source` passed via `WithLibrarySource` is read once per `Reading.TextAt`; 5 reads of the same `lib.sysml` caused 5 source reads.
- **Verification:** ran on the current tree; FAILS with the output above (confirmed).
- **Suggested fix:** Cache the `source.Lookup` once per `Workspace` alongside `libSource` (e.g. initialize it in `NewWorkspaceWithIndex`/`WithLibrarySource` or lazily behind the workspace lock; `libs.Text` for snapshot sources already returns a stable closure), or have `libs.Text` memoize per `Source` value. This also avoids repeated disk reads in rendering-related workspace calls.

### 6. Low — `WorkspaceFindings` returns its cached slice directly, so a caller's edit changes later answers

- **Severity:** Low
- **Confidence:** confirmed
- **Location:** `internal/workspace/model/findings.go:14-34` (returns `w.findings` at `:18` and `:33`)
- **What / why it matters:** `WorkspaceFindings` computes duplicate-library findings once per workspace generation and caches the slice in `w.findings`. It returns that cached slice itself rather than a copy. A caller that modifies a returned `Finding` (for example updating `Diagnostic.Message` or sorting the slice) mutates the cache for every later caller until the workspace generation changes, even though the method presents itself as a read-only query. Other workspace read surfaces copy their results (`LookupQualified` copies at `workspace.go:758-759`, `LookupQualified` returns a new slice; `Document` snapshots are immutable).
- **Reproduction:** `review/repros/workspace/findings_alias_test.go`:
  - `go test ./review/repros/workspace -run '^TestWorkspaceFindingsDoesNotExposeItsCache$' -v`
- **Expected failing output:**
  ```
  --- FAIL: TestWorkspaceFindingsDoesNotExposeItsCache
      WorkspaceFindings returned its cached slice: after mutating the first result, second call reports "tampered", want "library package Shapes is declared both here and in vendor/a/Shapes.sysml; ..."
  ```
- **Verification:** ran on the current tree; FAILS with the output above (confirmed).
- **Suggested fix:** Return a copy of the cached slice on every call (e.g. `slices.Clone(w.findings)` after building/refreshing; clone the slice at both return sites or cache an immutable slice and clone before returning). Add a regression test asserting a caller's mutation is not visible to the next call.

### 7. Info — `internal/workspace/dataimport` and `internal/workspace/selfcheck` have no package-local tests

- **Severity:** Info
- **Confidence:** confirmed
- **Location:** `internal/workspace/dataimport/`, `internal/workspace/selfcheck/` (both contain production code only)
- **What / why it matters:** Both packages have no `*_test.go` files. Their behavior is exercised only indirectly through `cmd/sysml`, REPL, and gRPC integration tests, so package-level contracts (malformed mapping handling, nil/unusual callbacks, rule-package collection edge cases, path formatting) have no fast unit coverage and changes can regress them without a failing package test.
- **Reproduction:** static evidence; no behavioral reproducer is applicable because the defect is the absence of tests. Exact deterministic command:
  ```
  bash review/repros/workspace/static_evidence.sh
  ```
  (or `find internal/workspace/dataimport internal/workspace/selfcheck -name '*_test.go' -print; go test ./internal/workspace/dataimport ./internal/workspace/selfcheck`).
- **Expected output:**
  ```
  ?   github.com/Open-MBEE/OpenSysML/internal/workspace/dataimport  [no test files]
  ?   github.com/Open-MBEE/OpenSysML/internal/workspace/selfcheck   [no test files]
  ```
- **Verification:** ran `find` and `go test` on the current tree; no files found and both packages report `[no test files]` (confirmed).
- **Suggested fix:** Add package-local unit tests covering the parsing/lowering edge cases in `dataimport` and constraint/rule-package collection in `selfcheck`, in addition to the existing integration tests.

### 8. Info — `Workspace.changes` and `Workspace.stamps` entries are never deleted when a document is removed

- **Severity:** Info (tiny unbounded per-path memory retention in a long-lived LSP/REPL process)
- **Confidence:** confirmed
- **Location:** `internal/workspace/model/workspace.go:524-532` (`removeLocked` deletes `w.docs`, `w.diagCache` via invalidation, etc., but not `w.changes`/`w.stamps`); maps declared at `workspace.go:32,53`; insertion at `:409,509,527,716`
- **What / why it matters:** Every path ever installed/removed keeps an entry in `w.changes` (change counter) and every analyzed path keeps an entry in `w.stamps` until the workspace is destroyed. Over a long-lived editor session watching/opening many temporary files or renamed paths, these maps grow monotonically; the entries are small but there is no bound or eviction.
- **Reproduction:** static evidence (the maps are unexported, so a behavioral reproducer would require adding a test inside `internal/workspace/model`, which this read-only review does not modify). Exact deterministic command/output:
  ```
  bash review/repros/workspace/static_evidence.sh
  ```
  `sed -n '524,532p' internal/workspace/model/workspace.go` prints:
  ```
  func (w *Workspace) removeLocked(name string) {
      delete(w.docs, name)
      w.changes[name]++
      w.index.RemoveDocument(name)
      w.releaseStandInLocked(name)
      w.restoreLocked(name)
      w.invalidateLocked(name)
  }
  ```
  and `grep -n 'w\.changes\|w\.stamps' internal/workspace/model/workspace.go` shows only insertions (`w.changes[name]++`, `w.stamps[name] = w.analyses`) and reads; no `delete` of either map key.
- **Verification:** ran `static_evidence.sh` on the current tree; output matches above (confirmed by inspection).
- **Suggested fix:** Delete `w.changes[name]`/`w.stamps[name]` in `removeLocked` (after any logic that needs the incremented change count, such as bumping `w.changes[name]++` or a monotonic tombstone if a later batch must detect removal; if a removed name must stay distinguishable from never-seen for `reserveBatch`, retain only a compact generation counter rather than forever-growing maps). Add a package test asserting maps return to their baseline size after opening and removing documents.

### 9. Info — `libs.Loader.RequireResolved` is never set by production loaders

- **Severity:** Info
- **Confidence:** confirmed
- **Location:** `internal/workspace/libs/loader.go:31-34` (field), `:284` (only check); set only in `internal/workspace/libs/loader_cache_test.go:231,240`
- **What / why it matters:** The field exists to prevent caching a library record built in an index where a declared specialization target did not resolve ("its key does not describe the index a record was built in"). Production `NewLoader` call sites (`load.go:29`, `shared.go`, `snapshot.go:53`, `snapshot.go:148`) never set `RequireResolved`, so the guard is dormant outside one unit test. Any production use of the persistent library cache (currently `LoadInto`, used by `tests/suggest` and exported for consumers) can store an incomplete record whose later restore on a different index lacks that edge. It is a latent correctness hazard in the exported loader API rather than an observed failure on the current bundled-library path (the bundled snapshot/load paths use `cache == nil` or the full bundled set).
- **Reproduction:** static evidence; this is a configuration/usage fact rather than a runtime behavior with an external repro. Deterministic command:
  ```
  bash review/repros/workspace/static_evidence.sh
  ```
  (or `grep -rn 'RequireResolved' internal/workspace/libs --include='*.go'`).
- **Expected output:**
  ```
  internal/workspace/libs/loader.go:31:	// RequireResolved makes LoadAll cache no document with an unresolved
  internal/workspace/libs/loader.go:34:	RequireResolved bool
  internal/workspace/libs/loader.go:284:		if l.RequireResolved && !b.resolved {
  internal/workspace/libs/loader_cache_test.go:231:func TestLoaderRequireResolvedSkipsUnresolvedRecord(t *testing.T) {
  internal/workspace/libs/loader_cache_test.go:240:	ld.RequireResolved = true
  ```
- **Verification:** ran `static_evidence.sh` on the current tree; output matches above (confirmed by inspection).
- **Suggested fix:** Decide whether the guard is needed: either enable it on production cache-backed loads that share an index with workspace declarations, or remove the field and its test branch if library records are guaranteed self-contained. If kept, cover the external/workspace-resolution case with a test that uses a production loader configuration.

## Coverage summary

**Examined (read in full):**
- `internal/workspace/libs/**` production files: `source.go`, `loader.go`, `cache.go`, `snapshot.go`, `snapshotsource.go`, `shared.go`, `archive_source.go`, `provenance.go`, `record.go`, `modelrecord.go`, `interface.go`, `load.go`, `buildid.go`, `linkerid.go`, `recordenv.go`, `text.go`, `members.go`, `model_files.go`, `errata/errata.go`, plus embedded-snapshot build files and stdlib conformance/provenance tests (`stdlib_conformance_test.go`, `bundled_test.go`, `shared_source_test.go`, `provenance_test.go`, `archive_source_test.go`, etc.).
- `internal/workspace/project/**`: `project.go`, `workspace.go`, `discovery.go`, `deps.go`, `interchange.go`, `archive.go`, `bundle.go`, `constraint.go`, `read.go`, archive-cache build files.
- `internal/workspace/model/**`: `workspace.go`, `document.go`, `batch.go`, `hydrate.go`, `record.go`, `edit.go`, `refindex.go`, `dependencies.go`, `reading.go`, `detached.go`, `render.go`, `highlight.go`, `identity.go`, `metadata.go`, `docquery.go`, `library_version.go`, `scope_names.go`, `selection.go`, `findings.go`, `member_summary.go`, `editor_facts.go`, `documentation.go`, `debounce.go`, `linediff.go`.
- `internal/workspace/notebook/**`, `dataimport/dataimport.go`, `envvar/envvar.go`, `modeldoc/modeldoc.go`, `modelrt/modelrt.go`, `selfcheck/selfcheck.go`.
- Tests reviewed for shape/coverage: `internal/workspace/**/*_test.go` (notably `loader_cache_test.go`, `loader_parallel_test.go`, `cache_test.go`, `snapshot_test.go`, `modelrecord_test.go`, `hydrate_test.go`, `library_version_test.go`, `document_snapshot_test.go`, `allviews_test.go`, `batch_test.go`, `project/*_test.go`, `notebook/*_test.go`), `tests/model/interface_record*.go`, `tests/reposync/*`, `tests/identity/*`, `tests/testdata/workspace/library_declared_twice`, and `docs/internals/interface-records.md`.

**Commands run:**
- `go test ./internal/workspace/...` — all packages pass (`libs` 329.8s, `model` 292.6s; `dataimport` and `selfcheck` report `[no test files]`).
- `go vet ./internal/workspace/...` — clean.
- `go test -count=1 -short ./tests/reposync ./tests/identity ./tests/kpar` — all pass.
- `go test ./review/repros/workspace -v` — the 8 reproducer tests above fail against the current tree (as intended); each was also run individually and verified to fail with its documented output.
- `bash review/repros/workspace/static_evidence.sh` — verified deterministic output for informative findings 7–9.

**Positive observations:**
- Standard-library loading has strong provenance and conformance coverage: the published-vs-bundled errata overlay is pinned byte-for-byte (`bundled_test.go`), the embedded snapshot is checked for staleness/format/CRC/determinism (`snapshot_test.go`), concurrent `LoadAll` is compared against serial load, cache hit/restore equivalence and provenance invalidation are extensively tested, and `TestStdlibConformance` passes with an empty known-failures allowlist.
- Path safety is carefully implemented for library directory reads (`dirSource.Read` uses `os.OpenRoot` plus symlink resolution and `filepath.IsLocal`), archive member paths (`normalizeMemberPath` rejects `..`, absolute, drive/colon, backslash, empty segments), `Unbundle` (`O_EXCL` + `confinedTo`), and bundle metadata (`recordedMembers` rejects links escaping the directory). No path-traversal defect was found in these paths.
- The interface-record design (`workspace.go`, `hydrate.go`, `record.go`, `interface.go`, `provenance.go`) is coherent, with provenance-based invalidation and unusually thorough differential tests; the only gap found is `HighlightTokens` not joining the other body readers in hydrating.
- Archive ZIP reading bounds memory (declared and actual member sizes, cumulative cap, duplicate-name rejection, checksum verification) and the archive cache is byte-bounded with LRU eviction; cache writes are atomic with temp files and cross-process-safe rename semantics.
