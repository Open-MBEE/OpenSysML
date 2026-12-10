package runtime

import (
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// writeTarget is the declaration a written value answers to: the type the
// feature written was declared with, and the multiplicity governing how many
// values it holds.
type writeTarget struct {
	name        string
	typ         *symbols.Symbol
	mult        semantics.Range
	unique      bool               // holds no two equal values (KerML isUnique, the default)
	holdsSet    bool               // values form a set, which drops repeats itself
	stated      bool               // a declaration, inheritance or the parameter rule states mult; a body-local declaration judges its initializer's count only then
	countJudged bool               // a write's count is judged against mult: stated or the implicit [1..1], never the representative range of a defaulted one
	feature     *symbols.Symbol    // the feature written
	readOnly    semantics.ReadOnly // why no behavior may write feature, if none may
}

// admission is how an object written to a feature answers to the feature's type: a declared value
// or binding classifies the object it holds (KerML 1.0 §7.3.4.1); a write or message takes it as it is.
type admission uint8

const (
	admitWritten admission = iota
	admitDeclared
)

// writeTargetKey identifies a target by where it was written and the name it
// wrote, which resolve to one declaration however often the write runs.
type writeTargetKey struct {
	scope *symbols.Scope
	name  string
}

// writeTargetIn resolves the feature an assignment names in the scope the
// statement was written in, memoized per scope and name. A name declaring no
// feature there — a value the body merely holds — states nothing to conform to.
func (ctx *Context) writeTargetIn(scope *symbols.Scope, name string) (*writeTarget, bool) {
	if ctx.model.resolver == nil || scope == nil || name == "" {
		return nil, false
	}
	key := writeTargetKey{scope: scope, name: name}
	if cached, ok := ctx.model.writeTargets[key]; ok {
		return cached, cached != nil
	}
	var target *writeTarget
	if sym, ok := ctx.lookupName(scope, name); ok && sym != nil && semantics.IsShapeFeature(sym) {
		target = ctx.writeTargetOf(sym, name)
	}
	if ctx.model.writeTargets == nil {
		ctx.model.writeTargets = make(map[writeTargetKey]*writeTarget)
	}
	ctx.model.writeTargets[key] = target
	return target, target != nil
}

// writeTargetOf is what the feature sym, written as name, declares of its values, the count
// judged as checkAdmits judges an object's feature: none against a defaulted feature's.
func (ctx *Context) writeTargetOf(sym *symbols.Symbol, name string) *writeTarget {
	mult, stated, defaulted := ctx.featureRange(sym, ctx.findOwnerType(sym))
	target := ctx.newWriteTarget(sym, name, mult)
	target.stated, target.countJudged = stated, !defaulted
	return target
}

// newWriteTarget is what the feature sym, written as name, declares of its values.
func (ctx *Context) newWriteTarget(sym *symbols.Symbol, name string, mult semantics.Range) *writeTarget {
	return &writeTarget{
		name:     name,
		typ:      ctx.extractType(sym),
		mult:     mult,
		unique:   ctx.model.semantics.IsUnique(sym),
		holdsSet: ctx.holdsSet(sym, ctx.findOwnerType(sym), mult),
		feature:  sym,
		readOnly: ctx.model.semantics.FeatureReadOnly(sym),
	}
}

// readOnlyRefusal is the error refusing a behavior's write to feature, written as
// name, when the feature is constant or derived; nil when it may be written.
func (ctx *Context) readOnlyRefusal(what func() string, name string, feature *symbols.Symbol) error {
	ro := ctx.model.semantics.FeatureReadOnly(feature)
	if ro.Kind == semantics.Writable {
		return nil
	}
	return fmt.Errorf("%s: %w: %s", what(), errReadOnlyFeature, semantics.ReadOnlyViolation(name, feature, ro))
}

// checkAssignable refuses an assignment whose target names a constant or derived
// feature — the qualified feature, else the one the name resolves to where the
// statement was written — before its value is evaluated. A chained target is
// judged on the object its chain reaches (writeThroughChain), unless it ends in
// a `featured by` feature no object holds a slot for (featuredChainTarget).
func (ctx *Context) checkAssignable(where func() string, s lower.Assign) error {
	if s.Chain != nil {
		if feature, ok := ctx.featuredChainTarget(s); ok {
			return ctx.readOnlyRefusal(func() string { return fmt.Sprintf("%s: assignment to %s", where(), s.Chain.Text) }, s.Chain.Text, feature)
		}
		return nil
	}
	what := func() string { return fmt.Sprintf("%s: assignment to %s", where(), s.Target) }
	if s.Qualified {
		if s.Feature == nil {
			return nil
		}
		return ctx.readOnlyRefusal(what, s.Target, s.Feature)
	}
	return ctx.checkMutable(s.Scope, what, s.Target)
}

// checkMutable refuses a behavior's write to the feature name declares in scope
// when that feature is constant or derived. It answers for writes that change a
// feature's values after its featuring occurrence is initialized — an
// assignment, a flow into it, an accepted payload — never for the binding of an
// initial value, a default, a parameter or a binding's other end.
func (ctx *Context) checkMutable(scope *symbols.Scope, what func() string, name string) error {
	target, ok := ctx.writeTargetIn(scope, name)
	if !ok || target.readOnly.Kind == semantics.Writable {
		return nil
	}
	return fmt.Errorf("%s: %w: %s", what(), errReadOnlyFeature,
		semantics.ReadOnlyViolation(name, target.feature, target.readOnly))
}

// checkWrite reports a value that does not conform to the declaration of the
// feature written. KerML's FeatureWritePerformance "assigns the values of a
// feature on an occurrence to the given replacementValues", so those values are
// values of that feature and answer to its type and its multiplicity — the rule
// binding an initial value (passes.checkBoundValue, Context.checkDefaultCount),
// applied where a write replaces them.
func (ctx *Context) checkWrite(scope *symbols.Scope, what string, target *writeTarget, value *Value) error {
	if target == nil {
		return nil
	}
	return ctx.checkTarget(scope, what, target, value, admitWritten)
}

// checkTarget reports a value the target does not admit: by count when the target's
// multiplicity judges one, then by type under the given admission, then by uniqueness.
func (ctx *Context) checkTarget(scope *symbols.Scope, what string, target *writeTarget, value *Value, how admission) error {
	return ctx.checkTargetAs(scope, func() string { return what }, target, value, how)
}

// checkTargetAs is checkTarget naming the write only when it is refused, so a
// conformant write on a hot path does not pay for its description.
func (ctx *Context) checkTargetAs(scope *symbols.Scope, what func() string, target *writeTarget, value *Value, how admission) error {
	return ctx.checkTargetHeld(scope, what, target, value, how, true)
}

// checkTargetHeld is checkTargetAs, holding a conformant value in the target's shape
// (shapeForTarget) when shaped, and as computed otherwise — a calculation body's features
// are held as computed until calculation results take the shape rule too.
func (ctx *Context) checkTargetHeld(scope *symbols.Scope, what func() string, target *writeTarget, value *Value, how admission, shaped bool) error {
	if target.countJudged {
		if msg := ctx.writeCountRefusal(target, value); msg != "" {
			return fmt.Errorf("%s: %w: %s", what(), ErrMultiplicityViolation, msg)
		}
	}
	if refusal, refused := ctx.writeTypeRefusal(scope, target.typ, value, how); refused {
		return fmt.Errorf("%s: %w: %s", what(), ErrTypeMismatch, refusal)
	}
	if err := ctx.holdForDeclared(value, target.typ); err != nil {
		return err
	}
	if msg := ctx.uniquenessRefusal(target.unique, target.holdsSet, value); msg != "" {
		return fmt.Errorf("%s: %w: %s", what(), ErrUniquenessViolation, msg)
	}
	if !target.countJudged {
		// A multiplicity left unstated judges no count, but a usage the implicit [1..1]
		// governs (SysML v2 §7.6.3) still holds one held value as that value.
		if ctx.model.semantics.ImplicitMultiplicityApplies(target.feature) {
			*value = soleElement(*value)
		}
		return nil
	}
	if shaped {
		return ctx.shapeForTarget(target, value)
	}
	// A computed host keeps a multi-valued target as computed, but a target of at most
	// one value still holds the element: a [1] output fed from a bare pin is its value.
	if target.mult.Upper.Known && !multiValued(target.mult) {
		*value = soleElement(*value)
	}
	return nil
}

// checkNamedWriteComputed is checkNamedWrite for a calculation body, whose features hold
// what the body computed rather than the shape their multiplicity gives it.
func (ctx *Context) checkNamedWriteComputed(scope *symbols.Scope, where, name string, value *Value) error {
	return ctx.checkNamedWriteHeld(scope, func() string { return where }, name, value, false)
}

// shapeForTarget holds a conformant value in the shape the target's multiplicity gives
// its values, as an occurrence feature does (admitted): a multi-valued target holds a
// collection however the value was written, a single-valued one its sole element.
func (ctx *Context) shapeForTarget(target *writeTarget, value *Value) error {
	if !target.mult.Upper.Known || value.Kind == ValInvalid || value.Kind == ValUndetermined {
		return nil
	}
	if !multiValued(target.mult) {
		*value = soleElement(*value)
		return nil
	}
	if (value.Kind == ValSequence || value.Kind == ValSet) && target.holdsSet == (value.Kind == ValSet) {
		return ctx.chargeShaped(*value)
	}
	elements := elementsOf(*value)
	if value.Kind != ValSequence && value.Kind != ValSet && semantics.IsOutputParameter(target.feature) {
		// A result takes the one-element shape it leaves its body in; the element is
		// charged once a feature holds the shape, as a value written to one is.
		*value = ctx.collectionOf(&EffectiveFeature{HoldsSet: target.holdsSet}, elements)
		markShaped(*value)
		return nil
	}
	if err := ctx.chargeElements(int64(len(elements))); err != nil {
		return err
	}
	*value = ctx.collectionOf(&EffectiveFeature{HoldsSet: target.holdsSet}, elements)
	return nil
}

// markShaped notes that the collection is the shape one value is held in, its
// element not yet charged.
func markShaped(value Value) {
	switch value.Kind {
	case ValSequence:
		value.Sequence().shaped = true
	case ValSet:
		value.Set().shaped = true
	}
}

// chargeShaped charges the element of a shape a feature now holds, once.
func (ctx *Context) chargeShaped(value Value) error {
	var shaped *bool
	switch value.Kind {
	case ValSequence:
		shaped = &value.Sequence().shaped
	case ValSet:
		shaped = &value.Set().shaped
	default:
		return nil
	}
	if !*shaped {
		return nil
	}
	if err := ctx.chargeElements(int64(len(elementsOf(value)))); err != nil {
		return err
	}
	*shaped = false
	return nil
}

// writeCountRefusal says why the number of values written is outside the
// target's multiplicity, or is empty where the count is admitted.
func (ctx *Context) writeCountRefusal(target *writeTarget, value *Value) string {
	return target.mult.HeldViolation(heldCountOf(value))
}

// checkBodyWrite checks a write of a value a behavior body itself holds - a
// block-local, a parameter, an output - against the declaration of the name it
// writes, before that value is stored.
func (ctx *Context) checkBodyWrite(host stmtHost, s lower.Assign, value *Value) error {
	_, calc := host.(*calcStmtHost)
	return ctx.checkNamedWriteHeld(s.Scope, host.describe, s.Target, value, !calc)
}

// checkNamedWrite checks a write of a name resolved in scope, for a path that
// stores the value itself rather than reaching Instance.SetFeatureValue.
func (ctx *Context) checkNamedWrite(scope *symbols.Scope, where, name string, value *Value) error {
	return ctx.checkNamedWriteAs(scope, func() string { return where }, name, value)
}

// checkNamedWriteAs is checkNamedWrite naming where the write ran only when it is
// refused, so a conformant write on a hot path does not pay for the description.
func (ctx *Context) checkNamedWriteAs(scope *symbols.Scope, where func() string, name string, value *Value) error {
	return ctx.checkNamedWriteHeld(scope, where, name, value, true)
}

// checkNamedWriteHeld is checkNamedWriteAs holding the value in the target's shape when
// shaped, and as computed otherwise (a calculation body's features, checkTargetHeld).
func (ctx *Context) checkNamedWriteHeld(scope *symbols.Scope, where func() string, name string, value *Value, shaped bool) error {
	target, ok := ctx.writeTargetIn(scope, name)
	if !ok {
		return nil
	}
	what := func() string { return fmt.Sprintf("%s: assignment to %s", where(), name) }
	return ctx.checkTargetHeld(scope, what, target, value, admitWritten, shaped)
}

// checkBodyDeclaration checks the initial value a body-local declaration binds against
// the declared multiplicity, type and uniqueness, as a namespace-level declaration is
// checked (KerML 1.0 §7.3.4: the values of a feature are instances of its types).
// A name declaring no feature holds anything; a declaration stating no multiplicity
// holds the count its initializer has and, as a namespace-level one, is judged for
// uniqueness only where it declares more than one value.
func (ctx *Context) checkBodyDeclaration(scope *symbols.Scope, where, name string, value *Value) error {
	return ctx.checkBodyDeclarationAs(scope, func() string { return where }, name, value)
}

// checkBodyDeclarationAs is checkBodyDeclaration naming where the declaration ran
// only when it is refused, so a conformant binding does not pay for the description.
func (ctx *Context) checkBodyDeclarationAs(scope *symbols.Scope, where func() string, name string, value *Value) error {
	return ctx.checkBodyDeclarationHeld(scope, where, name, value, true)
}

// checkBodyDeclarationHeld is checkBodyDeclarationAs holding the value in the declared
// shape when shaped, and as computed otherwise (a calculation body's features).
func (ctx *Context) checkBodyDeclarationHeld(scope *symbols.Scope, where func() string, name string, value *Value, shaped bool) error {
	target, ok := ctx.writeTargetIn(scope, name)
	if !ok {
		return nil
	}
	declared := *target
	declared.unique = target.unique && multiValued(target.mult)
	declared.countJudged = target.stated
	what := func() string { return fmt.Sprintf("%s: declaration of %s", where(), name) }
	return ctx.checkTargetHeld(scope, what, &declared, value, admitDeclared, shaped)
}

// checkRestatedDeclaration holds the value a restated declaration binds to the redefining
// feature that states it, as computed: only a calculation body is restated.
func (ctx *Context) checkRestatedDeclaration(s lower.Declare, where func() string, value *Value) error {
	if s.Symbol == nil || !semantics.IsShapeFeature(s.Symbol) {
		return nil
	}
	declared := *ctx.writeTargetOf(s.Symbol, s.Symbol.Name)
	declared.unique = declared.unique && multiValued(declared.mult)
	declared.countJudged = declared.stated
	what := func() string { return fmt.Sprintf("%s: declaration of %s", where(), s.Symbol.Name) }
	return ctx.checkTargetHeld(s.Scope, what, &declared, value, admitDeclared, false)
}

// storeBodyValue writes a value into the behavior's own data once it conforms
// to the declaration of the name written.
func storeBodyValue(ctx *Context, host stmtHost, env *stmtEnv, name string, value Value, s lower.Assign) error {
	if err := ctx.checkBodyWrite(host, s, &value); err != nil {
		return err
	}
	env.data.setBody(ctx, name, value)
	return nil
}

// checkWriteType reports an element of a written value that no feature of the
// declared type could hold. A target declaring no type holds anything, and a
// value whose type the run time cannot name is not judged here. A quantity the
// feature holds is spelt in the coherent unit its declared type prefers.
func (ctx *Context) checkWriteType(scope *symbols.Scope, what func() string, declared *symbols.Symbol, value *Value, how admission) error {
	if refusal, refused := ctx.writeTypeRefusal(scope, declared, value, how); refused {
		return fmt.Errorf("%s: %w: %s", what(), ErrTypeMismatch, refusal)
	}
	return ctx.holdForDeclared(value, declared)
}

// holdForDeclared shapes an admitted value as the declared type holds it: quantities in
// its preferred unit, a Rational a Real feature holds as its nearest binary64, scalars
// an enumeration admits as the enumerated value they equal.
func (ctx *Context) holdForDeclared(value *Value, declared *symbols.Symbol) error {
	ctx.spellForDeclared(value, declared)
	ctx.holdAsMeasured(value, declared)
	if err := ctx.holdAsReal(value, declared); err != nil {
		return err
	}
	return ctx.holdAsEnumerated(value, declared)
}

// holdAsMeasured marks each quantity a feature declared by a quantity value type holds as
// of that type, so a sibling type, disjoint from it (SysML v2 §9.8.9.1), refuses it later;
// one already of a narrower type keeps it.
func (ctx *Context) holdAsMeasured(value *Value, declared *symbols.Symbol) {
	if declared == nil || ctx.model.semantics == nil {
		return
	}
	switch value.Kind {
	case ValQuantity:
		quantity := ctx.librarySymbol(scalarQuantityTypeFQN)
		if quantity == nil || declared == quantity || !ctx.modelConforms(declared, quantity) {
			return
		}
		if kind := value.QuantityKind(); kind == nil || !ctx.modelConforms(kind, declared) {
			*value = value.ofQuantityKind(declared)
		}
	case ValSequence, ValSet:
		elements := append([]Value(nil), elementsOf(*value)...)
		marked := false
		for i := range elements {
			before := elements[i].QuantityKind()
			ctx.holdAsMeasured(&elements[i], declared)
			marked = marked || elements[i].QuantityKind() != before
		}
		if !marked {
			return
		}
		if value.Kind == ValSequence {
			*value = sequenceOf(elements)
			return
		}
		*value = ctx.setOf(elements)
	}
}

// holdAsReal rounds each exact Rational a feature typed by Real holds to the nearest
// binary64 once; an Integer keeps its kind, and a magnitude no Real holds is refused.
func (ctx *Context) holdAsReal(value *Value, declared *symbols.Symbol) error {
	if declared == nil || ctx.model.semantics == nil {
		return nil
	}
	switch value.Kind {
	case ValConst:
		if value.Const.Kind != semantics.ValRational || ctx.model.semantics.PrimTypeOf(declared) != semantics.PrimReal {
			return nil
		}
		realValue, err := semantics.RealOf(value.Const)
		if err != nil {
			return fmt.Errorf("%s as a Real: %w", FormatValue(*value), err)
		}
		*value = Value{Kind: ValConst, Const: realValue}
	case ValSequence, ValSet:
		elements := elementsOf(*value)
		var held []Value
		for i := range elements {
			if elements[i].Kind != ValConst || elements[i].Const.Kind != semantics.ValRational {
				continue
			}
			if held == nil {
				if ctx.model.semantics.PrimTypeOf(declared) != semantics.PrimReal {
					return nil
				}
				held = append([]Value(nil), elements...)
			}
			if err := ctx.holdAsReal(&held[i], declared); err != nil {
				return err
			}
		}
		if held == nil {
			return nil
		}
		if value.Kind == ValSequence {
			*value = sequenceOf(held)
			return nil
		}
		*value = ctx.setOf(held)
	}
	return nil
}

// holdAsEnumerated stores a scalar admitted by an enumeration-typed feature as the
// enumerated value it equals, so what the feature holds is of the enumeration.
func (ctx *Context) holdAsEnumerated(value *Value, declared *symbols.Symbol) error {
	if !semantics.IsEnumeration(declared) {
		return nil
	}
	switch value.Kind {
	case ValSequence, ValSet:
		elements := append([]Value(nil), elementsOf(*value)...)
		changed := false
		for i := range elements {
			enumerated, found, err := ctx.asEnumerated(elements[i], declared)
			if err != nil {
				return err
			}
			changed = changed || found && enumerated.EnumerationLiteral() != elements[i].EnumerationLiteral()
			elements[i] = enumerated
		}
		if !changed {
			return nil
		}
		if value.Kind == ValSequence {
			*value = sequenceOf(elements)
			return nil
		}
		*value = ctx.setOf(elements)
	default:
		enumerated, found, err := ctx.asEnumerated(*value, declared)
		if err != nil || !found {
			return err
		}
		*value = enumerated
	}
	return nil
}

// spellForDeclared re-spells the quantities a value holds by the coherent unit
// the declared type's measurement reference prefers, leaving the magnitude as is.
func (ctx *Context) spellForDeclared(value *Value, declared *symbols.Symbol) {
	if declared == nil || ctx.model.semantics == nil {
		return
	}
	switch value.Kind {
	case ValQuantity:
		if q := value.Quantity(); q != nil {
			if spelt := ctx.model.semantics.CoherentSpelling(*q, declared); spelt.Unit.Text != q.Unit.Text {
				*value = NewQuantityValue(&spelt).ofQuantityKind(value.QuantityKind())
			}
		}
	case ValSequence, ValSet:
		elements := append([]Value(nil), elementsOf(*value)...)
		spelt := false
		for i := range elements {
			before := elements[i].Quantity()
			ctx.spellForDeclared(&elements[i], declared)
			spelt = spelt || elements[i].Quantity() != before
		}
		if !spelt {
			return
		}
		if value.Kind == ValSequence {
			*value = sequenceOf(elements)
			return
		}
		*value = ctx.setOf(elements)
	}
}

// writeTypeRefusal says why the first element no feature of the declared type
// could hold is refused; the second result is false where every element conforms.
func (ctx *Context) writeTypeRefusal(scope *symbols.Scope, declared *symbols.Symbol, value *Value, how admission) (string, bool) {
	if declared == nil {
		return "", false
	}
	switch value.Kind {
	case ValSequence, ValSet:
		elements := elementsOf(*value)
		for i := range elements {
			if refusal, refused := ctx.elementRefusal(scope, declared, &elements[i], how); refused {
				return refusal, true
			}
		}
		return "", false
	}
	return ctx.elementRefusal(scope, declared, value, how)
}

// elementRefusal says why one element is refused by a feature of the declared type.
func (ctx *Context) elementRefusal(scope *symbols.Scope, declared *symbols.Symbol, element *Value, how admission) (string, bool) {
	conforms, refusal, err := ctx.valueConforms(scope, element, declared, how)
	if err != nil || conforms {
		return "", false
	}
	if refusal == "" {
		refusal = fmt.Sprintf("cannot write %s (%s) to a feature typed by %s",
			FormatValue(*element), DescribeValue(*element), SymbolText(declared))
	}
	return refusal, true
}

// valueConforms reports whether a feature of the declared type may hold the
// value, by the relation the type tier applies to an initial value: the scalar
// lattice where the target is a scalar type, specialization otherwise. The
// second result says why a value was refused where the general message would
// not say it, and is empty otherwise.
func (ctx *Context) valueConforms(scope *symbols.Scope, value *Value, declared *symbols.Symbol, how admission) (bool, string, error) {
	switch value.Kind {
	case ValNull, ValInvalid:
		// Holds no value to type; how many values a feature may hold is the
		// multiplicity's to decide.
		return true, "", nil
	case ValUndetermined:
		// Whatever values the model leaves it, they are of the type its feature declares.
		if ctx.openValueMayBe(*value, declared) {
			return true, "", nil
		}
		return false, fmt.Sprintf("cannot write %s to a feature typed by %s",
			ctx.describeOpenOperand(*value), SymbolText(declared)), nil
	case ValQuantity:
		return ctx.quantityConforms(scope, *value, declared)
	case ValArray, ValVector, ValVectorQuantity, ValTensorQuantity:
		return ctx.structuredConformsComposed(scope, *value, declared, how, nil)
	case ValMeasurementRef:
		return ctx.measurementRefConforms(value.MeasurementRef(), declared)
	case ValCoordinateFrame:
		return ctx.frameConforms(value.CoordinateFrame(), declared)
	case ValCoordinateTransformation:
		return ctx.transformationConforms(value.CoordinateTransformation(), declared)
	}
	if id, ok := value.Object(); ok {
		// An object, a selected variant's included, is what its usage is; declared as a
		// value of a narrower type, it is classified by that type too (see classify.go).
		inst, ok := ctx.instances[id]
		if !ok || inst == nil || inst.Type == nil {
			return false, "", fmt.Errorf("%w: instance %d", errUndeterminedValueType, id)
		}
		conforms := ctx.instanceConforms(inst, declared)
		if how == admitDeclared {
			conforms = ctx.canClassify(inst, declared)
		}
		if conforms {
			return true, "", nil
		}
		return false, fmt.Sprintf("cannot write %s, an object of %s, to a feature typed by %s",
			FormatValue(*value), SymbolText(inst.Type), SymbolText(declared)), nil
	}
	// A scalar is what its representation and the declared type say (classifyValue); a
	// verdict they leave open is the declaration's to make (KerML 1.0 §7.3.4.1).
	verdict, err := ctx.classifyValue(scope, *value, declared, nil, byAnyType)
	if err != nil {
		return false, "", err
	}
	return verdict != semantics.ClassifiesNone, "", nil
}

// isScalarConstant reports a value written as one scalar constant.
func isScalarConstant(value *Value) bool {
	return value.Kind == ValConst || value.Kind == ValComplex || value.Kind == ValString
}

// isStructuredValue reports an array, vector, vector quantity or tensor quantity value.
func isStructuredValue(value *Value) bool {
	switch value.Kind {
	case ValArray, ValVector, ValVectorQuantity, ValTensorQuantity:
		return true
	}
	return false
}

// structuredConformsComposed judges a structured value against a declared type and,
// where that refuses it, against a union as its composition classifies (KerML 1.1 §7.3.2.7,
// §8.4.3): any type it unions and every type it intersects must hold the value, and of the
// types it differences only the first. A value the declared type holds must still be held
// by every type it intersects, whose shape the intersection does not restate.
// composing holds the types being read, so a composition naming itself does not recur.
func (ctx *Context) structuredConformsComposed(
	scope *symbols.Scope, value Value, declared *symbols.Symbol, how admission, composing map[*symbols.Symbol]bool,
) (bool, string, error) {
	ok, refusal, err := ctx.structuredConforms(scope, value, declared, how)
	unions, intersects := ctx.model.semantics.UnioningTypes(declared), ctx.model.semantics.IntersectingTypes(declared)
	if err != nil || composing[declared] || (ok && len(intersects) == 0) || (!ok && len(unions) == 0) {
		return ok, refusal, err
	}
	if composing == nil {
		composing = make(map[*symbols.Symbol]bool)
	}
	composing[declared] = true
	defer delete(composing, declared)
	// An intersection conforms to each type it intersects, so each must hold the value itself.
	for _, required := range intersects {
		if held, operandRefusal, err := ctx.structuredConformsComposed(scope, value, required, how, composing); !held || err != nil {
			if refusal == "" {
				refusal = operandRefusal
			}
			return false, refusal, err
		}
	}
	if ok {
		return true, "", nil
	}
	for i, operand := range ctx.model.semantics.DifferencingTypes(declared) {
		// The first differenced type must hold the value and none of the rest may.
		if held, _, err := ctx.structuredConformsComposed(scope, value, operand, how, composing); held != (i == 0) || err != nil {
			return false, refusal, err
		}
	}
	for _, operand := range unions {
		held, _, err := ctx.structuredConformsComposed(scope, value, operand, how, composing)
		if held || err != nil {
			return held, "", err
		}
	}
	return false, refusal, nil
}

// structuredConforms judges a written array, vector or vector/tensor quantity: its type's
// supertypes, or a non-scalar specialization of its base type whose shape it fits.
func (ctx *Context) structuredConforms(scope *symbols.Scope, value Value, declared *symbols.Symbol, how admission) (bool, string, error) {
	direct, err := ctx.structuredValueType(value)
	if err != nil {
		return false, "", err
	}
	if !ctx.modelConforms(direct, declared) {
		base, err := ctx.structuredBaseType(value)
		if err != nil {
			return false, "", err
		}
		if !ctx.modelConforms(declared, base) {
			return false, "", nil
		}
		if scalar := ctx.librarySymbol(scalarValueTypeFQN); scalar != nil && ctx.modelConforms(declared, scalar) {
			return false, fmt.Sprintf("cannot write %s (%s) to a feature typed by %s: it is a %s, which holds one scalar",
				FormatValue(value), DescribeValue(value), SymbolText(declared), SymbolText(scalar)), nil
		}
		if refusal := ctx.shapeRefusal(value, declared); refusal != "" {
			return false, refusal, nil
		}
		if ok, refusal, err := ctx.elementsConform(scope, value, declared, how); !ok || err != nil {
			return ok, refusal, err
		}
	}
	switch value.Kind {
	case ValVectorQuantity:
		vq := value.VectorQuantity()
		for i := 0; i < vq.dimension(); i++ {
			if refusal := ctx.dimensionRefusal(NewQuantityValue(vq.component(i)), declared); refusal != "" {
				return false, refusal, nil
			}
		}
		if vq.Frame != nil {
			if ok, refusal := ctx.framedQuantityConforms(value, declared); !ok {
				return false, refusal, nil
			}
		}
	case ValTensorQuantity:
		return ctx.tensorQuantityConforms(value.TensorQuantity(), declared)
	}
	return true, "", nil
}

// shapeRefusal says why a value's dimensions violate the shape a type fixes: a
// constant on an Array shape feature or its redefinition, or `dimensions`' multiplicity.
func (ctx *Context) shapeRefusal(value Value, declared *symbols.Symbol) string {
	dims := structuredDimensions(value)
	size, _ := flattenedSize(dims)
	refuse := func(declares string) string {
		return fmt.Sprintf("cannot write %s (%s) to a feature typed by %s: it declares %s",
			FormatValue(value), DescribeValue(value), SymbolText(declared), declares)
	}
	for _, member := range ctx.model.semantics.MembersOfIncludingRedefined(declared) {
		if !semantics.IsShapeFeature(member) {
			continue
		}
		feature, ok := ctx.arrayFeatureOf(member)
		if !ok || feature == arrayElementsFeature {
			continue
		}
		if feature == arrayDimensionsFeature {
			if mult, stated := ctx.model.semantics.MultiplicityOf(member); stated && mult.CountViolation(int64(len(dims))) != "" {
				return refuse(fmt.Sprintf("%s : Positive%s, got %d dimension(s)", member.Name, mult.Text(), len(dims)))
			}
		}
		want, ok := ctx.constantIntegers(member, declared)
		if !ok {
			continue
		}
		stated := FormatValue(intSequence(want))
		if len(want) == 1 {
			stated = fmt.Sprint(want[0])
		}
		declares := fmt.Sprintf("%s = %s", member.Name, stated)
		switch feature {
		case arrayDimensionsFeature:
			if !equalInt64s(want, dims) {
				return refuse(declares)
			}
		case arrayRankFeature:
			if len(want) != 1 || want[0] != int64(len(dims)) {
				return refuse(declares)
			}
		case arrayFlattenedSizeFeature:
			if len(want) != 1 || want[0] != size {
				return refuse(declares)
			}
		}
	}
	return ""
}

// constantIntegers reads the Integers a feature of owner states as a constant
// value: its own, or the one it takes from what it redefines. Reports false for
// a feature stating none, or one only evaluation settles.
func (ctx *Context) constantIntegers(member, owner *symbols.Symbol) ([]int64, bool) {
	value, ok := ctx.loweredDefault(member, owner)
	if !ok {
		return nil, false
	}
	var elements []*lower.ExprEntry
	switch value.expr().Kind {
	case program.ExprNull:
	case program.ExprSequence:
		elements = value.entry.Operands
	default:
		elements = []*lower.ExprEntry{value.entry}
	}
	out := make([]int64, 0, len(elements))
	for _, e := range elements {
		c, ok := e.Folded(ctx.model.semantics, ctx.maxIntegerBits)
		if !ok {
			return nil, false
		}
		n, ok := c.WholeNumber()
		if !ok {
			return nil, false
		}
		out = append(out, n)
	}
	return out, true
}

// elementsConform judges the elements (a vector quantity's magnitudes) against each
// effective feature that is or redefines Array's `elements`: count and element type.
func (ctx *Context) elementsConform(scope *symbols.Scope, value Value, declared *symbols.Symbol, how admission) (bool, string, error) {
	elements := structuredElements(value)
	refuse := func(feat EffectiveFeature, mult, got string) string {
		declares := feat.Name
		if feat.Type != nil {
			declares += " : " + SymbolText(feat.Type)
		}
		return fmt.Sprintf("cannot write %s (%s) to a feature typed by %s: it declares %s%s, got %s",
			FormatValue(value), DescribeValue(value), SymbolText(declared), declares, mult, got)
	}
	for _, feat := range ctx.FeaturesOf(declared) {
		if base, ok := ctx.arrayFeatureOf(feat.Symbol); !ok || base != arrayElementsFeature {
			continue
		}
		if feat.Multiplicity.CountViolation(int64(len(elements))) != "" {
			return false, refuse(feat, feat.Multiplicity.Text(), fmt.Sprintf("%d element(s)", len(elements))), nil
		}
		if feat.Type == nil {
			continue
		}
		for _, elem := range elements {
			ok, refusal, err := ctx.valueConforms(scope, &elem, feat.Type, how)
			if err != nil || !ok {
				if refusal == "" {
					refusal = refuse(feat, "", fmt.Sprintf("element %s (%s)", FormatValue(elem), DescribeValue(elem)))
				}
				return false, refusal, err
			}
		}
	}
	return true, "", nil
}

// structuredDimensions is the dimensions of an array or tensor, or the one of a vector.
func structuredDimensions(value Value) []int64 {
	switch value.Kind {
	case ValArray:
		return value.Array().Dimensions
	case ValVector:
		return []int64{int64(value.Vector().Dimension())}
	case ValVectorQuantity:
		return []int64{int64(value.VectorQuantity().dimension())}
	case ValTensorQuantity:
		return value.TensorQuantity().Dimensions
	}
	return nil
}

// structuredElements is the row-major elements of an array or vector, or the
// magnitudes of a vector or tensor quantity's components.
func structuredElements(value Value) []Value {
	switch value.Kind {
	case ValArray:
		return value.Array().Elements
	case ValVector:
		return constValues(value.Vector().Elements)
	case ValVectorQuantity:
		return constValues(value.VectorQuantity().Num)
	case ValTensorQuantity:
		return constValues(value.TensorQuantity().Num)
	}
	return nil
}

// equalInt64s reports whether two lists hold the same numbers in order.
func equalInt64s(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// quantityConforms holds a quantity where classifyValue does not refuse the declared type, a
// refusal by dimension saying both; a measurement-reference-typed feature holds it unjudged (`hp : PowerUnit = 745.7 [W]`).
func (ctx *Context) quantityConforms(scope *symbols.Scope, value Value, declared *symbols.Symbol) (bool, string, error) {
	if ref := ctx.librarySymbol(tensorMRefTypeFQN); ref != nil && ctx.model.semantics.Conforms(declared, ref) {
		return true, "", nil
	}
	verdict, err := ctx.classifyValue(scope, value, declared, nil, byAnyType)
	if err != nil || verdict != semantics.ClassifiesNone {
		return err == nil, "", err
	}
	return false, ctx.dimensionRefusal(value, declared), nil
}

// dimensionRefusal words a quantity refused for its dimension, or "" where the declared
// type fixes none or the unit is commensurable with it.
func (ctx *Context) dimensionRefusal(value Value, declared *symbols.Symbol) string {
	want, ok := ctx.model.semantics.DimensionOfType(declared)
	if !ok || value.Quantity() == nil {
		return ""
	}
	got, ok := ctx.model.semantics.DimensionOfUnit(value.Quantity().Unit.Term)
	if !ok || want.Term.Commensurable(got.Term) {
		return ""
	}
	return fmt.Sprintf("cannot write %s (%s) to a feature typed by %s (%s)",
		FormatValue(value), dimensionText(got), SymbolText(declared), dimensionText(want))
}

// dimensionText names a dimension as a message about a mismatch reads it.
func dimensionText(d semantics.Dimension) string {
	if d.Term.Dimensionless() {
		return "dimensionless"
	}
	return "dimension " + d.String()
}

// featuredChainTarget is the feature a chained assignment target ends in when
// that feature is declared `featured by` its featuring types rather than owned
// by the type the chain's operand reaches; false for an ordinary chained write.
func (ctx *Context) featuredChainTarget(s lower.Assign) (*symbols.Symbol, bool) {
	stmt, ok := s.Node.(*ast.AssignmentActionNode)
	if !ok || ctx.model.semantics == nil {
		return nil, false
	}
	feature, ok := ctx.resolveTarget(s.Scope, stmt.Target)
	if !ok || len(ctx.model.semantics.FeaturingTypes(feature)) == 0 {
		return nil, false
	}
	return feature, true
}

// shapeDeclared holds a value bound to the feature name declares in scope in the shape
// its multiplicity gives it (shapeForTarget), where a stated multiplicity judges the count.
func (ctx *Context) shapeDeclared(scope *symbols.Scope, name string, value *Value) error {
	target, ok := ctx.writeTargetIn(scope, name)
	if !ok || !target.stated {
		return nil
	}
	return ctx.shapeForTarget(target, value)
}
