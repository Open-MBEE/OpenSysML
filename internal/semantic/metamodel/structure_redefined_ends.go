package metamodel

// structureRedefinedEnds derives Association::associationEnd, ConnectionDefinition::connectionEnd and
// InterfaceDefinition::interfaceEnd, each redefining Type::endFeature (KerML 8.3.4.4.2, SysML 8.3.13.3, 8.3.14.2).
func (e *Evaluator) structureRedefinedEnds(element Element, class, name, kind string) (Value, bool, bool) {
	ends, ok := e.Property(element, "Type", "endFeature")
	if !ok || ends.Kind != SequenceValue {
		e.recordUnsupportedReason(element, class, name, Reason{Category: ReasonDependsOnUnsupported, Dependency: "Type::endFeature"})
		return Value{}, true, false
	}
	return e.structureValuesOfKind(element, class, name, kind, ends)
}

// structureEnumeratedValues derives EnumerationDefinition::enumeratedValue, which redefines Definition::variant (SysML 8.3.8.2).
func (e *Evaluator) structureEnumeratedValues(element Element) (Value, bool, bool) {
	class, name := "EnumerationDefinition", "enumeratedValue"
	variants, ok := e.Property(element, "Definition", "variant")
	if !ok || variants.Kind != SequenceValue {
		e.recordUnsupportedReason(element, class, name, Reason{Category: ReasonDependsOnUnsupported, Dependency: "Definition::variant"})
		return Value{}, true, false
	}
	return e.structureValuesOfKind(element, class, name, "EnumerationUsage", variants)
}

// structureValuesOfKind answers values when each is an element of metaclass kind, the type the redefining property narrows to.
func (e *Evaluator) structureValuesOfKind(element Element, class, name, kind string, values Value) (Value, bool, bool) {
	for _, value := range values.Values {
		matches, known := false, value.Kind == ElementValue
		if known {
			matches, known = e.isMetaclass(value.Element, kind)
		}
		if !known {
			e.recordUnsupportedReason(element, class, name, Reason{
				Category: ReasonUnrepresentedElement,
				Detail:   class + "::" + name + " value has no represented metaclass",
			})
			return Value{}, true, false
		}
		if !matches {
			e.recordUnsupportedReason(element, class, name, Reason{
				Category: ReasonNotApplicable,
				Detail:   class + "::" + name + " holds an element that is not a " + kind,
			})
			return Value{}, true, false
		}
	}
	return values, true, true
}
