# Reproducers: user-facing frontend surfaces

Every reproducer demonstrates a confirmed defect from `review/reports/frontend-cli.md`.
Run from the repository root.

## Go reproducer suite (findings 1–7 and 9)

```bash
go test ./review/repros/frontend-cli -v -count=1
```

Expected: the suite FAILS; each failing test prints the wrong output / leak / hang.
Current observed failures:

| Test | Report finding | Expected failing output |
|---|---|---|
| `TestReplayScheduleReadsFileOutsideWorkspaceRoot` | 1 | `%replay` / `%schedule replay:<path>` leaks `line 1 "TOPSECRET first line"` from a file outside the workspace root |
| `TestReplCommandRelativePathResolvesAgainstWorkspaceRoot` | 2 | `%load model.sysml`, `%save out.sysml`, `%check-witness witness` resolve to the package cwd and are refused as outside the workspace root |
| `TestCloseRefusesQueuedUse` | 3 | `a queued Use ran after Close was called` |
| `TestUseStopsWaitingWhenContextIsCanceled` | 4 | `Use kept waiting after its context was canceled` |
| `TestEngineEvaluateHonorsCanceledContext` | 5 | `Evaluate with canceled context returned a result: {"result":{"intValue":"7"}}` |
| `TestCoreCallHonorsCanceledContext` | 5 | `core ParseSources with canceled context returned a result: {"modelHash":...}` |
| `TestStdioRPCServeReturnsOnContextCancel` | 6 | `Serve stayed blocked after its context was canceled with input still open` |
| `TestJSONRPCServeReturnsOnContextCancel` | 6 | `jsonrpc.Serve stayed blocked after its context was canceled with input still open` |
| `TestSessionEngineRegistryReadsManifestEnvironment` | 7 | `engines.Default() ... ignores OPENSYSML_TOOLS` |
| `TestSarifSortResultsIsDeterministicAcrossInputOrder` | 9 | `input order changed output: first "alpha" vs "beta"` |

## `cmd/sysml-mcp` engine-environment reproducer (finding 7)

```bash
./review/repros/frontend-cli/repro_mcp_engines.sh
```

Builds an overlay probe test into `cmd/sysml-mcp` without modifying tracked files.
Expected: `go test` FAILS with `session engine registry lacks tool:MyTool from OPENSYSML_TOOLS`
(exit status 1).

## CLI silent-ignore reproducer (finding 8)

```bash
./review/repros/frontend-cli/repro_cli_silent_ignore.sh
```

Builds `cmd/sysml` into a temporary directory and runs four conflicting flag combinations.
Expected: all four print `BUG: ...` and the script exits 1:

- `sysml -html-default-css -bundle .` -> exit 0, prints 4632 bytes of CSS, ignores `-bundle`
- `sysml -metamodel-table -compile X` -> exit 0, prints 152345 bytes of JSON, ignores `-compile`
- `sysml -html-default-css -import-diagram /nonexistent.drawio` -> exit 0, prints CSS, ignores `-import-diagram`
- `sysml -bundle DIR -list views` -> enters the bundle branch (`cannot bundle ... not a project`), ignores `-list`
