package runtime

import (
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// Static partial-order reduction: from each state the search explores a
// persistent set of the enabled moves, closed under "a unit whose future may
// not commute with a member is a member", less a sleep set of the moves an
// equivalent predecessor already explored (bounded-model-checking.md, "The algorithm").
// A unit is what a move advances: an action's token, or a state machine as a whole.

// unit is the unit the move advances: its owner's token, the owner itself for a
// state machine's move.
func (m enabledMove) unit() tokenKey {
	return tokenKey{owner: m.Owner, id: m.Token}
}

// footprintOf is the footprint of the move: what advancing the token over its
// node touches, what a dispatch may fire, or what a do step runs. A move the
// executor will refuse depends on everything.
func (c *checker) footprintOf(m enabledMove) lower.Footprint {
	if m.Fails != nil {
		return lower.Footprint{Dynamic: true}
	}
	switch exec := m.Owner.(type) {
	case *ActionExecutor:
		return standing(exec, exec.tokens[exec.tokenIndex(m.Token)])
	case *StateExecutor:
		if m.Kind == moveDoStep {
			return doStepFootprint(exec, m.State)
		}
		return dispatchFootprint(exec)
	}
	return lower.Footprint{Dynamic: true}
}

// standing is the footprint of the node the token stands at; a body paused
// mid-statement goes on with the rest of that node's, which the node's covers.
func standing(exec *ActionExecutor, t Token) lower.Footprint {
	if exec.dynamics != nil {
		return dynamicsFootprint()
	}
	fp, _ := tokenGraphOf(exec, t).FootprintOf(t.Location.ID)
	return fp
}

// machineStanding is what the machine's next unit may touch: a dispatch out of
// its configuration, or a step of a do behavior of it.
func machineStanding(e *StateExecutor) lower.Footprint {
	fp := dispatchFootprint(e)
	for _, act := range e.doActions {
		fp = unionFootprints(fp, doStepFootprint(e, act.state))
	}
	return fp
}

// dispatchFootprint is what dispatching the machine's next event may touch:
// firing any transition out of the states of its active configuration and those
// enclosing them, and taking a message off the bus where one of those states
// accepts, calls or defers one — a machine at rest reads nothing.
func dispatchFootprint(e *StateExecutor) lower.Footprint {
	if e.activeConfig == nil {
		return lower.Footprint{}
	}
	var fp lower.Footprint
	footprints := e.graph.TransitionFootprints()
	seen := make(map[program.StateID]bool)
	for _, leaf := range e.activeStates() {
		for _, state := range e.getParentChain(leaf) {
			if seen[state] {
				continue
			}
			seen[state] = true
			for _, trans := range e.transitionsFrom(program.StateVertex(state)) {
				fp = unionFootprints(fp, footprints[trans])
				if channel, takes := triggerChannel(trans); takes {
					fp.Accepts = append(fp.Accepts, channel)
				}
			}
		}
	}
	return withDrop(e, fp)
}

// withDrop adds to fp the drop a dispatch of a machine run for an object may make.
func withDrop(e *StateExecutor, fp lower.Footprint) lower.Footprint {
	if e.self != nil {
		fp.Accepts = append(slices.Clip(fp.Accepts), lower.Channel{Drops: true})
	}
	return fp
}

// triggerChannel is the bus channel a transition's trigger takes its occurrence
// from, for an accept or call trigger; none for a completion, time or change one.
func triggerChannel(trans *lower.Transition) (lower.Channel, bool) {
	switch t := trans.Trigger.(type) {
	case *ast.AcceptEvent:
		channel := lower.Channel{Port: trans.Via}
		if typed := ast.AsQualifiedName(t.SignalType); typed != nil {
			channel.Signal, channel.Type, channel.Scope = lower.FeaturePath(typed), typed, trans.Scope
		}
		return channel, true
	case *ast.CallEvent:
		return lower.Channel{Port: trans.Via}, true
	}
	return lower.Channel{}, false
}

// doStepFootprint is what one step of the state's do behavior runs: a move of a
// token of the flow it runs, else the rest of the behavior paused mid-way, covered
// by that behavior's, or the next one pending.
func doStepFootprint(e *StateExecutor, state program.StateID) lower.Footprint {
	for _, act := range e.doActions {
		if act.state != state {
			continue
		}
		if run := act.run; run != nil {
			if flow := runningFlow(run); flow != nil {
				fp := lower.Footprint{Reads: []lower.Place{{Name: run.host.behavior.Owner.Name, State: run.host.behavior.Owner}}}
				for _, t := range flow.tokens {
					fp = unionFootprints(fp, standing(flow, t))
				}
				return fp
			}
			return e.graph.BehaviorFootprints()[run.host.behavior.Node]
		}
		if len(act.pending) == 0 {
			return lower.Footprint{}
		}
		return e.graph.BehaviorFootprints()[act.pending[0].Node]
	}
	return lower.Footprint{}
}

func unionFootprints(f, g lower.Footprint) lower.Footprint {
	return lower.Footprint{
		Reads:      append(slices.Clone(f.Reads), g.Reads...),
		Writes:     append(slices.Clone(f.Writes), g.Writes...),
		Sends:      append(slices.Clone(f.Sends), g.Sends...),
		Accepts:    append(slices.Clone(f.Accepts), g.Accepts...),
		Control:    append(slices.Clone(f.Control), g.Control...),
		Completion: f.Completion || g.Completion,
		Dynamic:    f.Dynamic || g.Dynamic,
		Creates:    f.Creates || g.Creates,
		Routes:     f.Routes || g.Routes,
		Flows:      append(slices.Clone(f.Flows), g.Flows...),
	}
}

// addFootprint adds g to into, which the caller alone holds: a footprint built
// up from empty, so the union of many is copied once and not once for each.
func addFootprint(into *lower.Footprint, g lower.Footprint) {
	into.Reads = append(into.Reads, g.Reads...)
	into.Writes = append(into.Writes, g.Writes...)
	into.Sends = append(into.Sends, g.Sends...)
	into.Accepts = append(into.Accepts, g.Accepts...)
	into.Control = append(into.Control, g.Control...)
	into.Completion = into.Completion || g.Completion
	into.Dynamic = into.Dynamic || g.Dynamic
	into.Creates = into.Creates || g.Creates
	into.Routes = into.Routes || g.Routes
	into.Flows = append(into.Flows, g.Flows...)
}

// sumFootprints is the union of parts in their order, each slice of it made
// once at its full length rather than grown as the parts are added.
func sumFootprints(parts []lower.Footprint) lower.Footprint {
	var n lower.Footprint
	var reads, writes, sends, accepts, control, flows int
	for i := range parts {
		reads += len(parts[i].Reads)
		writes += len(parts[i].Writes)
		sends += len(parts[i].Sends)
		accepts += len(parts[i].Accepts)
		control += len(parts[i].Control)
		flows += len(parts[i].Flows)
	}
	n.Reads = sized[lower.Place](reads)
	n.Writes = sized[lower.Place](writes)
	n.Sends = sized[lower.Channel](sends)
	n.Accepts = sized[lower.Channel](accepts)
	n.Control = sized[ast.Node](control)
	n.Flows = sized[lower.Flow](flows)
	for i := range parts {
		addFootprint(&n, parts[i])
	}
	return n
}

// sized is an empty slice with room for n, nil when n is none.
func sized[T any](n int) []T {
	if n == 0 {
		return nil
	}
	return make([]T, 0, n)
}

// dependent reports whether the two moves may not commute: the moves of one
// unit never do, and otherwise their footprints decide.
func (c *checker) dependent(a, b searchMove) bool {
	return a.unit() == b.unit() || a.footprint.DependentBy(b.footprint, c.relation(a.Owner, b.Owner))
}

// relation is what is known of the two executors moves belong to.
func (c *checker) relation(a, b clockWaiter) lower.Relation {
	return c.ctx.relation(a, b)
}

// persistent selects the moves to explore from a state, less the moves asleep;
// every move when unreduced, under a property, which reads what no footprint names,
// or under an asserted constraint the search cannot order by the places it reads.
// The set is grown from an awake move, one no assertion observes where there is
// one: a unit whose future may not commute with a member's move joins with every
// move it has; one with none (parked, or waiting at a join) brings in the units
// whose future may let it go on, since a schedule outside the set could
// otherwise reach its dependent moves.
func (c *checker) persistent(all, sleep []searchMove) []searchMove {
	if !c.opts.Reduce || len(c.props) > 0 || len(c.asserted) > 0 && !c.watchable || c.ctx.assertsUnnamed(c.inv) {
		return slices.Clone(all)
	}
	awake := func(m searchMove) bool {
		return !slices.ContainsFunc(sleep, m.same)
	}
	first := slices.IndexFunc(all, awake)
	if first < 0 {
		return nil
	}
	quiet := func(m searchMove) bool { return awake(m) && !c.ordered(m.footprint) }
	if i := slices.IndexFunc(all, quiet); i >= 0 {
		first = i
	}
	closure := newPersistentClosure(c, all)
	closure.include(all[first].unit())
	for grew := true; grew; {
		grew = false
		for _, u := range closure.units {
			if closure.in[u] {
				continue
			}
			if closure.futureDependsOnSet(u) {
				closure.include(u)
				grew = true
			}
		}
	}
	// In canonical order, awake members only.
	out := make([]searchMove, 0, len(all))
	for _, m := range all {
		if closure.in[m.unit()] && awake(m) {
			out = append(out, m)
		}
	}
	return out
}

// persistentClosure is a persistent set under construction: the units in it,
// the moves of the state and the footprints of every unit of the state.
type persistentClosure struct {
	c        *checker
	all      []searchMove
	units    []tokenKey
	in       map[tokenKey]bool
	standing map[tokenKey]lower.Footprint
	future   map[tokenKey]lower.Footprint
}

func newPersistentClosure(c *checker, all []searchMove) *persistentClosure {
	p := &persistentClosure{
		c:        c,
		all:      all,
		in:       make(map[tokenKey]bool),
		standing: make(map[tokenKey]lower.Footprint),
		future:   make(map[tokenKey]lower.Footprint),
	}
	for _, exec := range c.inv.executors() {
		switch e := exec.(type) {
		case *ActionExecutor:
			for _, t := range e.tokens {
				u := tokenKey{owner: exec, id: t.ID}
				p.units = append(p.units, u)
				p.standing[u] = c.observed(standing(e, t))
				p.future[u] = c.observed(c.tokenFuture(e, t))
			}
		case *StateExecutor:
			u := tokenKey{owner: exec}
			p.units = append(p.units, u)
			p.standing[u] = machineStanding(e)
			p.future[u] = c.machineFuture(e)
		default:
			u := tokenKey{owner: exec}
			p.units = append(p.units, u)
			p.standing[u] = lower.Footprint{Dynamic: true}
			p.future[u] = lower.Footprint{Dynamic: true}
		}
	}
	for _, m := range all {
		if m.Fails != nil {
			p.standing[m.unit()] = lower.Footprint{Dynamic: true}
			p.future[m.unit()] = lower.Footprint{Dynamic: true}
		}
	}
	return p
}

// include adds a unit: its moves, and the units whose future may let it go on
// or meet any move it may make next, enabled or not.
func (p *persistentClosure) include(u tokenKey) {
	if p.in[u] {
		return
	}
	p.in[u] = true
	standing := p.standing[u]
	for _, other := range p.units {
		if !p.in[other] && p.future[other].DependentBy(standing, p.c.relation(other.owner, u.owner)) {
			p.include(other)
		}
	}
}

// futureDependsOnSet reports whether the unit's future may not commute with
// a move of the set.
func (p *persistentClosure) futureDependsOnSet(u tokenKey) bool {
	future := p.future[u]
	for _, m := range p.all {
		if p.in[m.unit()] && future.DependentBy(m.footprint, p.c.relation(u.owner, m.Owner)) {
			return true
		}
	}
	return false
}

// childSleep is the sleep set of the state the move reaches: the moves asleep
// or already explored in the parent that commute with it.
func (c *checker) childSleep(f *checkFrame, m searchMove) []searchMove {
	if !c.opts.Reduce {
		return nil
	}
	var sleep []searchMove
	for _, s := range f.sleep {
		if !c.dependent(s, m) {
			sleep = append(sleep, s)
		}
	}
	for _, s := range f.moves[:f.next-1] {
		if !c.dependent(s, m) {
			sleep = append(sleep, s)
		}
	}
	return sleep
}

// runningFlow is the flow a do run steps a token of at a time: that of a behavior
// whose body states one, under way with a token and not held at a wait; nil otherwise.
func runningFlow(run *doRun) *ActionExecutor {
	behavior := run.host.behavior
	graph, flow := statedFlow(behavior), run.host.flow
	if graph == nil || flow == nil || flow.graph != graph || run.body.paused.wait.held != nil || len(flow.tokens) == 0 || behavior.Owner == nil {
		return nil
	}
	return flow
}

// assertedOrder is the place every move that may change what an asserted constraint
// reads writes, so that the reduction keeps each order of two such moves.
var assertedOrder = lower.Place{Name: "\x00asserted"}

// watch settles how the search reduces under the constraints the started actions assert:
// by the places they read where those are known and nothing else asserts, else not at all.
func (c *checker) watch() {
	c.watched, c.watchable = nil, len(c.inv.States) == 0
	for _, exec := range c.inv.Actions {
		if !c.watchable {
			return
		}
		if c.ctx.nestedAsserts(exec.graph, make(map[*lower.ActionGraph]bool)) {
			c.watchable = false
			return
		}
		for _, a := range exec.AssertedConstraints() {
			conditions := c.ctx.conditionsOf(a.Symbol, c.ctx.chainMembers(a.Symbol, a.Scope))
			c.watchable = c.watchable && c.watchConditions(conditions)
		}
		c.watchable = c.watchable && c.watchBound(exec.self)
	}
}

// watchBindings adds the ends of the bindings the started flows hold between their own
// features, with what a bound end's value reads; an end it cannot name leaves every
// move ordered against every other.
func (c *checker) watchBindings() {
	seen := make(map[*lower.ActionGraph]bool)
	for _, exec := range c.inv.Actions {
		c.watchOwnBindings(exec.graph, seen)
	}
	for _, machine := range c.inv.States {
		for _, state := range machine.graph.EveryStateID() {
			behaviors := machine.graph.BehaviorsOf(state)
			if behaviors == nil {
				continue
			}
			for _, behavior := range slices.Concat(behaviors.Entry, behaviors.Do, behaviors.Exit) {
				c.watchOwnBindings(statedFlow(behavior), seen)
			}
		}
	}
}

// watchOwnBindings is watchBindings over one flow and the flows nested in it; a flow
// not yet lowered may bind what the search cannot name.
func (c *checker) watchOwnBindings(graph *lower.ActionGraph, seen map[*lower.ActionGraph]bool) {
	if graph == nil || seen[graph] {
		return
	}
	seen[graph] = true
	for _, binding := range graph.OwnBindings {
		if c.ctx.bindingLinksNothing(binding.Binding) {
			continue
		}
		for i, end := range binding.Ends {
			// The flow's own scope names what redefines the end, In what a same name hides.
			for _, in := range []*symbols.Scope{binding.In[i], graph.Scope} {
				sym, found := c.ctx.model.resolvedName(in, end, nil)
				if !found || sym == nil {
					c.unordered = true
					return
				}
				c.watchFeature(sym)
			}
		}
	}
	for _, id := range graph.NodeIDs() {
		sub := graph.SubflowOf(id)
		if sub == nil {
			continue
		}
		if sub.Graph == nil {
			c.unordered = true
			return
		}
		c.watchOwnBindings(sub.Graph, seen)
	}
}

// watchFeature watches the feature and, where its value is bound to an expression,
// every feature that expression reads.
func (c *checker) watchFeature(sym *symbols.Symbol) {
	if c.watchedFeatures[sym] {
		return
	}
	if c.watchedFeatures == nil {
		c.watchedFeatures = make(map[*symbols.Symbol]bool)
	}
	c.watchedFeatures[sym] = true
	c.watched = append(c.watched, lower.Place{Sym: sym, Name: sym.Name})
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok || usage.Value == nil || usage.ValueIsInitial {
		return
	}
	fp := c.ctx.model.expressionFootprint(sym.OwnerScope, usage.Value)
	if fp.Dynamic || fp.Creates || fp.Routes || len(fp.Sends) > 0 || len(fp.Accepts) > 0 {
		c.unordered = true
		return
	}
	for _, read := range fp.Reads {
		if read.Sym == nil {
			c.unordered = true
			return
		}
		c.watchFeature(read.Sym)
	}
}

// watchBound adds the other end of each binding connector of the performing object
// ending at a watched feature, which a write to changes what the constraint reads; it
// reports whether every such end is a feature of the object itself.
func (c *checker) watchBound(self *Instance) bool {
	if self == nil {
		return true
	}
	for i := 0; i < len(c.watched); i++ {
		at := c.watched[i]
		if at.Sym == nil {
			continue
		}
		for _, binding := range c.ctx.bindingsOf(self, at.Sym.Name) {
			for _, end := range binding.Ends {
				path := end.HolderPath()
				if path == "" || strings.Contains(path, ".") {
					return false
				}
				sym, found := c.ctx.model.semantics.LookupMember(self.Type, path)
				if !found || sym == nil {
					return false
				}
				other := lower.Place{Sym: sym, Name: sym.Name}
				if !slices.ContainsFunc(c.watched, other.Conflicts) {
					c.watched = append(c.watched, other)
				}
			}
		}
	}
	return true
}

// watchConditions adds what the conditions read to the watched places, and reports
// whether every read of theirs is one a footprint names.
func (c *checker) watchConditions(conditions []Condition) bool {
	for _, cond := range conditions {
		if cond.Conflict != nil || cond.Circular != nil || cond.Subrequirement != nil || cond.Bound != nil || len(cond.Constraints) > 0 {
			return false
		}
		var fp lower.Footprint
		switch {
		case cond.Expr != nil:
			fp = c.ctx.model.expressionFootprint(cond.Scope, cond.Expr)
		case cond.Steps != nil:
			fp = cond.Steps.Footprint
		}
		if fp.Dynamic || fp.Creates || fp.Routes || len(fp.Sends) > 0 || len(fp.Accepts) > 0 {
			return false
		}
		c.watched = append(c.watched, fp.Reads...)
		c.watched = append(c.watched, fp.Writes...)
		if !c.watchConditions(cond.Group) {
			return false
		}
	}
	return true
}

// nestedAsserts reports whether a node of the flow, or of a flow nested in it, may
// assert a constraint of its own performance; a flow not yet lowered may.
func (ctx *Context) nestedAsserts(graph *lower.ActionGraph, seen map[*lower.ActionGraph]bool) bool {
	if graph == nil || seen[graph] {
		return false
	}
	seen[graph] = true
	for _, id := range graph.NodeIDs() {
		node := graph.DeclOf(id)
		sym := memberSymbol(graph.DeclScope(node), node)
		if own := graph.ScopeOf(id); sym == nil && own != nil {
			sym = own.Owner()
		}
		if sym != nil && len(ctx.assertedBy(nil, sym)) > 0 {
			return true
		}
		if sub := graph.SubflowOf(id); sub != nil && (sub.Graph == nil || ctx.nestedAsserts(sub.Graph, seen)) {
			return true
		}
	}
	return false
}

// observed is fp as the reduction sees it under the asserted constraints: a move
// writing a place one of them reads is ordered against every other such move, and
// against every move where several actions assert, each ending its own.
func (c *checker) observed(fp lower.Footprint) lower.Footprint {
	if len(c.watched) == 0 && !c.unordered || fp.Dynamic {
		return fp
	}
	out := fp
	if c.unordered || (lower.Relation{}).PlacesMeet(fp.Writes, c.watched) {
		out.Writes = append(out.Writes[:len(out.Writes):len(out.Writes)], assertedOrder)
	}
	if len(c.inv.Actions) > 1 {
		out.Reads = append(out.Reads[:len(out.Reads):len(out.Reads)], assertedOrder)
	}
	return out
}

// ordered reports whether a move of that footprint may change what an asserted
// constraint reads; the reduction starts from one that does not where it can.
func (c *checker) ordered(fp lower.Footprint) bool {
	return fp.Dynamic || slices.Contains(fp.Writes, assertedOrder)
}
