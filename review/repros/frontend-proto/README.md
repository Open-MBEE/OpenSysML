# Frontend protocol reproducers

Run from the repository root. Every reproducer asserts the corrected behavior,
so the package and scripts are expected to report failures / wrong output that
evidence `review/reports/frontend-proto.md`.

## All Go probe tests

```bash
go test -count=1 -v ./review/repros/frontend-proto
```

| Test file | Test | Finding | Expected wrong output (current behavior) |
|---|---|---|---|
| `grpc_probe_test.go` | `TestCanceledEvaluateStillRuns` | 2 | Pre-cancelled `Evaluate` returns `result:{int_value:2}`. |
| `grpc_probe_test.go` | `TestCanceledGetSymbolStillAnswers` | 2 | Pre-cancelled `GetSymbol` returns symbol `P::A`. |
| `grpc_probe_test.go` | `TestCanceledGetDiagnosticsAndApplyEditsStillRun` | 2 | Pre-cancelled `GetDiagnostics`/`ApplyEdits` return success. |
| `grpc_probe_test.go` | `TestCanceledListEnginesStillAnswers` | 2 | Pre-cancelled `ListEngines` returns 7 engines. |
| `grpc_probe_test.go` | `TestImportDataDeadlineMapsToCanceled` | 3 | `code=canceled err=canceled: context deadline exceeded`. |
| `grpc_probe_test.go` | `TestSelfCheckDeadlineMapsToCanceled` | 3 | `SelfCheck deadline error: code=canceled ...`. |
| `sweep_frame_probe_test.go` | `TestRunSweepRenumbersCoordinateFrameInstanceID` | 4 | Frame `instance_id=2` repeats across rows and is absent from `response.instances [1 3 4 6]`. |
| `lsp_probe_test.go` | `TestCancelRequestDoesNotStopCustomHandler` | 5 | Cancelled `importDiagram` keeps blocking the next request and answers handler error code `0` (`not a draw.io file: the file is empty`) instead of `-32800`. |
| `lsp_probe_test.go` | `TestLSPInvalidRequestErrorCode` | 6 | Rename and importDiagram validation replies use error code `0` and message leaks `"JSON-RPC invalid params: ..."`. |
| `lsp_probe_test.go` | `TestLSPNotebookCellUnsupportedRequestAnswersNull` | 7 | `foldingRange` on a cell answers `result:<nil>` with no error. |
| `protoconv_probe_test.go` | `TestBigIntAcceptsPlusAndLeadingZeros` | 8 | `big_int_value "+7"`, `"007"`, `"00"` accepted. |
| `protoconv_probe_test.go` | `TestRationalAcceptsPlusAndLeadingZeros` | 8 | `Rational +1/3`, `1/03`, `01/03` accepted. |
| `lsp_probe_test.go` | `TestInitializeNilDoesNotPanic` | 9 | `Initialize(ctx, nil)` panics with nil-pointer dereference. |
| `debug_sessions_probe_test.go` | `TestDebugSessionsAccumulateWithoutBound` | 10 | All 16 started debug sessions remain live simultaneously. |
| `principal_isolation_probe_test.go` | `TestPrincipalsShareCacheAndHeldObjects` | 11 | Alice and Bob get the same model hash and Bob reads Alice's held object #1. |
| `race_probe_test.go` | `TestConcurrentMetaobjectAndLookupRace` | 1 | Stress probe for the unsynchronised `SymbolContext`; run with `-race` where the toolchain supports it (see static script below). |

## Static deterministic probes

```bash
python3 review/repros/frontend-proto/static_finding1_symbolcontext.py; echo exit=$?
python3 review/repros/frontend-proto/static_finding2_lockwaits.py; echo exit=$?
```

- `static_finding1_symbolcontext.py` (finding 1, race-detector-independent evidence):
  prints the `Context.Lock` contract, shows `ElementIdentity`/`ResolveElement` bodies
  contain no `sc.Lock`, lists 10 unprotected shared-context call sites in
  `internal/frontend/grpc`, then exits `1` with
  `FAIL/FINDINGS: 10 unprotected shared SymbolContext use(s) found`.
- `static_finding2_lockwaits.py` (finding 2's lock-wait subclaim): shows
  `heldObjects.lock(ctx)` (`objects.go:124`) and `symbolfacts.Context.Lock`
  (`facts.go:48`) use plain `mu.Lock()` with no `ctx.Done()` select, lists the seven
  `held.lock(ctx)` call sites, then exits `1` with
  `FAIL/FINDINGS: 2 non-context-aware lock(s) found`.

## Notes on infeasibility

`go test -race -pgo=off ./review/repros/frontend-proto` cannot link in this container
(Go 1.27.5 linux/amd64, gcc 16.2.1: undefined `__tsan_*` relocations), so finding 1 is
verified statically by `static_finding1_symbolcontext.py` and the non-race stress probe;
the `-race` command is expected to report a data race on a race-capable toolchain.
