package runtime

import (
	"fmt"
	"sort"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// calcStmtHost runs a calculation body's statements, owning its locals, outputs and returned
// value; a body stating an action's step or a token flow holds a performance (SysML v2 §7.19.1).
type calcStmtHost struct {
	ctx    *Context
	shape  *loadedCalc
	self   *Instance
	result Value // the value its `return` yielded
	flow   *ActionExecutor
	perfs  *performances
	env    *stmtEnv // the body's values, which a step's outputs return to
	// occ shares the performance instance `this` denotes with the
	// invocation's evaluation context: nil until the first read materializes it.
	occ *calcOccurrence
}

// calcOccurrence is the performance instance a calc def invocation's `this`
// denotes, materialized lazily and shared between the invocation's evaluation
// context and its statement host so both answer with the one instance.
type calcOccurrence struct {
	inst        *Instance
	materialize func() (*Instance, error)
	ended       bool
	// params is the run's parameter bindings as they are bound, which a
	// materialization seeds from; its vars map is shared with the run's frame.
	params frame
	// this is materializeOccurrence bound once, which every binding env reads.
	this func() (*Instance, error)
	// made tells the case's performances the occurrence now exists, to hold their nodes.
	made func(*Instance) error
}

// thisOccurrence is materializeOccurrence as the hook an EvalContext holds.
func (o *calcOccurrence) thisOccurrence() func() (*Instance, error) {
	if o == nil {
		return o.materializeOccurrence
	}
	if o.this == nil {
		o.this = o.materializeOccurrence
	}
	return o.this
}

// materializeOccurrence is the invocation's occurrence, made on the first call.
func (o *calcOccurrence) materializeOccurrence() (*Instance, error) {
	if o == nil || o.materialize == nil {
		return nil, nil
	}
	first := o.inst == nil
	inst, err := o.materialize()
	if err != nil || inst == nil || !first || o.made == nil {
		return inst, err
	}
	return inst, o.made(inst)
}

// attachPerformances makes the host perform the steps of a case body as
// subperformances of the case, whose performance is the root the body reads through.
func (h *calcStmtHost) attachPerformances(engine *stmtEngine) {
	h.env = engine.env
	engine.env.rootWrite = calcFeatureWriter(h.ctx, h.shape, h.occ)
	if !h.shape.Performs() {
		return
	}
	root := &actionFrame{
		scope:      h.shape.BodyScope(),
		data:       make(map[string]Value),
		features:   make(map[string]ast.FeatureDirection),
		subactions: make(map[NodeRef]*actionFrame),
		nodes:      blockNodeRefs(h.shape.Steps),
		label:      h.shape.Label,
		outer:      append(append(append([]frame{}, engine.env.enclosing...), engine.env.data), engine.env.localFrame()),
		run:        h.ctx.newRun(),
	}
	h.flow = &ActionExecutor{
		performances:     performances{ctx: h.ctx, self: h.self, root: root, owner: h, behavior: h.shape.Sym, thisOccurrence: h.materializeOccurrence},
		action:           h.shape.Sym,
		state:            StateRunning,
		nextTokenID:      1,
		breakpoints:      make(map[string]bool),
		firedBreakpoints: make(map[breakpointVisit]bool),
	}
	h.flow.flow = h.flow
	root.perfs = &h.flow.performances
	h.perfs = &h.flow.performances
	if h.occ != nil {
		// The steps are held under the case's occurrence once a read of `this` makes it.
		h.perfs.occurrence = h.occ.inst
		h.occ.made = h.perfs.adoptOccurrence
	}
	engine.env.perf = root
}

// readPerformance makes the host read the steps a completed performance of the case
// holds, performing none of its own: the results of a body concluded after its runs.
func (h *calcStmtHost) readPerformance(engine *stmtEngine, perf *actionFrame) {
	h.env = engine.env
	engine.env.rootWrite = calcFeatureWriter(h.ctx, h.shape, h.occ)
	engine.env.perf = perf
}

// caseAssertions is the case's own, nil for a calculation.
func (h *calcStmtHost) caseAssertions() *caseAssertions {
	if h.perfs == nil {
		return nil
	}
	return h.perfs.root.assertions
}

// performance is the case's own performance, nil for a calculation.
func (h *calcStmtHost) performance() *actionFrame {
	if h.perfs == nil {
		return nil
	}
	return h.perfs.root
}

// calcBodyDescription names a calculation body in a diagnostic; the invocation
// adds the calc's name.
const calcBodyDescription = "calculation body"

// describe names the body in a diagnostic.
func (h *calcStmtHost) describe() string {
	return calcBodyDescription
}

// send posts the message through the connections the case's performance holds;
// a calculation holding no performance routes it by its target alone.
func (h *calcStmtHost) send(ec *EvalContext, s lower.Send) error {
	var conns []lower.Connection
	if perf := h.performance(); perf != nil {
		conns = perf.connections
	}
	return h.ctx.send(ec, h.shape.BodyScope(), conns, s, h.self, h.shape.Sym)
}

// declaredOutput reports whether name is an output the body binds by assigning
// it. An `inout` is bound by the invocation, so writing it writes a parameter.
func (h *calcStmtHost) declaredOutput(name string) bool {
	if h.shape == nil {
		return false
	}
	out, ok := h.shape.output(name)
	return ok && !out.IsInOut
}

// assignOuter binds an output this calculation declares; any other name it does
// not declare is a feature of the performing object, else a value of the body.
func (h *calcStmtHost) assignOuter(env *stmtEnv, name string, value Value, s lower.Assign) error {
	if env.rootDeclares(name) {
		if err := h.ctx.checkNamedWriteComputed(s.Scope, h.describe(), s.Target, &value); err != nil {
			return err
		}
		env.assignRootLocal(h.ctx, name, value)
		return h.mirrorOccurrence(name, value)
	}
	if !h.declaredOutput(name) {
		if written, err := h.assignEnclosing(env, name, value, s); written || err != nil {
			return err
		}
		if written, err := assignPerformerFeature(h.ctx, h.self, s.Scope, name, s.Target, value); written || err != nil {
			return err
		}
		return storeBodyValue(h.ctx, h, env, name, value, s)
	}
	out, _ := h.shape.output(name)
	if out.Value != 0 && !out.IsInitial {
		return fmt.Errorf(
			"%w: output %s of %s is both given a value by its declaration and assigned in its body",
			errConflictingOutput, name, h.shape.Label,
		)
	}
	// Written to the body's own data, so later statements read the output bound —
	// an assignment may accumulate into it — and the read that follows the
	// activation answers from what the body left.
	if err := storeBodyValue(h.ctx, h, env, name, value, s); err != nil {
		return err
	}
	return h.mirrorOccurrence(name, value)
}

// assignEnclosing writes a name a run around the body holds through the innermost such
// run's write path; a block's local is checked against the declaration the assignment names.
func (h *calcStmtHost) assignEnclosing(env *stmtEnv, name string, value Value, s lower.Assign) (bool, error) {
	for i := len(env.enclosing) - 1; i >= 0; i-- {
		f := env.enclosing[i]
		if f.hides(name) || !f.has(name) {
			continue
		}
		if f.write != nil {
			return true, f.write(f, name, value)
		}
		if err := h.ctx.checkNamedWriteComputed(s.Scope, h.describe(), s.Target, &value); err != nil {
			return true, err
		}
		f.setBody(h.ctx, name, value)
		return true, nil
	}
	return false, nil
}

func (h *calcStmtHost) assignData(env *stmtEnv, name string, value Value, s lower.Assign) error {
	if err := storeBodyValue(h.ctx, h, env, name, value, s); err != nil {
		return err
	}
	return h.mirrorOccurrence(name, value)
}

// mirrorOccurrence carries a write to a declared feature into the occurrence
// `this` materialized for, as bindCalcParameters mirrors bound inputs.
// calcFeatureWriter is a calc run's frame write path for a feature its bindings
// hold: a qualified write lands the way the body's own assignments do — checked
// against the declaration, bound in the frame, and mirrored into the run's
// occurrence when `this` materialized and holds the feature.
func calcFeatureWriter(ctx *Context, shape *loadedCalc, occ *calcOccurrence) func(frame, string, Value) error {
	return func(f frame, name string, value Value) error {
		if err := ctx.checkNamedWriteComputed(shape.BodyScope(), calcBodyDescription, name, &value); err != nil {
			return err
		}
		f.setBody(ctx, name, value)
		if occ == nil || occ.inst == nil {
			return nil
		}
		if _, ok := occ.inst.FeatureValues[name]; !ok {
			return nil
		}
		return occ.inst.BindFeatureValue(ctx, name, value)
	}
}

func (h *calcStmtHost) mirrorOccurrence(name string, value Value) error {
	if h.occ != nil && h.occ.inst != nil {
		if _, ok := h.occ.inst.FeatureValues[name]; ok {
			return h.occ.inst.BindFeatureValue(h.ctx, name, value)
		}
	}
	return nil
}

// mirrorRootLocal mirrors a calc's root local into its performance occurrence.
func (h *calcStmtHost) mirrorRootLocal(name string, value Value) error {
	return h.mirrorOccurrence(name, value)
}

// mirrorBodyBinding keeps an occurrence feature linked to a calc body binding.
func (h *calcStmtHost) mirrorBodyBinding(name string, cell *bodyCell, value *Value) error {
	if h.occ == nil || h.occ.inst == nil {
		return nil
	}
	mirrored, err := h.ctx.mirrorBodyCell(h.occ.inst, name, cell, *value)
	if err != nil {
		return err
	}
	*value = mirrored
	return nil
}

// assignChain writes the feature a chained target names on the object its chain reaches
// (KerML 7.4.8.1); `this.x` names a value the body holds and is written as plain x is.
func (h *calcStmtHost) assignChain(ec *EvalContext, s lower.Assign, value Value) error {
	target, err := ec.chainCarrier(s.Chain)
	if err != nil {
		return fmt.Errorf("%s: assignment to %s: %w", h.describe(), s.Chain.Text, err)
	}
	if h.occ != nil && h.occ.inst != nil && target == h.occ.inst && h.holds(s.Target) {
		// Judged as the unchained name is, not on the object as a chained write is.
		what := func() string { return fmt.Sprintf("%s: assignment to %s", h.describe(), s.Chain.Text) }
		// The name is the run's own feature, whatever a block around the write declares.
		own := s
		own.Chain, own.Scope = nil, h.shape.BodyScope()
		if err := h.ctx.checkMutable(own.Scope, what, s.Target); err != nil {
			return err
		}
		if !h.declaredOutput(s.Target) && !h.env.rootDeclares(s.Target) {
			return h.assignData(h.env, s.Target, value, own)
		}
		return h.assignOuter(h.env, s.Target, value, own)
	}
	if err := writeOnReached(ec, target, s.Chain, s.Target, value); err != nil {
		return fmt.Errorf("%s: assignment to %s: %w", h.describe(), s.Chain.Text, err)
	}
	return nil
}

// holds reports whether name is a value of the body's own run: a parameter, an
// output it declares or a local of its root.
func (h *calcStmtHost) holds(name string) bool {
	if h.env == nil {
		return false
	}
	return h.declaredOutput(name) || h.env.rootDeclares(name) || h.env.data.has(name)
}

// assignForeign writes a qualified target naming a feature outside the calc's
// own run, as an action body does.
func (h *calcStmtHost) assignForeign(ec *EvalContext, s lower.Assign, value Value) error {
	return assignQualifiedForeign(ec, s, value, h.describe())
}

// acceptReturn takes the value a `return` yields, which the result parameter
// then holds, so it answers to that parameter's declaration.
// statementFootprint keeps no footprint: a calc's body writes its own parameters,
// which the expression reading its result stands on where it is read.
func (h *calcStmtHost) statementFootprint(flowNode, []lower.Statement, int) lower.Footprint {
	return lower.Footprint{}
}

func (h *calcStmtHost) statementOrder(_ flowNode, stmts []lower.Statement) *lower.StatementOrder {
	if h.shape.IsCase() || h.shape.FlowBody || len(stmts) < 2 {
		return nil
	}
	key := &stmts[0]
	if order, ok := h.shape.statementOrders.Load(key); ok {
		order := order.(*lower.StatementOrder)
		if h.ctx.scheduling().ordersStatements() || order.HasReversePrecedence() || order.HasSkipped() {
			return order
		}
		return nil
	}
	order := lower.CalcBodyStatementOrder(h.shape.BodyScope(), nil, stmts)
	actual, _ := h.shape.statementOrders.LoadOrStore(key, order)
	order = actual.(*lower.StatementOrder)
	if h.ctx.scheduling().ordersStatements() || order.HasReversePrecedence() || order.HasSkipped() {
		return order
	}
	return nil
}

func (h *calcStmtHost) orderStep() int {
	if h.flow != nil {
		return h.flow.stepCount + 1
	}
	return h.ctx.enclosingExecutorStep()
}

func (h *calcStmtHost) yieldsBetweenStatements() bool { return false }

func (h *calcStmtHost) acceptReturn(value Value, _ lower.Return) error {
	if err := h.shape.ResultDecl.check(h.ctx, &value, func() string { return "result" }); err != nil {
		return err
	}
	h.result = value
	return nil
}

func (h *calcStmtHost) performer() *Instance {
	// A calculation's steps see the object in its evaluation context, or nil without one.
	return h.self
}

// occurrence is the instance the invocation materialized for `this`, nil
// until a first read makes one; a calc usage materializes none.
func (h *calcStmtHost) occurrence() *Instance {
	if h.occ == nil {
		return nil
	}
	return h.occ.inst
}

// materializeOccurrence makes the occurrence the invocation's `this` denotes.
func (h *calcStmtHost) materializeOccurrence() (*Instance, error) {
	return h.occ.materializeOccurrence()
}

// beginLoop begins a loop a case body reaches as a performance of the case's; the
// body of a calculation that is no case performs nothing, and its loops run unheld.
func (h *calcStmtHost) beginLoop(stmt lower.Loop, within *Instance) (*Instance, error) {
	if h.perfs == nil {
		return nil, nil
	}
	return h.perfs.beginLoopPerformance(h.perfs.root, stmt, within)
}

// effect performs what the body states as an action does (SysML v2 §7.19.1): a
// `perform` returns its outputs to the body's values, a `terminate` ends what it names.
func (h *calcStmtHost) effect(engine *stmtEngine, s lower.Effect) error {
	switch s.Kind {
	case lower.EffectTerminate:
		if h.perfs == nil {
			// The results of a concluded performance are read, with nothing left to end.
			return fmt.Errorf("%w: %s: 'terminate' after the performance concluded", errStatementNotExecutable, h.describe())
		}
		return h.perfs.terminate(engine, engine.env.perf, s)
	case lower.EffectStart:
		if err := h.ctx.startEffect(engine.evalIn(s.Scope), s, h.self); err != nil {
			return fmt.Errorf("%s: %w", h.describe(), err)
		}
		return nil
	case lower.EffectPerform:
	default:
		return fmt.Errorf("%s: '%s' in a body is not executable", h.describe(), s.Kind)
	}
	inv, ok := performedInvocation(s)
	if !ok {
		return fmt.Errorf("%s: 'perform' names no action to perform", h.describe())
	}
	values, err := h.env.values(h.ctx)
	if err != nil {
		return fmt.Errorf("%s: %w", h.describe(), err)
	}
	_, outputs, err := invokeAction(h.ctx, s.Scope, inv, values, h.self, h.shape.Sym)
	if err != nil {
		return fmt.Errorf("%s: %w", h.describe(), err)
	}
	names := make([]string, 0, len(outputs))
	for name := range outputs {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !h.env.assign(h.ctx, name, outputs[name]) {
			h.env.data.setBody(h.ctx, name, outputs[name])
		}
	}
	return nil
}

// performNode performs a nested action as a subperformance of the body, which holds a
// performance (program.Calc.Performs); only the results read after it concluded hold none.
func (h *calcStmtHost) performNode(engine *stmtEngine, graph *lower.ActionGraph, id program.NodeID) (stmtFlow, error) {
	if h.perfs == nil {
		return flowNext, fmt.Errorf("%w: %s: performing action %s after the performance concluded",
			errStatementNotExecutable, h.describe(), graph.NodeName(id))
	}
	return h.perfs.performNode(h.perfs.root, engine, graph, id)
}

// runBlockFlow runs the flow of a block: a body holding a performance steps its
// tokens, any other states only statements in sequence.
func (h *calcStmtHost) runBlockFlow(engine *stmtEngine, block lower.Block) (stmtFlow, error) {
	if h.perfs != nil {
		return h.perfs.performBlockFlow(h.perfs.root, engine, block)
	}
	if block.Stated {
		if steps, ok := block.Graph.StatementList(); ok {
			if err := engine.declareAttributes(block); err != nil {
				return flowNext, err
			}
			return engine.runWithOrder(steps, block.Order)
		}
	}
	return flowNext, fmt.Errorf("%w: %s: the flow a body states in a calculation is not executable",
		errStatementNotExecutable, h.describe())
}

// declareAttributes declares a stated block's attributes in its frame, in which one
// stated without a value is missing until a step writes it, as in an action's performance.
func (e *stmtEngine) declareAttributes(block lower.Block) error {
	defer e.under(block.Graph.Exprs)()
	for _, stmt := range block.Declarations() {
		if decl, ok := stmt.(lower.Declare); ok && !decl.Valued() {
			e.env.declareUnvalued(decl.Name)
			e.env.hold(e.ctx, decl.Symbol, decl.Name)
			continue
		}
		if _, err := e.execute(stmt); err != nil {
			return err
		}
	}
	return nil
}

// setFeature writes a feature the body's performance holds, which is one of the body's
// values: one a step binds there, an accept's payload, is held from then on.
func (h *calcStmtHost) setFeature(name string, value Value) error {
	if written, err := h.assignAround(name, value); written || err != nil {
		return err
	}
	if err := h.ctx.checkNamedWriteComputed(h.shape.BodyScope(), h.describe(), name, &value); err != nil {
		return err
	}
	h.env.data.setBody(h.ctx, name, value)
	return nil
}

// assignAround writes what a step's performance returns to the same-named value
// of the body: an output the case declares, or a parameter or local it holds.
func (h *calcStmtHost) assignAround(name string, value Value) (bool, error) {
	if h.env.assignLocal(h.ctx, name, value) {
		return true, nil
	}
	if h.declaredOutput(name) || h.env.data.has(name) {
		if err := h.ctx.checkNamedWriteComputed(h.shape.BodyScope(), h.describe(), name, &value); err != nil {
			return true, err
		}
		h.env.data.setBody(h.ctx, name, value)
		return true, h.mirrorOccurrence(name, value)
	}
	return false, nil
}

// forwardAround writes a forwarded output as assignAround does: a case asks no performer.
func (h *calcStmtHost) forwardAround(name string, value Value) (bool, error) {
	return h.assignAround(name, value)
}

// returnAround writes a returned output as assignAround does: a case has no caller to keep it for.
func (h *calcStmtHost) returnAround(name string, value Value) (bool, error) {
	if h.declaredOutput(name) || h.env.data.has(name) {
		what := func() string { return fmt.Sprintf("%s: output %s returned", h.describe(), name) }
		if err := h.ctx.checkMutable(h.shape.BodyScope(), what, name); err != nil {
			return true, err
		}
	}
	return h.assignAround(name, value)
}

// pauseAt sets no breakpoint: a case's steps are not stepped interactively.
func (h *calcStmtHost) pauseAt([]NodeRef, NodeRef) error {
	return nil
}

// runOwnFlow runs the token flow a step of the case states of its own to completion.
func (h *calcStmtHost) runOwnFlow(perf *actionFrame) error {
	return h.flow.runSubflow(perf)
}

// endsOwn allows a terminate to end the body's own performance (SysML v2 §7.17.10).
func (h *calcStmtHost) endsOwn() bool { return true }

// endedOwn settles steps that err ended with a terminate of the body's own performance, or
// a `return` a step reached (returned): what its flow still ran is dropped and ended.
func (h *calcStmtHost) endedOwn(err error) (ended, returned bool, _ error) {
	if h.perfs == nil || !terminates(err, h.perfs.root) {
		return false, false, err
	}
	t := unwound(err)
	root := h.perfs.root
	if !t.returns {
		h.flow.dropTokensIn(root, 0)
	} else if dropped := h.flow.discardTokensIn(root, 0); len(dropped) > 0 && h.ctx.trace != nil {
		// A return is no terminate; the trace records only the tokens it left running.
		h.ctx.trace.recordActionTerminate(root.describe(), dropped)
	}
	endNested(root)
	root.live = 0
	return true, t.returns, h.flow.endAlongside(t)
}

// runFlow runs the token flow a case or calculation body states with its
// successions and control nodes, as its own performance.
func (h *calcStmtHost) runFlow(block lower.Block) (stmtFlow, error) {
	if h.flow == nil {
		return flowNext, fmt.Errorf("%w: %s: a flow of steps in a body is not executable",
			errStatementNotExecutable, h.describe())
	}
	if err := lower.FlowStartError(block.Graph); err != nil {
		return flowNext, fmt.Errorf("%w: %s: %w", errInvalidActionFlow, h.describe(), err)
	}
	root := h.flow.root
	h.flow.graph = block.Graph
	root.graph = block.Graph
	root.connections = block.Graph.Connections
	if err := h.flow.runSubflow(root); err != nil {
		return flowNext, err
	}
	return flowNext, nil
}

// connectsPinsAt reports whether graph states a binding or flow at a pin of the node behind id.
func connectsPinsAt(graph *lower.ActionGraph, id program.NodeID) bool {
	for _, binding := range graph.Bindings {
		if !binding.InitializerOnly && binding.NodeID == id {
			return true
		}
	}
	return len(graph.FlowsOf(id)) > 0 || graph.ReceivesFlow(id)
}
