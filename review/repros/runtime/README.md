# Runtime review reproducers

Run each program from the repository root with
`go run ./review/repros/runtime/<name>`. Each exits 0 and prints the current
(undesired) behavior. See `review/reports/runtime.md` for full explanations,
locations, expected output, and the two findings whose reproduction is static
only (unexported runtime state / `TraceTerminate`).

- `trace_clear_leak`: `runtime.TraceRecorder.Clear` leaves every record (and its
  `Origin.Object`) in `Records()`; the REPL uses an unbounded recorder and only
  calls `Clear`, so a long-lived tracing session accumulates records and objects.
  Expected wrong output:
  `after Clear: entries=0 records=1 retainedInstance=true`.
- `state_data_duplicate_path`: two parallel states with the same written path
  share one `StateData` key, and map iteration over `stateAttrs` makes the value
  nondeterministic (`1` and `2` both seen over 100 calls). Expected wrong output:
  `value of StateData()[r.s.v] over 100 calls: map[1:N 2:M]` (both values
  present; exact counts vary).
- `state_release`: `StateExecutor.Release` has no released flag; a released
  executor still accepts `RunToCompletion`/`SendSignal` instead of returning
  `ErrExecutorReleased` as `ActionExecutor` does. Expected wrong output:
  `RunToCompletion after Release: err=<nil> isErrExecutorReleased=false` and
  `events queued after SendSignal on released executor: 2`.
- `format_value_panic`: `runtime.FormatValue(Value{Kind: runtime.ValArray})`
  dereferences a nil payload and panics; several `ValueKind` arms in
  `FormatValue` and `Outcome`'s object speller lack the nil checks that
  `FormatTraceValue` has. Expected wrong output:
  `recovered panic: runtime error: invalid memory address or nil pointer dereference`.
- `simresults_nil_panic`: exported `simresults.Compare(nil, ...)` and
  `StoredDistribution(nil, ...)` panic on nil configuration, and
  `Results.Repeats(-1)` panics with index out of range. Expected wrong output:
  three recovered panic lines (`nil pointer dereference` twice, then
  `index out of range [-1]`).
- `runtrace_mark_attach`: a choice/guard mark whose `Origin.Behavior` is an action
  symbol is attached by `runtrace.Timeline` to the object's state-machine lane via
  `laneForObject`, even though no lane has that behavior. Expected wrong output:
  `lanes=1 marks=1` and
  `state-machine lane '#1.Machine' carries guard mark: "unevaluable guard decision: transition 1->left: division by zero (not selected)"`.

Static-only findings in the report:
- Finding 6 (`actionFrame.collect` map-order first error) cannot be driven from an
  external Go package because `actionFrame`/`subactions`/`bodyCells` are
  unexported and child binding cells are frozen before collection; report quotes
  the exact `nl -ba internal/exec/runtime/action_frame.go` evidence.
- Finding 7's same-instant terminate/entry ordering cannot be recorded through the
  public `TraceRecorder` API (`recordStateTerminate` is unexported); report quotes
  exact `go doc` and `nl -ba internal/exec/runtrace/timeline.go` evidence. Its
  action-mark half is the runnable `runtrace_mark_attach` reproducer.
