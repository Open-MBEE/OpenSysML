# Review report: execution support layers

Scope: `internal/exec/analysis`, `internal/exec/engines`, `internal/exec/fmi`,
`internal/exec/hostcap`, `internal/exec/ingest`, `internal/exec/objref`,
`internal/exec/smt`, `internal/exec/solve`, `internal/exec/sweep`,
`internal/exec/internal`, and `tests/fmi`.

Every finding below has a reproducer under `review/repros/exec-support/` (see its
`README.md`) or, for the timing-dependent `smt` test observation, a static-evidence
script plus the exact observed command output. Reproducer tests/scripts deliberately
fail or print wrong behavior while the defect exists. All were re-run after edits;
verification results are recorded per finding. No tracked files were modified.

---

## Finding 1 — High, confirmed: External-engine request round trips ignore the configured timeout; `Covers` is unbounded and ignores the plan deadline

**What/where.** `internal/exec/analysis/external.go:96` (`Covers` calls
`e.request(context.Background(), ...)`), `internal/exec/analysis/session.go:527-566`
(`(*session).call` waits only on the caller context), and
`internal/exec/analysis/manifest.go:28-30` (documents `OPENSYSML_TOOL_TIMEOUT` as bounding
"one message round trip and the grace a cancel is given").

**Explanation/impact.** `s.timeout` is applied to `describe` (`session.go:419`), the cancel
grace (`session.go:555`), `wait` drain and close, but never around a `covers` or `run`
request. `call` selects only on `ctx.Done()`. `Covers` supplies `context.Background()`, so
it cannot be cancelled or bounded even when `Budget.Deadline` elapses (the plan context is
never passed to `Covers`). `Run` relies on caller context while normal surfaces build
`Budget` via `BudgetOf` (`internal/exec/analysis/result.go:401-425`), which leaves
`Deadline` zero. An external engine that starts, completes `describe`, and then stops
answering hangs the host forever despite the default 10s `OPENSYSML_TOOL_TIMEOUT`.

**Reproduction/evidence.** `review/repros/exec-support/engine_timeout_test.go`:
```sh
go test -count=1 -run TestEngineCoversIgnoredPlanDeadline -v ./review/repros/exec-support
go test -count=1 -run TestEngineRunIgnoresToolTimeout      -v ./review/repros/exec-support
```
Observed (verification: confirmed; both tests fail as expected):
```
=== RUN   TestEngineCoversIgnoredPlanDeadline
    engine_timeout_test.go:135: HUNG: external engine Covers still blocked after 2s despite a 200ms plan deadline and 200ms OPENSYSML_TOOL_TIMEOUT
--- FAIL: TestEngineCoversIgnoredPlanDeadline (2.00s)
=== RUN   TestEngineRunIgnoresToolTimeout
    engine_timeout_test.go:156: HUNG: external engine Run still blocked after 2s despite a 200ms OPENSYSML_TOOL_TIMEOUT
--- FAIL: TestEngineRunIgnoresToolTimeout (2.00s)
```

**Suggested fix.** Bound every `session.call` round trip by `s.timeout` (or the lesser of
`s.timeout` and the caller deadline), send `cancel` on expiry as the run path already does,
and give `Covers` a bounded context (thread the plan context into `Engine.Covers` or apply
the timeout inside the engine request path). Add silent-engine and plan-deadline tests.

---

## Finding 2 — High, confirmed: `session.write` blocks indefinitely on a full stdin pipe; cancellation cannot interrupt it

**What/where.** `internal/exec/analysis/session.go:678-694` (`write` holds `writeMu` and
performs a synchronous `s.stdin.Write(append(line, '\n'))`), called from `send` at
`session.go:620` and `notify` at `session.go:674`.

**Explanation/impact.** If an engine stops reading standard input (or is slow), a request
larger than the pipe buffer blocks inside `Write`. The request context deadline is not
checked until after `write` returns, so a caller with a deadline hangs inside `send`;
notifications such as `cancel` can block the same way.

**Reproduction/evidence.** `TestEngineBlockedWriteIgnoresCancellation` in
`review/repros/exec-support/engine_timeout_test.go` (engine answers `describe`/`covers`,
then sleeps without reading stdin while a >64 KiB source model is sent with a 200ms caller
deadline):
```sh
go test -count=1 -run TestEngineBlockedWriteIgnoresCancellation -v ./review/repros/exec-support
```
Observed (verification: confirmed; test fails as expected):
```
=== RUN   TestEngineBlockedWriteIgnoresCancellation
    engine_timeout_test.go:189: HUNG: external engine request blocked writing to stdin past the 200ms caller deadline
--- FAIL: TestEngineBlockedWriteIgnoresCancellation (1.50s)
```

**Suggested fix.** Make stdin writes interruptible by the request context (perform the write
in a goroutine selected against `ctx`/session end, or use a deadline-aware pipe), and on
expiry/close kill the process group so the blocked write returns; do not hold `writeMu`
across a blocking call cancellation cannot interrupt.

---

## Finding 3 — Medium, confirmed: Timed-out tool/FMI processes kill only the direct child, leaving descendants running

**What/where.** `internal/exec/analysis/tool.go:285-292` (`exec.CommandContext` with
`WaitDelay`, no `Setpgid`/process-group kill); `internal/exec/fmi/engine.go:387-414` (same
pattern). Contrast with `internal/exec/analysis/session_unix.go:10-24` and
`session.go:900-903`, which place external engines in their own process group and kill
`-pid`.

**Explanation/impact.** `exec.CommandContext` kills only the direct process on timeout or
cancellation. A tool or FMU runner that spawns worker children leaves them alive after the
host reports a timeout, leaking processes/resources on an operator-granted executable.

**Reproduction/evidence.** `review/repros/exec-support/orphan_process_test.go` (tool script
backgrounds `sleep 30`, records its PID, waits; host timeout 200ms):
```sh
go test -count=1 -run TestToolTimeoutLeavesBackgroundChildAlive -v ./review/repros/exec-support
```
Observed (verification: confirmed; test fails as expected):
```
=== RUN   TestToolTimeoutLeavesBackgroundChildAlive
    orphan_process_test.go:56: tool timeout killed only the shell: background child pid 2177349 is still alive
--- FAIL: TestToolTimeoutLeavesBackgroundChildAlive (1.30s)
```

**Suggested fix.** Reuse the external-engine process-group helper (`Setpgid` on Unix,
`CommandContext` `Cancel`/`WaitDelay` plus kill `-pid`, direct kill fallback on
Windows/WASM) for `toolEngine.invoke` and `fmi.engine.invoke`; add a timeout test asserting
no descendant survives.

---

## Finding 4 — Medium, confirmed: `Solver.Optimize` skips both evaluator witness replay and rounding-sound treatment

**What/where.** `internal/exec/solve/optimize.go:89-100` (`Optimize` calls `s.solve`
directly) and `optimize.go:131-170` (`(*session).optimize`); compare
`internal/exec/solve/solver.go:243-272` (`Solve` calls `replayWitness` on `sat` and checks
`RoundingSound` on `unsat`).

**Explanation/impact.** `Solve` downgrades a `sat` witness the evaluator rejects under
binary64 arithmetic and refuses an exact-real `unsat` without rounding-sound proof.
`Optimize` does neither: it accepts the solver's model, verifies only optimality
(`verifyOptimal`), and reports `OptimumAttained`/`Model` for an assignment
`Query.Confirm` rejects under evaluator arithmetic. This violates the documented invariant
that a reported witness is confirmed by the evaluator and makes `Optimize` disagree with
`Solve` on rounded queries.

**Reproduction/evidence.** `review/repros/exec-support/optimize_replay_test.go` (query
`x + 1.0 > x`, `x : Real` binary64, fake solver returns `x = 1e16`; `q.Confirm` rejects it):
```sh
go test -count=1 -run TestOptimizeSkipsEvaluatorReplay -v ./review/repros/exec-support
```
Observed (verification: confirmed; test fails as expected):
```
=== RUN   TestOptimizeSkipsEvaluatorReplay
    optimize_replay_test.go:77: Optimize reported sat/attained for a witness the evaluator rejects (the evaluator's floating-point arithmetic rejects the witness at the required condition `x + 1.0 > x`); it must replay the witness like Solve
--- FAIL: TestOptimizeSkipsEvaluatorReplay (0.00s)
```

**Suggested fix.** Factor the post-dialogue checks of `Solve` into a shared helper and call
it from `Optimize` (replay the model via `replayWitness`, downgrade to `StatusUnknown` on
rejection; handle rounded conditions/objectives consistently, either refusing/degrading
rounded optima or proving them via `RoundingSound`). Add agreement tests between `Solve` and
`Optimize` on rounded conditions and objectives.

---

## Finding 5 — Medium/Low, confirmed: FMI URI resolution panics on a nil `Action` and rejects bare Windows drive paths as URL schemes

**What/where.** `internal/exec/fmi/engine.go:192-208` (`resolveURI`), specifically the
scheme check at lines 198-200 and unguarded `call.Action.DocName` at line 202; reached from
`Covers` (`engine.go:166`) and `Run` (`engine.go:331`).

**Explanation/impact.**
1. For a relative URI, `resolveURI` dereferences `call.Action` without a nil guard.
   `Covers`/`Run` validate only `q.Compute.Call`, so a `Compute` question with a relative
   URI and nil `Action` panics the host instead of returning a typed refusal.
2. `url.Parse` runs before `filepath.IsAbs`. A bare Windows absolute path such as
   `C:/fmus/ball.fmu` (or `C:\fmus\ball.fmu`) parses with scheme `c`, so it is refused
   with "names scheme c; a file or a path is needed" even though a bare path is a
   documented accepted form; every bare drive-letter FMU URI fails on Windows.

**Reproduction/evidence.** `review/repros/exec-support/fmi_uri_test.go`:
```sh
go test -count=1 -run TestFMIRelativeURINilActionPanics      -v ./review/repros/exec-support
go test -count=1 -run TestFMIWindowsDrivePathRefusedAsScheme -v ./review/repros/exec-support
```
Observed (verification: confirmed; both tests fail as expected):
```
=== RUN   TestFMIRelativeURINilActionPanics
panic: runtime error: invalid memory address or nil pointer dereference
    ... internal/exec/fmi.resolveURI ... engine.go:202
--- FAIL: TestFMIRelativeURINilActionPanics (0.00s)
=== RUN   TestFMIWindowsDrivePathRefusedAsScheme
    fmi_uri_test.go:46: bare Windows drive path refused as a URL scheme: fmi: the FMU uri "C:/fmus/ball.fmu" names scheme c; a file or a path is needed
--- FAIL: TestFMIWindowsDrivePathRefusedAsScheme (0.00s)
```

**Suggested fix.** Reject `call.Action == nil` with a typed error before dereferencing
(only when relative path resolution needs the document); classify a single-letter `X:`
prefix / `filepath.IsAbs` before applying URL scheme rejection, and treat only `file:` and
multi-character URI schemes as schemes. Add tests for `C:/...`, `C:\...`, `file:` forms and
nil `Action`.

---

## Finding 6 — Low, confirmed: FMI 3.0 multi-dimensional outputs are read as one-dimensional using only the first dimension

**What/where.** `internal/exec/fmi/runner.go:302-320` (`outputValue`), including the
structural-dimension path where `HasStart` is false at line 307.

**Explanation/impact.** For any variable with `Dimensions` non-empty, `outputValue` compares
the answered array length only against `v.Dimensions[0].Start` and treats elements as flat
scalars. For a 2x2 variable it accepts a wrong flat array of length 2 (matching only the
first dimension) and rejects the correct 2x2 element count 4. If the first dimension is
structural (`HasVR`, no `Start`), no length check happens and any array length is accepted.
Input handling (`inputValue`, `runner.go:164-187`) correctly requires exactly one fixed
dimension; output should refuse unsupported shapes rather than misread them.

**Reproduction/evidence.** `review/repros/exec-support/fmi_multidim_repro.sh` (creates a
temporary test in `internal/exec/fmi`, runs it, removes it on exit):
```sh
./review/repros/exec-support/fmi_multidim_repro.sh
```
Observed (verification: confirmed; the test prints the wrong behavior and exits 0 because
it asserts the current defective behavior intentionally):
```
=== RUN   TestReproMultiDimOutput
    zz_repro_multidim_test.go:14: BUG: 2x2 matrix accepts a flat length-2 array and rejects length 4
--- PASS: TestReproMultiDimOutput (0.00s)
```
(It logs `BUG:`; the temporary test is removed by the script's `trap`. No temp file remains.)

**Suggested fix.** Refuse an output variable with more than one dimension (or implement
nested/row-major parsing using the product of all dimensions), and refuse dimensions without
a `HasStart` length when checking fixed arrays; add negative tests for wrong lengths and
unsupported structural dimensions.

---

## Finding 7 — Low, confirmed: `Registry.Register` races with concurrent readers (`Engines`/`Names`/`Select`/`Listings`)

**What/where.** `internal/exec/analysis/registry.go:28-41` (`Register` writes
`r.engines[name]` with no mutex; only `byKind` reset uses `r.mu`), `registry.go:44-52`
(`Engines` ranges the map without a lock), `selection.go:91-102` (`Select`/`Names` read the
map without a lock).

**Explanation/impact.** The type carries a mutex and per-kind memo for concurrent use, but
the engines map itself is not protected. A registration concurrent with any query,
listing, status check or selection can trigger Go's `concurrent map iteration and map write`
fatal error or a data race; it is a crash rather than a recoverable error.

**Reproduction/evidence.** `review/repros/exec-support/registry_race_test.go` (one writer
registers 5000 engines while eight readers call `Names`):
```sh
go test -count=1 -run TestRegistryConcurrentRegisterRace -v ./review/repros/exec-support
```
Observed (verification: confirmed; failed 5/5 runs in this environment):
```
=== RUN   TestRegistryConcurrentRegisterRace
fatal error: concurrent map iteration and map write
    github.com/Open-MBEE/OpenSysML/internal/exec/analysis.(*Registry).Engines
        .../internal/exec/analysis/registry.go:49
--- FAIL: TestRegistryConcurrentRegisterRace (0.014s)
```
`go test -race` could not be used in this container because the local Go 1.27 race runtime
fails to link (`relocation target __tsan_* not defined` even for existing packages), but
the plain run deterministically triggers the runtime's concurrent-map detector; with a
working `-race` toolchain the same test reports the data race.

**Suggested fix.** Guard `r.engines` with the existing mutex on every read/write (or
document immutability after startup and copy-on-write on Register); return `Engines` after
copying under the lock, and take the snapshot/lock in `Select`, `Names`, `Statuses`,
`Listings`, `External` and `Serving`.

---

## Finding 8 — Low, confirmed: Manifest invalid environment-variable diagnostic is nondeterministic

**What/where.** `internal/exec/analysis/invocation.go:367-374` (`checkInvocation` ranges
`inv.Env` and returns the first invalid name).

**Explanation/impact.** A manifest invocation block with more than one invalid env name
returns a different error depending on Go map iteration order, violating deterministic
diagnostic order (`AGENTS.md` §11.1). It is user-visible in CLI/service manifest errors and
in tests asserting message text.

**Reproduction/evidence.** `review/repros/exec-support/manifest_env_order_test.go` (loads a
manifest entry with `env` keys `A=B` and `C=D` up to 500 times, collecting distinct errors):
```sh
go test -count=1 -run TestManifestInvalidEnvNameDiagnosticIsNondeterministic -v ./review/repros/exec-support
```
Observed (verification: confirmed; test fails as expected):
```
=== RUN   TestManifestInvalidEnvNameDiagnosticIsNondeterministic
    manifest_env_order_test.go:42: nondeterministic manifest diagnostic (2 distinct errors): [OPENSYSML_TOOLS: .../entry.json: env variable "C=D" has = or NUL in its name OPENSYSML_TOOLS: .../entry.json: env variable "A=B" has = or NUL in its name]
--- FAIL: TestManifestInvalidEnvNameDiagnosticIsNondeterministic (0.00s)
```

**Suggested fix.** Validate env names in sorted order (the code already sorts names for
template parsing later in `checkInvocation` around lines 399-410; validate in that same
order or collect/sort invalid names).

---

## Finding 9 — Low, confirmed: Record inout shape-conflict diagnostic is nondeterministic

**What/where.** `internal/exec/analysis/record/record.go:388-397` (`buildFeatures` ranges
the `companionOf` map to settle each inout pair and returns the first conflict error).

**Explanation/impact.** With two incompatible inout parameters, `record.Generate` returns
an error naming whichever pair the map yields first, so identical models can produce
different diagnostics across runs. Collision checks prevent a shape-result dependence, but
the diagnostic order is nondeterministic.

**Reproduction/evidence.** `review/repros/exec-support/record_inout_order_test.go` (two
inout parameters `a` and `b` whose input is Integer and output is String, generated up to
500 times):
```sh
go test -count=1 -run TestRecordInoutErrorDiagnosticIsNondeterministic -v ./review/repros/exec-support
```
Observed (verification: confirmed; test fails as expected):
```
=== RUN   TestRecordInoutErrorDiagnosticIsNondeterministic
    record_inout_order_test.go:41: nondeterministic record diagnostic (2 distinct errors): [case C: inout "a": value recorded as ScalarValues::Integer cannot follow ScalarValues::String case C: inout "b": value recorded as ScalarValues::Integer cannot follow ScalarValues::String]
--- FAIL: TestRecordInoutErrorDiagnosticIsNondeterministic (0.00s)
```

**Suggested fix.** Iterate companion pairs in deterministic order (sort companions, or
process in member declaration order) before calling `settleInout`/`shapeCompatible`.

---

## Finding 10 — Low (test observation), confirmed: `smt.TestRefereeCorpus` can exceed Go's default 10-minute test timeout because each query gets a 5-minute solver timeout inside parallel subtests

**What/where.** `internal/exec/smt/referee_test.go:188` (`const refereeTimeout = 5 *
time.Minute`), `referee_test.go:193,241` (`solver.Timeout = refereeTimeout`),
`referee_test.go:205` (`t.Parallel()` on every corpus case). Each case runs multiple
sequential solver queries (`refereeVerdict` and `refereeSensitivity` per output), each
allowed the full 5 minutes, inside a package whose default `go test` timeout is 10 minutes.

**Explanation/impact.** This is a test-harness/CI-robustness observation, not a product
behavior bug: a slow or loaded machine can spend two 5-minute solver timeouts sequentially
in one case (or queue parallel cases past the 10-minute package limit), producing a `600s`
package timeout rather than a test assertion/failure. It makes the `smt` package suite
fragile under parallel CI load and interrupts review runs.

**Reproduction/evidence.** Timing-dependent (depends on solver speed/load), so exact
deterministic reproduction is infeasible without inducing host load; static evidence is
deterministic:
```sh
./review/repros/exec-support/smt_referee_timeout_evidence.sh
```
Observed (verification: observed once in the review run during concurrent test load;
timing-dependent):
```
--- TestRefereeCorpus configuration ---
188:const refereeTimeout = 5 * time.Minute
193:	solver.Timeout = refereeTimeout
205:				t.Parallel()
--- observed failure (from review run) ---
FAIL	github.com/Open-MBEE/OpenSysML/internal/exec/smt	600.104s
  TestRefereeCorpus ... -> smt.(*run).decideSensitive -> solve.(*Solver).Solve
  -> solve.(*session).verdict -> solve.(*session).read -> solve.readSexpr
  -> bufio.Reader.ReadByte (waiting on solver stdout)
```
The triggering command was:
```sh
go test ./internal/exec/analysis/... ./internal/exec/engines/... ./internal/exec/fmi/... \
  ./internal/exec/hostcap/... ./internal/exec/ingest/... ./internal/exec/objref/... \
  ./internal/exec/smt/... ./internal/exec/solve/... ./internal/exec/sweep/... \
  ./internal/exec/internal/... ./tests/fmi/...
```
(all packages but `internal/exec/smt` passed; `smt` hit the default 10m package timeout).

**Suggested fix.** Keep the per-query timeout but bound the referee suite's total runtime
(e.g., lower `refereeTimeout`, cap total solver time per case, reduce `t.Parallel` fan-out
or mark the test as needing a longer `-timeout` in the Makefile/CI shard), and fail with a
clear assertion rather than hitting the package timeout. Not a blocking product defect.

---

## Coverage summary

Examined in depth:
- External engines/tools: `analysis/session.go`, `external.go`, `external_question.go`,
  `external_standing.go`, `tool.go`, `tool_runner.go`, `invocation.go`, `manifest.go`,
  `process.go`, `engine_entry.go`, `reply.go`, `dryrun.go`, `dispatch.go`, `worker.go`,
  `check.go`, `record/*.go`.
- FMI: `fmi/engine.go`, `modeldescription.go`, `versions.go`, `units.go`, `read.go`,
  `runner.go`, tests and fixtures; `tests/fmi/reference_fmus_test.go`.
- SMT/solve/sweep: `smt/engine.go`, `sensitive.go`, `support.go`, `property.go`, `witness.go`,
  `twocopy.go`, `input.go`, `fold.go`; `solve/solver.go`, `capability.go`, `sexpr.go`,
  `optimize.go`, `rounding.go`, `replay.go`, `core.go`, `configure.go`, `objective.go`,
  `quantify.go`, `nested.go`, `translate.go`, `reference.go`, `pin.go`, `model.go`,
  `logic.go`, `smtlib.go`; `sweep/sweep.go`, `montecarlo.go`, `sweep_queue.go`.
- Support packages: `hostcap/*`, `ingest/*`, `objref/*`, `internal/progress/graph.go`,
  `engines/*`.

Commands run:
- Package suite: `go test ./internal/exec/analysis/... ./internal/exec/engines/... ./internal/exec/fmi/... ./internal/exec/hostcap/... ./internal/exec/ingest/... ./internal/exec/objref/... ./internal/exec/smt/... ./internal/exec/solve/... ./internal/exec/sweep/... ./internal/exec/internal/... ./tests/fmi/...`
  — analysis, engines, fmi, hostcap, ingest, objref, solve, sweep, internal/progress and
  tests/fmi passed; `internal/exec/smt` hit the 600s timeout reported in Finding 10.
- All reproducers in `review/repros/exec-support/README.md` were re-run individually
  (including the plain-map Registry test; `-race` unavailable due to the local Go 1.27
  `__tsan_*` link failure affecting existing packages too).

Positive observations:
- External engine protocol handling is rigorous elsewhere: line/stderr output bounds,
  strict JSON-RPC validation (unknown ids, duplicate answers, malformed codes),
  process-group kill on protocol/session end, `WaitDelay` on tool/FMI invocations,
  file-source confinement with symlink resolution and size bounds, and typed errors for
  timeouts, exits and protocol breaks.
- Tool manifest handling checks permissions, refuses entries under workspaces, rejects
  duplicate JSON keys/nulls/unknown fields, confines relative commands/modules, and passes
  only an explicit environment allowlist.
- `solve`/`smt` have strong determinism and soundness mechanisms: sorted declarations and
  assertions, cached capability probing with typed refusals, witness replay and
  rounding-sound rechecking in `Solve`, strict solver-reply parsing, stderr bounds and
  witness decode validation.
- `sweep` handles integer/real bounds, exact scale ratios, 2^63 endpoints without overflow,
  deterministic order, and isolated worker contexts for queued rows.
