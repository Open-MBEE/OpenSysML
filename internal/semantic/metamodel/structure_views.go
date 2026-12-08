package metamodel

// structureViewProperty derives the properties ViewDefinition and ViewUsage declare
// (SysML 8.3.26.7 and 8.3.26.11).
func (e *Evaluator) structureViewProperty(element Element, class, name string) (Value, bool, bool) {
	switch name {
	case "view":
		if class == "ViewDefinition" {
			return e.structureFilteredEffectiveFeatures(element, "ViewUsage")
		}
	case "viewCondition":
		return e.structureFilterConditions(element)
	case "viewRendering":
		return e.structureViewRendering(element)
	case "satisfiedViewpoint":
		return e.structureSatisfiedViewpoints(element)
	case "exposedElement":
		if class == "ViewUsage" {
			return e.structureExposedElements(element)
		}
	}
	return Value{}, false, false
}

// structureViewRendering is the referencedRendering of the first ViewRenderingMembership
// among the featureMemberships of a view, else null (deriveViewDefinitionViewRendering,
// deriveViewUsageViewRendering).
func (e *Evaluator) structureViewRendering(element Element) (Value, bool, bool) {
	memberships, handled, ok := e.structureEffectiveFeatureMemberships(element)
	if !handled || !ok {
		return Value{}, true, false
	}
	for _, value := range memberships.Values {
		if value.Kind != MembershipValue {
			return Value{}, true, false
		}
		membership := MembershipElement(value.Membership)
		matches, known := e.isMetaclass(membership, "ViewRenderingMembership")
		if !known {
			return Value{}, true, false
		}
		if matches {
			return e.structureProperty(membership, "ViewRenderingMembership", "referencedRendering")
		}
	}
	return nullValue(), true, true
}

// structureSatisfiedViewpoints selects the composite ViewpointUsages among the owned
// features of a view (deriveViewDefinitionSatisfiedViewpoint, deriveViewUsageSatisfiedViewpoint).
func (e *Evaluator) structureSatisfiedViewpoints(element Element) (Value, bool, bool) {
	features, handled, ok := e.structureOwnedFeatures(element)
	if !handled || !ok {
		return Value{}, true, false
	}
	var values []Value
	for _, feature := range features.Values {
		if feature.Kind != ElementValue {
			return Value{}, true, false
		}
		matches, known := e.isMetaclass(feature.Element, "ViewpointUsage")
		if !known {
			return Value{}, true, false
		}
		if !matches {
			continue
		}
		composite, handled, ok := e.structureUsageComposite(feature.Element)
		if !handled || !ok {
			return Value{}, true, false
		}
		if composite {
			values = append(values, feature)
		}
	}
	return sequence(values...), true, true
}

// structureExposedElements is ViewUsage::exposedElement: the members the Expose
// relationships of the view import that meet every owned and inherited viewCondition
// (SysML 8.3.26.11 deriveViewUsageExposedElement and includeAsExposed).
func (e *Evaluator) structureExposedElements(element Element) (Value, bool, bool) {
	imports, handled, ok := e.structureOwnedFilter(element, "Expose", false)
	if !handled || !ok {
		return Value{}, true, false
	}
	if len(imports.Values) == 0 {
		return sequence(), true, true
	}
	conditions, ok := e.structureViewConditions(element)
	if !ok {
		return Value{}, true, false
	}
	var values []Value
	for _, expose := range imports.Values {
		if expose.Kind != ElementValue {
			return Value{}, true, false
		}
		memberships, ok := e.structureImportMemberships(expose.Element, newImportWalk())
		if !ok {
			return Value{}, true, false
		}
		for _, membership := range memberships {
			if membership.Kind != MembershipValue {
				return Value{}, true, false
			}
			member, ok := e.importedMember(membership.Membership)
			if !ok {
				return Value{}, true, false
			}
			included, ok := e.structureIncludeAsMember(member, conditions)
			if !ok {
				e.recordUnsupportedReason(element, "ViewUsage", "exposedElement", Reason{
					Category: ReasonIncompleteStructure,
					Detail:   "ViewUsage::viewCondition is not evaluable over the structure",
				})
				return Value{}, true, false
			}
			if included {
				values = append(values, elementValue(member))
			}
		}
	}
	return uniqueStructureValueSequence(values, e.options.Structure), true, true
}

// structureViewConditions lists the conditions of the owned and inherited
// ElementFilterMemberships of a view.
func (e *Evaluator) structureViewConditions(element Element) ([]Element, bool) {
	memberships, handled, ok := e.structureNamespaceMemberships(element)
	if !handled || !ok {
		return nil, false
	}
	var conditions []Element
	for _, value := range memberships.Values {
		if value.Kind != MembershipValue {
			return nil, false
		}
		membership := MembershipElement(value.Membership)
		matches, known := e.isMetaclass(membership, "ElementFilterMembership")
		if !known {
			return nil, false
		}
		if !matches {
			continue
		}
		members, ok := e.structureMembershipMembers(membership)
		if !ok || len(members) != 1 {
			return nil, false
		}
		conditions = append(conditions, members[0])
	}
	return conditions, true
}

// structureViewpointStakeholders lists the stakeholder parameters of the framed
// concerns of a viewpoint (deriveViewpointDefinitionViewpointStakeholder,
// deriveViewpointUsageViewpointStakeholder).
func (e *Evaluator) structureViewpointStakeholders(element Element) (Value, bool, bool) {
	concerns, handled, ok := e.structureRequirementProperty(element, "framedConcern")
	if !handled || !ok {
		return Value{}, true, false
	}
	var values []Value
	for _, concern := range concerns.Values {
		if concern.Kind != ElementValue {
			return Value{}, true, false
		}
		stakeholders, handled, ok := e.structureRequirementProperty(concern.Element, "stakeholderParameter")
		if !handled || !ok {
			return Value{}, true, false
		}
		values = append(values, stakeholders.Values...)
	}
	return sequence(values...), true, true
}
