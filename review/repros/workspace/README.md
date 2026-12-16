# Workspace / standard-library reproducers

Run from the repository root:

    go test ./review/repros/workspace -v
    bash review/repros/workspace/static_evidence.sh

Each test below asserts the *correct* behavior and currently **fails** on the
defect it names. Every command is runnable from the repository root.

## Behavioral reproducers (`go test`)

Run all of them:

    go test ./review/repros/workspace -v

Expected result: all 8 tests FAIL (`FAIL github.com/Open-MBEE/OpenSysML/review/repros/workspace`).

1. **Finding 1 — symlinked files/directories in `project.Bundle`**
   - `go test ./review/repros/workspace -run '^TestBundleDoesNotSilentlyDropASymlinkedModelFile$' -v`
     - Expected failure: `Bundle silently omitted the symlinked model file Linked.sysml: archive members are [.meta.json .project.json Own.sysml]` (while `ModelFiles` includes `Linked.sysml`).
   - `go test ./review/repros/workspace -run '^TestBundleFollowsASymlinkedProjectDirectory$' -v`
     - Expected failure: `Bundle of a symlinked project directory failed: no .project.json at the top level of the archive`.

2. **Finding 2 — cached library/archive sources return internal slices**
   - `go test ./review/repros/workspace -run '^TestSharedLibrarySourceReadOwnsItsBytes$' -v`
     - Expected failure: `SharedLibrary source.Read returned an internal slice: after mutating the first result, re-read is "Xackage Lib { part def A; }\n", want "package Lib { part def A; }\n"`.
   - `go test ./review/repros/workspace -run '^TestArchiveMemberReadOwnsItsBytes$' -v`
     - Expected failure: `ReadFile returned the cached archive member slice: after mutating the first result, second read is "Xackage P { part def A; }\n", want "package P { part def A; }\n"`.

3. **Finding 3 — `Workspace.HighlightTokens` on a recorded document**
   - `go test ./review/repros/workspace -run '^TestHighlightTokensAgreeOnRecordedDocument$' -v`
     - Expected failure: `recorded document highlighted 10 tokens, loaded document 12 token(s)`, with the missing tokens at offsets 38 and 50 (the two `A` references).

4. **Finding 4 — `DocumentNames()` / `OpenNames()` map order**
   - `go test ./review/repros/workspace -run '^TestWorkspaceNamesHaveAStableOrder$' -v`
     - Expected failure: `DocumentNames() = [f4.sysml f5.sysml f0.sysml f1.sysml f2.sysml f3.sysml], want sorted [f0.sysml ... f5.sysml]` (rotation varies per run; the loop over 100 calls makes the failure reliable).

5. **Finding 5 — `sourceText` re-reads non-snapshot library files**
   - `go test ./review/repros/workspace -run '^TestSourceTextReadsLibraryFileOnce$' -v`
     - Expected failure: `library source was read 5 times for 5 reads of one document, want it read once and cached`.

6. **Finding 6 — `WorkspaceFindings` returns its cached slice**
   - `go test ./review/repros/workspace -run '^TestWorkspaceFindingsDoesNotExposeItsCache$' -v`
     - Expected failure: `WorkspaceFindings returned its cached slice: after mutating the first result, second call reports "tampered", want "library package Shapes is declared both here and in vendor/a/Shapes.sysml; ..."`.

## Static evidence (informational findings 7-9)

    bash review/repros/workspace/static_evidence.sh

Expected output (deterministic):

- Finding 7: `find` prints no files and `go test` prints `[no test files]` for
  both `internal/workspace/dataimport` and `internal/workspace/selfcheck`.
- Finding 8: prints `removeLocked` (`workspace.go:524-532`) and all
  `w.changes`/`w.stamps` uses; only insertions and `delete(w.docs, name)` /
  `delete(w.diagCache, ...)` appear — no `delete(w.changes, ...)` or
  `delete(w.stamps, ...)`.
- Finding 9: `grep` prints `RequireResolved` only in `loader.go:34`, `:284`
  and the single test `loader_cache_test.go:231,240`; no production caller sets
  it.
