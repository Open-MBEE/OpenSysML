package semantics

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// requirementElements is ReflectiveElements for the derived features of the
// SysML requirement, case and satisfaction metaclasses that their memberships
// imply (SysML 8.3.19 Requirements, 8.3.20 Cases); ok is false for any other
// feature or an element of another metaclass.
func (m *Model) requirementElements(sym *symbols.Symbol, feature string) ([]*symbols.Symbol, bool) {
	switch feature {
	case "requiredConstraint", "assumedConstraint":
		if !m.conformsToAny(sym, "RequirementDefinition", "RequirementUsage") {
			return nil, false
		}
		kind := "requirement"
		if feature == "assumedConstraint" {
			kind = "assumption"
		}
		return m.requirementConstraints(sym, kind), true
	case "framedConcern":
		if !m.conformsToAny(sym, "RequirementDefinition", "RequirementUsage") {
			return nil, false
		}
		return m.framedConcerns(sym), true
	case "verifiedRequirement":
		if !m.conformsToAny(sym, "VerificationCaseDefinition", "VerificationCaseUsage") {
			return nil, false
		}
		return m.verifiedRequirements(sym), true
	case "actorParameter", "stakeholderParameter":
		if !m.conformsToAny(sym, "RequirementDefinition", "RequirementUsage", "CaseDefinition", "CaseUsage") {
			return nil, false
		}
		kind := ast.UsageActor
		if feature == "stakeholderParameter" {
			kind = ast.UsageStakeholder
		}
		return m.actorsOfKind(sym, kind), true
	case "assertedConstraint", "satisfiedRequirement":
		metaclass := "AssertConstraintUsage"
		if feature == "satisfiedRequirement" {
			metaclass = "SatisfyRequirementUsage"
		}
		if !m.reflectiveMetaclassConforms(sym, metaclass) {
			return nil, false
		}
		return m.referencedConstraintOf(sym, feature), true
	case "satisfyingFeature":
		if !m.reflectiveMetaclassConforms(sym, "SatisfyRequirementUsage") {
			return nil, false
		}
		return m.satisfyingFeatureOf(sym), true
	}
	return nil, false
}

// framedConcerns reads featureMembership, so an inherited frame counts.
func (m *Model) framedConcerns(sym *symbols.Symbol) []*symbols.Symbol {
	out := []*symbols.Symbol{}
	for _, member := range m.membersIncludingAnonymous(sym) {
		if kind, ok := member.UsageKind(); ok && kind == ast.UsageFramedConcern {
			out = append(out, member)
		}
	}
	return out
}

// actorsOfKind is the owned and inherited actor parameters of the given usage kind.
func (m *Model) actorsOfKind(sym *symbols.Symbol, kind ast.UsageKind) []*symbols.Symbol {
	owned, inherited := m.ActorsOf(sym)
	out := []*symbols.Symbol{}
	for _, actor := range append(owned, inherited...) {
		if k, ok := actor.UsageKind(); ok && k == kind {
			out = append(out, actor)
		}
	}
	return out
}

// conformsToAny reports whether sym's metaclass conforms to one of the named ones.
func (m *Model) conformsToAny(sym *symbols.Symbol, names ...string) bool {
	for _, name := range names {
		if m.reflectiveMetaclassConforms(sym, name) {
			return true
		}
	}
	return false
}

// requirementConstraints is the ownedConstraint of each RequirementConstraintMembership
// of sym with the given kind, in declaration order (SysML 8.3.19
// deriveRequirementDefinitionRequiredConstraint / AssumedConstraint).
func (m *Model) requirementConstraints(sym *symbols.Symbol, kind string) []*symbols.Symbol {
	out := []*symbols.Symbol{}
	for _, membership := range m.OwnedMemberships(sym) {
		if membership.Implicit == nil {
			continue
		}
		member := membership.Implicit.Member
		if member == nil {
			continue
		}
		if k, ok := requirementConstraintKind(member); ok && k == kind {
			out = append(out, member)
		}
	}
	return out
}

// verifiedRequirements is the verifiedRequirement of each
// RequirementVerificationMembership of the case's objective, in declaration
// order (SysML 8.3.20 VerificationCaseDefinition::verifiedRequirement).
func (m *Model) verifiedRequirements(sym *symbols.Symbol) []*symbols.Symbol {
	out := []*symbols.Symbol{}
	owned, inherited := m.ObjectivesOf(sym)
	objectives := append(owned, inherited...)
	if len(objectives) == 0 || objectives[0] == nil {
		return out
	}
	for _, membership := range m.OwnedMemberships(objectives[0]) {
		if membership.Implicit == nil || !isVerifiedRequirementMember(membership.Implicit.Member) {
			continue
		}
		out = append(out, m.referencedConstraintOf(membership.Implicit.Member, "verifiedRequirement")...)
	}
	return out
}

// SatisfyingFeature is the feature the subject of the satisfy usage sym is bound to (SysML 8.3.21.10
// deriveSatisfyRequirementUsageSatisfyingFeature); nil when sym is no satisfy usage or binds it to none.
func (m *Model) SatisfyingFeature(sym *symbols.Symbol) *symbols.Symbol {
	if m == nil || sym == nil || !m.reflectiveMetaclassConforms(sym, "SatisfyRequirementUsage") {
		return nil
	}
	if bound := m.satisfyingFeatureOf(sym); len(bound) > 0 {
		return bound[0]
	}
	return nil
}

// satisfyingFeatureOf is the feature a satisfy usage's subject is bound to: the one its `by` clause or the first
// `bind` of the subject in its body names, else Base::things::that (SysML 8.3.19 deriveSatisfyRequirementUsageSatisfyingFeature).
func (m *Model) satisfyingFeatureOf(sym *symbols.Symbol) []*symbols.Symbol {
	out := []*symbols.Symbol{}
	if sym.Recorded() {
		if targets := m.RecordedRelationshipTargets(sym, ast.RelSubject); len(targets) > 0 {
			out = append(out, targets[0])
		}
		return out
	}
	for _, rel := range RelationshipsOf(sym) {
		if rel == nil || rel.Kind != ast.RelSubject {
			continue
		}
		if target := m.RelationshipTarget(sym, rel); target != nil {
			out = append(out, target)
		}
		return out
	}
	subject := m.SubjectParameterOf(sym)
	if subject == nil {
		return out
	}
	if other, bound := m.firstBodyBindingOf(sym, subject); bound {
		if other != nil {
			out = append(out, other)
		}
		return out
	}
	if m.unboundSatisfactionSubject(sym) != nil {
		if that := m.thingsThat(); that != nil {
			out = append(out, that)
		}
	}
	return out
}

// requirementTexts is RequirementDefinition::text / RequirementUsage::text: the
// bodies of the requirement's documentation (SysML 8.3.19
// deriveRequirementDefinitionText `text = documentation.body`).
func (m *Model) requirementTexts(sym *symbols.Symbol) ([]symbols.FilterValue, bool) {
	if !m.conformsToAny(sym, "RequirementDefinition", "RequirementUsage") {
		return nil, false
	}
	bodies := m.DocumentationOf(sym)
	values := make([]symbols.FilterValue, 0, len(bodies))
	for _, body := range bodies {
		values = append(values, symbols.FilterValue{Kind: symbols.FilterValueString, Str: body})
	}
	return values, true
}

// RequirementTextsOf is RequirementDefinition::text / RequirementUsage::text as strings,
// in order; false for an element that is neither.
func (m *Model) RequirementTextsOf(sym *symbols.Symbol) ([]string, bool) {
	if m == nil || sym == nil || !m.conformsToAny(sym, "RequirementDefinition", "RequirementUsage") {
		return nil, false
	}
	return m.DocumentationOf(sym), true
}
