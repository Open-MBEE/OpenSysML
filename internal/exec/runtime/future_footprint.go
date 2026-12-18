package runtime

import (
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// futureKey identifies what a token may still do at this instant: its node, by id, in its flow.
type futureKey struct {
	graph *lower.ActionGraph
	node  program.NodeID
}

// futureFootprints memoizes until the clock moves what executors may still touch at this instant:
// tokens by node, delays by ending it, machines by graph and, once gated, the sends and executors' futures.
type futureFootprints struct {
	ctx       *Context
	now       float64
	nodes     map[futureKey]lower.Footprint
	ends      map[ast.Node]bool
	machines  map[*lower.StateGraph]lower.Footprint
	executors map[clockWaiter]lower.Footprint
	gated     bool
	senders   []futureSend
	anySender bool
	// parts is the list machineParts filled last, kept to be filled again.
	parts []lower.Footprint
}

// futureSend is a send an executor run for from may make at this instant.
type futureSend struct {
	channel lower.Channel
	from    *Instance
}

// newFutureFootprints reads the clock of ctx, which bind replaces.
func newFutureFootprints(ctx *Context) *futureFootprints {
	return &futureFootprints{ctx: ctx, machines: make(map[*lower.StateGraph]lower.Footprint)}
}

// bind reads the clock of ctx from now on.
func (f *futureFootprints) bind(ctx *Context) {
	f.ctx, f.nodes, f.executors = ctx, nil, nil
}

// forget drops the executors' futures a gate kept: an executor may have moved
// or a message come or gone since they were read.
func (f *futureFootprints) forget() {
	f.executors = nil
}

// at drops what was memoized for an instant the clock has left.
func (f *futureFootprints) at() {
	if f.nodes != nil && f.now == f.ctx.clock.now {
		return
	}
	f.now = f.ctx.clock.now
	f.nodes = make(map[futureKey]lower.Footprint)
	f.ends = make(map[ast.Node]bool)
}

// endsInstant reports whether waiting on what awaits states provably outlasts this
// instant: a relative delay, written at delay as a literal, whose wait comes due
// after now. Anything else may not.
func (f *futureFootprints) endsInstant(awaits lower.Awaited, delay ast.Node, scope *symbols.Scope) bool {
	if awaits.Kind != lower.TriggerAfter || delay == nil {
		return false
	}
	if ends, ok := f.ends[delay]; ok {
		return ends
	}
	what, ends := awaits.Text, false
	if magnitude, ok := f.ctx.literalDelay(scope, delay); ok {
		due, err := f.ctx.dueInstant(false, Value{Kind: ValConst, Const: semantics.Value{Kind: semantics.ValReal, Real: magnitude}}, what)
		ends = err == nil && due > f.ctx.clock.now
	}
	f.ends[delay] = ends
	return ends
}

// gate gathers what every executor may send at this instant, from its future
// with every message-triggered transition open, so a machine's future leaves out
// a transition no message queued or sendable at this instant can fire.
func (f *futureFootprints) gate() {
	f.at()
	f.forget()
	f.gated, f.senders, f.anySender = false, f.senders[:0], len(f.ctx.pendingBehaviors) > 0
	for _, w := range f.ctx.clock.waiters {
		if f.anySender {
			break
		}
		if w.finished() {
			continue
		}
		future := f.executorFuture(w)
		f.anySender = future.Dynamic
		for _, c := range future.Sends {
			f.senders = append(f.senders, futureSend{channel: c, from: executorSelf(w)})
		}
	}
	f.gated, f.executors = true, make(map[clockWaiter]lower.Footprint)
}

// cannotFire reports whether no message the transition's accept takes is queued
// or may be sent at this instant, once gated: its trigger cannot occur before the clock moves.
func (f *futureFootprints) cannotFire(e *StateExecutor, trans *lower.Transition) bool {
	accept, ok := trans.Trigger.(*ast.AcceptEvent)
	if !f.gated || f.anySender || !ok {
		return false
	}
	want := ast.AsQualifiedName(accept.SignalType)
	if want == nil {
		return false
	}
	for _, m := range f.ctx.messages {
		if f.ctx.messageMatches(m, want, trans.Scope) {
			return false
		}
	}
	consumer, _ := triggerChannel(trans)
	for _, send := range f.senders {
		if f.ctx.sendMeets(send.channel, send.from, consumer, e.self) {
			return false
		}
	}
	return true
}

// executorFuture is what the executor may still touch at this instant: its tokens' futures for an
// action, its machine's for a state machine, everything otherwise; the shared footprint is read-only.
func (f *futureFootprints) executorFuture(w clockWaiter) lower.Footprint {
	f.at()
	if fp, ok := f.executors[w]; ok {
		return fp
	}
	var future lower.Footprint
	switch exec := w.(type) {
	case *ActionExecutor:
		future = f.actionFuture(exec)
	case *StateExecutor:
		future = f.machineFuture(exec)
	default:
		future = lower.Footprint{Dynamic: true}
	}
	if f.executors != nil {
		f.executors[w] = future
	}
	return future
}

func (f *futureFootprints) actionFuture(exec *ActionExecutor) lower.Footprint {
	var future lower.Footprint
	for _, t := range exec.tokens {
		addFootprint(&future, f.tokenFuture(exec, t))
	}
	return future
}

// tokenFuture is what the token may still touch at this instant: the nodes it can
// reach from its own over successions before a wait ending the instant, the one
// it stands at included, and those reachable from the nodes its frames stand at.
func (f *futureFootprints) tokenFuture(exec *ActionExecutor, t Token) lower.Footprint {
	f.at()
	if exec.dynamics != nil {
		return dynamicsFootprint()
	}
	graph := tokenGraphOf(exec, t)
	var future lower.Footprint
	if t.Wait != nil && t.Wait.Timed {
		if t.Wait.Due > f.ctx.clock.now {
			return standing(exec, t)
		}
		future, _ = graph.FootprintOf(t.Location.ID)
		for _, edge := range graph.EdgesOf(t.Location.ID) {
			future = unionFootprints(future, f.reach(graph, edge.TargetID))
		}
	} else {
		future = f.reach(graph, t.Location.ID)
	}
	for frame := t.frame; frame != nil && frame.decl() != nil; frame = frame.parent {
		flow := frame.flow
		if flow == nil && frame.parent != nil {
			flow = frame.parent.graph
		}
		if flow == nil {
			flow = exec.graph
		}
		future = unionFootprints(future, f.reach(flow, refOf(flow, frame.decl()).ID))
	}
	return future
}

func tokenGraphOf(exec *ActionExecutor, t Token) *lower.ActionGraph {
	if t.frame != nil && t.frame.graph != nil {
		return t.frame.graph
	}
	return exec.graph
}

// reach is the union of the footprints of every node reachable from node in
// graph over its successions, the flows those nodes own included, going on past
// no accept whose delay ends the instant; memoized for the instant.
func (f *futureFootprints) reach(graph *lower.ActionGraph, node program.NodeID) lower.Footprint {
	key := futureKey{graph: graph, node: node}
	if fp, ok := f.nodes[key]; ok {
		return fp
	}
	var future lower.Footprint
	seen := make(map[program.NodeID]bool)
	work := []program.NodeID{node}
	for len(work) > 0 {
		n := work[len(work)-1]
		work = work[:len(work)-1]
		if seen[n] {
			continue
		}
		seen[n] = true
		if fp, ok := graph.FootprintOf(n); ok {
			addFootprint(&future, fp)
		}
		if sub := graph.SubflowOf(n); sub != nil {
			if sub.Graph == nil {
				future.Dynamic = true
			} else {
				for _, start := range sub.Graph.StartIDs() {
					addFootprint(&future, f.reach(sub.Graph, start))
				}
			}
		}
		if f.waitEndsInstant(graph, n) {
			continue
		}
		for _, edge := range graph.EdgesOf(n) {
			work = append(work, edge.TargetID)
		}
	}
	f.nodes[key] = future
	return future
}

// waitEndsInstant reports whether a token reaching n waits there past this instant.
func (f *futureFootprints) waitEndsInstant(graph *lower.ActionGraph, n program.NodeID) bool {
	accept, ok := graph.AcceptOf(n)
	if !ok {
		return false
	}
	scope := accept.Scope
	if scope == nil {
		scope = graph.Scope
	}
	return f.endsInstant(accept.Awaits, treeOf(graph.Exprs, accept.TriggerExprID), scope)
}

// machineFuture is what the machine may still touch at this instant: the
// transitions out of its configuration it may fire, on through the states they
// enter, and its do behaviors from where they stand. A machine not yet started,
// holding an entry or running a call may do anything its graph does.
func (f *futureFootprints) machineFuture(e *StateExecutor) lower.Footprint {
	f.at()
	if e.activeConfig == nil || len(e.held) > 0 || e.pendingCall != nil {
		return withDrop(e, f.wholeMachine(e))
	}
	kept := f.parts
	f.parts = nil
	parts, stepped := f.machineParts(e, kept[:0])
	var future lower.Footprint
	if stepped {
		future = sumFootprints(parts)
	}
	clear(parts)
	f.parts = parts
	if !stepped {
		return withDrop(e, f.wholeMachine(e))
	}
	return withDrop(e, future)
}

// machineParts lists into parts, in order, the footprints a started machine's future
// is the union of; false where a transition out of its configuration has no step.
func (f *futureFootprints) machineParts(e *StateExecutor, parts []lower.Footprint) ([]lower.Footprint, bool) {
	timerDue := f.timerDue(e)
	active, work := activeChains(e)
	for _, act := range e.doActions {
		parts = append(parts, f.doFuture(e, act))
	}
	steps := e.graph.TransitionSteps()
	seen := make(map[program.StateID]bool)
	for len(work) > 0 {
		state := work[len(work)-1]
		work = work[:len(work)-1]
		if seen[state] {
			continue
		}
		seen[state] = true
		for _, trans := range e.transitionsFrom(program.StateVertex(state)) {
			if !(active[state] && timerDue) && f.endsInstant(trans.Awaits, treeOf(e.graph.Exprs, trans.TriggerExprID), trans.Scope) || f.cannotFire(e, trans) {
				continue
			}
			step, ok := steps[trans]
			if !ok {
				return parts, false
			}
			parts = append(parts, step.Footprint)
			if channel, takes := triggerChannel(trans); takes {
				parts = append(parts, lower.Footprint{Accepts: []lower.Channel{channel}})
			}
			for _, entered := range e.graph.StepEnters(step) {
				parts = append(parts, f.startedDo(e, entered))
				work = append(work, entered)
			}
		}
	}
	return parts, true
}

// timerDue reports whether one of the machine's armed transition timers has come due.
func (f *futureFootprints) timerDue(e *StateExecutor) bool {
	due := false
	for _, wait := range e.armedWaits() {
		if _, timer := wait.what.(transitionWait); timer && wait.Due <= f.ctx.clock.now {
			due = true
		}
	}
	return due
}

// activeChains is every state on the parent chain of an active leaf, as a set and in the order met.
func activeChains(e *StateExecutor) (map[program.StateID]bool, []program.StateID) {
	active := make(map[program.StateID]bool)
	var work []program.StateID
	for _, leaf := range e.activeStates() {
		for _, state := range e.getParentChain(leaf) {
			if !active[state] {
				active[state] = true
				work = append(work, state)
			}
		}
	}
	return active, work
}

// doFuture is what a do behavior under way or pending may still do at this
// instant: a flow it runs from where its tokens stand, else the whole of it.
func (f *futureFootprints) doFuture(e *StateExecutor, act *doAction) lower.Footprint {
	var future lower.Footprint
	if run := act.run; run != nil {
		behavior := run.host.behavior
		if graph, flow := statedFlow(behavior), run.host.flow; graph != nil && flow != nil && flow.graph == graph && run.body.paused.wait.held == nil {
			future = f.actionFuture(flow)
		} else {
			future = e.graph.BehaviorFootprints()[behavior.Node]
		}
	}
	for _, behavior := range act.pending {
		future = unionFootprints(future, f.behaviorFuture(e, behavior))
	}
	return future
}

// startedDo is what the do behaviors entering state starts may do at this instant.
func (f *futureFootprints) startedDo(e *StateExecutor, state program.StateID) lower.Footprint {
	var future lower.Footprint
	if behaviors := e.graph.BehaviorsOf(state); behaviors != nil {
		for _, behavior := range behaviors.Do {
			addFootprint(&future, f.behaviorFuture(e, behavior))
		}
	}
	return future
}

// behaviorFuture is what starting the behavior may do at this instant: a stated
// flow up to the waits ending it, else the whole behavior.
func (f *futureFootprints) behaviorFuture(e *StateExecutor, behavior lower.StateBehavior) lower.Footprint {
	graph := statedFlow(behavior)
	if graph == nil {
		return e.graph.BehaviorFootprints()[behavior.Node]
	}
	var future lower.Footprint
	if behavior.Owner != nil {
		future.Reads = []lower.Place{{Name: behavior.Owner.Name, State: behavior.Owner}}
	}
	for _, start := range graph.StartIDs() {
		addFootprint(&future, f.reach(graph, start))
	}
	return future
}

// statedFlow is the flow a behavior whose body is one block stating a flow runs.
func statedFlow(behavior lower.StateBehavior) *lower.ActionGraph {
	if len(behavior.Body) != 1 {
		return nil
	}
	if block, ok := behavior.Body[0].(lower.Block); ok {
		return block.Graph
	}
	return nil
}

// wholeMachine is the footprint of every move the machine may make from any
// configuration: its transitions' and its behaviors', with the messages any
// trigger of it takes; memoized by graph.
func (f *futureFootprints) wholeMachine(e *StateExecutor) lower.Footprint {
	if fp, ok := f.machines[e.graph]; ok {
		return fp
	}
	var future lower.Footprint
	for trans, fp := range e.graph.TransitionFootprints() {
		addFootprint(&future, fp)
		if channel, takes := triggerChannel(trans); takes {
			future.Accepts = append(future.Accepts, channel)
		}
	}
	for _, fp := range e.graph.BehaviorFootprints() {
		addFootprint(&future, fp)
	}
	f.machines[e.graph] = future
	return future
}

// literalDelay is the magnitude, in clock units, of a delay written as a number
// with or without a time unit, read without evaluating it.
func (ctx *Context) literalDelay(scope *symbols.Scope, duration ast.Node) (float64, bool) {
	var unit ast.Node
	if ix, quantity := duration.(*ast.IndexExpr); quantity && ix.Bracket {
		duration, unit = ix.Operand, ix.Index
	}
	var num semantics.Value
	switch lit := duration.(type) {
	case *ast.LiteralInteger:
		val, ok := semantics.ParseInteger(lit.Value)
		if !ok {
			return 0, false
		}
		num = val
	case *ast.LiteralReal:
		val, err := semantics.ParseReal(lit.Value)
		if err != nil {
			return 0, false
		}
		num = semantics.Value{Kind: semantics.ValReal, Real: val}
	default:
		return 0, false
	}
	if unit == nil {
		return num.AsReal(), true
	}
	term, err := ctx.model.semantics.UnitTermOfExpr(scope, unit)
	if err != nil {
		return 0, false
	}
	product, err := ctx.model.semantics.UnitProductOfExpr(scope, unit)
	if err != nil {
		return 0, false
	}
	q := &Quantity{Num: num, Unit: Unit{Text: semantics.UnitExprText(unit), Product: product, Term: term}}
	magnitude, err := ctx.durationInClockUnits(q, "delay")
	return magnitude, err == nil
}
