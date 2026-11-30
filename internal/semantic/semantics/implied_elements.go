package semantics

import (
	"fmt"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// IncludeImpliedRelationships has reflection hold the implied relationships as elements stating isImplied,
// and every element state isImpliedIncluded (KerML 8.4.2). Call it before the model answers anything.
func (m *Model) IncludeImpliedRelationships() {
	m.includesImplied = true
}

// IncludesImpliedRelationships reports whether reflection includes the implied relationships.
func (m *Model) IncludesImpliedRelationships() bool {
	return m != nil && m.includesImplied
}

// includedImpliedRelationships is ImpliedRelationships once they are included, else nothing.
func (m *Model) includedImpliedRelationships(sym *symbols.Symbol) []*symbols.Symbol {
	if !m.includesImplied {
		return nil
	}
	return m.ImpliedRelationships(sym)
}

// includedImpliedMemberships is ImpliedMemberships once implied relationships are included, else nothing.
func (m *Model) includedImpliedMemberships(sym *symbols.Symbol) []*symbols.Symbol {
	if !m.includesImplied {
		return nil
	}
	return m.ImpliedMemberships(sym)
}

// ImpliedRelationships returns the relationships the semantic constraints imply of sym as elements (KerML 8.4.2):
// FeatureChainings, ReferenceSubsetting, Specializations, Redefinitions, TypeFeaturings, in the derivations' order.
func (m *Model) ImpliedRelationships(sym *symbols.Symbol) []*symbols.Symbol {
	if m == nil || sym == nil || sym.Implicit != nil || sym.Kind == symbols.SymbolPackage {
		return nil
	}
	defer m.own(sym).LeaveDoc()
	if cached, ok := m.impliedRels[sym]; ok {
		return cached
	}
	if m.impliedRels == nil {
		m.impliedRels = make(map[*symbols.Symbol][]*symbols.Symbol)
	}
	m.resolver.Enter()
	var out []*symbols.Symbol
	ordinals := map[ast.RelationshipKind]int{}
	add := func(kind ast.RelationshipKind, target *symbols.Symbol) {
		if target == nil {
			return
		}
		out = append(out, &symbols.Symbol{
			Kind:     symbols.SymbolRelationship,
			DocName:  sym.DocName,
			DeclSpan: sym.DeclSpan,
			Implicit: &symbols.ImplicitRelationship{
				Owner: sym, Ordinal: ordinals[kind], Kind: kind,
				Form: symbols.ImplicitImplied, Member: target, Implied: true,
			},
		})
		ordinals[kind]++
	}
	for i, link := range m.impliedChainingFeatures(sym) {
		// A chain held for an implied relationship owns one FeatureChaining per feature it chains.
		out = append(out, &symbols.Symbol{
			Kind:     symbols.SymbolRelationship,
			DocName:  sym.DocName,
			DeclSpan: sym.DeclSpan,
			Implicit: &symbols.ImplicitRelationship{
				Owner: sym, Ordinal: i, Form: symbols.ImplicitFeatureChaining,
				Member: link, Slot: fmt.Sprintf("fc%d", i), Implied: true,
			},
		})
	}
	if referred := m.ImpliedEndReference(sym); referred != nil {
		// checkConnectorEndReferenceSubsetting: the end of an implied connector refers to what it binds.
		add(ast.RelReferences, referred)
	}
	for _, general := range m.ImpliedSpecializations(sym) {
		add(m.impliedSpecializationKind(sym, general), general)
	}
	for _, redefined := range m.ImpliedRedefinitions(sym) {
		add(ast.RelRedefines, redefined)
	}
	for _, featuring := range m.ImpliedTypeFeaturings(sym) {
		add(ast.RelFeaturedBy, m.featuringElement(featuring))
	}
	if !m.resolver.Leave() {
		return out
	}
	journal(m, m.impliedRels, sym, sym.Decl)
	m.impliedRels[sym] = out
	return out
}

// impliedSpecializationKind is the family of the implied Specialization of sym by general: the
// metaclass the constraint requiring it names, else the one the two ends select (KerML 8.3.3).
func (m *Model) impliedSpecializationKind(sym, general *symbols.Symbol) ast.RelationshipKind {
	switch {
	case general == m.ImpliedCrossedChain(sym):
		// checkFeatureCrossingSpecialization.
		return ast.RelCrosses
	case general == m.impliedSuccessionSourceEnd(sym):
		// checkTransitionUsageSuccessionSourceSpecialization.
		return ast.RelReferences
	case !m.reflectiveMetaclassConforms(sym, "Feature"):
		return ast.RelSpecializes
	case m.reflectiveMetaclassConforms(general, "Feature"):
		return ast.RelSubsets
	}
	return ast.RelTyping
}

// featuringElement returns the element a featuring type is: the type itself, or the feature of
// its snapshots held for the variable feature whose FeatureMembership implies it.
func (m *Model) featuringElement(featuring FeaturingType) *symbols.Symbol {
	if !featuring.Snapshots || featuring.Variable == nil {
		return featuring.Type
	}
	if held, ok := m.snapshotsFeatures[featuring.Variable]; ok {
		return held
	}
	if m.snapshotsFeatures == nil {
		m.snapshotsFeatures = make(map[*symbols.Symbol]*symbols.Symbol)
	}
	held := inclusionElement(featuring.Variable, symbols.InclusionSnapshots, 0)
	journal(m, m.snapshotsFeatures, featuring.Variable, featuring.Variable.Decl)
	m.snapshotsFeatures[featuring.Variable] = held
	return held
}

// ImpliedRelationshipOwning returns the implied relationship that owns held as its
// ownedRelatedElement: the one of held's owner targeting it; nil for an element a membership owns.
func (m *Model) ImpliedRelationshipOwning(held *symbols.Symbol) *symbols.Symbol {
	if held == nil || held.Inclusion == nil {
		return nil
	}
	if held.Inclusion.Role != symbols.InclusionChain && held.Inclusion.Role != symbols.InclusionSnapshots {
		return nil
	}
	for _, rel := range m.ImpliedRelationships(held.Inclusion.Owner) {
		if rel.Implicit.Member == held {
			return rel
		}
	}
	return nil
}

// ImpliedMemberships returns the memberships through which sym owns the elements held for its
// implied relationships: its binding connectors, a connector's ends, a parameter's nested target.
func (m *Model) ImpliedMemberships(sym *symbols.Symbol) []*symbols.Symbol {
	if m == nil || sym == nil || sym.Implicit != nil {
		return nil
	}
	if cached, ok := m.impliedMemberships[sym]; ok {
		return cached
	}
	held := slices.Clone(m.ImpliedBindingConnectors(sym))
	if ends, _, ok := m.ImpliedBinding(sym); ok {
		held = append(held, ends[:]...)
	}
	if features := m.impliedFeaturesOf(sym); features != nil && features.target != nil {
		held = append(held, features.target)
	}
	var out []*symbols.Symbol
	for _, member := range held {
		out = appendOwningMembership(out, sym, member)
		out[len(out)-1].Implicit.Implied = true
	}
	if m.impliedMemberships == nil {
		m.impliedMemberships = make(map[*symbols.Symbol][]*symbols.Symbol)
	}
	journal(m, m.impliedMemberships, sym, sym.Decl)
	m.impliedMemberships[sym] = out
	return out
}

// ImpliedMembershipOwning returns the membership through which held's owner owns it; nil for a
// chain or a snapshots feature, which the relationship targeting it owns.
func (m *Model) ImpliedMembershipOwning(held *symbols.Symbol) *symbols.Symbol {
	if held == nil || held.Inclusion == nil {
		return nil
	}
	for _, membership := range m.ImpliedMemberships(held.Inclusion.Owner) {
		if membership.Implicit.Member == held {
			return membership
		}
	}
	return nil
}

// impliedMembershipMetaclassName is the metaclass of the membership owning an element held for an
// implied relationship: an end's, a feature's, or the OwningMembership of a connector no type features.
func (m *Model) impliedMembershipMetaclassName(member *symbols.Symbol) string {
	switch member.Inclusion.Role {
	case symbols.InclusionConnectorEnd:
		return "EndFeatureMembership"
	case symbols.InclusionChainTarget:
		return "FeatureMembership"
	}
	if binding := m.bindingOfConnector[member]; binding != nil && binding.owned {
		// SysML Table 33: the connector is an ownedFeature of the usage requiring it.
		return "FeatureMembership"
	}
	return "OwningMembership"
}

// includedHeldMembers returns the elements sym owns through its implied memberships once implied
// relationships are included; features keeps those a FeatureMembership owns.
func (m *Model) includedHeldMembers(sym *symbols.Symbol, features bool) []*symbols.Symbol {
	var out []*symbols.Symbol
	for _, membership := range m.includedImpliedMemberships(sym) {
		if !features || m.impliedMembershipMetaclassName(membership.Implicit.Member) != "OwningMembership" {
			out = append(out, membership.Implicit.Member)
		}
	}
	return out
}

// withHeldMembers returns list followed by includedHeldMembers, leaving list itself untouched.
func (m *Model) withHeldMembers(sym *symbols.Symbol, list []*symbols.Symbol, features bool) []*symbols.Symbol {
	held := m.includedHeldMembers(sym, features)
	if len(held) == 0 {
		return list
	}
	return slices.Concat(list, held)
}
