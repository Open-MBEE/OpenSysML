package runtime

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// actionLabelPrefix opens the text naming an action in diagnostics and choices.
const actionLabelPrefix = "action "

// ActionExecutor executes action bodies using token-flow semantics.
type ActionExecutor struct {
	// outputListeners, one per node of another action performing this one, take each
	// write to an output of the action as it is made; empty when nothing is listening.
	outputListeners []outputListener
	// performances holds the action's own performance, root, and runs its nodes' as
	// its subperformances; self is the object performing the action, whose
	// connections route what it sends.
	performances
	// performedAt is the node of another action's graph whose performance this
	// executor runs, nil for an action run on its own: the body's own places are
	// that performance's, as its pins are.
	performedAt NodeRef
	// action states the body performed; performed is the action as named, a usage
	// stating no body of its own or the action itself, whose metadata binds the performance.
	action, performed *symbols.Symbol
	// declared is the usage whose body action states, when it states another's: its
	// members value the parameters they redefine. Nil for an action performing its own body.
	declared *symbols.Symbol
	// asserted are the constraints the action asserts of its performance, once listed.
	asserted      []Asserted
	assertedKnown bool
	// tool is the ToolExecution annotating performed, whose tool performs the action in
	// place of its body; nil for an action performed by its body.
	tool *toolExecution
	// dynamicsKind is the library state-space dynamics the action specializes, if
	// either; dynamics is the run stepping it, once initialized.
	dynamicsKind lower.StateSpaceKind
	dynamics     *stateSpaceRun
	// occurrence is the action performance materialized for a performed usage. It
	// holds what the action's own features hold, and data mirrors it.
	occurrence *Instance
	graph      *lower.ActionGraph // Execution IR
	stepCounts map[stepMultiplicityKey]stepMultiplicityResult
	// divides caches, by node, whether a body's moves may interleave with another's (lower.BodyDivides).
	divides map[bodyDivision]bool
	// features are the attributes and parameters the performance holds: those the
	// graph declares, then the inherited ones none of them redefines.
	features         []lower.Attribute
	tokens           []Token
	state            ExecutionState
	nextTokenID      int64
	nextRepetitionID repetitionGroupID
	stepCount        int // Current step number for tracing
	breakpoints      map[string]bool
	// breakpointNodes are the nodes a run stops at by identity, each in one nested flow.
	breakpointNodes []NodeBreakpoint
	// firedBreakpoints records the token visits a breakpoint already stopped on.
	firedBreakpoints map[breakpointVisit]bool
	// traversals are the successions taken and still kept, in order, traversalBase
	// those released before them; none is kept unless keepTraversals is set.
	traversals     []Traversal
	traversalBase  int
	keepTraversals bool
	// sweep numbers the pass over a flow's tokens in progress, 0 between passes; sweeps
	// counts those begun. A token a sweep moved is not an arrival until the sweep ends.
	sweep, sweeps uint64
	inputs        map[string]Value // Input parameter bindings, applied over attribute defaults
	// beginsRun marks the performance the caller begins a run on, the one a
	// replayed witness's inputs are fixed on (see fixWitnessInputs).
	beginsRun bool
	pausedAt  breakpointStop // The breakpoint RunToCompletion stopped at, none when it ran to the end
	// released is set once Release has ended the run for good.
	released bool
	// pauses counts the body pauses so far, ordering the paused runs' resumption.
	pauses int64

	// driven is this executor's run over however many calls drive it: begun once,
	// so the step budget is reset once, and keeping its scheduler throughout.
	driven executorRun
	// steps of the action's token-flow budget the current call has spent, by the
	// tokens of its flow and of the flows body statements run alike.
	steps int64
	// stepsSpent are the steps a drive of the clock took before waking this action,
	// counted against the same budget.
	stepsSpent int64
	// inRun is set while RunToCompletion drives the steps, whose budget they share.
	inRun bool
	// held marks a run paused on this action's waits or at its start by the body
	// performing it, which resumes the run; the clock leaves a held action to its holder.
	held bool
	// moved is set once a token acted — a failed step included — or the body wrote a
	// feature, and cleared when the start that attached the execution to its object settles.
	moved bool
	// failure is the binding conflict a move left or what the run's last step failed
	// on: the run has failed and stays so.
	failure error
	// awaiting is the subflow whose parked tokens a run waits on the clock for,
	// nil for the action's own.
	awaiting *actionFrame
}

// chargeActionStep spends one step of the action's token-flow budget
// (MaxActionStepsEnvVar), which the tokens of every flow of the run share.
func (e *ActionExecutor) chargeActionStep() error {
	if e.ctx.interrupted() {
		return ErrInterrupted
	}
	if e.stepsSpent+e.steps >= e.ctx.maxActionSteps {
		return budgetExceeded(ErrActionStepLimitExceeded,
			fmt.Sprintf("execution exceeded max steps (%d steps; raise %s to allow more), possible infinite loop",
				e.ctx.maxActionSteps, MaxActionStepsEnvVar))
	}
	e.steps++
	return nil
}

// beginSweep opens a pass over a flow's tokens and returns the call that closes it,
// restoring the enclosing pass a body statement's flow runs within.
func (e *ActionExecutor) beginSweep() func() {
	outer := e.sweep
	e.sweeps++
	e.sweep = e.sweeps
	return func() { e.sweep = outer }
}

// breakpointVisit identifies one token's stay at one node.
type breakpointVisit struct {
	token int64
	node  NodeRef
}

// NodeBreakpoint is a breakpoint set by identity: on Node, in the flow of the nested
// action nodes Within (outermost first, as Token.Within lists them; none for the action's own).
type NodeBreakpoint struct {
	Within []NodeRef
	Node   NodeRef
}

// at reports whether the breakpoint is set on node in the flow of within.
func (bp NodeBreakpoint) at(within []NodeRef, node NodeRef) bool {
	return bp.Node == node && slices.Equal(bp.Within, within)
}

// cloneBreakpoints copies bps, each path with it, so neither copy can alias the other.
func cloneBreakpoints(bps []NodeBreakpoint) []NodeBreakpoint {
	if bps == nil {
		return nil
	}
	out := make([]NodeBreakpoint, len(bps))
	for i, bp := range bps {
		out[i] = NodeBreakpoint{Within: slices.Clone(bp.Within), Node: bp.Node}
	}
	return out
}

// breakpointStop is a breakpoint a run stopped at: the node, in its nested flow, and
// the name the run reports it by; a zero stop is no breakpoint.
type breakpointStop struct {
	at   NodeBreakpoint
	name string
}

// stopAt is the stop at a breakpoint set on node in the flow of within, if one is;
// false otherwise.
func (e *ActionExecutor) stopAt(within []NodeRef, node NodeRef) (breakpointStop, bool) {
	name := e.breakpointNameOf(within, node)
	if name == "" {
		return breakpointStop{}, false
	}
	return breakpointStop{at: NodeBreakpoint{Within: within, Node: node}, name: name}, true
}

// SetInputs binds input parameter values into the action's feature space.
// Inputs are applied after attribute defaults, so they override defaults with
// the same name. Must be called before initialize().
func (e *ActionExecutor) SetInputs(inputs map[string]Value) {
	e.inputs = maps.Clone(inputs)
}

// newActionExecutor creates an action executor. self is the object performing
// the action, nil for an action no object performs.
func newActionExecutor(ctx *Context, action *symbols.Symbol, self *Instance) (*ActionExecutor, error) {
	return newActionExecutorOf(ctx, action, action, self, nil)
}

// newActionExecutorOf creates an executor performing performed, the action as named, by
// running action's body; occurrence holds the performance's own features, nil without one.
func newActionExecutorOf(
	ctx *Context,
	performed, action *symbols.Symbol,
	self, occurrence *Instance,
) (*ActionExecutor, error) {
	exec, err := newActionExecutorOfGraph(ctx, performed, action, self, occurrence, nil)
	if err != nil {
		return nil, err
	}
	ctx.noteOwnedRun(self, action, ownedRun{action: exec})
	return exec, nil
}

func newActionExecutorOfGraph(
	ctx *Context,
	performed, action *symbols.Symbol,
	self, occurrence *Instance,
	graph *lower.ActionGraph,
) (*ActionExecutor, error) {
	if !action.Kind.IsAction() {
		return nil, fmt.Errorf("symbol %s is not an action", action.Name)
	}
	if err := ctx.checkPerformer(self); err != nil {
		return nil, err
	}

	var tool *toolExecution
	var declared *symbols.Symbol
	if graph == nil {
		var err error
		callee := action
		action, tool, graph, err = ctx.performanceBody(performed, action)
		if err != nil {
			return nil, err
		}
		declared = declaredThrough(callee, action, tool)
	} else {
		held, found, err := ctx.toolPerformance(performed, action)
		if err != nil {
			return nil, err
		}
		if found != nil {
			graph, err = ctx.model.actionInterface(held)
			if err != nil {
				return nil, fmt.Errorf("lower action interface: %w", err)
			}
			action, tool = held, found
		}
	}
	body := actionBody{action: action, declared: declared, tool: tool, graph: graph}
	return newActionExecutorOn(ctx, performed, body, self, occurrence), nil
}

// declaredThrough is callee when body, what performanceBody resolved it to, is another
// action's: callee's members then value the performance, under any inputs bound to it.
func declaredThrough(callee, body *symbols.Symbol, tool *toolExecution) *symbols.Symbol {
	if tool != nil || body == callee {
		return nil
	}
	return callee
}

// actionBody is what a performance runs: action states the body and graph lowers it;
// tool performs it in place of the body, and declared is the usage reached through (see ActionExecutor).
type actionBody struct {
	action, declared *symbols.Symbol
	tool             *toolExecution
	graph            *lower.ActionGraph
}

// newActionExecutorOn is an execution of body's graph, ready to begin at its root
// and attached to ctx's clock.
func newActionExecutorOn(ctx *Context, performed *symbols.Symbol, body actionBody, self, occurrence *Instance) *ActionExecutor {
	exec := &ActionExecutor{
		performances:     performances{ctx: ctx, self: self, behavior: body.action, occurrence: occurrence},
		action:           body.action,
		performed:        performed,
		declared:         body.declared,
		tool:             body.tool,
		dynamicsKind:     ctx.stateSpaceKindOf(body.action),
		occurrence:       occurrence,
		graph:            body.graph,
		stepCounts:       make(map[stepMultiplicityKey]stepMultiplicityResult),
		tokens:           make([]Token, 0),
		state:            StateReady,
		nextTokenID:      1,
		nextRepetitionID: 1,
		breakpoints:      make(map[string]bool),

		firedBreakpoints: make(map[breakpointVisit]bool),
	}
	exec.performances.thisOccurrence = exec.materializeOccurrence
	shape := exec.performanceShape()
	exec.features = shape.attributes
	exec.root = exec.newRootFrame(shape)
	exec.through = ctx.performedPinBindings(performed, body.graph, self)
	exec.owner = exec
	exec.flow = exec
	if occurrence != nil {
		occurrence.performed = true
		ctx.registerActionExecutor(exec)
	}
	exec.driven.exec = exec
	ctx.clock.attach(exec)
	ctx.run.notePerformer(exec)
	return exec
}

// performanceFeatures lists the graph's attributes, then the inherited ones none
// redefines with their declaring scope; library-contributed features stay behind the seam.
// An attribute valued by none of its own takes the default of the one it redefines.
func (e *ActionExecutor) performanceFeatures() []lower.Attribute {
	features := slices.Clone(e.graph.Attributes)
	declared := make(map[string]int, len(features))
	for i, attr := range features {
		declared[attr.Name] = i
	}
	holder := e.action
	if e.declared != nil {
		holder = e.declared
	}
	for _, member := range e.ctx.model.semantics.MembersOf(holder) {
		usage, ok := member.Decl.(*ast.Usage)
		if !ok || !lower.DeclaresNodeFeature(usage) || e.ctx.libraryDeclared(member) {
			continue
		}
		name, _ := ast.EffectiveName(usage)
		if name == "" {
			name = member.Name
		}
		if name == "" {
			continue
		}
		if i, ok := declared[name]; ok {
			e.refineDeclared(&features[i], member, usage)
			continue
		}
		declared[name] = len(features)
		features = append(features, e.inheritedAttribute(member, usage, name, false))
	}
	// An inherited feature a same-named member hides without redefining it is held
	// too, under its own key, for the general's expressions that read it.
	var held map[*symbols.Symbol]bool
	bound := func(sym *symbols.Symbol) bool {
		if held == nil {
			held = make(map[*symbols.Symbol]bool, 2*len(features))
			for _, attr := range features {
				e.holdVisible(held, attr)
			}
		}
		return held[sym]
	}
	e.ctx.shadowedInherited(holder,
		func(name string) bool { _, ok := declared[name]; return ok },
		bound,
		func(member *symbols.Symbol, usage *ast.Usage, key string) {
			if _, ok := declared[key]; ok {
				return
			}
			declared[key] = len(features)
			features = append(features, e.inheritedAttribute(member, usage, key, true))
		})
	// A value taken from a general is no expression of the flow: all are read from the model's table.
	for i := range features {
		scope := features[i].Scope
		if scope == nil {
			scope = e.graph.Scope
		}
		features[i].ValueID = features[i].InternedIn(e.ctx.model.exprs, scope)
	}
	return features
}

// refineDeclared folds member into the feature already held under its name.
func (e *ActionExecutor) refineDeclared(feature *lower.Attribute, member *symbols.Symbol, usage *ast.Usage) {
	switch {
	case e.declared != nil && feature.Node != ast.Node(usage):
		if e.redefinesAttribute(member, *feature) {
			*feature = e.redefinedAttribute(*feature, member, usage)
		}
	case !feature.Valued() && feature.Node == ast.Node(usage):
		*feature = feature.WithValue(e.inheritedValue(member))
	}
	feature.Optional = e.ctx.admitsNoValue(member)
}

// inheritedAttribute is the attribute a performance holds for an inherited member,
// valued by the default of the member or of what it redefines.
func (e *ActionExecutor) inheritedAttribute(member *symbols.Symbol, usage *ast.Usage, name string, shadowed bool) lower.Attribute {
	value, scope, binding := e.inheritedValue(member)
	return lower.Attribute{
		Name: name, Direction: usage.Direction, IsResult: usage.IsResult, Type: lower.TypeText(usage),
		Node: usage, Optional: e.ctx.admitsNoValue(member), Symbol: member, Shadowed: shadowed,
	}.WithValue(value, scope, binding)
}

// inheritedValue is the value member takes from the nearest declaration along its
// redefinitions, the scope it resolves in, and whether that declaration binds it
// live (`= x + 1`) rather than once (`:=`, `default`): a redefining feature valued
// by nothing of its own is bound as the one it redefines is.
func (e *ActionExecutor) inheritedValue(member *symbols.Symbol) (ast.Node, *symbols.Scope, bool) {
	for _, p := range e.ctx.model.semantics.ParameterRedefinitionChain(member) {
		usage, ok := p.Decl.(*ast.Usage)
		if !ok || usage.Value == nil {
			continue
		}
		return usage.Value, p.OwnerScope, !usage.ValueIsInitial && !usage.ValueIsDefault
	}
	value, scope := e.ctx.model.semantics.ParameterDefault(member)
	return value, scope, false
}

// redefinesAttribute reports whether member redefines the feature attr declares, explicitly or
// as a parameter by position (SysML v2.1 §7.17.2); a namesake only hiding it does not.
func (e *ActionExecutor) redefinesAttribute(member *symbols.Symbol, attr lower.Attribute) bool {
	sym := attr.Symbol
	if sym == nil {
		scope := attr.Scope
		if scope == nil {
			scope = e.graph.Scope
		}
		sym = memberSymbol(scope, attr.Node)
	}
	if sym == nil {
		return false
	}
	semantics := e.ctx.model.semantics
	if slices.Contains(semantics.AllRedefinedFeatures(member), sym) {
		return true
	}
	chain := semantics.ParameterRedefinitionChain(member)
	return len(chain) > 1 && slices.Contains(chain[1:], sym)
}

// performerBinds reports whether usage is a ref parameter valued by the bare `this`, which
// the performer binds (bindContextDefault) rather than an evaluation materializing a performance.
func performerBinds(usage *ast.Usage) bool {
	if !usage.IsReference || (usage.Direction != ast.DirIn && usage.Direction != ast.DirInOut) {
		return false
	}
	var qn *ast.QualifiedName
	switch value := usage.Value.(type) {
	case *ast.FeatureReference:
		qn = value.Name
	case *ast.QualifiedName:
		qn = value
	}
	return qn != nil && len(qn.Parts) == 1 && qn.Parts[0].Text == thisName
}

// redefinedAttribute is attr as member, a parameter of the usage performed through, redefines
// it (SysML v2.1 §7.17.2): member's own value, else the nearest it inherits; `this` is the performer's.
func (e *ActionExecutor) redefinedAttribute(attr lower.Attribute, member *symbols.Symbol, usage *ast.Usage) lower.Attribute {
	attr = attr.WithValue(e.inheritedValue(member))
	if performerBinds(usage) {
		attr.Binding = false
	}
	attr.Node, attr.Symbol = usage, member
	if attr.Type == "" {
		attr.Type = lower.TypeText(usage)
	}
	return attr
}

// holdVisible marks the feature attr declares and every feature it redefines as held.
func (e *ActionExecutor) holdVisible(held map[*symbols.Symbol]bool, attr lower.Attribute) {
	sym := attr.Symbol
	if sym == nil {
		scope := attr.Scope
		if scope == nil {
			scope = e.graph.Scope
		}
		sym = memberSymbol(scope, attr.Node)
	}
	if sym == nil {
		return
	}
	held[sym] = true
	for _, redefined := range e.ctx.model.semantics.AllRedefinedFeatures(sym) {
		held[redefined] = true
	}
}

// Step advances execution by one step for all active tokens.
// Safely handles token slice modifications (fork/join) by collecting indices first.
//
// A step moves each token at most once: a token the step created or moved — a
// fork's branch, the one a synchronized node performs with — has its first step
// in the next, so the tokens held at a node are all in before it performs.
//
// A token that reaches an accept with no message it can consume parks there
// rather than failing: the action is suspended until a matching message
// arrives. When a step moves nothing and at least one token is parked, the
// executor enters StateWaiting instead of reporting a deadlock — a caller
// driving Step itself (the REPL, or a state machine running in the same
// context) may still post the awaited message and step again, which resumes
// the parked token. RunToCompletion has no such caller, so it turns a step
// that leaves the executor waiting into ErrAcceptDeadlock.
//
// A step ends early, with the executor suspended, when a body a token runs is
// about to perform a node a breakpoint is set on (see SetBreakpoint): the token
// stays at its node with its work half done and no further token steps. The
// next step steps the other tokens first, then resumes it.
//
// Returns an error if a deadlock unrelated to accepts is detected (no progress
// made and nothing is waiting for a message).
func (e *ActionExecutor) Step() error {
	if e.state == StateRunning || e.state == StateWaiting || e.state == StateSuspended {
		if err := assertedViolation(e); err != nil {
			e.endPausedBodies()
			return err
		}
	}
	if err := e.step(); err != nil {
		return e.failedEnding(err)
	}
	if err := assertedViolation(e); err != nil {
		e.endPausedBodies()
		return e.failedEnding(err)
	}
	return nil
}

// failedEnding keeps err as the run's failure where the step it failed ended the run,
// which no later step would otherwise judge again.
func (e *ActionExecutor) failedEnding(err error) error {
	if e.state.Ended() && e.failure == nil {
		e.failure = err
	}
	return err
}

// Failure is what the run failed on for good, nil while it has not.
func (e *ActionExecutor) Failure() error { return e.failure }

// step is Step less the constraints the action asserts, which a check judges as properties.
func (e *ActionExecutor) step() error {
	defer e.ctx.beginExecutorRun(&e.driven)()
	defer e.ctx.performingNode(e.performedAt.flowNode(), e.performedParams())()

	if e.released {
		return fmt.Errorf("%w: its run ended when it was let go of", ErrExecutorReleased)
	}

	if e.failure != nil {
		return e.failure
	}

	if e.state.Ended() {
		return nil // Already completed
	}

	if e.state == StateReady {
		return fmt.Errorf("executor not initialized (call initialize first)")
	}

	if !e.inRun {
		e.steps = 0
	}

	// Stepping resumes a run a breakpoint suspended.
	if e.state == StateSuspended {
		e.state = StateRunning
		e.pausedAt = breakpointStop{}
	}

	// A waiting executor is asked again whether its parked tokens can proceed:
	// messages may have been posted since the step that parked them.
	if e.state == StateWaiting {
		e.state = StateRunning
	}

	// Snapshot token state before step (for deadlock detection)
	tokenCountBefore := len(e.tokens)
	tokenLocationsBefore := make([]NodeRef, len(e.tokens))
	for i, t := range e.tokens {
		tokenLocationsBefore[i] = t.Location
	}

	// Under a sweep the tokens whose work paused resume last, the longest paused
	// first, once every other token has had its step: one pausing again and again
	// does not hold the rest back. An exploring step picks among every token able
	// to act, paused work that can go on among them.
	var paused []int64
	eligible := oneMoveEligible
	if !e.ctx.scheduling().oneMove() {
		paused = e.pausedTokens()
		eligible = func(t Token) bool { return !t.drivenByBody() && t.body == nil }
	}
	defer e.beginSweep()()

	// Several tokens advanced in one step are a choice point the library leaves open.
	order := e.beginStepOrder()
	endWrites := e.beginStepWrites(e.stepCount + 1)

	schedule := e.scheduleTokens(&order, eligible)
	acted, err := e.stepTokens(schedule, paused, &order)
	if refused := e.ctx.scheduling().refusal(); refused != nil {
		err = refused
	}
	// What the tokens wrote, the order they took and that they acted are facts of
	// the step whether or not it failed.
	endWrites()
	e.noteTokenOrder(e.stepCount+1, order, schedule)
	if acted {
		e.moved = true
	}
	// A one-move step ends at its move with the other tokens untried, so the move is
	// progress even when the work it resumed parks again where it was.
	progressMade := e.tokensProgressed(tokenCountBefore, tokenLocationsBefore) ||
		acted && e.ctx.scheduling().oneMove()
	if err != nil {
		e.endPausedBodies()
		return err
	}

	// A step a breakpoint ends leaves every other token where it was, yet the run
	// went on.
	if e.state == StateSuspended {
		progressMade = true
		e.moved = true
	}

	// If no progress and tokens remain, either the action is suspended waiting
	// for a message, or it is stuck for a reason no message can resolve.
	stuck, retry := false, false
	if !progressMade && len(e.tokens) > 0 {
		stuck = !e.anyTokenWaiting()
		if !stuck {
			e.state = StateWaiting
			retry = e.waitsOnClockAlone()
		}
	}
	// A replayed move kept for the clock's retry is faced then; a step ending any other way refuses it.
	schedule.Ended(retry)
	if refused := e.ctx.scheduling().refusal(); refused != nil {
		e.endPausedBodies()
		return refused
	}
	if stuck {
		return fmt.Errorf("%w: %d token(s) stuck, no progress made", ErrActionDeadlock, len(e.tokens))
	}
	if retry {
		next, _ := e.NextWait()
		return fmt.Errorf("%w: %d token(s) wait on the clock, the earliest until t=%s",
			ErrNothingDue, len(e.visibleWaits()), semantics.FormatReal(next))
	}

	// Increment step count
	e.stepCount++

	// Record trace after step completes
	if e.trace() != nil {
		e.trace().recordActionStep(e.stepCount, e.tokens)
	}

	if e.state.Ended() {
		return e.ctx.endedWhole(&e.driven)
	}
	return nil
}

// tokensProgressed reports whether the tokens got anywhere since the count and locations
// given: one created or consumed, one at another node, or all consumed.
func (e *ActionExecutor) tokensProgressed(countBefore int, locationsBefore []NodeRef) bool {
	if len(e.tokens) != countBefore || len(e.tokens) == 0 {
		return true
	}
	for i := 0; i < len(e.tokens) && i < len(locationsBefore); i++ {
		if e.tokens[i].Location != locationsBefore[i] || e.moving(e.tokens[i]) {
			return true
		}
	}
	return false
}

// waitsOnClockAlone reports whether every remaining token is parked on the clock
// for an instant it has not reached (or paused for work that is), so only advancing it moves the action.
func (e *ActionExecutor) waitsOnClockAlone() bool {
	for _, token := range e.tokens {
		if token.pausedOnClock() {
			if w := token.pausedWaiter(e); w != nil && w.dueWork() {
				return false
			}
			continue
		}
		if token.Wait == nil || !token.Wait.Timed || token.Wait.Due <= e.ctx.clock.now {
			return false
		}
	}
	return len(e.tokens) > 0
}

// allTokensParked reports whether every token is parked at an accept or paused
// for work of its own that waits, so a step at this instant moves none.
func (e *ActionExecutor) allTokensParked() bool {
	for _, token := range e.tokens {
		if token.Wait == nil && (token.body == nil || !token.body.paused.onWait) {
			return false
		}
	}
	return len(e.tokens) > 0
}

// anyTokenWaiting reports whether some token is parked at an accept, or paused
// for work of its own that waits on the clock.
func (e *ActionExecutor) anyTokenWaiting() bool {
	for _, token := range e.tokens {
		if token.Wait != nil || token.pausedOnClock() || token.pausedOnMessage() || token.pausedOnChange() {
			return true
		}
	}
	return false
}

// waitingTokens returns the parked tokens of perf's flow (of the whole action for
// nil), in token-ID order, so that a report of what an action is waiting for does
// not depend on step scheduling.
func (e *ActionExecutor) waitingTokens(perf *actionFrame) []Token {
	waiting := make([]Token, 0, len(e.tokens))
	for _, token := range e.tokens {
		if (token.Wait != nil || token.pausedOnMessage() || token.pausedOnChange()) && token.inFlowOf(perf) {
			waiting = append(waiting, token)
		}
	}
	sort.Slice(waiting, func(i, j int) bool { return waiting[i].ID < waiting[j].ID })
	return waiting
}

// waitTarget identifies a flow whose nested message waits are being inspected.
type waitTarget struct {
	exec *ActionExecutor
	perf *actionFrame
}

// waitsForMessage reports whether a token in perf's flow is ultimately parked on a message.
func (e *ActionExecutor) waitsForMessage(perf *actionFrame, seen map[waitTarget]bool) bool {
	target := waitTarget{exec: e, perf: perf}
	if seen[target] {
		return false
	}
	seen[target] = true
	for _, token := range e.tokens {
		if !token.inFlowOf(perf) {
			continue
		}
		if token.Wait != nil && !token.Wait.Timed && token.Wait.Trigger == "" {
			return true
		}
		if token.body != nil && token.body.paused.onWait && token.body.paused.wait.waitsForMessage(seen) {
			return true
		}
	}
	return false
}

// deadlockError describes a suspension that can never end: the accepts still
// waiting in perf's flow (the action's for nil), and any token of it blocked for
// another reason alongside them.
func (e *ActionExecutor) deadlockError(perf *actionFrame) error {
	where := actionLabelPrefix + SymbolText(e.action)
	if perf != nil {
		where = perf.describe()
	}
	return fmt.Errorf("%w in %s: nothing can post the awaited message (%s)",
		ErrAcceptDeadlock, where, e.describeWaits(perf))
}

// describeWaits lists what the parked tokens of perf's flow (the action's for nil) wait for.
func (e *ActionExecutor) describeWaits(perf *actionFrame) string {
	seen := make(map[waitToken]bool)
	descriptions, blocked := e.describeWaitsIn(perf, seen)
	if blocked > 0 {
		descriptions = append(descriptions, fmt.Sprintf("%d token(s) blocked for another reason", blocked))
	}
	return strings.Join(descriptions, "; ")
}

// waitToken identifies a token whose nested wait description is being visited.
type waitToken struct {
	exec  *ActionExecutor
	token int64
}

// describeWaitsIn returns this flow's wait descriptions and the blocked token count below it.
func (e *ActionExecutor) describeWaitsIn(perf *actionFrame, seen map[waitToken]bool) ([]string, int) {
	waiting := e.waitingTokens(perf)
	descriptions := make([]string, 0, len(waiting))
	blocked := len(e.tokensIn(perf)) - len(waiting)
	for _, token := range waiting {
		key := waitToken{exec: e, token: token.ID}
		if token.Wait != nil {
			if seen[key] {
				continue
			}
			seen[key] = true
			description := token.Wait.String()
			if token.frame != nil {
				if path := token.frame.path(); path != "" {
					description += " (in " + path + ")"
				}
			}
			descriptions = append(descriptions, description)
			continue
		}
		nested, nestedBlocked := e.describePausedWait(token, seen)
		descriptions = append(descriptions, nested...)
		blocked += nestedBlocked
	}
	return descriptions, blocked
}

// describePausedWait adds the nested performance and caller to its wait descriptions.
func (e *ActionExecutor) describePausedWait(token Token, seen map[waitToken]bool) ([]string, int) {
	wait := token.body.paused.wait
	var (
		descriptions []string
		performance  string
		blocked      int
	)
	if wait.held != nil {
		descriptions, blocked = wait.held.describeWaitsIn(nil, seen)
		performance = wait.held.performanceName()
	} else if wait.exec != nil {
		descriptions, blocked = wait.exec.describeWaitsIn(wait.perf, seen)
		performance = wait.exec.performanceName()
		if wait.perf != nil && wait.perf.decl() != nil {
			performance = wait.perf.name()
		}
	}
	if len(descriptions) == 0 {
		return nil, blocked
	}
	caller := token.NodeName()
	for i := range descriptions {
		context := make([]string, 0, 2)
		if performance != "" {
			context = append(context, "in "+performance)
		}
		if caller != "" {
			context = append(context, "performed by "+caller)
		}
		if len(context) > 0 {
			if performance == "" && caller != "" {
				descriptions[i] = appendWaitContext(descriptions[i], []string{"performed by " + caller})
			} else {
				descriptions[i] += " (" + strings.Join(context, ", ") + ")"
			}
		}
	}
	return descriptions, blocked
}

func appendWaitContext(description string, context []string) string {
	if len(context) == 0 {
		return description
	}
	if open := strings.LastIndex(description, " ("); open >= 0 && strings.HasSuffix(description, ")") {
		inside := description[open+2 : len(description)-1]
		parts := []string{inside}
		for _, item := range context {
			if item != inside {
				parts = append(parts, item)
			}
		}
		return description[:open+2] + strings.Join(parts, ", ") + ")"
	}
	return description + " (" + strings.Join(context, ", ") + ")"
}

// RunToCompletion executes until StateCompleted, a breakpoint, or error.
// Includes infinite loop protection.
//
// A run stops as soon as a token sits on a node a breakpoint was set on
// (see SetBreakpoint), or a body a token runs is about to perform one, leaving
// the tokens where they are so the run can be resumed by calling RunToCompletion
// again or stepped with Step; PausedAt names the node it stopped at. With no
// breakpoints set the run is unconditional.
//
// A message-parked action can be resumed by its caller posting a matching message
// after this run returns; an unowned run reports ErrAcceptDeadlock when none can.
// A token parked on the clock is resumed by advancing it to its instant.
func (e *ActionExecutor) RunToCompletion() error {
	return e.run(false)
}

// run is the RunToCompletion loop, holding the clock where it is when
// atCurrentTime is set.
func (e *ActionExecutor) run(atCurrentTime bool) error {
	return e.runSteps(atCurrentTime, false)
}

// runSteps is run, stopping after one step where single is set.
func (e *ActionExecutor) runSteps(atCurrentTime, single bool) error {
	defer e.ctx.beginExecutorRun(&e.driven)()
	defer e.ctx.performingNode(e.performedAt.flowNode(), e.performedParams())()

	if e.released {
		return fmt.Errorf("%w: its run ended when it was let go of", ErrExecutorReleased)
	}

	if e.failure != nil {
		return e.failure
	}

	if !e.held {
		e.steps = 0
	}
	e.held, e.inRun = false, true
	defer func() { e.inRun = false }()

	e.pausedAt = breakpointStop{}
	if e.state == StateSuspended {
		e.state = StateRunning
	}

	// A run may start from StateWaiting: a caller can post the awaited message
	// between calls and resume the suspension here.
	var progress dueProgress
	wait := bodyWait{held: e}
	for e.state == StateRunning || e.state == StateWaiting {
		// Tokens parked on the clock alone: advancing it is what moves them; a run
		// performing this action for a body pauses that body instead.
		if e.state == StateWaiting && e.waitsOnClock(nil) && !e.canProceed(nil) {
			if atCurrentTime {
				return nil
			}
			moved, err := e.moveClockForWaits(wait, &progress)
			if err != nil {
				e.held = paused(err)
				return err
			}
			if moved {
				continue
			}
			break
		} else if !atCurrentTime && e.state == StateWaiting && !e.canProceed(nil) {
			// Tokens parked for a message: a do behavior pauses until one is in
			// flight or its state is left; any other run deadlocks below.
			if err := e.ctx.pauseForMessage(wait); err != nil {
				e.held = paused(err)
				return err
			}
		}

		if done, err := e.stepOnce(atCurrentTime); err != nil {
			return err
		} else if done {
			// A step that parked every token for a message pauses a body around the run.
			if !atCurrentTime && e.state == StateWaiting && !e.canProceed(nil) {
				if err := e.ctx.pauseForMessage(wait); err != nil {
					e.held = paused(err)
					return err
				}
			}
			break
		}
		if err := e.pauseAfterMove(); err != nil {
			e.held = true
			return err
		}
		if single {
			break
		}
		if !atCurrentTime {
			if err := e.ctx.yieldTurn(e, &progress); err != nil {
				return err
			}
		}
	}
	if e.state == StateWaiting && !atCurrentTime {
		err := e.deadlockError(nil)
		e.endPausedBodies()
		return err
	}
	return nil
}

// pauseAfterMove pauses the body performing this action after one token move where
// its run goes one move at a time and another move is open now; nil else.
func (e *ActionExecutor) pauseAfterMove() error {
	if !e.ctx.stepsTokens() && !e.ctx.drawsTokenSteps() || e.state != StateRunning || !e.canAct(nil) {
		return nil
	}
	return e.ctx.tokenStepBody(e.graph)
}

// StepToBreakpoint is Step with the breakpoints a run stops at: a token sitting
// on one the run has not yet stopped at suspends the run before any token moves,
// and one a step lands on suspends it after, so the next step resumes past it.
func (e *ActionExecutor) StepToBreakpoint() error {
	if e.released || e.state == StateReady || e.state.Ended() {
		return e.Step()
	}
	if e.pauseAtBreakpoint() {
		return nil
	}
	if err := e.Step(); err != nil {
		return err
	}
	e.pauseAtBreakpoint()
	return nil
}

// Resume returns a run a breakpoint suspended to running, for a driver that moves
// it by other means than a step: the clock, say. Any other state is left as it is.
func (e *ActionExecutor) Resume() bool {
	if e.state != StateSuspended {
		return false
	}
	e.state, e.pausedAt = StateRunning, breakpointStop{}
	return true
}

// pauseAtBreakpoint suspends the run at a breakpoint a token sits on and has not
// yet stopped at; false when none does.
func (e *ActionExecutor) pauseAtBreakpoint() bool {
	stop, hit := e.breakpointHit()
	if !hit {
		return false
	}
	e.pausedAt = stop
	e.state = StateSuspended
	return true
}

// stepOnce takes one step of a run, stopping at a breakpoint; true when the
// run's loop ends here.
func (e *ActionExecutor) stepOnce(atCurrentTime bool) (bool, error) {
	if e.pauseAtBreakpoint() {
		return true, nil
	}
	if err := e.chargeActionStep(); err != nil {
		e.endPausedBodies()
		return true, err
	}
	if err := e.Step(); err != nil && !errors.Is(err, ErrNothingDue) {
		return true, err
	}
	return e.state == StateWaiting && (atCurrentTime || !e.waitsOnClock(nil)), nil
}

// moveClockForWaits resumes tokens parked on the clock: a body performing the
// action pauses instead, otherwise the clock advances to them; false when it cannot move.
func (e *ActionExecutor) moveClockForWaits(wait bodyWait, progress *dueProgress) (bool, error) {
	if err := e.ctx.pauseForClock(wait); err != nil {
		return false, err
	}
	if err := e.ctx.driveClock(e.describeWaits(nil)); err != nil {
		return false, err
	}
	return e.awaitClock(nil, progress)
}

// awaitClock runs what is due, then moves the clock to the earliest wait, until a
// parked token of perf's flow (the action's for nil) can proceed; false if it cannot move.
// Its turn in the due order is a poll of its own waits; one finding them still waiting settles it.
func (e *ActionExecutor) awaitClock(perf *actionFrame, progress *dueProgress) (bool, error) {
	awaiting := e.awaiting
	e.awaiting = perf
	defer func() { e.awaiting = awaiting }()
	// The step that parked the token got somewhere.
	progress.unsettle()
	for {
		picked, err := e.ctx.runDue(e, progress)
		if err != nil {
			return false, err
		}
		if e.canProceed(perf) {
			return true, nil
		}
		if picked {
			progress.settle(e)
			continue
		}
		if !e.ctx.advanceToNextDue(progress) {
			return false, nil
		}
	}
}

// dueNow reports whether a parked token of perf's flow (the action's for nil) can
// proceed now: its instant has come, its message is in flight, or its performed action has work due.
func (e *ActionExecutor) dueNow(perf *actionFrame) bool {
	return e.hasDueTimeWait(perf) || e.hasPendingSignal(perf) || e.hasDuePausedWork(perf)
}

// canProceed reports whether a parked token of perf's flow (the action's for nil)
// can proceed now: it is due, or the condition its accept waits on holds.
func (e *ActionExecutor) canProceed(perf *actionFrame) bool {
	return e.dueNow(perf) || e.changeWaitHolds(perf)
}

// changeWaitHolds reports a token of perf's flow (the action's for nil) parked at
// an accept whose condition holds now; one the step cannot evaluate counts, so the step reports it.
func (e *ActionExecutor) changeWaitHolds(perf *actionFrame) bool {
	defer e.ctx.beginProbe()()
	return e.changeWaitHoldsIn(perf, make(map[waitTarget]bool))
}

func (e *ActionExecutor) changeWaitHoldsIn(perf *actionFrame, seen map[waitTarget]bool) bool {
	target := waitTarget{exec: e, perf: perf}
	if seen[target] {
		return false
	}
	seen[target] = true
	for i := range e.tokens {
		token := &e.tokens[i]
		if !token.inFlowOf(perf) {
			continue
		}
		if token.Wait != nil && !token.Wait.Timed && token.Wait.Trigger != "" {
			if token.form() == lower.FormUsage {
				accept, ok := e.graphOf(token.frame).AcceptOf(token.Location.ID)
				if ok && accept.Awaits.Kind == lower.TriggerChange {
					if holds, err := e.triggerHolds(token, accept); err != nil || holds {
						return true
					}
				}
			}
		}
		if token.body != nil && token.body.paused.onWait && token.body.paused.wait.changeWaitHolds(seen) {
			return true
		}
	}
	return false
}

// hasDuePausedWork reports whether an executor the paused work of a token of perf's
// flow (the action's for nil) waits on has work due at this instant.
func (e *ActionExecutor) hasDuePausedWork(perf *actionFrame) bool {
	for _, token := range e.tokens {
		if w := token.pausedWaiter(e); w != nil && token.inFlowOf(perf) && w.dueWork() {
			return true
		}
	}
	return false
}

// waitsOnClock reports whether a token of perf's flow (the action's for nil) is
// parked on the clock, or paused for work of its own that is.
func (e *ActionExecutor) waitsOnClock(perf *actionFrame) bool {
	if len(e.timeWaits(perf)) > 0 {
		return true
	}
	for _, token := range e.tokens {
		if token.pausedOnClock() && token.inFlowOf(perf) {
			return true
		}
	}
	return false
}

// RunToQuiescence runs the action until it completes, stops at a breakpoint, or
// parks every remaining token at an accept, holding the clock where it is: for an
// object's action a parked token is quiescence, not a deadlock.
func (e *ActionExecutor) RunToQuiescence() error {
	if err := e.run(true); err != nil && !errors.Is(err, ErrAcceptDeadlock) {
		return err
	}
	return nil
}

// HasPendingSignal reports whether a message in flight would let a parked token
// proceed, without consuming it.
func (e *ActionExecutor) HasPendingSignal() bool {
	return e.hasPendingSignal(nil)
}

// hasPendingSignal reports whether a message in flight would let a parked token
// of perf's flow (of the whole action for nil) proceed, without consuming it.
func (e *ActionExecutor) hasPendingSignal(perf *actionFrame) bool {
	pending := e.ctx.acceptable()
	return e.parkedAcceptTakes(perf, func(_ Token, matches func(Message) bool, failed *error) bool {
		for _, msg := range pending {
			// A port that fails to resolve counts as pending: the step this
			// provokes surfaces the failure.
			if matches(msg) || *failed != nil {
				return true
			}
		}
		return false
	})
}

// TakingAccept is the accept a message in flight would let a parked token go on
// from, and the performance it is parked in.
type TakingAccept struct {
	Param  string // the parameter the accept binds, "" where it binds none
	Node   string // the accept node's own name, "" for an anonymous one
	Within string // the dotted path of the nested performance parked there, "" for the action's own flow
}

// String names the accept as a report reads it: `accept g`, `accept g of inner`.
func (a TakingAccept) String() string {
	name := "accept " + a.Param
	switch {
	case a.Param != "":
	case a.Node != "":
		name = "the accept of action " + a.Node
	default:
		name = "an unnamed accept"
	}
	if a.Within == "" {
		return name
	}
	return name + " of " + a.Within
}

// within places the accept in the performance named, around the one it is already in.
func (a TakingAccept) within(performance string) TakingAccept {
	if a.Within == "" {
		a.Within = performance
	} else {
		a.Within = performance + "." + a.Within
	}
	return a
}

// AcceptsMessage reports whether a token parked at a signal accept, or an action
// performed for a paused token, would take m; a port failing to resolve is the error.
func (e *ActionExecutor) AcceptsMessage(m Message) (accepted bool, err error) {
	e.preview(func() { accepted, err = e.acceptsMessage(m) })
	return accepted, err
}

// acceptsMessage is AcceptsMessage for the executors that reach this one.
func (e *ActionExecutor) acceptsMessage(m Message) (bool, error) {
	taking, err := e.acceptTaking(m)
	return len(taking) > 0, err
}

// AcceptTaking lists the accepts parked for m, in the action's own flow and in the work
// it performs, in the order their tokens are held; the step dispatching m lets one go on.
func (e *ActionExecutor) AcceptTaking(m Message) (taking []TakingAccept, err error) {
	e.preview(func() { taking, err = e.acceptTaking(m) })
	return taking, err
}

// preview runs fn in the action's own run as a probe, undone whole: a port it
// materializes to tell is not left behind.
func (e *ActionExecutor) preview(fn func()) {
	defer e.ctx.previewExecutorRun(&e.driven)()
	defer e.ctx.beginProbe()()
	fn()
}

// acceptTaking is AcceptTaking for the executors that reach this one.
func (e *ActionExecutor) acceptTaking(m Message) ([]TakingAccept, error) {
	var (
		taking []TakingAccept
		err    error
	)
	e.parkedAcceptTakes(nil, func(token Token, matches func(Message) bool, failed *error) bool {
		if matches(m) {
			taking = append(taking, TakingAccept{
				Param:  token.Wait.ParamName,
				Node:   token.NodeName(),
				Within: token.frame.path(),
			})
		}
		err = *failed
		return err != nil
	})
	if err != nil {
		return nil, err
	}
	for _, token := range e.tokens {
		held, ok := token.pausedWaiter(e).(messageAcceptor)
		if !ok {
			continue
		}
		nested, err := held.acceptTaking(m)
		if err != nil {
			return nil, err
		}
		for _, a := range nested {
			taking = append(taking, a.within(held.performanceName()))
		}
	}
	return taking, nil
}

// performanceName names the action the executor performs, which the accepts it
// holds are placed in.
func (e *ActionExecutor) performanceName() string {
	return SymbolText(e.action)
}

// parkedAcceptTakes calls takes with each token of perf's flow (of the whole action
// for nil) parked at a signal accept, and its predicate, until one reports true.
func (e *ActionExecutor) parkedAcceptTakes(perf *actionFrame, takes func(token Token, matches func(Message) bool, failed *error) bool) bool {
	for _, token := range e.tokens {
		if token.Wait == nil || token.Wait.Timed || !token.inFlowOf(perf) {
			continue
		}
		if token.form() != lower.FormUsage {
			continue
		}
		accept, isAccept := e.graphOf(token.frame).AcceptOf(token.Location.ID)
		if !isAccept || accept.Awaits.Kind != lower.TriggerNone {
			continue
		}
		matches, failed := e.acceptMatch(token.frame, accept, token.Location)
		if takes(token, matches, failed) {
			return true
		}
	}
	return false
}

// acceptMatch is the predicate an accept node holds a message to: it reaches
// the node, and conforms to the type the accept names or carries the event it
// subsets, read over the performance's data. The signal is tested first, so only a
// message of the accept's own signal resolves the `via` port; if that fails the
// predicate matches nothing and the failure is left in the returned error slot.
func (e *ActionExecutor) acceptMatch(frame *actionFrame, accept lower.Accept, at NodeRef) (func(Message) bool, *error) {
	var failed error
	ec := e.evalContextFor(frame, accept.Scope)
	return func(m Message) bool {
		if failed != nil {
			return false
		}
		if accept.SignalType.Written() {
			if !e.ctx.messageMatches(m, accept.SignalType, accept.Scope) {
				return false
			}
		} else if !ec.carriesEvent(m, treeOf(frame.graph.Exprs, accept.SubsetsID)) {
			return false
		}
		holder, port, ok, err := ec.acceptHolder(accept.ViaPort, accept.ViaSelf, e.self)
		if err != nil || !ok {
			failed = err
			return false
		}
		reaches, err := e.ctx.messageReaches(m, at.Name(), port, holder)
		if err != nil {
			failed = err
		}
		return err == nil && reaches
	}, &failed
}

// breakpointHit returns the breakpoint a token sits on and has not yet stopped the run
// at, false if none does. Firing once per token and visit means a resumed run continues
// past the node it stopped at, while a token that comes back around a loop stops again;
// tokens held at a synchronized node stop once, when the last has arrived.
func (e *ActionExecutor) breakpointHit() (breakpointStop, bool) {
	if len(e.breakpoints) == 0 && len(e.breakpointNodes) == 0 {
		return breakpointStop{}, false
	}
	for visit := range e.firedBreakpoints {
		if tok, ok := e.tokenByID(visit.token); !ok || tok.Location != visit.node {
			delete(e.firedBreakpoints, visit)
		}
	}
	for i, token := range e.tokens {
		stop, set := e.stopAt(token.Within(), token.Location)
		if !set {
			continue
		}
		if e.firedBreakpoints[breakpointVisit{token: token.ID, node: token.Location}] {
			continue
		}
		// A synchronized node stops once, for the arrivals its next performance collapses.
		performers := []int{i}
		if consumed, held := e.arrivals(token); held {
			if !slices.Contains(consumed, i) {
				continue
			}
			performers = consumed
		}
		if e.firedBreakpoints == nil {
			e.firedBreakpoints = make(map[breakpointVisit]bool)
		}
		for _, idx := range performers {
			e.firedBreakpoints[breakpointVisit{token: e.tokens[idx].ID, node: token.Location}] = true
		}
		return stop, true
	}
	return breakpointStop{}, false
}

// tokenByID returns the given token, if it is still active.
func (e *ActionExecutor) tokenByID(id int64) (Token, bool) {
	for _, token := range e.tokens {
		if token.ID == id {
			return token, true
		}
	}
	return Token{}, false
}

// breakpointNameOf returns the name a breakpoint is set on for node in the flow of
// within, or "" when none is. A node answers to its short name as well as its name;
// one a breakpoint is set on by identity answers to its description.
func (e *ActionExecutor) breakpointNameOf(within []NodeRef, node NodeRef) string {
	decl := e.declarationAt(node)
	for _, bp := range e.breakpointNodes {
		if !bp.at(within, node) {
			continue
		}
		if name := ActionNodeName(decl); name != "" {
			return name
		}
		return describeNode(node.Graph, decl)
	}
	for _, name := range actionNodeNames(decl) {
		if e.breakpoints[name] {
			return name
		}
	}
	return ""
}

// declarationAt is the declaration a token at ref stands at: the graph's node, or the
// action itself for a state-space run, whose token stands at no node of the flow.
func (e *ActionExecutor) declarationAt(ref NodeRef) ast.Node {
	if node := ref.Node(); node != nil {
		return node
	}
	if ref.Graph == e.graph && e.dynamics != nil {
		return e.dynamicsNode()
	}
	return nil
}

// PausedAt returns the breakpoint node the last run stopped at, or "" when the
// run was not stopped by a breakpoint.
func (e *ActionExecutor) PausedAt() string {
	return e.pausedAt.name
}

// PausedBreakpoint identifies the node the last run stopped at, in its nested flow:
// a node a body performs is identified even as its token stays on the enclosing
// action. False when the run was not stopped by a breakpoint. The path is the caller's own.
func (e *ActionExecutor) PausedBreakpoint() (NodeBreakpoint, bool) {
	at := e.pausedAt.at
	return NodeBreakpoint{Within: slices.Clone(at.Within), Node: at.Node}, e.pausedAt.name != ""
}

// ActionNodeName returns the declared name of an action graph node, or "" when
// the node is anonymous or not a named node kind.
func ActionNodeName(node ast.Node) string {
	switch n := node.(type) {
	case *ast.InitialNode:
		return n.Name()
	case *ast.FinalNode:
		return "done"
	case *ast.ForkNode:
		return n.Name
	case *ast.JoinNode:
		return n.Name
	case *ast.MergeNode:
		return n.Name
	case *ast.DecisionNode:
		return n.Name
	case *ast.ActionExecutionNode:
		return n.Name
	case *ast.StateNode:
		return n.Name
	case *ast.Usage:
		if name, _ := ast.EffectiveName(n); name != "" {
			return name
		}
		return n.Ident.ShortName
	case *ast.Definition:
		if n.Ident.Name != "" {
			return n.Ident.Name
		}
		return n.Ident.ShortName
	default:
		return ""
	}
}

// actionNodeNames returns every name a node answers to: its name and, for a
// usage, its declared short name, which is a name of its own.
func actionNodeNames(node ast.Node) []string {
	name := ActionNodeName(node)
	var names []string
	if name != "" {
		names = append(names, name)
	}
	var short string
	switch n := node.(type) {
	case *ast.Usage:
		short = n.Ident.ShortName
	case *ast.Definition:
		short = n.Ident.ShortName
	}
	if short != "" && short != name {
		names = append(names, short)
	}
	return names
}

// NodeNames returns the names of the action's graph nodes, in declaration
// order, then those of the flows nested under it: the flows its nodes own and
// the block flows their bodies state. Anonymous nodes are omitted; a debugger
// uses it to check that a breakpoint names a node that exists.
func (e *ActionExecutor) NodeNames() []string {
	names := make([]string, 0, len(e.graph.NodeIDs()))
	for _, id := range e.graph.NodeIDs() {
		names = append(names, e.graph.NamesOf(id)...)
	}
	return append(names, e.subflowNodeNames(e.graph)...)
}

// readsAtStart reports whether the performance evaluated an initial value at its start shot.
func (e *ActionExecutor) readsAtStart() bool {
	return slices.ContainsFunc(e.features, func(attr lower.Attribute) bool { return attr.Valued() })
}

// initializeAttributes fills the features no supplied input holds: from the occurrence's
// slots, else the declared defaults in order, each evaluated where it was declared.
func (e *ActionExecutor) initializeAttributes() error {
	var ec *EvalContext
	var endStep func()
	evalDefaults := func() *EvalContext {
		if ec == nil {
			ec = e.evalContextFor(e.root, e.graph.Scope)
			endStep = ec.beginStep()
		}
		return ec
	}
	defer func() {
		if endStep != nil {
			endStep()
		}
	}()
	for _, attr := range e.features {
		if _, held := e.root.data[e.root.key(attr.Name)]; held || e.dynamics.ownsFeature(attr.Name) {
			continue
		}
		if e.occurrence != nil && !attr.Shadowed {
			fv, err := e.occurrence.GetFeatureValue(e.ctx, attr.Name)
			if err != nil {
				return fmt.Errorf("%w: read %s of object #%d: %w",
					errActionPerformanceOccurrence, attr.Name, e.occurrence.ID, err)
			}
			supplies := e.ctx.occurrenceSupplies(attr, fv)
			if supplies && attr.Binding && !fv.Written && !e.occurrenceRedefinesAttribute(attr, fv) {
				value, seeded, err := e.ctx.seedBodyBindingFromFeatureValue(e.root.cells, e.root.key(attr.Name), fv)
				if err != nil {
					return fmt.Errorf("eval attribute default %s: %w", attr.Name, err)
				}
				if seeded {
					if err := e.streamInitialOutput(attr.Name, value); err != nil {
						return err
					}
					continue
				}
			}
			if value := fv.HeldValue(); supplies &&
				(!attr.Binding || fv.Written || e.occurrenceRedefinesAttribute(attr, fv)) {
				e.ctx.writeBodyValue(e.root.cells, e.root.data, e.root.key(attr.Name), value)
				if err := e.streamInitialOutput(attr.Name, value); err != nil {
					return err
				}
				continue
			}
		}
		if !attr.Valued() || e.performerBound(attr) {
			if e.bindContextDefault(attr) {
				continue
			}
		}
		if !attr.Valued() {
			continue
		}
		var value Value
		var err error
		if attr.Binding {
			value, err = e.ctx.deriveBodyCell(
				e.root.cells, e.root.key(attr.Name), e.root.cells.existingCell(e.root.key(attr.Name)),
			)
		} else {
			value, err = evalDefaults().evalIn(attr.Scope).reading(e.ctx.model.exprs).evalPayload(attr.ValueID)
		}
		if err != nil {
			return fmt.Errorf("eval attribute default %s: %w", attr.Name, err)
		}
		if err := e.holdAttributeAsReal(attr, &value); err != nil {
			return fmt.Errorf("eval attribute default %s: %w", attr.Name, err)
		}
		if !attr.Binding {
			if value, err = e.mirrorOccurrence(attr.Name, value); err != nil {
				return err
			}
		}
		if !attr.Binding {
			e.ctx.writeBodyValue(e.root.cells, e.root.data, e.root.key(attr.Name), value)
		}
		if err := e.streamInitialOutput(attr.Name, value); err != nil {
			return err
		}
	}

	return nil
}

// holdAttributeAsReal holds an attribute default as the Real its declaration states.
func (e *ActionExecutor) holdAttributeAsReal(attr lower.Attribute, value *Value) error {
	scope := attr.Scope
	if scope == nil {
		scope = e.graph.Scope
	}
	sym, ok := resolve.FeatureSymbolInScope(scope, []string{attr.Name})
	if !ok {
		return nil
	}
	return e.ctx.holdAsReal(value, e.ctx.extractType(sym))
}

// bindContextDefault binds an unbound `in ref` parameter of a behavior started on an
// object to that object, when the object is of the type the parameter declares: a
// performance started on an instance answers `in ref :>> context` with the instance
// itself rather than a fresh unnamed one. It reports whether the parameter took the
// object.
func (e *ActionExecutor) bindContextDefault(attr lower.Attribute) bool {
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
	if !ok || !e.performerBound(attr) && !e.ctx.performerSeedsRefParam(param, e.self) {
		return false
	}
	value, err := e.mirrorOccurrence(attr.Name, Value{Kind: ValInstance, Instance: e.self.ID})
	if err != nil {
		return false
	}
	e.ctx.writeBodyValue(e.root.cells, e.root.data, e.root.key(attr.Name), value)
	return true
}

// performerBound reports whether attr is a ref parameter the performed usage values with
// `this` (performerBinds): the performer is its value, over any default it redefines.
func (e *ActionExecutor) performerBound(attr lower.Attribute) bool {
	if e.declared == nil || e.self == nil || attr.Symbol == nil || attr.Symbol.OwnerScope == nil ||
		attr.Symbol.OwnerScope.Owner() != e.declared {
		return false
	}
	usage, ok := attr.Node.(*ast.Usage)
	if !ok || !performerBinds(usage) {
		return false
	}
	typ := e.ctx.extractType(attr.Symbol)
	return typ == nil || e.ctx.instanceConforms(e.self, typ)
}

// streamInitialOutput carries the initial value of an output or inout to the listeners,
// as a write to it would; other features are the performance's own.
func (e *ActionExecutor) streamInitialOutput(name string, value Value) error {
	switch e.root.features[e.root.key(name)] {
	case ast.DirOut, ast.DirInOut:
		return e.streamOutput(name, value)
	}
	return nil
}

// declaresAttribute reports whether the action declares an attribute of this
// name, which its performance holds rather than the object performing it.
// mirrorOccurrenceWrite carries a write to one of the occurrence's declared
// features into the run's data, under every name the data holds it by.
func (e *ActionExecutor) mirrorOccurrenceWrite(fv *FeatureValue) {
	if e.occurrence == nil || e.root == nil {
		return
	}
	for _, attr := range e.features {
		if attr.Shadowed || e.occurrence.FeatureValues[attr.Name] != fv {
			continue
		}
		key := e.root.key(attr.Name)
		if _, held := e.root.data[key]; !held {
			continue
		}
		if cell := e.root.cells.existingCell(key); cell != nil && e.ctx.derivingValue(&cell.fv) {
			continue
		}
		e.ctx.writeBodyValue(e.root.cells, e.root.data, key, fv.HeldValue())
	}
}

func (e *ActionExecutor) declaresAttribute(name string) bool {
	for _, attr := range e.features {
		if attr.Name == name {
			// A hidden inherited feature is the performance's alone: the
			// occurrence's slots are keyed by name and hold the visible one.
			return !attr.Shadowed
		}
	}
	return false
}

// assignAround holds nothing: an action's performance is the outermost its nodes reach.
func (e *ActionExecutor) assignAround(string, Value) (bool, error) {
	return false, nil
}

// materializeOccurrence materializes the performance occurrence `this` denotes
// the first time a definition run directly denotes it, seeding it with the
// values the performance's own features already hold so it is authoritative
// from then on; a run of a usage, whose occurrence the usage materializes or
// none, has none of its own to make.
func (e *ActionExecutor) materializeOccurrence() (*Instance, error) {
	if e.occurrence != nil {
		return e.occurrence, nil
	}
	if !e.action.Kind.IsBehaviorDef() {
		return nil, nil
	}
	inst, err := e.ctx.materialize(e.action, 0, nil, "")
	if err != nil {
		return nil, err
	}
	// The run's own object: what it holds is the run's, not the model's alone.
	inst.explicit = true
	inst.performed = true
	e.occurrence = inst
	e.performances.occurrence = inst
	e.ctx.registerActionExecutor(e)
	for _, attr := range e.features {
		if attr.Shadowed {
			continue // the performance's alone: the occurrence's slots are keyed by name
		}
		if value, held := e.root.data[e.root.key(attr.Name)]; held {
			if cell := e.root.cells.existingCell(e.root.key(attr.Name)); cell != nil && cell.binding != nil && !cell.fv.Written {
				if _, err := e.mirrorBindingOccurrence(attr.Name, value, cell); err != nil {
					return nil, fmt.Errorf("%w: seed %s of object #%d: %w",
						errActionPerformanceOccurrence, attr.Name, inst.ID, err)
				}
				continue
			}
			if err := inst.BindFeatureValue(e.ctx, attr.Name, value); err != nil {
				return nil, fmt.Errorf("%w: seed %s of object #%d: %w",
					errActionPerformanceOccurrence, attr.Name, inst.ID, err)
			}
		}
	}
	e.ctx.beginPerformanceLife(inst, e.ctx.newActivation())
	return inst, e.holdNodeOccurrences(e.root)
}

// forwardAround holds nothing either.
func (e *ActionExecutor) forwardAround(string, Value) (bool, error) {
	return false, nil
}

// returnAround holds nothing either.
func (e *ActionExecutor) returnAround(string, Value) (bool, error) {
	return false, nil
}

// runOwnFlow runs the flow a block-declared node states of its own to completion.
func (e *ActionExecutor) runOwnFlow(perf *actionFrame) error {
	return e.runSubflow(perf)
}

// endsOwn allows a terminate to end the action's own performance.
func (e *ActionExecutor) endsOwn() bool { return true }

// mirrorOccurrence writes value to the feature name declares on the
// occurrence the run materialized and returns the value it holds after the
// write, the path every store to a declared feature takes once the occurrence
// exists; with none, or a name it does not declare, it leaves value untouched.
func (e *ActionExecutor) mirrorOccurrence(name string, value Value) (Value, error) {
	if e.occurrence == nil || !e.declaresAttribute(name) {
		return value, nil
	}
	if err := e.occurrence.BindFeatureValue(e.ctx, name, value); err != nil {
		return value, fmt.Errorf("%w: write %s of object #%d: %w",
			errActionPerformanceOccurrence, name, e.occurrence.ID, err)
	}
	fv, err := e.occurrence.GetFeatureValue(e.ctx, name)
	if err != nil {
		return value, fmt.Errorf("%w: read %s of object #%d after write: %w",
			errActionPerformanceOccurrence, name, e.occurrence.ID, err)
	}
	return fv.HeldValue(), nil
}

// mirrorBindingOccurrence exposes a tracked body feature through its occurrence.
func (e *ActionExecutor) mirrorBindingOccurrence(name string, value Value, cell *bodyCell) (Value, error) {
	if e.occurrence == nil || !e.declaresAttribute(name) {
		return value, nil
	}
	mirrored, err := e.ctx.mirrorBodyCell(e.occurrence, name, cell, value)
	if err != nil {
		return value, fmt.Errorf("%w: write %s of object #%d: %w",
			errActionPerformanceOccurrence, name, e.occurrence.ID, err)
	}
	return mirrored, nil
}

// occurrenceRedefinesAttribute reports whether the occurrence supplies another declaration's default.
func (e *ActionExecutor) occurrenceRedefinesAttribute(attr lower.Attribute, fv *FeatureValue) bool {
	return occurrenceHasRedefinedDefault(fv, attr, e.graph.Scope)
}

// setFeature writes into the action's feature space, through the performance
// occurrence for a feature the action declares: the occurrence is authoritative
// for those, and data mirrors what it holds after the write.
func (e *ActionExecutor) setFeature(name string, value Value) error {
	value, err := e.holdFeature(name, value)
	if err != nil {
		return err
	}
	e.moved = true
	return e.streamOutput(name, value)
}

// holdFeature is setFeature's write alone, returning the value as held: nothing
// listening hears it, so a probe's rollback (see Context.beginProbe) undoes it whole.
func (e *ActionExecutor) holdFeature(name string, value Value) (Value, error) {
	var err error
	if e.occurrence != nil && e.declaresAttribute(name) {
		if value, err = e.mirrorOccurrence(name, value); err != nil {
			return value, err
		}
	} else {
		// No occurrence holds this feature, so its declaration is checked here
		// rather than by the write to that occurrence.
		scope, declared := heldDeclaration(e.root, e.graph.Scope, name)
		if err := e.ctx.checkNamedWriteAs(scope, func() string { return actionLabelPrefix + SymbolText(e.action) }, declared, &value); err != nil {
			return value, err
		}
	}
	e.ctx.writeBodyValue(e.root.cells, e.root.data, e.root.key(name), value)
	return value, nil
}

// outputListener is a node's ear on the outputs of the action it performs: perf is
// the node's performance, take carries each write to its pins.
type outputListener struct {
	perf *actionFrame
	take func(name string, value Value) error
}

// listen has perf take each later write to the action's outputs, replacing what it
// listened through before.
func (e *ActionExecutor) listen(perf *actionFrame, take func(string, Value) error) {
	e.unlisten(perf)
	e.outputListeners = append(e.outputListeners, outputListener{perf: perf, take: take})
}

// unlisten stops perf's listening; a performance a node joined outlives the node.
func (e *ActionExecutor) unlisten(perf *actionFrame) {
	e.outputListeners = slices.DeleteFunc(e.outputListeners, func(l outputListener) bool {
		return l.perf == perf
	})
}

// streamOutput carries a write to an output to every listener, in listening order.
func (e *ActionExecutor) streamOutput(name string, value Value) error {
	for _, l := range e.outputListeners {
		if err := l.take(name, value); err != nil {
			return err
		}
	}
	return nil
}

// setFrameFeatures writes several values into a performance, in name order so a
// failure among them is the same one however they were collected.
func (e *ActionExecutor) setFrameFeatures(frame *actionFrame, values map[string]Value) error {
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := e.setFrameFeature(frame, name, values[name]); err != nil {
			return err
		}
	}
	return nil
}

// bindCaseMembers binds the subject and actors a use case gives a value (`subject drone
// = d;`, `actor pilot = p;`) as a requirement binds its own, under the names the case
// declares. The binding expressions read the inputs already held; a supplied input
// of a member's name stands. A member given no value stays unbound.
func (e *ActionExecutor) bindCaseMembers() error {
	if e.action.Kind != symbols.SymbolUseCaseDef && e.action.Kind != symbols.SymbolUseCaseUsage {
		return nil
	}
	members := e.ctx.chainMembers(e.action, DeclScope(e.action))
	bindings, err := e.ctx.memberBindings(e.action, "use case", e.action.Name, members, e.self, nil, performanceFrame(e.root))
	if err != nil {
		return err
	}
	for name := range bindings {
		if _, held := e.root.data[e.root.key(name)]; held {
			delete(bindings, name)
		}
	}
	return e.setFrameFeatures(e.root, bindings)
}

// hasFlow reports whether the action states a flow to start: an action with no
// step performs none, while one whose steps give no start fails to initialize.
func (e *ActionExecutor) hasFlow() bool {
	return e.graph != nil && (len(e.graph.StartIDs()) > 0 || lower.FlowStartError(e.graph) != nil ||
		e.dynamicsKind != lower.NotStateSpace)
}

// performedByFlow reports whether a performance of sym runs the flow its body
// states, rather than the tool or state-space dynamics initialize dispatches to.
func (ctx *Context) performedByFlow(sym *symbols.Symbol) (bool, error) {
	_, tool, err := ctx.toolPerformance(sym, sym)
	if err != nil || tool != nil {
		return false, err
	}
	return ctx.stateSpaceKindOf(sym) == lower.NotStateSpace, nil
}

// completeRoot freezes the root bindings and ends its performance.
func (e *ActionExecutor) completeRoot() error {
	if err := e.ctx.freezeBodyCells(e.root.cells); err != nil {
		return err
	}
	e.state = StateCompleted
	e.endRootPerformance()
	e.ctx.unregisterActionExecutor(e)
	if tr := e.trace(); tr != nil {
		tr.recordActionComplete(e.traceOrigin(), e.stepCount+1)
	}
	return nil
}

// completeWithoutFlow completes an action stating no flow: it performs no step,
// so its performance begins, takes its inputs, and ends at once.
func (e *ActionExecutor) completeWithoutFlow() error {
	if err := e.checkResultParameters(); err != nil {
		return err
	}
	e.beginRootPerformance()
	if err := e.bindInputs(); err != nil {
		return err
	}
	return e.completeRoot()
}

// bindInputs writes the supplied inputs into the performance, then the subject
// and actors a use case binds, then the attributes it declares: a default
// written in terms of an input or the subject reads it.
func (e *ActionExecutor) bindInputs() error {
	if err := e.fixWitnessInputs(); err != nil {
		return inputBindingError{Err: err}
	}
	if err := e.checkInputNames(); err != nil {
		return inputBindingError{Err: err}
	}
	if err := e.setFrameFeatures(e.root, e.inputs); err != nil {
		return inputBindingError{Err: err}
	}
	if err := e.bindCaseMembers(); err != nil {
		return err
	}
	if err := e.initializeAttributes(); err != nil {
		return inputBindingError{Err: fmt.Errorf("initialize attributes: %w", err)}
	}
	return nil
}

// beginRootPerformance starts the root performance's dependency lifetime.
func (e *ActionExecutor) beginRootPerformance() {
	if e.root.began == 0 {
		e.root.began = e.ctx.newActivation()
	}
	e.ctx.beginPerformanceLife(e.occurrence, e.root.began)
}

// endRootPerformance ends the root performance's dependency lifetime.
func (e *ActionExecutor) endRootPerformance() {
	e.ctx.endPerformanceLife(e.occurrence)
	e.ctx.endActivation(e.root.began)
}

type inputBindingError struct{ Err error }

func (e inputBindingError) Error() string { return e.Err.Error() }

func (e inputBindingError) Unwrap() error { return e.Err }

// fixWitnessInputs takes the inputs the run's replayed witness fixes, when the
// caller begins the run on this performance, ahead of the caller's inputs and the
// defaults. A behavior an object runs of its own or a nested step leaves them.
func (e *ActionExecutor) fixWitnessInputs() error {
	if !e.beginsRun {
		return nil
	}
	witness := e.ctx.scheduling().witnessInputs()
	if len(witness) == 0 {
		return nil
	}
	ec := e.evalContextFor(e.root, e.graph.Scope)
	defer ec.beginStep()()
	inputs := maps.Clone(e.inputs)
	if inputs == nil {
		inputs = make(map[string]Value, len(witness))
	}
	for _, in := range witness {
		dir, declared := e.parameterDirection(in.Feature)
		switch {
		case dir == ast.DirOut:
			return &WitnessInputError{Feature: in.Feature,
				Reason: fmt.Sprintf("action %s writes it back rather than reading it", SymbolText(e.action))}
		case !declared && !e.declaresAttribute(in.Feature):
			return &WitnessInputError{Feature: in.Feature,
				Reason: fmt.Sprintf("action %s declares no such feature", SymbolText(e.action))}
		}
		value := in.Value
		if value.Kind == ValInvalid {
			expr, err := e.ctx.model.readExpression("<witness>", in.Written, ec.scope)
			if err != nil {
				return err
			}
			if expr == nil {
				return &WitnessInputError{Feature: in.Feature, Reason: fmt.Sprintf("%q is not an expression the notation reads", in.Written)}
			}
			evaluated, err := ec.evaluate(expr.lowered, false)
			expr.forget()
			if err != nil {
				return &WitnessInputError{Feature: in.Feature, Reason: fmt.Sprintf("%q does not evaluate: %v", in.Written, err)}
			}
			value = evaluated
		}
		inputs[in.Feature] = value
	}
	e.inputs = inputs
	return nil
}

// parameterDirection reports the direction of the parameter of this name, and
// whether the action declares one.
func (e *ActionExecutor) parameterDirection(name string) (ast.FeatureDirection, bool) {
	if e.action == nil {
		return ast.DirNone, false
	}
	for _, param := range e.ctx.actionParametersOf(e.action) {
		if param.Name == name {
			return param.Direction, true
		}
	}
	return ast.DirNone, false
}

// checkInputNames reports a supplied input the caller cannot write: one naming
// no feature of the action, or a parameter the action only writes back (`out`).
func (e *ActionExecutor) checkInputNames() error {
	var unknown, outputs []string
	for name := range e.inputs {
		dir, declared := e.parameterDirection(name)
		switch {
		case declared && (dir == ast.DirIn || dir == ast.DirInOut):
		case dir == ast.DirOut:
			outputs = append(outputs, name)
		case !e.declaresAttribute(name):
			unknown = append(unknown, name)
		}
	}
	if len(outputs) > 0 {
		sort.Strings(outputs)
		return fmt.Errorf("%w: action %s writes %s back rather than reading it",
			errOutputActionInput, SymbolText(e.action), strings.Join(outputs, ", "))
	}
	if len(unknown) == 0 {
		return nil
	}
	sort.Strings(unknown)
	return fmt.Errorf("%w: action %s declares no %s",
		errUnknownActionInput, SymbolText(e.action), strings.Join(unknown, ", "))
}

// initialize spawns initial token at InitialNode.
func (e *ActionExecutor) initialize() error {
	defer e.ctx.beginExecutorRun(&e.driven)()
	defer e.ctx.performingNode(e.performedAt.flowNode(), e.performedParams())()

	if e.dynamicsKind != lower.NotStateSpace {
		return e.initializeDynamics()
	}
	if err := lower.FlowStartError(e.graph); err != nil {
		return fmt.Errorf("%w: no initial node found in action %s: %w",
			errInvalidActionFlow, e.action.Name, err)
	}

	// A nested node's own flow is validated here, not at construction, so a
	// malformed one is a typed error rather than a leaf that silently runs.
	if err := validateSubflows(e.graph); err != nil {
		return err
	}
	if err := e.checkResultParameters(); err != nil {
		return err
	}

	e.beginRootPerformance()
	if err := e.bindInputs(); err != nil {
		return err
	}

	// The performance starts its ordered flow and each unordered subaction at once.
	starts := e.graph.StartIDs()
	if len(starts) == 0 {
		if err := checkStreamsReceived(e.root); err != nil {
			return err
		}
		return e.completeRoot()
	}
	e.seedTokens(e.root, starts, 0)

	e.state = StateRunning
	return nil
}

// stepToken advances a specific token by index.
func (e *ActionExecutor) stepToken(tokenIdx int) error {
	if tokenIdx < 0 || tokenIdx >= len(e.tokens) {
		return fmt.Errorf("invalid token index %d", tokenIdx)
	}
	if e.dynamics == nil && e.tokens[tokenIdx].body == nil && e.tokens[tokenIdx].repetition == 0 {
		var ready bool
		if tokenIdx, ready = e.synchronize(tokenIdx); !ready {
			return nil
		}
	}
	id := e.tokens[tokenIdx].ID
	defer e.beginTokenStep(id, e.stepCount+1)()
	defer e.ctx.releaseControl(e.ctx.underControl(e.tokens[tokenIdx].controlSerials()))
	if err := e.stepTokenAt(tokenIdx); err != nil {
		return e.endTerminatedFor(id, err)
	}
	return nil
}

// stepTokenAt advances the token at tokenIdx, synchronized already; a terminate its
// step reaches unwinds out of it, for stepToken to end the performance it names.
func (e *ActionExecutor) stepTokenAt(tokenIdx int) error {
	if e.dynamics != nil {
		return e.stepDynamics(tokenIdx)
	}
	if e.tokens[tokenIdx].body != nil {
		return e.resumeBody(tokenIdx)
	}
	at := e.tokens[tokenIdx].Location.ID

	// A statement step is a step a succession end implies by chaining to an action
	// through an object, or an action node member written as a statement.
	switch graph := e.tokenGraph(tokenIdx); graph.StepOf(at) {
	case lower.StepInitial:
		return e.stepInitialNode(tokenIdx)
	case lower.StepFinal:
		return e.stepFinalNode(tokenIdx)
	case lower.StepFork:
		return e.stepForkNode(tokenIdx)
	case lower.StepJoin:
		return e.stepJoinNode(tokenIdx)
	case lower.StepMerge:
		return e.stepMergeNode(tokenIdx)
	case lower.StepDecision:
		return e.stepDecisionNode(tokenIdx)
	case lower.StepAction:
		return e.stepActionExecutionNode(tokenIdx)
	case lower.StepNested:
		return e.stepNestedAction(tokenIdx)
	case lower.StepStatement:
		return e.stepStatementNode(tokenIdx)
	default:
		return errors.New(graph.StepRefusal(at))
	}
}

// synchronize holds a token at a node several successions reach until one token has arrived
// over each; the earliest per succession then collapse into the one token that performs it.
func (e *ActionExecutor) synchronize(tokenIdx int) (int, bool) {
	token := e.tokens[tokenIdx]
	consumed, held := e.arrivals(token)
	if !held {
		return tokenIdx, true
	}
	if consumed == nil {
		return tokenIdx, false
	}

	control := token.control
	for _, idx := range consumed {
		control = unionControl(control, e.tokens[idx].control)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(consumed)))
	for _, idx := range consumed {
		e.removeToken(idx)
	}
	token.frame.live -= len(consumed) - 1
	e.tokens = append(e.tokens, Token{
		ID: e.nextTokenID, Location: token.Location, repetition: token.repetition,
		repetitionGroup: token.repetitionGroup, moved: e.sweep, frame: token.frame,
		control: control,
	})
	e.nextTokenID++
	e.recordTokenAt(&e.tokens[len(e.tokens)-1], nil)
	return len(e.tokens) - 1, true
}

// arrivals returns the tokens the next performance of the node token is held at collapses,
// the earliest per awaited succession, or nil while one has yet to deliver; held is false
// for a token no synchronization holds.
func (e *ActionExecutor) arrivals(token Token) (consumed []int, held bool) {
	if token.Via == (lower.ActionEdge{}) || token.body != nil || !synchronizes(token.form()) {
		return nil, false
	}
	if e.starvedPin(token.frame, token.Location.ID) {
		return nil, true
	}
	join := token.form() == lower.FormJoin
	incoming := e.awaitedSuccessions(token.frame, token.Location.ID)
	if len(incoming) < 2 && !join {
		return nil, false
	}
	consumed = make([]int, 0, len(incoming))
	for _, edge := range incoming {
		idx, ok := e.arrival(token.frame, token.Location.ID, edge, true)
		if !ok {
			return nil, true
		}
		consumed = append(consumed, idx)
	}
	return consumed, true
}

// starvedPin reports whether a required input pin of node is fed only by succession flows,
// none of which queued, delivered or may still deliver a value: the node waits for one.
func (e *ActionExecutor) starvedPin(frame *actionFrame, node program.NodeID) bool {
	graph := e.graphOf(frame)
	feeds := make(map[string][]lower.ActionEdge)
	for _, edge := range graph.IncomingOf(node) {
		if !edge.Carries {
			continue
		}
		for _, flow := range graph.FlowsOf(edge.SourceID) {
			if edge.Carrying(flow) && flow.TargetID == node {
				feeds[flow.TargetPin] = append(feeds[flow.TargetPin], edge)
			}
		}
	}
	if len(feeds) == 0 {
		return false
	}
	for _, id := range graph.NodeIDs() {
		for _, flow := range graph.FlowsOf(id) {
			if flow.TargetID == node && flow.Kind != lower.FlowSuccession {
				delete(feeds, flow.TargetPin)
			}
		}
	}
	var live map[program.NodeID]bool
	for _, feature := range graph.FeaturesOf(node) {
		edges := feeds[feature.Name]
		if feature.Direction != ast.DirIn || len(edges) == 0 || len(frame.pending[NodeRef{Graph: graph, ID: node}][feature.Name]) > 0 {
			continue
		}
		if sym := memberSymbol(feature.Scope, feature.Node); sym != nil && e.ctx.admitsNoValue(sym) {
			continue
		}
		if live == nil {
			live = e.reachableFrom(frame, node)
		}
		if !slices.ContainsFunc(edges, func(edge lower.ActionEdge) bool {
			_, delivered := e.arrival(frame, node, edge, false)
			return delivered || live[edge.SourceID]
		}) {
			return true
		}
	}
	return false
}

// synchronizes reports whether a node of this form waits for all its incoming successions: every
// node does but a merge, the one multi-incoming node that fires per arrival (Actions::MergeAction).
func synchronizes(form lower.NodeForm) bool {
	return form != lower.FormMerge
}

// arrival returns the earliest token of frame held at node that arrived over edge; settled
// passes over those the sweep in progress moved there, which arrive once it ends.
func (e *ActionExecutor) arrival(frame *actionFrame, node program.NodeID, edge lower.ActionEdge, settled bool) (int, bool) {
	for i, t := range e.tokens {
		if t.Location.ID == node && t.frame == frame && t.body == nil && t.Via == edge &&
			(!settled || !e.moving(t)) {
			return i, true
		}
	}
	return 0, false
}

// moving reports whether the sweep in progress moved or created the token.
func (e *ActionExecutor) moving(t Token) bool {
	return e.sweep != 0 && t.moved == e.sweep
}

// awaitedSuccessions returns the successions into node a performance of it follows: every one
// of a join (its sources are 1..1), else those delivered or whose source a token may still perform.
func (e *ActionExecutor) awaitedSuccessions(frame *actionFrame, node program.NodeID) []lower.ActionEdge {
	graph := e.graphOf(frame)
	incoming := graph.IncomingOf(node)
	if graph.FormOf(node) == lower.FormJoin || len(incoming) < 2 {
		return incoming
	}
	live := e.reachableFrom(frame, node)
	awaited := make([]lower.ActionEdge, 0, len(incoming))
	for _, edge := range incoming {
		if _, delivered := e.arrival(frame, node, edge, false); delivered || live[edge.SourceID] {
			awaited = append(awaited, edge)
		}
	}
	return awaited
}

// reachableFrom returns the nodes of frame's flow the tokens of that flow not held at node may
// reach before node performs: paths through node itself or through a join it must feed do not count.
func (e *ActionExecutor) reachableFrom(frame *actionFrame, node program.NodeID) map[program.NodeID]bool {
	graph := e.graphOf(frame)
	reached := make(map[program.NodeID]bool)
	for _, t := range e.tokens {
		if at, ok := t.positionIn(frame); ok {
			if id := nodeID(graph, at); id != 0 && id != node {
				reached[id] = true
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for current := range reached {
			if current == node || !e.leaves(frame, current, reached) {
				continue
			}
			for _, edge := range graph.EdgesOf(current) {
				if !reached[edge.TargetID] {
					reached[edge.TargetID] = true
					changed = true
				}
			}
		}
	}
	return reached
}

// leaves reports whether a token may leave node given the nodes reached so far: a join is left
// only once every incoming succession has delivered or has a reachable source.
func (e *ActionExecutor) leaves(frame *actionFrame, node program.NodeID, reached map[program.NodeID]bool) bool {
	if e.graphOf(frame).FormOf(node) != lower.FormJoin {
		return true
	}
	for _, edge := range e.graphOf(frame).IncomingOf(node) {
		if _, delivered := e.arrival(frame, node, edge, false); !delivered && !reached[edge.SourceID] {
			return false
		}
	}
	return true
}

// Awaiting returns the successions into the node token is held at that no token has
// arrived over yet, nil for a token not held there.
func (e *ActionExecutor) Awaiting(token Token) []lower.ActionEdge {
	if token.Via == (lower.ActionEdge{}) || token.body != nil || !synchronizes(token.form()) {
		return nil
	}
	var awaited []lower.ActionEdge
	for _, edge := range e.awaitedSuccessions(token.frame, token.Location.ID) {
		if _, delivered := e.arrival(token.frame, token.Location.ID, edge, false); !delivered {
			awaited = append(awaited, edge)
		}
	}
	return awaited
}

// enabledSuccessions returns the successions a token at node may take, in
// declaration order: a guard that does not hold leaves no link to pass along
// (TransitionPerformance::transitionLink is HappensBefore[0..1]), so it is pruned.
func (e *ActionExecutor) enabledSuccessions(frame *actionFrame, node program.NodeID) ([]lower.ActionEdge, error) {
	graph := frame.graph
	declared := graph.EdgesOf(node)
	if len(declared) == 0 {
		return declared, nil
	}

	ec := e.evalContextFor(frame, graph.Scope)
	defer ec.beginStep()()

	enabled := make([]lower.ActionEdge, 0, len(declared))
	for _, edge := range declared {
		holds, err := e.guardHolds(ec, graph, node, edge)
		if err != nil {
			return nil, err
		}
		if holds {
			enabled = append(enabled, edge)
			continue
		}
		if err := e.falseGuardLeavesRepeated(graph, edge); err != nil {
			return nil, err
		}
	}
	return enabled, nil
}

// falseGuardLeavesRepeated reports the error a pruned succession into a
// repeated step gives: its written target end counted every performance, which
// a false guard leaves unordered with respect to the source.
func (e *ActionExecutor) falseGuardLeavesRepeated(graph *lower.ActionGraph, edge lower.ActionEdge) error {
	if !edge.CountsTarget() || !graph.HasStepMultiplicityOf(edge.TargetID, e.ctx.Semantics()) {
		return nil
	}
	count, err := graph.StepCountOf(edge.TargetID, e.ctx.Semantics())
	if err != nil {
		return fmt.Errorf("%w: %w", errActionStepMultiplicity, err)
	}
	if count <= 1 {
		return nil
	}
	return fmt.Errorf("%w: %w", errActionStepMultiplicity, graph.StepErrorOf(edge.TargetID, e.ctx.Semantics(),
		lower.StepOrderOpenCode,
		"a false guard leaves the performances of the repeated step unordered with respect to its source", edge.Succession()))
}

// guardHolds evaluates the guard a succession out of node carries; none is unconditional, and
// one reading a feature with no value is not true, so it does not assert it (SysML v2 7.17.5).
func (e *ActionExecutor) guardHolds(ec *EvalContext, graph *lower.ActionGraph, node program.NodeID, edge lower.ActionEdge) (bool, error) {
	at := NodeRef{Graph: graph, ID: node}
	guard, scope := guardOf(graph, edge)
	ec = ec.evalIn(scope).reading(graph.Exprs)
	return e.ctx.guardUnderStatementOrders(guard, e.stepCount+1, ec.scope, func() (bool, error) {
		result, err := guardResult(ec, edge)
		if readsNoValue(err) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("eval guard of %s: %w", at.describe(), err)
		}
		if !result.isBool() {
			return false, fmt.Errorf("%w: %s: guard must evaluate to boolean, got %v",
				ErrTypeMismatch, at.describe(), result.Kind)
		}
		return result.Const.Bool, nil
	})
}

// guardOf is the guard a succession of graph states and the scope its names resolve
// in; no guard and the flow's own scope for a succession that states none.
func guardOf(graph *lower.ActionGraph, edge lower.ActionEdge) (ast.Node, *symbols.Scope) {
	entry := graph.Exprs.Entry(edge.GuardID)
	if edge.GuardID == 0 || entry == nil {
		return nil, graph.Scope
	}
	return written(entry), entry.Scope
}

// guardResult is what a guard evaluates to; no guard is true.
func guardResult(ec *EvalContext, edge lower.ActionEdge) (Value, error) {
	if !edge.Guarded() {
		return boolValue(true), nil
	}
	result, err := ec.evalPayload(edge.GuardID)
	return soleElement(result), err
}

// probeGuard reads the guard of the succession at position i out of a decision
// node whose branch is already decided, as a probe the context undoes whole: the
// read reports a choice and leaves the run as it was. A guard with no result is
// noted and not selected.
func (e *ActionExecutor) probeGuard(frame *actionFrame, node program.NodeID, successors []lower.ActionEdge, i int) (bool, error) {
	guard, scope := guardOf(e.graphOf(frame), successors[i])
	var holds bool
	var err error
	func() {
		defer e.ctx.beginProbe()()
		holds, err = e.ctx.guardUnderStatementOrders(guard, e.stepCount+1, scope, func() (bool, error) {
			ec := e.evalContextFor(frame, scope).reading(e.graphOf(frame).Exprs)
			defer ec.beginStep()()
			result, err := guardResult(ec, successors[i])
			if err != nil {
				return false, err
			}
			if !result.isBool() {
				return false, fmt.Errorf("%w: guard must evaluate to boolean, got %v", ErrTypeMismatch, result.Kind)
			}
			return result.Const.Bool, nil
		})
	}()
	if err != nil {
		if errors.Is(err, errOrderDependentPreview) || errors.Is(err, errOrderDependentGuardEffect) {
			return false, err
		}
		e.noteUnevaluableGuard(frame, node, successors, i, err)
		return false, nil
	}
	return holds, nil
}

// scheduleTokens hands the step the tokens it may move, those eligible now, in
// the order the run's scheduling policy has it try them.
func (e *ActionExecutor) scheduleTokens(order *stepOrder, eligible func(Token) bool) *tokenSchedule {
	return e.ctx.scheduling().scheduleStep(e.stepCandidates(order, eligible, nil))
}

// oneMoveEligible is the eligibility of a step moving one token: a token not
// driven by a body, whose own paused work, if any, would go on.
func oneMoveEligible(t Token) bool { return !t.drivenByBody() && (t.body == nil || t.resumable()) }

// stepCandidates lists the tokens a step may move, as the policy is handed them.
func (e *ActionExecutor) stepCandidates(
	order *stepOrder,
	eligible func(Token) bool,
	scope *actionFrame,
) stepTokens {
	tokens := stepTokens{
		owner:   e,
		scope:   scope,
		step:    e.stepCount + 1,
		ids:     make([]int64, 0, len(e.tokens)),
		parked:  make(map[int64]bool),
		held:    make(map[int64]bool),
		label:   e.tokenLabel,
		stepped: e.ctx.choosesTokens(),
	}
	tokens.enabled = func(id int64) bool { return e.enabled(id, eligible) }
	for i, t := range e.tokens {
		if !e.moving(t) && eligible(t) && !order.yielding[t.ID] {
			tokens.ids = append(tokens.ids, t.ID)
			order.able = append(order.able, t)
			if e.parked(t, order) {
				tokens.parked[t.ID] = true
			}
			if order.unready[t.ID] || e.fused(i) {
				tokens.held[t.ID] = true
			}
		}
	}
	return tokens
}

// fused reports whether the token at index i collapses into a synchronization
// another held token performs, the earliest arrival standing for both.
func (e *ActionExecutor) fused(i int) bool {
	consumed, held := e.arrivals(e.tokens[i])
	return held && consumed != nil && slices.Contains(consumed, i) && slices.Min(consumed) != i
}

// enabled reports whether the token would act were it stepped now: it is still
// eligible, and an accept it sits at is answered — or fails, which stepping it
// raises as the typed error — under a readiness probe that leaves the run as it was.
func (e *ActionExecutor) enabled(id int64, eligible func(Token) bool) bool {
	ready, _ := e.readiness(id, eligible)
	return ready
}

// readiness is enabled along with the typed error a failing accept would raise.
func (e *ActionExecutor) readiness(id int64, eligible func(Token) bool) (ready bool, fails error) {
	i := e.tokenIndex(id)
	if i < 0 || e.moving(e.tokens[i]) || !eligible(e.tokens[i]) {
		return false, nil
	}
	t := e.tokens[i]
	if e.dynamics != nil {
		return e.dynamicsDue(t) && !e.awaitsSource(), nil
	}
	if t.form() != lower.FormUsage || t.body != nil {
		return true, nil
	}
	accept, isAccept := e.graphOf(t.frame).AcceptOf(t.Location.ID)
	if !isAccept {
		return true, nil
	}
	defer e.ctx.beginProbe()()
	if accept.Awaits.Kind != lower.TriggerNone {
		// triggerHolds may park the token's copy; the probe asks, it does not park.
		holds, err := e.triggerHolds(&t, accept)
		return holds || err != nil, err
	}
	pending := e.ctx.acceptable()
	if len(pending) == 0 {
		return false, nil
	}
	matches, failed := e.acceptMatch(t.frame, accept, t.Location)
	return slices.ContainsFunc(pending, matches) || *failed != nil, *failed
}

// tokenLabel names a token as the trace does, by ID and node.
func (e *ActionExecutor) tokenLabel(id int64) string {
	if tok, ok := e.tokenByID(id); ok {
		return fmt.Sprintf("%d@%s", id, tok.label())
	}
	return fmt.Sprintf("%d", id)
}

// parked reports whether the token cannot act by itself this step: held at a join
// or at an accept no message in flight answers. It still gets its turn.
func (e *ActionExecutor) parked(t Token, order *stepOrder) bool {
	if order.unready[t.ID] {
		return true
	}
	_, waitsForMessage := e.messageAccept(t)
	return waitsForMessage && !order.offered[t.ID]
}

// stepTokens gives each scheduled token its step, then the tokens whose paused
// work a sweep resumes last; a breakpoint on the way ends the sweep. It reports
// whether any token acted, one whose step failed among them.
func (e *ActionExecutor) stepTokens(schedule *tokenSchedule, paused []int64, order *stepOrder) (acted bool, err error) {
	for id, ok := schedule.Next(); ok; id, ok = schedule.Next() {
		if e.state == StateSuspended {
			break
		}
		// The token may have been removed by a join or final node.
		i := e.tokenIndex(id)
		if i < 0 || e.moving(e.tokens[i]) || e.tokens[i].drivenByBody() {
			schedule.Acted(id, false)
			continue
		}
		did, err := e.stepTokenNoting(i, order)
		schedule.Acted(id, did)
		acted = acted || did
		if err == nil && did {
			err = e.movedViolation()
		}
		if err != nil {
			return acted, err
		}
	}
	for _, id := range paused {
		if e.state == StateSuspended {
			break
		}
		if i := e.tokenIndex(id); i >= 0 {
			did, err := e.stepTokenNoting(i, order)
			acted = acted || did
			if err == nil && did {
				err = e.movedViolation()
			}
			if err != nil {
				return acted, err
			}
		}
	}
	return acted, nil
}

// stepInitialNode advances token from initial node to successors.
func (e *ActionExecutor) stepInitialNode(tokenIdx int) error {
	token := &e.tokens[tokenIdx]
	at := token.Location.ID
	graph := e.tokenGraph(tokenIdx)
	if len(graph.EdgesOf(at)) == 0 {
		return fmt.Errorf("%w: initial node has no successors", errInvalidActionFlow)
	}
	if err := e.runNodeBody(token.frame, at); err != nil {
		return err
	}

	successors, err := e.enabledSuccessions(token.frame, at)
	if err != nil {
		return err
	}

	// A guard ruling out every succession the flow starts with ends it here.
	return e.follow(tokenIdx, successors)
}

// stepFinalNode consumes token and checks for completion.
func (e *ActionExecutor) stepFinalNode(tokenIdx int) error {
	return e.retireToken(tokenIdx)
}

// removeToken drops a token from the active list without ending anything else.
func (e *ActionExecutor) removeToken(tokenIdx int) {
	e.tokens = append(e.tokens[:tokenIdx], e.tokens[tokenIdx+1:]...)
}

// retireToken ends a token's flow. Its effects live in the action's features, so
// retiring it carries nothing out; the action completes once no token is left.
// The last token of a nested flow instead leaves it, completing its node — unless
// a body statement runs that flow (the root's included), which completes the
// node once the run ends.
func (e *ActionExecutor) retireToken(tokenIdx int) error {
	frame := e.tokens[tokenIdx].frame
	if frame == e.root && !frame.inBody {
		e.removeToken(tokenIdx)
		if len(e.tokens) == 0 {
			if err := checkStreamsReceived(e.root); err != nil {
				return err
			}
			return e.completeRoot()
		}
		return nil
	}

	frame.live--
	if frame.live > 0 || frame.inBody {
		e.removeToken(tokenIdx)
		return nil
	}
	return e.leaveSubflow(tokenIdx)
}

// stepForkNode spawns N tokens (one per successor). A fork duplicates control
// only: its branches go on reading and writing the action's own features.
func (e *ActionExecutor) stepForkNode(tokenIdx int) error {
	token := &e.tokens[tokenIdx]
	at := token.Location.ID
	frame := token.frame
	graph := e.graphOf(frame)

	if len(graph.EdgesOf(at)) == 0 {
		return fmt.Errorf("%w: fork node %s has no successors",
			errInvalidActionFlow, graph.NodeName(at))
	}
	if err := e.runNodeBody(frame, at); err != nil {
		return err
	}
	if err := e.carryObjects(frame, at, e.tokens[tokenIdx].Via); err != nil {
		return err
	}

	// A guard on a branch out of a fork prunes it: only the enabled branches run,
	// and a fork whose every branch is pruned ends the flow through it.
	successors, err := e.enabledSuccessions(frame, at)
	if err != nil {
		return err
	}
	if len(successors) == 0 {
		return e.retireToken(tokenIdx)
	}
	e.split(tokenIdx, successors)
	return nil
}

// follow takes the token at tokenIdx along every enabled succession: none retires
// it, one moves it on, and several split it as a fork does (Occurrences::HappensBefore).
func (e *ActionExecutor) follow(tokenIdx int, successors []lower.ActionEdge) error {
	switch len(successors) {
	case 0:
		return e.retireToken(tokenIdx)
	case 1:
		e.move(&e.tokens[tokenIdx], successors[0])
		return nil
	}
	e.split(tokenIdx, successors)
	return nil
}

// split replaces the token at tokenIdx with a fresh one per succession, appended
// in declaration order, in the flow the token belongs to.
func (e *ActionExecutor) split(tokenIdx int, successors []lower.ActionEdge) {
	frame := e.tokens[tokenIdx].frame
	newTokens := make([]Token, 0, len(successors))
	for _, edge := range successors {
		newToken := Token{
			ID:       e.nextTokenID,
			Location: NodeRef{Graph: e.graphOf(frame), ID: edge.TargetID},
			Via:      edge,
			moved:    e.sweep,
			frame:    frame,
			control:  e.tokens[tokenIdx].control,
		}
		e.nextTokenID++
		newTokens = append(newTokens, newToken)
		e.noteTraversal(&newToken, edge)
		e.recordTokenAt(&newToken, &edge)
	}
	e.removeToken(tokenIdx)
	e.tokens = append(e.tokens, newTokens...)
	frame.live += len(successors) - 1
}

// stepJoinNode passes the one token a join performs with — synchronize has
// already waited for its incoming successions — on to its successor.
func (e *ActionExecutor) stepJoinNode(tokenIdx int) error {
	token := &e.tokens[tokenIdx]
	at := token.Location.ID
	frame := token.frame
	graph := e.graphOf(frame)

	if err := e.runNodeBody(frame, at); err != nil {
		return err
	}
	if err := e.carryObjects(frame, at, token.Via); err != nil {
		return err
	}

	// Get successor
	declared := graph.EdgesOf(at)
	if len(declared) == 0 {
		return fmt.Errorf("%w: join node %s has no successors",
			errInvalidActionFlow, graph.NodeName(at))
	}
	if len(declared) > 1 {
		return fmt.Errorf("%w: join node %s has multiple successors",
			errInvalidActionFlow, graph.NodeName(at))
	}
	successors, err := e.enabledSuccessions(frame, at)
	if err != nil {
		return err
	}

	// A guard ruling the join's succession out ends the flow through it.
	if len(successors) == 0 {
		return e.retireToken(tokenIdx)
	}
	e.move(token, successors[0])
	return nil
}

// stepMergeNode performs a merge for each arriving token: a merge is one MergePerformance per
// arrival (Actions::MergeAction), so a loop re-enters it and a fork's branches each traverse it.
func (e *ActionExecutor) stepMergeNode(tokenIdx int) error {
	token := &e.tokens[tokenIdx]
	at := token.Location.ID
	graph := e.graphOf(token.frame)
	declared := graph.EdgesOf(at)
	if len(declared) == 0 {
		return fmt.Errorf("%w: merge node %s has no successors",
			errInvalidActionFlow, graph.NodeName(at))
	}
	if len(declared) > 1 {
		return fmt.Errorf("%w: merge node %s has multiple successors (not yet supported)",
			errInvalidActionFlow, graph.NodeName(at))
	}
	if err := e.runNodeBody(token.frame, at); err != nil {
		return err
	}
	if err := e.carryObjects(token.frame, at, token.Via); err != nil {
		return err
	}

	// The guard follows the performance (TransitionPerformances::NonStateTransitionPerformance)
	// and prunes the outgoing link, not the merge: a false guard retires the token after its body ran.
	successors, err := e.enabledSuccessions(token.frame, at)
	if err != nil {
		return err
	}
	if len(successors) == 0 {
		return e.retireToken(tokenIdx)
	}
	e.move(token, successors[0])
	return nil
}

// stepDecisionNode evaluates guards and routes token to matching branch.
func (e *ActionExecutor) stepDecisionNode(tokenIdx int) error {
	token := &e.tokens[tokenIdx]
	at := token.Location.ID

	// Get successors (outgoing edges from decision)
	graph := e.graphOf(token.frame)
	successors := graph.EdgesOf(at)
	if len(successors) == 0 {
		return fmt.Errorf("%w: decision node %s has no successors",
			errInvalidActionFlow, graph.NodeName(at))
	}
	if err := e.runNodeBody(token.frame, at); err != nil {
		return err
	}

	// A guard resolves in the flow's scope, with the performances' current
	// feature values pushed over it so they shadow same-named declarations.
	ec := e.evalContextFor(token.frame, graph.Scope)
	defer ec.beginStep()()

	// A weighted decision draws among every succession whose guard holds, an
	// unguarded one holding outright; it has no else branch.
	weighted := len(successors) > 0 && successors[0].Probability != nil

	// Two-pass evaluation:
	// 1. Evaluate all guarded edges; take the first that holds (several: a choice point)
	// 2. If none holds, use unguarded edge as fallback (else branch)

	var unguardedEdge *lower.ActionEdge
	unguardedAt := -1
	var holding []int

	// Pass 1: Check guarded edges. Once one holds the branch is decided; the rest
	// are probed only to report the choice, which leaves the run as it was.
	for i := range successors {
		edge := &successors[i]
		if !edge.Guarded() {
			if weighted {
				holding = append(holding, i)
				continue
			}
			// No guard = remember for fallback
			unguardedEdge, unguardedAt = edge, i
			continue
		}

		var holds bool
		if len(holding) > 0 {
			var err error
			if holds, err = e.probeGuard(token.frame, at, successors, i); err != nil {
				return err
			}
		} else {
			var err error
			if holds, err = e.guardHolds(ec, graph, at, *edge); err != nil {
				return err
			}
		}
		if holds {
			holding = append(holding, i)
		}
	}
	if len(holding) > 0 {
		choice, pick, err := e.chooseBranch(ec, token.frame, at, successors, holding)
		if err != nil {
			return err
		}
		// A refused replay move leaves the token at the decision: no branch is taken.
		if refused := e.ctx.scheduling().refusal(); refused != nil {
			return refused
		}
		// A branch picked past the first was only probed; its guard's final reading
		// is the run's own, so the run holds what evaluating it did.
		if pick > 0 && successors[holding[pick]].Guarded() {
			picked := successors[holding[pick]]
			holds, err := e.guardHolds(ec, graph, at, picked)
			if err != nil {
				return err
			}
			if !holds {
				return fmt.Errorf("%w: decision node %s: guard of %s held when probed and not when read",
					errNoEnabledSuccession, graph.NodeName(at), branchName(graph, successors, holding[pick]))
			}
		}
		by := e.guardsStanding(graph, successors, holding[len(holding)-1])
		if choice != nil {
			e.noteChoice(*choice)
			if !choice.Independent {
				by = unionSerials(by, []int64{choice.serial})
			}
		}
		token.underControl(by, commonReach(graph, successors))
		e.recordDecide(token, successors, holding[pick])
		e.move(token, successors[holding[pick]])
		return nil
	}

	// Pass 2: Use unguarded edge as fallback. Every guard read and failed, so the
	// fallback stands on what they read as a taken branch would.
	if unguardedEdge != nil {
		token.underControl(e.guardsStanding(graph, successors, len(successors)-1), commonReach(graph, successors))
		e.recordDecide(token, successors, unguardedAt)
		e.move(token, *unguardedEdge)
		return nil
	}

	return fmt.Errorf("%w: decision node %s has no true guard",
		errNoEnabledSuccession, graph.NodeName(at))
}

// guardsStanding is what the guards of successors up to and including index last
// read that is order-dependent: each was read to decide the branch, whether it
// held or failed.
func (e *ActionExecutor) guardsStanding(graph *lower.ActionGraph, successors []lower.ActionEdge, last int) []int64 {
	var by []int64
	for i := 0; i <= last && i < len(successors); i++ {
		if !successors[i].Guarded() {
			continue
		}
		guard, scope := guardOf(graph, successors[i])
		by = unionSerials(by, e.ctx.standingOf(e.ctx.model.expressionFootprint(scope, guard), true))
	}
	return by
}

// performedParams is the action's own parameters where another action's node
// performs it, nil where it runs on its own: the places the node's pins are.
func (e *ActionExecutor) performedParams() map[*symbols.Symbol]bool {
	if e.performedAt == (NodeRef{}) || e.graph == nil {
		return nil
	}
	params := make(map[*symbols.Symbol]bool, len(e.graph.Parameters))
	for _, f := range e.graph.Parameters {
		if sym, ok := e.graph.Scope.LookupLocal(f.Name); ok && sym.Decl == f.Node {
			params[sym] = true
		}
	}
	return params
}

// stepActionExecutionNode evaluates inline expression or invokes nested action.
func (e *ActionExecutor) stepActionExecutionNode(tokenIdx int) error {
	token := &e.tokens[tokenIdx]
	at := token.Location.ID
	node, ok := token.Node().(*ast.ActionExecutionNode)
	if !ok {
		return fmt.Errorf("expected ActionExecutionNode, got %T", token.Node())
	}

	frame := token.frame
	graph := frame.graph
	if node.Expression != nil {
		// Evaluate in the flow's scope, its feature values shadowing it.
		ec := e.evalContextFor(frame, graph.Scope)
		defer ec.beginStep()()
		result, err := ec.Eval(node.Expression)
		if err != nil {
			return fmt.Errorf("eval expression: %w", err)
		}

		// Store result: check if dataFlows specify output pin, else use "result"
		outputPin := "result"
		if flows := graph.FlowsOf(at); len(flows) > 0 {
			// Use source pin from first data flow as output pin
			if flows[0].SourcePin != "" {
				outputPin = flows[0].SourcePin
			}
		}
		if err := e.setFrameFeature(frame, outputPin, result); err != nil {
			return err
		}
	} else if node.ActionRef != nil {
		// The action invoked may wait on the clock, pausing the token's step.
		return e.runBody(tokenIdx, &executionWork{exec: e, token: token.ID, frame: frame, node: node})
	}
	return e.leaveExecutionNode(tokenIdx, frame, node)
}

// leaveExecutionNode takes the token at tokenIdx on from node, whose result its
// data flows carry, retiring it where the flow leads no further.
func (e *ActionExecutor) leaveExecutionNode(tokenIdx int, frame *actionFrame, node *ast.ActionExecutionNode) error {
	// Advance along every succession its guard, where it carries one, leaves enabled.
	at := nodeID(frame.graph, node)
	successors, err := e.enabledSuccessions(frame, at)
	if err != nil {
		return err
	}

	// Apply data flows: transfer data from this node's output pins to target input pins
	if err := e.applyDataFlows(frame, frame.graph, at, nil, frame.data, nil, successors); err != nil {
		return err
	}
	return e.follow(tokenIdx, successors)
}

// stepNestedAction performs a nested action usage in a frame of its own.
func (e *ActionExecutor) stepNestedAction(tokenIdx int) error {
	token := &e.tokens[tokenIdx]
	at := token.Location.ID
	graph := e.graphOf(token.frame)
	if graph.FormOf(at) != lower.FormUsage {
		return fmt.Errorf("expected Usage, got %T", token.Node())
	}

	// An accept node waits for a message of its parameter's type. Until one
	// arrives the token parks here: the action is suspended, not failed, and
	// the next step retries the match.
	count, err := e.stepMultiplicity(graph, at)
	if err != nil {
		return err
	}
	if token.repetition == 0 && count != 1 {
		if count == 0 {
			return e.passZeroStep(tokenIdx, at)
		}
		return e.splitRepeatedStep(tokenIdx, count)
	}
	accept, isAccept := graph.AcceptOf(at)
	var payload *Value
	if isAccept {
		var ready bool
		if accept.Awaits.Kind != lower.TriggerNone {
			ready, err = e.awaitTrigger(token, accept)
		} else {
			payload, ready, err = e.awaitSignal(token, accept)
		}
		if err != nil || !ready {
			return err
		}
	}

	perf, err := e.beginPerformance(token.frame, NodeRef{Graph: graph, ID: at}, nil, nil, nil, nil)
	if err != nil {
		return err
	}
	e.trackRepeated(token.ID, perf)
	// The payload is the accept's own output pin as well, for a flow out of the node.
	if payload != nil {
		if err := e.setFrameFeature(perf, accept.ParamName, *payload); err != nil {
			return err
		}
		fp, _ := graph.FootprintOf(at)
		e.ctx.acceptMarks(fp.Writes, token.accepted)
	}

	// A node owning no flow, performing no action, is done in this step: a case
	// runs to completion, a body runs its statements, and the token goes on.
	work := &usageWork{exec: e, token: token.ID, perf: perf}
	if graph.CaseNode(at) {
		work.isCase = true
	} else if inv, ok := nodeInvocation(perf); ok {
		work.inv, work.performs = inv, true
	}
	return e.runBody(tokenIdx, work)
}

// awaitTrigger answers an accept node's trigger, which waits for time to pass
// or for a condition to hold rather than for a message. The token parks on the
// node until the trigger is ready.
func (e *ActionExecutor) awaitTrigger(token *Token, accept lower.Accept) (bool, error) {
	ready, err := e.triggerReady(token, accept)
	if accept.Awaits.Kind != lower.TriggerChange {
		ready, err = e.triggerHolds(token, accept)
	}
	if err != nil {
		return false, err
	}
	if !ready {
		if token.Wait == nil {
			token.Wait = &AcceptWait{
				ParamName: accept.ParamName,
				Trigger:   accept.Awaits.Text,
				Since:     e.stepCount + 1,
			}
			e.recordTokenWait(token, token.Wait.Trigger)
		}
		return false, nil
	}
	token.Wait = nil
	return true, nil
}

// awaitSignal takes the occurrence an accept node's payload names from the
// queue: a message of the type it was typed with, or of the event it subsets.
// The token parks on the node until one arrives; the payload taken is bound
// to the parameter and returned.
func (e *ActionExecutor) awaitSignal(token *Token, accept lower.Accept) (*Value, bool, error) {
	want := accept.SignalType.Qualified()
	if want == "" {
		want = lower.FeaturePath(treeOf(token.frame.graph.Exprs, accept.SubsetsID))
	}
	matches, failed := e.acceptMatch(token.frame, accept, token.Location)
	msg, taken := e.ctx.takeAcceptable(matches)
	if *failed != nil {
		return nil, false, *failed
	}
	if !taken {
		if token.Wait == nil {
			token.Wait = &AcceptWait{
				ParamName:  accept.ParamName,
				SignalType: want,
				ViaPort:    accept.ViaPort,
				// stepCount is incremented once the step finishes, so the
				// step now in progress is the next one.
				Since: e.stepCount + 1,
			}
			e.recordTokenWait(token, want)
		}
		return nil, false, nil
	}
	token.Wait = nil
	if tr := e.trace(); tr != nil {
		tr.recordActionAccept(e.traceOrigin(), token.ID, e.stepCount+1, token.label(),
			msg.Serial, acceptedEventName(msg), msg.Payload)
	}
	if accepting, err := e.materializeOccurrence(); err != nil {
		return nil, false, err
	} else if err := e.ctx.recordTransfer(msg, accepting, e.self); err != nil {
		return nil, false, err
	}
	if accept.ParamName == "" {
		return nil, true, nil
	}
	value, err := e.ctx.acceptedValueAs(&msg, accept.SignalType, accept.Scope)
	if err != nil {
		return nil, false, fmt.Errorf("accept %s: %w", accept.ParamName, err)
	}
	token.accepted = msg.dependence
	// The payload is a feature of the flow the accept sits in, which the nodes
	// after it read by its name unless a feature of the flow's own holds the name:
	// then the payload is the accept node's alone (`receiver.msg`).
	if !token.frame.bindsPayload(accept) {
		return &value, true, nil
	}
	if token.frame == e.root && e.declaresAttribute(accept.ParamName) {
		what := func() string { return "accept " + accept.ParamName }
		if err := e.ctx.checkMutable(e.root.scope, what, accept.ParamName); err != nil {
			return nil, false, err
		}
	}
	if err := e.setFrameFeature(token.frame, accept.ParamName, value); err != nil {
		return nil, false, err
	}
	return &value, true, nil
}

// completeNode takes the succession out of a node whose performance perf is
// done, retiring the token where its flow leads no further.
func (e *ActionExecutor) completeNode(tokenIdx int, perf *actionFrame) error {
	frame := e.tokens[tokenIdx].frame
	if e.tokens[tokenIdx].repetition > 0 {
		group := e.tokens[tokenIdx].repetitionGroup
		state := frame.repeats[group]
		if state == nil || state.at != perf.at || state.remaining <= 0 {
			return fmt.Errorf("action node %s completed without its repetition barrier", perf.name())
		}
		state.remaining--
		state.live = slices.DeleteFunc(state.live, func(live *actionFrame) bool { return live == perf })
		// A repeated step whose succession crosses into a join or merge crosses
		// it per performance: each completing token carries on to the node and
		// performs it, the group standing until the last one completes.
		if state.remaining > 0 && !frame.graph.CrossesPerPerformance(perf.decl(), e.ctx.Semantics()) {
			e.tokens[tokenIdx].repetition = 0
			e.tokens[tokenIdx].repetitionGroup = 0
			return e.retireToken(tokenIdx)
		}
		if state.remaining == 0 {
			delete(frame.repeats, group)
		}
		e.tokens[tokenIdx].repetition = 0
		e.tokens[tokenIdx].repetitionGroup = 0
	}

	// Advance along every succession its guard, where it carries one, leaves enabled.
	successors, err := e.enabledSuccessions(frame, perf.at.ID)
	if err != nil {
		return err
	}

	// The flows out of this node carry what this performance produced to the
	// pins the nodes downstream read.
	if err := e.applyDataFlows(frame, frame.graph, perf.at.ID, perf, perf.data, perf.streamed, successors); err != nil {
		return err
	}

	// A node the flow leads no further from is where this flow ends: the action
	// inherits its `done` snapshot, so no succession to a final node is needed.
	return e.follow(tokenIdx, successors)
}

// triggerReady reports whether a change event's condition currently holds.
func (e *ActionExecutor) triggerReady(token *Token, accept lower.Accept) (bool, error) {
	if accept.Awaits.Kind != lower.TriggerChange {
		return true, nil
	}
	return e.triggerHolds(token, accept)
}

// triggerHolds reports whether the time or change event an accept waits for has
// happened. A change event holds when its condition does, which every step
// re-evaluates in the action's scope with its feature values over it — the same
// polling a state machine's change transitions use. A time event parks the token
// on the context's clock and holds once the clock has reached its instant.
func (e *ActionExecutor) triggerHolds(token *Token, accept lower.Accept) (bool, error) {
	frame := token.frame
	switch kind := accept.Awaits.Kind; kind {
	case lower.TriggerChange:
		ec := e.evalContextFor(frame, frame.graph.Scope).reading(frame.graph.Exprs)
		defer ec.beginStep()()
		return e.ctx.guardUnderStatementOrders(treeOf(frame.graph.Exprs, accept.TriggerExprID), e.stepCount+1, frame.graph.Scope, func() (bool, error) {
			result, err := ec.evalPayload(accept.TriggerExprID)
			if err != nil {
				return false, fmt.Errorf("eval accept condition: %w", err)
			}
			result = soleElement(result)
			if result.Kind != ValConst || result.Const.Kind != semantics.ValBool {
				return false, fmt.Errorf("%w: accept when: condition must evaluate to boolean, got %v", ErrTypeMismatch, result.Kind)
			}
			return result.Const.Bool, nil
		})
	case lower.TriggerAfter, lower.TriggerAt:
		if token.Wait != nil && token.Wait.Timed {
			return e.ctx.clock.now >= token.Wait.Due, nil
		}
		if err := e.ctx.judgeTimeTriggerType(frame.graph.Scope, treeOf(frame.graph.Exprs, accept.TriggerExprID), kind == lower.TriggerAt); err != nil {
			return false, err
		}
		ec := e.evalContextFor(frame, frame.graph.Scope).reading(frame.graph.Exprs)
		defer ec.beginStep()()
		val, err := ec.evalPayload(accept.TriggerExprID)
		if err != nil {
			return false, fmt.Errorf("eval %s: %w", accept.Awaits.Text, err)
		}
		due, err := e.ctx.dueInstant(kind == lower.TriggerAt, val, accept.Awaits.Text)
		if err != nil {
			return false, err
		}
		if due <= e.ctx.clock.now {
			return true, nil
		}
		if token.Wait == nil {
			e.recordTokenWait(token, accept.Awaits.Text)
		}
		token.Wait = &AcceptWait{
			ParamName: accept.ParamName,
			Trigger:   accept.Awaits.Text,
			Since:     e.stepCount + 1,
			Timed:     true,
			Due:       due,
		}
		return false, nil
	default:
		return false, fmt.Errorf("%s is not executed", accept.Awaits.Text)
	}
}

// timeWaits lists the tokens of perf's flow (the action's for nil) parked on
// the clock, in token-ID order.
func (e *ActionExecutor) timeWaits(perf *actionFrame) []Token {
	var waiting []Token
	for _, token := range e.tokens {
		if token.Wait != nil && token.Wait.Timed && token.inFlowOf(perf) {
			waiting = append(waiting, token)
		}
	}
	sort.Slice(waiting, func(i, j int) bool { return waiting[i].ID < waiting[j].ID })
	return waiting
}

// hasDueTimeWait reports whether a token of perf's flow (the action's for nil)
// parked on the clock can proceed now.
func (e *ActionExecutor) hasDueTimeWait(perf *actionFrame) bool {
	for _, token := range e.timeWaits(perf) {
		if token.Wait.Due <= e.ctx.clock.now {
			return true
		}
	}
	return false
}

// NextWait returns the instant the earliest token parked on the clock proceeds
// at, false when none is; one already due is not a wait.
func (e *ActionExecutor) NextWait() (float64, bool) {
	waits := e.visibleWaits()
	if len(waits) == 0 {
		return 0, false
	}
	return waits[0].Due, true
}

// describeTimeWaits describes the tokens parked on the clock, in token-ID order, then
// those of the executors the paused work of its tokens waits on.
func (e *ActionExecutor) describeTimeWaits() []string {
	waits := e.timeWaits(nil)
	out := make([]string, 0, len(waits))
	for _, token := range waits {
		out = append(out, token.Wait.String())
	}
	for _, held := range e.pausedWaiters() {
		for _, wait := range held.clockWaits() {
			out = append(out, wait.What())
		}
	}
	return out
}

// visibleWaits lists, in due order, the waits on the clock not yet due that hold this
// action: its own, and those of the actions the paused work of its tokens performs.
func (e *ActionExecutor) visibleWaits() []ClockWait {
	return notYetDue(e.visibleArmedWaits(), e.ctx.clock.now)
}

// visibleArmedWaits lists, due or not, the waits that hold this action, earliest first:
// its tokens' and, through their paused work, those of the actions it performs and cases it runs.
func (e *ActionExecutor) visibleArmedWaits() []ClockWait {
	waits := e.tokenWaits()
	for _, w := range e.pausedWaiters() {
		waits = append(waits, w.visibleArmedWaits()...)
	}
	slices.SortStableFunc(waits, func(a, b ClockWait) int { return cmp.Compare(a.Due, b.Due) })
	return waits
}

// pausedWaiters lists the executors the paused work of this action's tokens waits
// on (performing an action for it, or the flow of a case it runs), in token-ID order.
func (e *ActionExecutor) pausedWaiters() []clockWaiter {
	var waiters []clockWaiter
	for _, token := range e.tokensByID() {
		if w := token.pausedWaiter(e); w != nil {
			waiters = append(waiters, w)
		}
	}
	return waiters
}

// hostedFlows lists the flows of the cases the paused work of this action's tokens
// runs, in token-ID order; the action lists their waits to the clock as its own.
func (e *ActionExecutor) hostedFlows() []*ActionExecutor {
	var flows []*ActionExecutor
	for _, token := range e.tokensByID() {
		if flow := token.hostedFlow(e); flow != nil {
			flows = append(flows, flow)
		}
	}
	return flows
}

func (e *ActionExecutor) tokensByID() []Token {
	return slices.SortedFunc(slices.Values(e.tokens), func(a, b Token) int { return cmp.Compare(a.ID, b.ID) })
}

// dueLabel names the executor in a due-order choice.
func (e *ActionExecutor) dueLabel() string {
	return actionLabelPrefix + SymbolText(e.action) + performerSuffix(e.self)
}

// clockWaits lists the tokens parked on the clock for an instant it has not
// reached; an action performed for a paused body lists its own.
func (e *ActionExecutor) clockWaits() []ClockWait {
	return notYetDue(e.armedWaits(), e.ctx.clock.now)
}

// armedWaits lists the waits this action holds on the clock, due or not, earliest
// first: its tokens parked there and, as its own, those of the cases its paused work
// runs; an action performed for a paused body lists its own to the clock.
func (e *ActionExecutor) armedWaits() []ClockWait {
	waits := e.tokenWaits()
	for _, flow := range e.hostedFlows() {
		waits = append(waits, flow.armedWaits()...)
	}
	slices.SortStableFunc(waits, func(a, b ClockWait) int { return cmp.Compare(a.Due, b.Due) })
	return waits
}

// tokenWaits lists the action's tokens parked on the clock, due or not, in token-ID order.
func (e *ActionExecutor) tokenWaits() []ClockWait {
	var waits []ClockWait
	for _, token := range e.timeWaits(nil) {
		waits = append(waits, ClockWait{Due: token.Wait.Due, holder: e, what: token.Wait})
	}
	return waits
}

// dueWork reports a token that can move at this instant (not parked, nor paused on
// the clock or for a message, not held at a join, due, or with a message in flight)
// in the flow awaiting the clock, else the action's.
func (e *ActionExecutor) dueWork() bool {
	if e.released || (e.state != StateRunning && e.state != StateWaiting) {
		return false
	}
	if e.awaitsSource() {
		return false
	}
	for _, token := range e.tokens {
		if token.Wait == nil && !token.pausedOnClock() && !token.pausedOnMessage() && !token.pausedOnChange() &&
			!e.heldAtSync(token) && token.inFlowOf(e.awaiting) {
			return true
		}
	}
	return e.dueNow(e.awaiting)
}

// heldAtSync reports a token held at a synchronizing node for a succession into
// it no token has arrived over yet: it cannot move until the arrival does.
func (e *ActionExecutor) heldAtSync(t Token) bool {
	consumed, held := e.arrivals(t)
	return held && consumed == nil
}

// watchesChange reports a token parked at an `accept when`, which data written
// outside the action can let proceed.
func (e *ActionExecutor) watchesChange() bool {
	return e.watchesChangeIn(nil, make(map[waitTarget]bool))
}

func (e *ActionExecutor) watchesChangeIn(perf *actionFrame, seen map[waitTarget]bool) bool {
	if e.released || (e.state != StateRunning && e.state != StateWaiting) {
		return false
	}
	target := waitTarget{exec: e, perf: perf}
	if seen[target] {
		return false
	}
	seen[target] = true
	for _, token := range e.tokens {
		if !token.inFlowOf(perf) {
			continue
		}
		if token.Wait != nil && token.Wait.Trigger != "" && !token.Wait.Timed {
			return true
		}
		if token.body != nil && token.body.paused.onWait && token.body.paused.wait.watchesChange(seen) {
			return true
		}
	}
	return false
}

// runDue runs the action to quiescence at the current instant; the steps it takes
// count against the drive's budget together with those already taken.
func (e *ActionExecutor) runDue(progress *dueProgress) (bool, error) {
	return e.runDueSteps(progress, false)
}

// runMove is runDue stopping after one step.
func (e *ActionExecutor) runMove(progress *dueProgress) (bool, error) {
	return e.runDueSteps(progress, true)
}

func (e *ActionExecutor) runDueSteps(progress *dueProgress, single bool) (bool, error) {
	before, positions, taken := e.stepCount, e.tokenPositions(), e.dynamicsSteps()
	e.stepsSpent = progress.steps
	err := e.runSteps(true, single)
	e.stepsSpent = 0
	progress.steps += int64(e.stepCount - before)
	return e.state != StateWaiting || !maps.Equal(positions, e.tokenPositions()) || e.dynamicsSteps() != taken, err
}

// tokenPositions maps each token to where it stands, for telling a step that
// got somewhere from one that only found every token still parked.
func (e *ActionExecutor) tokenPositions() map[int64]NodeRef {
	positions := make(map[int64]NodeRef, len(e.tokens))
	for _, token := range e.tokens {
		positions[token.ID] = token.Location
	}
	return positions
}

func (e *ActionExecutor) finished() bool { return e.released || e.state.Ended() }
func (e *ActionExecutor) running() bool  { return e.inRun || e.held }

// performerSuffix names the object performing a behavior, nothing for none.
func performerSuffix(self *Instance) string {
	if self == nil {
		return ""
	}
	return fmt.Sprintf(" of object #%d", self.ID)
}

// stepStatementNode runs an action node member the author wrote as a statement
// and advances the token, which is what the node contributes to the flow: it
// runs the statements lowering recorded for it, then leaves for its successor.
func (e *ActionExecutor) stepStatementNode(tokenIdx int) error {
	token := e.tokens[tokenIdx]
	step := e.beginStatementStep(token.frame, token.Location.ID)
	return e.runBody(tokenIdx, &statementWork{exec: e, token: token.ID, frame: token.frame, node: token.Node(), step: step})
}

// beginStatementStep is a token's step of a statement node in frame: a transparent performance
// owning what the step's body performs, so a `terminate` there names the step's own.
func (e *ActionExecutor) beginStatementStep(frame *actionFrame, node program.NodeID) *actionFrame {
	scope := frame.graph.ScopeOf(node)
	if scope == nil {
		scope = frame.scope
	}
	return &actionFrame{
		at:          NodeRef{Graph: frame.graph, ID: node},
		flow:        frame.graph,
		scope:       scope,
		parent:      frame,
		connections: frame.connections,
		data:        make(map[string]Value),
		features:    make(map[string]ast.FeatureDirection),
		subactions:  make(map[NodeRef]*actionFrame),
		perfs:       &e.performances,
		run:         frame.run,
		began:       e.ctx.newActivation(),
		label:       frame.describe(),
		body:        true,
	}
}

// leaveStatementNode takes the token at tokenIdx on from node, retiring it where
// the flow leads no further, as for a nested action.
func (e *ActionExecutor) leaveStatementNode(tokenIdx int, frame *actionFrame, node program.NodeID) error {
	successors, err := e.enabledSuccessions(frame, node)
	if err != nil {
		return err
	}
	return e.follow(tokenIdx, successors)
}

// applyDataFlows moves what the completed performance produced along graph's flows out
// of sourceNode to the target pins; a source pin holding nothing is an error, not a no-op,
// unless the pin is declared admitting no value, when the flow carries nothing.
// A streaming flow from a pin in streamed carried its values as they were written;
// perf is the performance that produced, nil for a node performed in frame itself.
// A gated flow moves its value only when its succession is among taken.
func (e *performances) applyDataFlows(
	frame *actionFrame, graph *lower.ActionGraph, source program.NodeID, perf *actionFrame, produced map[string]Value, streamed map[string]bool,
	taken []lower.ActionEdge,
) error {
	for _, flow := range graph.FlowsOf(source) {
		if flow.Kind == lower.FlowStreaming && streamed[flow.SourcePin] {
			continue
		}
		if flow.Gated() && !slices.ContainsFunc(taken, func(edge lower.ActionEdge) bool { return edge.Carrying(flow) }) {
			continue
		}
		sourceData, ok := produced[flow.SourcePin]
		if !ok {
			if perf.admitsNoValueAt(flow.SourcePin) {
				continue
			}
			return fmt.Errorf(
				"%w: %s: %s produced no value at %s",
				errFlowSource, flowDescription(flow), NodeRef{Graph: graph, ID: source}.describe(), orAnyPin(flow.SourcePin),
			)
		}
		var err error
		if flow.Kind == lower.FlowStreaming {
			err = e.streamFlow(frame, graph, source, perf, flow, sourceData)
		} else {
			err = e.deliverFlow(frame, graph, flow, sourceData)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// checkFlowTarget refuses a flow into a constant or derived feature: the pin of
// the target it performs, else the frame's own feature it names.
func (e *performances) checkFlowTarget(frame *actionFrame, graph *lower.ActionGraph, flow lower.ObjectFlow) error {
	scope := frame.scope
	if graph.FormOf(flow.TargetID) == lower.FormUsage {
		scope = graph.ScopeOf(flow.TargetID)
	}
	return e.ctx.checkMutable(scope, func() string { return flowDescription(flow) }, flow.TargetPin)
}

// deliverFlow puts a flow's payload where its target reads it: at the pin of a
// target performing in a frame of its own, else in the flow's own features.
func (e *performances) deliverFlow(frame *actionFrame, graph *lower.ActionGraph, flow lower.ObjectFlow, value Value) error {
	form := graph.FormOf(flow.TargetID)
	if form == lower.FormFork || form == lower.FormJoin || form == lower.FormMerge {
		return e.queueControlObject(frame, graph, flow, value)
	}
	if err := e.checkFlowTarget(frame, graph, flow); err != nil {
		return err
	}
	if form == lower.FormUsage {
		if err := e.deliver(frame, graph, graph.Provenance.Node(flow.TargetID), nil, flow.TargetPin, value); err != nil {
			return fmt.Errorf("%s: %w", flowDescription(flow), err)
		}
		return nil
	}
	return e.setFrameFeature(frame, flow.TargetPin, value)
}

// flowDescription names a data flow for a diagnostic: its kind and its own name when it
// was declared with one, and the pins it joins otherwise.
func flowDescription(flow lower.ObjectFlow) string {
	if flow.Name != "" {
		return flow.Kind.String() + " " + flow.Name
	}
	return fmt.Sprintf(
		flow.Kind.String()+" from %s to %s",
		orAnyPin(flow.SourcePin), orAnyPin(flow.TargetPin),
	)
}

// orAnyPin names a pin an end left implicit.
func orAnyPin(pin string) string {
	if pin == "" {
		return "its output"
	}
	return pin
}

//go:noinline
func describeNode(graph *lower.ActionGraph, node ast.Node) string {
	// Names a node for a diagnostic by its origin (`node a`, else `the if action`); kept out
	// of line because inlined into every error path it cost 17 KB of the wasm size budget.
	if graph == nil {
		return program.Origin{}.String()
	}
	return graph.OriginOf(node).String()
}

// --- Public accessor methods for REPL debugging ---

// Tokens returns a copy of active tokens.
func (e *ActionExecutor) Tokens() []Token {
	tokens := make([]Token, len(e.tokens))
	copy(tokens, e.tokens)
	return tokens
}

// Traversal is one succession a token took: which token, the edge, and the
// nested action nodes whose own flows it was running in (see Token.Within).
type Traversal struct {
	Token int64
	Edge  lower.ActionEdge
	// Flow is the graph Edge is a succession of, which its ids are read in.
	Flow   *lower.ActionGraph
	Within []NodeRef
}

// cloneTraversals copies ts, each path with it, so neither copy can alias the other.
func cloneTraversals(ts []Traversal) []Traversal {
	if ts == nil {
		return nil
	}
	out := make([]Traversal, len(ts))
	for i, t := range ts {
		out[i] = Traversal{Token: t.Token, Edge: t.Edge, Flow: t.Flow, Within: slices.Clone(t.Within)}
	}
	return out
}

// KeepTraversals has the run keep the successions its tokens take until
// TraversalsSince releases them, for a debugger; off (the default), it keeps none.
func (e *ActionExecutor) KeepTraversals(keep bool) {
	e.keepTraversals = keep
	if !keep {
		e.releaseTraversals(len(e.traversals))
	}
}

// Traversals returns the successions kept, in order: a fork's branches as the
// tokens they spawned, a join as the one token that passes on.
func (e *ActionExecutor) Traversals() []Traversal {
	return cloneTraversals(e.traversals)
}

// TraversalCount counts the successions taken so far, released ones included: a
// mark to read what a later step took from.
func (e *ActionExecutor) TraversalCount() int { return e.traversalBase + len(e.traversals) }

// TraversalsSince returns the kept successions taken since mark, a TraversalCount
// read earlier, and releases those before it: the run keeps only from the last mark.
func (e *ActionExecutor) TraversalsSince(mark int) []Traversal {
	e.releaseTraversals(mark - e.traversalBase)
	if len(e.traversals) == 0 {
		return nil
	}
	return cloneTraversals(e.traversals)
}

// releaseTraversals forgets the oldest n kept successions, still counting them.
func (e *ActionExecutor) releaseTraversals(n int) {
	n = min(n, len(e.traversals))
	if n <= 0 {
		return
	}
	kept := copy(e.traversals, e.traversals[n:])
	clear(e.traversals[kept:])
	e.traversals, e.traversalBase = e.traversals[:kept], e.traversalBase+n
}

// noteTraversal counts a succession token took, keeping it when asked to.
func (e *ActionExecutor) noteTraversal(token *Token, edge lower.ActionEdge) {
	if !e.keepTraversals {
		e.traversalBase++
		return
	}
	e.traversals = append(e.traversals, Traversal{Token: token.ID, Edge: edge, Flow: token.Location.Graph, Within: token.Within()})
}

// move travels token along edge, recording the traversal.
func (e *ActionExecutor) move(token *Token, edge lower.ActionEdge) {
	token.travel(edge, e.sweep)
	e.noteTraversal(token, edge)
	e.recordTokenAt(token, &edge)
}

// State returns current execution state.
func (e *ActionExecutor) State() ExecutionState {
	return e.state
}

// Results returns the values the action's features hold, under `node.pin` those of
// each nested non-repeated node's latest performance and under `part.attribute` what the one
// object each of its own parts denotes holds; a performed usage's mirror its occurrence.
func (e *ActionExecutor) Results() map[string]Value {
	results, _ := e.ResultsWithError()
	return results
}

// ResultsWithError returns the values the action's features hold and the first binding
// derivation error; a feature whose binding fails to derive is omitted.
func (e *ActionExecutor) ResultsWithError() (map[string]Value, error) {
	// A binding derived to answer is a read of the run the action moved in (the
	// clock's under an advance): deriving it under another would lose its marks.
	if e.driven.under != nil {
		defer e.ctx.enterRun(e.driven.under)()
	}
	results := make(map[string]Value, len(e.root.data))
	err := e.root.collect("", results)
	if e.occurrence != nil {
		for _, attr := range e.features {
			fv, featureErr := e.occurrence.GetFeatureValue(e.ctx, attr.Name)
			if featureErr != nil {
				continue
			}
			if value := fv.HeldValue(); value.Kind != ValInvalid {
				results[attr.Name] = value
			}
		}
	}
	e.collectPartsHeld(results)
	e.reportAsDeclared(results)
	return results, err
}

// reportAsDeclared marks the quantities the action's own features hold as reported under
// the types those features declare, which a default or a binding does not hold them as.
func (e *ActionExecutor) reportAsDeclared(results map[string]Value) {
	if e.ctx.unitSystem == semantics.UnitSystemNone {
		return
	}
	for _, attr := range e.features {
		value, held := results[attr.Name]
		if !held {
			continue
		}
		scope := attr.Scope
		if scope == nil {
			scope = e.graph.Scope
		}
		if sym, ok := resolve.FeatureSymbolInScope(scope, []string{attr.Name}); ok {
			results[attr.Name] = e.ctx.reportAsDeclared(value, e.ctx.extractType(sym))
		}
	}
}

// collectPartsHeld adds the attributes held by the object each part or item usage the
// action declares denotes, keyed `part.attribute`. A usage denotes one object for the
// context, which every activation reads; one never denoted, or of several, is left out.
func (e *ActionExecutor) collectPartsHeld(into map[string]Value) {
	if e.action == nil || e.action.Scope == nil {
		return
	}
	for _, sym := range e.action.Scope.Members() {
		if !sym.Named() || (sym.Kind != symbols.SymbolPartUsage && sym.Kind != symbols.SymbolItemUsage) {
			continue
		}
		objects, live := e.ctx.liveOccurrences(sym)
		if !live || len(objects) != 1 {
			continue
		}
		// The object a performance denotes is the run's: what it holds is read as held.
		objects[0].explicit = true
		for name, value := range e.ctx.attributesHeld(objects[0]) {
			into[sym.Name+"."+name] = value
		}
	}
}

// Data returns the live feature space of the action's own performance; a nested
// node's features live in its own performance and are reported by Results.
func (e *ActionExecutor) Data() map[string]Value {
	return e.root.data
}

// Held is a copy of what a performance holds at one moment: its features and their
// values by the names it keys them by, and the attributes of the object it performs on.
type Held struct {
	features  []lower.Attribute
	data      map[string]Value
	aliases   map[string]string
	performer map[*symbols.Symbol]performerValue
	// members are the features the performing object holds, by name.
	members map[string]*symbols.Symbol
	// stated are the satisfactions the performing object's types state of it.
	stated map[*symbols.Symbol]bool
	// subsetting names, for a feature of the performing object, one it subsets or is subset by.
	subsetting map[string]string
	// runs is the feature of the performing object the action's run is a value of, which the
	// object does not perform (see ownedRun); nil for none.
	runs *symbols.Symbol
	// denoted is the usage whose object the performing object is, nil for none.
	denoted *symbols.Symbol
}

// performerValue is what the performing object holds for one of its attributes.
type performerValue struct {
	value Value
	held  bool
	// feature is the feature of the object the value belongs to.
	feature *symbols.Symbol
	// binding is the expression a `=` binding values the attribute by, in scope.
	binding *lower.ExprEntry
	scope   *symbols.Scope
	// connected marks an attribute a binding connector of the object ends at.
	connected bool
	// readOnly marks one declared constant or derived, which a write to is refused.
	readOnly bool
}

// Held copies what the action's own performance holds now.
func (e *ActionExecutor) Held() Held {
	return Held{
		features:   slices.Clone(e.features),
		data:       maps.Clone(e.root.data),
		aliases:    maps.Clone(e.root.aliases),
		performer:  e.performerHeld(),
		members:    e.performerMembers(),
		stated:     e.performerStated(),
		subsetting: e.performerSubsetting(),
		runs:       e.performerRuns(),
		denoted:    e.performerDenoted(),
	}
}

// performerDenoted is the usage whose object the performing object is, nil for none.
func (e *ActionExecutor) performerDenoted() *symbols.Symbol {
	if e.self == nil || !e.ctx.denotesOccurrence(e.self) {
		return nil
	}
	return e.self.Type
}

// PerformerDenotes reports whether sym is the usage whose object the performing object is.
func (h Held) PerformerDenotes(sym *symbols.Symbol) bool {
	return sym != nil && h.denoted == sym
}

// performerRuns is the feature of the performing object this run is a value of, nil for none.
func (e *ActionExecutor) performerRuns() *symbols.Symbol {
	if e.self == nil {
		return nil
	}
	for _, run := range e.self.runs {
		if run.action == e {
			return run.feature.Feature.Symbol
		}
	}
	return nil
}

// PerformerRuns reports whether the action's run is a value of sym, a feature of the performing
// object it does not perform: what the run holds is what is read through that feature.
func (h Held) PerformerRuns(sym *symbols.Symbol) bool {
	return sym != nil && h.runs == sym
}

// performerMembers names each feature the performing object holds; nil without one.
func (e *ActionExecutor) performerMembers() map[string]*symbols.Symbol {
	if e.self == nil {
		return nil
	}
	members := make(map[string]*symbols.Symbol, len(e.self.FeatureValues))
	for name, fv := range e.self.FeatureValues {
		if of := fv.Feature; of != nil && of.Symbol != nil {
			members[name] = of.Symbol
		}
	}
	return members
}

// performerHeld reads each attribute of the performing object as an outcome reports
// it, a default derived when not yet read; nil without a performing object.
func (e *ActionExecutor) performerHeld() map[*symbols.Symbol]performerValue {
	if e.self == nil {
		return nil
	}
	values := e.ctx.attributesHeld(e.self)
	held := make(map[*symbols.Symbol]performerValue)
	for name, fv := range e.self.FeatureValues {
		if of := fv.Feature; of != nil && of.Symbol != nil && of.Symbol.Kind.IsAttributeLike() {
			value, ok := values[name]
			pv := performerValue{value: value, held: ok, connected: len(e.ctx.bindingsOf(e.self, name)) > 0,
				readOnly: e.ctx.model.semantics.FeatureReadOnly(of.Symbol).Kind != semantics.Writable}
			if of.DefaultValueID != 0 && of.Binds() {
				pv.binding, pv.scope = e.ctx.ExprEntry(of.DefaultValueID), of.DefaultScope()
			}
			pv.feature = of.Symbol
			held[of.Symbol] = pv
			// A behavior of a general type names the feature this one redefines.
			for _, redefined := range e.ctx.model.semantics.AllRedefinedFeatures(of.Symbol) {
				if _, own := held[redefined]; !own {
					held[redefined] = pv
				}
			}
		}
	}
	return held
}

// PerformerValue is the value the performing object holds for its attribute sym:
// owned reports whether sym is one of its attributes, held whether it holds a value.
func (h Held) PerformerValue(sym *symbols.Symbol) (value Value, held, owned bool) {
	v, owned := h.performer[sym]
	return v.value, v.held, owned
}

// performerStated marks each satisfaction the performing object's types state of it.
func (e *ActionExecutor) performerStated() map[*symbols.Symbol]bool {
	stated := make(map[*symbols.Symbol]bool)
	for _, a := range e.ctx.assertedOf(e.self) {
		stated[a.Symbol] = true
	}
	return stated
}

// performerSubsetting pairs each feature of the performing object that declares a subsetting
// of another it holds with that feature, in both directions (KerML 1.1 §7.3.4.4).
func (e *ActionExecutor) performerSubsetting() map[string]string {
	if e.self == nil {
		return nil
	}
	names := slices.Sorted(maps.Keys(e.self.FeatureValues))
	subsetting := make(map[string]string)
	for _, typ := range e.self.types() {
		for _, name := range names {
			of := e.self.FeatureValues[name].Feature
			if of == nil || of.Symbol == nil {
				continue
			}
			for _, subsetted := range e.ctx.declaredSubsettedNames(of.Symbol, typ) {
				if _, held := e.self.FeatureValues[subsetted]; !held || subsetted == name {
					continue
				}
				if _, known := subsetting[name]; !known {
					subsetting[name] = subsetted
				}
				if _, known := subsetting[subsetted]; !known {
					subsetting[subsetted] = name
				}
			}
		}
	}
	return subsetting
}

// PerformerSubsetting is the feature of the performing object that the one named name
// subsets or is subset by, "" for none.
func (h Held) PerformerSubsetting(name string) string {
	return h.subsetting[name]
}

// PerformerStates reports whether a type of the performing object states the satisfaction sym.
func (h Held) PerformerStates(sym *symbols.Symbol) bool {
	return h.stated[sym]
}

// PerformerFeature is the feature the performing object holds for sym, which is that
// feature or one it redefines; sym itself when the object holds none for it.
func (h Held) PerformerFeature(sym *symbols.Symbol) *symbols.Symbol {
	if v, ok := h.performer[sym]; ok {
		return v.feature
	}
	return sym
}

// PerformerMember is the feature the performing object holds under name, nil for none.
func (h Held) PerformerMember(name string) *symbols.Symbol {
	return h.members[name]
}

// PerformerBinding is the expression binding the performing object's attribute sym
// (`twice = n * 2`), with the scope it is written in; nil for one holding a value.
func (h Held) PerformerBinding(sym *symbols.Symbol) (*lower.ExprEntry, *symbols.Scope) {
	v := h.performer[sym]
	return v.binding, v.scope
}

// PerformerConnected reports a binding connector of the performing object ending at
// its attribute sym (`bind a = b`), which holds the attribute equal to the other end.
func (h Held) PerformerConnected(sym *symbols.Symbol) bool {
	return h.performer[sym].connected
}

// PerformerReadOnly reports the performing object's attribute sym as constant or
// derived there, so that the run refuses a write to it.
func (h Held) PerformerReadOnly(sym *symbols.Symbol) bool {
	return h.performer[sym].readOnly
}

// Features are the attributes and parameters the performance holds, the graph's
// own then the inherited ones it does not redefine, as the run initializes them.
func (h Held) Features() []lower.Attribute {
	return h.features
}

// Value is the value held under name: its redefinition's when name is redefined.
func (h Held) Value(name string) (Value, bool) {
	v, ok := h.data[program.Canonical(h.aliases, name)]
	return v, ok
}

// Unbound lists the inputs the performance holds no value for: the features it
// reads rather than writes back, declared with no default and bound by nothing.
// One marked Optional may also hold no value at all, which the run reads as the
// empty sequence, so absence is among the states it ranges over.
func (h Held) Unbound() []lower.Attribute {
	var unbound []lower.Attribute
	for _, attr := range h.features {
		if attr.Output() || attr.Valued() {
			continue
		}
		if _, bound := h.Value(attr.Name); !bound {
			unbound = append(unbound, attr)
		}
	}
	return unbound
}

// SetBreakpoint adds a breakpoint at the given node name.
func (e *ActionExecutor) SetBreakpoint(nodeName string) {
	e.breakpoints[nodeName] = true
}

// Breakpoints lists the node names breakpoints are set at, sorted.
func (e *ActionExecutor) Breakpoints() []string {
	names := make([]string, 0, len(e.breakpoints))
	for name := range e.breakpoints {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// ReplaceBreakpointsAt makes bps the breakpoints set by identity, named or not, one
// occurrence of a node each: a debugger holding the graph (Graph, Token.Within) sets
// breakpoints this way. A stop already made at one kept stands, so a resumed run
// passes it; one removed stops again once re-set.
func (e *ActionExecutor) ReplaceBreakpointsAt(bps []NodeBreakpoint) {
	e.breakpointNodes = e.breakpointNodes[:0]
	for _, bp := range bps {
		if bp.Node != (NodeRef{}) {
			e.breakpointNodes = append(e.breakpointNodes, NodeBreakpoint{Within: slices.Clone(bp.Within), Node: bp.Node})
		}
	}
	for visit := range e.firedBreakpoints {
		if tok, ok := e.tokenByID(visit.token); !ok || e.breakpointNameOf(tok.Within(), visit.node) == "" {
			delete(e.firedBreakpoints, visit)
		}
	}
	e.forgetBodyStopsRemoved()
}

// ClearBreakpoints removes all breakpoints.
func (e *ActionExecutor) ClearBreakpoints() {
	e.breakpoints = make(map[string]bool)
	e.breakpointNodes = nil
	e.firedBreakpoints = make(map[breakpointVisit]bool)
	e.forgetBodyStopsRemoved()
}

// forgetBodyStopsRemoved has each body stopped at a breakpoint no longer set look
// again when resumed, as firedBreakpoints forgets a token's stop at one removed.
func (e *ActionExecutor) forgetBodyStopsRemoved() {
	for _, token := range e.tokens {
		run := token.body
		if run == nil || run.paused.onWait || len(run.cursor) == 0 {
			continue
		}
		f, ok := run.cursor[0].(*performFrame)
		if !ok || !f.stoppedAtBreakpoint() {
			continue
		}
		if at := run.paused.breakpoint.at; e.breakpointNameOf(at.Within, at.Node) == "" {
			f.recheck = true
		}
	}
}

// trace returns the recorder this executor's context is attached to, so turning
// reporting on or off reaches an execution already under way.
func (e *ActionExecutor) trace() *TraceRecorder {
	return e.ctx.trace
}

// traceOrigin is the origin the executor's records carry: the clock now, the
// performer and the action performed.
func (e *ActionExecutor) traceOrigin() TraceOrigin {
	return TraceOrigin{At: e.ctx.clock.now, Object: e.self, Behavior: e.action}
}

// recordTokenAt records token arriving where it is, over edge where it followed one.
func (e *ActionExecutor) recordTokenAt(token *Token, edge *lower.ActionEdge) {
	tr := e.trace()
	if tr == nil {
		return
	}
	from := ""
	if edge != nil {
		from = token.Location.Graph.TraceLabel(edge.SourceID)
	}
	tr.recordTokenStep(e.traceOrigin(), token.ID, e.stepCount+1, from, token.label())
}

// recordTokenWait records token parking where it is for awaited.
func (e *ActionExecutor) recordTokenWait(token *Token, awaited string) {
	if tr := e.trace(); tr != nil {
		tr.recordTokenWait(e.traceOrigin(), token.ID, e.stepCount+1, token.label(), awaited)
	}
}

// recordDecide records token resolving the decision among successors, taking the one at pick.
func (e *ActionExecutor) recordDecide(token *Token, successors []lower.ActionEdge, pick int) {
	tr := e.trace()
	if tr == nil {
		return
	}
	alternatives := make([]string, len(successors))
	for i := range successors {
		alternatives[i] = branchName(e.graphOf(token.frame), successors, i)
	}
	tr.recordDecide(e.traceOrigin(), token.ID, e.stepCount+1, token.label(), alternatives, branchName(e.graphOf(token.frame), successors, pick))
}

// SetTrace sets the trace recorder for this executor and the context it
// evaluates in.
func (e *ActionExecutor) SetTrace(trace *TraceRecorder) {
	e.ctx.SetTrace(trace)
}

// ActionSymbol returns the action being executed.
func (e *ActionExecutor) ActionSymbol() *symbols.Symbol {
	return e.action
}

// Graph is the lowered flow the run performs, the one every step of it consumes.
func (e *ActionExecutor) Graph() *lower.ActionGraph {
	return e.graph
}

// Performer returns the object performing the action, nil for an action
// performed outside any object.
func (e *ActionExecutor) Performer() *Instance {
	return e.self
}
