package runtime

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// stateConfiguration is the active state configuration by graph-local id: the
// single active state, or the active state of each orthogonal region.
type stateConfiguration struct {
	simpleState program.StateID

	regionStates    map[program.RegionID]program.StateID
	defaultComplete map[program.RegionID]bool
}

// reset empties the configuration.
func (c *stateConfiguration) reset() {
	c.simpleState = 0
	c.regionStates = make(map[program.RegionID]program.StateID)
	c.defaultComplete = make(map[program.RegionID]bool)
}

// deactivate drops the region from the configuration.
func (c *stateConfiguration) deactivate(region program.RegionID) {
	delete(c.regionStates, region)
	delete(c.defaultComplete, region)
}

// regionIsActive reports whether region has an active state.
func (e *StateExecutor) regionIsActive(region program.RegionID) bool {
	_, active := e.activeConfig.regionStates[region]
	return active
}

// regionActive is region's active state, and whether it has one.
func (e *StateExecutor) regionActive(region program.RegionID) (program.StateID, bool) {
	id, active := e.activeConfig.regionStates[region]
	return id, active
}

// regionActiveState is region's active state, 0 when it has none.
func (e *StateExecutor) regionActiveState(region program.RegionID) program.StateID {
	return e.activeConfig.regionStates[region]
}

// deactivateRegion drops region from the configuration.
func (e *StateExecutor) deactivateRegion(region program.RegionID) {
	e.activeConfig.deactivate(region)
}

// simpleState is the single active state, 0 when regions are active or none is.
func (e *StateExecutor) simpleState() program.StateID {
	return e.activeConfig.simpleState
}

// setSimpleState makes state the single active state.
func (e *StateExecutor) setSimpleState(state program.StateID) {
	e.activeConfig.simpleState = state
}

// StateExecutor executes state machines using event-driven semantics.
type StateExecutor struct {
	ctx          *Context
	stateMachine *symbols.Symbol
	// asserted are the constraints the machine asserts of its performance, once
	// listed; stateAsserted those each of its states asserts.
	asserted      []Asserted
	assertedKnown bool
	stateAsserted map[program.StateID][]Asserted
	// self is the object performing the machine: its connections route what the
	// machine sends, and its selections decide which variant's connection does.
	self *Instance
	// occurrence is the state performance materialized for an exhibited usage.
	occurrence *Instance
	state      ExecutionState

	// Lowered graph (source of truth)
	graph *lower.StateGraph
	// acceptsAlong memoizes, per leaf state, the accept-triggered transitions out of it
	// and its enclosing states, in the order a message is tried against them.
	acceptsAlong map[program.StateID][]*lower.Transition
	// parentChains memoizes, per state, the state and its ancestors innermost first;
	// the chains are shared, so callers read them and never modify them.
	parentChains map[program.StateID][]program.StateID
	// pending memoizes the machine's last poll of the bus for a message it takes.
	pending pendingMemo

	// State machine execution state
	activeConfig *stateConfiguration // Active state configuration (simple or multi-region)
	nextEventID  int64               // Monotonic counter for unique event IDs
	// eventQueue holds this machine's events by instant of the context's clock; a
	// timer set for later is this machine's wait on the clock.
	eventQueue *EventQueue
	stateData  map[string]Value // State machine local variables
	stateCells *bodyCells
	// stateAttrs holds the attributes each state owns, one map per state node, so
	// two usages of one state definition keep separate values.
	stateAttrs     map[program.StateID]map[string]Value
	stateAttrCells map[program.StateID]*bodyCells
	// shadowed caches holdsShadowed, nil until first asked.
	shadowed *bool
	// released is set once Release has ended the run for good.
	released bool
	// initializing is the pass giving the machine's attributes their first values, nil outside it.
	initializing *attributeInit
	// initializingState is the pass giving a nested state's attributes their first values, nil outside it.
	initializingState *stateAttributeInit
	// attrIndex indexes the machine's attributes by feature, stateAttrIndex each state's.
	attrIndex      map[*symbols.Symbol]string
	stateAttrIndex map[program.StateID]map[*symbols.Symbol]string
	stateVisits    []string          // Ordered list of visited state names
	stateStack     []program.StateID // Active state configuration (for nested states)

	// history records, per composite state, the configuration that state had when
	// it was last exited. A history pseudostate re-enters that configuration
	// instead of the composite state's initial one.
	history map[program.StateID]*historyRecord
	// joinArrived holds the join segments that have fired and are waiting on
	// their remaining incoming segments.
	joinArrived map[program.PseudoID][]program.TransID
	// joinChosen holds the incoming segments selected by the current dispatch.
	joinChosen map[program.PseudoID]map[program.TransID]bool

	// pendingCall is the synchronous Call the machine is running, if any.
	pendingCall *pendingCall
	// callTriggers memoizes the declared operations each call trigger names.
	callTriggers map[*lower.Transition][]*symbols.Symbol
	// lastDispatch is what became of the event the last step took off the queue,
	// lastEventAt the instant it was dispatched at.
	lastDispatch *Dispatch
	lastEventAt  float64

	// fired are the transitions taken and still kept, in firing order, firedBase
	// those released before them; a dispatch keeps its own unless keepFired is set.
	fired     []FiredTransition
	firedBase int
	keepFired bool

	// breakpointNodes are the vertices a run pauses on entering or passing through;
	// breakpointHit the first state the dispatch under way entered, pausedAt the
	// vertex the run paused at.
	breakpointNodes map[program.VertexRef]bool
	breakpointHit   program.StateID
	pausedAt        program.VertexRef
	// dispatchMark is where the dispatch under way began in fired, -1 between
	// dispatches; completionDue holds a completion reached under a breakpoint.
	dispatchMark  int
	completionDue bool

	// doActions are the running do behaviors, in the order their states were
	// entered. Concurrently active states interleave one action per round, so this
	// order — not map iteration order — decides the interleaving.
	doActions []*doAction
	// dispatchAmong narrows the events nextEvent draws among to those a step order
	// drew ahead of a due do step: the tied events whose dispatch acts.
	dispatchAmong []Event
	// machineExited prevents a parallel machine's root exit behavior from
	// running more than once if completion is reported by multiple regions.
	machineExited bool

	// driven is this executor's run over however many calls drive it: begun once,
	// so the step budget is reset once, and keeping its scheduler throughout.
	driven executorRun
	// inRun is set while a run loop of this machine is on the stack.
	inRun bool
	// moved is set once an event was queued or dispatched, a transition fired, a do
	// step ran or a value written, and cleared when the start attaching it settles.
	moved bool

	// timerScheduled holds the time-triggered transitions whose timer is already
	// running, so a state's timer is not restarted while it stays active.
	timerScheduled map[program.TransID]bool
	// timeTriggerVerdict caches, per time-triggered transition, whether its
	// argument's static type was accepted (nil) or the error refusing it.
	timeTriggerVerdict map[program.TransID]error

	// changeFired holds the change-triggered transitions already taken on a
	// condition that has stayed true, so an unchanged one does not re-fire.
	changeFired       map[program.TransID]bool
	changeObserved    map[program.TransID]bool
	changePending     map[program.TransID]bool
	changeReads       map[program.TransID][]*FeatureValue
	changeEvaluating  bool
	hasChangeTriggers bool

	// firingChange is the change-triggered transition being taken, whose latch the
	// state entries it causes must leave alone.
	firingChange program.TransID

	// firingNotes is what selecting the transition being taken noted, recorded
	// once its guard's final reading lets it fire (see transitionDecided).
	firingNotes []RunNote
	// firingEvent is the occurrence the transition being taken reacts to, for the
	// other segments into a join it fires to bind their own trigger's arguments.
	firingEvent *Event
	// firingTrans is the transition being taken, within whose performance the
	// exits, effect and entries it causes run and read what its trigger bound. It
	// spans a compound transition: the segments past a pseudostate accept nothing.
	firingTrans *lower.Transition

	// leftAhead are the states a compound transition under way left before its
	// choice was resolved; exitingAhead is set while it leaves them. Both live
	// within one firing, inside a step, so no snapshot sees them.
	leftAhead    map[program.StateID]bool
	exitingAhead bool
	// enteredAhead are the states a move activated ahead of entering them, so a
	// segment's effect could follow the entry of the state enclosing it.
	enteredAhead map[program.StateID]bool
	// moving marks a compound transition under way that a refused witness may undo.
	moving *moveMark
	// front is the site under way whose regions' units are drawn one at a time;
	// it lives within one move, so no snapshot sees it.
	front                    *unitFront
	pendingRouteEntryEffects map[program.RegionID][]routeEffect
	// began are the do behaviors the move under way started, whose due steps its entry sites
	// draw against the entries left; path is the draw along an entry path no front orders.
	began []*doAction
	path  pathDraw
	// progress is what the unit under way counts its do steps against, nil between units.
	progress *dueProgress
	// held contains entry cascades paused at RTC boundaries.
	held []heldEntry
	// entering marks states entered during the current entry unit.
	entering map[program.StateID]bool
	// enteringMachine marks an entry cascade that includes the machine.
	enteringMachine bool
	// activeAtEntry records states active before the current entry unit.
	activeAtEntry map[program.StateID]bool
	// performing counts the entry and exit behaviors of each state under way, so
	// the state reads as active to them before the configuration holds it
	// (entry) and after the configuration dropped it (exit).
	performing map[program.StateID]int

	// changeRearmed collects, while a poll runs, the watches a state entry armed
	// for a new activation, so the poll's earlier observation does not latch them.
	changeRearmed map[program.TransID]bool

	// changeWaits are the change conditions the last poll found could not fire,
	// telling a machine waiting on one from a quiesced machine.
	changeWaits []changeWait
}

// doAction is the part of a state's do behavior that has still to run. The
// behavior runs while its state is active rather than at entry, and is abandoned
// when the state is exited.
type doAction struct {
	state   program.StateID
	pending []lower.StateBehavior
	// firing is the transition that entered the state, whose payload the behavior
	// reads for its whole run (`StatePerformance::incomingTransitionTrigger`).
	firing *firing
	// run is the behavior under way, paused between two statements or where its
	// flow waits on the clock or for a message; nil between behaviors.
	run *doRun
	// entering marks an action still running its state's entry, parked for a message:
	// run and the entryLeft behaviors heading pending are the entry's remainder.
	entering  bool
	entryLeft int
}

// due reports work of the do behavior runnable now: a paused behavior with its
// next statement due, or the next behavior where none is under way.
func (act *doAction) due(ctx *Context) bool {
	if act.run != nil {
		return act.run.resumable(ctx)
	}
	return len(act.pending) > 0
}

// finished reports a do behavior with nothing left to run.
func (act *doAction) finished() bool {
	return act.run == nil && len(act.pending) == 0
}

// historyRecord is the configuration one composite state was last left in.
type historyRecord struct {
	// child is the substate that was active, whether it was declared directly or
	// in one of the state's orthogonal regions.
	child program.StateID
	// regions is the active state of each orthogonal region, empty for a state
	// that has none.
	regions map[program.RegionID]program.StateID
}

// newStateExecutor creates a state executor. self is the object performing the
// machine, nil for a machine no object performs.
func newStateExecutor(ctx *Context, stateMachine *symbols.Symbol, self *Instance) (*StateExecutor, error) {
	exec, err := newStateExecutorForOccurrence(ctx, stateMachine, self, nil)
	if err != nil {
		return nil, err
	}
	ctx.noteOwnedRun(self, stateMachine, ownedRun{state: exec})
	return exec, nil
}

func newStateExecutorForOccurrence(
	ctx *Context,
	stateMachine *symbols.Symbol,
	self, occurrence *Instance,
) (*StateExecutor, error) {
	return newStateExecutorLowering(ctx, stateMachine, stateMachine, self, occurrence)
}

// newStateExecutorLowering is newStateExecutorForOccurrence over the lowering of
// lowered: the usage an exhibit performs stateMachine's body through, whose own
// parameter values and content the graph then carries, else stateMachine itself.
func newStateExecutorLowering(
	ctx *Context,
	stateMachine, lowered *symbols.Symbol,
	self, occurrence *Instance,
) (*StateExecutor, error) {
	if stateMachine.Kind != symbols.SymbolStateUsage && stateMachine.Kind != symbols.SymbolStateDef {
		return nil, fmt.Errorf("symbol %s is not a state machine", stateMachine.Name)
	}
	if err := ctx.checkPerformer(self); err != nil {
		return nil, err
	}

	// Lower to StateGraph, in the scope the machine's body was written in, so
	// that everything the graph carries is evaluated where it was declared.
	graph, err := ctx.model.stateGraph(lowered)
	if err != nil {
		return nil, fmt.Errorf("lower state machine: %w", err)
	}
	exec := newStateExecutorOn(ctx, stateMachine, self, occurrence, graph)

	// Initialize state machine attributes
	if err := exec.initializeAttributes(); err != nil {
		return nil, err
	}
	if err := exec.initializeStateAttributes(); err != nil {
		return nil, err
	}
	if err := ctx.deriveBodyCells(exec.stateCells); err != nil {
		return nil, fmt.Errorf("derive state machine attributes: %w", err)
	}
	ctx.clock.attach(exec)
	ctx.run.notePerformer(exec)
	ctx.registerStateExecutor(exec)

	return exec, nil
}

// newStateExecutorOn is an execution of graph, the lowering of stateMachine, holding
// no attribute values yet and not on ctx's clock.
func newStateExecutorOn(
	ctx *Context,
	stateMachine *symbols.Symbol,
	self, occurrence *Instance,
	graph *lower.StateGraph,
) *StateExecutor {
	hasChangeTriggers := slices.ContainsFunc(graph.TransitionList(), func(trans *lower.Transition) bool {
		return trans.Awaits.Kind == lower.TriggerChange
	})
	exec := &StateExecutor{
		ctx:                ctx,
		stateMachine:       stateMachine,
		self:               self,
		occurrence:         occurrence,
		state:              StateReady,
		graph:              graph,
		hasChangeTriggers:  hasChangeTriggers,
		nextEventID:        1,
		eventQueue:         newEventQueue(),
		stateData:          make(map[string]Value),
		stateAttrs:         make(map[program.StateID]map[string]Value),
		stateAttrCells:     make(map[program.StateID]*bodyCells),
		stateAttrIndex:     make(map[program.StateID]map[*symbols.Symbol]string),
		stateVisits:        make([]string, 0),
		stateStack:         make([]program.StateID, 0),
		history:            make(map[program.StateID]*historyRecord),
		joinArrived:        make(map[program.PseudoID][]program.TransID),
		timerScheduled:     make(map[program.TransID]bool),
		timeTriggerVerdict: make(map[program.TransID]error),
		changeFired:        make(map[program.TransID]bool),
		changeObserved:     make(map[program.TransID]bool),
		changePending:      make(map[program.TransID]bool),
		changeReads:        make(map[program.TransID][]*FeatureValue),
		breakpointNodes:    make(map[program.VertexRef]bool),
		dispatchMark:       -1,
		activeConfig: &stateConfiguration{
			regionStates:    make(map[program.RegionID]program.StateID),
			defaultComplete: make(map[program.RegionID]bool),
		},
		entering: make(map[program.StateID]bool),
	}
	exec.driven.exec = exec
	for _, attr := range graph.Attributes {
		if !attr.Binding || !attr.Valued() {
			continue
		}
		scope := attr.Scope
		if scope == nil {
			scope = graph.Scope
		}
		var cell *bodyCell
		onDerived := func(value *Value) error {
			mirrored, err := exec.mirrorBindingOccurrence(attr.Name, *value, cell)
			if err != nil {
				return err
			}
			*value = mirrored
			return nil
		}
		cell = ctx.registerBodyBinding(exec.ensureStateCells(), attr.Name, treeOf(graph.Exprs, attr.ValueID), scope, nil, onDerived)
		cell.binding.place = bindingPlace(attr.Symbol, attr.Name)
	}
	return exec
}

// initializeAttributes populates stateData from the exhibited occurrence's
// slots, else the declared defaults, each evaluated where it was declared.
func (e *StateExecutor) initializeAttributes() error {
	var ec *EvalContext
	var endStep func()
	evalDefaults := func() *EvalContext {
		if ec == nil {
			ec = e.newEvalContext(e.graph.Scope)
			ec.asResolved = true
			ec.pushFrame(e.dataFrame())
			endStep = ec.beginStep()
		}
		return ec
	}
	defer func() {
		if endStep != nil {
			endStep()
		}
	}()
	init := &attributeInit{eval: evalDefaults, pending: make(map[string]int, len(e.graph.Attributes))}
	for i, attr := range e.graph.Attributes {
		init.pending[attr.Name] = i
	}
	e.initializing = init
	defer func() { e.initializing = nil }()
	for _, attr := range e.graph.Attributes {
		if err := e.initializeAttribute(init, attr); err != nil {
			return err
		}
	}
	return nil
}

// attributeInit is one pass over a machine's attributes: those pending their first value, by
// key, those whose defaults are being evaluated, innermost last, and the evaluation they share.
type attributeInit struct {
	eval    func() *EvalContext
	pending map[string]int
	active  []lower.Attribute
}

// initializeAttribute gives attr its first value unless it holds one or is being given it.
func (e *StateExecutor) initializeAttribute(init *attributeInit, attr lower.Attribute) error {
	if _, pending := init.pending[attr.Name]; !pending {
		return nil
	}
	delete(init.pending, attr.Name)
	if _, held := e.stateData[attr.Name]; held {
		return nil
	}
	if e.occurrence != nil && !attr.Shadowed {
		fv, err := e.occurrence.GetFeatureValue(e.ctx, attr.Name)
		if err != nil {
			return fmt.Errorf("%w: read %s of object #%d: %w",
				errStatePerformanceOccurrence, attr.Name, e.occurrence.ID, err)
		}
		supplies := e.ctx.occurrenceSupplies(attr, fv)
		if supplies && attr.Binding && !fv.Written && !occurrenceHasRedefinedDefault(fv, attr, e.graph.Scope) {
			_, seeded, err := e.ctx.seedBodyBindingFromFeatureValue(e.stateCells, attr.Name, fv)
			if err != nil {
				return fmt.Errorf("derive state machine attribute %s: %w", attr.Name, err)
			}
			if seeded {
				return nil
			}
		}
		if value := fv.HeldValue(); supplies &&
			(!attr.Binding || fv.Written || occurrenceHasRedefinedDefault(fv, attr, e.graph.Scope)) {
			e.ctx.writeBodyValue(e.stateCells, e.stateData, attr.Name, value)
			return nil
		}
	}
	if !attr.Valued() {
		if e.bindContextDefault(attr) {
			return nil
		}
		return nil
	}
	if attr.Binding {
		return nil
	}
	init.active = append(init.active, attr)
	value, err := init.eval().evalIn(attr.Scope).evalPayload(attr.ValueID)
	init.active = init.active[:len(init.active)-1]
	if err != nil {
		return fmt.Errorf("eval attribute default %s: %w", attr.Name, err)
	}
	if value, err = e.mirrorOccurrence(attr.Name, value); err != nil {
		return err
	}
	e.ctx.writeBodyValue(e.stateCells, e.stateData, attr.Name, value)
	return nil
}

// initializePending gives the attribute pending under key its first value and reports whether
// it did; a read of an attribute whose own default is being evaluated is a cyclic feature value.
func (e *StateExecutor) initializePending(key string) (bool, error) {
	init := e.initializing
	if init == nil {
		return false, nil
	}
	if i, pending := init.pending[key]; pending {
		return true, e.initializeAttribute(init, e.graph.Attributes[i])
	}
	if slices.ContainsFunc(init.active, func(attr lower.Attribute) bool { return attr.Name == key }) {
		return false, fmt.Errorf("%w: %s", ErrCyclicFeatureValue, key)
	}
	return false, nil
}

// bindContextDefault binds an unbound `in ref` parameter of a machine exhibited on an
// object to that object, when the object is of the type the parameter declares, as the
// action executor's does for a performance started on one.
func (e *StateExecutor) bindContextDefault(attr lower.Attribute) bool {
	if e.self == nil {
		return false
	}
	usage, ok := attr.Node.(*ast.Usage)
	if !ok || !usage.IsReference || (attr.Direction != ast.DirIn && attr.Direction != ast.DirInOut) {
		return false
	}
	scope := attr.Scope
	if scope == nil {
		scope = e.graph.Scope
	}
	param, ok := resolve.FeatureSymbolInScope(scope, []string{attr.Name})
	if !ok || !e.ctx.performerSeedsRefParam(param, e.self) {
		return false
	}
	value, err := e.mirrorOccurrence(attr.Name, Value{Kind: ValInstance, Instance: e.self.ID})
	if err != nil {
		return false
	}
	e.ctx.writeBodyValue(e.stateCells, e.stateData, attr.Name, value)
	return true
}

// dataFrame is the machine's data as a run frame of the machine, so `Ctl::context`
// written in a member the machine owns reads the binding the running machine gave it.
func (e *StateExecutor) dataFrame() frame {
	return frame{
		vars: e.stateData, cells: e.stateCells, held: e.heldAttributes(), performed: e.stateMachine, machine: e,
		ensureCells: e.ensureStateCells,
	}
}

// heldKey is the name the machine or the states enclosing state bind the feature a
// statement written in scope names: the ShadowedKey of a hidden inherited
// attribute, else name. Only a machine holding one resolves its targets.
func (e *StateExecutor) heldKey(state program.StateID, scope *symbols.Scope, name string) string {
	if !e.holdsShadowed() || scope == nil {
		return name
	}
	sym, ok := e.ctx.lookupName(scope, name)
	if !ok || sym == nil {
		return name
	}
	for _, ancestor := range e.getParentChain(state) {
		if key, held := e.stateAttrIndex[ancestor][sym]; held {
			return key
		}
	}
	if key, held := e.heldAttributes()[sym]; held {
		return key
	}
	return name
}

// holdsShadowed reports whether the machine or one of its states holds a hidden
// inherited attribute, decided once from the graph.
func (e *StateExecutor) holdsShadowed() bool {
	if e.shadowed == nil {
		shadowed := slices.ContainsFunc(e.graph.Attributes, func(attr lower.Attribute) bool { return attr.Shadowed })
		for _, state := range e.graph.EveryStateID() {
			shadowed = shadowed || slices.ContainsFunc(e.graph.AttributesOf(state), func(attr lower.Attribute) bool { return attr.Shadowed })
		}
		e.shadowed = &shadowed
	}
	return *e.shadowed
}

// shadowedAttribute reports whether name keys a hidden inherited attribute, which
// the machine's data alone holds: the occurrence's slots are keyed by name.
func (e *StateExecutor) shadowedAttribute(name string) bool {
	for _, attr := range e.graph.Attributes {
		if attr.Name == name {
			return attr.Shadowed
		}
	}
	return false
}

// heldAttributes indexes the machine's attributes by the features they declare.
func (e *StateExecutor) heldAttributes() map[*symbols.Symbol]string {
	if e.attrIndex == nil && len(e.graph.Attributes) > 0 {
		for _, attr := range e.graph.Attributes {
			e.ctx.holdFeature(&e.attrIndex, attr.Symbol, attr.Name)
		}
	}
	return e.attrIndex
}

// ensureStateCells lazily creates dependency cells for machine data.
func (e *StateExecutor) ensureStateCells() *bodyCells {
	if e.stateCells == nil {
		e.stateCells = newBodyCells(e.stateData, func(scope *symbols.Scope) *EvalContext {
			ec := e.newEvalContext(scope)
			ec.pushFrame(e.dataFrame())
			return ec
		})
	}
	return e.stateCells
}

// newEvalContext evaluates in scope as the machine's performance does: on the
// performer, with the machine's own occurrence answering the features it holds.
func (e *StateExecutor) newEvalContext(scope *symbols.Scope) *EvalContext {
	ec := NewEvalContextIn(e.ctx, scope, e.self)
	ec.occurrence = e.occurrence
	ec.thisOccurrence = e.materializeOccurrence
	ec.exprs = e.graph.Exprs
	return ec
}

// stateAttributeContext resolves an attribute in machine data and its state frames.
func (e *StateExecutor) stateAttributeContext(state program.StateID, scope *symbols.Scope) *EvalContext {
	ec := e.newEvalContext(scope)
	ec.asResolved = true
	ec.pushFrame(e.dataFrame())
	for _, fr := range e.attrFramesFor(state) {
		ec.pushFrame(fr)
	}
	return ec
}

// initializeStateAttributes gives every state that owns attributes its own
// values, so two usages of one state definition never share them.
func (e *StateExecutor) initializeStateAttributes() error {
	// A state's defaults are evaluated after those of the states around it, which they
	// may read, and otherwise in the order of the states' ids, the same every run.
	states := slices.SortedFunc(slices.Values(e.graph.EveryStateID()), func(a, b program.StateID) int {
		return cmp.Or(
			cmp.Compare(len(e.getParentChain(a)), len(e.getParentChain(b))),
			cmp.Compare(a, b),
		)
	})
	for _, state := range states {
		attrs := e.graph.AttributesOf(state)
		if len(attrs) == 0 {
			continue
		}
		data := make(map[string]Value, len(attrs))
		e.stateAttrs[state] = data
		var cells *bodyCells
		for _, attr := range attrs {
			index := e.stateAttrIndex[state]
			e.ctx.holdFeature(&index, attr.Symbol, attr.Name)
			e.stateAttrIndex[state] = index
		}
		for _, attr := range attrs {
			if attr.Binding && attr.Valued() {
				if cells == nil {
					cells = newBodyCells(data, func(scope *symbols.Scope) *EvalContext {
						return e.stateAttributeContext(state, scope)
					})
					e.stateAttrCells[state] = cells
				}
				scope := attr.Scope
				if scope == nil {
					scope = e.graph.Scope
				}
				cell := e.ctx.registerBodyBinding(cells, attr.Name, treeOf(e.graph.Exprs, attr.ValueID), scope, nil, nil)
				cell.binding.place = bindingPlace(attr.Symbol, attr.Name)
			}
		}
		init := &stateAttributeInit{state: state, pending: make(map[string]lower.Attribute, len(attrs))}
		for _, attr := range attrs {
			init.pending[attr.Name] = attr
		}
		init.give = func(attr lower.Attribute) error {
			return e.initializeStateAttribute(init, cells, data, attr)
		}
		e.initializingState = init
		for _, attr := range attrs {
			if err := init.give(attr); err != nil {
				e.initializingState = nil
				return err
			}
		}
		e.initializingState = nil
	}
	return nil
}

// stateAttributeInit is the pass giving one nested state's attributes their first values:
// those pending one, by name, and those whose defaults are being evaluated, innermost last.
type stateAttributeInit struct {
	state   program.StateID
	pending map[string]lower.Attribute
	active  []string
	give    func(lower.Attribute) error
}

// first gives the attribute pending under key its first value (KerML 1.1 §7.4.11 Feature Values)
// and reports whether it did; a default read while it is being evaluated is a cyclic feature value.
func (init *stateAttributeInit) first(key string) (bool, error) {
	if attr, pending := init.pending[key]; pending {
		return true, init.give(attr)
	}
	if slices.Contains(init.active, key) {
		return false, fmt.Errorf("%w: %s", ErrCyclicFeatureValue, key)
	}
	return false, nil
}

// initializeStateAttribute gives attr of the state init is the pass of its first value,
// unless it has been given it or declares none.
func (e *StateExecutor) initializeStateAttribute(init *stateAttributeInit, cells *bodyCells, data map[string]Value, attr lower.Attribute) error {
	if _, pending := init.pending[attr.Name]; !pending {
		return nil
	}
	delete(init.pending, attr.Name)
	if !attr.Valued() {
		return nil
	}
	var err error
	if attr.Binding {
		_, err = e.ctx.deriveBodyCell(cells, attr.Name, cells.existingCell(attr.Name))
	} else {
		scope := attr.Scope
		if scope == nil {
			scope = e.graph.Scope
		}
		var value Value
		init.active = append(init.active, attr.Name)
		ec := e.stateAttributeContext(init.state, scope)
		end := ec.beginStep()
		value, err = ec.evalPayload(attr.ValueID)
		end()
		init.active = init.active[:len(init.active)-1]
		if err == nil {
			e.ctx.writeBodyValue(cells, data, attr.Name, value)
		}
	}
	if err != nil {
		return fmt.Errorf("eval attribute default %s of state %s: %w", attr.Name, e.nameOfState(init.state), err)
	}
	return nil
}

// attrFrame is the frame of the attributes state itself owns, if it owns any.
func (e *StateExecutor) attrFrame(state program.StateID) (frame, bool) {
	data := e.stateAttrs[state]
	if data == nil {
		return frame{}, false
	}
	fr := frame{vars: data, cells: e.stateAttrCells[state], held: e.stateAttrIndex[state]}
	if init := e.initializingState; init != nil && init.state == state {
		fr.first = init.first
	}
	return fr, true
}

// attrFramesFor are the attribute values a behavior of state reads, outermost
// state first so an inner state's attribute shadows an enclosing one's.
func (e *StateExecutor) attrFramesFor(state program.StateID) []frame {
	if state == 0 || len(e.stateAttrs) == 0 {
		return nil
	}
	var frames []frame
	chain := e.getParentChain(state)
	for i := len(chain) - 1; i >= 0; i-- {
		if fr, ok := e.attrFrame(chain[i]); ok {
			frames = append(frames, fr)
		}
	}
	return frames
}

// stateAttributeValues is the value map of the innermost state at or enclosing
// state that owns an attribute of this name, with the scope that attribute is
// declared in, so a write to it answers to its declaration.
func (e *StateExecutor) stateAttributeValues(state program.StateID, name string) (map[string]Value, *symbols.Scope, *bodyCells, bool) {
	if state == 0 {
		return nil, nil, nil, false
	}
	for _, ancestor := range e.getParentChain(state) {
		data, ok := e.stateAttrs[ancestor]
		if !ok {
			continue
		}
		for _, attr := range e.graph.AttributesOf(ancestor) {
			if attr.Name != name {
				continue
			}
			scope := attr.Scope
			if scope == nil {
				scope = e.graph.Scope
			}
			if attr.Shadowed && attr.Symbol != nil && attr.Symbol.OwnerScope != nil {
				scope = attr.Symbol.OwnerScope
			}
			return data, scope, e.stateAttrCells[ancestor], true
		}
	}
	return nil, nil, nil, false
}

func (e *StateExecutor) declaresAttribute(name string) bool {
	for _, attr := range e.graph.Attributes {
		if attr.Name == name {
			return true
		}
	}
	return false
}

// materializeOccurrence materializes the performance occurrence `this` denotes
// the first time a machine definition run directly denotes it, seeding it with
// the values the machine's own attributes already hold; a run of a usage has
// none of its own to make.
func (e *StateExecutor) materializeOccurrence() (*Instance, error) {
	if e.occurrence != nil {
		return e.occurrence, nil
	}
	if !e.stateMachine.Kind.IsBehaviorDef() {
		return nil, nil
	}
	inst, err := e.ctx.materialize(e.stateMachine, 0, nil, "")
	if err != nil {
		return nil, err
	}
	e.occurrence = inst
	for _, attr := range e.graph.Attributes {
		if attr.Shadowed {
			continue
		}
		if value, held := e.stateData[attr.Name]; held {
			if cell := e.stateCells.existingCell(attr.Name); cell != nil && cell.binding != nil && !cell.fv.Written {
				if _, err := e.mirrorBindingOccurrence(attr.Name, value, cell); err != nil {
					return nil, fmt.Errorf("%w: seed %s of object #%d: %w",
						errStatePerformanceOccurrence, attr.Name, inst.ID, err)
				}
				continue
			}
			if err := inst.BindFeatureValue(e.ctx, attr.Name, value); err != nil {
				return nil, fmt.Errorf("%w: seed %s of object #%d: %w",
					errStatePerformanceOccurrence, attr.Name, inst.ID, err)
			}
		}
	}
	e.ctx.beginPerformanceLife(inst, e.ctx.newActivation())
	return inst, nil
}

// mirrorOccurrence writes value to the feature name declares on the
// occurrence the run materialized and returns the value it holds after the
// write; with none, or a name it does not declare, it leaves value untouched.
func (e *StateExecutor) mirrorOccurrence(name string, value Value) (Value, error) {
	if e.occurrence == nil || !e.declaresAttribute(name) {
		return value, nil
	}
	if err := e.occurrence.BindFeatureValue(e.ctx, name, value); err != nil {
		return value, fmt.Errorf("%w: write %s of object #%d: %w",
			errStatePerformanceOccurrence, name, e.occurrence.ID, err)
	}
	fv, err := e.occurrence.GetFeatureValue(e.ctx, name)
	if err != nil {
		return value, fmt.Errorf("%w: read %s of object #%d after write: %w",
			errStatePerformanceOccurrence, name, e.occurrence.ID, err)
	}
	return fv.HeldValue(), nil
}

// mirrorOccurrenceWrite carries a write to one of the occurrence's declared
// features, made by any performance holding the occurrence, into the machine's
// data under every name the data holds it by; it reports whether any changed.
func (e *StateExecutor) mirrorOccurrenceWrite(fv *FeatureValue) bool {
	if e.occurrence == nil || !fv.Materialized {
		return false
	}
	mirrored := false
	for _, attr := range e.graph.Attributes {
		if attr.Shadowed || e.occurrence.FeatureValues[attr.Name] != fv {
			continue
		}
		value := fv.HeldValue()
		if held, ok := e.stateData[attr.Name]; ok && heldSame(held, value) && !e.endsLiveBinding(attr.Name, fv) {
			continue
		}
		if cell := e.stateCells.existingCell(attr.Name); cell != nil && e.ctx.derivingValue(&cell.fv) {
			continue
		}
		e.ctx.writeBodyValue(e.stateCells, e.stateData, attr.Name, value)
		mirrored = true
	}
	return mirrored
}

// endsLiveBinding reports whether a write to the occurrence's fv is an assignment
// over a machine attribute whose cell still derives its binding, which the
// assignment ends even when it carries the value the binding derived.
func (e *StateExecutor) endsLiveBinding(name string, fv *FeatureValue) bool {
	if !fv.Written {
		return false
	}
	cell := e.stateCells.existingCell(name)
	return cell != nil && cell.binding != nil && !cell.fv.Written
}

// mirrorBindingOccurrence exposes a tracked state feature through its occurrence.
func (e *StateExecutor) mirrorBindingOccurrence(name string, value Value, cell *bodyCell) (Value, error) {
	if e.occurrence == nil || !e.declaresAttribute(name) {
		return value, nil
	}
	mirrored, err := e.ctx.mirrorBodyCell(e.occurrence, name, cell, value)
	if err != nil {
		return value, fmt.Errorf("%w: write %s of object #%d: %w",
			errStatePerformanceOccurrence, name, e.occurrence.ID, err)
	}
	return mirrored, nil
}

func (e *StateExecutor) assignAttribute(name string, value Value) error {
	endWrite := e.ctx.beginFeatureWrite(nil)
	defer endWrite()
	if e.occurrence != nil && !e.shadowedAttribute(name) {
		if err := e.occurrence.SetFeatureValue(e.ctx, name, value); err != nil {
			return fmt.Errorf("%w: write %s of object #%d: %w",
				errStatePerformanceOccurrence, name, e.occurrence.ID, err)
		}
		fv, err := e.occurrence.GetFeatureValue(e.ctx, name)
		if err != nil {
			return fmt.Errorf("%w: read %s of object #%d after write: %w",
				errStatePerformanceOccurrence, name, e.occurrence.ID, err)
		}
		value = fv.HeldValue()
	} else {
		// No occurrence holds this feature, so its declaration is checked here
		// rather than by the write to that occurrence.
		where := func() string { return "state machine " + SymbolText(e.stateMachine) }
		scope, declared := e.graph.Scope, name
		if e.holdsShadowed() {
			scope, declared = declarationHeldUnder(e.heldAttributes(), scope, name)
		}
		if err := e.ctx.checkMutable(scope, func() string { return where() + ": assignment to " + name }, declared); err != nil {
			return err
		}
		if err := e.ctx.checkNamedWriteAs(scope, where, declared, &value); err != nil {
			return err
		}
	}
	e.ctx.writeBodyValue(e.stateCells, e.stateData, name, value)
	e.ctx.noteStateDataWrite()
	return nil
}

// evalStepOf evaluates one expression of a step read ahead of any transition
// performance — a change condition, a duration, an entry guard, a run-to-completion
// value — in scope, in an activation of its own (see beginStep), with the
// machine's data and the attributes of the state the step leaves shadowing it.
func (e *StateExecutor) evalStepOf(owner program.StateID, id program.ExprID, scope *symbols.Scope) (Value, error) {
	return e.evalStepWithin(owner, nil, id, scope)
}

// evalTransitionStep evaluates a transition's guard or weight within the firing
// it belongs to (see stepFiring), so `T.d` reads what the accepting segment bound.
func (e *StateExecutor) evalTransitionStep(trans *lower.Transition, id program.ExprID, scope *symbols.Scope) (Value, error) {
	return e.evalStepWithin(trans.SourceRef.State(), e.stepFiring(trans), id, scope)
}

// stepFiring is the firing a step of trans is read within: trans's own, with the
// arguments its trigger bound, when it leaves a state; the compound transition
// under way when it is a segment past a pseudostate, which accepts nothing itself.
func (e *StateExecutor) stepFiring(trans *lower.Transition) *firing {
	if trans.SourceRef.Pseudo() != 0 {
		return e.currentFiring()
	}
	return e.firingOf(trans)
}

// evalStepWithin evaluates a step's expression over the machine's data read
// within f, nil for a step no transition performance carries.
func (e *StateExecutor) evalStepWithin(owner program.StateID, f *firing, id program.ExprID, scope *symbols.Scope) (Value, error) {
	ec := e.newEvalContext(scope)
	ec.inBehaviorBody = true
	data := e.dataFrame()
	data.firing = f
	ec.pushFrame(data)
	if owner != 0 {
		for _, frame := range e.attrFramesFor(owner) {
			ec.pushFrame(frame)
		}
	}
	defer ec.beginStep()()
	return ec.evalPayload(id)
}

// StateVertexName returns the name of a StateNode or PseudostateNode, "" for
// any other node.
func StateVertexName(node ast.Node) string {
	switch n := node.(type) {
	case *ast.StateNode:
		return n.Name
	case *ast.PseudostateNode:
		return n.Name
	case *ast.Usage:
		if lower.IsTerminateUsage(n) {
			name, _ := ast.EffectiveName(n)
			return name
		}
		return ""
	default:
		return ""
	}
}

// getParentChain returns all ancestor states from child to root (inclusive).
// Result is ordered: [child, parent, grandparent, ...]
func (e *StateExecutor) getParentChain(state program.StateID) []program.StateID {
	if chain, ok := e.parentChains[state]; ok {
		return chain
	}
	chain := []program.StateID{state}
	current := state
	for {
		parent := e.parentOf(current)
		if parent == 0 {
			break
		}
		chain = append(chain, parent)
		current = parent
	}
	if e.parentChains == nil {
		e.parentChains = make(map[program.StateID][]program.StateID)
	}
	e.parentChains[state] = chain
	return chain
}

// getLCA finds the lowest common ancestor of two states.
// Returns 0 if states are in different hierarchies.
func (e *StateExecutor) getLCA(state1, state2 program.StateID) program.StateID {
	chain1 := e.getParentChain(state1)
	for _, s := range e.getParentChain(state2) {
		for _, candidate := range chain1 {
			if candidate == s {
				return s
			}
		}
	}
	return 0 // No common ancestor
}

// scheduleTransitionEvents schedules the time triggers of the active leaves and of the states
// enclosing them, in region declaration order; completions are queued at entry (enterStateInto).
func (e *StateExecutor) scheduleTransitionEvents() error {
	for _, leaf := range e.activeLeaves() {
		if err := e.scheduleFromLeaf(leaf); err != nil {
			return err
		}
	}
	return nil
}

// scheduleFromLeaf schedules the time transitions of an active leaf and of the
// composite states enclosing it, innermost first.
func (e *StateExecutor) scheduleFromLeaf(leaf program.StateID) error {
	for _, state := range e.getParentChain(leaf) {
		if err := e.scheduleTimeTransitions(state); err != nil {
			return err
		}
	}
	return nil
}

// scheduleCompletionTransitions queues a state's completion as one event, carrying
// its first completion transition; the guards are read when the occurrence is
// dispatched (chooseCompletion), not now. A state completes only once its do
// behavior has finished, so a state still running one is skipped here and
// scheduled by settleDoActions when the behavior ends; a composite state's body
// reaching `done` schedules it through completeIfDone.
func (e *StateExecutor) scheduleCompletionTransitions(state program.StateID) error {
	if e.hasRunningDoAction(state) {
		return nil
	}
	for _, trans := range e.transitionsFrom(program.StateVertex(state)) {
		if trans.Awaits.Kind != lower.TriggerNone {
			continue
		}
		e.enqueue(Event{
			ID:        e.nextEventID,
			Type:      eventTime, // Use EventTime with nil trigger
			Timestamp: e.ctx.clock.now,
			Payload:   trans,
		})
		e.nextEventID++
		return nil
	}
	return nil
}

// completesAtEntry reports whether entering a bodyless state queues its completion at once.
func (e *StateExecutor) completesAtEntry(state program.StateID) bool {
	return !e.hasBody(state) && completionCount(e.transitionsFrom(program.StateVertex(state))) > 0
}

// hasBody reports whether state has substates to enter: orthogonal regions or a start.
func (e *StateExecutor) hasBody(state program.StateID) bool {
	return e.composite(state) || len(e.startOf(stateBody(state))) > 0
}

// scheduleTimeTransitions queues a time event per time-triggered transition out
// of the state whose timer is not running yet, due at the clock's instant.
func (e *StateExecutor) scheduleTimeTransitions(state program.StateID) error {
	if e.entryParked(state) {
		return nil // armed once the entry has run (settleEntered on resumption)
	}
	transitions := e.transitionsFrom(program.StateVertex(state))
	// Transitions sharing a trigger spelling compete for one occurrence, so a
	// group of equal time triggers arms a single timer drawn among by weight.
	for _, group := range e.graph.TransitionGroupsOf(program.StateVertex(state), transitions) {
		scheduled := false
		for _, index := range group {
			scheduled = scheduled || e.timerScheduled[e.transID(transitions[index])]
		}
		if scheduled {
			continue
		}
		first := transitions[group[0]]
		if first.Awaits.Kind == lower.TriggerNone {
			continue // a completion transition, scheduled once the do behavior ends
		}
		if !first.Awaits.Kind.Timed() {
			continue
		}
		for _, index := range group {
			trans := transitions[index]
			if !trans.Awaits.Kind.Timed() {
				continue
			}
			if err := e.checkTimeTriggerType(trans); err != nil {
				return err
			}
		}
		// Evaluate duration expression in the scope the transition was written
		// in, the machine's data shadowing it.
		durationVal, err := e.evalStepOf(first.SourceRef.State(), first.TriggerExprID, first.Scope)
		if err != nil {
			return fmt.Errorf("eval time duration: %w", err)
		}
		due, err := e.ctx.dueInstant(first.Awaits.Kind == lower.TriggerAt, durationVal, "time duration")
		if err != nil {
			return err
		}

		e.enqueue(Event{
			ID:        e.nextEventID,
			Type:      eventTime,
			Timestamp: due,
			Payload:   first,
		})
		e.nextEventID++
		for _, index := range group {
			e.timerScheduled[e.transID(transitions[index])] = true
		}
	}

	return nil
}

// checkTimeTriggerType refuses, before evaluating it, the trigger argument
// validation refuses. The verdict is static, so it is judged once per transition.
func (e *StateExecutor) checkTimeTriggerType(trans *lower.Transition) error {
	if err, ok := e.timeTriggerVerdict[e.transID(trans)]; ok {
		return err
	}
	err := e.ctx.judgeTimeTriggerType(trans.Scope, treeOf(e.graph.Exprs, trans.TriggerExprID), trans.Awaits.Kind == lower.TriggerAt)
	e.timeTriggerVerdict[e.transID(trans)] = err
	return err
}

// processNextEvent pops and processes the next event from queue. It is one
// run-to-completion step.
func (e *StateExecutor) processNextEvent() error {
	if e.eventQueue.Len() == 0 {
		return fmt.Errorf("no events to process")
	}

	event, err := e.nextEvent()
	if err != nil {
		return err
	}
	e.moved = true
	// The clock never lags a dispatched event: a timer popped ahead of it moves it.
	e.ctx.setClock(math.Max(e.ctx.clock.now, event.Timestamp))
	e.lastEventAt = e.ctx.clock.now

	e.markDispatch()
	mark, at := e.traceMark()
	dispatch, err := e.dispatchEvent(event)
	if err != nil {
		return err
	}
	e.lastDispatch = &dispatch
	e.recordAccept(event, mark, at)
	e.pauseAtBreakpoint()
	return nil
}

// traceMark is where the trace stands before a dispatch, and the clock's instant.
func (e *StateExecutor) traceMark() (int, float64) {
	if tr := e.trace(); tr != nil {
		return tr.mark(), e.ctx.clock.now
	}
	return 0, e.ctx.clock.now
}

// recordAccept records a dispatched signal or call ahead of what its dispatch
// recorded; time and change events are no accepts, their transition records the trigger.
func (e *StateExecutor) recordAccept(event Event, mark int, at float64) {
	tr := e.trace()
	if tr == nil {
		return
	}
	origin := TraceOrigin{At: at, Object: e.self, Behavior: e.stateMachine}
	switch payload := event.Payload.(type) {
	case Message:
		tr.recordAcceptAt(mark, origin, payload.Serial, acceptedEventName(payload), payload.Payload)
	case Call:
		tr.recordAcceptAt(mark, origin, 0, payload.Operation, payload.Args)
	}
}

// markDispatch opens a dispatch's account: where its fired transitions begin,
// with no state hit left staged by a dispatch that failed before pausing.
func (e *StateExecutor) markDispatch() {
	e.breakpointHit, e.dispatchMark = 0, -1
	if !e.keepFired {
		e.releaseFired(len(e.fired))
	}
	e.dispatchMark = len(e.fired)
}

// stagedBreakpoint is the breakpoint vertex the dispatch under way passed or
// entered, nil when none or no dispatch is under way. A pseudostate passed is
// read from the transitions the dispatch fired, so a failed firing stages none.
func (e *StateExecutor) stagedBreakpoint() program.VertexRef {
	if e.dispatchMark < 0 {
		return program.VertexRef{}
	}
	for _, fired := range e.fired[min(e.dispatchMark, len(e.fired)):] {
		if fired.Target.Kind == program.VertexPseudostate && e.breakpointNodes[fired.Target] {
			return fired.Target
		}
	}
	return program.StateVertex(e.breakpointHit)
}

// pauseAtBreakpoint closes the dispatch just done, suspending the machine at the
// breakpoint vertex it passed or entered and leaving whatever is still due —
// the machine's own completion included — to the next run.
func (e *StateExecutor) pauseAtBreakpoint() {
	hit := e.stagedBreakpoint()
	e.breakpointHit, e.dispatchMark = 0, -1
	if hit.IsZero() || e.state != StateRunning {
		return
	}
	e.pausedAt = hit
	e.state = StateSuspended
}

// nextEvent takes the event to dispatch off the queue: the earliest, unless the
// queue leaves several unordered at its head, when the policy draws which goes
// first and the draw is reported; a replay or check refusing the draw takes none.
func (e *StateExecutor) nextEvent() (Event, error) {
	tied := e.eventQueue.tied()
	if e.dispatchAmong != nil {
		tied = e.dispatchAmong
	}
	if len(tied) == 1 {
		event, _ := e.eventQueue.take(tied[0].ID)
		return event, nil
	}
	if len(tied) < 2 {
		return e.eventQueue.Pop(), nil
	}
	choice := ChoicePoint{
		Kind:         choiceDispatchOrder,
		Where:        dispatchWhere(tied[0].Timestamp),
		Alternatives: make([]string, len(tied)),
		File:         e.stateMachine.DocName,
		Span:         e.stateMachine.DeclSpan,
	}
	fps := make([]lower.Footprint, len(tied))
	for i := range tied {
		choice.Alternatives[i] = e.eventLabel(tied[i])
		fps[i] = e.eventFootprint(tied[i])
	}
	choice.alike = e.ctx.heldAlike
	classifyChoice(e.ctx.choiceSerials, &choice, fps, nil)
	scheduling := e.ctx.scheduling()
	choice.Taken = scheduling.choose(choice, nil)
	if err := scheduling.refusal(); err != nil {
		return Event{}, err
	}
	e.noteChoice(choice)
	event, _ := e.eventQueue.take(tied[choice.Taken].ID)
	return event, nil
}

// dispatchWherePrefix opens where a dispatch order names its instant.
const dispatchWherePrefix = "events at t="

// dispatchWhere names the instant a dispatch order was drawn at.
func dispatchWhere(at float64) string {
	return dispatchWherePrefix + semantics.FormatReal(at)
}

// eventLabel names a queued event as a dispatch-order choice lists it: a time
// trigger or a completion by its state and the transition's declared position
// and target, as a transition choice names one; a pool event by what it accepts.
func (e *StateExecutor) eventLabel(event Event) string {
	if trans, ok := event.Payload.(*lower.Transition); ok && event.Type == eventTime {
		transitions := e.transitionsFrom(trans.SourceRef)
		if pos := slices.Index(transitions, trans); pos >= 0 {
			kind := "time"
			if trans.Awaits.Kind == lower.TriggerNone {
				kind = "completion"
			}
			return fmt.Sprintf("%s %s %s", kind, e.nameOfVertex(trans.SourceRef), e.transitionName(transitions, pos))
		}
		return e.transitionDescription(trans)
	}
	return eventName(&event)
}

// Dispatch is what became of an event a step took off the queue: a transition
// fired on it, or nothing was enabled for it and it was dropped; Resumed names
// the states whose do behavior went on from an accept with it.
type Dispatch struct {
	Event   Event
	Fired   bool
	Resumed []string
}

// LastDispatch returns what became of the event the last ProcessNextEvent
// dispatched, false when it dispatched none.
func (e *StateExecutor) LastDispatch() (Dispatch, bool) {
	if e.lastDispatch == nil {
		return Dispatch{}, false
	}
	return *e.lastDispatch, true
}

// FiredTransition is a transition the machine took, by graph-local identity: its id
// and origin and the vertices it left and reached; an entry transition by Entry instead.
type FiredTransition struct {
	Transition program.TransID
	Source     program.VertexRef
	Target     program.VertexRef
	Entry      EntryRef
	Origin     program.Origin
}

// EntryRef names an entry transition by the body it is written in (a state, a region,
// or neither for the machine's own) and its 1-based position there; the zero EntryRef names none.
type EntryRef struct {
	Owner  program.StateID
	Region program.RegionID
	Index  int
}

// IsZero reports whether the reference names no entry transition.
func (r EntryRef) IsZero() bool { return r.Index == 0 }

// KeepFired has the machine keep its firings until FiredSince releases them, as
// a debugger reads them; off (the default), a dispatch keeps only its own.
func (e *StateExecutor) KeepFired(keep bool) {
	e.keepFired = keep
	if !keep {
		e.releaseFired(len(e.fired))
	}
}

// FiredTransitions returns the transitions kept, in firing order: compound
// transitions by segment, fork and join branches, and entry transitions.
func (e *StateExecutor) FiredTransitions() []FiredTransition {
	return slices.Clone(e.fired)
}

// FiredCount counts the transitions taken so far, released ones included: a mark
// to read what a later step fired from.
func (e *StateExecutor) FiredCount() int { return e.firedBase + len(e.fired) }

// FiredSince returns the kept transitions taken since mark, a FiredCount read
// earlier, and releases those before it: the machine keeps only from the last mark.
func (e *StateExecutor) FiredSince(mark int) []FiredTransition {
	e.releaseFired(mark - e.firedBase)
	if len(e.fired) == 0 {
		return nil
	}
	return slices.Clone(e.fired)
}

// releaseFired forgets the oldest n kept transitions, none of the dispatch under
// way, still counting them in FiredCount.
func (e *StateExecutor) releaseFired(n int) {
	n = min(n, len(e.fired))
	if e.dispatchMark >= 0 {
		n = min(n, e.dispatchMark)
	}
	if n <= 0 {
		return
	}
	kept := copy(e.fired, e.fired[n:])
	clear(e.fired[kept:])
	e.fired, e.firedBase = e.fired[:kept], e.firedBase+n
	if e.dispatchMark >= 0 {
		e.dispatchMark -= n
	}
}

// noteFired records transitions taken, skipping any without a declaration.
func (e *StateExecutor) noteFired(transitions ...*lower.Transition) {
	for _, trans := range transitions {
		if trans != nil && trans.Written() {
			e.fired = append(e.fired, e.firedTransition(trans))
		}
	}
}

// firedTransition is trans as the firing log records it.
func (e *StateExecutor) firedTransition(trans *lower.Transition) FiredTransition {
	id := e.transID(trans)
	return FiredTransition{
		Transition: id,
		Source:     trans.SourceRef,
		Target:     trans.TargetRef,
		Origin:     e.graph.TransOrigins[id],
	}
}

// firedEntry is the entry transition at position index of owner's body as the firing
// log records it; lowering gives it no id yet, so the record carries its origin alone.
func (e *StateExecutor) firedEntry(owner bodyRef, index int, entry *lower.EntryTransition) FiredTransition {
	ref := EntryRef{Index: index, Owner: owner.state, Region: owner.region}
	if region := e.graph.HiddenRegion(owner.state); owner.region == 0 && region != 0 {
		ref.Owner, ref.Region = 0, region
	}
	return FiredTransition{
		Target: entryTarget(entry),
		Entry:  ref,
		Origin: entry.Origin,
	}
}

// unfireOnError drops the transitions logged since mark when *err is set: a
// firing that failed midway took none of them.
func (e *StateExecutor) unfireOnError(mark int, err *error) {
	if *err != nil {
		e.fired = e.fired[:mark]
	}
}

// dispatchEvent delivers one event to the active configuration and reports what
// became of it.
func (e *StateExecutor) dispatchEvent(event Event) (Dispatch, error) {
	dispatch := Dispatch{Event: event}
	switch event.Type {
	case eventTime:
		// A time event carries the lowered transition its timer or completion fires.
		if lowerTrans, ok := event.Payload.(*lower.Transition); ok {
			// The timer has expired, so it is no longer running: a transition that
			// does not leave its source state re-arms it for the next round.
			delete(e.timerScheduled, e.transID(lowerTrans))
			sourceState := lowerTrans.SourceRef.State()
			if sourceState != 0 && !e.inActiveConfiguration(sourceState) {
				// The source was left before this event came up, so the transition
				// it carries is stale: firing it would move a state machine that is
				// no longer there.
				return dispatch, nil
			}
			var notes []RunNote
			var err error
			if lowerTrans.Awaits.Kind == lower.TriggerNone && sourceState != 0 {
				if lowerTrans, notes, err = e.chooseCompletion(sourceState, lowerTrans); err != nil || lowerTrans == nil {
					return dispatch, err
				}
			} else if lowerTrans.Awaits.Kind != lower.TriggerNone {
				// The expiry is the one occurrence the trigger's group competes
				// for: the weighted draw among the holding members picks it, as a
				// signal dispatch would.
				for _, groupMember := range e.transitionsFrom(program.StateVertex(sourceState)) {
					if sameTimerGroup(groupMember, lowerTrans) {
						delete(e.timerScheduled, e.transID(groupMember))
					}
				}
				enabled, probeNotes, err := e.enabledTransitions(sourceState, &event)
				if err != nil || len(enabled) == 0 {
					return dispatch, err
				}
				notes = probeNotes
				chosen, choiceNotes, err := e.chooseTransition(dispatchCandidate{
					leaf: sourceState, source: sourceState,
					enabled: enabled, notes: notes,
				}, &event)
				if err != nil || chosen == nil {
					return dispatch, err
				}
				notes = choiceNotes
				lowerTrans = chosen
			}
			// A transition out of a state inside an orthogonal region is region-local:
			// it must not tear down the sibling regions unless its target lies outside
			// the region set. The source may be a composite state enclosing the
			// region's active state, so the region is resolved by containment.
			dispatch.Fired, err = e.firingOn(&event, func() (bool, error) {
				return e.resolveAndFire(sourceState, lowerTrans, &event, notes)
			})
			return dispatch, err
		}

		return dispatch, fmt.Errorf("invalid TimeEvent payload: expected *lower.Transition, got %T", event.Payload)
	default:
		// For general events, broadcast to all active regions
		consumed, resumed, err := e.broadcastEvent(&event)
		if err != nil {
			return dispatch, err
		}
		dispatch.Fired, dispatch.Resumed = consumed, resumed
		return dispatch, nil
	}
}

// broadcastEvent offers an event to the active configuration, reporting whether
// any transition consumed it and the states whose do behavior went on with it.
// An event nothing consumed is dropped by the caller, so "a transition fired"
// and "nothing happened" must not look alike here.
//
// Dispatch selects the transitions to take against the configuration and data the
// event was taken off the queue for, so a state this event entered never reacts to
// it; the do behaviors parked at an accept for it then go on with it, and the
// selected transitions fire one at a time in the order the scheduling policy draws.
func (e *StateExecutor) broadcastEvent(event *Event) (bool, []string, error) {
	selected, err := e.selectTransitions(event)
	if err != nil {
		return false, nil, err
	}
	candidates, err := e.chooseTransitions(selected, event)
	if err != nil {
		return false, nil, err
	}
	// A witness move refused while drawing must stop the dispatch before the do
	// behaviors take the occurrence, so a refused replay changes nothing.
	if err := e.ctx.scheduling().refusal(); err != nil {
		return false, nil, err
	}
	var resumed []string
	if msg, ok := event.Payload.(Message); ok {
		taking, err := e.doBehaviorsTaking(msg, candidates)
		if err != nil {
			return false, nil, err
		}
		if resumed, err = e.resumeDoBehaviors(taking, msg); err != nil {
			return false, resumed, err
		}
	}
	armed := func(candidate dispatchCandidate) (bool, error) {
		unbind, err := e.bindTriggerArguments(candidate.chosen, event)
		defer unbind()
		if err != nil {
			return false, err
		}
		return e.passesGuard(candidate.chosen)
	}
	consumed, err := e.dispatchInOrder(firingWherePrefix+eventName(event), candidates, armed, func(candidate dispatchCandidate, trans *lower.Transition, notes []RunNote) (bool, error) {
		// The guard ran against the pre-dispatch data, so the arguments it read were
		// unbound again; the effect needs them bound.
		unbind, err := e.bindTriggerArguments(trans, event)
		if err != nil {
			unbind()
			return false, fmt.Errorf("state %s: %w", e.nameOfState(candidate.source), err)
		}
		fired, err := e.firingOn(event, func() (bool, error) {
			return e.fireFrom(candidate.source, trans, notes, candidate.route)
		})
		if err != nil {
			return false, fmt.Errorf("fire transition out of %s: %w", e.nameOfState(candidate.source), err)
		}
		return fired, nil
	})
	return consumed, resumed, err
}

// firingOn runs fire with event as the occurrence the transition taken reacts to.
func (e *StateExecutor) firingOn(event *Event, fire func() (bool, error)) (bool, error) {
	saved := e.firingEvent
	e.firingEvent = event
	defer func() { e.firingEvent = saved }()
	fired, err := fire()
	if fired {
		e.callTaken(event)
	}
	return fired, err
}

// dispatchInOrder fires the candidates as queues of one front, drawing which firing's next
// unit runs; a firing left or disarmed by an earlier unit is void. where names the occurrence.
func (e *StateExecutor) dispatchInOrder(
	where string,
	candidates []dispatchCandidate,
	armed func(dispatchCandidate) (bool, error),
	fire func(dispatchCandidate, *lower.Transition, []RunNote) (bool, error),
) (bool, error) {
	chosen := make(map[program.PseudoID]map[program.TransID]bool)
	for _, candidate := range candidates {
		if join := candidate.chosen.TargetRef.Pseudo(); join != 0 && e.pseudoKind(join) == ast.PseudostateJoin {
			if chosen[join] == nil {
				chosen[join] = make(map[program.TransID]bool)
			}
			chosen[join][e.transID(candidate.chosen)] = true
		}
	}
	saved := e.joinChosen
	e.joinChosen = chosen
	defer func() { e.joinChosen = saved }()

	acted := false
	var previewErr error
	gone := func(candidate dispatchCandidate) bool {
		return !e.isActive(candidate.leaf) || e.state.Ended()
	}
	// A guard that cannot be read is left to the firing, which reports the error.
	// An order-dependent verdict instead fails the dispatch as not covered.
	void := func(candidate dispatchCandidate) bool {
		if gone(candidate) {
			return true
		}
		var pass bool
		var err error
		e.preview(func() { pass, err = armed(candidate) })
		if err != nil {
			if errors.Is(err, errOrderDependentPreview) || errors.Is(err, errOrderDependentGuardEffect) {
				previewErr = err
				return true
			}
			return false
		}
		return !pass
	}
	firing := func(candidate dispatchCandidate) error {
		if gone(candidate) {
			return nil
		}
		fired, err := fire(candidate, candidate.chosen, candidate.notes)
		acted = acted || fired
		return err
	}
	firings := e.joinFirings(candidates)
	if len(firings) < 2 {
		for _, candidate := range firings {
			if err := firing(candidate); err != nil {
				return acted, err
			}
		}
		return acted, nil
	}
	err := e.moveWhole(func() error {
		f := e.openFront(ChoiceRegionOrder, where)
		for _, candidate := range firings {
			head := unitHead{
				label: e.exitLabel(candidate.leaf), at: candidate.leaf, span: e.graph.StateSpan(candidate.leaf), void: func() bool { return void(candidate) },
				silent: e.exitIsUnit(candidate.leaf) && e.silentExit(candidate.leaf),
			}
			if join := candidate.chosen.TargetRef.Pseudo(); join != 0 && e.pseudoKind(join) == ast.PseudostateJoin {
				head.label, head.at, head.span, head.silent = e.pseudoName(join)+"(join)", 0, e.vertexSpan(program.PseudoVertex(join)), false
			}
			f.spawnAt(head, unit{run: func() error { return firing(candidate) }, footprint: e.graph.TransitionFootprints()[candidate.chosen]})
		}
		if err := f.drain(); err != nil {
			return err
		}
		return previewErr
	})
	return acted, err
}

// joinFirings keeps one candidate per join; that firing handles the segments
// selected by the dispatch.
func (e *StateExecutor) joinFirings(candidates []dispatchCandidate) []dispatchCandidate {
	firings := make([]dispatchCandidate, 0, len(candidates))
	joins := make(map[program.PseudoID]bool)
	for _, candidate := range candidates {
		if join := candidate.chosen.TargetRef.Pseudo(); join != 0 && e.pseudoKind(join) == ast.PseudostateJoin {
			if joins[join] {
				continue
			}
			joins[join] = true
		}
		firings = append(firings, candidate)
	}
	return firings
}

// dispatchCandidate is the state one active leaf selected for an event, the leaf
// itself or a composite state enclosing it, with the positions of the transitions
// out of it the event enables. Which of them fires, and the state it is routed to,
// is settled only once the candidate survives conflict resolution
// (chooseTransitions); what selecting and choosing found worth noting is recorded
// only if it fires.
type dispatchCandidate struct {
	leaf    program.StateID
	source  program.StateID
	enabled []int
	notes   []RunNote
	chosen  *lower.Transition
	route   route
	event   *Event
}

// selectTransitions picks one source state per leaf active when the event is
// dispatched: a transition out of a composite state is enabled while any of its
// substates is active, so the walk goes outward from the leaf and stops at the
// innermost state with an enabled transition. A false guard does not consume
// the event, so the walk carries on past it. Leaves in sibling regions of one
// composite state select the same state, which the event still leaves only once.
func (e *StateExecutor) selectTransitions(event *Event) ([]dispatchCandidate, error) {
	return e.selectCandidates(func(source program.StateID) ([]int, []RunNote, error) {
		return e.enabledTransitions(source, event)
	})
}

// selectCandidates walks outward from every active leaf, asking enabled which
// transitions that state offers and what finding them noted, and collects one
// candidate per leaf. A state is asked once per dispatch, however many leaves
// reach it.
func (e *StateExecutor) selectCandidates(
	enabled func(program.StateID) ([]int, []RunNote, error),
) ([]dispatchCandidate, error) {
	var candidates []dispatchCandidate
	offered := make(map[program.StateID][]int)
	for _, leaf := range e.activeLeaves() {
		for _, source := range e.getParentChain(leaf) {
			if positions, asked := offered[source]; asked {
				if len(positions) > 0 {
					break
				}
				continue
			}
			positions, notes, err := enabled(source)
			if err != nil {
				return nil, fmt.Errorf("state %s: %w", e.nameOfState(source), err)
			}
			offered[source] = positions
			if len(positions) == 0 {
				continue
			}
			candidates = append(candidates, dispatchCandidate{leaf: leaf, source: source, enabled: positions, notes: notes})
			break
		}
	}
	return candidates, nil
}

// chooseTransitions resolves the dispatch: the candidates not outranked by a nested
// one, each with the one of its enabled transitions that fires drawn once here and
// its route through any junctions read against the pre-dispatch data, for the do
// behaviors taking the occurrence, the firing and the preview alike; a junction
// several branches of which hold is drawn among only as the candidate fires. A
// state outranked by a nested one draws nothing. event is nil for a completion.
func (e *StateExecutor) chooseTransitions(candidates []dispatchCandidate, event *Event) ([]dispatchCandidate, error) {
	chosen := make([]dispatchCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if e.losesToNestedTransition(candidates, candidate) {
			continue
		}
		var err error
		candidate.chosen, candidate.notes, err = e.chooseTransition(candidate, event)
		if err != nil {
			return nil, err
		}
		var route route
		route, err = e.resolveRouteFor(candidate.chosen, event)
		if err != nil {
			return nil, fmt.Errorf("transition out of %s: %w", e.nameOfState(candidate.source), err)
		}
		candidate.route = route
		candidate.event = event
		chosen = append(chosen, candidate)
	}
	return chosen, nil
}

// resolveRouteFor resolves trans's route with the trigger's arguments bound, so a
// pseudostate guard along it reads them as the transition's own guard does.
func (e *StateExecutor) resolveRouteFor(trans *lower.Transition, event *Event) (route, error) {
	if event == nil {
		return e.resolveRoute(trans, nil)
	}
	unbind, err := e.bindTriggerArguments(trans, event)
	defer unbind()
	if err != nil {
		return route{}, err
	}
	return e.resolveRoute(trans, event)
}

// chooseTransition resolves which of the candidate's enabled transitions fires,
// with the choice point it makes ahead of the candidate's notes: a weighted
// enabled set is drawn by the weights its transitions state, the trigger's
// arguments bound for them as they are for a guard. event is nil for a
// completion, a change poll or a route's branch.
func (e *StateExecutor) chooseTransition(candidate dispatchCandidate, event *Event) (*lower.Transition, []RunNote, error) {
	transitions := e.transitionsFrom(program.StateVertex(candidate.source))
	notes := candidate.notes
	pick := 0
	// Weights are validated for a lone enabled transition too, even though it
	// records no choice point and fires with probability 1.
	weights, err := e.transitionWeights(program.StateVertex(candidate.source), transitions, candidate.enabled, event)
	if err != nil {
		return nil, nil, err
	}
	if choice, ok := e.transitionChoice(transitions, candidate.enabled); ok {
		whereOf := func(i int) string {
			return e.transitionWhere(candidate.source, transitions[candidate.enabled[i]])
		}
		pick, err = e.drawTransition(&choice, whereOf, weights)
		if err != nil {
			return nil, nil, err
		}
		choice.File, choice.Span = e.transitionLocation(program.StateVertex(candidate.source), transitions[candidate.enabled[pick]])
		notes = append([]RunNote{choice}, notes...)
	}
	return transitions[candidate.enabled[pick]], notes, nil
}

// drawTransition resolves the choice point to the alternative taken: among the
// enabled weights where the set is weighted, by the policy where it is not;
// Where names the transition taken.
func (e *StateExecutor) drawTransition(choice *ChoicePoint, whereOf func(i int) string, weights []float64) (int, error) {
	if weights == nil {
		pick := e.ctx.scheduling().choose(*choice, whereOf)
		choice.Taken, choice.Where = pick, whereOf(pick)
		return pick, nil
	}
	choice.Weights = weights
	choice.Where = whereOf(0)
	if err := e.ctx.scheduling().chooseWeighted(choice, whereOf); err != nil {
		return 0, err
	}
	choice.Where = whereOf(choice.Taken)
	return choice.Taken, nil
}

// regionOrderChoice is the choice among the states of several regions acting on
// one occasion, the one the policy picks first.
func (e *StateExecutor) regionOrderChoice(where string, states []program.StateID, footprint func(program.StateID) lower.Footprint) ChoicePoint {
	choice := ChoicePoint{
		Kind:         ChoiceRegionOrder,
		Where:        where,
		Alternatives: e.stateNames(states),
		File:         e.stateMachine.DocName,
	}
	fps := make([]lower.Footprint, len(states))
	for i, state := range states {
		fps[i] = footprint(state)
	}
	choice.alike = e.ctx.heldAlike
	classifyChoice(e.ctx.choiceSerials, &choice, fps, nil)
	choice.Taken = e.ctx.scheduling().choose(choice, nil)
	choice.Span = e.graph.StateSpan(states[choice.Taken])
	return choice
}

// stateNames spells each state, qualified by its region's name where two of the
// states share a name, as typed regions' states do.
func (e *StateExecutor) stateNames(states []program.StateID) []string {
	shared := make(map[string]int, len(states))
	for _, state := range states {
		shared[e.nameOfState(state)]++
	}
	names := make([]string, len(states))
	for i, state := range states {
		names[i] = e.nameOfState(state)
		if region := e.regionOf(state); shared[names[i]] > 1 && region != 0 && e.regionName(region) != "" {
			names[i] = e.regionName(region) + "." + names[i]
		}
	}
	return names
}

// losesToNestedTransition reports whether another leaf selected a transition out
// of a state nested inside this candidate's source: two transitions leaving the
// same state are in conflict, and the innermost one wins.
func (e *StateExecutor) losesToNestedTransition(candidates []dispatchCandidate, candidate dispatchCandidate) bool {
	for _, other := range candidates {
		if other.source != candidate.source && e.nestedIn(other.source, candidate.source) {
			return true
		}
	}
	return false
}

// nestedIn reports whether state lies inside the given composite state.
func (e *StateExecutor) nestedIn(state, composite program.StateID) bool {
	for _, ancestor := range e.getParentChain(state)[1:] {
		if ancestor == composite {
			return true
		}
	}
	return false
}

// encloses reports whether the source is the target or contains it, making the
// transition external: KerML exits the source of every transition, so a state
// transitioning to itself is left and entered afresh.
func (e *StateExecutor) encloses(source, target program.StateID) bool {
	if source == 0 || target == 0 {
		return false
	}
	return source == target || e.nestedIn(target, source)
}

// exitStates exits the states being left, innermost first.
func (e *StateExecutor) exitStates(leaving []program.StateID) error {
	for _, state := range leaving {
		if e.exitedByAncestorRegion(state, leaving) {
			continue
		}
		if err := e.exitState(state); err != nil {
			return fmt.Errorf("exit state: %w", err)
		}
	}
	return nil
}

// exitedByAncestorRegion reports whether another state being left owns the region
// the state is active in, and so exits it recursively.
func (e *StateExecutor) exitedByAncestorRegion(state program.StateID, leaving []program.StateID) bool {
	region := e.regionOf(state)
	if region == 0 {
		return false
	}
	owner := e.regionOwner(region)
	for _, other := range leaving {
		if other == owner {
			return true
		}
	}
	return false
}

// activeLeaves returns the innermost active states, ordered by the declaration of
// the regions they lie in rather than by their depth. A state owning an active
// orthogonal region is not a leaf: the event reaches it walking outward. Once
// every one of its regions rests at the state itself, it is the leaf, once.
func (e *StateExecutor) activeLeaves() []program.StateID {
	states := e.activeStates()
	leaves := make([]program.StateID, 0, len(states))
	seen := make(map[program.StateID]bool, len(states))
	for _, state := range states {
		if !e.enclosesActiveRegion(state) && !seen[state] {
			seen[state] = true
			leaves = append(leaves, state)
		}
	}
	paths := make(map[program.StateID][]int, len(leaves))
	for _, leaf := range leaves {
		paths[leaf] = e.regionPath(leaf)
	}
	sort.SliceStable(leaves, func(i, j int) bool {
		return lessPath(paths[leaves[i]], paths[leaves[j]])
	})
	return leaves
}

// regionPath returns the declaration index of every region between the machine
// and the state, outermost first, which orders concurrent states.
func (e *StateExecutor) regionPath(state program.StateID) []int {
	chain := e.getParentChain(state)
	path := make([]int, 0, len(chain))
	for i := len(chain) - 1; i >= 0; i-- {
		region := e.regionOf(chain[i])
		if region == 0 {
			continue
		}
		siblings := e.topRegions()
		if owner := e.regionOwner(region); owner != 0 {
			siblings = e.regionsOf(owner)
		}
		for index, sibling := range siblings {
			if sibling == region {
				path = append(path, index)
				break
			}
		}
	}
	return path
}

// lessPath orders two region paths lexicographically, a shorter path first where
// one prefixes the other.
func lessPath(a, b []int) bool {
	for i := range a {
		if i >= len(b) {
			return false
		}
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return len(a) < len(b)
}

// fireFrom takes a transition whose source is the given active state, which is
// either the active leaf or a composite state enclosing it. A source lying in an
// active orthogonal region moves that region; one outside every active region
// moves the machine's single active hierarchy. notes are recorded only if it fires;
// r is the transition's route as resolveRoute settled it.
func (e *StateExecutor) fireFrom(source program.StateID, trans *lower.Transition, notes []RunNote, r route) (bool, error) {
	defer e.taking(trans, notes).restore()
	if region := e.activeRegionOf(source); region != 0 {
		return e.fireTransitionInRegion(region, trans, r)
	}
	return e.fireTransition(trans, r)
}

// taking puts the executor in the middle of taking trans, selected with notes,
// and returns what puts it back where it was.
func (e *StateExecutor) taking(trans *lower.Transition, notes []RunNote) taken {
	t := taken{exec: e, trans: e.firingTrans, notes: e.firingNotes, activeChoices: len(e.ctx.activeTransitionChoices)}
	e.firingTrans, e.firingNotes = trans, notes
	by := e.ctx.standingOfFor(e.self, e.ctx.model.expressionFootprint(trans.BodyScope, e.guardOf(trans.GuardID)), true)
	by = unionSerials(by, choiceSerialsOf(notes))
	t.control = e.ctx.underControl(by)
	return t
}

func choiceSerialsOf(notes []RunNote) []int64 {
	var by []int64
	for _, n := range notes {
		if c, ok := n.(ChoicePoint); ok && !c.Independent && c.serial != 0 {
			by = unionSerials(by, []int64{c.serial})
		}
	}
	return by
}

// taken is where an executor was before taking a transition: the transition
// and notes it was firing, and the control it ran under.
type taken struct {
	exec          *StateExecutor
	trans         *lower.Transition
	notes         []RunNote
	control       int
	activeChoices int
}

// restore puts the executor back where it was before taking the transition.
func (t taken) restore() {
	t.exec.ctx.releaseTransitionChoices(t.activeChoices)
	t.exec.ctx.releaseControl(t.control)
	t.exec.firingTrans, t.exec.firingNotes = t.trans, t.notes
}

// resolveAndFire takes a transition outside a dispatch, a timer come due, resolving
// its route as it fires; source is as for fireFrom, 0 for the single hierarchy.
func (e *StateExecutor) resolveAndFire(source program.StateID, trans *lower.Transition, event *Event, notes []RunNote) (bool, error) {
	if trans.Awaits.Kind == lower.TriggerNone {
		event = nil
	}
	r, err := e.resolveRouteFor(trans, event)
	if err != nil {
		if errors.Is(err, errNoWayThrough) {
			return false, nil
		}
		return false, err
	}
	if source != 0 {
		return e.fireFrom(source, trans, notes, r)
	}
	defer e.taking(trans, notes).restore()
	return e.fireTransition(trans, r)
}

// chooseCompletion resolves which completion transition out of source fires on
// the completion event dispatched carries: every completion transition of the
// state has its guard read now, the policy draws one of those enabled as a
// transition choice and the state's other completion events leave the queue,
// one completion occurrence firing one transition. None enabled fires nothing.
func (e *StateExecutor) chooseCompletion(source program.StateID, dispatched *lower.Transition) (*lower.Transition, []RunNote, error) {
	queued := e.eventQueue.completionsOf(program.StateVertex(source))
	// The others leave the queue only once the draw stands: a refused replay changes nothing.
	drain := func() {
		for _, ev := range queued {
			e.eventQueue.take(ev.ID)
		}
	}
	transitions := e.transitionsFrom(program.StateVertex(source))
	if completionCount(transitions) < 2 {
		// Nothing to choose among: a lone weighted completion's weight is
		// validated only once its guard and route hold.
		var ok bool
		var err error
		e.preview(func() { ok, err = e.completionEnabled(dispatched) })
		if err != nil {
			if dispatched.Probability != nil {
				return nil, nil, fmt.Errorf("eval completion guard: %w", err)
			}
			drain()
			return dispatched, nil, nil
		}
		if !ok {
			drain()
			return nil, nil, nil
		}
		if dispatched.Probability != nil {
			if _, err := e.transitionWeights(program.StateVertex(source), transitions, []int{slices.Index(transitions, dispatched)}, nil); err != nil {
				return nil, nil, err
			}
		}
		drain()
		return dispatched, nil, nil
	}
	var enabled []int
	var notes []RunNote
	for pos, trans := range transitions {
		if trans.Awaits.Kind != lower.TriggerNone {
			continue
		}
		var ok bool
		var err error
		if len(enabled) > 0 {
			// As for a triggered event: once one is enabled, a later one whose guard
			// cannot be read is noted as an alternative not taken, not an error.
			e.preview(func() { ok, err = e.completionEnabled(trans) })
			if err != nil {
				notes = append(notes, e.unevaluableTransition(source, transitions, pos, err))
				ok = false
			}
		} else if ok, err = e.completionEnabled(trans); err != nil {
			return nil, nil, fmt.Errorf("eval completion guard: %w", err)
		}
		if ok {
			enabled = append(enabled, pos)
		}
	}
	if len(enabled) == 0 {
		drain()
		return nil, nil, nil
	}
	weights, err := e.transitionWeights(program.StateVertex(source), transitions, enabled, nil)
	if err != nil {
		return nil, nil, err
	}
	choice, ok := e.transitionChoice(transitions, enabled)
	if !ok {
		drain()
		return transitions[enabled[0]], notes, nil
	}
	whereOf := func(i int) string { return e.transitionWhere(source, transitions[enabled[i]]) }
	pick, err := e.drawTransition(&choice, whereOf, weights)
	if err != nil {
		return nil, nil, err
	}
	choice.File, choice.Span = e.transitionLocation(program.StateVertex(source), transitions[enabled[pick]])
	if err := e.ctx.scheduling().refusal(); err != nil {
		return nil, nil, err
	}
	drain()
	return transitions[enabled[pick]], append(notes, choice), nil
}

// completionCount is how many of the transitions are completion transitions.
func completionCount(transitions []*lower.Transition) int {
	n := 0
	for _, trans := range transitions {
		if trans.Awaits.Kind == lower.TriggerNone {
			n++
		}
	}
	return n
}

// completionEnabled reports whether a completion transition can fire now: its
// guard holds and its route has a static way through.
func (e *StateExecutor) completionEnabled(trans *lower.Transition) (bool, error) {
	pass, err := e.passesGuard(trans)
	if err != nil || !pass {
		return false, err
	}
	return e.routeAvailable(trans, nil)
}

// transitionDecided records what selecting the transition now firing noted, its
// guard having passed its final reading, then what settling its route r noted;
// the route is returned with its notes taken.
func (e *StateExecutor) transitionDecided(r route) route {
	e.noteAll(e.firingNotes)
	e.firingNotes = nil
	e.ctx.withTransitionChoices(choiceSerialsOf(r.notes))
	e.noteAll(r.notes)
	r.notes = nil
	return r
}

// activeRegionOf returns the innermost active orthogonal region the state is
// declared in, or 0 when it lies outside every active region.
func (e *StateExecutor) activeRegionOf(state program.StateID) program.RegionID {
	for _, ancestor := range e.getParentChain(state) {
		region := e.regionOf(ancestor)
		if region == 0 {
			continue
		}
		if e.regionIsActive(region) {
			return region
		}
	}
	return 0
}

// enclosesActiveRegion reports whether the state owns an orthogonal region with
// an active state below it or one waiting at a join.
func (e *StateExecutor) enclosesActiveRegion(state program.StateID) bool {
	for _, region := range e.regionsOf(state) {
		active, ok := e.regionActive(region)
		if ok && active != state {
			return true
		}
		if !ok && e.regionWaitingAtJoin(region) {
			return true
		}
	}
	return false
}

// enabledTransitions returns the positions of the transitions out of state that
// this event triggers and whose guards hold, none when the state cannot react to
// it. A transition whose guard is false does not consume the event, so a later
// one still gets its chance. Selection leaves the machine's data as it was: the
// caller binds the trigger's arguments again before firing. Every transition is
// examined so that several enabled at once are a choice point; the notes are
// the caller's to record if a transition fires.
func (e *StateExecutor) enabledTransitions(state program.StateID, event *Event) ([]int, []RunNote, error) {
	var enabled []int
	var notes []RunNote
	if e.entryParked(state) {
		return nil, nil, nil // the entry runs to its end before the state can be left
	}
	transitions := e.transitionsFrom(program.StateVertex(state))
	// Once one is enabled the transition is decided; the rest are probed only to
	// report the choice, which leaves the run as it was.
	for i, trans := range transitions {
		var ok bool
		if len(enabled) > 0 {
			var unevaluable *UnevaluableGuard
			var err error
			if ok, unevaluable, err = e.probeTransition(state, transitions, i, event); err != nil {
				return nil, nil, err
			}
			if unevaluable != nil {
				notes = append(notes, *unevaluable)
			}
		} else {
			var err error
			if ok, err = e.transitionEnabled(trans, event); err != nil {
				return nil, nil, err
			}
		}
		if ok {
			enabled = append(enabled, i)
		}
	}
	return enabled, notes, nil
}

// probeTransition reads whether the transition at position i out of state reacts
// to event once another already does, as a probe the context undoes whole. One
// that cannot be evaluated is not selected and is returned as the note to record.
func (e *StateExecutor) probeTransition(state program.StateID, transitions []*lower.Transition, i int, event *Event) (bool, *UnevaluableGuard, error) {
	var ok bool
	var err error
	transition := transitions[i]
	e.preview(func() { ok, err = e.transitionEnabled(transition, event) })
	if err != nil {
		if errors.Is(err, errOrderDependentPreview) || errors.Is(err, errOrderDependentGuardEffect) {
			return false, nil, err
		}
		note := e.unevaluableTransition(state, transitions, i, err)
		return false, &note, nil
	}
	return ok, nil, nil
}

// transitionEnabled reports whether trans reacts to event: its trigger and guard
// hold and its route has a static way through.
func (e *StateExecutor) transitionEnabled(trans *lower.Transition, event *Event) (bool, error) {
	matches, err := e.matchesEvent(trans, event)
	if err != nil || !matches {
		return false, err
	}
	// A call trigger's arguments are bound before the guard runs: the guard is
	// written against the parameters the trigger declares. A transition that
	// does not fire must leave no trace of them in the machine's data.
	unbind, err := e.bindTriggerArguments(trans, event)
	if err != nil {
		unbind()
		return false, err
	}
	pass, err := e.passesGuard(trans)
	unbind()
	if err != nil || !pass {
		return false, err
	}
	return e.routeAvailable(trans, event)
}

// transitionChoice is the transitions out of state enabled for one event, at
// their declared positions, as a choice point; there is none under two. pick is
// the position in enabled of the one that fires.
func (e *StateExecutor) transitionChoice(transitions []*lower.Transition, enabled []int) (ChoicePoint, bool) {
	if len(enabled) < 2 {
		return ChoicePoint{}, false
	}
	alts := make([]string, len(enabled))
	for i, pos := range enabled {
		alts[i] = e.transitionName(transitions, pos)
	}
	choice := ChoicePoint{Kind: ChoiceTransition, Alternatives: alts}
	classifyExclusive(e.ctx.choiceSerials, &choice, e.transitionFootprints(transitions, enabled))
	return choice, true
}

// transitionFootprints is what each transition at the enabled positions may touch.
func (e *StateExecutor) transitionFootprints(transitions []*lower.Transition, enabled []int) []lower.Footprint {
	footprints, branches := e.graph.TransitionFootprints(), e.graph.BranchFootprints()
	fps := make([]lower.Footprint, len(enabled))
	for i, pos := range enabled {
		trans := transitions[pos]
		if trans.SourceRef.State() != 0 {
			fps[i] = footprints[trans]
		} else {
			fps[i] = branches[trans]
		}
	}
	return fps
}

// transitionWeights evaluates the weight each transition out of source states
// for itself, read where its guard is, nil when none of the enabled is
// weighted: an unweighted set draws as it always has. A weighted transition
// enabled beside an unweighted one, an evaluated weight that is no probability,
// a group whose weights do not sum to 1 or no enabled weight positive at all is
// the typed error, mirroring what a decision reports. Every transition of a
// group an enabled transition belongs to is weighed, not only the enabled.
func (e *StateExecutor) transitionWeights(source program.VertexRef, transitions []*lower.Transition, enabled []int, event *Event) ([]float64, error) {
	firstWeighted := -1
	for _, pos := range enabled {
		if transitions[pos].Probability != nil {
			firstWeighted = pos
			break
		}
	}
	if firstWeighted < 0 {
		return nil, nil
	}
	w := &weighing{e: e, source: source, transitions: transitions, event: event, firstWeighted: firstWeighted, evaluated: make(map[int]float64)}
	// The whole distribution of a group is checked, as a decision's is: every
	// member's weight is a probability and they sum to 1, the enabled or not.
	for _, group := range e.graph.TransitionGroupsOf(source, transitions) {
		if !slices.ContainsFunc(group, func(pos int) bool { return slices.Contains(enabled, pos) }) {
			continue
		}
		if err := w.weighGroup(group); err != nil {
			return nil, err
		}
	}
	weights := make([]float64, len(enabled))
	for i, pos := range enabled {
		if transitions[pos].Probability == nil {
			return nil, w.unweighted(pos)
		}
		weights[i] = w.evaluated[pos]
	}
	if _, err := checkWeights(e.weightWhere(source, transitions, enabled[0]), weights); err != nil {
		return nil, err
	}
	return weights, nil
}

// weighing evaluates the weights of the transitions out of one source.
type weighing struct {
	e             *StateExecutor
	source        program.VertexRef
	transitions   []*lower.Transition
	event         *Event
	firstWeighted int
	evaluated     map[int]float64
}

func (w *weighing) where(pos int) string { return w.e.weightWhere(w.source, w.transitions, pos) }

func (w *weighing) name(pos int) string { return w.e.transitionName(w.transitions, pos) }

func (w *weighing) unweighted(pos int) error {
	return fmt.Errorf("%w: %s: %s is unweighted while %s carries a weight",
		errBranchWeights, w.where(pos), w.name(pos), w.name(w.firstWeighted))
}

// weighGroup evaluates every weight of a group and checks they sum to 1.
func (w *weighing) weighGroup(group []int) error {
	total := 0.0
	for _, pos := range group {
		if w.transitions[pos].Probability == nil {
			return w.unweighted(pos)
		}
		weight, err := w.evalWeight(pos)
		if err != nil {
			return err
		}
		if !lower.WeightInRange(weight) {
			return fmt.Errorf("%w: %s: weight of %s is %s, not a probability in [0, 1]",
				errBranchWeights, w.where(pos), w.name(pos), FormatWeight(weight))
		}
		w.evaluated[pos] = weight
		total += weight
	}
	if math.Abs(total-1) > lower.ProbabilityTolerance {
		return fmt.Errorf("%w: %s: the weights of its transitions sum to %s, not 1.0",
			errBranchWeights, w.where(group[0]), FormatWeight(total))
	}
	return nil
}

// evalWeight evaluates one transition's weight where its guard is, the
// trigger's arguments bound from the event it reacts to.
func (w *weighing) evalWeight(pos int) (float64, error) {
	trans := w.transitions[pos]
	if w.event != nil && trans.Awaits.Kind != lower.TriggerNone {
		unbind, err := w.e.bindTriggerArguments(trans, w.event)
		defer unbind()
		if err != nil {
			return 0, fmt.Errorf("%w: %s: weight of %s: %v", errBranchWeights, w.where(pos), w.name(pos), err)
		}
	}
	val, err := w.e.evalTransitionStep(trans, trans.Probability.ExprID, trans.BodyScope)
	if err != nil {
		return 0, fmt.Errorf("%w: %s: weight of %s: %v", errBranchWeights, w.where(pos), w.name(pos), err)
	}
	val = soleElement(val)
	if val.Kind != ValConst || !val.Const.IsNumeric() {
		return 0, fmt.Errorf("%w: %s: weight of %s is %s, not a number",
			errBranchWeights, w.where(pos), w.name(pos), DescribeValue(val))
	}
	return asReal(val.Const), nil
}

// weightWhere names the state and the event the transition at pos reacts to,
// or the pseudostate its branches leave, for a message about its weight.
func (e *StateExecutor) weightWhere(source program.VertexRef, transitions []*lower.Transition, pos int) string {
	switch ref := source; ref.Kind {
	case program.VertexState:
		s := ref.State()
		return e.transitionWhere(s, transitions[pos])
	case program.VertexPseudostate:
		s := ref.Pseudo()
		return e.pseudostateWhere(s)
	}
	return "transitions"
}

// unevaluableTransition is the transition at position pos out of state, probed
// once another was enabled, as the note that it cannot be evaluated.
func (e *StateExecutor) unevaluableTransition(state program.StateID, transitions []*lower.Transition, pos int, err error) UnevaluableGuard {
	trans := transitions[pos]
	file, span := e.transitionLocation(program.StateVertex(state), trans)
	if trans.Guarded() {
		span = trans.GuardAt().Span
	}
	return UnevaluableGuard{
		Where:       e.transitionWhere(state, trans),
		Alternative: e.transitionName(transitions, pos),
		Reason:      err.Error(),
		File:        file,
		Span:        span,
	}
}

// transitionName names a transition out of a state by declared position and target.
func (e *StateExecutor) transitionName(transitions []*lower.Transition, pos int) string {
	return fmt.Sprintf("%d->%s", pos+1, e.nameOfVertex(transitions[pos].TargetRef))
}

// transitionWhere names the state and the event trans reacts to, for a note.
func (e *StateExecutor) transitionWhere(state program.StateID, trans *lower.Transition) string {
	where := "state " + e.nameOfState(state)
	if name := trans.Awaits.Name; name != "" {
		where += " on " + name
	}
	return where
}

// transitionLocation is where trans was declared, or its vertex when it has no declaration.
func (e *StateExecutor) transitionLocation(vertex program.VertexRef, trans *lower.Transition) (string, source.Span) {
	file := e.stateMachine.DocName
	if trans.Scope != nil && trans.Scope.DocName() != "" {
		file = trans.Scope.DocName()
	}
	if trans.Written() {
		return file, trans.Origin.Span
	}
	site, _ := e.graph.VertexSite(vertex)
	return file, site.Span
}

// bindTriggerArguments binds the parameters a call trigger declares to the
// arguments of the invocation, so the transition's guard and effect can read
// them. It returns the function restoring the machine's data to what it held
// before, for the caller to run when the transition does not fire.
func (e *StateExecutor) bindTriggerArguments(trans *lower.Transition, event *Event) (func(), error) {
	if len(trans.Accepted) == 0 {
		return func() { /* nothing was bound */ }, nil
	}
	unbind := e.restoreData(trans.Accepted)
	if trans.Awaits.Kind == lower.TriggerAccept {
		return unbind, e.bindAcceptPayload(trans.Accepted, trans.SignalType, trans.Scope, event)
	}
	if trans.Awaits.Kind != lower.TriggerCall {
		return unbind, fmt.Errorf("trigger binding %s: a %s trigger binds nothing", trans.Accepted[0], trans.Awaits.Name)
	}
	call, ok := event.Payload.(Call)
	if !ok {
		return unbind, fmt.Errorf("call trigger %s: event carries %T, not an operation invocation",
			trans.Operation, event.Payload)
	}
	for _, param := range trans.Accepted {
		value, ok := call.Args[param]
		if !ok {
			return unbind, fmt.Errorf("call trigger %s: invocation carries no argument %q",
				call.Operation, param)
		}
		e.bindData(param, value)
	}
	return unbind, nil
}

// bindAcceptPayload binds the name an accept gave its payload
// (`accept msg : Warning`) to the value the accepted occurrence carries, for the
// transition's guard, effect and the behaviors its firing performs to read.
func (e *StateExecutor) bindAcceptPayload(names []string, signal lower.TypeName, scope *symbols.Scope, event *Event) error {
	name := names[0]
	msg, ok := event.Payload.(Message)
	if !ok {
		return fmt.Errorf("accept %s: event carries %T, not a message", name, event.Payload)
	}
	value, err := e.ctx.acceptedValueAs(&msg, signal, scope)
	if err != nil {
		return fmt.Errorf("accept %s: %w", name, err)
	}
	places := make([]lower.Place, len(names))
	for i, n := range names {
		if e.declaresAttribute(n) {
			if err := e.ctx.checkMutable(e.graph.Scope, func() string { return "accept " + n }, n); err != nil {
				return err
			}
		}
		places[i] = lower.Place{Name: n}
	}
	event.Payload = msg
	for _, n := range names {
		e.bindData(n, value)
	}
	e.ctx.acceptMarks(places, msg.dependence)
	return nil
}

// orAnonymousSignal names the signal a message carries for a diagnostic.
func orAnonymousSignal(signalType string) string {
	if signalType == "" {
		return "the accepted message"
	}
	return "the accepted " + signalType
}

// restoreSharedData snapshots the named entries of the machine's data and returns
// the function putting them back, deleting the ones that were not there before.
func (e *StateExecutor) restoreSharedData(names []string) func() {
	saved := make(map[string]Value, len(names))
	held := make(map[string]bool, len(names))
	cells := make(map[string]bodyCellState, len(names))
	for _, name := range names {
		value, ok := e.stateData[name]
		saved[name], held[name] = value, ok
		cells[name] = bodyCellStateOf(e.stateCells, name)
	}
	return func() {
		for name, wasHeld := range held {
			if wasHeld {
				e.ctx.writeBodyValue(e.stateCells, e.stateData, name, saved[name])
			} else {
				e.ctx.clearBodyValue(e.stateCells, e.stateData, name)
			}
			e.ctx.restoreBodyCellState(e.stateCells, name, cells[name])
		}
	}
}

// sameTimerGroup reports whether two transitions out of one source share a
// trigger spelling, so a timer queued for one is the occurrence both compete
// for. Completion transitions never share: each arms its own timer.
func sameTimerGroup(a, b *lower.Transition) bool {
	if !b.Awaits.Kind.Timed() {
		return false
	}
	return a.SourceRef == b.SourceRef && lower.TriggerKey(a) == lower.TriggerKey(b)
}

// matchesEvent checks if a transition matches the given event. Resolving the
// port a `via` names may materialize it, which can fail.
func (e *StateExecutor) matchesEvent(trans *lower.Transition, event *Event) (bool, error) {
	// Completion transition (nil trigger) doesn't match external events
	if trans.Awaits.Kind == lower.TriggerNone {
		return false, nil
	}

	switch event.Type {
	case eventChange:
		// A change occurrence is the poll that observed the rise: it takes the
		// change-triggered transitions whose condition rose in it, not yet latched.
		poll, ok := event.Payload.(*changePoll)
		return ok && e.triggerMatches(trans, event) && poll.condition[trans] && !e.changeFired[e.transID(trans)], nil

	case eventAccept, eventCall:
		if !e.triggerMatches(trans, event) {
			return false, nil
		}
		// A transfer is taken by the trigger whose receiver it reaches: the port
		// a `via` names, or the performer itself when it names none.
		msg, ok := event.Payload.(Message)
		if !ok {
			return trans.Via == "", nil
		}
		return e.transitionReached(trans, msg)

	case eventTime:
		// A timer expiry is the one occurrence its whole same-spelled group
		// competes for: the payload names the group's first member.
		if transPayload, ok := event.Payload.(*lower.Transition); ok {
			return trans == transPayload || sameTimerGroup(trans, transPayload), nil
		}
		return false, nil

	default:
		return false, nil
	}
}

// triggerMatches reports whether a transition's trigger reacts to an event.
func (e *StateExecutor) triggerMatches(trans *lower.Transition, event *Event) bool {
	switch event.Type {
	case eventAccept:
		msg, ok := event.Payload.(Message)
		return ok && trans.Awaits.Kind == lower.TriggerAccept && e.triggerSignalMatches(trans, msg)

	case eventCall:
		call, ok := event.Payload.(Call)
		if !ok || trans.Awaits.Kind != lower.TriggerCall {
			return false
		}
		// A trigger naming an operation fires only for that operation; a trigger
		// naming none fires for any call.
		if trans.Operation != "" && trans.Operation != call.Operation {
			return false
		}
		// A trigger declaring parameters fires only for a call carrying an
		// argument of each declared name; `op()` takes the call whatever it carries.
		for _, param := range trans.Parameters {
			if _, ok := call.Args[param]; !ok {
				return false
			}
		}
		// A call of a declared operation fires only the triggers naming that one.
		return call.Declared == nil || slices.Contains(e.callTriggerOperations(trans), call.Declared)

	case eventChange:
		// Re-evaluate condition (pollChangeEvents is the primary driver); here we
		// just verify it is a change trigger with a condition.
		return trans.Awaits.Kind == lower.TriggerChange && trans.TriggerExprID != 0

	default:
		return false
	}
}

// fireTransition takes a state transition, reporting whether it was taken: one
// whose guard is false leaves the machine where it is; one whose route is open
// at a junction draw has the draw made as the move begins.
func (e *StateExecutor) fireTransition(trans *lower.Transition, r route) (fired bool, err error) {
	defer e.unfireOnError(len(e.fired), &err)
	pass, err := e.passesGuard(trans)
	if err != nil || !pass {
		return false, err
	}
	// Fork, join and history reshape the active configuration rather than moving
	// to a single state, so they are fired whole; a join decides itself once ready.
	if ps := trans.TargetRef.Pseudo(); ps != 0 && e.isSynchronizationTarget(program.PseudoVertex(ps)) {
		switch e.pseudoKind(ps) {
		case ast.PseudostateFork:
			e.transitionDecided(r)
			return true, e.fireForkTransition(trans, ps)
		case ast.PseudostateJoin:
			return e.fireJoinTransition(trans, ps, r)
		default:
			return true, e.fireHistoryTransition(trans, ps, e.transitionDecided(r))
		}
	}
	if !r.settled() {
		return false, fmt.Errorf("transition target state not found")
	}
	return true, e.transitionTo(trans, e.transitionDecided(r))
}

// moveOrigin is the state a move of the single active hierarchy starts from: the
// active simple state, or the composite state whose regions hold the configuration.
func (e *StateExecutor) moveOrigin() program.StateID {
	if current := e.getCurrentState(); current != 0 {
		return current
	}
	return e.activeCompositeOwner()
}

// moveBoundary is the state a move from current to target stops exiting at: their
// least common ancestor, or the parent of a source that encloses the target, which
// an external transition leaves even so.
func (e *StateExecutor) moveBoundary(current program.StateID, trans *lower.Transition, target program.StateID) program.StateID {
	lca := e.getLCA(current, target)
	if source := trans.SourceRef.State(); source != 0 && e.encloses(source, target) {
		lca = e.parentOf(source)
	}
	return lca
}

// exitPath lists from and its ancestors up to but excluding stop, innermost first;
// within a region it ends at the region's boundary as well.
func (e *StateExecutor) exitPath(from, stop program.StateID, within program.RegionID) []program.StateID {
	var path []program.StateID
	for current := from; current != 0 && current != stop; current = e.parentOf(current) {
		if within != 0 && !e.regionContains(within, current) {
			break
		}
		path = append(path, current)
	}
	return path
}

// transitionTo moves the active configuration from the current state along r:
// exit up to the least common ancestor, run the transition effects, then enter
// down to the target, resolving any choice on the way once the effects into it ran.
func (e *StateExecutor) transitionTo(trans *lower.Transition, r route) error {
	return e.transitionToInto(trans, r, nil)
}

// transitionToInto is transitionTo with branches naming the state each
// orthogonal region entered on the way must start in, which is how a history
// pseudostate restores a recorded configuration rather than the initial one.
func (e *StateExecutor) transitionToInto(trans *lower.Transition, r route, branches map[program.RegionID]program.StateID) error {
	currentState := e.moveOrigin()
	return e.travel(trans, currentState, r,
		func(target program.StateID) []program.StateID { return e.exitedByMove(currentState, trans, target) },
		func(target program.StateID) []program.StateID { return e.enteredByMove(currentState, trans, target) },
		func(effects []routeEffect, target program.StateID) error {
			return e.moveTo(trans, currentState, effects, target, branches)
		})
}

// moveTo finishes a move of the single active hierarchy from currentState to
// targetState: the exits still to make, the effects, then the entries.
func (e *StateExecutor) moveTo(trans *lower.Transition, currentState program.StateID, effects []routeEffect, targetState program.StateID, branches map[program.RegionID]program.StateID) error {
	// The trace's source name has to be read before the move, not after it.
	fromName := ""
	if currentState != 0 {
		fromName = e.nameOfState(currentState)
	}
	lca := e.moveBoundary(currentState, trans, targetState)
	immediate, entryEffects := e.routeEntryFrontEffects(effects, e.descendantChain(lca, targetState), targetState)
	previousEffects := e.pendingRouteEntryEffects
	e.pendingRouteEntryEffects = cloneRouteEntryEffects(previousEffects)
	if e.pendingRouteEntryEffects == nil && len(entryEffects) > 0 {
		e.pendingRouteEntryEffects = make(map[program.RegionID][]routeEffect)
	}
	for region, routeEffects := range entryEffects {
		e.pendingRouteEntryEffects[region] = append(e.pendingRouteEntryEffects[region], routeEffects...)
	}
	defer func() { e.pendingRouteEntryEffects = previousEffects }()

	// Exit states (deepest to shallowest)
	if err := e.exitStates(e.exitPath(currentState, lca, 0)); err != nil {
		return err
	}

	if err := e.runEffects(immediate, e.descendantChain(lca, targetState)); err != nil {
		return err
	}
	if lca == targetState {
		return e.completeInto(trans, fromName, targetState)
	}
	return e.enterBelow(trans, fromName, lca, targetState, branches)
}

func (e *StateExecutor) routeEntryFrontEffects(
	effects []routeEffect,
	chain []program.StateID,
	target program.StateID,
) ([]routeEffect, map[program.RegionID][]routeEffect) {
	entering := make(map[program.StateID]bool, len(chain))
	for _, state := range chain {
		entering[state] = true
	}
	var immediate []routeEffect
	byRegion := make(map[program.RegionID][]routeEffect)
	for _, effect := range effects {
		source := effect.segment.SourceRef.Pseudo()
		ok := source != 0
		if !ok {
			immediate = append(immediate, effect)
			continue
		}
		region := e.graph.PseudostateRegionOf(source)
		owner := e.regionOwner(region)
		if region == 0 || owner == 0 || !entering[owner] ||
			e.regionUnder(owner, target) != region {
			immediate = append(immediate, effect)
			continue
		}
		byRegion[region] = append(byRegion[region], effect)
	}
	return immediate, byRegion
}

// enterBelow finishes a move whose exits and effects are done: it enters the
// states below lca down to targetState, then the target's own start.
func (e *StateExecutor) enterBelow(trans *lower.Transition, fromName string, lca, targetState program.StateID, branches map[program.RegionID]program.StateID) error {
	e.ctx.noteTransitionTaken(e.self, e.stateMachine, e.sourcePathNames(trans, fromName), e.statePathNames(targetState), trans)
	_, leaf, err := e.enterToward(lca, targetState, branches)
	if err != nil {
		return err
	}
	if e.state == StateTerminated {
		clear(e.enteredAhead)
		return nil
	}

	if err := e.settleEntered(leaf); err != nil {
		return fmt.Errorf("complete state machine: %w", err)
	}

	// Record trace
	if e.trace() != nil {
		eventName := trans.Awaits.Name
		e.trace().RecordStateTransition(e.traceOrigin(), fromName, e.nameOfState(targetState), eventName)
	}

	return nil
}

// completeIfDone acts on what entering target completed: a composite state
// whose body reached `done` schedules its own completion transitions, and the
// machine completes once its own body or every top-level region has.
func (e *StateExecutor) completeIfDone(target program.StateID) error {
	if err := e.scheduleCompletedComposites(target); err != nil {
		return err
	}
	if !e.machineComplete() {
		return nil
	}
	// A dispatch pausing at a breakpoint shows the completion vertex it reached;
	// the machine completes once resumed.
	if !e.stagedBreakpoint().IsZero() {
		e.completionDue = true
		return nil
	}
	return e.completeMachine()
}

// completeMachine finishes the machine off its completion vertex: its exit
// behaviors run, it completes and its performance ends.
func (e *StateExecutor) completeMachine() error {
	e.completionDue = false
	if err := e.exitMachine(); err != nil {
		return err
	}
	if err := e.ctx.freezeBodyCells(e.stateCells); err != nil {
		return err
	}
	e.state = StateCompleted
	e.ctx.endPerformanceLife(e.occurrence)
	return nil
}

// terminateMachine ends the machine's performance at the terminate action a
// transition reached (SysML v2 §7.18.3): no state is exited and no exit behavior
// runs; the do behaviors under way are abandoned, and no state stays active.
func (e *StateExecutor) terminateMachine(fromName string, trans *lower.Transition, stop *ast.Usage) error {
	if err := e.ctx.freezeBodyCells(e.stateCells); err != nil {
		return err
	}
	name, _ := ast.EffectiveName(stop)
	e.ctx.noteTransitionTaken(e.self, e.stateMachine, []string{fromName}, []string{name}, trans)
	if e.trace() != nil {
		event := ""
		if trans != nil {
			event = trans.Awaits.Name
		}
		e.trace().RecordStateTransition(e.traceOrigin(), fromName, name, event)
	}
	abandoned := e.abandonMachine()
	if e.trace() != nil {
		e.trace().recordStateTerminate(e.traceOrigin(), name, abandoned)
	}
	e.state = StateTerminated
	e.ctx.endPerformanceLife(e.occurrence)
	return nil
}

// abandonMachine leaves no state active without exiting any: the do behaviors under
// way end where they are, and their states are returned in entry order.
func (e *StateExecutor) abandonMachine() []string {
	var abandoned []string
	for _, act := range e.doActions {
		abandoned = append(abandoned, e.nameOfState(act.state))
		if act.run != nil {
			e.endDoRun(act.run)
			act.run = nil
		}
	}
	clear(e.doActions)
	e.doActions = e.doActions[:0]
	e.clearEntryState()
	e.activeConfig.reset()
	e.stateStack = nil
	e.completionDue = false
	// Nothing dispatches on an ended machine: what it queued is discarded.
	e.eventQueue.withdraw(func(Event) bool { return true })
	clear(e.timerScheduled)
	e.changeWaits = nil
	e.clearJoinArrivals()
	e.machineExited = true
	return abandoned
}

// scheduleCompletedComposites schedules the completion transitions of each
// composite state that entering target completed, in region order.
func (e *StateExecutor) scheduleCompletedComposites(target program.StateID) error {
	var completed []program.StateID
	for _, leaf := range e.activeLeavesBelow(target) {
		composite := e.completedComposite(leaf)
		if composite != 0 && !slices.Contains(completed, composite) {
			completed = append(completed, composite)
		}
	}
	for _, composite := range completed {
		if err := e.scheduleCompletionTransitions(composite); err != nil {
			return fmt.Errorf("schedule completion of state %s: %w", e.nameOfState(composite), err)
		}
	}
	return nil
}

// completedComposite is the declared composite state that leaf, a completion
// vertex just entered, completed: the nearest one enclosing it whose body is
// now complete. It is 0 when leaf completes the machine's own body or a
// region of a state still running.
func (e *StateExecutor) completedComposite(leaf program.StateID) program.StateID {
	if !e.graph.Completing(leaf) {
		return 0
	}
	for state := e.parentOf(leaf); state != 0; state = e.parentOf(state) {
		if !e.stateComplete(state) {
			return 0
		}
		if !e.hidden(state) {
			return state
		}
	}
	return 0
}

// machineComplete reports whether the machine's own body reached `done`, or
// every one of its top-level regions did.
func (e *StateExecutor) machineComplete() bool {
	if len(e.topRegions()) == 0 {
		for _, active := range e.activeStates() {
			if e.graph.Completing(active) && e.parentOf(active) == 0 {
				return true
			}
		}
		return false
	}
	for _, region := range e.topRegions() {
		if !e.regionComplete(region) {
			return false
		}
	}
	return true
}

// completeInto finishes a transition into a still active ancestor: the target is
// not re-entered and the region the source left completes (PSSM 8.5.8).
func (e *StateExecutor) completeInto(trans *lower.Transition, fromName string, target program.StateID) error {
	e.stateStack = e.rootToLeaf(target)
	if e.composite(target) {
		if e.stateComplete(target) {
			if err := e.scheduleCompletionTransitions(target); err != nil {
				return fmt.Errorf("schedule completion of state %s: %w", e.nameOfState(target), err)
			}
		}
	} else {
		// The body completed: its history keeps no substate to restore.
		if record := e.history[target]; record != nil {
			record.child = 0
		}
		onPath := e.branchesTo(0, target)
		for region, state := range onPath {
			e.setRegionState(region, state)
		}
		if len(onPath) == 0 && len(e.activeConfig.regionStates) == 0 {
			e.setSimpleState(target)
		}
		if err := e.scheduleCompletionTransitions(target); err != nil {
			return fmt.Errorf("schedule completion of state %s: %w", e.nameOfState(target), err)
		}
	}
	e.ctx.noteTransitionTaken(e.self, e.stateMachine, e.sourcePathNames(trans, fromName), e.statePathNames(target), trans)
	if e.trace() != nil {
		e.trace().RecordStateTransition(e.traceOrigin(), fromName, e.nameOfState(target), trans.Awaits.Name)
	}
	return nil
}

// regionComplete reports whether region reached its completion vertex, was left empty by default entry, or was left at its owner.
func (e *StateExecutor) regionComplete(region program.RegionID) bool {
	if e.activeConfig.defaultComplete[region] {
		standIn := e.regionState(region)
		return standIn == 0 || !e.hasRunningDoAction(standIn)
	}
	active, ok := e.regionActive(region)
	if !ok {
		return false
	}
	if e.graph.Completing(active) {
		return e.regionOf(active) == region
	}
	return active == e.regionOwner(region)
}

func (e *StateExecutor) allRegionsDefaultComplete(state program.StateID) bool {
	regions := e.regionsOf(state)
	if len(regions) == 0 {
		return false
	}
	for _, region := range regions {
		if !e.activeConfig.defaultComplete[region] || !e.regionComplete(region) {
			return false
		}
	}
	return true
}

// stateComplete reports whether state's body has completed: it is a completion
// vertex, its substate rests at its `done`, or its every orthogonal region does.
func (e *StateExecutor) stateComplete(state program.StateID) bool {
	if state == 0 {
		return false
	}
	if e.graph.Completing(state) {
		return true
	}
	regions := e.regionsOf(state)
	if len(regions) == 0 {
		for _, active := range e.activeStates() {
			if e.parentOf(active) == state && e.graph.Completing(active) {
				return true
			}
		}
		return false
	}
	for _, region := range regions {
		if !e.regionComplete(region) {
			return false
		}
	}
	return true
}

// bodyAhead reports whether the move entering state has yet to enter its body.
func (e *StateExecutor) bodyAhead(state program.StateID) bool {
	return e.entering[state] && e.hasBody(state) && !e.bodyRunning(state)
}

// bodyRunning reports whether a state nested in state is active.
func (e *StateExecutor) bodyRunning(state program.StateID) bool {
	for _, active := range e.activeStates() {
		if active != state && e.nestedIn(active, state) {
			return true
		}
	}
	return false
}

// isSynchronizationTarget reports whether a transition target is a pseudostate
// that replaces the entire active configuration rather than moving one region:
// fork, join, and history.
func (e *StateExecutor) isSynchronizationTarget(target program.VertexRef) bool {
	ps := target.Pseudo()
	if ps == 0 {
		return false
	}
	switch e.pseudoKind(ps) {
	case ast.PseudostateFork, ast.PseudostateJoin,
		ast.PseudostateShallowHistory, ast.PseudostateDeepHistory:
		return true
	}
	return false
}

// passesGuard reports whether a transition's guard allows it to fire. A nil
// guard always passes. The guard resolves its names in the scope the transition
// was written in, with the machine's data shadowing it, so a live value wins
// over a same-named declaration; it is read within the transition's firing.
func (e *StateExecutor) passesGuard(trans *lower.Transition) (bool, error) {
	holds, _, err := e.guardHolds(trans)
	return holds, err
}

// guardHolds is passesGuard with a guard that has no result told apart: a read of a
// feature with no value is not true (SysML v2 7.18.2), returned as unvalued, not an error.
func (e *StateExecutor) guardHolds(trans *lower.Transition) (holds bool, unvalued, err error) {
	if trans == nil || !trans.Guarded() {
		return true, nil, nil
	}
	holds, err = e.ctx.guardUnderStatementOrders(e.guardOf(trans.GuardID), e.ctx.enclosingExecutorStep(), trans.BodyScope, func() (bool, error) {
		val, err := e.evalTransitionStep(trans, trans.GuardID, trans.BodyScope)
		if err != nil {
			err = fmt.Errorf("eval guard of %s: %w", e.transitionDescription(trans), err)
			if readsNoValue(err) {
				unvalued = err
				return false, nil
			}
			return false, err
		}
		if val.Kind != ValConst || val.Const.Kind != semantics.ValBool {
			return false, fmt.Errorf("%w: guard of %s must be boolean, got %s",
				ErrTypeMismatch, e.transitionDescription(trans), describeOperand(val))
		}
		return val.Const.Bool, nil
	})
	if holds || err != nil {
		unvalued = nil
	}
	return holds, unvalued, err
}

// transitionDescription names a transition for a diagnostic: by the name it was
// declared with, when it has one, and by the states it runs between otherwise.
func (e *StateExecutor) transitionDescription(trans *lower.Transition) string {
	if trans.Name != "" {
		return fmt.Sprintf("transition %s", trans.Name)
	}
	return fmt.Sprintf("transition %s -> %s",
		orAny(e.nameOfVertex(trans.SourceRef)), orAny(e.nameOfVertex(trans.TargetRef)))
}

// recordHistory returns state's history record, creating it on first use.
func (e *StateExecutor) recordHistory(state program.StateID) *historyRecord {
	record, ok := e.history[state]
	if !ok {
		record = &historyRecord{}
		e.history[state] = record
	}
	return record
}

// historyRecorded reports whether state was left in a configuration its history
// restores; a record emptied by completion holds none.
func (e *StateExecutor) historyRecorded(state program.StateID) bool {
	record := e.history[state]
	return record != nil && (record.child != 0 || len(record.regions) > 0)
}

// recordChildHistory remembers the substate parent was left in for its history;
// a body left at `done` completed, and a completed configuration leaves none.
func (e *StateExecutor) recordChildHistory(parent, state program.StateID) {
	if e.graph.Completing(state) {
		if record := e.history[parent]; record != nil {
			record.child = 0
		}
		return
	}
	e.recordHistory(parent).child = state
}

// recordRegionHistory remembers the state a region was left in for the owning
// state's history; a region left at `done` completed and is forgotten.
func (e *StateExecutor) recordRegionHistory(region program.RegionID, state program.StateID) {
	owner := e.regionOwner(region)
	if owner == 0 {
		return
	}
	if e.graph.Completing(state) {
		e.forgetRegionHistory(region)
		return
	}
	record := e.recordHistory(owner)
	if record.regions == nil {
		record.regions = make(map[program.RegionID]program.StateID)
	}
	record.regions[region] = state
}

// forgetRegionHistory drops a region's recorded state, for a region left with no
// active state at all: there is nothing for a history pseudostate to restore.
func (e *StateExecutor) forgetRegionHistory(region program.RegionID) {
	owner := e.regionOwner(region)
	if owner == 0 {
		return
	}
	if record := e.history[owner]; record != nil {
		delete(record.regions, region)
	}
}

// fireHistoryTransition takes a transition into a history pseudostate: the
// composite state that owns it is re-entered in the configuration it was last
// left in. Before the state has ever been exited there is nothing to restore, so
// the history's own outgoing transition supplies the default target, as UML's
// default history transition does (UML is the reference: no SysML v2 notation);
// without one the owner is entered as any transition into it would enter it,
// through its entry transitions.
//
// A shallow history restores the substate that was active; a deep history keeps
// descending, restoring the innermost one.
func (e *StateExecutor) fireHistoryTransition(trans *lower.Transition, hist program.PseudoID, r route) error {
	owner, err := e.historyOwner(hist)
	if err != nil {
		return err
	}
	currentState := e.moveOrigin()
	return e.travel(trans, currentState, r,
		func(program.StateID) []program.StateID { return e.exitedByMove(currentState, trans, owner) },
		func(program.StateID) []program.StateID { return e.enteredByMove(currentState, trans, owner) },
		func(effects []routeEffect, _ program.StateID) error {
			return e.moveToHistory(trans, currentState, effects, hist, owner)
		})
}

// historyOwner is the composite state hist restores; a history in the machine's
// own body restores the top-level configuration, kept under the root state.
func (e *StateExecutor) historyOwner(hist program.PseudoID) (program.StateID, error) {
	if owner := e.pseudostateOwner(hist); owner != 0 {
		return owner, nil
	}
	if e.machine() != 0 && len(e.topRegions()) == 0 {
		return e.machine(), nil
	}
	return 0, fmt.Errorf("history %s must be declared inside the composite state it restores", e.pseudoName(hist))
}

// historyBoundary is the state a move into owner's history stops exiting at and
// enters from: the owner's parent, or the root for the machine's own body.
func (e *StateExecutor) historyBoundary(currentState program.StateID, trans *lower.Transition, owner program.StateID) program.StateID {
	if owner == e.machine() {
		return 0
	}
	return e.moveBoundary(currentState, trans, owner)
}

// moveToHistory finishes a move into hist: exits run first, since leaving the
// owner writes the record, then the record is read and the owner re-entered. An
// effect enclosed by a state on the way down to the owner runs as it is entered.
func (e *StateExecutor) moveToHistory(trans *lower.Transition, currentState program.StateID, effects []routeEffect, hist program.PseudoID, owner program.StateID) error {
	fromName := ""
	if currentState != 0 {
		fromName = e.nameOfState(currentState)
	}
	lca := e.historyBoundary(currentState, trans, owner)
	leaving := e.exitPath(currentState, lca, 0)
	// A record the exits leave as it is is checked before anything moves, so an
	// unenterable history fails with the machine where it was.
	if owner != e.machine() && !slices.Contains(leaving, owner) {
		if _, _, err := e.historyEntry(hist, owner); err != nil {
			return err
		}
	}
	if err := e.exitStates(leaving); err != nil {
		return err
	}
	if err := e.runEffects(effects, e.descendantChain(lca, owner)); err != nil {
		return err
	}

	target, branches, err := e.historyEntry(hist, owner)
	if err != nil {
		return err
	}
	if target != 0 {
		return e.enterBelow(trans, fromName, lca, target, branches)
	}
	below := lca
	if owner != e.machine() {
		for _, state := range e.descendantChain(lca, owner) {
			if err := e.enterStateInto(state, nil, false); err != nil {
				return fmt.Errorf("enter state: %w", err)
			}
			if e.state == StateTerminated {
				return nil
			}
		}
		below = owner
	}
	r, err := e.defaultHistoryRoute(hist, below)
	if err != nil {
		return err
	}
	e.noteFired(r.segments...)
	if stop := e.terminateDecl(r.terminate); stop != nil {
		return e.terminateAt(trans, fromName, r, r.effects(e), e.descendantChain(below, e.terminateOwner(stop)))
	}
	if err := e.runEffects(r.effects(e), e.descendantChain(below, r.target)); err != nil {
		return err
	}
	return e.enterBelow(trans, fromName, below, r.target, nil)
}

// defaultHistoryRoute takes a history's default transition from inside its
// owner, drawing at once among several branches enabled, as what it notes is
// noted, and resolving any choice on the way once the effects into it have run;
// each stretch of segments is recorded as fired once its effects are done. The
// effects of the settled rest are the caller's to run and record as it enters
// below owner.
func (e *StateExecutor) defaultHistoryRoute(hist program.PseudoID, owner program.StateID) (route, error) {
	r, err := e.followOut(hist, route{})
	if err == nil {
		r, err = e.settleDraws(r)
	}
	e.ctx.withTransitionChoices(choiceSerialsOf(r.notes))
	e.noteAll(r.notes)
	r.notes = nil
	if err != nil {
		return route{}, fmt.Errorf("default transition of history %s: %w", e.pseudoName(hist), err)
	}
	for r.choice != 0 {
		targets, stops, err := e.reachable(r)
		if err != nil {
			return route{}, err
		}
		var ends routeEnds
		for _, target := range targets {
			ends.entries = append(ends.entries, e.descendantChain(owner, target))
		}
		for _, stop := range stops {
			ends.entries = append(ends.entries, e.descendantChain(owner, e.terminateOwner(stop)))
		}
		certain := ends.certainEntries()
		if err := e.runEffects(r.effects(e), certain); err != nil {
			return route{}, err
		}
		if err := e.enterOwnerOf(r.choice, certain); err != nil {
			return route{}, err
		}
		e.noteFired(r.segments...)
		if r, err = e.resolveChoice(r); err != nil {
			return route{}, err
		}
	}
	return r, nil
}

// historyEntry is the state a move into owner's history enters and each region's
// branch, read after the exits; a zero state says to take the default transition.
func (e *StateExecutor) historyEntry(hist program.PseudoID, owner program.StateID) (program.StateID, map[program.RegionID]program.StateID, error) {
	if !e.historyRecorded(owner) {
		if len(e.transitionsFrom(program.PseudoVertex(hist))) > 0 {
			return 0, nil, nil
		}
		if owner == e.machine() || !e.hasDefaultEntry(owner) {
			return 0, nil, fmt.Errorf("%w: history %s has no default transition, %s has no recorded configuration and declares no entry transition",
				errHistoryWithoutEntry, e.pseudoName(hist), e.nameOfState(owner))
		}
		return owner, nil, nil
	}

	record := e.history[owner]
	deep := e.pseudoKind(hist) == ast.PseudostateDeepHistory
	branches := make(map[program.RegionID]program.StateID)

	if len(record.regions) > 0 {
		// The owner keeps its configuration in its regions, so it is re-entered
		// with one branch per region rather than moved to a single state.
		for _, region := range e.regionsOf(owner) {
			recorded, has := record.regions[region]
			if !has {
				continue
			}
			active := recorded
			if deep {
				active = e.deepestRecorded(active, branches)
			}
			branches[region] = active
		}
		return owner, branches, nil
	}

	target := record.child
	if deep {
		target = e.deepestRecorded(target, branches)
	}
	return target, branches, nil
}

// hasDefaultEntry reports whether entering state with no branch chosen has a
// valid default configuration, including regions left empty by default entry.
func (e *StateExecutor) hasDefaultEntry(state program.StateID) bool {
	regions := e.regionsOf(state)
	if len(regions) == 0 {
		return len(e.startOf(stateBody(state))) > 0
	}
	for _, region := range regions {
		standIn := e.regionState(region)
		if standIn != 0 && len(e.regionsOf(standIn)) > 0 && len(e.startOf(regionBody(region))) == 0 {
			return false
		}
	}
	return true
}

// deepestRecorded follows the configuration recorded below state and returns the
// innermost state to enter, adding a branch for every orthogonal region it
// passes through so those regions are restored too. A state whose recorded
// configuration lives in regions is itself the state to enter, since its regions
// carry the rest.
func (e *StateExecutor) deepestRecorded(state program.StateID, branches map[program.RegionID]program.StateID) program.StateID {
	for {
		record := e.history[state]
		if record == nil {
			return state
		}
		if len(record.regions) > 0 {
			for _, region := range e.regionsOf(state) {
				if active, recorded := record.regions[region]; recorded {
					branches[region] = e.deepestRecorded(active, branches)
				}
			}
			return state
		}
		if record.child == 0 {
			return state
		}
		state = record.child
	}
}

// fireForkTransition takes a transition into a fork: every outgoing branch is
// taken at once, making one state active per orthogonal region of the composite
// state that owns them.
func (e *StateExecutor) fireForkTransition(trans *lower.Transition, fork program.PseudoID) error {
	plan, err := e.forkPlan(fork)
	if err != nil {
		return err
	}
	owner := e.graph.ForkOwner(plan)
	e.noteFired(trans)
	e.noteFired(e.transitionsFrom(program.PseudoVertex(fork))...)

	// Leave the source configuration down to the move's boundary, which stays
	// active: states above it are neither exited nor entered again.
	boundary, err := e.leaveForFork(trans, owner)
	if err != nil {
		return err
	}
	if err := e.executeBehaviors(trans.Effect); err != nil {
		return fmt.Errorf("transition effect: %w", err)
	}

	// The fork's own parent is entered before its branches fire; the branches
	// enter the rest of the way down to the owner and their targets, bypassing
	// the initial states of the regions they enter (PSSM §8.5.7).
	above := e.forkEntry(boundary, owner)
	if i := slices.Index(above.chain, e.pseudostateOwner(fork)); i >= 0 {
		if err := e.enterLazily(above, i+1); err != nil {
			return err
		}
	}
	if err := e.enterForkBranches(fork, plan, above); err != nil {
		return err
	}
	// A region the move re-entered on its way down keeps the state of that path.
	for region, state := range e.branchesTo(boundary, owner) {
		if !e.regionIsActive(region) {
			e.setRegionState(region, state)
		}
	}

	if err := e.scheduleTransitionEvents(); err != nil {
		return fmt.Errorf("schedule events: %w", err)
	}
	// Branches ending in `done` complete the owner, or the machine, at once.
	if err := e.completeIfDone(owner); err != nil {
		return fmt.Errorf("complete state machine: %w", err)
	}
	e.ctx.noteTransitionTaken(e.self, e.stateMachine, e.vertexPathNames(trans.SourceRef), e.vertexPathNames(program.PseudoVertex(fork)), trans)
	if e.trace() != nil {
		e.trace().RecordStateTransition(e.traceOrigin(), e.nameOfVertex(trans.SourceRef), e.pseudoName(fork), "")
	}
	return nil
}

// leaveForFork exits the source configuration of a transition into a fork whose
// branches enter owner's regions, and returns the state the exits stopped at: the
// least common ancestor of source and owner, as for a move to a single state.
func (e *StateExecutor) leaveForFork(trans *lower.Transition, owner program.StateID) (program.StateID, error) {
	source := trans.SourceRef.State()
	region := e.activeRegionOf(source)
	if region == 0 {
		origin := e.moveOrigin()
		lca := e.moveBoundary(origin, trans, owner)
		return lca, e.exitStates(e.exitPath(origin, lca, 0))
	}
	sourceRegion, targetRegion := e.regionMove(region, owner)
	if targetRegion == 0 {
		regionOwner := e.regionOwner(region)
		if regionOwner == 0 {
			return 0, fmt.Errorf("fork into %s from region %s: the target lies outside the machine's regions", e.nameOfState(owner), e.regionName(region))
		}
		lca := e.getLCA(regionOwner, owner)
		if lca == owner {
			return owner, e.exitRegionsOf(owner)
		}
		return lca, e.exitRegionOwnerTo(regionOwner, lca)
	}
	keep := e.regionKeep(targetRegion, trans, owner)
	if sourceRegion != targetRegion {
		if err := e.exitRegionTo(sourceRegion, 0); err != nil {
			return 0, err
		}
	}
	return keep, e.exitRegionTo(targetRegion, keep)
}

// exitRegionsOf leaves every region of owner, which stays active, drawn one unit
// at a time: a fork reached from inside them restarts them all from its branches.
func (e *StateExecutor) exitRegionsOf(owner program.StateID) error {
	var units []unit
	for _, region := range e.regionsOf(owner) {
		if e.regionIsActive(region) {
			units = append(units, unit{
				run:       func() error { return e.exitRegionTo(region, owner) },
				footprint: e.exitFootprint(e.regionExitPath(region, owner)),
			})
		}
	}
	return e.performUnits(choiceExitOrder, exitingWherePrefix+e.nameOfState(owner), units, true)
}

// regionsExitPath lists the states exitRegionsOf exits.
func (e *StateExecutor) regionsExitPath(owner program.StateID) []program.StateID {
	var exited []program.StateID
	for _, region := range e.regionsOf(owner) {
		exited = append(exited, e.regionExitPath(region, owner)...)
	}
	return exited
}

// forkPlan is where a fork's branches lead, as lowering checked and recorded it.
func (e *StateExecutor) forkPlan(fork program.PseudoID) (*lower.ForkPlan, error) {
	plan := e.graph.ForkPlanOf(fork)
	if plan == nil {
		return nil, fmt.Errorf("fork %s has no lowered plan", e.pseudoName(fork))
	}
	return plan, nil
}

// fireJoinTransition takes a transition into a join, reporting whether its
// segment arrived or completed the join.
func (e *StateExecutor) fireJoinTransition(trans *lower.Transition, join program.PseudoID, r route) (bool, error) {
	if !r.settled() {
		return false, nil
	}
	source := trans.SourceRef.State()
	ok := source != 0
	if !ok || !e.inActiveConfiguration(source) {
		return false, nil
	}
	event := e.firingEvent
	if trans.Awaits.Kind == lower.TriggerNone {
		event = nil
	}
	firingNow, completes, err := e.joinFiringNow(trans, event)
	if err != nil {
		return false, err
	}
	if (r.arrival == join) == completes {
		r, err = e.resolveRouteFor(trans, event)
		if errors.Is(err, errNoWayThrough) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		firingNow, completes, err = e.joinFiringNow(trans, event)
		if err != nil {
			return false, err
		}
	}
	plan, err := e.joinPlan(join)
	if err != nil {
		return false, err
	}

	if r.arrival == join {
		return true, e.moveWhole(func() error {
			r = e.transitionDecided(r)
			if err := e.fireJoinIncoming(join, plan, firingNow); err != nil {
				return err
			}
			e.joinArrived[join] = append(e.joinArrived[join], e.transIDs(firingNow)...)
			return nil
		})
	}
	if !completes {
		return false, nil
	}

	r.segments = r.segments[1:]
	return true, e.moveWhole(func() error {
		r = e.transitionDecided(r)
		if err := e.fireJoinIncoming(join, plan, firingNow); err != nil {
			return err
		}
		delete(e.joinArrived, join)
		return e.leaveJoinOwner(e.graph.JoinOwner(plan), trans, r)
	})
}

// joinPlan is where a join's segments come from, as lowering checked and recorded it.
func (e *StateExecutor) joinPlan(join program.PseudoID) (*lower.JoinPlan, error) {
	plan := e.graph.JoinPlanOf(join)
	if plan == nil {
		return nil, fmt.Errorf("join %s has no lowered plan", e.pseudoName(join))
	}
	return plan, nil
}

// leaveJoinOwner finishes a join's compound transition once its segments have
// fired: the move goes on out of owner, whose regions they left, along r.
func (e *StateExecutor) leaveJoinOwner(owner program.StateID, trans *lower.Transition, r route) error {
	if owner == 0 {
		e.clearJoinArrivalsOwnedBy(0)
		// The machine's own regions were joined: the rest of them are left too.
		for _, region := range e.topRegions() {
			if err := e.exitRegionTo(region, 0); err != nil {
				return err
			}
		}
		e.activeConfig.simpleState = 0
		return e.transitionTo(trans, r)
	}
	if region := e.activeRegionOf(owner); region != 0 {
		return e.travel(trans, owner, r,
			func(target program.StateID) []program.StateID { return e.exitedInRegion(region, trans, target) },
			func(target program.StateID) []program.StateID { return e.enteredInRegion(region, trans, target) },
			func(effects []routeEffect, target program.StateID) error {
				return e.moveInRegion(region, owner, trans, effects, target)
			})
	}
	e.setSimpleState(owner)
	return e.transitionTo(trans, r)
}

// joinExits lists the states firing join exits beyond its sources: the states
// between each source and the owner, then those the move out of the owner exits.
func (e *StateExecutor) joinExits(plan *lower.JoinPlan, trans *lower.Transition, r route, event *Event) ([]program.StateID, bool) {
	firingNow, completes, err := e.joinFiringNow(trans, event)
	if err != nil {
		return nil, false
	}
	var exited []program.StateID
	for _, segment := range firingNow {
		exited = append(exited, e.exitPath(e.joinSegmentLeaves(segment, plan), e.graph.JoinOwner(plan), 0)...)
	}
	if !completes {
		return exited, true
	}
	if e.graph.JoinOwner(plan) == 0 {
		for _, region := range e.topRegions() {
			exited = append(exited, e.regionExitPath(region, 0)...)
		}
		beyond, ok := e.mayExit(r, trans, 0, func(target program.StateID) []program.StateID { return e.exitedByMove(0, trans, target) })
		return append(exited, beyond...), ok
	}
	if region := e.activeRegionOf(e.graph.JoinOwner(plan)); region != 0 {
		beyond, ok := e.mayExit(r, trans, e.graph.JoinOwner(plan), func(target program.StateID) []program.StateID { return e.exitedInRegion(region, trans, target) })
		return append(exited, beyond...), ok
	}
	beyond, ok := e.mayExit(r, trans, e.graph.JoinOwner(plan), func(target program.StateID) []program.StateID {
		return e.exitedByMove(e.graph.JoinOwner(plan), trans, target)
	})
	return append(exited, beyond...), ok
}

// fireJoinIncoming fires each transition into join whole — its source exited,
// then its effect — in an order the policy draws among their sources, classified
// by what each segment does on its own: the owner's exit and the join's way out
// follow whichever fires first.
func (e *StateExecutor) fireJoinIncoming(join program.PseudoID, plan *lower.JoinPlan, pending []*lower.Transition) error {
	pending = slices.Clone(pending)
	for len(pending) > 0 {
		next := 0
		if len(pending) > 1 {
			sources := make([]program.StateID, len(pending))
			segments := e.graph.JoinFootprints(join, pending)
			footprints := make(map[program.StateID]lower.Footprint, len(pending))
			for i, trans := range pending {
				sources[i] = trans.SourceRef.State()
				footprints[sources[i]] = unionFootprints(footprints[sources[i]], segments[i])
			}
			choice := e.regionOrderChoice("join "+e.pseudoName(join), sources, func(source program.StateID) lower.Footprint { return footprints[source] })
			if err := e.ctx.scheduling().refusal(); err != nil {
				return err
			}
			e.noteChoice(choice)
			next = choice.Taken
		}
		trans := pending[next]
		pending = slices.Delete(pending, next, next+1)
		if err := e.fireJoinSegment(trans, plan); err != nil {
			return err
		}
	}
	return nil
}

// fireJoinSegment fires one transition into a join: its source and the states
// between it and the owner exited, innermost first, then its effect, with the
// arguments its own trigger takes from the occurrence bound; it is recorded as taken.
func (e *StateExecutor) fireJoinSegment(trans *lower.Transition, plan *lower.JoinPlan) error {
	source := trans.SourceRef.State()
	defer e.taking(trans, e.firingNotes).restore()
	if e.firingEvent != nil && trans.Awaits.Kind != lower.TriggerNone {
		unbind, err := e.bindTriggerArguments(trans, e.firingEvent)
		if err != nil {
			unbind()
			return fmt.Errorf("state %s: %w", e.nameOfState(source), err)
		}
		defer unbind()
	}
	leaving := e.joinSegmentLeaves(trans, plan)
	// The region is left whole: its configuration is what a history of the owner
	// restores, and the entry goes before the exits or the owner's exit walks it again.
	if region := e.graph.JoinRegion(plan, trans); region != 0 {
		if active, isActive := e.regionActive(region); isActive {
			e.recordRegionHistory(region, active)
			e.deactivateRegion(region)
		}
	}
	if err := e.exitStates(e.exitPath(leaving, e.graph.JoinOwner(plan), 0)); err != nil {
		return err
	}
	if err := e.runBehaviors(trans.Effect); err != nil {
		return err
	}
	e.noteFired(trans)
	e.ctx.noteTransitionTaken(e.self, e.stateMachine, e.statePathNames(source), e.vertexPathNames(trans.TargetRef), trans)
	return nil
}

// joinSegmentLeaves is the state a join segment's exit starts from: its region's
// active state when that lies below the segment's composite source, else the source.
func (e *StateExecutor) joinSegmentLeaves(segment *lower.Transition, plan *lower.JoinPlan) program.StateID {
	source := segment.SourceRef.State()
	if active, ok := e.regionActive(e.graph.JoinRegion(plan, segment)); ok && e.isBelowOrEqual(active, source) {
		return active
	}
	return source
}

// joinIncoming lists the transitions into join, in source declaration order;
// joinSources has checked that each source is a state.
func (e *StateExecutor) joinIncoming(join program.PseudoID) []*lower.Transition {
	var incoming []*lower.Transition
	for _, state := range e.graph.StateIDs() {
		for _, trans := range e.transitionsFrom(program.StateVertex(state)) {
			if trans.TargetRef == program.PseudoVertex(join) {
				incoming = append(incoming, trans)
			}
		}
	}
	return incoming
}

// setRegionState clears arrivals from a region before its active state changes.
func (e *StateExecutor) setRegionState(region program.RegionID, state program.StateID) {
	e.clearJoinArrivalsForRegion(region)
	delete(e.activeConfig.defaultComplete, region)
	e.activeConfig.regionStates[region] = state
}

// regionWaitingAtJoin reports whether an arrived segment leaves this region parked.
func (e *StateExecutor) regionWaitingAtJoin(region program.RegionID) bool {
	for join, arrived := range e.joinArrived {
		plan := e.graph.JoinPlanOf(join)
		for _, segment := range arrived {
			if plan != nil && e.graph.JoinRegion(plan, e.transDecl(segment)) == region {
				return true
			}
		}
	}
	return false
}

// clearJoinArrivalsForRegion drops arrivals when a region becomes active again.
func (e *StateExecutor) clearJoinArrivalsForRegion(region program.RegionID) {
	if region == 0 {
		return
	}
	for join, arrived := range e.joinArrived {
		plan := e.graph.JoinPlanOf(join)
		remaining := arrived[:0]
		for _, segment := range arrived {
			if plan == nil || e.graph.JoinRegion(plan, e.transDecl(segment)) != region {
				remaining = append(remaining, segment)
			}
		}
		if len(remaining) == 0 {
			delete(e.joinArrived, join)
		} else {
			e.joinArrived[join] = remaining
		}
	}
}

// clearJoinArrivalsOwnedBy drops arrivals when their join owner exits.
func (e *StateExecutor) clearJoinArrivalsOwnedBy(owner program.StateID) {
	for join := range e.joinArrived {
		if plan := e.graph.JoinPlanOf(join); plan != nil && e.graph.JoinOwner(plan) == owner {
			delete(e.joinArrived, join)
		}
	}
}

// clearJoinArrivals drops every segment waiting at a join.
func (e *StateExecutor) clearJoinArrivals() {
	clear(e.joinArrived)
}

// cloneJoinArrivals returns a non-nil copy of each join's ordered arrivals.
func cloneJoinArrivals(arrived map[program.PseudoID][]program.TransID) map[program.PseudoID][]program.TransID {
	cloned := make(map[program.PseudoID][]program.TransID, len(arrived))
	for join, segments := range arrived {
		cloned[join] = slices.Clone(segments)
	}
	return cloned
}

// joinFiringNow returns the candidate, its enabled peers for the current context,
// and whether they complete the join.
func (e *StateExecutor) joinFiringNow(trans *lower.Transition, event *Event) ([]*lower.Transition, bool, error) {
	join := trans.TargetRef.Pseudo()
	ok := join != 0
	if !ok || e.pseudoKind(join) != ast.PseudostateJoin {
		return []*lower.Transition{trans}, false, nil
	}
	if _, err := e.joinSources(join); err != nil {
		return nil, false, err
	}
	arrived := make(map[program.TransID]bool, len(e.joinArrived[join]))
	for _, segment := range e.joinArrived[join] {
		arrived[segment] = true
	}
	firing := map[*lower.Transition]bool{trans: true}
	var firingNow []*lower.Transition
	for _, segment := range e.joinIncoming(join) {
		if segment == trans {
			firingNow = append(firingNow, segment)
			continue
		}
		if arrived[e.transID(segment)] {
			continue
		}
		if !e.joinChosen[join][e.transID(segment)] {
			continue
		}
		source := segment.SourceRef.State()
		if !e.inActiveConfiguration(source) || segment.Awaits.Kind == lower.TriggerNone || trans.Awaits.Kind == lower.TriggerNone {
			continue
		}
		takes, err := e.segmentTakes(segment, event)
		if err != nil || !takes {
			if err != nil {
				return nil, false, err
			}
			continue
		}
		pass, err := e.segmentGuardHolds(segment, event)
		if err != nil {
			return nil, false, err
		}
		if pass {
			firing[segment] = true
			firingNow = append(firingNow, segment)
		}
	}
	for _, segment := range e.joinIncoming(join) {
		if !arrived[e.transID(segment)] && !firing[segment] {
			return firingNow, false, nil
		}
	}
	return firingNow, true, nil
}

// segmentTakes reports whether a join segment's trigger takes the dispatched
// occurrence. Timer expiries are separate occurrences, even when due at one instant.
func (e *StateExecutor) segmentTakes(segment *lower.Transition, event *Event) (bool, error) {
	if event == nil {
		return false, nil
	}
	if event.Type == eventChange {
		poll, ok := event.Payload.(*changePoll)
		return ok && poll.condition[segment] && !e.changeFired[e.transID(segment)], nil
	}
	if segment.Awaits.Kind.Timed() {
		return false, nil
	}
	return e.matchesEvent(segment, event)
}

// segmentGuardHolds reads a join segment's guard with its trigger's arguments bound
// and unbound again, as transitionEnabled reads the selected transition's.
func (e *StateExecutor) segmentGuardHolds(segment *lower.Transition, event *Event) (bool, error) {
	if segment.Awaits.Kind == lower.TriggerNone || event == nil {
		return e.passesGuard(segment)
	}
	unbind, err := e.bindTriggerArguments(segment, event)
	defer unbind()
	if err != nil {
		return false, err
	}
	return e.passesGuard(segment)
}

// joinSources returns the source state of every transition into join, in state
// declaration order. That order is observable — it is the order the branches are
// exited in — so it comes from the graph's states in declaration order.
func (e *StateExecutor) joinSources(join program.PseudoID) ([]program.StateID, error) {
	incoming := e.joinIncoming(join)
	sources := make([]program.StateID, len(incoming))
	for i, trans := range incoming {
		sources[i] = trans.SourceRef.State()
	}
	for _, ps := range e.graph.PseudoIDs() {
		for _, trans := range e.graph.TransitionsOf(program.PseudoVertex(ps)) {
			if trans.TargetRef == program.PseudoVertex(join) {
				return nil, fmt.Errorf("join %s: incoming source must be a state, got %T", e.pseudoName(join), e.vertexDecl(trans.SourceRef))
			}
		}
	}
	if len(sources) < 2 {
		return nil, fmt.Errorf("join %s needs at least two incoming transitions, found %d", e.pseudoName(join), len(sources))
	}
	return sources, nil
}

// isActive reports whether state is part of the active configuration.
func (e *StateExecutor) isActive(state program.StateID) bool {
	if e.activeConfig.simpleState == state {
		return true
	}
	for _, active := range e.activeConfig.regionStates {
		if active == state {
			return true
		}
	}
	return false
}

// activeCompositeOwner returns the deepest composite state whose orthogonal
// regions hold the active configuration, or 0 when no region is active.
func (e *StateExecutor) activeCompositeOwner() program.StateID {
	var deepest program.StateID
	depth := -1
	for _, state := range e.graph.CompositeIDs() {
		regions := e.regionsOf(state)
		for _, region := range regions {
			if e.regionIsActive(region) {
				if d := len(e.getParentChain(state)); d > depth {
					deepest, depth = state, d
				}
				break
			}
		}
	}
	return deepest
}

// orderedRegionStates returns the active state of each orthogonal region in
// region declaration order, since exit behaviors run in the order returned.
func (e *StateExecutor) orderedRegionStates() []program.StateID {
	regions := e.orderedActiveRegions()
	states := make([]program.StateID, 0, len(regions))
	for _, region := range regions {
		states = append(states, e.regionActiveState(region))
	}
	return states
}

// inActiveConfiguration reports whether state is active, either as an active
// state itself or as an ancestor of one.
func (e *StateExecutor) inActiveConfiguration(state program.StateID) bool {
	for _, active := range e.activeStates() {
		for _, ancestor := range e.getParentChain(active) {
			if ancestor == state {
				return true
			}
		}
	}
	return false
}

// RunToCompletion processes queued events until the machine completes or has no
// event or running do behavior left, at which point it suspends. A state's do
// behavior runs while the state is active: each run-to-completion step advances
// every active state's do behavior by one action and then dispatches one event,
// so concurrently active states interleave instead of one running to the end at
// entry, and leaving a state abandons the rest of its do behavior.
//
// Change conditions are re-tested per micro-step — after the do round, before
// the next queued event, and again at quiescence — a tool-defined cadence, since
// KerML has no clock (docs/project/spec-compliance.md).
//
// The run is bounded by the context's event and do action budgets
// (OPENSYSML_MAX_EVENTS, OPENSYSML_MAX_DO_STEPS), so a cyclic machine reports a typed
// error instead of spinning forever. A poll that fires nothing costs no budget;
// a change transition taken counts as one step, like a dispatched event.
func (e *StateExecutor) RunToCompletion() error {
	return e.run(false)
}

// RunToQuiescence runs the machine as RunToCompletion does, but leaves a timer
// set for later waiting on the clock rather than advancing to it: the
// configuration an object settles into is the one reached at the time it was
// materialized, and a timer it is waiting on is driven by advancing the clock.
func (e *StateExecutor) RunToQuiescence() error {
	return e.run(true)
}

// run is the run-to-completion loop; atCurrentTime holds the clock, otherwise
// once nothing is due it advances to the earliest wait, running whatever is due there.
func (e *StateExecutor) run(atCurrentTime bool) error {
	var progress dueProgress
	_, err := e.runCounting(atCurrentTime, false, &progress)
	return err
}

func (e *StateExecutor) runCounting(atCurrentTime, single bool, progress *dueProgress) (moved bool, err error) {
	defer e.ctx.beginExecutorRun(&e.driven)()
	defer e.completedWhole(&err)
	if e.released {
		return false, e.errReleased()
	}
	wasRunning := e.inRun
	e.inRun = true
	defer func() { e.inRun = wasRunning }()
	if err := e.settledViolation(); err != nil {
		return false, err
	}

	// Suspension is derived at quiescence, so re-running is allowed: a run that
	// finds nothing to do suspends again.
	if e.state == StateSuspended {
		e.state, e.pausedAt = StateRunning, program.VertexRef{}
	}

	for e.state == StateRunning {
		stepped, err := e.runUnit(progress)
		if err != nil {
			return moved, err
		}
		if stepped {
			moved = true
			if err := e.settledViolation(); err != nil {
				return moved, err
			}
			progress.unsettle()
			if e.callReleased() {
				return moved, nil
			}
			if single {
				return moved, nil
			}
			if !atCurrentTime {
				if err := e.ctx.yieldTurn(e, progress); err != nil {
					return moved, err
				}
			}
			continue
		}
		if atCurrentTime {
			e.state = StateSuspended
			return moved, nil
		}
		// Nothing left at this instant: the others due run, then the clock moves to the
		// earliest wait. Only a machine with a timer of its own running moves the clock.
		progress.settle(e)
		for {
			picked, err := e.ctx.runDue(e, progress)
			if err != nil {
				return moved, err
			}
			// Its turn: work is due, or a change condition it watches is to be polled.
			if picked || e.dueWork() {
				break
			}
			if _, waiting := e.NextWait(); !waiting || !e.ctx.advanceToNextDue(progress) {
				e.state = StateSuspended
				return moved, nil
			}
		}
	}
	return moved, nil
}

// dueLabel names the machine in a due-order choice.
func (e *StateExecutor) dueLabel() string {
	return "state machine " + SymbolText(e.stateMachine) + performerSuffix(e.self)
}

// clockWaits lists the timers set for an instant the clock has not reached, and
// the waits the do behaviors under way are paused on.
func (e *StateExecutor) clockWaits() []ClockWait {
	return notYetDue(e.armedWaits(), e.ctx.clock.now)
}

// armedWaits lists the timers set and the do behaviors' waits on the clock, due
// or not, earliest first.
func (e *StateExecutor) armedWaits() []ClockWait {
	return e.armed((*doRun).armedWaits)
}

// visibleArmedWaits lists armedWaits and, through the do behaviors' paused work,
// the waits of the actions it performs.
func (e *StateExecutor) visibleArmedWaits() []ClockWait {
	return e.armed((*doRun).visibleArmedWaits)
}

// armed lists the timers set and, of each do behavior under way, the waits ofRun lists.
func (e *StateExecutor) armed(ofRun func(*doRun) []ClockWait) []ClockWait {
	var waits []ClockWait
	for _, event := range e.eventQueue.events {
		trans, ok := event.Payload.(*lower.Transition)
		if !ok {
			continue
		}
		waits = append(waits, ClockWait{Due: event.Timestamp, holder: e, what: transitionWait{trans: trans, target: e.nameOfVertex(trans.TargetRef)}})
	}
	for _, act := range e.doActions {
		if act.run == nil {
			continue
		}
		for _, wait := range ofRun(act.run) {
			waits = append(waits, ClockWait{Due: wait.Due, holder: e, what: wait.what})
		}
	}
	slices.SortStableFunc(waits, func(a, b ClockWait) int { return cmp.Compare(a.Due, b.Due) })
	return waits
}

// transitionWait describes a timed transition armed on the clock.
type transitionWait struct {
	trans *lower.Transition
	// target is the name of the vertex the transition leads to.
	target string
}

func (w transitionWait) String() string {
	return fmt.Sprintf("%s -> %s", w.trans.Awaits.Name, w.target)
}

// dueWork reports an event due, a signal in flight this machine takes, or a do
// action left to run, on a machine the clock may drive.
func (e *StateExecutor) dueWork() bool {
	if !e.drivable() {
		return false
	}
	return e.completionDue || e.heldReady() || e.hasDueEvent() || e.hasPendingSignal() || e.HasPendingDoWork()
}

// watchesChange reports a change condition the active configuration waits on.
func (e *StateExecutor) watchesChange() bool {
	return e.drivable() && e.WatchesChangeCondition()
}

// drivable is a machine the clock may run: initialized, not completed, and not
// paused at a breakpoint, which holds its work until its driver resumes it.
func (e *StateExecutor) drivable() bool {
	return (e.state == StateRunning || e.state == StateSuspended) && e.pausedAt.IsZero()
}

// runDue runs the machine to quiescence at the current instant.
func (e *StateExecutor) runDue(progress *dueProgress) (bool, error) {
	return e.runDueUnits(progress, false)
}

// runMove is runDue stopping after one unit of the run.
func (e *StateExecutor) runMove(progress *dueProgress) (bool, error) {
	return e.runDueUnits(progress, true)
}

func (e *StateExecutor) runDueUnits(progress *dueProgress, single bool) (bool, error) {
	before := *progress
	stepped, err := e.runCounting(true, single, progress)
	if single {
		return stepped, err
	}
	return progress.events > before.events || progress.doSteps > before.doSteps, err
}

// runOne is one unit (oneUnit) as the checker steps a machine: a run of its own,
// left suspended when nothing was there to do.
func (e *StateExecutor) runOne(progress *dueProgress) (moved bool, err error) {
	defer e.ctx.beginExecutorRun(&e.driven)()
	defer e.completedWhole(&err)
	wasRunning := e.inRun
	e.inRun = true
	defer func() { e.inRun = wasRunning }()
	if e.state == StateSuspended {
		e.state, e.pausedAt = StateRunning, program.VertexRef{}
	}
	if e.state != StateRunning {
		return false, nil
	}
	moved, err = e.oneUnit(progress)
	if err == nil && !moved {
		e.state = StateSuspended
	}
	return moved, err
}

// oneUnit runs one atomic unit at the current instant: one token move of a due do
// behavior, or the dispatch drawn against it (stepDue); the dispatch alone once no
// do behavior is due; false when nothing was left.
func (e *StateExecutor) oneUnit(progress *dueProgress) (moved bool, err error) {
	defer e.counting(progress)()
	e.resetEntering()
	if e.heldReady() {
		return e.entryStep(progress)
	}
	if e.completionDue {
		return true, e.completeMachine()
	}
	due := e.dueDoActions()
	if len(due) == 0 {
		return e.dispatchOne(progress)
	}
	return e.stepDue(due, progress)
}

// dueDoActions lists the do actions due at the instant, in the order their states
// were entered — as runDoRound sweeps them.
func (e *StateExecutor) dueDoActions() []*doAction {
	return e.dueAmong(e.doActions)
}

// dueAmong lists those of the do actions still registered and due at the instant.
func (e *StateExecutor) dueAmong(acts []*doAction) []*doAction {
	var due []*doAction
	for _, act := range acts {
		if act.due(e.ctx) && slices.Contains(e.doActions, act) {
			due = append(due, act)
		}
	}
	return due
}

// counting makes progress what the unit under way counts its do steps against.
func (e *StateExecutor) counting(progress *dueProgress) func() {
	prior := e.progress
	e.progress = progress
	return func() { e.progress = prior }
}

// countDoStep counts one token move of a do behavior against the run's do-step budget.
func (e *StateExecutor) countDoStep() error {
	if e.ctx.interrupted() {
		return ErrInterrupted
	}
	e.progress.doSteps++
	if e.progress.doSteps >= e.ctx.maxDoSteps {
		return budgetExceeded(ErrDoStepLimitExceeded,
			fmt.Sprintf("state machine exceeded max do action steps (%d steps; raise %s to allow more), possible non-terminating do behavior",
				e.ctx.maxDoSteps, MaxDoStepsEnvVar))
	}
	return nil
}

// stepDue moves one token of a due do behavior, drawn among the due ones, or — where
// a dispatch that acts is due, drawn against the move under ChoiceStepOrder — dispatches.
func (e *StateExecutor) stepDue(due []*doAction, progress *dueProgress) (bool, error) {
	if dispatch := e.dueDispatch(); dispatch.acts {
		if dispatch.fails != nil {
			return false, dispatch.fails
		}
		dispatchNow, err := e.chooseStepOrder(due, dispatch.step)
		if err != nil {
			return false, err
		}
		if dispatchNow {
			e.dispatchAmong = dispatch.among
			defer func() { e.dispatchAmong = nil }()
			return e.dispatchOne(progress)
		}
	}
	next, err := e.chooseDoAction(due)
	if err != nil {
		return false, err
	}
	if err := e.stepDoAction(due[next], func(run *doRun) (*doRun, error) { return run.resume(e.ctx) }); err != nil {
		return false, err
	}
	if err := e.countDoStep(); err != nil {
		return false, err
	}
	return true, e.settleDoActions()
}

// stepWherePrefix opens where a step order names its instant; dispatchTiedLabel is
// its dispatch alternative where events tied at the head get a draw of their own.
const (
	stepWherePrefix   = "at t="
	dispatchTiedLabel = "dispatch"
	dispatchPrefix    = "dispatch "
)

// dueDispatch is the dispatch dispatchOne would make now: a risen change, else the
// head of the queue once the signal in flight is queued, a draw of its own where
// events are tied there.
type dueDispatch struct {
	due   bool
	label string  // the dispatch as dispatchOne makes it; dispatchTiedLabel over tied events
	step  string  // the dispatch as a step order offers it: bare over the acting tied events, else one
	event *Event  // the queued event at the head, when dispatching one
	tied  []Event // the events tied at the head, the dispatch being the draw among them
	among []Event // the tied events whose dispatch acts: what a step order draws among
	acts  bool    // whether the dispatch takes its occurrence (eventActs)
	fails error   // a preview failure the selected dispatch must surface
}

// dueDispatch describes the dispatch due now; due is false when none is.
func (e *StateExecutor) dueDispatch() dueDispatch {
	one := func(label string, acts bool) dueDispatch {
		return dueDispatch{due: true, label: label, step: label, acts: acts}
	}
	if trans, risen, err := e.risenChange(); err != nil {
		d := one(dispatchPrefix+"change", true)
		d.fails = err
		return d
	} else if risen {
		if trans == nil {
			return one("dispatch change", true)
		}
		return one(dispatchPrefix+e.changeLabel(trans), true)
	}
	queue := e.eventQueue
	if msg, ok := e.pendingSignal(); ok {
		queue = e.eventQueue.With(e.signalEvent(msg))
	} else if !e.hasDueEvent() {
		return dueDispatch{}
	}
	if tied := queue.tied(); len(tied) >= 2 {
		among, err := e.actingEvents(tied)
		d := dueDispatch{due: true, label: dispatchTiedLabel, step: dispatchTiedLabel, tied: tied, among: among}
		if err != nil {
			d.fails = err
			return d
		}
		d.acts = len(d.among) > 0
		if len(d.among) == 1 {
			d.step = dispatchPrefix + e.eventLabel(d.among[0])
		}
		return d
	}
	head := queue.Peek()
	among, err := e.actingEvents([]Event{head})
	d := one(dispatchPrefix+e.eventLabel(head), len(among) > 0)
	if err != nil {
		d.fails = err
		return d
	}
	d.event = &head
	return d
}

// actingEvents previews which of the events a dispatch now would take (eventActs), in
// order; an error in the preview counts as acting, the dispatch being where it surfaces.
func (e *StateExecutor) actingEvents(events []Event) ([]Event, error) {
	var acting []Event
	var err error
	e.preview(func() {
		for _, event := range events {
			if ok, eventErr := e.eventActs(event); eventErr != nil {
				err = eventErr
				return
			} else if ok {
				acting = append(acting, event)
			}
		}
	})
	return acting, err
}

// eventActs reports whether dispatching the event now would take it — fire a
// transition or let a do behavior parked at an accept go on — not drop it.
func (e *StateExecutor) eventActs(event Event) (bool, error) {
	if trans, ok := event.Payload.(*lower.Transition); ok && event.Type == eventTime {
		source := trans.SourceRef.State()
		if source != 0 && !e.inActiveConfiguration(source) {
			return false, nil
		}
		if trans.Awaits.Kind != lower.TriggerNone {
			if source == 0 {
				return e.transitionEnabled(trans, &event)
			}
			// The expiry acts when any member of the payload's timer group
			// holds, as dispatchEvent would draw among them.
			enabled, _, err := e.enabledTransitions(source, &event)
			return len(enabled) > 0, err
		}
		for _, completion := range e.transitionsFrom(program.StateVertex(source)) {
			if completion.Awaits.Kind != lower.TriggerNone {
				continue
			}
			if ok, err := e.completionEnabled(completion); err != nil || ok {
				return ok, err
			}
		}
		return false, nil
	}
	selected, err := e.selectTransitions(&event)
	if err != nil || len(selected) > 0 {
		return len(selected) > 0, err
	}
	msg, ok := event.Payload.(Message)
	if !ok {
		return false, nil
	}
	taking, err := e.doBehaviorsTaking(msg, nil)
	return len(taking) > 0, err
}

// changeLabel names a change-triggered transition as eventLabel names a time event.
func (e *StateExecutor) changeLabel(trans *lower.Transition) string {
	transitions := e.transitionsFrom(trans.SourceRef)
	if pos := slices.Index(transitions, trans); pos >= 0 {
		return fmt.Sprintf("change %s %s", e.nameOfVertex(trans.SourceRef), e.transitionName(transitions, pos))
	}
	return e.transitionDescription(trans)
}

// chooseStepOrder draws what goes first under ChoiceStepOrder — the move of a due do
// behavior, or the dispatch — and reports whether the dispatch does.
func (e *StateExecutor) chooseStepOrder(due []*doAction, dispatch string) (bool, error) {
	choice := e.stepOrderChoice(due, dispatch)
	scheduling := e.ctx.scheduling()
	choice.Taken = scheduling.choose(choice, nil)
	if err := scheduling.refusal(); err != nil {
		return false, err
	}
	if choice.Taken == 0 && len(due) == 1 {
		choice.Span = e.graph.StateSpan(due[0].state)
	}
	e.noteChoice(choice)
	return choice.Taken == 1, nil
}

// stepOrderChoice is the ChoiceStepOrder between a move of one of the due do
// behaviors and the dispatch, before it is drawn.
func (e *StateExecutor) stepOrderChoice(due []*doAction, dispatch string) ChoicePoint {
	choice := ChoicePoint{
		Kind:         choiceStepOrder,
		Where:        stepWherePrefix + semantics.FormatReal(e.ctx.clock.now),
		Alternatives: []string{doStepLabel(e.stateNames(e.statesOf(due))), dispatch},
		File:         e.stateMachine.DocName,
		Span:         e.stateMachine.DeclSpan,
	}
	var steps lower.Footprint
	for _, act := range due {
		steps = unionFootprints(steps, doStepFootprint(e, act.state))
	}
	choice.alike = e.ctx.heldAlike
	classifyChoice(e.ctx.choiceSerials, &choice, []lower.Footprint{steps, dispatchFootprint(e)}, nil)
	return choice
}

// noteRoundStepOrder records the step order a fixed policy's round takes without
// drawing it: a due do move goes before a dispatch that would act now, as the
// round runs whole and dispatches after it. The order is the library's open one
// all the same, so the run reports it as the unit-at-a-time policies do; a
// preview that fails records nothing, the dispatch surfacing the failure after the round.
func (e *StateExecutor) noteRoundStepOrder(due []*doAction) {
	dispatch := e.dueDispatch()
	if !dispatch.acts || dispatch.fails != nil {
		return
	}
	choice := e.stepOrderChoice(due, dispatch.step)
	if len(due) == 1 {
		choice.Span = e.graph.StateSpan(due[0].state)
	}
	e.noteChoice(choice)
}

// doStepLabel names the move of one of the states' do behaviors as a step order's alternative.
func doStepLabel(states []string) string {
	return "do " + strings.Join(states, " or ")
}

// dispatchOne is runStep's dispatch phase: a risen change condition fires, else
// the next due event is dispatched; false when neither is there.
func (e *StateExecutor) dispatchOne(progress *dueProgress) (bool, error) {
	if e.ctx.interrupted() {
		return false, ErrInterrupted
	}
	maxStateEvents := e.ctx.maxStateEvents
	fired, err := e.pollChangeEvents()
	if err != nil {
		return false, fmt.Errorf("poll change conditions: %w", err)
	}
	if fired {
		if progress.events >= maxStateEvents {
			return false, e.eventBudgetExceeded(maxStateEvents)
		}
		progress.events++
		return true, nil
	}
	delivered, err := e.deliverPendingSignal()
	if err != nil || !delivered {
		return false, err
	}
	if progress.events >= maxStateEvents {
		return false, e.eventBudgetExceeded(maxStateEvents)
	}
	progress.events++
	if err := e.processNextEvent(); err != nil {
		return false, fmt.Errorf("process event: %w", err)
	}
	progress.noteDispatch(*e.lastDispatch)
	return true, nil
}

func (e *StateExecutor) finished() bool { return e.released || e.state.Ended() }
func (e *StateExecutor) running() bool  { return e.inRun }

// runUnit is one step of the machine's run: one unit (runOne) where a step is one
// move — under `check`, `replay` and `explore` — else one run-to-completion step.
func (e *StateExecutor) runUnit(progress *dueProgress) (bool, error) {
	if e.ctx.scheduling().oneMove() {
		return e.oneUnit(progress)
	}
	return e.runStep(progress)
}

// runStep is one run-to-completion step (a do round, a risen change condition,
// else the next due event); false when nothing was left to do at this instant.
func (e *StateExecutor) runStep(progress *dueProgress) (bool, error) {
	e.resetEntering()
	if e.heldReady() {
		return e.entryStep(progress)
	}
	if e.completionDue {
		return true, e.completeMachine()
	}
	if e.ctx.interrupted() {
		return false, ErrInterrupted
	}
	maxStateEvents, maxDoSteps := e.ctx.maxStateEvents, e.ctx.maxDoSteps
	ran, err := e.runDoRound()
	if err != nil {
		return false, err
	}
	progress.doSteps += int64(ran)
	if progress.doSteps >= maxDoSteps {
		return false, budgetExceeded(ErrDoStepLimitExceeded,
			fmt.Sprintf("state machine exceeded max do action steps (%d steps; raise %s to allow more), possible non-terminating do behavior",
				maxDoSteps, MaxDoStepsEnvVar))
	}
	fired, err := e.pollChangeEvents()
	if err != nil {
		return false, fmt.Errorf("poll change conditions: %w", err)
	}
	if fired {
		if progress.events >= maxStateEvents {
			return false, e.eventBudgetExceeded(maxStateEvents)
		}
		progress.events++
		return true, nil
	}
	delivered, err := e.deliverPendingSignal()
	if err != nil {
		return false, err
	}
	if !delivered {
		return ran > 0, nil // do behaviors still running may yet queue events
	}
	if progress.events >= maxStateEvents {
		return false, e.eventBudgetExceeded(maxStateEvents)
	}
	progress.events++
	if err := e.processNextEvent(); err != nil {
		return false, fmt.Errorf("process event: %w", err)
	}
	progress.noteDispatch(*e.lastDispatch)
	return true, nil
}

func (e *StateExecutor) eventBudgetExceeded(maxStateEvents int64) error {
	return budgetExceeded(ErrStateEventLimitExceeded,
		fmt.Sprintf("state machine exceeded max events (%d events; raise %s to allow more), possible infinite loop",
			maxStateEvents, MaxStateEventsEnvVar))
}

// startDoAction registers a state's do behavior as running. Re-entering a
// state restarts its do behavior rather than resuming the abandoned one; the entry
// site under way offers the behavior's due steps against the entries left in the move.
func (e *StateExecutor) startDoAction(state program.StateID) {
	if e.parkedEntryOf(state) != nil {
		return // the do behaviors are behind the entry's remainder (parkEntry)
	}
	pending := e.behaviorsOf(state).Do
	if len(pending) == 0 {
		return
	}
	e.registerDoAction(&doAction{
		state:   state,
		pending: slices.Clone(pending),
		firing:  e.currentFiring(),
	})
}

// parkEntry registers the remainder of a state's entry (run, parked for a message, and
// the behaviors rest after it) as its do action, ahead of its do behaviors.
func (e *StateExecutor) parkEntry(state program.StateID, run *doRun, rest []lower.StateBehavior) {
	e.registerDoAction(&doAction{
		state:     state,
		pending:   slices.Concat(rest, e.behaviorsOf(state).Do),
		firing:    e.currentFiring(),
		run:       run,
		entering:  true,
		entryLeft: len(rest),
	})
}

// registerDoAction makes act the running do action of its state, replacing the one
// abandoned when the state was last exited, and offers it to the entry site under way.
func (e *StateExecutor) registerDoAction(act *doAction) {
	e.stopDoAction(act.state)
	e.doActions = append(e.doActions, act)
	e.began = append(e.began, act)
	if e.inFront(choiceEntryOrder) {
		e.front.offer(act)
	}
}

// parkedEntryOf is the do action still running state's parked entry, nil once the
// entry has run to its end or where it ran at the instant.
func (e *StateExecutor) parkedEntryOf(state program.StateID) *doAction {
	for _, act := range e.doActions {
		if act.state == state && act.entering {
			return act
		}
	}
	return nil
}

// resumeEntering counts the running do behaviors of the states as begun by the move, which
// goes on entering below them.
func (e *StateExecutor) resumeEntering(states []program.StateID) {
	for _, act := range e.doActions {
		if slices.Contains(states, act.state) && !slices.Contains(e.began, act) {
			e.began = append(e.began, act)
		}
	}
}

// behaviorsOf returns the lowered entry, do and exit behaviors of a state, and
// an empty set for a state lowering recorded none for.
func (e *StateExecutor) behaviorsOf(state program.StateID) *lower.StateBehaviors {
	if behaviors := e.graph.BehaviorsOf(state); behaviors != nil {
		return behaviors
	}
	return &lower.StateBehaviors{}
}

// stopDoAction abandons whatever is left of a state's do behavior, which is
// what exiting the state does to it: a behavior paused on the clock ends there.
func (e *StateExecutor) stopDoAction(state program.StateID) {
	kept := e.doActions[:0]
	for _, act := range e.doActions {
		if act.state != state {
			kept = append(kept, act)
			continue
		}
		if act.run != nil {
			e.endDoRun(act.run)
			act.run = nil
		}
	}
	for i := len(kept); i < len(e.doActions); i++ {
		e.doActions[i] = nil
	}
	e.doActions = kept
}

// endDoRun ends a do behavior an exit abandons; while a move a refused witness
// may undo is under way, the end waits for the move to be kept (see moveMark).
func (e *StateExecutor) endDoRun(run *doRun) {
	if e.moving != nil {
		e.moving.ended = append(e.moving.ended, run)
		return
	}
	run.end(e.ctx)
}

// runDoRound advances every running do behavior with an action due by one action
// and returns how many ran. One round is how concurrently active states share
// the machine: each performs one action before any performs its next, in an
// order the policy draws (entry order by default), reported as a choice where
// two or more are due, and each before the dispatch due beside it, reported as
// a step order where that dispatch would act. A behavior that waits on the clock
// or for a message pauses there and is a state's action for the round its wait ends in.
func (e *StateExecutor) runDoRound() (int, error) {
	if len(e.doActions) == 0 {
		return 0, nil
	}
	due := make([]*doAction, 0, len(e.doActions))
	for _, act := range e.doActions {
		if act.due(e.ctx) {
			due = append(due, act)
		}
	}

	ran := 0
	for len(due) > 0 {
		due = slices.DeleteFunc(due, func(act *doAction) bool { return !e.isRunningDoAction(act) })
		if len(due) == 0 {
			break
		}
		e.noteRoundStepOrder(due)
		next, err := e.chooseDoAction(due)
		if err != nil {
			return ran, err
		}
		act := due[next]
		due = slices.Delete(due, next, next+1)
		if err := e.stepDoAction(act, func(run *doRun) (*doRun, error) { return run.resume(e.ctx) }); err != nil {
			return ran, err
		}
		ran++
	}
	return ran, e.settleDoActions()
}

// stepDoAction performs one action of a do behavior: the behavior under way goes
// on as told, else the next behavior begins.
func (e *StateExecutor) stepDoAction(act *doAction, goOn func(*doRun) (*doRun, error)) error {
	run := act.run
	var behavior lower.StateBehavior
	if run == nil {
		behavior = act.pending[0]
	} else {
		behavior = run.host.behavior
	}
	if err := e.validateBehaviorMultiplicity(behavior); err != nil {
		return fmt.Errorf("do action in state %s: %w", e.nameOfState(act.state), err)
	}

	e.moved = true
	if e.trace() != nil {
		if act.entering {
			e.trace().recordEntryStep(e.traceOrigin(), e.nameOfState(act.state), e.StatePathOf(act.state), e.regionPathName(act.state))
		} else {
			e.trace().recordDoStep(e.traceOrigin(), e.nameOfState(act.state), e.StatePathOf(act.state), e.regionPathName(act.state))
		}
	}
	if run == nil {
		act.pending = act.pending[1:]
		if act.entering {
			if act.entryLeft == 0 {
				act.entering = false // the first do behavior begins
			} else {
				act.entryLeft--
			}
		}
		if run = e.newDoRun(behavior, act.firing); run == nil {
			act.settleEntering()
			return nil
		}
		goOn = func(run *doRun) (*doRun, error) { return run.resume(e.ctx) }
	}
	var err error
	act.run, err = goOn(run)
	if err != nil {
		return fmt.Errorf("do action in state %s: %w", e.nameOfState(act.state), err)
	}
	act.settleEntering()
	return nil
}

// settleEntering ends the entry of an entering action whose last entry behavior has run.
func (act *doAction) settleEntering() {
	if act.entering && act.run == nil && act.entryLeft == 0 {
		act.entering = false
	}
}

// doBehaviorsTaking lists the do behaviors the message being dispatched lets go on:
// those parked at an accept for it, except in a state a transition chosen for it
// leaves or fires within — the transition is the message's only taker there, as
// the innermost enabled transition is among transitions, so a do behavior of the
// state whose substate takes the message does not take it too. A port failing to
// resolve on the way is the error.
func (e *StateExecutor) doBehaviorsTaking(m Message, candidates []dispatchCandidate) ([]*doAction, error) {
	var taking []*doAction
	for _, act := range e.doActions {
		if act.run == nil || e.takenByChosen(act.state, candidates) {
			continue
		}
		accepted, err := act.run.acceptsMessage(m)
		if err != nil {
			return nil, fmt.Errorf("do action in state %s: %w", e.nameOfState(act.state), err)
		}
		if accepted {
			taking = append(taking, act)
		}
	}
	return taking, nil
}

// takenByChosen reports whether the transition chosen for a candidate takes the
// message from the state's do behavior: it leaves the state, itself or a state
// enclosing it, or fires out of the state or a state within it; a firing that
// would fail counts as one.
func (e *StateExecutor) takenByChosen(state program.StateID, candidates []dispatchCandidate) bool {
	for _, candidate := range candidates {
		if e.isBelowOrEqual(candidate.source, state) {
			return true
		}
		exited, ok := e.exitedBy(candidate)
		if !ok {
			return true
		}
		for _, left := range exited {
			if e.isBelowOrEqual(state, left) {
				return true
			}
		}
	}
	return false
}

// exitedBy lists the states firing the candidate's chosen transition along its
// route exits, or may exit while the route is open at a choice, as fireFrom exits
// them; false where the firing would fail.
func (e *StateExecutor) exitedBy(candidate dispatchCandidate) ([]program.StateID, bool) {
	trans, r := candidate.chosen, candidate.route
	if ps := trans.TargetRef.Pseudo(); ps != 0 && e.isSynchronizationTarget(program.PseudoVertex(ps)) {
		return e.exitedBySynchronization(trans, ps, r, candidate.event)
	}
	if !r.settled() {
		return nil, false
	}
	if region := e.activeRegionOf(candidate.source); region != 0 {
		source := e.regionActiveState(region)
		return e.mayExit(r, trans, source, func(target program.StateID) []program.StateID { return e.exitedInRegion(region, trans, target) })
	}
	origin := e.moveOrigin()
	return e.mayExit(r, trans, origin, func(target program.StateID) []program.StateID { return e.exitedByMove(origin, trans, target) })
}

// exitedInRegion lists the states a transition out of region's active state exits
// on its way to route, as fireTransitionInRegion exits them.
func (e *StateExecutor) exitedInRegion(region program.RegionID, trans *lower.Transition, route program.StateID) []program.StateID {
	sourceRegion, targetRegion := e.regionMove(region, route)
	if targetRegion == 0 {
		owner := e.regionOwner(region)
		if owner == 0 {
			var exited []program.StateID
			for _, top := range e.topRegions() {
				if active, ok := e.regionActive(top); ok {
					exited = append(exited, e.exitPath(active, 0, 0)...)
				}
			}
			return exited
		}
		lca := e.getLCA(owner, route)
		if lca == route {
			return e.regionsExitPath(route)
		}
		return e.exitPath(owner, lca, 0)
	}
	keep := e.regionKeep(targetRegion, trans, route)
	if sourceRegion == targetRegion {
		return e.regionExitPath(sourceRegion, keep)
	}
	return append(e.regionExitPath(sourceRegion, 0), e.regionExitPath(targetRegion, keep)...)
}

// exitedBySynchronization lists the states a transition into a fork, join or
// history exits, as fireTransition exits them; a join counts only segments firing now.
func (e *StateExecutor) exitedBySynchronization(trans *lower.Transition, ps program.PseudoID, r route, event *Event) ([]program.StateID, bool) {
	switch e.pseudoKind(ps) {
	case ast.PseudostateFork:
		plan, err := e.forkPlan(ps)
		if err != nil {
			return nil, false
		}
		return e.exitedForFork(trans, e.graph.ForkOwner(plan))
	case ast.PseudostateJoin:
		if !r.settled() {
			return nil, true
		}
		if _, err := e.joinSources(ps); err != nil {
			return nil, false
		}
		plan, err := e.joinPlan(ps)
		if err != nil {
			return nil, false
		}
		return e.joinExits(plan, trans, r, event)
	default:
		owner, err := e.historyOwner(ps)
		if err != nil {
			return nil, false
		}
		return e.exitedByMove(e.moveOrigin(), trans, owner), true
	}
}

// exitedForFork lists the states a transition into a fork whose branches enter
// owner's regions exits, as leaveForFork exits them; false where it would fail.
func (e *StateExecutor) exitedForFork(trans *lower.Transition, owner program.StateID) ([]program.StateID, bool) {
	source := trans.SourceRef.State()
	region := e.activeRegionOf(source)
	if region == 0 {
		return e.exitedByMove(e.moveOrigin(), trans, owner), true
	}
	if _, targetRegion := e.regionMove(region, owner); targetRegion == 0 && e.regionOwner(region) == 0 {
		return nil, false
	}
	return e.exitedInRegion(region, trans, owner), true
}

// exitedByMove lists the states a move from current to target exits, as
// transitionToInto exits them.
func (e *StateExecutor) exitedByMove(current program.StateID, trans *lower.Transition, target program.StateID) []program.StateID {
	return e.exitPath(current, e.moveBoundary(current, trans, target), 0)
}

// enteredByMove lists the states a move of the single active hierarchy from
// current to target enters, outermost first.
func (e *StateExecutor) enteredByMove(current program.StateID, trans *lower.Transition, target program.StateID) []program.StateID {
	return e.descendantChain(e.moveBoundary(current, trans, target), target)
}

// enteredInRegion lists the states a transition out of region's active state
// enters on its way to target, outermost first, as moveInRegion enters them.
func (e *StateExecutor) enteredInRegion(region program.RegionID, trans *lower.Transition, target program.StateID) []program.StateID {
	_, targetRegion := e.regionMove(region, target)
	if targetRegion == 0 {
		owner := e.regionOwner(region)
		if owner == 0 {
			return e.rootToLeaf(target)
		}
		return e.descendantChain(e.getLCA(owner, target), target)
	}
	return e.descendantChain(e.regionKeep(targetRegion, trans, target), target)
}

// resumeDoBehaviors lets the do behaviors taking the message being dispatched go
// on with it, before the transitions selected fire, and names the states whose
// behavior did. One an earlier behavior's step has already ended is skipped.
func (e *StateExecutor) resumeDoBehaviors(taking []*doAction, m Message) ([]string, error) {
	var resumed []string
	for _, act := range taking {
		if !e.isRunningDoAction(act) {
			continue
		}
		if err := e.stepDoAction(act, func(run *doRun) (*doRun, error) { return run.offer(e.ctx, m) }); err != nil {
			return resumed, err
		}
		resumed = append(resumed, e.doBehaviorDescription(act.state))
	}
	if len(resumed) == 0 {
		return nil, nil
	}
	return resumed, e.settleDoActions()
}

// doBehaviorDescription names a state's do behavior as decisions and dispatches report it.
func (e *StateExecutor) doBehaviorDescription(state program.StateID) string {
	return "do behavior of state " + e.nameOfState(state)
}

// settleDoActions drops the do behaviors that have finished and schedules the
// completion of their states and newly completed owners.
func (e *StateExecutor) settleDoActions() error {
	if err := e.resumeParkedEntries(); err != nil {
		return err
	}
	if e.state.Ended() {
		return nil
	}
	finished := make([]program.StateID, 0, len(e.doActions))
	kept := e.doActions[:0]
	for _, act := range e.doActions {
		if !act.finished() {
			kept = append(kept, act)
			continue
		}
		finished = append(finished, act.state)
	}
	for i := len(kept); i < len(e.doActions); i++ {
		e.doActions[i] = nil
	}
	e.doActions = kept

	// A state completes once its do behavior has finished and its body, where it
	// runs one, has reached `done`; completeIfDone schedules the latter case, and a
	// body the move has yet to enter completes nothing.
	scheduledOwners := make(map[program.StateID]struct{}, len(finished))
	for _, state := range finished {
		if e.bodyAhead(state) || (e.bodyRunning(state) && !e.stateComplete(state)) {
			continue
		}
		if err := e.scheduleCompletionTransitions(state); err != nil {
			return fmt.Errorf("schedule completion of state %s: %w", e.nameOfState(state), err)
		}
		if region := e.RegionIDOf(state); region != 0 && e.regionState(region) == state {
			owner := e.regionOwner(region)
			if owner != 0 && e.stateComplete(owner) {
				if _, ok := scheduledOwners[owner]; !ok {
					scheduledOwners[owner] = struct{}{}
					if err := e.scheduleCompletionTransitions(owner); err != nil {
						return fmt.Errorf("schedule completion of state %s: %w", e.nameOfState(owner), err)
					}
				}
			}
		}
		if err := e.completeIfDone(state); err != nil {
			return fmt.Errorf("complete after do behavior of state %s: %w", e.nameOfState(state), err)
		}
	}
	return nil
}

// chooseDoAction resolves which of the do behaviors due in a round acts next: the
// policy draws the pick and, with several due, the choice is reported; a replay
// that cannot follow its witness here is its refusal, and none acts.
func (e *StateExecutor) chooseDoAction(due []*doAction) (int, error) {
	if len(due) < 2 {
		return 0, nil
	}
	states := make([]program.StateID, len(due))
	for i, act := range due {
		states[i] = act.state
	}
	choice := e.regionOrderChoice("do round at t="+semantics.FormatReal(e.ctx.clock.now), states, func(state program.StateID) lower.Footprint {
		return doStepFootprint(e, state)
	})
	if err := e.ctx.scheduling().refusal(); err != nil {
		return 0, err
	}
	e.noteChoice(choice)
	return choice.Taken, nil
}

// isRunningDoAction reports whether a do action is still registered, which it
// is not once its state has been exited.
func (e *StateExecutor) isRunningDoAction(act *doAction) bool {
	for _, running := range e.doActions {
		if running == act {
			return true
		}
	}
	return false
}

// hasRunningDoAction reports whether a state's do behavior is still running.
func (e *StateExecutor) hasRunningDoAction(state program.StateID) bool {
	for _, act := range e.doActions {
		if act.state == state {
			return true
		}
	}
	return false
}

// SendSignal injects a signal event into the state machine.
// This is the primary API for driving state machines with external signals.
// The signal is enqueued and will be processed on the next ProcessNextEvent call.
func (e *StateExecutor) SendSignal(signalType string, args map[string]Value) {
	e.enqueueSignal(Message{SignalType: signalType, Payload: args})
}

// invokeOperation injects a call event for the named operation, as given and
// bound to no declaration. Transitions triggered by that operation fire;
// transitions triggered by another do not.
func (e *StateExecutor) invokeOperation(operation string, args map[string]Value) {
	e.queueCall(Call{Operation: operation, Args: args})
}

// queueCall queues a call event carrying the payload.
func (e *StateExecutor) queueCall(payload Call) {
	e.moved = true
	e.enqueue(Event{
		ID:        e.nextEventID,
		Type:      eventCall,
		Timestamp: e.ctx.clock.now,
		Payload:   payload,
	})
	e.nextEventID++
}

// enqueueSignal queues a message as an accept event, to fire immediately.
func (e *StateExecutor) enqueueSignal(msg Message) {
	e.moved = true
	e.enqueue(e.signalEvent(msg))
	e.nextEventID++
}

// enqueue queues ev as work the machine's next run takes; a released machine
// has no next run, so it takes no event.
func (e *StateExecutor) enqueue(ev Event) {
	if e.released {
		return
	}
	e.eventQueue.Push(ev)
	e.ctx.workChanged()
}

// signalEvent is the event enqueueSignal queues for a message in flight.
func (e *StateExecutor) signalEvent(msg Message) Event {
	return Event{
		ID:        e.nextEventID,
		Type:      eventAccept,
		Timestamp: e.ctx.clock.now,
		Payload:   msg,
	}
}

// deliverPendingSignal reports whether an event is due, first queueing a bus
// message this machine takes: one in flight is due now, so it goes ahead of a
// timer set for later rather than after the run has advanced to it. Messages
// this machine leaves, and one whose port fails to resolve, stay in flight; one
// sent to its object that nothing of the object takes is queued to be dropped.
func (e *StateExecutor) deliverPendingSignal() (bool, error) {
	var failed error
	msg, ok := e.ctx.takeMessage(func(m Message) bool {
		if failed != nil {
			return false
		}
		takes, err := e.takesMessage(m)
		if err != nil {
			failed = err
			return false
		}
		return takes
	})
	if failed != nil {
		return false, failed
	}
	if !ok {
		return e.hasDueEvent(), nil
	}
	// A message the machine takes only to drop it is not accepted: its transfer stays open.
	if reacts, err := e.reactsTo(msg); err != nil {
		return false, err
	} else if reacts {
		accepting, err := e.materializeOccurrence()
		if err != nil {
			return false, err
		}
		if err := e.ctx.recordTransfer(msg, accepting, e.self); err != nil {
			return false, err
		}
	}
	e.enqueueSignal(msg)
	return true, nil
}

// takesMessage reports whether this machine is the one to take a message in
// flight: one it can react to, unless its guards would drop it while a sibling
// machine of the same object would fire on it; or one sent to its object that
// no behavior of the object is placed to take, which its dispatch drops.
func (e *StateExecutor) takesMessage(m Message) (bool, error) {
	reacts, err := e.reactsTo(m)
	if err != nil {
		return false, err
	}
	if reacts {
		return !e.yieldsTo(m), nil
	}
	return e.dropsMessage(m)
}

// dropsMessage reports whether a message sent to this machine's object is this
// machine's to take and drop: the object's machines are settled at the instant,
// no transition of theirs accepts it, no do behavior of theirs and no action the
// object performs is parked at an accept for it, and this is the first of the
// object's machines, so that one dispatch drops it (UML 2.5.1 §14.2.3.9.1: an
// event occurrence that triggers no transition and is not deferred is
// discarded). A machine still busy at the instant — an entry cascade held, a
// completion or an event due, a do behavior with a step to take — is not asked:
// what it goes on to may take the message, as a completion transition's effect
// does (UML 2.5.1 §14.2.3.8.3: completion events are dispatched first). A
// deferred signal is kept by the do behavior of its state, so it is reacted to,
// not dropped. A machine of the object that has ended takes no part: it neither
// takes the message nor owns the drop, which falls to the first machine still
// running. A message routed to a port or to a named receiver is left in
// flight: its takers are the accepts on that port or node, which another
// object's behavior may hold.
func (e *StateExecutor) dropsMessage(m Message) (bool, error) {
	if e.self == nil || !m.addressedTo(e.self.ID) {
		return false, nil
	}
	e.ctx.notePollReadsWork()
	if !e.settledNow() {
		return false, nil
	}
	first := true
	for _, behavior := range e.ctx.objectBehaviors {
		if behavior.Object != e.self {
			continue
		}
		switch {
		case behavior.State == e:
		case behavior.State != nil:
			if behavior.State.finished() {
				continue
			}
			if !behavior.State.settledNow() {
				return false, nil
			}
			if reacts, err := behavior.State.reactsTo(m); err != nil || reacts {
				return false, err
			}
			if !e.seenBehavior(behavior) {
				first = false
			}
		case behavior.Action != nil:
			if accepts, err := behavior.Action.AcceptsMessage(m); err != nil || accepts {
				return false, err
			}
		}
	}
	return first, nil
}

// settledNow reports whether the machine has nothing to do at the instant: no
// entry cascade held, no completion of its own due, no queued event due and no
// do behavior with a step to take.
func (e *StateExecutor) settledNow() bool {
	return !e.heldReady() && !e.completionDue && !e.hasDueEvent() && !e.HasPendingDoWork()
}

// seenBehavior reports whether this machine is attached ahead of behavior among
// the object's behaviors.
func (e *StateExecutor) seenBehavior(behavior *ObjectBehavior) bool {
	for _, b := range e.ctx.objectBehaviors {
		if b == behavior {
			return false
		}
		if b.State == e {
			return true
		}
	}
	return false
}

// yieldsTo reports whether a machine the performer also exhibits, one that
// would fire on the message where this one would only drop it, should
// take it instead. A guard error is left for the dispatch of the machine whose
// guard it is to report: this machine takes the message when its own guard
// fails, and leaves it when a sibling's does.
func (e *StateExecutor) yieldsTo(m Message) bool {
	siblings := e.siblingsAccepting(m)
	if len(siblings) == 0 {
		return false
	}
	e.ctx.notePollReadsData()
	if own, err := e.Decide(m); err != nil || own.Enabled() {
		return false
	}
	for _, sibling := range siblings {
		if theirs, err := sibling.Decide(m); err != nil || theirs.Enabled() {
			return true
		}
	}
	return false
}

// siblingsAccepting lists the other machines the performer exhibits whose active
// configuration accepts the message, in the order they were attached. One whose
// accept port fails to resolve is listed too: its own dispatch reports that.
func (e *StateExecutor) siblingsAccepting(m Message) []*StateExecutor {
	if e.self == nil {
		return nil
	}
	var siblings []*StateExecutor
	for _, behavior := range e.ctx.objectBehaviors {
		sibling := behavior.State
		if sibling == nil || sibling == e || behavior.Object != e.self {
			continue
		}
		if accepted, err := sibling.reactsTo(m); err != nil || accepted {
			siblings = append(siblings, sibling)
		}
	}
	return siblings
}

// reactsTo reports whether a message in flight is one this machine would act on:
// its configuration accepts it, or a do behavior under way is parked at an
// accept for it, which dispatching the message lets go on with it.
func (e *StateExecutor) reactsTo(m Message) (bool, error) {
	if accepted, err := e.acceptableMessage(m); err != nil || accepted {
		return accepted, err
	}
	taking, err := e.doBehaviorsTaking(m, nil)
	return len(taking) > 0, err
}

// acceptableMessage reports whether a message in flight is one this machine can
// react to now: a transition out of the active configuration accepts it (one
// routed to a port only `via` that port). Resolving the port a `via` names may
// materialize it, which can fail.
func (e *StateExecutor) acceptableMessage(m Message) (bool, error) {
	return e.acceptsSignal(m)
}

// HasPendingSignal reports whether a signal this machine reacts to is in flight:
// one its configuration accepts, or a do behavior under way is parked at an
// accept for. Such a signal is due now, unlike a queued event's timestamp: the
// next step delivers and dispatches it.
func (e *StateExecutor) HasPendingSignal() bool {
	return e.hasPendingSignal()
}

// AcceptsMessage reports whether the machine would take a message in flight: it
// reaches this machine and triggers a transition out of an active state, or lets
// a do behavior parked at an accept go on. Whether a
// transition fires is decided by its guard; see Decide. Resolving the port a
// trigger accepts `via` may fail; a port it materializes on the way is discarded,
// as everything the preview builds.
func (e *StateExecutor) AcceptsMessage(m Message) (accepted bool, err error) {
	e.preview(func() { accepted, err = e.reactsTo(m) })
	return accepted, err
}

// TakesMessage previews whether delivery would let this machine take the message:
// it reacts to it and does not yield it to a sibling machine that would fire.
func (e *StateExecutor) TakesMessage(m Message) (takes bool, err error) {
	defer e.ctx.previewExecutorRun(&e.driven)()
	e.preview(func() { takes, err = e.takesMessage(m) })
	return takes, err
}

// TriggeredBy previews whether a transition out of an active or enclosing state is
// triggered by the message, whatever its guard; do behaviors aside.
func (e *StateExecutor) TriggeredBy(m Message) (triggered bool, err error) {
	e.preview(func() { triggered, err = e.acceptsSignal(m) })
	return triggered, err
}

// preview runs fn as a probe of the context, which beginProbe undoes whole.
func (e *StateExecutor) preview(fn func()) {
	defer e.ctx.beginProbe()()
	fn()
}

// Decision is what dispatching a message now would do: the transitions that
// would fire on it, or the do behaviors parked at an accept it lets go on.
type Decision struct {
	Fires   []string
	Resumes []string
}

// Enabled reports whether dispatching the message would do something with it.
func (d Decision) Enabled() bool {
	return len(d.Fires) > 0 || len(d.Resumes) > 0
}

// Decide decides a message as the step dispatching it would — the payload bound,
// the guards evaluated against the data as it stands — without taking it. The
// machine, its data, its budget and the message are left as they were found: a
// value a guard derives on the way is derived again when dispatch reads it, and an
// object materialized on the way — to bind the payload, or by a guard reaching an
// occurrence not yet built — starts its behaviors as under dispatch, so the guard
// reads what they make of it, then is discarded along with them and anything they
// sent. So is a port materialized to tell whether the message reaches the machine
// at all. A payload or guard error is returned. Among several enabled transitions
// it names the one this machine's own run would fire, its scheduler left in place.
// A do behavior parked at an accept the message would let go on is named too.
func (e *StateExecutor) Decide(m Message) (decision Decision, err error) {
	defer e.ctx.previewExecutorRun(&e.driven)()
	e.preview(func() { decision, _, err = e.decide(m) })
	return decision, err
}

// DecideTransitions is Decide reporting alongside the decision the transitions
// its Fires describe, in the same order.
func (e *StateExecutor) DecideTransitions(m Message) (decision Decision, transitions []*lower.Transition, err error) {
	defer e.ctx.previewExecutorRun(&e.driven)()
	e.preview(func() { decision, transitions, err = e.decide(m) })
	return decision, transitions, err
}

// decide is Decide under the preview that discards what it builds. It selects the
// message's takers as broadcastEvent does, so the two agree.
func (e *StateExecutor) decide(m Message) (Decision, []*lower.Transition, error) {
	event := Event{Type: eventAccept, Timestamp: e.ctx.clock.now, Payload: m}
	accepted, err := e.acceptableMessage(m)
	if err != nil {
		return Decision{}, nil, err
	}
	var candidates []dispatchCandidate
	if accepted {
		selected, err := e.selectTransitions(&event)
		if err != nil {
			return Decision{}, nil, err
		}
		if candidates, err = e.chooseTransitions(selected, &event); err != nil {
			return Decision{}, nil, err
		}
	}
	taking, err := e.doBehaviorsTaking(m, candidates)
	if err != nil {
		return Decision{}, nil, err
	}
	var decision Decision
	var transitions []*lower.Transition
	for _, candidate := range candidates {
		decision.Fires = append(decision.Fires, e.transitionDescription(candidate.chosen))
		transitions = append(transitions, candidate.chosen)
	}
	for _, act := range taking {
		decision.Resumes = append(decision.Resumes, e.doBehaviorDescription(act.state))
	}
	return decision, transitions, nil
}

// Performer is the object this machine is performed by, nil for none.
func (e *StateExecutor) Performer() *Instance {
	return e.self
}

// hasPendingSignal reports whether the next step would act on a message in
// flight, without consuming it: deliver one, or report an accept port that
// fails to resolve.
func (e *StateExecutor) hasPendingSignal() bool {
	_, ok := e.pendingSignal()
	return ok
}

// pendingSignal is the message in flight deliverPendingSignal would take, the
// first the machine takes; ok as hasPendingSignal, so a failing port counts.
func (e *StateExecutor) pendingSignal() (Message, bool) {
	if !e.driven.settled() {
		// The machine, or a behavior under it, is mid-call: its state moves between polls.
		e.pending.valid = false
		return e.scanPending(nil, 0)
	}
	memo := &e.pending
	if memo.holds(e) {
		if memo.ok || memo.bus.posts == e.ctx.bus.posts {
			if memo.readsData {
				e.ctx.notePollReadsData()
			}
			return memo.msg, memo.ok
		}
		// The bus only grew since a negative answer: the messages added are examined.
		return e.scanPending(memo, memo.scanned)
	}
	memo.readsData, memo.readsWork = false, false
	return e.scanPending(memo, 0)
}

// scanPending polls the bus from its from-th message for one the machine takes,
// recording in memo, if any, the marks the answer holds under and what it read.
func (e *StateExecutor) scanPending(memo *pendingMemo, from int) (Message, bool) {
	if memo != nil {
		memo.valid, memo.bus, memo.writes, memo.work, memo.machine = true, e.ctx.bus, e.ctx.writes, e.ctx.work, e.driven.serial
		memo.msg, memo.ok, memo.scanned = Message{}, false, from
	}
	saved := e.ctx.polling
	e.ctx.polling = memo
	defer func() {
		e.ctx.polling = saved
		// A poll within a poll reads for the poll enclosing it too.
		if saved != nil && (memo == nil || memo.readsData) {
			saved.readsData = true
		}
		if saved != nil && (memo == nil || memo.readsWork) {
			saved.readsWork = true
		}
	}()
	// The bus is read in place, as TakeMessage reads it: a probe may post or drop
	// messages behind the one examined, and those are visited too.
	for i := from; i < len(e.ctx.messages); i++ {
		msg := e.ctx.messages[i]
		if memo != nil {
			memo.scanned = i + 1
		}
		if takes, err := e.takesMessage(msg); err != nil || takes {
			if memo != nil {
				memo.msg, memo.ok = msg, true
			}
			return msg, true
		}
	}
	return Message{}, false
}

// holds reports whether the memo still answers for e: taken, and nothing it
// depends on moved since, the objects' data counting only where the scan read it.
func (memo *pendingMemo) holds(e *StateExecutor) bool {
	return memo.valid && memo.machine == e.driven.serial && memo.bus.cuts == e.ctx.bus.cuts &&
		(!memo.readsData || memo.writes == e.ctx.writes) &&
		(!memo.readsWork || memo.work == e.ctx.work)
}

// acceptsSignal reports whether any transition out of the active configuration,
// or out of a composite state enclosing it, is triggered by this signal.
func (e *StateExecutor) acceptsSignal(msg Message) (bool, error) {
	for _, leaf := range e.activeStates() {
		if accepted, err := e.acceptsSignalAlong(leaf, msg); err != nil || accepted {
			return accepted, err
		}
	}
	return false, nil
}

// acceptsSignalAlong reports whether a transition out of a leaf state or a state
// enclosing it is triggered by this message's signal. Only a message of the right
// signal resolves the transition's `via` port; a failure to do so is returned.
func (e *StateExecutor) acceptsSignalAlong(leaf program.StateID, msg Message) (bool, error) {
	for _, trans := range e.acceptTransitionsAlong(leaf) {
		if !e.triggerSignalMatches(trans, msg) {
			continue
		}
		reaches, err := e.transitionReached(trans, msg)
		if err != nil || reaches {
			return reaches, err
		}
	}
	return false, nil
}

// acceptTransitionsAlong lists the accept-triggered transitions out of a leaf state
// and, after them, out of each state enclosing it; the graph fixes the list.
func (e *StateExecutor) acceptTransitionsAlong(leaf program.StateID) []*lower.Transition {
	if along, ok := e.acceptsAlong[leaf]; ok {
		return along
	}
	var along []*lower.Transition
	for _, state := range e.getParentChain(leaf) {
		for _, trans := range e.transitionsFrom(program.StateVertex(state)) {
			if trans.Awaits.Kind == lower.TriggerAccept {
				along = append(along, trans)
			}
		}
	}
	if e.acceptsAlong == nil {
		e.acceptsAlong = make(map[program.StateID][]*lower.Transition)
	}
	e.acceptsAlong[leaf] = along
	return along
}

// transitionReached reports whether a message arrives where a transition's
// `via` names: the performer's port, or the port of an object the machine's
// data binds the path's root to, as an action's accept resolves its via.
func (e *StateExecutor) transitionReached(trans *lower.Transition, msg Message) (bool, error) {
	holder, port, ok, err := e.triggerEval(trans.Scope).acceptHolder(trans.Via, trans.ViaSelf, e.self)
	if err != nil || !ok {
		return false, err
	}
	if occurrence := e.occurrenceViaPort(holder, port, trans.ViaSelf); occurrence != nil {
		holder = occurrence
	}
	return e.ctx.messageReaches(msg, e.stateMachine.Name, port, holder)
}

// occurrenceViaPort is the performance occurrence when a via not written from `this`
// names a port the state definition owns and the performer holds none by that name.
func (e *StateExecutor) occurrenceViaPort(holder *Instance, port string, viaSelf bool) *Instance {
	if viaSelf || e.self == nil || holder != e.self || e.occurrence == nil || e.occurrence == e.self || strings.Contains(port, ".") {
		return nil
	}
	if fv, ok := e.self.FeatureValues[port]; ok && isPortFeature(fv.Feature) {
		return nil
	}
	if fv, ok := e.occurrence.FeatureValues[port]; !ok || !isPortFeature(fv.Feature) {
		return nil
	}
	return e.occurrence
}

// triggerSignalMatches reports whether the message carries the signal an
// accept trigger names, by type or by the event it subsets.
func (e *StateExecutor) triggerSignalMatches(trans *lower.Transition, msg Message) bool {
	if typed := trans.SignalType; typed.Named() {
		return e.ctx.messageMatches(msg, typed, trans.Scope)
	}
	subsets := treeOf(e.graph.Exprs, trans.SubsetsID)
	return lower.FeaturePath(subsets) != "" && e.triggerEval(trans.Scope).carriesEvent(msg, subsets)
}

// triggerEval evaluates what a trigger declared in scope names, over the
// machine's data.
func (e *StateExecutor) triggerEval(scope *symbols.Scope) *EvalContext {
	ec := e.newEvalContext(scope)
	ec.inBehaviorBody = true
	ec.pushFrame(e.dataFrame())
	return ec
}

// activeStates returns the states currently active, in region declaration
// order: one per region for a composite configuration, otherwise the single
// active state.
func (e *StateExecutor) activeStates() []program.StateID {
	if len(e.activeConfig.regionStates) > 0 {
		return e.orderedRegionStates()
	}
	if current := e.getCurrentState(); current != 0 {
		return []program.StateID{current}
	}
	return nil
}

// checkStart refuses a machine declaring substates and no entry into them; one
// declaring no substate has nothing to choose and is simply active.
func (e *StateExecutor) checkStart() error {
	if len(e.topRegions()) == 0 {
		if len(e.startOf(bodyRef{})) == 0 && !e.declaresNoSubstate() {
			return fmt.Errorf("%w in state machine %s", errNoInitialState, e.stateMachine.Name)
		}
		return nil
	}
	for _, region := range e.topRegions() {
		if e.regionState(region) == 0 && len(e.startOf(regionBody(region))) == 0 {
			return fmt.Errorf("region %s has no initial state", e.regionName(region))
		}
	}
	return nil
}

// declaresNoSubstate reports a machine with no region and no substate but a
// synthesized `done`: nothing to enter, so it is active in itself (§7.18.1).
func (e *StateExecutor) declaresNoSubstate() bool {
	if len(e.topRegions()) != 0 {
		return false
	}
	return !slices.ContainsFunc(e.graph.StateIDs(), func(state program.StateID) bool {
		return !e.graph.Completing(state)
	})
}

// initialize sets current state to initial state and enters it.
func (e *StateExecutor) initialize() (err error) {
	if err := e.checkStart(); err != nil {
		return err
	}
	defer e.ctx.beginExecutorRun(&e.driven)()
	defer e.completedWhole(&err)
	defer e.unfireOnError(len(e.fired), &err)
	defer e.counting(&dueProgress{})()
	defer func() {
		if err == nil {
			err = e.startedViolation()
		}
	}()
	e.ctx.beginPerformanceLife(e.occurrence, e.ctx.newActivation())
	e.clearJoinArrivals()
	e.resetEntering()
	e.enteringMachine = true

	// A machine without orthogonal regions of its own starts in the state its
	// body's entry transitions choose, then in that state's own start, and so on.
	if len(e.topRegions()) == 0 {
		if err := e.enterMachine(); err != nil {
			return fmt.Errorf("enter state machine: %w", err)
		}
		e.state = StateRunning
		if act := e.parkedEntryOf(e.machine()); act != nil {
			e.holdParkedEntry(0, act, nil, nil)
			return nil
		}
		return e.enterMachineStart()
	}

	if e.machine() != 0 {
		if err := e.enterMachine(); err != nil {
			return fmt.Errorf("enter state machine: %w", err)
		}
	}

	e.state = StateRunning
	e.activeConfig.reset()
	if act := e.parkedEntryOf(e.machine()); act != nil {
		e.holdParkedEntry(0, act, nil, nil)
		return nil
	}
	return e.enterMachineRegions()
}

// enterMachine runs the machine's own entry behaviors and starts its do behavior.
func (e *StateExecutor) enterMachine() error {
	run, rest, err := e.executeEntryBehaviors(e.machine(), e.behaviorsOf(e.machine()).Entry)
	if err != nil {
		return fmt.Errorf("entry action: %w", err)
	}
	if run != nil {
		e.parkEntry(e.machine(), run, rest)
		return nil
	}
	e.startDoAction(e.machine())
	return nil
}

// enterMachineStart enters the machine body's serial start cascade.
func (e *StateExecutor) enterMachineStart() error {
	active := len(e.ctx.activeTransitionChoices)
	defer e.ctx.releaseTransitionChoices(active)
	start, err := e.startIn(bodyRef{})
	if err != nil {
		return err
	}
	// A machine declaring no substate stays active in itself: no state to enter.
	if e.state == StateTerminated || start == 0 {
		return nil
	}
	e.setCurrentState(start)
	e.stateStack = e.rootToLeaf(start)
	for _, state := range e.rootToLeaf(start) {
		if err := e.enterStateInto(state, nil, state == start); err != nil {
			return fmt.Errorf("enter state %s: %w", e.nameOfState(state), err)
		}
		if e.state == StateTerminated {
			return nil
		}
	}
	leaf, err := e.enterStartOf(start)
	if err != nil {
		return err
	}
	if e.state == StateTerminated {
		return nil
	}
	return e.settleEntered(leaf)
}

// enterMachineRegions enters the machine's orthogonal top-level regions.
func (e *StateExecutor) enterMachineRegions() error {
	if err := e.enterRegionsInto(0, e.topRegions(), nil); err != nil {
		return err
	}
	if e.state == StateTerminated {
		return nil
	}
	if err := e.scheduleTransitionEvents(); err != nil {
		return fmt.Errorf("schedule events: %w", err)
	}
	for _, region := range e.topRegions() {
		if err := e.completeIfDone(e.regionActiveState(region)); err != nil {
			return fmt.Errorf("complete state machine: %w", err)
		}
		if e.state.Ended() {
			break
		}
	}
	return nil
}

// startIn chooses where the owner's body starts and performs its entry route.
func (e *StateExecutor) startIn(owner bodyRef) (program.StateID, error) {
	transitions := e.startOf(owner)
	for i, entry := range transitions {
		holds, err := e.entryGuardHolds(owner, entry)
		if err != nil {
			return 0, err
		}
		if holds {
			var entryRoute route
			if entry.ViaID != 0 {
				entryRoute, err = e.resolveEntryRoute(entry.ViaID)
				if err != nil {
					return 0, err
				}
			}
			if err := e.runEntryEffect(owner, entry); err != nil {
				return 0, err
			}
			target := entry.TargetID
			if entry.ViaID != 0 {
				target, err = e.continueEntryRoute(e.entryFromName(owner, entry), entry.ViaID, entryRoute)
				if err != nil {
					return 0, err
				}
			}
			if e.state == StateTerminated {
				return 0, nil
			}
			e.fired = append(e.fired, e.firedEntry(owner, i+1, entry))
			return target, nil
		}
	}
	if len(transitions) > 0 {
		return 0, fmt.Errorf("%w: %s declares %d transitions out of its entry action and the guard of none holds",
			errNoEntryTransitionHolds, e.describeBody(owner), len(transitions))
	}
	return 0, nil
}

func (e *StateExecutor) entryFromName(owner bodyRef, entry *lower.EntryTransition) string {
	if entry.SourceText != "" {
		return entry.SourceText
	}
	if owner.region != 0 {
		return e.regionName(owner.region)
	}
	return e.nameOfState(owner.state)
}

func entryTarget(entry *lower.EntryTransition) program.VertexRef {
	if entry.ViaID != 0 {
		return program.PseudoVertex(entry.ViaID)
	}
	return program.StateVertex(entry.TargetID)
}

func (e *StateExecutor) runEntryEffect(owner bodyRef, entry *lower.EntryTransition) error {
	if len(entry.Effect) == 0 {
		return nil
	}
	if _, err := e.unit(choiceEntryOrder, e.entryTransitionEffectHead(owner, entry)); err != nil {
		return err
	}
	if err := e.executeBehaviors(entry.Effect); err != nil {
		return fmt.Errorf("entry transition effect: %w", err)
	}
	return nil
}

func (e *StateExecutor) resolveEntryRoute(via program.PseudoID) (route, error) {
	route, err := e.followOut(via, route{})
	if err != nil {
		return route, fmt.Errorf("entry transition through %s %s: %w", e.pseudoKind(via), e.pseudoName(via), err)
	}
	return route, nil
}

func (e *StateExecutor) continueEntryRoute(fromName string, via program.PseudoID, route route) (program.StateID, error) {
	var err error
	for {
		if route.draw != nil {
			route, err = e.settleDraws(route)
			e.ctx.withTransitionChoices(choiceSerialsOf(route.notes))
			e.noteAll(route.notes)
			route.notes = nil
			if err != nil {
				return 0, fmt.Errorf("entry transition through %s %s: %w", e.pseudoKind(via), e.pseudoName(via), err)
			}
		}
		if err := e.runEntryRouteEffects(route.effects(e)); err != nil {
			return 0, err
		}
		e.noteFired(route.segments...)
		e.ctx.withTransitionChoices(choiceSerialsOf(route.notes))
		e.noteAll(route.notes)
		route.notes = nil
		if stop := e.terminateDecl(route.terminate); stop != nil {
			if err := e.terminateMachine(fromName, nil, stop); err != nil {
				return 0, err
			}
			return 0, nil
		}
		if route.choice == 0 {
			if route.target == 0 {
				return 0, fmt.Errorf("entry transition through %s %s has no state target", e.pseudoKind(via), e.pseudoName(via))
			}
			return route.target, nil
		}
		route, err = e.resolveChoice(route)
		if err != nil {
			if errors.Is(err, errChoiceWithoutBranch) {
				err = fmt.Errorf("%w: %w", errNoWayThrough, err)
			}
			return 0, fmt.Errorf("entry transition through choice %s: %w", e.pseudoName(via), err)
		}
	}
}

func (e *StateExecutor) runEntryRouteEffects(effects []routeEffect) error {
	var ended []program.BehaviorID
	for i, effect := range effects {
		if e.endedBefore(ended, effect.behavior) {
			continue
		}
		if i == 0 || effects[i-1].segment != effect.segment {
			if _, err := e.unit(choiceEntryOrder, unitHead{label: e.effectLabel(effect.segment), span: effect.segment.At().Span}); err != nil {
				return err
			}
		}
		terminated, err := e.executeBehavior(effect.behavior)
		if err != nil {
			return fmt.Errorf("entry route transition effect: %w", err)
		}
		if terminated {
			ended = append(ended, effect.behavior.StepOf)
		}
	}
	return nil
}

// entryGuardHolds evaluates an entry transition's guard in the body it is written in,
// reading the owning state's attributes; as in guardHolds, a guard with no result does not hold.
func (e *StateExecutor) entryGuardHolds(owner bodyRef, entry *lower.EntryTransition) (bool, error) {
	if !entry.Guarded() {
		return true, nil
	}
	return e.ctx.guardUnderStatementOrders(e.guardOf(entry.GuardID), e.ctx.enclosingExecutorStep(), entry.Scope, func() (bool, error) {
		val, err := e.evalStepOf(e.bodyState(owner), entry.GuardID, entry.Scope)
		if readsNoValue(err) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("eval guard of the entry transition into %s: %w", e.nameOfVertex(entryTarget(entry)), err)
		}
		if val.Kind != ValConst || val.Const.Kind != semantics.ValBool {
			return false, fmt.Errorf("guard of the entry transition into %s must be boolean, got %v", e.nameOfVertex(entryTarget(entry)), val.Kind)
		}
		return val.Const.Bool, nil
	})
}

// bodyState is the state whose attributes a body's entry transitions read: the
// state itself, a region's owner, or 0 for the machine's own body.
func (e *StateExecutor) bodyState(owner bodyRef) program.StateID {
	if owner.region != 0 {
		return e.regionOwner(owner.region)
	}
	return owner.state
}

// describeBody names the body an entry transition is written in for a diagnostic.
func (e *StateExecutor) describeBody(owner bodyRef) string {
	switch {
	case owner.region != 0:
		if state := e.regionOwner(owner.region); state != 0 {
			return fmt.Sprintf("region %s of state %s", e.regionName(owner.region), e.nameOfState(state))
		}
		return fmt.Sprintf("region %s", e.regionName(owner.region))
	case owner.state != 0:
		return fmt.Sprintf("state %s", e.nameOfState(owner.state))
	}
	return fmt.Sprintf("state machine %s", e.stateMachine.Name)
}

// enterStartOf enters the state a just-entered state's body starts in, and that
// state's own start below it, returning the innermost state entered. A state
// whose substates are orthogonal regions has entered them already.
func (e *StateExecutor) enterStartOf(state program.StateID) (program.StateID, error) {
	leaf := state
	for {
		if e.composite(leaf) {
			return leaf, nil
		}
		if e.heldOwner(leaf) != nil {
			return leaf, nil
		}
		if len(e.startOf(stateBody(leaf))) > 0 {
			held, err := e.holdEntry(leaf, nil, nil)
			if err != nil {
				return 0, err
			}
			if held {
				return leaf, nil
			}
			if err := e.unitAhead(choiceEntryOrder, e.startHead(stateBody(leaf), leaf)); err != nil {
				return 0, err
			}
		}
		active := len(e.ctx.activeTransitionChoices)
		start, err := e.startIn(stateBody(leaf))
		if err != nil {
			e.ctx.releaseTransitionChoices(active)
			return 0, err
		}
		if e.state == StateTerminated {
			e.ctx.releaseTransitionChoices(active)
			return 0, nil
		}
		if start == 0 {
			e.ctx.releaseTransitionChoices(active)
			return leaf, nil
		}
		for _, descendant := range e.descendantChain(leaf, start) {
			if err := e.enterStateInto(descendant, nil, descendant == start); err != nil {
				e.ctx.releaseTransitionChoices(active)
				return 0, fmt.Errorf("enter state %s: %w", e.nameOfState(descendant), err)
			}
			if e.state == StateTerminated {
				e.ctx.releaseTransitionChoices(active)
				return 0, nil
			}
		}
		e.ctx.releaseTransitionChoices(active)
		leaf = start
	}
}

// exitMachine stops the machine's own do behavior and runs its exit behaviors
// once, when the machine completes.
func (e *StateExecutor) exitMachine() error {
	if e.machine() == 0 || e.machineExited {
		return nil
	}
	e.machineExited = true
	e.clearJoinArrivalsOwnedBy(0)
	e.clearEntryState()
	e.stopDoAction(e.machine())
	if err := e.executeBehaviors(e.behaviorsOf(e.machine()).Exit); err != nil {
		return fmt.Errorf("exit action: %w", err)
	}
	return nil
}

func (e *StateExecutor) clearEntryState() {
	e.held = e.held[:0]
	clear(e.entering)
	e.enteringMachine = false
	clear(e.activeAtEntry)
}

// descendantChain returns the states from ancestor's child down to leaf,
// outermost first, excluding ancestor itself. A zero ancestor returns the whole
// chain from leaf's outermost ancestor down; leaf alone is returned when
// ancestor is neither 0 nor one of its ancestors.
func (e *StateExecutor) descendantChain(ancestor, leaf program.StateID) []program.StateID {
	if leaf == 0 {
		return nil
	}
	chain := e.getParentChain(leaf) // leaf .. root
	if ancestor == 0 {
		return e.rootToLeaf(leaf)
	}
	for i, state := range chain {
		if state == ancestor {
			descendants := make([]program.StateID, 0, i)
			for j := i - 1; j >= 0; j-- {
				descendants = append(descendants, chain[j])
			}
			return descendants
		}
	}
	return []program.StateID{leaf}
}

// enterStateInto enters state, starting each of its orthogonal regions at branches[region] or at
// its initial state; last says the entry path ends at state, whose completion its entry unit queues.
func (e *StateExecutor) enterStateInto(state program.StateID, branches map[program.RegionID]program.StateID, last bool) error {
	if state == 0 {
		return nil
	}
	leaf := last && e.completesAtEntry(state)
	if e.entryIsUnit(state) && !e.enteredAhead[state] {
		if _, err := e.unit(choiceEntryOrder, e.entryHead(state, leaf)); err != nil {
			return err
		}
	}
	if err := e.activateState(state); err != nil {
		return err
	}

	// The do behavior runs while the state is active, from its entry on: alongside the
	// entries of its substates and the do behaviors of the states active with it.
	e.startDoAction(state)

	// An entry parked for a message holds the state's body back until it has run.
	if act := e.parkedEntryOf(state); act != nil {
		regions := e.regionsOf(state)
		e.holdParkedEntry(state, act, regions, branches)
		return nil
	}

	if regions := e.regionsOf(state); len(regions) > 0 {
		if held, err := e.holdEntry(state, regions, branches); err != nil {
			return err
		} else if held {
			return nil
		}
		if err := e.enterRegionsInto(state, regions, branches); err != nil {
			return err
		}
		if e.state == StateTerminated {
			return nil
		}
		if e.allRegionsDefaultComplete(state) {
			if err := e.scheduleCompletionTransitions(state); err != nil {
				return fmt.Errorf("schedule completion of state %s: %w", e.nameOfState(state), err)
			}
		}
	}

	// The completion goes into the pool behind those queued by the entries performed
	// before this one (PSSM §8.5.9); time triggers are scheduled once the move settles.
	if leaf {
		if err := e.scheduleCompletionTransitions(state); err != nil {
			return fmt.Errorf("schedule completion of state %s: %w", e.nameOfState(state), err)
		}
	}
	return nil
}

// activateState makes state active and runs its entry behaviors, leaving its
// orthogonal regions, if any, to be entered and its do behavior to be started.
func (e *StateExecutor) activateState(state program.StateID) error {
	if !e.activatedAhead(state) {
		if err := e.performEntry(state); err != nil {
			return err
		}
	}

	// A composite of orthogonal regions is represented by their active states;
	// entries of other composites' regions are left alone. A simple state is the
	// single active state only outside any region.
	if e.composite(state) {
		e.activeConfig.simpleState = 0
	} else if len(e.activeConfig.regionStates) == 0 {
		e.setSimpleState(state)
	}
	return nil
}

// resetEntering starts an entry unit and snapshots the configuration active before it.
func (e *StateExecutor) resetEntering() {
	e.entering = make(map[program.StateID]bool)
	e.enteringMachine = false
	e.began, e.path = nil, pathDraw{}
	e.activeAtEntry = make(map[program.StateID]bool)
	for _, active := range e.activeStates() {
		for _, state := range e.getParentChain(active) {
			e.activeAtEntry[state] = true
		}
	}
}

// performEntry records the entry of state and performs its entry behaviors.
func (e *StateExecutor) performEntry(state program.StateID) error {
	e.ctx.restartBodyCells(e.stateAttrCells[state])
	if !e.activeAtEntry[state] {
		e.entering[state] = true
	}
	// Change watches are created fresh per activation, so a condition that stayed
	// true rises again; the firing transition keeps its latch so the entry it
	// caused does not re-enable it.
	for _, trans := range e.transitionsFrom(program.StateVertex(state)) {
		if e.transID(trans) != e.firingChange {
			delete(e.changeFired, e.transID(trans))
			if e.changeRearmed != nil {
				e.changeRearmed[e.transID(trans)] = true
			}
		}
		delete(e.changeObserved, e.transID(trans))
		delete(e.changePending, e.transID(trans))
		delete(e.changeReads, e.transID(trans))
	}

	if e.breakpointNodes[program.StateVertex(state)] && e.breakpointHit == 0 {
		e.breakpointHit = state
	}

	if !e.hidden(state) {
		// Track state visit
		e.stateVisits = append(e.stateVisits, e.nameOfState(state))
		e.ctx.noteStateEntered(e.self, e.stateMachine, e.statePathNames(state))

		// Record trace
		if trace := e.trace(); trace != nil {
			trace.recordStateEntryWithSource(
				e.traceOrigin(), e.nameOfState(state), e.StatePathOf(state), e.regionPathName(state),
				len(e.behaviorsOf(state).Entry) > 0, e.stateSourceOrigin(state),
			)
		}
	}

	// Execute entry actions, at the instant up to where one waits for a message.
	run, rest, err := e.executeEntryBehaviors(state, e.behaviorsOf(state).Entry)
	if err != nil {
		return fmt.Errorf("entry action: %w", err)
	}
	if run != nil {
		e.parkEntry(state, run, rest)
	}
	return nil
}

// performingBehaviors runs behaviors of state with the state counted as performing
// them, so a read of its activity from within answers true.
func (e *StateExecutor) performingBehaviors(state program.StateID, behaviors []lower.StateBehavior) error {
	if len(behaviors) == 0 {
		return nil
	}
	if e.performing == nil {
		e.performing = make(map[program.StateID]int)
	}
	e.performing[state]++
	defer func() {
		if e.performing[state]--; e.performing[state] == 0 {
			delete(e.performing, state)
		}
	}()
	return e.executeBehaviors(behaviors)
}

// activity reports whether state is active as StateActivity::isActive reads it:
// in the active configuration (itself or an ancestor of an active state) or
// performing its own entry or exit behavior; an ended machine has none.
func (e *StateExecutor) activity(state program.StateID) bool {
	if e == nil || state == 0 || e.state.Ended() {
		return false
	}
	return e.performing[state] > 0 || e.inActiveConfiguration(state)
}

// exitState executes exit behaviors when leaving a state.
func (e *StateExecutor) exitState(state program.StateID) error {
	if state == 0 {
		return nil
	}
	e.clearJoinArrivalsOwnedBy(state)
	e.held = slices.DeleteFunc(e.held, func(item heldEntry) bool {
		if item.owner == state {
			delete(e.entering, item.owner)
			return true
		}
		for current := item.owner; current != 0; current = e.parentOf(current) {
			if current == state {
				delete(e.entering, item.owner)
				return true
			}
		}
		return false
	})

	// A state's timers are destroyed when it is left: the event one already queued
	// is withdrawn, so re-entering the state times a fresh interval.
	timed := make(map[*lower.Transition]bool)
	for _, trans := range e.transitionsFrom(program.StateVertex(state)) {
		delete(e.timerScheduled, e.transID(trans))
		delete(e.changeObserved, e.transID(trans))
		delete(e.changePending, e.transID(trans))
		delete(e.changeReads, e.transID(trans))
		if trans.Awaits.Kind.Timed() {
			timed[trans] = true
		}
	}
	if len(timed) > 0 {
		e.eventQueue.withdraw(func(event Event) bool {
			trans, ok := event.Payload.(*lower.Transition)
			return ok && timed[trans]
		})
	}

	// Check if this state is a composite state with regions
	regions := e.regionsOf(state)
	isComposite := len(regions) > 0

	// The active configuration of every composite state lives in one map, so only
	// this state's own regions may be recorded or torn down here: touching the
	// whole map would stop the regions of an enclosing composite state too.
	active := make(map[program.RegionID]program.StateID, len(regions))
	for _, region := range regions {
		if regionState, isActive := e.regionActive(region); isActive {
			active[region] = regionState
		}
	}

	// Remember the configuration being left, so a history pseudostate owned by
	// this state or by its parent can restore it.
	for region, regionState := range active {
		if regionState != state {
			e.recordRegionHistory(region, regionState)
		}
	}
	if parent := e.parentOf(state); parent != 0 {
		e.recordChildHistory(parent, state)
	} else if e.machine() != 0 && e.regionOf(state) == 0 && !e.hidden(state) {
		e.recordChildHistory(e.machine(), state)
	}

	// Exit the active state of each of this state's regions, drawn one unit at a time.
	if isComposite {
		if err := e.exitRegionsBelow(state, regions, active); err != nil {
			return err
		}
	}

	if e.leftAhead[state] {
		e.activeConfig.simpleState = 0
		return nil
	}
	if e.exitingAhead {
		e.leftAhead[state] = true
	}
	if e.exitIsUnit(state) {
		if _, err := e.unit(choiceExitOrder, unitHead{label: e.exitLabel(state), at: state, span: e.graph.StateSpan(state), silent: e.silentExit(state)}); err != nil {
			return err
		}
	}

	// Leaving the state abandons whatever is left of its do behavior, before the
	// exit behavior runs.
	e.stopDoAction(state)

	// Record trace
	if !e.hidden(state) && e.trace() != nil {
		e.trace().recordStateExitWithSource(
			e.traceOrigin(), e.nameOfState(state), e.StatePathOf(state), e.regionPathName(state),
			len(e.behaviorsOf(state).Exit) > 0, e.stateSourceOrigin(state),
		)
	}

	// Execute exit actions
	if err := e.performingBehaviors(state, e.behaviorsOf(state).Exit); err != nil {
		return fmt.Errorf("exit action: %w", err)
	}
	if err := e.ctx.freezeBodyCells(e.stateAttrCells[state]); err != nil {
		return fmt.Errorf("freeze state %s attributes: %w", e.nameOfState(state), err)
	}
	e.ctx.exitBodyCells(e.stateAttrCells[state])

	// Clear simple state
	e.activeConfig.simpleState = 0

	return nil
}

// exitRegionsBelow exits each region's active state and the states up to owner as queues of
// an exit front, drawn one unit at a time, each region's innermost first.
func (e *StateExecutor) exitRegionsBelow(owner program.StateID, regions []program.RegionID, active map[program.RegionID]program.StateID) error {
	var units []unit
	for _, region := range regions {
		regionState, isActive := active[region]
		if !isActive {
			continue
		}
		// Clear the entry first: the recursive exit walks the same map, and the
		// region still pointing at regionState would exit it a second time.
		e.deactivateRegion(region)
		var leaving []program.StateID
		for current := regionState; current != 0 && current != owner; current = e.parentOf(current) {
			leaving = append(leaving, current)
		}
		units = append(units, unit{
			run: func() error {
				for _, current := range leaving {
					if err := e.exitState(current); err != nil {
						return fmt.Errorf("exit region state: %w", err)
					}
				}
				return nil
			},
			footprint: e.exitFootprint(leaving),
		})
	}
	return e.performUnits(choiceExitOrder, exitingWherePrefix+e.nameOfState(owner), units, true)
}

// invokeNested performs an action from a state's entry/exit/effect behavior,
// passing state data in through the callee's input parameters and merging its
// output parameters back into state data.
func (e *StateExecutor) invokeNested(inv actionInvocation) error {
	if err := e.ctx.deriveBodyCells(e.stateCells); err != nil {
		return err
	}
	_, outputs, err := invokeAction(e.ctx, e.stateMachine.Scope, inv, e.stateData, e.self, e.stateMachine)
	if err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(outputs)) {
		e.recordCallOutput(name, outputs[name])
		if err := e.writeStateValue(name, outputs[name]); err != nil {
			return err
		}
	}
	return nil
}

// writeStateValue writes a value a performed action returned to the machine's
// attribute of that name, or to its state data where it declares none.
func (e *StateExecutor) writeStateValue(name string, value Value) error {
	e.moved = true
	if e.declaresAttribute(name) {
		return e.assignAttribute(name, value)
	}
	e.ctx.writeBodyValue(e.stateCells, e.stateData, name, value)
	e.ctx.noteStateDataWrite()
	return nil
}

// --- Public accessor methods for REPL debugging ---

// OutgoingTransitions lists the transitions dispatch could select now: those
// out of each active leaf and then of each state enclosing it, innermost first
// as dispatch tries them, each in declaration order and a shared enclosing
// state's once.
func (e *StateExecutor) OutgoingTransitions() []*lower.Transition {
	var out []*lower.Transition
	listed := make(map[program.StateID]bool)
	for _, leaf := range e.activeLeaves() {
		for _, source := range e.getParentChain(leaf) {
			if listed[source] {
				continue
			}
			listed[source] = true
			out = append(out, e.transitionsFrom(program.StateVertex(source))...)
		}
	}
	return out
}

// getStateVisits returns the ordered list of visited state names.
func (e *StateExecutor) getStateVisits() []string {
	return e.stateVisits
}

// finalStateName is the active configuration as a conformance case writes it:
// the orthogonal regions' active states joined by "+" in region name order,
// regions of one name in declaration order.
func (e *StateExecutor) finalStateName() string {
	if regions := e.orderedActiveRegions(); len(regions) > 0 {
		sort.SliceStable(regions, func(i, j int) bool { return e.regionName(regions[i]) < e.regionName(regions[j]) })
		names := make([]string, len(regions))
		for i, region := range regions {
			names[i] = e.nameOfState(e.regionActiveState(region))
		}
		return strings.Join(names, "+")
	}
	return e.nameOfState(e.activeConfig.simpleState)
}

// getCurrentState returns the active simple state (0 if multi-region).
func (e *StateExecutor) getCurrentState() program.StateID {
	return e.simpleState()
}

// setCurrentState sets the active simple state (for non-region states).
func (e *StateExecutor) setCurrentState(state program.StateID) {
	e.activeConfig.reset()
	e.setSimpleState(state)
}

// StateData returns a copy of state machine local data, together with the
// attributes each state owns under that state's path (`nested.hits`), which two
// usages of one state definition hold separately.
func (e *StateExecutor) StateData() map[string]Value {
	data, _ := e.StateDataWithError()
	return data
}

// StateDataWithError returns state data after deriving current tracking cells.
// A value whose inactive-state reference cannot be read is omitted and reported.
func (e *StateExecutor) StateDataWithError() (map[string]Value, error) {
	var deriveErr error
	if err := e.ctx.deriveBodyCells(e.stateCells); err != nil {
		deriveErr = err
	}
	data := copyStateValues(e.stateData, e.stateCells, "")
	// States are read in the order lowering numbered them, so every call reports the same
	// first error and, of two states written with one path, keeps the first's value of a name.
	claimed := make(map[string]bool, len(e.stateAttrs))
	for _, state := range slices.Sorted(maps.Keys(e.stateAttrs)) {
		cells := e.stateAttrCells[state]
		if err := e.ctx.deriveBodyCells(cells); err != nil && deriveErr == nil {
			deriveErr = err
		}
		prefix := e.statePath(state) + "."
		if !claimed[prefix] {
			claimed[prefix] = true
			data = copyStateValuesInto(data, e.stateAttrs[state], cells, prefix)
			continue
		}
		for key, value := range copyStateValues(e.stateAttrs[state], cells, prefix) {
			if _, held := data[key]; !held {
				data[key] = value
			}
		}
	}
	return data, deriveErr
}

// copyStateValues copies a state's materialized values under its qualified path.
func copyStateValues(values map[string]Value, cells *bodyCells, prefix string) map[string]Value {
	return copyStateValuesInto(make(map[string]Value, len(values)), values, cells, prefix)
}

// copyStateValuesInto adds a state's materialized values to an output map.
func copyStateValuesInto(target, values map[string]Value, cells *bodyCells, prefix string) map[string]Value {
	for name, value := range values {
		target[prefix+name] = value
	}
	if cells != nil {
		for name, cell := range cells.cells {
			if cell.binding != nil && !cell.fv.Written && !cell.binding.frozen && !cell.fv.Materialized {
				delete(target, prefix+name)
			}
		}
	}
	return target
}

// errReleased is the refusal a released machine answers a step with.
func (e *StateExecutor) errReleased() error {
	return fmt.Errorf("%w: its run ended when it was let go of", ErrExecutorReleased)
}

// statePath is a state's name qualified by the states enclosing it.
func (e *StateExecutor) statePath(state program.StateID) string {
	return strings.Join(e.statePathNames(state), ".")
}

// statePathNames is the statePath of state as its names, outermost first.
func (e *StateExecutor) statePathNames(state program.StateID) []string {
	chain := e.getParentChain(state)
	parts := make([]string, 0, len(chain))
	for i := len(chain) - 1; i >= 0; i-- {
		parts = append(parts, e.nameOfState(chain[i]))
	}
	return parts
}

// vertexPathNames is a state's statePathNames and, for a pseudostate, its name under
// those of the state that owns it; any other vertex keeps its bare name.
func (e *StateExecutor) vertexPathNames(node program.VertexRef) []string {
	switch ref := node; ref.Kind {
	case program.VertexState:
		n := ref.State()
		return e.statePathNames(n)
	case program.VertexPseudostate:
		n := ref.Pseudo()
		if owner := e.pseudostateOwner(n); owner != 0 {
			return append(e.statePathNames(owner), e.pseudoName(n))
		}
		return []string{e.pseudoName(n)}
	}
	return []string{e.nameOfVertex(node)}
}

// sourcePathNames is the coverage path of the vertex a transition left, named fromName
// as the trace spells it: the source's own path when that is the vertex named.
func (e *StateExecutor) sourcePathNames(trans *lower.Transition, fromName string) []string {
	if e.nameOfVertex(trans.SourceRef) == fromName {
		return e.vertexPathNames(trans.SourceRef)
	}
	return []string{fromName}
}

func (e *StateExecutor) stateSourceOrigin(state program.StateID) symbols.Origin {
	doc := e.stateOrigin(state).Doc
	if doc == "" && e.stateMachine != nil {
		doc = e.stateMachine.DocName
	}
	return symbols.OriginAt(doc, e.graph.StateSpan(state))
}

// regionPathName qualifies the innermost region by the written states enclosing it.
func (e *StateExecutor) regionPathName(state program.StateID) string {
	region := e.RegionIDOf(state)
	if region == 0 {
		return ""
	}
	owner := e.regionOwner(region)
	parts := make([]string, 0)
	if owner != 0 {
		for _, enclosing := range e.EnclosingStateIDs(owner) {
			parts = append(parts, e.nameOfState(enclosing))
		}
		if !e.hidden(owner) && e.nameOfState(owner) != "" {
			parts = append(parts, e.nameOfState(owner))
		}
	}
	if e.regionName(region) != "" {
		parts = append(parts, e.regionName(region))
	}
	return strings.Join(parts, ".")
}

// trace returns the recorder this executor's context is attached to, so turning
// reporting on or off reaches an execution already under way.
func (e *StateExecutor) trace() *TraceRecorder {
	return e.ctx.trace
}

// noteChoice keeps a choice point this machine drew, as made by its object.
func (e *StateExecutor) noteChoice(choice ChoicePoint) {
	e.ctx.noteFrom(choice, e.self, e.stateMachine)
}

// noteAll keeps notes this machine made, in order, as made by its object.
func (e *StateExecutor) noteAll(notes []RunNote) {
	for _, n := range notes {
		e.ctx.noteFrom(n, e.self, e.stateMachine)
	}
}

// traceOrigin is where this machine's trace records are made: the clock now, the
// object performing the machine and the machine itself.
func (e *StateExecutor) traceOrigin() TraceOrigin {
	return TraceOrigin{At: e.ctx.clock.now, Object: e.self, Behavior: e.stateMachine}
}

// SetTrace sets the trace recorder for this executor and the context it
// evaluates in.
func (e *StateExecutor) SetTrace(trace *TraceRecorder) {
	e.ctx.SetTrace(trace)
}

// EventQueue returns the event queue (not copied - read-only access).
func (e *StateExecutor) EventQueue() *EventQueue {
	return e.eventQueue
}

// CurrentTime returns the current instant of the clock this machine shares with
// every executor of its context, in seconds.
func (e *StateExecutor) CurrentTime() float64 {
	return e.ctx.clock.now
}

// LastEventAt returns the instant the machine last dispatched an event at, zero
// before it dispatched any.
func (e *StateExecutor) LastEventAt() float64 {
	return e.lastEventAt
}

// NextWait returns the instant the machine's earliest wait — a timer, or a do
// behavior paused on the clock — comes due at, false when none is set for later
// than the clock's instant.
func (e *StateExecutor) NextWait() (float64, bool) {
	waits := e.clockWaits()
	if len(waits) == 0 {
		return 0, false
	}
	return waits[0].Due, true
}

// Release withdraws a machine from the clock for good, ending the do behaviors paused on it; safe to
// call more than once. Released, it refuses a step, event or write with ErrExecutorReleased.
func (e *StateExecutor) Release() {
	e.released = true
	for _, act := range e.doActions {
		if act.run != nil {
			act.run.end(e.ctx)
			act.run = nil
		}
	}
	e.ctx.clock.detach(e)
	e.ctx.unregisterStateExecutor(e)
}

// Resume returns a machine suspended at quiescence to running, so a driver that
// makes work available — advancing time, or delivering an event — can step it
// again. A completed or failed machine is left as it is; one paused on its
// completion vertex completes as the next step.
func (e *StateExecutor) Resume() bool {
	if e.released || e.state != StateSuspended {
		return false
	}
	e.state, e.pausedAt = StateRunning, program.VertexRef{}
	return true
}

// ClearBreakpoints removes every breakpoint; a pause already reached stands.
func (e *StateExecutor) ClearBreakpoints() {
	e.breakpointNodes = make(map[program.VertexRef]bool)
}

// PausedAt is the breakpoint state or pseudostate the last run paused at, nil
// when none did.
func (e *StateExecutor) PausedAt() ast.Node {
	return e.vertexDecl(e.pausedAt)
}

// CompletionDue reports a machine paused on its completion vertex by a
// breakpoint: entering it completed the machine, which the next step finishes.
func (e *StateExecutor) CompletionDue() bool {
	return e.completionDue
}

// Suspend parks a running machine back at quiescence, for a driver that resumed
// it, found nothing to do and must not report it as running.
func (e *StateExecutor) Suspend() bool {
	if e.released || e.state != StateRunning {
		return false
	}
	e.state = StateSuspended
	return true
}

// State returns current execution state.
func (e *StateExecutor) State() ExecutionState {
	return e.state
}

// StateMachineSymbol returns the state machine being executed.
func (e *StateExecutor) StateMachineSymbol() *symbols.Symbol {
	return e.stateMachine
}

// Graph is the lowered state graph the executor runs, which a debugger reads to
// place the active configuration and the transitions it fired in a rendering.
func (e *StateExecutor) Graph() *lower.StateGraph {
	return e.graph
}

// ProcessNextEvent processes the next event from the queue (for REPL stepping).
// It is the same step RunToCompletion repeats: every active state's do behavior
// advances by one action, then the next event is dispatched. Advancing the do
// behaviors is progress in itself, so a step that ran one and found no event to
// dispatch succeeds — the completion transition it enables is queued next.
// With nothing due but a timer running, the shared clock advances to the earliest
// wait (running whatever else is due there) until this machine's next event is due.
func (e *StateExecutor) ProcessNextEvent() (err error) {
	defer e.ctx.beginExecutorRun(&e.driven)()
	defer e.completedWhole(&err)

	if e.released {
		return e.errReleased()
	}
	e.lastDispatch = nil
	var progress dueProgress
	defer e.counting(&progress)()
	e.resetEntering()
	if e.heldReady() {
		_, err := e.entryStep(&progress)
		return err
	}
	if e.completionDue {
		return e.completeMachine()
	}
	for {
		ran, err := e.runDoRound()
		if err != nil {
			return err
		}
		// A condition risen in the do round is taken here, as RunToCompletion does.
		fired, err := e.pollChangeEvents()
		if err != nil {
			return fmt.Errorf("poll change conditions: %w", err)
		}
		if fired {
			return nil
		}
		// A signal sent by a behavior sharing this context is dispatched by the same
		// step RunToCompletion takes, so stepping and running agree.
		delivered, err := e.deliverPendingSignal()
		if err != nil {
			return err
		}
		if !delivered && ran > 0 {
			return nil
		}
		if _, waiting := e.NextWait(); delivered || !waiting {
			return e.processNextEvent()
		}
		// Polled and found nothing: settled until another executor gets somewhere.
		progress.settle(e)
		if err := e.awaitClock(&progress); err != nil {
			return err
		}
	}
}

// completedWhole makes a call of its own run that completed the machine return
// the refusal of the witness moves left over, when the call itself did not fail.
func (e *StateExecutor) completedWhole(err *error) {
	e.endedByOccurrence(err)
	if *err == nil && e.state.Ended() {
		*err = e.ctx.endedWhole(&e.driven)
	}
}

// awaitClock runs what is due, then moves the clock to the earliest wait, until this
// machine's turn comes (work due, or its change condition to poll) or no wait is left.
func (e *StateExecutor) awaitClock(progress *dueProgress) error {
	for {
		picked, err := e.ctx.runDue(e, progress)
		if err != nil {
			return err
		}
		if picked || e.dueWork() || !e.ctx.advanceToNextDue(progress) {
			return nil
		}
	}
}

// hasDueEvent reports whether an event the run may dispatch at the current
// instant is queued: one set for later is not yet due.
func (e *StateExecutor) hasDueEvent() bool {
	return e.eventQueue.Len() > 0 && e.eventQueue.Peek().Timestamp <= e.ctx.clock.now
}

// HasDueEvent reports whether an event due at the current instant is queued,
// which a run holding time where it is dispatches.
func (e *StateExecutor) HasDueEvent() bool {
	return e.hasDueEvent()
}

// HasPendingWork reports whether stepping the machine can still make progress:
// an event is queued, a signal this machine accepts is in flight, or a state's
// do behavior has actions left to run.
func (e *StateExecutor) HasPendingWork() bool {
	if e.released {
		return false // what was queued before the release is never taken
	}
	return e.completionDue || e.heldReady() || e.eventQueue.Len() > 0 || len(e.doActions) > 0 ||
		e.hasPendingSignal() || e.hasPendingChange()
}

// hasPendingChange reports whether a change condition out of the active
// configuration rose on a write since the machine last polled, which its next
// run takes (see observeChangedValue and observeChangeConditions).
func (e *StateExecutor) hasPendingChange() bool {
	if len(e.changePending) == 0 || !e.driven.settled() {
		return false // mid-call, the machine's own run polls when its step ends
	}
	for _, leaf := range e.activeLeaves() {
		for _, source := range e.getParentChain(leaf) {
			for _, trans := range e.transitionsFrom(program.StateVertex(source)) {
				if e.changePending[e.transID(trans)] {
					return true
				}
			}
		}
	}
	return false
}

// RunDoRound advances every active state's do behavior by one action, without
// dispatching any event, and reports how many actions ran.
func (e *StateExecutor) RunDoRound() (ran int, err error) {
	defer e.ctx.beginExecutorRun(&e.driven)()
	defer e.completedWhole(&err)

	if e.released {
		return 0, e.errReleased()
	}
	if e.heldReady() {
		return 0, nil
	}
	return e.runDoRound()
}

// HasPendingDoWork reports whether some active state's do behavior still has an
// action to run. Such work is due now, unlike a queued event's timestamp.
func (e *StateExecutor) HasPendingDoWork() bool {
	for _, act := range e.doActions {
		if act.due(e.ctx) {
			return true
		}
	}
	return false
}
