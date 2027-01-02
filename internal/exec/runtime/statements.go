package runtime

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// stmtEnv is the environment a body's statements execute in: behavior data, root
// locals, and one frame per body-local block entered.
type stmtEnv struct {
	data frame
	// enclosing are the frames the behavior's data shadows but its statements
	// still reach, outermost first: the performances around an action node.
	enclosing []frame
	// restating is where the calc a body is inherited by is read or invoked, whose
	// values the declarations that calc restates read and the inherited body does not.
	restating statingSite
	// outer are value maps the body reads but does not declare into, innermost
	// last: the attributes the states enclosing the behavior own.
	outer []frame
	// perf is the performance the body runs as where data is not its frame — a state
	// behavior's — whose nodes a read of `p.v` names. nil where data is the frame.
	perf          *actionFrame
	locals        map[string]Value
	localCells    *bodyCells
	localHeld     map[*symbols.Symbol]string
	unvaluedLocal map[string]bool
	// statedLocal names the root locals a calc body stated without a value that no
	// step has written: a read of the usage's member answers those as unset.
	statedLocal map[string]bool
	frames      []map[string]Value
	cells       []*bodyCells
	// held indexes, per frame, the features the frame's declarations are.
	held []map[*symbols.Symbol]string
	// unvalued names, per frame, the features a frame declares but holds no value
	// for yet (`out v : Integer;`), which an assignment writes into that frame.
	unvalued []map[string]bool
	// rootWrite is the write path of the root locals for a run around them — a
	// calculation declared in the body assigning one; nil where none writes them.
	rootWrite func(f frame, name string, value Value) error
}

// enter pushes a frame for a block about to run and returns it.
func (env *stmtEnv) enter() map[string]Value {
	frame := make(map[string]Value)
	env.frames = append(env.frames, frame)
	env.cells = append(env.cells, nil)
	env.held = append(env.held, nil)
	env.unvalued = append(env.unvalued, nil)
	return frame
}

// hold records that the innermost entered block — or the behavior's own locals
// when none is entered — declares name as the feature sym.
func (env *stmtEnv) hold(ctx *Context, sym *symbols.Symbol, name string) {
	if depth := len(env.frames); depth > 0 {
		ctx.holdFeature(&env.held[depth-1], sym, name)
		return
	}
	ctx.holdFeature(&env.localHeld, sym, name)
}

// ensureLocalCells lazily creates dependency cells for an entered block.
func (e *stmtEngine) ensureLocalCells(index int) *bodyCells {
	if e.env.cells[index] == nil {
		depth := index + 1
		e.env.cells[index] = newBodyCells(e.env.frames[index], func(scope *symbols.Scope) *EvalContext {
			return e.evalInDepth(scope, depth)
		})
	}
	return e.env.cells[index]
}

// leave discards the frame the innermost entered block declares into.
func (env *stmtEnv) leave(ctx *Context, forget bool) {
	if len(env.frames) > 0 {
		if forget {
			ctx.forgetBodyCells(env.cells[len(env.cells)-1])
		}
		env.cells = env.cells[:len(env.cells)-1]
		env.frames = env.frames[:len(env.frames)-1]
		env.held = env.held[:len(env.held)-1]
		env.unvalued = env.unvalued[:len(env.unvalued)-1]
	}
}

// declareUnvalued marks a name the innermost entered block declares without a
// value — or the body's own data when no block is entered, which marks it
// declared for a write while a read answers as missing, like a feature stated
// without a value.
func (env *stmtEnv) declareUnvalued(name string) {
	depth := len(env.frames)
	if depth == 0 {
		if env.unvaluedLocal == nil {
			env.unvaluedLocal = make(map[string]bool)
		}
		env.unvaluedLocal[name] = true
		return
	}
	if env.unvalued[depth-1] == nil {
		env.unvalued[depth-1] = make(map[string]bool)
	}
	env.unvalued[depth-1][name] = true
}

// stateWithoutValue records that the body's own data holds name as stated without a
// value: bound null for the body to read, unset to a read of the member from outside.
func (env *stmtEnv) stateWithoutValue(name string) {
	if len(env.frames) != 0 {
		return
	}
	if env.statedLocal == nil {
		env.statedLocal = make(map[string]bool)
	}
	env.statedLocal[name] = true
}

// frameDeclares reports whether the i-th entered block declares name, valued or not.
func (env *stmtEnv) frameDeclares(i int, name string) bool {
	if _, ok := env.frames[i][name]; ok {
		return true
	}
	return env.unvalued[i][name]
}

// declare binds a name the innermost entered block declares, or a name of the
// behavior's own data when no block is entered.
func (env *stmtEnv) declare(ctx *Context, name string, value Value) {
	if depth := len(env.frames); depth > 0 {
		delete(env.unvalued[depth-1], name)
		if cells := env.cells[depth-1]; cells != nil {
			ctx.writeBodyCell(cells, name, value)
		} else {
			env.frames[depth-1][name] = value
		}
		return
	}
	delete(env.unvaluedLocal, name)
	delete(env.statedLocal, name)
	if env.localCells != nil {
		ctx.writeBodyCell(env.localCells, name, value)
	} else {
		env.locals[name] = value
	}
}

// ensureRootCells lazily creates dependency cells for behavior-local declarations.
func (e *stmtEngine) ensureRootCells() *bodyCells {
	if e.env.localCells == nil {
		e.env.localCells = newBodyCells(e.env.locals, func(scope *symbols.Scope) *EvalContext {
			return e.evalInDepth(scope, 0)
		})
	}
	return e.env.localCells
}

// rootDeclares reports whether the behavior's root scope declares name.
func (env *stmtEnv) rootDeclares(name string) bool {
	if _, ok := env.locals[name]; ok {
		return true
	}
	return env.unvaluedLocal[name]
}

// assignRootLocal writes a name declared in the behavior's root scope.
func (env *stmtEnv) assignRootLocal(ctx *Context, name string, value Value) bool {
	if !env.rootDeclares(name) {
		return false
	}
	delete(env.unvaluedLocal, name)
	delete(env.statedLocal, name)
	if env.localCells != nil {
		ctx.writeBodyCell(env.localCells, name, value)
	} else {
		env.locals[name] = value
	}
	return true
}

// heldLocal finds the innermost entered block declaring the feature sym, or else the
// behavior's own locals at depth 0, and the name it is bound under there.
func (env *stmtEnv) heldLocal(sym *symbols.Symbol) (depth int, name string, ok bool) {
	for i := len(env.held) - 1; i >= 0; i-- {
		if name, ok := env.held[i][sym]; ok && env.frameDeclares(i, name) {
			return i + 1, name, true
		}
	}
	if name, ok := env.localHeld[sym]; ok && env.rootDeclares(name) {
		return 0, name, true
	}
	return 0, "", false
}

// namedLocal finds the innermost declaration of name, an entered block's or else the
// behavior's own at depth 0, passing over one holding name as a feature other than sym.
func (env *stmtEnv) namedLocal(name string, sym *symbols.Symbol) (depth int, ok bool) {
	for i := len(env.frames) - 1; i >= 0; i-- {
		if env.frameDeclares(i, name) && !holdsAnother(env.held[i], name, sym) {
			return i + 1, true
		}
	}
	return 0, env.rootDeclares(name) && !holdsAnother(env.localHeld, name, sym)
}

// holdsAnother reports whether held binds name as a feature other than sym, nil for any.
func holdsAnother(held map[*symbols.Symbol]string, name string, sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	if _, ok := held[sym]; ok {
		return false
	}
	for _, bound := range held {
		if bound == name {
			return true
		}
	}
	return false
}

// boundName is the name a binding of the feature sym is kept under where written is
// read as it: the feature's own name for its short name.
func boundName(sym *symbols.Symbol, written string) string {
	if sym.Name != "" && sym.HasShortName() && written == sym.ShortName {
		return sym.Name
	}
	return written
}

// assignLocal writes to the innermost local declaration of name and reports
// whether one did: a local shadows a name of the behavior's own.
func (env *stmtEnv) assignLocal(ctx *Context, name string, value Value) bool {
	for i := len(env.frames) - 1; i >= 0; i-- {
		if env.frameDeclares(i, name) {
			env.writeLocal(ctx, i+1, name, value)
			return true
		}
	}
	if env.rootDeclares(name) {
		env.writeLocal(ctx, 0, name, value)
		return true
	}
	return false
}

// writeLocal writes name where it is declared: the entered block at depth, or the
// behavior's own locals at depth 0.
func (env *stmtEnv) writeLocal(ctx *Context, depth int, name string, value Value) {
	locals, cells, unvalued := env.locals, env.localCells, env.unvaluedLocal
	if depth > 0 {
		locals, cells, unvalued = env.frames[depth-1], env.cells[depth-1], env.unvalued[depth-1]
	}
	delete(unvalued, name)
	if depth == 0 {
		delete(env.statedLocal, name)
	}
	if cells != nil {
		ctx.writeBodyCell(cells, name, value)
	} else {
		locals[name] = value
	}
}

// values is the values a statement reads, with locals overriding behavior data.
func (env *stmtEnv) values(ctx *Context) (map[string]Value, error) {
	merged := make(map[string]Value, env.data.width())
	for _, f := range env.enclosing {
		if err := f.eachCurrent(ctx, func(name string, value Value) { merged[name] = value }); err != nil {
			return nil, err
		}
	}
	if err := env.data.eachCurrent(ctx, func(name string, value Value) { merged[name] = value }); err != nil {
		return nil, err
	}
	if err := ctx.deriveBodyCells(env.localCells); err != nil {
		return nil, err
	}
	maps.Copy(merged, env.locals)
	for i, frame := range env.frames {
		if err := ctx.deriveBodyCells(env.cells[i]); err != nil {
			return nil, err
		}
		maps.Copy(merged, frame)
	}
	return merged, nil
}

func (env *stmtEnv) constraintResult(ctx *Context) (frame, error) {
	values := make(map[string]Value, env.data.width()+len(env.locals))
	if err := env.data.eachCurrent(ctx, func(name string, value Value) { values[name] = value }); err != nil {
		return frame{}, err
	}
	if err := ctx.deriveBodyCells(env.localCells); err != nil {
		return frame{}, err
	}
	maps.Copy(values, env.locals)
	result := env.data
	result.unvalued = maps.Clone(env.data.unvalued)
	for name := range env.locals {
		delete(result.unvalued, name)
	}
	for name := range env.unvaluedLocal {
		result.markUnvalued(name)
	}
	var cells *bodyCells
	if env.localCells != nil {
		localCells := *env.localCells
		localCells.vars = values
		localCells.cells = maps.Clone(env.localCells.cells)
		localCells.order = slices.Clone(env.localCells.order)
		cells = &localCells
	}
	result.vars, result.cells, result.ensureCells = values, cells, nil
	if len(env.localHeld) > 0 {
		// The conditions read a local as the feature it is, under either of its names.
		result.held = maps.Clone(env.data.held)
		if result.held == nil {
			result.held = make(map[*symbols.Symbol]string, len(env.localHeld))
		}
		maps.Copy(result.held, env.localHeld)
	}
	return result, nil
}

// localFrames returns the entered block maps and their dependency-cell stores.
func (env *stmtEnv) localFrames() ([]map[string]Value, []*bodyCells, []map[*symbols.Symbol]string) {
	locals := make([]map[string]Value, 0, len(env.frames)+1)
	cells := make([]*bodyCells, 0, len(env.frames)+1)
	held := make([]map[*symbols.Symbol]string, 0, len(env.frames)+1)
	locals = append(locals, env.locals)
	cells = append(cells, env.localCells)
	held = append(held, env.localHeld)
	locals = append(locals, env.frames...)
	cells = append(cells, env.cells...)
	held = append(held, env.held...)
	return locals, cells, held
}

// localFrame exposes the behavior's root locals as an evaluation frame.
func (env *stmtEnv) localFrame() frame {
	local := env.rootFrame()
	local.held = env.localHeld
	return local
}

// rootFrame is the frame of the root locals, written through the run's own path.
func (env *stmtEnv) rootFrame() frame {
	root := env.bodyFrame(env.locals, env.localCells, env.unvaluedLocal)
	root.write = env.rootWrite
	root.stated = env.statedLocal
	return root
}

// bodyFrame marks local values as lexical bindings in the run that owns the data frame.
func (env *stmtEnv) bodyFrame(vars map[string]Value, cells *bodyCells, unvalued map[string]bool) frame {
	local := mapFrame(vars)
	local.owner, local.perf, local.step = env.data.owner, env.data.perf, env.data.step
	local.run, local.performed = env.data.run, env.data.performed
	local.merged, local.firing = env.data.merged, env.data.firing
	local.cells = cells
	local.lexical = true
	local.unvalued = unvalued
	return local
}

// assign writes to the innermost entered block that declares name, or to the
// behavior's data when that holds the name, and reports whether it found one.
// A name neither declares is the host's to decide on.
func (env *stmtEnv) assign(ctx *Context, name string, value Value) bool {
	if env.assignLocal(ctx, name, value) {
		return true
	}
	if env.data.has(name) {
		env.data.setBody(ctx, name, value)
		return true
	}
	return false
}

// stmtFlow is how a statement list ended: at its last statement, or at a
// `return` that unwinds every block entered up to the host.
type stmtFlow int

const (
	flowNext stmtFlow = iota
	flowReturn
)

// bodyBindingMirror lets a statement host mirror tracked local bindings.
type bodyBindingMirror interface {
	mirrorBodyBinding(name string, cell *bodyCell, value *Value) error
}

// rootLocalMirror lets a statement host mirror root-local values.
type rootLocalMirror interface {
	mirrorRootLocal(name string, value Value) error
}

// stmtHost is the behavior a statement engine runs statements for: it names
// itself in diagnostics and decides the statements only it can state — sends,
// returns, assignments reaching outside the body, effects.
type stmtHost interface {
	// describe names the host in a diagnostic ("action node step", "calc P::F").
	describe() string
	// send states the message a send statement addresses.
	send(ec *EvalContext, s lower.Send) error
	// assignOuter writes a name no entered block and no body member declares, and
	// every name declaredOutput claims.
	assignOuter(env *stmtEnv, name string, value Value, s lower.Assign) error
	// assignData writes a name the behavior's data already holds.
	assignData(env *stmtEnv, name string, value Value, s lower.Assign) error
	// assignChain writes the feature a chained target names, on the object the
	// chain reaches; a host with no world outside its body rejects it.
	assignChain(ec *EvalContext, s lower.Assign, value Value) error
	// assignForeign writes a qualified target that names no feature of this
	// body's own run: an enclosing run's frame or the performing object.
	assignForeign(ec *EvalContext, s lower.Assign, value Value) error
	// declaredOutput reports whether name is an output feature of the host, whose
	// assignment binds that output for this activation rather than writing a value
	// the body merely holds.
	declaredOutput(name string) bool
	// statementOrder is how stmts, the host's body, a block in it or the statements of the flow node at,
	// may be ordered under the run's schedule; nil keeps declaration order.
	statementOrder(at flowNode, stmts []lower.Statement) *lower.StatementOrder
	// orderStep is the step a statement order is chosen in, as the run's other
	// choices of the step name it.
	orderStep() int
	// yieldsBetweenStatements reports whether this list participates in its
	// enclosing action body's interleaving.
	yieldsBetweenStatements() bool
	// statementFootprint is what statement i of stmts touches, for the marks of
	// the run's values (order_marks.go); the zero footprint where none is kept.
	statementFootprint(at flowNode, stmts []lower.Statement, i int) lower.Footprint
	// acceptReturn takes the value a `return` yields.
	acceptReturn(value Value, s lower.Return) error
	// effect states an effect on the world outside the body, over engine's values.
	effect(engine *stmtEngine, s lower.Effect) error
	// performNode runs a nested action a block's flow declares, node of graph,
	// as a performance of its own with engine's block-locals in reach.
	performNode(engine *stmtEngine, graph *lower.ActionGraph, id program.NodeID) (stmtFlow, error)
	// around is the performance performNode performs a node in; nil where none is held.
	around() *actionFrame
	// runFlow runs the token flow a body states of its own (lower.Block.Stated):
	// its successions and control nodes, as the host's own performance.
	runFlow(block lower.Block) (stmtFlow, error)
	// runBlockFlow runs the token flow a loop or branch body states of its own.
	runBlockFlow(engine *stmtEngine, block lower.Block) (stmtFlow, error)
	// performer is the object running the behavior, nil when it runs outside any
	// object: what the body's names read and write through.
	performer() *Instance
	// occurrence is the performance instance `this` denotes in a def body; nil
	// when none is materialized.
	occurrence() *Instance
	// materializeOccurrence materializes the performance occurrence `this`
	// denotes the first time a directly run definition denotes it; nil where
	// none can be.
	materializeOccurrence() (*Instance, error)
	// caseAssertions holds the verdicts of the case whose own flow the body is a
	// step of; nil for a body that is no step of a case's own flow.
	caseAssertions() *caseAssertions
}

// stmtEngine runs lowered body statements for a host: declarations,
// assignments, conditionals, loops and returns, spending one step of the
// context's budget per loop iteration.
type stmtEngine struct {
	ctx  *Context
	host stmtHost
	env  *stmtEnv
	// activation is the execution the statements now running belong to: the
	// behavior's own, and a fresh one per block entry and per loop iteration.
	activation int64
	// scratch is the context evalIn answers with: statements run one after another
	// and none keeps it past its own evaluation, so one serves them all.
	scratch EvalContext
	// frameBuf is the frame stack scratch reads, rebuilt by every evalIn.
	frameBuf []frame
	// thisOccurrence is host.materializeOccurrence, bound once for every evalIn.
	thisOccurrence func() (*Instance, error)
	// features are the valued features a body's statements may name where the
	// host supplies them — a constraint's parameters — nil where the body's
	// frame answers every name already.
	features map[string]scopedExpr
	// loops are the loops the engine is running, outermost first, each with the
	// performance object held for it (loop_performances.go).
	loops []*loopFrame
	// exprs is the table the ids of the statements now running index: that of the
	// flow or body they were lowered for.
	exprs *lower.ExprTable
	// modelRead marks the body of a calc a model-level expression invokes (EvalContext.modelRead).
	modelRead bool
	// at is the flow node whose statements the engine is running in place, the
	// zero node while it runs the host's own body.
	at flowNode
}

// flowNode is a node of a block's flow whose statements the engine runs in place:
// what they touch is worked out in that flow, whose nodes hold the pins they name.
type flowNode struct {
	graph *lower.ActionGraph
	id    program.NodeID
}

// runNode runs stmts, the statements of the node behind id in graph, in place.
func (e *stmtEngine) runNode(graph *lower.ActionGraph, id program.NodeID, stmts []lower.Statement) (stmtFlow, error) {
	outer := e.at
	e.at = flowNode{graph: graph, id: id}
	defer func() { e.at = outer }()
	return e.runOf(graph.Exprs, stmts)
}

// newStmtEngineOver returns an engine running statements against data, which also
// read outer value maps — the attributes of the enclosing states — innermost last.
func newStmtEngineOver(ctx *Context, host stmtHost, data frame, outer []frame) *stmtEngine {
	return &stmtEngine{
		ctx:            ctx,
		host:           host,
		env:            &stmtEnv{data: data, outer: outer, locals: make(map[string]Value)},
		activation:     ctx.newActivation(),
		thisOccurrence: host.materializeOccurrence,
	}
}

// newStmtEngineIn returns an engine running statements against data, a frame
// that shadows the enclosing frames its statements still read, outermost first.
func newStmtEngineIn(ctx *Context, host stmtHost, data frame, enclosing []frame) *stmtEngine {
	return &stmtEngine{
		ctx:            ctx,
		host:           host,
		env:            &stmtEnv{data: data, enclosing: enclosing, locals: make(map[string]Value)},
		activation:     ctx.newActivation(),
		thisOccurrence: host.materializeOccurrence,
	}
}

// finish ends the activation the engine's statements ran in, discarding what the
// calc usages read in them computed.
func (e *stmtEngine) finish() {
	e.ctx.forgetBodyCells(e.env.localCells)
	e.ctx.endActivation(e.activation)
}

// complete freezes the behavior's remaining bindings and ends its activation.
func (e *stmtEngine) complete() error {
	err := e.ctx.freezeBodyCells(e.env.localCells)
	e.ctx.endActivation(e.activation)
	return err
}

// runOf runs statements whose ids index exprs, then goes on with the table it ran under.
func (e *stmtEngine) runOf(exprs *lower.ExprTable, stmts []lower.Statement) (stmtFlow, error) {
	defer e.under(exprs)()
	return e.run(stmts)
}

// under makes exprs the table of the statements run until the function it returns is called.
func (e *stmtEngine) under(exprs *lower.ExprTable) func() {
	outer := e.exprs
	e.exprs = exprs
	return func() { e.exprs = outer }
}

// eval evaluates the expression of a statement running, behind id, in scope.
func (e *stmtEngine) eval(id program.ExprID, scope *symbols.Scope) (Value, error) {
	return e.evalIn(scope).evalPayload(id)
}

// evalIn returns an evaluation context resolving names in the scope the
// statement was written in, reading the behavior's data and the frames entered,
// innermost last so a block-local name shadows an outer one.
func (e *stmtEngine) evalIn(scope *symbols.Scope) *EvalContext {
	frames := append(e.frameBuf[:0], e.env.enclosing...)
	frames = append(frames, e.env.data)
	frames = append(frames, e.env.outer...)
	if e.env.perf != nil {
		frames = append(frames, performanceFrame(e.env.perf))
	}
	root := e.env.rootFrame()
	root.held = e.env.localHeld
	root.ensureCells = func() *bodyCells { return e.ensureRootCells() }
	frames = append(frames, root)
	for i := range e.env.frames {
		frames = append(frames, e.env.bodyFrame(e.env.frames[i], e.env.cells[i], e.env.unvalued[i]))
		frames[len(frames)-1].held = e.env.held[i]
		index := i
		frames[len(frames)-1].ensureCells = func() *bodyCells { return e.ensureLocalCells(index) }
	}
	e.frameBuf = frames
	ec := &e.scratch
	*ec = EvalContext{
		exprs:          e.exprs,
		ctx:            e.ctx,
		scope:          scope,
		self:           e.host.performer(),
		occurrence:     e.host.occurrence(),
		thisOccurrence: e.thisOccurrence,
		frames:         frames,
		trace:          e.ctx.trace,
		features:       e.features,
		inBehaviorBody: true,
		modelRead:      e.modelRead,
		activation:     e.activation,
	}
	return ec
}

// evalInDepth resolves a declaration with only the lexical frames visible at depth.
func (e *stmtEngine) evalInDepth(scope *symbols.Scope, depth int) *EvalContext {
	frames := make([]frame, 0, len(e.env.enclosing)+1+len(e.env.outer)+depth+1)
	frames = append(frames, e.env.enclosing...)
	frames = append(frames, e.env.data)
	frames = append(frames, e.env.outer...)
	if e.env.perf != nil {
		frames = append(frames, performanceFrame(e.env.perf))
	}
	root := e.env.rootFrame()
	root.held = e.env.localHeld
	root.ensureCells = func() *bodyCells { return e.ensureRootCells() }
	frames = append(frames, root)
	if depth > len(e.env.frames) {
		depth = len(e.env.frames)
	}
	for i, local := range e.env.frames[:depth] {
		frames = append(frames, e.env.bodyFrame(local, e.env.cells[i], e.env.unvalued[i]))
		frames[len(frames)-1].held = e.env.held[i]
		index := i
		frames[len(frames)-1].ensureCells = func() *bodyCells { return e.ensureLocalCells(index) }
	}
	return &EvalContext{
		ctx: e.ctx, scope: scope, self: e.host.performer(), exprs: e.exprs,
		occurrence: e.host.occurrence(), thisOccurrence: e.thisOccurrence,
		frames: frames, trace: e.ctx.trace, inBehaviorBody: true, modelRead: e.modelRead, activation: e.activation,
	}
}

// engineFrame is the engine of a body that paused, kept with the values and
// activation it runs in until the body is resumed and ends.
type engineFrame struct{ engine *stmtEngine }

func (f *engineFrame) abandon(*Context) { f.engine.finish() }

func (f *engineFrame) clone() bodyFrame {
	engine, env := *f.engine, *f.engine.env
	env.frames, env.cells, env.unvalued = slices.Clone(env.frames), slices.Clone(env.cells), slices.Clone(env.unvalued)
	env.held = slices.Clone(env.held)
	env.unvaluedLocal = maps.Clone(env.unvaluedLocal)
	engine.env, engine.scratch, engine.frameBuf = &env, EvalContext{}, nil
	return &engineFrame{engine: &engine}
}

// runStatements runs stmts on the engine build makes, or on the one a paused run
// of them kept; the engine's activation ends with the run, so a body stepped many
// times does not hold what every run computed.
func (ctx *Context) runStatements(build func() *stmtEngine, exprs *lower.ExprTable, stmts []lower.Statement) (stmtFlow, error) {
	f, resumed, err := popFrame[*engineFrame](ctx)
	if err != nil {
		return flowNext, err
	}
	if !resumed {
		f = &engineFrame{engine: build()}
	}
	f.engine.exprs = exprs
	flow, err := f.engine.run(stmts)
	if paused(err) {
		ctx.pushPaused(f)
		return flow, err
	}
	if err != nil {
		f.engine.finish()
		return flow, err
	}
	return flow, f.engine.complete()
}

// stmtListFrame is where a statement list paused: at its i-th statement, which
// holds the trace level it opened and the elements held before it (elementScope).
type stmtListFrame struct {
	// under is the choice the draw of the statement running made, 0 for none.
	under    int64
	i        int
	run      *runState
	elements int64
	order    *lower.StatementOrder
	// done and blocked track an unordered list's statements (lower.StatementOrder);
	// i is -1 between two of them. divided is whether another performance may run between.
	done, blocked []bool
	divided       bool
	// strands holds, by position, each statement started and set aside at an inner
	// boundary so a statement it does not commute with runs meanwhile; switched is
	// the one just set aside, -1 for none, and levels the trace levels i opened under.
	strands  []*stmtStrand
	switched int
	levels   int
}

// stmtStrand is a statement of an unordered list set aside mid-way: the frames it
// paused at, innermost first, the trace levels and elements it holds, and why it paused.
type stmtStrand struct {
	cursor []bodyFrame
	levels int
	run    *runState
	held   int64
	paused bodyPause
}

func (s *stmtStrand) clone() *stmtStrand {
	c := *s
	c.cursor = make([]bodyFrame, len(s.cursor))
	for i, f := range s.cursor {
		c.cursor[i] = f.clone()
	}
	return &c
}

// abandon gives back the elements the paused statement held; one yielded before
// its next statement has none open. The statements set aside are abandoned too.
func (f *stmtListFrame) abandon(ctx *Context) {
	if f.run != nil && (f.i >= 0 || f.strands == nil) {
		f.run.elements = f.elements
	}
	f.abandonStrands(ctx)
}

// abandonStrands ends what the statements set aside hold open, innermost first.
func (f *stmtListFrame) abandonStrands(ctx *Context) {
	for i, s := range f.strands {
		if s == nil {
			continue
		}
		for _, inner := range s.cursor {
			inner.abandon(ctx)
		}
		if s.run != nil {
			s.run.elements -= s.held
		}
		f.strands[i] = nil
	}
}

func (f *stmtListFrame) clone() bodyFrame {
	c := *f
	c.done, c.blocked = slices.Clone(f.done), slices.Clone(f.blocked)
	if f.strands != nil {
		c.strands = make([]*stmtStrand, len(f.strands))
		for i, s := range f.strands {
			if s != nil {
				c.strands[i] = s.clone()
			}
		}
	}
	return &c
}

// run executes statements in declaration order, stopping at a `return`; a body
// pausing in one is re-entered at that statement, one yielding between two at
// the next.
func (e *stmtEngine) run(stmts []lower.Statement) (stmtFlow, error) {
	return e.runWithOrder(stmts, nil)
}

func (e *stmtEngine) runWithOrder(stmts []lower.Statement, explicitOrder *lower.StatementOrder) (stmtFlow, error) {
	f, resumed, err := popFrame[*stmtListFrame](e.ctx)
	if err != nil {
		return flowNext, err
	}
	order := explicitOrder
	if order == nil && resumed {
		order = f.order
	}
	if order == nil {
		order = e.host.statementOrder(e.at, stmts)
	}
	if !resumed {
		f = &stmtListFrame{}
		divided := e.host.yieldsBetweenStatements() && e.ctx.body != nil && e.ctx.body.yields
		if order != nil && order.Reorders(divided) {
			f.i, f.done, f.blocked = -1, make([]bool, len(stmts)), make([]bool, len(stmts))
			f.divided, f.switched = divided, -1
		}
	}
	f.order = order
	resumed = resumed && !e.ctx.yieldedHere()
	if f.done != nil {
		return e.runUnordered(stmts, f, resumed)
	}
	for ; f.i < len(stmts); f.i++ {
		if order != nil && order.Skipped(f.i) {
			continue
		}
		if err := e.yieldBody(); err != nil {
			return flowNext, e.ctx.pausing(f, err)
		}
		flow, err := e.statement(stmts, f.i, f, resumed)
		resumed = false
		if err != nil || flow == flowReturn {
			return flow, e.ctx.pausing(f, err)
		}
		e.bodyPerformed()
	}
	return flowNext, nil
}

// runUnordered executes statements no succession orders, each next one as the
// run's schedule picks among those lower.StatementOrder lets run next. A statement
// started is set aside at an inner boundary where one it does not commute with may
// run between its moves, so that one's moves may fall between them.
func (e *stmtEngine) runUnordered(stmts []lower.Statement, f *stmtListFrame, resumed bool) (flow stmtFlow, err error) {
	order := f.order
	if order == nil {
		order = e.host.statementOrder(e.at, stmts)
	}
	var level *listLevel
	if e.host.yieldsBetweenStatements() {
		level = e.ctx.enterList(f, order)
	}
	defer e.ctx.leaveList(level)
	defer func() {
		if err != nil && !paused(err) {
			f.abandonStrands(e.ctx)
		}
	}()
	for {
		if f.i < 0 {
			next := f.candidates(order, !e.ctx.scheduling().ordersStatements())
			if len(next) == 0 {
				return flowNext, nil
			}
			if err := e.yieldBody(); err != nil {
				return flowNext, e.ctx.pausing(f, err)
			}
			f.i, f.under = e.pickStatement(stmts, next, order, f.divided)
			f.switched = -1
			if e.host.yieldsBetweenStatements() {
				resumed = e.ctx.resumeStrand(f)
			} else {
				resumed = false
			}
			if level != nil {
				level.moved = false
			}
		}
		flow, err := e.statementUnder(stmts, f.i, f, resumed)
		resumed = false
		if paused(err) && e.ctx.body != nil && e.ctx.body.paused.strand == f {
			e.ctx.setAside(f)
			continue
		}
		if err != nil || flow == flowReturn {
			return flow, e.ctx.pausing(f, err)
		}
		order.Ran(f.i, f.done, f.blocked, f.divided)
		f.i = -1
		e.bodyPerformed()
	}
}

// candidates lists, ascending, the statements the list may run or go on with next:
// after one was set aside, it or those it does not commute with; else those
// lower.StatementOrder lets start next, with every one set aside.
func (f *stmtListFrame) candidates(order *lower.StatementOrder, fixed bool) []int {
	var next []int
	if f.switched >= 0 {
		next = append(order.Rivals(f.switched, f.done, f.divided), f.switched)
	} else if fixed {
		next = order.NextFixed(f.done, f.blocked, f.divided)
	} else {
		next = order.Next(f.done, f.blocked, f.divided)
		for i, s := range f.strands {
			if s != nil {
				next = append(next, i)
			}
		}
	}
	slices.Sort(next)
	return slices.Compact(next)
}

// setAside keeps the frames of f's statement, paused at an inner boundary, as a
// strand of f, closing the trace levels it holds while the list goes on.
func (ctx *Context) setAside(f *stmtListFrame) {
	run := ctx.body
	if f.strands == nil {
		f.strands = make([]*stmtStrand, len(f.done))
	}
	s := &stmtStrand{
		cursor: run.cursor,
		levels: ctx.bodyLevels() - f.levels,
		run:    f.run,
		paused: bodyPause{yielded: true},
	}
	if f.run != nil {
		s.held = f.run.elements - f.elements
	}
	f.strands[f.i] = s
	run.cursor, run.paused = nil, bodyPause{}
	ctx.trace.setNesting(run.traceBase + f.levels)
	f.switched, f.i = f.i, -1
}

// resumeStrand readies f's statement i to go on where it was set aside, reporting
// whether it was: its frames resume and its trace levels reopen.
func (ctx *Context) resumeStrand(f *stmtListFrame) bool {
	f.levels = ctx.bodyLevels()
	if f.strands == nil || f.strands[f.i] == nil {
		return false
	}
	s := f.strands[f.i]
	f.strands[f.i] = nil
	run := ctx.body
	run.resuming, run.paused = s.cursor, s.paused
	f.run = s.run
	if s.run != nil {
		f.elements = s.run.elements - s.held
	}
	ctx.trace.setNesting(run.traceBase + f.levels + s.levels)
	return true
}

// statementsWherePrefix opens where a statement order names the body it was made in.
const statementsWherePrefix = "statements in "

// pickStatement picks the statement to run next among next, two or more a
// choice point of the run's schedule.
func (e *stmtEngine) pickStatement(stmts []lower.Statement, next []int, order *lower.StatementOrder, divided bool) (int, int64) {
	if len(next) == 1 {
		return next[0], 0
	}
	if !e.ctx.scheduling().ordersStatements() {
		return next[0], 0
	}
	alts := make([]string, len(next))
	fps := make([]lower.Footprint, len(next))
	for k, i := range next {
		alts[k] = fmt.Sprintf("%d %s", i+1, stmtLabel(stmts[i]))
		fps[k] = order.Footprint(i)
	}
	choice := ChoicePoint{
		Kind:         choiceStatementOrder,
		Step:         e.host.orderStep(),
		Where:        statementsWherePrefix + e.host.describe(),
		Alternatives: alts,
	}
	choice.alike = e.ctx.heldAlike
	classifyBy(e.ctx.choiceSerials, &choice, fps, func(a, b int) bool { return order.Dependent(next[a], next[b], divided) },
		func(int, int) lower.Relation { return lower.Relation{} })
	if e.ctx.statementOrderSweep != nil {
		choice.Taken = e.ctx.statementOrderSweep.choose(&choice)
		if e.ctx.statementOrderGuardBodies != nil {
			e.ctx.statementOrderGuardBodies[e.host.describe()] = true
		}
		return next[choice.Taken], 0
	}
	choice.Taken = e.ctx.scheduling().choose(choice, nil)
	e.ctx.noteChoice(choice)
	if choice.Independent {
		return next[choice.Taken], 0
	}
	return next[choice.Taken], choice.serial
}

// statement executes one lowered statement, recording it in the trace with the
// evaluations and nested statements it produces underneath it; one paused keeps
// its trace level and elements open until it is resumed and ends.
// statementUnder runs statement i as the one an order drew: what it writes stands
// on the choice the draw made, where the order of the statements may matter.
func (e *stmtEngine) statementUnder(stmts []lower.Statement, i int, f *stmtListFrame, resumed bool) (stmtFlow, error) {
	if f.under != 0 {
		defer e.ctx.releaseControl(e.ctx.underControl([]int64{f.under}))
	}
	return e.statement(stmts, i, f, resumed)
}

func (e *stmtEngine) statement(stmts []lower.Statement, i int, f *stmtListFrame, resumed bool) (stmtFlow, error) {
	stmt := stmts[i]
	if !resumed {
		if tr := e.ctx.trace; tr != nil {
			tr.recordStatement(stmtLabel(stmt))
		}
		// A statement's collections live no longer than the statement, so the one after
		// it starts from the elements held before it.
		f.run, f.elements = e.ctx.run, e.ctx.run.elements
	}
	writtenBase := len(e.ctx.writtenFeatures)
	e.ctx.trackingWrites++
	defer func() {
		e.ctx.trackingWrites--
		e.ctx.writtenFeatures = e.ctx.writtenFeatures[:writtenBase]
	}()
	flow, err := e.execute(stmt)
	if paused(err) {
		return flow, err
	}
	if _, assigns := stmt.(lower.Assign); assigns && err == nil {
		e.ctx.propagateMarks(e.host.performer(), e.host.statementFootprint(e.at, stmts, i), true, e.ctx.writtenFeatures[writtenBase:])
	}
	f.run.elements = f.elements
	if tr := e.ctx.trace; tr != nil {
		tr.endStatement()
	}
	return flow, err
}

// execute runs one lowered statement.
func (e *stmtEngine) execute(stmt lower.Statement) (stmtFlow, error) {
	switch s := stmt.(type) {
	case lower.Send:
		return flowNext, e.host.send(e.evalIn(s.Scope), s)
	case lower.Assign:
		value, err := e.assign(s)
		if err == nil {
			e.noteAssign(s.Target, e.heldAfterAssign(s, value))
		}
		return flowNext, err
	case lower.Declare:
		if s.Binding && s.Valued() {
			var cells *bodyCells
			name := s.Name
			if depth := len(e.env.frames); depth > 0 {
				cells = e.ensureLocalCells(depth - 1)
			} else {
				cells = e.ensureRootCells()
			}
			check := func(value *Value) error {
				return e.checkDeclared(s, value)
			}
			bindingContext := e.declaredIn(s)
			visible := make([]map[string]bool, len(bindingContext.frames))
			for i, frame := range bindingContext.frames {
				visible[i] = frame.visibleNames()
			}
			var cell *bodyCell
			var onDerived func(*Value) error
			if len(e.env.frames) == 0 {
				if mirror, ok := e.host.(bodyBindingMirror); ok {
					onDerived = func(value *Value) error {
						return mirror.mirrorBodyBinding(name, cell, value)
					}
				}
			}
			cell = e.ctx.registerBodyBinding(cells, name, treeOf(e.exprs, s.ValueID), s.Scope, check, onDerived)
			if s.Restated {
				cell.binding.context = func(*symbols.Scope) *EvalContext { return e.declaredIn(s) }
			}
			cell.binding.place = bindingPlace(s.Symbol, name)
			cell.binding.visible = visible
			cell.binding.limitFrames = true
			if _, err := e.ctx.deriveBodyCell(cells, name, cell); err != nil {
				var checkErr bodyBindingCheckError
				if errors.As(err, &checkErr) {
					return flowNext, checkErr.err
				}
				return flowNext, fmt.Errorf("eval declaration %s: %w", s.Name, err)
			}
			e.env.hold(e.ctx, s.Symbol, s.Name)
			return flowNext, nil
		}
		if s.BodyData {
			value := Value{Kind: ValNull}
			if s.Valued() {
				evaluated, err := e.declaredIn(s).evalPayload(s.ValueID)
				if err != nil {
					return flowNext, fmt.Errorf("eval declaration %s: %w", s.Name, err)
				}
				if err := e.checkDeclared(s, &evaluated); err != nil {
					return flowNext, err
				}
				value = evaluated
			}
			e.env.data.setBody(e.ctx, s.Name, value)
			return flowNext, nil
		}
		// A block's declaration is the block's own feature, whatever output shares its name.
		if len(e.env.frames) == 0 && e.host.declaredOutput(s.Name) {
			value := Value{Kind: ValNull}
			if s.Valued() {
				evaluated, err := e.declaredIn(s).evalPayload(s.ValueID)
				if err != nil {
					return flowNext, fmt.Errorf("eval declaration %s: %w", s.Name, err)
				}
				if err := e.checkDeclared(s, &evaluated); err != nil {
					return flowNext, err
				}
				value = evaluated
			}
			e.env.data.setBody(e.ctx, s.Name, value)
			return flowNext, nil
		}
		if s.Valued() {
			evaluated, err := e.declaredIn(s).evalPayload(s.ValueID)
			if err != nil {
				return flowNext, fmt.Errorf("eval declaration %s: %w", s.Name, err)
			}
			if err := e.checkDeclared(s, &evaluated); err != nil {
				return flowNext, err
			}
			e.env.declare(e.ctx, s.Name, evaluated)
			e.env.hold(e.ctx, s.Symbol, s.Name)
			return flowNext, nil
		}
		// A constraint body's performance declares a valueless name as missing
		// until a step binds it — a read answers as missing, a write binds it;
		// every other body binds null for it, as it always has.
		if _, constraint := e.host.(*constraintStmtHost); constraint {
			e.env.declareUnvalued(s.Name)
		} else {
			e.env.declare(e.ctx, s.Name, Value{Kind: ValNull})
			if _, calc := e.host.(*calcStmtHost); calc {
				e.env.stateWithoutValue(s.Name)
			}
		}
		e.env.hold(e.ctx, s.Symbol, s.Name)
		return flowNext, nil
	case lower.DeclareUsage:
		return flowNext, e.declareUsage(s)
	case lower.Return:
		value := Value{Kind: ValNull}
		if s.Valued() {
			evaluated, err := e.eval(s.ValueID, s.Scope)
			if err != nil {
				return flowNext, fmt.Errorf("evaluating the returned expression: %w", err)
			}
			value = evaluated
		}
		if err := e.host.acceptReturn(value, s); err != nil {
			return flowNext, err
		}
		return flowReturn, nil
	case lower.If:
		return e.ifStatement(s)
	case lower.Loop:
		return e.loop(s)
	case lower.Block:
		if s.Own {
			return e.runBlock(s)
		}
		return e.block(s)
	case lower.Effect:
		return flowNext, e.host.effect(e, s)
	case lower.Assert:
		return flowNext, e.assert(s)
	case lower.Unsupported:
		return flowNext, fmt.Errorf("%w: %s: %s in a body is not executable", errStatementNotExecutable, e.host.describe(), s.Description)
	default:
		return flowNext, fmt.Errorf("%s: unsupported statement %T", e.host.describe(), stmt)
	}
}

// assert checks an assertion the flow has reached against the values in reach: a
// failure ends the run as a ViolationError, or is a case's verdict and the flow moves on.
func (e *stmtEngine) assert(s lower.Assert) error {
	if s.Sym == nil {
		return fmt.Errorf("%w: %s: the assertion is not declared where it was written", ErrNotAConstraint, e.host.describe())
	}
	ec := e.evalIn(s.Scope)
	if judged := e.host.caseAssertions(); judged != nil {
		judged.judge(e.ctx, ec, e.host.occurrence(), s)
		return nil
	}
	check := conditionCheck{
		sym:     s.Sym,
		kind:    "constraint",
		what:    "assertion",
		self:    ec.self,
		frames:  slices.Clone(ec.frames),
		negated: s.Node.IsNegated,

		occurrence: e.host.occurrence(),
	}
	_, err := e.ctx.evaluateConditions(check, e.ctx.conditionsOf(s.Sym, e.ctx.chainMembers(s.Sym, s.Scope)))
	return err
}

// declareUsage brings a body-local calc usage into force: the evaluation of it
// this execution of the body reads starts here, so an evaluation of the same
// usage from before the declaration was reached is discarded.
func (e *stmtEngine) declareUsage(stmt lower.DeclareUsage) error {
	// knownValues limitation: the `=` pins of a body-local calc usage are evaluated once per declaration and do not track later writes.
	sym, err := e.ctx.bodyUsageSymbol(stmt)
	if err != nil {
		return fmt.Errorf("%s: %w", e.host.describe(), err)
	}
	e.ctx.forgetCalcUsage(e.activation, sym)
	return nil
}

// branchFrame is the branch of a conditional a body paused in.
type branchFrame struct {
	elseBranch bool
	// control is what the condition read stood on, which the branch runs under.
	control []int64
}

func (*branchFrame) abandon(*Context) {
	// A branch frame holds nothing that abandoning it must release.
}

func (f *branchFrame) clone() bodyFrame { c := *f; return &c }

// ifStatement runs the branch its condition selects, or nothing when the
// condition is false and the conditional declared no else branch.
func (e *stmtEngine) ifStatement(stmt lower.If) (stmtFlow, error) {
	f, resumed, err := popFrame[*branchFrame](e.ctx)
	if err != nil {
		return flowNext, err
	}
	if !resumed {
		// The condition is evaluated outside both branches, so neither branch's
		// declarations are visible to it.
		holds, err := e.condition(stmt.ConditionID, stmt.Scope, "condition of 'if'")
		if err != nil {
			return flowNext, err
		}
		if !holds && stmt.Else == nil {
			return flowNext, nil
		}
		f = &branchFrame{elseBranch: !holds, control: e.ctx.standingOfFor(e.host.performer(), e.ctx.model.expressionFootprint(stmt.Scope, treeOf(e.exprs, stmt.ConditionID)), true)}
		e.ctx.guardPerformed()
	}
	branch := stmt.Then
	if f.elseBranch {
		branch = *stmt.Else
	}
	defer e.ctx.releaseControl(e.ctx.underControl(f.control))
	flow, err := e.block(branch)
	return flow, e.ctx.pausing(f, err)
}

// blockFrame is a block a body paused in: the frame its declarations went into,
// its activation, and the one around it.
type blockFrame struct {
	locals     map[string]Value
	cells      *bodyCells
	unvalued   map[string]bool
	held       map[*symbols.Symbol]string
	activation int64
	outer      int64
}

// abandon releases dependencies and activation state for a discarded block.
func (f *blockFrame) abandon(ctx *Context) {
	ctx.forgetBodyCells(f.cells)
	ctx.endActivation(f.activation)
}

func (f *blockFrame) clone() bodyFrame {
	c := *f
	if f.cells == nil {
		c.locals = maps.Clone(f.locals)
	}
	c.unvalued = maps.Clone(f.unvalued)
	c.held = maps.Clone(f.held)
	return &c
}

// enterBlock enters a frame and an activation for a block about to run, or the
// ones a paused block ran in; leave restores what was around them.
func (e *stmtEngine) enterBlock(f *blockFrame) (leave func(bool)) {
	if f.locals == nil {
		f.locals = e.env.enter()
		f.cells = e.env.cells[len(e.env.cells)-1]
		f.activation, f.outer = e.ctx.newActivation(), e.activation
	} else {
		e.env.frames = append(e.env.frames, f.locals)
		e.env.cells = append(e.env.cells, f.cells)
		e.env.unvalued = append(e.env.unvalued, f.unvalued)
		e.env.held = append(e.env.held, f.held)
	}
	e.activation = f.activation
	return func(forget bool) {
		f.unvalued = e.env.unvalued[len(e.env.unvalued)-1]
		f.cells = e.env.cells[len(e.env.cells)-1]
		f.held = e.env.held[len(e.env.held)-1]
		e.env.leave(e.ctx, forget)
		e.activation = f.outer
	}
}

// block runs a body-local block in a frame and an activation of its own, so a
// calc usage declared in it is evaluated once per execution of the block.
func (e *stmtEngine) block(block lower.Block) (stmtFlow, error) {
	f, _, err := popFrame[*blockFrame](e.ctx)
	if err != nil {
		return flowNext, err
	}
	if f == nil {
		f = &blockFrame{}
	}
	leave := e.enterBlock(f)
	flow, err := e.runBlock(block)
	if paused(err) {
		leave(false)
		e.ctx.pushPaused(f)
		return flow, err
	}
	if loop := e.testedBody(block); loop != nil && err == nil {
		leave(false)
		loop.ran.block = f
		return flow, nil
	}
	leave(true)
	e.ctx.endActivation(f.activation)
	return flow, err
}

// testedBody is the innermost loop under way where block is the action its `until`
// condition may read by name, else nil.
func (e *stmtEngine) testedBody(block lower.Block) *loopFrame {
	if len(e.loops) == 0 || block.Scope == nil {
		return nil
	}
	if loop := e.loops[len(e.loops)-1]; loop.tested != nil && loop.tested == block.Scope.Owner() {
		return loop
	}
	return nil
}

// runBlock runs a block's statements, or the token flow it states where a member
// of it is an action node rather than a statement: the host's where the body
// states its successions, else its nodes one after another.
func (e *stmtEngine) runBlock(block lower.Block) (stmtFlow, error) {
	switch {
	case block.Graph == nil && block.Order.Sequenced():
		return e.runWithOrder(block.Statements, block.Order)
	case block.Graph == nil:
		return e.run(block.Statements)
	case block.Stated && block.Own:
		return e.host.runFlow(block)
	case block.Stated:
		return e.host.runBlockFlow(e, block)
	}
	return e.blockFlow(block)
}

// flowNodeFrame is the node of a block's flow a body paused at, and the
// performances of it this pass still owes when it declares a count.
type flowNodeFrame struct {
	at   NodeRef
	reps int64
}

func (*flowNodeFrame) abandon(*Context) {
	// A flow node frame holds nothing that abandoning it must release.
}

func (f *flowNodeFrame) clone() bodyFrame { c := *f; return &c }

// blockFlow runs a block that is a token flow of its own (lower/block_graph.go):
// a token starts at the block's initial node and passes along the successions the
// block states, running each node it reaches until one succeeds to none; a body
// run one statement at a time yields between two nodes.
func (e *stmtEngine) blockFlow(block lower.Block) (stmtFlow, error) {
	graph := block.Graph
	f, resumed, err := popFrame[*flowNodeFrame](e.ctx)
	if err != nil {
		return flowNext, err
	}
	if !resumed {
		f = &flowNodeFrame{at: NodeRef{Graph: graph, ID: graph.InitialID()}}
		e.forgetPerformances(graph)
	}
	resumed = resumed && !e.ctx.yieldedHere()
	for f.at.ID != 0 {
		if err := e.yieldBody(); err != nil {
			return flowNext, e.ctx.pausing(f, err)
		}
		// A node reached spends a step, so a flow that does not end fails the run.
		if !resumed {
			if err := e.ctx.incrementStep(); err != nil {
				return flowNext, err
			}
			count, err := e.blockStepCount(graph, f.at.ID)
			if err != nil {
				return flowNext, err
			}
			f.reps = count
		}
		for ; f.reps > 0; f.reps-- {
			flow, err := e.blockNode(graph, f.at.ID, resumed)
			resumed = false
			if err != nil || flow == flowReturn {
				return flow, e.ctx.pausing(f, err)
			}
			e.bodyPerformed()
		}
		successors := graph.EdgesOf(f.at.ID)
		if len(successors) == 0 {
			return flowNext, nil
		}
		f.at.ID = successors[0].TargetID
	}
	return flowNext, nil
}

// forgetPerformances drops what an earlier run of the block left of graph's nodes, as an iteration
// before this one does: a node not performed yet in this run has nothing to read.
func (e *stmtEngine) forgetPerformances(graph *lower.ActionGraph) {
	owner := e.host.around()
	if owner == nil {
		return
	}
	maps.DeleteFunc(owner.subactions, func(at NodeRef, _ *actionFrame) bool { return at.Graph == graph })
	maps.DeleteFunc(owner.repeatedPerfs, func(at NodeRef, _ []*actionFrame) bool { return at.Graph == graph })
}

// blockStepCount returns the number of performances a node of a block's
// declaration-order flow owes this pass: its declared count, checked by the same
// rules an executor's flow applies.
func (e *stmtEngine) blockStepCount(graph *lower.ActionGraph, id program.NodeID) (int64, error) {
	if !graph.StatesMultiplicity(id) {
		return 1, nil
	}
	count, err := graph.StepCountOf(id, e.ctx.Semantics())
	if err == nil {
		err = graph.CheckStepOf(id, e.ctx.Semantics())
	}
	if err != nil {
		return 0, fmt.Errorf("%w: %w", errActionStepMultiplicity, err)
	}
	return count, nil
}

func (e *stmtEngine) yieldBody() error {
	if !e.host.yieldsBetweenStatements() {
		return nil
	}
	return e.ctx.yieldBody()
}

func (e *stmtEngine) bodyPerformed() {
	if e.host.yieldsBetweenStatements() {
		e.ctx.bodyPerformed()
	}
}

// blockNode runs one node of a block's flow: the host performs an action usage in
// a frame of its own; a run of statements runs in the frame the block entered.
// A node resumed keeps the trace level it opened.
func (e *stmtEngine) blockNode(graph *lower.ActionGraph, id program.NodeID, resumed bool) (stmtFlow, error) {
	if graph.StatementRun(id) {
		return e.runNode(graph, id, graph.BodyOf(id))
	}
	traced := false
	if tr := e.ctx.trace; tr != nil {
		if name := graph.NodeName(id); name != "" {
			if !resumed {
				tr.recordStatement("node " + name)
			}
			traced = true
		}
	}
	var flow stmtFlow
	var err error
	if graph.FormOf(id) == lower.FormUsage {
		flow, err = e.host.performNode(e, graph, id)
	} else {
		flow, err = e.runNode(graph, id, graph.BodyOf(id))
	}
	if traced && !paused(err) {
		e.ctx.trace.endStatement()
	}
	return flow, err
}

// enterActivation runs what follows in a new activation and returns the
// function restoring the enclosing one; for a run that cannot pause.
func (e *stmtEngine) enterActivation() func() {
	outer, entered := e.activation, e.ctx.newActivation()
	e.activation = entered
	return func() {
		e.ctx.endActivation(entered)
		e.activation = outer
	}
}

// loopFrame is a loop a body paused in: the frame of its body's declarations, the
// iteration under way with its activation, and the activation around the loop.
type loopFrame struct {
	locals     map[string]Value
	cells      *bodyCells
	unvalued   map[string]bool
	held       map[*symbols.Symbol]string
	iteration  int
	activation int64
	outer      int64
	// elements are what a `for` loop iterates over, evaluated once as it is entered.
	elements []Value
	// control is what the loop's condition or collection read stood on, which its
	// iterations run under.
	control []int64
	// perf is the loop's performance object and body the one of the iteration under
	// way, nil for a loop run without them (loop_performances.go).
	perf, body *Instance
	// tested is the action a conditional loop declares as its body, which an `until` condition
	// reads by name once it ran; nil for any other loop. ran is what it ran in.
	tested *symbols.Symbol
	ran    ranBody
}

// ranBody is where a loop's named body ran: the block its locals are in, and the performance
// it ran as where it states a flow. It is kept from the body's end to its iteration's.
type ranBody struct {
	block *blockFrame
	perf  *actionFrame
}

// abandon releases dependencies and activation state for a discarded loop, and
// ends its performance.
func (f *loopFrame) abandon(ctx *Context) {
	ctx.forgetBodyCells(f.cells)
	ctx.endActivation(f.activation)
	if f.body != nil {
		ctx.endPerformanceLife(f.body)
	}
	if f.perf != nil {
		ctx.endPerformanceLife(f.perf)
	}
}

func (f *loopFrame) clone() bodyFrame {
	c := *f
	if f.cells == nil {
		c.locals = maps.Clone(f.locals)
	}
	c.unvalued = maps.Clone(f.unvalued)
	c.held = maps.Clone(f.held)
	return &c
}

// syncLoopCells keeps the loop frame's cell store aligned with its local frame.
func (e *stmtEngine) syncLoopCells(f *loopFrame) {
	if depth := len(e.env.cells); depth > 0 {
		f.cells = e.env.cells[depth-1]
	}
}

// enterLoop enters the frame the loop's body declares into, or re-enters the one a
// paused loop ran in; leave restores what was around it.
func (e *stmtEngine) enterLoop(f *loopFrame) (leave func(bool)) {
	if f.locals == nil {
		f.locals = e.env.enter()
		f.cells = e.env.cells[len(e.env.cells)-1]
		f.outer = e.activation
	} else {
		e.env.frames = append(e.env.frames, f.locals)
		e.env.cells = append(e.env.cells, f.cells)
		e.env.unvalued = append(e.env.unvalued, f.unvalued)
		e.env.held = append(e.env.held, f.held)
	}
	return func(forget bool) {
		f.unvalued = e.env.unvalued[len(e.env.unvalued)-1]
		f.cells = e.env.cells[len(e.env.cells)-1]
		f.held = e.env.held[len(e.env.held)-1]
		e.env.leave(e.ctx, forget)
		e.activation = f.outer
		if forget && f.perf != nil {
			e.ctx.endPerformanceLife(f.perf)
		}
	}
}

// beginIteration opens one iteration of a loop, in an activation of its own so a
// usage read in it binds its inputs from this iteration's values; a paused
// iteration resumed keeps the activation and trace level it opened.
func (e *stmtEngine) beginIteration(f *loopFrame, resumed bool) {
	if !resumed {
		f.iteration++
		if tr := e.ctx.trace; tr != nil {
			tr.recordLoopIteration(f.iteration)
		}
		f.activation = e.ctx.newActivation()
	}
	e.activation = f.activation
}

// beginIterationBody begins the body occurrence of the iteration under way, where
// the loop is a performance.
func (e *stmtEngine) beginIterationBody(stmt lower.Loop, f *loopFrame) (err error) {
	f.body = nil
	if f.perf == nil {
		return nil
	}
	f.body, err = e.beginLoopBody(f.perf, stmt, f.activation)
	return err
}

// endIteration closes the iteration under way, unless it paused.
func (e *stmtEngine) endIteration(f *loopFrame, err error) {
	if paused(err) {
		return
	}
	if f.body != nil {
		e.ctx.endPerformanceLife(f.body)
		f.body = nil
	}
	if f.ran.block != nil {
		f.ran.block.abandon(e.ctx)
	}
	f.ran = ranBody{}
	e.ctx.endActivation(f.activation)
	e.activation = f.outer
	if tr := e.ctx.trace; tr != nil {
		tr.endStatement()
	}
}

// loop runs a loop to termination or to the `return` its body reaches. Every
// iteration spends one step of the budget, so a non-terminating loop fails with
// ErrStepLimitExceeded instead of hanging its caller. A body run one statement
// at a time yields between two iterations as between two statements of one.
func (e *stmtEngine) loop(stmt lower.Loop) (stmtFlow, error) {
	if stmt.Kind == ast.LoopFor {
		return e.forLoop(stmt)
	}
	f, resumed, err := popFrame[*loopFrame](e.ctx)
	if err != nil {
		return flowNext, err
	}
	if !resumed {
		f = &loopFrame{tested: stmt.BodyAction}
		if f.perf, err = e.beginLoopPerformance(stmt); err != nil {
			return flowNext, err
		}
	}
	e.loops = append(e.loops, f)
	defer func() { e.loops = e.loops[:len(e.loops)-1] }()
	resumed = resumed && !e.ctx.yieldedHere()
	leave := e.enterLoop(f)
	preserve := false
	defer func() { leave(!preserve) }()

	for {
		if err := e.yieldBody(); err != nil {
			preserve = true
			return flowNext, e.ctx.pausing(f, err)
		}
		if !resumed {
			if err := e.ctx.incrementStep(); err != nil {
				return flowNext, err
			}
		}
		flow, done, err := e.iteration(stmt, f, resumed)
		resumed = false
		if err != nil || done || flow == flowReturn {
			preserve = paused(err)
			return flow, e.ctx.pausing(f, err)
		}
		e.bodyPerformed()
	}
}

// iteration runs one iteration of a conditional loop, reporting whether the
// loop's condition ended it; one resumed goes on with its body.
func (e *stmtEngine) iteration(stmt lower.Loop, f *loopFrame, resumed bool) (flow stmtFlow, done bool, err error) {
	e.beginIteration(f, resumed)
	defer func() { e.endIteration(f, err) }()

	if !resumed {
		if stmt.Kind == ast.LoopWhile {
			holds, err := e.loopCondition(stmt.ConditionID, stmt.Body.Scope, ranBody{}, "condition of 'while'")
			if err != nil {
				return flowNext, true, err
			}
			if !holds {
				return flowNext, true, nil
			}
			f.control = e.ctx.standingOfFor(e.host.performer(), e.ctx.model.expressionFootprint(stmt.Body.Scope.LoopGuard(), treeOf(e.exprs, stmt.ConditionID)), true)
		}
		if err := e.beginIterationBody(stmt, f); err != nil {
			return flowNext, true, err
		}
		clear(f.locals)
		e.syncLoopCells(f)
		e.ctx.resetBodyCells(f.cells)
	}
	control := e.ctx.underControl(f.control)
	flow, err = e.runBlock(stmt.Body)
	e.ctx.releaseControl(control)
	e.syncLoopCells(f)
	if err != nil || flow == flowReturn {
		return flow, true, err
	}

	// An `until` condition is tested after the iteration: the `loop` form keeps
	// it in Condition, a `while` loop carrying one keeps it in Until.
	untilID := stmt.UntilID
	if stmt.Kind == ast.LoopUntil {
		untilID = stmt.ConditionID
	}
	if untilID != 0 {
		holds, err := e.loopCondition(untilID, stmt.Body.Scope, f.ran, "condition of 'until'")
		if err != nil {
			return flowNext, true, err
		}
		f.control = unionSerials(f.control, e.ctx.standingOfFor(e.host.performer(), e.ctx.model.expressionFootprint(stmt.Body.Scope.LoopGuard(), treeOf(e.exprs, untilID)), true))
		return flowNext, holds, nil
	}
	return flowNext, false, nil
}

// forLoop runs the body once per element of the loop's collection, with the
// element bound to the loop's variable in the body's own frame.
func (e *stmtEngine) forLoop(stmt lower.Loop) (stmtFlow, error) {
	if !stmt.Bound {
		return flowNext, fmt.Errorf("%s: 'for' loop declares no iteration variable", e.host.describe())
	}
	f, resumed, err := popFrame[*loopFrame](e.ctx)
	if err != nil {
		return flowNext, err
	}
	if !resumed {
		// The collection is evaluated once, before the loop is entered, so the
		// iteration is over the value the loop started with.
		value, err := e.eval(stmt.CollectionID, stmt.Scope)
		if err != nil {
			return flowNext, fmt.Errorf("eval 'for' collection: %w", err)
		}
		elements, err := forElements(value)
		if err != nil {
			return flowNext, fmt.Errorf("%s: %w", e.host.describe(), err)
		}
		f = &loopFrame{elements: elements, control: e.ctx.standingOfFor(e.host.performer(), e.ctx.model.expressionFootprint(stmt.Scope, treeOf(e.exprs, stmt.CollectionID)), true)}
		if f.perf, err = e.beginLoopPerformance(stmt); err != nil {
			return flowNext, err
		}
		if len(elements) == 0 {
			e.bodyPerformed()
		}
	}
	e.loops = append(e.loops, f)
	defer func() { e.loops = e.loops[:len(e.loops)-1] }()
	resumed = resumed && !e.ctx.yieldedHere()
	leave := e.enterLoop(f)
	preserve := false
	defer func() { leave(!preserve) }()

	for f.iteration < len(f.elements) || resumed {
		if err := e.yieldBody(); err != nil {
			preserve = true
			return flowNext, e.ctx.pausing(f, err)
		}
		if !resumed {
			if err := e.ctx.incrementStep(); err != nil {
				return flowNext, err
			}
		}
		flow, err := e.forIteration(stmt, f, resumed)
		resumed = false
		if err != nil || flow == flowReturn {
			preserve = paused(err)
			return flow, e.ctx.pausing(f, err)
		}
		e.bodyPerformed()
	}
	return flowNext, nil
}

// forIteration runs the body once for the next element of the loop's collection;
// one resumed goes on with its body.
func (e *stmtEngine) forIteration(stmt lower.Loop, f *loopFrame, resumed bool) (flow stmtFlow, err error) {
	e.beginIteration(f, resumed)
	defer func() { e.endIteration(f, err) }()
	if !resumed {
		if err := e.beginIterationBody(stmt, f); err != nil {
			return flowNext, err
		}
		clear(f.locals)
		e.syncLoopCells(f)
		e.ctx.resetBodyCells(f.cells)
		f.locals[stmt.Variable] = f.elements[f.iteration-1]
		e.env.hold(e.ctx, stmt.VariableSymbol, stmt.Variable)
	}
	control := e.ctx.underControl(f.control)
	flow, err = e.runBlock(stmt.Body)
	e.ctx.releaseControl(control)
	e.syncLoopCells(f)
	return flow, err
}

// stmtLabel names a statement for a trace by what it does and, where it has
// one, the feature or loop variable it acts on.
func stmtLabel(stmt lower.Statement) string {
	switch s := stmt.(type) {
	case lower.Send:
		return "send"
	case lower.Assign:
		if s.Chain != nil {
			return "assign " + s.Chain.Text
		}
		return "assign " + s.Target
	case lower.Declare:
		return "declare " + s.Name
	case lower.DeclareUsage:
		return "declare calc " + s.Name
	case lower.Return:
		return "return"
	case lower.Block:
		return "action body"
	case lower.If:
		return "if"
	case lower.Loop:
		return lower.LoopLabel(s.Kind, s.Variable, s.Conditioned())
	case lower.Effect:
		return s.Kind.String()
	case lower.Assert:
		return "assert " + ActionNodeName(s.Node)
	case lower.Unsupported:
		return s.Description
	default:
		return fmt.Sprintf("%T", stmt)
	}
}

// forElements returns the elements a `for` loop visits, in visiting order: a
// sequence in the order the expression built it (a range ascending, a filter as
// the collection it filtered), and a set in its canonical order since a set
// carries no order of its own. A `for` input that is not a collection is
// reported rather than read as the one-element collection elementsOf coerces
// it to: iterating a scalar is a modelling error, and a single silent
// iteration hides it.
func forElements(value Value) ([]Value, error) {
	switch value.Kind {
	case ValSequence:
		if value.Sequence() == nil {
			return nil, nil
		}
		return value.Sequence().Elements(), nil
	case ValSet:
		if value.Set() == nil {
			return nil, nil
		}
		return value.Set().Elements(), nil
	case ValNull:
		// An absent value holds no elements, which is the empty collection: zero
		// iterations, not an error.
		return nil, nil
	default:
		return nil, fmt.Errorf("%w: 'for' iterates a collection, and %s is not one",
			ErrTypeMismatch, DescribeValue(value))
	}
}

// condition evaluates a loop or branch condition. A condition that is not
// Boolean is a type error the typecheck pass reports (passes/typecheck.go
// checkBehaviorMember); an execution that reaches one was never checked, so it
// is reported here rather than coerced.
func (e *stmtEngine) condition(id program.ExprID, scope *symbols.Scope, what string) (bool, error) {
	return e.conditionIn(e.evalIn(scope), id, what)
}

// conditionIn is condition in the evaluation context ec.
func (e *stmtEngine) conditionIn(ec *EvalContext, id program.ExprID, what string) (bool, error) {
	if id == 0 {
		return false, fmt.Errorf("%s: %s is missing", e.host.describe(), what)
	}
	value, err := ec.evalPayload(id)
	if err != nil {
		return false, fmt.Errorf("eval %s: %w", what, err)
	}
	value = soleElement(value)
	if value.Kind != ValConst || value.Const.Kind != semantics.ValBool {
		return false, fmt.Errorf("%s: %s must evaluate to a Boolean, got %s",
			e.host.describe(), what, describeOperand(value))
	}
	return value.Const.Bool, nil
}

// loopCondition evaluates a condition of the loop whose body is entered innermost: outside the frame of a
// `{ … }` body, whose names it has no sight of (Scope.LoopGuard), and reading a named body from where it ran.
func (e *stmtEngine) loopCondition(id program.ExprID, body *symbols.Scope, ran ranBody, what string) (bool, error) {
	guard := body.LoopGuard()
	if ran.block != nil {
		return e.testedCondition(id, guard, ran, what)
	}
	if guard == body || len(e.env.frames) == 0 {
		return e.condition(id, guard, what)
	}
	env, top := e.env, len(e.env.frames)-1
	locals, cells, held, unvalued := env.frames[top], env.cells[top], env.held[top], env.unvalued[top]
	env.frames, env.cells, env.held, env.unvalued = env.frames[:top], env.cells[:top], env.held[:top], env.unvalued[:top]
	defer func() {
		env.frames, env.cells = append(env.frames, locals), append(env.cells, cells)
		env.held, env.unvalued = append(env.held, held), append(env.unvalued, unvalued)
	}()
	return e.condition(id, guard, what)
}

// testedCondition evaluates a loop's condition with its named body's locals entered, for the bindings
// among them to derive from, and answering to the body's name alone.
func (e *stmtEngine) testedCondition(id program.ExprID, scope *symbols.Scope, ran ranBody, what string) (bool, error) {
	iteration := e.activation
	defer e.enterBlock(ran.block)(false)
	e.activation = iteration
	ec := e.evalIn(scope)
	top := len(ec.frames) - 1
	ec.ranBody = []frame{ec.frames[top]}
	if ran.perf != nil {
		ec.ranBody = append(ec.ranBody, performanceFrame(ran.perf))
	}
	ec.frames = ec.frames[:top]
	return e.conditionIn(ec, id, what)
}

// checkBodyDeclaration checks a body-local declaration's value against its declaration,
// held in its multiplicity's shape except in a calculation body, whose features are held
// as computed (write_conformance.go checkTargetHeld).
func (e *stmtEngine) checkBodyDeclaration(scope *symbols.Scope, name string, value *Value) error {
	_, calc := e.host.(*calcStmtHost)
	return e.ctx.checkBodyDeclarationHeld(scope, e.host.describe, name, value, !calc)
}

// checkDeclared checks the value a declaration binds against the feature it declares:
// the one named in its scope, or the redefining feature of a restated declaration.
func (e *stmtEngine) checkDeclared(s lower.Declare, value *Value) error {
	if !s.Restated {
		return e.checkBodyDeclaration(s.Scope, s.Name, value)
	}
	return e.ctx.checkRestatedDeclaration(s, e.host.describe, value)
}

// declaredIn is the context a declaration's value is evaluated in: evalIn its scope. A
// restated one also reads, of the values held where the calc runs, those its expression
// names where it is written: the features of the behaviors the calc stating it is nested in.
func (e *stmtEngine) declaredIn(s lower.Declare) *EvalContext {
	ec := e.evalIn(s.Scope)
	site := e.env.restating
	if !s.Restated || len(e.env.enclosing) > 0 || site.empty() {
		return ec
	}
	stating := enclosingBehavior(s.Symbol)
	if len(site.frames) > 0 {
		frames := make([]frame, 0, len(site.frames)+len(ec.frames))
		for _, f := range site.frames {
			visible := f.visibleNames()
			for name := range visible {
				if !e.ctx.boundAround(f, s.Scope, name, stating) {
					delete(visible, name)
				}
			}
			f.visible = visible
			frames = append(frames, f)
		}
		ec.frames = append(frames, ec.frames...)
	}
	if ec.features == nil {
		for name, feature := range site.features {
			if e.ctx.statedAround(s.Scope, name, stating) != nil {
				if ec.features == nil {
					ec.features = make(map[string]scopedExpr)
				}
				ec.features[name] = feature
			}
		}
	}
	return ec
}

// statingSite is the values held where a calc is read or invoked: the frames of the
// evaluation reading it and the features of the element that evaluation is of.
type statingSite struct {
	frames   []frame
	features map[string]scopedExpr
}

func (site statingSite) empty() bool { return len(site.frames) == 0 && len(site.features) == 0 }

// statingSite is the site of a calc read or invoked here, the frames copied since
// the evaluation reuses their storage.
func (ec *EvalContext) statingSite() statingSite {
	return statingSite{frames: slices.Clone(wholeFrames(ec.frames)), features: ec.features}
}

// boundAround reports whether f binds, under name, a feature of a behavior around the calc
// stating that f holds a run of: name as written in scope, or a name written there that f
// binds under name.
func (ctx *Context) boundAround(f frame, scope *symbols.Scope, name string, stating *symbols.Symbol) bool {
	if ctx.heldAround(f, scope, name, stating) {
		return true
	}
	for written, bound := range f.aliases {
		if bound == name && ctx.heldAround(f, scope, written, stating) {
			return true
		}
	}
	return false
}

// heldAround reports whether name, written in scope, denotes a feature of a behavior the
// calc stating is nested in, of which f holds a run or plain bindings.
func (ctx *Context) heldAround(f frame, scope *symbols.Scope, name string, stating *symbols.Symbol) bool {
	owner := ctx.statedAround(scope, name, stating)
	return owner != nil && (f.running() == nil && len(f.merged) == 0 || f.runs(ctx, owner))
}

// statedAround is the behavior the calc stating is nested in that name, written in scope,
// denotes a feature of: one its expressions read from that behavior's run. nil for none.
func (ctx *Context) statedAround(scope *symbols.Scope, name string, stating *symbols.Symbol) *symbols.Symbol {
	sym, ok := ctx.model.resolvedName(scope, name, nil)
	if !ok {
		return nil
	}
	return ctx.behaviorAround(sym, stating)
}

// behaviorAround is the behavior sym is a feature of when stating is nested in it or in one
// specializing it, nil otherwise.
func (ctx *Context) behaviorAround(sym, stating *symbols.Symbol) *symbols.Symbol {
	if sym == nil {
		return nil
	}
	owner := enclosingBehavior(sym)
	if owner == nil {
		return nil
	}
	// A part or a package around the calc is no run: its features are read as declared.
	for around := enclosingBehavior(stating); holdsRunningValues(around) || isConstraintSymbol(around); around = enclosingBehavior(around) {
		if ctx.isOrSpecializes(around, owner) {
			return owner
		}
	}
	return nil
}

// assign runs an assignment statement and returns the value it wrote.
func (e *stmtEngine) assign(s lower.Assign) (value Value, err error) {
	if s.Target == "" {
		return value, fmt.Errorf("%s: unsupported assignment target", e.host.describe())
	}
	if err := e.ctx.checkAssignable(e.host.describe, s); err != nil {
		return value, err
	}
	value, err = e.eval(s.ValueID, s.Scope)
	if err != nil {
		return value, fmt.Errorf("eval assignment RHS: %w", err)
	}
	// A chained target writes the object its chain reaches, whatever the body
	// declares of the name it starts from, so no host binding applies to it.
	if s.Chain != nil {
		return value, e.host.assignChain(e.evalIn(s.Scope), s, value)
	}
	// A qualified target names the feature on the object its qualifier denotes:
	// the performance running that def (`Probe::count` is the Probe run's own
	// count), else the performing object (`Scope::azimuth` on a Scope), as a
	// name shadowed by a nearer declaration still reaches it.
	if s.Qualified {
		return value, e.assignQualified(s, value)
	}
	target := s.Target
	feature := e.targetFeature(s)
	depth, local, resolved := 0, false, false
	if feature != nil {
		// The feature decides the binding written, under the one name it is bound
		// by: neither a nearer redeclaration nor its short name is another binding.
		if depth, target, local = e.env.heldLocal(feature); local {
			resolved = true
		} else if target, resolved = e.env.data.heldName(feature); !resolved {
			target = boundName(feature, s.Target)
		}
	}
	if !resolved {
		depth, local = e.env.namedLocal(target, feature)
	}
	// A constraint's performance writes no run around it, so its host refuses the name.
	_, verdict := e.host.(*constraintStmtHost)
	if !resolved && !local && target != s.Target && !verdict {
		// A declaration between this run and the one holding the feature may take its
		// name, so that run is written as holding the feature, not by the name.
		if written, err := e.evalIn(s.Scope).writeHeld(feature, value); written || err != nil {
			return value, err
		}
	}
	if local {
		return e.assignLocal(s, depth, target, value)
	}
	// An output is bound by the host even when the body's data holds it, so a
	// second binding is reported; a block-local of the name shadows it.
	if !e.host.declaredOutput(target) {
		if e.env.data.has(target) {
			return value, e.host.assignData(e.env, target, value, s)
		}
	}
	return value, e.host.assignOuter(e.env, target, value, s)
}

// assignQualified writes value to the feature a qualified target names on the object
// its qualifier denotes.
func (e *stmtEngine) assignQualified(s lower.Assign, value Value) error {
	ec := e.evalIn(s.Scope)
	if !e.env.data.runs(ec.ctx, s.Owner) {
		return e.host.assignForeign(ec, s, value)
	}
	// The qualifier denoting this body's own run makes the write the
	// unqualified one: the host writes and streams it as `assign n := 3`.
	if !e.host.declaredOutput(s.Target) && !e.env.rootDeclares(s.Target) && e.env.data.has(s.Target) {
		return e.host.assignData(e.env, s.Target, value, s)
	}
	return e.host.assignOuter(e.env, s.Target, value, s)
}

// assignLocal writes value to the block-local target held depth blocks out.
func (e *stmtEngine) assignLocal(s lower.Assign, depth int, target string, value Value) (Value, error) {
	if err := e.ctx.checkBodyWrite(e.host, s, &value); err != nil {
		return value, err
	}
	e.env.writeLocal(e.ctx, depth, target, value)
	if mirror, ok := e.host.(rootLocalMirror); ok && depth == 0 {
		return value, mirror.mirrorRootLocal(target, value)
	}
	return value, nil
}

// targetFeature is the feature a plain assignment's target resolves to where it was
// written, nil for a name declaring none there.
func (e *stmtEngine) targetFeature(s lower.Assign) *symbols.Symbol {
	if target, ok := e.ctx.writeTargetIn(s.Scope, s.Target); ok {
		return target.feature
	}
	return nil
}

// assignRecorder records assignments made while stepping an action token.
type assignRecorder interface {
	recordAssign(feature string, value Value)
}

// noteAssign records in the trace the value an assignment wrote, under the
// action token stepping the statement where one is.
// heldAfterAssign is what the target holds once written, as the write shaped it, read as a
// reader of the target would; a chained target is not read back and keeps the value written.
func (e *stmtEngine) heldAfterAssign(s lower.Assign, written Value) Value {
	if e.ctx.trace == nil || s.Chain != nil {
		return written
	}
	ec := e.evalIn(s.Scope)
	if !s.Qualified {
		if held, ok, err := ec.Lookup(s.Target); err == nil && ok {
			return held
		}
		return written
	}
	if held, ok, err := ec.frameFeatureValue(s.Owner, s.Feature); err == nil && ok {
		return held
	}
	if self := ec.self; self != nil && ec.ctx.isOrSpecializes(self.Type, s.Owner) {
		if held, ok, err := ec.selfFeatureValue(s.Target); err == nil && ok {
			return held
		}
	}
	return written
}

func (e *stmtEngine) noteAssign(feature string, value Value) {
	if e.ctx.trace == nil {
		return
	}
	if host, ok := e.host.(assignRecorder); ok {
		host.recordAssign(feature, value)
	}
}
