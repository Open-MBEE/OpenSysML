package semantics

import (
	"fmt"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// ImplicitRelationships returns the specialization-family relationship objects
// sym owns — the relationships written as notation on its declaration, each
// reflected as an element of its own (KerML 8.3.3) — in textual order. The
// objects are synthesized per model, memoized so every call returns the same
// pointers, and are never registered in a scope or index. Kinds outside the
// family still consume their ordinal, so AST and recorded owners enumerate
// alike.
func (m *Model) ImplicitRelationships(sym *symbols.Symbol) []*symbols.Symbol {
	if m == nil || sym == nil || sym.Implicit != nil {
		return nil
	}
	defer m.own(sym).LeaveDoc()
	if cached, ok := m.implicitRels[sym]; ok {
		return cached
	}
	journal(m, m.implicitRels, sym, sym.Decl)
	out := m.implicitRelationshipsOf(sym)
	m.implicitRels[sym] = out
	return out
}

// implicitRelationshipsOf enumerates sym's written relationships: among the
// non-nil entries of RelationshipsOf for a declaration, among the recorded
// facts at the matching ordinals for a record.
func (m *Model) implicitRelationshipsOf(owner *symbols.Symbol) []*symbols.Symbol {
	var out []*symbols.Symbol
	if owner.Chain != nil {
		return m.chainTargetChainings(owner)
	}
	if owner.IsConjugatedPortDefinition() {
		if original := owner.OwnerScope.Owner(); original != nil {
			out = append(out, portConjugationSymbol(owner, original))
		}
		return out
	}
	if owner.Recorded() {
		return m.recordedImplicitRelationships(owner)
	}
	ordinal, chained := 0, false
	rels := RelationshipsOf(owner)
	for i, rel := range rels {
		if rel == nil {
			continue
		}
		if implicitRelationshipKind(rel.Kind) && !IncludeUseCaseEcho(rels, i) {
			out = append(out, implicitRelationshipSymbol(owner, ordinal, rel.Kind, rel.Conjugated, rel))
		}
		if rel.Kind == ast.RelChains && !chained {
			// The `chains a.b` clauses are one FeatureChaining per feature they are written as (KerML 8.3.3.3.3).
			chained = true
			out = m.withFeatureChainings(owner, out)
		}
		ordinal++
	}
	// A metadata body feature without a `:>>` clause redefines the metadata
	// type's feature its name restates (KerML 7.4.7; SysML.xtext MetadataBodyUsage).
	for _, target := range m.implicitMetadataBodyRedefinitions(owner) {
		out = append(out, &symbols.Symbol{
			Kind:     symbols.SymbolRelationship,
			DocName:  owner.DocName,
			DeclSpan: owner.DeclSpan,
			Implicit: &symbols.ImplicitRelationship{
				Owner: owner, Ordinal: ordinal, Kind: ast.RelRedefines,
				Form: symbols.ImplicitMetadataBodyRedefinition, Member: target,
			},
		})
		ordinal++
	}
	// `x @ T` and `x istype T` type an in parameter with no value by T (SysML.xtext TypeReferenceMember);
	// `x as T` and `all T` type the result by it (TypeResultMember), as the conversion writes both.
	if target := m.typeArgumentType(owner); target != nil {
		out = append(out, &symbols.Symbol{
			Kind:     symbols.SymbolRelationship,
			DocName:  owner.DocName,
			DeclSpan: owner.DeclSpan,
			Implicit: &symbols.ImplicitRelationship{
				Owner: owner, Ordinal: ordinal, Kind: ast.RelTyping,
				Form: symbols.ImplicitTypeArgumentTyping, Member: target,
			},
		})
		ordinal++
	}
	// A named argument's feature redefines the feature it names: of the instantiated type
	// (KerML 8.3.4.8.3 ConstructorExpression) or of what is invoked (8.3.4.8.5).
	for _, formal := range m.namedArgumentRedefinitions(owner) {
		out = append(out, &symbols.Symbol{
			Kind:     symbols.SymbolRelationship,
			DocName:  owner.DocName,
			DeclSpan: owner.DeclSpan,
			Implicit: &symbols.ImplicitRelationship{
				Owner: owner, Ordinal: ordinal, Kind: ast.RelRedefines,
				Form: symbols.ImplicitParameterRedefinition, Member: formal,
			},
		})
		ordinal++
	}
	out = withEndReference(owner, out, ordinal)
	if target, stated := m.flowEndReference(owner); stated {
		// A flow's end reference-subsets the feature before the last it names (SysML.xtext FlowEndMember).
		out = append(out, &symbols.Symbol{
			Kind:     symbols.SymbolRelationship,
			DocName:  owner.DocName,
			DeclSpan: owner.DeclSpan,
			Implicit: &symbols.ImplicitRelationship{
				Owner: owner, Ordinal: ordinal, Kind: ast.RelReferences,
				Form: symbols.ImplicitSuccessionEndReference, Member: target,
			},
		})
		ordinal++
	}
	if _, ok := symbols.ImpliedFlowEndFeatureIndex(owner); ok {
		// The ReferenceUsage a flow's end owns redefines the last feature the end names (FlowFeatureMember).
		out = append(out, &symbols.Symbol{
			Kind:     symbols.SymbolRelationship,
			DocName:  owner.DocName,
			DeclSpan: owner.DeclSpan,
			Implicit: &symbols.ImplicitRelationship{
				Owner: owner, Ordinal: ordinal, Kind: ast.RelRedefines,
				Form: symbols.ImplicitMetadataBodyRedefinition, Member: m.flowEndFeatureRedefinition(owner),
			},
		})
		ordinal++
	}
	if target, stated := m.successionEndReference(owner); stated {
		// A chained target (`then a.b`) is the chain Feature the end's ReferenceSubsetting owns (chainTargetFeature).
		var node *ast.Relationship
		if chain := chainNode(dottedTargetChain(successionEndTarget(owner))); chain != nil {
			node = impliedRelationship(ast.RelReferences, chain)
		}
		out = append(out, &symbols.Symbol{
			Kind:     symbols.SymbolRelationship,
			DocName:  owner.DocName,
			DeclSpan: owner.DeclSpan,
			Implicit: &symbols.ImplicitRelationship{
				Owner: owner, Ordinal: ordinal, Kind: ast.RelReferences, Node: node,
				Form: symbols.ImplicitSuccessionEndReference, Member: target,
			},
		})
		ordinal++
	}
	if target := m.shorthandReference(owner); target != nil {
		// A shorthand written as a chain (`require h.r1;`) carries it, to reference the chain as a whole.
		var written *ast.Relationship
		if chain := chainNode(referenceSubsettingTarget(owner)); chain != nil {
			written = connectorEndAttachment(chain)
		}
		out = append(out, &symbols.Symbol{
			Kind:     symbols.SymbolRelationship,
			DocName:  owner.DocName,
			DeclSpan: owner.DeclSpan,
			Implicit: &symbols.ImplicitRelationship{
				Owner: owner, Ordinal: ordinal, Kind: ast.RelReferences,
				Form: symbols.ImplicitShorthandReference, Member: target, Node: written,
			},
		})
		ordinal++
	}
	// A multiplicity member's `subsets` is its one written relationship, held on
	// the declaration rather than in a Relationships list.
	if decl, ok := owner.Decl.(*ast.MultiplicityDecl); ok && decl.Subsets != nil {
		out = append(out, implicitRelationshipSymbol(owner, ordinal, ast.RelSubsets, false, nil))
	}
	return out
}

// recordedImplicitRelationships is the implicit relationships a recorded symbol's facts hold.
func (m *Model) recordedImplicitRelationships(owner *symbols.Symbol) []*symbols.Symbol {
	var out []*symbols.Symbol
	chained := false
	for ordinal, rel := range owner.Facts.Relationships {
		if implicitRelationshipKind(rel.Kind) && !rel.Echo {
			out = append(out, implicitRelationshipSymbol(owner, ordinal, rel.Kind, rel.Conjugated, nil))
		}
		if rel.Kind == ast.RelChains && !chained {
			chained = true
			out = m.withFeatureChainings(owner, out)
		}
	}
	return out
}

// withFeatureChainings appends the FeatureChaining of each feature owner's `chains` clauses are
// written as (KerML 8.3.3.3.3), targeting the feature where it resolves.
func (m *Model) withFeatureChainings(owner *symbols.Symbol, out []*symbols.Symbol) []*symbols.Symbol {
	written, resolved := m.declaredChain(owner)
	for link := 0; link < written; link++ {
		var target *symbols.Symbol
		if link < len(resolved) {
			target = resolved[link]
		}
		out = append(out, featureChainingSymbol(owner, link, target))
	}
	return out
}

// withEndReference appends the reference subsetting an end implies, which takes no ordinal of its own.
func withEndReference(owner *symbols.Symbol, out []*symbols.Symbol, ordinal int) []*symbols.Symbol {
	// A connector end reference-subsets the feature it attaches to whether or
	// not a clause of its own says so (SysML v2 8.2.2.13.1).
	if end, ok := owner.Decl.(*ast.ConnectorEnd); ok {
		if target := ImpliedEndReference(end); target != nil {
			out = append(out, implicitRelationshipSymbol(owner, ordinal, ast.RelReferences, false, connectorEndAttachment(target)))
		}
	} else if target := MessageEndReference(owner); target != nil {
		// A message's end is declared by the node naming the event it relates.
		out = append(out, implicitRelationshipSymbol(owner, ordinal, ast.RelReferences, false, impliedRelationship(ast.RelReferences, target)))
	}
	return out
}

// implicitRelationshipSymbol is the synthetic symbol a written relationship
// reflects as: unnamed, owned by nothing but the element it is written on, and
// spanning that edge where the tree carries it.
func implicitRelationshipSymbol(owner *symbols.Symbol, ordinal int, kind ast.RelationshipKind, conjugated bool, node *ast.Relationship) *symbols.Symbol {
	span := owner.DeclSpan
	if node != nil {
		span = node.Span()
	}
	return &symbols.Symbol{
		Kind:     symbols.SymbolRelationship,
		DocName:  owner.DocName,
		DeclSpan: span,
		Implicit: &symbols.ImplicitRelationship{
			Owner: owner, Ordinal: ordinal, Kind: kind, Conjugated: conjugated, Node: node,
		},
	}
}

// portConjugationSymbol is the PortConjugation a conjugated port definition
// owns: its conjugatedType is the conjugate, its originalPortDefinition the
// port definition the conjugate is implied for.
func portConjugationSymbol(conjugate, original *symbols.Symbol) *symbols.Symbol {
	return &symbols.Symbol{
		Kind:     symbols.SymbolRelationship,
		DocName:  conjugate.DocName,
		DeclSpan: conjugate.DeclSpan,
		Implicit: &symbols.ImplicitRelationship{
			Owner: conjugate, Kind: ast.RelSpecializes, Conjugated: true,
			Form: symbols.ImplicitPortConjugation, Member: original,
		},
	}
}

// portConjugationElements answers a PortConjugation's element-valued features.
func portConjugationElements(sym *symbols.Symbol, feature string) ([]*symbols.Symbol, bool) {
	rel := sym.Implicit
	switch feature {
	case "source", "conjugatedType", "owningRelatedElement", "owner", "owningType":
		return []*symbols.Symbol{rel.Owner}, true
	case "target", "originalType", "originalPortDefinition":
		return []*symbols.Symbol{rel.Member}, true
	case "relatedElement":
		return []*symbols.Symbol{rel.Owner, rel.Member}, true
	case "ownedRelatedElement", "ownedRelationship", "ownedElement", "ownedAnnotation", "owningRelationship",
		"owningMembership", "owningNamespace", "documentation", "textualRepresentation":
		return []*symbols.Symbol{}, true
	}
	return nil, false
}

// IncludeUseCaseEcho reports whether rels[i] is the `includes` the parser
// echoes for `include use case uc : UC`: a RelIncludes immediately followed by
// the RelTyping whose target it repeats node-for-node. The full form carries
// no ReferenceSubsetting (SysML.xtext IncludeUseCaseUsage), so the echo is no
// relationship object — but it still holds its ordinal.
func IncludeUseCaseEcho(rels []*ast.Relationship, i int) bool {
	if i < 0 || i >= len(rels) || rels[i] == nil || rels[i].Kind != ast.RelIncludes {
		return false
	}
	for j := i + 1; j < len(rels); j++ {
		if rels[j] == nil {
			continue
		}
		return rels[j].Kind == ast.RelTyping && rels[j].Target == rels[i].Target
	}
	return false
}

// implicitRelationshipKind reports whether a written relationship kind belongs
// to the specialization family the reflective layer synthesizes objects for.
// Other written relationships keep their ordinal but get no object.
func implicitRelationshipKind(k ast.RelationshipKind) bool {
	switch k {
	case ast.RelSpecializes, ast.RelTyping, ast.RelSubsets, ast.RelRedefines,
		ast.RelReferences, ast.RelIncludes, ast.RelCrosses:
		return true
	}
	return writtenRelationshipMetaclassNames[k] != ""
}

// implicitMetaclassName is the reflective metaclass name of the relationship
// object sym reflects: the most specific metaclass the notation's kind and the
// owner's classification select (KerML 8.3.3, SysML 8.3.12).
func (m *Model) implicitMetaclassName(sym *symbols.Symbol) string {
	rel := sym.Implicit
	switch rel.Form {
	case symbols.ImplicitMembership:
		if IsFilterMembership(sym) {
			return "ElementFilterMembership"
		}
		if rel.Implied {
			return m.impliedMembershipMetaclassName(rel.Member)
		}
		return m.membershipMetaclassName(rel.Owner, rel.Member)
	case symbols.ImplicitOwnedAnnotation, symbols.ImplicitAnnotatingRelationship:
		return "Annotation"
	case symbols.ImplicitImport:
		return m.importMetaclassName(sym)
	case symbols.ImplicitPortConjugation:
		return "PortConjugation"
	case symbols.ImplicitMetadataBodyRedefinition:
		return "Redefinition"
	case symbols.ImplicitTypeArgumentTyping:
		return "FeatureTyping"
	case symbols.ImplicitParameterRedefinition:
		return "Redefinition"
	case symbols.ImplicitSuccessionEndReference, symbols.ImplicitShorthandReference:
		return "ReferenceSubsetting"
	case symbols.ImplicitReferenceMembership:
		return "Membership"
	case symbols.ImplicitFeatureChaining:
		return "FeatureChaining"
	}
	switch rel.Kind {
	case ast.RelSpecializes:
		if rel.Conjugated {
			return "Conjugation"
		}
		if m.reflectiveMetaclassConforms(rel.Owner, "Classifier") {
			return "Subclassification"
		}
		if m.reflectiveMetaclassConforms(rel.Owner, "Feature") {
			return "Subsetting"
		}
		return "Specialization"
	case ast.RelTyping:
		if rel.Conjugated {
			return "ConjugatedPortTyping"
		}
		return "FeatureTyping"
	case ast.RelSubsets:
		return "Subsetting"
	case ast.RelRedefines:
		return "Redefinition"
	case ast.RelReferences, ast.RelIncludes:
		return "ReferenceSubsetting"
	case ast.RelCrosses:
		return "CrossSubsetting"
	}
	return writtenRelationshipMetaclassNames[rel.Kind]
}

// writtenRelationshipMetaclassNames are the metaclasses of the relationship
// clauses outside the specialization family that a type or feature writes
// (KerML 8.3.3.1, 8.3.3.3).
var writtenRelationshipMetaclassNames = map[ast.RelationshipKind]string{
	ast.RelDisjoint:    "Disjoining",
	ast.RelUnions:      "Unioning",
	ast.RelIntersects:  "Intersecting",
	ast.RelDifferences: "Differencing",
	ast.RelFeaturedBy:  "TypeFeaturing",
	ast.RelInverseOf:   "FeatureInverting",
}

// implicitRelationshipMetaclass is the library metaclass element classifying
// the relationship object sym reflects, or nil where none is known.
func (m *Model) implicitRelationshipMetaclass(sym *symbols.Symbol) *symbols.Symbol {
	return m.Metaclass(m.implicitMetaclassName(sym))
}

// specializationMetaclassNames are the metaclasses that conform to KerML
// Specialization, so `specific`/`general` and Type::ownedSpecialization reach
// them all.
var specializationMetaclassNames = map[string]bool{
	"Specialization": true, "Subclassification": true,
	"FeatureTyping": true, "ConjugatedPortTyping": true,
	"Subsetting": true, "Redefinition": true,
	"ReferenceSubsetting": true, "CrossSubsetting": true,
}

// subsettingMetaclassNames are the metaclasses that conform to KerML Subsetting.
var subsettingMetaclassNames = map[string]bool{
	"Subsetting": true, "Redefinition": true,
	"ReferenceSubsetting": true, "CrossSubsetting": true,
}

// featureTypingMetaclassNames are the metaclasses that conform to KerML
// FeatureTyping.
var featureTypingMetaclassNames = map[string]bool{
	"FeatureTyping": true, "ConjugatedPortTyping": true,
}

// relationshipEndFeature reports whether feature is the source- or target-side
// end meta declares; a ConjugatedPortTyping's `portDefinition` is read apart.
func relationshipEndFeature(meta, feature string) (sourceSide, targetSide bool) {
	switch feature {
	case "subclassifier":
		sourceSide = meta == "Subclassification"
	case "typedFeature":
		sourceSide = featureTypingMetaclassNames[meta]
	case "subsettingFeature":
		sourceSide = subsettingMetaclassNames[meta]
	case "redefiningFeature":
		sourceSide = meta == "Redefinition"
	case "referencingFeature":
		sourceSide = meta == "ReferenceSubsetting"
	case "crossingFeature":
		sourceSide = meta == "CrossSubsetting"
	case "conjugatedType":
		sourceSide = meta == "Conjugation"
	case "typeDisjoined":
		sourceSide = meta == "Disjoining"
	case "typeUnioned":
		sourceSide = meta == "Unioning"
	case "typeIntersected":
		sourceSide = meta == "Intersecting"
	case "typeDifferenced":
		sourceSide = meta == "Differencing"
	case "featureOfType", "owningFeatureOfType":
		sourceSide = meta == "TypeFeaturing"
	case "featureInverted":
		sourceSide = meta == "FeatureInverting"
	case "disjoiningType":
		targetSide = meta == "Disjoining"
	case "unioningType":
		targetSide = meta == "Unioning"
	case "intersectingType":
		targetSide = meta == "Intersecting"
	case "differencingType":
		targetSide = meta == "Differencing"
	case "featuringType":
		targetSide = meta == "TypeFeaturing"
	case "invertingFeature":
		targetSide = meta == "FeatureInverting"
	case "superclassifier":
		targetSide = meta == "Subclassification"
	case "type":
		targetSide = featureTypingMetaclassNames[meta]
	case "conjugatedPortDefinition":
		targetSide = meta == "ConjugatedPortTyping"
	case "subsettedFeature":
		targetSide = subsettingMetaclassNames[meta]
	case "redefinedFeature":
		targetSide = meta == "Redefinition"
	case "referencedFeature":
		targetSide = meta == "ReferenceSubsetting"
	case "crossedFeature":
		targetSide = meta == "CrossSubsetting"
	case "originalType":
		targetSide = meta == "Conjugation"
	}
	return sourceSide, targetSide
}

// implicitRelationshipEnds resolves the ends of the relationship object sym
// reflects: its owning element as source, and the target named or, for a
// chain, denoted (chainTargetFeature); resolution is reported separately
// since an unresolved target leaves every target-side feature underived.
func (m *Model) implicitRelationshipEnds(sym *symbols.Symbol) (src, tgt *symbols.Symbol, tgtOK bool) {
	rel := sym.Implicit
	src = rel.Owner
	switch rel.Form {
	case symbols.ImplicitShorthandReference:
		if rel.Node != nil {
			tgt = m.chainTargetFeature(sym)
			return src, tgt, tgt != nil
		}
		return src, rel.Member, rel.Member != nil
	case symbols.ImplicitSuccessionEndReference:
		if rel.Node != nil {
			break
		}
		return src, rel.Member, rel.Member != nil
	case symbols.ImplicitMetadataBodyRedefinition, symbols.ImplicitTypeArgumentTyping, symbols.ImplicitParameterRedefinition,
		symbols.ImplicitImplied:
		return src, rel.Member, rel.Member != nil
	}
	if rel.Node != nil {
		// A chain target's general is the implicit chaining feature the chain
		// denotes as a whole (KerML 8.3.3.3.9), never the chain's final feature.
		if ast.IsFeatureChain(rel.Node.Target) {
			tgt = m.chainTargetFeature(sym)
			return src, tgt, tgt != nil
		}
		if attachesEnd(rel.Owner) && rel.Kind.ReferenceSubsets() {
			tgt = m.ReferencedFeature(rel.Owner)
			return src, tgt, tgt != nil
		}
		tgt = m.RelationshipTarget(rel.Owner, rel.Node)
		return src, tgt, tgt != nil
	}
	if rel.Owner.Recorded() {
		if rel.Ordinal < len(rel.Owner.Facts.Relationships) {
			facts := rel.Owner.Facts.Relationships[rel.Ordinal]
			if facts.Chain {
				tgt = m.chainTargetFeature(sym)
				return src, tgt, tgt != nil
			}
			if facts.Target.IsZero() {
				return src, nil, false
			}
			tgt = m.recordedElement(facts.Target)
			return src, tgt, tgt != nil
		}
		return src, nil, false
	}
	// The object with no written edge is a multiplicity member's `subsets`.
	tgt = m.SubsettedMultiplicity(rel.Owner)
	return src, tgt, tgt != nil
}

// relationshipMemberEnds resolves the ends of a keyword-first relationship
// member, from the tree or from its recorded facts.
func (m *Model) relationshipMemberEnds(sym *symbols.Symbol) (src, tgt *symbols.Symbol) {
	if sym.Recorded() {
		if sym.Facts.Relationship == nil {
			return nil, nil
		}
		return m.recordedElement(sym.Facts.Relationship.Source),
			m.recordedElement(sym.Facts.Relationship.Target)
	}
	member, ok := sym.Decl.(*ast.RelationshipMember)
	if !ok || m.resolver == nil {
		return nil, nil
	}
	scope := sym.OwnerScope
	if scope == nil {
		scope = sym.Scope
	}
	// A chain end names an implicit chaining feature the model has no
	// element for, so the end stays unresolved and its features stay underived.
	if !ast.IsFeatureChain(member.Source) {
		if resolved, ok := m.resolver.ResolveTarget(scope, member.Source); ok {
			src = resolved
		}
	}
	if !ast.IsFeatureChain(member.Target) {
		if resolved, ok := m.resolver.ResolveTarget(scope, member.Target); ok {
			tgt = resolved
		}
	}
	return src, tgt
}

// implicitRelationshipElements reads an element-valued feature of a reflected
// relationship object: the ends its metaclass declares, and the Element
// features a written edge answers. A feature the object's metaclass does not
// own, or one whose target side does not resolve, is underived.
func (m *Model) implicitRelationshipElements(sym *symbols.Symbol, feature string) ([]*symbols.Symbol, bool) {
	switch sym.Implicit.Form {
	case symbols.ImplicitMembership:
		return m.membershipElements(sym, feature)
	case symbols.ImplicitOwnedAnnotation, symbols.ImplicitAnnotatingRelationship:
		return m.annotationElements(sym, feature)
	case symbols.ImplicitImport:
		return m.importElements(sym, feature)
	case symbols.ImplicitPortConjugation:
		return portConjugationElements(sym, feature)
	case symbols.ImplicitReferenceMembership:
		return referenceMembershipElements(sym, feature)
	case symbols.ImplicitFeatureChaining:
		return featureChainingElements(sym, feature)
	}
	meta := m.implicitMetaclassName(sym)
	src, tgt, tgtOK := m.implicitRelationshipEnds(sym)
	source := []*symbols.Symbol{src}
	empty := []*symbols.Symbol{}
	switch feature {
	case "source":
		return source, true
	case "target":
		if tgtOK {
			return []*symbols.Symbol{tgt}, true
		}
		return nil, false
	case "relatedElement":
		if tgtOK {
			return []*symbols.Symbol{src, tgt}, true
		}
		return nil, false
	case "portDefinition":
		// The original the conjugate is of (SysML v2 8.3.12.3); the target itself when it implies no conjugate.
		if meta != "ConjugatedPortTyping" || !tgtOK {
			return nil, false
		}
		if original := OriginalPortDefinitionOf(tgt); original != nil {
			return []*symbols.Symbol{original}, true
		}
		return []*symbols.Symbol{tgt}, true
	case "owningRelatedElement", "owner":
		return source, true
	case "ownedRelatedElement":
		if sym.Implicit.Form == symbols.ImplicitImplied {
			// An implied relationship owns the chain or snapshots feature held for it alone.
			if tgt != nil && m.ImpliedRelationshipOwning(tgt) == sym {
				return []*symbols.Symbol{tgt}, true
			}
			return empty, true
		}
		// The chaining feature a chain target denotes is owned through the
		// relationship that targets it (KerML 8.3.3.3.9).
		if chain := m.chainTargetFeature(sym); chain != nil {
			return []*symbols.Symbol{chain}, true
		}
		if sym.Implicit.Form == symbols.ImplicitSuccessionEndReference && tgt != nil && tgt.Chain != nil && tgt.Chain.Flow != nil {
			// A flow's end owns the chain Feature it references through its ReferenceSubsetting.
			return []*symbols.Symbol{tgt}, true
		}
		return empty, true
	case "ownedElement":
		if tgt != nil && sym.Implicit.Form == symbols.ImplicitImplied && m.ImpliedRelationshipOwning(tgt) == sym {
			return []*symbols.Symbol{tgt}, true
		}
		return empty, true
	case "ownedRelationship", "ownedAnnotation", "owningRelationship", "owningMembership",
		"owningNamespace", "documentation", "textualRepresentation":
		return empty, true
	case "owningType":
		if meta == "Disjoining" || meta == "TypeFeaturing" {
			return nil, false
		}
	}
	return m.implicitRelationshipEndElements(meta, feature, src, tgt, tgtOK)
}

// implicitRelationshipEndElements answers the ends a reflected relationship's metaclass
// declares: the source end is the owning element, the target end what the edge resolves to.
func (m *Model) implicitRelationshipEndElements(meta, feature string, src, tgt *symbols.Symbol, tgtOK bool) ([]*symbols.Symbol, bool) {
	source := []*symbols.Symbol{src}
	empty := []*symbols.Symbol{}
	srcEnd, tgtEnd := relationshipEndFeature(meta, feature)
	switch {
	case feature == "specific" && specializationMetaclassNames[meta]:
		return source, true
	case feature == "general" && specializationMetaclassNames[meta], tgtEnd:
		if tgtOK {
			return []*symbols.Symbol{tgt}, true
		}
		return nil, false
	case srcEnd:
		return source, true
	case feature == "owningType" && (specializationMetaclassNames[meta] || meta == "Conjugation"):
		if m.reflectiveMetaclassConforms(src, "Type") {
			return source, true
		}
		return empty, true
	case feature == "owningClassifier" && meta == "Subclassification":
		if m.reflectiveMetaclassConforms(src, "Classifier") {
			return source, true
		}
		return empty, true
	case feature == "owningFeature" && (featureTypingMetaclassNames[meta] || subsettingMetaclassNames[meta]):
		if m.reflectiveMetaclassConforms(src, "Feature") {
			return source, true
		}
		return empty, true
	}
	return nil, false
}

// relationshipMemberElements reads an element-valued feature of a keyword-first
// relationship member: the ends its metaclass declares. derived is false for a
// feature the member's metaclass does not own, leaving the ordinary Element
// derivations to answer instead.
func (m *Model) relationshipMemberElements(sym *symbols.Symbol, rel symbols.RelationshipDecl, feature string) (elems []*symbols.Symbol, derived bool) {
	meta := relationshipMetaclassName(rel)
	if meta == "" {
		return nil, false
	}
	src, tgt := m.relationshipMemberEnds(sym)
	source := []*symbols.Symbol{}
	if src != nil {
		source = []*symbols.Symbol{src}
	}
	target := []*symbols.Symbol{}
	if tgt != nil {
		target = []*symbols.Symbol{tgt}
	}
	switch feature {
	case "source":
		if src == nil {
			return nil, false
		}
		return source, true
	case "target":
		if tgt == nil {
			return nil, false
		}
		return target, true
	case "relatedElement":
		if src == nil || tgt == nil {
			return nil, false
		}
		return append(append([]*symbols.Symbol{}, source...), target...), true
	case "owningRelatedElement", "ownedRelatedElement",
		"owningType", "owningClassifier", "owningFeature", "owningFeatureOfType":
		return []*symbols.Symbol{}, true
	}
	srcEnd, tgtEnd := relationshipEndFeature(meta, feature)
	switch {
	case feature == "specific" && specializationMetaclassNames[meta]:
		if src == nil {
			return nil, false
		}
		return source, true
	case feature == "general" && specializationMetaclassNames[meta], tgtEnd:
		if tgt == nil {
			return nil, false
		}
		return target, true
	case srcEnd:
		if src == nil {
			return nil, false
		}
		return source, true
	}
	return nil, false
}

// declaredRelationshipEnds reads Relationship::source, target and relatedElement of a declared
// connector or dependency, whose own ends redefine them (KerML 8.3.4.5.3, 8.3.2.2.2).
func (m *Model) declaredRelationshipEnds(sym *symbols.Symbol, feature string) ([]*symbols.Symbol, bool) {
	if dep, ok := sym.Decl.(*ast.Dependency); ok {
		switch feature {
		case "source":
			return m.dependencyEnds(sym, dep.Clients), true
		case "target":
			return m.dependencyEnds(sym, dep.Suppliers), true
		}
		return append(m.dependencyEnds(sym, dep.Clients), m.dependencyEnds(sym, dep.Suppliers)...), true
	}
	if m.reflectiveMetaclassConforms(sym, "Connector") {
		// A connector's first end resolving to nothing leaves the ends unanswered; a flow's bare end references
		// nothing by construction and drops out (`flow from a to b.y` relates b alone, its source), as the pilot derives.
		if ends := m.ConnectorRelatedFeaturesByEnd(sym); len(ends) > 0 && ends[0] == nil && !isFlowUsage(sym) && anyReferenced(ends[1:]) {
			return nil, false
		}
		return m.ReflectiveElements(sym, connectorEndRedefinition[feature])
	}
	return nil, false
}

// anyReferenced reports whether any end references a feature.
func anyReferenced(ends []*symbols.Symbol) bool {
	for _, end := range ends {
		if end != nil {
			return true
		}
	}
	return false
}

// isFlowUsage reports a `flow` (not a message), whose ends may reference nothing.
func isFlowUsage(sym *symbols.Symbol) bool {
	kind, ok := sym.UsageKind()
	return ok && kind == ast.UsageFlow && sym.Keyword() != "message"
}

// implicitRelationshipValue is what a reflected relationship object states for
// a non-element metaclass feature of it; underived for any feature its
// metaclass does not own.
func (m *Model) implicitRelationshipValue(sym *symbols.Symbol, feature string) (symbols.FilterValue, bool) {
	switch sym.Implicit.Form {
	case symbols.ImplicitMembership:
		if value, ok := m.membershipValue(sym, feature); ok {
			return value, true
		}
	case symbols.ImplicitImport:
		if value, ok := m.importValue(sym, feature); ok {
			return value, true
		}
	case symbols.ImplicitReferenceMembership:
		if value, ok := m.referenceMembershipValue(sym, feature); ok {
			return value, true
		}
	}
	switch feature {
	case "name", "declaredName", "shortName", "declaredShortName", "qualifiedName", "aliasIds":
		return emptyValue(), true
	case "isImplied":
		return boolValue(sym.Implicit.Implied), true
	case "isImpliedIncluded":
		return boolValue(m.includesImplied), true
	case "isLibraryElement":
		return m.reflectiveFeatureValue(sym.Implicit.Owner, feature)
	}
	return symbols.FilterValue{}, false
}

// implicitRelationshipValues is ReflectiveFeatureValues for a reflected
// relationship object.
func (m *Model) implicitRelationshipValues(sym *symbols.Symbol, feature string) ([]symbols.FilterValue, bool) {
	if feature == "documentation" {
		return []symbols.FilterValue{}, true
	}
	if elements, ok := m.implicitRelationshipElements(sym, feature); ok {
		values := make([]symbols.FilterValue, 0, len(elements))
		for _, element := range elements {
			fqn := m.fqnOf(element)
			if fqn == "" {
				// An unnamed end (an anonymous feature) cannot be read back,
				// so a shortened list is no answer at all.
				return nil, false
			}
			values = append(values, symbols.FilterValue{Kind: symbols.FilterValueRef, RefFQN: fqn})
		}
		return values, true
	}
	value, ok := m.implicitRelationshipValue(sym, feature)
	if !ok {
		return nil, false
	}
	if value.Kind == symbols.FilterValueEmpty {
		return nil, true
	}
	return []symbols.FilterValue{value}, true
}

// ownedImplicitRelationships are sym's reflected relationship objects whose
// reflected metaclass is one of kinds, in textual order.
func (m *Model) ownedImplicitRelationships(sym *symbols.Symbol, kinds map[string]bool) []*symbols.Symbol {
	var out []*symbols.Symbol
	for _, rels := range [][]*symbols.Symbol{m.ImplicitRelationships(sym), m.includedImpliedRelationships(sym)} {
		for _, rel := range rels {
			if kinds[m.implicitMetaclassName(rel)] {
				out = append(out, rel)
			}
		}
	}
	return out
}

var (
	conjugationMetaclass      = map[string]bool{"Conjugation": true, "PortConjugation": true}
	redefinitionMetaclass     = map[string]bool{"Redefinition": true}
	referenceSubsetting       = map[string]bool{"ReferenceSubsetting": true}
	crossSubsetting           = map[string]bool{"CrossSubsetting": true}
	typeFeaturingMetaclass    = map[string]bool{"TypeFeaturing": true}
	featureInvertingMetaclass = map[string]bool{"FeatureInverting": true}
	featureChainingMetaclass  = map[string]bool{"FeatureChaining": true}
	subclassificationKinds    = map[string]bool{"Subclassification": true}
)

// implicitOwnerElements reads an owner-side element feature: the relationship
// objects a type or feature owns by writing their notation on itself.
func (m *Model) implicitOwnerElements(sym *symbols.Symbol, feature string) ([]*symbols.Symbol, bool) {
	switch feature {
	case "ownedSpecialization":
		if !m.reflectiveMetaclassConforms(sym, "Type") {
			return nil, false
		}
		return m.ownedImplicitRelationships(sym, specializationMetaclassNames), true
	case "ownedConjugator":
		if !m.reflectiveMetaclassConforms(sym, "Type") {
			return nil, false
		}
		return m.ownedImplicitRelationships(sym, conjugationMetaclass), true
	case "ownedSubclassification":
		if !m.reflectiveMetaclassConforms(sym, "Classifier") {
			return nil, false
		}
		return m.ownedImplicitRelationships(sym, subclassificationKinds), true
	case "ownedTyping":
		if !m.reflectiveMetaclassConforms(sym, "Feature") {
			return nil, false
		}
		return m.ownedImplicitRelationships(sym, featureTypingMetaclassNames), true
	case "ownedSubsetting":
		if !m.reflectiveMetaclassConforms(sym, "Feature") {
			return nil, false
		}
		return m.ownedImplicitRelationships(sym, subsettingMetaclassNames), true
	case "ownedRedefinition":
		if !m.reflectiveMetaclassConforms(sym, "Feature") {
			return nil, false
		}
		return m.ownedImplicitRelationships(sym, redefinitionMetaclass), true
	case "ownedReferenceSubsetting":
		if !m.reflectiveMetaclassConforms(sym, "Feature") {
			return nil, false
		}
		return m.ownedImplicitRelationships(sym, referenceSubsetting), true
	case "ownedCrossSubsetting":
		if !m.reflectiveMetaclassConforms(sym, "Feature") {
			return nil, false
		}
		return m.ownedImplicitRelationships(sym, crossSubsetting), true
	}
	return nil, false
}

// chainTargetChainings are the FeatureChainings the feature a relationship's chain target
// denotes owns, one per segment the chain is written as (KerML 8.3.3.3.9); an unresolved one chains nothing.
func (m *Model) chainTargetChainings(chain *symbols.Symbol) []*symbols.Symbol {
	out := []*symbols.Symbol{}
	resolved := m.chainingFeaturesOf(chain)
	written := writtenChainLength(chain)
	for i := 0; i < written; i++ {
		var target *symbols.Symbol
		if i < len(resolved) {
			target = resolved[i]
		}
		out = append(out, featureChainingSymbol(chain, i, target))
	}
	return out
}

// WrittenChainLength is the number of segments the chain Feature chain is written as, resolved or not.
func (m *Model) WrittenChainLength(chain *symbols.Symbol) int { return writtenChainLength(chain) }

// featureChainingSymbol reflects the i-th FeatureChaining of chain, to target (nil when unresolved).
func featureChainingSymbol(chain *symbols.Symbol, i int, target *symbols.Symbol) *symbols.Symbol {
	return &symbols.Symbol{
		Kind:       symbols.SymbolRelationship,
		DocName:    chain.DocName,
		DeclSpan:   chain.DeclSpan,
		Visibility: chain.Visibility,
		Implicit: &symbols.ImplicitRelationship{
			Owner: chain, Ordinal: i, Form: symbols.ImplicitFeatureChaining,
			Member: target, Slot: fmt.Sprintf("fc%d", i),
		},
	}
}

// writtenChainLength is the number of segments a chain Feature's chain is written as.
func writtenChainLength(chain *symbols.Symbol) int {
	if chain.Chain == nil {
		return 0
	}
	if connector := chain.Chain.Connector; connector != nil {
		return len(connector.Facts.RelatedChains[chain.Chain.End])
	}
	if chain.Chain.Node == nil {
		facts, ok := recordedRelationship(chain.Chain.Relationship)
		if !ok {
			return 0
		}
		return len(facts.Path)
	}
	n := 1
	for node := chain.Chain.Node; node != nil; {
		n++
		next, ok := node.Operand.(*ast.FeatureChainExpr)
		if !ok {
			break
		}
		node = next
	}
	return n
}

// typeArgumentType is the type a classification or cast expression names (`x @ T`, `x as T`, `all T`)
// when sym is the parameter it types: the type argument's `in`, or the result of a cast or extent.
func (m *Model) typeArgumentType(sym *symbols.Symbol) *symbols.Symbol {
	if sym == nil || sym.Expr == nil || sym.Expr.Owner == nil {
		return nil
	}
	expr := sym.Expr.Owner
	var name *ast.QualifiedName
	switch sym.Expr.Role {
	case symbols.ExpressionResult:
		name = ast.ExpressionTypeResult(expr.Decl)
	case symbols.ExpressionParameter:
		_, typeArgument := ast.ExpressionOperands(expr.Decl)
		if n, ok := expr.Decl.(*ast.OperatorExpr); ok && typeArgument >= 0 && sym.Expr.Index == typeArgument {
			name = n.TypeRef
		}
	}
	if name == nil {
		return nil
	}
	return m.referencedSymbol(expr, name)
}
