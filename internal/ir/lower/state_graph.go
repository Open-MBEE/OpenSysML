package lower

import (
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// StateGraph is the execution IR for state machines.
type StateGraph struct {
	// RunToCompletion contains effective RTC values for each state and the
	// machine under the nil key.
	RunToCompletion map[*ast.StateNode]RunToCompletion

	// Scope is the scope the machine's own body was declared in, in which the
	// expressions written directly among its members resolve their names.
	Scope *symbols.Scope

	// Attributes are the attributes the machine declares, in declaration order.
	Attributes []Attribute

	// StateScopes: state → the scope that state's body was declared in, which is
	// what the names in its entry, do and exit behaviors resolve against.
	StateScopes map[*ast.StateNode]*symbols.Scope

	// Behaviors: state → its lowered entry, do and exit behaviors. The executor
	// runs these rather than the state's AST members, so an inline action body is
	// executable statements by the time it is reached.
	Behaviors map[*ast.StateNode]*StateBehaviors

	// Parallel: state → its substates run in parallel, by its own `parallel` or
	// an inherited definition's; MachineParallel says it of the machine.
	Parallel        map[*ast.StateNode]bool
	MachineParallel bool

	// Features: a state's entry, do or exit action usage → the directed parameters
	// it declares (`in target : Target;`), the pins a view draws on its node.
	Features map[ast.Node][]Feature
	// featureOwners are the keys of Features in the order lowering recorded them.
	featureOwners []ast.Node

	// HiddenStates are graph-only composite owners synthesized for parallel
	// regions. They execute behaviors but are not user-visible state visits.
	HiddenStates map[*ast.StateNode]bool

	// HiddenRegionOf: graph-only owner → the region it stands for, so a walk up
	// the parent chain crosses it without losing which region a state is in.
	HiddenRegionOf map[*ast.StateNode]*ast.StateRegion

	// RegionState: synthesized region → the graph-only owner standing for it,
	// which holds the attributes the region's body declares.
	RegionState map[*ast.StateRegion]*ast.StateNode

	// Machine is the graph-only root state for the machine's own entry, do and
	// exit behaviors. A parallel machine's regions are TopRegions instead.
	Machine *ast.StateNode

	// machineID is the machine state's id, set when the states are numbered.
	machineID program.StateID

	// declOf: synthesized state → the declaration it was built from, since the
	// scope tree is keyed by what the scope builder saw rather than by the state
	// nodes lowering derives from it.
	declOf map[*ast.StateNode]ast.Node

	// regionDecl: synthesized region → the direct substate that supplies its
	// body, since the scope tree is keyed by that substate rather than the region.
	regionDecl map[*ast.StateRegion]ast.Node

	// vertexOf: the declaration an endpoint resolves to → the graph node standing
	// for it, the state node built from it or the pseudostate itself.
	vertexOf map[ast.Node]ast.Node

	// stateByDecl: the declaration a state was built from → that state, hidden
	// region owners included, which is how the body a transition is written in is
	// matched to the state owning it.
	stateByDecl map[ast.Node]*ast.StateNode

	// completing are the states whose entry completes the region they belong to,
	// and with it the machine once every top-level region has completed. Entering
	// `done` is what completes: the marker-free rule this replaces a marker with.
	completing map[*ast.StateNode]bool

	// completionOf: the state or region a body belongs to → the `done` vertex
	// synthesized for it, so several transitions entering `done` in one body reach
	// one vertex. The machine's own body is the nil key.
	completionOf map[ast.Node]*ast.StateNode

	// endpoints resolves what a transition endpoint names.
	endpoints EndpointResolver
	// machineDecl is the declaration whose body supplies the machine configuration.
	machineDecl ast.Node
	// runToCompletionDecls records effective RTC declarations by body.
	runToCompletionDecls map[*ast.StateNode]map[string]runToCompletionDecl
	// resolver is the name-resolution tier's behind endpoints, nil for none, by
	// which the Probability metadata of a behavior's body is read.
	resolver *resolve.Resolver
	sem      *semantics.Model

	// Exprs is the table the graph's ExprIDs index, shared with the flows of its behaviors.
	Exprs *ExprTable

	// States in the machine (flat list, includes nested)
	States []*ast.StateNode

	// ID is each state's graph-local id, dense from 1 in the order of States.
	ID map[*ast.StateNode]program.StateID

	// Origins is each state's origin by id; Origins[0] is unused.
	Origins []program.Origin

	// RegionID is each region's id, the machine's own regions first, then each
	// state's in state order; RegionOrigins is its origin by id.
	RegionID      map[*ast.StateRegion]program.RegionID
	RegionOrigins []program.Origin

	// PseudoID is each pseudostate's id in the order of Pseudostates;
	// PseudoOrigins is its origin by id.
	PseudoID      map[*ast.PseudostateNode]program.PseudoID
	PseudoOrigins []program.Origin

	// TransID is each transition's id, those leaving each state in state order,
	// then each pseudostate's; TransOrigins is its origin by id.
	TransID      map[*Transition]program.TransID
	TransOrigins []program.Origin

	// Provenance maps the ids back to the records they were lowered from.
	Provenance Provenance

	// Pseudostates of the machine in declaration order. Not keyed by name:
	// sibling regions may declare same-named pseudostates.
	Pseudostates []*ast.PseudostateNode

	// PseudostateOwner: pseudostate -> the composite state that declares it,
	// absent for one declared directly in the machine. A history pseudostate
	// restores the configuration of its owner, so the owner must survive lowering.
	PseudostateOwner map[*ast.PseudostateNode]*ast.StateNode
	// PseudostateRegion is the region its outgoing route segments run within, if any.
	PseudostateRegion map[*ast.PseudostateNode]*ast.StateRegion

	// Terminates are the machine's terminate action usages (`action stop terminate;`)
	// in declaration order: a transition ending at one ends the machine's performance.
	Terminates []*ast.Usage

	// TerminateOwner: terminate action usage -> the composite state that declares
	// it, absent for one declared directly in the machine.
	TerminateOwner map[*ast.Usage]*ast.StateNode

	// TerminateBehaviors: terminate action usage naming an occurrence (`action
	// halt terminate worker;`) -> the behavior a transition ending at the usage
	// performs in place of ending the machine: the usage's body, then the terminate.
	TerminateBehaviors map[*ast.Usage]StateBehavior

	// TerminateCompletion: terminate action usage naming an occurrence -> the
	// completion vertex of the body declaring it, which a transition ending at
	// the usage enters once its behavior has run, as one to `done` does.
	TerminateCompletion map[*ast.Usage]*ast.StateNode

	// Transitions: source node (StateNode or PseudostateNode) → list of transitions
	Transitions map[ast.Node][]*Transition

	// transitionFootprints: transition out of a state → what firing it may touch;
	// behaviorFootprints: entry, do or exit behavior (its Node) → what running it
	// touches. Both are computed on the first call of their accessors.
	transitionFootprints map[*Transition]Footprint
	branchFootprints     map[*Transition]Footprint
	behaviorFootprints   map[ast.Node]Footprint
	footprintsOnce       sync.Once
	effectFootprintsMu   sync.Mutex
	branchFromMu         sync.Mutex
	branchFrom           map[branchKey]Footprint
	// transitionSteps: transition out of a state → its step short of do behaviors.
	transitionSteps map[*Transition]TransitionStep
	stepsOnce       sync.Once

	// CompositeStates: state → regions
	CompositeStates map[*ast.StateNode][]*ast.StateRegion

	// CompositeStateOrder preserves declaration order for deterministic runtime
	// selection of an active composite owner.
	CompositeStateOrder []*ast.StateNode

	// RegionInitials: region → initial state, nil when default entry leaves it inactive.
	RegionInitials map[*ast.StateRegion]*ast.StateNode

	// ParentState: child → parent
	ParentState map[*ast.StateNode]*ast.StateNode

	// RegionOwner: region → owning composite state
	RegionOwner map[*ast.StateRegion]*ast.StateNode

	// TopRegions are the machine's own orthogonal regions, in declaration order.
	// The order is observable: it is the order regions are entered and exited in.
	TopRegions []*ast.StateRegion

	// RegionOf: state → the region that declares it (fork/join need the region a
	// target belongs to)
	RegionOf map[*ast.StateNode]*ast.StateRegion

	// InitialState (required for simple machines, nil for multi-region)
	Initial *ast.StateNode

	// designatedInitials are the states a transition out of the body's entry
	// action names as the state the machine starts in. It is graph-local: the
	// parsed AST it is derived from stays as written.
	designatedInitials map[*ast.StateNode]bool

	// EntryTransitions: the body a transition out of the entry action is written
	// in (a state, a region, nil for the machine's own body) → those transitions in
	// declaration order; the first whose guard holds names the state it starts in.
	EntryTransitions map[ast.Node][]*EntryTransition

	// ForkPlans: fork → where its branches lead, checked when the graph is built.
	ForkPlans map[*ast.PseudostateNode]*ForkPlan

	// ForkEntered: region → the forks whose branches enter it, in declaration order.
	ForkEntered map[*ast.StateRegion][]*ast.PseudostateNode

	// JoinPlans: join → where its segments come from, checked when the graph is built.
	JoinPlans map[*ast.PseudostateNode]*JoinPlan

	// Connections are the connectors declared in the state machine body, which
	// is how a `send ... via <port>` in an entry/do/exit/effect action finds the
	// ports it reaches.
	Connections []Connection

	// StateAttributes: state → the attributes it owns, its own and those it
	// inherits from the definition typing it. Each state owns its values, so two
	// usages of one definition hold two sets of them.
	StateAttributes map[*ast.StateNode][]Attribute

	// instanceOf: state → the materialization of the content it inherits, which
	// the transition pass lowers in the same context the vertices were collected in.
	instanceOf map[*ast.StateNode]*stateInstance

	// cur is the materialization being collected, nil for the machine's own body.
	cur *stateInstance

	// materializing are the state definitions whose content is being materialized,
	// which is what makes a definition reaching itself a reportable error rather
	// than an unbounded expansion.
	materializing map[ast.Node]bool

	// copying counts the inherited members whose content is being added, so a
	// vertex a state usage's body declares inside one is copied, not shared.
	copying int

	// inherited are the declarations content was materialized from, each once,
	// in the order they were first reached.
	inherited []Inherited

	// scopeOf: state → the scope its declaration was written in, recorded where
	// the content came from a definition's body rather than the usage's.
	scopeOf map[*ast.StateNode]*symbols.Scope

	// regionScopeOf: region → the scope its declaration was written in, for a
	// region a usage inherits.
	regionScopeOf map[*ast.StateRegion]*symbols.Scope

	// declaredIn: region, pseudostate or transition declaration → the scope of
	// the body it was written in, which says which document declares it.
	declaredIn map[ast.Node]*symbols.Scope

	// copiedFrom: the copy of a pseudostate or terminate action a state usage
	// inherits → the declaration it was copied from, which endpoints resolve to.
	copiedFrom map[ast.Node]ast.Node

	// behaviorScope: entry, do or exit action → the scope it was declared in,
	// recorded where a state runs a behavior another body declares.
	behaviorScope map[ast.Node]*symbols.Scope

	// attributeScope: attribute declaration → the scope its default value
	// resolves in.
	attributeScope map[ast.Node]*symbols.Scope

	// bodyOf: state → the members its content came from, inherited then its own.
	bodyOf map[*ast.StateNode][]inheritedMember

	// parallelState: state → whether its direct substates are orthogonal regions,
	// which the definition typing it may say as much as its own declaration.
	parallelState map[*ast.StateNode]bool
}

// Transition represents a state transition (lowered from TransitionEdge or TransitionMember).
type Transition struct {
	// Name is the transition's own name, when it was written with one
	// (`transition maintain first idle then busy`), and "" when it was not.
	Name string
	// Decl is the declaration the transition was written as, for a consumer that
	// reports where it comes from.
	Decl   ast.Node
	Source ast.Node // *ast.StateNode or *ast.PseudostateNode
	Target ast.Node // *ast.StateNode, *ast.PseudostateNode or a terminate action *ast.Usage
	// SourceRef and TargetRef are Source and Target by id.
	SourceRef, TargetRef program.VertexRef
	// Owner is the state whose body declares the transition, nil for the machine body.
	Owner *ast.StateNode
	// OwnerID is Owner by id, 0 for the machine body.
	OwnerID program.StateID
	Trigger ast.Node // TimeEvent, ChangeEvent, SignalEvent, CallEvent, nil = completion
	// TriggerExprID is the condition of a change trigger or the time of a timer, in
	// the table of the machine; 0 for a trigger stating neither.
	TriggerExprID program.ExprID
	// Accepted names what the trigger binds when the transition fires — an accept's
	// payload, a call's parameters — in declaration order; nil binds nothing.
	Accepted []string
	Guard    ast.Node // guard expression, nil = no guard
	// GuardID is Guard in the table of the machine.
	GuardID program.ExprID
	// Effect are the transition's effect behaviors, lowered the same way a state's
	// entry, do and exit behaviors are.
	Effect []StateBehavior
	// Via is the port the accepted occurrence must arrive at
	// (`accept Ping via commPort`), and "" when the trigger names no port, in
	// which case an occurrence reaching the machine by any route fires it.
	Via string
	// ViaSelf records a via path written from `this`, whose root is a feature of
	// the performer however the machine's data would resolve the name.
	ViaSelf bool

	// Scope is the scope the transition was declared in, in which the expressions
	// its trigger carries — a time event's duration, a change event's condition —
	// resolve their names.
	Scope *symbols.Scope

	// BodyScope is the scope the transition's guard and effect resolve in. It is
	// Scope, except for a call trigger, whose parameters are visible to the guard
	// and effect and nowhere else (`accept setSpeed(v) if v > 0`).
	BodyScope *symbols.Scope

	// Probability is the weight `@Probability { p = ...; }` states for the
	// transition, read where its guard is; nil when the transition is unweighted.
	Probability *Probability

	// GroupKey is the resolved trigger spelling this transition competes under:
	// TriggerKey returns it when set, else computes the un-resolved spelling.
	GroupKey string
}

// declaringState is the state whose body owner is; nil is the machine's body.
func (g *StateGraph) declaringState(owner ast.Node) *ast.StateNode {
	switch o := owner.(type) {
	case nil:
		return nil
	case *ast.StateNode:
		return o
	case *ast.StateRegion:
		return g.RegionOwner[o]
	default:
		return g.findStateDecl(o)
	}
}

// ToStateGraph converts a state machine AST (Usage or Definition) to a StateGraph.
// scope is the scope the machine's body was declared in — the scope the machine
// itself owns — from which the scope of every state and transition it carries is
// derived. Its endpoints resolve against the machine's own symbols; a caller
// holding the name-resolution tier's uses ToStateGraphWithEndpoints instead.
func ToStateGraph(stateMachineDecl ast.Node, scope *symbols.Scope) (*StateGraph, error) {
	return ToStateGraphWithEndpoints(stateMachineDecl, scope, nil)
}

// ToStateGraphWithEndpoints lowers a state machine, building its transitions
// from the endpoints the name-resolution tier already resolved.
func ToStateGraphWithEndpoints(stateMachineDecl ast.Node, scope *symbols.Scope, endpoints EndpointResolver) (*StateGraph, error) {
	// A machine no scope tree holds is indexed on its own; without the tier's
	// resolver, one that has a tree names its endpoints from that tree alone.
	switch {
	case scope == nil:
		endpoints, scope = localEndpoints(stateMachineDecl)
	case endpoints == nil:
		endpoints = scopeEndpoints{machine: scope}
	}
	graph := newStateGraph(scope, endpoints)
	if held, ok := endpoints.(interface{ nameResolver() *resolve.Resolver }); ok {
		graph.resolver = held.nameResolver()
	}
	graph.Exprs = NewExprTable(graph.resolver)

	members, err := machineMembers(stateMachineDecl)
	if err != nil {
		return nil, err
	}

	// The machine may itself be a usage typed by a state definition, whose content
	// is as much part of the machine as the members written in its own body.
	inherited, owners, err := graph.inheritedContent(stateMachineDecl, outerScope(scope, stateMachineDecl))
	if err != nil {
		return nil, err
	}
	body := append(append([]inheritedMember{}, inherited...), ownMembers(members, scope)...)
	graph.machineDecl = stateMachineDecl
	graph.recordRunToCompletion(nil, body, DescribeMember(stateMachineDecl))

	graph.Connections = graph.keptConnections(body)
	graph.Attributes = graph.keptAttributes(lowerStateAttributes(graph, inherited), lowerStateAttributes(graph, ownMembers(members, scope)))
	parallelMachine := stateMachineIsParallel(stateMachineDecl)
	for _, owner := range owners {
		parallelMachine = parallelMachine || stateMachineIsParallel(owner)
	}
	graph.MachineParallel = parallelMachine
	graph.Machine = graph.machineState(stateMachineDecl, inherited, members, scope)

	for _, group := range groupMembers(body) {
		if err := collectVertices(graph, group.nodes, group.scope, group.owner, parallelMachine); err != nil {
			return nil, err
		}
	}

	graph.collectRegions(body)
	for _, pseudo := range graph.Pseudostates {
		if graph.PseudostateRegion[pseudo] == nil {
			if owner := graph.PseudostateOwner[pseudo]; owner != nil {
				region := graph.RegionOf[owner]
				if region == nil {
					region = graph.HiddenRegionOf[owner]
				}
				graph.PseudostateRegion[pseudo] = region
			}
		}
	}
	if err := graph.resolveRunToCompletion(); err != nil {
		return nil, err
	}

	// Third pass: collect transitions
	for _, group := range groupMembers(body) {
		if err := collectGroupTransitions(graph, group, group.owner, nil, nil); err != nil {
			return nil, err
		}
	}
	graph.redesignateInitials()
	if err := graph.planForks(); err != nil {
		return nil, err
	}
	if err := graph.checkJoins(); err != nil {
		return nil, err
	}
	if err := graph.recordRegionInitials(); err != nil {
		return nil, err
	}

	// A machine without top-level regions starts where its own body's entry
	// transition says; a missing one is the executor's to report at initialize().
	if len(graph.TopRegions) == 0 {
		graph.Initial = graph.UnconditionalStart(nil)
	}

	graph.ownTransitionEffects()

	if err := checkTransitionProbabilities(graph); err != nil {
		return nil, err
	}

	graph.assignIDs()
	return graph, nil
}

// collectRegions records the machine's top-level regions and the composite
// states whose bodies declare regions.
func (g *StateGraph) collectRegions(body []inheritedMember) {
	for _, member := range body {
		if region, ok := unwrapMembership(member.node).(*ast.StateRegion); ok {
			g.TopRegions = append(g.TopRegions, region)
		}
	}
	for _, state := range g.States {
		if len(state.Regions) > 0 {
			g.recordCompositeState(state)
		}
	}
}

// recordRegionInitials records where every region starts, refusing only a
// top-level region without an entry transition.
func (g *StateGraph) recordRegionInitials() error {
	for _, region := range g.TopRegions {
		g.RegionInitials[region] = g.UnconditionalStart(region)
		if len(g.EntryTransitions[region]) == 0 && !g.stateless(region) {
			return g.noInitialState(region, fmt.Sprintf("top-level region %s", region.Name))
		}
	}
	for _, state := range g.CompositeStateOrder {
		for _, region := range g.CompositeStates[state] {
			g.RegionInitials[region] = g.UnconditionalStart(region)
			if len(g.EntryTransitions[region]) == 0 && !g.stateless(region) {
				if wrapper := g.RegionState[region]; wrapper != nil && g.parallelState[wrapper] {
					return g.noInitialState(region, "")
				}
			}
		}
	}
	return nil
}

// noInitialState is the error for a region nothing starts; a declared region
// is told how to write its entry, an implied one is named as described.
func (g *StateGraph) noInitialState(region *ast.StateRegion, described string) error {
	if g.regionDecl[region] != nil {
		return fmt.Errorf("region %s has no initial state; write `entry; then <state>;` inside the region", region.Name)
	}
	return fmt.Errorf("%s has no initial state", described)
}

// ownTransitionEffects records, on every transition effect, the state whose
// attributes it reads and writes: the state the transition leaves, or the one
// declaring the pseudostate it leaves, and for an entry transition the state
// whose body it starts.
func (g *StateGraph) ownTransitionEffects() {
	for owner, entries := range g.EntryTransitions {
		state := g.declaringState(owner)
		if state == nil {
			continue
		}
		for _, entry := range entries {
			for i := range entry.Effect {
				entry.Effect[i].Owner = state
			}
		}
	}
	for source, transitions := range g.Transitions {
		var state *ast.StateNode
		switch s := source.(type) {
		case *ast.StateNode:
			state = s
		case *ast.PseudostateNode:
			state = g.PseudostateOwner[s]
		}
		if state == nil {
			continue
		}
		for _, trans := range transitions {
			for i := range trans.Effect {
				trans.Effect[i].Owner = state
			}
		}
	}
}

// isStateDatum reports whether a usage in a state body is a value slot of the
// state: an attribute, or an item kept while the state is active.
func isStateDatum(usage *ast.Usage) bool {
	return usage.Kind == ast.UsageAttribute || usage.Kind == ast.UsageItem
}

// lowerStateAttributes returns every attribute a machine declares, its own and
// those it inherits. An unvalued attribute is still owned by the machine even
// though it supplies no initial value. A restated run-to-completion default is
// what the executor implements, not a slot of the machine.
func lowerStateAttributes(graph *StateGraph, members []inheritedMember) []Attribute {
	var attrs []Attribute
	for _, member := range members {
		usage, ok := unwrapMembership(member.node).(*ast.Usage)
		if !ok || !isStateDatum(usage) || graph.redefinedRunToCompletionFeature(usage, member.scope) != "" {
			continue
		}
		name, _ := ast.EffectiveName(usage)
		if name == "" {
			continue
		}
		graph.attributeScope[usage] = member.scope
		attrs = append(attrs, Attribute{Name: name, Direction: usage.Direction, IsResult: usage.IsResult, Type: TypeText(usage), Value: usage.Value, Binding: valueIsBinding(usage.Value, usage.ValueIsInitial, usage.ValueIsDefault), Node: usage, Scope: member.scope, Symbol: member.scope.MemberDeclaring(usage)})
	}
	return attrs
}

// memberGroup is the members one body contributes to a state, in declaration
// order: a name written in them resolves in that body's scope, and a succession
// out of an entry action names one of them.
// keptConnections lowers the connectors of every body group, farther first, dropping an
// inherited connector that a nearer one redefines with ends of its own.
func (g *StateGraph) keptConnections(body []inheritedMember) []Connection {
	type declared struct {
		conns []Connection
		sym   *symbols.Symbol
	}
	var kept []declared
	for _, group := range groupMembers(body) {
		var own []declared
		for _, member := range group.nodes {
			u, ok := unwrapMembership(member).(*ast.Usage)
			if !ok || !connectorKind(u.Kind) {
				continue
			}
			sym := group.scope.MemberDeclaring(u)
			conns := lowerConnections([]ast.Node{member}, OwnerBehavior, group.scope)
			if len(conns) == 0 {
				continue
			}
			kept = slices.DeleteFunc(kept, func(d declared) bool {
				return g.redefinesMember(group.scope, u, sym, d.sym)
			})
			own = append(own, declared{conns: conns, sym: sym})
		}
		kept = append(kept, own...)
	}
	var out []Connection
	for _, d := range kept {
		out = append(out, d.conns...)
	}
	return out
}

type memberGroup struct {
	owner ast.Node
	scope *symbols.Scope
	nodes []ast.Node
}

// groupMembers gathers members by the body declaring them, keeping the order
// they contribute their content in.
func groupMembers(members []inheritedMember) []memberGroup {
	var groups []memberGroup
	for _, member := range members {
		if len(groups) > 0 {
			last := &groups[len(groups)-1]
			if last.owner == member.owner && last.scope == member.scope {
				last.nodes = append(last.nodes, member.node)
				continue
			}
		}
		groups = append(groups, memberGroup{owner: member.owner, scope: member.scope, nodes: []ast.Node{member.node}})
	}
	return groups
}

// ownMembers pairs the members written in a body with the scope of that body.
func ownMembers(members []ast.Node, scope *symbols.Scope) []inheritedMember {
	owned := make([]inheritedMember, 0, len(members))
	for _, member := range members {
		owned = append(owned, inheritedMember{node: member, scope: scope})
	}
	return owned
}

// AttributeScope is the scope an attribute's value resolves in, which is the
// body declaring it rather than the machine's when the machine inherits it.
func (g *StateGraph) AttributeScope(attr Attribute) *symbols.Scope {
	if scope := g.attributeScope[attr.Node]; scope != nil {
		return scope
	}
	return g.Scope
}

// lowerStateBehaviors lowers a state's entry, do and exit behaviors, each in the
// scope the body declaring it was written in.
func (g *StateGraph) lowerStateBehaviors(state *ast.StateNode, scope *symbols.Scope) *StateBehaviors {
	return &StateBehaviors{
		Entry: g.lowerBehaviorsFor(state, state.Entry, scope),
		Do:    g.lowerBehaviorsFor(state, state.Do, scope),
		Exit:  g.lowerBehaviorsFor(state, state.Exit, scope),
	}
}

// lowerBehaviorsFor lowers the behaviors of one state, in the scope each was
// declared in, and records which state runs them.
func (g *StateGraph) lowerBehaviorsFor(state *ast.StateNode, actions []ast.Node, scope *symbols.Scope) []StateBehavior {
	if len(actions) == 0 {
		return nil
	}
	behaviors := make([]StateBehavior, 0, len(actions))
	for _, action := range actions {
		actual := unwrapMembership(action)
		if actual == nil {
			continue
		}
		declared := scope
		if inherited := g.behaviorScope[actual]; inherited != nil {
			declared = inherited
		}
		behavior := lowerStateBehavior(actual, nil, declared, g.resolver, g.Exprs)
		behavior.Owner = state
		behaviors = append(behaviors, behavior)
		g.lowerBehaviorFeatures(actual, declared)
	}
	return behaviors
}

// stateNodeFromUsage builds the state node for `state <name> : Def { … }`: the
// content the definition typing it declares, then the content its own body
// declares, which adds to that and redefines it. scope is the scope the usage
// itself was written in.
func stateNodeFromUsage(graph *StateGraph, usage *ast.Usage, scope *symbols.Scope) (*ast.StateNode, error) {
	name, _ := ast.EffectiveName(usage)
	state := &ast.StateNode{Name: name}
	state.NodeSpan = usage.NodeSpan
	graph.declOf[state] = usage
	bodyScope := childScope(scope, usage)
	graph.scopeOf[state] = bodyScope

	inherited, owners, err := graph.inheritedContent(usage, scope)
	if err != nil {
		return nil, err
	}
	parallel := usage.IsParallel
	for _, owner := range owners {
		parallel = parallel || stateMachineIsParallel(owner)
	}
	graph.Parallel[state] = parallel

	body := append(append([]inheritedMember{}, inherited...), ownMembers(usage.Members, bodyScope)...)
	graph.recordRunToCompletion(state, body, "the state "+name)

	base := &stateContent{node: &ast.StateNode{Name: name}}
	if len(inherited) > 0 {
		for _, owner := range owners {
			graph.materializing[owner] = true
		}
		err := graph.addMembers(base, inherited, parallel)
		for _, owner := range owners {
			graph.materializing[owner] = false
		}
		if err != nil {
			return nil, err
		}
	}

	own := &stateContent{node: &ast.StateNode{Name: name}}
	if err := graph.addMembers(own, ownMembers(usage.Members, bodyScope), parallel); err != nil {
		return nil, err
	}

	replaced := redeclare(state, base.node, own.node)
	if attrs := graph.keptAttributes(base.attrs, own.attrs); len(attrs) > 0 {
		graph.StateAttributes[state] = attrs
	}
	graph.bodyOf[state] = body
	graph.parallelState[state] = parallel
	if len(inherited) > 0 {
		graph.newInstance(state, inherited, owners, replaced)
	}
	return state, nil
}

// newStateGraph is an empty graph of a machine whose body scope is scope and
// whose endpoints resolve through endpoints.
func newStateGraph(scope *symbols.Scope, endpoints EndpointResolver) *StateGraph {
	return &StateGraph{
		Scope:                scope,
		RunToCompletion:      make(map[*ast.StateNode]RunToCompletion),
		runToCompletionDecls: make(map[*ast.StateNode]map[string]runToCompletionDecl),
		vertexOf:             make(map[ast.Node]ast.Node),
		stateByDecl:          make(map[ast.Node]*ast.StateNode),
		completing:           make(map[*ast.StateNode]bool),
		StateAttributes:      make(map[*ast.StateNode][]Attribute),
		instanceOf:           make(map[*ast.StateNode]*stateInstance),
		materializing:        make(map[ast.Node]bool),
		scopeOf:              make(map[*ast.StateNode]*symbols.Scope),
		regionScopeOf:        make(map[*ast.StateRegion]*symbols.Scope),
		declaredIn:           make(map[ast.Node]*symbols.Scope),
		copiedFrom:           make(map[ast.Node]ast.Node),
		behaviorScope:        make(map[ast.Node]*symbols.Scope),
		attributeScope:       make(map[ast.Node]*symbols.Scope),
		bodyOf:               make(map[*ast.StateNode][]inheritedMember),
		parallelState:        make(map[*ast.StateNode]bool),
		completionOf:         make(map[ast.Node]*ast.StateNode),
		endpoints:            endpoints,
		StateScopes:          make(map[*ast.StateNode]*symbols.Scope),
		Behaviors:            make(map[*ast.StateNode]*StateBehaviors),
		Parallel:             make(map[*ast.StateNode]bool),
		HiddenStates:         make(map[*ast.StateNode]bool),
		HiddenRegionOf:       make(map[*ast.StateNode]*ast.StateRegion),
		RegionState:          make(map[*ast.StateRegion]*ast.StateNode),
		declOf:               make(map[*ast.StateNode]ast.Node),
		States:               make([]*ast.StateNode, 0),
		Pseudostates:         make([]*ast.PseudostateNode, 0),
		PseudostateOwner:     make(map[*ast.PseudostateNode]*ast.StateNode),
		PseudostateRegion:    make(map[*ast.PseudostateNode]*ast.StateRegion),
		TerminateOwner:       make(map[*ast.Usage]*ast.StateNode),
		TerminateBehaviors:   make(map[*ast.Usage]StateBehavior),
		TerminateCompletion:  make(map[*ast.Usage]*ast.StateNode),
		Transitions:          make(map[ast.Node][]*Transition),
		CompositeStates:      make(map[*ast.StateNode][]*ast.StateRegion),
		CompositeStateOrder:  make([]*ast.StateNode, 0),
		RegionInitials:       make(map[*ast.StateRegion]*ast.StateNode),
		ParentState:          make(map[*ast.StateNode]*ast.StateNode),
		RegionOwner:          make(map[*ast.StateRegion]*ast.StateNode),
		RegionOf:             make(map[*ast.StateNode]*ast.StateRegion),
		regionDecl:           make(map[*ast.StateRegion]ast.Node),

		designatedInitials: make(map[*ast.StateNode]bool),
		EntryTransitions:   make(map[ast.Node][]*EntryTransition),
		ForkPlans:          make(map[*ast.PseudostateNode]*ForkPlan),
		ForkEntered:        make(map[*ast.StateRegion][]*ast.PseudostateNode),
		JoinPlans:          make(map[*ast.PseudostateNode]*JoinPlan),
	}
}

// Inherited is a declaration a graph took content from besides the one lowered
// (a definition typing or specializing it or a state of it); Body is its body's scope.
type Inherited struct {
	Decl ast.Node
	Body *symbols.Scope
}

// Inherited lists the declarations the machine's content was materialized from
// besides its own, each once, in the order lowering first reached them.
func (g *StateGraph) Inherited() []Inherited {
	return slices.Clone(g.inherited)
}

// DeclOf is the declaration state was lowered from: the node the scope tree
// is keyed by, or the state itself when it was written as one.
func (g *StateGraph) DeclOf(state *ast.StateNode) ast.Node {
	if decl, ok := g.declOf[state]; ok {
		return decl
	}
	return state
}

// StateSymbol is the symbol declaring state, nil when it was synthesized
// without one. A graph-only region owner is declared through its region.
func (g *StateGraph) StateSymbol(state *ast.StateNode) *symbols.Symbol {
	if g == nil || state == nil {
		return nil
	}
	id, visible := g.ID[state]
	if visible && g.Provenance.State(id) == nil {
		return nil
	}
	decl := g.DeclOf(state)
	if !visible {
		// A graph-only owner is declared by the substate its region was built from.
		for region, owner := range g.RegionState {
			if owner == state {
				decl = g.RegionDeclOf(region)
				break
			}
		}
	}
	scope := g.StateScopes[state]
	if scope == nil {
		if declared := g.declaredIn[decl]; declared != nil {
			scope = declared
		}
	}
	if scope == nil {
		return nil
	}
	if owner := scope.Owner(); owner != nil && owner.Decl == decl {
		return owner
	}
	for s := scope; s != nil; s = s.Parent() {
		if sym := s.MemberDeclaring(decl); sym != nil {
			return sym
		}
	}
	return nil
}

// DeclaredStates lists states a symbol declares, including graph-only region
// owners and excluding nodes lowering synthesized without a declaration.
func (g *StateGraph) DeclaredStates() []*ast.StateNode {
	if g == nil {
		return nil
	}
	out := make([]*ast.StateNode, 0, len(g.States)+len(g.RegionState))
	seen := make(map[*ast.StateNode]bool, len(g.States)+len(g.RegionState))
	add := func(state *ast.StateNode) {
		if state == nil || seen[state] || g.StateSymbol(state) == nil {
			return
		}
		seen[state] = true
		out = append(out, state)
	}
	for _, state := range g.States {
		add(state)
	}
	for _, region := range g.TopRegions {
		add(g.RegionState[region])
	}
	for i := 0; i < len(out); i++ {
		for _, region := range g.CompositeStates[out[i]] {
			add(g.RegionState[region])
		}
	}
	return out
}

// RegionDeclOf is the declaration region was built from: the direct substate of a
// parallel state or machine that supplies its body, else the region itself.
func (g *StateGraph) RegionDeclOf(region *ast.StateRegion) ast.Node {
	if decl := g.regionDecl[region]; decl != nil {
		return decl
	}
	return region
}

// Completes reports whether entering state completes the region it belongs to:
// it is the `done` end shot of the state or machine whose body names it.
func (g *StateGraph) Completes(state *ast.StateNode) bool {
	return state != nil && g.completing[state]
}

// completion is the `done` vertex of the body owner owns, synthesized on first
// use and placed where a state declared in that body would be, so completion
// belongs to the same region a declared vertex there would.
func (g *StateGraph) completion(owner ast.Node, scope *symbols.Scope, span source.Span) *ast.StateNode {
	if vertex := g.findCompletion(owner); vertex != nil {
		return vertex
	}
	vertex := &ast.StateNode{NodeBase: ast.NodeBase{NodeSpan: span}, Name: ast.DoneFeature}
	switch o := owner.(type) {
	case *ast.StateRegion:
		g.RegionOf[vertex] = o
		if parent := g.RegionOwner[o]; parent != nil {
			g.ParentState[vertex] = parent
		}
	default:
		if parent := g.findStateDecl(owner); parent != nil {
			g.ParentState[vertex] = parent
			if region := g.HiddenRegionOf[parent]; region != nil {
				g.RegionOf[vertex] = region
			}
		}
	}
	g.States = append(g.States, vertex)
	g.addVertex(vertex)
	g.StateScopes[vertex] = scope
	g.Behaviors[vertex] = &StateBehaviors{}
	g.completing[vertex] = true
	g.putCompletion(owner, vertex)
	return vertex
}

// completionOwner is the body a `done` written among node's members completes:
// the state node declares (a region, when it stands for one), else the region
// or machine body it is written in.
func (g *StateGraph) completionOwner(node, outer ast.Node) ast.Node {
	if g.findStateDecl(node) != nil {
		return node
	}
	return outer
}

// isDoneEndpoint reports whether an endpoint names the end shot every state
// inherits rather than a vertex of its own: the unqualified `done`.
func isDoneEndpoint(target ast.Node) bool {
	return isBareEndpoint(target, ast.DoneFeature)
}

// isStartEndpoint reports whether an endpoint names the start shot every state
// inherits rather than a vertex of its own: the unqualified `start`.
func isStartEndpoint(target ast.Node) bool {
	return isBareEndpoint(target, ast.StartFeature)
}

// isBareEndpoint reports whether an endpoint is the single unqualified name.
func isBareEndpoint(target ast.Node, name string) bool {
	qn, ok := target.(*ast.QualifiedName)
	return ok && qn != nil && len(qn.Parts) == 1 && qn.Parts[0].Text == name
}

// endpointPrefix is what an endpoint reaches into: `c` of `c.c1` or `c::c1`,
// nil for a plain name.
func endpointPrefix(target ast.Node) ast.Node {
	switch t := target.(type) {
	case *ast.FeatureChainExpr:
		if t != nil {
			return t.Operand
		}
	case *ast.FeatureReference:
		if t != nil {
			return endpointPrefix(t.Name)
		}
	case *ast.QualifiedName:
		if t != nil && len(t.Parts) >= 2 {
			return &ast.QualifiedName{Parts: t.Parts[:len(t.Parts)-1]}
		}
	}
	return nil
}

// startShot reports whether decl, what an endpoint resolved to, is the inherited
// `start` of the body's state (`States::StateAction::start`) and no vertex of the machine.
func (g *StateGraph) startShot(target, decl ast.Node) bool {
	if !isStartEndpoint(target) {
		return false
	}
	if _, ok := g.findVertex(decl); ok {
		return false
	}
	shots, ok := g.endpoints.(StartShotResolver)
	return ok && shots.StartShot(decl)
}

// targetVertex is the vertex a transition ends at: the one its endpoint names,
// or the completion of the body it is written in when that endpoint is `done`
// and no vertex of the machine is declared under that name.
func (g *StateGraph) targetVertex(scope *symbols.Scope, target, owner ast.Node) (ast.Node, error) {
	node, err := g.vertex(scope, target)
	if node == nil && isDoneEndpoint(target) {
		return g.completion(owner, scope, target.Span()), nil
	}
	return node, err
}

// succeedingVertex is targetVertex for a succession's target, as endpointVertex
// is vertex for its source.
func (g *StateGraph) succeedingVertex(scope *symbols.Scope, target, owner ast.Node) (ast.Node, error) {
	node, err := g.endpointVertex(scope, target)
	if node == nil && err == nil && isDoneEndpoint(target) {
		return g.completion(owner, scope, target.Span()), nil
	}
	return node, err
}

// IsInitial reports whether the machine may start in state: some entry transition
// of its body names it. Whether it starts there unconditionally is UnconditionalStart's.
func (g *StateGraph) IsInitial(state *ast.StateNode) bool {
	return state != nil && g.designatedInitials[state]
}

// designateInitial records state as one the machine may start in.
func (g *StateGraph) designateInitial(target ast.Node) {
	switch node := target.(type) {
	case *ast.StateNode:
		g.designatedInitials[node] = true
	case *ast.PseudostateNode:
		g.designateRouteInitials(node, make(map[*ast.PseudostateNode]bool))
	}
}

func (g *StateGraph) designateRouteInitials(pseudo *ast.PseudostateNode, seen map[*ast.PseudostateNode]bool) {
	if seen[pseudo] {
		return
	}
	seen[pseudo] = true
	for _, transition := range g.Transitions[pseudo] {
		switch target := transition.Target.(type) {
		case *ast.StateNode:
			g.designatedInitials[target] = true
		case *ast.PseudostateNode:
			if target.Kind == ast.PseudostateJunction || target.Kind == ast.PseudostateChoice {
				g.designateRouteInitials(target, seen)
			}
		}
	}
}

// machineMembers is the body of a state machine declaration.
func machineMembers(stateMachineDecl ast.Node) ([]ast.Node, error) {
	switch n := stateMachineDecl.(type) {
	case *ast.Usage:
		return n.Members, nil
	case *ast.Definition:
		return n.Members, nil
	}
	return nil, errPartOfOwner(stateMachineDecl)
}

// collectVertices records every state and pseudostate the machine body declares,
// which are the vertices its transitions may name (UML 2.5.1 §14.2.3.9).
func collectVertices(graph *StateGraph, members []ast.Node, scope *symbols.Scope, body ast.Node, parallel bool) error {
	if parallel {
		regions, err := graph.parallelRegions(ownMembers(members, scope), nil)
		if err != nil {
			return err
		}
		graph.TopRegions = append(graph.TopRegions, regions...)
	}
	for _, member := range members {
		actual := unwrapMembership(member)
		// A `#choice state`/history/junction usage is a pseudostate declared as
		// metadata, never a region of a parallel body.
		if usage, ok := actual.(*ast.Usage); ok {
			if kind, annotated := graph.pseudostateKindOf(usage, scope); annotated {
				ps := pseudostateFromUsage(usage, kind)
				graph.copyInherited(ps, usage, scope)
				graph.addPseudostate(ps, scope)
				continue
			}
		}
		if parallel && isParallelRegionMember(actual) {
			continue
		}
		switch n := actual.(type) {
		case *ast.StateNode:
			if err := collectStates(graph, n, nil, graph.stateScope(scope, n)); err != nil {
				return err
			}
		case *ast.Usage:
			if IsTerminateUsage(n) {
				graph.addTerminate(n, scope, nil, body)
			}
			// `state <name> { … }`, parsed as a usage rather than a state node.
			if n.Kind == ast.UsageState {
				// The state node records the usage it came from, so its scope is the
				// one that usage declares: build it before asking for the scope.
				state, err := stateNodeFromUsage(graph, n, scope)
				if err != nil {
					return err
				}
				if err := collectStates(graph, state, nil, graph.stateScope(scope, state)); err != nil {
					return err
				}
			}
		case *ast.SubstateMember:
			// `state <name>;`, which declares a state with no body.
			stateNode := &ast.StateNode{Name: n.Name}
			stateNode.NodeSpan = n.NodeSpan
			graph.declOf[stateNode] = n
			if err := collectStates(graph, stateNode, nil, graph.stateScope(scope, stateNode)); err != nil {
				return err
			}
		case *ast.StateRegion:
			// Top-level region: collect its states, which no state is the parent of
			if err := collectRegionStates(graph, n, nil, childScope(scope, n)); err != nil {
				return err
			}
		case *ast.PseudostateNode:
			graph.addPseudostate(n, scope)
		}
	}
	return nil
}

// collectStates recursively collects states and builds parent relationships.
// scope is the scope the state's own body was declared in, from which the scope
// of each of its substates and regions is derived.
func collectStates(graph *StateGraph, state, parent *ast.StateNode, scope *symbols.Scope) error {
	graph.States = append(graph.States, state)
	graph.addVertex(state)
	graph.recordDecl(state)
	graph.StateScopes[state] = scope
	graph.Behaviors[state] = graph.lowerStateBehaviors(state, scope)
	if parent != nil {
		graph.ParentState[state] = parent
	}
	// The content a state inherits is this usage's own: it is collected inside the
	// state's materialization, so a second usage of the same definition collects a
	// second set of vertices rather than sharing these.
	if inst := graph.instanceOf[state]; inst != nil {
		graph.push(inst)
		defer graph.pop()
	}
	return collectStateContents(graph, state, scope)
}

// collectGraphOnlyState records a synthesized state's behavior and hierarchy
// without exposing the region owner as a user-visible graph vertex.
func collectGraphOnlyState(graph *StateGraph, state, parent *ast.StateNode, scope *symbols.Scope) error {
	graph.HiddenStates[state] = true
	graph.recordDecl(state)
	graph.StateScopes[state] = scope
	graph.Behaviors[state] = graph.lowerStateBehaviors(state, scope)
	if parent != nil {
		graph.ParentState[state] = parent
	}
	if inst := graph.instanceOf[state]; inst != nil {
		graph.push(inst)
		defer graph.pop()
	}
	return collectStateContents(graph, state, scope)
}

func collectStateContents(graph *StateGraph, state *ast.StateNode, scope *symbols.Scope) error {
	if graph.parallelState[state] {
		regions, err := graph.parallelRegions(graph.bodyOf[state], state)
		if err != nil {
			return err
		}
		state.Regions = append(state.Regions, regions...)
	}
	if len(state.Regions) > 0 {
		graph.recordCompositeState(state)
	}

	// Recursively collect substates
	for _, substate := range state.Substates {
		switch child := unwrapMembership(substate).(type) {
		case *ast.StateNode:
			if err := collectStates(graph, child, state, graph.stateScope(scope, child)); err != nil {
				return err
			}
		case *ast.PseudostateNode:
			// A pseudostate declared inside a composite state belongs to it: that
			// ownership is what a history pseudostate restores from, and without it
			// a nested pseudostate is not part of the graph at all.
			graph.addPseudostate(child, scope)
			graph.PseudostateOwner[child] = state
		case *ast.Usage:
			if IsTerminateUsage(child) {
				graph.addTerminate(child, scope, state, state)
			}
		}
	}

	// Collect states in orthogonal regions
	for _, region := range state.Regions {
		if graph.regionDecl[region] != nil {
			continue
		}
		if err := collectRegionStates(graph, region, state, graph.regionScope(scope, region)); err != nil {
			return err
		}
	}
	return nil
}

// recordCompositeState registers a state's regions while retaining their
// declaration order for deterministic consumers.
func (g *StateGraph) recordCompositeState(state *ast.StateNode) {
	if _, exists := g.CompositeStates[state]; !exists {
		g.CompositeStateOrder = append(g.CompositeStateOrder, state)
	}
	g.CompositeStates[state] = state.Regions
	for _, region := range state.Regions {
		g.RegionOwner[region] = state
	}
}

// stateless reports whether region is stood for by a state declaring no substates
// (behaviors and transitions are not states): such a region
// starts in, and stays in, that state, so it needs no initial.
func (g *StateGraph) stateless(region *ast.StateRegion) bool {
	if g.RegionState[region] == nil {
		return false
	}
	scope := g.declaredIn[region]
	for _, member := range region.States {
		actual := unwrapMembership(member)
		// A metadata pseudostate is no substate, however the usage carrying
		// it is spelled.
		if usage, ok := actual.(*ast.Usage); ok {
			if _, annotated := g.pseudostateKindOf(usage, scope); annotated {
				continue
			}
		}
		if isParallelRegionMember(actual) {
			return false
		}
	}
	return true
}

// stateScope returns the scope state's body was declared in, given the scope of
// the body that declares it. A state lowering synthesized from a usage or a bare
// substate declaration is keyed in the scope tree by that declaration.
func (g *StateGraph) stateScope(parent *symbols.Scope, state *ast.StateNode) *symbols.Scope {
	if scope := g.scopeOf[state]; scope != nil {
		return scope
	}
	decl := ast.Node(state)
	if origin, ok := g.declOf[state]; ok {
		decl = origin
	}
	return childScope(parent, decl)
}

// collectRegionStates collects the states an orthogonal region declares, records
// which region declares each of them, and assigns the region's pseudostates to
// the state that owns the region. parent is the state owning the region, nil for
// the machine's own regions.
//
// Region members reach here as a state node, a bare `state <name>;` substate or a
// state usage with a body, each of them possibly wrapped in a membership: a state
// missed here is a state no transition can name.
func collectRegionStates(graph *StateGraph, region *ast.StateRegion, parent *ast.StateNode, scope *symbols.Scope) error {
	graph.recordDeclaredIn(region, scope)
	for _, member := range region.States {
		var state *ast.StateNode
		switch n := unwrapMembership(member).(type) {
		case *ast.StateNode:
			state = n
		case *ast.SubstateMember:
			state = &ast.StateNode{Name: n.Name}
			state.NodeSpan = n.NodeSpan
			graph.declOf[state] = n
		case *ast.Usage:
			if kind, annotated := graph.pseudostateKindOf(n, scope); annotated {
				ps := pseudostateFromUsage(n, kind)
				graph.copyInherited(ps, n, scope)
				graph.addPseudostate(ps, scope)
				graph.PseudostateRegion[ps] = region
				if parent != nil {
					graph.PseudostateOwner[ps] = parent
				}
				continue
			}
			if IsTerminateUsage(n) {
				graph.addTerminate(n, scope, parent, region)
			}
			if n.Kind != ast.UsageState {
				continue
			}
			built, err := stateNodeFromUsage(graph, n, scope)
			if err != nil {
				return err
			}
			state = built
		case *ast.PseudostateNode:
			graph.addPseudostate(n, scope)
			graph.PseudostateRegion[n] = region
			if parent != nil {
				graph.PseudostateOwner[n] = parent
			}
			continue
		default:
			continue
		}

		if err := collectStates(graph, state, parent, graph.stateScope(scope, state)); err != nil {
			return err
		}
		graph.RegionOf[state] = region
	}
	return nil
}

// stateMachineIsParallel reports whether a state definition or usage marks its
// direct substates as orthogonal regions.
func stateMachineIsParallel(decl ast.Node) bool {
	switch n := decl.(type) {
	case *ast.Definition:
		return n.IsParallel
	case *ast.Usage:
		return n.IsParallel
	default:
		return false
	}
}

// isParallelRegionMember reports whether a direct parallel-body member supplies
// one region; each such substate contributes its own body as region contents.
func isParallelRegionMember(member ast.Node) bool {
	switch n := member.(type) {
	case *ast.StateNode, *ast.SubstateMember:
		return true
	case *ast.Usage:
		return n.Kind == ast.UsageState
	default:
		return false
	}
}

// parallelOwnedMember reports whether a parallel state may own a member itself
// rather than contribute it to a region: its behaviors, the
// pseudostates its regions branch through, the edges between them, a metadata
// usage or prefix annotation annotating it, and a definition written in its
// body, which declares a type rather than a region.
func parallelOwnedMember(member ast.Node) bool {
	switch n := member.(type) {
	case *ast.Comment, *ast.Documentation, *ast.TextualRepresentation,
		*ast.PrefixMetadata,
		*ast.EntryMember, *ast.DoMember, *ast.ExitMember,
		*ast.PseudostateNode,
		*ast.SuccessionEdge, *ast.TransitionEdge, *ast.TransitionMember,
		*ast.Definition, *ast.Package, *ast.ErrorNode:
		return true
	case *ast.Usage:
		switch n.Kind {
		case ast.UsageAttribute, ast.UsageItem, ast.UsagePort, ast.UsageSuccession, ast.UsageMetadata,
			ast.UsageView, ast.UsageViewpoint, ast.UsageRendering, ast.UsageViewRendering:
			return true
		}
		return IsTerminateUsage(n)
	}
	return false
}

// parallelRegions synthesizes the regions represented by direct substates of a
// parallel body and lowers each substate body into the existing region IR.
func (g *StateGraph) parallelRegions(members []inheritedMember, parent *ast.StateNode) ([]*ast.StateRegion, error) {
	regions := make([]*ast.StateRegion, 0)
	for _, member := range members {
		actual := unwrapMembership(member.node)
		// A metadata pseudostate is owned by the parallel state itself; it is
		// no region however the usage is spelled.
		if usage, ok := actual.(*ast.Usage); ok {
			if _, annotated := g.pseudostateKindOf(usage, member.scope); annotated {
				continue
			}
		}
		// Only state substates become regions; the members a parallel state may own
		// itself are collected with the rest of its body.
		if !isParallelRegionMember(actual) {
			if !parallelOwnedMember(actual) {
				return nil, fmt.Errorf("%w: parallel state body contains unsupported member %s; a parallel state's direct substates are its orthogonal regions",
					ErrUnsupportedStateContent, DescribeMember(actual))
			}
			continue
		}

		wrapper, err := parallelRegionState(g, actual, member.scope)
		if err != nil {
			return nil, err
		}
		region := &ast.StateRegion{
			NodeBase: ast.NodeBase{NodeSpan: actual.Span()},
			Name:     wrapper.Name,
			States:   regionBody(g, wrapper, actual),
		}
		g.regionDecl[region] = actual
		g.recordDeclaredIn(region, member.scope)
		g.HiddenRegionOf[wrapper] = region
		g.RegionState[region] = wrapper
		before := len(g.States)
		if err := collectGraphOnlyState(g, wrapper, parent, g.stateScope(member.scope, wrapper)); err != nil {
			return nil, err
		}
		for _, state := range g.States[before:] {
			if g.ParentState[state] == wrapper {
				g.RegionOf[state] = region
			}
		}
		regions = append(regions, region)
	}
	return regions, nil
}

// machineState is the graph-only root state carrying the machine's own entry,
// do and exit behaviors: those its body states, or else those it inherits.
func (g *StateGraph) machineState(decl ast.Node, inherited []inheritedMember, members []ast.Node, scope *symbols.Scope) *ast.StateNode {
	inheritedNodes := make([]ast.Node, 0, len(inherited))
	for _, member := range inherited {
		inheritedNodes = append(inheritedNodes, member.node)
		g.recordBehaviorScope(member.node, member.scope)
	}
	state := parallelMachineState(decl, members)
	_ = redeclare(state, parallelMachineState(decl, inheritedNodes), state)
	g.StateScopes[state] = scope
	g.Behaviors[state] = g.lowerStateBehaviors(state, scope)
	return state
}

// recordBehaviorScope records the scope an inherited entry, do or exit member's
// actions were declared in.
func (g *StateGraph) recordBehaviorScope(member ast.Node, scope *symbols.Scope) {
	switch m := unwrapMembership(member).(type) {
	case *ast.EntryMember:
		g.behaviorsIn(m.Actions, scope)
	case *ast.DoMember:
		g.behaviorsIn(m.Actions, scope)
	case *ast.ExitMember:
		g.behaviorsIn(m.Actions, scope)
	}
}

// parallelMachineState preserves behaviors owned by the parallel state itself.
func parallelMachineState(decl ast.Node, members []ast.Node) *ast.StateNode {
	state := &ast.StateNode{NodeBase: ast.NodeBase{NodeSpan: decl.Span()}}
	switch n := decl.(type) {
	case *ast.Usage:
		state.Name, _ = ast.EffectiveName(n)
	case *ast.Definition:
		state.Name = n.Ident.Name
	}
	for _, member := range members {
		switch n := unwrapMembership(member).(type) {
		case *ast.EntryMember:
			state.Entry = append(state.Entry, n.Actions...)
		case *ast.DoMember:
			state.Do = append(state.Do, n.Actions...)
		case *ast.ExitMember:
			state.Exit = append(state.Exit, n.Actions...)
		}
	}
	return state
}

// parallelRegionState creates the graph state for a direct substate that owns
// a synthesized region, preserving its behaviors and the content it inherits from the definition typing it.
func parallelRegionState(graph *StateGraph, member ast.Node, scope *symbols.Scope) (*ast.StateNode, error) {
	switch n := member.(type) {
	case *ast.Usage:
		return stateNodeFromUsage(graph, n, scope)
	case *ast.StateNode:
		return n, nil
	case *ast.SubstateMember:
		state := &ast.StateNode{
			NodeBase: ast.NodeBase{NodeSpan: n.NodeSpan},
			Name:     n.Name,
		}
		graph.declOf[state] = n
		return state, nil
	default:
		return &ast.StateNode{}, nil
	}
}

// regionBody is the body a direct substate contributes to its synthesized
// region: what it declares itself, and what it inherits.
func regionBody(graph *StateGraph, wrapper *ast.StateNode, member ast.Node) []ast.Node {
	if body, ok := graph.bodyOf[wrapper]; ok {
		nodes := make([]ast.Node, 0, len(body))
		for _, m := range body {
			nodes = append(nodes, m.node)
		}
		return nodes
	}
	_, body := parallelRegionBody(member)
	return body
}

// parallelRegionBody returns the name and body a direct substate contributes to
// its synthesized region.
func parallelRegionBody(member ast.Node) (string, []ast.Node) {
	switch n := member.(type) {
	case *ast.Usage:
		name, _ := ast.EffectiveName(n)
		return name, n.Members
	case *ast.StateNode:
		body := make([]ast.Node, 0, len(n.Entry)+len(n.Do)+len(n.Exit)+len(n.Substates)+len(n.Regions))
		body = append(body, n.Entry...)
		body = append(body, n.Do...)
		body = append(body, n.Exit...)
		body = append(body, n.Substates...)
		for _, region := range n.Regions {
			body = append(body, region)
		}
		return n.Name, body
	case *ast.SubstateMember:
		return n.Name, nil
	default:
		return "", nil
	}
}

// regionScope uses the source substate scope for synthesized regions and the
// region's own scope for regions written with the extension syntax.
func (g *StateGraph) regionScope(scope *symbols.Scope, region *ast.StateRegion) *symbols.Scope {
	if inherited := g.regionScopeOf[region]; inherited != nil {
		return inherited
	}
	if decl := g.RegionDeclOf(region); decl != region {
		return childScope(scope, decl)
	}
	return childScope(scope, region)
}

// endpointVertex is the vertex a succession's or a marker's endpoint names, by
// the resolution a transition's endpoints get; nil when it names a non-vertex.
func (g *StateGraph) endpointVertex(scope *symbols.Scope, target ast.Node) (ast.Node, error) {
	node, err := g.vertex(scope, target)
	if unresolved := (*UnresolvedEndpointError)(nil); errors.As(err, &unresolved) {
		return nil, err
	}
	if err != nil {
		return nil, nil
	}
	return node, nil
}

// addVertex records the graph node standing for a state, and for the
// declaration it was built from, which is what an endpoint resolves to.
func (g *StateGraph) addVertex(state *ast.StateNode) {
	g.putVertex(state, state)
	if decl, ok := g.declOf[state]; ok {
		g.putVertex(decl, state)
	}
}

// recordDecl records which state a body declaration was lowered into, the state
// itself included, since a hand-built graph declares no separate node.
func (g *StateGraph) recordDecl(state *ast.StateNode) {
	g.putStateDecl(state, state)
	if decl, ok := g.declOf[state]; ok {
		g.putStateDecl(decl, state)
	}
}

// addPseudostate records a pseudostate as a vertex of the graph, declared in
// scope unless inheritance already recorded the general's body it was written in.
func (g *StateGraph) addPseudostate(ps *ast.PseudostateNode, scope *symbols.Scope) {
	g.Pseudostates = append(g.Pseudostates, ps)
	g.putCopiedVertex(ps)
	if g.declaredIn[ps] == nil {
		g.recordDeclaredIn(ps, scope)
	}
}

// putCopiedVertex records a vertex under itself and, for the copy of an inherited
// declaration, under that declaration, so an inherited transition reaches the copy.
func (g *StateGraph) putCopiedVertex(node ast.Node) {
	g.putVertex(node, node)
	if decl, ok := g.copiedFrom[node]; ok {
		g.putVertex(decl, node)
	}
}

// copyInherited records that copied stands for decl, a pseudostate or terminate
// action a state usage inherits, declared in the scope of the body writing decl.
func (g *StateGraph) copyInherited(copied, decl ast.Node, scope *symbols.Scope) {
	g.copiedFrom[copied] = decl
	g.recordDeclaredIn(copied, scope)
}

// IsTerminateUsage reports a terminate action usage (`action stop terminate;`),
// which a state body declares as a vertex a transition may end at.
func IsTerminateUsage(node ast.Node) bool {
	usage, ok := node.(*ast.Usage)
	return ok && usage.Kind == ast.UsageAction && usage.IsTerminate
}

// addTerminate records a terminate action usage declared in scope as a vertex of
// the graph, owned by the composite state declaring it, nil for the machine; body
// is the machine body, state or region it is written in, whose completion a
// usage naming an occurrence hands the transition on to.
func (g *StateGraph) addTerminate(usage *ast.Usage, scope *symbols.Scope, owner *ast.StateNode, body ast.Node) {
	g.Terminates = append(g.Terminates, usage)
	g.putCopiedVertex(usage)
	if g.declaredIn[usage] == nil {
		g.recordDeclaredIn(usage, scope)
	}
	if owner != nil {
		g.TerminateOwner[usage] = owner
	}
	if TerminatedOccurrence(usage) != nil {
		declared := g.declaredIn[usage]
		g.TerminateBehaviors[usage] = terminateBehavior(usage, declared, owner, g.resolver, g.Exprs)
		g.TerminateCompletion[usage] = g.completion(body, declared, usage.Span())
	}
}

// recordDeclaredIn records the scope of the body a declaration was written in.
func (g *StateGraph) recordDeclaredIn(decl ast.Node, scope *symbols.Scope) {
	if decl == nil || scope == nil {
		return
	}
	if g.declaredIn == nil {
		g.declaredIn = make(map[ast.Node]*symbols.Scope)
	}
	g.declaredIn[decl] = scope
}

// addTransition records a lowered transition among those leaving its source.
func (g *StateGraph) addTransition(trans *Transition) {
	g.Transitions[trans.Source] = append(g.Transitions[trans.Source], trans)
	g.recordDeclaredIn(trans.Decl, trans.Scope)
}

// DocOf is the document a declaration of the graph was written in: the general's
// where inherited, else the machine's own; "" outside any document.
func (g *StateGraph) DocOf(decl ast.Node) string {
	var scope *symbols.Scope
	switch n := decl.(type) {
	case *ast.StateNode:
		scope = g.StateScopes[n]
	case nil:
	default:
		scope = g.declaredIn[decl]
	}
	if scope == nil {
		scope = g.Scope
	}
	return symbols.DocNameOf(scope)
}

// vertex is the graph node the endpoint resolves to. One naming nothing is an
// UnresolvedEndpointError (KerML 8.2.3.5); `done` and a non-vertex yield nil.
func (g *StateGraph) vertex(scope *symbols.Scope, target ast.Node) (ast.Node, error) {
	if isNilEndpoint(target) {
		return nil, fmt.Errorf("transition endpoint names nothing")
	}
	decl, ok := g.endpoints.Endpoint(scope, target)
	if !ok {
		if !isDoneEndpoint(target) && !g.endpoints.EndpointNames(scope, target) {
			return nil, &UnresolvedEndpointError{Endpoint: target}
		}
		return nil, nil
	}
	node, ok := g.vertexFor(scope, target, decl)
	if !ok {
		return nil, fmt.Errorf(NotAVertexFormat, EndpointText(target), VertexKind(decl))
	}
	return node, nil
}

// StateNamed is the state a name or feature chain written in scope (nil: the
// machine's own) names, as a transition endpoint would name it.
func (g *StateGraph) StateNamed(scope *symbols.Scope, target ast.Node) (*ast.StateNode, bool) {
	if g == nil || g.endpoints == nil || isNilEndpoint(target) {
		return nil, false
	}
	if scope == nil {
		scope = g.Scope
	}
	decl, ok := g.endpoints.Endpoint(scope, target)
	if !ok {
		return nil, false
	}
	node, ok := g.vertexFor(scope, target, decl)
	if !ok {
		return nil, false
	}
	state, ok := node.(*ast.StateNode)
	return state, ok && state != nil
}

// isNilEndpoint reports an endpoint that is no node at all, a typed nil included.
func isNilEndpoint(target ast.Node) bool {
	switch t := target.(type) {
	case nil:
		return true
	case *ast.QualifiedName:
		return t == nil
	case *ast.FeatureChainExpr:
		return t == nil
	case *ast.FeatureReference:
		return t == nil
	}
	return false
}

// vertexFor is the graph node an endpoint names. An endpoint reaching into
// content a state inherits (`nested.i1`, `nested::i1`) names that state's own
// copy of the declaration, held by its materialization rather than the machine.
func (g *StateGraph) vertexFor(scope *symbols.Scope, target, decl ast.Node) (ast.Node, bool) {
	if node, ok := g.findVertex(decl); ok {
		return node, true
	}
	prefix := endpointPrefix(target)
	if prefix == nil {
		return nil, false
	}
	ownerDecl, ok := g.endpoints.Endpoint(scope, prefix)
	if !ok {
		return nil, false
	}
	ownerNode, ok := g.vertexFor(scope, prefix, ownerDecl)
	if !ok {
		return nil, false
	}
	ownerState, ok := ownerNode.(*ast.StateNode)
	if !ok {
		return nil, false
	}
	inst := g.instanceOf[ownerState]
	if inst == nil {
		return nil, false
	}
	node, ok := inst.vertexOf[decl]
	return node, ok
}

// UnresolvedEndpointError marks a transition or succession endpoint that names
// no element from the namespace it is written in (KerML 8.2.3.5).
type UnresolvedEndpointError struct {
	Endpoint ast.Node
}

func (e *UnresolvedEndpointError) Error() string {
	return "unresolved transition endpoint " + EndpointText(e.Endpoint)
}

// NotAVertexFormat reports an endpoint naming an element outside the machine's
// vertices, shared by the check reporting it and the lowering backstopping it.
const NotAVertexFormat = "transition endpoint %s names a %s that is not a vertex of this state machine"

// VertexKind names what an endpoint reached in modelling terms, for a message a
// modeller reads.
func VertexKind(decl ast.Node) string {
	if IsTerminateUsage(decl) {
		return "terminate action"
	}
	switch decl.(type) {
	case *ast.StateNode, *ast.SubstateMember, *ast.Usage:
		return "state"
	case *ast.PseudostateNode:
		return "pseudostate"
	case *ast.InitialNode:
		return "start marker"
	case *ast.FinalNode:
		return "end marker"
	}
	return "element"
}

// EndpointText renders an endpoint as written (`c::c1`, `c.c1`), for a message about it.
func EndpointText(target ast.Node) string {
	switch t := target.(type) {
	case *ast.FeatureChainExpr:
		return EndpointText(t.Operand) + "." + EndpointText(t.Member)
	case *ast.FeatureReference:
		return EndpointText(t.Name)
	case *ast.QualifiedName:
		return ast.QualifiedNameText(t)
	}
	return ""
}

// lowerTransitionEdge converts a TransitionEdge (legacy) to a Transition. No
// document declares such an edge, so an endpoint naming no vertex reports here.
// scope is the scope the edge was declared in.
func lowerTransitionEdge(graph *StateGraph, edge *ast.TransitionEdge, owner ast.Node, scope *symbols.Scope) (*Transition, error) {
	source, err := graph.vertex(scope, edge.Source)
	if err != nil {
		return nil, err
	}
	if source == nil {
		return nil, fmt.Errorf("transition edge references undefined source state %s", EndpointText(edge.Source))
	}
	target, err := graph.targetVertex(scope, edge.Target, owner)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, fmt.Errorf("transition edge references undefined target state %s", EndpointText(edge.Target))
	}

	trans := &Transition{
		Decl:      edge,
		Source:    source,
		Target:    target,
		Owner:     graph.declaringState(owner),
		Trigger:   edge.Trigger,
		Accepted:  AcceptedNames(edge.Trigger),
		Guard:     edge.Guard,
		Effect:    LowerBehaviors(edge.Effect, nil, scope, graph.resolver, graph.Exprs),
		Scope:     scope,
		BodyScope: scope,
	}
	trans.GroupKey = triggerKey(trans, graph.resolver)
	return trans, nil
}

// lowerTransitionMember converts a TransitionMember (parser output) to a Transition.
// body is the ordered body it was written in; a sourceless one leaves the member before it.
// scope is the scope the transition was declared in.
func lowerTransitionMember(graph *StateGraph, member *ast.TransitionMember, body []ast.Node, owner ast.Node, scope *symbols.Scope) (*Transition, error) {
	var source ast.Node
	if member.Source == nil {
		decl, err := ImplicitSource(body, member)
		if err != nil {
			return nil, err
		}
		vertex, ok := graph.findVertex(decl)
		if !ok || !IsStateSource(vertex) {
			state := graph.findStateDecl(decl)
			return nil, &TransitionSourceError{Source: decl, Region: state != nil && graph.HiddenRegionOf[state] != nil}
		}
		source = vertex
	} else {
		vertex, err := graph.vertex(scope, member.Source)
		if err != nil || vertex == nil {
			return nil, err
		}
		source = vertex
	}

	// A transition the parser could not read a target from names no edge.
	if member.Target == nil {
		return nil, fmt.Errorf("transition %s names no target", orAnonymous(member.Name))
	}

	target, err := graph.targetVertex(scope, member.Target, owner)
	if err != nil || target == nil {
		return nil, err
	}

	// A trigger's parameters are members of a scope of the transition's own, which
	// its guard and effect resolve in (symbols/bodyscopes.go).
	bodyScope := symbols.TriggerScope(scope, member)
	probability, err := (&probabilityReader{resolver: graph.resolver, scope: scope}).read(member.Members)
	if err != nil {
		return nil, err
	}
	via, viaSelf := ViaPortPath(member.Via)
	trigger := classifyTrigger(member.Trigger, bodyScope, graph.resolver)
	trans := &Transition{
		Name:        member.Name,
		Decl:        member,
		Source:      source,
		Target:      target,
		Owner:       graph.declaringState(owner),
		Trigger:     trigger,
		Accepted:    AcceptedNames(trigger),
		Guard:       member.Guard,
		Effect:      transitionEffects(member, bodyScope, graph.resolver, graph.Exprs),
		Via:         via,
		ViaSelf:     viaSelf,
		Scope:       scope,
		BodyScope:   bodyScope,
		Probability: probability,
	}
	trans.GroupKey = triggerKey(trans, graph.resolver)
	return trans, nil
}

// transitionEffects are the behaviors a transition performs: those written with
// `do`, then the steps its body states (SysML.xtext:1863, where TransitionUsage
// ends in ActionBody). The body's steps are one block, the transition's own.
func transitionEffects(member *ast.TransitionMember, scope *symbols.Scope, resolver *resolve.Resolver, exprs *ExprTable) []StateBehavior {
	effects := LowerBehaviors(member.Effect, nil, scope, resolver, exprs)
	body := LowerBehaviors(BodyStatementMembers(member.Members), member, scope, resolver, exprs)
	return append(effects, body...)
}

// isEntrySubaction reports whether member is the entry subaction of the body a
// succession was written in.
func isEntrySubaction(member ast.Node) bool {
	_, ok := unwrapMembership(member).(*ast.EntryMember)
	return ok
}

// startsAt records the state a bare completion transition out of the body's entry
// action, or out of the `start` shot its state inherits (`first start then off;`),
// starts the machine in, as `entry; then off;` does, and reports whether it did.
// guard is the condition a `transition initial if c then off;` chooses it under,
// and effect the transition whose `do` and body are performed as the machine starts,
// nil for none.
func (g *StateGraph) startsAt(decl, guard ast.Node, body transitionBody, source, target ast.Node, effect *ast.TransitionMember) (bool, error) {
	if isNilEndpoint(source) || isNilEndpoint(target) {
		return false, nil
	}
	entry, ok := g.endpoints.Endpoint(body.scope, source)
	if !ok {
		return false, nil
	}
	if !ast.IsEntryAction(ast.EntryActions(body.members), entry) &&
		!ast.IsEntryAction(ast.StateEntryActions(body.containingState), entry) &&
		!g.startShot(source, entry) {
		return false, nil
	}
	vertex, err := g.targetVertex(body.scope, target, body.owner)
	if err != nil || vertex == nil {
		return false, err
	}
	entryTransition := &EntryTransition{Decl: decl, Guard: guard, Scope: body.scope}
	if effect != nil {
		scope := symbols.TriggerScope(body.scope, effect)
		if effects := transitionEffects(effect, scope, g.resolver, g.Exprs); len(effects) > 0 {
			entryTransition.Scope, entryTransition.Effect = scope, effects
		}
	}
	if err := addEntryTransitionTarget(g, entryTransition, vertex, body.entryOwner, body.scope); err != nil {
		return false, err
	}
	return true, nil
}

// AcceptedNames lists the names a classified trigger binds when it fires: the
// payload an accept declares, or a call trigger's parameters, in order.
func AcceptedNames(trigger ast.Node) []string {
	switch t := trigger.(type) {
	case *ast.AcceptEvent:
		if t.Payload == nil || !t.Payload.Ident.HasName() {
			return nil
		}
		return []string{t.Payload.Ident.Name}
	case *ast.CallEvent:
		if len(t.Parameters) == 0 {
			return nil
		}
		names := make([]string, len(t.Parameters))
		for i, p := range t.Parameters {
			names[i] = p.Text
		}
		return names
	}
	return nil
}

// classifyTrigger converts a raw trigger expression into a typed TriggerEvent.
// Classification rules (syntactic/structural):
// - nil → nil (completion transition)
// - *ast.TimeEvent → keep as-is (already typed from hand-built tests)
// - *ast.ChangeEvent → keep as-is
// - *ast.AcceptEvent → keep as-is
// - *ast.CallEvent → keep as-is
// - Payload Usage → AcceptEvent{SignalType: typingTarget(payload), Payload: payload}
// - QualifiedName (from `when <name>`) → injected signal
// - Expression with operators → ChangeEvent{Condition: expr} (guard-like condition)
//
// Payload typing and resolution come from the AST and resolver; the `when`
// spelling retains its injected-signal interpretation.
func classifyTrigger(trigger ast.Node, scope *symbols.Scope, resolver *resolve.Resolver) ast.Node {
	if trigger == nil {
		return nil
	}

	// Already typed events pass through
	switch trigger.(type) {
	case *ast.TimeEvent, *ast.ChangeEvent, *ast.AcceptEvent, *ast.CallEvent:
		return trigger
	}

	// A payload parameter: the accept states the occurrence it takes as a
	// parameter declaration — by its type (`accept msg : Warning`), by the event
	// it subsets (`accept :> shutDown`) — or carries a time or change event the
	// parameter was parsed with (`accept when x > 1`).
	if payload, ok := trigger.(*ast.Usage); ok {
		if payload.Value != nil {
			return classifyTrigger(payloadTrigger(payload.Value, scope, resolver), scope, resolver)
		}
		return &ast.AcceptEvent{
			SignalType: typingTarget(payload),
			Subsets:    subsettingTarget(payload),
			Payload:    payload,
		}
	}

	// FeatureReference (bare name) → extract QualifiedName and treat as signal trigger
	if featureRef, ok := trigger.(*ast.FeatureReference); ok {
		return &ast.AcceptEvent{
			SignalType: featureRef.Name,
		}
	}

	// QualifiedName (bare name, though parser usually wraps in FeatureReference) → signal trigger
	if qname, ok := trigger.(*ast.QualifiedName); ok {
		return &ast.AcceptEvent{
			SignalType: qname,
		}
	}

	// Any other expression → change event (guard-like condition)
	return &ast.ChangeEvent{
		Condition: trigger,
	}
}

// payloadTrigger returns the event an accept payload's value states. The
// `when`, `at` and `after` forms are already events; a value invoking the
// library's TriggerWhen, TriggerAt or TriggerAfter is the same event written in
// full (SysML v2 §7.17.8: `accept : ChangeSignal = TriggerWhen({ c })`).
func payloadTrigger(value ast.Node, scope *symbols.Scope, resolver *resolve.Resolver) ast.Node {
	inv, ok := value.(*ast.InvocationExpr)
	if !ok || inv.Operand != nil || inv.Type == nil || len(inv.Args) != 1 || len(inv.NamedArgs) != 0 {
		return value
	}
	arg := inv.Args[0]
	switch libraryTrigger(inv.Type, scope, resolver) {
	case "TriggerWhen":
		// The condition is a bool parameter: a parameterless body expression
		// states it directly.
		if body, isBody := arg.(*ast.BodyExpr); isBody && len(body.Params) == 0 && len(body.Members) == 0 && body.Result != nil {
			arg = body.Result
		}
		evt := &ast.ChangeEvent{Condition: arg}
		evt.NodeSpan = inv.Span()
		return evt
	case "TriggerAt":
		evt := &ast.TimeEvent{Duration: arg, Absolute: true}
		evt.NodeSpan = inv.Span()
		return evt
	case "TriggerAfter":
		evt := &ast.TimeEvent{Duration: arg}
		evt.NodeSpan = inv.Span()
		return evt
	}
	return value
}

// libraryTrigger names the Triggers library function an invocation's type
// denotes from scope, "" for any other function: the one the resolver reaches
// where there is one, else the spelling (`TriggerWhen`, `Triggers::TriggerWhen`)
// taken at its word, as a model may shadow these names with functions of its own.
func libraryTrigger(qn *ast.QualifiedName, scope *symbols.Scope, resolver *resolve.Resolver) string {
	parts := qn.Parts
	if len(parts) == 0 {
		return ""
	}
	name := parts[len(parts)-1].Text
	switch name {
	case "TriggerWhen", "TriggerAt", "TriggerAfter":
	default:
		return ""
	}
	if resolver == nil || scope == nil {
		if len(parts) == 1 || len(parts) == 2 && parts[0].Text == "Triggers" {
			return name
		}
		return ""
	}
	sym, ok := resolver.ResolveQualified(scope, qn)
	if !ok || sym == nil {
		return ""
	}
	if target, isAlias := resolver.ResolveAliasTarget(sym); isAlias && target != nil {
		sym = target
	}
	if !resolver.Index().IsLibraryDocument(sym.DocName) || symbols.FQNOf(sym) != "Triggers::"+name {
		return ""
	}
	return name
}

// collectStateTransitions collects the transitions a state usage carries: those
// its own body declares and those it inherits, each lowered in the scope of the
// body that wrote it and against this usage's own vertices.
func collectStateTransitions(graph *StateGraph, usage *ast.Usage, owner ast.Node) error {
	state := graph.findStateDecl(usage)
	if state == nil {
		return nil
	}
	if inst := graph.instanceOf[state]; inst != nil {
		graph.push(inst)
		defer graph.pop()
	}
	for _, group := range groupMembers(graph.bodyOf[state]) {
		containing := group.owner
		if containing == nil {
			containing = usage
		}
		if err := collectGroupTransitions(graph, group, containing,
			graph.completionOwner(usage, owner), graph.entryOwner(state)); err != nil {
			return err
		}
	}
	return nil
}

// collectGroupTransitions lowers the transitions one body contributes to a state.
// A group without an owner is the state's own body, whose entry transitions
// replace the inherited ones.
func collectGroupTransitions(graph *StateGraph, group memberGroup, containingState, owner, entryOwner ast.Node) error {
	collect := func() error {
		return collectTransitions(graph, transitionBody{
			members:         group.nodes,
			containingState: containingState,
			owner:           owner,
			entryOwner:      entryOwner,
			scope:           group.scope,
		})
	}
	if group.owner != nil {
		return collect()
	}
	return graph.withOwnEntryTransitions(entryOwner, collect)
}

// transitionBody is one body whose transitions are collected, with the context
// its successions and transitions are lowered in.
type transitionBody struct {
	// members is the body in declaration order (a sourceless transition leaves
	// the member before it).
	members []ast.Node
	// containingState is the state whose body it is, nil at the top level.
	containingState ast.Node
	// owner is the region whose body members belongs to, which a transition
	// entering `done` completes; nil is the machine's own body.
	owner ast.Node
	// entryOwner is the body a transition out of the entry action starts, as
	// entryOwner names it.
	entryOwner ast.Node
	// scope is the scope the members were declared in, in which their endpoints
	// name the vertices they reach.
	scope *symbols.Scope
}

// collectTransitions recursively processes member lists to collect transitions.
// Handles top-level members and region members.
func collectTransitions(graph *StateGraph, body transitionBody) error {
	scope, owner := body.scope, body.owner

	for _, member := range body.members {
		var err error
		switch n := unwrapMembership(member).(type) {
		case *ast.Usage:
			err = collectUsageTransitions(graph, n, body)
		case *ast.SuccessionEdge:
			err = collectSuccessionEdge(graph, n, body)
		case *ast.TransitionEdge:
			// Legacy: explicit TransitionEdge nodes (from hand-built tests)
			var trans *Transition
			if trans, err = lowerTransitionEdge(graph, n, owner, scope); err == nil {
				graph.addTransition(trans)
			}
		case *ast.TransitionMember:
			err = collectTransitionMember(graph, n, body)
		case *ast.StateNode:
			err = collectStateNodeTransitions(graph, n, body)
		case *ast.StateRegion:
			// Regions are orthogonal: a transition in one names its vertices from
			// the region's own scope.
			err = collectTransitions(graph, transitionBody{
				members:    n.States,
				owner:      n,
				entryOwner: n,
				scope:      childScope(scope, n),
			})
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// addCompletion records the completion transition `source then target`
// declared by decl in scope, reading the weight its body may state.
func (graph *StateGraph) addCompletion(decl, source, target, owner ast.Node, scope *symbols.Scope) error {
	var members []ast.Node
	switch d := decl.(type) {
	case *ast.Usage:
		members = d.Members
	case *ast.SuccessionEdge:
		members = d.Members
	}
	probability, err := (&probabilityReader{resolver: graph.resolver, scope: scope}).read(members)
	if err != nil {
		return err
	}
	graph.addTransition(&Transition{
		Decl:        decl,
		Source:      source,
		Target:      target,
		Owner:       graph.declaringState(owner),
		Trigger:     nil, // Completion transition
		Guard:       nil,
		Effect:      nil,
		Scope:       scope,
		BodyScope:   scope,
		Probability: probability,
	})
	return nil
}

// collectUsageTransitions lowers a succession usage as a completion transition
// and a state usage's own transitions.
func collectUsageTransitions(graph *StateGraph, n *ast.Usage, body transitionBody) error {
	scope, owner := body.scope, body.owner
	switch n.Kind {
	case ast.UsageSuccession:
		if len(n.ConnectorEnds) != 2 {
			return nil
		}
		// Connector-end targets name the source and target states, as a name
		// (`c::c1`) or a feature chain (`c.c1`).
		source := EndpointRef(connectorEndReference(n.ConnectorEnds[0]))
		target := EndpointRef(connectorEndReference(n.ConnectorEnds[1]))
		if source == nil || target == nil {
			return nil
		}
		sourceVertex, err := graph.endpointVertex(scope, source)
		if err != nil {
			return err
		}
		targetVertex, err := graph.succeedingVertex(scope, target, owner)
		if err != nil {
			return err
		}

		// `succession first begin then off;` out of a named entry action names the
		// state the machine starts in, not an edge (SysML 7.19.3).
		if sourceVertex == nil {
			starts, err := graph.startsAt(n, nil, body, source, target, nil)
			if err != nil || starts {
				return err
			}
		}
		if sourceVertex != nil && targetVertex != nil {
			return graph.addCompletion(n, sourceVertex, targetVertex, body.owner, scope)
		}
	case ast.UsageState:
		// A state usage carries the transitions its own body declares and
		// those the definition typing it declares, each lowered in the body
		// that wrote it and against this usage's own vertices.
		return collectStateTransitions(graph, n, owner)
	}
	return nil
}

// collectSuccessionEdge lowers `source then target;`: a completion transition,
// or the body's starting state when the source is its entry action.
func collectSuccessionEdge(graph *StateGraph, n *ast.SuccessionEdge, body transitionBody) error {
	scope, owner, entryOwner := body.scope, body.owner, body.entryOwner
	sourceVertex, err := graph.endpointVertex(scope, n.Source)
	if err != nil {
		return err
	}
	targetVertex, err := graph.succeedingVertex(scope, n.Target, owner)
	if err != nil {
		return err
	}

	// `entry; then off;` — a succession out of the body's own entry
	// subaction names the state it starts in (SysML 7.19.3), the same as
	// a named entry action with a succession out of it does.
	if sourceVertex == nil && isEntrySubaction(n.SourceMember) && targetVertex != nil {
		return addEntryTransitionTarget(graph, &EntryTransition{Decl: n, Scope: scope}, targetVertex, entryOwner, scope)
	}

	if sourceVertex == nil {
		starts, err := graph.startsAt(n, nil, body, n.Source, n.Target, nil)
		if err != nil || starts {
			return err
		}
	}

	if sourceVertex != nil && targetVertex != nil {
		return graph.addCompletion(n, sourceVertex, targetVertex, body.owner, scope)
	}
	return nil
}

// collectTransitionMember lowers a transition member: the body's starting
// state when it leaves the entry action, otherwise an edge between vertices.
func collectTransitionMember(graph *StateGraph, n *ast.TransitionMember, body transitionBody) error {
	memberList, scope, owner, entryOwner := body.members, body.scope, body.owner, body.entryOwner
	if n.Source != nil && graph.entryActionSource(body, n.Source) {
		if n.Trigger != nil {
			return &EntryTransitionShapeError{Transition: n}
		}
		if n.Target == nil {
			return fmt.Errorf("transition %s names no target", orAnonymous(n.Name))
		}
		target, err := graph.targetVertex(scope, n.Target, owner)
		if err != nil || target == nil {
			return err
		}
		entryScope := symbols.TriggerScope(scope, n)
		entry := &EntryTransition{Decl: n, Guard: n.Guard, Effect: transitionEffects(n, entryScope, graph.resolver, graph.Exprs), Scope: entryScope}
		return addEntryTransitionTarget(graph, entry, target, entryOwner, scope)
	}
	// `transition initial then off;` out of the entry action names the
	// state the machine starts in, not an edge between two vertices.
	if n.Trigger == nil {
		starts, err := graph.startsAt(n, n.Guard, body, n.Source, n.Target, n)
		if err != nil || starts {
			return err
		}
	}
	// `entry; if c then off;` out of the entry subaction chooses the state the
	// body starts in by its guard.
	if n.Source == nil {
		if source := ast.ImplicitTransitionSource(memberList, n); source != nil && IsEntryTransition(source) {
			return lowerEntryTransition(graph, n, owner, entryOwner, scope)
		}
	}
	trans, err := lowerTransitionMember(graph, n, memberList, owner, scope)
	if err != nil {
		return err
	}
	// An endpoint naming no vertex was reported by name resolution.
	if trans == nil {
		return nil
	}
	graph.addTransition(trans)
	return nil
}

func (g *StateGraph) entryActionSource(body transitionBody, source ast.Node) bool {
	entry, ok := g.endpoints.Endpoint(body.scope, source)
	if !ok {
		return false
	}
	return ast.IsEntryAction(ast.EntryActions(body.members), entry) ||
		ast.IsEntryAction(ast.StateEntryActions(body.containingState), entry)
}

// collectStateNodeTransitions collects the transitions within a state's
// substates and its own regions.
func collectStateNodeTransitions(graph *StateGraph, n *ast.StateNode, body transitionBody) error {
	stateScope := graph.StateScopes[n]
	if stateScope == nil {
		stateScope = graph.stateScope(body.scope, n)
	}
	if err := collectTransitions(graph, transitionBody{
		members:         n.Substates,
		containingState: n,
		owner:           graph.completionOwner(n, body.owner),
		entryOwner:      graph.entryOwner(n),
		scope:           stateScope,
	}); err != nil {
		return err
	}
	// The state's own regions carry successions of their own.
	for _, region := range n.Regions {
		if err := collectTransitions(graph, transitionBody{
			members: []ast.Node{region},
			owner:   body.owner,
			scope:   stateScope,
		}); err != nil {
			return err
		}
	}
	return nil
}

// lowerBehaviorFeatures records the directed parameters a state's action usage
// declares among its own members, as lowerFeatures does for an action graph's nodes.
func (g *StateGraph) lowerBehaviorFeatures(node ast.Node, scope *symbols.Scope) {
	usage, ok := node.(*ast.Usage)
	if !ok {
		return
	}
	body := childScope(scope, node)
	var features []Feature
	for _, member := range usage.Members {
		m, ok := unwrapMembership(member).(*ast.Usage)
		if !ok || m.Direction != ast.DirIn && m.Direction != ast.DirOut {
			continue
		}
		if feature, ok := declaredFeature(m, body); ok {
			features = append(features, feature)
		}
	}
	if len(features) == 0 {
		return
	}
	if g.Features == nil {
		g.Features = make(map[ast.Node][]Feature)
	}
	if _, recorded := g.Features[usage]; !recorded {
		g.featureOwners = append(g.featureOwners, usage)
	}
	g.Features[usage] = features
}
