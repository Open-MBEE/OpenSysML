# The action executor

How a token moves through a lowered `ActionGraph`. The behavior as a user sees it is
[guide chapter 6](../../guide/06-behavior.md).

### Token Flow Architecture

```
Token {
    ID:       int64            // Unique token identifier
    Location: NodeRef          // Current node, by id in its flow
    Via:      lower.ActionEdge // The succession that delivered it
    Wait:     *AcceptWait      // Set while the token is parked at an accept node
}
```

A token carries no values of its own: the features of an action are one space that every
token of its performance shares (`ActionExecutor.Data`).

**Execution states:**
- `StateReady` - Executor created, not started
- `StateRunning` - Execution in progress (tokens active)
- `StateCompleted` - Reached a terminal state
- `StateSuspended` - Execution paused (for debugging)
- `StateWaiting` - Every remaining token is parked at an accept
- `StateTerminated` - Ended by a terminate before reaching a terminal state

### Guard Evaluation

A guard is a lowered expression, evaluated in the scope its succession was declared in and
reading the features of the performance (`guardHolds`):

```go
ec = ec.evalIn(graph.DeclScope(edge.Decl)).reading(graph.Exprs)
result, err := guardResult(ec, edge.Guard, edge.GuardID) // no guard is true
if readsNoValue(err) {
    // A guard reading a feature with no value is not true: the edge is not taken
}
if result.isBool() && result.Const.Bool {
    // Guard is true, take this edge
}
```

Supported comparison operators:
- `<` (less than)
- `<=` (less than or equal)
- `>` (greater than)
- `>=` (greater than or equal)
- Integer and real comparisons with automatic coercion

**Implementation:** `internal/exec/runtime/action_executor.go`, lowered by
`internal/ir/lower`. The tests that pin each node kind are named in
[internals/testing.md](../testing.md).
