# An execution-owned IR

A design for giving the lowered execution graphs their own identity, so that the runtime no
longer depends on the lifetime or the shape of the syntax tree. Status: **in progress**; steps
1–6 and 7a–7f are merged into `develop`, and the
[migration stack](#migration-as-a-stack-of-pull-requests) lists what remains: the rest of 9,
and 10.
The change it describes is the
[roadmap](../project/roadmap.md)'s "an execution-owned IR" item under package layering; the
layering it completes is in [the architecture](architecture.md#architecture-layers), and the
executor it changes underneath is described in [the action executor](design/action-executor.md).

Every count below was taken on `develop` at the commit this document was first written against,
over non-test Go files, with the commands quoted beside it; re-run them before relying on a
figure, since the codebase moves. The exceptions are the `internal/ir/lower` and
`internal/exec/runtime` rows of the package figures, the two counts in the command block and the
figures marked "now" below, re-measured the same way on `develop` at `dd05a85437` after step
6b-2; the first-written value follows in parentheses where a later paragraph itemizes it.

## Contents

1. [The problem](#the-problem)
2. [Inventory](#inventory)
3. [What the runtime needs from each reference](#what-the-runtime-needs-from-each-reference)
4. [The proposed IR](#the-proposed-ir)
5. [Migration as a stack of pull requests](#migration-as-a-stack-of-pull-requests)
6. [Risks and open decisions](#risks-and-open-decisions)

## The problem

The package layering is in place: `internal/` is `syntax/ semantic/ ir/ check/ exec/ translate/
doc/ workspace/ frontend/`, a package imports only the layers below it, and
`tests/hygiene/layering_test.go` fails the build on a violation. Under that layering the runtime
already consumes lowered graphs (`internal/ir/lower`'s `ActionGraph` and `StateGraph`) rather than
`symbols.Symbol.Decl`, and it imports neither `internal/syntax/parser` nor `internal/check/passes`
(both are explicit forbidden edges in the layering test; the parser reaches the runtime only
through the caller-installed `runtime.ExpressionParser` seam, `internal/exec/runtime/model.go`,
and argument typing through `semantics.ArgumentTyper`, `internal/semantic/semantics/invocation.go`).

What is missing is a layer that *owns* the execution structure. The lowered graphs are side
tables keyed by AST nodes: an action node's identity is its `ast.Node` pointer
(`ActionGraph.Nodes []ast.Node`, `Edges map[ast.Node][]ActionEdge`), a state's identity is its
`*ast.StateNode` (`StateGraph.States []*ast.StateNode`, `Behaviors map[*ast.StateNode]…`),
and the executors' *own* state — the active configuration, history, the token queue, breakpoints,
snapshots and held images — is keyed the same way (`stateConfiguration.simpleState
*ast.StateNode`, `actionFrame.subactions map[ast.Node]*actionFrame`). Expressions are not lowered
at all: `eval.go` interprets `ast.OperatorExpr`, `ast.InvocationExpr` and `ast.FeatureChainExpr`
directly and `compile.go` compiles the same tree into closures, and the calc shape
(`calcShape`, `runtime/invoke_calc.go`) is lowered inside the runtime rather than in `lower`.

This is the immutable-AST, side-table design `AGENTS.md` §4 requires, and it is not a defect. Its
costs are:

- **Lifetime.** A running executor, a held image or a debug session pins the syntax tree of every
  document it was lowered from. After an edit the workspace builds a fresh tree and scope for that
  document (`internal/workspace/model/document.go`), so a live session's pointers now name nodes
  no resolver knows; there is no way to re-anchor it except to start over.
- **Shape.** A change to an AST node type reaches `lower`, `check/passes`, `exec/runtime`,
  `exec/smt`, `exec/analysis/modelform`, `doc/queryexec` and `frontend/*` at once, because each
  of them type-switches on the node behind a graph key (`internal/frontend/grpc/session.go`
  asserts `t.Edge.Decl.(*ast.ControlFlowEdge)` to read `IsElse`, for one).
- **Testability and serialization.** The runtime cannot be exercised, snapshotted or compared
  without real trees; a graph has no canonical form, so nothing can be written beside a run or
  diffed between two versions of a model. The embedded target's
  [closed behavior IR](design/embedded-target.md#the-closed-behavior-ir) needs exactly the layer
  this document introduces.
- **Hot-path cost.** Every per-node lookup is a pointer-keyed map (`map[*ast.StateNode]…`,
  `map[ast.Node]…`), where a dense index into a slice would do.

The target is a lowered structure that owns its identity — an opaque id per node, edge and
expression, allocated by lowering — holds no `*ast.*` pointer on any path the executors take, and
keeps the way back to the syntax tree and the symbol table as an *origin* handle (document, span,
qualified name, element id) for diagnostics and for the LSP, REPL and gRPC back-references.

## Inventory

Method: a `go/ast` scanner over `internal/ir/lower` and `internal/exec/...` that lists every
struct field whose type mentions `ast.` and every function whose signature does, plus `rg` for
textual occurrence counts and `go list -deps` for the import closure.

```sh
go list -deps ./internal/exec/runtime | rg '^github.com/Open-MBEE/OpenSysML/' | sort -u
rg -o 'ast\.' internal/ir/lower/*.go internal/exec/runtime/*.go --glob '!*_test.go' | wc -l
rg -o 'ast\.StateNode' internal/exec/runtime/state_executor.go | wc -l   # 232
rg -o 'ast\.Node' internal/exec/runtime/action_executor.go | wc -l       # 27
```

### Package figures

| package | files | imports `syntax/ast` | `ast.` mentions | struct fields typed with `ast.` | functions with `ast.` in signature |
|---|---:|---:|---:|---:|---:|
| `internal/ir/lower` | 39 | 37 | 2535 | 226 | 559 (118 exported) |
| `internal/exec/runtime` | 198 | 117 | 2116 | 86 | 663 |
| `internal/exec/smt` | 11 | 5 | 115 | 15 | 29 |
| `internal/exec/solve` | 20 | 4 | 98 | 0 | 33 |
| `internal/exec/analysis/modelform` | 5 | 3 | 77 | 2 | 15 |
| `internal/exec/analysis` | 30 | 0 | 1 | 0 | 0 |
| `internal/exec/objref`, `engines`, `enginewire` | 4 | 0 | 0 | 0 | 0 |

Neither `lower` nor any `exec` package imports `internal/syntax/parser` or `internal/check/passes`.
`internal/exec/runtime` resolves names through `internal/semantic/symbols` (131 files) and
`internal/semantic/resolve` (9 files).

### The graphs (`internal/ir/lower`)

`ActionGraph` (`action_graph.go`) has 14 AST-typed or AST-keyed fields; `StateGraph`
(`state_graph.go`) has 44. Grouped by what the AST reference *is*:

| role | `ActionGraph` | `StateGraph` |
|---|---|---|
| node identity | `Nodes []ast.Node`, `Initial ast.Node`, `Finals []ast.Node` | `Machine`, `Initial *ast.StateNode`, `States []*ast.StateNode`, `Pseudostates []*ast.PseudostateNode`, `Terminates []*ast.Usage`, `TopRegions []*ast.StateRegion`, `CompositeStateOrder` |
| node-keyed side tables | `Edges`, `DataFlows`, `Bodies`, `footprints`, `Features`, `Scopes`, `Accepts`, `Subflows`, `StatementRuns`, `BlockNodes`, `declaredIn` (11 maps) | `StateScopes`, `Behaviors`, `HiddenStates`, `HiddenRegionOf`, `RegionState`, `PseudostateOwner`, `TerminateOwner`, `Transitions`, `behaviorFootprints`, `CompositeStates`, `RegionInitials`, `ParentState`, `RegionOwner`, `RegionOf`, `EntryTransitions`, `ForkPlans`, `ForkEntered`, `JoinPlans`, `StateAttributes`, `designatedInitials`, `completing`, `parallelState` and the private inheritance/materialization maps (`declOf`, `regionDecl`, `vertexOf`, `stateByDecl`, `completionOf`, `instanceOf`, `materializing`, `scopeOf`, `regionScopeOf`, `declaredIn`, `copiedFrom`, `behaviorScope`, `attributeScope`, `bodyOf`) |

The edge and statement records repeat the pattern. `ActionEdge{Source, Target, Guard, Decl
ast.Node}`, `ObjectFlow{Target, Decl}`, `Transition{Decl, Source, Target, Trigger, Guard
ast.Node}`, `EntryTransition{Decl, Guard ast.Node; Target *ast.StateNode}`; every `Statement`
variant carries the declaring node (`Assign.Node`, `Declare.Node`, `Block.Node`, `Loop.Node`,
`If.Node`, `Return.Node`, `Effect.Node`, `Unsupported.Node`) and its expressions (`Assign.Value`,
`Loop.Condition/Until/Collection`, `If.Condition`, `Return.Value`, `Send.Message`,
`Accept.Trigger`, `Attribute.Value`, `Feature.Value`, `Probability.Expr`, `ZeroCrossing.Guard`,
`BindingEnd.Expr`). `PinBinding` holds two node paths (`Path`, `OtherPath []ast.Node`). The plan
records (`ForkPlan`, `JoinPlan`, `StateBehavior`, `Place`, `Footprint.Control`) name states and
regions by pointer. Of the 148 fields first counted (226 now), by the scanner's heuristic, 16 are node identities, 16
are expression payloads, 9 are declaration handles (`Decl`), and the remaining 107 are
node-keyed tables, `ast` value enums, or the private state of the lowering itself.

Who writes them: only `lower` (constructors `ToActionGraph`, `ToActionGraphWith`,
`ToActionInterface`, `ToStateGraph`, `ToStateGraphWithEndpoints`, `CalcBody`, `ToBindings`,
`ToObjectConnections`, `LowerBehaviors`). Who reads them — textual `\.Field\b` matches, so an
upper bound that includes writes and same-named fields elsewhere:

| reader | matches | entry point |
|---|---:|---|
| `internal/exec/runtime` | 842 | `newActionExecutor` → `lower.ToActionGraphWith` / `ToActionInterface` (`action_executor.go`); `newStateExecutorForOccurrence` → `lower.ToStateGraphWithEndpoints` (`state_executor.go:208`) |
| `internal/check/passes` | 345 | behavior passes over `Transition.{Source,Target,Decl}` |
| `internal/frontend` (`lsp`, `grpc`, `repl`) | 213 | `lsp/debug.go:546` walks `Nodes`/`Subflows`; `grpc/session.go:622` reads `Edges`/`Decl` |
| `tools/` (referee, doc counts) | 212 | `tools/referee/fuml/validate.go:31`, `tools/referee/pssm/validate.go:31` lower directly |
| `internal/exec/analysis`, `modelform` | 162 | `modelform/graphs.go:108–151` lowers and builds model-form graphs |
| `internal/exec/smt` | 155 | `support.go`, `encode.go` carry `*lower.ActionGraph`; `engine.go:185` passes `exec.Graph()` |
| `internal/ir/view` | 128 | diagram views over `Edges`, `States`, `Transitions` |
| `internal/doc/queryexec` | 58 | `states.go:201,227` takes `*lower.StateGraph` |
| `internal/exec/solve` | 10 | via runtime interfaces only; no direct lowering call |
| `internal/translate/export` | 0 | RDF/XMI export does not read the execution graphs |

Materialization (`runtime/materialize.go`) walks instances and features and never obtains a
graph. No cache of lowered graphs exists anywhere: every entry point above re-lowers.

### The runtime's own state (`internal/exec/runtime`)

86 AST-typed fields across 37 files now; 108 across 32 when first written, itemized here:

| file | fields | what they are |
|---|---:|---|
| `state_executor.go` | 19 | `stateConfiguration{simpleState *ast.StateNode; regionStates map[*ast.StateRegion]*ast.StateNode}`, `StateExecutor{stateAttrs, stateStack, history, breakpointNodes, breakpointHit, pausedAt, leftAhead, enteredAhead}`, `historyRecord`, `FiredTransition{Decl, Source, Target, Owner ast.Node}`, `dispatchCandidate` |
| `held_image_behavior.go` | 9 | held-image copies of the frame and state tables above |
| `action_frame.go` | 8 | `actionFrame{node; subactions, pending, nested map[ast.Node]…; nodes []ast.Node}`, `nestedDelivery.path` |
| `state_route.go` | 8 | `route{target, choice, crossed, terminate}`, `junctionDraw.at`, `routeEnds` |
| `state_region_entry.go` | 7 | `regionEntry`, `lazyEntry` |
| `invoke_action.go` | 7 | `actionInvocation{target *ast.QualifiedName; args []ast.Node; named []ast.NamedArg; chain; expr *ast.InvocationExpr; referrer}` |
| `snapshot.go` | 5 | `stateCapture` (the serializable snapshot keeps `*ast.StateNode`) |
| `action_executor.go` | 4 | `NodeBreakpoint{Within []ast.Node; Node ast.Node}`, `Traversal.Within`, `breakpointVisit` |
| `state_unit_front.go` | 4 | `unitHead`, `firingScope` |
| `invoke_calc.go` | 3 | `calcShape{Nodes []ast.Node; ResultExpr ast.Node}`, `calcParameter.Default` |
| `model.go` | 3 | `Model{integerLiterals map[*ast.LiteralInteger]int64; realLiterals map[*ast.LiteralReal]float64; declared map[ast.Node]*symbols.Symbol}` |
| `condition.go`, `signal.go`, `action_body_run.go` | 3 each | expression payloads; `messageArgs`; work items keyed by node |
| `context.go` | 2 | `Context.bindingOwners map[featureValueRef]*ast.Usage`, `scopedMember.node` |
| `eval.go` | 2 | `invocationKey.node *ast.InvocationExpr` (cache key), `writtenArgument.expr` |
| `executor_common.go` | 1 | `Token.Location ast.Node` |
| `shape.go` | 1 | `EffectiveFeature.DefaultValue ast.Node` |
| `errors.go` | 0 | `NoValueError.Ref *ast.QualifiedName` is gone: the error carries the feature's `Symbol` |

Pointer identity is compared directly at `action_executor.go:137` (breakpoints),
`state_executor.go:2815,2918` (transition source matching), `check_moves.go:110`,
`lower/state_footprint.go:328` and `lower/join_check.go:37`.

Expression evaluation is two type switches over the tree: `EvalContext.eval` (`eval.go:302`,
18 cases: the literals, `MetadataAccessExpr`, `NullExpr`, `FeatureReference`, `QualifiedName`,
`FeatureChainExpr`, `OperatorExpr`, `SequenceExpr`, `CollectExpr`, `SelectExpr`,
`InvocationExpr`, `IndexExpr`, `ConstructorExpr`, `BodyExpr`) and `calcCompiler.compileNode`
(`compile.go:414`, 6 cases). Two further switches serve names (`subjectName`, `eval.go:1838`;
`chainText`, `eval.go:3064`). There are 663 AST-bearing runtime signatures now, 277 of them
naming a graph-structure node type (`*ast.StateNode`, `*ast.StateRegion`, `*ast.Usage`,
`*ast.PseudostateNode`); the 553 first counted were dominated by these two files and the state
executor (`state_executor.go` 123, `eval.go` 81, `state_route.go` 28,
`state_region_transition.go` 27, `action_executor.go` 24).

### Where a lowered graph goes after an edit

`reindexLocked` (`internal/workspace/model/workspace.go:317`) reparses only the edited document,
builds a fresh AST and scope tree, replaces the document in the shared index
(`symbols.Index.AddDocumentScope`, `internal/semantic/symbols/index.go:357`, which shares the
caller's scope tree so that "a symbol found through either is the same"), then `invalidateLocked`
(`workspace.go:339`) bumps the generation, hands the index changes to `resolver.Invalidate` and
propagates to dependent documents. Unchanged documents keep their trees, so a graph lowered from
them keeps valid pointers; a graph lowered from the edited document, or from anything that
resolved into it, is silently stale. Nothing detects that today because nothing caches graphs —
and nothing can cache them until they have an identity that is not the tree.

## What the runtime needs from each reference

Each AST reference in the inventory serves one of a small number of needs. The classification
below is the design's contract: **id** means the reference is only compared, used as a key or
followed to a neighbour, and an opaque id does the same job; **origin** means the reference is
only rendered — a name, a kind word, a span — for a diagnostic, a trace line, a hover or a
wire message, and an origin handle does the same job; **smell** means the runtime reads the
declaration's *content* through the reference, which is reconstruction from declarations and has
to move into lowering.

| reference | need | class | replacement |
|---|---|---|---|
| `ActionGraph.Nodes/Initial/Finals`, `ActionEdge.Source/Target`, `ObjectFlow.Target`, `Effect.Target`, `Subflows`, `BlockNodes`, `PinBinding.Path/OtherPath` | traverse, compare, key | id | `NodeID`; a path becomes `[]FlowNode`, each step named in the nested flow it is a node of |
| `StateGraph.States/Pseudostates/Terminates/TopRegions/Machine/Initial`, every `map[*ast.StateNode]`, `map[*ast.StateRegion]`, `map[*ast.PseudostateNode]` | traverse, compare, key | id | `StateID`, `RegionID`, `PseudoID`, dense slices indexed by id |
| `Transition.Source/Target`, `EntryTransition.Target`, `ForkPlan.Branches`, `JoinPlan.Regions` | route between vertices | id | `VertexRef{Kind, Index}` |
| node kind checks (`node.(*ast.InitialNode)`, `*ast.DecisionNode`, `*ast.ForkNode`, …) in runtime, smt, grpc, lsp | dispatch on kind | id | `NodeKind` enum on the node record |
| `ast.LoopKind`, `ast.FeatureDirection` values | enum | id | keep — value types from `ast` with no pointer; re-export from the IR package so consumers need not import `ast` |
| `*.Decl` on edges, transitions, bindings, `Inherited`, `FiredTransition.Decl/Owner`, `Token.Location`, `NoValueError.Ref`, `nodeDescription(node)`, `lower.DocOf`, `VertexKind`, `EndpointText` | name, kind word, span, doc string for messages and traces | origin | `Origin` handle; `nodeDescription` becomes `Origin.String()`; the doc string is lowered into the record once |
| `NodeBreakpoint.Node/Within`, `breakpointNodes`, `pausedAt`, `breakpointHit`, LSP `debugNode`, gRPC session nodes | identify a location across the process boundary and across edits | origin + id | `(GraphID, NodeID)` on the wire; re-anchoring by `Origin.Path` after an edit |
| `grpc/session.go`: `t.Edge.Decl.(*ast.ControlFlowEdge).IsElse` | a flag the declaration carries | smell (mild) | `ActionEdge.Else bool`, lowered |
| `ActionGraph.Scopes/declaredIn`, `StateGraph.StateScopes/scopeOf/…`, `actionFrame.scope` | resolve a name written in the body at run time | smell | with expression lowering, names resolve during lowering into `SymbolRef`/slot indices and the scope leaves the hot path; until then, `Scopes []*symbols.Scope` indexed by id (a semantic-layer handle, allowed) |
| `Model.declared map[ast.Node]*symbols.Symbol` | find the symbol of a declaration the runtime is holding | smell | the runtime holds symbols and ids, never declarations; drop |
| `Context.bindingOwners map[…]*ast.Usage` | the usage that owns a binding, for error text and redefinition | smell | `Origin` for text; the redefinition relation is lowered into `Binding` |
| `EffectiveFeature.DefaultValue ast.Node` | evaluate the default | expression | `ExprID` |
| `Model.integerLiterals/realLiterals` keyed by literal pointer | memoized literal parse | smell | literals are values in the lowered expression; drop |
| `invocationKey.node *ast.InvocationExpr` | cache the resolved callee per call site | id | key by `ExprID` |
| `calcShape{Nodes, ResultExpr}` and its lowering in `invoke_calc.go` | the calc's parameters, steps and result | smell (lowering in the wrong layer; named by the roadmap) | `lower.CalcBody` grows into `lower.ToCalc` returning an IR `Calc`; the runtime memoizes by symbol as now |
| every expression payload (44 fields in `lower`, `Condition.Expr`, `Objective.Value`, `actionInvocation.args/named/expr`, `messageArgs`, `valueSource.expr`, `writtenArgument.expr`, `SatisfyAssertion.SubjectChain`, `passedReference.ref`) | evaluate | expression | `ExprID` into the graph's expression table; `eval` and `compile` switch on `ExprKind`. Each `lower` graph carries its table as `Exprs` and each payload field its id beside the tree (`Guard`/`GuardID`), the runtime's own payloads theirs in the model's table; the runtime evaluates the id, and the tree fields go in step 8 |
| the semantic questions asked of an expression's syntax: `EvalWithin`, `DimensionOfExpr`, `ValuesHeldBy`, `EvalClassification`, `UnitOfExpr` (ten call sites, `Context.UnitOf` among them) | constant fold, declared dimension and count, classification verdict, unit of a quantity | expression | asked of the lowered record: `lower.ExprEntry.Folded/Dimension/Held/Classifies/Unit` take the semantic model and the scope to read in, and answer from the syntax the record keeps until step 8; the runtime passes no tree to the semantic layer. `lower.ExprEntry.FeaturePath`, the dotted path of the feature an expression names, is answered from that kept syntax too, as are `UnitProduct`, `UnitText`, `FrameType` and `ConformsToLibrary` for the unit a quantity is written in, a coordinate frame's type and the library type a time trigger conforms to |
| `ExpressionParser func(origin, text string) (ast.Node, bool)` | parse notation text handed to a run | seam | the seam returns a lowered expression: `func(origin, text string, scope *symbols.Scope) (*lower.ExprTable, program.ExprID, bool)`, the table-and-id shape every lowered expression has, read in the scope the run names; the installer (frontend/workspace) parses *and* lowers with `lower.ExpressionReader`, so parsing and lowering both stay out of `exec` |
| `lower`'s exported AST-signature helpers (56 first counted, 118 now) (`DeclaresNodeFeature`, `SendPayload`, `IsCaseNode`, `ClassifierBehaviorOf`, `StartShot`, …) | used by `check/passes`, `ir/view`, `tools` on declarations | not on the runtime path | unchanged; `lower` stays the one package that reads both the tree and the IR |

The runtime never traverses AST *children* itself except in the two expression evaluators and in
`invoke_action.go`/`signal.go`, which read `InvocationExpr` arguments; all three are covered by
expression lowering. No runtime code asks a `*ast.*` for a type: type lookup goes through
`symbols`/`semantics` with a symbol in hand.

## The proposed IR

### Package and ownership

A new package `internal/ir/program` (the name is an open decision, below) holds the types. It
imports `internal/syntax/source` for spans and `internal/semantic/symbols` for symbol handles,
and **not** `internal/syntax/ast`. `internal/ir/lower` keeps importing `ast` — it is the one
place that reads the tree and writes the IR — and returns `program` values. `exec/*` imports
`program` and, at the end of the migration, no longer `ast`.

Allocation is **per graph**: one `Action` or `StateMachine` value owns dense slices for its
nodes, edges, statements and expressions, and every id is an index into a slice of that value.
No process-wide arena: graphs are rebuilt per lowering, held by an executor for the life of a
run, and dropped with it, so a per-graph arena has exactly the lifetime the data needs and needs
no locking; a global arena would need generation stamps to keep ids from dangling and would pin
every graph ever lowered. Ids are therefore **not** unique across graphs; a location that must
name a graph too carries `GraphID` (a content digest of the canonical form, see below).

```go
package program

// Ids are indices into the owning graph's tables; zero is "none".
type NodeID uint32   // Action.Nodes
type EdgeID uint32   // Action.Edges
type StmtID uint32   // Action.Stmts
type ExprID uint32   // Exprs (shared by Action, StateMachine, Calc)
type StateID uint32  // StateMachine.States
type RegionID uint32 // StateMachine.Regions
type PseudoID uint32 // StateMachine.Pseudostates
type TransID uint32  // StateMachine.Transitions

// GraphID names one lowered graph: a digest of its canonical serialization,
// so two lowerings of the same text yield the same id and an edit that
// changes the graph changes it.
type GraphID [16]byte

// Origin is the way back from an IR record to the source and the symbol table.
// It is the only thing a diagnostic, a trace line or a wire message needs, and
// it is plain data: no pointer into the tree.
type Origin struct {
	Doc     string      // document name, as the workspace keys it
	Span    source.Span // the declaring construct; zero for synthesized records
	Path    string      // qualified name of the nearest named owner, then
	                    // `#<kind>[<ordinal>]` for anonymous members
	Element string      // identity.Info.EffectiveID of the nearest element; "" if none
	Kind    string      // the kind word messages use today ("action", "decide", ...)
	Name    string      // declared name or "" (nodeDescription's input)
	Docs    string      // lowered documentation comment, for hovers
}
```

`Origin.Path` is the stable key: it survives a reparse of the same text and, for named members,
an edit elsewhere in the document. `Span` does not survive an edit above it and is for rendering
only. `Element` is the element id the identity table already derives (annotated, normative or
derived from the qualified name), so an origin can be joined to RDF/XMI output without the tree.

As landed, `Kind` for an action node is the `NodeKind` word step 4 chose (`initial node`,
`fork node`, `perform action`, `while loop`, …), and a vertex keeps its `VertexKind` word.
`Docs` is declared but left empty, because lowering has no text source to read a documentation
comment from; a later step has to give it one before a hover can rely on it.

### Actions

```go
type NodeKind uint8 // Initial, Final, Fork, Join, Merge, Decision, Execution,
                    // Accept, Send, Assign, Terminate, If, Loop, Block, ...

type Node struct {
	Kind     NodeKind
	Origin   Origin
	Out      []EdgeID    // successions in declaration order
	Flows    []FlowID    // object flows out of this node
	Body     []StmtID    // what advancing a token through the node runs
	Features []Feature   // parameters and attributes the node declares itself
	Scope    *symbols.Scope // semantic handle; removed once expressions are lowered
	Accept   *Accept
	Subflow  *Action     // nested flow, when the node's own members state one
	Block    []NodeID    // nodes of a body-local block
	RunsAsStatement bool
}

type Edge struct {
	Source, Target NodeID
	Guard  ExprID // 0 when unguarded
	Else   bool
	Origin Origin
}

type Flow struct { Source, Target NodeID; SourcePin, TargetPin string; Origin Origin }

type Action struct {
	ID         GraphID
	Origin     Origin
	Scope      *symbols.Scope // the body's declaring scope (semantic handle)
	Attributes []Feature
	Nodes      []Node   // index 0 unused
	Edges      []Edge
	Flows      []Flow
	Stmts      []Stmt
	Exprs      []Expr
	Initial    NodeID
	Finals     []NodeID
	Bindings   []PinBinding
	Footprints []Footprint // computed lazily today; indexed by NodeID
}
```

`Stmt` keeps the current statement variants (`Assign`, `Declare`, `Block`, `Loop`, `If`,
`Return`, `Send`, `Effect`, `Unsupported`, …) with `Origin` in place of `Node` and `ExprID` in
place of every `ast.Node` expression. `Unsupported` keeps its role: a construct lowering cannot
express becomes a typed record, and the runtime fails on it where it fails today.

### State machines

```go
type VertexKind uint8 // State, Pseudostate, Terminate, Final

type VertexRef struct { Kind VertexKind; Index uint32 } // StateID / PseudoID / usage ordinal

type State struct {
	Origin     Origin
	Parent     StateID   // 0 for a top state
	Region     RegionID  // the region that owns it
	Regions    []RegionID // orthogonal regions, in order; empty for a simple state
	Entry, Do, Exit []BehaviorID
	Attributes []Feature
	Transitions []TransID // outgoing, in declaration order
	Hidden, Completing, DesignatedInitial, Parallel bool
	Scope      *symbols.Scope
}

type Region struct { Origin Origin; Owner StateID; Initial StateID; Entered []PseudoID }

type Pseudostate struct { Kind PseudoKind; Origin Origin; Owner StateID; Fork *ForkPlan; Join *JoinPlan }

type Transition struct {
	Origin  Origin
	Source, Target VertexRef
	Trigger ExprID
	Guard   ExprID
	Effects []StmtID
	Probability ExprID
}

type StateMachine struct {
	ID          GraphID
	Origin      Origin
	Machine     StateID
	Initial     StateID
	States      []State
	Regions     []Region
	Pseudostates []Pseudostate
	Transitions []Transition
	EntryTransitions []EntryTransition
	Behaviors   []Behavior // each a *Action lowered from an entry/do/exit body
	Stmts       []Stmt
	Exprs       []Expr
	TopRegions  []RegionID
	CompositeOrder []StateID
}
```

The private inheritance and materialization maps of today's `StateGraph` (`declOf`,
`vertexOf`, `stateByDecl`, `copiedFrom`, `instanceOf`, …) are the lowering's own working state,
keyed by declaration because inheritance copies declarations. They move into the lowering
*builder* and do not appear on the result; the result records only what the runtime consumes,
plus one back-map.

### Expressions

```go
type ExprKind uint8 // Int, Real, Bool, String, Infinity, Null, Ref, Chain, Op,
                    // Sequence, Collect, Select, Invoke, Index, Construct, Body, Metadata

type Expr struct {
	Kind   ExprKind
	Origin Origin
	Op     string        // operator token for Op
	Args   []ExprID      // operands, sequence elements, invocation arguments
	Named  []NamedArg    // {Name string; Value ExprID}
	Ref    SymbolRef     // resolved feature for Ref/Chain heads; see below
	Chain  []SymbolRef   // remaining steps of a Chain
	Int    *big.Int; Real float64; Bool bool; Str string // literal payloads
	Body   *Action       // Body expressions lower to a nested flow
}

// SymbolRef is what name resolution produced at lowering time: the symbol, or
// the written name when resolution deferred to run time (a chain through a
// value whose type is only known when it is held).
type SymbolRef struct { Sym *symbols.Symbol; Name string; Span source.Span }
```

Lowering an expression runs today's resolver once, at lowering, and records the result; the
evaluator switches on `ExprKind` and reads `Ref.Sym` instead of resolving `FeatureReference` in a
scope. Where the runtime today resolves against a *held* value's type — chains through
polymorphic features, `meta` casts — the `SymbolRef` carries the written name and the runtime
resolves as it does now, against `semantics`, not against the tree. This is the boundary the
roadmap names ("lower expressions once rather than interpreting the tree in two evaluators");
`compile.go`'s closures compile from the same `Expr` table. The typed IR of
`internal/translate/codegen/ir.go` is a *lower* level (typed, monomorphic, for emission) and is
not merged with this one; `codegen` will later consume `program.Expr` instead of the tree.

As landed, a lowered expression is per (scope, root), not per node: one expression may be
evaluated in several scopes, and its names resolve in each. The `SymbolRef.Name` fallback also
covers chain members whose owner only the run holds, a name a valued pin of the running action
shadows, and a name the lowering scope does not resolve, whose error must still surface at
evaluation. An expression read for one request is released with the resolver's scratch frame
rather than retained, which measured slower on the gRPC and REPL benchmarks. A chain of applied
calls, `x.f().f()`, shares its lowered operand; `TestLowerExprSharesAnAppliedChainsOperand`
pins that.

### The back-map

```go
package lower

// Lowered is what a lowering call returns: the graph and its provenance.
type Lowered[G any] struct {
	Graph   G
	Origins Provenance
}

// Provenance answers the syntax tree and symbol for an IR record. It is a
// side table the frontends and the checkers use; the runtime never receives it.
type Provenance struct {
	nodes   []ast.Node          // by NodeID
	states  []*ast.StateNode    // by StateID
	regions []*ast.StateRegion
	pseudos []*ast.PseudostateNode
	trans   []ast.Node          // by TransID
	exprs   []ast.Node          // by ExprID
	byNode  map[ast.Node]NodeID // the inverse, for "which node is this declaration"
}
```

The runtime constructors take `*program.Action` / `*program.StateMachine`; the frontends that
lower (LSP debug, gRPC session, REPL, `queryexec`, `modelform`, the referee tools) keep the
`Provenance` beside the graph and translate in both directions: a breakpoint set on a span
becomes `Provenance.NodeAt(span)` → `NodeID`; a `FiredTransition{Source, Target VertexRef}`
becomes an AST node again for a hover through `Provenance.Node(ref)`. This keeps the
`ast`-import on the frontend side of the seam, where it already is, and makes the runtime's wire
types (`Token`, `FiredTransition`, `Traversal`, `NodeBreakpoint`, `RunNote`s) carry `(GraphID,
NodeID)` and `Origin` only.

### Canonical form

Every id is an index and every table is in declaration order, so a graph has a canonical text
form for free: encode the tables in field order, with ids as integers and origins as
`(Path, Kind, Name)`. `GraphID` is the digest of that encoding without spans and documentation.
Two lowerings of one model produce byte-identical forms; a diff of two model versions can be read
at the IR level; and the [closed behavior IR](design/embedded-target.md#the-closed-behavior-ir)
the embedded target needs is this form with the `*symbols.Scope` handles removed, which is why
those handles are the one field this design leaves on a hot record and marks for removal.

### Incremental re-lowering with the persistent resolver

Graphs gain a cache in the workspace, not in `lower` or `exec`:

```go
package model // internal/workspace/model

type graphKey struct{ owner string /* Origin.Path */; kind program.GraphKind }

type graphEntry struct {
	generation uint64              // workspace generation it was lowered under
	docs       map[string]struct{} // documents the lowering resolved into
	action     *lower.Lowered[*program.Action]
	state      *lower.Lowered[*program.StateMachine]
}
```

- Lowering records, through the resolver it is given, the set of documents whose scopes it
  looked into (`docs`); the resolver already knows this per query, and the shared scope tree
  (`symbols.Index.AddDocumentScope`) means those are the same scope objects the index holds.
- `invalidateLocked` already computes the edited document and its dependents; it additionally
  drops every `graphEntry` whose `docs` intersects that set. Unchanged, independent graphs
  survive an edit with their pointers valid *and* their `GraphID` unchanged.
- A live executor keeps its graph regardless — it owns a `*program.Action` and no tree. A debug
  session that must continue across an edit asks the workspace for the graph at the same
  `Origin.Path`; if the new `GraphID` equals the old, nothing changed and the session continues
  on the new value; if not, the session re-anchors each breakpoint by `Origin.Path` (falls back
  to `Kind` + ordinal inside the owner) and reports the ones it could not place, typed, instead
  of silently pointing at a dead tree as today.
- Snapshots and held images record `GraphID` beside each `NodeID`/`StateID`; restoring against a
  graph with a different id is a typed error (`ErrSnapshotGraphMismatch`), which is a behavior
  the runtime cannot express at all today.

## Migration as a stack of pull requests

Each step keeps the whole gate green: `go build ./...`, `go vet ./...`, `gofmt -l .` empty, the
full suite with `OPENSYSML_REQUIRE_TRAINING_CORPUS=1 OPENSYSML_REQUIRE_PILOT_CORPORA=1
OPENSYSML_REQUIRE_PILOT_LIBRARY_XMI=1`, the `tools` module, `make docs-counts`, and
`TestPackageLayering`. The baselines that must not move at **any** step: the pilot Xpect,
differential and rejection ratchets (`tests/corpus`, `TestPilotCorpora`), the RDF round trip
(`TestExamplesSweep`), the fUML and PSSM referee records under `tools/referee`, the execution
conformance suite (194 fixture files under `internal/exec/runtime/testdata/conformance`,
`TestExecutionConformance` and `…UnderPolicies`), the golden traces (`TestExecutionTrace`,
which print names, not pointers, and so are the right pin for an identity change), every
`TestRuntimeRobustness*`, `TestGRPCConformance` and the LSP debug tests. Export goldens are
untouched throughout since `translate/export` does not read the graphs.

Files-touched figures are estimates from the inventory; "pins" names the tests that would catch a
regression in that step specifically, on top of the always-on gate.

| # | change | files (est.) | pins | layering |
|---|---|---:|---|---|
| 1 | `internal/ir/program`: id types, `Origin`, `GraphID`, `NodeKind`; `lower` assigns a `NodeID`/`StateID`/… to every record it already builds and returns `Provenance` beside the graph (additive: `ActionGraph.ID map[ast.Node]NodeID`, `StateGraph.ID map[*ast.StateNode]StateID`, inverse slices). No consumer changes. | 8–10 | new `lower` unit tests: ids dense, in declaration order, deterministic across two lowerings, `Origin.Path` unique per graph; `TestGolden` untouched | `program` registered in the `ir` layer; forbidden `program → syntax/ast` |
| 2 | Action executor state keyed by id: `actionFrame.{subactions,pending,nested,nodes}`, `Token.Location`, `NodeBreakpoint`, `Traversal`, `breakpointVisit`, held-image and snapshot copies, `check_reduce.futureKey`. The graph still carries AST; the executor indexes `Nodes[id]`. | 12–16 | conformance, traces, `TestRuntimeRobustness*`, `TestRuntimeRobustnessReplay` (snapshots), LSP debug tests, `TestGRPCConformance` | — |
| 3 | State executor state keyed by id: `stateConfiguration`, `stateAttrs/stateStack/history`, `leftAhead/enteredAhead`, `route`, `regionEntry/lazyEntry`, `unitHead/firingScope`, `dispatchCandidate`, `FiredTransition` (`VertexRef` + `Origin`), held image and snapshot. The 19 fields in `state_executor.go` and its 123 signatures are the bulk. | 20–28 | conformance (state cases), traces with region-order policies, `TestRuntimeRobustnessRegionOrder`, `…Terminate`, `…ResumableInlineDoBody`, PSSM referee record | — |
| 4 | Origins replace declaration handles for text: `nodeDescription`, `lower.DocOf/VertexKind/EndpointText` results lowered into `Origin`; `NoValueError.Ref`, `Context.bindingOwners`, `Model.declared`, `ActionEdge.Else` lowered; gRPC `session.go` and `queryexec/states.go` read `Origin` and `Provenance`. | 15–20 | conformance `.expected.json` (error text), `TestGRPCConformance`, `conformance_docquery_test`, `tests/grpc` robustness | forbidden `exec/runtime → syntax/ast` **not yet** — expressions remain |
| 5 | Calc lowering moves to `lower`: `calcShape` becomes `program.Calc` built by `lower.ToCalc`; `compileBatch.callees` keyed by `*program.Calc`; the runtime memoizes by symbol as now. | 8–10 | conformance (calc cases), `testdata/compiled` (4 files), `tests/perf` calc benchmarks, pilot differential | — |
| 6a | Expression IR, first half: literals, `Ref`, `Chain`, `Op`, `Sequence`, `Index`, `Null`, `Infinity`; `lower.LowerExpr` resolves names once; `eval`/`compile` switch on `ExprKind` for these kinds and fall back to the tree for the rest; `Model.integerLiterals/realLiterals` dropped. | 20–30 | conformance, `testdata/compiled`, `TestGolden` (unchanged), pilot differential and Xpect (evaluation results), exact-rational tests | — |
| 6b | Expression IR, second half, as four stacked pull requests (below): `Invoke` (`actionInvocation`, `messageArgs`, `invocationKey`), `Collect`, `Select`, `Construct`, `Body`, `Metadata`; the `ExpressionParser` seam returns a lowered table and `ExprID`; every expression payload gains an `ExprID` beside its tree field; the semantic-layer reads of a tree. | 30–40 each for 6b-1 and 6b-2; 6b-3 and 6b-4 not yet estimated | all of 6a plus `TestRuntimeRobustnessSendTarget`, `…PerformOnPart`, signal/accept conformance, REPL tests for the seam | `tests/hygiene/runtime_evaluator_test.go`: `eval.go` and `compile.go` do not import `syntax/ast` (6b-1); the package-wide edge waits for step 8 |
| 7 | Consumers off the tree: `exec/smt` (`Flow`, `Encode` over `program.Action`), `exec/analysis/modelform`, `exec/solve`, `ir/view`, `doc/queryexec`, `frontend/lsp/debug.go`, `frontend/grpc/session.go`, `frontend/repl`, `tools/referee/{fuml,pssm}` use ids and `Provenance`. | 35–45 | SMT engine tests, analysis framework tests, view goldens, doc-query conformance, LSP debug tests, referee records, `tools` module tests | forbidden `exec/smt`, `exec/solve`, `exec/analysis/… → syntax/ast` |
| 8 | Remove the AST fields from `ActionGraph`/`StateGraph`, rename to `program.Action`/`program.StateMachine` (type aliases first, then the move), delete the parallel maps from step 1, move the private inheritance maps into the builder. | measured below: 263 exported `lower` names read at 1,395 production sites, 1,208 of them in `exec/runtime`; four parts, 8a–8d | the whole gate; `go vet` for dead code; `tests/testutil/graphcmp` comparisons in `lower` tests updated to compare ids | forbidden `exec/runtime → syntax/ast` **added**, allowing only value types re-exported by `program`: until the graphs stop handing out tree nodes, 277 runtime signatures name `*ast.StateNode`, `*ast.StateRegion`, `*ast.Usage` or `*ast.PseudostateNode`, whatever the expressions do; forbidden `ir/program → syntax/ast` re-checked; `check/passes` may still import both |
| 9 | Canonical form and `GraphID`: encoder, `TestCanonicalFormDeterministic` over the conformance corpus, `GraphID` on snapshots and held images with `ErrSnapshotGraphMismatch`. | 6–8 | new determinism test; `TestRuntimeRobustnessReplay`; snapshot goldens | — |
| 10 | Workspace graph cache and re-anchoring: `graphEntry` keyed by `Origin.Path`, invalidated with the resolver's dependent set; LSP debug re-anchors breakpoints by `Origin.Path` after an edit and reports the unplaceable ones. | 8–12 | new workspace tests: edit an unrelated document → same `GraphID` and same pointer; edit the owner → new entry; LSP debug edit-during-session test | — |

Steps 2–5 are independent of one another once 1 has landed and can be reviewed in parallel; 6a
depends on 5 (the calc compiler is the first consumer of `Expr`), 6b on 6a, 7 on 6b, 8 on 7, and
9–10 on 8. Each of 2, 3, 6a, 6b and 7 is feature-sized under `AGENTS.md` §8 — complete, no
bridge that copies IR back into the legacy fields — and each can be split further along the
file groups its row lists if review size demands it.

Step 6b was re-estimated against the inventory once 6a had landed, as decision 2 recommends, and
split into four stacked pull requests:

- **6b-1** (merged, #2218). `Invoke`, `Collect`, `Select`, `Construct`, `Body` and `Metadata`
  are lowered; `eval.go` and `compile.go` dispatch on every `ExprKind` with no tree fallback,
  and `tests/hygiene/runtime_evaluator_test.go` forbids those two files from importing
  `internal/syntax/ast`. The helpers that still read a tree moved unchanged to `eval_chain.go`,
  `eval_name.go`, `eval_declared.go` and `expr_tree.go`.
- **6b-2** (merged, #2225). The `ExpressionParser` seam returns lowered records, the table and
  `ExprID` of [the seam row](#what-the-runtime-needs-from-each-reference), read in the scope
  passed to it; every installer calls
  `lower.ExpressionReader(parser.ParseOneExpression, resolver)`.
- **6b-3** (merged, #2249). Every expression payload field gains an `ExprID` field *beside* its tree
  field, additively, the way step 1 added id maps beside the AST fields; step 8 removes the tree
  fields once step 7 has moved their other readers. Replacing them here would couple 6b to 7,
  because the same fields are read outside the runtime by `exec/smt`, `exec/analysis`,
  `ir/view`, `doc/queryexec`, the LSP and the referee tools. In scope: the expression fields of
  the `lower` statement, edge, transition and binding records, the runtime's `Condition.Expr`,
  `Objective.Value`, `EffectiveFeature.DefaultValue` and `SatisfyAssertion.SubjectChain`, and
  what feeds `actionInvocation`, `valueSource`, `passedReference` and deferred body values.
  `Channel.Message` and `SubjectDecl.Value` get no id: the runtime never evaluates them as
  expressions. The event an accept subsets got one later (`Accept.SubsetsID`), as a
  transition's has.
- **6b-4** (merged, #2252). The places where the runtime still hands a tree to `internal/semantic`:
  `EvalWithin`, `DimensionOfExpr`, `ValuesHeldBy`, `EvalClassification` and `Context.UnitOf`
  with `semantics.UnitOfExpr`. They stay tree-backed until then because computing them at
  lowering can change *when* an error surfaces, which `AGENTS.md` §4 makes part of the contract.
  `NoValueError.Ref` is not among them: step 4 replaced it with `NoValueError.Symbol`.

Step 7 was re-measured the same way before any consumer moved. Outside `internal/ir/lower` and
`internal/exec/runtime`, 60 production files (69 with `internal/check`) use a `lower` or
`runtime` field, method or function whose type mentions `syntax/ast` or `*symbols.Scope`, 612 of
those uses being reads of a graph or record field in 23 files; and the graphs named their nodes,
states and vertices by declaration only, so a consumer could reach an id only through the field
step 8 deletes. The step is split into stacked pull requests:

- **7a** (merged, #2253). The graphs name by id what they name by declaration, additively, the way 6b-3 added
  `ExprID` fields: `SourceID`/`TargetID` on `ActionEdge` and `ObjectFlow`, `NodeID`/`OtherNodeID`
  on `PinBinding`, `SourceRef`/`TargetRef`/`OwnerID` on `Transition`, `TargetID`/`ViaID` on
  `EntryTransition`, `OwnerID` on `StateBehavior`, and id-indexed accessors over the tables
  (`internal/ir/lower/graph_ids.go`). Every id is the one the step-1 tables assigned; step 8
  removes the tree side. No consumer changes.
- **7b** (merged, #2257). `exec/smt` and `exec/solve`, with their forbidden `→ syntax/ast` edge. `solve`
  translates `lower.ExprEntry` records by `program.ExprKind` and `program.Operator`; `smt` names
  a node by its graph and `NodeID` and reads the 7a accessors. What neither can yet read from a
  record, `lower` answers by id from the tree it still holds (`graph_questions.go`,
  `expr_questions.go`: a node's form and trace label, a loop's keyword, the names an expression
  reads), so step 8 moves those answers and no consumer. An `ExprBody` record gains its
  parameters, its result and its count of other members. A held feature's value id is in the
  model's table, not the graph's, and is read through `runtime.Context.ExprEntry`. Two flows
  typed by one definition have nodes of their own, so `smt` refuses the first as a nested flow
  where keying by declaration reported the definition's initial node as outside the flow.
- **7c** (merged, #2264). `exec/analysis/modelform`, `exec/analysis` and `exec/sweep`, with theirs. Only
  `modelform` read the tree: `exec/analysis` and `exec/sweep` gain the edge alone. The graphs
  export numbers an action vertex by `lower.FlowNode`, a state vertex by `program.VertexRef` and
  a region by `RegionID`, and its bytes are unchanged. What a record does not yet say, `lower`
  answers from the tree (`graph_sites.go`: a declaration's `Site` and `Extent`, a `Trigger`, what
  a node performs). A node a body's block declares is a node of the block's flow, written by its
  identity alone; a footprint converging on a node outside the graph's own is still refused.
  `exec/analysis/record` reads symbol declarations, not lowered graphs, and keeps its import.
- **7d** (merged, #2335). `ir/view` and `ir/queryplan`, without an edge: neither can hold package-wide. The
  behavior views (`behavior.go`, `behavior_forms.go`, `locate.go`, `origin.go`) walk a flow by
  `NodeID` and a machine by `program.VertexRef` and `RegionID`, and ask the records where an
  expression was written (`graph_declared.go`) instead of reading its syntax; every rendering is
  unchanged. They still take the declaration behind an id from `Provenance`, because a symbol,
  stored geometry, a style, a route and an origin are all looked up by declaration, and the other
  view kinds read symbol declarations and no lowered graph. `StateLocator` and `ActionLocator`
  gain id-typed methods beside the declaration-typed ones, which 7e removes with their one caller
  (`frontend/lsp/debug.go`). In `queryplan`, `declaredResult` reads a calc's result through
  `Return.Syntax` and `BindingEnd.Syntax`; the query compiler (`columns.go`, `navigation.go`)
  compiles expression syntax into a plan, so the tree is its input as it is `lower`'s.
- **7e** (merged, #2982). `doc/queryexec`, `frontend/lsp/debug.go`, `frontend/grpc`, `frontend/repl`,
  `frontend/engine`, `workspace/modelrt`, `tools/referee/{fuml,pssm}`, `examples/runtime-demo`,
  without an edge: each still parses and resolves source. They read a run by id: the executors
  answer the active configuration, the state stack, a pause, a breakpoint and a fired transition
  by `StateID`, `VertexRef` and `lower.FlowNode` beside the declaration-typed accessors
  (`exec/runtime/debug_ids.go`), a `Traversal` names the flow of its succession, and a
  transition's trigger and guard are read from the record (`Trigger.Event`, `Guarded`). The
  debugger keys its breakpoints by id and locates through the id-typed locator methods alone, so
  the declaration-typed ones are deleted. The declaration-typed executor accessors stay until
  step 8: the runtime's own tests still call them. What remains in these packages by syntax is
  input, not a graph read: an expression a prompt or request states is parsed and handed to
  `Eval`, `ExpressionReader` is the parser seam, and the fUML referee lowers a declaration.
  `frontend/engine`, `workspace/modelrt` and the two referees read no graph field and do not
  change.
- **7f** (merged, #2983). `translate/codegen` and `check/passes`, which the row does not list but which read the
  same fields, so that step 8 is deletion and the forbidden edge only. Neither takes an edge: the
  code generator compiles expression syntax as `queryplan` does, and a check reports at
  declarations. The code generator's refusal of a block's token flow (`compileSteps`) walks
  `NodeIDs`, `BodyOf` and `EdgesOf` and asks `Waits`, `PassesValues`, `StatesMultiplicity` and
  `Guarded`; it reads a statement's expression and declaration through the record (`Syntax`,
  `ConditionSyntax`, `UntilSyntax`, `CollectionSyntax`, `Declared`). The step-multiplicity check
  (`check/passes/behavior/action_step_multiplicity.go`) walks a flow, its nested flows and its
  bodies by id (`HasStepMultiplicityOf`, `CheckStepOf`, `StepCountOf`, `IncomingOf`,
  `GuardedFalse`, `StepErrorOf`), asks a performance no flow orders through `lower.DeclaredStep`
  and no longer builds a graph by hand, and takes the declaration to report at from
  `StepErrorSite`. A `StepMultiplicityError` still names its step by declaration, which is what
  a diagnostic is reported at. The other passes read no graph: they call `lower`'s
  declaration-signature helpers (`SendPayload`, `PseudostateMetadata`, `FeaturePath`, …), which
  [open decision 9](#risks-and-open-decisions) leaves until after step 8.

Step 8 was measured the same way before any field was removed, and is neither 40–60 files nor
mechanical. 263 exported fields, functions and methods of `lower` name a tree type and are used
by production code outside it: at 1,208 sites in the production files of `exec/runtime` (242
more in its tests) and at 187 in those of every other package (74 more in their tests). 123 of the runtime's 212 production files import `syntax/ast`,
with 2,200 references to 182 of its names; 44 of the 123 import no `lower` at all. Of the 1,208
sites, 582 are in the action half, and they read four different things: the structure of a flow
(302: its nodes, successions, bodies, subflows, features, scopes and accepts, by node), an
expression or type as syntax (162: `Value`, `Guard`, `Condition`, `Trigger`, handed to the body
bindings, the order analysis and the calc compiler, which still take trees), the declaration a
record keeps for identity and diagnostics (93: `Node`, `Decl`), and tree value types (23:
`ast.FeatureDirection`, `ast.LoopKind`). The step is split into four parts, each behavior-neutral:

- **8a** (merged, #2995). The action half of `exec/runtime` reads a flow's structure by id. A token's
  path and the future footprints are keyed by `NodeID`; a decision's common reach is walked by
  id and still keyed by declaration, so two performances of one definition end each other's
  decisions as before; the executor
  reads successions, bodies, flows, features, scopes, accepts, subflows and footprints through
  the 7a accessors and six added beside them (`NodeIDOf`, `DeclOf`, `StatementOrderOf`,
  `PerformedOf`, `MergedTypeOf`, `BindingFootprintOf`). Reads of a table of `ActionGraph` by
  declaration in the runtime's production files go from 130 to 19; those 19 hand a list of
  declarations (`Nodes`, `Starts`, `BlockNodes`, `Initial`) to code that takes declarations.
  Not in 8a: the 162 expression and 93 declaration sites above, which need the subsystems they
  feed moved to `ExprID` and a diagnostic's site moved to `Origin`.
- **8b** (merged, #3000). The state half of `exec/runtime` reads a machine's structure by `StateID`,
  `VertexRef`, `RegionID` and `PseudoID` the same way: parents, regions and their owners,
  graph-only owners, transitions, entry transitions, behaviors, attributes, scopes and the fork
  and join plans come through the 7a accessors and six added beside them (`TransitionList`,
  `ForkPlanOf`, `JoinPlanOf`, `TerminatePerforms`, `Terminating`, `EveryStateID`). Reads of a
  table of `StateGraph` by declaration in the runtime's production files go from 231 to 31: 24
  name the machine state itself, one walks every entry transition for the footprint of their
  effects, and six are the conversions between a declaration and its id in `state_ids.go`, which
  stay until the executor's own state is kept by id.
  Measured again on 8b, 236 such names are used by production code outside `lower`, at 901
  sites in the runtime's production files.
  One behavior change rides 8b: the nodes that end a decision are keyed by flow and `NodeID`,
  no longer by declaration, so a node of a second performance of one definition does not end
  a decision made in the first, and a value written after both keeps its order-dependence mark.
- **8c** (merged, #3007). The remaining readers (`ir/view`, `check/passes`, `translate/codegen`,
  `exec/analysis/modelform`) and the tests that build or inspect a graph by field. A statement
  answers for its declaration (`Declared` on `Loop`, `If`, `Send`, `Assign`, `Effect`,
  `Unsupported` and `Assert`), a feature for its direction (`Pin`, `InOut`, `DirectionWord`), a
  connection end for its selector (`Indexed`) and a state behavior for its multiplicity
  (`StatesMultiplicity`); the code generator builds the declaration of a feature it meets in a
  body through `lower.DeclareOf`. Reads of a `lower` field naming a tree type outside `lower`
  and `exec/runtime` go from 67 (51 in production files, 16 in tests) to 16, all in
  `check/passes`: none is a field of a graph or of a record a graph holds; they are the
  declaration a lowering error or a declaration-signature helper reports at
  (`StepMultiplicityError.Node`, `TransitionSourceError.Source`, `ClassifierBehavior.Decl`,
  `BehaviorOrder.Decl`, `DeferredSignal.Type`, the two entry-transition errors), which
  [open decision 9](#risks-and-open-decisions) leaves until after step 8. The `exec/smt`
  tests that removed a body or emptied a nested flow in a lowered graph lower a model that
  states the case instead.
- **8d** (merged, without the rename). The tree fields and the step-1 parallel maps are deleted
  and the private inheritance maps move into the builder; the types keep their names, as 8d-4
  records. Those fields are the storage lowering itself builds a graph in, so
  the step is four parts, each landing before the next starts. Measured before 8d-1, by
  type-checked uses of a field of `ActionGraph` or `StateGraph`:

  | What 8d deletes or moves | Fields | `lower` code | `lower` tests | runtime code | runtime tests |
  |---|---:|---:|---:|---:|---:|
  | Exported tables keyed by a tree node, `ActionGraph` | 19 | 383 | 488 | 29 | 72 |
  | Exported tables keyed by a tree node, `StateGraph` | 34 | 298 | 294 | 31 | 58 |
  | Private fields whose type names a tree type | 37 | 206 | 6 | 0 | 0 |

  - **8d-1** (merged, #3017). `exec/runtime` and its tests stop reading those tables: a flow's
    nodes, edges, bodies, nested flows and accepts and a machine's states, regions,
    pseudostates and transitions are read by id (`StateOf`, `VertexDecl`, `RegionIDOf`,
    `PseudoIDOf`, `EntryTransitionList`, `BlockNodeOf` and `ReceivesFlow` are the accessors
    this adds). What is left in the
    runtime's tests is `graph_ids_test.go`, which compares each accessor with the table it
    reads until 8d-2 and 8d-3 delete the table, and the fixtures that build a graph by field.
  - **8d-2** (merged, #3033). `lower` stores a flow by id. `ActionGraph` keeps one record per node,
    indexed by the node's id, in place of its 19 exported tables keyed by a tree node; the
    footprints and incoming successions it computes on demand are lists by id. While a flow is
    lowered its tables stay keyed by declaration in a draft (`flowDraft`), because inheritance
    and redefinition still add, replace and drop nodes; sealing the draft numbers the nodes and
    files each table under the id. Of the nine private fields naming a tree type four remain:
    the one map from a declaration to its id, the lowering ancestors, the deferred flows
    already unfolded and the scope an inherited declaration was written in. A node's record
    still lists its block nodes and its multiplicity as declarations.
  - **8d-3** (merged, #3039). `lower` stores a machine by id. `StateGraph` keeps one record per state,
    region, pseudostate and terminate action, indexed by its id, in place of its 34 exported
    tables keyed by a tree node. While a machine is lowered its tables stay keyed by
    declaration in a draft (`machineDraft`), because inheritance still copies and replaces
    vertices; sealing the numbered draft files each table under the id. Of the 21 private
    fields naming a tree type ten remain: the machine's declaration and root state, the three
    maps from a declaration to its id, the map from an endpoint's declaration to its vertex,
    the features and footprints keyed by a behavior's action usage, and the two scope maps
    keyed by declaration. A record still names the declaration a state or region was built
    from and a terminate action's usage.
  - **8d-4**. This record of where step 8 ends; no code. `ActionGraph` and `StateGraph` are
    not renamed `program.Action` and `program.StateMachine`, and no alias is added:
    - `program` may not import `syntax/ast` (`tests/hygiene/layering_test.go`), and both
      graphs still hold declarations: the four and ten private fields 8d-2 and 8d-3 list, a
      node's block nodes and multiplicity, and the declaration a state, region or terminate
      record was built from.
    - Their 330 methods (113 and 217) are declared in `lower`, which imports `program`, so an
      alias in `program` would be an import cycle; a type's methods cannot be declared outside
      its package.
    - Renaming them inside `lower` instead would touch about 780 references in 121 Go files
      and 42 documents and bring them no nearer to `program`, so it is left undone.

    The rename becomes possible once a sealed graph holds no declaration: its records keep an
    `Origin` in place of each tree node, and what lowering needs of the tree stays in the
    drafts (`flowDraft`, `machineDraft`).

- **9**, in part. The canonical form and `GraphID` are written: `ActionGraph.Closed` and
  `StateGraph.Closed` write a graph to the tables of `internal/ir/bir`, `bir.Encode` is the
  encoder and `GraphID` its digest, and `TestCanonicalFormDeterministic` lowers every action
  and state machine of the conformance corpus twice and compares the forms
  ([the canonical form](design/behavior-ir-schema.md)). The form carries a symbol and a scope
  as an index into its own tables, not as a handle. What remains of the row: `GraphID` on
  snapshots and held images, with `ErrSnapshotGraphMismatch`.

The forbidden `exec/runtime → syntax/ast` edge the row promises is not reached, and is not added.
Removing the graph fields does not remove the import: after 8d, 124 of the runtime's 213
production files still import `syntax/ast`, 44 of them importing no `lower`, with 2,203 textual
references to 182 of its names. What remains, by what the runtime takes as syntax:

| What the runtime still reads as a tree | Names | References |
|---|---|---:|
| The declaration a state, region or pseudostate was built from, handed out by a machine's accessors (`StateOf`, `VertexDecl`) | `*ast.StateNode`, `*ast.StateRegion`, `*ast.PseudostateNode` | 576 |
| A declaration of any kind, for identity and diagnostics | `ast.Node` | 365 |
| Instantiation from declarations | `*ast.Usage`, `*ast.Definition` | 234 |
| Names and feature chains resolved at run time | `ast.QualifiedName`, `ast.NameSegment`, `ast.FeatureChainExpr`, `ast.FeatureReference` | 206 |
| Tree value types (operators, directions and the rest of the 182 names) | `ast.OperatorKind`, `ast.OpMul`, `ast.DirInOut`, … | 822 |

The edge is reached when the first three rows are gone: a machine's accessors answer by id and
`Origin` only, and instantiation reads a lowered description of a declaration. The value types
of the last row are the ones the row lets `program` re-export.

The first row is gone from the state executor: it names a state by `StateID`, a region by
`RegionID`, a pseudostate by `PseudoID`, a transition's end by `VertexRef` and the body an entry
transition is written in by state or region id, and asks the graph for a name, a span or a plan's
owner by that id (`StateName`, `StateSpan`, `ForkOwner`, `JoinRegion`, `RegionVertices` and the
other accessors of `lower/state_graph_ids.go`). Of the 576 references 17 remain, with 1,642
references to the tree in 123 of 216 production files: the readers a caller holding the tree
uses (`state_decls.go`: `CurrentState`, `ActiveStates`, `StatePath`, `SetBreakpointAt` and the
rest, each a conversion over the id form in `debug_ids.go`) and three switches over a
declaration of any kind. A terminate action is still handed out as its usage, and the accessors
of `state_graph_ids.go` still read the declaration behind an id inside `lower`.

The action executor is part of the way. A performance (`actionFrame`) names what it performs by
`NodeRef`, the flow and the id of its node in it, since a node belongs to its parent's flow or to
the flow of a block under it and two flows number their nodes alike; the performance of a loop or
branch body is of no node of any flow and keeps the body statement instead. A token's step asks
its flow by id for what it does: the successions it may take and awaits, whether a pin is starved,
whether it performs, how many times it repeats, where a flow starts. A repeated step's barrier,
the performances ongoing or pending at a node (what a terminate ends, what a streaming flow
reaches) and the target of an object flow are named by `NodeRef` too. An object flow is named
by the node it leaves and its position among that node's (`lower.FlowKey`): a held or staged
value remembers the flow that brought it by that, and the succession of a succession flow names
the flow it carries the same way (`ActionEdge.Flow`). The declaration is still
read for a node's features, callee, name and scope (`actionFrame.decl`), for the node a terminate
names before it is found in a flow around it, and by the statements of a body.

The lowered records themselves are being cleared of the tree the same way, a field at a time.
A field that holds a node of the tree where the closed form writes what the node says (a
succession's declaration beside its ids, a statement's expression beside its `ExprID`) is a
syntax handle. A handle nothing outside `lower` reads is unexported, so it is lowering's working
state and the compiler refuses a new reader; one still read is listed in `treeHandlesRead`
(`lower/closed_fields_test.go`), which only shrinks: 9 of the 87 handles are listed. A record
whose handles are all unexported holds closed fields alone; a
succession (`ActionEdge`) is the first, its guard and the scope it reads in found by `GuardID`
in the flow's expression table.

That list counts fields, not what the runtime reads. The runtime still reads a declaration
where a record gives an id and the id is turned back into the declaration (`DeclOf`,
`Provenance.Node`, `StateOf`), where a method hands the declaration out, and from the records
the list does not cover (`Transfer`, `FeatureFlow`, `BehaviorOrder`), so
a handle leaving the list does not mean a decoded document could serve its reader. What the
runtime reads is measured over its type-checked production files and may only fall
(`TestInterpreterTreeReadsOnlyFall`, `tests/hygiene`): 972 references to the tree in 89
production files, 90 reads of a tree node from lowering and 3,200 expressions holding one. `develop` before the
state executor named its states by id stood at 2,233 references in 126 files and 623 reads.
Progress is stated in those four figures, with the handle count beside them.

Moving a read from the tree into the IR also moves bytes into every binary. The browser REPL is the
one with a download budget (`TestBrowserREPLWalkthroughs`, `tests/wasm`), so each slice of this work
states what it adds to the gzipped REPL, measured on `develop` at `8a6bf6ec1c` (16,240,748 bytes). Every row is
taken on one machine with go1.27.5 linux/amd64; the gzipped size varies by a few hundred bytes
between build machines, so a row compares only with the rows beside it:

| Slice | Gzipped REPL, bytes | Added |
|---|---|---|
| Library and quantity operator tables keyed by the IR's operator | 16,241,845 | 1,097 |
| A terminate's target resolved at lowering | 16,244,651 | 2,806 |
| Directions and declaration kinds as IR values | 16,244,630 | -21 |
| Terminate actions carried by vertex reference in the state executor | 16,245,604 | 974 |
| Recorded reads of lowered names and relationship kinds as IR values | 16,245,978 | 374 |
| Expressions evaluated by lowered id and chains walked over the record | 16,248,121 | 2,143 |
| Pseudostate kinds compared as IR values in the state executor | 16,246,925 | -1,196 |
| Memoized footprint of an expression by id | 16,247,139 | 214 |
| Parameter directions as IR values in the tools and a framed quantity read from the record | 16,248,861 | 1,722 |
| Aggregates folded over the IR's operator | 16,247,938 | -925 |
| What holds a subsetted event named by a chain, interned beside the chain | 16,247,355 | -583 |
| A run-to-completion literal, two footprints and a subsetted event with what holds it, read by expression id | 16,248,376 | 1,024 |

The last two rows were taken beside a second measurement of the row above them (16,248,863). Why
either falls is not explained: both add code, the first measured 262 bytes fewer and then 1,132
bytes more on another machine over two bases, and neither is to be read as a saving. The row after them was
taken beside a third measurement of the row above it (16,247,352).

Those rows were built with the commit stamp the Go build writes into a binary (the revision and
whether the tree is modified), and the stamp alone moves the gzipped size: the tree of the last row
measures 16,248,376 clean and 16,247,888 with one unrelated line modified, which is the figure
first recorded for it. The rows above therefore compare only to within about 500 bytes. That the
stamp also explains the two falls is a hypothesis: neither row has been measured again both ways.

From that row on, a slice is measured with the stamp off, which gives one figure for a clean and a
modified tree:

```bash
GOFLAGS=-buildvcs=false OPENSYSML_REQUIRE_WASM=1 go test -count=1 -v -run 'TestBrowserREPLWalkthroughs/fits' ./tests/wasm
```

Measured so, `develop` at `8a6bf6ec1c` is 16,240,948 bytes. The size budget the test enforces is
still read from a stamped build.

| Slice, stamp off | Gzipped REPL, bytes | Added |
|---|---|---|
| Every slice above, up to what holds a subsetted event | 16,247,345 | 6,397 |
| A run-to-completion literal, two footprints and a subsetted event with what holds it, read by expression id | 16,248,135 | 790 |
| A body binding and a guard's statement orders taken by expression id, and the unit, frame and library-conformance questions of a lowered expression | 16,248,330 | 195 |
| A quantity bracket's unit asked of its record for its term, product and text | 16,246,856 | -1,474 |
| A state's body bindings, its guards' statement orders and a time trigger's argument taken by expression id | 16,247,916 | 1,060 |

The bracket row falls though it adds code; two machines measure the same figure and the fall is not explained.
The stamped build the budget test measures is over its budget on the last two rows alike, so
`make wasm-check` fails on that one test with and without the last slice.

The runs that compared the bracket slice's outputs with the tip under it (5,903 of them) evaluated
no frame or scale bracket, so they say nothing about it. What covers it is the trace of the 494
conformance cases that name an instance to build (`-trace -instantiate`), byte-identical in output
and exit status, six of which evaluate such a bracket 90 times. No example model was traced.

Most slices leave every closed form of the conformance cases byte-identical. The ones that do not
are listed here with the forms they move:

| Slice | Forms moved | What a moved form gains |
|---|---|---|
| What holds a subsetted event named by a chain, interned beside the chain (`Accept.SubsetsHolderID`, `Transition.SubsetsHolderID`) | 12 of 11,630: the behavior stating the trigger and the whole model, in `send_sibling_event_not_taken`, `send_sibling_event_taken`, `send_sibling_event_unselected_accept`, `send_sibling_invoked_event_not_taken`, `send_sibling_invoked_event_taken` and `state_space_zero_crossing_performer` | One expression at the end of the behavior's table, the chain's operand (`right` of `accept :> right.alert`), 104 to 106 bytes; no member is added to the form and no other id moves |

A footprint names what a move touches without the tree: the node whose pin a place is and the
joins and merges a move converges on are `FlowNode`s (a flow and a node id in it), and the state
whose activity a place stands for is a `MachineState` (a machine and a state id in it), which the
runtime builds with `StateGraph.Activity`. A node or state is the same one only within one lowered
graph, so the pins of a node of a recursive action's body, which is lowered once for the outermost
performance and once more for every deeper one, are told apart between those two graphs where
the declaration made them one place.

Where the runtime asked a declaration only what it is, it asks the flow by id instead: a
token's step is chosen by `StepOf` (with `StepRefusal` for the message refusing a node that
has no step), and a routing or accept test by `FormOf`. Lowering still answers both from the
declaration; the runtime no longer holds it for the question. A message or a trace names
a node by the name its origin records (`NodeName`), which a token, a node reference and a
performance read in place of the declaration's own. A fork, a join, a merge and a
decision are stepped, their held objects carried, a succession's guard evaluated and a
decision's branch chosen from the node's id alone. An accept is matched against a message, and a
token told held for a synchronization or not, from the token's node reference. A node's and an
expression's trace label is computed by one function in lowering (`NodeLabel`, `ExprLabel`), which the
interpreter and the solver's encoding both call; the interpreter still passes it the declaration, so the
figures fell there because the code moved, not because a declaration stopped being held. Where a handle is asked only what kind of
thing it is, the record states the kind beside it: `Awaits` on a transition and an accept is the
kind of event its trigger is, with the names a trace and a diagnostic give it. A transition
states what its trigger names beside that (`Operation`, `Parameters`, `SubsetsID`), so its
trigger is unexported. An accept states the event its payload subsets the same way
(`SubsetsID`, in the table of its flow). The type an accept or an accept trigger names (`SignalType`) is a
`lower.TypeName`, the name as written with no node of the tree: the runtime resolves it in the
record's scope through one reference per record, which it builds and keeps
(`Context.triggerType`). A
sealed machine numbers its entry, do, exit and terminate behaviors and the effects of its
transitions (`StateBehavior.ID`, a `program.BehaviorID`) and keeps their footprints by that
number. The order a body's statements may run in is named by the lowered list itself (its
first statement and length), not by the declarations of its owner and first statement: a model
lowers a body once (`Model.actionGraph`, `stateGraph`, `nodeFlow`), so the list is a stable
name for it. An action's flow holds the orders of the lists a node's performance runs
(`ActionGraph.HostedOrder`): it orders a list the first time a run reaches it, so a branch no
run takes costs nothing, and the interpreter asks the flow rather than working an order out. A
machine holds a behavior's the same way (`StateGraph.BehaviorOrder`). The
accessors of `lower` that answer from a handle (`ActionEdge.GuardAt`, `DeclScope`) and the
symbols and scopes the records point to are the two steps after that.

`docs/project/spec-compliance.md` does not move: no semantic rule changes. The documentation
census (`make docs-counts`) is unaffected: step 8 does not rename the graph types, so
`architecture.md` keeps naming `ActionGraph` and `StateGraph`. `design/action-executor.md` shows
a token's location as the node's id in its flow, as step 2 made it.

## Risks and open decisions

Each needs a human decision; the recommendation is the one the design above assumes.

1. **Package name and location.** `internal/ir/program` (this document), `internal/ir/exec`
   (reads well but collides with the `exec` layer name in every grep and in the layering table)
   or `internal/ir/behavior` (collides with `check/passes/behavior`). *Recommend `program`.*

2. **Expression lowering in scope, or identity only.** Steps 1–5 and 8–10 deliver the identity
   and lifetime goals without touching the evaluators; the `exec/runtime → syntax/ast` forbidden
   edge, however, is only reachable through 6a/6b, which are the largest and riskiest steps
   (`eval.go` has 81 AST-bearing signatures and the pilot differential pins evaluation results).
   *Recommend keeping 6a/6b in scope but landing 1–5 first and re-estimating 6 against the
   inventory at that point; the forbidden edge is the exit criterion, not a mid-point.* The
   re-estimate moved that criterion to step 8: lowering every expression is necessary for the
   edge but not sufficient, since the graph-structure signatures keep the import until the AST
   fields go. Step 6b's own criterion is the evaluator hygiene test.

3. **Where name resolution happens for expressions.** Resolving at lowering time (this design)
   makes lowering depend on the resolver's state and means an edit that changes resolution
   invalidates the graph, which step 10 handles; resolving at run time keeps today's behavior but
   keeps `*symbols.Scope` on hot records forever and blocks the closed form. *Recommend lowering-
   time resolution with `SymbolRef.Name` as the run-time fallback for type-dependent chains.*

4. **Ids per graph or process-wide.** Per-graph indices (this design) are dense, cheap and need no
   synchronization, but are not unique across graphs, so every wire type must carry `GraphID`.
   *Recommend per-graph; a global arena buys nothing the digest does not, and pins memory.*
   As landed in step 2, the action frame's tables are keyed by
   `NodeRef{Graph *lower.ActionGraph, ID program.NodeID}`, not a bare `NodeID`: one performance
   mixes nodes of its own flow, block flows and adopted callees, each its own graph. The pointer
   stands in until step 9's `GraphID` replaces it.

5. **`GraphID` as a content digest versus a workspace-assigned serial.** A digest lets two
   sessions and two processes agree without coordination and makes snapshot compatibility a
   local check; a serial is cheaper to compute. *Recommend the digest; the canonical encoder is
   needed anyway for the embedded target.*

6. **Whether `Origin` carries the span.** Spans go stale on the first edit above them; carrying
   them means a diagnostic from a long-running session can point at the wrong line. The
   alternative is `Path` only and a lookup through `Provenance` for the span at render time.
   *Recommend carrying the span and the document name: diagnostics are rendered at once in almost
   every path, `Path` is there for the late ones, and the frontends already re-resolve spans on
   the current tree for hovers.*

7. **What the debugger promises across an edit.** Re-anchoring by `Origin.Path` recovers named
   members; anonymous nodes (`then`, `first start`, unnamed `decide`) re-anchor by kind and
   ordinal within their owner, which is wrong when a sibling was inserted before them. *Recommend
   re-anchoring with a typed report of what moved or was lost, and documenting that anonymous
   breakpoints may shift, rather than restarting the session or pretending the old tree lives.*

8. **`check/passes` and `ir/view` as readers of the graphs.** Today the behavior passes read
   `Transition.{Source,Target,Decl}` from the tree side; after step 8 they read ids and use
   `Provenance` for the node to attach a diagnostic to. That keeps `check` importing both
   `ast` and `program`, which the layering permits. *Recommend no new forbidden edge for `check`;
   it is a checker and legitimately reads declarations.*

9. **`lower`'s exported declaration helpers.** The 56 exported AST-signature functions
   (`DeclaresNodeFeature`, `SendPayload`, `IsCaseNode`, `ClassifierBehaviorOf`, …) are used by
   passes, views and tools and are not on the runtime path. Leaving them makes `lower` both the
   lowering and a declaration utility library. *Recommend leaving them for this change and
   revisiting once step 8 shows which are still called from outside `lower`.*

10. **Snapshot compatibility.** Snapshots written before step 9 have no `GraphID`; a snapshot
    format bump is a user-visible change for anyone persisting them. *Recommend accepting a
    one-time format version bump at step 9 with a changelog entry, refusing old snapshots with a
    typed error rather than guessing.*

11. **Baseline drift through error text.** Steps 4 and 6 replace `nodeDescription(node)` and
    the chain/subject name helpers with lowered `Origin` fields; a one-character difference moves
    conformance `.expected.json` files, gRPC fixtures and possibly pilot rejection records.
    *Recommend pinning the current strings with a table test in step 1 (`Origin.String()` equals
    `nodeDescription(node)` over the conformance corpus) so step 4 cannot drift silently.*

12. **The `ExpressionParser` seam's owner.** Returning a lowered expression from the seam means
    every installer (REPL, gRPC service, tools) must lower with a resolver, which moves resolver
    access to the installer; as landed in 6b-2 the installer wraps its parser in
    `lower.ExpressionReader` and the run supplies the scope. *Recommend it: the seam exists to keep parsing out of
    `exec`, and lowering belongs on the same side.*
