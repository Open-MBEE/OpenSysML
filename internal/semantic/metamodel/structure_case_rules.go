package metamodel

// structureResultExpression derives AnalysisCaseDefinition::resultExpression and
// AnalysisCaseUsage::resultExpression (SysML 8.3.23.2, 8.3.23.3): the ownedResultExpression of
// the first ResultExpressionMembership among the case's featureMemberships, else null.
func (e *Evaluator) structureResultExpression(element Element, class string) (Value, bool, bool) {
	unsupported := func(category ReasonCategory, detail string) (Value, bool, bool) {
		e.recordUnsupportedReason(element, class, "resultExpression", Reason{Category: category, Detail: class + "::resultExpression " + detail})
		return Value{}, true, false
	}
	results, handled, ok := e.structureEffectiveMembershipMembers(element, "ResultExpressionMembership", "ownedResultExpression", "Expression", false)
	if !handled || !ok {
		return unsupported(ReasonUnrepresentedEndpoint, "ResultExpressionMembership ownedResultExpression endpoint is unavailable")
	}
	if len(results.Values) == 0 {
		return nullValue(), true, true
	}
	return results.Values[0], true, true
}

// structureVerifiedRequirements derives VerificationCaseDefinition::verifiedRequirement and
// VerificationCaseUsage::verifiedRequirement (SysML 8.3.24.3, 8.3.24.4): the verifiedRequirement
// of each RequirementVerificationMembership among the featureMemberships of the case's
// objectiveRequirement, as an ordered set; empty when the case has no objective.
func (e *Evaluator) structureVerifiedRequirements(element Element, class string) (Value, bool, bool) {
	unsupported := func(category ReasonCategory, detail string) (Value, bool, bool) {
		e.recordUnsupportedReason(element, class, "verifiedRequirement", Reason{Category: category, Detail: class + "::verifiedRequirement " + detail})
		return Value{}, true, false
	}
	objective, handled, ok := e.structureCaseProperty(element, "objectiveRequirement")
	if !handled || !ok {
		return unsupported(ReasonUnrepresentedEndpoint, "the objectiveRequirement is unavailable")
	}
	if objective.Kind != ElementValue {
		return sequence(), true, true
	}
	var memberships Value
	if symbol := e.structureLibrarySymbol(objective.Element); symbol != nil {
		// An inherited library objective is read through its symbol: the structure has no rows for it.
		values, ok := e.structureLibraryTypeMembers(ElementOf(symbol), "featureMembership")
		if !ok {
			return unsupported(ReasonUnrepresentedEndpoint, "the library objective's featureMemberships are unavailable")
		}
		memberships = sequence(values...)
	} else {
		var handled, ok bool
		memberships, handled, ok = e.structureEffectiveFeatureMemberships(objective.Element)
		if !handled || !ok {
			return unsupported(ReasonUnrepresentedEndpoint, "the objective's featureMemberships are unavailable")
		}
	}
	var verified []Value
	for _, value := range memberships.Values {
		if value.Kind != MembershipValue {
			return unsupported(ReasonUnrepresentedElement, "an objective featureMembership is not a membership")
		}
		membership := MembershipElement(value.Membership)
		matches, known := e.isMetaclass(membership, "RequirementVerificationMembership")
		if !known {
			return unsupported(ReasonUnrepresentedElement, "an objective featureMembership has no represented metaclass")
		}
		if !matches {
			continue
		}
		owned, handled, ok := e.structureProperty(membership, "RequirementVerificationMembership", "ownedRequirement")
		if !handled || !ok || owned.Kind != ElementValue {
			return unsupported(ReasonUnrepresentedEndpoint, "a RequirementVerificationMembership's ownedRequirement is unavailable")
		}
		// The membership's verifiedRequirement is the requirement its ownedRequirement references
		// by ReferenceSubsetting, else the ownedRequirement itself (SysML 8.3.24.2).
		requirement, handled, ok := e.structurePerformedAction(owned.Element)
		if !handled || !ok {
			return unsupported(ReasonUnresolvedReference, "a RequirementVerificationMembership's verifiedRequirement is unresolved")
		}
		requirement, _, ok = e.structureValueOfKind(requirement, "RequirementUsage")
		if !ok {
			return unsupported(ReasonUnrepresentedElement, "a verifiedRequirement has no represented metaclass")
		}
		if requirement.Kind == ElementValue {
			verified = append(verified, requirement)
		}
	}
	return sequence(uniqueOwnedStructureValues(verified, e.options.Structure)...), true, true
}

// structureViewpointStakeholders derives ViewpointDefinition::viewpointStakeholder and
// ViewpointUsage::viewpointStakeholder (SysML 8.3.26.8, 8.3.26.9): the ownedStakeholderParameter
// of each StakeholderMembership among the featureMemberships of the viewpoint's framedConcerns.
func (e *Evaluator) structureViewpointStakeholders(element Element, class string) (Value, bool, bool) {
	unsupported := func(category ReasonCategory, detail string) (Value, bool, bool) {
		e.recordUnsupportedReason(element, class, "viewpointStakeholder", Reason{Category: category, Detail: class + "::viewpointStakeholder " + detail})
		return Value{}, true, false
	}
	concerns, handled, ok := e.structureRequirementProperty(element, "framedConcern")
	if !handled || !ok {
		return unsupported(ReasonUnrepresentedEndpoint, "the framedConcerns are unavailable")
	}
	var stakeholders []Value
	for _, concern := range concerns.Values {
		if concern.Kind != ElementValue {
			return unsupported(ReasonUnrepresentedElement, "a framedConcern is not an element")
		}
		parameters, handled, ok := e.structureEffectiveMembershipMembers(concern.Element, "StakeholderMembership", "ownedStakeholderParameter", "PartUsage", false)
		if !handled || !ok {
			return unsupported(ReasonUnrepresentedEndpoint, "a framedConcern's StakeholderMembership ownedStakeholderParameter endpoint is unavailable")
		}
		stakeholders = append(stakeholders, parameters.Values...)
	}
	return sequence(stakeholders...), true, true
}
