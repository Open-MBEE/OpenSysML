# IR review reproducers

All commands run from the repository root. Each directory reproduces one finding
in `review/reports/ir.md`; expected failing output is noted below and in the
report. None of these files modify tracked code.

- `clone_aliasing` (Finding 1) — `view.Rendering.Clone()` leaves exported
  slices/maps shared with the original.
  Run: `go run ./review/repros/ir/clone_aliasing`
  Expected: prints five `shared=true` lines and `FAIL: Clone left mutable state
  shared with the original`, exits 1.
- `join_pseudostate` (Finding 2) — `lower.ToStateGraph` accepts a join fed by a
  transition from a junction pseudostate and records no `JoinPlan`.
  Run: `go run ./review/repros/ir/join_pseudostate`
  Expected: `ToStateGraph error: <nil>`, `JoinPlans entries: 0`,
  `FAIL: invalid join was accepted at lowering and has no JoinPlan`, exits 1.
- `state_attribute_order` (Finding 3) — redefining an inherited state attribute
  moves it after attributes that followed it.
  Run: `go run ./review/repros/ir/state_attribute_order`
  Expected: `StateGraph.Attributes order: b,a`,
  `FAIL: redefining inherited attribute a moved it after b; expected a,b`, exits 1.
- `docplan_api_immutability` (Finding 4) — `DiagramRef.Shown()` returns the
  planner's internal map, and `(*docplan.Plan)(nil).Name()` panics while
  `Compiled()` tolerates nil.
  Run: `go run ./review/repros/ir/docplan_api_immutability`
  Expected: `DiagramRef.Shown() aliases the plan's map: true`,
  `(*Plan)(nil).Name() panics: true`,
  `FAIL: mutable Shown alias and nil *Plan panic reproduced`, exits 1.
- `lower_nil_api` (Finding 5) — exported `lower.ToStateSpaceDynamics(nil, ...)`,
  `lower.CalcKind(nil)` and `lower.PredicateKind(nil)` panic instead of
  returning typed errors.
  Run: `go run ./review/repros/ir/lower_nil_api`
  Expected: three `panics: runtime error: invalid memory address or nil pointer
  dereference` lines and `FAIL: exported lowering APIs panic on nil inputs`,
  exits 1.
- `concurrency_race` (Finding 6) — concurrent `ExprTable.Intern` on one table
  mutates its entries map/slice unsynchronized.
  Run: `go run ./review/repros/ir/concurrency_race`
  Expected: either `iter 0: same expression interned to different ids ...` plus
  `FAIL: ExprTable.Intern is not safe for concurrent use`, or a panic
  `index out of range [...]` from `internal/ir/lower/expr.go:210-212` (both
  observed; exit nonzero either way).
  Static evidence for the `DeferredSubflow.unfold` half (race detector is broken
  in this environment, see report): `./review/repros/ir/concurrency_race/unfold_static.sh`.
- Existing-test coverage gaps (Finding 7) are evidenced by the five repros above
  continuing to fail while the existing package tests pass; see the report for
  the exact commands and observed output.
