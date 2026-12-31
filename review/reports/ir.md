# IR and lowering review

Area: `internal/ir/**` (`lower`, `program`, `queryplan`, `view`, `docplan`, `imagefile`) and related tests.
Mode: read-only review with standalone probes under `review/repros/ir/`; no tracked files were modified.

## Audit summary

| # | Severity | Confidence | Finding | Reproduction / evidence | Verified |
|---|----------|------------|---------|--------------------------|----------|
| 1 | Medium | confirmed | `Rendering.Clone()` incomplete deep copy | `review/repros/ir/clone_aliasing` | exit 1, five fields shared |
| 2 | Medium | confirmed | Join validation ignores pseudostate sources | `review/repros/ir/join_pseudostate` | `ToStateGraph` nil error, 0 `JoinPlans`, exit 1 |
| 3 | Medium | confirmed | Redefined inherited state attribute reorders | `review/repros/ir/state_attribute_order` | order `b,a`, exit 1 |
| 4 | Low | confirmed | `docplan` `Shown` map alias + nil `*Plan` panic | `review/repros/ir/docplan_api_immutability` | alias true, panic true, exit 1 |
| 5 | Low | confirmed | Exported `lower` nil-input panics | `review/repros/ir/lower_nil_api` | three panics, exit 1 |
| 6 | Low | confirmed (`ExprTable.Intern`) / suspected (`DeferredSubflow.unfold`) | Unsynchronized lazy graph mutation | `review/repros/ir/concurrency_race` + `unfold_static.sh` | wrong IDs or panic, exit 1; static count=0 synchronizers |
| 7 | Low | confirmed | Existing tests do not cover defects 1–5 | package tests pass while repros fail; grep evidence | verified |

All repro instructions are also in `review/repros/ir/README.md`. Commands below are run from the repository root.

---

## 1. Medium (confirmed) — `Rendering.Clone()` is not a deep copy for several exported fields

- **What/where:** `internal/ir/view/clone.go:5-69`, exported fields at `internal/ir/view/view.go:350-435` and `556-661`. `Clone()` is documented as a deep copy ("without letting its nodes or rows be changed underneath it"), and `docir.Content.Rendering()` hands callers `c.rendering.Clone()`. The implementation copies `Roots`, `Edges`, `Rows`, `Frame`, etc., but leaves these mutable fields shared with the original:
  - `Node.Typings []string` and `Node.InheritedFrom []Origin` (`clone.go:52` shallow struct copy; neither slice is cloned);
  - `Rendering.Shown map[Element]bool` (`clone.go:9` copies the map header);
  - `Rendering.Lanes []Lane` including each lane's `Spans`, `Span.Triggers`, `Span.Through`, `Transitions`, `Marks` slices;
  - `Rendering.Included []Origin`.
- **Impact:** a caller who mutates a clone obtained from `Content.Rendering()` mutates the stored plan's rendering and every later consumer's copy, violating the immutability contract that the clone doc states.
- **Reproduction:** `go run ./review/repros/ir/clone_aliasing`
- **Expected failing output:**
  ```
  Node.Typings                 shared=true
  Node.InheritedFrom           shared=true
  Rendering.Shown              shared=true
  Rendering.Lanes              shared=true
  Rendering.Included           shared=true
  FAIL: Clone left mutable state shared with the original
  ```
- **Verification result:** reproduced; exit status 1 on the current tree.
- **Suggested fix:** deep-copy every exported slice/map in `Clone`/`cloneNodes`: `Typings`, `InheritedFrom`, `maps.Clone(Shown)`, `Lanes` (all nested slices), and `Included`; extend `TestRenderingClone` to assert each field is independent.

## 2. Medium (confirmed) — Join validation ignores incoming transitions from pseudostates

- **What/where:** `internal/ir/lower/join_check.go:20-45` (`checkJoin` only loops over `g.States` and `g.Transitions[state]`); `StateGraph` docs at `internal/ir/lower/state_graph.go:221-229` say fork/join plans are checked when the graph is built. The runtime has a defensive check only at execution time: `internal/exec/runtime/state_executor.go:3743-3757` (`joinIncoming` also scans only states) and `3909-3924` (`joinSources` explicitly rejects a pseudostate source with `join %s: incoming source must be a state, got %T`).
- **Impact:** a join reached by a transition leaving a junction/choice pseudostate is not seen during lowering. With a state source plus a pseudostate route, `len(sources) < 2` returns `nil` and records no `JoinPlan`; the invalid model appears to lower cleanly and the error is deferred to runtime instead of being a typed lowering error. The lowered IR is incomplete (`JoinPlans` omits the join) and error timing violates the lowering/runtime contract.
- **Reproduction:** `go run ./review/repros/ir/join_pseudostate` (parallel machine with `transition first j then sync` where `j` is a junction, plus a state transition into `sync`).
- **Expected failing output:**
  ```
  ToStateGraph error: <nil>
  JoinPlans entries: 0
  FAIL: invalid join was accepted at lowering and has no JoinPlan
  ```
- **Verification result:** reproduced; exit status 1 on the current tree. The runtime guard at `state_executor.go:3916-3921` confirms the model is invalid and merely caught late.
- **Suggested fix:** in `checkJoin`, scan all transition sources (`g.transitionSources()`, or states plus `g.Pseudostates`) for transitions whose `Target == join`; reject non-`*ast.StateNode` sources with a typed lowering error, and count all incoming segments for the `len < 2`/duplicate-region checks. Keep the runtime guard as defence.

## 3. Medium (confirmed) — Redefining an inherited state attribute moves it after later attributes

- **What/where:** `internal/ir/lower/state_inheritance.go:627-650`, called at `internal/ir/lower/state_graph.go:404,720`. On a redefinition (`g.redefinesAttribute` true), line 643 does `kept = slices.Delete(kept, i, i+1)` and line 648 appends the nearer attribute at the end.
- **Impact:** declaration order of `StateGraph.Attributes` changes whenever the redefined inherited attribute was not last. The function comment says the nearer declaration "takes the place of a farther one it redefines", and `StateExecutor.initializeAttributes` (`internal/exec/runtime/state_executor.go:437`) evaluates defaults sequentially in `graph.Attributes` order; a later-declared attribute's default can now be evaluated before the attribute it references.
- **Reproduction:** `go run ./review/repros/ir/state_attribute_order` (Base declares `attribute a default = 1; attribute b = a + 1;`; Machine redefines `attribute :>> a = 5;`).
- **Expected failing output:**
  ```
  StateGraph.Attributes order: b,a
  FAIL: redefining inherited attribute a moved it after b; expected a,b
  ```
- **Verification result:** reproduced; exit status 1 on the current tree.
- **Suggested fix:** when `g.redefinesAttribute` is true, replace the existing slot in place (`kept[i] = attr`) rather than deleting and appending; keep the shadowing branch unchanged. Add a lowering test asserting attribute order across redefinition.

## 4. Low (confirmed) — `docplan` hands out mutable `DiagramRef.Shown()` map and panics on nil `*Plan`

- **What/where:** `internal/ir/docplan/plan.go:336` (`Shown` returns `d.shown` directly); `internal/ir/docplan/plan.go:491-503` (`Compiled` guards `p != nil`, but `Name`, `Title`, `Content`, `Origin` dereference `p`); pointer-receiver `QueryRef`/`DiagramRef` methods at `plan.go:278-342` also lack nil guards.
- **Impact:** `Plan` is documented as immutable, but a caller can mutate the compiled plan's map via `Diagram().Shown()`. Separately, `(*Plan)(nil).Compiled()` tolerates nil while `(*Plan)(nil).Name()` panics, contrary to the exported nil-safety rule in `AGENTS.md` §11.1.
- **Reproduction:** `go run ./review/repros/ir/docplan_api_immutability` (compiles a document containing `show = "all"` then mutates the returned `Shown()` map and inspects the plan again; then calls `nilPlan.Compiled()` and `nilPlan.Name()`).
- **Expected failing output:**
  ```
  DiagramRef.Shown() aliases the plan's map: true
  nil Plan.Compiled(): false
  (*Plan)(nil).Name() panics: true
  FAIL: mutable Shown alias and nil *Plan panic reproduced
  ```
- **Verification result:** reproduced; exit status 1 on the current tree.
- **Suggested fix:** return `maps.Clone(d.shown)` from `Shown()` (as `docir.Content.Options()` does), and add `p == nil` guards to the pointer-receiver `Plan` accessors (and `QueryRef`/`DiagramRef` accessors) returning zero values consistently with `Compiled`.

## 5. Low (confirmed) — Exported lowering entry points panic on nil inputs

- **What/where:** `internal/ir/lower/state_space.go:179-184`: `StateSpaceKindOf(nil, model)` returns `NotStateSpace`, then line 183 dereferences `action.Name`. `internal/ir/lower/calc.go:110-111,129-145`: `PredicateKind`, `isVerificationCase`, and `CalcKind` dereference `sym.Decl` without a nil check.
- **Impact:** exported lowering APIs with typed error returns panic on nil inputs instead of returning a typed error/zero value, violating `AGENTS.md` §11.1 ("Exported functions must tolerate nil and zero values... return a typed error instead of panicking").
- **Reproduction:** `go run ./review/repros/ir/lower_nil_api`
- **Expected failing output:**
  ```
  lower.ToStateSpaceDynamics(nil) panics: runtime error: invalid memory address or nil pointer dereference
  lower.CalcKind(nil) panics: runtime error: invalid memory address or nil pointer dereference
  lower.PredicateKind(nil) panics: runtime error: invalid memory address or nil pointer dereference
  FAIL: exported lowering APIs panic on nil inputs
  ```
- **Verification result:** reproduced; exit status 1 on the current tree.
- **Suggested fix:** guard `action == nil` in `ToStateSpaceDynamics` and return an `ErrUnsupportedStateSpace`-wrapped typed error; guard `sym == nil` in `CalcKind`, `PredicateKind`, `isVerificationCase` (and audit sibling helpers such as `ToCalc`/`ToPredicate`).

## 6. Low (confirmed for `ExprTable.Intern`; suspected for `DeferredSubflow.unfold`) — Lazy graph mutation has no synchronization on shared graphs

- **What/where:**
  - `internal/ir/lower/expr.go:33-52`: `ExprTable.Intern` reads `t.interned[key]`, calls `t.Lower` (which appends to `t.entries` at `expr.go:126-133,210-212`), then writes `t.interned[key]`, all without locking.
  - `internal/ir/lower/action_subflow.go:52-78`: `DeferredSubflow.unfold` reads/writes `d.done`, `d.graph`, `d.err`, and mutates `root.unfolded` map with no lock.
  - Callers that use these lazily on a shared lowered graph: `internal/ir/lower/graph_questions.go:107` (`ActionGraph.ExpressionOf` calls `g.Exprs.Intern` on demand), `internal/exec/runtime/action_node_ref.go:88` (debug breakpoint resolution calls `sub.Unfold()`), and `internal/exec/runtime/model.go:555-558` describes the lowered graph as "a function of the model alone, completed only by Subflow.Unfold's own lazy memo". By contrast, `ActionGraph`/`StateGraph` footprints and incoming edges do use `sync.Once`/mutexes (`action_graph.go:67-75`, `state_graph.go:176-182`).
- **Impact:** if one lowered graph/table is used from concurrent contexts (or debugger breakpoint queries run alongside execution), interning can return two different IDs/duplicate entries for one expression or panic on a raced slice; deferred unfolding can race on its fields and root map, duplicate lowering, or crash. This is latent when every execution gets its own model/table, but the exported `ActionGraph.ExpressionOf`/`Subflow.Unfold` APIs and the model comment invite shared read-only use.
- **Reproduction (confirmed part):** `go run ./review/repros/ir/concurrency_race`
  - Expected failing output (both observed across runs; exit nonzero either way):
    ```
    iter 0: same expression interned to different ids 2 and 1
    FAIL: ExprTable.Intern is not safe for concurrent use
    ```
    or a panic from the raced slice:
    ```
    panic: runtime error: index out of range [10526] with length 10524
    ... internal/ir/lower/expr.go:212
    ```
  - Verification result: reproduced in 5/5 runs (panics on several runs, duplicate IDs on others), always exit nonzero.
- **Static evidence for `DeferredSubflow.unfold`:** a runnable race test needs the Go race detector, which fails to link in this environment:
  ```
  $ go run -race /tmp/opencode/racecheck/main.go
  # command-line-arguments
  runtime.(*mspan).setUserArenaChunkToFault: relocation target __tsan_free not defined
  ...
  ```
  Deterministic static check: `./review/repros/ir/concurrency_race/unfold_static.sh` prints `action_subflow.go:52-78`, shows `d.done`/`d.graph`/`d.err`/`root.unfolded` read/write at lines 53-74, and prints `synchronizers in unfold(): count=0`.
  - Verification result: script runs deterministically; output as described. Label for this half remains suspected (no runtime race detector available), though the code path is plainly unsynchronized.
- **Suggested fix:** synchronize deferred unfolding (e.g. `sync.Once`/mutex per subflow and per root `unfolded` map, or lower all deferred bodies before sharing), and synchronize `ExprTable.Intern`/`Lower` mutation (mutex, immutable prebuilt tables, or per-caller tables). Keep read paths lock-free where possible.

## 7. Low (confirmed) — Existing tests do not cover defects 1–5

- **What/where:** `internal/ir/view/direction_test.go:97-126` (`TestRenderingClone` mutates only roots' name/edges/columns/rows/notices, not `Typings`/`InheritedFrom`/`Shown`/`Lanes`/`Included`); `internal/ir/lower/join_check_test.go` has no pseudostate-source join case; `internal/ir/lower/state_inherited_test.go` has no redefined-attribute order assertion; `internal/ir/docplan` has no test for mutating `Shown()` or nil `*Plan`; `internal/ir/lower` has no nil-input tests for `ToStateSpaceDynamics`/`CalcKind`/`PredicateKind`.
- **Impact:** the current suite stays green while all five repros fail, so these regressions can land unnoticed.
- **Reproduction / evidence:** the package tests pass:
  ```
  $ go test -count=1 ./internal/ir/lower ./internal/ir/queryplan ./internal/ir/program ./internal/ir/imagefile ./internal/ir/docplan
  ok github.com/Open-MBEE/OpenSysML/internal/ir/lower  1.454s
  ok github.com/Open-MBEE/OpenSysML/internal/ir/queryplan 0.568s
  ok github.com/Open-MBEE/OpenSysML/internal/ir/program 0.017s
  ok github.com/Open-MBEE/OpenSysML/internal/ir/imagefile 0.017s
  ok github.com/Open-MBEE/OpenSysML/internal/ir/docplan 2.444s
  ```
  while each command in Findings 1–5 (`go run ./review/repros/ir/clone_aliasing`, `.../join_pseudostate`, `.../state_attribute_order`, `.../docplan_api_immutability`, `.../lower_nil_api`) prints `FAIL` and exits 1. Static checks:
  ```
  $ grep -n "Typings\|InheritedFrom\|Shown\|Lanes\|Included" internal/ir/view/direction_test.go internal/ir/view/annotation_test.go internal/ir/view/geometry_test.go internal/ir/view/picture_test.go
  # only unrelated Options/Shown render tests; no Clone-field assertions
  $ grep -n "PseudostateNode\|join.*pseudo\|junction.*then sync\|choice.*then sync" internal/ir/lower/join_check_test.go
  # no matches
  $ grep -rn "nil.*Plan\|Shown()" internal/ir/docplan/*_test.go
  internal/ir/docplan/diagram_test.go:523: if shown := reference.Shown(); !shown.Has(...)  # read-only check only
  ```
- **Verification result:** verified on the current tree; each repro fails while existing packages pass.
- **Suggested fix:** add regression tests alongside the fixes for Findings 1–5 (extend `TestRenderingClone`, add pseudostate join lowering test, add redefined-attribute order test, add docplan alias/nil tests, add exported nil-input tests).

---

## Coverage summary

Examined core IR and lowering files: `program/*` (identity, Expr/Calc/vertices), `lower/*` (action graph/nodes/subflow/inheritance, state graph/inheritance/transition/entry/join/fork/probability/behaviors/RTC/state-space, calc/case/statement ordering, connections, sequence graph, bindings, footprints, expression lowering), `queryplan/*` (compiler, columns, navigation, inline, plan/errors), `docplan/*` (compiler, markup bodies/sections, plan, markup markdown/asciidoc/math), `imagefile`, and selected `view` files (`view.go`, `clone.go`, `walk.go`, `narrow.go`, `queryresult.go`, `dot_ortho.go`, `standin.go`, layout/route entry points); inspected related runtime consumers in `state_executor.go`, `action_subflow.go`, `action_frame.go`, `model.go`.

Commands run:
- `go test ./internal/ir/lower ./internal/ir/queryplan ./internal/ir/program ./internal/ir/imagefile` — all pass.
- `go test ./internal/ir/docplan` — passes.
- `go test -count=1 ./internal/ir/lower ./internal/ir/queryplan ./internal/ir/program ./internal/ir/imagefile ./internal/ir/docplan` — all pass.
- `go test ./internal/ir/...` — lower/queryplan/program/docplan/imagefile pass; `internal/ir/view` fails in pre-existing environment-sensitive `TestQuotedNameEscapesDecodeInLabels` because `dot -Tsvg` emits `Warning: no value for width of non-ASCII character 194` (Graphviz warning, unrelated to code change).
- All six repro commands under `review/repros/ir/` were run and verified as described above; `./review/repros/ir/concurrency_race/unfold_static.sh` was run and verified.

Positive observations:
- Lowering generally has strong provenance and identity coverage: node/state/region/pseudostate/transition IDs are deterministic via ordered tables/lists, `Provenance` has nil-safe bounds checks, and expression interning keys by node+scope.
- State-machine lowering has substantial explicit coverage for inheritance materializations, parallel regions, RTC, join/fork plans, probability groups, and transition guards/effects. Queryplan plan/compiler immutability is carefully guarded (`Expression.Arguments`, `Quantity`, `Program.Definitions` clone), and error kinds are exhaustively typed.
