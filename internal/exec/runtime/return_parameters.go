package runtime

import (
	"errors"
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// verdictLiteralName is the qualified name of the library's VerdictKind enumeration
// literal a verification case's verdict is read as.
const verdictLiteralName = verdictKindName + "::"

// resultParameter reports whether sym is a result parameter (`return …`) of the
// behavior declaring it, such as Cases::Case::result or RequirementCheck::result.
func resultParameter(sym *symbols.Symbol) bool {
	if sym == nil || !semantics.IsParameter(sym) {
		return false
	}
	if sym.Recorded() {
		return sym.Facts.Modifiers.Has(symbols.ModResult)
	}
	usage, ok := sym.Decl.(*ast.Usage)
	return ok && usage.IsResult
}

// returnParameterRead answers a read of a result parameter the object's type
// inherits from the behavior it enacts: the object's own evaluation, as the library
// declares it (Requirements.sysml `RequirementCheck::result`, Cases.sysml
// `Case::result`, VerificationCases.sysml `VerificationCase::verdict`), and
// undetermined where the inputs of that evaluation are unbound.
func (ctx *Context) returnParameterRead(inst *Instance, sym *symbols.Symbol, feat *EffectiveFeature) (*FeatureValue, error) {
	val, err := ctx.returnParameterValue(inst, sym, feat)
	if err != nil {
		return nil, err
	}
	fv := &FeatureValue{Feature: feat, Materialized: true}
	if feat.Scalar() || val.Kind == ValUndetermined {
		fv.Value = val
	} else {
		fv.Values = val
	}
	return fv, nil
}

// returnParameterValue is the value of the inherited result parameter sym on inst,
// in the order the rule tries: a result parameter the object's type declares
// redefines the inherited one (KerML 8.4.4.6, implied parameter redefinition) and
// so answers for it; else the evaluation the type states — a verification case's
// verdict, a requirement's conditions; else the parameter is unbound.
func (ctx *Context) returnParameterValue(inst *Instance, sym *symbols.Symbol, feat *EffectiveFeature) (Value, error) {
	typ := inst.Type
	if own := ctx.ownResultParameter(typ, sym); own != "" {
		fv, err := inst.MemberValue(ctx, own)
		if err != nil {
			return Value{}, err
		}
		return fv.HeldValue(), nil
	}
	if val, ok, err := ctx.constraintObjectResult(inst, sym, feat); ok {
		return val, err
	}
	switch {
	case IsVerificationCaseSymbol(typ):
		return ctx.verificationVerdictValue(typ, inst, sym, feat)
	case statesConditions(typ):
		return ctx.conditionResultValue(typ, inst, sym, feat)
	}
	return unsetFeatureValue(sym.Name, feat.Multiplicity, sym), nil
}

// constraintObjectResult is the result parameter sym of the object a model constraint
// usage holds (`assume constraint fullTank { … }`), a member of every collection the
// usage subsets (Requirements.sysml `assumptions`): the usage checked on the object
// declaring it, three-valued. Not ok for an object no constraint usage holds.
func (ctx *Context) constraintObjectResult(inst *Instance, sym *symbols.Symbol, feat *EffectiveFeature) (Value, bool, error) {
	owner, name := inst.Owner()
	if owner == nil {
		return Value{}, false, nil
	}
	fv, ok := owner.FeatureValues[name]
	if !ok || fv.Feature == nil || fv.Feature.Symbol == nil || fv.Feature.Symbol.Kind != symbols.SymbolConstraintUsage ||
		ctx.libraryDeclared(fv.Feature.Symbol) {
		return Value{}, false, nil
	}
	usage := fv.Feature.Symbol
	// `assume r;` naming a requirement is that requirement's own check, implication included.
	if target := ctx.referencedRequirementOf(usage); target != nil && RequireRequirement(target) == nil {
		result, err := ctx.CheckRequirementOn(target, target.OwnerScope, owner)
		val, err := ctx.checkResultValue(result, err, sym, feat.Multiplicity)
		return val, true, err
	}
	val, err := ctx.constraintResultValue(usage, owner, sym, feat.Multiplicity)
	return val, true, err
}

// constraintResultValue is the constraint usage sym checked on self, as the value of
// the feature read: its verdict, `false` for a violation, undetermined where an input
// of it is unbound; any other failure of the evaluation is the error.
func (ctx *Context) constraintResultValue(sym *symbols.Symbol, self *Instance, read *symbols.Symbol, count semantics.Range) (Value, error) {
	result, err := ctx.CheckConstraintOn(sym, sym.OwnerScope, self)
	return ctx.checkResultValue(result, err, read, count)
}

// checkResultValue is a check's outcome as the value of the feature read (see constraintResultValue).
func (ctx *Context) checkResultValue(result CheckResult, err error, read *symbols.Symbol, count semantics.Range) (Value, error) {
	if err != nil {
		if unboundInput(err) {
			return undeterminedFeatureValue(err.Error(), count, read), nil
		}
		var violation *ViolationError
		if errors.As(err, &violation) {
			return boolValue(false), nil
		}
		return Value{}, err
	}
	return boolValue(result.Holds), nil
}

// statesConditions reports whether sym's result is the conjunction of the conditions it states: a requirement, viewpoint,
// concern (framed or not), case objective or satisfy usage (SysML v2 §7.21, §7.21.4, §7.22.2, `RequirementCheck::result`).
func statesConditions(sym *symbols.Symbol) bool {
	switch decl := sym.Decl.(type) {
	case *ast.Definition:
		return decl.Kind == ast.DefRequirement || decl.Kind == ast.DefViewpoint || decl.Kind == ast.DefConcern
	case *ast.Usage:
		return decl.Kind == ast.UsageRequirement || decl.Kind == ast.UsageViewpoint || decl.Kind == ast.UsageConcern ||
			decl.Kind == ast.UsageFramedConcern || decl.Kind == ast.UsageObjective || satisfyAssertionUsage(sym)
	}
	return false
}

// ownResultParameter is the name of the result parameter a type more specific than
// sym's owner declares — the one that redefines sym (KerML 8.4.4.6, implied
// parameter redefinition) — or "" when typ inherits no more specific one.
func (ctx *Context) ownResultParameter(typ, sym *symbols.Symbol) string {
	for _, m := range ctx.model.semantics.MembersOf(typ) {
		if m == sym || !resultParameter(m) || m.Owner() == nil || m.Owner() == sym.Owner() {
			continue
		}
		if ctx.isOrSpecializes(m.Owner(), sym.Owner()) {
			return m.Name
		}
	}
	return ""
}

// implicitSatisfactionSubject is the object holding inst, the subject of a satisfy
// usage declared without `by` (SysML v2 §7.21.4); nil for any other read.
func implicitSatisfactionSubject(typ *symbols.Symbol, inst *Instance) *Instance {
	if !satisfyAssertionUsage(typ) || satisfiedBy(typ) != nil {
		return nil
	}
	owner, _ := inst.Owner()
	return owner
}

// satisfyAssertionUsage reports a `satisfy` usage asserting a satisfaction, not an
// objective's `verify r;`.
func satisfyAssertionUsage(sym *symbols.Symbol) bool {
	usage, ok := sym.Decl.(*ast.Usage)
	return ok && usage.Kind == ast.UsageSatisfy && !usage.IsVerifiedRequirement()
}

// conditionSelf is the object a requirement usage's conditions read: the object owner
// holds under the usage's name when it holds one (its own features, KerML §7.4.11), else owner.
func (ctx *Context) conditionSelf(sym *symbols.Symbol, owner *Instance) *Instance {
	if owner == nil || sym == nil || !sym.Named() || declaringType(sym) == nil {
		return owner
	}
	if _, has := owner.FeatureValues[sym.Name]; !has {
		return owner
	}
	// Reaching the held object is structure a shared verdict's shape fixes, not a
	// value it reads: the fetch is kept out of the check's trace.
	tracing := ctx.tracing
	ctx.tracing = nil
	defer func() { ctx.tracing = tracing }()
	fv, err := owner.GetFeatureValue(ctx, sym.Name)
	if err != nil || fv == nil {
		return owner
	}
	value := fv.HeldValue()
	if inst, ok := ctx.instances[value.Instance]; ok && value.Kind == ValInstance {
		return inst
	}
	return owner
}

// conditionResultValue evaluates the result the library declares for a requirement
// check, `allTrue(assumptions()) implies allTrue(constraints())`, against inst's
// own features, each side as a satisfaction assertion evaluates its conditions:
// `true` when no condition is stated, undetermined when a side that decides the
// result reads an unbound input, negated for an element asserting the contrary.
func (ctx *Context) conditionResultValue(typ *symbols.Symbol, inst *Instance, sym *symbols.Symbol, feat *EffectiveFeature) (Value, error) {
	defer ctx.beginRun()()
	defer ctx.beginCheckObjects(false)()
	members := ctx.chainMembers(typ, typ.OwnerScope)
	// A nested usage's bindings name the owner's features (`subject s :>> s = sub;`) and are
	// read against it, as the check on that object reads them; its conditions read its own object.
	bindingSelf := inst
	if owner, _ := inst.Owner(); owner != nil {
		bindingSelf = owner
	}
	bindings, err := ctx.memberBindings(typ, "requirement", typ.Name, members, bindingSelf, implicitSatisfactionSubject(typ, inst), frame{})
	if err != nil {
		return ctx.conditionResultOf(err, sym, feat)
	}
	// A subrequirement declaring no subject reads its container's (SysML v2 §7.21.2), as the container's check binds it.
	if subject, _, ok, err := ctx.containerSubjectValue(inst); err != nil {
		return ctx.conditionResultOf(err, sym, feat)
	} else if ok {
		for _, name := range ctx.subjectParameterNames(typ) {
			bindings[name] = subject
		}
	}
	conds := ctx.conditionsOf(typ, members)
	check := conditionCheck{sym: typ, kind: "requirement", what: "require condition", self: inst, bindings: mapFrame(bindings)}
	if conflictingResultExpression(conds) != nil {
		_, err := ctx.evaluateConditions(check, conds)
		return Value{}, err
	}
	var assumed, required []Condition
	for _, cond := range conds {
		if cond.Required {
			required = append(required, cond)
		} else {
			assumed = append(assumed, requiredCondition(cond))
		}
	}
	assumptions, err := ctx.conditionsHold(check, assumed, sym, feat)
	if err != nil {
		return Value{}, err
	}
	result := impliesValue(assumptions, boolValue(true))
	if assumptions.Kind != ValConst || assumptions.Const.Bool {
		constraints, err := ctx.conditionsHold(check, required, sym, feat)
		if err != nil {
			return Value{}, err
		}
		result = impliesValue(assumptions, constraints)
	}
	// A negated satisfy asserts the requirement's result false (Constraints.sysml
	// `negatedConstraintChecks :> falseEvaluations`); the result read stays the requirement's.
	if NegatedDecl(typ) && !isSatisfyUsage(typ) && result.Kind == ValConst {
		result = boolValue(!result.Const.Bool)
	}
	return result, nil
}

// isSatisfyUsage reports a `satisfy` usage, a `verify` one included.
func isSatisfyUsage(sym *symbols.Symbol) bool {
	usage, ok := sym.Decl.(*ast.Usage)
	return ok && usage.Kind == ast.UsageSatisfy
}

// requiredCondition is cond evaluated for its own truth, the body's nested conditions included, as
// the assumptions side of the implication needs it; a subrequirement's truth is its own check already.
func requiredCondition(cond Condition) Condition {
	cond.Required = true
	if len(cond.Group) > 0 && cond.Subrequirement == nil {
		group := make([]Condition, len(cond.Group))
		for i, nested := range cond.Group {
			group[i] = requiredCondition(nested)
		}
		cond.Group = group
	}
	return cond
}

// conditionsHold is `allTrue` over one side of the implication, three-valued:
// `true` for no condition, `false` once any condition is violated whatever the
// others read, else undetermined where one reads an unbound input.
func (ctx *Context) conditionsHold(check conditionCheck, conds []Condition, sym *symbols.Symbol, feat *EffectiveFeature) (Value, error) {
	var undetermined *Value
	for _, cond := range conds {
		holds, err := ctx.evaluateConditions(check, []Condition{cond})
		if err != nil {
			value, err := ctx.conditionResultOf(err, sym, feat)
			if err != nil {
				return Value{}, err
			}
			if value.Kind != ValConst {
				undetermined = &value
				continue
			}
			holds = value.Const.Bool
		}
		if !holds {
			return boolValue(false), nil
		}
	}
	if undetermined != nil {
		return *undetermined, nil
	}
	return boolValue(true), nil
}

// conditionResultOf maps a condition evaluation's failure: a violation is `false`,
// an unbound input is undetermined with the reason, anything else is the error.
func (ctx *Context) conditionResultOf(err error, sym *symbols.Symbol, feat *EffectiveFeature) (Value, error) {
	var violation *ViolationError
	switch {
	case errors.As(err, &violation):
		return boolValue(false), nil
	case unboundInput(err):
		return undeterminedFeatureValue(err.Error(), feat.Multiplicity, sym), nil
	}
	return Value{}, err
}

// impliesValue is `assumptions implies constraints` over values either side may
// leave undetermined: a false assumption or a true constraint fixes it.
func impliesValue(assumptions, constraints Value) Value {
	if assumptions.Kind == ValConst && !assumptions.Const.Bool {
		return boolValue(true)
	}
	if constraints.Kind == ValConst && constraints.Const.Bool {
		return boolValue(true)
	}
	if assumptions.Kind == ValConst && constraints.Kind == ValConst {
		return boolValue(false)
	}
	if assumptions.Kind != ValConst {
		return assumptions
	}
	return constraints
}

// unboundInput reports an evaluation that read an input nothing binds: an unbound
// subject or parameter, an uninitialized feature, or a condition whose value is undetermined.
func unboundInput(err error) bool {
	return errors.Is(err, errUnboundSubject) || errors.Is(err, errUnboundParameter) || errors.Is(err, errUninitializedFeatureValue) ||
		errors.Is(err, ErrNoValue) || errors.Is(err, ErrNeedsObject)
}

// verificationVerdictValue runs the verification case typ on inst and answers the
// VerdictKind literal its body produced, `VerdictKind::error` included; a run that
// decided nothing — an unbound subject, a body binding no verdict — is undetermined with its reason.
func (ctx *Context) verificationVerdictValue(typ *symbols.Symbol, inst *Instance, sym *symbols.Symbol, feat *EffectiveFeature) (Value, error) {
	result, err := ctx.RunVerification(typ, AnalysisArgs{}, typ.OwnerScope, inst)
	if err != nil {
		if unboundInput(err) {
			return undeterminedFeatureValue(err.Error(), feat.Multiplicity, sym), nil
		}
		return Value{}, err
	}
	verdict := result.Verdict
	if verdict.Detail != "" {
		return undeterminedFeatureValue(verdict.Detail, feat.Multiplicity, sym), nil
	}
	for _, lit := range ctx.model.resolver.Index().LookupLibrary(verdictLiteralName + string(verdict.Kind)) {
		return NewEnumLiteral(lit), nil
	}
	return undeterminedFeatureValue("the library declares no VerdictKind::"+string(verdict.Kind), feat.Multiplicity, sym), nil
}

// enactedConstraint is the constraint usage declared on inst's type that name
// denotes — `constraint c { … }` or `assert constraint c { … }` — the predicate the
// object enacts; not ok for a usage stating no body of its own (a typed or `::>`
// reference denotes its object), one bound to a value, a variation, or a library
// collection of constraint objects.
func (ec *EvalContext) enactedConstraint(inst *Instance, name string) (*symbols.Symbol, bool) {
	fv, ok := inst.FeatureValues[name]
	if !ok || fv.Feature == nil || fv.Feature.Symbol == nil || fv.Feature.Symbol.Kind != symbols.SymbolConstraintUsage {
		return nil, false
	}
	sym := fv.Feature.Symbol
	if !semantics.StatesOwnCondition(sym) || !fv.Feature.Scalar() || fv.Feature.DefaultValue != nil ||
		ec.ctx.libraryDeclared(sym) || ec.ctx.model.semantics.IsVariationFeature(sym) {
		return nil, false
	}
	// The usage's own object, materialized as a member of a collection it subsets,
	// is the same predicate: the usage reads alike before and after that read.
	if (fv.Materialized || fv.HeldValue().Kind != ValInvalid) && !ec.ctx.ownObjectOf(inst, name, fv.HeldValue()) {
		return nil, false
	}
	return sym, true
}

// ownObjectOf reports whether held is the one object inst's feature name materialized
// for itself, which that feature owns.
func (ctx *Context) ownObjectOf(inst *Instance, name string, held Value) bool {
	if held.Kind != ValInstance {
		return false
	}
	obj, ok := ctx.Instance(held.Instance)
	if !ok {
		return false
	}
	owner, feature := obj.Owner()
	return owner == inst && feature == name
}

// constraintUsageRead answers a read of the constraint usage sym the object inst
// enacts as the constraint evaluated on inst: its verdict, undetermined where an
// input of it is unbound.
func (ec *EvalContext) constraintUsageRead(inst *Instance, sym *symbols.Symbol) (Value, error) {
	return ec.ctx.constraintResultValue(sym, inst, sym, inst.FeatureValues[sym.Name].Feature.Multiplicity)
}

// constraintMemberValue reads a member of the constraint usage sym on inst — an `in`
// parameter or a feature its body declares, features of the usage as of any other
// (SysML v2 §7.20.2) — as the check evaluates it: the value it declares over inst,
// else undetermined, an input nothing binds included. Not found for a name the
// usage declares neither way.
func (ec *EvalContext) constraintMemberValue(inst *Instance, sym *symbols.Symbol, name string) (Value, bool, error) {
	features := ec.ctx.conditionFeatures(sym)
	bound, declared := features[name]
	if !declared {
		return Value{}, false, nil
	}
	scope := bound.scope
	if scope == nil {
		scope = sym.OwnerScope
	}
	env := NewEvalContextIn(ec.ctx, scope, inst)
	env.features = features
	env.openInputs = true
	env.beginCheck()
	val, ok, err := env.gatheredValue(name)
	if !ok {
		val, ok, err = env.valuedFeatureValue(name)
	}
	if ok {
		if err != nil {
			return Value{}, true, fmt.Errorf("constraint %s: %s: %w", sym.Name, name, err)
		}
		return val, true, nil
	}
	var count semantics.Range
	if bound.held != nil {
		count = ec.ctx.effectiveFeature(name, bound.held, sym).Multiplicity
	}
	return undeterminedFeatureValue(fmt.Sprintf("constraint %s binds no value to %s", sym.Name, name), count, bound.held), true, nil
}

// openConditionInput is the undetermined read, in a member read of a condition, of a
// declared `in` it binds nothing to: a default reading it is open with it (KerML §7.3.2.2).
func (ec *EvalContext) openConditionInput(name string) (Value, bool) {
	bound, declared := ec.features[name]
	if !ec.openInputs || !declared || bound.expr != nil || bound.held == nil || ec.resolving[name] {
		return Value{}, false
	}
	held := bound.held
	if !semantics.IsBehaviorParameter(held) || lower.DirectionOf(ec.ctx.model.semantics.DeclaredDirection(held)) != program.DirIn {
		return Value{}, false
	}
	reason := fmt.Sprintf("%s binds no value to %s", ec.ctx.QualifiedName(held.Owner()), name)
	return undeterminedFeatureValue(reason, ec.ctx.model.semantics.EffectiveParameterRange(held), held), true
}

// constraintMemberSegment is the member a chain through a constraint usage reads
// next and the segments after it; "" when the chain ends at the usage or at its `result`.
func constraintMemberSegment(rest []program.SymbolRef) (string, []program.SymbolRef) {
	if len(rest) == 0 || rest[0].Name == "result" {
		return "", nil
	}
	return rest[0].Name, rest[1:]
}

// constraintResultTail drops a trailing `result` segment of a chain through a
// constraint usage: the constraint's value is its result parameter's.
func constraintResultTail(rest []program.SymbolRef) []program.SymbolRef {
	if len(rest) == 1 && rest[0].Name == "result" {
		return nil
	}
	return rest
}
