package symbols

import "github.com/Open-MBEE/OpenSysML/internal/syntax/ast"

// ImplicitForm is the kind of relationship an ImplicitRelationship reflects:
// a clause written on its owner, or a Membership, Annotation or Import the
// abstract syntax implies for a declaration the notation writes without one.
type ImplicitForm uint8

const (
	// ImplicitWritten reflects a relationship clause written on Owner
	// (`:> A`, `: T`, `subsets f`, …).
	ImplicitWritten ImplicitForm = iota
	// ImplicitMembership reflects the OwningMembership through which Owner, a
	// namespace, owns Member (KerML 8.3.2.5).
	ImplicitMembership
	// ImplicitOwnedAnnotation reflects an Annotation Owner owns as the
	// annotated element, whose annotating element Member it owns through it
	// (`#M` prefix metadata, an annotating element in a relationship body).
	ImplicitOwnedAnnotation
	// ImplicitAnnotatingRelationship reflects an Annotation the annotating
	// element Owner owns for its `about` clause naming Member.
	ImplicitAnnotatingRelationship
	// ImplicitImport reflects the Import declared by Decl in the namespace Owner.
	ImplicitImport
	// ImplicitPortConjugation reflects the PortConjugation the conjugated port
	// definition Owner owns back to the port definition Member it conjugates
	// (SysML 8.3.11.3).
	ImplicitPortConjugation
	// ImplicitReferenceMembership reflects the Membership (not owning) an
	// expression Owner holds to the element Member it names at Slot (KerML
	// 8.2.5.8.3 FeatureReferenceMember; an invocation's function; a chain's target).
	ImplicitReferenceMembership
	// ImplicitFeatureChaining reflects the FeatureChaining a chain feature
	// Owner holds to one Member of its chain, at Slot `fc%d` (KerML 8.3.3.3.3).
	ImplicitFeatureChaining
	// ImplicitMetadataBodyRedefinition reflects the Redefinition a metadata body
	// feature Owner implies to the Member its name restates (SysML.xtext MetadataBodyUsage).
	ImplicitMetadataBodyRedefinition
	// ImplicitTypeArgumentTyping reflects the FeatureTyping to the type Member an expression names: of a
	// test's type-argument parameter Owner (SysML.xtext TypeReferenceMember), or a cast or extent's result.
	ImplicitTypeArgumentTyping
	// ImplicitParameterRedefinition reflects the Redefinition a named argument's feature Owner has to
	// the Member it names: a feature of the instantiated type or a parameter of what is invoked.
	ImplicitParameterRedefinition
	// ImplicitSuccessionEndReference reflects the ReferenceSubsetting the target end Owner of a
	// `then x;` succession holds to the Member it reaches, as the conversion mints it (end1's `rs`).
	ImplicitSuccessionEndReference
	// ImplicitShorthandReference reflects the ReferenceSubsetting a feature Owner stated by name alone
	// (`require r;`, `assume r;`, `variant x;`) holds to the Member it names (SysML.xtext OwnedReference).
	ImplicitShorthandReference
	// ImplicitImplied reflects a relationship a semantic constraint implies of Owner (KerML 8.4.2): Kind is
	// its family, Member its target, Ordinal its position among the implied relationships of that family.
	ImplicitImplied
)

// ImplicitRelationship is a relationship the abstract syntax holds as an
// element of its own but the notation writes as part of its owner (KerML
// 8.3.2, 8.3.3). The symbol that carries it is synthesized by the reflective
// layer and is never registered in a scope or index.
type ImplicitRelationship struct {
	Owner      *Symbol              // the element the relationship is written on (owningRelatedElement)
	Ordinal    int                  // position among Owner's relationships of the same Form
	Kind       ast.RelationshipKind // the notation's relationship kind (ImplicitWritten)
	Conjugated bool                 // the `~` of a conjugation or conjugated typing
	Node       *ast.Relationship    // the written edge; nil when Owner is recorded
	Form       ImplicitForm         // what the relationship is
	Member     *Symbol              // the element at the other end of a membership or annotation
	Decl       ast.Node             // the import declaration of an ImplicitImport, the `first x;` marker of an ImplicitReferenceMembership
	Slot       string               // the position the conversion names an ImplicitReferenceMembership by
	Implied    bool                 // a semantic constraint implies it: it exists only once implied relationships are included
}

// ImplicitOrdinal is the position sym's written relationship holds among its
// owner's relationships, or -1 for an ordinary symbol. It keeps two
// relationships of one recorded owner, which share a declaration span, from
// ordering equal.
func (s *Symbol) ImplicitOrdinal() int {
	if s == nil || s.Implicit == nil {
		return -1
	}
	return s.Implicit.Ordinal
}

// ImplicitWrittenRelationship reports whether sym reflects a relationship
// clause written on its owner, rather than an implied membership, annotation
// or import.
func (s *Symbol) ImplicitWrittenRelationship() bool {
	return s != nil && s.Implicit != nil && s.Implicit.Form == ImplicitWritten
}

// ImplicitShorthandChain reports whether sym reflects the reference subsetting a feature stated as a
// feature chain alone (`require h.r1;`), whose target is the chain.
func (s *Symbol) ImplicitShorthandChain() bool {
	return s != nil && s.Implicit != nil && s.Implicit.Form == ImplicitShorthandReference && s.Implicit.Node != nil
}

// ImpliedRelationship reports whether sym reflects a relationship a semantic constraint implies, or the
// membership of an element held for one: it exists only once implied relationships are included (KerML 8.4.2).
func (s *Symbol) ImpliedRelationship() bool {
	return s != nil && s.Implicit != nil && s.Implicit.Implied
}
