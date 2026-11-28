package metamodel

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// structureExpressionModelLevelEvaluable derives Expression::isModelLevelEvaluable as
// modelLevelEvaluable(Set{}) over the element's structure (KerML 8.3.4.7.3).
func (e *Evaluator) structureExpressionModelLevelEvaluable(element Element) (Value, bool, bool) {
	evaluable, ok := e.structureModelLevelEvaluable(element, &modelLevelWalk{visited: map[ElementKey]*modelLevelFrame{}, read: map[ElementKey]modelLevelRead{}})
	if !ok {
		e.recordUnsupportedReason(element, "Expression", "isModelLevelEvaluable", Reason{
			Category: ReasonIncompleteStructure,
			Detail:   "Expression::isModelLevelEvaluable reads an argument, referent, function or parameter the structure does not settle",
		})
		return Value{}, true, false
	}
	return booleanValue(evaluable), true, true
}

// structureFunctionModelLevelEvaluable derives Function::isModelLevelEvaluable: true for the
// Kernel Function Library functions a model-level evaluation may call (KerML 8.3.4.7.4).
func (e *Evaluator) structureFunctionModelLevelEvaluable(element Element) (Value, bool, bool) {
	// A library function is read through its symbol, as the expressions that call it hold it.
	if symbol := element.Symbol; symbol != nil && e.model != nil && e.resolver != nil &&
		e.resolver.Index() != nil && e.resolver.Index().Library(symbol) {
		return booleanValue(semantics.ModelLevelFunction(e.model.QualifiedNameOf(symbol))), true, true
	}
	library, ok := e.Property(element, "Element", "isLibraryElement")
	if !ok || library.Kind != BooleanValue {
		return Value{}, true, false
	}
	if !library.Boolean {
		return booleanValue(false), true, true
	}
	name, ok := e.Property(element, "Element", "qualifiedName")
	if !ok || name.Kind != StringValue {
		return Value{}, true, false
	}
	return booleanValue(semantics.ModelLevelFunction(name.String)), true, true
}

// modelLevelWalk is one evaluation of modelLevelEvaluable: the referents on the current path,
// innermost last, and the answers of this walk that hold only while part of that path stands.
type modelLevelWalk struct {
	visited map[ElementKey]*modelLevelFrame
	path    []*modelLevelFrame
	read    map[ElementKey]modelLevelRead
}

// modelLevelFrame is one referent on the path: the outer frames its answer was cut short at,
// and the referents under it that were cut short at this frame.
type modelLevelFrame struct {
	key     ElementKey
	cuts    map[*modelLevelFrame]bool
	members map[ElementKey]bool
}

// modelLevelRead is a referent's answer that holds while every frame in cuts is on the path.
type modelLevelRead struct {
	evaluable, ok bool
	cuts          []*modelLevelFrame
}

// modelLevelRoot is the answer of a referent that cycles end at, read with none of the
// referents on those cycles on the path.
type modelLevelRoot struct {
	evaluable bool
	members   []ElementKey
}

// cut records that the answer of the innermost referent depends on frame being on the path.
func (walk *modelLevelWalk) cut(frame *modelLevelFrame) {
	if len(walk.path) != 0 {
		walk.path[len(walk.path)-1].cuts[frame] = true
	}
}

// structureModelLevelEvaluable is Expression::modelLevelEvaluable(visited) and its
// redefinitions; it reports false when a value the operation reads is not settled.
func (e *Evaluator) structureModelLevelEvaluable(expression Element, walk *modelLevelWalk) (evaluable, ok bool) {
	is := func(metaclass string) bool {
		matches, known := e.isMetaclass(expression, metaclass)
		ok = ok && known
		return matches
	}
	ok = true
	switch {
	case is("LiteralExpression"), is("NullExpression"), is("MetadataAccessExpression"):
		return true, ok
	// SysML 8.3.19.3 CalculationUsage and 8.3.20.4 ConstraintUsage redefine the operation as false.
	case is("CalculationUsage"), is("ConstraintUsage"):
		return false, ok
	case is("FeatureReferenceExpression"):
		if !ok {
			return false, false
		}
		return e.structureReferenceModelLevelEvaluable(expression, walk)
	case is("ConstructorExpression"):
		if !ok {
			return false, false
		}
		return e.structureArgumentsModelLevelEvaluable(expression, walk)
	case is("InvocationExpression"):
		if !ok {
			return false, false
		}
		evaluable, ok = e.structureArgumentsModelLevelEvaluable(expression, walk)
		if !ok || !evaluable {
			return false, ok
		}
		function, ok := e.Property(expression, "Expression", "function")
		if !ok || function.Kind != ElementValue {
			return false, false
		}
		// Read directly: the structure does not hold a library function for Property to dispatch on.
		functionEvaluable, _, ok := e.structureFunctionModelLevelEvaluable(function.Element)
		if !ok || functionEvaluable.Kind != BooleanValue {
			return false, false
		}
		return functionEvaluable.Boolean, true
	}
	if !ok {
		return false, false
	}
	return e.structureBodyModelLevelEvaluable(expression, walk)
}

func (e *Evaluator) structureArgumentsModelLevelEvaluable(expression Element, walk *modelLevelWalk) (evaluable, ok bool) {
	arguments, ok := e.Property(expression, "InstantiationExpression", "argument")
	if !ok || arguments.Kind != SequenceValue {
		return false, false
	}
	for _, argument := range arguments.Values {
		if argument.Kind != ElementValue {
			return false, false
		}
		if evaluable, ok := e.structureModelLevelEvaluable(argument.Element, walk); !ok || !evaluable {
			return false, ok
		}
	}
	return true, true
}

// structureReferenceModelLevelEvaluable is FeatureReferenceExpression::modelLevelEvaluable (KerML 8.3.4.8.5).
func (e *Evaluator) structureReferenceModelLevelEvaluable(expression Element, walk *modelLevelWalk) (evaluable, ok bool) {
	referent, ok := e.Property(expression, "FeatureReferenceExpression", "referent")
	if !ok || referent.Kind != ElementValue {
		return false, false
	}
	feature := referent.Element
	self, ok := e.structureConformsToSelf(feature, map[ElementKey]bool{})
	if !ok {
		return false, false
	}
	key := e.structureFeatureKey(feature)
	if self {
		return true, true
	}
	if on := walk.visited[key]; on != nil {
		walk.cut(on)
		return false, true
	}
	e.mu.RLock()
	evaluable, settled := e.modelLevelSettled[key]
	root, rooted := e.modelLevelRooted[key]
	e.mu.RUnlock()
	if settled {
		return evaluable, true
	}
	if rooted && !walk.anyVisited(root.members) {
		return root.evaluable, true
	}
	if read, again := walk.read[key]; again && walk.stands(read.cuts) {
		for _, frame := range read.cuts {
			walk.cut(frame)
		}
		return read.evaluable, read.ok
	}
	frame := &modelLevelFrame{key: key, cuts: map[*modelLevelFrame]bool{}, members: map[ElementKey]bool{}}
	walk.visited[key] = frame
	walk.path = append(walk.path, frame)
	evaluable, ok = e.structureReferentModelLevelEvaluable(feature, walk)
	walk.path = walk.path[:len(walk.path)-1]
	delete(walk.visited, key)
	// A cut at this referent itself ends here; a cut at an outer one makes this one part of its cycle.
	delete(frame.cuts, frame)
	cuts := make([]*modelLevelFrame, 0, len(frame.cuts))
	for outer := range frame.cuts {
		outer.members[key] = true
		walk.cut(outer)
		cuts = append(cuts, outer)
	}
	// An answer cut at no outer referent holds wherever the cycles ending here are off the
	// path, so the evaluator keeps it; any other holds while the referents it was cut at stand.
	if len(cuts) != 0 || !ok || rooted {
		walk.read[key] = modelLevelRead{evaluable: evaluable, ok: ok, cuts: cuts}
		return evaluable, ok
	}
	e.mu.Lock()
	if len(frame.members) == 0 {
		e.modelLevelSettled[key] = evaluable
	} else {
		members := make([]ElementKey, 0, len(frame.members))
		for member := range frame.members {
			members = append(members, member)
		}
		e.modelLevelRooted[key] = modelLevelRoot{evaluable: evaluable, members: members}
	}
	e.mu.Unlock()
	return evaluable, ok
}

// anyVisited reports whether one of keys is on the path.
func (walk *modelLevelWalk) anyVisited(keys []ElementKey) bool {
	for _, key := range keys {
		if walk.visited[key] != nil {
			return true
		}
	}
	return false
}

// stands reports whether every one of frames is still on the path.
func (walk *modelLevelWalk) stands(frames []*modelLevelFrame) bool {
	for _, frame := range frames {
		if walk.visited[frame.key] != frame {
			return false
		}
	}
	return true
}

// structureReferentModelLevelEvaluable is the part of that operation that reads the referent.
func (e *Evaluator) structureReferentModelLevelEvaluable(feature Element, walk *modelLevelWalk) (evaluable, ok bool) {
	isExpression, known := e.isMetaclass(feature, "Expression")
	if !known {
		return false, false
	}
	if isExpression {
		if evaluable, ok := e.structureModelLevelEvaluable(feature, walk); !ok || evaluable {
			return evaluable, ok
		}
	}
	owningType, ok := e.Property(feature, "Feature", "owningType")
	if !ok {
		return false, false
	}
	if owningType.Kind == ElementValue {
		for _, metaclass := range []string{"Metaclass", "MetadataFeature"} {
			matches, known := e.isMetaclass(owningType.Element, metaclass)
			if !known {
				return false, false
			}
			if matches {
				return true, true
			}
		}
	}
	featuringTypes, ok := e.Property(feature, "Feature", "featuringType")
	if !ok || featuringTypes.Kind != SequenceValue {
		return false, false
	}
	if len(featuringTypes.Values) != 0 {
		return false, true
	}
	values, ok := e.structureFeatureValueExpressions(feature)
	if !ok {
		return false, false
	}
	for _, value := range values {
		if value.Kind != ElementValue {
			return false, false
		}
		if evaluable, ok := e.structureModelLevelEvaluable(value.Element, walk); !ok || !evaluable {
			return false, ok
		}
	}
	return true, true
}

// structureConformsToSelf reports whether feature is, or specializes, Base::Anything::self.
// A library element is read through its symbol, whose supertypes the structure does not hold.
func (e *Evaluator) structureConformsToSelf(feature Element, visited map[ElementKey]bool) (conforms, ok bool) {
	if symbol := e.structureElementSymbol(feature); symbol != nil {
		self := e.librarySymbol("Base::Anything::self")
		return self != nil && e.model != nil && e.model.Conforms(symbol, self), true
	}
	key := e.structureFeatureKey(feature)
	if visited[key] {
		return false, true
	}
	visited[key] = true
	generals, ok := e.structureSpecializedGeneralTypes(feature)
	if !ok {
		return false, false
	}
	for _, general := range generals {
		if conforms, ok := e.structureConformsToSelf(general, visited); !ok || conforms {
			return conforms, ok
		}
	}
	return false, true
}

// structureBodyModelLevelEvaluable is Expression::modelLevelEvaluable for an Expression no
// redefinition covers: no stated specialization, and only bare in or result parameters and
// a model-level evaluable result Expression as owned features (KerML 8.3.4.7.3).
func (e *Evaluator) structureBodyModelLevelEvaluable(expression Element, walk *modelLevelWalk) (evaluable, ok bool) {
	specializations, handled, ok := e.structureOwnedFilter(expression, "Specialization", false)
	if !handled || !ok {
		return false, false
	}
	for _, specialization := range specializations.Values {
		if specialization.Kind != ElementValue {
			return false, false
		}
		implied, ok := e.options.Structure.Attribute(specialization.Element, "isImplied")
		if !ok || implied.Kind != BooleanValue {
			return false, false
		}
		if !implied.Boolean {
			return false, true
		}
	}
	result, handled, ok := e.structureResultFeatures(expression, "Expression", "result")
	if !handled || !ok {
		return false, false
	}
	memberships, handled, ok := e.structureOwnedFilter(expression, "FeatureMembership", true)
	if !handled || !ok {
		return false, false
	}
	for _, membership := range memberships.Values {
		if membership.Kind != MembershipValue {
			return false, false
		}
		handle := MembershipElement(membership.Membership)
		resultExpression, known := e.isMetaclass(handle, "ResultExpressionMembership")
		if !known {
			return false, false
		}
		members, ok := e.structureMembershipMembers(handle)
		if !ok {
			return false, false
		}
		for _, feature := range members {
			if resultExpression {
				if evaluable, ok := e.structureModelLevelEvaluable(feature, walk); !ok || !evaluable {
					return false, ok
				}
				continue
			}
			if bare, ok := e.structureBareParameter(expression, feature, result); !ok || !bare {
				return false, ok
			}
		}
	}
	return true, true
}

// structureBareParameter reports whether feature is an in parameter or the result of
// expression, with neither an owned feature nor a FeatureValue.
func (e *Evaluator) structureBareParameter(expression, feature Element, result Value) (bare, ok bool) {
	isResult := result.Kind == ElementValue && sameStructureElement(feature, result.Element, e.options.Structure)
	if !isResult {
		direction, known := e.structureEffectiveDirection(expression, feature)
		if !known || direction != ast.DirIn {
			return false, true
		}
	}
	owned, handled, ok := e.structureOwnedFeatures(feature)
	if !handled || !ok {
		return false, false
	}
	values, ok := e.structureFeatureValueExpressions(feature)
	if !ok {
		return false, false
	}
	return len(owned.Values) == 0 && len(values) == 0, true
}
