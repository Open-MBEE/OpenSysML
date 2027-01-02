package runtime

import (
	"fmt"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// stateStmtHost runs the statements of a state machine behavior written as an
// inline action body: an assignment to a name the body does not declare reaches
// the machine's state data, and a send posts through the machine's connections.
// The behavior's execution is a performance whose nodes the body's blocks declare.
type stateStmtHost struct {
	exec     *StateExecutor
	behavior lower.StateBehavior
	// flow runs the token flow the body or one of its nodes states, as the
	// standalone action executor does; perfs are its performances.
	flow  *ActionExecutor
	perfs *performances
	// attrs are the attributes of the state the behavior belongs to and of the
	// states enclosing it, innermost first.
	attrs []frame
	// firing is the transition the behavior reads as being taken: the one under way
	// for an entry, exit or effect, the one that entered the state for a do behavior.
	firing *firing
	// terminated: the run ended by a `terminate` of the behavior's own performance.
	terminated bool
}

// executeBehaviors runs behaviors in order, each to its end at the instant. One a
// `terminate` ends takes the rest of its block with it; the others run as written.
func (e *StateExecutor) executeBehaviors(behaviors []lower.StateBehavior) error {
	var ended []program.BehaviorID
	for _, behavior := range behaviors {
		if e.endedBefore(ended, behavior) {
			continue
		}
		terminated, err := e.executeBehavior(behavior)
		if err != nil {
			return err
		}
		if terminated {
			ended = append(ended, behavior.StepOf)
		}
	}
	return nil
}

// executeBehavior runs one behavior to its end at the instant it is triggered (one
// waiting on the clock is an error; a do behavior runs as a doRun instead) and
// reports a run a `terminate` of the behavior's own performance ended.
func (e *StateExecutor) executeBehavior(behavior lower.StateBehavior) (bool, error) {
	if err := e.validateBehaviorMultiplicity(behavior); err != nil {
		return false, err
	}
	if len(behavior.Body) == 0 {
		return false, nil
	}
	host := e.behaviorHost(behavior, e.currentFiring())
	defer e.ctx.holdClock(host.describe())()
	if err := host.runBehavior(); err != nil {
		return false, err
	}
	return host.terminated, nil
}

// executeEntryBehaviors runs a state's entry behaviors at the instant of entry until one
// waits for a message: that run, paused, and the behaviors after it are the entry's remainder.
func (e *StateExecutor) executeEntryBehaviors(state program.StateID, behaviors []lower.StateBehavior) (*doRun, []lower.StateBehavior, error) {
	if len(behaviors) == 0 {
		return nil, nil, nil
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
	var ended []program.BehaviorID
	for i, behavior := range behaviors {
		if e.endedBefore(ended, behavior) {
			continue
		}
		run, terminated, err := e.executeEntryBehavior(behavior)
		if err != nil {
			return nil, nil, err
		}
		if run != nil {
			return run, behaviors[i+1:], nil
		}
		if terminated {
			ended = append(ended, behavior.StepOf)
		}
	}
	return nil, nil, nil
}

// executeEntryBehavior runs one entry behavior at the instant to its end (reporting a run
// its own `terminate` ended) or to where its flow waits for a message, returning the paused run.
func (e *StateExecutor) executeEntryBehavior(behavior lower.StateBehavior) (*doRun, bool, error) {
	if err := e.validateBehaviorMultiplicity(behavior); err != nil {
		return nil, false, err
	}
	if len(behavior.Body) == 0 {
		return nil, false, nil
	}
	host := e.behaviorHost(behavior, e.currentFiring())
	defer e.ctx.holdClock(host.describe())()
	oneMove := e.ctx.scheduling().oneMove()
	run := &bodyRun{work: host, awaitsMessages: true, steps: oneMove, holdsClock: true}
	for {
		pause, paused := run.resume(e.ctx)
		if !paused {
			return nil, host.terminated, run.err
		}
		if pause.onWait && pause.wait.onMessage {
			// From here on the remainder runs in the do rounds, as a do behavior does.
			run.yields, run.nodesYield, run.guards, run.holdsClock = true, true, oneMove, false
			return &doRun{host: host, body: run}, false, nil
		}
		if !pause.tokenStep {
			return nil, false, errPaused
		}
	}
}

func (h *stateStmtHost) runBehavior() error {
	if !h.exec.ctx.scheduling().oneMove() {
		return h.run()
	}
	run := &bodyRun{work: h, steps: true, holdsClock: true}
	for {
		pause, paused := run.resume(h.exec.ctx)
		if !paused {
			return run.err
		}
		if !pause.tokenStep {
			return errPaused
		}
	}
}

func (e *StateExecutor) validateBehaviorMultiplicity(behavior lower.StateBehavior) error {
	// Only a usage states or inherits a multiplicity.
	graph, step := behavior.Step()
	if graph.HasStepMultiplicityOf(step, e.ctx.Semantics()) {
		count, err := graph.StepCountOf(step, e.ctx.Semantics())
		if err != nil {
			return fmt.Errorf("%w: %w", errActionStepMultiplicity, err)
		}
		if count != 1 {
			return fmt.Errorf("%w: %w", errActionStepMultiplicity, graph.StepErrorOf(
				step, e.ctx.Semantics(), lower.StepMultiplicityUnsupportedCode,
				"the state entry, do, and exit performances have multiplicity [1]", nil))
		}
	}
	return nil
}

// endedBefore reports whether a `terminate` ended behavior's block already: the
// behavior then ends before it begins, which the trace records.
func (e *StateExecutor) endedBefore(ended []program.BehaviorID, behavior lower.StateBehavior) bool {
	if behavior.StepOf == 0 || !slices.Contains(ended, behavior.StepOf) {
		return false
	}
	if tr := e.trace(); tr != nil {
		tr.recordActionTerminatePending(describeBehavior(behavior), false)
	}
	return true
}

// behaviorHost prepares one execution of a behavior: its performance over the
// machine's data and the attributes of the states around it, within firing.
func (e *StateExecutor) behaviorHost(behavior lower.StateBehavior, firing *firing) *stateStmtHost {
	host := &stateStmtHost{exec: e, behavior: behavior, firing: firing}
	host.attrs = host.attrFrames()
	host.flow = &ActionExecutor{
		performances:     performances{ctx: e.ctx, self: e.self, root: host.rootFrame(host.attrs), owner: host, behavior: e.stateMachine, occurrence: e.occurrence, thisOccurrence: e.materializeOccurrence},
		action:           behaviorSymbol(behavior),
		state:            StateRunning,
		nextTokenID:      1,
		breakpoints:      make(map[string]bool),
		firedBreakpoints: make(map[breakpointVisit]bool),
	}
	host.flow.flow = host.flow
	host.flow.driven.exec = host.flow
	host.flow.driven.caller = &e.driven
	host.perfs = &host.flow.performances
	host.perfs.root.perfs = host.perfs
	return host
}

// currentFiring is the transition being taken with its payload copied, so a
// behavior performed or resumed after the firing still reads them.
func (e *StateExecutor) currentFiring() *firing {
	return e.firingOf(e.firingTrans)
}

// firingOf is the firing of t with the payload its trigger bound, copied from
// the machine's data as it stands; nil t is a firing of no transition.
func (e *StateExecutor) firingOf(t *lower.Transition) *firing {
	f := &firing{taken: t}
	if t != nil && len(t.Accepted) > 0 {
		f.payload = make(map[string]Value, len(t.Accepted))
		for _, name := range t.Accepted {
			if v, ok := e.stateData[name]; ok {
				f.payload[name] = v
			}
		}
	}
	return f
}

// dataFrame is the machine's data as the behavior reads it, within its firing. The
// frame runs the machine, so a member of the machine's behavior read by a qualified
// name — `Track::context` inside a behavior of a state of Track's — finds its value
// here.
func (h *stateStmtHost) dataFrame() frame {
	fr := h.exec.dataFrame()
	fr.firing = h.firing
	return fr
}

// attrFrames are the attributes of the states around the behavior, each written on
// the behavior's own path, so a write by feature answers to the attribute's declaration.
func (h *stateStmtHost) attrFrames() []frame {
	var frames []frame
	chain := h.exec.getParentChain(h.behavior.OwnerID)
	for i := len(chain) - 1; i >= 0; i-- {
		state := chain[i]
		fr, ok := h.exec.attrFrame(state)
		if !ok {
			continue
		}
		fr.write = func(_ frame, name string, value Value) error {
			_, err := h.assignStateAttributeFrom(state, name, value)
			return err
		}
		frames = append(frames, fr)
	}
	return frames
}

// run executes the behavior's statements; a do behavior's pause where they wait
// and are re-entered (perform).
func (h *stateStmtHost) run() error {
	_, err := h.exec.ctx.runStatements(func() *stmtEngine {
		engine := newStmtEngineOver(h.exec.ctx, h, h.dataFrame(), h.attrs)
		engine.env.perf = h.perfs.root
		return engine
	}, h.exec.graph.Exprs, h.behavior.Body)
	return h.ended(err)
}

// ended settles a run of the behavior that err ended: a terminate of the behavior's
// own performance is its end, dropping what its flow still ran and ending the
// performances nested in it; any other err is returned as is.
func (h *stateStmtHost) ended(err error) error {
	root := h.perfs.root
	if !terminates(err, root) {
		return err
	}
	if !root.inBody || len(h.flow.tokensIn(root)) > 0 {
		h.flow.dropTokensIn(root, 0)
	}
	endNested(root)
	root.live = 0
	h.flow.state = StateCompleted
	h.terminated = true
	if t := unwound(err); t != nil {
		return h.flow.endAlongside(t)
	}
	return nil
}

// endNested marks the performances nested in perf ended, perf itself kept.
func endNested(perf *actionFrame) {
	for _, sub := range perf.subactions {
		sub.ended, sub.live = true, 0
		endNested(sub)
	}
}

func (h *stateStmtHost) perform() error { return h.run() }

// clone is the host itself: what its run changes is the flow's, captured with it.
func (h *stateStmtHost) clone() bodyWork { return h }

// doRun is a do behavior under way as a body run: it yields after each statement
// of its body, and a wait on the clock or for a message in its flow pauses it
// there, to be resumed in a later round or ended when the state is exited, while
// the machine goes on around it.
type doRun struct {
	host *stateStmtHost
	body *bodyRun
	// mail is what the run's accepts read in place of the bus: the message the
	// machine is dispatching to it, none between dispatches.
	mail []Message
}

// newDoRun prepares a do behavior to run within the firing that entered its state,
// its first statement yet to be performed; nil for a behavior with no statement to run.
func (e *StateExecutor) newDoRun(behavior lower.StateBehavior, firing *firing) *doRun {
	if len(behavior.Body) == 0 {
		return nil
	}
	host := e.behaviorHost(behavior, firing)
	oneMove := e.ctx.scheduling().oneMove()
	body := &bodyRun{work: host, awaitsMessages: true, yields: true, steps: oneMove, guards: oneMove, nodesYield: true}
	return &doRun{host: host, body: body}
}

// resume lets the run go on to its next statement boundary or wait, or to its end.
func (run *doRun) resume(ctx *Context) (*doRun, error) {
	defer ctx.readingMail(&run.mail)()
	defer func() { run.mail = nil }()
	run.host.terminated = false
	for {
		pause, paused := run.body.resume(ctx)
		if !paused {
			return nil, run.body.err
		}
		if pause.tokenStep || pause.onWait || pause.yielded {
			return run, nil
		}
	}
}

// offer resumes the run with the message its machine dispatches to it, which the
// accept it is parked at takes; the run goes on to where it next waits.
func (run *doRun) offer(ctx *Context, m Message) (*doRun, error) {
	run.mail = []Message{m}
	return run.resume(ctx)
}

// resumable reports a run due to go on: one yielded between statements or between
// two moves of its flow, or one whose wait on the clock has ended; a run parked
// for a message stays until its machine dispatches one to it.
func (run *doRun) resumable(ctx *Context) bool {
	if run.body.paused.yielded || run.body.paused.tokenStep {
		return true
	}
	defer ctx.readingMail(&run.mail)()
	return !run.body.paused.wait.goesOn()
}

// end abandons the run for good: nothing of the behavior runs after it.
func (run *doRun) end(ctx *Context) {
	run.body.end(ctx)
}

// messageAcceptor is an executor a message in flight may let go on from an accept
// it is parked at.
type messageAcceptor interface {
	// acceptTaking lists the accepts parked for m, placed in the performance parked there.
	acceptTaking(m Message) ([]TakingAccept, error)
	// performanceName names the performance the accepts are placed in.
	performanceName() string
}

// acceptsMessage reports whether the run, paused at an accept of its flow or of
// the action it performs, would take m; a port failing to resolve is the error.
func (run *doRun) acceptsMessage(m Message) (bool, error) {
	if accepted, err := run.host.flow.acceptsMessage(m); err != nil || accepted {
		return accepted, err
	}
	if held := run.body.paused.wait.held; held != nil {
		return held.acceptsMessage(m)
	}
	return false, nil
}

// armedWaits lists the waits on the clock the run is paused on, due or not: its
// flow's, and those of the action it performs where that is what waits.
func (run *doRun) armedWaits() []ClockWait {
	waits := run.host.flow.armedWaits()
	if held := run.body.paused.wait.held; held != nil {
		waits = append(waits, held.armedWaits()...)
	}
	return waits
}

// visibleArmedWaits lists armedWaits and the waits of the actions performed, in
// turn, for the paused work of the flow and of the action performed.
func (run *doRun) visibleArmedWaits() []ClockWait {
	waits := run.host.flow.visibleArmedWaits()
	if held := run.body.paused.wait.held; held != nil {
		waits = append(waits, held.visibleArmedWaits()...)
	}
	return waits
}

// rootFrame is the performance of the behavior itself: it holds no feature of its
// own, and reads the machine's data and the enclosing states' attributes around it.
func (h *stateStmtHost) rootFrame(attrs []frame) *actionFrame {
	root := &actionFrame{
		scope:       h.behavior.Scope,
		connections: h.exec.graph.Connections,
		data:        make(map[string]Value),
		features:    make(map[string]ast.FeatureDirection),
		subactions:  make(map[NodeRef]*actionFrame),
		nodes:       blockNodeRefs(h.behavior.Body),
		label:       h.describe(),
		outer:       []frame{h.dataFrame()},
		run:         h.exec.ctx.newRun(),
	}
	if root.scope == nil {
		root.scope = h.exec.stateMachine.Scope
	}
	root.outer = append(root.outer, attrs...)
	return root
}

// behaviorSymbol is the symbol of the action a behavior's inline body declares,
// nil for a behavior written in another form.
func behaviorSymbol(behavior lower.StateBehavior) *symbols.Symbol {
	for _, stmt := range behavior.Body {
		block, ok := stmt.(lower.Block)
		if !ok || block.Scope == nil || block.Scope.Node() != block.Node {
			continue
		}
		return block.Scope.Owner()
	}
	return nil
}

func (h *stateStmtHost) describe() string { return describeBehavior(h.behavior) }

// describeBehavior names a behavior as the trace and errors report it.
func describeBehavior(behavior lower.StateBehavior) string {
	if behavior.Name != "" {
		return "state behavior " + behavior.Name
	}
	if behavior.Written != "" {
		return "state behavior " + behavior.Written
	}
	return "anonymous state behavior"
}

func (h *stateStmtHost) send(ec *EvalContext, s lower.Send) error {
	return h.exec.ctx.send(ec, h.exec.stateMachine.Scope, h.exec.graph.Connections, s, h.exec.self, h.exec.stateMachine)
}

// assignOuter writes a name the machine does not declare to the object
// exhibiting it, falling back to executor-local data.
func (h *stateStmtHost) assignOuter(env *stmtEnv, name string, value Value, s lower.Assign) error {
	name = h.exec.heldKey(h.behavior.OwnerID, s.Scope, name)
	if !h.writesMachine(s) {
		if written, err := h.assignStateAttribute(name, value); written || err != nil {
			return err
		}
	}
	if h.exec.declaresAttribute(name) {
		return h.exec.assignAttribute(name, value)
	}
	if written, err := assignPerformerFeature(h.exec.ctx, h.exec.self, s.Scope, name, s.Target, value); written || err != nil {
		return err
	}
	return storeBodyValue(h.exec.ctx, h, env, name, value, s)
}

func (h *stateStmtHost) assignData(env *stmtEnv, name string, value Value, s lower.Assign) error {
	name = h.exec.heldKey(h.behavior.OwnerID, s.Scope, name)
	if !h.writesMachine(s) {
		if written, err := h.assignStateAttribute(name, value); written || err != nil {
			return err
		}
	}
	if h.exec.declaresAttribute(name) {
		return h.exec.assignAttribute(name, value)
	}
	return storeBodyValue(h.exec.ctx, h, env, name, value, s)
}

// writesMachine reports whether the target as written is a feature the machine holds
// and no state around the behavior does, whatever attribute of a state takes its name.
func (h *stateStmtHost) writesMachine(s lower.Assign) bool {
	if s.Qualified {
		return false
	}
	target, ok := h.exec.ctx.writeTargetIn(s.Scope, s.Target)
	if !ok || target.feature == nil {
		return false
	}
	if _, held := h.exec.heldAttributes()[target.feature]; !held {
		return false
	}
	for _, ancestor := range h.exec.getParentChain(h.behavior.OwnerID) {
		if _, held := h.exec.stateAttrIndex[ancestor][target.feature]; held {
			return false
		}
	}
	return true
}

// assignChain writes the feature a chained target names on the object its chain
// reaches, which is the machine's state data for no chained target.
func (h *stateStmtHost) assignChain(ec *EvalContext, s lower.Assign, value Value) error {
	return assignThroughChain(ec, h.describe(), s, value)
}

// assignForeign writes a qualified target naming a feature outside the body's
// own run: an enclosing run's frame, else the performing object the qualifier types.
func (h *stateStmtHost) assignForeign(ec *EvalContext, s lower.Assign, value Value) error {
	return assignQualifiedForeign(ec, s, value, h.describe())
}

// assignStateAttribute writes an attribute owned by the state running this
// behavior, or by one enclosing it, and reports whether it did. The value
// answers to the attribute's declaration as every other write does.
func (h *stateStmtHost) assignStateAttribute(name string, value Value) (bool, error) {
	return h.assignStateAttributeFrom(h.behavior.OwnerID, name, value)
}

// assignStateAttributeFrom is assignStateAttribute for the attribute state, or a
// state enclosing it, owns.
func (h *stateStmtHost) assignStateAttributeFrom(state program.StateID, name string, value Value) (bool, error) {
	data, scope, cells, ok := h.exec.stateAttributeValues(state, name)
	if !ok {
		return false, nil
	}
	declared := name
	if h.exec.holdsShadowed() {
		for _, ancestor := range h.exec.getParentChain(state) {
			if _, held := h.exec.stateAttrs[ancestor]; held {
				_, declared = declarationHeldUnder(h.exec.stateAttrIndex[ancestor], scope, name)
				if declared != name {
					break
				}
			}
		}
	}
	if err := h.exec.ctx.checkNamedWriteAs(scope, h.describe, declared, &value); err != nil {
		return true, err
	}
	h.exec.ctx.writeBodyValue(cells, data, name, value)
	h.exec.ctx.noteStateDataWrite()
	return true, nil
}

// performer is the object exhibiting the machine this behavior belongs to.
func (h *stateStmtHost) performer() *Instance {
	return h.exec.self
}

// occurrence is the state performance this machine runs as: `this` in a body
// statement denotes it.
func (h *stateStmtHost) occurrence() *Instance {
	return h.exec.occurrence
}

// caseAssertions is nil: a state behavior is no step of a case's own flow.
func (h *stateStmtHost) caseAssertions() *caseAssertions { return nil }

// materializeOccurrence defers to the executor's.
func (h *stateStmtHost) materializeOccurrence() (*Instance, error) {
	return h.exec.materializeOccurrence()
}

// acceptReturn rejects a `return`: a state behavior computes no result.
// statementOrder is how stmts may be ordered where the schedule picks it: an inline
// body's statements are subactions of the behavior's performance no succession orders.
func (h *stateStmtHost) statementFootprint(at flowNode, stmts []lower.Statement, i int) lower.Footprint {
	return h.orderOf(at, stmts).Footprint(i)
}

func (h *stateStmtHost) statementOrder(at flowNode, stmts []lower.Statement) *lower.StatementOrder {
	if len(stmts) < 2 || !h.exec.ctx.scheduling().ordersStatements() || h.ordered(stmts) {
		return nil
	}
	return h.orderOf(at, stmts)
}

// orderOf is the order of stmts: statements of the flow node at where one runs in
// place, else of the behavior's body or a block within it.
func (h *stateStmtHost) orderOf(at flowNode, stmts []lower.Statement) *lower.StatementOrder {
	if at.graph != nil {
		return at.graph.InPlaceOrder(at.id, h.flow.graph, stmts)
	}
	return h.bodyOrder(stmts)
}

// bodyOrder is the order of stmts, statements of the behavior, which its machine holds.
func (h *stateStmtHost) bodyOrder(stmts []lower.Statement) *lower.StatementOrder {
	return h.exec.graph.BehaviorOrder(h.behavior, stmts)
}

// ordered reports whether stmts is the behavior's own body and that body runs in
// the order written (StateBehavior.Ordered); a block within it is ordered as any.
func (h *stateStmtHost) ordered(stmts []lower.Statement) bool {
	body := h.behavior.Body
	return h.behavior.Ordered && len(stmts) == len(body) && len(body) > 0 && &stmts[0] == &body[0]
}

func (h *stateStmtHost) orderStep() int { return 0 }

func (h *stateStmtHost) yieldsBetweenStatements() bool { return true }

func (h *stateStmtHost) acceptReturn(Value, lower.Return) error {
	return fmt.Errorf("%w: %s", errReturnOutsideCalc, h.describe())
}

// effect performs the action a `perform` names, or ends the performance a
// `terminate` names; every other effect a body may state has no execution in a
// state behavior.
func (h *stateStmtHost) effect(engine *stmtEngine, s lower.Effect) error {
	if s.Kind == lower.EffectTerminate {
		return h.perfs.terminate(engine, h.perfs.root, s)
	}
	if s.Kind == lower.EffectStart {
		if err := h.exec.ctx.startEffect(engine.evalIn(s.Scope), s, h.exec.self); err != nil {
			return fmt.Errorf("%s: %w", h.describe(), err)
		}
		return nil
	}
	if s.Kind == lower.EffectPerform {
		inv, ok := performedInvocation(s)
		if !ok {
			return fmt.Errorf("%s performs no action", h.describe())
		}
		return h.exec.invokeNested(inv)
	}
	return fmt.Errorf("%s: '%s' in a body is not executable", h.describe(), s.Kind)
}

// performNode performs a nested action of a block as a subperformance of the
// behavior's, in a frame of its own (performances.performNode).
func (h *stateStmtHost) performNode(engine *stmtEngine, graph *lower.ActionGraph, id program.NodeID) (stmtFlow, error) {
	return h.perfs.performNode(h.perfs.root, engine, graph, id)
}

func (h *stateStmtHost) around() *actionFrame { return h.perfs.root }

func (h *stateStmtHost) runBlockFlow(engine *stmtEngine, block lower.Block) (stmtFlow, error) {
	return h.perfs.performBlockFlow(h.perfs.root, engine, block)
}

// beginLoop begins a loop a body statement reaches as a performance of the behavior's.
func (h *stateStmtHost) beginLoop(stmt lower.Loop, within *Instance) (*Instance, error) {
	return h.perfs.beginLoopPerformance(h.perfs.root, stmt, within)
}

// runFlow runs the token flow an inline body states with its successions and
// control nodes, as the behavior's own performance: the body's attributes are
// the performance's, initialized as a standalone action's are.
func (h *stateStmtHost) runFlow(block lower.Block) (stmtFlow, error) {
	if resumingAt[*subflowFrame](h.exec.ctx) {
		return flowNext, h.flow.runSubflow(h.flow.root)
	}
	if err := lower.FlowStartError(block.Graph); err != nil {
		return flowNext, fmt.Errorf("%w: %s: no node starts the flow: %w",
			errInvalidActionFlow, h.describe(), err)
	}
	if err := validateSubflows(block.Graph); err != nil {
		return flowNext, fmt.Errorf("%s: %w", h.describe(), err)
	}
	h.flow.graph = block.Graph
	if err := h.flow.checkResultParameters(); err != nil {
		return flowNext, fmt.Errorf("%s: %w", h.describe(), err)
	}
	root := h.flow.root
	h.flow.features = h.flow.performanceFeatures()
	root.graph = block.Graph
	root.connections = block.Graph.Connections
	if block.Graph.Scope != nil {
		root.scope = block.Graph.Scope
	}
	h.flow.declareRootFeatures(root, h.flow.features)
	h.flow.registerRootBindings(root)
	h.flow.declareAcceptPayloads(root)
	if err := h.flow.initializeAttributes(); err != nil {
		return flowNext, fmt.Errorf("%s: %w", h.describe(), err)
	}
	return flowNext, h.flow.runSubflow(root)
}

// setFeature writes a feature the behavior's performance holds: an attribute of
// the body's flow, else what is around it.
func (h *stateStmtHost) setFeature(name string, value Value) error {
	if root := h.perfs.root; root.holds(name) {
		if err := h.exec.ctx.checkNamedWriteAs(root.scope, h.describe, name, &value); err != nil {
			return err
		}
		h.exec.ctx.writeBodyValue(root.cells, root.data, root.key(name), value)
		return nil
	}
	if written, err := h.assignAround(name, value); written || err != nil {
		return err
	}
	return fmt.Errorf("%w: %s holds no %s", errBindingEnd, h.describe(), name)
}

// assignAround writes what a node's performance returns to the state's attribute,
// the machine's attribute or the state datum of that name, whichever exists.
func (h *stateStmtHost) assignAround(name string, value Value) (bool, error) {
	if written, err := h.assignHeld(name, value); written || err != nil {
		return written, err
	}
	return assignPerformerFeature(h.exec.ctx, h.exec.self, h.behavior.Scope, name, name, value)
}

// assignHeld writes name where the machine itself holds it: no performer is asked.
func (h *stateStmtHost) assignHeld(name string, value Value) (bool, error) {
	if written, err := h.assignStateAttribute(name, value); written || err != nil {
		return written, err
	}
	if h.exec.declaresAttribute(name) {
		return true, h.exec.assignAttribute(name, value)
	}
	if _, ok := h.exec.stateData[name]; ok {
		h.exec.ctx.writeBodyValue(h.exec.stateCells, h.exec.stateData, name, value)
		h.exec.ctx.noteStateDataWrite()
		return true, nil
	}
	return false, nil
}

// forwardAround is assignAround for an output no assignment names: with no performer,
// a same-named feature of the owning type is not its target, so the output stays unforwarded.
func (h *stateStmtHost) forwardAround(name string, value Value) (bool, error) {
	if h.exec.self == nil {
		return h.assignHeld(name, value)
	}
	return h.assignAround(name, value)
}

// returnAround writes a returned output as forwardAround does and keeps it for the
// caller when a call event's transition is firing.
func (h *stateStmtHost) returnAround(name string, value Value) (bool, error) {
	if _, scope, _, ok := h.exec.stateAttributeValues(h.behavior.OwnerID, name); ok {
		what := func() string { return fmt.Sprintf("%s: output %s returned", h.describe(), name) }
		if err := h.exec.ctx.checkMutable(scope, what, name); err != nil {
			return true, err
		}
	}
	h.exec.recordCallOutput(name, value)
	return h.forwardAround(name, value)
}

// pauseAt sets no breakpoint: a state behavior's nodes are not stepped.
func (h *stateStmtHost) pauseAt([]NodeRef, NodeRef) error {
	return nil
}

// runOwnFlow runs the flow a nested node states of its own, as a subflow of the
// behavior's performance.
func (h *stateStmtHost) runOwnFlow(perf *actionFrame) error {
	return h.flow.runSubflow(perf)
}

// endsOwn allows a terminate to end the behavior's own performance (SysML v2
// §7.17.10): the behavior ends at the statement and the state it belongs to stays.
func (h *stateStmtHost) endsOwn() bool { return true }

// performedInvocation reports the action a `perform` statement declared in scope
// names, in either form the parser produces for one.
func performedInvocation(s lower.Effect) (actionInvocation, bool) {
	inv, ok := statementInvocation(s.Node)
	if ok {
		inv.step = memberSymbol(s.Scope, s.Node)
	}
	return inv, ok
}

// statementInvocation reads the action a `perform` statement names (lower.StatementCall).
func statementInvocation(node ast.Node) (actionInvocation, bool) {
	call, ok := lower.StatementCall(node)
	if !ok {
		return actionInvocation{}, false
	}
	return callInvocation(call), true
}

// declaredOutput reports no output features: a state behavior computes none.
func (h *stateStmtHost) declaredOutput(string) bool {
	return false
}
