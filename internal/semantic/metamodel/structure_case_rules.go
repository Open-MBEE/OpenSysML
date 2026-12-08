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
	memberships, handled, ok := e.structureEffectiveFeatureMemberships(objective.Element)
	if !handled || !ok {
		return unsupported(ReasonUnrepresentedEndpoint, "the objective's featureMemberships are unavailable")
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

// structureSatisfyingFeature derives SatisfyRequirementUsage::satisfyingFeature (SysML 8.3.21.10):
// the Feature the satisfaction's subjectParameter is bound to, which is the Feature the value
// expression of the subject's FeatureValue references, else null.
func (e *Evaluator) structureSatisfyingFeature(element Element) (Value, bool, bool) {
	const class, property = "SatisfyRequirementUsage", "satisfyingFeature"
	unsupported := func(category ReasonCategory, detail string) (Value, bool, bool) {
		e.recordUnsupportedReason(element, class, property, Reason{Category: category, Detail: class + "::" + property + " " + detail})
		return Value{}, true, false
	}
	subject, handled, ok := e.structureOwnedMembershipMembers(element, "SubjectMembership", "ownedSubjectParameter", "Usage", true)
	if !handled || !ok {
		return unsupported(ReasonUnrepresentedEndpoint, "the owned SubjectMembership ownedSubjectParameter endpoint is unavailable")
	}
	if subject.Kind != ElementValue {
		return nullValue(), true, true
	}
	expressions, ok := e.structureFeatureValueExpressions(subject.Element)
	if !ok {
		return unsupported(ReasonUnrepresentedEndpoint, "the subjectParameter's FeatureValue is unavailable")
	}
	if len(expressions) == 0 {
		return nullValue(), true, true
	}
	reference, known := e.isMetaclass(expressions[0].Element, "FeatureReferenceExpression")
	if !known {
		return unsupported(ReasonUnrepresentedElement, "the subjectParameter's value has no represented metaclass")
	}
	if !reference {
		return nullValue(), true, true
	}
	referent, handled, ok := e.structureFeatureReferenceReferent(expressions[0].Element)
	if !handled || !ok {
		return unsupported(ReasonUnresolvedReference, "the Feature the subjectParameter is bound to is unresolved")
	}
	if referent.Kind != ElementValue {
		return nullValue(), true, true
	}
	// A feature chain (`by a.b`) binds the subject to the Feature the chain ends at.
	target, ok := e.Property(referent.Element, "Feature", "featureTarget")
	if !ok {
		return unsupported(ReasonUnresolvedReference, "the featureTarget of the Feature the subjectParameter is bound to is unresolved")
	}
	return target, true, true
}
