package semantics

import (
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"slices"
	"sort"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// withoutDeclaredMembers is statements less the nodes sym's scope declares, which the body's own
// memberships own: a branch written as an action on an action written as its conditional.
func withoutDeclaredMembers(sym *symbols.Symbol, statements []*symbols.Symbol) []*symbols.Symbol {
	if sym.Scope == nil {
		return statements
	}
	return slices.DeleteFunc(slices.Clone(statements), func(node *symbols.Symbol) bool {
		return node.OwnerScope == sym.Scope && node.Implicit == nil && node.Expr == nil && sym.Scope.MemberDeclaring(node.Decl) == node
	})
}

// OwnedMemberships returns the memberships through which the namespace sym owns its members (KerML
// 8.3.2.5 Namespace::ownedMembership), `#M` prefixes first; an alias is its own Membership.
func (m *Model) OwnedMemberships(sym *symbols.Symbol) []*symbols.Symbol {
	if m == nil || sym == nil || sym.Implicit != nil {
		return nil
	}
	if sym.Expr != nil {
		return m.expressionMemberships(sym)
	}
	defer m.own(sym).LeaveDoc()
	if cached, ok := m.memberships[sym]; ok {
		return cached
	}
	bounds := m.MultiplicityBounds(sym)
	if bounds != nil && sym.Scope == nil {
		// A written range owns its bounds (KerML 8.3.3.6 MultiplicityRange).
		journal(m, m.memberships, sym, sym.Decl)
		var out []*symbols.Symbol
		for _, bound := range bounds {
			out = appendOwningMembership(out, sym, bound)
		}
		m.memberships[sym] = out
		return out
	}
	value := m.ValueExpression(sym)
	if feature := m.FlowEndFeatureMember(sym); feature != nil {
		// A flow's end owns the ReferenceUsage redefining the feature it names (SysML.xtext FlowFeatureMember).
		journal(m, m.memberships, sym, sym.Decl)
		out := appendOwningMembership(nil, sym, feature)
		m.memberships[sym] = out
		return out
	}
	statements := append(m.statementParts(sym), m.statementNodes(sym)...)
	parts := m.transitionMembers(sym)
	ends := m.synthesizedSuccessionEnds(sym)
	synthesized := m.synthesizedMembersOf(sym)
	if sym.Scope == nil && value == nil && len(synthesized) == 0 && len(statements) == 0 && len(parts) == 0 && len(ends) == 0 {
		return nil
	}
	journal(m, m.memberships, sym, sym.Decl)
	seen := make(map[*symbols.Symbol]bool)
	out, ordinal := m.withHeadMemberships(sym, bounds, ends, value, seen)
	if !flowDeclaresPayload(sym) {
		// A flow owns its two FlowEnds ahead of its body (SysML.xtext FlowDeclaration); one declaring
		// a payload owns them after it, below.
		out, ordinal = m.withFlowEndMemberships(sym, out, ordinal)
	}
	if sym.Scope == nil && len(statements) == 0 && len(parts) == 0 {
		out = withSynthesizedMemberships(sym, out, synthesized)
		out = m.withDefaultMultiplicity(sym, out, len(out))
		m.memberships[sym] = out
		return out
	}
	// A statement's membership stands where the statement is written among the
	// body's declared members (mergeMemberships), as the conversion orders them.
	statementMemberships := m.withAssignmentTarget(sym, statementMembershipsOf(sym, withoutDeclaredMembers(sym, statements)))
	if sym.Scope == nil {
		out = mergeMemberships(out, statementMemberships)
		if len(parts) > 0 {
			out = m.withTransitionMemberships(sym, out, parts)
		}
		out = withSynthesizedMemberships(sym, out, synthesized)
		out = m.withDefaultMultiplicity(sym, out, len(out))
		m.memberships[sym] = out
		return out
	}
	if !relationshipBodyOwner(sym) {
		out, ordinal = m.withBodyPrefixMemberships(sym, out, ordinal, seen)
	}
	out = m.withBodyMemberships(sym, out, ordinal, seen)
	out = mergeMemberships(out, statementMemberships)
	if result := m.ConstraintResultMember(sym); result != nil {
		// A constraint body's closing bare condition is its result, owned last through a
		// ResultExpressionMembership (SysML.xtext ConstraintBody), as the conversion writes it.
		out = append(out, &symbols.Symbol{
			Kind:       symbols.SymbolRelationship,
			DocName:    sym.DocName,
			DeclSpan:   result.DeclSpan,
			Visibility: sym.Visibility,
			Implicit: &symbols.ImplicitRelationship{
				Owner: sym, Ordinal: len(out), Form: symbols.ImplicitMembership, Member: result,
			},
		})
	}
	if len(parts) > 0 {
		out = m.withTransitionMemberships(sym, out, parts)
	}
	if accept := m.acceptActionParts(sym); accept != nil {
		// An accept action owns its `via` receiver parameter after its body's members (acceptReceiver).
		accept.receiver.Expr.Index = len(out)
		out = appendOwningMembership(out, sym, accept.receiver)
	}
	out = withSynthesizedMemberships(sym, out, synthesized)
	out = m.withDefaultMultiplicity(sym, out, len(out))
	m.memberships[sym] = out
	return out
}

// BodyScope is the scope holding the members sym's body declares: its own, or its statement's for
// a node written as its statement (`action a while c { … }`).
func BodyScope(sym *symbols.Symbol) *symbols.Scope {
	if sym == nil || sym.Scope == nil {
		return nil
	}
	if child := sym.Scope.ChildFor(nodeStatementOf(sym.Decl)); child != nil {
		return child
	}
	return sym.Scope
}

// withBodyMemberships appends the membership of each member sym's body declares that is not yet in
// seen, numbered from ordinal.
func (m *Model) withBodyMemberships(sym *symbols.Symbol, out []*symbols.Symbol, ordinal int, seen map[*symbols.Symbol]bool) []*symbols.Symbol {
	scope := BodyScope(sym)
	loop, body := loopStatementOf(sym) != nil, isLoopBody(sym)
	scope.ForEachMember(func(member *symbols.Symbol) bool {
		if (loop || body) && IsLoopVariable(member) == body && !isWrittenLoopBody(member) {
			// A loop owns its variable; its body owns what the body declares.
			return true
		}
		if member == nil || seen[member] || member.Chain != nil || ownedThroughAnnotation(sym, member) || m.isTriggerPayload(sym, member) {
			return true
		}
		seen[member] = true
		if member.Kind == symbols.SymbolAlias {
			out = append(out, member)
			return true
		}
		if symbols.IsFirstMarker(member) {
			// `first x;` is a Membership of the member the body starts at (SysML.xtext InitialNodeMember),
			// as the pilot exports it and the conversion writes it; a name no member bears leaves it underived.
			out = append(out, &symbols.Symbol{
				Kind:       symbols.SymbolRelationship,
				DocName:    sym.DocName,
				DeclSpan:   member.DeclSpan,
				Visibility: member.Visibility,
				Implicit: &symbols.ImplicitRelationship{
					Owner: sym, Ordinal: ordinal, Form: symbols.ImplicitReferenceMembership, Member: m.firstMarkerStart(sym, member), Decl: member.Decl,
				},
			})
			ordinal++
			return true
		}
		out = append(out, &symbols.Symbol{
			Kind:       symbols.SymbolRelationship,
			DocName:    sym.DocName,
			DeclSpan:   member.DeclSpan,
			Visibility: member.Visibility,
			Implicit: &symbols.ImplicitRelationship{
				Owner: sym, Ordinal: ordinal, Form: symbols.ImplicitMembership, Member: member,
			},
		})
		ordinal++
		if m.IsFlowPayload(member) {
			// A flow declaring its payload owns its two FlowEnds right after it, as the pilot orders them.
			out, ordinal = m.withFlowEndMemberships(sym, out, ordinal)
		}
		return true
	})
	return out
}

// withHeadMemberships is the memberships sym's declaration states ahead of its body, in the order
// the conversion writes them — its `#M` prefixes, multiplicity bounds, transition source, succession
// ends, value and send parameters — with the ordinal the next takes. It records the prefixes in seen.
func (m *Model) withHeadMemberships(
	sym *symbols.Symbol, bounds, ends []*symbols.Symbol, value *symbols.Symbol, seen map[*symbols.Symbol]bool,
) ([]*symbols.Symbol, int) {
	var out []*symbols.Symbol
	ordinal := 0
	for _, prefix := range m.prefixMetadataSymbols(sym) {
		// A `#M` prefix precedes everything else the declaration states
		// (SysML.xtext UsageExtensionKeyword, DefinitionExtensionKeyword, Package).
		if ownedThroughAnnotation(sym, prefix) {
			continue
		}
		seen[prefix] = true
		out = append(out, &symbols.Symbol{
			Kind:       symbols.SymbolRelationship,
			DocName:    sym.DocName,
			DeclSpan:   prefix.DeclSpan,
			Visibility: prefix.Visibility,
			Implicit: &symbols.ImplicitRelationship{
				Owner: sym, Ordinal: ordinal, Form: symbols.ImplicitMembership, Member: prefix,
			},
		})
		ordinal++
	}
	for _, bound := range bounds {
		// A multiplicity declaration owns its bounds ahead of its body (KerML 8.3.3.6).
		out = appendOwningMembership(out, sym, bound)
		ordinal++
	}
	if source, ok := m.transitionSourceMember(sym); ok {
		// A `first x` transition names its source through a Membership ahead of everything else it
		// owns (SysML.xtext FeatureChainMember), as the pilot exports it and the conversion writes it.
		out = append(out, &symbols.Symbol{
			Kind:       symbols.SymbolRelationship,
			DocName:    sym.DocName,
			DeclSpan:   sym.DeclSpan,
			Visibility: sym.Visibility,
			Implicit: &symbols.ImplicitRelationship{
				Owner: sym, Ordinal: ordinal, Form: symbols.ImplicitReferenceMembership, Member: source, Slot: "psourcemember",
			},
		})
		ordinal++
	}
	for _, end := range ends {
		// A `then` succession owns its ends ahead of its body (encodeSuccessionEdge).
		out = appendOwningMembership(out, sym, end)
		ordinal++
	}
	if value != nil {
		// The feature's value part declares a FeatureValue that owns the
		// expression (KerML 8.3.3.3.5 Feature::valuation subsets ownedMembership),
		// ahead of the body's memberships, as the conversion writes it.
		out = append(out, &symbols.Symbol{
			Kind:       symbols.SymbolRelationship,
			DocName:    sym.DocName,
			DeclSpan:   value.DeclSpan,
			Visibility: sym.Visibility,
			Implicit: &symbols.ImplicitRelationship{
				Owner: sym, Ordinal: ordinal, Form: symbols.ImplicitMembership, Member: value,
			},
		})
		ordinal++
	}
	for _, param := range m.sendParameters(sym) {
		// A send action owns its payload, sender and receiver parameters ahead of
		// its body (SysML.xtext SendNode, NodeParameterMember).
		out = append(out, &symbols.Symbol{
			Kind:       symbols.SymbolRelationship,
			DocName:    sym.DocName,
			DeclSpan:   param.DeclSpan,
			Visibility: sym.Visibility,
			Implicit: &symbols.ImplicitRelationship{
				Owner: sym, Ordinal: ordinal, Form: symbols.ImplicitMembership, Member: param,
			},
		})
		ordinal++
	}
	return out, ordinal
}

// statementMembershipsOf is the membership through which sym owns each of statements.
func statementMembershipsOf(sym *symbols.Symbol, statements []*symbols.Symbol) []*symbols.Symbol {
	var statementMemberships []*symbols.Symbol
	for _, statement := range statements {
		statementMemberships = append(statementMemberships, &symbols.Symbol{
			Kind:       symbols.SymbolRelationship,
			DocName:    sym.DocName,
			DeclSpan:   statement.DeclSpan,
			Visibility: sym.Visibility,
			Implicit: &symbols.ImplicitRelationship{
				Owner: sym, Form: symbols.ImplicitMembership, Member: statement,
			},
		})
	}
	return statementMemberships
}

// withAssignmentTarget places the Membership through which the assignment sym names the feature
// its target writes after its target parameter's, as the conversion writes it (assignmentTargetMember).
func (m *Model) withAssignmentTarget(sym *symbols.Symbol, memberships []*symbols.Symbol) []*symbols.Symbol {
	parts := m.controlPartsOf(sym)
	if parts == nil || parts.targetMembership == nil {
		return memberships
	}
	membership := parts.targetMembership
	if membership.Implicit.Member == nil {
		membership.Implicit.Member = m.assignedFeature(parts)
	}
	target := parts.startingAt.Expr.Owner
	out := make([]*symbols.Symbol, 0, len(memberships)+1)
	for _, existing := range memberships {
		out = append(out, existing)
		if existing.Implicit.Member == target {
			out = append(out, membership)
		}
	}
	return out
}

// withBodyPrefixMemberships appends the OwningMemberships of the `#M` prefixes of a namespace not
// yet in seen, written before its body's (SysML.xtext PrefixMetadataMember).
func (m *Model) withBodyPrefixMemberships(sym *symbols.Symbol, out []*symbols.Symbol, ordinal int, seen map[*symbols.Symbol]bool) ([]*symbols.Symbol, int) {
	for _, prefix := range m.prefixMetadataSymbols(sym) {
		if seen[prefix] {
			continue
		}
		seen[prefix] = true
		out = append(out, &symbols.Symbol{
			Kind:       symbols.SymbolRelationship,
			DocName:    sym.DocName,
			DeclSpan:   prefix.DeclSpan,
			Visibility: prefix.Visibility,
			Implicit: &symbols.ImplicitRelationship{
				Owner: sym, Ordinal: ordinal, Form: symbols.ImplicitMembership, Member: prefix,
			},
		})
		ordinal++
	}
	return out, ordinal
}

// withFlowEndMemberships adds the EndFeatureMembership of each FlowEnd sym owns (FlowEndMembers).
func (m *Model) withFlowEndMemberships(sym *symbols.Symbol, out []*symbols.Symbol, ordinal int) ([]*symbols.Symbol, int) {
	for _, end := range m.FlowEndMembers(sym) {
		out = append(out, &symbols.Symbol{
			Kind:       symbols.SymbolRelationship,
			DocName:    sym.DocName,
			DeclSpan:   end.DeclSpan,
			Visibility: sym.Visibility,
			Implicit: &symbols.ImplicitRelationship{
				Owner: sym, Ordinal: ordinal, Form: symbols.ImplicitMembership, Member: end,
			},
		})
		ordinal++
	}
	return out, ordinal
}

// flowDeclaresPayload reports whether sym is a flow declaring its payload (`flow of p : T`, `flow of T`).
func flowDeclaresPayload(sym *symbols.Symbol) bool {
	usage, ok := sym.Decl.(*ast.Usage)
	return ok && usage.FlowEnds != nil && usage.FlowEnds.PayloadDecl != nil
}

// synthesizedMembersOf is the members sym owns without a symbol of their own, in
// source order: its `filter` conditions, its body's result.
func (m *Model) synthesizedMembersOf(sym *symbols.Symbol) []*symbols.Symbol {
	if sym == nil || sym.Recorded() || sym.Expr != nil || sym.Implicit != nil {
		return nil
	}
	defer m.own(sym).LeaveDoc()
	if cached, ok := m.synthesized[sym]; ok {
		return cached
	}
	journal(m, m.synthesized, sym, sym.Decl)
	var out []*symbols.Symbol
	for i, filter := range symbols.NamespaceFiltersIn(sym.Scope) {
		if filter.Expr != nil {
			out = append(out, synthesizedMember(sym, filter.Expr, &symbols.ExpressionElement{
				Owner: sym, Role: symbols.ExpressionFilterCondition, Index: i,
			}))
		}
	}
	for _, result := range OwnedResultExpressions(sym) {
		if result.Condition {
			continue // a constraint's closing bare condition is ConstraintResultMember's
		}
		out = append(out, synthesizedMember(sym, result.Node, &symbols.ExpressionElement{
			Owner: sym, Role: symbols.ExpressionBodyResult,
		}))
	}
	m.synthesized[sym] = out
	return out
}

// withSynthesizedMembers places the members sym owns without a declaration of their
// own (FlowEnds, synthesized conditions and results) among its declared ones, by clause.
func (m *Model) withSynthesizedMembers(sym *symbols.Symbol, members []*symbols.Symbol) []*symbols.Symbol {
	for _, member := range slices.Concat(m.FlowEndMembers(sym), m.synthesizedMembersOf(sym)) {
		// An end named by the library end it redefines is a member already, and is one once.
		if at := slices.Index(members, member); at >= 0 {
			members = slices.Delete(slices.Clone(members), at, at+1)
		}
		members = slices.Insert(members, ownedClausePosition(sym, members, member.DeclSpan.Offset), member)
	}
	return members
}

// ownedClausePosition is where a clause of sym at offset sits among items: before
// the first member sym declares after it, else after the last member sym declares.
func ownedClausePosition(sym *symbols.Symbol, items []*symbols.Symbol, offset int) int {
	at := 0
	for i, item := range items {
		if ownerSymbol(item) != sym {
			continue
		}
		if item.DeclSpan.Len > 0 && item.DeclSpan.Offset > offset {
			return i
		}
		at = i + 1
	}
	return at
}

func synthesizedMember(owner *symbols.Symbol, node ast.Node, elem *symbols.ExpressionElement) *symbols.Symbol {
	return &symbols.Symbol{
		Kind:       symbols.SymbolExpression,
		DocName:    owner.DocName,
		DeclSpan:   node.Span(),
		Decl:       node,
		Visibility: owner.Visibility,
		Expr:       elem,
	}
}

// withSynthesizedMemberships owns each synthesized member through a membership
// at its clause among the written members, then renumbers the ordinals.
func withSynthesizedMemberships(owner *symbols.Symbol, out, members []*symbols.Symbol) []*symbols.Symbol {
	if len(members) == 0 {
		return out
	}
	for _, member := range members {
		membership := &symbols.Symbol{
			Kind:       symbols.SymbolRelationship,
			DocName:    owner.DocName,
			DeclSpan:   member.DeclSpan,
			Visibility: owner.Visibility,
			Implicit: &symbols.ImplicitRelationship{
				Owner: owner, Form: symbols.ImplicitMembership, Member: member,
			},
		}
		out = slices.Insert(out, clausePosition(out, member.DeclSpan.Offset), membership)
	}
	for i, membership := range out {
		if membership.Implicit != nil {
			membership.Implicit.Ordinal = i
		}
	}
	return out
}

// withDefaultMultiplicity adds the OwningMembership of the Multiplicity sym states
// (MultiplicityMember): a written range at its clause, the implicit [1..1] last, an
// individual OccurrenceDefinition's first, as the pilot orders them.
func (m *Model) withDefaultMultiplicity(sym *symbols.Symbol, memberships []*symbols.Symbol, ordinal int) []*symbols.Symbol {
	member := m.MultiplicityMember(sym)
	if member == nil {
		return memberships
	}
	membership := &symbols.Symbol{
		Kind:       symbols.SymbolRelationship,
		DocName:    sym.DocName,
		DeclSpan:   source.Span{Offset: sym.DeclSpan.End()},
		Visibility: sym.Visibility,
		Implicit: &symbols.ImplicitRelationship{
			Owner: sym, Ordinal: ordinal, Form: symbols.ImplicitMembership, Member: member,
		},
	}
	if !IsDefaultMultiplicity(member) || defaultMultiplicityFirst(sym) {
		offset := member.DeclSpan.Offset
		if IsDefaultMultiplicity(member) {
			offset = sym.DeclSpan.Offset
		}
		membership.DeclSpan = source.Span{Offset: offset}
		at := clausePosition(memberships, offset)
		memberships = append(memberships, nil)
		copy(memberships[at+1:], memberships[at:])
		memberships[at] = membership
		for i := at; i < len(memberships); i++ {
			if memberships[i].Implicit != nil {
				memberships[i].Implicit.Ordinal = i
			}
		}
		return memberships
	}
	return append(memberships, membership)
}

// withTransitionMemberships places the memberships of a transition's trigger accept and guard
// among its scope's, in the source order the conversion writes them.
func (m *Model) withTransitionMemberships(sym *symbols.Symbol, out, parts []*symbols.Symbol) []*symbols.Symbol {
	var extra []*symbols.Symbol
	if tp := m.transitionPartsOf(sym); tp != nil && tp.sourceChainMembership != nil {
		// `first a.b` is a chain Feature the transition owns (transitionSourceMember).
		extra = append(extra, tp.sourceChainMembership)
	}
	for _, part := range parts {
		extra = append(extra, &symbols.Symbol{
			Kind:       symbols.SymbolRelationship,
			DocName:    sym.DocName,
			DeclSpan:   part.DeclSpan,
			Visibility: part.Visibility,
			Implicit:   &symbols.ImplicitRelationship{Owner: sym, Form: symbols.ImplicitMembership, Member: part},
		})
	}
	return mergeMemberships(out, extra)
}

// isSatisfySubjectSymbol reports whether sym is the subject parameter a satisfy
// usage's `by` clause declares (symbols.buildSatisfySubjects), which a
// SubjectMembership owns.
func isSatisfySubjectSymbol(sym *symbols.Symbol) bool {
	if sym == nil || sym.Kind != symbols.SymbolReferenceUsage {
		return false
	}
	if sym.Recorded() {
		return sym.Facts.Node == symbols.NodeSubject
	}
	rel, ok := sym.Decl.(*ast.Relationship)
	return ok && rel.Kind == ast.RelSubject
}

// ownedThroughAnnotation reports whether owner owns member through an Annotation, not a Membership:
// a relationship's or alias's body annotating element or `#M` prefix (KerML 8.2.3.3.1).
func ownedThroughAnnotation(owner, member *symbols.Symbol) bool {
	return relationshipBodyOwner(owner) && isAnnotatingSymbol(member) && !annotatesOthers(member)
}

// prefixMetadataSymbols is the metadata feature of each `#M` prefix written on
// sym, in prefix order: the members the builder registered for them.
func (m *Model) prefixMetadataSymbols(sym *symbols.Symbol) []*symbols.Symbol {
	if sym.Scope == nil {
		return nil
	}
	var out []*symbols.Symbol
	sym.Scope.ForEachMember(func(member *symbols.Symbol) bool {
		if member.IsPrefixMetadata() && !slices.Contains(out, member) {
			out = append(out, member)
		}
		return true
	})
	return out
}

// leadWithPrefixMetadata moves owner's own `#M` prefixes ahead of the other members, both in order
// (PrefixMetadataMember precedes all its declaration owns); an inherited prefix stays put.
func leadWithPrefixMetadata(owner *symbols.Symbol, members []*symbols.Symbol) []*symbols.Symbol {
	leads := func(member *symbols.Symbol) bool {
		return member.IsPrefixMetadata() && member.OwnerScope != nil && member.OwnerScope.Owner() == owner
	}
	slices.SortStableFunc(members, func(a, b *symbols.Symbol) int {
		switch {
		case leads(a) == leads(b):
			return 0
		case leads(a):
			return -1
		}
		return 1
	})
	return members
}

// ownedThroughFeatureMembership reports whether owner owns member through a FeatureMembership (KerML
// 8.3.3.1.10 Type::ownedFeature); with no metaclass library nothing is classified and all count.
func (m *Model) ownedThroughFeatureMembership(owner, member *symbols.Symbol) bool {
	if owner == nil || member == nil {
		return false
	}
	featureMembership := m.Metaclass("FeatureMembership")
	if featureMembership == nil {
		return true
	}
	meta := m.Metaclass(m.membershipMetaclassName(owner, member))
	return meta != nil && m.Conforms(meta, featureMembership)
}

// forEachMemberPrefixFirst visits scope's registrations in the order their
// memberships are written: the `#M` prefixes of the head, then the body's members.
func forEachMemberPrefixFirst(scope *symbols.Scope, yield func(*symbols.Symbol) bool) {
	more := true
	scope.ForEachMember(func(member *symbols.Symbol) bool {
		if member.IsPrefixMetadata() {
			more = yield(member)
		}
		return more
	})
	if !more {
		return
	}
	scope.ForEachMember(func(member *symbols.Symbol) bool {
		return member.IsPrefixMetadata() || yield(member)
	})
}

// isAnnotatingSymbol reports whether sym declares a KerML AnnotatingElement:
// a comment, documentation, textual representation or metadata feature.
func isAnnotatingSymbol(sym *symbols.Symbol) bool {
	switch sym.Kind {
	case symbols.SymbolComment, symbols.SymbolDocumentation, symbols.SymbolTextualRepresentation, symbols.SymbolMetadataUsage:
		return true
	}
	return false
}

// relationshipBodyOwner reports whether sym's body is a relationship body
// (KerML 8.2.3.1 RelationshipBody), whose annotating elements the relationship
// owns through Annotations: a dependency, an alias, or a keyword-first
// relationship member.
func relationshipBodyOwner(sym *symbols.Symbol) bool {
	if sym.Kind == symbols.SymbolDependency || sym.Kind == symbols.SymbolAlias {
		return true
	}
	_, ok := sym.RelationshipDecl()
	return ok
}

// OwningMembership returns the Membership through which sym's owner owns it; nil for a root, a
// directly owned relationship, an element owned through an Annotation, or a reflected relationship.
func (m *Model) OwningMembership(sym *symbols.Symbol) *symbols.Symbol {
	if m == nil || sym == nil || sym.Implicit != nil || sym.Chain != nil || sym.Kind == symbols.SymbolAlias {
		return nil
	}
	if sym.Inclusion != nil {
		return m.ImpliedMembershipOwning(sym)
	}
	if sym.Expr != nil && IsFilterMembership(sym.Expr.Owner) && sym.Expr.Owner.Implicit.Member == sym {
		// A filter package's condition is held by the package's filter membership.
		return sym.Expr.Owner
	}
	owner := m.ownerOf(sym)
	if owner == nil {
		owner = m.rootNamespaceOwner(sym)
	}
	if owner == nil {
		return nil
	}
	for _, membership := range m.OwnedMemberships(owner) {
		// A `first x;` marker's Membership refers to x without owning it.
		if membership.Implicit != nil && membership.Implicit.Member == sym && membership.Implicit.Form != symbols.ImplicitReferenceMembership {
			return membership
		}
	}
	return nil
}

// OwningRelationship is KerML 8.3.2.1 Element::owningRelationship: sym's owning membership, the
// Annotation owning a relationship's annotating element, or the relationship whose chain it ends.
func (m *Model) OwningRelationship(sym *symbols.Symbol) *symbols.Symbol {
	if m == nil || sym == nil || sym.Implicit != nil {
		return nil
	}
	if sym.Chain != nil {
		if sym.Chain.Flow != nil {
			return m.flowEndChainReference(sym)
		}
		return sym.Chain.Relationship
	}
	if imp := m.FilterPackageImport(sym); imp != nil {
		return imp
	}
	if rel := m.ImpliedRelationshipOwning(sym); rel != nil {
		return rel
	}
	if membership := m.OwningMembership(sym); membership != nil {
		return membership
	}
	return m.owningAnnotatingRelationship(sym)
}

// OwnedImports returns the Import objects the namespace sym declares, in
// declaration order (KerML 8.3.2.5 Namespace::ownedImport).
func (m *Model) OwnedImports(sym *symbols.Symbol) []*symbols.Symbol {
	if m == nil || sym == nil || sym.Implicit != nil {
		return nil
	}
	if IsFilterPackage(sym) {
		return []*symbols.Symbol{m.filterPackagePartsOf(sym).inner}
	}
	if sym.Scope == nil {
		return nil
	}
	if loop := loopStatementOf(sym); loop != nil && loop.BodyParameter() == nil {
		// A `{ … }` body's imports are its own: the loop shares the scope the body declares into.
		return nil
	}
	defer m.own(sym).LeaveDoc()
	if cached, ok := m.ownedImports[sym]; ok {
		return cached
	}
	journal(m, m.ownedImports, sym, sym.Decl)
	var out []*symbols.Symbol
	for ordinal, imp := range sym.Scope.Imports() {
		out = append(out, &symbols.Symbol{
			Kind:       symbols.SymbolRelationship,
			DocName:    sym.DocName,
			DeclSpan:   imp.Span(),
			Visibility: imp.Visibility,
			Implicit: &symbols.ImplicitRelationship{
				Owner: sym, Ordinal: ordinal, Form: symbols.ImplicitImport, Decl: imp,
			},
		})
	}
	m.ownedImports[sym] = out
	return out
}

// OwnedRelationships is KerML 8.3.2.1 Element::ownedRelationship in source order: prefix metadata
// memberships (Annotations on a relationship), written clauses, body imports and memberships.
func (m *Model) OwnedRelationships(sym *symbols.Symbol) []*symbols.Symbol {
	if m == nil || sym == nil {
		return nil
	}
	if sym.Implicit != nil {
		return m.implicitOwnedRelationships(sym)
	}
	var out, body []*symbols.Symbol
	memberships := m.OwnedMemberships(sym)
	if defaultMultiplicityFirst(sym) && len(memberships) > 0 && isDefaultMultiplicityMembership(memberships[0]) {
		// `individual` and its empty Multiplicity precede the prefix metadata and the
		// head's clauses (SysML.xtext OccurrenceDefinitionPrefix, DefinitionExtensionKeyword).
		out = append(out, memberships[0])
		memberships = memberships[1:]
	}
	for len(memberships) > 0 && memberships[0].Implicit != nil && memberships[0].Implicit.Member.IsPrefixMetadata() {
		// A `#M` prefix's OwningMembership precedes the head's clauses (PrefixMetadataMember).
		out = append(out, memberships[0])
		memberships = memberships[1:]
	}
	for _, ann := range m.OwnedAnnotations(sym) {
		if isPrefixAnnotation(ann) {
			out = append(out, ann)
		} else {
			body = append(body, ann)
		}
	}
	out = append(out, m.ImplicitRelationships(sym)...)
	body = append(body, m.OwnedImports(sym)...)
	body = append(body, memberships...)
	body = append(body, m.AnnotatingRelationships(sym)...)
	sort.SliceStable(body, func(i, j int) bool { return body[i].DeclSpan.Offset < body[j].DeclSpan.Offset })
	// Implied relationships follow every written one, so no written relationship changes position.
	out = append(append(out, body...), m.includedImpliedRelationships(sym)...)
	return append(out, m.includedImpliedMemberships(sym)...)
}

// isPrefixAnnotation reports whether an owned Annotation is one a `#M` prefix
// writes: its annotating element is the prefix's metadata feature, or — on a
// recorded element, whose record keeps the prefix as a fact — no symbol at all.
func isDefaultMultiplicityMembership(membership *symbols.Symbol) bool {
	return membership.Implicit != nil && membership.Implicit.Member != nil && IsDefaultMultiplicity(membership.Implicit.Member)
}

func isPrefixAnnotation(ann *symbols.Symbol) bool {
	return ann.Implicit.Member == nil || ann.Implicit.Member.IsPrefixMetadata()
}

// implicitOwnedRelationships is OwnedRelationships for a reflected relationship
// object: an owned annotation owns nothing but its annotating element, which is
// no relationship, and a membership, import or written clause owns nothing.
func (m *Model) implicitOwnedRelationships(sym *symbols.Symbol) []*symbols.Symbol {
	return []*symbols.Symbol{}
}

// membershipMetaclassName is the metaclass of the membership through which
// owner owns member: a FeatureMembership for a feature of a type, narrowed to
// the SysML membership the member's declaration implies (SysML 8.3), else an
// OwningMembership.
// MembershipMetaclassOf is the metaclass of the membership through which owner
// owns, or inherits, member: ParameterMembership for a parameter, and so on.
func (m *Model) MembershipMetaclassOf(owner, member *symbols.Symbol) string {
	return m.membershipMetaclassName(owner, member)
}

// MembershipMetaclassesOf is MembershipMetaclassOf for the members of one owner,
// which reads what only the owner fixes once however many members are asked about.
func (m *Model) MembershipMetaclassesOf(owner *symbols.Symbol) func(member *symbols.Symbol) string {
	of := &membershipOwner{model: m, owner: owner}
	return func(member *symbols.Symbol) string { return m.membershipMetaclassNameOf(of, member) }
}

func (m *Model) membershipMetaclassName(owner, member *symbols.Symbol) string {
	return m.membershipMetaclassNameOf(&membershipOwner{model: m, owner: owner}, member)
}

// membershipOwner is what an owner alone fixes about its memberships, each read on first use.
type membershipOwner struct {
	model *Model
	owner *symbols.Symbol

	typed, isType bool
	resulted      bool
	results       []*symbols.Symbol
}

// conformsToType reports whether the owner is a Type.
func (o *membershipOwner) conformsToType() bool {
	if !o.typed {
		o.typed, o.isType = true, o.model.reflectiveMetaclassConforms(o.owner, "Type")
	}
	return o.isType
}

// returns reports whether member is a result parameter of the owner.
func (o *membershipOwner) returns(member *symbols.Symbol) bool {
	if !o.resulted {
		o.resulted = true
		for _, parameter := range o.model.BehaviorParametersOf(o.owner) {
			if parameter.IsResult {
				o.results = append(o.results, parameter.Symbol)
			}
		}
	}
	return slices.Contains(o.results, member)
}

// membershipMetaclassNameOf is membershipMetaclassName for the owner of describes.
func (m *Model) membershipMetaclassNameOf(of *membershipOwner, member *symbols.Symbol) string {
	owner := of.owner
	if isValueExpressionSymbol(member) {
		return "FeatureValue"
	}
	if IsImpliedMultiplicity(member) {
		// A type owns its multiplicity through an OwningMembership (KerML 8.3.3.1.10 Type::multiplicity).
		return "OwningMembership"
	}
	if member != nil && member.Chain != nil {
		// A chain Feature is owned through an OwningMembership (KerML 8.3.3.3.9).
		return "OwningMembership"
	}
	if isTypeFeatureMemberOf(owner, member) {
		// A type owns a `member` feature through an OwningMembership (KerML.xtext TypeFeatureMember).
		return "OwningMembership"
	}
	if member != nil && member.Kind == symbols.SymbolCrossFeature {
		// An end owns its inline cross feature through an OwningMembership (KerML.xtext OwnedCrossFeatureMember).
		return "OwningMembership"
	}
	if member != nil && member.Expr != nil {
		if name := expressionMembershipMetaclassName(member); name != "" {
			return name
		}
	}
	if _, _, ok := subactionOf(owner.Decl, member.Decl); ok {
		// `entry assign x := 1;` performs a statement through a StateSubactionMembership.
		return "StateSubactionMembership"
	}
	if isNamedTriggerPayload(member) {
		return "ParameterMembership"
	}
	if _, ok := m.transitionFeatureKind(owner, member); ok {
		return "TransitionFeatureMembership"
	}
	if member.Kind == symbols.SymbolMetadataUsage {
		// A namespace owns a metadata usage, `#M` prefix or body `@M;`, through an
		// OwningMembership (SysML.xtext PrefixMetadataMember, AnnotatingMember).
		return "OwningMembership"
	}
	if _, ok := member.Decl.(*ast.IfBranchNode); ok || isWrittenLoopBody(member) || isWrittenBranch(member) {
		// A branch of `if` or a loop's written body is an ActionUsage parameter its node owns
		// (SysML.xtext ActionBodyParameterMember).
		return "ParameterMembership"
	}
	if isBodyParameterSymbol(member) {
		// A body's `in` feature is a FeatureMember of the type body both
		// notations give an expression body (KerML.xtext FunctionBodyPart,
		// SysML.xtext CalculationBody), as the conversion writes it.
		return "FeatureMembership"
	}
	if member.Kind == symbols.SymbolMetadataUsage && !isMetadataBodyMember(member) {
		// A `#M` prefix or body metadata feature is owned through an OwningMembership, never as a
		// feature (SysML.xtext PrefixMetadataMember, AnnotatingMember; KerML.xtext NonFeatureMember).
		return "OwningMembership"
	}
	if name := m.sysmlMembershipMetaclassName(owner, member); name != "" {
		return name
	}
	if !member.IsFeature() || !of.conformsToType() {
		return "OwningMembership"
	}
	if IsMessageEnd(member) {
		// A message holds its event ends as parameters (SysML.xtext MessageEventMember).
		return "ParameterMembership"
	}
	if _, implied := symbols.ImpliedSuccessionEndIndex(member); member.Kind == symbols.SymbolConnectorEnd || implied {
		// A connector's clause end (`connect a to b`, a flow's or a `then` succession's) is an EndFeatureMembership;
		// a declared `end` feature is a FeatureMembership whose member isEnd, as the pilot exports both.
		return "EndFeatureMembership"
	}
	if isAcceptPayload(owner, member) {
		// An accept node's payload is owned as a parameter (SysML.xtext
		// AcceptNodeDeclaration, PayloadParameterMember), as the conversion writes it.
		return "ParameterMembership"
	}
	// A body's directed feature is a FeatureMembership carrying a direction
	// (SysML.xtext UsageMember, as the pilot exports it); only `return` is a
	// ReturnParameterMembership.
	if of.returns(member) {
		return "ReturnParameterMembership"
	}
	return "FeatureMembership"
}

// expressionMembershipMetaclassName is the membership metaclass an expression element's role fixes, empty when it fixes none.
func expressionMembershipMetaclassName(member *symbols.Symbol) string {
	switch member.Expr.Role {
	case symbols.ExpressionParameter:
		if owner := member.Expr.Owner; owner != nil && owner.Expr != nil && owner.Expr.Role == symbols.ExpressionResult {
			// A constructor's result owns its argument features (KerML.xtext ConstructorResultMember).
			return "FeatureMembership"
		}
		return "ParameterMembership"
	case symbols.ExpressionResult:
		return "ReturnParameterMembership"
	case symbols.ExpressionChangeCondition, symbols.ExpressionBody:
		return "FeatureMembership"
	case symbols.ExpressionBodyResult:
		return "ResultExpressionMembership"
	case symbols.ExpressionFilterCondition:
		return "ElementFilterMembership"
	case symbols.ExpressionChainFeature:
		return "OwningMembership"
	case symbols.ExpressionGuard, symbols.ExpressionTriggerAction:
		return "TransitionFeatureMembership"
	case symbols.ExpressionPayload:
		return "ParameterMembership"
	case symbols.ExpressionTransitionSuccession:
		return "OwningMembership"
	case symbols.ExpressionConnectorEnd:
		return "EndFeatureMembership"
	case symbols.ExpressionOperand:
		switch member.Expr.Slot {
		case "condition", "whileCondition", "untilCondition":
			// An `if` or loop owns its test as a parameter (SysML.xtext ExpressionParameterMember).
			return "ParameterMembership"
		case "value":
			return "FeatureValue"
		}
		return "OwningMembership"
	case symbols.ExpressionTransitionLinkParameter, symbols.ExpressionLoopBody:
		return "ParameterMembership"
	case symbols.ExpressionAccess:
		// An assignment's target parameter nests its features (SysML.xtext TargetFeatureMember).
		return "FeatureMembership"
	case symbols.ExpressionTransitionLink:
		return "FeatureMembership"
	}
	return ""
}

// isAcceptPayload reports whether member is the accept payload an action usage owner declares —
// by its declaration, or by the ModAcceptPayload fact a recorded symbol carries instead.
func isAcceptPayload(owner, member *symbols.Symbol) bool {
	if member == nil {
		return false
	}
	if kind, ok := owner.UsageKind(); !ok || kind != ast.UsageAction {
		return false
	}
	if member.Recorded() {
		return member.Facts.Modifiers.Has(symbols.ModAcceptPayload)
	}
	payload, ok := member.Decl.(*ast.Usage)
	return ok && payload.IsAccept
}

// sysmlMembershipMetaclassName is the SysML membership kind member's
// declaration implies, or "" where the KerML kinds decide.
func (m *Model) sysmlMembershipMetaclassName(owner, member *symbols.Symbol) string {
	if m.isKerMLDoc(member) {
		return ""
	}
	if isSatisfySubjectSymbol(member) {
		return "SubjectMembership"
	}
	if _, bare := member.Decl.(*ast.Usage); !bare && stateSubactionKind(member) != "" {
		// A bare `entry;` performs an anonymous empty action (SysML.xtext EmptyActionUsage).
		return "StateSubactionMembership"
	}
	if _, ok := requirementConstraintKind(member); ok {
		if kind, _ := member.UsageKind(); kind == ast.UsageFramedConcern {
			return "FramedConcernMembership"
		}
		return "RequirementConstraintMembership"
	}
	if isVerifiedRequirementMember(member) {
		return "RequirementVerificationMembership"
	}
	if member.Recorded() && member.Facts.Node == symbols.NodeSubject {
		return "SubjectMembership"
	}
	if _, ok := member.Decl.(*ast.SubjectMember); ok {
		return "SubjectMembership"
	}
	if IsVariant(member) {
		return "VariantMembership"
	}
	kind, ok := member.UsageKind()
	if !ok {
		return ""
	}
	switch kind {
	case ast.UsageSubject:
		return "SubjectMembership"
	case ast.UsageObjective:
		return "ObjectiveMembership"
	case ast.UsageActor:
		return "ActorMembership"
	case ast.UsageStakeholder:
		return "StakeholderMembership"
	case ast.UsageViewRendering:
		return "ViewRenderingMembership"
	case ast.UsageMetadata:
		// A metadata usage in a body annotates the element owning the body
		// through an OwningMembership (SysML.xtext AnnotatingMember).
		return "OwningMembership"
	}
	if usageFlag(member, func(u *ast.Usage) bool { return u.IsStateAction() }) {
		return "StateSubactionMembership"
	}
	return ""
}

// isMetadataBodyMember reports whether member is a feature of a metadata
// annotation's body (`@M { x = 1; }`), which binds the annotation's feature
// rather than declaring a member of the annotated element.
func isMetadataBodyMember(member *symbols.Symbol) bool {
	return member.OwnerScope != nil && member.OwnerScope.Annotated() != nil
}

// usageFlag reports pred of member's usage declaration; false for any other
// declaration or a record.
func usageFlag(member *symbols.Symbol, pred func(*ast.Usage) bool) bool {
	u, ok := member.Decl.(*ast.Usage)
	return ok && pred(u)
}

// requirementConstraintKind is the RequirementConstraintKind of the membership
// through which a requirement owns member: `assumption` for an `assume`,
// `requirement` for a `require` or a framed concern; ok is false for any other
// member (SysML 8.3.19 RequirementConstraintMembership, FramedConcernMembership).
func requirementConstraintKind(member *symbols.Symbol) (kind string, ok bool) {
	if member.Recorded() {
		switch member.Facts.Node {
		case symbols.NodeAssume:
			return "assumption", true
		case symbols.NodeRequire:
			return "requirement", true
		case symbols.NodeUsage:
			if member.Facts.UsageKind == ast.UsageFramedConcern {
				return "requirement", true
			}
			switch member.Facts.Keyword {
			case "assume":
				return "assumption", true
			case "require":
				return "requirement", true
			}
		}
		return "", false
	}
	switch d := member.Decl.(type) {
	case *ast.AssumeMember:
		return "assumption", true
	case *ast.RequireMember:
		return "requirement", true
	case *ast.Usage:
		if d.Kind == ast.UsageFramedConcern {
			return "requirement", true
		}
		if !d.IsRequirementConstraint() {
			return "", false
		}
		if d.Keyword == "assume" || d.PrefixKeyword == "assume" {
			return "assumption", true
		}
		return "requirement", true
	}
	return "", false
}

// isVerifiedRequirementMember reports whether member is an objective's
// `verify r;` (SysML 8.3.19 RequirementVerificationMembership).
func isVerifiedRequirementMember(member *symbols.Symbol) bool {
	if member.Recorded() {
		return member.Facts.Node == symbols.NodeUsage && member.Facts.UsageKind == ast.UsageSatisfy &&
			member.Facts.Keyword == "verify"
	}
	return usageFlag(member, func(u *ast.Usage) bool { return u.IsVerifiedRequirement() })
}

// membershipElements is ReflectiveElements for a reflected Membership object.
func (m *Model) membershipElements(sym *symbols.Symbol, feature string) ([]*symbols.Symbol, bool) {
	rel := sym.Implicit
	owner := []*symbols.Symbol{rel.Owner}
	member := []*symbols.Symbol{rel.Member}
	empty := []*symbols.Symbol{}
	switch feature {
	case "owner":
		return noRelationshipOwner()
	case "source", "membershipOwningNamespace", "owningRelatedElement", "owningType", "type":
		if feature == "owningType" || feature == "type" {
			if !m.reflectiveMetaclassConforms(sym, "FeatureMembership") {
				return nil, false
			}
		}
		return owner, true
	case "target", "memberElement", "ownedMemberElement", "ownedRelatedElement":
		return member, true
	case "relatedElement":
		return []*symbols.Symbol{rel.Owner, rel.Member}, true
	case "ownedMemberFeature", "feature", "ownedFeature":
		if !m.reflectiveMetaclassConforms(sym, "FeatureMembership") {
			return nil, false
		}
		return member, true
	case "ownedMemberParameter":
		if !m.reflectiveMetaclassConforms(sym, "ParameterMembership") {
			return nil, false
		}
		return member, true
	case "featureWithValue":
		if !m.reflectiveMetaclassConforms(sym, "FeatureValue") {
			return nil, false
		}
		return owner, true
	case "value":
		if !m.reflectiveMetaclassConforms(sym, "FeatureValue") {
			return nil, false
		}
		return member, true
	case "ownedResultExpression":
		if !m.reflectiveMetaclassConforms(sym, "ResultExpressionMembership") {
			return nil, false
		}
		return member, true
	case "ownedConstraint", "ownedRequirement", "ownedConcern", "ownedSubjectParameter",
		"ownedObjectiveRequirement", "ownedActorParameter", "ownedStakeholderParameter",
		"ownedVariantUsage", "ownedRendering", "action", "transitionFeature":
		if !m.reflectiveMetaclassConforms(sym, sysmlMembershipOwnedEnd[feature]) {
			return nil, false
		}
		return member, true
	case "referencedConstraint", "referencedConcern", "verifiedRequirement", "referencedRendering":
		if !m.reflectiveMetaclassConforms(sym, sysmlMembershipReferencedEnd[feature]) {
			return nil, false
		}
		return m.referencedConstraintOf(rel.Member, feature), true
	case "ownedRelationship", "ownedElement", "ownedAnnotation", "owningRelationship", "owningMembership",
		"owningNamespace", "documentation", "textualRepresentation", "ownedImport", "ownedMembership":
		// A membership owns its member through no relationship of its own, so
		// Element::ownedElement (ownedRelationship.ownedRelatedElement) is empty.
		return empty, true
	}
	return nil, false
}

// sysmlMembershipOwnedEnd is the metaclass declaring each SysML membership's
// owned-member end, each a redefinition of OwningMembership::ownedMemberElement.
var sysmlMembershipOwnedEnd = map[string]string{
	"ownedConstraint":           "RequirementConstraintMembership",
	"ownedRequirement":          "RequirementVerificationMembership",
	"ownedConcern":              "FramedConcernMembership",
	"ownedSubjectParameter":     "SubjectMembership",
	"ownedObjectiveRequirement": "ObjectiveMembership",
	"ownedActorParameter":       "ActorMembership",
	"ownedStakeholderParameter": "StakeholderMembership",
	"ownedVariantUsage":         "VariantMembership",
	"ownedRendering":            "ViewRenderingMembership",
	"action":                    "StateSubactionMembership",
	"transitionFeature":         "TransitionFeatureMembership",
}

// sysmlMembershipReferencedEnd is the metaclass declaring each SysML
// membership's referenced end: the feature the owned member's reference
// subsetting targets, else the owned member itself.
var sysmlMembershipReferencedEnd = map[string]string{
	"referencedConstraint": "RequirementConstraintMembership",
	"referencedConcern":    "FramedConcernMembership",
	"verifiedRequirement":  "RequirementVerificationMembership",
	"referencedRendering":  "ViewRenderingMembership",
}

// referencedConstraintOf is the element a membership's owned member stands for:
// the target of its reference subsetting when it has one, else the member
// itself (SysML 8.3.19 deriveRequirementConstraintMembershipReferencedConstraint).
func (m *Model) referencedConstraintOf(member *symbols.Symbol, feature string) []*symbols.Symbol {
	if target := m.referenceSubsettingTarget(member); target != nil {
		return []*symbols.Symbol{target}
	}
	return []*symbols.Symbol{member}
}

// referenceSubsettingTarget is the feature member's owned reference subsetting
// targets (`verify r;`, `require r;`, `satisfy r;`), or nil for a member
// declaring its own constraint or whose reference does not resolve.
func (m *Model) referenceSubsettingTarget(member *symbols.Symbol) *symbols.Symbol {
	if member.Recorded() {
		if target := m.recordedElement(member.Facts.References); target != nil {
			return target
		}
		for _, kind := range []ast.RelationshipKind{ast.RelReferences, ast.RelSubsets} {
			if targets := m.RecordedRelationshipTargets(member, kind); len(targets) > 0 {
				return targets[0]
			}
		}
		return nil
	}
	switch d := member.Decl.(type) {
	case *ast.Usage:
		if rel := d.ReferenceSubsetting(); rel != nil {
			return m.RelationshipTarget(member, rel)
		}
	case *ast.AssumeMember:
		if d.Reference != nil {
			target, ok := m.resolver.ResolveQualified(member.OwnerScope, d.Reference)
			if ok {
				return target
			}
		}
	case *ast.RequireMember:
		if d.Reference != nil {
			target, ok := m.resolver.ResolveQualified(member.OwnerScope, d.Reference)
			if ok {
				return target
			}
		}
	}
	return nil
}

// membershipValue is reflectiveFeatureValue for a reflected Membership object.
func (m *Model) membershipValue(sym *symbols.Symbol, feature string) (symbols.FilterValue, bool) {
	rel := sym.Implicit
	switch feature {
	case "memberName", "ownedMemberName":
		return stringOrEmpty(m.EffectiveNameOf(rel.Member)), true
	case "memberShortName", "ownedMemberShortName":
		return stringOrEmpty(m.EffectiveShortNameOf(rel.Member)), true
	case "visibility":
		if rel.Member == nil {
			// `entry;` owns no member: its visibility is the membership's own.
			return m.visibilityValue(sym.Visibility), true
		}
		if expr := rel.Member.Expr; expr != nil && expr.Role == symbols.ExpressionFilterCondition {
			// An ElementFilterMembership's visibility is the one its MemberPrefix states (KerML 8.2.3.4.1).
			_, written := filterMemberStating(expr.Owner, rel.Member.Decl)
			return m.visibilityValue(written), true
		}
		return m.visibilityValue(rel.Member.Visibility), true
	case "isDefault", "isInitial":
		if !isValueExpressionSymbol(rel.Member) {
			break
		}
		_, isDefault, isInitial, _ := featureValueOf(rel.Owner)
		if feature == "isDefault" {
			return boolValue(isDefault), true
		}
		return boolValue(isInitial), true
	case "kind":
		if m.reflectiveMetaclassConforms(sym, "RequirementConstraintMembership") {
			// A RequirementVerificationMembership has kind = requirement (SysML 8.3.19).
			kind, ok := requirementConstraintKind(rel.Member)
			if !ok {
				kind = "requirement"
			}
			return m.enumLiteralValue(m.sysmlMetaclass("RequirementConstraintKind"), kind)
		}
		if m.reflectiveMetaclassConforms(sym, "StateSubactionMembership") {
			return m.enumLiteralValue(m.sysmlMetaclass("StateSubactionKind"), subactionKindOf(rel))
		}
		if kind, ok := m.transitionFeatureKind(rel.Owner, rel.Member); ok {
			return m.enumLiteralValue(m.sysmlMetaclass("TransitionFeatureKind"), kind)
		}
	}
	return symbols.FilterValue{}, false
}

// stateSubactionKind is the `entry`, `do` or `exit` a state subaction member is written with.
func stateSubactionKind(member *symbols.Symbol) string {
	switch member.Keyword() {
	case "entry", "do", "exit":
		return member.Keyword()
	}
	u, ok := member.Decl.(*ast.Usage)
	if !ok {
		return ""
	}
	switch u.Keyword {
	case "entry", "do", "exit":
		return u.Keyword
	}
	return u.PrefixKeyword
}

// subactionKindOf is the StateSubactionKind of the membership rel: its member's keyword, else the
// `entry`, `do` or `exit` of its owner's body that performs the member.
func subactionKindOf(rel *symbols.ImplicitRelationship) string {
	if rel.Member == nil {
		return ""
	}
	if kind := stateSubactionKind(rel.Member); kind != "" {
		return kind
	}
	if rel.Owner != nil {
		if _, kind, ok := subactionOf(rel.Owner.Decl, rel.Member.Decl); ok {
			return kind
		}
	}
	return ""
}

// visibilityValue is the VisibilityKind literal of a declared visibility,
// `public` where none is written (KerML 8.2.3.5.1).
func (m *Model) visibilityValue(vis ast.Visibility) symbols.FilterValue {
	name := "public"
	switch vis {
	case ast.VisibilityPrivate:
		name = "private"
	case ast.VisibilityProtected:
		name = "protected"
	}
	value, _ := m.enumLiteralValue(m.kermlMetaclass("VisibilityKind"), name)
	return value
}

// enumLiteralValue is the reference value naming the literal of kind called
// name; ok is false where the library declares no such literal.
func (m *Model) enumLiteralValue(kind *symbols.Symbol, name string) (symbols.FilterValue, bool) {
	if kind == nil || name == "" {
		return symbols.FilterValue{}, false
	}
	literal, ok := m.LookupMember(kind, name)
	if !ok || literal == nil {
		return symbols.FilterValue{}, false
	}
	fqn := m.fqnOf(literal)
	if fqn == "" {
		return symbols.FilterValue{}, false
	}
	return symbols.FilterValue{Kind: symbols.FilterValueRef, RefFQN: fqn}, true
}

// enumLiteralOrEmpty is the literal of kind called name, as an enumeration-valued property reads it
// (the literal, not its name); the empty value where name is empty or the library declares none.
func (m *Model) enumLiteralOrEmpty(kind *symbols.Symbol, name string) symbols.FilterValue {
	if value, ok := m.enumLiteralValue(kind, name); ok {
		return value
	}
	return emptyValue()
}

// importElements is ReflectiveElements for a reflected Import object.
func (m *Model) importElements(sym *symbols.Symbol, feature string) ([]*symbols.Symbol, bool) {
	rel := sym.Implicit
	imp, _ := rel.Decl.(*ast.Import)
	owner := []*symbols.Symbol{rel.Owner}
	empty := []*symbols.Symbol{}
	pkg := m.filterPackageOf(sym)
	switch feature {
	case "owner":
		return noRelationshipOwner()
	case "source", "importOwningNamespace", "owningRelatedElement":
		return owner, true
	case "ownedRelatedElement", "ownedElement":
		if pkg != nil {
			return []*symbols.Symbol{pkg}, true
		}
		return empty, true
	case "ownedRelationship", "ownedAnnotation",
		"owningRelationship", "owningMembership", "owningNamespace", "documentation", "textualRepresentation":
		return empty, true
	}
	if pkg != nil {
		// An import with a filter imports the filter package it owns (SysML.xtext FilterPackage).
		switch feature {
		case "importedElement", "importedNamespace", "target":
			return []*symbols.Symbol{pkg}, true
		case "relatedElement":
			return []*symbols.Symbol{rel.Owner, pkg}, true
		}
		return nil, false
	}
	namespace := rel.Owner
	if IsFilterPackage(namespace) {
		namespace = namespace.Expr.Owner
	}
	target := m.importTarget(namespace, imp)
	if target == nil {
		return nil, false
	}
	if imp.Kind == ast.ImportMembership {
		// KerML 8.3.2.5 MembershipImport: importedMembership redefines target, importedElement is its
		// memberElement; a root-level member's is the membership its document's RootNamespace owns it through.
		if feature == "importedElement" {
			if target.Kind == symbols.SymbolAlias {
				return m.aliasMembershipElements(target, "memberElement")
			}
			return []*symbols.Symbol{target}, true
		}
		membership := m.importedMembership(target)
		if membership == nil {
			return nil, false
		}
		switch feature {
		case "importedMembership", "target":
			return []*symbols.Symbol{membership}, true
		case "relatedElement":
			return []*symbols.Symbol{rel.Owner, membership}, true
		}
		return nil, false
	}
	switch feature {
	case "importedElement", "importedNamespace", "target":
		return []*symbols.Symbol{target}, true
	case "relatedElement":
		return []*symbols.Symbol{rel.Owner, target}, true
	}
	return nil, false
}

// importedMembership is the Membership a membership import names: an alias is
// itself a Membership, any other element is reached through its owning one.
func (m *Model) importedMembership(target *symbols.Symbol) *symbols.Symbol {
	if target.Kind == symbols.SymbolAlias {
		return target
	}
	return m.OwningMembership(target)
}

// importTarget resolves the element an import names, in the importing namespace.
func (m *Model) importTarget(owner *symbols.Symbol, imp *ast.Import) *symbols.Symbol {
	if imp == nil || imp.Imported == nil || owner.Scope == nil {
		return nil
	}
	if imp.Kind == ast.ImportMembership {
		// A membership import names the membership: the member the namespace
		// declares under that name, which an alias is itself.
		if member := m.declaredMember(owner.Scope, imp.Imported); member != nil {
			return member
		}
	}
	target, ok := m.resolver.ResolveQualified(owner.Scope, imp.Imported)
	if !ok || target == nil {
		return nil
	}
	if imp.Kind == ast.ImportMembership {
		// An alias the namespace only imports is the membership named all the same (KerML 8.2.3.4.2).
		if alias, ok := m.resolver.PartAlias(imp.Imported, len(imp.Imported.Parts)-1); ok {
			return alias
		}
	}
	if resolved, ok := m.resolver.ResolveAliasTarget(target); ok && resolved != nil {
		return resolved
	}
	return target
}

// declaredMember is the member a qualified name's namespace declares under its
// last segment, an alias unfollowed; nil when the namespace does not resolve.
func (m *Model) declaredMember(scope *symbols.Scope, qn *ast.QualifiedName) *symbols.Symbol {
	if qn == nil || len(qn.Parts) < 2 {
		return nil
	}
	prefix := &ast.QualifiedName{Global: qn.Global, Parts: qn.Parts[:len(qn.Parts)-1]}
	namespace, ok := m.resolver.ResolveQualified(scope, prefix)
	if !ok || namespace == nil || namespace.Scope == nil {
		return nil
	}
	member, _ := namespace.Scope.LookupLocal(qn.Parts[len(qn.Parts)-1].Text)
	return member
}

// importValue is reflectiveFeatureValue for a reflected Import object.
func (m *Model) importValue(sym *symbols.Symbol, feature string) (symbols.FilterValue, bool) {
	imp, _ := sym.Implicit.Decl.(*ast.Import)
	if imp == nil {
		return symbols.FilterValue{}, false
	}
	// The import a filter package owns is written private and imports as the declaration's
	// kind does; `expose` and `all` belong to the import of the package (SysML.xtext FilterPackage).
	inner := IsFilterPackage(sym.Implicit.Owner)
	switch feature {
	case "isRecursive":
		return boolValue(imp.IsRecursive && m.filterPackageOf(sym) == nil), true
	case "isImportAll":
		return boolValue(imp.IsAll && !inner), true
	case "visibility":
		if inner {
			return m.visibilityValue(ast.VisibilityPrivate), true
		}
		return m.visibilityValue(imp.Visibility), true
	}
	return symbols.FilterValue{}, false
}

// importMetaclassName is the metaclass of the import a declaration states:
// a NamespaceImport or MembershipImport, or SysML's Expose kinds for `expose`.
func (m *Model) importMetaclassName(sym *symbols.Symbol) string {
	imp, _ := sym.Implicit.Decl.(*ast.Import)
	if imp == nil {
		return ""
	}
	expose := imp.IsExpose && !m.isKerMLDoc(sym.Implicit.Owner) && !IsFilterPackage(sym.Implicit.Owner)
	if imp.Kind == ast.ImportNamespace || m.filterPackageOf(sym) != nil {
		if expose {
			return "NamespaceExpose"
		}
		return "NamespaceImport"
	}
	if expose {
		return "MembershipExpose"
	}
	return "MembershipImport"
}

// inheritedMemberships returns the memberships of the members sym inherits
// (KerML 8.3.3.1 Type::inheritedMembership), each the owning membership of an
// inherited member not masked by a redefinition, in inheritance order.
func (m *Model) inheritedMemberships(sym *symbols.Symbol) []*symbols.Symbol {
	own := make(map[*symbols.Symbol]bool)
	for _, member := range ownedMembersOf(sym) {
		own[member] = true
	}
	var out []*symbols.Symbol
	for _, member := range m.membersIncludingAnonymous(sym) {
		if own[member] || m.ownerOf(member) == sym {
			continue
		}
		if membership := m.OwningMembership(member); membership != nil {
			out = append(out, membership)
		} else if member.Kind == symbols.SymbolAlias {
			out = append(out, member)
		}
	}
	return out
}

// featureMembershipsOf filters memberships to those classifying as FeatureMembership.
func (m *Model) featureMembershipsOf(memberships []*symbols.Symbol) []*symbols.Symbol {
	out := []*symbols.Symbol{}
	for _, membership := range memberships {
		if m.reflectiveMetaclassConforms(membership, "FeatureMembership") {
			out = append(out, membership)
		}
	}
	return out
}

// namespaceRelationshipElements is ReflectiveElements for the relationship-valued
// features of Element, Namespace and Type that the implied Membership, Import
// and Annotation objects answer; ok is false for any other feature.
func (m *Model) namespaceRelationshipElements(sym *symbols.Symbol, feature string) ([]*symbols.Symbol, bool) {
	switch feature {
	case "ownedRelationship":
		return m.OwnedRelationships(sym), true
	case "ownedAnnotation":
		out := []*symbols.Symbol{}
		return append(out, m.OwnedAnnotations(sym)...), true
	case "owningRelationship":
		if rel := m.OwningRelationship(sym); rel != nil {
			return []*symbols.Symbol{rel}, true
		}
		return []*symbols.Symbol{}, true
	case "owningMembership":
		if membership := m.OwningMembership(sym); membership != nil {
			return []*symbols.Symbol{membership}, true
		}
		return []*symbols.Symbol{}, true
	case "ownedMembership":
		if !m.reflectiveMetaclassConforms(sym, "Namespace") {
			return nil, false
		}
		return slices.Concat(m.OwnedMemberships(sym), m.includedImpliedMemberships(sym)), true
	case "ownedImport":
		if !m.reflectiveMetaclassConforms(sym, "Namespace") {
			return nil, false
		}
		return m.OwnedImports(sym), true
	case "ownedFeatureMembership":
		if !m.reflectiveMetaclassConforms(sym, "Type") {
			return nil, false
		}
		return m.featureMembershipsOf(slices.Concat(m.OwnedMemberships(sym), m.includedImpliedMemberships(sym))), true
	case "inheritedMembership":
		if !m.reflectiveMetaclassConforms(sym, "Type") {
			return nil, false
		}
		return m.inheritedMemberships(sym), true
	case "featureMembership":
		if !m.reflectiveMetaclassConforms(sym, "Type") {
			return nil, false
		}
		owned := m.featureMembershipsOf(m.OwnedMemberships(sym))
		return append(owned, m.featureMembershipsOf(m.inheritedMemberships(sym))...), true
	case "textualRepresentation":
		var reps []*symbols.Symbol
		for _, elem := range m.ownedElementsOf(sym) {
			if elem.Kind == symbols.SymbolTextualRepresentation {
				reps = append(reps, elem)
			}
		}
		return reps, true
	}
	return nil, false
}

// aliasMembershipElements is ReflectiveElements for an alias, the Membership
// it declares (KerML 8.2.3.5.2): its member is the aliased element, owned by
// the namespace declaring the alias.
func (m *Model) aliasMembershipElements(sym *symbols.Symbol, feature string) ([]*symbols.Symbol, bool) {
	owner := m.ownerOf(sym)
	owners := []*symbols.Symbol{}
	if owner != nil {
		owners = append(owners, owner)
	}
	empty := []*symbols.Symbol{}
	switch feature {
	case "owner":
		return noRelationshipOwner()
	case "source", "membershipOwningNamespace", "owningRelatedElement":
		return owners, true
	case "target", "memberElement":
		if target := m.aliasMemberElement(sym); target != nil {
			return []*symbols.Symbol{target}, true
		}
		return nil, false
	case "relatedElement":
		target := m.aliasMemberElement(sym)
		if target == nil {
			return nil, false
		}
		return append(owners, target), true
	case "ownedRelatedElement", "ownedElement", "owningRelationship", "owningMembership", "owningNamespace":
		return empty, true
	}
	return nil, false
}

// aliasMembershipValue is reflectiveFeatureValue for an alias: the member name
// and short name it declares, and its visibility.
func (m *Model) aliasMembershipValue(sym *symbols.Symbol, feature string) (symbols.FilterValue, bool) {
	switch feature {
	case "name", "declaredName", "shortName", "declaredShortName", "qualifiedName":
		// The alias names its member; the Membership itself declares no identifier.
		return emptyValue(), true
	case "memberName":
		return stringOrEmpty(SimpleSymbolName(sym)), true
	case "memberShortName":
		return stringOrEmpty(sym.ShortName), true
	case "visibility":
		return m.visibilityValue(sym.Visibility), true
	}
	return symbols.FilterValue{}, false
}

// aliasMemberElement is the element an alias names, from its declaration or its record.
func (m *Model) aliasMemberElement(sym *symbols.Symbol) *symbols.Symbol {
	if sym.Recorded() {
		return m.recordedElement(sym.Facts.Alias)
	}
	if target, ok := m.resolver.ResolveAliasTarget(sym); ok {
		return target
	}
	return nil
}

// clausePosition is where a head clause at offset sits among items in source order:
// before the first body item past it, else last.
func clausePosition(items []*symbols.Symbol, offset int) int {
	for i, item := range items {
		if item.DeclSpan.Len > 0 && item.DeclSpan.Offset > offset {
			return i
		}
	}
	return len(items)
}

// firstMarkerStart is the member the marker binds to in the body declaring it (an
// inherited marker binds where it was written, not in the inheritor), or nil.
func (m *Model) firstMarkerStart(owner, marker *symbols.Symbol) *symbols.Symbol {
	scope := owner.Scope
	if marker.OwnerScope != nil {
		scope = marker.OwnerScope
	}
	if node, ok := marker.Decl.(*ast.InitialNode); ok {
		start, _ := m.resolver.ResolveInitial(scope, node)
		return start
	}
	start, _ := m.resolver.ResolveInitialMember(scope, marker.Name)
	return start
}
