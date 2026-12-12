package lower

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// Transition footprints are the static projection of what firing one transition
// may touch, beside the action footprints: the reaction reads its guard, its
// trigger's condition and the activity of its source; writes its effects' targets
// and the activity of every state it may exit or enter, with those states' exit,
// entry and do behaviors; sends; and queues the completion an entered state raises.
// A route through a choice or junction is followed along every branch, so the
// footprint covers whichever branch fires.

// TransitionFootprints is transition out of a state → what firing it may touch,
// its route through pseudostates followed along every branch. It is computed
// from the lowered graph on first use and shared by every caller.
func (g *StateGraph) TransitionFootprints() map[*Transition]Footprint {
	g.lowerFootprints()
	return g.transitionFootprints
}

// BehaviorFootprints is entry, do or exit behavior (its Node) → what running it
// touches, computed on first use as TransitionFootprints is.
func (g *StateGraph) BehaviorFootprints() map[ast.Node]Footprint {
	g.lowerFootprints()
	return g.behaviorFootprints
}

// BehaviorFootprint is what running the behavior touches: its table entry for
// an entry, do or exit behavior, computed on first use for a transition's or
// an entry transition's effect, which the table does not key.
func (g *StateGraph) BehaviorFootprint(behavior StateBehavior) Footprint {
	g.lowerFootprints()
	g.effectFootprintsMu.Lock()
	defer g.effectFootprintsMu.Unlock()
	if fp, ok := g.behaviorFootprints[behavior.Node]; ok {
		return fp
	}
	fp := behaviorFootprint(g, behavior)
	g.behaviorFootprints[behavior.Node] = fp
	return fp
}

// lowerFootprints computes both footprint tables once; the behaviors' first,
// since a transition's footprint folds in the behaviors of the states it crosses.
func (g *StateGraph) lowerFootprints() {
	g.footprintsOnce.Do(func() {
		g.behaviorFootprints = make(map[ast.Node]Footprint)
		for id := range g.states {
			behaviors := g.states[id].behaviors
			if behaviors == nil {
				continue
			}
			for _, group := range [][]StateBehavior{behaviors.Entry, behaviors.Do, behaviors.Exit} {
				for _, behavior := range group {
					g.behaviorFootprints[behavior.Node] = behaviorFootprint(g, behavior)
				}
			}
		}
		for i := range g.terminates {
			if behavior := g.terminates[i].behavior; behavior != nil {
				g.behaviorFootprints[behavior.Node] = behaviorFootprint(g, *behavior)
			}
		}
		g.transitionFootprints = make(map[*Transition]Footprint)
		g.branchFootprints = make(map[*Transition]Footprint)
		for _, trans := range g.TransitionList() {
			if _, isState := trans.Source.(*ast.StateNode); isState {
				g.transitionFootprints[trans] = transitionFootprint(g, trans)
			} else {
				g.branchFootprints[trans] = branchFootprint(g, trans)
			}
		}
	})
}

// behaviorFootprint is what running the behavior's statements touches, and the
// activity of the state it belongs to, which stopping it writes.
func behaviorFootprint(graph *StateGraph, behavior StateBehavior) Footprint {
	b := &footprintBuilder{resolver: graph.resolver, sem: graph.Semantics()}
	b.statements(behavior.Body)
	if behavior.Owner != nil {
		b.read(graph.activity(behavior.Owner))
	}
	return b.footprint
}

// Semantics is the semantic model over the graph's resolver, built once and
// shared by every footprint of the graph; nil without a resolver.
func (g *StateGraph) Semantics() *semantics.Model {
	if g.sem == nil && g.resolver != nil {
		g.sem = semantics.NewModel(g.resolver)
	}
	return g.sem
}

// activity is the place standing for whether the state is active.
func (g *StateGraph) activity(state *ast.StateNode) Place {
	return Place{Name: state.Name, State: state}
}

// transitionFootprint projects the footprint of a transition out of a state.
func transitionFootprint(graph *StateGraph, trans *Transition) Footprint {
	return transitionBuilder(graph, trans, false).footprint
}

// BranchFootprints is segment out of a pseudostate → what taking that branch of
// a junction or choice may touch, computed on first use as TransitionFootprints
// is; a pseudostate's branches are segments of the transitions into it, so they
// are not among TransitionFootprints.
func (g *StateGraph) BranchFootprints() map[*Transition]Footprint {
	g.lowerFootprints()
	return g.branchFootprints
}

// branchFootprint projects a segment out of a pseudostate — a branch of a
// junction or choice — taken by whichever transition routed there: what its
// guard, probability and effects touch and the state it enters; a further
// pseudostate is not followed and leaves the footprint dynamic.
func branchFootprint(graph *StateGraph, seg *Transition) Footprint {
	b := &stateFootprintBuilder{footprintBuilder: &footprintBuilder{resolver: graph.resolver, sem: graph.Semantics()}, graph: graph, crossed: make(map[*ast.PseudostateNode]bool)}
	b.reads(seg.BodyScope, seg.Guard)
	if seg.Probability != nil {
		b.reads(seg.BodyScope, seg.Probability.Expr)
	}
	for _, effect := range seg.Effect {
		b.statements(effect.Body)
	}
	switch target := seg.Target.(type) {
	case *ast.StateNode:
		b.enters(target)
		b.entersBelow(target)
	case *ast.Usage:
		if completion, named := b.performs(target); named {
			b.enters(completion)
			b.entersBelow(completion)
		} else {
			b.footprint.Dynamic = true
		}
	default:
		b.footprint.Dynamic = true
	}
	return b.footprint
}

// branchKey is a branch out of a pseudostate taken by a transition out of a
// state, with the boundary up to which its exits are shared by every branch.
type branchKey struct {
	source *ast.StateNode
	seg    *Transition
	upTo   *ast.StateNode
	shared bool
}

// BranchFootprintsFrom is what taking each of segs, the branches out of one
// pseudostate, does for a transition that left origin: the states left and
// entered, their exit, entry and do behaviors, and the branch's guard,
// probability and effects, followed through further pseudostates as the
// transition's own footprint is. The exits every branch shares — origin up to
// the nearest of the branches' boundaries — are left out, since they happen
// whichever branch is drawn; a branch into a further pseudostate leaves its
// boundary unknown, so then nothing is left out.
func (g *StateGraph) BranchFootprintsFrom(origin *ast.StateNode, segs []*Transition) []Footprint {
	g.lowerFootprints()
	upTo, shared := g.sharedExitBoundary(origin, segs)
	fps := make([]Footprint, len(segs))
	for i, seg := range segs {
		fps[i] = g.branchFootprintFrom(origin, seg, upTo, shared)
	}
	return fps
}

// sharedExitBoundary is the state up to which every branch out of origin exits
// the same states: the nearest to origin of the branches' move boundaries, nil
// for the top; shared is false when a branch's target is no state.
func (g *StateGraph) sharedExitBoundary(origin *ast.StateNode, segs []*Transition) (upTo *ast.StateNode, shared bool) {
	boundaries := make(map[*ast.StateNode]bool, len(segs))
	for _, seg := range segs {
		target, ok := seg.Target.(*ast.StateNode)
		if !ok {
			return nil, false
		}
		boundary := g.commonAncestor(origin, target)
		if g.encloses(origin, target) {
			boundary = g.parentState(origin)
		}
		boundaries[boundary] = true
	}
	for state := origin; state != nil; state = g.parentState(state) {
		if boundaries[state] {
			return state, true
		}
	}
	return nil, boundaries[nil]
}

// branchFootprintFrom is one branch's footprint for a transition out of source,
// without the exits from source up to upTo when shared; computed on first use.
func (g *StateGraph) branchFootprintFrom(source *ast.StateNode, seg *Transition, upTo *ast.StateNode, shared bool) Footprint {
	g.branchFromMu.Lock()
	defer g.branchFromMu.Unlock()
	key := branchKey{source: source, seg: seg, upTo: upTo, shared: shared}
	if fp, ok := g.branchFrom[key]; ok {
		return fp
	}
	b := &stateFootprintBuilder{footprintBuilder: &footprintBuilder{resolver: g.resolver, sem: g.Semantics()}, graph: g, crossed: make(map[*ast.PseudostateNode]bool)}
	if shared {
		b.exitedBefore = make(map[*ast.StateNode]bool)
		for state := source; state != nil && state != upTo; state = g.parentState(state) {
			b.exitedBefore[state] = true
		}
	}
	b.segment(source, seg)
	if g.branchFrom == nil {
		g.branchFrom = make(map[branchKey]Footprint)
	}
	g.branchFrom[key] = b.footprint
	return b.footprint
}

// JoinSegmentFootprints is what firing each of segs, transitions pending into
// one join, does on its own once the join fires: its source's activity, trigger
// and guard read, its effects run, and the states from its source up to the
// join's owner exited. The owner's exit and the join's way out follow whichever
// segment fires first, so they are left out of every segment's footprint, as the
// exits a junction's branches share are; a join without a plan leaves each
// footprint dynamic.
func (g *StateGraph) JoinSegmentFootprints(join *ast.PseudostateNode, segs []*Transition) []Footprint {
	g.lowerFootprints()
	plan := g.joinPlan(join)
	fps := make([]Footprint, len(segs))
	for i, seg := range segs {
		b := &stateFootprintBuilder{footprintBuilder: &footprintBuilder{resolver: g.resolver, sem: g.Semantics()}, graph: g, crossed: make(map[*ast.PseudostateNode]bool)}
		source, fromState := seg.Source.(*ast.StateNode)
		if plan == nil || !fromState {
			b.footprint.Dynamic = true
			fps[i] = b.footprint
			continue
		}
		b.read(g.activity(source))
		b.trigger(seg)
		b.reads(seg.BodyScope, seg.Guard)
		for _, effect := range seg.Effect {
			b.statements(effect.Body)
		}
		for state := source; state != nil && state != plan.Owner; state = g.parentState(state) {
			b.exits(state)
		}
		fps[i] = b.footprint
	}
	return fps
}

// transitionBuilder projects a transition out of a state, without the do
// behaviors of the states it enters when withoutDo is set.
func transitionBuilder(graph *StateGraph, trans *Transition, withoutDo bool) *stateFootprintBuilder {
	b := &stateFootprintBuilder{footprintBuilder: &footprintBuilder{resolver: graph.resolver, sem: graph.Semantics()}, graph: graph, crossed: make(map[*ast.PseudostateNode]bool), withoutDo: withoutDo}
	source := trans.Source.(*ast.StateNode)
	b.read(graph.activity(source))
	b.trigger(trans)
	b.segment(source, trans)
	return b
}

// TransitionStep is what firing a transition may do short of the do behaviors it
// starts: its Footprint, and every state it may enter, whose do behaviors start.
type TransitionStep struct {
	Footprint Footprint
	Enters    []*ast.StateNode
}

// TransitionSteps is transition out of a state → its TransitionStep, computed on
// first use as TransitionFootprints is.
func (g *StateGraph) TransitionSteps() map[*Transition]TransitionStep {
	g.lowerFootprints()
	g.stepsOnce.Do(func() {
		g.transitionSteps = make(map[*Transition]TransitionStep)
		for trans := range g.transitionFootprints {
			b := transitionBuilder(g, trans, true)
			g.transitionSteps[trans] = TransitionStep{Footprint: b.footprint, Enters: b.entered}
		}
	})
	return g.transitionSteps
}

type stateFootprintBuilder struct {
	*footprintBuilder
	graph *StateGraph
	// crossed are the pseudostates followed, so a cycle through one ends.
	crossed map[*ast.PseudostateNode]bool
	// withoutDo leaves out the do behaviors of the states entered, listed in entered.
	withoutDo bool
	entered   []*ast.StateNode
	// exitedBefore are states whose exits are not the move's own: left whichever
	// branch of a pseudostate is drawn, so left out of each branch's footprint.
	exitedBefore map[*ast.StateNode]bool
}

// trigger adds what the trigger reads: a change condition or a time duration. An
// accept or call trigger takes its event from the machine's own queue, where the
// send that queued it already touched the bus, so it is not an Accept here.
func (b *stateFootprintBuilder) trigger(trans *Transition) {
	switch t := trans.Trigger.(type) {
	case nil, *ast.AcceptEvent, *ast.CallEvent:
	case *ast.ChangeEvent:
		b.reads(trans.Scope, t.Condition)
	case *ast.TimeEvent:
		b.reads(trans.Scope, t.Duration)
	default:
		b.footprint.Dynamic = true
	}
}

// segment adds one segment of a compound transition, leaving source: its guard
// and effects, then where it ends — a state, or on through a pseudostate.
func (b *stateFootprintBuilder) segment(source *ast.StateNode, seg *Transition) {
	b.reads(seg.BodyScope, seg.Guard)
	if seg.Probability != nil {
		b.reads(seg.BodyScope, seg.Probability.Expr)
	}
	for _, effect := range seg.Effect {
		b.statements(effect.Body)
	}
	switch target := seg.Target.(type) {
	case *ast.StateNode:
		b.move(source, target)
	case *ast.PseudostateNode:
		b.pseudostate(source, seg, target)
	case *ast.Usage:
		b.terminate(source, target)
	default:
		b.footprint.Dynamic = true
	}
}

// terminate adds a named node's body, its termination and the move to its body's
// completion vertex; a node ending the performance itself reaches beyond it.
func (b *stateFootprintBuilder) terminate(source *ast.StateNode, node *ast.Usage) {
	completion, named := b.performs(node)
	if !named {
		b.footprint.Dynamic = true
		return
	}
	b.move(source, completion)
}

// performs adds the body and termination of a terminate node naming the occurrence
// it ends and returns the completion vertex it moves to; false for an unnamed one.
func (b *stateFootprintBuilder) performs(node *ast.Usage) (*ast.StateNode, bool) {
	behavior, named := b.graph.terminateBehavior(node)
	if !named {
		return nil, false
	}
	b.merge(b.graph.behaviorFootprints[behavior.Node])
	return b.graph.terminateCompletion(node), true
}

// pseudostate adds what a route through the pseudostate may do: every branch of
// a choice or junction, every target of a fork with the regions it leaves to
// start by default and every region it restarts when reached from inside its
// owner, the target of a join with the regions it leaves, the whole composite a
// history re-enters.
func (b *stateFootprintBuilder) pseudostate(source *ast.StateNode, seg *Transition, ps *ast.PseudostateNode) {
	if b.crossed[ps] {
		return
	}
	b.crossed[ps] = true
	switch ps.Kind {
	case ast.PseudostateChoice, ast.PseudostateJunction:
		for _, branch := range b.graph.transitionsFrom(ps) {
			b.segment(source, branch)
		}
	case ast.PseudostateFork:
		b.fork(source, ps)
	case ast.PseudostateJoin:
		b.join(source, seg, ps)
	case ast.PseudostateShallowHistory, ast.PseudostateDeepHistory:
		owner := b.graph.pseudoOwner(ps)
		if owner == nil {
			b.footprint.Dynamic = true
			return
		}
		b.move(source, owner)
		b.enters(owner)
	default:
		b.footprint.Dynamic = true
	}
}

// fork adds what firing the fork does: every branch's guard read and effect run,
// the move to each branch's target, the regions of the owner no branch starts
// entered by default, and every child of the owner exited when reached from inside it.
func (b *stateFootprintBuilder) fork(source *ast.StateNode, fork *ast.PseudostateNode) {
	for _, branch := range b.graph.transitionsFrom(fork) {
		b.reads(branch.BodyScope, branch.Guard)
		for _, effect := range branch.Effect {
			b.statements(effect.Body)
		}
		if target, ok := branch.Target.(*ast.StateNode); ok {
			b.move(source, target)
		} else {
			b.footprint.Dynamic = true
		}
	}
	plan := b.graph.forkPlan(fork)
	if plan == nil {
		return
	}
	for _, region := range b.graph.regionsAt(plan.Owner) {
		if plan.Branches[region] == nil {
			b.entersRegion(plan.Owner, region)
		}
	}
	if source != plan.Owner && b.graph.encloses(plan.Owner, source) {
		for _, child := range b.graph.children(plan.Owner) {
			b.exits(child)
		}
	}
}

// join adds what firing the join does: it synchronizes on every other incoming
// segment — its source's activity, trigger and guard read — then fires them all,
// each leaving its source and the states up to the owner, its effect run, and
// leaves the owner (every region of the machine when the machine's are joined)
// on the way out along the join's outgoing route.
func (b *stateFootprintBuilder) join(source *ast.StateNode, seg *Transition, join *ast.PseudostateNode) {
	plan := b.graph.joinPlan(join)
	if plan == nil {
		b.footprint.Dynamic = true
		return
	}
	for _, incoming := range b.graph.incomingTo(join) {
		incomingSource := incoming.Source.(*ast.StateNode)
		if incoming != seg {
			b.read(b.graph.activity(incomingSource))
			b.trigger(incoming)
			b.reads(incoming.BodyScope, incoming.Guard)
			for _, effect := range incoming.Effect {
				b.statements(effect.Body)
			}
		}
		for state := incomingSource; state != nil && state != plan.Owner; state = b.graph.parentState(state) {
			b.exits(state)
		}
	}
	from := plan.Owner
	if from == nil {
		from = source
		for _, region := range b.graph.topRegionDecls() {
			b.exitsRegion(nil, region)
		}
	} else {
		b.exits(from)
	}
	for _, branch := range b.graph.transitionsFrom(join) {
		b.segment(from, branch)
	}
}

// move adds the states a move from source to target may exit and enter: from the
// source up to below their common ancestor, and from there down to the target
// with whatever default entry reaches below it.
func (b *stateFootprintBuilder) move(source, target *ast.StateNode) {
	boundary := b.graph.commonAncestor(source, target)
	if b.graph.encloses(source, target) {
		boundary = b.graph.parentState(source)
	}
	for state := source; state != nil && state != boundary; state = b.graph.parentState(state) {
		b.exits(state)
	}
	for state := target; state != nil && state != boundary; state = b.graph.parentState(state) {
		b.enters(state)
	}
	b.entersBelow(target)
}

// exits writes the activity of the state and of every state below it, and adds
// their exit behaviors.
func (b *stateFootprintBuilder) exits(state *ast.StateNode) {
	if b.exitedBefore[state] {
		return
	}
	b.write(b.graph.activity(state))
	if behaviors := b.graph.behaviorsAt(state); behaviors != nil {
		for _, behavior := range behaviors.Exit {
			b.merge(b.graph.behaviorFootprints[behavior.Node])
		}
	}
	for _, child := range b.graph.children(state) {
		b.exits(child)
	}
}

// enters writes the activity of the state, adds its entry behaviors and the do
// behaviors it starts (a do step may run within the entering move), and the
// completion entering it may queue: its own completion transitions' guards read on
// entry, or the region it completes.
func (b *stateFootprintBuilder) enters(state *ast.StateNode) {
	b.write(b.graph.activity(state))
	if !slices.Contains(b.entered, state) {
		b.entered = append(b.entered, state)
	}
	if behaviors := b.graph.behaviorsAt(state); behaviors != nil {
		started := behaviors.Do
		if b.withoutDo {
			started = nil
		}
		for _, behavior := range slices.Concat(behaviors.Entry, started) {
			b.merge(b.graph.behaviorFootprints[behavior.Node])
		}
	}
	if b.graph.Completes(state) {
		b.footprint.Completion = true
	}
	for _, trans := range b.graph.transitionsFrom(state) {
		if trans.Trigger == nil {
			b.footprint.Completion = true
			b.reads(trans.BodyScope, trans.Guard)
		}
	}
}

// entersBelow adds every state below the target that entering it may enter: a
// composite's default entry reaches its initial states, a history any of them.
func (b *stateFootprintBuilder) entersBelow(state *ast.StateNode) {
	for _, child := range b.graph.children(state) {
		b.enters(child)
		b.entersBelow(child)
	}
}

// exitsRegion adds every state a region of owner may be left in: the graph-only
// state standing for the region, or the states it declares, and all below them.
func (b *stateFootprintBuilder) exitsRegion(owner *ast.StateNode, region *ast.StateRegion) {
	if wrapper := b.graph.regionState(region); wrapper != nil {
		b.exits(wrapper)
		return
	}
	for _, child := range b.graph.children(owner) {
		if b.graph.regionOf(child) == region {
			b.exits(child)
		}
	}
}

// entersRegion adds every state a region of owner may start in by default: the
// graph-only state standing for the region, or the states it declares, and all
// below them.
func (b *stateFootprintBuilder) entersRegion(owner *ast.StateNode, region *ast.StateRegion) {
	if wrapper := b.graph.regionState(region); wrapper != nil {
		b.enters(wrapper)
		b.entersBelow(wrapper)
		return
	}
	for _, child := range b.graph.children(owner) {
		if b.graph.regionOf(child) == region {
			b.enters(child)
			b.entersBelow(child)
		}
	}
}

// children lists the states whose parent is state, in graph order.
func (g *StateGraph) children(state *ast.StateNode) []*ast.StateNode {
	var children []*ast.StateNode
	for _, candidate := range g.stateDecls() {
		if g.parentState(candidate) == state {
			children = append(children, candidate)
		}
	}
	// A hidden child owns one of the state's regions: the region table orders them.
	for _, region := range g.regionsAt(state) {
		if owner := g.regionState(region); g.hiddenState(owner) && g.parentState(owner) == state {
			children = append(children, owner)
		}
	}
	return children
}

// incomingTo lists the transitions out of a state into ps, in state order.
func (g *StateGraph) incomingTo(ps *ast.PseudostateNode) []*Transition {
	var incoming []*Transition
	for _, state := range g.stateDecls() {
		for _, trans := range g.transitionsFrom(state) {
			if trans.Target == ast.Node(ps) {
				incoming = append(incoming, trans)
			}
		}
	}
	return incoming
}

// commonAncestor is the innermost state enclosing both, nil when only the
// machine does.
func (g *StateGraph) commonAncestor(a, b *ast.StateNode) *ast.StateNode {
	above := make(map[*ast.StateNode]bool)
	for state := g.parentState(a); state != nil; state = g.parentState(state) {
		above[state] = true
	}
	for state := g.parentState(b); state != nil; state = g.parentState(state) {
		if above[state] {
			return state
		}
	}
	return nil
}

// encloses reports whether target is source or lies below it.
func (g *StateGraph) encloses(source, target *ast.StateNode) bool {
	for state := target; state != nil; state = g.parentState(state) {
		if state == source {
			return true
		}
	}
	return false
}
