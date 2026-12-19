package metamodel

// associationPrefix qualifies an Association property in an unsupported reason.
const associationPrefix = "Association::"

// structureAssociationTypes derives Association::relatedType (the end types in end order),
// sourceType (the first) and targetType (the distinct rest), KerML 8.3.4.4.2.
func (e *Evaluator) structureAssociationTypes(element Element, name string) (Value, bool, bool) {
	unsupported := func(reason Reason) (Value, bool, bool) {
		e.recordUnsupportedReason(element, "Association", name, reason)
		return Value{}, true, false
	}
	association, known := e.isMetaclass(element, "Association")
	if !known {
		return unsupported(Reason{Category: ReasonMissingStructure, Detail: associationPrefix + name + " metaclass is unavailable"})
	}
	if !association {
		return unsupported(Reason{Category: ReasonNotApplicable, Detail: associationPrefix + name + " is read on an element that is not an Association"})
	}
	// associationEnd redefines Type::endFeature (KerML 8.3.4.4.2).
	ends, ok := e.Property(element, "Type", "endFeature")
	if !ok || ends.Kind != SequenceValue {
		return unsupported(Reason{Category: ReasonDependsOnUnsupported, Dependency: "Type::endFeature"})
	}
	var related []Value
	for _, end := range ends.Values {
		if end.Kind != ElementValue {
			return unsupported(Reason{
				Category: ReasonUnrepresentedElement,
				Detail:   associationPrefix + name + " end feature is not represented as an Element",
			})
		}
		types, ok := e.Property(end.Element, "Feature", "type")
		if !ok || types.Kind != SequenceValue {
			return unsupported(Reason{Category: ReasonDependsOnUnsupported, Dependency: "Feature::type"})
		}
		related = append(related, types.Values...)
	}
	switch name {
	case "sourceType":
		if len(related) == 0 {
			return nullValue(), true, true
		}
		return related[0], true, true
	case "targetType":
		if len(related) < 2 {
			return sequence(), true, true
		}
		var targets []Value
		for _, candidate := range related[1:] {
			if candidate.Kind != ElementValue {
				return unsupported(Reason{
					Category: ReasonUnrepresentedElement,
					Detail:   "Association::targetType related type is not represented as an Element",
				})
			}
			repeated := false
			for _, target := range targets {
				if sameStructureElement(target.Element, candidate.Element, e.options.Structure) {
					repeated = true
					break
				}
			}
			if !repeated {
				targets = append(targets, candidate)
			}
		}
		return sequence(targets...), true, true
	default:
		return sequence(related...), true, true
	}
}

// structureConstructorArguments derives ConstructorExpression::argument: its result's owned
// feature values, in the order of the instantiatedType features they redefine (KerML 8.3.4.8.3).
func (e *Evaluator) structureConstructorArguments(element Element) (Value, bool, bool) {
	unsupported := func(reason Reason) (Value, bool, bool) {
		e.recordUnsupportedReason(element, "ConstructorExpression", "argument", reason)
		return Value{}, true, false
	}
	constructor, known := e.isMetaclass(element, "ConstructorExpression")
	if !known {
		return unsupported(Reason{Category: ReasonMissingStructure, Detail: "ConstructorExpression::argument metaclass is unavailable"})
	}
	if !constructor {
		return unsupported(Reason{
			Category: ReasonNotApplicable,
			Detail:   "ConstructorExpression::argument is read on an element that is not a ConstructorExpression",
		})
	}
	arguments, ok := e.Property(element, "InstantiationExpression", "argument")
	if !ok {
		return unsupported(Reason{Category: ReasonDependsOnUnsupported, Dependency: "InstantiationExpression::argument"})
	}
	return arguments, true, true
}

// structureLiteralModelLevelEvaluable derives LiteralExpression::isModelLevelEvaluable, which is
// always true (KerML 8.3.4.8.10 deriveLiteralExpressionIsModelLevelEvaluable).
func (e *Evaluator) structureLiteralModelLevelEvaluable(element Element) (Value, bool, bool) {
	literal, known := e.isMetaclass(element, "LiteralExpression")
	if !known || !literal {
		reason := Reason{Category: ReasonMissingStructure, Detail: "LiteralExpression::isModelLevelEvaluable metaclass is unavailable"}
		if known {
			reason = Reason{
				Category: ReasonNotApplicable,
				Detail:   "LiteralExpression::isModelLevelEvaluable is read on an element that is not a LiteralExpression",
			}
		}
		e.recordUnsupportedReason(element, "LiteralExpression", "isModelLevelEvaluable", reason)
		return Value{}, true, false
	}
	return booleanValue(true), true, true
}
