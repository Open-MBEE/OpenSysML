package metamodel

// structureStatedAssignmentReferent reads AssignmentActionUsage::referent off the structure alone: the first
// Feature, no MetadataFeature, among the members of the owned memberships that are no FeatureMembership (SysML 8.3.17.5 deriveAssignmentActionUsageReferent).
func (e *Evaluator) structureStatedAssignmentReferent(element Element) (Value, bool, bool) {
	unsupported := func(category ReasonCategory, detail string) (Value, bool, bool) {
		e.recordUnsupportedReason(element, "AssignmentActionUsage", "referent", Reason{
			Category: category,
			Detail:   "AssignmentActionUsage::referent " + detail,
		})
		return Value{}, true, false
	}
	memberships, handled, ok := e.structureOwnedFilter(element, "Membership", true)
	if !handled || !ok {
		return unsupported(ReasonUnrepresentedEndpoint, "owned memberships are unavailable")
	}
	for _, membership := range memberships.Values {
		if membership.Kind != MembershipValue {
			return unsupported(ReasonUnrepresentedElement, "an owned membership is not represented as one")
		}
		owner := MembershipElement(membership.Membership)
		featureMembership, known := e.isMetaclass(owner, "FeatureMembership")
		if !known {
			return unsupported(ReasonUnrepresentedElement, "an owned membership has no represented metaclass")
		}
		if featureMembership {
			continue
		}
		members, ok := e.structureMembershipMembers(owner)
		if !ok || len(members) != 1 {
			return unsupported(ReasonUnresolvedReference, "the membership naming the assigned feature has no one member")
		}
		feature, known := e.isMetaclass(members[0], "Feature")
		if !known {
			return unsupported(ReasonUnrepresentedElement, "the assigned member has no represented metaclass")
		}
		if !feature {
			continue
		}
		metadata, known := e.isMetaclass(members[0], "MetadataFeature")
		if !known {
			return unsupported(ReasonUnrepresentedElement, "the assigned member has no represented metaclass")
		}
		if metadata {
			continue
		}
		owned, known := e.isMetaclass(owner, "OwningMembership")
		if !known {
			return unsupported(ReasonUnrepresentedElement, "an owned membership has no represented metaclass")
		}
		// An owned member is the chain the assignment names; with a link that resolves to nothing it names no feature.
		if owned {
			if _, ok := e.Property(members[0], "Feature", "chainingFeature"); !ok {
				return unsupported(ReasonUnresolvedReference, "the assigned feature chain has a link that does not resolve")
			}
		}
		return elementValue(members[0]), true, true
	}
	return nullValue(), true, true
}

// structureStatedControlArgument reads targetArgument and terminatedOccurrenceArgument off the structure alone:
// argument(1), declined where the action owns its argument outside a parameter (SysML 8.3.17.5, 8.3.17.16).
func (e *Evaluator) structureStatedControlArgument(element Element, property string) (Value, bool, bool) {
	class := "AssignmentActionUsage"
	if property == "terminatedOccurrenceArgument" {
		class = "TerminateActionUsage"
	}
	unsupported := func(category ReasonCategory, detail string) (Value, bool, bool) {
		e.recordUnsupportedReason(element, class, property, Reason{Category: category, Detail: class + "::" + property + " " + detail})
		return Value{}, true, false
	}
	if class == "AssignmentActionUsage" {
		// An assignment whose referent is not settled does not settle which of its names is the target either.
		if _, ok := e.Property(element, class, "referent"); !ok {
			e.recordUnsupportedReason(element, class, property, Reason{Category: ReasonDependsOnUnsupported, Dependency: class + "::referent"})
			return Value{}, true, false
		}
	}
	argument, handled, ok := e.structureActionArgument(element, property, 1)
	if !handled || !ok {
		return unsupported(ReasonUnrepresentedEndpoint, "input parameters are unavailable")
	}
	if argument.Kind != NullValue {
		return argument, true, true
	}
	members, handled, ok := e.structureOwnedMembers(element)
	if !handled || !ok {
		return unsupported(ReasonUnrepresentedEndpoint, "owned members are unavailable")
	}
	for _, member := range members.Values {
		if member.Kind != ElementValue {
			continue
		}
		expression, known := e.isMetaclass(member.Element, "Expression")
		if !known {
			return unsupported(ReasonUnrepresentedElement, "an owned member has no represented metaclass")
		}
		if expression {
			return unsupported(ReasonIncompleteStructure, "is stated as an owned expression, not as the value of a parameter")
		}
	}
	return argument, true, true
}
