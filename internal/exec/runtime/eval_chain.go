package runtime

import (
	"errors"
	"fmt"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// evalFeatureChain evaluates a feature chain expression (e.g., obj.member.submember).
func (ec *EvalContext) evalFeatureChain(x lowered) (Value, error) {
	if len(x.expr().Chain) == 0 {
		return Value{}, fmt.Errorf("empty member chain")
	}
	// A member is declared by what holds it at run time, so the members are read by
	// their spelling, which the helpers shared with the other chain forms take as written.
	n, _ := x.tree().(*ast.FeatureChainExpr)
	base, parts := ast.FeatureChainBase(n)
	defer ec.restoreChain(ec.noteChainMembers(x, n, base, parts))

	// A chain's members resolve in the namespace of the feature before them, where
	// a redefined feature is not inherited under its name (KerML §7.3.4.5).
	if err := ec.maskedChainMember(base, parts); err != nil {
		return Value{}, err
	}

	// A state's activity, `fill.isActive`, is read from the active configuration
	// of the machine holding the state, not from a feature value.
	if val, ok, err := ec.stateActivity(n, base, parts); ok {
		return val, err
	}

	// A node of an action performance on the stack carries its pins in its own performance, which
	// `p.v` reads; one the body action of a loop or branch declares is read through it, `body.p.v`.
	reader, name, skip := ec, simpleRefName(x.arg(0).expr()), 0
	if within, ok := ec.withinBody(x.arg(0).expr()); ok {
		reader, name, skip = within, x.expr().Chain[0].Name, 1
		if val, held, err := within.heldMember(name); err != nil {
			return Value{}, err
		} else if held {
			return ec.chainMemberValue(val, parts[1:], name)
		}
	}
	if name != "" {
		if perf, declared, err := reader.lookupSubactionOf(name, skip > 0); declared {
			if err != nil {
				return Value{}, err
			}
			return reader.evalSubactionPath(perf, parts[skip:])
		}
	}

	// A transition's payload, `T.d`, is what its trigger bound in the firing the
	// reading behavior is performed within.
	if val, ok, err := ec.transitionPayload(base, parts); ok {
		return val, err
	}

	// A calc usage carries no value of its own: `c.a` runs the usage, once, and reads
	// the output from that evaluation rather than from a feature value.
	if sym, ok, err := ec.calcUsageOperand(base); err != nil {
		return Value{}, err
	} else if ok {
		// An inherited expression names the usage as the type it is evaluated for redefines it.
		if len(parts) == 0 {
			return Value{}, fmt.Errorf("empty member chain")
		}
		sym, first := ec.redefiningCalcUsage(base, sym, x.expr().Chain[0].Name)
		return ec.evalCalcUsageMembersAs(sym, first, parts)
	}

	// A constraint usage of the object being evaluated is the predicate it enacts,
	// read through the object (`fits.limit` as `self.fits.limit`).
	if val, ok, err := ec.enactedConstraintChain(base, parts); ok {
		return val, err
	}

	// A variant named through the variation usage it belongs to is that variant,
	// `engine.electric.power`, not a member of what the usage selects.
	if sym, ok := ec.chainBaseSymbol(base); ok {
		if val, ok, err := ec.chainThroughNamedVariant(sym, parts, ec.readingObject()); ok {
			return val, err
		}
	}

	// A chain from a member of a definition (`Axle::stage.ratio`) is read as the
	// definition holds it.
	if qn := ast.AsQualifiedName(base); qn != nil {
		if val, ok, err := ec.modelMemberValue(x.arg(0).expr(), qn, parts); ok {
			return val, err
		}
	}

	// A part carries no value of its own: it denotes an occurrence, whose features
	// `lander.mass.mDry` reads, so the chain is read from that object.
	if sym, ok, err := ec.occurrenceOperand(base); err != nil {
		return Value{}, err
	} else if ok {
		return ec.occurrenceChainValue(sym, parts)
	}

	// One chain is one read from its first operand through every member in turn
	// (KerML 1.0 §7.4.9.3), not a read off the value of a shorter chain.
	operand, err := ec.evalExpr(x.arg(0))
	if err != nil {
		return ec.valuelessChain(err, base, parts)
	}
	return ec.operandChainValue(operand, base, parts)
}

// simpleRefName is the name a reference written as a single segment names, "" for any other expression.
func simpleRefName(at *program.Expr) string {
	if at == nil || at.Kind != program.ExprRef || at.Path != nil {
		return ""
	}
	return at.Ref.Name
}

// withinBody is ec reading the members of the action a loop or branch declares as its body, where
// at names that action: in its namespace, from the frames it ran in and those around the read.
func (ec *EvalContext) withinBody(at *program.Expr) (*EvalContext, bool) {
	if at == nil || at.Kind != program.ExprRef || !ec.inBehaviorBody && !ec.hasPerformanceFrame() {
		return nil, false
	}
	body, ok := ec.lookupRef(at)
	if !ok || !lower.IsBodyAction(body) {
		return nil, false
	}
	within := *ec
	within.scope, within.frames, within.ranBody = body.Scope, append(slices.Clip(ec.frames), ec.ranBody...), nil
	return &within, within.scope != nil
}

// heldMember is what the innermost frame holding the feature name resolves to holds for it.
func (ec *EvalContext) heldMember(name string) (Value, bool, error) {
	member, ok := ec.lookupName(name)
	if !ok {
		return Value{}, false, nil
	}
	for i := len(ec.frames) - 1; i >= 0; i-- {
		if bound, holds := ec.frames[i].heldName(member); holds {
			if value, ok, err := ec.frames[i].read(ec.ctx, bound); ok || err != nil {
				return value, ok, err
			}
		}
	}
	return Value{}, false, nil
}

// enactedConstraintChain reads a chain whose base names a constraint usage the
// object being evaluated enacts through that object, unless the name has a value.
func (ec *EvalContext) enactedConstraintChain(base ast.Node, parts []ast.NameSegment) (Value, bool, error) {
	name := simpleEndName(base)
	if name == "" || ec.self == nil {
		return Value{}, false, nil
	}
	if _, enacted := ec.enactedConstraint(ec.self, name); !enacted {
		return Value{}, false, nil
	}
	if names, err := ec.namesValue(name); err != nil {
		return Value{}, true, err
	} else if names {
		return Value{}, false, nil
	}
	val, err := ec.chainMemberValue(Value{Kind: ValInstance, Instance: ec.self.ID}, append([]ast.NameSegment{{Text: name}}, parts...), "")
	return val, true, err
}

// occurrenceChainValue reads the chain's members from the object sym denotes.
func (ec *EvalContext) occurrenceChainValue(sym *symbols.Symbol, parts []ast.NameSegment) (Value, error) {
	// A connection the behavior performed declares is the performance's connector, as a bare `link` reads it.
	if val, ok, err := ec.performedConnector(sym); ok {
		if err != nil {
			return Value{}, err
		}
		return ec.chainMemberValue(val, parts, sym.Name)
	}
	// A usage of the behavior performed is read from its performance, so `fresh.n`
	// inside `go` reads the part the performance holds, as a bare `fresh` does.
	if val, ok, err := ec.performanceFeatureOf(sym); ok {
		if err != nil {
			return Value{}, err
		}
		return ec.chainMemberValue(val, parts, sym.Name)
	}
	// A usage of an enclosing object is read from that object, so a sibling
	// chain `e1.length` inside `e3` reads the containing rectangle's e1.
	if val, ok, err := ec.outerFeatureValue(sym); ok {
		if err != nil {
			return Value{}, err
		}
		return ec.chainMemberValue(val, parts, sym.Name)
	}
	// A part a `{ … }` body declares is read on the object the body is evaluated on. The
	// other objects read as their values, whose own members they answer before the objects'.
	val, ok, err := ec.bodyPartValue(sym)
	if !ok {
		val, err = ec.ctx.denotedValue(sym)
	}
	if err != nil {
		return Value{}, err
	}
	return ec.chainMemberValue(val, parts, sym.Name)
}

// valuelessChain answers a chain whose base has no value: unresolved when a
// member is undeclared, the declared member value when there is one, else err.
func (ec *EvalContext) valuelessChain(err error, base ast.Node, parts []ast.NameSegment) (Value, error) {
	var noValue *NoValueError
	if !errors.As(err, &noValue) {
		return Value{}, err
	}
	if unresolved := ec.chainMembersDeclared(base, parts); unresolved != nil {
		return Value{}, unresolved
	}
	// A usage no object stands for answers the chain through the
	// value its member declares, as `usage::member` reads it.
	if val, ok, err := ec.declaredChainValue(base, parts); ok {
		return val, err
	}
	return Value{}, err
}

// operandChainValue reads the chain's members from the value its base evaluated to.
func (ec *EvalContext) operandChainValue(operand Value, base ast.Node, parts []ast.NameSegment) (Value, error) {
	if operand.Kind == ValInstance {
		if _, ok := ec.ctx.instances[operand.Instance]; !ok {
			return Value{}, fmt.Errorf("instance ID %d not found", operand.Instance)
		}
	}
	if operand.Kind == ValUndetermined {
		if sym, ok := ec.chainBaseSymbol(base); ok {
			if inst, name := ec.runsNamed(sym); inst != nil {
				if val, ok, err := ec.unheldRunsMember(inst, name, parts); ok {
					return val, err
				}
			}
		}
	}
	// An undetermined value a feature holds is chained as that feature's, so its
	// members are the ones the feature declares however the value was computed.
	if u := operand.Undetermined(); u != nil && u.feature == nil {
		if sym, ok := ec.chainBaseSymbol(base); ok {
			operand = undeterminedFeatureValue(u.reason, u.count, sym)
		}
	}
	// At model level a valueless usage reads undetermined, but a member it
	// binds a value to is determined all the same.
	if operand.Kind == ValUndetermined {
		val, held, ok, err := ec.declaredChainCount(base, parts)
		if ok {
			return val, err
		}
		// Objects the probe took back stay unread, but how many the model fixes is read.
		if open, err := ec.chainMemberValue(operand, parts, ""); held == nil || err != nil || open.Kind != ValUndetermined {
			return open, readFrom(err, base)
		} else {
			return open.Undetermined().counting(*held), nil
		}
	}
	val, err := ec.chainMemberValue(operand, parts, "")
	return val, readFrom(err, base)
}

// memberOfValueError reports a member read from a value that is no object and so has none.
type memberOfValueError struct {
	member string
	from   string // the feature the value was read from, empty for a computed value
	value  Value
}

func (e *memberOfValueError) Error() string {
	read := "cannot read member " + e.member
	if e.from != "" {
		read += " of " + e.from
	}
	what := DescribeValue(e.value)
	switch e.value.Kind {
	case ValUndetermined:
		// What the model leaves open may hold objects, so it is not said to have no members.
		return read + ": the model does not determine the value it is read from"
	case ValString:
		what = "a String"
	case ValNull, ValConst, ValComplex, ValQuantity:
	default:
		what = "a value that is " + what
	}
	return read + ": " + what + " has no members"
}

// readFrom names the feature chain base spells as the source of a member read
// refused for a value, when the read itself knew no name for it.
func readFrom(err error, base ast.Node) error {
	var refused *memberOfValueError
	if !errors.As(err, &refused) || refused.from != "" {
		return err
	}
	switch base.(type) {
	case *ast.FeatureReference, *ast.FeatureChainExpr:
		refused.from = lower.ChainText(base)
	}
	return err
}

// chainMembersDeclared reports the first chain member nothing declares, so
// `wheels.nonexistent` is unresolved rather than unset when wheels has no value.
func (ec *EvalContext) chainMembersDeclared(base ast.Node, parts []ast.NameSegment) error {
	cur, ok := ec.chainBaseSymbol(base)
	if !ok {
		return nil
	}
	for _, part := range parts {
		next, ok := ec.ctx.declaredMember(cur, part.Text)
		if !ok {
			return fmt.Errorf("%w: %s has no member %s", ErrUnresolvedReference, cur.Name, part.Text)
		}
		cur = next
	}
	return nil
}

// chainBaseSymbol is the feature a chain's base names, when it names one, or
// the type a cast base (`x as T`) classifies its values by.
func (ec *EvalContext) chainBaseSymbol(base ast.Node) (*symbols.Symbol, bool) {
	if cast, ok := base.(*ast.OperatorExpr); ok && cast.Operator == ast.OpAs && cast.TypeRef != nil {
		return ec.resolveClassificationType(cast.TypeRef, ec.lowered(base).expr())
	}
	ref, ok := base.(*ast.FeatureReference)
	if !ok || ref.Name == nil || ec.ctx.model.resolver == nil {
		return nil, false
	}
	sym, ok := ec.ctx.resolveQualified(ec.scope, ref.Name)
	return sym, ok && sym != nil
}

// maskedChainMember is the static read's error for a segment naming a feature a redefinition
// removed from the namespace of the segment before it (KerML §7.3.4.5, §8.3.3.1.10), else nil.
func (ec *EvalContext) maskedChainMember(base ast.Node, parts []ast.NameSegment) error {
	cur, ok := ec.chainBaseSymbol(base)
	if !ok {
		return nil
	}
	for _, part := range parts {
		feat, masked := ec.ctx.shapeMember(cur, part.Text)
		if feat == nil {
			return nil
		}
		if masked {
			if redefiner := ec.ctx.redefiningMember(cur, part.Text); redefiner != nil {
				return fmt.Errorf("%w: %s has no member %s: %s redefines it", ErrUnresolvedReference, cur.Name, part.Text, ec.ctx.QualifiedName(redefiner))
			}
			return fmt.Errorf("%w: %s has no member %s: a redefinition removes it", ErrUnresolvedReference, cur.Name, part.Text)
		}
		cur = feat
	}
	return nil
}

// chainMemberValue reads the members parts name from value, through each object an intermediate
// member names, in order and flattened one level (KerML 1.0 §7.3.4.6); from names value's source.
func (ec *EvalContext) chainMemberValue(value Value, parts []ast.NameSegment, from string) (Value, error) {
	if len(parts) == 0 {
		if inst, ok := ec.ctx.instances[value.Instance]; ok && value.Kind == ValInstance {
			return ec.ctx.objectValue(inst)
		}
		return value, nil
	}
	if literal := value.EnumerationLiteral(); literal != nil {
		// A literal is an occurrence of its enumeration, so its own features are
		// read from the object that literal stands for, whatever scalar it equals.
		inst, err := ec.ctx.enumLiteralObject(literal)
		if err != nil {
			return Value{}, err
		}
		return ec.chainMemberValue(Value{Kind: ValInstance, Instance: inst.ID}, parts, from)
	}
	switch value.Kind {
	case ValSequence, ValSet:
		value, err := ec.ctx.heldInFull(value)
		if err != nil {
			return Value{}, err
		}
		return ec.chainOverElements(value, parts, from)
	case ValArray, ValVector, ValVectorQuantity, ValTensorQuantity, ValQuantity, ValMeasurementRef, ValCoordinateFrame, ValCoordinateTransformation:
		return ec.chainThroughStructured(value, parts, from)
	case ValInstance:
		// handled below
	case ValVariant:
		// A variant named with no selecting object stands for its value or an object of it.
		if value.Instance == 0 {
			stood, err := ec.variantStandsFor(value)
			if err != nil {
				return Value{}, err
			}
			if stood.Kind != ValVariant || stood.Instance != 0 {
				return ec.chainMemberValue(stood, parts, from)
			}
		}
	case ValMetaobject:
		// A metaobject answers its metaclass's features for the element it denotes.
		return ec.chainOwnFeature(value, parts)
	case ValUndetermined:
		return ec.chainThroughUndetermined(value, parts, from)
	default:
		if member := ec.chainMember(parts); member != nil {
			if held, ok, err := ec.bodyMemberValue(value, member); err != nil {
				return Value{}, err
			} else if ok {
				return ec.chainMemberValue(held, parts[1:], member.Name)
			}
		}
		if err := metadataOfAValue(value, parts); err != nil {
			return Value{}, err
		}
		return Value{}, &memberOfValueError{member: parts[0].Text, from: from, value: value}
	}

	return ec.chainObjectMember(value, parts, from)
}

// bodyMemberValue reads member from the `{ … }` value is, where the body declares it: a
// body's value is its Evaluation, whose features its members are (KerML 8.4.4.9.3).
func (ec *EvalContext) bodyMemberValue(value Value, member *symbols.Symbol) (Value, bool, error) {
	if value.Kind != valExpr || member == nil {
		return Value{}, false, nil
	}
	env := value.exprEnv(ec)
	scope := ec.ctx.model.loweredExpr(env.scope, value.expr()).entry.Within
	if scope == nil || scope == env.scope || member.OwnerScope != scope {
		return Value{}, false, nil
	}
	// The member's value is written in the body, whose names are not the ones being
	// resolved where the body is read from.
	within := *env
	within.scope = scope
	within.resolving = nil
	val, ok, err := within.referencedValue(member, member.Name, member.Name)
	// A member the body states no value for holds none, as an object's unvalued feature does.
	if _, unvalued := errors.AsType[*NoValueError](err); unvalued {
		return unsetFeatureValue(member.Name, ec.ctx.featureMultiplicity(member, nil), member), true, nil
	}
	return val, ok, err
}

// chainObjectMember continues a chain through a member of the object an instance or
// selected variant materialized: what the object is answers first, then its features.
func (ec *EvalContext) chainObjectMember(value Value, parts []ast.NameSegment, from string) (Value, error) {
	name, rest := parts[0].Text, parts[1:]
	// A selected variant is chained through the object it materialized.
	id, isObject := value.Object()
	if !isObject {
		if err := metadataOfAValue(value, parts); err != nil {
			return Value{}, err
		}
		return Value{}, &memberOfValueError{member: name, from: from, value: value}
	}
	inst, ok := ec.ctx.instances[id]
	if !ok {
		return Value{}, fmt.Errorf("instance ID %d not found for member %s", id, from)
	}
	// A frame, scale or transformation object answers its members from the value it is.
	if ref, isRef, err := ec.ctx.referenceValueOfObject(inst); isRef {
		if err != nil {
			return Value{}, err
		}
		return ec.chainMemberValue(ref, parts, from)
	}
	// A shaped Array object answers Array's features and their redefinitions from
	// the value; its other members stay the object's, whatever their names.
	if arr, isArray, err := ec.ctx.arrayOfObject(inst); isArray {
		if err != nil {
			return Value{}, err
		}
		if base, member, ok := ec.ctx.arrayFeatureNamed(inst.Type, name); ok {
			answer, err := ec.ctx.structuredMember(arr, base, member, inst.Type)
			if err != nil {
				return Value{}, err
			}
			return ec.chainMemberValue(answer, rest, name)
		}
	}
	// A clock's currentTime is the run's shared clock, which no feature value holds.
	if now, isClock, err := ec.ctx.clockMember(inst, name); isClock {
		if err != nil {
			return Value{}, err
		}
		return ec.chainMemberValue(now, rest, name)
	}
	// The segment reads the feature its name resolved to, which the object may
	// hold under the name of a feature redefining it (KerML 1.0 §7.3.4.5).
	if slot, ok := ec.ctx.featureSlot(inst, ec.chainMember(parts)); ok {
		name = slot
	}
	if run, ok := ec.ctx.runStoodFor(inst, ec.frames); ok {
		if fv := inst.FeatureValues[name]; fv != nil {
			ec.ctx.noteRead(inst, fv)
		}
		if val, ok, err := ec.runMember(run, inst, name, parts, false); ok {
			return val, err
		}
	}
	fvDecl, ok := inst.FeatureValues[name]
	if !ok {
		return ec.chainUnheldMember(inst, name, rest, from)
	}
	if len(rest) != 0 {
		if val, ok, err := ec.unheldRunsMember(inst, name, rest); ok {
			return val, err
		}
	}
	// A variant named through the variation feature it belongs to is the choice
	// itself, not a member of the variation's value.
	if fvDecl.Feature != nil {
		if val, ok, err := ec.chainThroughNamedVariant(fvDecl.Feature.Symbol, rest, inst.ID); ok {
			return val, err
		}
	}
	return ec.chainFeatureValue(inst, name, rest, from)
}

// runMember reads the chain parts, whose first member run holds under name, from run, reached through self;
// false where run gives that no value, which its object then answers as declared, unless it is unheld.
func (ec *EvalContext) runMember(run ownedRun, self *Instance, name string, parts []ast.NameSegment, unheld bool) (Value, bool, error) {
	if run.action != nil {
		if _, node, err := run.action.root.subaction(name, nil, false); node {
			if errors.Is(err, errNodeNotPerformed) {
				return Value{}, false, nil
			}
			val, err := ec.evalSubactionPath(run.action.root, parts)
			return val, true, err
		}
	}
	val, held, err := ec.runValue(run, name)
	vals := []Value{val}
	if err == nil && !held && (unheld || ec.givesSubsetter(run, name)) {
		vals, held, err = ec.unsetRunMember(run, self, name)
	}
	if err != nil || !held {
		return Value{}, err != nil, err
	}
	// Each value's own type says what it holds of the rest of the chain.
	var read []Value
	for _, val := range vals {
		val, err := ec.chainMemberValue(val, parts[1:], name)
		if err != nil || len(vals) == 1 {
			return val, true, err
		}
		read = append(read, elementsOf(val)...)
	}
	if _, open := undeterminedIn(read...); open {
		return undeterminedElements(read), true, nil
	}
	val, _, err = ec.ctx.answerSequence(read)
	return val, true, err
}

// runValue is the value run holds of its own under name; false where it holds none.
func (ec *EvalContext) runValue(run ownedRun, name string) (Value, bool, error) {
	data, key := run.dataFrame(name)
	val, held, err := data.read(ec.ctx, key)
	if unvalued, ok := errors.AsType[*NoValueError](err); ok && unvalued.Feature == key {
		return Value{}, false, nil
	}
	return val, held, err
}

// givesSubsetter reports whether run gives a value to a feature subsetting name, itself or through
// others outside within.
func (ec *EvalContext) givesSubsetter(run ownedRun, name string, within ...string) bool {
	return slices.ContainsFunc(ec.ctx.SubsettingFeatures(nil, run.feature.Feature.Symbol, name), func(feat EffectiveFeature) bool {
		_, held, err := ec.runValue(run, feat.Name)
		return held || err != nil || !slices.Contains(within, feat.Name) && ec.givesSubsetter(run, feat.Name, append(within, name)...)
	})
}

// unsetRunMember is the data feature name of run, reached through self, which nothing gives a value: one value, or the
// several unsetRunElements lists where one is open; false where name is no data feature.
func (ec *EvalContext) unsetRunMember(run ownedRun, self *Instance, name string) ([]Value, bool, error) {
	member, ok := ec.ctx.declaredMember(run.feature.Feature.Symbol, name)
	if !ok || !semantics.IsDataKind(member) || lower.StatesValue(member) {
		return nil, false, nil
	}
	held, err := ec.unsetRunElements(run, self, member, name)
	if err != nil {
		return nil, true, err
	}
	count := ec.ctx.featureMultiplicity(member, nil)
	switch _, open := undeterminedIn(held...); {
	case open || len(held) == 1 && mostOf(count) == 1:
		return held, true, nil
	case len(held) == 0 && semantics.IsBehaviorParameter(member): // A parameter nothing bound is unbound, not empty.
		return []Value{unsetFeatureValue(run.feature.Feature.Name+"."+name, count, member)}, true, nil
	case len(held) == 0:
		if typed, ok := ec.ctx.emptyOfSymbol(member); ok {
			return []Value{typed}, true, nil
		}
		return []Value{sequenceOf(nil)}, true, nil
	}
	val, _, err := ec.ctx.answerSequence(held)
	return []Value{val}, true, err
}

// unsetRunElements lists what the features subsetting member, the data feature name of run, hold, and the unset
// values it declares beside them; an unbound parameter that may be empty adds none. within are the features being read.
func (ec *EvalContext) unsetRunElements(run ownedRun, self *Instance, member *symbols.Symbol, name string, within ...string) ([]Value, error) {
	typ := run.feature.Feature.Symbol
	if slices.Contains(within, name) {
		return nil, fmt.Errorf("%w: %s.%s", ErrCyclicFeatureValue, typ.Name, name)
	}
	var held []Value
	for _, feat := range ec.ctx.SubsettingFeatures(nil, typ, name) {
		val, ok, err := ec.runValue(run, feat.Name)
		elems := elementsOf(val)
		if err == nil && !ok {
			elems = nil
			if sub, ok := ec.ctx.declaredMember(typ, feat.Name); ok && semantics.IsDataKind(sub) && !lower.StatesValue(sub) {
				elems, err = ec.unsetRunElements(run, self, sub, feat.Name, append(within, name)...)
			}
		}
		if err != nil {
			return nil, err
		}
		held = append(held, elems...)
	}
	count, beside := ec.ctx.featureMultiplicity(member, nil), fewestOf(countOfAll(held))
	// Values of an open count are among those an exact count leaves unset, not beside them.
	if exact, ok := count.Exactly(); ok && beside <= exact {
		held = slices.DeleteFunc(held, func(elem Value) bool { _, fixed := countOf(elem).Exactly(); return !fixed })
		beside = fewestOf(countOfAll(held))
	}
	if short := fewestOf(count) - beside; short > 0 {
		if _, exact := count.Exactly(); exact || !ec.modelReads(self) {
			count = semantics.CountRange(short)
		} else if count.Lower.Value = short; !count.Upper.Infinite {
			count.Upper.Value -= beside
		}
		held = append(held, unsetFeatureValue(run.feature.Feature.Name+"."+name, count, member))
	}
	return held, nil
}

// unheldRunsMember reads the chain parts from what self holds under name: its objects, then each
// of its unheldRuns in begin order; false where there are none, or none holds the first member.
func (ec *EvalContext) unheldRunsMember(self *Instance, name string, parts []ast.NameSegment) (Value, bool, error) {
	if !ec.ctx.keepsRuns(self, self.FeatureValues[name]) {
		return Value{}, false, nil
	}
	fv, open, err := ec.memberFeatureValue(self, name)
	if err != nil {
		return Value{}, true, err
	}
	held := heldBesideRuns(fv, open)
	var ran []Value
	answered := false
	for _, run := range ec.unheldRuns(self, fv, held) {
		val, ok, err := ec.runMember(run, self, parts[0].Text, parts, true)
		if err != nil {
			return Value{}, true, err
		}
		if ok {
			answered = true
			ran = append(ran, val)
		}
	}
	if !answered {
		return Value{}, false, nil
	}
	ec.ctx.noteRead(self, fv)
	if fv.Feature.Scalar() {
		return ran[0], true, nil
	}
	var collected, certain []Value
	var counts []semantics.Range
	for _, elem := range held {
		val, err := ec.chainMemberValue(elem, parts, name)
		if err != nil {
			return Value{}, true, err
		}
		counts = append(counts, countOfAll(elementsOf(val)))
		collected = append(collected, elementsOf(val)...)
		if ec.ctx.standsForRun(elem) {
			certain = append(certain, knownElementsOf(val)...)
		}
	}
	answers := len(collected)
	for _, val := range ran {
		collected = append(collected, elementsOf(val)...)
		certain = append(certain, knownElementsOf(val)...)
	}
	if fillsFeature(fv, held) {
		count := countPerformed(counts, len(ran), countOfAll(collected[answers:]))
		return Value{Kind: ValUndetermined, ref: &Undetermined{
			reason: name + " holds a run no object stands for", count: count, known: certain, causes: unsetsAmong(collected...),
		}}, true, nil
	}
	if _, open := undeterminedIn(collected...); open {
		return undeterminedElements(collected), true, nil
	}
	val, _, err := ec.ctx.answerSequence(collected)
	return val, true, err
}

// chainThroughStructured continues a chain through an array, vector, quantity or frame
// value: its own features answer from the value, the rest from the object it was read from.
func (ec *EvalContext) chainThroughStructured(value Value, parts []ast.NameSegment, from string) (Value, error) {
	inst, ok := ec.ctx.structuredObject(value)
	if !ok || !(isStructuredValue(&value) || value.Kind == ValQuantity) {
		return ec.chainOwnFeature(value, parts)
	}
	// A scalar quantity answers its own features (`num`, `mRef`) as the value it
	// is; its object answers the members a specialization adds.
	if value.Kind == ValQuantity {
		name := parts[0].Text
		member := ec.chainMember(parts)
		if member == nil {
			member, _ = ec.ctx.declaredMember(inst.Type, name)
		}
		if num := ec.ctx.librarySymbol(tensorQuantityTypeFQN + "::num"); member != nil && num != nil &&
			(member == num || slices.Contains(ec.ctx.redefinedFeatures(member, inst.Type), num)) {
			answer := Value{Kind: ValConst, Const: value.Quantity().Num}
			upper := ec.ctx.featureMultiplicity(member, inst.Type).Upper
			if name != vectorQuantityNumFeature && (!upper.Known || upper.Infinite || upper.Value != 1) {
				seq, _, err := ec.ctx.answerSequence([]Value{answer})
				if err != nil {
					return Value{}, err
				}
				answer = seq
			}
			return ec.chainMemberValue(answer, parts[1:], name)
		}
		if member == nil || name != vectorQuantityNumFeature {
			if answer, ok, err := ec.ctx.quantityFeature(value, name); ok && err == nil {
				return ec.chainMemberValue(answer, parts[1:], name)
			}
		}
	}
	return ec.chainObjectMember(Value{Kind: ValInstance, Instance: inst.ID}, parts, from)
}

// chainUnheldMember continues a chain through a member no feature value holds: a calc
// usage's run, a derived Kernel collection, a holder-governed default or a Kernel member.
func (ec *EvalContext) chainUnheldMember(inst *Instance, name string, rest []ast.NameSegment, from string) (Value, error) {
	// A calc usage is an evaluation rather than a feature value, so its outputs are
	// read from a run of it against this object.
	if sym, found := ec.ctx.model.semantics.LookupMember(inst.Type, name); found && lower.IsCalcUsageSymbol(sym) {
		return ec.calcUsageMemberValue(sym, inst, rest)
	}
	if ec.ctx.derivesKernelCollection(inst, name) {
		return ec.chainFeatureValue(inst, name, rest, from)
	}
	// A member the shape leaves out, which the default the holder governs over
	// states; else a Kernel member.
	val, answered, err := ec.ctx.holderDefaultMember(inst, name)
	if !answered {
		val, answered, err = ec.kernelMemberValue(inst, name, from)
	}
	if answered {
		if err != nil {
			return Value{}, err
		}
		return ec.chainMemberValue(val, rest, name)
	}
	return Value{}, fmt.Errorf("%w: member %s not found in instance", ErrNoSuchFeature, name)
}

// chainFeatureValue continues a chain through the named feature value of inst.
func (ec *EvalContext) chainFeatureValue(inst *Instance, name string, rest []ast.NameSegment, from string) (Value, error) {
	if sym, ok := ec.enactedConstraint(inst, name); ok {
		// The constraint's own members read through it as any usage's do; the
		// usage itself, or its `result`, is the predicate evaluated on the object.
		if member, tail := constraintMemberSegment(rest); member != "" {
			val, found, err := ec.constraintMemberValue(inst, sym, member)
			if !found {
				return Value{}, fmt.Errorf("%w: constraint %s has no member %s", ErrNoSuchFeature, name, member)
			}
			if err != nil {
				return Value{}, err
			}
			return ec.chainMemberValue(val, tail, member)
		}
		val, err := ec.constraintUsageRead(inst, sym)
		if err != nil {
			return Value{}, err
		}
		return ec.chainMemberValue(val, constraintResultTail(rest), name)
	}
	// Read through the feature value so a derived or composite member is materialized
	// on demand rather than read as an empty feature value.
	fv, open, err := ec.memberFeatureValue(inst, name)
	if err != nil {
		return Value{}, err
	}
	// An object read through the model holds, for a feature whose count the model
	// leaves open, no fixed sequence of values.
	if val, ok := ec.openFeatureRead(inst, fv, open, from, name); ok {
		return ec.chainMemberValue(val, rest, name)
	}
	member, err := ec.ctx.readFeatureValue(fv, name)
	if err != nil {
		return Value{}, err
	}
	return ec.chainMemberValue(member, rest, name)
}

// chainOwnFeature continues a chain through a feature the value answers from
// itself rather than from an object it names.
func (ec *EvalContext) chainOwnFeature(value Value, parts []ast.NameSegment) (Value, error) {
	member, err := ec.ownFeature(value, parts[0].Text)
	if err != nil {
		return Value{}, err
	}
	return ec.chainMemberValue(member, parts[1:], parts[0].Text)
}

// chainOverElements reads the rest of a chain from every element of a
// multi-valued member, concatenating the values each contributes.
func (ec *EvalContext) chainOverElements(value Value, parts []ast.NameSegment, from string) (Value, error) {
	var collected, reads []Value
	elements := elementsOf(value)
	for _, elem := range elements {
		val, err := ec.chainMemberValue(elem, parts, from)
		if err != nil {
			return Value{}, err
		}
		// Required members not yet made stay unlisted: one element's are handed on as they are held,
		// and several elements' are charged before they are listed.
		if tail := requiredTail(val); tail != nil {
			if len(elements) == 1 {
				return val, nil
			}
			if err := ec.ctx.chargeElements(int64(tail.Size())); err != nil {
				return Value{}, err
			}
			collected = append(collected, tail.Elements()...)
			reads = append(reads, val)
			continue
		}
		contributed := elementsOf(val)
		if err := ec.ctx.chargeElements(int64(len(contributed))); err != nil {
			return Value{}, err
		}
		collected = append(collected, contributed...)
		reads = append(reads, val)
	}
	// A member some element leaves undetermined is undetermined over all of them.
	if _, open := undeterminedIn(reads...); open {
		return undeterminedElements(reads), nil
	}
	if len(collected) == 0 {
		if unit, ok := elementUnitOf(reads...); ok {
			return newEmptySequenceOf(unit), nil
		}
	}
	return sequenceOf(collected), nil
}

// selectedFeature is the feature whose values an expression reads without computing with them: the
// one a name denotes, a chain's last member names, or `#` selects one value of (KerML 7.3.4.6).
func (ctx *Context) selectedFeature(at *lower.ExprEntry) (*symbols.Symbol, bool) {
	if at == nil {
		return nil, false
	}
	switch at.Kind {
	case program.ExprRef:
		return at.Ref.Sym, at.Ref.Sym != nil
	case program.ExprIndex:
		if at.Bracket || len(at.Operands) == 0 {
			return nil, false
		}
		return ctx.selectedFeature(at.Operands[0])
	case program.ExprChain:
		if len(at.Operands) == 0 {
			return nil, false
		}
		cur, ok := ctx.selectedFeature(at.Operands[0])
		for _, member := range at.Chain {
			if !ok || cur == nil {
				return nil, false
			}
			cur, ok = ctx.declaredMember(cur, member.Name)
		}
		return cur, ok && cur != nil
	}
	return nil, false
}
