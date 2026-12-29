# Execution runtime review

Area: `internal/exec/runtime/**`, `internal/exec/runtrace/**`, `internal/exec/simresults/**`.
Repository: `/home/fernando/Build/OpenSysML` (read-only review; no tracked files changed).

## Findings

### 1. Medium — `StateDataWithError` collapses same-named states and returns nondeterministic values

**Confidence:** confirmed.

**Locations:**
- `internal/exec/runtime/state_executor.go:6469-6482` (`StateDataWithError`)
- `internal/exec/runtime/state_executor.go:6506-6508` (`statePath`)

**Description / why it matters:**
`StateDataWithError` builds the result by iterating `e.stateAttrs` (a Go map) and writes each state's
attributes into one map under `statePath(state) + "."`. `statePath` is just the joined state names
(`r.s`), so two accepted states whose written path is identical share the same key. The value that
survives is whichever map entry the random map iteration visits last. The same map loop also picks
the first derivation error in iteration order (`state_executor.go:6477-6478`), so diagnostics from
multiple failing state attributes are non-deterministic as well. Because the parser never rejects a
model and the runtime accepts this state machine, a caller reading `StateData[path]` (conformance
harness, REPL `%state`, gRPC state outcome, or `Outcome`) can observe either value across calls on
one executor.

**Reproduction / Evidence:**
```sh
go run ./review/repros/runtime/state_data_duplicate_path
```
Expected wrong output (the exact counts vary because map iteration is randomized, but both values
must appear):
```text
value of StateData()[r.s.v] over 100 calls: map[1:9 2:91]
```
Model in the reproducer:
```sysml
package test {
	private import ScalarValues::*;
	state def M parallel {
		state r { entry; then s; state s { attribute v : Integer = 1; } }
		state r { entry; then s; state s { attribute v : Integer = 2; } }
	}
}
```
Both `stateAttrs` entries produce path `r.s` so `StateData()["r.s.v"]` alternates between `1` and `2`.

**Verification result:** Reproduced by running the reproducer; two distinct values observed on the
same executor. The baseline conformance tests do not cover duplicate state paths.

**Suggested fix:**
Do not key state data by an ambiguous string path. Either key internally by `program.StateID`, or
disambiguate paths by region/declaration identity (and sort iterations by state id so errors and
collisions are deterministic). If duplicate paths are illegal in the language, the semantic/check
layer must reject them and the runtime should still iterate deterministically when handed one.

---

### 2. Medium — `TraceRecorder.Clear` retains every record and every referenced object; REPL tracing grows without bound

**Confidence:** confirmed.

**Locations:**
- `internal/exec/runtime/trace.go:249-265` (`NewTraceRecorder`/`NewEventRecorder` with `limit == 0` for all)
- `internal/exec/runtime/trace.go:703-707` (`Clear`)
- `internal/exec/runtime/trace.go:286-296` (`trim` reslices without zeroing dropped slots)
- `internal/frontend/repl/trace.go:144-156,181-194` (`setTraceMode`, `drainTrace`)

**Description / why it matters:**
`TraceRecorder.Clear` only advances `printed`; it never releases `records`. `TraceRecord` holds
pointers to `Origin.Object`, `Origin.Behavior`, `Target`, `Payload` values and slices, so every
past traced run stays reachable for the lifetime of the recorder. The REPL creates
`runtime.NewTraceRecorder()` (unlimited) or `runtime.NewEventRecorder(0)` (also unlimited) and
keeps the session recorder while tracing, calling only `Clear` after each command. A long-lived
REPL/LSP/engine session with tracing on therefore accumulates records and model objects
indefinitely; repeated bounded runs cannot be reclaimed even though the caller asked to reset the
trace. A separate bounded-recorder issue: `trim` reslices `tr.records[n:]` without clearing the
dropped `TraceRecord` slots, so references in the discarded prefix remain live until the backing
array is reallocated.

**Reproduction / Evidence:**
```sh
go run ./review/repros/runtime/trace_clear_leak
```
Expected wrong output:
```text
after Clear: entries=0 records=1 retainedInstance=true
```
The reproducer records one state entry for an `*Instance`, calls `Clear`, and shows both
`Records()` still holds the record and `Origin.Object` still points at the instance. The REPL path is
fixed by inspection of `internal/frontend/repl/trace.go`: `drainTrace` calls `s.trace.Clear()` (line
193), while `setTraceMode` creates `NewTraceRecorder` / `NewEventRecorder(0)` (lines 148-150).

**Verification result:** Reproduced by running the reproducer; confirmed the retained record and
instance pointer. Also verified `go doc github.com/Open-MBEE/OpenSysML/internal/exec/runtime.TraceRecorder`
documents `Clear` as marking records printed rather than dropping them.

**Suggested fix:**
Give trace-only recorders a real reset that drops/clears the records (or a bounded limit), and have
`trim` clear the dropped prefix before reslicing (e.g. `clear(tr.records[:n])`). Keep the
query-history semantics for callers that need `Records()` across `Clear`, but let the REPL use the
resetting/bounded recorder.

---

### 3. Low — `StateExecutor.Release` does not refuse later stepping/enqueuing, unlike `ActionExecutor`

**Confidence:** confirmed.

**Locations:**
- `internal/exec/runtime/errors.go:204-205` (`ErrExecutorReleased` contract)
- `internal/exec/runtime/state_executor.go:6670-6681` (`Release`)
- `internal/exec/runtime/state_executor.go:4000-4034` (`RunToCompletion`/`runCounting`), `6761-6810` (`ProcessNextEvent`)
- `internal/exec/runtime/action_body_run.go:638-647` (correct `ActionExecutor` counterpart)

**Description / why it matters:**
`ActionExecutor.Release` sets `released` and both `Step` and `RunToCompletion` return
`ErrExecutorReleased`. `StateExecutor.Release` only detaches from the clock and unregisters; it has
no released flag, and its run methods never check one. After release the machine still runs
(detached from the clock), `SendSignal` still enqueues events, and a caller can keep driving it.
`ActionExecutor.finished()` also accounts for `released`, while `StateExecutor.finished()` only
checks `State().Ended()`, so a released state machine is inconsistent with the waiter interface.
Callers relying on the documented `ErrExecutorReleased` contract (e.g. debugger/session teardown,
snapshot/probe lifecycle) get silent execution instead of a typed refusal.

**Reproduction / Evidence:**
```sh
go run ./review/repros/runtime/state_release
```
Expected wrong output:
```text
RunToCompletion after Release: err=<nil> isErrExecutorReleased=false
events queued after SendSignal on released executor: 2
```
The reproducer creates and initializes a state executor, calls `Release`, then calls
`RunToCompletion` (returns nil) and `SendSignal` (events still enqueue).

**Verification result:** Reproduced by running the reproducer.

**Suggested fix:**
Add a `released bool` to `StateExecutor`, set it in `Release`, return
`fmt.Errorf("%w: ...", ErrExecutorReleased)` from `RunToCompletion`/`ProcessNextEvent`/`RunDoRound`
(and reject `SendSignal`/`Enqueue` or return a typed error), include it in `finished()`, and keep
`Release` idempotent.

---

### 4. Low — `FormatValue` and `Outcome` object speller panic on a `Value` with no payload

**Confidence:** confirmed.

**Locations:**
- `internal/exec/runtime/value.go:100-112` (`FormatValue`: `ValArray`, `ValVector`, `ValVectorQuantity`,
  `ValMeasurementRef`, `ValTensorQuantity`, `ValCoordinateFrame`, `ValCoordinateTransformation`)
- `internal/exec/runtime/outcome.go:234-235` (`objectSpeller.value` ValArray arm)

**Description / why it matters:**
`Value.Kind` is exported. A caller (or a partially initialized/deserialized value) can construct
`Value{Kind: ValArray}` with a nil payload; the getter returns nil and the code immediately calls
a method on it. `FormatValue` guards `ValSequence`, `ValSet`, `ValVariant`, `ValQuantity`, and
`Undetermined`, but not the payload-backed kinds above. `FormatTraceValue` in `trace.go` does have
the nil checks, so the surfaces disagree and one panics where the other renders a placeholder.
`Outcome.String`/`RenderedOutputs` feed the same speller and can panic while rendering an outcome.
This violates the rule that exported functions tolerate nil/zero values with typed/graceful
results.

**Reproduction / Evidence:**
```sh
go run ./review/repros/runtime/format_value_panic
```
Expected wrong output:
```text
recovered panic: runtime error: invalid memory address or nil pointer dereference
```
The program calls `runtime.FormatValue(runtime.Value{Kind: runtime.ValArray})`.

**Verification result:** Reproduced by running the reproducer.

**Suggested fix:**
Add nil guards for every payload-backed kind in `FormatValue` and in `objectSpeller.value`
(returning e.g. `<unknown>`/`v.Kind.String()` as `FormatTraceValue` does), and add a zero/partial
value table test for every `ValueKind`.

---

### 5. Low — Exported `simresults` helpers panic on nil configuration / out-of-range index

**Confidence:** confirmed.

**Locations:**
- `internal/exec/simresults/compare.go:122-127` (`Compare`)
- `internal/exec/simresults/compare.go:328-330` (`StoredDistribution`)
- `internal/exec/simresults/simresults.go:172-174` (`Results.Repeats`)

**Description / why it matters:**
`Compare` and `StoredDistribution` dereference a nil `*ConfigurationResults`, and `Results.Repeats`
indexes `r.Configurations[i]` without a bounds check. These are exported package helpers and
`AGENTS.md` §11.1 asks exported functions to tolerate nil/zero values with typed results rather
than panicking. Current callers usually guard indices, but the API contract itself is unsafe and
any new caller/repl/gRPC path can panic on bad input (e.g. an empty or malformed `Results` decoded
without validation at another boundary).

**Reproduction / Evidence:**
```sh
go run ./review/repros/runtime/simresults_nil_panic
```
Expected wrong output:
```text
Compare(nil): runtime error: invalid memory address or nil pointer dereference
StoredDistribution(nil): runtime error: invalid memory address or nil pointer dereference
Results.Repeats(-1): runtime error: index out of range [-1]
```
The reproducer calls `simresults.Compare(nil, sweep.SweepTable{}, nil)`,
`simresults.StoredDistribution(nil, "x")`, and `(&simresults.Results{}).Repeats(-1)`, recovering
each panic.

**Verification result:** Reproduced by running the reproducer.

**Suggested fix:**
Return an empty `Comparison`/`nil`/`false` for a nil configuration, validate `i` in `Repeats`, or
make the functions unexported / document and test the precondition. Similar zero-value methods
(`ConfigurationResults.Values`, `Summarised`, `Disagreeing`, `StoredRuns`) should also guard nil
receivers if kept exported.

---

### 6. Low / suspected — `actionFrame.collect` selects the first derivation error in map order

**Confidence:** suspected (static code inspection; no public runnable reproducer is feasible — see
why below).

**Location:** `internal/exec/runtime/action_frame.go:1649-1674` (`collect`, loop at 1665-1672).

**Description / why it matters:**
`latestSubactions()` returns a map; `collect` recurses over it with:
```go
for name, sub := range f.latestSubactions() {
	if sub.repetition > 0 {
		continue
	}
	if err := sub.collect(prefix+name+".", into); deriveErr == nil {
		deriveErr = err
	}
}
```
If two subactions have failing binding derivations when `ActionExecutor.ResultsWithError` calls
`root.collect`, the returned error is whichever subaction the map iteration reaches first. The
value map is unordered anyway, but `ResultsWithError`'s error is an observable diagnostic, so this
violates the deterministic-diagnostics rule. Note this is latent today for normal models: child
frames' binding cells are frozen in `endPerformance` (`action_frame.go:782`) before collection, and a
failing child binding normally fails the run earlier; a future code path that leaves two
non-frozen failing cells at collection would expose the nondeterminism.

**Reproduction / Evidence (infeasible runnable repro; static evidence):**
A standalone program under `review/repros/runtime/` cannot construct `actionFrame` or its
unexported `subactions` map or set a child `bodyCells` binding, and normal action execution freezes
child bindings before collection. The exact source evidence is:
```sh
nl -ba internal/exec/runtime/action_frame.go | sed -n '1664,1673p'
```
Observed output:
```text
  1664		}
  1665		for name, sub := range f.latestSubactions() {
  1666			if sub.repetition > 0 {
  1667				continue
  1668			}
  1669			if err := sub.collect(prefix+name+".", into); deriveErr == nil {
  1670				deriveErr = err
  1671			}
  1672		}
  1673		return deriveErr
```
The map is built by `latestSubactions` (`action_frame.go:1677-1688`) and iterated in Go's
randomized map order, so with two failing subactions the first error is not stable.

**Verification result:** Not dynamically reproduced from a public API; verified statically from the
source above (unexported internal state, and child cells are frozen before collection). The issue is
a determinism hazard / latent defect rather than a confirmed current model-level failure.

**Suggested fix:**
Iterate `latestSubactions()` in sorted name order (or collect subaction errors keyed by name and
sort them), matching the determinism principle in `AGENTS.md` §11.1.

---

### 7. Low / suspected — `runtrace` timeline misplaces action marks on a state lane and loses record order within one instant

**Confidence:** suspected (the action-mark half is confirmed with a runnable reproducer; the
same-instant terminate/entry half is verified statically because no public API can record
`TraceTerminate`).

**Locations:**
- `internal/exec/runtrace/timeline.go:133-143` (`TraceChoice`/`TraceGuard` fall back to
  `laneForObject` when the origin behavior has no state lane)
- `internal/exec/runtrace/timeline.go:100-117` (groups keep states and terminated records in
  separate slices, losing per-record order within an instant)
- `internal/exec/runtrace/timeline.go:286-324` (`apply` deletes all active states whenever any
  terminate is in the instant group)

**Description / why it matters:**
A trace from an object that exhibits a state machine and also performs an action can contain a
`TraceChoice`/`TraceGuard` whose `Origin.Behavior` is the action symbol. `timeline` has no lane for
that key, so `laneForObject` returns the first lane for the object — the state machine lane — and
the action's guard/choice mark is rendered as if it occurred on the state timeline. Separately,
same-instant state records and terminate records are partitioned (`group.states` vs
`group.terminated`); `apply` processes all state records and then wipes every active state because
`terminated` is true, so a terminate followed by an entry of the same lane at the same instant is
rendered as empty rather than showing the re-entered state.

**Reproduction / Evidence:**
Runnable part (action mark attached to state lane):
```sh
go run ./review/repros/runtime/runtrace_mark_attach
```
Expected wrong output:
```text
lanes=1 marks=1
state-machine lane '#1.Machine' carries guard mark: "unevaluable guard decision: transition 1->left: division by zero (not selected)"
```
The reproducer records a state entry with `Origin.Behavior = Machine` and an unevaluable-guard
note with `Origin.Behavior = Action` on the same object; the only lane is the state-machine lane
and it receives the action mark.

Static evidence for the same-instant terminate/entry half (runnable repro is infeasible from
outside the runtime package because `TraceRecorder.recordStateTerminate` is unexported and a real
state executor never re-enters the same behavior/object lane after terminating):
```sh
go doc github.com/Open-MBEE/OpenSysML/internal/exec/runtime.TraceRecorder
nl -ba internal/exec/runtrace/timeline.go | sed -n '100,117p;286,324p'
```
Observed output (abridged; see the two ranges):
```text
... TraceRecorder methods include RecordAccept, RecordNote, RecordSend,
RecordStateEntry, RecordStateExit, RecordStateTransition, Records, ...;
no exported RecordStateTerminate exists
  100		for _, record := range records {
  101			if record.Kind != runtime.TraceEntry && record.Kind != runtime.TraceExit && record.Kind != runtime.TraceTerminate {
  102				continue
  103			}
  ...
  111			if record.Kind == runtime.TraceTerminate {
  112				group.terminated = append(group.terminated, record)
  113			} else {
  114				group.states = append(group.states, record)
  ...
  286	func (lane *timelineLane) apply(records []runtime.TraceRecord, terminated bool) ...
  318		}
  319		if terminated {
  320			for key := range lane.states {
  321				delete(lane.states, key)
  322			}
```
The separate `terminated` boolean makes `apply` clear the lane after applying entries/exits,
regardless of whether an entry record came after the terminate at the same instant.

**Verification result:** Action-mark misattachment reproduced by running the reproducer. The
same-instant ordering behavior verified statically (unexported TraceTerminate recording prevents a
standalone public reproducer); no conformance/golden test covers same-lane terminate-then-entry at
one instant.

**Suggested fix:**
For marks with an `Origin.Behavior` that has no lane, either create a lane for that behavior or
attach the mark only to a lane with the same behavior/object identity (do not blindly use
`laneForObject` when the behavior differs). For same-instant groups, preserve record order in one
slice and apply terminate at its position (or record whether a later entry occurred after the
terminate) instead of wiping the final configuration with a separate boolean.

---

## Coverage summary

**Examined:**
- `internal/exec/runtime`: state executor (`state_executor.go`, `state_route.go`, `state_region_*.go`,
  `state_change_trigger.go`, `state_space*.go`, `state_ids.go`), action executor and body/subflow
  machinery (`action_executor.go`, `action_frame.go`, `action_body_run.go`, `action_subflow.go`,
  `action_choice.go`, `action_terminate.go`), signals/event bus (`signal.go`, `perform.go`), clock
  and advance (`clock.go`, `advance.go`), scheduler/policies (`scheduler.go`, `replay.go`,
  `explore.go`, `explore_queue.go`, `explore_probability.go`), snapshots/journaling (`snapshot.go`,
  `held_image_behavior.go`), context/instance lifecycle, traces (`trace.go`), diagnostics/errors,
  budgets, Monte Carlo (`montecarlo*.go`), tool execution (`tool.go`), and representative
  conformance/robustness tests and fixtures.
- `internal/exec/runtrace`: `runtrace.go`, `timeline.go`, `sequence.go` and their tests/goldens.
- `internal/exec/simresults`: `simresults.go`, `compare.go`, and tests plus CLI/REPL callers.

**Commands run:**
- `go test ./internal/exec/runtime ./internal/exec/runtrace ./internal/exec/simresults -count=1`
  — passed (`runtime` 540.841s, `runtrace` 1.023s, `simresults` 0.036s).
- `go vet ./internal/exec/runtime ./internal/exec/runtrace ./internal/exec/simresults` — clean.
- All six reproducers under `review/repros/runtime/` — verified with
  `go run ./review/repros/runtime/<name>` (see `review/repros/runtime/README.md`).
- Static evidence commands for findings 6 and 7 — verified exact output as quoted above.
- Targeted temporary probe tests for state release, duplicate state paths, trace Clear retention,
  malformed `Value`, and `simresults` nil inputs (temporary files removed afterward).

**Positive observations:**
- The action/state conformance suite (2,241 expected cases, 954 trace goldens) passes, including
  scheduler policy sweeps and exploration checks; no panics or hangs were observed in the tested
  suite.
- Budgets are typed, checked consistently, and saturating (`ErrStepLimitExceeded`,
  `ErrActionStepLimitExceeded`, `ErrStateEventLimitExceeded`, `ErrDoStepLimitExceeded`,
  `ErrElementLimitExceeded`, integer-size and instance bounds).
- Action/state executors consume the lowered `ActionGraph`/`StateGraph`; the old test-only
  `TransitionEdge` fallback has been removed; constructor-succeeds/`initialize()`-errors behavior
  is consistently covered.
- Determinism is generally deliberate: ordered heaps, sorted choice alternatives, sorted map keys
  for rendered outputs/coverage, canonical set order, and explicit seeded/exploration policies.
- `runtrace` and `simresults` are deterministic in their normal paths and have good golden/edge
  coverage; the findings there are edge/API issues rather than normal-path failures.
