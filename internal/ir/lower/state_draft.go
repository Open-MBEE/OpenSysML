package lower

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// machineDraft is a machine while lowering builds it, keyed by declaration because
// inheritance still copies and replaces vertices; seal files each table by id.
type machineDraft struct {
	// RunToCompletion contains effective RTC values for each state and the
	// machine under the nil key.
	RunToCompletion map[*ast.StateNode]RunToCompletion

	// StateScopes: state → the scope that state's body was declared in, which is
	// what the names in its entry, do and exit behaviors resolve against.
	StateScopes map[*ast.StateNode]*symbols.Scope

	// Behaviors: state → its lowered entry, do and exit behaviors. The executor
	// runs these rather than the state's AST members, so an inline action body is
	// executable statements by the time it is reached.
	Behaviors map[*ast.StateNode]*StateBehaviors

	// Parallel: state → its substates run in parallel, by its own `parallel` or
	// an inherited definition's.
	Parallel map[*ast.StateNode]bool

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

	// runToCompletionDecls records effective RTC declarations by body.
	runToCompletionDecls map[*ast.StateNode]map[string]runToCompletionDecl

	// States in the machine (flat list, includes nested)
	States []*ast.StateNode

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

	// scopeOf: state → the scope its declaration was written in, recorded where
	// the content came from a definition's body rather than the usage's.
	scopeOf map[*ast.StateNode]*symbols.Scope

	// regionScopeOf: region → the scope its declaration was written in, for a
	// region a usage inherits.
	regionScopeOf map[*ast.StateRegion]*symbols.Scope

	// copiedFrom: the copy of a pseudostate or terminate action a state usage
	// inherits → the declaration it was copied from, which endpoints resolve to.
	copiedFrom map[ast.Node]ast.Node

	// behaviorScope: entry, do or exit action → the scope it was declared in,
	// recorded where a state runs a behavior another body declares.
	behaviorScope map[ast.Node]*symbols.Scope

	// bodyOf: state → the members its content came from, inherited then its own.
	bodyOf map[*ast.StateNode][]inheritedMember

	// parallelState: state → whether its direct substates are orthogonal regions,
	// which the definition typing it may say as much as its own declaration.
	parallelState map[*ast.StateNode]bool
}

// newMachineDraft is the draft of an empty machine.
func newMachineDraft() *machineDraft {
	return &machineDraft{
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
		copiedFrom:           make(map[ast.Node]ast.Node),
		behaviorScope:        make(map[ast.Node]*symbols.Scope),
		bodyOf:               make(map[*ast.StateNode][]inheritedMember),
		parallelState:        make(map[*ast.StateNode]bool),
		completionOf:         make(map[ast.Node]*ast.StateNode),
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
		designatedInitials:   make(map[*ast.StateNode]bool),
		EntryTransitions:     make(map[ast.Node][]*EntryTransition),
		ForkPlans:            make(map[*ast.PseudostateNode]*ForkPlan),
		ForkEntered:          make(map[*ast.StateRegion][]*ast.PseudostateNode),
		JoinPlans:            make(map[*ast.PseudostateNode]*JoinPlan),
	}
}

// machineState is what a sealed machine records of one state, the machine state included.
type machineState struct {
	parent       program.StateID
	region       program.RegionID
	hiddenRegion program.RegionID
	regions      []program.RegionID
	hidden       bool
	parallel     bool
	completing   bool
	initial      bool
	scope        *symbols.Scope
	behaviors    *StateBehaviors
	attributes   []Attribute
	rtc          RunToCompletion
	transitions  []*Transition
	entries      []*EntryTransition
	// decl is the declaration the state was built from, nil for a state written as one.
	decl ast.Node
	// inherited: a declaration the state inherits → the vertex it lowered into.
	inherited map[ast.Node]program.VertexRef
}

// machineRegion is what a sealed machine records of one region.
type machineRegion struct {
	owner   program.StateID
	initial program.StateID
	state   program.StateID
	forks   []program.PseudoID
	entries []*EntryTransition
	// decl is the direct substate supplying the region's body, nil for a region written as one.
	decl ast.Node
}

// machinePseudo is what a sealed machine records of one pseudostate.
type machinePseudo struct {
	owner       program.StateID
	region      program.RegionID
	fork        *ForkPlan
	join        *JoinPlan
	transitions []*Transition
}

// machineTerminate is what a sealed machine records of one terminate action.
type machineTerminate struct {
	usage       *ast.Usage
	owner       program.StateID
	behavior    *StateBehavior
	completion  program.StateID
	transitions []*Transition
}

// seal files the draft's tables by the ids the graph assigned, after which the graph
// answers from them alone.
func (g *StateGraph) seal() {
	d := g.draft
	g.machine = d.Machine
	g.states = make([]machineState, int(g.machineID)+1)
	for id := program.StateID(1); id <= g.machineID; id++ {
		state := g.StateOf(id)
		if state == nil {
			continue
		}
		g.states[id] = machineState{
			parent:       g.StateIDOf(d.ParentState[state]),
			region:       g.regionIDOf[d.RegionOf[state]],
			hiddenRegion: g.regionIDOf[d.HiddenRegionOf[state]],
			regions:      g.regionIDs(d.CompositeStates[state]),
			hidden:       d.HiddenStates[state],
			parallel:     d.Parallel[state],
			completing:   d.completing[state],
			initial:      d.designatedInitials[state],
			scope:        d.StateScopes[state],
			behaviors:    d.Behaviors[state],
			attributes:   d.StateAttributes[state],
			rtc:          d.RunToCompletion[state],
			transitions:  d.Transitions[state],
			entries:      d.EntryTransitions[state],
			decl:         d.declOf[state],
		}
		if inst := d.instanceOf[state]; inst != nil {
			g.states[id].inherited = g.vertexRefsOf(inst.vertexOf)
		}
	}
	g.regions = make([]machineRegion, len(g.Provenance.regions))
	for i := 1; i < len(g.regions); i++ {
		region := g.Provenance.regions[i]
		g.regions[i] = machineRegion{
			owner:   g.StateIDOf(d.RegionOwner[region]),
			initial: g.StateIDOf(d.RegionInitials[region]),
			state:   g.StateIDOf(d.RegionState[region]),
			forks:   g.pseudoIDs(d.ForkEntered[region]),
			entries: d.EntryTransitions[region],
			decl:    d.regionDecl[region],
		}
	}
	g.pseudos = make([]machinePseudo, len(g.Provenance.pseudos))
	for i := 1; i < len(g.pseudos); i++ {
		ps := g.Provenance.pseudos[i]
		g.pseudos[i] = machinePseudo{
			owner:       g.StateIDOf(d.PseudostateOwner[ps]),
			region:      g.regionIDOf[d.PseudostateRegion[ps]],
			fork:        d.ForkPlans[ps],
			join:        d.JoinPlans[ps],
			transitions: d.Transitions[ps],
		}
	}
	g.terminates = make([]machineTerminate, len(d.Terminates))
	for i, usage := range d.Terminates {
		rec := machineTerminate{
			usage:       usage,
			owner:       g.StateIDOf(d.TerminateOwner[usage]),
			completion:  g.StateIDOf(d.TerminateCompletion[usage]),
			transitions: d.Transitions[usage],
		}
		if behavior, named := d.TerminateBehaviors[usage]; named {
			rec.behavior = &behavior
		}
		g.terminates[i] = rec
	}
	g.stateOrder = g.stateIDs(d.States)
	g.pseudoOrder = g.pseudoIDs(d.Pseudostates)
	g.compositeOrder = g.stateIDs(d.CompositeStateOrder)
	g.topRegions = g.regionIDs(d.TopRegions)
	g.initial = g.StateIDOf(d.Initial)
	g.bodyEntries = d.EntryTransitions[nil]
	g.machineRTC = d.RunToCompletion[nil]
	g.features = d.Features
	g.vertexRefs = g.vertexRefsOf(d.vertexOf)
	g.draft = nil
	g.numberBehaviors()
}

// state is what the machine records of the state behind id, an empty record for an
// id naming none; shared, not to be modified.
func (g *StateGraph) state(id program.StateID) *machineState {
	if g == nil || id == 0 || int(id) >= len(g.states) {
		return &machineState{}
	}
	return &g.states[id]
}

// region is what the machine records of the region behind id, an empty record for none.
func (g *StateGraph) region(id program.RegionID) *machineRegion {
	if g == nil || id == 0 || int(id) >= len(g.regions) {
		return &machineRegion{}
	}
	return &g.regions[id]
}

// pseudo is what the machine records of the pseudostate behind id, an empty record for none.
func (g *StateGraph) pseudo(id program.PseudoID) *machinePseudo {
	if g == nil || id == 0 || int(id) >= len(g.pseudos) {
		return &machinePseudo{}
	}
	return &g.pseudos[id]
}

// terminate is what the machine records of the terminate action usage, an empty record for none.
func (g *StateGraph) terminate(usage *ast.Usage) *machineTerminate {
	if i := g.terminateIndex(usage); i >= 0 {
		return &g.terminates[i]
	}
	return &machineTerminate{}
}

// The accessors below answer by declaration, from the draft until the machine is sealed.

func (g *StateGraph) machineNode() *ast.StateNode {
	if g.draft != nil {
		return g.draft.Machine
	}
	return g.machine
}

func (g *StateGraph) stateDecls() []*ast.StateNode {
	if g.draft != nil {
		return g.draft.States
	}
	return g.statesOf(g.stateOrder)
}

func (g *StateGraph) compositeDecls() []*ast.StateNode {
	if g.draft != nil {
		return g.draft.CompositeStateOrder
	}
	return g.statesOf(g.compositeOrder)
}

func (g *StateGraph) statesOf(ids []program.StateID) []*ast.StateNode {
	states := make([]*ast.StateNode, len(ids))
	for i, id := range ids {
		states[i] = g.StateOf(id)
	}
	return states
}

func (g *StateGraph) pseudoDecls() []*ast.PseudostateNode {
	if g.draft != nil {
		return g.draft.Pseudostates
	}
	return g.pseudosOf(g.pseudoOrder)
}

func (g *StateGraph) pseudosOf(ids []program.PseudoID) []*ast.PseudostateNode {
	if len(ids) == 0 {
		return nil
	}
	pseudos := make([]*ast.PseudostateNode, len(ids))
	for i, id := range ids {
		pseudos[i] = g.Provenance.Pseudostate(id)
	}
	return pseudos
}

func (g *StateGraph) terminateDecls() []*ast.Usage {
	if g.draft != nil {
		return g.draft.Terminates
	}
	usages := make([]*ast.Usage, len(g.terminates))
	for i := range g.terminates {
		usages[i] = g.terminates[i].usage
	}
	return usages
}

func (g *StateGraph) topRegionDecls() []*ast.StateRegion {
	if g.draft != nil {
		return g.draft.TopRegions
	}
	return g.regionsOf(g.topRegions)
}

func (g *StateGraph) regionsOf(ids []program.RegionID) []*ast.StateRegion {
	if len(ids) == 0 {
		return nil
	}
	regions := make([]*ast.StateRegion, len(ids))
	for i, id := range ids {
		regions[i] = g.Provenance.Region(id)
	}
	return regions
}

func (g *StateGraph) initialDecl() *ast.StateNode {
	if g.draft != nil {
		return g.draft.Initial
	}
	return g.StateOf(g.initial)
}

func (g *StateGraph) parentState(state *ast.StateNode) *ast.StateNode {
	if g.draft != nil {
		return g.draft.ParentState[state]
	}
	return g.StateOf(g.state(g.StateIDOf(state)).parent)
}

func (g *StateGraph) regionOf(state *ast.StateNode) *ast.StateRegion {
	if g.draft != nil {
		return g.draft.RegionOf[state]
	}
	return g.Provenance.Region(g.state(g.StateIDOf(state)).region)
}

func (g *StateGraph) hiddenRegionOf(state *ast.StateNode) *ast.StateRegion {
	if g.draft != nil {
		return g.draft.HiddenRegionOf[state]
	}
	return g.Provenance.Region(g.state(g.StateIDOf(state)).hiddenRegion)
}

func (g *StateGraph) hiddenState(state *ast.StateNode) bool {
	if g.draft != nil {
		return g.draft.HiddenStates[state]
	}
	return g.state(g.StateIDOf(state)).hidden
}

func (g *StateGraph) parallelAt(state *ast.StateNode) bool {
	if g.draft != nil {
		return g.draft.Parallel[state]
	}
	return g.state(g.StateIDOf(state)).parallel
}

func (g *StateGraph) regionsAt(state *ast.StateNode) []*ast.StateRegion {
	if g.draft != nil {
		return g.draft.CompositeStates[state]
	}
	return g.regionsOf(g.state(g.StateIDOf(state)).regions)
}

func (g *StateGraph) stateScopeAt(state *ast.StateNode) *symbols.Scope {
	if g.draft != nil {
		return g.draft.StateScopes[state]
	}
	return g.state(g.StateIDOf(state)).scope
}

func (g *StateGraph) behaviorsAt(state *ast.StateNode) *StateBehaviors {
	if g.draft != nil {
		return g.draft.Behaviors[state]
	}
	return g.state(g.StateIDOf(state)).behaviors
}

func (g *StateGraph) attributesAt(state *ast.StateNode) []Attribute {
	if g.draft != nil {
		return g.draft.StateAttributes[state]
	}
	return g.state(g.StateIDOf(state)).attributes
}

func (g *StateGraph) regionOwner(region *ast.StateRegion) *ast.StateNode {
	if g.draft != nil {
		return g.draft.RegionOwner[region]
	}
	return g.StateOf(g.region(g.RegionIDOf(region)).owner)
}

func (g *StateGraph) regionState(region *ast.StateRegion) *ast.StateNode {
	if g.draft != nil {
		return g.draft.RegionState[region]
	}
	return g.StateOf(g.region(g.RegionIDOf(region)).state)
}

func (g *StateGraph) regionInitial(region *ast.StateRegion) *ast.StateNode {
	if g.draft != nil {
		return g.draft.RegionInitials[region]
	}
	return g.StateOf(g.region(g.RegionIDOf(region)).initial)
}

func (g *StateGraph) forksEntering(region *ast.StateRegion) []*ast.PseudostateNode {
	if g.draft != nil {
		return g.draft.ForkEntered[region]
	}
	return g.pseudosOf(g.region(g.RegionIDOf(region)).forks)
}

func (g *StateGraph) pseudoOwner(ps *ast.PseudostateNode) *ast.StateNode {
	if g.draft != nil {
		return g.draft.PseudostateOwner[ps]
	}
	return g.StateOf(g.pseudo(g.PseudoIDOf(ps)).owner)
}

func (g *StateGraph) pseudoRegion(ps *ast.PseudostateNode) *ast.StateRegion {
	if g.draft != nil {
		return g.draft.PseudostateRegion[ps]
	}
	return g.Provenance.Region(g.pseudo(g.PseudoIDOf(ps)).region)
}

func (g *StateGraph) forkPlan(ps *ast.PseudostateNode) *ForkPlan {
	if g.draft != nil {
		return g.draft.ForkPlans[ps]
	}
	return g.pseudo(g.PseudoIDOf(ps)).fork
}

func (g *StateGraph) joinPlan(ps *ast.PseudostateNode) *JoinPlan {
	if g.draft != nil {
		return g.draft.JoinPlans[ps]
	}
	return g.pseudo(g.PseudoIDOf(ps)).join
}

func (g *StateGraph) terminateOwner(usage *ast.Usage) *ast.StateNode {
	if g.draft != nil {
		return g.draft.TerminateOwner[usage]
	}
	return g.StateOf(g.terminate(usage).owner)
}

func (g *StateGraph) terminateBehavior(usage *ast.Usage) (StateBehavior, bool) {
	if g.draft != nil {
		behavior, named := g.draft.TerminateBehaviors[usage]
		return behavior, named
	}
	if behavior := g.terminate(usage).behavior; behavior != nil {
		return *behavior, true
	}
	return StateBehavior{}, false
}

func (g *StateGraph) terminateCompletion(usage *ast.Usage) *ast.StateNode {
	if g.draft != nil {
		return g.draft.TerminateCompletion[usage]
	}
	return g.StateOf(g.terminate(usage).completion)
}

// transitionsFrom are the transitions leaving a vertex, in declaration order.
func (g *StateGraph) transitionsFrom(source ast.Node) []*Transition {
	if g.draft != nil {
		return g.draft.Transitions[source]
	}
	switch source := source.(type) {
	case *ast.StateNode:
		return g.state(g.StateIDOf(source)).transitions
	case *ast.PseudostateNode:
		return g.pseudo(g.PseudoIDOf(source)).transitions
	case *ast.Usage:
		return g.terminate(source).transitions
	}
	return nil
}

// entriesIn are the transitions out of the entry action of a body: a state, a region,
// or nil for the machine's own.
func (g *StateGraph) entriesIn(body ast.Node) []*EntryTransition {
	if g.draft != nil {
		return g.draft.EntryTransitions[body]
	}
	switch body := body.(type) {
	case nil:
		return g.bodyEntries
	case *ast.StateNode:
		return g.state(g.StateIDOf(body)).entries
	case *ast.StateRegion:
		return g.region(g.RegionIDOf(body)).entries
	}
	return nil
}

func (g *StateGraph) featuresOf(behavior ast.Node) []Feature {
	if g.draft != nil {
		return g.draft.Features[behavior]
	}
	return g.features[behavior]
}

// regionStoodFor is a region whose graph-only owner is state, nil for none.
func (g *StateGraph) regionStoodFor(state *ast.StateNode) *ast.StateRegion {
	if g.draft != nil {
		for region, owner := range g.draft.RegionState {
			if owner == state {
				return region
			}
		}
		return nil
	}
	for id := range g.regions {
		if owner := g.regions[id].state; owner != 0 && g.StateOf(owner) == state {
			return g.Provenance.regions[id]
		}
	}
	return nil
}

// findVertex is the graph node a declaration lowered into, searched from the
// innermost materialization outwards: a definition's own member resolves to
// this usage's copy of it, an outer name to the machine's.
func (g *StateGraph) findVertex(decl ast.Node) (ast.Node, bool) {
	if g.draft == nil {
		ref, ok := g.vertexRefs[decl]
		return g.VertexDecl(ref), ok
	}
	for inst := g.draft.cur; inst != nil; inst = inst.outer {
		if node, ok := inst.vertexOf[decl]; ok {
			return node, true
		}
	}
	node, ok := g.draft.vertexOf[decl]
	return node, ok
}

// inheritedVertex is the graph node a declaration the state inherits lowered into.
func (g *StateGraph) inheritedVertex(owner *ast.StateNode, decl ast.Node) (ast.Node, bool) {
	if g.draft == nil {
		ref, ok := g.state(g.StateIDOf(owner)).inherited[decl]
		return g.VertexDecl(ref), ok
	}
	inst := g.draft.instanceOf[owner]
	if inst == nil {
		return nil, false
	}
	node, ok := inst.vertexOf[decl]
	return node, ok
}

// vertexRefsOf names by id the graph node each declaration lowered into.
func (g *StateGraph) vertexRefsOf(vertexOf map[ast.Node]ast.Node) map[ast.Node]program.VertexRef {
	refs := make(map[ast.Node]program.VertexRef, len(vertexOf))
	for decl, node := range vertexOf {
		refs[decl] = g.VertexOf(node)
	}
	return refs
}

// terminateIndex is the position of a terminate action usage among the machine's, -1 for none.
func (g *StateGraph) terminateIndex(usage *ast.Usage) int {
	if g.draft != nil {
		return slices.Index(g.draft.Terminates, usage)
	}
	return slices.IndexFunc(g.terminates, func(rec machineTerminate) bool { return rec.usage == usage })
}

// terminateAt is the terminate action usage at a position among the machine's, nil for none.
func (g *StateGraph) terminateAt(i int) *ast.Usage {
	if g.draft != nil {
		if i >= 0 && i < len(g.draft.Terminates) {
			return g.draft.Terminates[i]
		}
		return nil
	}
	if i >= 0 && i < len(g.terminates) {
		return g.terminates[i].usage
	}
	return nil
}
