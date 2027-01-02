package runtime

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// calcMemberDecl is the type and multiplicity a calc's parameter or output
// declares, and the calc whose declaration states them.
type calcMemberDecl struct {
	Target *writeTarget
	Owner  *symbols.Symbol
	// multStated: Target.mult is declared rather than the assumed 1..1.
	multStated bool
	// effective: Target.mult is a bare parameter's effective range (SysML v2 §7.6.3).
	effective bool
}

// redeclaring refines the declaration d redeclares: a redeclaration stating no
// type or multiplicity keeps the redeclared feature's (KerML 1.0 §7.3.4.5).
func (d calcMemberDecl) redeclaring(redeclared calcMemberDecl) calcMemberDecl {
	if d.Target == nil {
		return redeclared
	}
	if redeclared.Target == nil {
		return d
	}
	if d.Target.typ == nil {
		d.Target.typ = redeclared.Target.typ
	}
	if !d.multStated && !d.effective {
		d.Target.mult, d.multStated, d.effective = redeclared.Target.mult, redeclared.multStated, redeclared.effective
	}
	return d
}

// holdsCollection reports whether the declaration's effective multiplicity is above one,
// so it holds its values as a collection rather than a scalar.
func (d *calcMemberDecl) holdsCollection() bool {
	return d.Target != nil && (d.multStated || d.effective) && !d.Target.mult.AtMostOne()
}

// statesCollection reports a declaration written with a multiplicity above one, whose
// body is written over a collection; a bare parameter holds its one value as a scalar does.
func (d *calcMemberDecl) statesCollection() bool {
	return d.Target != nil && d.multStated && !d.Target.mult.AtMostOne()
}

// check reports a value outside the declared multiplicity, type or uniqueness, described by
// what (asked only on refusal, a binding being the hot path); unknown: not judged.
// A declaration holding at most one value holds the sole element of a collection; one stating
// a multiplicity above one holds a collection; one stating none holds the value as computed.
func (d *calcMemberDecl) check(ctx *Context, value *Value, what func() string) error {
	if d.Target == nil {
		return nil
	}
	if msg := ctx.writeCountRefusal(d.Target, value); msg != "" {
		return fmt.Errorf("%s: %w: %s", what(), ErrMultiplicityViolation, msg)
	}
	if d.Target.mult.AtMostOne() || d.holdsCollection() {
		if err := ctx.shapeForTarget(d.Target, value); err != nil {
			return fmt.Errorf("%s: %w", what(), err)
		}
	}
	if refusal, refused := ctx.writeTypeRefusal(DeclScope(d.Owner), d.Target.typ, value, admitWritten); refused {
		return fmt.Errorf("%s: %w: %s", what(), ErrTypeMismatch, refusal)
	}
	if err := ctx.holdForDeclared(value, d.Target.typ); err != nil {
		return fmt.Errorf("%s: %w", what(), err)
	}
	if msg := ctx.uniquenessRefusal(d.Target.unique, d.Target.holdsSet, value); msg != "" {
		return fmt.Errorf("%s: %w: %s", what(), ErrUniquenessViolation, msg)
	}
	return nil
}

// admits reports a value the declaration cannot hold as a declared feature value: more or fewer
// values than its multiplicity, one not of its type, or a repeat. what names the binding; scope answers its names.
func (d calcMemberDecl) admits(ctx *Context, scope *symbols.Scope, what string, value Value) error {
	if d.Target == nil {
		return nil
	}
	if msg := ctx.writeCountRefusal(d.Target, &value); msg != "" {
		return fmt.Errorf("%s: %w: %s", what, ErrMultiplicityViolation, msg)
	}
	if typ := d.Target.typ; typ != nil {
		for _, element := range elementsOf(value) {
			conforms, _, err := ctx.valueConforms(scope, &element, typ, admitDeclared)
			if err != nil {
				return fmt.Errorf("%s: %w", what, err)
			}
			if !conforms {
				return fmt.Errorf("%s: %w: %s is not a %s", what, ErrTypeMismatch, ctx.elementText(element), SymbolText(typ))
			}
		}
	}
	if msg := ctx.uniquenessRefusal(d.Target.unique, d.Target.holdsSet, &value); msg != "" {
		return fmt.Errorf("%s: %w: %s", what, ErrUniquenessViolation, msg)
	}
	return nil
}

// elementText names one value in a refusal: an object by its carrier label, a value by what it is.
func (ctx *Context) elementText(element Value) string {
	if id, ok := element.Object(); ok {
		if inst := ctx.instances[id]; inst != nil && inst.Type != nil {
			return ctx.carrierLabels([]carrier{{instance: inst}})[0]
		}
	}
	return fmt.Sprintf("%s (%s)", FormatValue(element), DescribeValue(element))
}

// boundMemberDecl is what a member of owner declares for a value bound to it, folded along the
// features it redefines, most specific first: a redeclaration keeps the type and multiplicity it omits.
func (ctx *Context) boundMemberDecl(owner *symbols.Symbol, features []*symbols.Symbol) calcMemberDecl {
	var decl calcMemberDecl
	for i := len(features) - 1; i >= 0; i-- {
		decl = ctx.calcMemberDeclFor(owner, features[i], features[i].Name).redeclaring(decl)
	}
	return decl
}

// calcMemberDeclFor is what the member sym of link declares for a value bound to it.
func (ctx *Context) calcMemberDeclFor(link, sym *symbols.Symbol, name string) calcMemberDecl {
	mult, stated := ctx.extractMultiplicity(sym)
	effective := false
	if !stated && semantics.IsOutputParameter(sym) {
		// What a calc answers with is held in its effective multiplicity (SysML v2 §7.6.3,
		// §7.19.2); an input is bound as the argument came.
		mult, effective = ctx.model.semantics.EffectiveParameterRange(sym), true
	}
	return calcMemberDecl{
		Target:     ctx.newWriteTarget(sym, name, mult),
		Owner:      link,
		multStated: stated,
		effective:  effective,
	}
}

// loadedCalc is the runtime's hold on a lowered calc: its program.Calc, the
// trees its body and expressions still are, and what the runtime builds per calc.
type loadedCalc struct {
	*program.Calc
	*lower.CalcTrees
	// paramDecls and outputDecls are what a value bound to each parameter and
	// output answers to, folded along the declarations the record lists for it.
	paramDecls  []calcMemberDecl
	outputDecls []calcMemberDecl
	// ResultDecl is what the result answers to: its own `return`, else the result
	// parameter it inherits (SysML v2 §7.19.2), ultimately Evaluation::result [0..*].
	ResultDecl      calcMemberDecl
	statementOrders sync.Map
	// Uncomputed says why the calc computes nothing (no body, no bound output);
	// the calc is still a function value, and invoking it reports this.
	Uncomputed error
	// Tool is the ToolExecution the calc carries, when it is computed by an
	// external tool rather than by a body it need not state.
	Tool *toolExecution
	// compiled is the body in the compiled tier once compileState says it is
	// eligible; a shape found ineligible keeps the evaluator for good.
	compiled     *compiledCalc
	compileState compileState
	// ineligibleWhy says what kept the body out of the compiled tier.
	ineligibleWhy string
	// members indexes the chain's named members by binding name, built on first use.
	members map[*symbols.Symbol]string
	// restated reports a body holding a declaration a more specific calc restates.
	restated bool
	// hosted reports a usage declared in a constraint's body, whose own bindings
	// read the evaluation invoking it: no run of the constraint encloses it.
	hosted bool
	// closes is closesOverBody's answer, settled on first use.
	closes     bool
	closesOnce sync.Once
}

// resultExpr is the expression a binding connector binds to `result`, nil for none.
func (shape *loadedCalc) resultExpr() ast.Node {
	return shape.Expr(shape.Result)
}

// calcEnv is what lowering a calc reads of this context's model.
func (ctx *Context) calcEnv() lower.CalcEnv {
	return lower.CalcEnv{Semantics: ctx.model.semantics, Resolver: ctx.model.resolver, Realized: ctx.frameDeclared}
}

// calcShapeOf resolves the invocation interface of a calc symbol: its
// positional input parameters (own and inherited, with defaults) and its result
// expression. A calc computing nothing is an error. The result is memoized per symbol.
func (ctx *Context) calcShapeOf(sym *symbols.Symbol) (*loadedCalc, error) {
	shape, err := ctx.calcInterfaceOf(sym)
	if err != nil {
		return nil, err
	}
	if shape.Uncomputed != nil {
		return nil, shape.Uncomputed
	}
	return shape, nil
}

// calcInterfaceOf is calcShapeOf for a calc that may compute nothing — an
// abstract calc, or one awaiting a body — whose shape records why in Uncomputed.
func (ctx *Context) calcInterfaceOf(sym *symbols.Symbol) (*loadedCalc, error) {
	if sym == nil || sym.Decl == nil {
		return nil, fmt.Errorf("%w: invalid symbol", ErrNotACalc)
	}
	if cached, ok := ctx.model.calcShapes[sym]; ok {
		return cached, nil
	}

	name := ctx.QualifiedName(sym)
	if !lower.IsCalcDecl(sym.Decl) && !ctx.calcTypedFeature(sym) {
		return nil, fmt.Errorf("%w: %s is %s, not a calc definition or usage", ErrNotACalc, name, describeDecl(sym.Decl))
	}
	label := lower.CalcKind(sym) + " " + name
	if conflict := ctx.model.semantics.ResultExpressionConflict(sym); conflict != nil {
		if conflict.Stated > 1 {
			return nil, fmt.Errorf("%w: %s states %d result expressions",
				errConflictingResultExpressions, label, conflict.Stated)
		}
		names := make([]string, len(conflict.Owners))
		for i, owner := range conflict.Owners {
			names[i] = ctx.QualifiedName(owner)
		}
		return nil, fmt.Errorf("%w: %s states or inherits a result expression from each of %s",
			errConflictingResultExpressions, label, strings.Join(names, ", "))
	}
	calc, trees := lower.ToCalc(sym, ctx.calcEnv())
	shape := ctx.loadCalc(calc, trees)
	if at := calc.ResultOutputIndex(); at >= 0 {
		shape.ResultDecl = shape.outputDecls[at]
	} else if inherited := ctx.model.semantics.ResultParameterOf(sym); inherited != nil {
		shape.ResultDecl = ctx.calcMemberDeclFor(sym, inherited, program.ResultOutputName)
		if ctx.model.semantics.IsKindBaseParameter(sym, inherited) {
			// The kind base's result (`Evaluation::result : Anything`) types nothing.
			shape.ResultDecl.Target.typ = nil
		}
	} else {
		// Nothing to inherit (no library): the effective default is `[0..*]`.
		shape.ResultDecl = calcMemberDecl{Target: &writeTarget{name: program.ResultOutputName, mult: semantics.UnboundedRange()}, Owner: sym, effective: true}
	}
	// Only a calc computes by tool; a case always runs its body.
	if calc.Kind == "calc" {
		tool, err := ctx.toolExecutionOf(sym)
		if err != nil {
			return nil, err
		}
		shape.Tool = tool
	}
	// A calc computes nothing unless it returns or binds an output; a case also
	// computes through its steps, or answers with its verdicts alone, and a
	// library function the runtime implements natively computes through that.
	// One that computes nothing leaves its result parameter without a value.
	performs := calc.IsCase() && (calc.StepCount > 0 || ctx.analysisChecks(sym))
	_, native := ctx.libraryFunctionFor(sym)
	computes := calc.Returns || len(calc.BodyOutputs) > 0 || calc.Result != 0 || calc.HasInitialOutput() || performs || native
	switch {
	case computes || shape.Tool != nil:
	case len(calc.Outputs) > 0 && calc.ResultOutput() == nil:
		shape.Uncomputed = fmt.Errorf("%w: %s binds none of its outputs (%s)",
			ErrNoValue, label, calc.OutputNames())
	default:
		shape.Uncomputed = fmt.Errorf("%w: %s has no return expression%s", ErrNoValue, label, lower.UnboundResultHint(calc.Chain))
	}

	ctx.model.calcShapes[sym] = shape
	return shape, nil
}

// loadCalc takes a lowered calc into the runtime: the declarations its members
// answer to, folded, and the statement orders its body states.
func (ctx *Context) loadCalc(calc *program.Calc, trees *lower.CalcTrees) *loadedCalc {
	shape := &loadedCalc{Calc: calc, CalcTrees: trees}
	shape.paramDecls = make([]calcMemberDecl, len(calc.Params))
	for i := range calc.Params {
		shape.paramDecls[i] = ctx.memberDecl(calc.Params[i].Declarations)
	}
	shape.outputDecls = make([]calcMemberDecl, len(calc.Outputs))
	for i := range calc.Outputs {
		shape.outputDecls[i] = ctx.memberDecl(calc.Outputs[i].Declarations)
	}
	if len(shape.Steps) > 0 && trees.BodyOrder != nil {
		shape.statementOrders.Store(&shape.Steps[0], trees.BodyOrder)
	}
	indexCalcStatementOrders(&shape.statementOrders, shape.Steps)
	for _, stmt := range shape.Body {
		if declared, ok := stmt.(lower.Declare); ok && declared.Restated {
			shape.restated = true
		}
	}
	shape.hosted = isConstraintSymbol(enclosingBehavior(shape.Sym))
	return shape
}

// memberDecl folds what a member declares along its declarations, most general
// first: a redeclaration stating no type or multiplicity keeps the redeclared feature's.
func (ctx *Context) memberDecl(members []program.CalcMember) calcMemberDecl {
	var decl calcMemberDecl
	for _, m := range members {
		decl = ctx.calcMemberDeclFor(m.Owner, m.Feature, m.Name).redeclaring(decl)
	}
	return decl
}

func indexCalcStatementOrders(orders *sync.Map, stmts []lower.Statement) {
	for _, stmt := range stmts {
		switch s := stmt.(type) {
		case lower.If:
			indexCalcBlockOrder(orders, s.Then)
			if s.Else != nil {
				indexCalcBlockOrder(orders, *s.Else)
			}
		case lower.Loop:
			indexCalcBlockOrder(orders, s.Body)
		case lower.Block:
			indexCalcBlockOrder(orders, s)
		}
	}
}

func indexCalcBlockOrder(orders *sync.Map, block lower.Block) {
	if len(block.Statements) > 0 && block.Order != nil {
		orders.Store(&block.Statements[0], block.Order)
	}
	if block.Graph != nil {
		indexCalcGraphOrders(orders, block.Graph, make(map[*lower.ActionGraph]bool))
	}
	indexCalcStatementOrders(orders, block.Statements)
}

func indexCalcGraphOrders(orders *sync.Map, graph *lower.ActionGraph, seen map[*lower.ActionGraph]bool) {
	if graph == nil || seen[graph] {
		return
	}
	seen[graph] = true
	ids := graph.NodeIDs()
	for _, id := range ids {
		order, stmts := graph.StatementOrderOf(id), graph.BodyOf(id)
		if order == nil {
			continue
		}
		if len(stmts) > 0 {
			orders.Store(&stmts[0], order)
		}
		indexCalcStatementOrders(orders, stmts)
	}
	for _, id := range ids {
		if subflow := graph.SubflowOf(id); subflow != nil {
			indexCalcGraphOrders(orders, subflow.Graph, seen)
		}
	}
}

// calcArgs are the arguments of one calc invocation. The notation keeps the two
// forms mutually exclusive: positional arguments bind in parameter order, named
// arguments by parameter name.
type calcArgs struct {
	positional []Value
	named      map[string]Value
	// site is where the invocation is evaluated, kept for a calc whose body holds a
	// restated declaration; empty otherwise.
	site statingSite
	// written is the evaluation invoking a usage declared in a constraint's body,
	// which the bindings the usage itself declares are read in; nil otherwise.
	written *EvalContext
	// hosting is the features of that constraint the element being evaluated holds,
	// which the usage's body reads; nil otherwise.
	hosting map[string]scopedExpr
	// modelRead reports an invocation evaluated as no performance, whose body reads
	// an object only the model stands behind as the invoking expression does.
	modelRead bool
}

// InvokeCalc invokes a calculation with the given positional arguments and
// returns its result. Arguments bind to the calc's input parameters in
// declaration order; a parameter with no argument falls back to its declared
// default. The body is evaluated in the calc's own scope, so scope is used only
// as a fallback for a symbol that owns no scope. A library function's `expr`
// parameter takes a body or expression value, applied only when selected, or
// the operand's value itself.
func (ctx *Context) InvokeCalc(sym *symbols.Symbol, args []Value, scope *symbols.Scope) (Value, error) {
	defer ctx.beginRun()()

	if err := ctx.requireCalcNotCase(sym); err != nil {
		return Value{}, err
	}
	return ctx.invokeCalc(sym, calcArgs{positional: args}, scope)
}

// requireCalcNotCase refuses a case as the target of a calc invocation: run as
// a case, it also binds a subject and reports its verdicts.
func (ctx *Context) requireCalcNotCase(sym *symbols.Symbol) error {
	if sym == nil || !IsRunnableCaseSymbol(sym) {
		return nil
	}
	runAs := "an analysis case"
	if IsVerificationCaseSymbol(sym) {
		runAs = "a verification case"
	}
	return fmt.Errorf("%w: %s is %s, not a calc definition or usage; run it as %s",
		ErrNotACalc, ctx.QualifiedName(sym), describeDecl(sym.Decl), runAs)
}

// InvokeCalcWith invokes a calculation with positional arguments and arguments
// bound by parameter name together, which is what an argument list plus a swept
// parameter binds. Arguments bind exactly as InvokeCalc and invokeCalcNamed
// bind them: by position first, then by name.
func (ctx *Context) InvokeCalcWith(sym *symbols.Symbol, positional []Value, named map[string]Value, scope *symbols.Scope) (Value, error) {
	defer ctx.beginRun()()

	if err := ctx.requireCalcNotCase(sym); err != nil {
		return Value{}, err
	}
	return ctx.invokeCalc(sym, calcArgs{positional: positional, named: named}, scope)
}

// invokeCalcNamed invokes a calculation with arguments bound by parameter name.
// A parameter with no argument falls back to its declared default.
func (ctx *Context) invokeCalcNamed(sym *symbols.Symbol, args map[string]Value, scope *symbols.Scope) (Value, error) {
	defer ctx.beginRun()()

	if err := ctx.requireCalcNotCase(sym); err != nil {
		return Value{}, err
	}
	return ctx.invokeCalc(sym, calcArgs{named: args}, scope)
}

func (ctx *Context) invokeCalcNamedShapeOn(shape *loadedCalc, args map[string]Value, scope *symbols.Scope, self *Instance) (Value, error) {
	return ctx.invokeCalcShape(shape, calcArgs{named: args}, scope, self)
}

// invokeCalc resolves the calc's shape and invokes it, the single path every
// calc invocation takes. A function library declaration the library gives no
// body is applied by its built-in implementation instead.
func (ctx *Context) invokeCalc(sym *symbols.Symbol, args calcArgs, scope *symbols.Scope) (Value, error) {
	return ctx.invokeCalcWithSelf(sym, args, scope, nil)
}

func (ctx *Context) invokeCalcWithSelf(sym *symbols.Symbol, args calcArgs, scope *symbols.Scope, self *Instance) (Value, error) {
	if perf := ctx.libraryCalcPerformed(sym); perf != nil {
		if perf.signature != nil {
			return ctx.invokeLibraryPerformance(perf, args, scope, self)
		}
		sym = perf.lib
	}
	if fn, ok := ctx.builtinFor(sym); ok {
		return ctx.invokeBuiltinValues(sym, fn, args, scope, self)
	}
	if fn, ok := ctx.libraryFunctionFor(sym); ok {
		return fn.invoke(ctx, args)
	}

	shape, err := ctx.calcShapeOf(sym)
	if err != nil {
		return Value{}, err
	}
	return ctx.invokeCalcShape(shape, args, scope, self)
}

// invokeBuiltinValues applies a built-in to arguments a direct invocation has
// already evaluated, bound to its declared parameters as a call would bind them.
func (ctx *Context) invokeBuiltinValues(sym *symbols.Symbol, fn builtinFunc, args calcArgs, callerScope *symbols.Scope, self *Instance) (Value, error) {
	name := ctx.QualifiedName(sym)
	entered := ctx.activations
	return tracedBuiltin(ctx.trace, name,
		func() ([]Value, error) { return bindBuiltinValues(name, args) },
		func(bound []Value) (Value, error) {
			ec := NewEvalContextIn(ctx, ctx.calcScope(sym, nil, callerScope), self)
			ec.entered = entered
			return applyBuiltinArgs(ec, name, fn, bound)
		},
	)
}

// invocationFrame is the storage one calc invocation runs in, held off the
// context's free list until the invocation returns, so no two active ones share it.
type invocationFrame struct {
	ec     EvalContext
	frames [1]frame
	// slots hold the parameters; bindings the locals the body declares beside them.
	slots    slotFrame
	bindings map[string]Value
	cells    *bodyCells
	aliases  map[string]string
	owner    *loadedCalc // the calc invoked, whose members the locals bind
	run      int64       // the run this invocation is (Context.newRun)
	host     calcStmtHost
	env      stmtEnv
	engine   stmtEngine
}

// locals is the frame the invocation's parameters and body locals are bound in.
func (f *invocationFrame) locals() frame {
	return frame{slots: &f.slots, vars: f.bindings, cells: f.cells, aliases: f.aliases, owner: f.owner, run: f.run}
}

// maxFreeInvocationFrames bounds the frames kept, so one deep recursion does not
// pin that many for the context's whole life.
const maxFreeInvocationFrames = 1024

// maxPooledBindings is the widest frame whose storage a free frame keeps: clearing
// keeps the backing storage, so a wider one is dropped rather than pinned.
const maxPooledBindings = 32

// acquireInvocationFrame takes a frame off the free list, or makes one when it is empty.
func (ctx *Context) acquireInvocationFrame() *invocationFrame {
	if n := len(ctx.freeInvocationFrames); n > 0 {
		frame := ctx.freeInvocationFrames[n-1]
		ctx.freeInvocationFrames[n-1] = nil
		ctx.freeInvocationFrames = ctx.freeInvocationFrames[:n-1]
		if frame.bindings == nil {
			frame.bindings = make(map[string]Value)
		}
		return frame
	}
	return &invocationFrame{bindings: make(map[string]Value)}
}

// releaseInvocationFrame empties frame and keeps it for the next invocation; the
// caller has ended the activation, so nothing memoized still reads the bindings.
func (ctx *Context) releaseInvocationFrame(frame *invocationFrame) {
	bindings, slots := frame.bindings, frame.slots
	ctx.forgetBodyCells(frame.env.data.cells)
	if frame.locals().width() > maxPooledBindings {
		bindings, slots = nil, slotFrame{}
	} else {
		clear(bindings)
		slots.release()
	}
	frameBuf, thisOccurrence := frame.engine.frameBuf, frame.engine.thisOccurrence
	clear(frameBuf)
	*frame = invocationFrame{bindings: bindings, slots: slots}
	frame.engine.frameBuf, frame.engine.thisOccurrence = frameBuf[:0], thisOccurrence
	if len(ctx.freeInvocationFrames) < maxFreeInvocationFrames {
		ctx.freeInvocationFrames = append(ctx.freeInvocationFrames, frame)
	}
}

// invokeCalcShape binds arguments and evaluates the calc body. Binding happens
// in the calc's own environment: defaults and the result expression see the
// parameters and the calc's lexical scope, never the caller's frames.
func (ctx *Context) invokeCalcShape(shape *loadedCalc, args calcArgs, callerScope *symbols.Scope, self *Instance) (Value, error) {
	return ctx.invokeCalcShapeIn(shape, args, callerScope, self, nil)
}

// invokeCalcShapeIn is invokeCalcShape for a calc declared in a behavior body:
// enclosing holds that body's bindings, outermost first, which the calc's own shadow.
func (ctx *Context) invokeCalcShapeIn(shape *loadedCalc, args calcArgs, callerScope *symbols.Scope, self *Instance, enclosing []frame) (Value, error) {
	if shape != nil && ctx.scheduling().ordersStatements() &&
		ctx.reordersTransitively(shape.Sym) && ctx.pureTransitively(shape.Sym) {
		closed := len(enclosing) == 0 && args.site.empty() && args.written == nil
		return ctx.invokeWithStatementOrderResults(shape, args, self, closed, func() (Value, error) {
			return ctx.invokeCalcShapeDirect(shape, args, callerScope, self, enclosing)
		})
	}
	return ctx.invokeCalcShapeDirect(shape, args, callerScope, self, enclosing)
}

func (ctx *Context) invokeCalcShapeDirect(shape *loadedCalc, args calcArgs, callerScope *symbols.Scope, self *Instance, enclosing []frame) (Value, error) {
	if shape.Uncomputed != nil {
		return Value{}, shape.Uncomputed
	}
	if err := shape.checkArgs(args); err != nil {
		return Value{}, err
	}

	if result, ran, err := ctx.invokeCompiledCalc(shape, args, self, enclosing); ran {
		return result, err
	}

	if err := ctx.enterCalc(shape.Name); err != nil {
		return Value{}, err
	}
	defer ctx.leaveCalc()

	frame := ctx.acquireInvocationFrame()
	defer ctx.releaseInvocationFrame(frame)

	// The invocation is one activation, defaults included, so a calc usage read while
	// binding answers this invocation alone and ends with it, before the frame is reused.
	activation := ctx.newActivation()
	defer ctx.endActivation(activation)

	// A definition's `this` denotes the occurrence the invocation itself is,
	// which the first read of it materializes seeded with the parameters bound
	// so far; the invocation's end ends it. The box is on the locals frame, so a
	// qualified write through it lands on the same instance the host mirrors to.
	occurrence := &calcOccurrence{}
	frame.slots.reset(shape.ParamNames)
	frame.aliases, frame.owner, frame.run = shape.Aliases, shape, ctx.newRun()
	locals := frame.locals()
	locals.write = calcFeatureWriter(ctx, shape, occurrence)
	ec := &frame.ec
	*ec = EvalContext{
		ctx:        ctx,
		scope:      ctx.calcScope(shape.BodyOwner, shape.Sym, callerScope),
		self:       self,
		frames:     append(append(frame.frames[:0], enclosing...), locals),
		trace:      ctx.trace,
		activation: activation,
	}

	if shape.Sym.Kind.IsBehaviorDef() {
		occurrence.materialize = ctx.calcOccurrenceMaterializer(shape, locals, activation, occurrence)
		defer func() {
			if occurrence.inst != nil {
				ctx.endPerformanceLife(occurrence.inst)
			}
		}()
		ec.thisOccurrence = occurrence.thisOccurrence()
	}

	if ec.trace != nil {
		ec.trace.recordCalculationEnter(shape.Kind, shape.Name)
	}

	site := ctx.calcBindingSiteOf(shape, ec, args, enclosing, occurrence)
	if err := ctx.bindCalcParameters(shape, ec, args, callerScope, locals, site); err != nil {
		if ec.trace != nil {
			ec.trace.recordCalculationExitError(shape.Kind, shape.Name, err)
		}
		return Value{}, err
	}

	var result Value
	var err error
	if shape.Tool != nil {
		result, err = ctx.computeCalcResultByTool(shape, ec.scope, locals.lookup)
	} else {
		stating := args.site
		if shape.restated && stating.empty() {
			// A function value closes over its enclosing run alone.
			stating = statingSite{frames: enclosing}
		}
		result, err = ctx.runCalcBody(shape, frame, callerScope, enclosing, stating, args, occurrence)
	}
	if ec.trace != nil {
		if err != nil {
			ec.trace.recordCalculationExitError(shape.Kind, shape.Name, err)
		} else {
			ec.trace.recordCalculationExit(shape.Kind, shape.Name, result)
		}
	}
	if err != nil {
		return Value{}, calcFrame(shape.Kind, shape.Name, err)
	}
	return result, nil
}

// invokeCompiledCalc runs a pure body compiled, and reports whether it ran.
func (ctx *Context) invokeCompiledCalc(shape *loadedCalc, args calcArgs, self *Instance, enclosing []frame) (Value, bool, error) {
	// A traced run records every sub-expression, and a body reading the bindings enclosing it
	// or bound to an argument that is no scalar is not compiled.
	if !ctx.compileCalcs || ctx.trace != nil || len(enclosing) != 0 || args.written != nil {
		return Value{}, false, nil
	}
	compiled := ctx.compiledCalcOf(shape)
	// A bound object may answer a library constant the body reads before the library does.
	if compiled == nil || self != nil && compiled.readsLibrary {
		return Value{}, false, nil
	}
	if ctx.scheduling().ordersStatements() && ctx.reordersTransitively(shape.Sym) {
		return Value{}, false, nil
	}
	return compiled.invokeBoxed(ctx, args)
}

// calcBindingSiteOf is where the parameters of an invocation of shape evaluating in ec bind.
func (ctx *Context) calcBindingSiteOf(shape *loadedCalc, ec *EvalContext, args calcArgs, enclosing []frame, occurrence *calcOccurrence) calcBindingSite {
	site := calcBindingSite{occurrence: occurrence}
	if args.written != nil {
		// The usage's own bindings read the invoking evaluation and the inputs bound so
		// far, within the invocation's own activation.
		site.nested = args.written
		site.nested.activation = ec.activation
		site.nested.pushFrame(ec.frames[len(ec.frames)-1])
	}
	if len(enclosing) > 0 {
		// A default reads, of the bindings the usage is declared among, what it names where
		// it is written, and none when inherited from a calc declared elsewhere.
		site.reads = func(owner *symbols.Symbol, scope *symbols.Scope) *EvalContext {
			read := ctx.writtenFrames(shape, owner, scope, enclosing)
			if len(read) > 0 && &read[0] == &enclosing[0] {
				return ec
			}
			own := *ec
			own.frames = append(slices.Clip(read), ec.frames[len(ec.frames)-1])
			return &own
		}
	}
	return site
}

// computeCalcResultByTool is the result of a tool-annotated calc: the result
// parameter's value, else the one its outputs settle.
func (ctx *Context) computeCalcResultByTool(shape *loadedCalc, scope *symbols.Scope, held func(string) (Value, bool)) (Value, error) {
	result, returned, outputs, err := ctx.computeCalcByTool(shape, scope, held)
	if err != nil || returned {
		return result, err
	}
	return shape.toolCalcResult(outputs)
}

// calcOccurrenceMaterializer materializes the occurrence a definition's `this`
// denotes once, seeded with the parameters bound so far.
func (ctx *Context) calcOccurrenceMaterializer(shape *loadedCalc, locals frame, activation int64, occurrence *calcOccurrence) func() (*Instance, error) {
	return func() (*Instance, error) {
		if occurrence.inst != nil {
			return occurrence.inst, nil
		}
		inst, err := ctx.materialize(shape.Sym, 0, nil, "")
		if err != nil {
			return nil, err
		}
		for i, name := range shape.ParamNames {
			if shape.Params[i].Unnamed {
				continue
			}
			if value, held := locals.lookup(name); held {
				if err := inst.BindFeatureValue(ctx, name, value); err != nil {
					return nil, fmt.Errorf("%w: seed %s of object #%d: %w",
						errActionPerformanceOccurrence, name, inst.ID, err)
				}
			}
		}
		ctx.beginPerformanceLife(inst, activation)
		occurrence.inst = inst
		return inst, nil
	}
}

// enterCalc spends one of the run's calc depth budget, so a recursion evaluates
// while it terminates within the budget. leaveCalc takes it back off.
func (ctx *Context) enterCalc(name string) error {
	if int64(ctx.calcDepth) >= ctx.maxCalcDepth {
		return ctx.calcDepthExceeded(name)
	}
	ctx.calcDepth++
	return nil
}

// calcDepthExceeded reports the calc depth budget spent; kept out of line so
// enterCalc inlines into every invocation.
//
//go:noinline
func (ctx *Context) calcDepthExceeded(name string) error {
	return fmt.Errorf(
		"%w: calc %s nested %d deep (unbounded recursion?; raise %s to allow more)",
		ErrCalcRecursionLimit, name, ctx.maxCalcDepth, MaxCalcDepthEnvVar,
	)
}

// leaveCalc returns the calc depth enterCalc spent.
func (ctx *Context) leaveCalc() {
	ctx.calcDepth--
}

// calcBindingSite is where a usage's bindings land beyond the call: the nested
// reader they evaluate in, the performance written to, and the open parameters.
type calcBindingSite struct {
	nested     *EvalContext
	occurrence *calcOccurrence
	open       map[string]bool
	// reads, where the usage is bound among more than its parameters, answers the evaluation
	// a default written in owner, in scope, reads; nil where ec holds nothing else.
	reads func(owner *symbols.Symbol, scope *symbols.Scope) *EvalContext
	// bound, where set, collects the names of the parameters bound so far.
	bound map[string]bool
}

// bindCalcParameters binds the calc's input parameters into bindings: each
// parameter's argument, or, for a parameter no argument supplies, the default
// declared closest to the invoked calc, evaluated in the scope of the calc
// declaring it. ec supplies the environment defaults are evaluated in.
func (ctx *Context) bindCalcParameters(
	shape *loadedCalc,
	ec *EvalContext,
	args calcArgs,
	callerScope *symbols.Scope,
	bindings frame,
	site calcBindingSite,
) error {
	// The arguments bind before any default is evaluated, so a default reads an
	// argument whichever of the two parameters is declared first.
	positions := make([]int, len(shape.Params))
	positional := 0
	for i := range shape.Params {
		// An actor binds by name only, so it takes no positional slot: the positional
		// arguments fall on the other parameters in declaration order.
		positions[i] = -1
		if !shape.Params[i].IsActor {
			positions[i] = positional
			positional++
		}
	}
	binder := calcBinder{shape: shape, ec: ec, args: args, callerScope: callerScope, bindings: bindings, site: site}
	for i := range shape.Params {
		if !args.supplies(shape.Params[i].Name, positions[i]) {
			continue
		}
		if err := binder.bindAt(ctx, i, positions[i]); err != nil {
			return err
		}
	}
	// A default binds after the defaults it reads, wherever the signature puts the two.
	for _, i := range shape.DefaultOrder {
		if args.supplies(shape.Params[i].Name, positions[i]) {
			continue
		}
		if err := binder.bindAt(ctx, i, positions[i]); err != nil {
			return err
		}
	}
	return nil
}

// supplies reports whether the arguments bind the parameter named name at position.
func (args calcArgs) supplies(name string, position int) bool {
	if position >= 0 && position < len(args.positional) {
		return true
	}
	_, named := args.named[name]
	return named
}

// calcBinder binds the parameters of one invocation of shape, as bindCalcParameters is given them.
type calcBinder struct {
	shape       *loadedCalc
	ec          *EvalContext
	args        calcArgs
	callerScope *symbols.Scope
	bindings    frame
	site        calcBindingSite
}

// bindAt binds parameter i of the shape, which takes positional argument
// position (-1 for none): to its argument, else to its default.
func (b *calcBinder) bindAt(ctx *Context, i, position int) error {
	shape, ec, args, callerScope, bindings, site := b.shape, b.ec, b.args, b.callerScope, b.bindings, b.site
	nested, occurrence, open := site.nested, site.occurrence, site.open
	param := &shape.Params[i]
	if param.IsActor && param.Default == 0 {
		// An actor nothing binds is a feature without a value, not a missing argument.
		if _, supplied := args.named[param.Name]; !supplied {
			return nil
		}
	}
	defaultScope := ctx.calcScope(param.Owner, shape.Sym, callerScope)
	binder := ec
	if nested != nil && param.Owner == shape.Sym {
		binder = nested
	} else if site.reads != nil {
		binder = site.reads(param.Owner, defaultScope)
	}
	var value Value
	var source string
	if open[param.Name] && shape.opensRun(i, ctx.model.semantics) {
		// A feature read passes no arguments: an input whose absence stops the run binds
		// undetermined (a default reading it is open with it); an optional one binds empty.
		var count semantics.Range
		if param.Sym != nil {
			count = ctx.effectiveFeature(param.Name, param.Sym, shape.Sym).Multiplicity
		}
		value, source = undeterminedFeatureValue(fmt.Sprintf("%s binds no value to %s", shape.Label, param.Name), count, param.Sym), "unsupplied"
	} else {
		var err error
		value, source, err = binder.evalIn(defaultScope).bindCalcParameter(shape, param, args, position, nested)
		if err != nil {
			return err
		}
		// The parameter holds the value bound to it, so that value answers to the
		// parameter's effective multiplicity as a written one does to its declared one.
		what := func() string {
			return fmt.Sprintf("%s: %s for parameter %q", shape.Label, source, param.Name)
		}
		decl := shape.paramDecls[i]
		// An actor states no direction, so the parameter chain does not reach what it
		// redefines; its range is the one the shape folded along the redeclarations.
		if decl.Target != nil && param.Sym != nil && !param.IsActor {
			target := *decl.Target
			target.mult = ctx.model.semantics.EffectiveParameterRange(param.Sym)
			decl.Target = &target
		}
		if err := decl.check(ctx, &value, what); err != nil {
			return err
		}
		if err := checkFunction(param, &value, what); err != nil {
			return err
		}
	}
	bindings.bindParam(i, param.Name, value)
	if site.bound != nil {
		site.bound[program.Canonical(bindings.aliases, param.Name)] = true
	}
	if occurrence != nil && occurrence.inst != nil && !param.Unnamed {
		// A parameter default read `this` earlier, so the occurrence exists
		// and needs this binding like a run's later defaults do.
		if err := occurrence.inst.BindFeatureValue(ctx, param.Name, value); err != nil {
			return fmt.Errorf("%w: bind %s of object #%d: %w",
				errActionPerformanceOccurrence, param.Name, occurrence.inst.ID, err)
		}
	}
	if ec.trace != nil {
		ec.trace.recordCalcBind(param.Name, value, source)
	}
	return nil
}

// runCalcBody runs the calc's computation in the invocation's frame — its
// bindings hold the parameters and the locals — and answers with the one value
// the invocation yields: what the body returned, or, for a body that returns
// nothing, the calc's designated output feature, evaluated in the invocation's
// activation, which the caller ends after it.
func (ctx *Context) runCalcBody(shape *loadedCalc, frame *invocationFrame, callerScope *symbols.Scope, enclosing []frame, site statingSite, args calcArgs, occurrence *calcOccurrence) (Value, error) {
	self, activation := frame.ec.self, frame.ec.activation
	frame.host = calcStmtHost{ctx: ctx, shape: shape, self: self, occ: occurrence}
	frame.env = stmtEnv{
		data: frame.locals(), enclosing: ctx.bodyEnclosing(shape, enclosing), restating: site,
		locals: make(map[string]Value),
	}
	thisOccurrence := frame.engine.thisOccurrence
	if thisOccurrence == nil {
		thisOccurrence = frame.host.materializeOccurrence
	}
	frame.engine = stmtEngine{ctx: ctx, host: &frame.host, env: &frame.env, activation: activation, frameBuf: frame.engine.frameBuf, thisOccurrence: thisOccurrence, features: ctx.bodyHosting(shape, args.hosting), exprs: &shape.Exprs, modelRead: args.modelRead}
	frame.host.attachPerformances(&frame.engine)
	// An invocation is evaluated in one piece: no body around it resumes inside its steps.
	restoreBody := ctx.invocationBoundary()
	result, returned, err := runCalcSteps(&frame.engine, &frame.host, shape.Steps)
	restoreBody()
	if err != nil {
		return Value{}, err
	}
	frame.cells = frame.env.data.cells
	if returned {
		if err := ctx.freezeBodyCells(frame.cells); err != nil {
			return Value{}, err
		}
		return result, nil
	}
	out, err := shape.designatedOutput()
	if err != nil {
		return Value{}, err
	}
	if out.IsResult && out.Decl.Target == nil {
		out.Decl = shape.ResultDecl
	}
	// The designated output's binding may name the calc's other outputs, and one
	// naming itself is a cycle rather than an evaluation, so it is evaluated
	// through the same run bookkeeping a calc usage's outputs use.
	run := newCalcRun(shape, callerScope, self, frame.locals())
	run.activation, run.perf, run.occurrence = activation, frame.host.performance(), occurrence
	run.bodyFrames = append(run.bodyFrames, frame.env.localFrame().snapshot())
	if len(enclosing) > 0 {
		run.outer = &EvalContext{ctx: ctx, scope: callerScope, self: self, frames: enclosing, trace: ctx.trace, activation: activation}
	}
	// The invocation already holds this evaluation's nesting feature value.
	run.onStack = true
	result, err = run.value(ctx, out)
	if err != nil {
		return Value{}, err
	}
	if err := ctx.freezeBodyCells(frame.cells); err != nil {
		return Value{}, err
	}
	return result, nil
}

// toolCalcResult resolves what an invocation of a tool-computed calc yields when
// the calc declares no result parameter: the value the tool bound to the output
// it designates, as runCalcBody resolves a body that returned nothing — a result
// parameter the tool answered wins outright, the one output the tool bound wins
// alone, and several or none fail as designatedOutput fails. The tool's answers
// are the whole computation; no body binding is evaluated.
func (shape *loadedCalc) toolCalcResult(outputs map[string]Value) (Value, error) {
	out, err := shape.designatedToolOutput(outputs)
	if err != nil {
		return Value{}, err
	}
	key := out.Name
	if key == "" {
		key = program.ResultOutputName
	}
	return outputs[key], nil
}

// designatedToolOutput returns the output an invocation of a tool-computed calc
// yields, in the spirit of designatedOutput: the candidates are the outputs the
// tool answered, a result parameter winning outright over the rest.
func (shape *loadedCalc) designatedToolOutput(outputs map[string]Value) (declaredOutput, error) {
	var valued []declaredOutput
	for i := range shape.Outputs {
		out := &shape.Outputs[i]
		key := out.Name
		if out.IsResult && key == "" {
			key = program.ResultOutputName
		}
		if _, answered := outputs[key]; !answered {
			continue
		}
		if out.IsResult {
			return shape.declaredOutput(i), nil
		}
		valued = append(valued, shape.declaredOutput(i))
	}

	switch len(valued) {
	case 0:
		return declaredOutput{}, fmt.Errorf("%w: %s ended without a return", ErrNoValue, shape.Label)
	case 1:
		return valued[0], nil
	default:
		names := make([]string, 0, len(valued))
		for _, out := range valued {
			names = append(names, out.Name)
		}
		return declaredOutput{}, fmt.Errorf(
			"%w: %s computes %d output features (%s) and designates no result; read them from a usage instead: %s",
			errAmbiguousResult, shape.Label, len(valued), strings.Join(names, ", "), shape.UsageSpelling(valued[0].Name),
		)
	}
}

// runCalcSteps runs the calc's lowered steps on engine, whose data holds the
// calc's parameters on the way in and its locals on the way out, reporting
// the value host took from a `return` and whether the body returned one.
func runCalcSteps(engine *stmtEngine, host *calcStmtHost, steps []lower.Statement) (Value, bool, error) {
	deriving := engine.ctx.deriving
	engine.ctx.deriving = nil
	defer func() { engine.ctx.deriving = deriving }()
	flow, err := engine.run(steps)
	// A terminate of the body's own performance ends its steps, and its result, a binding
	// rather than a step, is still evaluated; a `return` a step reached settles the result.
	if ended, returned, endErr := host.endedOwn(err); ended {
		switch {
		case endErr != nil:
			return Value{}, false, endErr
		case returned:
			flow, err = flowReturn, nil
		default:
			flow, err = engine.run(statedResults(steps))
		}
	}
	if err != nil {
		return Value{}, false, err
	}
	return host.result, flow == flowReturn, nil
}

// observationSteps splits Steps at the results ending them (lower.IsResult): the
// steps a run of a Monte Carlo case performs, then the results run over its sample.
func (shape *loadedCalc) observationSteps() (steps, results []lower.Statement) {
	results = trailingResults(shape.Steps)
	return shape.Steps[:len(shape.Steps)-len(results)], results
}

// statedResults are the results ending steps that are bindings of the result and
// no step: a conditional returning on a path is a step, which an ended body skips.
func statedResults(steps []lower.Statement) []lower.Statement {
	var stated []lower.Statement
	for _, step := range trailingResults(steps) {
		if _, ok := step.(lower.Return); ok {
			stated = append(stated, step)
		}
	}
	return stated
}

// trailingResults are the results ending steps (lower.IsResult).
func trailingResults(steps []lower.Statement) []lower.Statement {
	end := len(steps)
	for end > 0 && lower.IsResult(steps[end-1]) {
		end--
	}
	return steps[end:]
}

// checkArgs rejects an argument list that cannot bind to the parameters at all:
// more positional arguments than parameters, or a name that is not one.
func (shape *loadedCalc) checkArgs(args calcArgs) error {
	if arity := shape.PositionalArity(); len(args.positional) > arity {
		return fmt.Errorf(
			"%w: %s takes %d argument(s), got %d",
			errCalcArity, shape.Label, arity, len(args.positional),
		)
	}

	// Sorted, so the reported name does not depend on map iteration order.
	names := make([]string, 0, len(args.named))
	for name := range args.named {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		if !shape.HasParameter(name) {
			return fmt.Errorf(
				"%w: %s has no input parameter %q",
				errUnknownParameter, shape.Label, name,
			)
		}
	}
	return nil
}

// optionalParameter reports whether the parameter may go without an argument: its
// effective multiplicity admits no value, as `[0..1]` does.
func optionalParameter(param *program.CalcParam, m *semantics.Model) bool {
	return param.Sym != nil && m.EffectiveParameterRange(param.Sym).AllowsNone()
}

// declaredOptional answers the read rule — whether parameter i as written
// admits no value — not invocation, where a bare parameter is optional anyway.
func (shape *loadedCalc) declaredOptional(i int) bool {
	decl := &shape.paramDecls[i]
	return decl.multStated && decl.Target != nil && decl.Target.mult.AllowsNone()
}

// bindCalcParameter resolves the value of one parameter: its argument (by
// position or by name), else its declared default, else null for one whose
// multiplicity admits no value. A parameter with none of these is unbound,
// which is a modeling error rather than a null value. A subject with none of
// these takes the enclosing case's subject, read from enclosing. A position
// below zero is a parameter no positional argument binds, as an actor is.
func (ec *EvalContext) bindCalcParameter(
	shape *loadedCalc,
	param *program.CalcParam,
	args calcArgs,
	position int,
	enclosing *EvalContext,
) (Value, string, error) {
	if position >= 0 && position < len(args.positional) {
		return args.positional[position], "argument", nil
	}
	if value, ok := args.named[param.Name]; ok {
		return value, "argument", nil
	}
	if param.Default == 0 {
		if param.IsSubject {
			value, ok, err := ec.ctx.enclosingSubject(shape, enclosing)
			if err != nil {
				return Value{}, "", err
			}
			if ok {
				return value, "enclosing subject", nil
			}
			return Value{}, "", shape.unboundSubject(param)
		}
		if optionalParameter(param, ec.ctx.model.semantics) {
			return nullValue(), "omitted", nil
		}
		return Value{}, "", shape.unboundParameter(param.Name)
	}
	value, err := ec.evalExpr(ec.ctx.calcExpr(shape, param.Default, ec.scope))
	if err != nil {
		return Value{}, "", calcDefaultError(shape.Kind, shape.Name, param.Name, err)
	}
	return value, "default", nil
}

// unboundParameter is the error of a parameter an invocation or a run neither
// binds nor defaults: the request cannot proceed without it.
func (shape *loadedCalc) unboundParameter(name string) error {
	return fmt.Errorf("%w: %s parameter %q has no argument and no default", errUnboundParameter, shape.Label, name)
}

// calcExpr is the expression of shape behind id for evaluation in scope: the
// calc's own record where it was lowered there, else its tree lowered for scope.
func (ctx *Context) calcExpr(shape *loadedCalc, id program.ExprID, scope *symbols.Scope) lowered {
	if entry := shape.Exprs.Entry(id); entry != nil && entry.Scope == scope {
		return lowered{entry: entry}
	}
	return ctx.model.loweredExpr(scope, shape.Expr(id))
}

// tableExpr is the expression behind id in table for evaluation in scope: the
// table's own record where it was lowered there, else its tree lowered for scope.
func (ctx *Context) tableExpr(table *lower.ExprTable, id program.ExprID, scope *symbols.Scope) (lowered, error) {
	entry := table.Entry(id)
	if id == 0 || entry == nil {
		return lowered{}, fmt.Errorf("expression %d is not in the table of its flow", id)
	}
	if entry.Scope != scope {
		return ctx.model.loweredExpr(scope, entry.Tree), nil
	}
	return lowered{entry: entry}, nil
}

// calcScope returns the scope an inherited or own calc body member is written
// in: the declaring calc's own scope, falling back to the invoked calc's and
// then to the caller's for a declaration that owns no scope.
func (ctx *Context) calcScope(declarer, invoked *symbols.Symbol, callerScope *symbols.Scope) *symbols.Scope {
	for _, sym := range []*symbols.Symbol{declarer, invoked} {
		if sym != nil && sym.Scope != nil {
			return sym.Scope
		}
	}
	return callerScope
}

// libraryPerformance is how a call of a model calc applies an inherited library
// function: the library declaration implementing it and, when the model calcs
// redeclare inputs, the effective signature the call's arguments bind through.
type libraryPerformance struct {
	lib       *symbols.Symbol
	signature *loadedCalc // the effective inputs, bodiless; nil when the library's own bind as written
	positions []int       // per signature parameter, the library input it redefines; -1 for none
	arity     int         // the library declaration's input parameter count
}

// libraryCalcPerformed returns the library function whose implementation a call of
// sym applies: the nearest one sym specializes, when neither sym nor a model calc
// between them states a computation of its own; nil otherwise.
func (ctx *Context) libraryCalcPerformed(sym *symbols.Symbol) *libraryPerformance {
	if sym == nil || ctx.model.semantics == nil || ctx.libraryDeclared(sym) {
		return nil
	}
	if cached, ok := ctx.model.libraryPerformances[sym]; ok {
		return cached
	}
	perf := ctx.resolveLibraryPerformance(sym)
	ctx.model.libraryPerformances[sym] = perf
	return perf
}

// calcTypedFeature reports whether sym is a feature typed by a calc — a step, which an
// invocation performs as the calc it is typed by.
func (ctx *Context) calcTypedFeature(sym *symbols.Symbol) bool {
	if _, ok := sym.Decl.(*ast.Usage); !ok {
		return false
	}
	return len(lower.CalcChain(sym, ctx.calcEnv())) > 1
}

func (ctx *Context) resolveLibraryPerformance(sym *symbols.Symbol) *libraryPerformance {
	if usage, ok := sym.Decl.(*ast.Usage); ok && usage.Value != nil {
		return nil
	}
	env := ctx.calcEnv()
	chain := lower.CalcChain(sym, env)
	if lower.CalcStatesComputation(chain, env) {
		return nil
	}
	// A tool-computed calc answers from its tool, not the library's implementation;
	// a failed annotation read computes too, so the error surfaces on the shape path.
	if tool, err := ctx.toolExecutionOf(sym); err != nil || tool != nil {
		return nil
	}
	lib := ctx.implementedLibraryCalc(sym)
	if lib == nil {
		return nil
	}
	libInputs := ctx.ownedInputSymbols(lib)
	perf := &libraryPerformance{lib: lib, arity: len(libInputs)}
	if !ctx.redeclaresInputs(chain) {
		return perf
	}
	calc, trees, positions := lower.ToCalcSignature(sym, libInputs, env)
	perf.signature, perf.positions = ctx.loadCalc(calc, trees), positions
	return perf
}

// implementedLibraryCalc returns the nearest library calc sym specializes that
// this runtime implements, or nil when none is.
func (ctx *Context) implementedLibraryCalc(sym *symbols.Symbol) *symbols.Symbol {
	for _, super := range ctx.model.semantics.AllSupertypes(sym) {
		if super == nil || !lower.IsCalcDecl(super.Decl) || !ctx.libraryDeclared(super) {
			continue
		}
		if _, ok := ctx.builtinFor(super); ok {
			return super
		}
		if _, ok := ctx.libraryFunctionFor(super); ok {
			return super
		}
	}
	return nil
}

// redeclaresInputs reports whether a model calc along chain declares an input
// parameter of its own, redefining or adding to the ones it inherits.
func (ctx *Context) redeclaresInputs(chain []*symbols.Symbol) bool {
	for _, link := range chain {
		if len(ctx.ownedInputSymbols(link)) > 0 {
			return true
		}
	}
	return false
}

// ownedInputSymbols returns the symbols of the input parameters sym's declaration
// owns, in declaration order.
func (ctx *Context) ownedInputSymbols(sym *symbols.Symbol) []*symbols.Symbol {
	var inputs []*symbols.Symbol
	for _, member := range lower.UnwrappedDeclMembers(sym.Decl) {
		usage, ok := member.(*ast.Usage)
		if !ok || (usage.Direction != ast.DirIn && usage.Direction != ast.DirInOut) {
			continue
		}
		if found := memberSymbol(DeclScope(sym), usage); found != nil {
			inputs = append(inputs, found)
		}
	}
	return inputs
}

// invokeLibraryPerformance binds args to the effective signature of a calc performing
// a library function as any calc binds its parameters — each default evaluated where
// it is declared with the earlier parameters bound, each value checked against its
// declaration — then applies the function to them in its own parameter order.
func (ctx *Context) invokeLibraryPerformance(perf *libraryPerformance, args calcArgs, callerScope *symbols.Scope, self *Instance) (Value, error) {
	sig := perf.signature
	if err := sig.checkArgs(args); err != nil {
		return Value{}, err
	}
	if err := ctx.enterCalc(sig.Name); err != nil {
		return Value{}, err
	}
	defer ctx.leaveCalc()
	if ctx.trace != nil {
		ctx.trace.recordCalcEnter(sig.Name)
	}
	result, err := ctx.applyLibraryPerformance(perf, args, callerScope, self)
	if ctx.trace != nil {
		if err != nil {
			ctx.trace.recordCalcExitError(sig.Name, err)
		} else {
			ctx.trace.recordCalcExit(sig.Name, result)
		}
	}
	return result, err
}

func (ctx *Context) applyLibraryPerformance(perf *libraryPerformance, args calcArgs, callerScope *symbols.Scope, self *Instance) (Value, error) {
	sig := perf.signature
	frame := ctx.acquireInvocationFrame()
	defer ctx.releaseInvocationFrame(frame)
	activation := ctx.newActivation()
	defer ctx.endActivation(activation)

	frame.slots.reset(sig.ParamNames)
	locals := frame.locals()
	ec := &frame.ec
	*ec = EvalContext{
		ctx:        ctx,
		scope:      ctx.calcScope(sig.Sym, sig.Sym, callerScope),
		self:       self,
		frames:     append(frame.frames[:0], locals),
		trace:      ctx.trace,
		activation: activation,
	}
	if err := ctx.bindCalcParameters(sig, ec, args, callerScope, locals, calcBindingSite{}); err != nil {
		return Value{}, err
	}

	values := make([]Value, perf.arity)
	for i := range values {
		values[i] = nullValue()
	}
	for i, position := range perf.positions {
		if position < 0 {
			return Value{}, fmt.Errorf("%w: function %s has no input parameter for %q of calc %s",
				errUnknownParameter, ctx.QualifiedName(perf.lib), sig.ParamNames[i], sig.Name)
		}
		values[position] = frame.slots.values[i]
	}
	libArgs := calcArgs{positional: values}
	if fn, ok := ctx.builtinFor(perf.lib); ok {
		return ctx.invokeBuiltinValues(perf.lib, fn, libArgs, callerScope, self)
	}
	fn, _ := ctx.libraryFunctionFor(perf.lib)
	return fn.invoke(ctx, libArgs)
}

// isCalcSymbol reports whether sym declares a calc, reading its declaration when
// it has one and its symbol kind otherwise.
func isCalcSymbol(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	if sym.Decl != nil {
		return lower.IsCalcDecl(sym.Decl)
	}
	switch sym.Kind {
	case symbols.SymbolCalcDef, symbols.SymbolCalcUsage,
		symbols.SymbolAnalysisCaseDef, symbols.SymbolAnalysisCaseUsage,
		symbols.SymbolVerificationCaseDef, symbols.SymbolVerificationCaseUsage:
		return true
	}
	return false
}

// isActionSymbol reports whether sym declares an action, reading its declaration
// when it has one and its symbol kind otherwise.
func isActionSymbol(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	switch d := sym.Decl.(type) {
	case *ast.Definition:
		return d.Kind.IsAction()
	case *ast.Usage:
		return d.Kind.IsAction()
	}
	if sym.Decl != nil {
		return false
	}
	return sym.Kind.IsAction()
}

// isStateSymbol reports whether sym declares a state, reading its declaration when
// it has one and its symbol kind otherwise.
func isStateSymbol(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	switch d := sym.Decl.(type) {
	case *ast.Definition:
		return d.Kind == ast.DefState
	case *ast.Usage:
		return d.Kind == ast.UsageState
	case *ast.SubstateMember:
		return true
	}
	if sym.Decl != nil {
		return false
	}
	return sym.Kind == symbols.SymbolStateDef || sym.Kind == symbols.SymbolStateUsage
}

// QualifiedName renders a symbol's qualified name, falling back to its
// local name when no index is reachable.
func (ctx *Context) QualifiedName(sym *symbols.Symbol) string {
	if sym == nil {
		return ""
	}
	if ctx.model.resolver != nil {
		if idx := ctx.model.resolver.Index(); idx != nil {
			if fqn := idx.GetFQN(sym); fqn != "" {
				return fqn
			}
		}
	}
	return sym.Name
}
