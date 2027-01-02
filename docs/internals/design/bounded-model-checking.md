# Bounded model checking of behaviors

A design for exploring every admissible interleaving of an action or state machine, up to a
bound, and reporting the outcomes the specification leaves open, the deadlocks a run can reach,
and the requirements an interleaving can violate. This note fixes the data shapes, the reduction
rule, the bounds and the user surface so the work can be reviewed before code is written, and so
each stage can be judged complete on its own.

What is implemented of it is the `explore` scheduling policy
([scheduling](scheduling.md#exploration-explorego)): every linearization within a budget of runs
and choice points, each replayed from a fresh context, with the distinct outcomes, their
linearization counts and one witness per outcome reported, and an honest `incomplete` when the
budget stopped it. It runs every linearization rather than one per equivalence class, and it
reports outcomes, not deadlocks or requirement violations; the snapshots, the partial-order
reduction and those analyses remain this proposal's.

## The problem this answers

The Kernel Semantic Library states a **partial order** between the performances of a behavior. A
succession is a `HappensBefore` link that orders one whole occurrence before another
(`Occurrences.kerml`); nothing orders two steps no chain of such links connects. Fork branches,
orthogonal regions, the `do` behaviors of concurrently active states, and two nodes reached by
independent chains are unordered, and the library states no conflict rule for two unordered
writes of one feature. One model therefore admits many executions, and every one of them
conforms.

The executor runs exactly one, chosen by the run's scheduling policy
([scheduling](scheduling.md)) and reported at each choice point. Under the default `reverse` the
choice is fixed and documented — tokens are stepped in descending index order within a step, a
fork appends its branch tokens in succession-declaration order, the first holding guard, the first
enabled transition and the first of the regions an event selected fire — while `seed:<n>` draws
every one of those, transition and region order included, from a generator the seed replays;
only the order regions are entered and exited in on a composite transition stays declaration
order under every policy, since it is no choice point. [The semantic
oracle](../../project/behavior-semantic-oracle.md) separates what the library fixes from what
that scheduling chose. The compliance map marks the rows where the runtime picks an
order the specification does not as approximate. The `explore` policy answers which outcomes the
admissible executions reach, by running each of them within a budget; what no surface offers is
the question a safety case asks at scale: *does any admissible execution violate this
requirement, deadlock, or end in a state the model did not intend?* Enumerating every
linearization answers it only for behaviors small enough to enumerate, and a race the scheduling
happens to resolve the intended way is invisible to a single run.

The pinned OMG pilot evaluates expressions and executes neither actions nor state machines
([pilot execution referee](../../project/pilot-execution-referee.md)), so there is no reference
to compare an exploration against; the reference is the library text, as the oracle reads it.

## Scope

In scope, in stage order (see [Stages](#stages)):

1. **Actions**: token flow over a lowered `ActionGraph`, including nested action nodes,
   fork/join/merge/decision, body statements, and `accept` of messages posted within the checked
   behavior (a `send` on one branch, an `accept` on another).
2. **State machines**: transition selection and firing over a lowered `StateGraph`, orthogonal
   regions, `do` behavior interleaving, deferred events, and the order in which events posted
   at one instant are dispatched.
3. **Time**: time triggers and change events, explored as the choice of which of several events
   due at the same instant is dispatched first. Time itself is not a choice: the event queue is
   ordered by timestamp, and only ties are branching points.

Out of scope, and stated as such in the report where they apply:

- **Data nondeterminism.** Inputs, `in` parameters and unbound features are fixed at the values
  the caller gave; the checker explores scheduling, not the value domain. Value-domain questions
  are the SMT layer's (`internal/exec/solve`), which reasons about constraints and requirements
  over free variables and has no notion of a behavior's state. The two are complementary and stay
  separate here; [SMT bounded model checking](smt-model-checking.md) is the design that gives the
  solver that notion, with this engine as its referee.
- **Unbounded state spaces.** A merge-loop, a `do` behavior that never completes or a time
  trigger that re-arms itself produces infinitely many states. The checker is *bounded*: it
  reports what it found within the bound and never claims more.
- **Behavior across objects, beyond the clock.** A check searches the behaviors its invocation
  started and every machine the objects they materialize bring onto the same clock; a signal to
  one of those is followed as that machine's dispatch. A signal to an object whose machine no
  executor of the invocation runs stays in flight on the bus, an effect recorded and not followed.
- **Liveness.** Only reachability properties: a requirement violated in some reachable state, a
  deadlock, a divergent outcome. "Every run eventually reaches `done`" is not asked.

## What is explored

A **state** of the exploration is the whole mutable condition of a run at a point where the
scheduler has a choice:

| Component | Where it lives today | What the checker must capture |
|-----------|----------------------|-------------------------------|
| Token list | `ActionExecutor.tokens` (`[]Token`: id, location, wait, frame, paused body) | The multiset of (location, frame, wait) — the id is scheduling detail and is dropped from the canonical form |
| Performance frames | `actionFrame` tree under `performances.root`: `data`, `locals`, `live`, `subactions`, `pending`, `nested`, `ended`, `began` | Every frame reachable from a token or from the root, with its held values and delivery queues |
| Merge and breakpoint bookkeeping | each token's `Via` and `moved` (the succession it arrived over and the sweep that moved it), `ActionExecutor.sweep`, `firedBreakpoints` | The arrivals (they decide whether a merge admits a token); breakpoints are disabled during exploration and not captured |
| Object values | `Context.instances` → `Instance.FeatureValues`, connector ends, classifiers | Every object the behavior reads or writes, the performing object included |
| Messages in flight | `Context.messages` (the message bus `send` posts to and `accept` consumes from, oldest first) | The bus contents in arrival order |
| State configuration | `StateExecutor.activeConfig`, `stateStack`, `history`, `stateAttrs`, `stateData` | All of it |
| Event queue | `StateExecutor.eventQueue` (a heap ordered by timestamp, completion first, then arrival), `deferred`, `timerScheduled`, `changeFired`, `changeWaits` | The queue as a sequence in dispatch order; the latches |
| `do` behaviors | `StateExecutor.doActions` (in state-entry order, one action per round) | The pending statements of each, and where its flow paused between token moves |
| Virtual time | `Context.clock` (`now` and the waiters on it), shared by every executor of the context | Captured, not explored |

Not captured: the memo tables (`calcShapes`, `writeTargets`, `invocationTargets`, literal
caches, compiled calc closures, effective features), the lowered graphs, the symbol tables.
These are functions of the model, not of the run, and are shared by every explored state. The
`Context` is therefore split into the **model-derived** part, `runtime.Model`, that is shared
and the **run-derived** part, `runtime.Context`, that is a state (`instances`, `created`,
`lives`, `occurrences`, `variantObjects`, `selectedVariants`, the runs' `calcUsageRuns`,
`activations`, the id sequence, the bus, the clock, the scheduler, the trace). A `Model` is
built once per analysis worker — it memoizes into plain maps as the resolver does, so it is
shared exactly as far as the resolver is — and `NewContext(model, maxSteps)` allocates the
run-derived part alone. This split was the single largest change the checker needed, and the
executor benefits from it on its own: a fresh run no longer rebuilds what the model fixed.

The `Context` already journaled feature-value writes and object-identity changes while a probe
or transaction was under way (`beginJournal`, `journalWrites`, `journalUndos`), and rolled them
back on failure. That was an undo log for one component of the state. The checker generalizes it
rather than adding a second mechanism: a **snapshot** (`Context.Snapshot`, and the executors'
`Snapshot` that add their own state) is a journal mark taken between steps, extended to cover the
token list, the frame tree, the message bus and the state-executor fields above, and **restore**
(`Snapshot.Restore`) is a rollback to that mark, repeatable until `Release`; `beginJournal` and
`beginProbe` take the same mark and roll back the same way. Restoring
puts values back into the maps and frames the run already holds, so every object keeps its
identity and every alias into it stays valid; a usage re-instantiated since denotes again the
object it denoted at the mark; an open calc usage evaluation keeps the outputs it had worked out
at the mark and no more; what the run made after the mark is abandoned and the identities
it took are handed out again — never one another context sharing the identity sequence (a REPL
re-analysis adopts the replaced context's, `AdoptIdentities`) took since, whether or not that
context is still around, since identities are monotone across contexts and no part of the
canonical state. The sequence remembers of each context only how far it took, so a replaced
context is collected. An undo log suits depth-first exploration — only
the path from the root to the current state is live, and backtracking one move undoes one move's
writes — and avoids copying the object graph at every choice point. A snapshot is taken between
steps, never from inside one (`ErrSnapshotMidRun`). A body paused mid-statement — a token
suspended at a breakpoint or on the clock, a `do` behavior waiting — is explicit state, a
`bodyRun` of statement cursors, block and loop frames, the nested performance under way and a
`bodyWait` descriptor, so the snapshot captures it and restore resumes it; its cursors point
into the model's lowered statements, which is why a portable `HeldImage` refuses it
(`ErrSnapshotPausedBody`) while a snapshot of the same context does not.

### The atomic step

The executor's `Step()` under a fixed policy is a tool artifact: it steps every token once, in a
fixed order, and the
[oracle](../../project/behavior-semantic-oracle.md#what-the-library-fixes-and-what-a-trace-adds)
already warns that a `step N:` line is a boundary the library does not define. The checker must
not explore interleavings *inside* that artifact, nor interleavings finer than the library
admits. The `explore` policy already takes the unit below for actions: one of its steps is one
token advancing one node, so a branch of several nodes can be overtaken between any two of them
(`action_explore_write_between_branch_nodes` is the case a lockstep step would have missed).

The unit the library defines is a **performance**: a node's body runs "completely before" its
successors start (`HappensBefore`), and two unordered performances may overlap arbitrarily in
time. Two consequences:

- The atomic unit of exploration is **one token advancing one node**: run the node's body to
  completion, follow its enabled successions, and stop. This is what `stepToken(i)` does today
  for a leaf node; for a node with a subflow it is one step of that subflow, which the frame tree
  already makes a distinct token.
- Because two unordered performances *may* overlap, a body with several statements is not
  atomic against a concurrent body under the library's reading: `left { x := 1; y := x }` and
  `right { x := 2 }` admit `y = 2`. The checker takes the coarser reading — one body, one atomic
  step — and says so in the report. Statement-level interleaving multiplies the state space by
  the product of body lengths for no property a systems model states; the coarse reading is
  also the one the executor implements, so for an action the checker's outcomes are a superset
  of the executor's rather than of a finer semantics it does not have. A later stage may add a
  `-granularity statement` mode if a property needs it.

For a state machine the atomic unit is **one dispatch**: take one event off the queue, select
the transitions it enables in the active configuration, fire them, run entries and effects, and
stop. A **do step** is one token move of one due `do` behavior's flow, and the dispatch owed is drawn
against each. Every executor on the invocation's clock — the behaviors started and the
machines of the objects they materialize — moves one unit at a time, and the checker draws
which moves as the clock's `runDue` draws it (`ChoiceDueOrder`): the executor drawn holds the
turn until it has no move left at the instant, then the order is drawn again.

A do step moves one token of the body's flow, and after each move the machine may dispatch or
move the flow again, a recorded choice (`choiceStepOrder`); the fixed policies instead advance
every steppable token of the flow once a round and dispatch between rounds. That run — the whole
round, then the dispatch — is one path of the checker's enumeration, so for a machine with a
looping `do` the checker's outcomes are a superset of the fixed policies'
(`state_do_action_loop_timed_exit` searches to completion over its four; see the
[do-step site](region-order-scheduling.md#the-do-step-site)).

### The choice points

At each state the checker enumerates the **enabled moves**:

- **Action**: every token whose node can advance now. A token at a plain node always can. A
  token at a join that has not collected cannot. A token whose body is paused can when the
  body would go on if resumed (`Token.resumable`): at a breakpoint always, on the clock once
  the performed action's wait has ended — so a performed action and a sibling accept due at
  the same instant are two moves, either first. A token parked at an `accept` (`Wait != nil`)
  can when its wait is answered in the current state: for a message
  accept, when `Context.messages` holds a message `acceptMatch` would take; for a time or change
  trigger, when `triggerHolds`. The executor already retries every parked token on every step
  and clears the wait only when the match succeeds (`stepNestedAction`), so the checker asks the
  same two questions without taking the message — a readiness probe that reads the bus and the
  guard and mutates nothing, evaluated under `beginProbe` where the guard could have effects.
  A probe that fails — `acceptMatch` leaves a routing error in its error slot because the `via`
  port does not resolve, or `triggerHolds` returns one — also makes the token a move, as
  `HasPendingSignal` counts that case as pending today: taking the move raises the typed
  runtime error, which the report lists as a violation with its witness, not as a deadlock. A
  parked token whose wait is neither answered nor failed is not a move; a state in which no
  token has a move and some token is parked is a deadlock, as `ErrAcceptDeadlock` reports it
  today. A token at a decision has one move per succession whose guard holds — the library
  fixes exactly one (`DecisionPerformance::outgoingHBLink [1]`), so with guards evaluated
  against the current state there is normally one; overlapping guards are a model defect the
  executor reports as a `ChoiceDecisionBranch` today, taking the first in declaration order
  under `reverse` and `declared` and a seeded draw under `seed:<n>`.
- **State machine**: with one event at the head of the queue there is one move. Several events
  the library leaves unordered at one instant are one move each (`choiceDispatchOrder`, drawn in
  `processNextEvent`): time-trigger events with each other and with the earliest pool event of
  the same timestamp, so a state that reacts differently to `A` then `B` than to `B` then `A` is
  found. Two orders are library-derived and never drawn: completion events keep their precedence
  over pool events at the same instant (`eventHeap.Less` — a state that has completed leaves
  before it reacts), and pool events dispatch in arrival order (`earlierFirstIncomingTransferSort`,
  as the [alignment note](precise-semantics-alignment.md) records under its state-machine
  rows), so seven sends at `t=0` are one dispatch sequence, not 7! of them.
- **`do` behaviors**: one move per active do behavior with pending statements.
- **Regions**: one event enabling transitions in several orthogonal regions is one dispatch
  under run-to-completion. Selection happens once, against the state before any reaction fires:
  `selectTransitions` evaluates every candidate's guards over the active configuration and then
  the selected transitions fire, so a reaction's effect cannot enable or disable another
  region's transition for the same event — that write is seen by the *next* dispatch's
  selection, which the captured state carries. The checker keeps this reading, and what it
  explores inside a dispatch is the order in which the selected reactions run, which the
  library leaves open and the executor draws through its scheduling policy today
  (`ChoiceRegionOrder`: declaration order under `reverse` and `declared`, a seeded draw under
  `seed:<n>`, every order under `explore`). Order matters in two ways. Two reactions that write
  shared data, or one that writes what another's effect reads, reach different states in
  different orders. And a reaction that leaves a composite state deactivates every leaf under
  it, so a sibling region's candidate whose leaf was left is dropped when its turn comes
  (`dispatchInOrder` checks `isActive` before each firing, not at selection): a region-local transition out of a parallel composite fires alone in one order
  and after its sibling's reaction in the other. The active configuration is therefore part of
  a reaction's footprint — it reads the activity of its own leaf and writes the activity of
  every state it exits or enters — and the dispatch is split by the independence relation
  below: the selected reactions are partitioned into groups whose footprints intersect, each
  group of size `k` contributes `k!` orders, and the dispatch has one move per combination;
  groups of size one contribute nothing, so a machine whose regions keep to their own data and
  their own states has exactly one move, as today. Each order applies the executor's fire-time
  checks in that order, so a candidate an earlier reaction left is dropped exactly as the
  executor drops it, and runs to completion before the next event is taken, so the
  run-to-completion boundary is kept. A witness records the region order it took and the
  candidates that order dropped, and the replay scheduler honours it. Without this split the
  checker could not claim to find a divergence two regions produce, and the verdict would have
  to exclude it.
- **Choice pseudostates**: a compound transition through a `choice` has one move per branch
  whose guard holds *after* the effects of the segments into the choice have run — the guards
  are read against the state those effects leave (`state_route.go:resolveChoice`), so a branch
  an incoming effect enables is a move and one it disables is not. Several enabled is the
  executor's `ChoiceTransition` at `choice <name>` today, the first in declaration order under
  `reverse` and `declared`, a seeded draw under `seed:<n>`, every branch under `explore`. A
  junction contributes no separate move: its branch is settled before the transition fires,
  from the state the dispatch starts in, and is part of the transition's enabledness. A
  junction with no way through leaves the transition unenabled, so it is not a move.
- **Not a move**: a composite state's completion is a completion event queued at the current
  instant as a leaf's is, ordered by the same `eventHeap` rule. It is read from the state, not
  drawn.

### The properties

A run is a **violation** when, in any reached state:

1. A **requirement** or **constraint** the user named evaluates `false` — the same
   `-requirement`/`-constraint`/`-satisfy` verdict the CLI reports today for one run, evaluated
   over the checked object at each state. Properties are evaluated only at states where no
   body is mid-run (there are none, by the atomicity rule), so a transient value inside one
   performance is never a false violation.
2. A **deadlock**: no enabled move and the behavior is not complete (`ErrActionDeadlock`,
   `ErrAcceptDeadlock` as the executor reports them, but now for every schedule, not one).
3. A **typed runtime error** a body raises (`errBindingConflict`, an unbound feature, a
   budget exhaustion is *not* one — see bounds).

A run is **divergent** when two complete executions end with different values of a feature the
user named (or, by default, of any feature of the checked behavior or object). Divergence is not
a violation — the library admits it — but it is what the semantic oracle calls the tool-defined
outcome, and a model that depends on it has a defect the modeler should see. The report lists
each divergent feature with the set of final values and one witness schedule per value. The
question a named feature asks is the framework's `sensitive`, and the `smt` engine answers the
same question, under the same `-check-diverge`, by its two-copy query: a divergent feature is a
*witnessed* sensitivity with the first two values' schedules as its pair, and a clean
exhaustive search of a `sensitive` question is the bounded negative *holds*, the pair the
`smt` engine spells as *no sensitivity found within k moves*.

## Partial-order reduction

Exploring every interleaving of `n` concurrent tokens over `k` steps each is `(nk)!/(k!)^n`
schedules. Almost all of them are equivalent: two moves that touch disjoint data reach the same
state in either order. Partial-order reduction explores one representative of each equivalence
class.

### The independence relation

Two enabled moves `a` and `b` are **independent** in a state when executing `a` then `b` reaches
the same state as `b` then `a`, and neither disables the other. The checker approximates this
statically and conservatively from the lowered IR: it computes, per node, a **footprint**

```
footprint(node) = {
  reads:    features the body's expressions read, by resolved declaration,
            and features the guards of the node's outgoing successions read
  writes:   Assign.Target / AssignTarget.Steps[last], bind ends, out pins delivered
  sends:    Send targets (port or receiver), by resolved feature; every feature
            the address leads through is read (`hub.dest.inPort` reads hub and dest)
  accepts:  Accept.SignalType / ViaPort, and the features an accept's trigger
            condition reads
  control:  the join/merge nodes the token's successions reach; for a transition,
            the states it exits and enters (written) and the leaf it fires from (read)
}
```

The footprint covers the whole atomic move, not the body alone. Advancing a token evaluates
the guards of its outgoing successions (`enabledSuccessions`) and, for a parked token, the
trigger condition that answers its wait (`triggerHolds`), so a feature either of those reads
is a read of the move: a branch that writes `ready` and a branch whose succession is guarded
`[ready]` are dependent, since their order decides which successor is taken. For a state
machine the same rule covers a transition's guard and effect, a state's entry and exit
actions, and the change condition a change trigger polls; its `control` entry makes a
transition that leaves a composite dependent on every sibling candidate under it, since
firing it decides whether they still fire.

and declares `a` and `b` **dependent** when any of these hold:

- `writes(a) ∩ (reads(b) ∪ writes(b)) ≠ ∅`, or symmetrically — a data race.
- `sends(a)` may deliver what `accepts(b)` waits for — a message the order of moves can make
  available or not.
- Both moves send, or both accept, whatever their receivers or signal types — the bus is one
  context-wide list in arrival order (`Context.messages`), so two sends leave it in the order
  they ran and two accepts each take the oldest match from a list the other has changed;
  neither pair reaches the same captured state in both orders. Sends to distinct receivers
  are no exception: the captured bus keeps their order, and an accept whose match is by signal
  type alone can observe it.
- `control(a) ∩ control(b) ≠ ∅` — both tokens converge on one join or merge, whose behavior
  depends on arrival count and order (`stepJoinNode`, `stepMergeNode`).
- Either footprint contains a **dynamic** target the static analysis cannot resolve: a chained
  assignment whose `Base` is an expression (`assign pick.target.mark := …` where `pick` is an
  object-valued pin), a `send` through a `via` path routed by connections, a feature read
  through a variant selection, a constructor `new T(…)` (the object it materializes joins
  `all T` and starts `T`'s classifier behaviors, effects no feature names). Such a move is
  dependent on every other move. This is the soundness clause: the reduction never assumes
  independence it cannot prove.

Two moves in different `actionFrame`s that read and write only their own frame's `data` are
independent by construction; this is the common case for fork branches that compute into their
own pins and meet at a join, and it is what makes the reduction effective on real models.

An asserted constraint is read at every state, so the order of two moves it can observe is
part of the verdict even where neither move reads the other's write. A move writing a feature
an asserted constraint reads (`checker.observed`, from the constraint's own footprint) is
therefore dependent on every other such move, and on every move when more than one behavior
asserts; a move writing nothing an assertion reads keeps the footprint it has. Where the
constraints' reads cannot be listed (a state machine's, a nested action's, a dynamic footprint)
the search keeps every order.

Footprints are computed once per node when the graph is lowered, in `internal/ir/lower`, and
stored beside `Bodies` as `Footprints map[ast.Node]Footprint`. The lowering layer already
resolves every name a statement uses (`Assign.Scope`, `Send.TargetSym`, `AssignTarget.Steps`);
the footprint is a projection of what it has, not a new analysis. That keeps the executor's
invariant that the runtime consumes lowered IR and re-derives nothing from `symbol.Decl`.

### The algorithm

The first checker uses **persistent sets** with a sleep set, the classic static reduction: at
each state, pick one enabled move `a` and grow a set from it that is closed under "any move
dependent on a member is a member". Explore only that set. The sleep
set prunes moves already explored from an equivalent predecessor. With a conservative
independence relation this is sound: every deadlock and every reachable state up to equivalence
is found.

A later stage upgrades to **dynamic partial-order reduction** (Flanagan–Godefroid): explore one
schedule to the bound, then walk it backwards; wherever two moves were actually dependent at
run time (their concrete footprints, not the static ones, intersected), add the later move as a
backtrack point at the earlier state. Dynamic footprints are exact where the static ones were
"dynamic target, dependent on everything", so DPOR recovers the reduction the static clause
gave up. The concrete footprint is recorded by instrumenting the frame's `data` reads and
writes, `Instance.FeatureValues` reads and writes, and the message queues, during the
exploration run only — the ordinary executor path is untouched.

### Visited states

Reduction alone re-explores a state reached by two inequivalent paths. The checker keeps a
**visited set** keyed by a canonical hash of the state: token multiset sorted by (node identity,
frame path), frames in root-first order with values rendered through the same canonical
formatter the trace recorder uses (`recordActionStep` sorts by id for the same reason), objects
by materialization path rather than by `Instance.ID`, the event queue in dispatch order. Ids
handed out by `idSequence` and `nextTokenID` are excluded: two states that differ only in the
numbers the run happened to assign are one state. The set also remembers the shallowest
depth each state was searched from and whether the depth bound cut a schedule below it: a
state first reached the long way round, with little depth left, is searched again when a
shorter schedule reaches it, so the bound cuts what lies beyond it, never what a shorter
schedule reaches within it.

## Bounds

The checker stops a branch when any of these is reached, records which, and never reports
"verified" without stating them:

| Bound | Default | Flag | What it limits |
|-------|---------|------|----------------|
| Depth | 10 000 moves | `-check-depth N` | Moves along one schedule; a merge-loop or re-arming timer is cut here |
| States | 1 000 000 | `-check-states N` | Distinct states visited across the whole exploration |
| Time | none | `-check-timeout D` | The plan as a whole, as the framework's `Deadline` |
| Executor budgets | as today | `OPENSYSML_MAX_ACTION_STEPS` etc. | Per schedule, unchanged; hitting one is a bound, not an error |

Under the [analysis framework](analysis-framework.md) the bounds are the shared `Budget`: depth
is `Budget.Depth`, states is `Budget.Runs` — the framework says the unit of `Runs` is the
engine's, and the checker's unit is distinct states, so under `-engine all` the one figure is
`explore`'s linearizations and `check`'s states at once — and the timeout is the plan's
`Deadline`, which the framework rules a cancellation and not a verdict: a search the clock stops
is reported incomplete, naming `time` and the states and depth it reached, and the plan stops on
that step. An exhausted executor budget names itself (`actionSteps`, `steps`, `elements`, …).

A branch cut by a bound is reported as **incomplete**, distinctly from a deadlock or a violation.
The overall verdict is one of:

- `no violation within bounds` — every schedule explored ended complete or was cut by a bound;
  the bounds hit are listed.
- `no violation, exhaustive` — every schedule ended complete and no bound was hit. This is the
  only verdict that is a proof, and it is a proof relative to the atomicity rule and the
  properties given: a machine's `do` behavior is stepped one token move at a time and the
  dispatch is drawn against each move, so the fixed policies' whole round then the dispatch is
  one of the schedules ([design note](region-order-scheduling.md#the-do-step-site)).
- `no violation found, not every satisfaction evaluated` — no violation, but a requirement the
  performing object satisfies could not be evaluated at a state reached; the result is *not covered*.
- `violation` — with the property, the state, and a witness schedule.
- `divergent` — no violation, but a named feature ends differently on different schedules.

## Witness schedules and replay

A schedule is a sequence of moves: `(token-or-event identity, node-or-transition)`. The checker
writes a witness in the trace golden format the executor already produces (`.trace.golden`
lines: `step N: token@node`, body statements, `assign x <- v`), so a witness reads like any trace
and is reviewed against the [oracle](../../project/behavior-semantic-oracle.md) the same way.

Replay: the executor gains a **scheduler seam** — the one place `Step()` decides which token to
advance (the `for i := len(tokenIndices) - 1; …` loop) and the state executor's event dispatch
decides which of several same-instant events to take first. Today the policy is fixed; behind an interface

```go
type Scheduler interface {
    // Next picks the enabled move to make from those offered, in a fixed
    // presentation order; the default returns the executor's current pick.
    Next(enabled []Move) Move
}
```

the default scheduler reproduces today's traces bit for bit (the golden trace suite proves it),
a `replay` scheduler follows a witness, and the checker's DFS is itself a scheduler that
snapshots before each `Next`. A seeded-random scheduler falls out for free and is worth wiring
into the conformance harness on its own: running the corpus under several seeds distinguishes
goldens that pin a library-fixed order from goldens that pin a tool choice, which is exactly the
distinction the compliance map's approximate rows make by hand today.

The seam does not change what a step is, when errors surface, or what a trace records; the
constructor-succeeds/`initialize()`-errors contract and the error-timing tests are unaffected.

## User surface

The checker is the `check` engine of the [analysis framework](analysis-framework.md), and its
selection is the framework's: `-engine check` puts every `-action` and `-state` of the
invocation to it, on one clock run to `-advance`, so the proposed `-check-action` and
`-check-state` flags of earlier drafts do not exist — the behaviors to check are named as they
are run. Command line, alongside the check flags in
[the CLI reference](../../reference/cli.md#checking-every-schedule-of-an-action-or-a-state-machine):

```
sysml model.sysml -engine check -instantiate Fleet::truck \
    -action "Fleet::Truck::dispatch truck" \
    -check-property Fleet::NeverOverloaded \
    -check-diverge this.load
```

| Flag | Meaning |
|------|---------|
| `-engine check` with `-action "<name> [object]"`, `-state "<name> [object]"`, `-advance D` | Explore the schedules of the behaviors `-action` and `-state` would run once, on one clock: an action's to completion, a state machine's initial transition only — or, with `-advance`, up to that horizon, a wait past it left unreached |
| `-check-property <name>` | Evaluate this constraint or requirement at every stable state, the completed one included, against the values the action's performance and its performing object hold there; repeatable. A constraint an action asserts of itself is evaluated the same way unasked |
| `-check-diverge <feature>` | Report divergence of this feature (`x`, `step.out` for a performed node's output, or `this.level` for the performing object's; a name nothing holds is refused; a schedule leaving it unset ends as `<unset>`); repeatable; absent, every attribute of the action and, with a performer, every attribute of the object — with no performer there is no object, so the action's own attributes only |
| `-check-depth N`, `-check-states N`, `-check-timeout D` | The bounds, onto `Budget.Depth`, `Budget.Runs` and `Budget.Deadline` |
| `-check-witness <dir>` | Write each violation's and each divergent value's witness schedule as a trace file |

The properties are named by `-check-property` rather than by `-requirement`/`-constraint`,
because those flags ask an `evaluate` question of the object, which is `run`'s to answer once
and `check`'s to refuse by name. `-json` carries the checker's answer inside the framework's `results[]`
entry for the engine, with nothing on the wire: beside `claim`, `bounds` (every bound and
whether it was reached) and `witness` (the replayed schedule), the entry gains a `check` object
with `verdict`, `states`, `moves`, `depth`, `boundsHit`, `violations[]`, `divergent[]` (each
feature's values, each with its witness choices and file `path`) and `outcomes[]`.

REPL: `%engine check` selects the engine for `%action` and `%state` from then on — `%advance D`
under it is the horizon of the machine checked — `%check-property`, `%check-diverge`,
`%check-witness` and `%check-bounds` hold the settings the flags carry, and `%replay <witness>`
installs the replay scheduler and then behaves as `%step`/`%continue` do, so a witness can be
walked with breakpoints in the debugger. The LSP surfaces nothing in the
first stages; a code action "check this action" is a natural later addition.

Exit status follows the CLI's existing convention: a violation or a divergence is a failed check
(status 1); an exhaustive clean search passes (0); a search cut by a bound, stopped by the
clock or refused is undecided (2).

## Test contract

Written before the code, as the behavioral four-layer contract asks:

1. **Determinism of the default seam.** Every existing `.trace.golden` and `.expected.json`
   passes unchanged with the default scheduler. This is the regression gate for the refactoring.
2. **Snapshot/restore round trip.** For every conformance case, snapshot at every step of the
   default run, restore, run to completion, and compare against the unsnapshotted run: same
   trace, same values, same errors. A separate test restores to a snapshot *twice* and runs both
   to completion to prove snapshots are not consumed.
3. **Oracle cases.** Each case in the semantic oracle names the orderings it leaves open and the
   outcome it fixes. The checker over `action_join_waits_for_slowest_branch` must report no
   divergence and `arrived = 3` on every schedule; over `action_fork_branches_write_one_feature`
   it must report `x` divergent with exactly `{1, 2}` and `leftRan`, `rightRan` not divergent.
   These expectations are derived from the library text, not from the checker, and go in a
   `.check.expected.json` beside each case.
4. **Reduction soundness.** For a corpus of small models, compare the set of final states the
   reduced exploration reaches with the unreduced one (a `-check-no-por` flag exists for this
   test only). They must be equal. Include models exercising every dependence clause: shared
   write, a write to a feature another branch's succession guard reads, a write to a feature
   a parked trigger's condition reads, send/accept pairing, join convergence, two orthogonal
   regions writing one feature on one event, one region's effect writing a feature another
   region's guard on the same event reads (every order selects the same set and differs only
   in the effects), a region-local transition leaving a parallel composite while a sibling
   region's candidate is selected for the same event (one order fires both, the other drops the
   sibling), and a dynamic target that must fall back to "dependent on everything".
5. **Reduction effectiveness.** Pin the state count for the corpus so a change that silently
   weakens the reduction is noticed; this is a ratchet like the corpus gates, adjudicated on
   every movement.
6. **Bounds.** A merge-loop model must report `incomplete` with the depth bound named, never
   hang and never claim exhaustiveness. A timeout test uses a short `-check-timeout`.
7. **Witness replay.** Every witness the checker writes for the corpus replays to the state it
   claims, through the replay scheduler, and the replayed trace equals the witness.
8. **Robustness.** The failure modes in the `robustness_<feature>_test.go` suites (deadlocks, unbound parameters,
   dangling successions) are reported by the checker as violations with a witness, not as
   exploration errors. An `accept` whose matching message needs a `via` port that does not
   resolve is reported as that routing error, on the schedule that reaches it, not as a
   deadlock.

## Stages

Each stage leaves `main` green, ships behind its own flag, and is useful on its own.

1. **Scheduler seam and run/model split of `Context`.** No user-visible change. Default scheduler
   reproduces every golden. Seeded-random scheduler wired into the conformance harness as an
   opt-in sweep. Test layers 1 and 2. This is the refactoring stage; it is the largest and the
   one whose review matters most, because everything after it depends on the state being
   capturable in one place. *Implemented:* the seam and the `explore` and `seed:<n>` policies
   ([scheduling](scheduling.md)), with `seed:1` in every conformance run and
   `OPENSYSML_SCHEDULE_SEEDS` widening the sweep on demand; `runtime.Model` holding the
   model-derived part once per worker and `runtime.Context` the run-derived part, with
   `analysis.Worker` owning the model and `Model.NewContext` building only a run; and
   `Snapshot`/`Restore`/`Release` over the journal capturing the context's objects, lifetimes,
   variants, occurrences, bus, clock, id sequence, activation and run counters, trace, run
   ledgers and scheduler state, the action executor's tokens, frame tree, merge and breakpoint
   bookkeeping and step counters, and the state executor's configuration, stack, history,
   `joinArrived`, state values, event queue, deferred events, timers, change triggers, `do`
   progress and virtual time — everything layer 2 needs, which the round-trip and restore-twice tests over every
   conformance case prove. Not captured at this stage: a body coroutine paused mid-statement
   (`ErrSnapshotPausedBody`), which the eight conformance cases whose default run pauses one
   pinned until stage 3 made the wait explicit state. Stages 2 and 3 add no capture for the
   executors' present state beyond that; they add the choice points (one token, one dispatch,
   one do step), the canonical form over a snapshot, and the explicit representation of a
   body's wait.
2. **Actions, static reduction.** Snapshot/restore for the action executor's state; DFS with
   persistent sets and a visited set; footprints in the lowering layer; `-check-action`,
   `-check-diverge`, bounds, witnesses in trace format; `%check-action`, `%replay`. Test layers
   3–8 for actions. *Implemented:* `runtime.Check` — a DFS over the action executor on
   stage 1's snapshots, one token advancing one node the atomic step (a body one step; a body
   that paused mid-statement stayed refused as `ErrSnapshotPausedBody` until stage 3), enumerating the
   moves of "The choice points / Action" through the scheduler seam as a `check` policy that
   takes exactly the move the search names, so a move is the `ChoiceTaken` `explore` records
   for the same step and a witness is a choice sequence; persistent sets with a sleep set over
   `lower.Footprints` — reads including outgoing-succession guards and a parked accept's
   condition, writes, sends, accepts, joins and merges reached, a dynamic target dependent on
   everything — computed once per node beside `Bodies`, and switched off while a property is
   given, since a property reads what no footprint names; the visited set keyed by the canonical
   state of "Visited states", every live root object named by its materialization path; the
   bounds above; properties at every stable state and at completion, deadlocks and typed
   failures as violations with a witness; divergence of the named features (a name nothing
   holds refused — a `node.path` resolved through the lowered flows of the nodes it names,
   so a misspelt path is refused before the search, whether or not a schedule completes; a
   path under a call tied on its arguments' types is answered by the performances and refused
   when no state held it — a feature a schedule leaves unset spelt `<unset>`), or of the action's and
   performer's attributes; witnesses as the choice lines, a blank line and the trace — a
   property's ending in `property: <name>`, a deadlock's or failure's in `fails: <the error>`,
   after a blank line, so a failing move leaving no trace is still the move a replay must
   make and raise, and a property is evaluated again at the replayed state — read back by the one
   `ParseChoices`/`ReplayPolicy` the SMT stage shares. The framework's `check`
   engine answers `outcomes` and `holds` at authority *bounded* — exhaustive is `Bounded`,
   never `Proved` — with every violation and divergent value *witnessed* only after
   `runtime.Replay` re-ran it to the state it claims, a disagreement *not covered*; `explore`
   beside it is the referee over the conformance corpus. Surface: `-engine check` with
   `-action`, `-check-property`, `-check-diverge`, `-check-witness`, `-check-depth`,
   `-check-states`, `-check-timeout`; `%engine check`, `%check-property`, `%check-diverge`,
   `%check-witness`, `%check-bounds`, `%replay`. Test layers 3–8 for actions: the
   `.check.expected.json` oracles beside every conformance case that leaves an order open,
   reduced against unreduced final states over the dependence corpus, the state-count ratchet,
   the depth and time bounds, corpus-wide witness replay, the robustness failures as violations
   and an unresolved `via` port as its routing error. Known limitation: the search is
   single-threaded — one executor state per stack frame and one visited set — so `Jobs` buys
   nothing inside a check, though replay verification runs on the plan's workers. Until stage 3
   a state machine (its question is an `evaluate`), a state and an action due together and the
   eight paused-body cases were refused with a typed reason.
3. **State machines and time ties.** Snapshot/restore for the state executor; dispatch-order
   choice points; `do` interleaving; `-state` under `-engine check`. Test layers 3–8 for states.
   *Implemented:* one search over an **invocation** — `runtime.Invocation`, what a
   `runtime.Starter` starts on one context: the `-action`s and `-state`s named, run on one clock
   to the `-advance` horizon, and the machines of the objects they materialize — in place of the
   action-only search, one DFS moving every executor on the clock one atomic unit at a time: a
   token's node, a dispatch, a do step. The moves of "The choice points" for state machines are
   drawn through the same `check` policy: `ChoiceTransition` and the choice pseudostate's
   branches, `ChoiceRegionOrder` over the selected reactions and the do round,
   `choiceDispatchOrder` (new in `choice.go`, drawn in `processNextEvent`) among the events the
   library leaves unordered at one instant, and `ChoiceDueOrder` among the executors due, as the
   clock's `runDue` draws it — the one drawn holding the turn until it has no move at the
   instant. The canonical form spells every executor on the clock in invocation order — an
   action's tokens and performances, a machine's configuration, history, `joinArrived`, values,
   queue in dispatch order, deferred events, timers and do progress — then the bus and the objects by
   materialization path; the observable a divergence is asked of gains `finalState` (`<name>
   finalState` in a joint run), and a property is evaluated on the performing object. Reduction
   extends to the new moves over `lower.StateGraph`'s transition and behavior footprints: a
   dispatch reads the guards and triggers of the transitions the event can select out of the
   active configuration and writes their effects and the activity of the states left and
   entered, a do step its statements', and one executor's moves are pairwise dependent. The
   body paused mid-statement is explicit state — `bodyRun`'s cursor of statement, block, loop
   and flow-node frames, its nested performance and `bodyWait` — in place of the coroutine, so a
   snapshot of the same context captures it, the canonical form spells it and the eight
   paused-body cases and `clock_action_state_due_together` are checked like any other; a
   portable `HeldImage` alone still refuses it. A machine resting where nothing wakes it is a
   final state, not a deadlock; the clock runs to the horizon as an `Advance` ends there, a wait
   past it is left unreached and the verdict reads `exhaustive up to t=D`.
   A witness is the same choice sequence, its moves labelled by executor, replayed by
   `runtime.Replay` over the invocation; `explore` referees `check` over every state and clock
   case of the corpus. Surface: `-engine check` with `-state` and `-advance` beside `-action`,
   `-json`'s `outcomes[]` spelling each behavior's observables under its name; `%engine check`
   with `%state`, `%advance` and `RunFor`; an external engine's schedule is replayed over the
   same invocation. Test layers 3–8 for states: the `.check.expected.json` oracles beside every
   state and clock case that leaves an order open and one decided case each for
   composite completion and a junction, the dependence corpus of machines reduced against
   unreduced, the state-count ratchet, the re-arming timer with and without a horizon, corpus-wide
   witness replay, the robustness `state_*` failures as violations and a missing initial state
   as `initialize()`'s error, two checks at once with workers of their own under the race
   detector, the referee over every state and clock case.
4. **Dynamic reduction.** Concrete footprint instrumentation; DPOR backtrack points; the
   effectiveness ratchet moves and is re-adjudicated. Statement-level granularity is considered
   here, if a property has asked for it.
5. **Across objects, beyond the clock.** The machines of the objects an invocation materializes
   are on its clock and explored with it since stage 3; following a signal to an object whose
   machine no executor of the invocation runs is its own note.

Stages 1 and 2 are the minimum that answers the safety-case question for actions. Stage 3 is
where most systems models live (a state machine per component); with it the checker answers
over the behaviors of a model as they run together.

## What this does not change

- The executor's semantics. The default run is the same run; the checker explores the schedules
  the library admits and the executor could have taken. Where the executor is wrong against the
  library — the three known failures the oracle records — the checker is equally wrong, and
  fixing them is upstream of this work, not part of it.
- The compliance map's honesty. A row marked approximate because the runtime picks an order the
  specification does not stays approximate; the checker makes the openness *visible*, it does
  not make the pick faithful. The row gains a pointer to the divergence report.
- The SMT layer. Scheduling and value nondeterminism remain separate questions with separate
  tools here; composing them is [its own note](smt-model-checking.md).

Under the [analysis framework](analysis-framework.md) this checker is the `check` engine,
selected by `-engine check`; its verdicts are *bounded* within the state and depth budgets it
names and *witnessed* for a violation it replays, and `explore` beside it under `-engine all`
is its referee.

## Alternatives considered

- **A race detector only.** Record, during the single default run, the unordered pairs of
  moves whose footprints intersect, and warn. Linear cost, no snapshot machinery, and it finds
  most under-synchronized models. It is not this design's competitor but its first deliverable:
  the footprints of stage 2 make it a one-file addition, and it should ship as an opt-in
  warning before the checker does. What it cannot do is answer
  "does any schedule violate R" — it reports that a race exists, not what the race can cause —
  and that is the question the safety case asks.
- **Translate to an existing model checker** (Promela/SPIN, TLA+, UPPAAL for time). Attractive for
  the algorithms, but the translation would have to re-implement the executor's semantics — every
  frame rule, pin binding, delivery queue and classifier-behavior binding — in another language
  and keep the two in step, which is the drift this project's architecture forbids for its own
  IR. Exploring the executor itself keeps one semantics.
- **Exploring `Step()` as the unit.** Simplest to implement, since `Step()` exists; wrong, because
  it interleaves at a boundary the library does not define and would report divergences that are
  artifacts of the stepper. Rejected in favor of the performance as the unit.
- **Symbolic execution.** Would answer data and scheduling nondeterminism together. The value
  domain includes quantities with units, collections, strings and object graphs; a symbolic
  state over those is a much larger project than either the SMT layer or this checker, and
  neither is a prerequisite for it. The [SMT bounded model checking](smt-model-checking.md) note
  takes the narrower route: a bounded transition relation over the solver's already-translatable
  subset, rather than a symbolic executor.
