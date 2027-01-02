package runtime

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// A constraint or requirement is a predicate (KerML §7.4.9; SysML v2 §7.19, §7.21):
// invoked as an expression, it answers whether its conditions hold for the
// arguments bound to its subject and input parameters. A parameter left unbound
// takes its default, evaluated where the predicate is declared.

// InvokePredicate applies a constraint or requirement to positional arguments
// and reports whether its conditions hold.
func (ctx *Context) InvokePredicate(sym *symbols.Symbol, args []Value, scope *symbols.Scope) (bool, error) {
	defer ctx.beginRun()()
	if sym == nil || !lower.IsPredicateDecl(sym.Decl) {
		name := "<nil>"
		if sym != nil {
			name = ctx.QualifiedName(sym)
		}
		return false, fmt.Errorf("%s is not a predicate", name)
	}
	result, err := newEvalContext(ctx, scope).invokePredicate(sym, calcArgs{positional: args})
	if err != nil {
		return false, err
	}
	if !result.isBool() {
		return false, fmt.Errorf("%w: predicate %s returned %s, want Boolean",
			ErrTypeMismatch, ctx.QualifiedName(sym), DescribeValue(result))
	}
	return result.Const.Bool, nil
}

// predicateShapeOf is the memoized invocation interface of the predicate sym:
// its parameters, the subject first; its conditions stand for a body.
func (ctx *Context) predicateShapeOf(sym *symbols.Symbol) *loadedCalc {
	if cached, ok := ctx.model.predicateShapes[sym]; ok {
		return cached
	}
	calc, trees := lower.ToPredicate(sym, ctx.calcEnv())
	shape := ctx.loadCalc(calc, trees)
	ctx.model.predicateShapes[sym] = shape
	return shape
}

// invokePredicate applies the predicate sym to args and answers whether its
// conditions hold, reading an enclosing run's bindings as a nested calc does.
func (ec *EvalContext) invokePredicate(sym *symbols.Symbol, args calcArgs) (Value, error) {
	ctx := ec.ctx
	if val, ok, err := ec.invokeConstraintCollection(sym, args); ok {
		return val, err
	}
	shape := ctx.predicateShapeOf(sym)
	if predicateOrderAware(ctx, sym) {
		return ctx.invokeOrderedPredicate(shape, args, ec.self, func() (Value, error) {
			return ec.invokePredicateDirect(sym, args)
		})
	}
	return ec.invokePredicateDirect(sym, args)
}

func (ec *EvalContext) invokePredicateDirect(sym *symbols.Symbol, args calcArgs) (Value, error) {
	ctx := ec.ctx
	shape := ctx.predicateShapeOf(sym)
	if err := shape.checkArgs(args); err != nil {
		return Value{}, err
	}
	if err := ctx.enterCalc(shape.Name); err != nil {
		return Value{}, err
	}
	defer ctx.leaveCalc()

	activation := ctx.newActivation()
	defer ctx.endActivation(activation)

	// The conditions are evaluated over one frame, so the enclosing run's bindings
	// and the parameters share it, an inner binding shadowing an outer one.
	enclosing := ec.enclosingRun(shape)
	env := flattenFrames(enclosing)
	// A feature the predicate declares itself hides an outer value of its name.
	for name := range ctx.conditionFeatures(sym) {
		delete(env.stale, name)
		delete(env.vars, name)
	}
	env.aliases = mergeAliases(env.aliases, shape.Aliases)
	env.owner, env.run = shape, ctx.newRun()
	binder := &EvalContext{
		ctx:        ctx,
		scope:      ec.scope,
		self:       ec.self,
		frames:     []frame{env},
		trace:      ctx.trace,
		activation: activation,
	}
	if binder.trace != nil {
		binder.trace.recordCalculationEnter(shape.Kind, shape.Name)
	}
	var site calcBindingSite
	if len(enclosing) > 0 {
		// A default reads the parameters bound so far and, unless inherited from a constraint
		// declared elsewhere, what it names of the enclosing bindings where it is written.
		site.bound = make(map[string]bool, len(shape.Params))
		site.reads = func(owner *symbols.Symbol, scope *symbols.Scope) *EvalContext {
			around := ctx.writtenAround(shape, owner)
			if owner == sym && sym.OwnerScope != nil {
				// What the usage itself binds names what is around it: `in v = v` the outer v.
				scope = sym.OwnerScope
			}
			if around && (scope == nil || lexicalRuns(binder.frames, scope)) {
				return binder
			}
			visible := maps.Clone(site.bound)
			if around {
				visible = ctx.namedWhereWritten(env, scope, sym, site.bound)
			}
			own := *binder
			own.frames = []frame{viewOf(env, visible)}
			return &own
		}
	}
	if shape.hosted {
		// No run of the constraint the usage is declared in encloses it: its own bindings read the
		// evaluation invoking it and the inputs bound so far, within the invocation's own activation.
		site.nested = ec.writtenEnv(ctx.calcScope(sym, sym, ec.scope), sym)
		site.nested.activation = activation
		bound := env
		if site.bound != nil {
			// Of that frame, which holds the enclosing bindings too, the inputs alone.
			bound = viewOf(env, site.bound)
		}
		site.nested.pushFrame(bound)
	}
	if err := ctx.bindCalcParameters(shape, binder, args, ec.scope, env, site); err != nil {
		if binder.trace != nil {
			binder.trace.recordCalculationExitError(shape.Kind, shape.Name, err)
		}
		return Value{}, err
	}

	check := conditionCheck{
		sym:      sym,
		kind:     shape.Kind,
		what:     "require condition",
		element:  ctx.model.semantics.EffectiveNameOf(sym),
		self:     ec.self,
		bindings: env,
		negated:  NegatedDecl(sym),
	}
	var hosting map[string]scopedExpr
	if shape.hosted {
		hosting = ec.hostFeatures(enclosingBehavior(sym))
	}
	if len(enclosing) > 0 || len(hosting) > 0 {
		check.around = &predicateRun{host: enclosingBehavior(sym), frames: enclosing, shape: shape, features: hosting}
	}
	holds, err := ctx.evaluateConditions(check, ctx.conditionsOf(sym, ctx.chainMembers(sym, sym.OwnerScope)))
	if errors.Is(err, ErrViolated) {
		holds, err = false, nil
	}
	if binder.trace != nil {
		if err != nil {
			binder.trace.recordCalculationExitError(shape.Kind, shape.Name, err)
		} else {
			binder.trace.recordCalculationExit(shape.Kind, shape.Name, boolValue(holds))
		}
	}
	if err != nil {
		return Value{}, calcFrame(shape.Kind, shape.Name, err)
	}
	return boolValue(holds), nil
}

// invokeConstraintCollection invokes a constraint feature of the object being
// evaluated that holds many objects — a requirement's `assumptions()`, each member the
// object of a constraint usage subsetting it — as the sequence of the members' results
// (Requirements.sysml `allTrue(assumptions()) implies allTrue(constraints())`): a member
// whose evaluation fails is the error whatever the others read, else one member's
// undetermined result leaves the whole undetermined, as a chain over the members reads
// them. Not ok for a scalar constraint, one taking arguments, or one that is no feature
// of the object.
func (ec *EvalContext) invokeConstraintCollection(sym *symbols.Symbol, args calcArgs) (Value, bool, error) {
	self := ec.self
	if self == nil || sym == nil || sym.Kind != symbols.SymbolConstraintUsage || len(args.positional) > 0 || len(args.named) > 0 {
		return Value{}, false, nil
	}
	name, ok := ec.ctx.featureNamed(self, sym)
	if !ok || self.FeatureValues[name].Feature.Scalar() {
		return Value{}, false, nil
	}
	fv, err := self.GetFeatureValue(ec.ctx, name)
	if err != nil {
		return Value{}, true, err
	}
	held := fv.HeldValue()
	if held.Kind == ValUndetermined {
		return held, true, nil
	}
	members, err := ec.ctx.HeldElements(held)
	if err != nil {
		return Value{}, true, err
	}
	results := make([]Value, 0, len(members))
	var undetermined *Value
	for _, member := range members {
		obj, ok := ec.ctx.Instance(member.Instance)
		if member.Kind != ValInstance || !ok {
			return Value{}, true, fmt.Errorf("invoke %s: member %s is no object", name, FormatValue(member))
		}
		result, err := ec.ctx.objectResult(obj)
		if err != nil {
			return Value{}, true, fmt.Errorf("invoke %s: %w", name, err)
		}
		if result.Kind == ValUndetermined && undetermined == nil {
			undetermined = &result
		}
		results = append(results, result)
	}
	if undetermined != nil {
		return *undetermined, true, nil
	}
	return sequenceOf(results), true, nil
}

// featureNamed is the name under which inst holds the feature sym: the one of its
// shape whose symbol is sym, else sym's own name where a redefinition restates it.
func (ctx *Context) featureNamed(inst *Instance, sym *symbols.Symbol) (string, bool) {
	for name, fv := range inst.FeatureValues {
		if fv.Feature != nil && fv.Feature.Symbol == sym {
			return name, true
		}
	}
	if fv, ok := inst.FeatureValues[sym.Name]; ok && fv.Feature != nil && slices.Contains(ctx.redefinedFeatures(fv.Feature.Symbol, inst.Type), sym) {
		return sym.Name, true
	}
	return "", false
}

// objectResult is the value of the result parameter the object's type declares or
// inherits (KerML 8.4.4.6), read as a member of the object.
func (ctx *Context) objectResult(inst *Instance) (Value, error) {
	for _, m := range ctx.model.semantics.MembersOf(inst.Type) {
		if !resultParameter(m) {
			continue
		}
		fv, err := inst.MemberValue(ctx, ctx.model.semantics.EffectiveNameOf(m))
		if err != nil {
			return Value{}, err
		}
		return fv.HeldValue(), nil
	}
	return Value{}, fmt.Errorf("%w: %s declares no result", ErrNoSuchFeature, SymbolText(inst.Type))
}

// hostFeatures is the features of host the element being evaluated holds, as a predicate
// declared in host's body reads them: each in the evaluation's own environment. Another
// element's features, read where the predicate is invoked by qualified name, are none of them.
func (ec *EvalContext) hostFeatures(host *symbols.Symbol) map[string]scopedExpr {
	var out map[string]scopedExpr
	env := &conditionEnv{features: ec.features, enclosing: true}
	if n := len(ec.frames); n > 0 {
		env.frames, env.bindings = ec.frames[:n-1], ec.frames[n-1]
	}
	for name, feat := range ec.features {
		if feat.held == nil || !ec.ctx.isOrSpecializes(enclosingBehavior(feat.held), host) {
			continue
		}
		if feat.env == nil {
			feat.env = env
		}
		if feat.around == nil {
			feat.around = env
		}
		if out == nil {
			out = make(map[string]scopedExpr, len(ec.features))
		}
		out[name] = feat
	}
	return out
}

// checkOf is the frames of the innermost check of constraint in frames: its bindings and
// what its body's steps assigned so far, apart from those of a usage it invoked. None
// when no check of it is being evaluated.
func checkOf(ctx *Context, frames []frame, constraint *symbols.Symbol) []frame {
	for i := len(frames) - 1; i >= 0; i-- {
		f := frames[i]
		if run := f.running(); run != nil && ctx.isOrSpecializes(run, constraint) {
			end := i + 1
			for end < len(frames) && frames[end].running() == nil {
				end++
			}
			return frames[:end]
		}
		if check := checkOf(ctx, f.flattened, constraint); check != nil {
			return check
		}
	}
	return nil
}

// flattenFrames is frames as one frame of its own storage, an inner binding shadowing an outer
// one of its name; an out-of-date bound value keeps its store, so a read derives it where written.
func flattenFrames(frames []frame) frame {
	out := frame{vars: make(map[string]Value), flattened: frames}
	for _, f := range frames {
		f.each(func(name string, value Value) {
			out.vars[name] = value
			delete(out.stale, name)
		})
		for name, cells := range f.staleBindings() {
			if f.visible != nil && !f.visible[name] {
				continue
			}
			if out.stale == nil {
				out.stale = make(map[string]*bodyCells)
			}
			out.stale[name] = cells
			delete(out.vars, name)
		}
		out.aliases = mergeAliases(out.aliases, f.aliases)
		if f.perf != nil {
			out.perf, out.step = f.perf, f.step
		}
		if f.firing != nil {
			out.firing = f.firing
		}
		if f.machine != nil {
			out.machine = f.machine
		}
		if run := f.running(); run != nil {
			out.merged = append(out.merged, run)
		}
		out.merged = append(out.merged, f.merged...)
	}
	return out
}

// mergeAliases is into with each alias of from added, from's winning on a name.
func mergeAliases(into, from map[string]string) map[string]string {
	if len(from) == 0 {
		return into
	}
	if into == nil {
		into = make(map[string]string, len(from))
	}
	for name, alias := range from {
		into[name] = alias
	}
	return into
}
