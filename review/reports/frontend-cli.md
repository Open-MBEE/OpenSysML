# Review report: user-facing frontend surfaces (REPL, MCP, Jupyter, CLI, transports)

Scope reviewed: `internal/frontend/{repl,mcp,jupyter,usage,report,engine,core,combined,buildinfo,guard,symbolfacts,jsonrpc,stdiorpc,syntax}`, `cmd/sysml/**`, `cmd/sysml-mcp/**`, plus tests and docs for these surfaces. Language bindings are out of scope.

Baseline: the package tests for all in-scope frontend packages pass (`go test ./internal/frontend/jsonrpc ./internal/frontend/stdiorpc ./internal/frontend/guard ./internal/frontend/mcp/... ./internal/frontend/jupyter ./internal/frontend/usage ./internal/frontend/core ./internal/frontend/buildinfo ./internal/frontend/combined ./internal/frontend/syntax ./internal/frontend/symbolfacts ./internal/frontend/report/...`). I also built `cmd/sysml` and probed `cmd/sysml-mcp`'s `sessionFactory`. All reproducers are in `review/repros/frontend-cli/` with a README.

Audit status: all 9 findings below are **Confirmed**, each has a runnable reproducer/evidence pointer, and every reproducer was re-run against the current tree and reproduced the reported wrong behavior. No findings in this report are suspected/unverified; no separate suspected or test/coverage findings were recorded. Run everything from the repository root:

```bash
go test ./review/repros/frontend-cli -v -count=1                    # findings 1-7, 9 (expected: FAIL)
./review/repros/frontend-cli/repro_mcp_engines.sh                    # finding 7 (expected: exit 1)
./review/repros/frontend-cli/repro_cli_silent_ignore.sh              # finding 8 (expected: exit 1)
```

---

## Findings

### 1. High — Confirmed: MCP workspace-root confinement bypassed through replay schedules (`%replay`, `%schedule replay:`, `session_run.schedule`)

**Locations:**
- `internal/frontend/repl/checker.go:325-336` (`doReplay` calls `runtime.ParseSchedulePolicy("replay:"+args[0])` with no `guardFile` call)
- `internal/frontend/repl/schedule.go:36-50` (`doSchedule` calls `runtime.ParseSchedulePolicy(args[0])` with no `guardFile`)
- `internal/exec/runtime/scheduler.go:131-144` (`ParseSchedulePolicy` performs `os.ReadFile(file)` directly)
- `internal/frontend/mcp/sessiontools/run.go:97-114` (`withSchedule` calls `runtime.ParseSchedulePolicy(spelling)` at line 104 with no guard)
- `internal/frontend/mcp/sessiontools/manager.go:280-296` (`Manager.Guard` is the confinement check that these paths never call)

**Description.** A session opened by `sysml-mcp` confines every file a session reads or writes under `-root` through `SetFileGuard(m.Guard)` and `SetFileWriter(m.WriteFile)` (`manager.go:258-296`). `%load`, `%save`, `%import` and `%check-witness` call the guard, but the replay-schedule path does not: `%replay <path>` and `%schedule replay:<path>` (reachable through the `repl_command` tool, requiring `sysml:session`) and `session_run`'s `schedule: "replay:<path>"` call `runtime.ParseSchedulePolicy`, which opens the given path with `os.ReadFile` before any check. On failure the runtime error includes the offending line text (`ChoiceParseError.Error`: `invalid choice: line 1 "..."`), so a caller can read the first line of any file the server process can read (e.g. `/etc/passwd` or a credentials file). A valid witness file outside the root can also be consumed. This contradicts `docs/reference/sysml-mcp.md:479-483` ("Paths are absolute or relative to the workspace root (`-root`) ... A path must stay under the root ... is refused").

**Reproduction/Evidence.**
- Runnable repro: `go test ./review/repros/frontend-cli -run TestReplayScheduleReadsFileOutsideWorkspaceRoot -v -count=1` (in `review/repros/frontend-cli/repro_test.go:35`). Expected/wrong output observed:
  ```
  %replay /tmp/.../002/secret.txt leaked a line of /tmp/.../002/secret.txt outside the workspace root:
  error: invalid scheduling policy "replay:/tmp/.../secret.txt": invalid choice:
  line 1 "TOPSECRET first line": not a token order, branch, transition, region, due or dispatch order
  ```
  The test also covers `%schedule replay:<path>`, which leaks the same line.
- `session_run.schedule` uses the same unguarded parser by inspection: `internal/frontend/mcp/sessiontools/run.go:104` is `policy, err := runtime.ParseSchedulePolicy(spelling)` inside `withSchedule`, called from `registerRuns`'s `session_run` handler; `run.go:105-113` installs the policy without calling `Manager.Guard`. Deterministic static evidence: `nl -ba internal/frontend/mcp/sessiontools/run.go | sed -n '103,113p'` shows line 104 calling `ParseSchedulePolicy` and lines 108-112 installing it, with no guard between.

**Verification:** Re-run on the current tree: **reproduced** (the repro test fails with the leak above).

**Suggested fix direction.** Make replay schedule parsing go through the session's file guard: resolve the witness path against the workspace root, call `guardFile(path, false)` (and use the resolved `real` path or a confined reader) before `ParseSchedulePolicy`; do this in `doReplay`, `doSchedule`, `SetSchedule`/`withSchedule` for the `replay:` spelling, or install a guarded reader hook in the session/runtime. Reject replay with an absolute/escaping path in `session_run.schedule` as well, and add MCP tests asserting a replay path outside `-root` is refused and no error text leaks file content.

---

### 2. Medium — Confirmed: `repl_command` relative paths resolve against the process working directory, not `-root`

**Locations:**
- `internal/frontend/mcp/sessiontools/manager.go:265-278` (`WriteFile` uses `filepath.Abs(path)`, i.e. process cwd, before `m.root.WriteFile`)
- `internal/frontend/mcp/sessiontools/manager.go:280-296` (`Guard` uses `filepath.Abs(path)`, i.e. process cwd, before `m.root.Resolve`)
- `internal/frontend/repl/save.go:53-62`, `internal/frontend/repl/load.go:174`, `internal/frontend/repl/import.go:75-80`, `internal/frontend/repl/checker.go:228-236`
- Contract: `docs/reference/sysml-mcp.md:479-483` says paths are relative to the workspace root (`-root`).

**Description.** Typed tools (`session_load`, `session_save`, runtime tools) resolve relative paths against `toolkit.Root.Dir` (`-root`). Commands reached through `repl_command` instead pass the raw relative path into the REPL, where the session's guard/writer resolves it relative to the server process's current working directory. When `sysml-mcp -root DIR` is started from a cwd different from `DIR` (the host may configure `-root` to any project), `repl_command` with `%load model.sysml` or `%save out.sysml` is refused as "outside the workspace root" even though the file is under the root; if cwd is a subdirectory of the root, `%load model.sysml` loads the wrong file (under cwd) while `session_load` loads under the root. This also affects `%import`, `%check-witness` and any other session command that names a path. In addition, witness files written during checks are written directly by the analysis packages (`internal/exec/analysis/check.go:313`, `internal/exec/smt/sensitive.go:297`, `internal/exec/smt/engine.go:522-533`) rather than through `Manager.WriteFile`, so the root-handle write protection is not applied and a relative witness directory resolves against cwd.

**Reproduction/Evidence.**
- Runnable repro: `go test ./review/repros/frontend-cli -run TestReplCommandRelativePathResolvesAgainstWorkspaceRoot -v -count=1` (in `review/repros/frontend-cli/repro_test.go:60`). Expected/wrong output observed:
  ```
  %load model.sysml under workspace root /tmp/.../001 failed:
  .../review/repros/frontend-cli/model.sysml is outside the workspace root /tmp/.../001
  %save out.sysml under workspace root /tmp/.../001 did not write:
  [error: .../review/repros/frontend-cli/out.sysml is outside the workspace root /tmp/.../001] ...
  %check-witness witness under workspace root /tmp/.../001 failed:
  [error: check-witness: .../review/repros/frontend-cli/witness is outside the workspace root /tmp/.../001]
  ```
- The direct witness-write bypass is static evidence (writing an actual witness requires a divergent action/check model and is covered by the analysis package rather than this repro): `nl -ba internal/exec/analysis/check.go | sed -n '312,316p'` shows `filepath.Join(q.Check.WitnessDir, w.file)` then `WriteWitness(...)`; `internal/exec/smt/sensitive.go:297-300` and `internal/exec/smt/engine.go:533-535` do the same, bypassing `Manager.WriteFile`.

**Verification:** Re-run on the current tree: **reproduced** (`%load`, `%save`, and `%check-witness` all resolve against cwd and fail).

**Suggested fix direction.** Resolve relative paths against the workspace root inside the guard and writer (e.g. `Root.Resolve` should join relative paths to `Root.Dir`, not call `filepath.Abs`; have `Manager.Guard`/`WriteFile` use the same root-relative resolution as `Manager.Resolve`). Ensure all session writes (including witness output) go through the session's `FileWriter`/root-confined write path.

---

### 3. Medium — Confirmed: `session_close` race lets a queued `Use` run after close starts

**Locations:**
- `internal/frontend/mcp/sessiontools/manager.go:144-172` (`Use` waits on `h.mu.Lock()` then checks `h.closed`)
- `internal/frontend/mcp/sessiontools/manager.go:176-196` (`Close` deletes from `m.sessions`, calls `h.sess.Interrupt()`, then waits on `h.mu.Lock()` and only then does `h.closed.Store(true)`)
- Comment at `manager.go:39-42` promises a waiting call "finds the session gone rather than cleared".

**Description.** `Close` marks `h.closed` only after acquiring `h.mu`. A `Use` already waiting on `h.mu` can win the mutex race when the running call finishes and execute its callback even though `Close` was called; `Interrupt` was raised before any command of the queued `Use` was requested and has no effect on it. Consequently `session_close` can block waiting for a queued call (including a long-running one) that should have been refused, and the queued call observes/uses a session being closed. The `closed` field is atomic specifically so it can be set without the lock, but it is not set until after the lock is acquired.

**Reproduction/Evidence.**
- Runnable repro: `go test ./review/repros/frontend-cli -run TestCloseRefusesQueuedUse -v -count=1` (in `review/repros/frontend-cli/repro_test.go:87`). Expected/wrong output observed:
  ```
  a queued Use ran after Close was called
  ```

**Verification:** Re-run on the current tree: **reproduced** (queued `Use` entered the callback after `Close` was called).

**Suggested fix direction.** Set `h.closed.Store(true)` (under `m.mu` or immediately after removing `key`, before `Interrupt`/`h.mu.Lock`) so any waiter that subsequently acquires `h.mu` returns `closedErr()`. Ensure the running call is interrupted before waiting, and make `Close` not wait forever on a non-cooperative call (or document/choose the desired behavior). Add a unit test for the queued-Use/Close ordering.

---

### 4. Medium — Confirmed: `Manager.Use` cannot be canceled while waiting for a busy session

**Location:** `internal/frontend/mcp/sessiontools/manager.go:149` (`h.mu.Lock()` is not context-aware; `ctx.Err()` is checked only after the lock is acquired at line 154).

**Description.** A second tool call on the same session blocks on `h.mu.Lock()` until the first call completes, even when its context is canceled (client disconnect, HTTP request canceled, timeout). The canceled call's goroutine remains waiting and, if it acquires the lock later, returns `ctx.Err()` only after waiting; until then it cannot be torn down. Combined with the disconnect tracking in `internal/frontend/mcp/disconnect.go`, a client that abandons a queued call leaves a goroutine pinned to the busy session (and the queued call can nudge the session's interrupt only once it gets to `Expecting`; it cannot stop the running call until then). The comment at `manager.go:25` says "a call whose context ends interrupts it", which does not hold while waiting.

**Reproduction/Evidence.**
- Runnable repro: `go test ./review/repros/frontend-cli -run TestUseStopsWaitingWhenContextIsCanceled -v -count=1` (in `review/repros/frontend-cli/repro_test.go:131`). Expected/wrong output observed:
  ```
  Use kept waiting after its context was canceled
  ```

**Verification:** Re-run on the current tree: **reproduced** (`Use` did not return when its context was canceled).

**Suggested fix direction.** Replace `h.mu` with a channel-based lock/queue and select on `ctx.Done()` while waiting; return `ctx.Err()` immediately on cancellation. Also check `ctx.Err()` before/after acquiring and keep the existing `Expecting()`/interrupt handling.

---

### 5. Medium — Confirmed: execution engine ignores context cancellation (and `core` ignores it entirely)

**Locations:**
- `internal/frontend/engine/engine.go:285-343` (`Call` accepts `ctx` and passes it to handlers)
- `internal/frontend/engine/engine.go:652-664` (`newRuntime(_ context.Context, ...)` discards the context; no `runtime.Context.SetInterrupt`)
- `internal/frontend/engine/engine.go:694-786` (`evaluate`), `909-1009` (`executeAction`), `1031-1099` (`executeState`), `internal/frontend/engine/render_document.go:18-58` (`renderDocument`); only `if err != nil { if gone := ctx.Err(); ... }` at `engine.go:981-983` and `1075-1077`
- `internal/frontend/core/core.go:92-137` (`Call` takes `ctx` but never uses it)
- Contrast: gRPC service installs an interrupt flag from ctx at `internal/frontend/grpc/service.go:1473-1477`.

**Description.** `sysml-engine`/`Engine.Call` accepts a context, but runtime execution never observes it: `runtime.Context.SetInterrupt` is never called from the engine, `newRuntime` explicitly ignores its `ctx` argument, and the handlers only inspect `ctx.Err()` after the runtime call already returned an error. An `Evaluate`, `Instantiate`, `ExecuteAction`, `ExecuteState` or `RenderDocument` call with a canceled context still does the work and can return a successful result; a long-running action/state run cannot be stopped by client disconnect, timeout or cancellation (it runs to completion or budget exhaustion). `core.Call` similarly performs parsing/analysis/file reads without checking `ctx`. This conflicts with the project's cross-cutting rule that cancellation/deadlines propagate across every boundary and a client disconnect stops work.

**Reproduction/Evidence.**
- Runnable repros: `go test ./review/repros/frontend-cli -run 'TestEngineEvaluateHonorsCanceledContext|TestCoreCallHonorsCanceledContext' -v -count=1` (in `review/repros/frontend-cli/repro_test.go:165` and `:190`). Expected/wrong output observed:
  ```
  Evaluate with canceled context returned a result: {"result":{"intValue":"7"}}
  core ParseSources with canceled context returned a result: {"modelHash":"e1541a043cda6918be1040e923ccca5767f958970395069eaab8229cd08e9327","roots":[{"kind":"RootNamespace","childIds":["T"]}]}
  ```

**Verification:** Re-run on the current tree: **reproduced** (both engine `Evaluate` and core `ParseSources` performed work and returned success with an already-canceled context).

**Suggested fix direction.** Attach a context-derived interrupt flag to each runtime context (`var gone atomic.Bool; stop := context.AfterFunc(ctx, func(){ gone.Store(true) }); runtimeCtx.SetInterrupt(&gone); defer stop(); defer SetInterrupt(nil)`), check `ctx.Err()` at entry and between phases (as the gRPC path now does), and do the same in `core.Call` (or at least check `ctx.Err()` before/after expensive steps). Add a test that cancels a long-running ExecuteAction/Evaluate and observes the runtime stopping.

---

### 6. Medium — Confirmed: stdio RPC `Serve` ignores context cancellation while reading input

**Locations:**
- `internal/frontend/stdiorpc/server.go:183-207` (`Serve` waits only on `done` or `stalled`, never `ctx.Done()`; `serve` blocks in `readFrame` even after ctx is canceled)
- `internal/frontend/stdiorpc/server.go:211-247` (`serve` read loop has no ctx-aware read; `defer wg.Wait()` waits for in-flight calls without canceling them at EOF)
- Same shape in `internal/frontend/jsonrpc/jsonrpc.go:139-153` (read loop blocks on `readFrame`; ctx is only passed to handlers).
- `cmd/sysml-grpc/stdio.go:20` passes `context.Background()`, so the process has no cancellation path at all; `cmd/sysml-engine/main.go:79-86`, `cmd/sysml-core/main.go:43-49`, `cmd/sysml-syntax/main.go:55-61` also pass `context.Background()`.

**Description.** `stdiorpc.Serve(ctx, r, w)` does not return when `ctx` is canceled if the peer keeps its input open: `serve` is blocked in `readFrame`, and the outer `select` has no `<-ctx.Done()` case. Calls started before cancellation do receive the derived ctx, but the read loop and `Serve` remain alive until EOF (or a stalled peer). At EOF, `serve` waits on `wg.Wait()` for all in-flight calls without canceling their context; a call that only ends when canceled can hold the session and `Serve` indefinitely after input closes (a caller canceling after EOF does release it, as the repro shows, but the server itself has no shutdown path). Since the commands pass `context.Background()`, a client closing stdin after sending a long-running request leaves the server hanging instead of cancelling the request. The same read-loop cancellation gap exists in `jsonrpc.Serve` used by `sysml-engine`, `sysml-core`, `sysml-syntax` and wasm stdio wrappers.

**Reproduction/Evidence.**
- Runnable repros: `go test ./review/repros/frontend-cli -run 'TestStdioRPCServeReturnsOnContextCancel|TestJSONRPCServeReturnsOnContextCancel' -v -count=1` (in `review/repros/frontend-cli/repro_test.go:214` and `:233`). Expected/wrong output observed:
  ```
  Serve stayed blocked after its context was canceled with input still open
  jsonrpc.Serve stayed blocked after its context was canceled with input still open
  ```

**Verification:** Re-run on the current tree: **reproduced** (both servers stayed blocked after cancellation while the input pipe remained open).

**Suggested fix direction.** Make `Serve` stop on `ctx.Done()` (select on `ctx.Done()` in `Serve` and arrange for the read to unblock, e.g. read frames in a goroutine or close/duplex the reader when cancellable), and cancel the derived call context on EOF or shutdown so in-flight calls stop instead of hanging `wg.Wait()`. Pass a signal-aware context from the stdio commands if interrupt/termination should stop them. Add tests for cancel-while-reading and EOF-with-hung-call in both `stdiorpc` and `jsonrpc`.

---

### 7. Medium — Confirmed: MCP session and Jupyter kernel sessions ignore `OPENSYSML_TOOLS` / `OPENSYSML_ENGINES`

**Locations:**
- `cmd/sysml-mcp/session.go:35` (`sess.SetEngines(engineset.Default())`)
- `cmd/sysml-jupyter-kernel/main.go:182` (same)
- Contrast: `cmd/sysml/main.go:204-218` uses `engineset.DefaultFromEnv(workspaces...)`, and `internal/frontend/grpc/service.go:659` uses `engineset.DefaultFromEnv()`.

**Description.** The `sysml-mcp` runtime group (gRPC service) loads external engines/tools from the manifest environment via `DefaultFromEnv`, but REPL sessions created by `sessionFactory` use `engineset.Default()`, which registers only the built-ins. Through `sysml-mcp` we observed `sess.SetEngine("tool:MyTool")` failing even though `OPENSYSML_TOOLS` contains a valid manifest. Consequences: `session_run`, `%engines`, `%engine`, `%sweep`, `%analysis`, `%calc` and `repl_command` in MCP sessions cannot see external tools/engines (so ToolExecution actions run from a session fail with "tool not registered"), even though the same manifest works on `sysml` and on `sysml-mcp`'s one-shot runtime tools. Also, unlike the CLI (`DefaultFromEnv(workspaces...)`), the MCP session path does not reject a manifest lying under the workspace root. The Jupyter kernel launcher has the same `engineset.Default()` call.

**Reproduction/Evidence.**
- Runnable repro (actual `cmd/sysml-mcp` `sessionFactory`): `./review/repros/frontend-cli/repro_mcp_engines.sh`. It overlays `overlay/cmd_mcp_probe_test.go.txt` into `cmd/sysml-mcp` without touching tracked files and runs `TestReproSessionFactoryIgnoresEngineEnv`. Expected/wrong output observed (exit 1):
  ```
  session engine registry lacks tool:MyTool from OPENSYSML_TOOLS:
  analysis: no engine named "tool:MyTool"; the engines are check, explore, run, smt, solve, sweep, tool:fmi, or auto, or all
  ```
- Supporting repro: `go test ./review/repros/frontend-cli -run TestSessionEngineRegistryReadsManifestEnvironment -v -count=1` (in `review/repros/frontend-cli/repro_test.go:257`) shows `engines.DefaultFromEnv()` loads `tool:MyTool` while `engines.Default()` (used at `cmd/sysml-mcp/session.go:35` and `cmd/sysml-jupyter-kernel/main.go:182`) does not.

**Verification:** Re-run on the current tree: **reproduced** (both the overlay script and the supporting test fail as shown).

**Suggested fix direction.** Use `engineset.DefaultFromEnv(root)` when constructing each MCP/Jupyter session (or build one registry at startup with the workspace root for manifest confinement) and surface manifest errors on session creation / server startup. Keep session behavior consistent with the CLI.

---

### 8. Low — Confirmed: CLI standalone modes silently ignore conflicting operation flags and exit 0

**Locations:**
- `internal/frontend/mcp/...` catalog aside; dispatch in `cmd/sysml/main.go:542-630`
- `modelRunRequested()` at `cmd/sysml/main.go:308-315` covers many model operations but not `import-diagram`, `bundle`/`unbundle`, `compile`, `render-run`; the `htmlShowCSS`, `metaclassGraph` and `metamodelTable` checks therefore miss these flags, and the `bundle`/`unbundle` block (`main.go:602-630`) runs before the `list`/`sync`/`compile`/`render` blocks and only checks a subset of flags.

**Description.** Several standalone modes claim "cannot stand in for another" but only validate some other flags. Examples verified with a built binary:
- `sysml -html-default-css -bundle .` exits 0 and prints the stylesheet (4632 bytes), silently ignoring `-bundle`.
- `sysml -metamodel-table -compile X` exits 0 and prints the metamodel table (152345 bytes), silently ignoring `-compile`.
- `sysml -html-default-css -import-diagram /nonexistent.drawio` exits 0 and prints the stylesheet, silently ignoring the invalid import request.
- `sysml -bundle DIR -list views` enters the bundle branch and ignores `-list` (fails only because the test dir is not a project), rather than rejecting the combination.

These silently succeed with an unintended operation and exit 0, which is dangerous in scripts.

**Reproduction/Evidence.**
- Runnable repro script: `./review/repros/frontend-cli/repro_cli_silent_ignore.sh`. It builds `cmd/sysml` into a temp directory and runs all four combinations. Expected/wrong output observed (exit 1):
  ```
  sysml -html-default-css -bundle . -> exit 0, stdout 4632 bytes, stderr:
  BUG: the standalone mode succeeded and silently ignored the other flag(s)
  sysml -metamodel-table -compile X -> exit 0, stdout 152345 bytes, stderr:
  BUG: the standalone mode succeeded and silently ignored the other flag(s)
  sysml -html-default-css -import-diagram /nonexistent.drawio -> exit 0, stdout 4632 bytes, stderr:
  BUG: the standalone mode succeeded and silently ignored the other flag(s)
  sysml -bundle /tmp/tmp.*/notaproject -list views -> exit 2, stderr: sysml: cannot bundle /tmp/tmp.*/notaproject: the directory holds no .project.json, so it is not a project
  BUG: -bundle -list entered the bundle branch and ignored -list
  ```

**Verification:** Re-run on the current tree: **reproduced** (script exited 1 after printing all four BUG lines).

**Suggested fix direction.** Centralize exclusive-mode/composition validation before the first dispatch branch: enumerate all mutating/standalone operation flags (including `-bundle`, `-unbundle`, `-compile`, `-import-diagram`, `-render-run`, and every model/check/convert/render/list flag) and reject any combination not explicitly allowed by each mode; give the helper one list so new flags cannot be forgotten.

---

### 9. Low — Confirmed: `sarif.SortResults` is not deterministic for tied findings

**Location:** `internal/frontend/report/sarif/sarif.go:170-187` (`SortResults` compares URI, StartLine, StartColumn, RuleID only, with `sort.SliceStable`).

**Description.** The function's contract says it orders results so "a log of the same findings is the same document whatever order they were found in." Two results at the same artifact/line/column with the same RuleID but different messages/levels/fixes compare equal; `SliceStable` preserves discovery order, so the rendered SARIF differs depending on discovery order. This is a determinism defect in a report format meant for diffing and CI baselines.

**Reproduction/Evidence.**
- Runnable repro: `go test ./review/repros/frontend-cli -run TestSarifSortResultsIsDeterministicAcrossInputOrder -v -count=1` (in `review/repros/frontend-cli/repro_test.go:280`). Expected/wrong output observed:
  ```
  input order changed output: first "alpha" vs "beta"
  ```

**Verification:** Re-run on the current tree: **reproduced** (swapping two tied results swapped their sorted order).

**Suggested fix direction.** Add a total-order tie-breaker after RuleID (e.g. Message.Text, Level, result count/fixes or a canonical JSON rendering of the result) or sort by the canonical marshalled result.

---

## Coverage summary

**Examined (read in full or in substantial part):**
- `internal/frontend/jsonrpc`: `jsonrpc.go`, `header.go` (MIME header port, bounds, framing, envelope).
- `internal/frontend/stdiorpc`: `server.go` (concurrency, refusals, stalled-write bound, framing, JSON/protobuf paths).
- `internal/frontend/guard`: `token.go`, `authenticator.go`, `listen.go`, plus `apikey/{apikey,store,lock}.go`, `oidc/{oidc,introspect,claims}.go`, `flags/flags.go`.
- `internal/frontend/mcp`: `server.go`, `auth.go`, `authorize.go`, `http.go`, `service.go`, `disconnect.go`, `toolcatalog.go`, `catalog/catalog.go`, `toolkit/{toolkit,root,write,principal}.go`, `sessiontools/{manager,sessiontools,run,solve,values}.go`, `lsptools/{lsptools,queries,edits,importing,resources,rendering,sync,text,schema}.go`, `runtimetools/{runtimetools,parse,runtime,conversion,importdata,verify}.go`.
- `internal/frontend/repl`: `meta.go` (command table, argument parser, dispatch, usage handling), `session.go` (locks, interrupt/Expecting, cache/index), `interrupt.go`, `load.go`, `save.go`, `workspace.go`, `discover.go`, `import.go`, `checker.go`, `schedule.go`, `repository.go`, `loop.go`, `continuation.go`, `cell.go`.
- `internal/frontend/jupyter`: `message.go`, `connection.go`, `engine.go`, `kernel.go`, `replengine.go`, `display.go`.
- `internal/frontend/engine`: `engine.go`, `frame.go`, `json.go`, `render_document.go`, `stdio.go`; `internal/frontend/core`: `core.go`, `json.go`; `internal/frontend/combined/combined.go`; `internal/frontend/syntax/syntax.go`; `internal/frontend/buildinfo/buildinfo.go`; `internal/frontend/symbolfacts/{bounds,positional,attributes,members}.go`; `internal/frontend/usage/{usage,text,env,roff,man,meta}.go`; `internal/frontend/report/{junit,sarif}`.
- `cmd/sysml`: `main.go`, `args.go`, `usage.go`, `features.go`, `prompt_*.go`, `status.go`, plus surrounding flag validation and `usage_test`/`man_test` ecosystem.
- `cmd/sysml-mcp`: `main.go`, `transport.go`, `session.go`, `apikeys.go`, `hostconfig.go`, `usage.go`.
- Docs: `docs/reference/sysml-mcp.md` (paths/security conventions, tool list, scope docs), relevant `docs/reference/environment.md`, `docs/reference/cli.md`, `docs/internals/design/transport-evaluation.md`.

**Commands/tests run:**
- Baseline `go test` over all in-scope frontend packages (all pass).
- `go build -o /tmp/opencode/sysml ./cmd/sysml`.
- Targeted temporary probes (removed after running) for Manager Close/Use race, Use cancellation, replay path escape, relative path resolution, engine canceled context, stdiorpc cancellation, and `cmd/sysml-mcp` session engine env.
- Reproducer suite now left at `review/repros/frontend-cli/`: `go test ./review/repros/frontend-cli -v -count=1` fails all 10 tests with the expected outputs; `./review/repros/frontend-cli/repro_mcp_engines.sh` exits 1; `./review/repros/frontend-cli/repro_cli_silent_ignore.sh` exits 1 after reproducing all four CLI cases.
- `git status --short` confirms no tracked files were modified (only `review/` reproducers/reports are new).

**Positive observations:**
- JSON-RPC/stdiorpc framing has solid bounds (header byte cap, body cap, link-hop/symlink checks, stalled-peer handling, in-flight call cap with off-loop refusals); MCP HTTP has bearer/origin/TLS/loopback checks, per-principal workspace isolation bounds, idle session timeout, and request-disconnect bound contexts.
- `toolkit.Root` path confinement is carefully designed (spelling + symlink resolution, dangling-link handling, `os.Root` writes with atomic temp+rename and rollback in `lsptools.writeAll`); `sessiontools` generally routes `%load`/`%save`/`%import` through it — the gaps found above are missing calls or cwd-relative resolution rather than a broken root resolver.
- `usage` generates help and man pages from one `Doc`/`FlagSet` source with drift checks; catalog gates enforce RPC/tool/flag coverage; Jupyter protocol signing/framing and REPL command usage/effect classification are well structured.
- `internal/frontend/report/sarif` schema fixtures and `junit` XML escaping/mode tests are in good shape; `engine/frame.go` has explicit cycle protection for coordinate frames.

**Residual risk / not exhaustively verified:**
- Full repository suite (`go test ./...`) and race detector were not run due scope/time; findings 3–6 are concurrency/cancellation-related and can also produce race detector reports in broader usage.
- LSP server internals (`internal/frontend/lsp`) were out of area; `lsptools` was reviewed for its own path/position handling.
- `oauth/oidc` network paths were spot-reviewed for algorithm/audience/expiry/cache bounds but not exercised against live providers.
