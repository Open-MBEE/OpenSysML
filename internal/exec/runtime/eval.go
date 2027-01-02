package runtime

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// EvalContext is the lexical environment during evaluation (Tier 3).
type EvalContext struct {
	ctx   *Context       // runtime context
	scope *symbols.Scope // scope context for name resolution
	self  *Instance      // instance a feature name resolves against, nil when unbound
	// exprs is the table the ids of the payloads evaluated here index, nil for none.
	exprs *lower.ExprTable
	// occurrence is the performance instance `this` denotes where this evaluation
	// is written inside a behavior definition: the def's own occurrence.
	occurrence *Instance
	// thisOccurrence materializes the occurrence a directly run definition's
	// `this` denotes the first time it is denoted, nil where none can be.
	thisOccurrence func() (*Instance, error)
	frames         []frame        // stack of local bindings (innermost = frames[len-1])
	ranBody        []frame        // frames of a loop's named body its `until` reads by that name, innermost last
	trace          *TraceRecorder // evaluation trace recorder, nil when not tracing

	// features are the features of the element being evaluated — a requirement's
	// or constraint's own, inherited and rebound features — which its conditions
	// may name wherever those conditions were written.
	features map[string]scopedExpr

	// resolving holds the features whose own value is being evaluated, so a value
	// written in terms of a same-named outer one does not resolve to itself.
	resolving map[string]bool

	// gathering holds the features whose subsetters are being read, so a cycle among them is an error.
	gathering map[gatheredKey]bool
	// checkFrames counts the frames a condition starts in, beneath those its expression's bodies push.
	// It is nil where no condition set it.
	checkFrames *int

	// calcRun is the calc evaluation whose output feature is being computed, so an
	// output binding written in terms of the calc's other outputs reads them from
	// the same evaluation. It is nil everywhere else.
	calcRun *calcRun

	// inBehaviorBody marks a statement of a behavior body, which reaches the
	// object performing it only through names that resolve to its features.
	inBehaviorBody bool
	// modelRead marks the body of a calc a model-level expression invokes, which is
	// evaluated for that expression rather than performed (see modelReads).
	modelRead bool
	// openInputs marks a member read of a condition, where a declared `in` nothing binds
	// reads undetermined rather than falling back to the object's same-named feature.
	openInputs bool

	// asResolved marks the value of a state machine's or a state's attribute, where a name
	// is read only from a frame holding the feature it resolves to (see lookupHeld).
	asResolved bool

	// valuing is the pin whose value the expression states, so `inout log = log`
	// written at that pin reads the log around it rather than the pin itself.
	valuing *symbols.Symbol

	// activation identifies the execution of the body this evaluation belongs to,
	// so every output read of one calc usage within it comes from one evaluation
	// of that usage. It is zero outside a body, where nothing can change between
	// two reads.
	activation int64

	// entered is the last activation allocated before the built-in being applied
	// was entered: an occurrence begun since began during the call.
	entered int64

	// chain is the declaration each segment of the chain being evaluated names,
	// which an object answers by feature rather than by name (chain_member_slot.go).
	chain chainStatic
}

// newEvalContext creates an evaluation context with an empty frame stack. It
// inherits the runtime context's trace recorder, so every evaluation reached
// from a traced context is recorded, including nested calc invocations.
func newEvalContext(ctx *Context, scope *symbols.Scope) *EvalContext {
	return &EvalContext{
		ctx:   ctx,
		scope: scope,
		trace: ctx.trace,
	}
}

// NewEvalContextIn creates an evaluation context bound to an instance, so that
// a feature name resolves to that instance's feature value rather than to the
// declared default of the same name.
func NewEvalContextIn(ctx *Context, scope *symbols.Scope, self *Instance) *EvalContext {
	ec := newEvalContext(ctx, scope)
	ec.self = self
	return ec
}

// beginStep gives an evaluation outside a body a scope of its own, so what it reads
// - a calc usage's outputs, a collection's elements - is not held past the step. The
// returned function ends it.
func (ec *EvalContext) beginStep() func() {
	activation, end := ec.ctx.beginStep()
	ec.activation = activation
	return end
}

// evalIn returns a context that resolves names in scope while sharing this
// one's bindings and trace, for a body member written in another declaration's
// scope (an inherited calc result or parameter default).
func (ec *EvalContext) evalIn(scope *symbols.Scope) *EvalContext {
	if scope == nil || scope == ec.scope {
		return ec
	}
	return &EvalContext{
		ctx: ec.ctx, scope: scope, self: ec.self, frames: ec.frames, ranBody: ec.ranBody, trace: ec.trace,
		occurrence: ec.occurrence, thisOccurrence: ec.thisOccurrence,
		features: ec.features, resolving: ec.resolving, gathering: ec.gathering, calcRun: ec.calcRun,
		activation: ec.activation, inBehaviorBody: ec.inBehaviorBody, modelRead: ec.modelRead, valuing: ec.valuing,
		openInputs: ec.openInputs, exprs: ec.exprs, asResolved: ec.asResolved, checkFrames: ec.checkFrames,
	}
}

// valuedFeature is the value the element being evaluated binds to name, unless
// that value is the one being evaluated (`in mass = mass` reads the outer mass).
func (ec *EvalContext) valuedFeature(name string) (scopedExpr, bool) {
	bound, declared := ec.features[name]
	return bound, declared && bound.expr != nil && !ec.resolving[name]
}

// valuedFeatureValue evaluates the value the element being evaluated binds to
// name; ok is false when it binds none or that value is the one being evaluated.
func (ec *EvalContext) valuedFeatureValue(name string) (val Value, ok bool, err error) {
	bound, ok := ec.valuedFeature(name)
	if !ok {
		return Value{}, false, nil
	}
	val, err = ec.evaluatedFeature(bound, name)
	if err != nil {
		return val, true, err
	}
	val, err = ec.conformFeature(bound, val)
	return val, true, err
}

// evaluatedFeature is what the expression of bound, the feature named name, evaluates to.
func (ec *EvalContext) evaluatedFeature(bound scopedExpr, name string) (Value, error) {
	if ec.resolving == nil {
		ec.resolving = map[string]bool{}
	}
	ec.resolving[name] = true
	defer delete(ec.resolving, name)
	return ec.evalIn(bound.scope).inEnv(bound.env).Eval(bound.expr)
}

// conformFeature holds val as the value of the feature bound declares, if any.
func (ec *EvalContext) conformFeature(bound scopedExpr, val Value) (Value, error) {
	if bound.decl == nil {
		return val, nil
	}
	held := bound.held
	if held == nil {
		held = bound.decl
	}
	return ec.conformBodyDeclared(held, val)
}

// conformBodyDeclared holds val as the value of a declaration a body carries: its count
// answers to a stated multiplicity only, a local omitting one keeping the initializer's.
func (ec *EvalContext) conformBodyDeclared(sym *symbols.Symbol, val Value) (Value, error) {
	if mult, stated := ec.ctx.statedMultiplicity(sym); stated {
		if msg := mult.HeldViolation(heldCountOf(&val)); msg != "" {
			return Value{}, fmt.Errorf("feature value %s: %w: %s", ec.ctx.QualifiedName(sym), ErrMultiplicityViolation, msg)
		}
	}
	return ec.conformHeld(sym, val, false)
}

// inEnv returns a context reading env instead of this one's features and
// bindings. An enclosing environment holds other features than the ones being
// resolved, so a same name there is a fresh read rather than a cycle.
func (ec *EvalContext) inEnv(env *conditionEnv) *EvalContext {
	if env == nil {
		return ec
	}
	out := ec.over(ec.scope, append(slices.Clone(env.frames), env.bindings))
	out.features = env.features
	out.beginCheck()
	if env.enclosing {
		out.resolving = nil
	}
	return out
}

// nestedEnv returns a context resolving names in scope over this one's
// environment, for a declaration nested in the body being evaluated: its
// bindings stay in force under whatever frame the nested declaration pushes.
func (ec *EvalContext) nestedEnv(scope *symbols.Scope) *EvalContext {
	return ec.over(scope, slices.Clone(wholeFrames(ec.frames)))
}

// writtenEnv is nestedEnv for what stating, a usage declared in the body being evaluated,
// binds in scope: it reads what its names denote around the usage (`in n = n` the outer n).
func (ec *EvalContext) writtenEnv(scope *symbols.Scope, stating *symbols.Symbol) *EvalContext {
	out := ec.nestedEnv(scope)
	around := stating.OwnerScope
	if around == nil || lexicalRuns(out.frames, around) {
		return out
	}
	for i := range out.frames {
		out.frames[i] = viewOf(out.frames[i], ec.ctx.namedWhereWritten(out.frames[i], around, stating, nil))
	}
	if len(out.features) > 0 {
		features := make(map[string]scopedExpr, len(out.features))
		for name, feature := range out.features {
			if ec.ctx.statedAround(around, name, stating) != nil {
				features[name] = feature
			}
		}
		out.features = features
	}
	return out
}

// closure snapshots the environment for an expression evaluated later; bindings
// are copied since an invocation's frame storage is reused once it returns, and
// the calc evaluation whose outputs it may name is detached from that storage.
func (ec *EvalContext) closure() *EvalContext {
	out := ec.over(ec.scope, ec.snapshotOver(nil, ec.frames))
	out.ranBody = ec.snapshotOver(out.frames, ec.ranBody)
	out.calcRun = ec.calcRun.detached()
	return out
}

// calledHere is val, an expression closed over this environment for a function called before
// anything changes, reading the bound values of the run where the run keeps them.
func (ec *EvalContext) calledHere(val Value) Value {
	if closure, ok := val.ref.(*exprValue); ok {
		readLive(closure.env.frames, ec.frames)
		readLive(closure.env.ranBody, ec.ranBody)
	}
	return val
}

// readLive has each of snapshots read the bindings of the frame it copies, through its cells.
func readLive(snapshots, frames []frame) {
	for i, f := range frames {
		live := &snapshots[i]
		live.cells, live.ensureCells, live.masked = f.cells, f.ensureCells, f.masked
		if f.cells != nil || f.ensureCells != nil {
			live.vars, live.stale = f.vars, nil
		}
	}
}

// trackedFrames are frames with the store of each made while a value is being derived,
// as a read of one then makes it, so a snapshot taken of them tracks what it copies.
func (ec *EvalContext) trackedFrames(frames []frame) []frame {
	if len(ec.ctx.deriving) == 0 {
		return frames
	}
	out := slices.Clone(frames)
	for i := range out {
		if out[i].cells == nil && out[i].ensureCells != nil {
			out[i].cells = out[i].ensureCells()
		}
	}
	return out
}

// snapshotFrames copies the bindings of frames, which their runs may reuse or drop.
func snapshotFrames(frames []frame) []frame {
	if len(frames) == 0 {
		return nil
	}
	out := make([]frame, len(frames))
	for i, f := range frames {
		out[i] = f.snapshot()
	}
	return out
}

// snapshotOver is snapshotFrames of frames inside around, each bound value found out of
// date to be derived from the copies, in which its source changes no more.
func (ec *EvalContext) snapshotOver(around, frames []frame) []frame {
	frames = ec.trackedFrames(frames)
	out := snapshotFrames(frames)
	for i, f := range frames {
		if f.cells == nil {
			continue
		}
		var stale map[string]*staleBinding
		f.cells.outOfDate(func(name string, binding *bodyBinding) {
			if stale == nil {
				stale = make(map[string]*staleBinding)
			}
			env := ec.over(binding.scope, slices.Concat(around, out[:i+1]))
			env.ranBody, env.resolving, env.valuing = nil, nil, nil
			stale[name] = &staleBinding{binding: *binding, env: env}
		})
		out[i].stale = stale
		for name, bound := range stale {
			own := &bound.env.frames[len(bound.env.frames)-1]
			own.stale = stale
			if bound.binding.context != nil {
				own.masked = map[string]bool{name: true}
			}
		}
	}
	return out
}

// over is this environment resolving names in scope over frames of its own.
func (ec *EvalContext) over(scope *symbols.Scope, frames []frame) *EvalContext {
	return &EvalContext{
		ctx: ec.ctx, scope: scope, self: ec.self, frames: frames, ranBody: ec.ranBody, trace: ec.trace,
		occurrence: ec.occurrence, thisOccurrence: ec.thisOccurrence,
		features: ec.features, resolving: ec.resolving, gathering: ec.gathering, calcRun: ec.calcRun,
		activation: ec.activation, inBehaviorBody: ec.inBehaviorBody, modelRead: ec.modelRead, valuing: ec.valuing,
		openInputs: ec.openInputs, exprs: ec.exprs, asResolved: ec.asResolved, checkFrames: ec.checkFrames,
	}
}

// lookupName resolves a simple name where the expression was written. A name
// resolving to the pin being valued, or to a parameter that pin redefines, names
// what the pin masks: the feature of that name around the usage owning the pin.
func (ec *EvalContext) lookupName(name string) (*symbols.Symbol, bool) {
	sym, ok := ec.ctx.lookupName(ec.scope, name)
	return ec.aroundValuedPin(name, sym, ok)
}

// lookupRef is lookupName of the name at reads, answered by what lowering
// resolved it to in this scope.
func (ec *EvalContext) lookupRef(at *program.Expr) (*symbols.Symbol, bool) {
	sym, ok := ec.ctx.loweredName(ec.scope, &at.Ref)
	return ec.aroundValuedPin(at.Ref.Name, sym, ok)
}

// aroundValuedPin is what name denotes given the scope resolves it to sym: sym,
// unless that is the pin being valued, which the name looks past by its spelling.
func (ec *EvalContext) aroundValuedPin(name string, sym *symbols.Symbol, ok bool) (*symbols.Symbol, bool) {
	if !ok || !ec.namesValuedPin(sym) {
		return sym, ok
	}
	sym, ok = ec.ctx.lookupNameExcluding(ec.scope, name, ec.valuing)
	if !ok || !ec.namesValuedPin(sym) || ec.valuing.OwnerScope == nil {
		return sym, ok
	}
	return ec.ctx.lookupName(ec.valuing.OwnerScope.Parent(), name)
}

// namesValuedPin reports whether sym is the pin being valued or a feature it
// redefines, which the pin is the same feature as.
func (ec *EvalContext) namesValuedPin(sym *symbols.Symbol) bool {
	if sym == nil || ec.valuing == nil {
		return false
	}
	if sym == ec.valuing {
		return true
	}
	for _, redefined := range ec.ctx.model.semantics.AllRedefinedFeatures(ec.valuing) {
		if redefined == sym {
			return true
		}
	}
	return false
}

// Push adds a new frame to the stack (on calc invocation, lambda entry).
func (ec *EvalContext) Push(bindings map[string]Value) {
	ec.frames = append(ec.frames, mapFrame(bindings))
}

// pushFrame adds a frame to the stack.
func (ec *EvalContext) pushFrame(f frame) {
	ec.frames = append(ec.frames, f)
}

// hasPerformanceFrame reports whether an action performance is on the stack.
func (ec *EvalContext) hasPerformanceFrame() bool {
	for i := range ec.frames {
		if ec.frames[i].perf != nil {
			return true
		}
	}
	return false
}

// readsAcross reports whether perf is a performance of a repeated node read from
// outside every one of its performances, which sees the sequence over them all.
func (ec *EvalContext) readsAcross(perf *actionFrame) bool {
	siblings := perf.repetitionSiblings()
	if len(siblings) == 0 {
		return false
	}
	for i := len(ec.frames) - 1; i >= 0; i-- {
		for reader := ec.frames[i].perf; reader != nil; reader = reader.parent {
			if reader == perf || slices.Contains(siblings, reader) {
				return false
			}
		}
	}
	return true
}

// Pop removes the top frame from the stack (on return, lambda exit).
func (ec *EvalContext) Pop() {
	if len(ec.frames) > 0 {
		ec.frames = ec.frames[:len(ec.frames)-1]
	}
}

// Lookup searches for a name in the frame stack (innermost first).
func (ec *EvalContext) Lookup(name string) (Value, bool, error) {
	for i := len(ec.frames) - 1; i >= 0; i-- {
		if val, ok, err := ec.frames[i].read(ec.ctx, name); err != nil {
			return Value{}, false, err
		} else if ok {
			return val, true, nil
		}
	}
	return Value{}, false, nil
}

// lowered is one expression of a table of lowered expressions.
type lowered struct {
	entry *lower.ExprEntry
}

// expr is the lowered record.
func (x lowered) expr() *program.Expr { return &x.entry.Expr }

// answer is what a body expression answers, lowered where the body declares its members.
func (x lowered) answer() lowered { return lowered{entry: x.entry.Answer} }

// arg is the i-th operand.
func (x lowered) arg(i int) lowered { return lowered{entry: x.entry.Operands[i]} }

// op is the operator applied.
func (x lowered) op() program.Operator { return x.entry.Op }

// evalExpr is Eval of an expression already lowered for this context's scope.
func (ec *EvalContext) evalExpr(x lowered) (Value, error) {
	return ec.evaluate(x, false)
}

// evalHeldExpr is evalHeld of an expression already lowered for this context's scope.
func (ec *EvalContext) evalHeldExpr(x lowered) (Value, error) {
	return ec.evaluate(x, true)
}

func (ec *EvalContext) evaluate(x lowered, keep bool) (Value, error) {
	if ec.trace == nil {
		return ec.heldValue(keep, x)
	}
	ec.trace.beginEval()
	value, err := ec.heldValue(keep, x)
	ec.trace.endEval(lower.ExprLabel(x.tree()), value, err)
	return value, err
}

// heldValue evaluates x, making every required member its value ends in unless keep.
func (ec *EvalContext) heldValue(keep bool, x lowered) (Value, error) {
	value, err := ec.eval(x)
	if err != nil || keep {
		return value, err
	}
	return ec.ctx.heldInFull(value)
}

// eval dispatches one lowered expression, without trace bookkeeping.
func (ec *EvalContext) eval(x lowered) (Value, error) {
	if err := ec.ctx.incrementStep(); err != nil {
		return Value{}, err
	}

	expr := x.expr()
	switch expr.Kind {
	case program.ExprInt:
		return ec.evalLiteralInteger(expr)
	case program.ExprReal:
		return ec.evalLiteralReal(expr)
	case program.ExprBool, program.ExprInfinity:
		return Value{Kind: ValConst, Const: expr.Const}, nil
	case program.ExprString:
		return NewStringValue(expr.Text), nil
	case program.ExprNull:
		return Value{Kind: ValNull}, nil
	case program.ExprRef:
		val, err := ec.evalRef(x)
		return ec.declaredElements(x, val, err)
	case program.ExprChain:
		val, err := ec.evalFeatureChain(x)
		return ec.declaredElements(x, val, err)
	case program.ExprOp:
		return ec.evalOperator(x)
	case program.ExprSequence:
		return ec.evalSequenceExpr(x)
	case program.ExprIndex:
		return ec.evalIndexExpr(x)
	case program.ExprCollect:
		return ec.evalCollectExpr(x)
	case program.ExprSelect:
		return ec.evalSelectExpr(x)
	case program.ExprInvoke:
		return ec.evalInvocation(x)
	case program.ExprConstruct:
		return ec.evalConstructor(x)
	case program.ExprBody:
		return ec.evalBody(x), nil
	case program.ExprMetadata:
		return ec.evalMetadataAccess(x)
	default:
		return Value{}, fmt.Errorf("unsupported node type: %T", x.tree())
	}
}

// EvalDeclaredValue evaluates the value a usage declaration binds, as a read of
// the declaration does: in its own scope, and answering to its declared type. A
// usage binding none but shaped as an Array by its own features is that Array.
func (ctx *Context) EvalDeclaredValue(sym *symbols.Symbol) (Value, error) {
	sym = ctx.readFeature(sym)
	value := ctx.extractDefaultValue(sym)
	if value == nil {
		defer ctx.beginRun()()
		if val, ok, err := ctx.declaredArrayValue(sym); ok {
			return val, err
		}
		// A calc definition, or a calc usage awaiting arguments, is a function.
		if val, ok, err := ctx.FunctionValue(sym); ok {
			return val, err
		}
		// A calc usage returning one unnamed result is read as that result.
		if lower.IsCalcUsageSymbol(sym) && ctx.returnsResult(sym) {
			return newEvalContext(ctx, sym.OwnerScope).evalCalcUsageMembers(sym, resultSegments)
		}
		// A namespace-level object usage reads as the objects it denotes for the run.
		if ctx.namesOneObject(sym) || ctx.namesObjects(sym) {
			return ctx.denotedValue(sym)
		}
		// A usage a binding connector governs reads as the binding's value, as
		// an expression read of the same name answers.
		if class, _ := ctx.namespaceClassMember(sym); class != nil || ctx.optionalValueless(sym) {
			if val, bound, err := ctx.namespaceBoundValue(sym); bound || err != nil {
				return val, err
			}
		}
		if val, ok, err := ctx.emptyOptionalDeclaration(sym); ok || err != nil {
			return val, err
		}
		// Read as a name of it is read: a feature nothing values is undetermined.
		return newEvalContext(ctx, sym.OwnerScope).withoutValue(sym, ctx.QualifiedName(sym))
	}
	defer ctx.beginRun()()

	return newEvalContext(ctx, sym.OwnerScope).declaredValue(sym, value)
}

// readFeature is the feature a read of sym reads: sym, or for a feature its owner's notation implies
// (a flow's end, a transition's link), the library feature it redefines (KerML 8.3.3.3.4).
func (ctx *Context) readFeature(sym *symbols.Symbol) *symbols.Symbol {
	if sym == nil || sym.Named() || ctx.model.semantics == nil {
		return sym
	}
	if _, implied := symbols.ImpliedDeclOf(sym); !implied {
		if sym.Expr == nil || sym.Expr.Role != symbols.ExpressionTransitionLink && sym.Expr.Role != symbols.ExpressionTransitionLinkParameter {
			return sym
		}
	}
	if redefined := ctx.model.semantics.NamingFeature(sym); redefined != nil {
		return redefined
	}
	return sym
}

// ArgumentError reports the argument of an argument list, by position, whose
// evaluation failed.
type ArgumentError struct {
	Index int
	Err   error
}

func (e *ArgumentError) Error() string { return fmt.Sprintf("argument %d: %v", e.Index+1, e.Err) }

// Unwrap returns the evaluation error itself.
func (e *ArgumentError) Unwrap() error { return e.Err }

// evalLiteralInteger evaluates an integer literal, of any magnitude: KerML's
// Integer is the mathematical integers.
func (ec *EvalContext) evalLiteralInteger(expr *program.Expr) (Value, error) {
	if expr.Const.Kind == semantics.ValInvalid {
		return Value{}, fmt.Errorf("%w: literal %s is no Integer", ErrTypeMismatch, expr.Text)
	}
	return Value{Kind: ValConst, Const: expr.Const}, nil
}

// evalLiteralReal evaluates a decimal literal to the exact Rational it denotes
// (KerML 1.0 §8.4.4.9.2), refusing one beyond the size budget.
func (ec *EvalContext) evalLiteralReal(expr *program.Expr) (Value, error) {
	val := expr.Const
	if val.Kind == semantics.ValInvalid || ec.ctx.maxIntegerBits != semantics.DefaultMaxIntegerBits {
		// Lowering reads a literal within the default budget; a run granted another reads it within its own.
		var err error
		if val, err = semantics.ParseRational(expr.Text, ec.ctx.maxIntegerBits); err != nil {
			return Value{}, fmt.Errorf("literal %s: %w", expr.Text, integerSizeHint(err))
		}
	}
	return Value{Kind: ValConst, Const: val}, nil
}

// emptyOfFeature is emptyOfDeclared for the values a feature declares it holds.
func (ctx *Context) emptyOfFeature(feat *EffectiveFeature) (Value, bool) {
	if feat == nil {
		return Value{}, false
	}
	return ctx.emptyOfSymbol(feat.heldBy())
}

// emptyOfSymbol is emptyOfDeclared for the values a declared feature holds.
func (ctx *Context) emptyOfSymbol(sym *symbols.Symbol) (Value, bool) {
	if ctx.model.semantics == nil || sym == nil {
		return Value{}, false
	}
	return ctx.emptyOfDimension(ctx.model.semantics.DimensionOfFeature(sym))
}

// emptyOfDimension is the empty sequence of quantities of a dimension, in its
// coherent unit; false where none is fixed or it is dimensionless.
func (ctx *Context) emptyOfDimension(dim semantics.Dimension, ok bool) (Value, bool) {
	if !ok || dim.Term.Dimensionless() {
		return Value{}, false
	}
	unit, ok := ctx.model.semantics.CoherentUnit(dim)
	if !ok {
		return Value{}, false
	}
	return newEmptySequenceOf(unit), true
}

// readFeatureValue is what fv reads as in an expression, an empty read typed by
// the quantities its feature declares.
func (ctx *Context) readFeatureValue(fv *FeatureValue, name string) (Value, error) {
	val, err := fv.ReadValue(name)
	if err != nil || val.Kind != ValSequence || val.Sequence().Size() != 0 {
		return val, err
	}
	if typed, ok := ctx.emptyOfFeature(fv.Feature); ok {
		return typed, nil
	}
	return val, nil
}

// resolvedHere is the record of x with its names resolved in this context's
// scope: its own, or that of its tree lowered here when it was lowered elsewhere.
func (ec *EvalContext) resolvedHere(x lowered) *program.Expr {
	if x.entry.Scope != ec.scope {
		x = ec.lowered(x.tree())
	}
	return x.expr()
}

// thatName is the implicit feature every usage takes from the base usage: it
// names the instance featuring the value being evaluated ([KerML, 8.4.2]).
const thatName = "that"

// thisName is the context occurrence of what is being evaluated, which for a
// performance an object owns is that object ([KerML] Occurrences::this).
const thisName = "this"

// frameFeatureValue reads the resolved member sym, qualified by qualifier, from the innermost
// frame whose owner is (or specializes) the qualifier, under the name that owner's run binds it by.
func (ec *EvalContext) frameFeatureValue(qualifier, sym *symbols.Symbol) (Value, bool, error) {
	for i := len(ec.frames) - 1; i >= 0; i-- {
		f := ec.frames[i]
		if f.lexical {
			continue
		}
		if f.owner != nil {
			if !f.owner.qualifiedBy(ec.ctx, qualifier) {
				continue
			}
			name, ok := f.owner.memberName(ec.ctx, sym)
			if !ok {
				continue
			}
			if val, ok, err := f.read(ec.ctx, name); err != nil {
				return Value{}, false, err
			} else if ok {
				return val, true, nil
			}
			continue
		}
		// A frame of an action or state performance qualifies by the behavior it
		// runs: `Run::context` inside a call it performs reads the parameter the
		// running performance bound it under.
		if !f.runs(ec.ctx, qualifier) {
			continue
		}
		if val, ok, err := f.read(ec.ctx, sym.Name); err != nil {
			return Value{}, false, err
		} else if ok {
			return val, true, nil
		}
		// A machine's attribute named before its turn is read by the key it is held under.
		if bound, holds := f.heldName(sym); holds && f.machine != nil {
			if val, ok, err := f.readFirst(ec.ctx, bound); ok || err != nil {
				return val, ok, err
			}
		}
	}
	return Value{}, false, nil
}

// writeFrameFeature is frameFeatureValue for a write: value goes into the innermost
// frame whose run or owner qualifies by qualifier, under the name it binds sym by.
// A frame carrying its run's write path lands the write there — checked, mirrored
// into the run's occurrence, and streamed as the run's own statements write it — so
// `this.x` and `Run::x` keep landing on the same storage.
func (ec *EvalContext) writeFrameFeature(qualifier, sym *symbols.Symbol, value Value, constraints ...*symbols.Symbol) (bool, error) {
	for i := len(ec.frames) - 1; i >= 0; i-- {
		f := ec.frames[i]
		if f.lexical {
			continue
		}
		if f.owner != nil {
			if !f.owner.qualifiedBy(ec.ctx, qualifier) || slices.ContainsFunc(constraints, func(typ *symbols.Symbol) bool {
				return !f.owner.qualifiedBy(ec.ctx, typ)
			}) {
				continue
			}
			name, ok := f.owner.memberName(ec.ctx, sym)
			if !ok {
				continue
			}
			if f.write != nil {
				return true, f.write(f, name, value)
			}
			f.set(name, value)
			return true, nil
		}
		// A frame of an action or state performance qualifies by the behavior it
		// runs, as it does for reads.
		if !f.runs(ec.ctx, qualifier) || slices.ContainsFunc(constraints, func(typ *symbols.Symbol) bool {
			return !f.runs(ec.ctx, typ)
		}) {
			continue
		}
		if f.write != nil {
			return true, f.write(f, sym.Name, value)
		}
		f.set(sym.Name, value)
		// The run's occurrence holds this feature once materialized — take it from
		// the run's own hook, not a pointer the context captured before it existed.
		oc := ec.occurrence
		if oc == nil && ec.thisOccurrence != nil {
			var err error
			if oc, err = ec.thisOccurrence(); err != nil {
				return true, err
			}
		}
		if oc != nil && ec.ctx.satisfiesQualifiedWrite(oc, qualifier, constraints) {
			if err := oc.BindFeatureValue(ec.ctx, sym.Name, value); err != nil {
				return true, err
			}
		}
		return true, nil
	}
	return false, nil
}

// modelLevel reports an evaluation featured by nothing: no object, element or
// behavior supplies feature values, so the model alone determines them.
func (ec *EvalContext) modelLevel() bool {
	return ec.self == nil && ec.features == nil && !ec.inBehaviorBody && !ec.hasPerformanceFrame()
}

// undeterminedFeature is the model-level value of a feature nothing gives a
// value to: as many values as its multiplicity states, none of them known;
// the empty sequence where it states there are none.
func (ec *EvalContext) undeterminedFeature(sym *symbols.Symbol, spelled string) Value {
	count := ec.ctx.featureMultiplicity(sym, ec.ctx.findOwnerType(sym))
	if n, exact := count.Exactly(); exact && n == 0 {
		if typed, ok := ec.ctx.emptyOfSymbol(sym); ok {
			return typed
		}
		return sequenceOf(nil)
	}
	return unsetFeatureValue(spelled, count, sym)
}

// declaresType reports a symbol that declares a type: a definition, or a KerML
// class, struct, behavior, datatype or function, which the parser records as a
// usage and the symbol builder classifies as the type it declares.
func declaresType(sym *symbols.Symbol) bool {
	if isDefinitionSymbol(sym) {
		return true
	}
	switch sym.Kind {
	case symbols.SymbolKerMLType, symbols.SymbolMetaclass, symbols.SymbolAttributeDef, symbols.SymbolCalcDef:
		return true
	default:
		return false
	}
}

// partOf is the element segment i of the qualified name at reads was resolved to.
func partOf(at *program.Expr, i int) (*symbols.Symbol, bool) {
	if i < 0 || i >= len(at.Path) || at.Path[i].Sym == nil {
		return nil, false
	}
	return at.Path[i].Sym, true
}

// binding reports whether sym's value is being evaluated.
func (ctx *Context) binding(sym *symbols.Symbol) bool {
	return slices.Contains(ctx.bindingStack, sym)
}

// enterBinding keeps sym on the binding stack until leave is called: a value reaching
// back to a declaration being evaluated, by qualified name (`attribute a = test::self::a`)
// or through another's, is a cycle, not a recursion.
func (ctx *Context) enterBinding(sym *symbols.Symbol) (leave func(), err error) {
	if ctx.binding(sym) {
		return nil, &cyclicBindingError{Usage: sym, Stated: ctx.QualifiedName(sym)}
	}
	ctx.bindingStack = append(ctx.bindingStack, sym)
	return func() { ctx.bindingStack = ctx.bindingStack[:len(ctx.bindingStack)-1] }, nil
}

// bindNamespace records the value a namespace-level usage denotes for the run; a probe
// that made it is undone with it.
func (ctx *Context) bindNamespace(sym *symbols.Symbol, val Value) {
	ctx.noteProbeUndo(func() { ctx.unbindNamespace(sym) })
	ctx.namespaceBindings[sym] = val
}

// unbindNamespace forgets a namespace-level usage's binding, and what was read to make it.
func (ctx *Context) unbindNamespace(sym *symbols.Symbol) {
	delete(ctx.namespaceBindings, sym)
	delete(ctx.bindingReads, sym)
}

// conformDeclared holds val as the value of the feature sym declares, once it answers to
// the declared type, uniqueness and multiplicity (KerML 1.0 §7.3.4).
func (ec *EvalContext) conformDeclared(sym *symbols.Symbol, val Value) (Value, error) {
	return ec.conformHeld(sym, val, true)
}

// conformHeld is conformDeclared, judging an undetermined count against the effective
// multiplicity only when countJudged.
func (ec *EvalContext) conformHeld(sym *symbols.Symbol, val Value, countJudged bool) (Value, error) {
	what := func() string { return fmt.Sprintf("feature value %s", ec.ctx.QualifiedName(sym)) }
	if err := ec.ctx.checkWriteType(sym.OwnerScope, what, ec.ctx.extractType(sym), &val, admitDeclared); err != nil {
		return Value{}, err
	}
	if msg := ec.ctx.declaredUniquenessRefusal(sym, &val); msg != "" {
		return Value{}, fmt.Errorf("%s: %w: %s", what(), ErrUniquenessViolation, msg)
	}
	if countJudged {
		if msg := ec.ctx.declaredCountRefusal(sym, &val); msg != "" {
			return Value{}, fmt.Errorf("%s: %w: %s", what(), ErrMultiplicityViolation, msg)
		}
	}
	if err := ec.ctx.classifyHeld(sym, val); err != nil {
		return Value{}, fmt.Errorf("%s: %w", what(), err)
	}
	val, err := ec.ctx.declaredCollection(sym, val)
	if err != nil {
		return Value{}, fmt.Errorf("%s: %w", what(), err)
	}
	return ec.bindVariationOf(sym, ec.ctx.classifiedFrame(sym, val))
}

// occurrenceReference evaluates a name denoting objects of its own — an occurrence, a
// structured value, or a namespace's collection of occurrences — as those objects,
// materialized once. Reports whether the symbol denotes such objects.
func (ec *EvalContext) occurrenceReference(sym *symbols.Symbol) (Value, bool, error) {
	if !ec.ctx.namesOneObject(sym) && !ec.ctx.namesObjects(sym) {
		class, _ := ec.ctx.namespaceClassMember(sym)
		if class == nil && !ec.ctx.optionalValueless(sym) {
			return Value{}, false, nil
		}
		// Of itself the usage may denote nothing, but a binding connector
		// may have bound it to another usage's value, or a subsetting may
		// have filled it — reads through the binding answer those.
		ec.ctx.noteDeclarationRead(sym)
		if val, bound, err := ec.ctx.namespaceBoundValue(sym); bound || err != nil {
			return val, bound, err
		}
		return ec.ctx.emptyOptionalDeclaration(sym)
	}
	ec.ctx.noteDeclarationRead(sym)
	if val, ok, err := ec.bodyPartValue(sym); ok {
		return val, true, err
	}
	val, err := ec.ctx.denotedValue(sym)
	return val, true, err
}

// bodyPartValue is the object a part declared in a `{ … }` body denotes on the object the
// body is evaluated on. ok is false when sym is no such part.
func (ec *EvalContext) bodyPartValue(sym *symbols.Symbol) (Value, bool, error) {
	holder := ec.bodyHolder(sym)
	if holder == nil || !ec.ctx.namesOneObject(sym) {
		return Value{}, false, nil
	}
	inst, err := ec.ctx.bodyOccurrence(sym, holder)
	if err != nil {
		return Value{}, true, fmt.Errorf("usage %s: %w", SymbolText(sym), err)
	}
	val, err := ec.ctx.objectValue(inst)
	return val, true, err
}

// bodyHolder is the object a `{ … }` body declaring sym is evaluated on: the bound object, or
// the nearest one enclosing it that the body does not declare. Nil when there is no such object.
func (ec *EvalContext) bodyHolder(sym *symbols.Symbol) *Instance {
	if sym.OwnerScope == nil || !sym.OwnerScope.BodyLocal() {
		return nil
	}
	for inst := ec.self; inst != nil; inst, _ = inst.Owner() {
		if !declaredInScope(inst.Type, sym.OwnerScope) {
			return inst
		}
	}
	return nil
}

// declaredInScope reports whether sym is declared in scope or a scope nested in it.
func declaredInScope(sym *symbols.Symbol, scope *symbols.Scope) bool {
	if sym == nil {
		return false
	}
	for current := sym.OwnerScope; current != nil; current = current.Parent() {
		if current == scope {
			return true
		}
	}
	return false
}

// emptyDeclaredFeature reads a valueless feature of lower bound 0 on an object as the
// empty sequence; at model level emptyOptionalDeclaration decides. A variation is a choice.
func (ec *EvalContext) emptyDeclaredFeature(sym *symbols.Symbol) (Value, bool) {
	if ec.modelLevel() || !ec.ctx.optionalValueless(sym) || ec.ctx.model.semantics.IsVariationFeature(sym) {
		return Value{}, false
	}
	return sequenceOf(nil), true
}

// emptyOptionalDeclaration reads a namespace usage of lower bound 0 nothing binds as what
// subsets it, else empty: the model declares it holds none. A behavior's parameter stays open.
func (ctx *Context) emptyOptionalDeclaration(sym *symbols.Symbol) (Value, bool, error) {
	if !ctx.optionalValueless(sym) || ctx.model.semantics.IsVariationFeature(sym) || semantics.IsBehaviorParameter(sym) {
		return Value{}, false, nil
	}
	if objs, subsetted, err := ctx.namespacedSubsetObjects(sym); err != nil {
		return Value{}, true, err
	} else if subsetted {
		elements := make([]Value, 0, len(objs))
		for _, inst := range objs {
			obj, err := ctx.objectValue(inst)
			if err != nil {
				return Value{}, true, err
			}
			elements = append(elements, obj)
		}
		if len(elements) == 1 {
			return elements[0], true, nil
		}
		return sequenceOf(elements), true, nil
	}
	if typed, ok := ctx.emptyOfSymbol(sym); ok {
		return typed, true, nil
	}
	return sequenceOf(nil), true, nil
}

// namesSelf reports whether the name resolves, where the expression was written,
// to the `self` feature every thing has of itself or a restatement of it.
func (ec *EvalContext) namesSelf(name string) bool {
	if ec.scope == nil {
		return false
	}
	sym, ok := ec.lookupName(name)
	return ok && ec.ctx.model.semantics.IsSelf(sym)
}

// namesOccurrenceThis reports whether the name resolves to the library's
// context occurrence feature `this` where the expression was written.
func (ec *EvalContext) namesOccurrenceThis(name string) bool {
	if ec.scope == nil {
		return false
	}
	sym, ok := ec.lookupName(name)
	return ok && ec.ctx.model.resolver.IsOccurrenceThis(sym)
}

// scopeNames reports whether the scope evaluated in resolves name at all.
func (ec *EvalContext) scopeNames(name string) bool {
	if ec.scope == nil {
		return false
	}
	_, ok := ec.lookupName(name)
	return ok
}

// thisValue is the context occurrence `this` denotes in the body being evaluated:
// contextOccurrence of the run's occurrence or of the object evaluated on, as a member read answers.
func (ec *EvalContext) thisValue() (Value, error) {
	occurrence := ec.occurrence
	if occurrence == nil && ec.thisOccurrence != nil {
		materialized, err := ec.thisOccurrence()
		if err != nil {
			return Value{}, fmt.Errorf("%w: %w", errThisNotAnObject, err)
		}
		occurrence = materialized
		ec.occurrence = materialized
	}
	switch {
	case occurrence != nil && occurrence.owner != nil:
		return Value{Kind: ValInstance, Instance: ec.ctx.contextOccurrence(occurrence).ID}, nil
	case ec.self != nil:
		return Value{Kind: ValInstance, Instance: ec.ctx.contextOccurrence(ec.self).ID}, nil
	case occurrence != nil:
		return Value{Kind: ValInstance, Instance: occurrence.ID}, nil
	}
	object := ec.ctx.model.resolver.ThisContext(ec.scope)
	if object == nil {
		return Value{}, fmt.Errorf("%w: this names the performance itself, which no object owns",
			errThisNotAnObject)
	}
	// A check about no object reads the type's declared defaults: `this`
	// there is an exemplar of the type, made for the check.
	if inst, checking, err := ec.ctx.exemplarOf(object); checking {
		if err != nil {
			return Value{}, fmt.Errorf("%w: no exemplar of %s: %v", errThisNotAnObject, SymbolText(object), err)
		}
		return Value{Kind: ValInstance, Instance: inst.ID}, nil
	}
	return Value{}, fmt.Errorf("%w: no object of %s performs this body",
		errThisNotAnObject, SymbolText(object))
}

// contextOccurrence is what `this` denotes on inst: through owned performances to the first holder
// that is not one (Objects.kerml ownedPerformances::this, Performances.kerml subperformances::this).
func (ctx *Context) contextOccurrence(inst *Instance) *Instance {
	for inst.owner != nil && inst.Type.Kind.IsPerformance() {
		inst = inst.owner
	}
	return inst
}

// selfFeatureInScope reports whether the bound instance's feature of that name
// may answer here: in a behavior body only when the name resolves to it.
func (ec *EvalContext) selfFeatureInScope(name string) bool {
	if !ec.inBehaviorBody {
		return !ec.conditionOwnFeature(name)
	}
	if ec.ctx == nil || ec.ctx.model.resolver == nil || ec.scope == nil {
		return false
	}
	sym, ok := ec.lookupName(name)
	return ok && performerHoldsFeature(ec.ctx, ec.self, sym)
}

// conditionOwnFeature reports whether name is the evaluated condition's own feature, not the bound
// instance's of that spelling (KerML §8.2.3.5); one whose value is being evaluated looks past itself.
func (ec *EvalContext) conditionOwnFeature(name string) bool {
	bound, declared := ec.features[name]
	if !declared || bound.held == nil || ec.resolving[name] {
		return false
	}
	return !performerHoldsFeature(ec.ctx, ec.self, bound.held)
}

// selfFeatureValue reads the named feature value of the bound instance. Reports whether the
// instance has such a feature value; an error means the feature value exists but could not be
// materialized.
func (ec *EvalContext) selfFeatureValue(name string) (Value, bool, error) {
	return ec.featureValueOn(ec.self, name)
}

// performanceFeatureValue reads a name resolving to a feature of the behavior performed
// from the performance's own occurrence, unless a frame holds the feature unset.
func (ec *EvalContext) performanceFeatureValue(name string, unset *symbols.Symbol) (Value, bool, error) {
	if ec.occurrence == nil || ec.holds(unset) || ec.scope == nil || ec.ctx.model.resolver == nil {
		return Value{}, false, nil
	}
	if name == thisName || name == thatName {
		return Value{}, false, nil
	}
	sym, ok := ec.lookupName(name)
	if !ok {
		return Value{}, false, nil
	}
	return ec.performanceFeatureOf(sym)
}

// performanceFeatureOf reads sym, a feature the performance's type holds, from the
// performance's own occurrence: `entryAction` or `part fresh` in a body is the performance's.
func (ec *EvalContext) performanceFeatureOf(sym *symbols.Symbol) (Value, bool, error) {
	occurrence := ec.occurrence
	if occurrence == nil || occurrence == ec.self || sym == nil || ec.ctx.model.semantics.IsSelf(sym) ||
		!performerHoldsFeature(ec.ctx, occurrence, sym) {
		return Value{}, false, nil
	}
	return ec.featureValueOn(occurrence, sym.Name)
}

// featureValueOn reads inst's named feature; ok reports whether inst holds it, and an
// error a feature value that exists but could not be materialized.
func (ec *EvalContext) featureValueOn(inst *Instance, name string) (Value, bool, error) {
	// A clock's currentTime, under any of its names, is the run's shared clock.
	if now, isClock, err := ec.ctx.clockMember(inst, name); isClock {
		return now, true, err
	}
	// A constraint usage the object enacts is the predicate evaluated on it, as a
	// chain through the object reads it (chainFeatureValue).
	if sym, ok := ec.enactedConstraint(inst, name); ok {
		val, err := ec.constraintUsageRead(inst, sym)
		return val, true, err
	}
	if _, ok := inst.FeatureValues[name]; !ok && !ec.ctx.derivesKernelCollection(inst, name) {
		// A member the shape leaves out, which the default the holder governs over states.
		if val, ok, err := ec.ctx.holderDefaultMember(inst, name); ok {
			return val, true, err
		}
		return Value{}, false, nil
	}
	fv, open, err := ec.memberFeatureValue(inst, name)
	if err != nil {
		return Value{}, true, err
	}
	// Read on an object only the model stands behind, a feature whose count the
	// model leaves open has no fixed sequence of values, as a chain reads it.
	if value, ok := ec.openFeatureRead(inst, fv, open, "", name); ok {
		return value, true, nil
	}
	value, err := ec.ctx.readFeatureValue(fv, name)
	if err != nil {
		return value, true, err
	}
	// An object the feature holds is read as what it denotes, as a chain reads it.
	if held, ok := ec.ctx.instances[value.Instance]; ok && value.Kind == ValInstance {
		value, err = ec.ctx.objectValue(held)
	}
	return value, true, err
}

// declaredMember is what an object of sym holds under name: a feature of its
// shape sym inherits under that name, or a member (calc usage, variant) the model
// reaches by name. A feature a redefinition removed from sym's namespace is held
// only under its redefiner's names (KerML §7.3.4.5).
func (ctx *Context) declaredMember(sym *symbols.Symbol, name string) (*symbols.Symbol, bool) {
	if feat, masked := ctx.shapeMember(sym, name); feat != nil && !masked {
		return feat, true
	}
	return ctx.model.semantics.LookupMember(sym, name)
}

// shapeMember is the feature of sym's shape named name, and whether sym does not
// inherit it under that name because a feature of sym redefines it; a redefiner
// that takes the redefined name is the member the name reads (KerML §8.3.3.1.10).
func (ctx *Context) shapeMember(sym *symbols.Symbol, name string) (feat *symbols.Symbol, masked bool) {
	var hidden *symbols.Symbol
	for _, f := range ctx.FeaturesOf(sym) {
		if f.Name != name || f.Symbol == nil {
			continue
		}
		if !ctx.model.semantics.InheritanceMasked(sym, f.Symbol) {
			return f.Symbol, false
		}
		if redefiner := ctx.model.semantics.NamingRedefiner(sym, f.Symbol); redefiner != nil {
			return redefiner, false
		}
		if hidden == nil {
			hidden = f.Symbol
		}
	}
	if hidden == nil {
		return nil, false
	}
	// A namesake inherited along another path keeps the name (`B :> A1, A2` with
	// `b :>> A1::a` still has `A2::a`), so the namespace decides.
	if surviving, ok := ctx.model.semantics.LookupMember(sym, name); ok && surviving != nil {
		return surviving, false
	}
	// A chain still reads the name through a general that does not redefine it, as the static read does.
	if read, ok := ctx.model.resolver.ReadMember(sym, name); ok && read != nil {
		return read, false
	}
	return hidden, true
}

// ownFeature reads a feature a value answers from itself: a metaobject's
// reflective feature, or a library feature of an array, vector, quantity,
// measurement reference or frame.
func (ec *EvalContext) ownFeature(value Value, name string) (Value, error) {
	if value.Kind == ValMetaobject {
		return ec.metaobjectFeature(value, name)
	}
	member, ok, err := ec.ctx.structuredFeature(value, name)
	if err != nil {
		return Value{}, err
	}
	if !ok {
		return Value{}, fmt.Errorf("%w: %s has no feature %s", ErrTypeMismatch, DescribeValue(value), name)
	}
	return member, nil
}

// enumLiteralValue is the value a literal declares — a scalar-specializing
// enumeration's literal *is* its value — else the identity of the literal.
func (ec *EvalContext) enumLiteralValue(sym *symbols.Symbol) (Value, error) {
	value := semantics.LiteralValue(sym)
	if value == nil {
		return NewEnumLiteral(sym), nil
	}
	val, err := ec.evalIn(DeclScope(sym)).Eval(value)
	if err != nil {
		return Value{}, fmt.Errorf("enumeration literal %s: %w", sym.Name, err)
	}
	if err := ec.ctx.holdAsReal(&val, semantics.EnumerationOwning(sym)); err != nil {
		return Value{}, fmt.Errorf("enumeration literal %s: %w", sym.Name, err)
	}
	return val.ofLiteral(sym), nil
}

// EnumerationLiteralValue is the value sym has when it is an enumeration
// literal, reported as such so a caller holding only a symbol — an `%eval` of a
// literal — answers with the value rather than "no value".
func (ctx *Context) EnumerationLiteralValue(sym *symbols.Symbol) (Value, bool, error) {
	if semantics.EnumerationOwning(sym) == nil {
		return Value{}, false, nil
	}
	val, err := newEvalContext(ctx, DeclScope(sym)).enumLiteralValue(sym)
	return val, true, err
}

// enumLiteralObject returns the object a literal stands for, materialized once
// so the features it carries read the same object every time.
func (ctx *Context) enumLiteralObject(literal *symbols.Symbol) (*Instance, error) {
	if literal == nil {
		return nil, fmt.Errorf("%w: the literal was never resolved", errNotALiteral)
	}
	inst, err := ctx.occurrenceOf(literal)
	if err != nil {
		return nil, fmt.Errorf("enumeration literal %s: %w", literal.Name, err)
	}
	return inst, nil
}

// enumerationSummary names the literals an enumeration declares, for a report
// about a qualified name that is none of them.
func (ctx *Context) enumerationSummary(enum *symbols.Symbol) string {
	literals := ctx.model.semantics.LiteralsOf(enum)
	if len(literals) == 0 {
		return "it declares no literals"
	}
	names := make([]string, 0, len(literals))
	for _, lit := range literals {
		names = append(names, lit.Name)
	}
	return "literals: " + strings.Join(names, ", ")
}

// unimplementedOperators names the operators the runtime does not evaluate and
// says what each would need, so reaching one reports why rather than "unsupported".
var unimplementedOperators = map[program.Operator]string{
	program.OpBitNot: "bitwise complement is declared by no function library the runtime applies",
	program.OpIndex:  "indexing is evaluated from an IndexExpression, not this operator",
}

// evalOperator evaluates an operator expression. A constant one is answered by
// the folder; every other operator the folder recognizes is evaluated here, so
// an operand that depends on a parameter does not make the operator fail.
func (ec *EvalContext) evalOperator(x lowered) (Value, error) {
	// Try constant folding first
	if semVal, ok := x.entry.Folded(ec.ctx.model.semantics, ec.ctx.maxIntegerBits); ok {
		return Value{Kind: ValConst, Const: semVal}, nil
	}

	// Otherwise, recursively eval operands
	op := x.op()
	switch op {
	case program.OpConditional:
		return ec.evalConditional(x)
	case program.OpNullCoalesce:
		return ec.evalNullCoalesce(x)
	case program.OpAdd, program.OpSub, program.OpMul, program.OpDiv, program.OpMod, program.OpPow:
		return ec.evalArithmetic(x)
	case program.OpEq, program.OpNeq:
		return ec.evalEquality(x)
	case program.OpEqEqEq, program.OpNeqEqEq:
		return ec.evalIdentity(x)
	case program.OpLt, program.OpLe, program.OpGt, program.OpGe:
		return ec.evalComparison(x)
	case program.OpAnd, program.OpConditionalAnd, program.OpOr, program.OpConditionalOr, program.OpXor, program.OpImplies:
		return ec.evalLogical(x)
	case program.OpNeg, program.OpPos, program.OpNot:
		return ec.evalUnary(x)
	case program.OpRange:
		return ec.evalRange(x)
	case program.OpAt:
		if ec.classifiesValue(x) {
			return ec.evalTypeClassification(x)
		}
		return ec.evalClassification(x)
	case program.OpMetaAt:
		return ec.evalClassification(x)
	case program.OpHasType, program.OpIsType:
		return ec.evalTypeClassification(x)
	case program.OpAs:
		return ec.evalCast(x)
	case program.OpAll:
		return ec.evalExtent(x)
	case program.OpMeta:
		return ec.evalMetaCast(x)
	default:
		if why, ok := unimplementedOperators[op]; ok {
			return Value{}, fmt.Errorf("%w: '%s': %s", errUnsupportedOperator, op, why)
		}
		return Value{}, fmt.Errorf("%w: '%s'", errUnsupportedOperator, op)
	}
}

// classifiesValue reports whether `x @ T` is `x istype T`: a subject is written
// and T is an ordinary type, not a metadata type (which only annotations have).
func (ec *EvalContext) classifiesValue(x lowered) bool {
	expr := x.expr()
	n := x.operator()
	if len(expr.Args) != 1 || n.TypeRef == nil {
		return false
	}
	target, ok := ec.resolveClassificationType(n.TypeRef, ec.resolvedHere(x))
	return ok && !semantics.IsMetadataType(target)
}

// evalTypeClassification evaluates `x hastype T`, `x istype T` and the value form of `x @ T`
// (KerML 1.0 §7.4.9.2): `hastype` reads the direct types alone, `@` holds when any value is of T.
func (ec *EvalContext) evalTypeClassification(x lowered) (Value, error) {
	expr := x.expr()
	op := x.op()
	n := x.operator()
	if len(expr.Args) != 1 || n.TypeRef == nil {
		return Value{}, fmt.Errorf("%w: '%s' requires one value and one type",
			ErrTypeMismatch, op)
	}
	target, ok := ec.resolveClassificationType(n.TypeRef, ec.resolvedHere(x))
	if !ok {
		return Value{}, fmt.Errorf("%w: %s", errUnresolvedType,
			lower.NameText(n.TypeRef))
	}
	value, err := ec.evalExpr(x.arg(0))
	if err != nil {
		return Value{}, err
	}
	declared := ec.declaredOperandTypes(x.arg(0).tree())
	if value.Kind == ValUndetermined {
		return classifyUndetermined(lower.OperatorKindOf(op), value, ec.undeterminedClassification(declared, target)), nil
	}
	by := byAnyType
	if op == program.OpHasType {
		by = byOwnType
	}
	matches, err := ec.valuesClassified(soleElement(value), target, declared, by, op == program.OpAt)
	if err != nil {
		return Value{}, err
	}
	return boolValue(matches), nil
}

// valuesClassified reports whether target classifies every value of value — or, for `@`, any
// (KerML 1.0 §7.4.9.2) — so an empty value satisfies `istype` and `hastype` and fails `@`.
func (ec *EvalContext) valuesClassified(
	value Value, target *symbols.Symbol, declared []*symbols.Symbol, by classifiedBy, anyOf bool,
) (bool, error) {
	var elements []Value
	switch value.Kind {
	case ValNull, ValInvalid, ValSequence, ValSet:
		elements = elementsOf(value)
	default:
		elements = []Value{value}
	}
	for _, element := range elements {
		verdict, err := ec.ctx.classifyValue(ec.scope, element, target, declared, by)
		if err != nil {
			return false, err
		}
		if (verdict == semantics.ClassifiesAll) == anyOf {
			return anyOf, nil
		}
	}
	return !anyOf, nil
}

// directValueTypes names the types a value is of, resolved in the scope reading it:
// the scalar type of a constant, the enumeration a literal belongs to, for an object its
// declared type then the type of each feature it was held as a value of, and for a selected
// variant the variant itself then what its object was held by.
func (ctx *Context) directValueTypes(scope *symbols.Scope, value Value) ([]*symbols.Symbol, error) {
	id, ok := value.Object()
	if !ok {
		typ, err := ctx.directValueType(scope, value)
		if err != nil {
			return nil, err
		}
		return []*symbols.Symbol{typ}, nil
	}
	inst, ok := ctx.instances[id]
	if !ok || inst == nil || inst.Type == nil {
		return nil, fmt.Errorf("%w: instance %d", errUndeterminedValueType, id)
	}
	var out []*symbols.Symbol
	types := inst.types()
	if value.Kind == ValVariant {
		out, types = []*symbols.Symbol{value.Variant()}, inst.classifiers
	}
	for _, sym := range types {
		for _, typ := range ctx.directTypes(sym) {
			if !slices.Contains(out, typ) {
				out = append(out, typ)
			}
		}
	}
	return out, nil
}

// directTypes is every type a feature is typed by, stated or inherited through what it
// subsets, redefines or references (KerML 1.0 §7.3.4.3–§7.3.4.4), else sym itself.
func (ctx *Context) directTypes(sym *symbols.Symbol) []*symbols.Symbol {
	if types := ctx.effectiveTypes(sym); len(types) > 0 {
		return types
	}
	return []*symbols.Symbol{sym}
}

// directValueType names the one type a value is of (see directValueTypes); an object
// answers with its declared type, a selected variant with the variant.
func (ctx *Context) directValueType(scope *symbols.Scope, value Value) (*symbols.Symbol, error) {
	if _, ok := value.Object(); ok {
		types, err := ctx.directValueTypes(scope, value)
		if err != nil {
			return nil, err
		}
		return types[0], nil
	}
	switch value.Kind {
	case ValConst:
		switch value.Const.Kind {
		case semantics.ValInt, semantics.ValRational, semantics.ValReal, semantics.ValBool:
			return ctx.scalarValueType(scope, value)
		case semantics.ValInfinity:
			// `*` is the natural number exceeding every other (KerML 8.4.4.6);
			// `-*` is no Natural, so Integer is the narrowest type holding it.
			fqn := positiveTypeFQN
			if value.Const.IsNegativeInfinity() {
				fqn = integerTypeFQN
			}
			if direct := ctx.librarySymbol(fqn); direct != nil {
				return direct, nil
			}
			return nil, fmt.Errorf("%w: direct type %q", errUndeterminedValueType, fqn)
		default:
			return nil, fmt.Errorf("%w: %s", errUndeterminedValueType, value.Kind)
		}
	case ValString, ValComplex:
		return ctx.scalarValueType(scope, value)
	case ValVariant:
		if value.Variant() == nil {
			return nil, fmt.Errorf("%w: variant", errUndeterminedValueType)
		}
		return value.Variant(), nil
	case ValEnumLiteral:
		if value.Literal() == nil {
			return nil, fmt.Errorf("%w: enumeration literal", errUndeterminedValueType)
		}
		enum := semantics.EnumerationOwning(value.Literal())
		if enum == nil {
			return nil, fmt.Errorf("%w: enumeration literal %s",
				errUndeterminedValueType, value.Literal().Name)
		}
		return enum, nil
	case ValFunction:
		// A function is of the calc it is a value of: a usage's type is that usage.
		if value.Function() == nil {
			return nil, fmt.Errorf("%w: function", errUndeterminedValueType)
		}
		return value.Function(), nil
	case ValMetaobject:
		// A metaobject is an instance of the reflective metaclass of its element.
		if value.MetaobjectClass() == nil {
			return nil, fmt.Errorf("%w: metaobject", errUndeterminedValueType)
		}
		return value.MetaobjectClass(), nil
	case ValQuantity:
		if value.Quantity() == nil {
			return nil, fmt.Errorf("%w: quantity", errUndeterminedValueType)
		}
		return ctx.directValueType(scope, Value{Kind: ValConst, Const: value.Quantity().Num})
	case ValArray, ValVector, ValVectorQuantity, ValTensorQuantity:
		return ctx.structuredValueType(value)
	case ValMeasurementRef:
		return ctx.measurementRefValueType(value.MeasurementRef())
	case ValCoordinateFrame:
		return ctx.frameValueType(value.CoordinateFrame())
	case ValCoordinateTransformation:
		return ctx.transformationValueType(value.CoordinateTransformation())
	default:
		return nil, fmt.Errorf("%w: %s", errUndeterminedValueType, value.Kind)
	}
}

// scalarValueType is the ScalarValues type a scalar's representation states (a finite
// real a Rational, KerML 8.4.4.9.2), whatever same-named type scope sees; a NaN is of none.
func (ctx *Context) scalarValueType(scope *symbols.Scope, value Value) (*symbols.Symbol, error) {
	prim := representationPrim(value)
	if prim == semantics.PrimUnknown {
		return nil, fmt.Errorf("%w: NaN is of no scalar type", errUndeterminedValueType)
	}
	if scalar := ctx.scalarLibraryType(value); scalar != nil {
		return scalar, nil
	}
	fqn := semantics.ScalarFQN(prim)
	// Only in a library-free model may a same-named type the model declares stand in.
	if !ctx.libraryLoaded() {
		if typ := ctx.resolveType(scope, fqn[strings.LastIndex(fqn, "::")+2:]); typ != nil {
			return typ, nil
		}
	}
	return nil, fmt.Errorf("%w: direct type %q", errUndeterminedValueType, fqn)
}

// evalClassification evaluates `@T` and `@@T` (metadata of the subject — an
// annotation or its own metaclass — conforms to T) through the semantic model, so the
// verdict is the one an element filter writing the same test reaches.
func (ec *EvalContext) evalClassification(x lowered) (Value, error) {
	elem, err := ec.classifiedElement(x)
	if err != nil {
		return Value{}, err
	}
	classified, err := x.entry.Classifies(ec.ctx.model.semantics, ec.scope, elem)
	if err != nil {
		return Value{}, err
	}
	return Value{Kind: ValConst, Const: semantics.Value{Kind: semantics.ValBool, Bool: classified}}, nil
}

// classifiedElement is the element a classification's subject denotes, since
// metadata annotates elements and not values: the object being evaluated for an
// implicit subject or `self`, the element a name names, else what its value
// denotes.
func (ec *EvalContext) classifiedElement(x lowered) (*symbols.Symbol, error) {
	expr := x.expr()
	op := x.op()
	if len(expr.Args) > 1 {
		return nil, semantics.UnevaluableClassification(
			fmt.Sprintf("`%s` classifies one subject, and %d were given", op, len(expr.Args)), expr.Origin.Span)
	}
	if len(expr.Args) == 0 || isSelfName(x.arg(0).tree()) {
		if ec.self == nil {
			return nil, semantics.UnevaluableClassification(
				fmt.Sprintf("`%s` leaves its subject implicit and no object is being evaluated", op), expr.Origin.Span)
		}
		return ec.self.Type, nil
	}
	subject := x.arg(0).tree()
	// A name is the element it names: what `p @ Safety` classifies is the
	// declaration p, the same element a filter condition would be judged for.
	if qn := subjectName(subject); qn != nil {
		if sym, ok := ec.ctx.resolveQualified(ec.scope, qn); ok && sym != nil {
			return sym, nil
		}
	}
	val, err := ec.Eval(subject)
	if err != nil {
		return nil, err
	}
	elem, ok := ec.elementDenotedBy(val)
	if !ok {
		return nil, semantics.UnevaluableClassification(
			fmt.Sprintf("a %s denotes no element to classify", val.Kind), subject.Span())
	}
	return elem, nil
}

// elementDenotedBy is the element a value stands for: the classifier an object
// was materialized from, the variant a variation was bound to, or the literal an
// enumeration value is. Every other value is a datum, which nothing annotates.
func (ec *EvalContext) elementDenotedBy(val Value) (*symbols.Symbol, bool) {
	switch val.Kind {
	case ValInstance:
		inst, ok := ec.ctx.instances[val.Instance]
		if !ok || inst.Type == nil {
			return nil, false
		}
		return inst.Type, true
	case ValVariant:
		return val.Variant(), val.Variant() != nil
	case ValMetaobject:
		return val.MetaobjectElement(), val.MetaobjectElement() != nil
	default:
		literal := val.EnumerationLiteral()
		return literal, literal != nil
	}
}

// evalConditional evaluates `if c ? a else b`, evaluating only the branch the
// condition selects — the other one is never evaluated, so a guarded recursion
// terminates at its base case.
func (ec *EvalContext) evalConditional(x lowered) (Value, error) {
	expr := x.expr()
	if len(expr.Args) != 3 {
		return Value{}, fmt.Errorf("conditional requires 3 operands, got %d", len(expr.Args))
	}
	cond, err := ec.valueOperandExpr(x.arg(0))
	if err != nil {
		return Value{}, err
	}
	// A condition the model leaves open selects no branch, so neither is
	// evaluated; the result holds as many values as either branch declares.
	if cond.Kind == ValUndetermined {
		if err := ec.ctx.openBoolOperand("condition of 'if'", cond); err != nil {
			return Value{}, err
		}
		count := ec.declaredCount(ec.scope, x.arg(1)).Covering(ec.declaredCount(ec.scope, x.arg(2)))
		return undeterminedOf(count, cond), nil
	}
	held, err := boolOperand("condition of 'if'", cond)
	if err != nil {
		return Value{}, err
	}
	if held {
		return ec.evalHeldExpr(x.arg(1))
	}
	return ec.evalHeldExpr(x.arg(2))
}

// evalNullCoalesce evaluates `a ?? b`, evaluating b only when a is empty.
func (ec *EvalContext) evalNullCoalesce(x lowered) (Value, error) {
	expr := x.expr()
	if len(expr.Args) != 2 {
		return Value{}, fmt.Errorf("'??' requires 2 operands, got %d", len(expr.Args))
	}
	left, err := ec.evalHeldExpr(x.arg(0))
	if err != nil {
		return Value{}, err
	}
	second := func() (Value, error) { return ec.evalHeldExpr(x.arg(1)) }
	return coalesceNull(left, second, ec.declaredCount(ec.scope, x.arg(1)))
}

// coalesceNull is `??` over an evaluated first operand: the operand unless it
// is empty, else the second operand, evaluated only then. fallback is the count
// the second would yield, as far as the declarations fix it.
func coalesceNull(first Value, second func() (Value, error), fallback semantics.Range) (Value, error) {
	// An open operand that may be empty leaves which operand `??` yields open:
	// the first, holding at least one value, or the second.
	if first.Kind == ValUndetermined && !certainlyNonEmpty(first) {
		if certainlyEmpty(first) {
			return second()
		}
		return undeterminedOf(nonEmptyCount(countOf(first)).Covering(fallback), first), nil
	}
	if !isEmptyValue(first) {
		return first, nil
	}
	return second()
}

// isEmptyValue reports whether a value is the empty sequence, which `null`,
// `()` and an empty set all denote.
func isEmptyValue(val Value) bool {
	switch val.Kind {
	case ValNull:
		return true
	case ValSequence, ValSet:
		return elementCount(&val) == 0
	}
	return false
}

// evalIdentity evaluates the identity operators (===, !==). Two values are the
// same one when they have the same kind and the same content, so an Integer is
// never identical to a Real of equal magnitude.
func (ec *EvalContext) evalIdentity(x lowered) (Value, error) {
	expr := x.expr()
	op := x.op()
	if len(expr.Args) != 2 {
		return Value{}, fmt.Errorf("identity requires 2 operands, got %d", len(expr.Args))
	}
	left, err := ec.evalExpr(x.arg(0))
	if err != nil {
		return Value{}, err
	}
	right, err := ec.evalExpr(x.arg(1))
	if err != nil {
		return Value{}, err
	}
	if _, open := undeterminedIn(left, right); open {
		return undeterminedResult(left, right), nil
	}

	same := valueIdentical(left, right)
	if op == program.OpNeqEqEq {
		same = !same
	}
	return boolValue(same), nil
}

// valueIdentical reports whether two values are the same value, which is what
// the identity operator `===` and SequenceFunctions::same ask. Identity is
// stricter than equality: a value of another kind, or a constant of another
// kind, is never the same value, so an Integer is not identical to a Real of
// equal magnitude, nor an enumeration's literal to the bare scalar it equals or
// to another enumeration's literal of that value. Two sequences are identical
// element by element, and a value is the one-element sequence holding it.
func valueIdentical(left, right Value) bool {
	if isEmptyValue(left) || isEmptyValue(right) {
		return isEmptyValue(left) && isEmptyValue(right)
	}
	if left.Kind != right.Kind {
		left, right = soleElement(left), soleElement(right)
	}
	if left.Kind != right.Kind || left.EnumerationLiteral() != right.EnumerationLiteral() {
		return false
	}
	if left.Kind == ValConst && left.Const.Kind != right.Const.Kind {
		return false
	}
	if left.Kind == ValSequence {
		return sequenceIdentical(left.Sequence(), right.Sequence())
	}
	return valueEqual(left, right)
}

// sequenceIdentical is `===` extended to sequences as SequenceFunctions::same
// is: the same size and each element identical to its counterpart.
func sequenceIdentical(a, b *Sequence) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Size() != b.Size() {
		return false
	}
	for i := 0; i < a.Size(); i++ {
		x, _ := a.At(i)
		y, _ := b.At(i)
		if !valueIdentical(x, y) {
			return false
		}
	}
	return true
}

// evalArithmetic evaluates arithmetic operators (+, -, *, /, %, **).
func (ec *EvalContext) evalArithmetic(x lowered) (Value, error) {
	expr := x.expr()
	op := x.op()
	if len(expr.Args) < 2 {
		return Value{}, fmt.Errorf("arithmetic operator requires 2 operands")
	}
	left, err := ec.valueOperandExpr(x.arg(0))
	if err != nil {
		return Value{}, err
	}
	right, err := ec.valueOperandExpr(x.arg(1))
	if err != nil {
		return Value{}, err
	}
	// Operator notation over a vector is the VectorFunctions operator of the same
	// symbol, which specializes DataFunctions'; over a tensor, TensorCalculations'.
	if val, ok, err := ec.ctx.vectorArithmetic(lower.OperatorKindOf(op), left, right); ok {
		return val, err
	}
	if val, ok, err := ec.ctx.tensorArithmetic(lower.OperatorKindOf(op), left, right); ok {
		return val, err
	}
	return ec.ctx.arithmeticValues(op, left, right, expr.Origin.Span)
}

// arithmeticValues applies a binary arithmetic operator to two evaluated operands, for
// the operator notation and the library's forms alike; an empty `y` of `+`/`-` is the sign.
func (ctx *Context) arithmeticValues(op program.Operator, left, right Value, span source.Span) (Value, error) {
	if (op == program.OpAdd || op == program.OpSub) && isEmptyValue(right) && left.Kind != ValString {
		return ctx.unaryValue(signOperator(op), left)
	}
	// An operand the model leaves open leaves the result open, unless the
	// determined operand or the open one's declared type alone makes the operation fail.
	if _, open := undeterminedIn(left, right); open {
		if err := definiteArithmeticError(op, left, right); err != nil {
			return Value{}, err
		}
		if err := ctx.openBinaryOperands(lower.OperatorKindOf(op), left, right, span, arithmeticDomain(lower.OperatorKindOf(op))); err != nil {
			return Value{}, err
		}
		return undeterminedResult(left, right), nil
	}
	// '+' over two strings concatenates, the one arithmetic operator
	// StringFunctions declares; a non-string operand is not coerced.
	if op == program.OpAdd && left.Kind == ValString && right.Kind == ValString {
		return concatStrings(left.Str(), right.Str()), nil
	}

	// A product, quotient or power of measurement references is the unit it composes.
	if ref, ok, err := ctx.composeMeasurementRefs(lower.OperatorKindOf(op), left, right); ok {
		return ref, err
	}
	// A coordinate frame times or over a unit is the frame of composed axes.
	if frame, ok, err := ctx.composeFrame(lower.OperatorKindOf(op), left, right); ok {
		return frame, err
	}

	// A quantity carries its unit through arithmetic: a sum converts, a product
	// composes units.
	if lq, rq, ok := quantityOperands(left, right); ok {
		switch op {
		case program.OpAdd, program.OpSub:
			return ctx.addQuantities(lower.OperatorKindOf(op), lq, rq)
		case program.OpMul, program.OpDiv:
			return ctx.scaleQuantities(lower.OperatorKindOf(op), lq, rq)
		case program.OpPow:
			if right.Kind != ValConst {
				return Value{}, fmt.Errorf("%w: exponent of a quantity is a quantity", ErrTypeMismatch)
			}
			return ctx.powQuantity(lq, right.Const)
		case program.OpMod:
			return Value{}, fmt.Errorf("%w: '%%' is not defined for a quantity", ErrTypeMismatch)
		}
	}

	// A complex operand makes the operation ComplexFunctions', the numeric
	// operand beside it being a Complex too.
	if lz, rz, ok := complexOperands(left, right); ok {
		return complexArithmetic(lower.OperatorKindOf(op), lz, rz, left, right, span)
	}

	// Arithmetic is defined on constants; anything else names the operator and
	// both operand types rather than reporting a bare mismatch.
	if left.Kind != ValConst || right.Kind != ValConst {
		return Value{}, &OperandTypeError{
			Op:    op.String(),
			Left:  describeOperand(left),
			Right: describeOperand(right),
			Span:  span,
		}
	}

	res, err := constArithmetic(op, left.Const, right.Const, ctx.maxIntegerBits, span)
	if err != nil {
		return Value{}, err
	}
	return Value{Kind: ValConst, Const: res}, nil
}

// definiteArithmeticError is why op over an open operand fails whatever that
// operand holds: the other is a zero divisor, or an infinity under `%`.
func definiteArithmeticError(op program.Operator, left, right Value) error {
	if op != program.OpDiv && op != program.OpMod {
		return nil
	}
	for _, operand := range []Value{left, right} {
		if op == program.OpMod && operand.Kind == ValConst && operand.Const.IsInfinite() {
			return fmt.Errorf("%w: operator '%s' is undefined over the infinity '%s'",
				semantics.ErrArithmeticDomain, op, semantics.FormatConst(operand.Const))
		}
	}
	if q, ok := asQuantity(right); ok && q.Num.IsNumeric() && q.Num.AsReal() == 0 {
		return ErrDivisionByZero
	}
	return nil
}

// constArithmetic is arithmetic over two scalar constants, the core the
// evaluator and the compiled calc tier share so both report the same results
// and the same errors. An Integer result is exact, refused only when it would
// need more than maxBits.
func constArithmetic(op program.Operator, left, right semantics.Value, maxBits int64, span source.Span) (semantics.Value, error) {
	// A Boolean is no number: the mismatch the type check reports in a model.
	if !left.IsExtendedNumeric() || !right.IsExtendedNumeric() {
		return semantics.Value{}, &OperandTypeError{
			Op:    op.String(),
			Left:  DescribeValue(Value{Kind: ValConst, Const: left}),
			Right: DescribeValue(Value{Kind: ValConst, Const: right}),
			Span:  span,
		}
	}
	// An infinity is a Real (KerML 9.3.2.2.9): the extended reals answer what
	// the limit determines and report an indeterminate form.
	if left.IsInfinite() || right.IsInfinite() {
		return semantics.InfinityArith(lower.OperatorKindOf(op), left, right)
	}

	// Exponentiation shares the folder's implementation, so a folded and an
	// evaluated `**` agree; the folder declines where this reports the error.
	if op == program.OpPow {
		res, err := semantics.Pow(left, right, maxBits)
		return res, integerSizeHint(err)
	}

	// Integer arithmetic is exact, in int64 while the result fits it; an
	// Integer quotient is the exact Rational IntegerFunctions::'/' declares.
	if left.Kind == semantics.ValInt && right.Kind == semantics.ValInt && op != program.OpDiv {
		switch op {
		case program.OpMod:
			r, ok := semantics.IntRem(left, right)
			if !ok {
				return semantics.Value{}, ErrDivisionByZero
			}
			return r, nil
		}
		res, err := semantics.IntArith(lower.OperatorKindOf(op), left, right, maxBits)
		return res, integerSizeHint(err)
	}
	if left.IsExact() && right.IsExact() {
		res, err := semantics.RatArith(lower.OperatorKindOf(op), left, right, maxBits)
		return res, integerSizeHint(err)
	}

	// Real arithmetic, an exact operand rounded once to the nearest binary64
	leftReal := toReal(left)
	rightReal := toReal(right)
	var result float64
	switch op {
	case program.OpAdd:
		result = leftReal + rightReal
	case program.OpSub:
		result = leftReal - rightReal
	case program.OpMul:
		result = leftReal * rightReal
	case program.OpDiv:
		// A real quotient by zero is reported, as an integer one, a quantity one
		// and the constant folder all report it, rather than carried as an infinity.
		if rightReal == 0 {
			return semantics.Value{}, ErrDivisionByZero
		}
		result = leftReal / rightReal
	case program.OpMod:
		if rightReal == 0 {
			return semantics.Value{}, ErrDivisionByZero
		}
		result = math.Mod(leftReal, rightReal)
	}
	// A result that is not a finite Real is reported, not carried as an infinity.
	return semantics.RealResult(result)
}

// toReal converts a semantics.Value to float64, an Integer rounding to the
// nearest.
func toReal(v semantics.Value) float64 {
	return v.AsReal()
}

// evalEquality evaluates equality operators (==, !=).
func (ec *EvalContext) evalEquality(x lowered) (Value, error) {
	expr := x.expr()
	op := x.op()
	if len(expr.Args) != 2 {
		return Value{}, fmt.Errorf("equality requires 2 operands, got %d", len(expr.Args))
	}

	left, err := ec.evalExpr(x.arg(0))
	if err != nil {
		return Value{}, err
	}
	right, err := ec.evalExpr(x.arg(1))
	if err != nil {
		return Value{}, err
	}
	return ec.ctx.equalityValues(op, soleElement(left), soleElement(right))
}

// equalityValues applies `==` or `!=` to two evaluated operands; the operator
// notation and the library's `'=='` forms both use it.
func (ctx *Context) equalityValues(op program.Operator, left, right Value) (Value, error) {
	if _, open := undeterminedIn(left, right); open {
		return undeterminedResult(left, right), nil
	}
	// Comparing a value with a variant compares it with the value that variant
	// declares; comparing two variants compares the choice itself.
	if (left.Kind == ValVariant) != (right.Kind == ValVariant) {
		var err error
		if left, err = ctx.variantAsValue(left); err != nil {
			return Value{}, err
		}
		if right, err = ctx.variantAsValue(right); err != nil {
			return Value{}, err
		}
	}

	// Quantities compare in a common unit; incommensurable ones are an error,
	// not an inequality.
	if lq, rq, ok := quantityOperands(left, right); ok {
		return ctx.equalQuantities(lower.OperatorKindOf(op), lq, rq)
	}

	// Two Collection objects compare by their elements (CollectionFunctions::'==').
	if lc, ok, err := ctx.collectionObjectElements(left); err != nil {
		return Value{}, err
	} else if ok {
		if rc, ok, err := ctx.collectionObjectElements(right); err != nil {
			return Value{}, err
		} else if ok {
			left, right = lc, rc
		}
	}

	equal := ctx.equalValues(left, right)
	if op == program.OpNeq {
		equal = !equal
	}
	return boolValue(equal), nil
}

// evalComparison evaluates comparison operators (<, <=, >, >=).
func (ec *EvalContext) evalComparison(x lowered) (Value, error) {
	expr := x.expr()
	op := x.op()
	if len(expr.Args) != 2 {
		return Value{}, fmt.Errorf("comparison requires 2 operands, got %d", len(expr.Args))
	}

	left, err := ec.valueOperandExpr(x.arg(0))
	if err != nil {
		return Value{}, err
	}

	right, err := ec.valueOperandExpr(x.arg(1))
	if err != nil {
		return Value{}, err
	}
	return ec.ctx.comparisonValues(op, left, right, expr.Origin.Span)
}

// comparisonValues applies an ordering operator to two evaluated operands; the
// operator notation and the library's `'<'` forms both use it.
func (ctx *Context) comparisonValues(op program.Operator, left, right Value, span source.Span) (Value, error) {
	if _, open := undeterminedIn(left, right); open {
		if err := ctx.openBinaryOperands(lower.OperatorKindOf(op), left, right, span, comparisonDomain); err != nil {
			return Value{}, err
		}
		return undeterminedResult(left, right), nil
	}
	// Quantities are ordered on a common reference, so a magnitude is never
	// compared across units or scales without conversion.
	if lq, rq, ok := quantityOperands(left, right); ok {
		return ctx.compareQuantities(lower.OperatorKindOf(op), lq, rq)
	}

	// StringFunctions declares the comparisons over two String operands, so a
	// string orders against a string and against nothing else.
	if left.Kind == ValString || right.Kind == ValString {
		if left.Kind != ValString || right.Kind != ValString {
			return Value{}, &OperandTypeError{
				Op:    op.String(),
				Left:  describeOperand(left),
				Right: describeOperand(right),
				Span:  span,
			}
		}
		ordered, err := compareStrings(lower.OperatorKindOf(op), left.Str(), right.Str())
		if err != nil {
			return Value{}, err
		}
		return boolValue(ordered), nil
	}

	// Numbers, Strings and quantities are ordered, so the operand blamed is the
	// other one, or the pairing when a quantity meets the unbounded value.
	refuse := func(library string) (Value, error) {
		return Value{}, &OperandTypeError{
			Op:      op.String(),
			Left:    describeOperand(left),
			Right:   describeOperand(right),
			Library: library,
			Span:    span,
		}
	}
	for _, val := range []Value{left, right} {
		if val.Kind != ValConst && val.Kind != ValQuantity {
			return refuse(ctx.orderingGap(op, val))
		}
	}
	if left.Kind == ValQuantity || right.Kind == ValQuantity {
		for _, val := range []Value{left, right} {
			if val.Kind == ValConst && val.Const.Kind == semantics.ValBool {
				return refuse(booleanOrderingGap(op))
			}
			if val.Kind == ValConst {
				return refuse(fmt.Sprintf("QuantityCalculations::'%s' takes ScalarQuantityValue operands and %s is none", op, describeOperand(val)))
			}
		}
	}

	result, err := constComparison(op, left.Const, right.Const)
	if err != nil {
		var mismatch *OperandTypeError
		if errors.As(err, &mismatch) {
			mismatch.Span = span
		}
		return Value{}, err
	}
	return boolValue(result), nil
}

// booleanOrderingGap is orderingGap for a Boolean, which the compiled tier
// reports without a Context.
func booleanOrderingGap(op program.Operator) string {
	return fmt.Sprintf("ScalarFunctions::'%s' is abstract and BooleanFunctions declares no '%s' for Boolean", op, op)
}

// constComparison orders two scalar constants, the core the evaluator and the
// compiled calc tier share.
func constComparison(op program.Operator, left, right semantics.Value) (bool, error) {
	left, right = left.ComparisonValue(), right.ComparisonValue()
	// A Boolean is a ScalarValue no library orders, so it is refused rather
	// than read as a number.
	if left.Kind == semantics.ValBool || right.Kind == semantics.ValBool {
		return false, &OperandTypeError{
			Op:      op.String(),
			Left:    DescribeValue(Value{Kind: ValConst, Const: left}),
			Right:   DescribeValue(Value{Kind: ValConst, Const: right}),
			Library: booleanOrderingGap(op),
		}
	}
	// `*` orders above every finite number, `-*` below, and each equals itself.
	if left.IsInfinite() || right.IsInfinite() {
		order, ok := semantics.InfinityOrder(left, right)
		if !ok {
			return false, fmt.Errorf("%w: '%s' is not defined between %s and %s",
				ErrTypeMismatch, op, semantics.FormatConst(left), semantics.FormatConst(right))
		}
		res, ok := semantics.OrderSatisfies(lower.OperatorKindOf(op), order)
		if !ok {
			return false, fmt.Errorf("unknown comparison operator: %v", op)
		}
		return res, nil
	}

	// Compare integers
	if left.Kind == semantics.ValInt && right.Kind == semantics.ValInt {
		res, ok := semantics.OrderSatisfies(lower.OperatorKindOf(op), semantics.CompareInt(left, right))
		if !ok {
			return false, fmt.Errorf("unknown comparison operator: %v", op)
		}
		return res, nil
	}

	if left.IsExact() && right.IsExact() {
		res, _ := semantics.OrderSatisfies(lower.OperatorKindOf(op), semantics.CompareRat(left, right))
		return res, nil
	}
	if left.IsExact() && right.Kind == semantics.ValReal && !math.IsNaN(right.Real) {
		res, _ := semantics.OrderSatisfies(lower.OperatorKindOf(op), semantics.CompareReal(left, right.Real))
		return res, nil
	}
	if left.Kind == semantics.ValReal && right.IsExact() && !math.IsNaN(left.Real) {
		res, _ := semantics.OrderSatisfies(lower.OperatorKindOf(op), -semantics.CompareReal(right, left.Real))
		return res, nil
	}

	// Compare reals (coerce int to real)
	leftReal := toReal(left)
	rightReal := toReal(right)
	switch op {
	case program.OpLt:
		return leftReal < rightReal, nil
	case program.OpLe:
		return leftReal <= rightReal, nil
	case program.OpGt:
		return leftReal > rightReal, nil
	case program.OpGe:
		return leftReal >= rightReal, nil
	default:
		return false, fmt.Errorf("unknown comparison operator: %v", op)
	}
}

// evalLogical evaluates the Boolean binary operators. `and`, `or` and `implies`
// decide on their left operand alone where they can, so the operand a guard
// rules out is never evaluated.
func (ec *EvalContext) evalLogical(x lowered) (Value, error) {
	expr := x.expr()
	op := x.op()
	if len(expr.Args) != 2 {
		return Value{}, fmt.Errorf("logical operator requires 2 operands, got %d", len(expr.Args))
	}

	left, err := ec.valueOperandExpr(x.arg(0))
	if err != nil {
		return Value{}, err
	}
	// An open left operand decides nothing, so the right one is read: where it
	// fixes the result on its own, the result is known.
	if left.Kind == ValUndetermined {
		if err := ec.ctx.openBoolOperand(fmt.Sprintf("left operand of '%s'", op), left); err != nil {
			return Value{}, err
		}
		right, err := ec.valueOperandExpr(x.arg(1))
		if err != nil {
			return Value{}, err
		}
		return ec.ctx.logicalWithOpenLeft(op, left, right)
	}
	l, err := boolOperand(fmt.Sprintf("left operand of '%s'", op), left)
	if err != nil {
		return Value{}, err
	}

	if decided, result := shortCircuit(op, l); decided {
		return boolValue(result), nil
	}

	right, err := ec.evalExpr(x.arg(1))
	if err != nil {
		return Value{}, err
	}
	return ec.ctx.logicalWithRight(op, l, right)
}

// logicalWithRight is a Boolean operator its left operand l did not decide, over
// the right one; an open right leaves it open once its declared type admits a Boolean.
func (ctx *Context) logicalWithRight(op program.Operator, l bool, right Value) (Value, error) {
	what := fmt.Sprintf("right operand of '%s'", op)
	if right.Kind == ValUndetermined {
		if err := ctx.openBoolOperand(what, right); err != nil {
			return Value{}, err
		}
		return undeterminedResult(right), nil
	}
	r, err := boolOperand(what, right)
	if err != nil {
		return Value{}, err
	}
	return combineBooleans(op, l, r)
}

// logicalWithOpenLeft is a Boolean operator over an open left operand: a right one
// fixing the result alone (`and false`, `or true`, `implies true`) fixes it here too.
func (ctx *Context) logicalWithOpenLeft(op program.Operator, left, right Value) (Value, error) {
	what := fmt.Sprintf("right operand of '%s'", op)
	if right.Kind == ValUndetermined {
		if err := ctx.openBoolOperand(what, right); err != nil {
			return Value{}, err
		}
		return undeterminedResult(left, right), nil
	}
	r, err := boolOperand(what, right)
	if err != nil {
		return Value{}, err
	}
	switch op {
	case program.OpAnd, program.OpConditionalAnd:
		if !r {
			return boolValue(false), nil
		}
	case program.OpOr, program.OpConditionalOr, program.OpImplies:
		if r {
			return boolValue(true), nil
		}
	}
	return undeterminedResult(left), nil
}

// combineBooleanValues applies a binary Boolean operator to two evaluated
// operands, either of which the model may leave open.
func (ctx *Context) combineBooleanValues(op program.Operator, left, right Value) (Value, error) {
	what := fmt.Sprintf("left operand of '%s'", op)
	if left.Kind == ValUndetermined {
		if err := ctx.openBoolOperand(what, left); err != nil {
			return Value{}, err
		}
		return ctx.logicalWithOpenLeft(op, left, right)
	}
	l, err := boolOperand(what, left)
	if err != nil {
		return Value{}, err
	}
	if decided, result := shortCircuit(op, l); decided {
		return boolValue(result), nil
	}
	return ctx.logicalWithRight(op, l, right)
}

// shortCircuit reports whether a Boolean operator is decided by its left
// operand alone, and the result when it is: `and` and `&` by false, `or` and
// `|` by true and `implies` by false. `xor` always reads both operands.
func shortCircuit(op program.Operator, l bool) (decided, result bool) {
	switch op {
	case program.OpAnd, program.OpConditionalAnd:
		return !l, false
	case program.OpOr, program.OpConditionalOr:
		return l, true
	case program.OpImplies:
		return !l, true
	}
	return false, false
}

// combineBooleans applies a binary Boolean operator to two Booleans; the
// operator notation and the library's `'xor'` forms both use it.
func combineBooleans(op program.Operator, l, r bool) (Value, error) {
	switch op {
	case program.OpAnd, program.OpConditionalAnd:
		return boolValue(l && r), nil
	case program.OpOr, program.OpConditionalOr:
		return boolValue(l || r), nil
	case program.OpXor:
		return boolValue(l != r), nil
	case program.OpImplies:
		return boolValue(!l || r), nil
	}
	return Value{}, fmt.Errorf("%w: '%s' is not a Boolean operator", errUnsupportedOperator, op)
}

// valueOperandExpr is valueOperand of an expression already lowered for this context's scope.
func (ec *EvalContext) valueOperandExpr(x lowered) (Value, error) {
	val, err := ec.evalExpr(x)
	if err != nil {
		return Value{}, err
	}
	if ec.ctx.HoldsNoValue(val) {
		return Value{}, ec.ctx.noValueError(val, x.tree())
	}
	return soleElement(val), nil
}

// boolOperand reads a Boolean out of a value, naming what was expected when the
// value is not one.
func boolOperand(what string, v Value) (bool, error) {
	v = soleElement(v)
	if v.Kind != ValConst || v.Const.Kind != semantics.ValBool {
		return false, fmt.Errorf("%w: %s must be Boolean, got %s", ErrTypeMismatch, what, describeOperand(v))
	}
	return v.Const.Bool, nil
}

// evalUnary evaluates the unary operators (-, +, not).
func (ec *EvalContext) evalUnary(x lowered) (Value, error) {
	expr := x.expr()
	op := x.op()
	if len(expr.Args) != 1 {
		return Value{}, fmt.Errorf("unary operator requires 1 operand, got %d", len(expr.Args))
	}

	operand, err := ec.valueOperandExpr(x.arg(0))
	if err != nil {
		return Value{}, err
	}
	return ec.ctx.unaryValue(op, operand)
}

// signOperator is the unary sign a binary `+` or `-` becomes with its second
// operand omitted.
func signOperator(op program.Operator) program.Operator {
	if op == program.OpSub {
		return program.OpNeg
	}
	return program.OpPos
}

// unaryValue applies `not`, `-` or `+` to an evaluated operand; the operator
// notation and the library's `'not'`, `'+'` and `'-'` forms all use it.
func (ctx *Context) unaryValue(op program.Operator, operand Value) (Value, error) {
	if operand.Kind == ValUndetermined {
		if err := ctx.openUnaryOperand(lower.OperatorKindOf(op), operand); err != nil {
			return Value{}, err
		}
		return undeterminedResult(operand), nil
	}
	// The sign of a vector is VectorFunctions' `'+'`/`'-'` with `w` omitted.
	if isVectorKind(operand) {
		switch op {
		case program.OpPos:
			return operand, nil
		case program.OpNeg:
			return vectorSubtract("VectorFunctions::'-'", ctx, []Value{operand, nullValue()})
		}
	}
	switch op {
	case program.OpNot:
		if operand.Kind != ValConst {
			return Value{}, fmt.Errorf("%w: logical not requires bool operand, got %s", ErrTypeMismatch, describeOperand(operand))
		}
	case program.OpNeg, program.OpPos:
		if operand.Kind == ValQuantity {
			if op == program.OpPos {
				return operand, nil
			}
			return ctx.negateQuantity(operand.Quantity())
		}
		if operand.Kind == ValComplex {
			if op == program.OpPos {
				return operand, nil
			}
			return NewComplex(-operand.Complex()), nil
		}
		// Arithmetic sign: -number, +number
		if operand.Kind != ValConst {
			return Value{}, fmt.Errorf("%w: unary '%s' requires numeric operand, got %v", ErrTypeMismatch, op, operand.Kind)
		}
	default:
		return Value{}, fmt.Errorf("%w: '%s' is not a unary operator", errUnsupportedOperator, op)
	}
	result, err := constUnary(op, operand.Const)
	if err != nil {
		return Value{}, err
	}
	return Value{Kind: ValConst, Const: result}, nil
}

// constUnary applies `not`, `-` or `+` to a scalar constant, the core the
// evaluator and the compiled calc tier share.
func constUnary(op program.Operator, operand semantics.Value) (semantics.Value, error) {
	if op == program.OpNot {
		// Logical not: not bool
		if operand.Kind != semantics.ValBool {
			return semantics.Value{}, fmt.Errorf("%w: logical not requires bool operand, got %s", ErrTypeMismatch, DescribeValue(Value{Kind: ValConst, Const: operand}))
		}
		return semantics.Value{Kind: semantics.ValBool, Bool: !operand.Bool}, nil
	}
	result, ok := semantics.EvalUnary(lower.OperatorKindOf(op), operand)
	if !ok {
		return semantics.Value{}, fmt.Errorf("%w: unary '%s' is not defined for %s", ErrTypeMismatch, op, semantics.FormatConst(operand))
	}
	return result, nil
}

// evalSequenceExpr evaluates a sequence expression, `(1, 2, 3)`. A KerML
// sequence is flat: an element that is itself a collection contributes its
// elements, which is what makes SequenceFunctions::union the sequence
// expression `(seq1, seq2)` rather than a two-element sequence of sequences.
func (ec *EvalContext) evalSequenceExpr(x lowered) (Value, error) {
	args := x.expr().Args
	elements := make([]Value, 0, len(args))
	var open bool
	for i := range args {
		val, err := ec.evalExpr(x.arg(i))
		if err != nil {
			return Value{}, err
		}
		if val.Kind == ValUndetermined {
			open = true
			elements = append(elements, val)
			continue
		}
		elements = append(elements, elementsOf(val)...)
	}
	if open {
		return undeterminedElements(elements), nil
	}
	return ec.newSequence(elements)
}

// evalCollectExpr evaluates `operand.{in x; ...}`, the collect notation, which
// KerML defines as ControlFunctions::collect of the operand and the body. It
// evaluates through that one implementation, so the notation and the call
// `collect(seq, {in x; ...})` compute the same result.
func (ec *EvalContext) evalCollectExpr(x lowered) (Value, error) {
	return ec.evalCollectionNotation("collect", x, builtinControlCollect)
}

// evalSelectExpr evaluates `operand.?{in x; ...}`, the select notation, which
// KerML defines as ControlFunctions::select of the operand and the body.
func (ec *EvalContext) evalSelectExpr(x lowered) (Value, error) {
	return ec.evalCollectionNotation("select", x, builtinControlSelect)
}

// evalCollectionNotation evaluates a notation whose meaning is a library
// function of an operand and a body: the body is evaluated to the function it
// denotes rather than to a value, and the operation decides what to call it
// with.
func (ec *EvalContext) evalCollectionNotation(notation string, x lowered, fn builtinFunc) (Value, error) {
	operand, err := ec.evalExpr(x.arg(0))
	if err != nil {
		return Value{}, err
	}
	if x.arg(1).tree() == nil {
		return Value{}, fmt.Errorf("%w: %s states no body", ErrNoValue, notation)
	}
	body, err := ec.evalExpr(x.arg(1))
	if err != nil {
		return Value{}, err
	}
	if x.arg(1).expr().Kind == program.ExprBody {
		body = ec.calledHere(body)
	}
	return fn(ec, []Value{operand, body})
}

// invocationKey identifies where one lowered invocation is evaluated: the scope
// its written name resolves against.
type invocationKey struct {
	scope *symbols.Scope
	// redefining is the type whose redefinitions the callee answers to: the behavior
	// whose run evaluates the expression, else the type of the object it is bound to.
	redefining *symbols.Symbol
}

// invocationTarget is what an invocation expression denotes, resolved once per
// context; at most one implementation is set, in the order they are tried.
type invocationTarget struct {
	qualName     string
	ambiguous    []*symbols.Symbol // the equally specific declarations the written name denotes
	undetermined []*symbols.Symbol // the declarations the static argument types leave open, settled by the values
	calc         *symbols.Symbol   // the declaration the written name resolves to, nil for none
	builtin      builtinFunc       // the built-in the name denotes: the library declaration calc is
	builtinName  string            // the built-in's registered name, keying its declared signature
	library      *libraryFunction  // the library function the name denotes: the library declaration calc is
	shape        *loadedCalc       // calc's invocation interface, nil when it has none
	predicate    bool              // calc is a constraint or requirement, applied as a predicate
	names        []string          // the parameter each named argument binds, as calc's signature spells it
	unbound      []error           // per named argument, why calc has no parameter for it; nil when it binds
	candidates   []*symbols.Symbol // the declarations the written name may denote, which the selection chose among
	err          error             // why no declaration was selected, when selection itself failed
}

// invocationTarget is what x denotes in this context's scope, memoized: the declaration the checker
// selects for the call, the model's own before a built-in of its name. Each use records what it read.
func (ec *EvalContext) invocationTarget(x lowered) *invocationTarget {
	key := invocationKey{scope: ec.scope, redefining: ec.redefiningType()}
	targets := ec.ctx.model.invocationTargets[x.entry]
	target, ok := targets[key]
	if !ok {
		target = ec.selectInvocationTarget(key, x)
		if targets == nil {
			targets = make(map[invocationKey]*invocationTarget, 1)
			ec.ctx.model.invocationTargets[x.entry] = targets
		}
		targets[key] = target
	}
	ec.ctx.noteInvocationRead(ec.scope, x.invocation().Type, target.candidates)
	for b := key.redefining; b != nil; b = enclosingBehavior(b) {
		ec.ctx.noteTypeRead(b)
	}
	ec.ctx.noteDeclarationRead(target.calc)
	return target
}

// selectInvocationTarget resolves x as the checker selects it, from the candidates its name denotes.
func (ec *EvalContext) selectInvocationTarget(key invocationKey, x lowered) *invocationTarget {
	model := ec.ctx.model
	n := x.invocation()
	target := &invocationTarget{
		qualName:   lower.NameText(n.Type),
		candidates: model.resolver.InvocationCandidates(ec.scope, n.Type),
	}
	sel, err := model.selectCall(ec.scope, n, semantics.PerformsBehavior)
	if err != nil {
		target.err = err
		return target
	}
	switch {
	case sel.Ambiguous && sel.Undetermined:
		target.undetermined = sel.Tied
	case sel.Ambiguous:
		target.ambiguous = sel.Tied
	case sel.Called() != nil:
		sym := sel.Called()
		ec.ctx.implementInvocation(target, ec.ctx.inheritedFeature(key.redefining, sym))
	}
	if args := x.operands(); len(args.named) > 0 {
		target.names, target.unbound = ec.ctx.boundParameterNames(ec.scope, target.calc, args.labels)
	}
	return target
}

// redefiningType is the type whose redefinitions a callee here answers to: the
// running behavior, else the type of the object the expression is bound to.
func (ec *EvalContext) redefiningType() *symbols.Symbol {
	if running := ec.runningBehavior(); running != nil {
		return running
	}
	if ec.self != nil {
		return ec.self.Type
	}
	return nil
}

// runningBehavior is the behavior whose run the expression is evaluated in: the
// owner of the innermost frame a run pushed, nil outside any run.
func (ec *EvalContext) runningBehavior() *symbols.Symbol {
	for i := len(ec.frames) - 1; i >= 0; i-- {
		if owner := ec.frames[i].owner; owner != nil {
			return owner.Sym
		}
	}
	return nil
}

// inheritedFeature is sym as the running behavior, or one enclosing it, inherits
// it: a feature redefined there answers to the redefinition (KerML §7.3.4.5).
func (ctx *Context) inheritedFeature(running, sym *symbols.Symbol) *symbols.Symbol {
	for b := running; b != nil && sym != nil; b = enclosingBehavior(b) {
		if !ctx.model.semantics.InheritanceMasked(b, sym) {
			continue
		}
		if redefiner := ctx.model.semantics.NamingRedefiner(b, sym); redefiner != nil {
			return redefiner
		}
	}
	return sym
}

// implementInvocation records how a call of the selected sym is applied: by a
// library implementation, by its calc shape, or — when a model calc binds the
// arguments through parameters of its own — by invokeCalcWithSelf.
func (ctx *Context) implementInvocation(target *invocationTarget, sym *symbols.Symbol) {
	target.calc = sym
	if perf := ctx.libraryCalcPerformed(sym); perf != nil {
		if perf.signature != nil {
			return
		}
		sym = perf.lib
	}
	if fn, ok := ctx.builtinFor(sym); ok {
		target.builtin, target.builtinName = fn, ctx.QualifiedName(sym)
	} else if fn, ok := ctx.libraryFunctionFor(sym); ok {
		target.library = fn
	} else if shape, err := ctx.calcShapeOf(sym); err == nil {
		target.shape = shape
	} else if lower.IsPredicateDecl(sym.Decl) {
		target.predicate = true
	}
}

// ambiguousInvocationError names the equally specific declarations a call of
// qualName denotes.
func ambiguousInvocationError(qualName string, candidates []*symbols.Symbol) error {
	names := make([]string, len(candidates))
	for i, sym := range candidates {
		names[i] = symbols.FQNOf(sym)
	}
	return fmt.Errorf("%w: %s denotes %s", errAmbiguousInvocation, qualName, strings.Join(names, ", "))
}

// evalInvocation evaluates a function/calc invocation.
func (ec *EvalContext) evalInvocation(x lowered) (Value, error) {
	// `holder.f(a)`: the chain names the function applied, not the callee's type.
	if x.expr().Applied {
		return ec.evalChainInvocation(x)
	}
	target := ec.invocationTarget(x)
	qualName := target.qualName
	if target.err != nil {
		return Value{}, fmt.Errorf("%s: %w", qualName, target.err)
	}
	if len(target.ambiguous) > 0 {
		return Value{}, ambiguousInvocationError(qualName, target.ambiguous)
	}
	if len(target.undetermined) > 0 {
		return ec.evalUndeterminedInvocation(x, target)
	}
	args, callee := x.operands(), x.invocation().Type

	// A receiver binds by position, so it has no meaning beside arguments that
	// bind by name: reported rather than evaluated and dropped.
	if x.expr().Receiver && len(args.named) > 0 {
		return Value{}, fmt.Errorf(
			"%w: %s is called with a receiver and named arguments",
			errReceiverWithNamedArgs, qualName,
		)
	}

	// Eval args in source order. An operand is the first argument of the
	// invocation it is written before: `seq->size()` invokes size with seq, which
	// is how the semantics layer reads the same expression, so the two agree on
	// which parameter an argument binds.
	// A calc-typed feature bound to a function value here — a parameter given a
	// calc as its argument — applies that value, not the feature's own declaration.
	if fn, ok, err := ec.boundFunction(target.calc, callee); ok {
		if err != nil {
			return Value{}, err
		}
		// Named arguments bind parameters of the calc applied, not of the feature named.
		applied := *target
		if len(args.named) > 0 {
			applied.names, applied.unbound = ec.ctx.boundParameterNames(ec.scope, fn.Function(), args.labels)
		}
		callArgs, err := ec.evalInvocationArgs(qualName, args, &applied)
		if err != nil {
			return Value{}, err
		}
		return ec.invokeFunction(qualName, fn, callArgs)
	}
	// A calc bound by position alone consumes its arguments within the call, so
	// they live on the context's argument stack rather than in a slice of their own.
	if target.shape != nil && len(args.named) == 0 {
		return ec.invokeCalcShapeStacked(target.shape, args, ec.enclosingRun(target.shape))
	}
	// A built-in binds its arguments by its declared signature.
	if target.builtin != nil {
		return ec.invokeBuiltin(target.builtinName, target.builtin, args, target.names, target.unbound)
	}

	// A declaration the runtime cannot evaluate is reported with its reason
	// before its arguments are read: a type named as a value is not the fault.
	if target.library != nil && target.library.unevaluable {
		return target.library.apply(target.library.written(), ec.ctx, nil)
	}
	callArgs, err := ec.evalInvocationArgs(qualName, args, target)
	if err != nil {
		return Value{}, err
	}

	// An argument that fails is reported before the target is judged. A name
	// that resolves to nothing denotes nothing, not the library function of
	// that name: the validator reports the same expression unresolved.
	if target.calc == nil && target.library == nil {
		return Value{}, ec.unresolvedInvocation(callee, qualName)
	}
	return ec.applyInvocation(target, callArgs)
}

// applyInvocation applies target to arguments already evaluated, through the one calc
// path, so an expression and a direct InvokeCalc bind parameters and trace identically.
func (ec *EvalContext) applyInvocation(target *invocationTarget, callArgs calcArgs) (Value, error) {
	if target.library != nil {
		return target.library.invoke(ec.ctx, callArgs)
	}
	if target.predicate {
		return ec.invokePredicate(target.calc, callArgs)
	}
	if target.shape == nil {
		return ec.ctx.invokeCalcWithSelf(target.calc, callArgs, ec.scope, ec.self)
	}
	return ec.ctx.invokeCalcShapeIn(target.shape, ec.atSite(target.shape, callArgs), ec.scope, ec.self, ec.enclosingRun(target.shape))
}

// atSite is args with the site of the invocation, for a calc whose body holds a
// restated declaration, whose value reads what is held where the calc is invoked,
// and for a usage declared in a constraint's body, whose own bindings do.
func (ec *EvalContext) atSite(shape *loadedCalc, args calcArgs) calcArgs {
	if shape.restated {
		args.site = ec.statingSite()
	}
	args.modelRead = ec.readsModel()
	if shape.hosted {
		args.written = ec.writtenEnv(ec.ctx.calcScope(shape.Sym, shape.Sym, ec.scope), shape.Sym)
		args.hosting = ec.hostFeatures(enclosingBehavior(shape.Sym))
	}
	return args
}

// enclosingRun is the environment a nested calc closes over here: the frames through
// the innermost run of the behavior it is declared in, none when no such run is active.
func (ec *EvalContext) enclosingRun(shape *loadedCalc) []frame {
	if shape.hosted {
		// A constraint's check is no run, but a usage declared in its body is evaluated
		// within that check, whose bindings an expression written there reads.
		return checkOf(ec.ctx, wholeFrames(ec.frames), enclosingBehavior(shape.Sym))
	}
	return runOf(ec.ctx, wholeFrames(ec.frames), enclosingBehavior(shape.Sym))
}

// evalChainInvocation applies the function value a feature chain denotes to the
// arguments written after it (KerMLExpressions InstantiatedTypeMember → OwnedFeatureChain).
func (ec *EvalContext) evalChainInvocation(x lowered) (Value, error) {
	chain := x.appliedChain()
	callee := lower.ChainText(chain)
	if chain.Member == nil || len(chain.Member.Parts) != 1 {
		fn, err := ec.evalExpr(x.arg(0))
		if err != nil {
			return Value{}, err
		}
		return ec.invokeChainCallee(x, callee, fn)
	}
	name := chain.Member.Parts[0].Text
	receiver, err := ec.evalExpr(x.arg(1))
	// A usage no object stands for is called through the object it would materialize,
	// under the probe a chain read makes: the receiver is reached and called within it.
	if err != nil || receiver.Kind == ValUndetermined {
		base, parts := x.arg(0).chain()
		val, ok, derr := ec.underDeclaredObject(base, parts, func(obj Value, owner *symbols.Symbol) (Value, error) {
			if len(parts) > 1 {
				if obj, err = ec.chainMemberValue(obj, parts[:len(parts)-1], owner.Name); err != nil {
					return Value{}, err
				}
			}
			return ec.invokeChainOn(x, name, callee, obj)
		})
		if ok {
			return val, derr
		}
		if derr != nil {
			return Value{}, derr
		}
	}
	if err != nil {
		return Value{}, err
	}
	return ec.invokeChainOn(x, name, callee, receiver)
}

// invokeChainOn calls the member name of the receiver's value: a calc of the receiver's
// object is the function applied over it even where a bare read would compute its result.
func (ec *EvalContext) invokeChainOn(x lowered, name, callee string, receiver Value) (Value, error) {
	if id, isObject := receiver.Object(); isObject {
		if inst, ok := ec.ctx.instances[id]; ok {
			sym, found := ec.ctx.model.semantics.LookupMember(inst.Type, name)
			if _, held := inst.FeatureValues[name]; !held && found && lower.IsCalcUsageSymbol(sym) {
				fn, err := NewEvalContextIn(ec.ctx, sym.OwnerScope, inst).functionValueOf(sym)
				if err != nil {
					return Value{}, err
				}
				return ec.invokeChainCallee(x, callee, fn)
			}
			// A constraint or requirement member is a predicate about the object, invoked on it
			// (`req.assumptions()`, `sys.req()`), as its own evaluation invokes the bare name.
			if found && lower.IsPredicateDecl(sym.Decl) {
				return ec.invokeChainPredicate(x, callee, &chainPredicate{self: inst, sym: sym})
			}
		}
	}
	fn, err := ec.chainMemberValue(receiver, chainOfMember(name), "")
	if err != nil {
		return Value{}, err
	}
	return ec.invokeChainCallee(x, callee, fn)
}

// invokeChainCallee applies the function value a feature chain denotes to the call's arguments.
func (ec *EvalContext) invokeChainCallee(x lowered, callee string, fn Value) (Value, error) {
	fn = soleElement(fn)
	if fn.Kind != ValFunction {
		return Value{}, fmt.Errorf("%w: %s is %s, not a function", errNotAFunction, callee, DescribeValue(fn))
	}
	target := &invocationTarget{qualName: callee, calc: fn.Function()}
	args := x.operands()
	if len(args.named) > 0 {
		target.names, target.unbound = ec.ctx.boundParameterNames(ec.scope, fn.Function(), args.labels)
	}
	callArgs, err := ec.evalInvocationArgs(callee, args, target)
	if err != nil {
		return Value{}, err
	}
	return ec.invokeFunction(callee, fn, callArgs)
}

// chainPredicate is the callee of a chain invocation naming a constraint or requirement
// member of an object: the predicate sym, applied on self.
type chainPredicate struct {
	self *Instance
	sym  *symbols.Symbol
}

// invokeChainPredicate applies a chain's predicate callee to the arguments, evaluated
// here, on the object the chain reached, as that object's own evaluation would.
func (ec *EvalContext) invokeChainPredicate(x lowered, callee string, predicate *chainPredicate) (Value, error) {
	target := &invocationTarget{qualName: callee, calc: predicate.sym, predicate: true}
	args := x.operands()
	if len(args.named) > 0 {
		target.names, target.unbound = ec.ctx.boundParameterNames(ec.scope, predicate.sym, args.labels)
	}
	callArgs, err := ec.evalInvocationArgs(callee, args, target)
	if err != nil {
		return Value{}, err
	}
	on := NewEvalContextIn(ec.ctx, predicate.sym.OwnerScope, predicate.self)
	on.trace, on.activation = ec.trace, ec.activation
	return on.invokePredicate(predicate.sym, callArgs)
}

// evalUndeterminedInvocation evaluates a call left open among target.undetermined: the
// values' types select; a tie they leave is reported, values fitting none run the first.
func (ec *EvalContext) evalUndeterminedInvocation(x lowered, target *invocationTarget) (Value, error) {
	qualName := target.qualName
	exprs, typeName := x.operands(), x.invocation().Type
	if x.expr().Receiver && len(exprs.named) > 0 {
		return Value{}, fmt.Errorf("%w: %s is called with a receiver and named arguments", errReceiverWithNamedArgs, qualName)
	}
	// An argument some candidate takes as an `expr` stays unevaluated, unknown to the
	// selection, so a short-circuiting built-in never sees a branch it would not have run.
	written := writtenArguments(exprs)
	deferred := ec.deferredArguments(target.undetermined, exprs)
	positional := len(exprs.positional)
	args := make([]semantics.Argument, 0, len(written))
	for k, w := range written {
		name, labeled := exprs.name(k)
		if !labeled {
			continue
		}
		if deferred[k] {
			args = append(args, semantics.Argument{Name: name})
			continue
		}
		val, err := w.eval(ec)
		if err != nil {
			return Value{}, err
		}
		args = append(args, ec.valueArgument(val, name))
	}
	sel := ec.ctx.model.semantics.SelectAmongArguments(ec.scope, target.undetermined, args, semantics.PerformsBehavior)
	if sel.Ambiguous {
		return Value{}, ambiguousInvocationError(qualName, sel.Tied)
	}
	settled := &invocationTarget{qualName: qualName}
	ec.ctx.implementInvocation(settled, ec.ctx.inheritedFeature(ec.runningBehavior(), sel.Called()))
	callee := settled.calc
	fn, applied, err := ec.boundFunction(settled.calc, typeName)
	if err != nil {
		return Value{}, err
	}
	if applied {
		callee = fn.Function()
	}
	if len(exprs.named) > 0 {
		settled.names, settled.unbound = ec.ctx.boundParameterNames(ec.scope, callee, exprs.labels)
	}
	if settled.builtin != nil && !applied {
		return ec.invokeBuiltinWith(settled.builtinName, settled.builtin, exprs, settled.names, settled.unbound,
			func(params []declaredParam, param, at int) (Value, error) {
				w := written[at]
				deferred := param < len(params) && params[param].deferred
				if deferred && w.expr.expr().Kind != program.ExprBody {
					return ec.calledHere(newExprValue(w.expr.tree(), ec.closure())), nil
				}
				val, err := w.eval(ec)
				if deferred && err == nil {
					val = ec.calledHere(val)
				}
				return val, err
			})
	}
	values := make([]Value, len(written))
	for k, w := range written {
		val, err := w.eval(ec)
		if err != nil {
			return Value{}, err
		}
		values[k] = val
	}
	callArgs, err := bindEvaluatedArgs(qualName, values[:positional], values[positional:], settled)
	if err != nil {
		return Value{}, err
	}
	if applied {
		return ec.invokeFunction(qualName, fn, callArgs)
	}
	return ec.applyInvocation(settled, callArgs)
}

// writtenArgument is one argument of a call as written, and its value once evaluated.
type writtenArgument struct {
	expr      lowered
	value     Value
	evaluated bool
}

// writtenArguments lists a call's arguments in source order, the positional ones first.
func writtenArguments(args operands) []*writtenArgument {
	written := make([]*writtenArgument, args.count())
	for i := range written {
		written[i] = &writtenArgument{expr: args.at(i)}
	}
	return written
}

// eval evaluates the argument once in ec; a later ask reads the value.
func (w *writtenArgument) eval(ec *EvalContext) (Value, error) {
	if w.evaluated {
		return w.value, nil
	}
	val, err := ec.evalExpr(w.expr)
	if err != nil {
		return Value{}, err
	}
	w.value, w.evaluated = val, true
	return val, nil
}

// deferredArguments marks, per argument written, whether any of the candidates binds it to
// an `expr` parameter of a built-in, which takes the expression rather than its value.
func (ec *EvalContext) deferredArguments(candidates []*symbols.Symbol, args operands) []bool {
	exprs, named := args.positional, args.named
	deferred := make([]bool, args.count())
	for _, c := range candidates {
		var candidate invocationTarget
		ec.ctx.implementInvocation(&candidate, ec.ctx.inheritedFeature(ec.runningBehavior(), c))
		if candidate.builtin == nil {
			continue
		}
		params := builtinSignatures[candidate.builtinName]
		for i := range exprs {
			if i < len(params) && params[i].deferred {
				deferred[i] = true
			}
		}
		if len(named) == 0 {
			continue
		}
		names, _ := ec.ctx.boundParameterNames(ec.scope, candidate.calc, args.labels)
		for j, name := range names {
			for _, p := range params {
				if p.name == name && p.deferred {
					deferred[len(exprs)+j] = true
				}
			}
		}
	}
	return deferred
}

// spelledPrim is the type the checker gives a literal spelling each element (a nonnegative
// integer a Natural), widened over them; PrimUnknown for a non-scalar element.
func spelledPrim(elements []Value) semantics.PrimType {
	common := semantics.PrimUnknown
	for i, el := range elements {
		prim := representationPrim(el)
		if prim == semantics.PrimInteger && el.Const.IntSign() >= 0 {
			prim = semantics.PrimNatural
		}
		switch {
		case prim == semantics.PrimUnknown:
			return semantics.PrimUnknown
		case i == 0, semantics.PrimConforms(common, prim):
			common = prim
		case !semantics.PrimConforms(prim, common):
			return semantics.PrimUnknown
		}
	}
	return common
}

// sharedTypes narrows the types the elements so far share to those an element of types
// also is: a type it conforms to stays, one it generalizes widens to the element's, else drops.
func (ec *EvalContext) sharedTypes(common, types []*symbols.Symbol) []*symbols.Symbol {
	var shared []*symbols.Symbol
	for _, c := range common {
		kept := c
		found := false
		for _, t := range types {
			switch {
			case ec.ctx.modelConforms(t, c):
				kept, found = c, true
			case ec.ctx.modelConforms(c, t):
				kept, found = t, true
			}
			if found {
				break
			}
		}
		if found && !slices.Contains(shared, kept) {
			shared = append(shared, kept)
		}
	}
	return shared
}

// evalInvocationArgs evaluates an invocation's arguments in source order into the
// calc arguments they bind: positional, or named against target's parameter names.
// The notation keeps the two forms mutually exclusive.
func (ec *EvalContext) evalInvocationArgs(qualName string, written operands, target *invocationTarget) (calcArgs, error) {
	exprs, namedArgs := written.positional, written.named
	args := make([]Value, len(exprs))
	for i, arg := range exprs {
		val, err := ec.evalExpr(lowered{entry: arg})
		if err != nil {
			return calcArgs{}, err
		}
		args[i] = val
	}
	if len(namedArgs) == 0 {
		return calcArgs{positional: args}, nil
	}
	named := make(map[string]Value, len(namedArgs))
	for i, arg := range namedArgs {
		name, err := target.namedBinding(qualName, i, named)
		if err != nil {
			return calcArgs{}, err
		}
		val, err := ec.evalExpr(lowered{entry: arg})
		if err != nil {
			return calcArgs{}, err
		}
		named[name] = val
	}
	return calcArgs{named: named}, nil
}

// bindEvaluatedArgs binds arguments already evaluated in source order, as
// evalInvocationArgs binds the ones it evaluates.
func bindEvaluatedArgs(qualName string, positional, namedValues []Value, target *invocationTarget) (calcArgs, error) {
	if len(namedValues) == 0 {
		return calcArgs{positional: positional}, nil
	}
	named := make(map[string]Value, len(namedValues))
	for i, val := range namedValues {
		name, err := target.namedBinding(qualName, i, named)
		if err != nil {
			return calcArgs{}, err
		}
		named[name] = val
	}
	return calcArgs{named: named}, nil
}

// namedBinding is the parameter the i-th named argument binds, or why it binds none:
// unnamed, no such parameter of the target, or a parameter already bound in named.
func (target *invocationTarget) namedBinding(qualName string, i int, named map[string]Value) (string, error) {
	name := target.names[i]
	if name == "" {
		return "", fmt.Errorf("unnamed argument in invocation of %s", qualName)
	}
	if err := target.unbound[i]; err != nil {
		return "", err
	}
	if _, dup := named[name]; dup {
		return "", fmt.Errorf("%w: %s binds parameter %q twice", errCalcArity, qualName, name)
	}
	return name, nil
}

// invokeCalcShapeStacked evaluates exprs onto the context's argument stack and
// invokes shape with them, popping them however the invocation ends.
func (ec *EvalContext) invokeCalcShapeStacked(shape *loadedCalc, exprs operands, enclosing []frame) (Value, error) {
	ctx := ec.ctx
	base := len(ctx.argStack)
	for _, arg := range exprs.positional {
		val, err := ec.evalExpr(lowered{entry: arg})
		if err != nil {
			ctx.popArgs(base)
			return Value{}, err
		}
		ctx.argStack = append(ctx.argStack, val)
	}
	top := len(ctx.argStack)
	args := ctx.argStack[base:top:top]
	result, err := ctx.invokeCalcShapeIn(shape, ec.atSite(shape, calcArgs{positional: args}), ec.scope, ec.self, enclosing)
	ctx.popArgs(base)
	return result, err
}

// popArgs releases the arguments pushed since the stack was base deep.
func (ctx *Context) popArgs(base int) {
	clear(ctx.argStack[base:])
	ctx.argStack = ctx.argStack[:base]
}

// equalValues is `==` over two operands: a one-element collection is its element
// (KerML 1.0 §7.4.8), a set meeting a sequence flows into the ordered context and
// is compared as its canonical sequence; otherwise valueEqual.
func (ctx *Context) equalValues(a, b Value) bool {
	a, b = soleElement(a), soleElement(b)
	if a.Kind == ValSet && b.Kind == ValSequence || a.Kind == ValSequence && b.Kind == ValSet {
		return ctx.sequenceEqual(sequenceOf(elementsOf(a)).Sequence(), sequenceOf(elementsOf(b)).Sequence())
	}
	return ctx.valueEqual(a, b)
}

// equalValues is `==` with no context, for values that carry no scale point.
func equalValues(a, b Value) bool {
	return (*Context)(nil).equalValues(a, b)
}

// valueEqual is deep equality with no context: a point on a scale is one value
// with a magnitude on that scale only.
func valueEqual(a, b Value) bool {
	return (*Context)(nil).valueEqual(a, b)
}

// valueEqual checks deep equality of two runtime values: whether they are one
// value, as a set's membership judges. A set is never the sequence of its members.
// With a context a point on a scale equals the magnitude it is on its reference.
func (ctx *Context) valueEqual(a, b Value) bool {
	if isEmptyValue(a) || isEmptyValue(b) {
		return isEmptyValue(a) && isEmptyValue(b)
	}
	// A complex number equals the number it is, whichever kind carries it.
	if a.Kind == ValComplex || b.Kind == ValComplex {
		return complexEqual(a, b)
	}
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case ValConst:
		// Delegate to semantics layer for const equality
		result, ok := semantics.EvalBinary(lower.OperatorKindOf(program.OpEq), a.Const, b.Const)
		return ok && result.Kind == semantics.ValBool && result.Bool
	case ValString:
		return a.Str() == b.Str()
	case ValNull:
		return true
	case ValInstance:
		return a.Instance == b.Instance
	case ValSequence:
		return ctx.sequenceEqual(a.Sequence(), b.Sequence())
	case ValSet:
		return ctx.setsEqual(a.Set(), b.Set())
	case ValVariant:
		// A variation compares equal to the variant it selected.
		return a.Variant() == b.Variant()
	case ValEnumLiteral:
		// A literal is its own identity: two literals are equal exactly when they
		// are the same declaration, across enumerations included.
		return a.Literal() == b.Literal()
	case ValQuantity:
		// Incommensurable units are not equal here: an equality that has to hold
		// or fail (a set member, a sequence element) has no error to report.
		return ctx.sameMember(a.Quantity(), b.Quantity())
	case ValArray:
		return ctx.arrayEqual(a.Array(), b.Array())
	case ValVector:
		return ctx.vectorEqual(a.Vector(), b.Vector())
	case ValVectorQuantity:
		return ctx.vectorQuantityEqual(a.VectorQuantity(), b.VectorQuantity())
	case ValTensorQuantity:
		return ctx.tensorQuantityEqual(a.TensorQuantity(), b.TensorQuantity())
	case ValMeasurementRef:
		return a.MeasurementRef().equal(b.MeasurementRef())
	case ValCoordinateFrame:
		return a.CoordinateFrame().equal(b.CoordinateFrame())
	case ValCoordinateTransformation:
		return a.CoordinateTransformation().equal(b.CoordinateTransformation())
	case ValFunction:
		// A function is the calc it is a value of, read against the same object and, for
		// one closing over a body's bindings, within the same run of that body.
		return a.Function() == b.Function() && a.FunctionSelf() == b.FunctionSelf() &&
			a.functionRun() == b.functionRun()
	case ValMetaobject:
		// A metaobject is the element it denotes, whichever metaclass it was cast to.
		return symbols.SameElement(a.MetaobjectElement(), b.MetaobjectElement())
	case ValUndetermined:
		return a.ref == b.ref
	default:
		return false
	}
}

// arrayEqual holds for arrays of the same dimensions with equal elements.
func (ctx *Context) arrayEqual(a, b *Array) bool {
	if a == nil || b == nil {
		return a == b
	}
	if len(a.Dimensions) != len(b.Dimensions) || len(a.Elements) != len(b.Elements) {
		return false
	}
	for i := range a.Dimensions {
		if a.Dimensions[i] != b.Dimensions[i] {
			return false
		}
	}
	for i := range a.Elements {
		if !ctx.valueEqual(a.Elements[i], b.Elements[i]) {
			return false
		}
	}
	return true
}

// vectorEqual holds for vectors of one dimension whose numbers are equal.
func (ctx *Context) vectorEqual(a, b *Vector) bool {
	if a == nil || b == nil {
		return a == b
	}
	if len(a.Elements) != len(b.Elements) {
		return false
	}
	for i := range a.Elements {
		if !ctx.valueEqual(ConstValue(a.Elements[i]), ConstValue(b.Elements[i])) {
			return false
		}
	}
	return true
}

// vectorQuantityEqual holds for vector quantities whose axes are equal quantities.
func (ctx *Context) vectorQuantityEqual(a, b *VectorQuantity) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.dimension() != b.dimension() {
		return false
	}
	// Vectors are equal over one mRef only: the same frame, or none for both.
	if !sameVectorFrame(a, b) {
		return false
	}
	for i := 0; i < a.dimension(); i++ {
		if !ctx.valueEqual(NewQuantityValue(a.component(i)), NewQuantityValue(b.component(i))) {
			return false
		}
	}
	return true
}

// sameVectorFrame holds when both vectors are over one frame or neither is over any.
func sameVectorFrame(a, b *VectorQuantity) bool {
	if (a.Frame == nil) != (b.Frame == nil) {
		return false
	}
	return a.Frame == nil || a.Frame.equal(b.Frame)
}

// sequenceEqual checks structural equality of sequences (element-wise).
func (ctx *Context) sequenceEqual(a, b *Sequence) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Size() != b.Size() {
		return false
	}
	for i := 0; i < a.Size(); i++ {
		aElem, _ := a.At(i)
		bElem, _ := b.At(i)
		if !ctx.valueEqual(aElem, bElem) {
			return false
		}
	}
	return true
}

// kernelMemberValue reads the Kernel member name of inst through the model where the
// read is model-level, so an open shape subsetter leaves the collection open rather
// than counted at its lower bound; not answered for a member the rule does not cover.
func (ec *EvalContext) kernelMemberValue(inst *Instance, name, from string) (Value, bool, error) {
	var open *openPopulation
	if ec.modelReads(inst) {
		open = &openPopulation{}
	}
	fv, answered, err := ec.ctx.kernelMemberRead(inst, name, open)
	if !answered || err != nil {
		return Value{}, answered, err
	}
	if open != nil && open.Stopped {
		spelled := name
		if from != "" {
			spelled = from + "." + name
		}
		return openCollectionValue(spelled, fv.Feature, open), true, nil
	}
	return fv.HeldValue(), true, nil
}
