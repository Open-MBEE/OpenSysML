package export

import (
	"fmt"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

// deriveNormativeGraph completes a graph written in the normative element form
// — the toolkit's interchange JSON, which mints the relationship elements this
// mapping collapses — with the collapsed properties the decoder reads, and the
// qualified names the compact form does not carry. Every addition is a triple
// this mapping's own encoder could have written, so graphs already carrying
// them gain nothing.

// owningMembershipLike reports whether a metaclass is one the decoder reads as
// an ownership edge rather than an element: the same set isMembership classifies
// before it consults names, plus the parameter memberships the toolkit writes.
func owningMembershipLike(metaclass string) bool {
	return metaclass == mFeatureValue || metaclass == mParameterMembership ||
		metaclass == mReturnParameterMembership ||
		metaclass != "" && ontology.IsAncestorOrSelf(metaclass, mOwningMembership)
}

// firstIRI returns the first IRI object the subject states under any of the
// properties, in argument order.
func firstIRI(graph *rdf.Graph, subject rdf.Term, properties ...string) rdf.Term {
	for _, property := range properties {
		for _, object := range graph.Objects(subject, rdf.SysML+property) {
			if object.IsIRI() {
				return object
			}
		}
	}
	return rdf.Term{}
}

// firstObject returns the first object the subject states under any of the
// properties, IRI or literal, in argument order.
func firstObject(graph *rdf.Graph, subject rdf.Term, properties ...string) rdf.Term {
	for _, property := range properties {
		for _, object := range graph.Objects(subject, rdf.SysML+property) {
			if object.Value != "" {
				return object
			}
		}
	}
	return rdf.Term{}
}

// portDefinitionIndex keeps the graph order of definitions a conjugated type names.
type portDefinitionIndex map[string][]portDefinitionCandidate

type portDefinitionCandidate struct {
	subject    rdf.Term
	original   rdf.Term
	definition bool
}

func newPortDefinitionIndex(graph *rdf.Graph, meta func(rdf.Term) string, subjects []rdf.Term) portDefinitionIndex {
	index := portDefinitionIndex{}
	for _, subject := range subjects {
		conjugatedType := rdf.Term{}
		if meta(subject) == mPortConjugation {
			conjugatedType = firstIRI(graph, subject, pConjugatedType)
		}
		conjugatedDefinition := firstIRI(graph, subject, pConjugatedPortDefinition)
		if conjugatedType.Value != "" {
			index[conjugatedType.Value] = append(index[conjugatedType.Value], portDefinitionCandidate{
				subject:    subject,
				original:   firstIRI(graph, subject, pOriginalPortDefinition, pOriginalType),
				definition: conjugatedDefinition == conjugatedType,
			})
		}
		if conjugatedDefinition.Value != "" && conjugatedDefinition != conjugatedType {
			index[conjugatedDefinition.Value] = append(index[conjugatedDefinition.Value], portDefinitionCandidate{
				subject:    subject,
				definition: true,
			})
		}
	}
	return index
}

// original is the PortDefinition a ConjugatedPortTyping's `~P` names.
func (index portDefinitionIndex) original(graph *rdf.Graph, meta func(rdf.Term) string, typing, conjugated rdf.Term) rdf.Term {
	if stated := firstIRI(graph, typing, pPortDefinition); stated.Value != "" && meta(stated) != mConjugatedPortTyping {
		return stated
	}
	if conjugated.Value == "" || meta(conjugated) != mConjugatedPortDefinition {
		return conjugated
	}
	for _, candidate := range index[conjugated.Value] {
		if candidate.original.Value != "" {
			return candidate.original
		}
		if candidate.definition {
			return candidate.subject
		}
	}
	if ms := firstIRI(graph, conjugated, pOwningRelationship, pOwningMembership); ms.Value != "" {
		return firstIRI(graph, ms, pOwningRelatedElement, pMembershipOwningNamespace, pOwner)
	}
	return conjugated
}

// collapsedOf is the collapsed head property a minted relationship element
// restates, for the owners this mapping collapses them on.
func collapsedOf(metaclass string) (string, bool) {
	switch metaclass {
	case mFeatureTyping, mConjugatedPortTyping:
		return "type", true
	case mSubclassification, mSpecialization:
		return "specializes", true
	case mSubsetting:
		return "subsets", true
	case mRedefinition:
		return "redefines", true
	case mReferenceSubsetting:
		return "references", true
	case mCrossSubsetting:
		return "crosses", true
	case mUnioning:
		return "unions", true
	case mIntersecting:
		return "intersects", true
	case mDifferencing:
		return "differences", true
	case mDisjoining:
		return "disjointFrom", true
	case mFeatureInverting:
		return "inverseOf", true
	case mTypeFeaturing:
		return "featuringType", true
	}
	return "", false
}

// collapsedKindsOf are the collapsed properties a materialized element of the metaclass may restate
// (relationshipSpec read the other way); a feature's `:>` is stored as specializes, materialized a Subsetting.
var collapsedKindsOf = map[string][]ast.RelationshipKind{
	mFeatureTyping:        {ast.RelTyping},
	mConjugatedPortTyping: {ast.RelTyping},
	mSubclassification:    {ast.RelSpecializes},
	mSpecialization:       {ast.RelSpecializes},
	mSubsetting:           {ast.RelSubsets, ast.RelSpecializes},
	mRedefinition:         {ast.RelRedefines},
	mReferenceSubsetting:  {ast.RelReferences},
	mCrossSubsetting:      {ast.RelCrosses},
	mUnioning:             {ast.RelUnions},
	mIntersecting:         {ast.RelIntersects},
	mDifferencing:         {ast.RelDifferences},
	mDisjoining:           {ast.RelDisjoint},
	mFeatureInverting:     {ast.RelInverseOf},
	mTypeFeaturing:        {ast.RelFeaturedBy},
	mAnnotation:           {ast.RelAnnotates},
}

// relationshipLike reports whether a metaclass is a Relationship element the
// collapsed properties materialize: implied when owned directly, a declared
// member when owned through a membership.
func relationshipLike(metaclass string) bool {
	return ontology.IsAncestorOrSelf(metaclass, "Relationship")
}

// relationshipEndHolder reports a Relationship whose collapsed properties are the ends it states; a
// connector or association is a Type too, and its `type` is derived (KerML 8.3.3.3.4 deriveFeatureType).
func relationshipEndHolder(metaclass string) bool {
	return relationshipLike(metaclass) && !ontology.IsAncestorOrSelf(metaclass, "Type")
}

// chainOwnerIndex indexes each FeatureChaining element by the chain feature
// its owningRelatedElement (or, unstated, its owner) names.
func chainOwnerIndex(graph *rdf.Graph, meta func(rdf.Term) string) map[string][]rdf.Term {
	index := map[string][]rdf.Term{}
	for _, subject := range graph.Subjects() {
		if meta(subject) != mFeatureChaining {
			continue
		}
		if owner := firstIRI(graph, subject, pOwningRelatedElement, pOwner); owner.Value != "" {
			index[owner.Value] = append(index[owner.Value], subject)
		}
	}
	return index
}

// chainLinksOf is the ordered link list the FeatureChaining elements a chain
// feature owns state: ownedRelationship order first, then indexed leftovers.
func chainLinksOf(graph *rdf.Graph, meta func(rdf.Term) string, index map[string][]rdf.Term, chain rdf.Term) ([]rdf.Term, error) {
	var links []rdf.Term
	seen := map[string]bool{}
	appendLink := func(chaining rdf.Term) error {
		if seen[chaining.Value] {
			return nil
		}
		objects := graph.Objects(chaining, rdf.SysML+pChainingFeature)
		if len(objects) != 1 {
			note := "it states no chainingFeature"
			if len(objects) > 1 {
				note = "it states more than one chainingFeature"
			}
			return &UnsupportedError{
				What: fmt.Sprintf("the FeatureChaining <%s>", chaining.Value),
				Note: note,
			}
		}
		seen[chaining.Value] = true
		links = append(links, objects[0])
		return nil
	}
	for _, chaining := range graph.Objects(chain, rdf.SysML+pOwnedRelationship) {
		if meta(chaining) == mFeatureChaining {
			if err := appendLink(chaining); err != nil {
				return nil, err
			}
		}
	}
	for _, chaining := range index[chain.Value] {
		if err := appendLink(chaining); err != nil {
			return nil, err
		}
	}
	return links, nil
}

// chainFeatureIn reports whether subject is an unnamed Feature owning
// FeatureChainings: the feature chain `a.b` an expression reaches or invokes.
func chainFeatureIn(graph *rdf.Graph, meta func(rdf.Term) string, index map[string][]rdf.Term, subject rdf.Term) (bool, error) {
	_, ok, err := chainTextIn(graph, meta, index, nil, subject)
	return ok, err
}

// declaredMember reports whether a type or namespace owns subject as a member it declares,
// which an unnamed `feature chains a.b;` is and the chain a relationship or expression owns is not.
func declaredMember(graph *rdf.Graph, meta func(rdf.Term) string, subject rdf.Term) bool {
	membership := firstIRI(graph, subject, pOwningMembership, pOwningRelationship)
	if m := meta(membership); m != mOwningMembership && m != mFeatureMembership {
		return false
	}
	owner := meta(firstIRI(graph, membership, pMembershipOwningNamespace, pOwningRelatedElement, pOwner))
	return owner != "" && !expressionMetaclasses[owner]
}

// chainTextIn writes the chain `a.b.c` an unnamed Feature's FeatureChainings
// spell, as notation: each segment its declared name or, through unresolved,
// the name the writer could not resolve to an element of the document.
func chainTextIn(graph *rdf.Graph, meta func(rdf.Term) string, index map[string][]rdf.Term, unresolved map[string]string, subject rdf.Term) (string, bool, error) {
	if meta(subject) == "" || !ontology.IsAncestorOrSelf(meta(subject), mFeature) {
		return "", false, nil
	}
	if _, named := graph.Lexical(subject, rdf.SysML+pDeclaredName); named || declaredMember(graph, meta, subject) {
		return "", false, nil
	}
	return chainLinksText(graph, meta, index, unresolved, subject)
}

// chainLinksText writes the chain `a.b.c` the FeatureChainings subject owns spell.
func chainLinksText(graph *rdf.Graph, meta func(rdf.Term) string, index map[string][]rdf.Term, unresolved map[string]string, subject rdf.Term) (string, bool, error) {
	features, err := chainLinksOf(graph, meta, index, subject)
	if err != nil {
		return "", false, err
	}
	var segments []string
	for _, feature := range features {
		if feature.IsIRI() {
			if name, ok := graph.Lexical(feature, rdf.SysML+pDeclaredName); ok {
				segments = append(segments, nameText(name))
			} else if name, ok := addressOf(graph, feature); ok {
				segments = append(segments, lastSegmentText(name))
			} else if name := unresolved[feature.Value[strings.LastIndex(feature.Value, ":")+1:]]; name != "" {
				if _, qualified := source.QualifiedNameSegments(name); qualified {
					segments = append(segments, lastSegmentText(name))
				} else {
					// The writer left a chain unresolved whole; its text is the segment.
					segments = append(segments, name)
				}
			}
		} else if feature.IsLiteral() {
			segments = append(segments, qualifiedNameText(canonicalName(feature.Value)))
		}
	}
	return strings.Join(segments, "."), len(segments) > 0, nil
}

// lastSegmentText writes the last segment of a qualified name as notation.
func lastSegmentText(qname string) string {
	segments := naming.Segments(qname)
	return nameText(identityName(segments[len(segments)-1]))
}

// deriveNormativeGraph normalizes the owned graph in place, removing stated
// defaults and deriving the collapsed properties this mapping reads.
func deriveNormativeGraph(graph *rdf.Graph, metaclasses map[rdf.Term]string) (*rdf.Graph, map[string]bool, error) {
	meta := func(t rdf.Term) string { return rdf.LocalName(metaclasses[t]) }
	chainIndex := chainOwnerIndex(graph, meta)
	// An external writer's element form has its stated defaults dropped and its
	// collapsed properties derived; a graph minted to this mapping states only what it means.
	elementForm := externalElementForm(graph)
	graph, err := dropStatedDefaults(graph, meta, elementForm, chainIndex)
	if err != nil {
		return nil, nil, err
	}
	// A name the element form restates for the unnamed is dropped above, so it is not stated.
	statedNames := map[string]bool{}
	for _, subject := range graph.Subjects() {
		if hasAddress(graph, subject) {
			statedNames[subject.Value] = true
		}
	}
	if !elementForm {
		return graph, statedNames, nil
	}
	portDefinitions := newPortDefinitionIndex(graph, meta, graph.Subjects())
	n := &normalizer{
		graph:             graph,
		meta:              meta,
		chainIndex:        chainIndex,
		portDefinitions:   portDefinitions,
		elementForm:       elementForm,
		memberOwner:       map[string]rdf.Term{},
		memberMembership:  map[string]rdf.Term{},
		nodeMember:        map[string]bool{},
		nodeOwner:         map[string]rdf.Term{},
		membershipSubject: map[string]bool{},
		ownerMembers:      map[string][]rdf.Term{},
		writtenMembers:    map[string][]rdf.Term{},
		qname:             map[string]string{},
		visiting:          map[string]bool{},
	}
	n.indexMemberships()
	n.orderMembers()
	n.collapseRelationships()
	n.collapseLiteralRelationships()
	deriveControlNodeParts(graph, meta)
	if err := n.placeUnderControlNodes(); err != nil {
		return nil, nil, err
	}
	if err := n.deriveChainingFeatures(); err != nil {
		return nil, nil, err
	}
	if err := n.deriveReferents(); err != nil {
		return nil, nil, err
	}
	if err := n.deriveChainsClauses(); err != nil {
		return nil, nil, err
	}
	n.deriveMultiplicities()
	n.deriveSuccessionEnds()
	n.stateMemberIndices()
	n.markBodies()
	n.deriveSatisfySubjects()
	n.deriveQualifiedNames()
	deriveTransitionHeads(graph, meta)
	deriveAssignmentOperands(graph, meta)
	n.derivePerformExpressions()
	n.deriveTerminateTargets()
	n.markImplicitKinds()
	return graph, statedNames, nil
}

// normalizer carries the element-form graph through the derivation passes
// and the membership indexes they share: member -> owner, the membership that
// owns each member, which members are expression-tree nodes rather than body
// members, and each owner's members in positional order.
type normalizer struct {
	graph             *rdf.Graph
	meta              func(rdf.Term) string
	chainIndex        map[string][]rdf.Term
	portDefinitions   portDefinitionIndex
	elementForm       bool
	memberOwner       map[string]rdf.Term
	memberMembership  map[string]rdf.Term
	nodeMember        map[string]bool
	nodeOwner         map[string]rdf.Term
	membershipSubject map[string]bool
	ownerMembers      map[string][]rdf.Term
	// writtenMembers is ownerMembers with every restating Membership in its place, for the owners that have one.
	writtenMembers map[string][]rdf.Term
	qname          map[string]string
	visiting       map[string]bool
	roots          []rdf.Term
}

func (n *normalizer) chainFeature(t rdf.Term) (bool, error) {
	return chainFeatureIn(n.graph, n.meta, n.chainIndex, t)
}

// indexMemberships indexes the owning memberships: member -> owner, and which
// memberships own expression parts rather than element members.
func (n *normalizer) indexMemberships() {
	graph, meta, memberOwner, memberMembership, nodeMember, nodeOwner, membershipSubject, ownerMembers := n.graph, n.meta, n.memberOwner, n.memberMembership, n.nodeMember, n.nodeOwner, n.membershipSubject, n.ownerMembers
	for _, subject := range graph.Subjects() {
		m := meta(subject)
		if !owningMembershipLike(m) {
			continue
		}
		membershipSubject[subject.Value] = true
		owner := firstIRI(graph, subject, pMembershipOwningNamespace, pOwningRelatedElement, pOwner)
		member := firstIRI(graph, subject, pMemberElement, pOwnedMemberElement, pOwnedMemberFeature,
			pOwnedVariantUsage, pOwnedResultExpression, pOwnedMemberParameter, pOwnedRelatedElement)
		if owner.Value == "" || member.Value == "" {
			continue
		}
		// Spell out the single ends a sparse graph omits; identical triples
		// dedupe, so graphs carrying them gain nothing.
		graph.Add(subject, rdf.SysMLTerm(pMemberElement), member)
		graph.Add(subject, rdf.SysMLTerm(pOwningRelatedElement), owner)
		switch {
		case m == mFeatureValue:
			graph.Add(subject, rdf.SysMLTerm(pFeatureWithValue), owner)
			graph.Add(subject, rdf.SysMLTerm(pValue), member)
		case m == mParameterMembership || m == mReturnParameterMembership:
			graph.Add(owner, rdf.SysMLTerm(pOwnedFeatureMembership), subject)
		case m == mSubjectMembership:
			graph.Add(subject, rdf.SysMLTerm(pOwnedSubjectParameter), member)
		}
		switch {
		case m == mSubaction:
			// `entry`/`do`/`exit` is the membership itself, an element of the state written at the
			// position of the one action it performs, which takes the position.
			delete(membershipSubject, subject.Value)
			if kind, ok := graph.Lexical(subject, rdf.SysML+pKind); ok {
				graph.Add(subject, rdf.OpenSysMLTerm(xSubactionKind), rdf.String(kind))
			}
			if bareSubactionMembership(graph, subject, member) {
				ownerMembers[owner.Value] = append(ownerMembers[owner.Value], member)
				memberOwner[member.Value] = owner
			} else {
				memberOwner[subject.Value] = owner
				ownerMembers[owner.Value] = append(ownerMembers[owner.Value], subject)
				memberOwner[member.Value] = subject
			}
			memberMembership[member.Value] = subject
			ownerMembers[subject.Value] = append(ownerMembers[subject.Value], member)
		case m != mResultExpressionMembership && (m == mFeatureValue ||
			expressionMetaclasses[meta(member)] && !n.multiplicityMember(member) && !n.declaredExpression(m, owner, member) ||
			(m == mParameterMembership || m == mReturnParameterMembership) && expressionMetaclasses[meta(owner)]):
			// A node of an expression tree; a result expression is instead a
			// member of the body it closes.
			nodeMember[member.Value] = true
			nodeOwner[member.Value] = owner
		default:
			memberOwner[member.Value] = owner
			memberMembership[member.Value] = subject
			ownerMembers[owner.Value] = append(ownerMembers[owner.Value], member)
		}
	}
}

// endCrossFeature reports the keywordless feature an end owns through a plain OwningMembership
// (KerML.xtext OwnedCrossingFeature, SysML.xtext OwnedCrossFeature), as the decoder's
// ownedCrossFeature tells it.
func (n *normalizer) endCrossFeature(end, member rdf.Term) bool {
	if !n.graph.BoolValue(end, rdf.SysML+pIsEnd) || n.meta(n.memberMembership[member.Value]) != mOwningMembership ||
		n.graph.HasProperty(member, rdf.OpenSysML+xDeclaredKeyword) {
		return false
	}
	m := n.meta(member)
	return m == crossFeatureMetaclass(false) || m == crossFeatureMetaclass(true)
}

// multiplicityMember reports a range declared as a member of its own (`multiplicity m [1..*];`),
// which takes a place among its owner's members as a feature's `[n]` does not.
func (n *normalizer) multiplicityMember(member rdf.Term) bool {
	return n.meta(member) == mMultiplicityRange && n.graph.HasProperty(member, rdf.SysML+pDeclaredName)
}

// declaredExpression reports an `expr e { … }` a namespace declares: a member that takes a place,
// as against a node of an expression tree, which an expression owns.
func (n *normalizer) declaredExpression(membership string, owner, member rdf.Term) bool {
	return (membership == mOwningMembership || membership == mFeatureMembership) && n.meta(member) == mExpression &&
		!expressionMetaclasses[n.meta(owner)]
}

// orderMembers orders each owner's members the way the owner lists them: the
// position a member takes among the owner's memberships is its position in
// ownedRelationship order, import memberships included; a member whose owner
// lists none takes the order the memberships appear.
func (n *normalizer) orderMembers() {
	for owner := range n.membershipOwners() {
		n.ownerMembers[owner] = n.orderedMembersOf(owner, false)
		if written := n.orderedMembersOf(owner, true); len(written) != len(n.ownerMembers[owner]) {
			n.writtenMembers[owner] = written
		}
	}
}

// membershipOwners is every element that owns a member, a membership, or an import.
func (n *normalizer) membershipOwners() map[string]bool {
	graph, meta, memberOwner, nodeOwner, membershipSubject := n.graph, n.meta, n.memberOwner, n.nodeOwner, n.membershipSubject
	owners := map[string]bool{}
	for _, owner := range memberOwner {
		owners[owner.Value] = true
	}
	for _, owner := range nodeOwner {
		owners[owner.Value] = true
	}
	for subject := range membershipSubject {
		if owner := firstIRI(graph, rdf.IRI(subject), pMembershipOwningNamespace, pOwningRelatedElement, pOwner); owner.IsIRI() {
			owners[owner.Value] = true
		}
	}
	for _, subject := range graph.Subjects() {
		m := meta(subject)
		if m == "" || !strings.HasSuffix(m, "Membership") && !importMetaclassName(m) {
			continue
		}
		owner := firstIRI(graph, subject, pMembershipOwningNamespace, pOwningRelatedElement, pOwner)
		if owner.Value == "" {
			continue
		}
		owners[owner.Value] = true
	}
	return owners
}

// importMetaclassName reports the class of an import or of an expose, which is an import a view
// owns.
func importMetaclassName(m string) bool {
	return strings.HasSuffix(m, "Import") || strings.HasSuffix(m, "Expose")
}

// aliasMembership reports an `alias B for A;`: a Membership giving its member a name, which
// takes the place it is written at and not the place of the element it names.
func (n *normalizer) aliasMembership(ms rdf.Term) bool {
	return n.meta(ms) == mMembership &&
		(n.graph.HasProperty(ms, rdf.SysML+pMemberName) || n.graph.HasProperty(ms, rdf.SysML+pMemberShortName))
}

// filterMember reports the membership a `filter` member of owner is, as against a bracket of the
// filter package an `import P::*[…]` owns, which is placed among the brackets alone (filterPackageOf).
func (n *normalizer) filterMember(owner rdf.Term, membership string) bool {
	if membership != mElementFilterMembership {
		return false
	}
	if n.meta(owner) != mPackage {
		return true
	}
	return !importMetaclassName(n.meta(firstIRI(n.graph, owner, pOwningRelationship)))
}

// orderedMembersOf is the owner's members in the order its memberships list them; restatements
// lists a member again wherever a plain Membership (`first a;`) names it.
func (n *normalizer) orderedMembersOf(owner string, restatements bool) []rdf.Term {
	graph, meta, memberOwner, nodeMember := n.graph, n.meta, n.memberOwner, n.nodeMember
	term := rdf.IRI(owner)
	var ordered []rdf.Term
	seen := map[string]bool{}
	foreign := func(m rdf.Term) bool {
		return m.IsIRI() && memberOwner[m.Value].Value != owner && !nodeMember[m.Value]
	}
	appendMember := func(m rdf.Term) {
		// A feature's `[n]` range and the expressions valuing it are part
		// of its head, not body members that take a position.
		if nodeMember[m.Value] || meta(m) == mMultiplicityRange && !graph.HasProperty(m, rdf.SysML+pDeclaredName) {
			return
		}
		if m.Value != "" && !seen[m.Value] {
			seen[m.Value] = true
			ordered = append(ordered, m)
		}
	}
	appendMembership := func(ms rdf.Term) {
		// Only memberships and imports take a position; a specialization
		// or typing beside them is part of the owner's head.
		m := meta(ms)
		if m == "" || !strings.HasSuffix(m, "Membership") && !importMetaclassName(m) {
			return
		} else if m == mSubaction && !n.bareSubaction(ms) {
			appendMember(ms)
			return
		}
		// An import takes its own place, whatever namespace it imports; so does a `filter` member,
		// whose condition is an expression and no member.
		if importMetaclassName(m) || n.filterMember(term, m) || n.aliasMembership(ms) {
			if !seen[ms.Value] {
				seen[ms.Value] = true
				ordered = append(ordered, ms)
			}
			return
		}
		// `first start;` written again names the library's member again, at a place of its own; a
		// transition's Membership names its source in the head instead.
		if restated := firstIRI(graph, ms, pMemberElement); m == mMembership && restated.IsIRI() && meta(term) != mTransition &&
			(restatements || seen[restated.Value] && foreign(restated)) {
			// `first a;` ahead of `action a;` leaves the declaration its own place after it.
			seen[restated.Value] = seen[restated.Value] || memberOwner[restated.Value].Value != owner
			ordered = append(ordered, restated)
			return
		} else if m == mMembership && meta(term) != mTransition && memberOwner[restated.Value].Value == owner {
			// `first a;` ahead of `action a;` places nothing: the member keeps the place it is declared at.
			return
		}
		member := n.membershipMember(ms)
		if m == mMembership && meta(term) != mTransition && member.Value != "" && !member.IsIRI() {
			// A name that resolved to nothing is no element: each `first a;` naming it takes its own place.
			ordered = append(ordered, member)
			return
		}
		if member.Value != "" {
			appendMember(member)
		}
	}
	for _, ms := range graph.Objects(term, rdf.SysML+pOwnedRelationship) {
		appendMembership(ms)
	}
	for _, ms := range graph.Objects(term, rdf.SysML+pOwnedMembership) {
		appendMembership(ms)
	}
	for _, m := range graph.Objects(term, rdf.SysML+pOwnedMember) {
		appendMember(m)
	}
	for member, o := range memberOwner {
		if o.Value == owner {
			appendMember(rdf.IRI(member))
		}
	}
	return ordered
}

// positionalIndex is the member position a qualifiedName of the form
// `Owner::@n` states, for an anonymous member named by its place.
func positionalIndex(graph *rdf.Graph, m rdf.Term) (int, bool) {
	name, ok := addressOf(graph, m)
	if !ok {
		return 0, false
	}
	at := strings.LastIndex(name, "::@")
	if at < 0 {
		return 0, false
	}
	n, err := strconv.Atoi(name[at+3:])
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// collapseRelationships collapses the minted relationship elements into the
// head properties their owner states them as, when the element is owned
// directly rather than declared through a membership.
func (n *normalizer) collapseRelationships() {
	graph, meta, memberOwner, membershipSubject := n.graph, n.meta, n.memberOwner, n.membershipSubject
	for _, subject := range graph.Subjects() {
		if membershipSubject[subject.Value] || memberOwner[subject.Value] != (rdf.Term{}) {
			continue
		}
		m := meta(subject)
		owner := firstIRI(graph, subject, pOwningRelatedElement, pOwner)
		if owner.Value == "" {
			continue
		}
		property, ok := collapsedOf(m)
		if !ok {
			continue
		}
		target := firstIRI(graph, subject, relationshipTargetEnds...)
		if m == mConjugatedPortTyping {
			// The head states the ConjugatedPortDefinition the typing names as
			// its type, written `~P`; a typing naming no conjugate states P.
			if meta(target) != mConjugatedPortDefinition {
				target = n.portDefinitions.original(graph, meta, subject, target)
			}
			graph.Add(owner, rdf.OpenSysMLTerm(xConjugatedTyping), rdf.Bool(true))
		}
		if target.Value == "" {
			continue
		}
		graph.Add(owner, rdf.SysMLTerm(property), target)
	}
}

// collapseLiteralRelationships restates the minted element's literal ends as
// the literal collapsed value the same way; collapseRelationships only reads
// IRIs, so the walk is repeated for literals.
func (n *normalizer) collapseLiteralRelationships() {
	graph, meta, memberOwner, membershipSubject := n.graph, n.meta, n.memberOwner, n.membershipSubject
	for _, subject := range graph.Subjects() {
		if membershipSubject[subject.Value] || memberOwner[subject.Value] != (rdf.Term{}) {
			continue
		}
		m := meta(subject)
		owner := firstIRI(graph, subject, pOwningRelatedElement, pOwner)
		if owner.Value == "" {
			continue
		}
		property, ok := collapsedOf(m)
		if !ok {
			continue
		}
		for _, end := range relationshipTargetEnds {
			for _, object := range graph.Objects(subject, rdf.SysML+end) {
				if !object.IsIRI() {
					if m == mConjugatedPortTyping {
						object = rdf.String(strings.TrimPrefix(object.Value, "~"))
					}
					graph.Add(owner, rdf.SysMLTerm(property), object)
				}
			}
		}
		if m == mConjugatedPortTyping {
			graph.Add(owner, rdf.OpenSysMLTerm(xConjugatedTyping), rdf.Bool(true))
		}
	}
}

// deriveChainingFeatures derives a chain feature's collapsed chainingFeature
// list from the FeatureChainings it owns, in ownedRelationship order.
func (n *normalizer) deriveChainingFeatures() error {
	graph, meta, chainIndex := n.graph, n.meta, n.chainIndex
	for _, subject := range graph.Subjects() {
		isChain, err := n.chainFeature(subject)
		if err != nil {
			return err
		}
		if !isChain || graph.HasProperty(subject, rdf.SysML+pChainingFeature) {
			continue
		}
		links, err := chainLinksOf(graph, meta, chainIndex, subject)
		if err != nil {
			return err
		}
		for _, link := range links {
			graph.Add(subject, rdf.SysMLTerm(pChainingFeature), link)
		}
	}
	return nil
}

// deriveChainsClauses states the `chains a.b` clause of a declared feature from the
// FeatureChainings it owns, which are all the element form states the clause by.
func (n *normalizer) deriveChainsClauses() error {
	graph := n.graph
	unresolvedID, _ := unresolvedNames(graph, n.meta)
	for _, subject := range graph.Subjects() {
		if n.memberOwner[subject.Value] == (rdf.Term{}) || n.nodeMember[subject.Value] ||
			graph.HasProperty(subject, rdf.SysML+relationshipProperty[ast.RelChains]) {
			continue
		}
		if isChain, err := n.chainFeature(subject); err != nil {
			return err
		} else if isChain {
			continue
		}
		text, ok, err := chainLinksText(graph, n.meta, n.chainIndex, unresolvedID, subject)
		if err != nil {
			return err
		}
		if ok {
			graph.Add(subject, rdf.SysMLTerm(relationshipProperty[ast.RelChains]), rdf.TypedLiteral(text, rdf.OpenSysML+dtExpression))
		}
	}
	return nil
}

// deriveReferents states the collapsed property our decoder reads from the
// Membership relating an expression to its referent; a chain the expression
// reaches is a Feature of FeatureChainings, read as the chain's text.
func (n *normalizer) deriveReferents() error {
	graph, meta, chainIndex := n.graph, n.meta, n.chainIndex
	unresolvedID, _ := unresolvedNames(graph, meta)
	// The Membership relating an expression to its referent states the
	// collapsed property our decoder reads; a chain the expression reaches is
	// a Feature of FeatureChainings, read as the chain's text.
	for _, subject := range graph.Subjects() {
		if meta(subject) != mMembership && meta(subject) != mOwningMembership {
			continue
		}
		owner := firstIRI(graph, subject, pOwningRelatedElement, pOwner)
		member, hasMember := graph.Object(subject, rdf.SysML+pMemberElement)
		if owner.Value == "" || !hasMember {
			continue
		}
		var property string
		switch meta(owner) {
		case mFeatureReference:
			property = pReferent
		case mFeatureChain:
			property = pTargetFeature
		case mInvocation, mConstructor:
			property = pFunction
		}
		if meta(subject) == mOwningMembership {
			text, chain, err := chainTextIn(graph, meta, chainIndex, unresolvedID, member)
			if err != nil {
				return err
			}
			if !chain || property == pFunction {
				continue
			}
			member = rdf.TypedLiteral(text, rdf.OpenSysML+dtExpression)
		}
		if meta(owner) == mConstructor && meta(subject) == mMembership && !graph.HasProperty(owner, rdf.SysML+pInstantiatedType) {
			// A constructor's member is the type it instantiates (KerML 8.3.4.8.7
			// deriveInstantiationExpressionInstantiatedType); its function is derived from that
			// type, so a function stated beside the member does not stand in for it.
			graph.Add(owner, rdf.SysMLTerm(pInstantiatedType), member)
			continue
		}
		if property != "" && !graph.HasProperty(owner, rdf.SysML+property) {
			// A referent stated already is the statement; adding the member
			// end's target beside it would mask a disagreement.
			graph.Add(owner, rdf.SysMLTerm(property), member)
		}
	}
	return nil
}

// deriveMultiplicities states a feature's collapsed bounds and the range
// itself from the MultiplicityRange it owns.
func (n *normalizer) deriveMultiplicities() {
	graph := n.graph
	for _, subject := range graph.Subjects() {
		if n.meta(subject) != mMultiplicityRange {
			continue
		}
		owner := firstIRI(graph, subject, pOwningRelatedElement, pOwner)
		if owner.Value == "" {
			ms := firstIRI(graph, subject, pOwningRelationship, pOwningMembership)
			if ms.Value != "" {
				owner = firstIRI(graph, ms, pOwningRelatedElement, pMembershipOwningNamespace, pOwner)
			}
		}
		if owner.Value == "" {
			continue
		}
		graph.Add(owner, rdf.SysMLTerm(pMultiplicity), subject)
		bounds, stated := n.rangeBounds(subject)
		switch {
		case stated > 0 && !n.elementForm:
			// Stated bounds are the statement; copying them to the owner
			// would hide a disagreement from verification.
		case len(bounds) == 1:
			graph.Add(owner, rdf.SysMLTerm(pUpperBound), bounds[0])
			graph.Add(subject, rdf.SysMLTerm(pUpperBound), bounds[0])
		case len(bounds) > 1:
			graph.Add(owner, rdf.SysMLTerm(pLowerBound), bounds[0])
			graph.Add(owner, rdf.SysMLTerm(pUpperBound), bounds[len(bounds)-1])
			graph.Add(subject, rdf.SysMLTerm(pLowerBound), bounds[0])
			graph.Add(subject, rdf.SysMLTerm(pUpperBound), bounds[len(bounds)-1])
		}
	}
}

// rangeBounds is a MultiplicityRange's bounds — the stated ones, or else its
// owned bound expressions in ownedRelationship order — and how many it states.
func (n *normalizer) rangeBounds(subject rdf.Term) ([]rdf.Term, int) {
	graph, meta := n.graph, n.meta
	var bounds []rdf.Term
	for _, property := range []string{pLowerBound, pUpperBound} {
		bounds = append(bounds, graph.Objects(subject, rdf.SysML+property)...)
	}
	stated := len(bounds)
	if stated == 0 {
		// The bounds are the range's owned bound expressions, in
		// ownedRelationship order.
		for _, ms := range graph.Objects(subject, rdf.SysML+pOwnedRelationship) {
			if meta(ms) == "" || !ontology.IsAncestorOrSelf(meta(ms), mOwningMembership) {
				continue
			}
			if bound := firstIRI(graph, ms, pMemberElement, pOwnedMemberElement, pOwnedRelatedElement); bound.Value != "" {
				bounds = append(bounds, bound)
			}
		}
	}
	return bounds, stated
}

// deriveSuccessionEnds states a succession's ends from its unnamed end features:
// a source or target only position (or an implied subsetting) names is stated as that position.
func (n *normalizer) deriveSuccessionEnds() {
	graph := n.graph
	for _, subject := range graph.Subjects() {
		m := n.meta(subject)
		// A succession flow's ends are its flow ends, which the flow form writes.
		if m == "" || !ontology.IsAncestorOrSelf(m, "Succession") || flowMetaclasses[m] {
			continue
		}
		owner := n.memberOwner[subject.Value]
		if owner.Value == "" {
			continue
		}
		source, sourceImplied, target, targetWritten := n.successionEnds(subject)
		members := n.writtenOrMembers(owner)
		at := slices.Index(members, subject)
		previous, next := n.sequencedNeighbours(owner, members, at)
		// `action b; then b;` writes no source end and states b as its source: a succession from b,
		// which `then action b;` states too where a succession is written right before it.
		leavesTarget := source.Value == "" && firstIRI(graph, subject, pSourceFeature) == target && !n.followsSuccession(owner, members, at-1)
		if target.Value != "" && target == previous && !leavesTarget {
			// `then action b;` is listed after the member it introduces, so it sequences from the member before
			// that one (SysML v2 1.0 § 7.17.4): the entry right before it, wherever a `first` names it too.
			previous, _ = n.sequencedNeighbours(owner, members, lastIndex(members[:at], previous))
		}
		if sourceImplied && n.sequencesFrom(source, previous) {
			source = rdf.Term{}
		}
		named := source.Value != "" && !n.positionalSource(source, previous)
		if named {
			graph.Add(subject, rdf.SysMLTerm(pSourceFeature), source)
			graph.Add(subject, rdf.OpenSysMLTerm(xEndVerb), rdf.String("first"))
		}
		if !named && previous.Value != "" && target.Value != "" {
			graph.Add(subject, rdf.OpenSysMLTerm(xSourceMember), previous)
		}
		switch {
		// A written target beside the member it names is `then idle; state idle;`,
		// a derived one `then state idle;` — the declaration the `then` is attached to.
		case target.Value != "" && (target != next || source.Value != "" || targetWritten):
			graph.Add(subject, rdf.SysMLTerm(pTargetFeature), target)
			if !named {
				graph.Add(subject, rdf.OpenSysMLTerm(xEndForm), rdf.String(formThen))
			}
		case named && graph.HasProperty(subject, rdf.SysML+pTargetFeature):
		case next.Value != "":
			if !named {
				graph.Add(subject, rdf.OpenSysMLTerm(xEndForm), rdf.String(formThen))
				graph.Add(subject, rdf.OpenSysMLTerm(xTargetMember), next)
			} else {
				graph.Add(subject, rdf.SysMLTerm(pTargetFeature), next)
			}
		}
	}
}

// followsSuccession reports a member written right after a succession to a node outside the body
// (`then done;`), an alias or an import aside: a `then` introducing it has no member to sequence from.
func (n *normalizer) followsSuccession(owner rdf.Term, members []rdf.Term, at int) bool {
	for i := at - 1; i >= 0; i-- {
		m := n.meta(members[i])
		if importMetaclassName(m) || n.aliasMembership(members[i]) {
			continue
		}
		if !ontology.IsAncestorOrSelf(m, "Succession") {
			return false
		}
		// A succession between members of the body is none to sequence from either.
		// One written with both ends (`first a then done;`) takes no member: what is written before it decides.
		if target := firstIRI(n.graph, members[i], pTargetFeature); n.memberOwner[target.Value] != owner {
			// A `then done;` naming a member written ahead is an edge between members, as above.
			name, _ := n.graph.Lexical(target, rdf.SysML+pDeclaredName)
			if source, implied, _, _ := n.successionEnds(members[i]); target.Value != "" && (source.Value == "" || implied) &&
				(name != ast.DoneFeature || n.thenDone(members[i]) || !n.statesFirstDone(owner, members[:i])) {
				return true
			}
		}
	}
	return false
}

// statesFirstDone reports a member ahead that a `then done;` names and that is no restated final node:
// a `done;` declares no member, so the `then done;` after it takes a place of its own.
func (n *normalizer) statesFirstDone(owner rdf.Term, ahead []rdf.Term) bool {
	return slices.ContainsFunc(ahead, func(member rdf.Term) bool {
		return n.answersToDone(member) && n.memberOwner[member.Value] == owner
	})
}

// positionalSource reports a resolved source end that only its position
// names: a nameless member — or the one a nameless `entry;` membership owns —
// written right before the succession (SysML v2 1.0 § 7.17.4).
func (n *normalizer) positionalSource(source, previous rdf.Term) bool {
	graph := n.graph
	named := graph.HasProperty(source, rdf.SysML+pDeclaredName) || graph.HasProperty(source, rdf.SysML+pDeclaredShortName)
	return !named && !n.namedByReference(source) && n.sequencesFrom(source, previous)
}

// namedByReference reports a nameless usage that answers to the name of the feature it references or
// redefines, directly or through other nameless ones (`perform done;`): an end written to that name states it.
func (n *normalizer) namedByReference(member rdf.Term) bool {
	seen := map[rdf.Term]bool{member: true}
	for pending := []rdf.Term{member}; len(pending) > 0; pending = pending[1:] {
		for _, relationship := range []string{relationshipProperty[ast.RelReferences], relationshipProperty[ast.RelRedefines]} {
			for _, named := range n.graph.Objects(pending[0], rdf.SysML+relationship) {
				if n.graph.HasProperty(named, rdf.SysML+pDeclaredName) || n.graph.HasProperty(named, rdf.SysML+pDeclaredShortName) {
					return true
				}
				if !seen[named] {
					seen[named] = true
					pending = append(pending, named)
				}
			}
		}
	}
	return false
}

// sequencesFrom reports a source end that is the member before the succession
// or the action that member owns: the source a `then` leaves to position.
func (n *normalizer) sequencesFrom(source, previous rdf.Term) bool {
	return previous.Value != "" && (source == previous || n.memberOwner[source.Value] == previous)
}

// successionEnds is what a succession's end features refer to, falling back
// to the featureTarget of its first and last unnamed ends, and how each end states it.
func (n *normalizer) successionEnds(subject rdf.Term) (source rdf.Term, sourceImplied bool, target rdf.Term, targetWritten bool) {
	graph, meta, ownerMembers := n.graph, n.meta, n.ownerMembers
	if referents := successionEndReferents(graph, meta, subject); len(referents) == 2 {
		source, sourceImplied = referents[0].feature, referents[0].implied
		target, targetWritten = referents[1].feature, referents[1].written
	}
	if ends := ownerMembers[subject.Value]; len(ends) >= 2 {
		if t := firstIRI(graph, ends[0], "featureTarget"); source.Value == "" && t.IsIRI() && t != ends[0] {
			source = t
		}
		last := ends[len(ends)-1]
		if t := firstIRI(graph, last, "featureTarget"); target.Value == "" && t.IsIRI() && t != last {
			target = t
		}
	}
	return source, sourceImplied, target, targetWritten
}

// sequencedNeighbours is the members a `then` is written between: the
// feature (or `first` member) before it, which an empty source end sequences
// from (SysML v2 1.0 § 7.17.4), and the next, which `then` ahead of it targets.
func (n *normalizer) sequencedNeighbours(owner rdf.Term, members []rdf.Term, at int) (previous, next rdf.Term) {
	if at < 0 {
		return previous, next
	}
	membershipMembers := map[string]bool{}
	for _, property := range []string{pOwnedRelationship, pOwnedMembership} {
		for _, membership := range n.graph.Objects(owner, rdf.SysML+property) {
			if n.meta(membership) != mMembership {
				continue
			}
			if member := firstIRI(n.graph, membership, pMemberElement); member.Value != "" {
				membershipMembers[member.Value] = true
			}
		}
	}
	sequenced := func(t rdf.Term) bool {
		m := n.meta(t)
		if m == "" && membershipMembers[t.Value] {
			m = mMembership
		}
		if n.isMessage(t, m) {
			return true
		}
		// An alias names a member and is none: a `then` after it sequences from the member before.
		if n.aliasMembership(t) {
			return false
		}
		return m != "" && !ontology.IsAncestorOrSelf(m, "Succession") &&
			(m == mMembership || m == mSubaction || !relationshipLike(m))
	}
	for j := at - 1; j >= 0; j-- {
		if sequenced(members[j]) && !n.writtenDirectioned(members[j]) {
			previous = members[j]
			break
		}
	}
	for _, candidate := range members[at+1:] {
		if sequenced(candidate) {
			next = candidate
			break
		}
	}
	return previous, next
}

// writtenOrMembers is the owner's members as written, each `first a;` in its place.
func (n *normalizer) writtenOrMembers(owner rdf.Term) []rdf.Term {
	if members, ok := n.writtenMembers[owner.Value]; ok {
		return members
	}
	return n.ownerMembers[owner.Value]
}

// lastIndex is the place of the last entry of members that is member, or -1.
func lastIndex(members []rdf.Term, member rdf.Term) int {
	for i := len(members) - 1; i >= 0; i-- {
		if members[i] == member {
			return i
		}
	}
	return -1
}

// writtenDirectioned is decoder.writtenDirectioned read off an element graph: a parameter,
// which no `then` sequences from.
func (n *normalizer) writtenDirectioned(member rdf.Term) bool {
	membership := n.meta(n.memberMembership[member.Value])
	if result, _ := n.graph.Lexical(member, rdf.SysML+"isResult"); membership == mReturnParameterMembership || result == "true" {
		return true
	}
	_, directed := n.graph.Lexical(member, rdf.SysML+pDirection)
	return directed && membership != mSubjectMembership && membership != mActorMembership && membership != mStakeholderMembership
}

// isMessage is ast.Usage.IsMessage read off an element graph: a flow owning no end
// feature, which a `then` sequences from (SysML v2 7.17.4).
func (n *normalizer) isMessage(flow rdf.Term, metaclass string) bool {
	if !flowMetaclasses[metaclass] {
		return false
	}
	for _, member := range n.ownerMembers[flow.Value] {
		if n.graph.BoolValue(member, rdf.SysML+pIsEnd) {
			return false
		}
	}
	return true
}

// stateMemberIndices states every member's place where the positional order —
// the order the names are derived by — differs from the subject order the
// decoder falls back to: a positional member takes its position, every other
// member keeps the slot it appears in, and a result expression keeps none —
// its trailing place is the absence of an index. An owner whose members state
// an index keeps it: the order it states is the order it takes.
func (n *normalizer) stateMemberIndices() {
	subjectsByOwner := make(map[string][]rdf.Term, len(n.ownerMembers))
	for _, subject := range n.graph.Subjects() {
		if owner, ok := n.memberOwner[subject.Value]; ok {
			subjectsByOwner[owner.Value] = append(subjectsByOwner[owner.Value], subject)
		}
	}
	for owner, members := range n.ownerMembers {
		all, merged, children, indexed := n.mergedMemberOrder(owner, members, subjectsByOwner[owner])
		if indexed || sameTerms(all, merged) {
			continue
		}
		merged, again := n.withRestatements(owner, merged, children)
		restated := map[string]int{}
		for i, m := range merged {
			if !children[m.Value] {
				if meta := n.meta(m); importMetaclassName(meta) || n.filterMember(rdf.IRI(owner), meta) || n.aliasMembership(m) || again[m.Value] {
					n.graph.Add(m, rdf.OpenSysMLTerm(xMemberIndex), rdf.Int(i))
					continue
				}
				// A member owned elsewhere (`first start;` names the library's) is here as the plain
				// Membership naming it, which takes the place: the nth entry is the nth Membership.
				n.indexNamingMembership(owner, m, restated[m.Value], i)
				restated[m.Value]++
				continue
			}
			if n.meta(n.memberMembership[m.Value]) == mResultExpressionMembership || n.transitionLink(m) {
				continue
			}
			n.indexMember(owner, m, i, again)
		}
	}
}

// membershipMember is the element a membership or import of an owner places among its members.
func (n *normalizer) membershipMember(ms rdf.Term) rdf.Term {
	return firstObject(n.graph, ms, pMemberElement, "memberFeature", "memberNamespace",
		pOwnedMemberElement, pOwnedMemberFeature, pOwnedVariantUsage, pOwnedResultExpression,
		pOwnedMemberParameter, pOwnedSubjectParameter, pOwnedRelatedElement, pImportedMembership,
		"importedNamespace")
}

// withRestatements is the order with each plain Membership naming a member of the owner again
// (`first a;`) at the place it is written: after what the relationship listed before it places.
func (n *normalizer) withRestatements(owner string, order []rdf.Term, children map[string]bool) ([]rdf.Term, map[string]bool) {
	graph := n.graph
	relationships := graph.Objects(rdf.IRI(owner), rdf.SysML+pOwnedRelationship)
	again := map[string]bool{}
	for _, ms := range relationships {
		if member := firstIRI(graph, ms, pMemberElement); n.meta(ms) == mMembership && !n.aliasMembership(ms) && children[member.Value] {
			again[ms.Value] = true
		}
	}
	if len(again) == 0 {
		return order, again
	}
	placed := slices.Clone(order)
	for i, ms := range relationships {
		if !again[ms.Value] {
			continue
		}
		at := 0
		for j := i - 1; j >= 0 && at == 0; j-- {
			before := relationships[j]
			if at = slices.Index(placed, before) + 1; at == 0 {
				at = n.placeAfter(placed, relationships[:j+1])
			}
		}
		placed = slices.Insert(placed, at, ms)
	}
	return placed, again
}

// placeAfter is the place after the member the last of relationships places: where a member is
// listed again (`first start;` twice), the entry this relationship is, counted among the ones naming it.
func (n *normalizer) placeAfter(placed, relationships []rdf.Term) int {
	member := n.membershipMember(relationships[len(relationships)-1])
	nth := 0
	for _, earlier := range relationships[:len(relationships)-1] {
		if n.meta(earlier) == mMembership && !n.aliasMembership(earlier) && n.membershipMember(earlier) == member {
			nth++
		}
	}
	at := 0
	for i, entry := range placed {
		if entry != member {
			continue
		}
		if at = i + 1; nth == 0 {
			break
		}
		nth--
	}
	return at
}

// mergedMemberOrder is the owner's members in subject order, the same slots
// with the positional members in their positional order, the members among
// them, and whether one already states an index.
func (n *normalizer) mergedMemberOrder(owner string, members, subjects []rdf.Term) (all, merged []rdf.Term, children map[string]bool, indexed bool) {
	positional := map[string]bool{}
	for _, m := range members {
		positional[m.Value] = true
	}
	children = map[string]bool{}
	next := 0
	for _, subject := range subjects {
		if n.graph.HasProperty(subject, rdf.OpenSysML+xMemberIndex) {
			return nil, nil, nil, true
		}
		children[subject.Value] = true
		all = append(all, subject)
		if positional[subject.Value] {
			merged = append(merged, members[next])
			next++
		} else {
			merged = append(merged, subject)
		}
	}
	merged = append(merged, members[next:]...)
	return all, merged, children, false
}

// indexMember states the member's place on it, its owning membership, and any
// plain Membership of the owner naming it.
func (n *normalizer) indexMember(owner string, m rdf.Term, i int, placed map[string]bool) {
	graph := n.graph
	graph.Add(m, rdf.OpenSysMLTerm(xMemberIndex), rdf.Int(i))
	if ms, ok := n.memberMembership[m.Value]; ok {
		graph.Add(ms, rdf.OpenSysMLTerm(xMemberIndex), rdf.Int(i))
	}
	n.indexNamingMemberships(owner, m, i, placed)
}

// indexNamingMemberships states the place of every plain Membership of the owner naming m.
func (n *normalizer) indexNamingMemberships(owner string, m rdf.Term, i int, placed map[string]bool) {
	graph := n.graph
	for _, ms := range graph.Objects(rdf.IRI(owner), rdf.SysML+pOwnedRelationship) {
		if n.meta(ms) == mMembership && firstIRI(graph, ms, pMemberElement) == m && !n.aliasMembership(ms) && !placed[ms.Value] {
			graph.Add(ms, rdf.OpenSysMLTerm(xMemberIndex), rdf.Int(i))
		}
	}
}

// indexNamingMembership states the place of the nth plain Membership of the owner naming m.
func (n *normalizer) indexNamingMembership(owner string, m rdf.Term, nth, i int) {
	graph := n.graph
	for _, ms := range graph.Objects(rdf.IRI(owner), rdf.SysML+pOwnedRelationship) {
		// A name that resolved to nothing is the literal the membership keeps for it.
		if n.meta(ms) != mMembership || n.aliasMembership(ms) || firstObject(graph, ms, pMemberElement) != m {
			continue
		}
		if nth == 0 {
			graph.Add(ms, rdf.OpenSysMLTerm(xMemberIndex), rdf.Int(i))
			return
		}
		nth--
	}
}

func sameTerms(a, b []rdf.Term) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// markBodies flags the elements written with a body: those with members,
// the compact form stating no hasBody flag.
func (n *normalizer) markBodies() {
	graph := n.graph
	bodied := n.bodiedOwners()
	for _, subject := range graph.Subjects() {
		if !bodied[subject.Value] || graph.HasProperty(subject, rdf.OpenSysML+xHasBody) {
			continue
		}
		m := n.meta(subject)
		// A satisfy's members are its head's subject parameter and the
		// relationships it implies, not a body.
		if m == "SatisfyRequirementUsage" {
			continue
		}
		// An assignment's parameters and target are its head's operands, not a body.
		if m == mAssignment && n.onlyAssignmentOperands(subject) {
			continue
		}
		// A relationship's members that are metadata usages are its `#`
		// prefixes, not a body, so owning only those braces nothing.
		if isRelationship(m) && n.onlyMetadataMembers(subject) {
			continue
		}
		if m != "" && !expressionMetaclasses[m] && !n.membershipSubject[subject.Value] {
			graph.Add(subject, rdf.OpenSysMLTerm(xHasBody), rdf.Bool(true))
		}
	}
}

// bodiedOwners is every owner with a member written in a body.
func (n *normalizer) bodiedOwners() map[string]bool {
	graph, meta, memberMembership := n.graph, n.meta, n.memberMembership
	bodied := map[string]bool{}
	for member, owner := range n.memberOwner {
		// A subaction's one action and a connector's unnamed ends are written
		// in the head, not in a body.
		if meta(owner) == mSubaction || meta(memberMembership[member]) == mTransitionFeatureMembership {
			continue
		}
		if flowMetaclasses[meta(owner)] && meta(rdf.IRI(member)) == mPayloadFeature &&
			meta(memberMembership[member]) == mFeatureMembership {
			continue
		}
		// A message's `from a to b` are the events its head names (SysML v2 1.0 § 8.2.2.16), not a body.
		if messageParameterEnd(meta(owner), meta(memberMembership[member]), meta(rdf.IRI(member))) {
			continue
		}
		// A transition's `then` succession is its head's target; the chain of `first a.b`, its
		// EmptyParameterMembers and its transitionLink belong to its head too: none is a body.
		if meta(owner) == mTransition {
			m, ms := rdf.IRI(member), meta(memberMembership[member])
			unnamed := !graph.HasProperty(m, rdf.SysML+pDeclaredName)
			if meta(m) == mSuccession || (meta(m) == mFeature && ms == mOwningMembership) ||
				(ms == mParameterMembership && unnamed) ||
				(ms == mFeatureMembership && meta(m) == mReferenceUsage && unnamed) {
				continue
			}
		}
		if m := rdf.IRI(member); meta(memberMembership[member]) == mEndFeatureMembership &&
			!graph.HasProperty(m, rdf.SysML+pDeclaredName) {
			continue
		}
		// The cross feature an end owns is written in the end's head, after `end`.
		if n.endCrossFeature(owner, rdf.IRI(member)) {
			continue
		}
		// A send's payload, sender and receiver and an accept's payload and receiver are the
		// parameters its head writes (SysML v2 1.0 § 8.2.2.17.4), not a body.
		if n.headParameter(owner, rdf.IRI(member)) {
			continue
		}
		bodied[owner.Value] = true
	}
	return bodied
}

// headParameters counts the leading parameters the head of a send or an accept writes.
var headParameters = map[string]int{mSend: 3, mAcceptAction: 2}

// headParameter reports whether member is one of the parameters its owner's head writes.
func (n *normalizer) headParameter(owner, member rdf.Term) bool {
	remaining := headParameters[n.meta(owner)]
	for _, other := range n.ownerMembers[owner.Value] {
		if remaining == 0 || n.meta(n.memberMembership[other.Value]) != mParameterMembership {
			return false
		}
		if other == member {
			return true
		}
		remaining--
	}
	return false
}

func (n *normalizer) onlyMetadataMembers(subject rdf.Term) bool {
	for _, member := range n.ownerMembers[subject.Value] {
		if n.meta(member) != "MetadataUsage" {
			return false
		}
	}
	return true
}

// deriveSatisfySubjects follows each satisfy's subject chain —
// SubjectMembership -> ReferenceUsage -> FeatureValue -> expression — which
// the collapsed `subject` states by its referent.
func (n *normalizer) deriveSatisfySubjects() {
	for _, subject := range n.graph.Subjects() {
		if n.meta(subject) == "SatisfyRequirementUsage" {
			n.deriveSatisfySubject(subject)
		}
	}
}

// deriveSatisfySubject is deriveSatisfySubjects for one satisfy.
func (n *normalizer) deriveSatisfySubject(subject rdf.Term) {
	graph, meta := n.graph, n.meta
	// Only the reference form is a satisfy head: unnamed, naming the
	// requirement it satisfies by what it subsets.
	if !graph.HasProperty(subject, rdf.OpenSysML+xEndForm) &&
		!graph.HasProperty(subject, rdf.SysML+pDeclaredName) &&
		graph.HasProperty(subject, rdf.SysML+"subsets") {
		graph.Add(subject, rdf.OpenSysMLTerm(xEndForm), rdf.String("satisfy"))
	}
	if graph.HasProperty(subject, rdf.SysML+"subject") {
		return
	}
	for _, ms := range graph.Objects(subject, rdf.SysML+pOwnedRelationship) {
		if meta(ms) != mSubjectMembership {
			continue
		}
		parameter := firstIRI(graph, ms, pOwnedSubjectParameter, pMemberElement, pOwnedMemberElement, pOwnedRelatedElement)
		if parameter.Value == "" {
			continue
		}
		for _, fv := range graph.Objects(parameter, rdf.SysML+pOwnedRelationship) {
			if meta(fv) != mFeatureValue {
				continue
			}
			value := firstIRI(graph, fv, pValue, pMemberElement, pOwnedRelatedElement)
			if value.Value == "" {
				continue
			}
			graph.Add(parameter, rdf.SysMLTerm(pValue), value)
			target := firstObject(graph, value, pReferent, pTargetFeature)
			if target.Value != "" {
				graph.Add(subject, rdf.SysMLTerm("subject"), target)
			}
		}
	}
}

// deriveQualifiedNames states the qualified name of every element the
// compact form carries none for, since every name the decoder writes is read
// from one. Members use their owner's position among its members; roots use
// their position among the roots the same way.
func (n *normalizer) deriveQualifiedNames() {
	n.roots = n.collectRoots()
	n.stateQualifiedNames()
}

// collectRoots is the elements no membership owns, in memberIndex order.
func (n *normalizer) collectRoots() []rdf.Term {
	graph, meta, memberOwner, nodeMember, membershipSubject := n.graph, n.meta, n.memberOwner, n.nodeMember, n.membershipSubject
	roots := []rdf.Term{}
	for _, subject := range graph.Subjects() {
		m := meta(subject)
		if membershipSubject[subject.Value] || nodeMember[subject.Value] && expressionMetaclasses[m] {
			continue
		}
		_, owned := memberOwner[subject.Value]
		if m == "" || expressionMetaclasses[m] && !(m == mMembership && owned) || n.bareSubaction(subject) {
			continue // a bare subaction membership is written at its action's position, which takes the address
		}
		if !owned && relationshipLike(m) && hasOwner(graph, subject) {
			continue
		}
		if !owned {
			roots = append(roots, subject)
		}
	}
	sort.SliceStable(roots, func(i, j int) bool {
		return intOf(graph, roots[i], rdf.OpenSysML+xMemberIndex) < intOf(graph, roots[j], rdf.OpenSysML+xMemberIndex)
	})
	return roots
}

// statedName is the name subject declares, else its short name; a stated
// empty one is the empty unrestricted name, not the lack of a name.
func statedName(graph *rdf.Graph, subject rdf.Term) (string, bool) {
	if name, ok := graph.Lexical(subject, rdf.SysML+pDeclaredName); ok {
		return name, true
	}
	return graph.Lexical(subject, rdf.SysML+pDeclaredShortName)
}

// nameOf is the qualified name derived for subject, or empty for an element
// that contributes none.
func (n *normalizer) nameOf(subject rdf.Term) string {
	graph, qname, visiting := n.graph, n.qname, n.visiting
	if q, ok := qname[subject.Value]; ok {
		return q
	}
	if visiting[subject.Value] {
		// An element owned through a relationship can loop back to itself.
		return ""
	}
	visiting[subject.Value] = true
	defer delete(visiting, subject.Value)
	q, ok := addressOf(graph, subject)
	if !ok {
		q = n.derivedName(subject)
	}
	qname[subject.Value] = q
	return q
}

// derivedName is the qualified name of a subject stating no address: its stated name under
// its owner's, or its position there when it states none or an earlier sibling took the name.
func (n *normalizer) derivedName(subject rdf.Term) string {
	graph := n.graph
	owner, owned := n.memberOwner[subject.Value]
	base, siblings := "", n.roots
	if owned {
		base, siblings = n.memberBase(owner), n.ownerMembers[owner.Value]
	}
	name, named := statedName(graph, subject)
	if owned && graph.HasProperty(subject, rdf.OpenSysML+xBranchKind) && writtenBranch(graph, subject, n.meta(subject)) {
		// A branch written as an element is the one member of the branch naming.Table places it in.
		base = naming.Positional(base, n.bodyPosition(siblings, slices.Index(siblings, subject)))
		siblings = []rdf.Term{subject}
	}
	if !named {
		if !owned {
			// An unnamed element no membership owns — the root namespace
			// is the one — contributes no name.
			return ""
		}
		if ms := n.memberMembership[subject.Value]; n.meta(owner) == mTransition && n.meta(ms) == mTransitionFeatureMembership {
			if kind, _ := graph.Lexical(ms, rdf.SysML+pKind); kind == "trigger" {
				// The trigger's accept is the transition's `@trigger` member, whatever it owns ahead of it.
				return base + "::" + naming.TriggerSegment
			}
		}
		return naming.Positional(base, n.unnamedPosition(owner, subject, siblings))
	}
	q := naming.Qualify(base, naming.Name{Text: name, Named: true}, 0)
	// A name an earlier sibling already took is not an identity: the
	// later element is addressed by its position.
	if i := slices.Index(siblings, subject); i > 0 && n.namedAmong(siblings[:i], q) {
		q = naming.Positional(base, n.bodyPosition(siblings, i))
	}
	return q
}

// memberBase is the name the members of owner are qualified under.
func (n *normalizer) memberBase(owner rdf.Term) string {
	graph := n.graph
	base, node := n.nameOf(owner), owner
	if graph.BoolValue(owner, rdf.OpenSysML+xIsLoopBody) {
		// A loop's body is the loop's own braces: its members are named under the loop.
		node = n.memberOwner[owner.Value]
		base = n.nameOf(node)
	}
	if m := n.meta(node); m == mIfAction || m == mWhileLoop || m == mForLoop {
		if _, declared := statedName(graph, node); declared {
			// `action a while … { … }` is the usage `a` stating the loop: naming.Table places
			// the loop's members under the statement, the usage's one member.
			base = naming.Positional(base, 0)
		}
	}
	return base
}

// unnamedPosition is the position an unnamed member of owner is addressed by among siblings.
func (n *normalizer) unnamedPosition(owner, subject rdf.Term, siblings []rdf.Term) int {
	for i, sibling := range siblings {
		if sibling == subject && !n.declaredLoopBody(owner, subject) {
			// A loop's declared body is the one member naming.Table gives the loop.
			return n.bodyPosition(siblings, i)
		}
	}
	return 0
}

// namedAmong reports whether one of the elements is named q.
func (n *normalizer) namedAmong(elements []rdf.Term, q string) bool {
	for _, element := range elements {
		if prior := n.nameOf(element); prior != "" && prior == q {
			return true
		}
	}
	return false
}

// headMember reports a member its owner's head writes, which takes no place among the body members:
// a connector's unnamed end, a `message` end, and the payload feature of a flow's `of` clause.
func (n *normalizer) headMember(member rdf.Term) bool {
	membership := n.meta(n.memberMembership[member.Value])
	if membership == mEndFeatureMembership {
		return !n.graph.HasProperty(member, rdf.SysML+pDeclaredName)
	}
	owner := n.meta(n.memberOwner[member.Value])
	return membership == mFeatureMembership && n.meta(member) == mPayloadFeature && flowMetaclasses[owner] ||
		messageParameterEnd(owner, membership, n.meta(member))
}

// declaredLoopBody reports the action a `while` or `for` loop owns as the body it declares
// (`while c action : A { … }`), which is no braces of the loop's own (xIsLoopBody).
func (n *normalizer) declaredLoopBody(loop, body rdf.Term) bool {
	if m := n.meta(loop); m != mWhileLoop && m != mForLoop {
		return false
	}
	return n.meta(n.memberMembership[body.Value]) == mParameterMembership &&
		n.meta(body) == usageMetaclass[ast.UsageAction] &&
		!n.graph.BoolValue(body, rdf.OpenSysML+xIsLoopBody)
}

// bodyPosition is the place naming.Table gives siblings[i]: a body member's among the body members,
// a flow's payload after them all, and an unnamed end's the place it is listed at.
func (n *normalizer) bodyPosition(siblings []rdf.Term, i int) int {
	if n.headMember(siblings[i]) && n.meta(siblings[i]) != mPayloadFeature {
		return i
	}
	if owner := n.memberOwner[siblings[i].Value]; n.meta(owner) == mTransition && n.transitionPlaced(owner, siblings[i]) {
		// naming.TransitionMembers counts a transition's effect actions and then its body members.
		position := 0
		for _, sibling := range siblings[:i] {
			if n.transitionPlaced(owner, sibling) {
				position++
			}
		}
		return position
	}
	// A sibling whose address states its place keeps it, as the reader seats it
	// (seatPositional); the others fill the remaining places in the graph's order.
	seats, body := map[int]bool{}, 0
	seated := map[rdf.Term]bool{}
	for _, sibling := range siblings {
		if !n.headMember(sibling) {
			body++
		}
	}
	for _, sibling := range siblings {
		if seat, ok := positionalIndex(n.graph, sibling); ok && !n.headMember(sibling) && seat < body && !seats[seat] {
			seats[seat], seated[sibling] = true, true
		}
	}
	position := 0
	for j, sibling := range siblings {
		if !n.headMember(sibling) && !seated[sibling] && (j < i || n.meta(siblings[i]) == mPayloadFeature) {
			for seats[position] {
				position++
			}
			position++
		}
	}
	for seats[position] {
		position++
	}
	// A restatement listed ahead takes a place too, and so does a sibling seated past them.
	position += n.restatementsBefore(siblings[i])
	for _, sibling := range siblings[:i+1] {
		if !seated[sibling] && n.thenDone(sibling) {
			position++
		}
	}
	for !seated[siblings[i]] && seats[position] {
		position++
	}
	return position
}

// thenDone reports a `then done;`: naming.Table gives the final node it names the place before it,
// which no element of the graph takes.
func (n *normalizer) thenDone(member rdf.Term) bool {
	if m := n.meta(member); m == "" || !ontology.IsAncestorOrSelf(m, "Succession") || flowMetaclasses[m] {
		return false
	}
	source, implied, target, _ := n.successionEnds(member)
	name, _ := n.graph.Lexical(target, rdf.SysML+pDeclaredName)
	if source.Value != "" && !implied || name != ast.DoneFeature {
		return false
	}
	// A member written ahead that answers to `done` is the one `then done;` names, and no node takes a place.
	members := n.ownerMembers[n.memberOwner[member.Value].Value]
	return !slices.ContainsFunc(members[:max(slices.Index(members, member), 0)], n.answersToDone)
}

// answersToDone reports a member the parser lets a later `then done;` name (memberDeclaredName): one named
// `done`, an unnamed usage of a feature of that name, a `first done;` and a `first done then b;`.
func (n *normalizer) answersToDone(member rdf.Term) bool {
	graph := n.graph
	done := func(term rdf.Term) bool {
		name, named := graph.Lexical(term, rdf.SysML+pDeclaredName)
		if !named {
			name, _ = graph.Lexical(term, rdf.SysML+pDeclaredShortName)
		}
		return name == ast.DoneFeature || !term.IsIRI() && term.Value == ast.DoneFeature
	}
	if done(member) {
		return true
	}
	// A named member answers to its own name only, a `succession link first done then b;` included.
	if graph.HasProperty(member, rdf.SysML+pDeclaredName) || graph.HasProperty(member, rdf.SysML+pDeclaredShortName) {
		return false
	}
	if m := n.meta(member); m != "" && ontology.IsAncestorOrSelf(m, "Succession") && !flowMetaclasses[m] {
		source, implied, _, _ := n.successionEnds(member)
		return source.Value != "" && !implied && done(source)
	}
	for _, relationship := range []string{relationshipProperty[ast.RelReferences], relationshipProperty[ast.RelRedefines]} {
		if named := graph.Objects(member, rdf.SysML+relationship); len(named) > 0 {
			return done(named[0])
		}
	}
	return false
}

// transitionPlaced reports a member a transition's `do` or body declares, as against the source,
// link parameters, trigger, guard, target succession and transitionLink its head stands for.
func (n *normalizer) transitionPlaced(transition, member rdf.Term) bool {
	membership := n.memberMembership[member.Value]
	switch n.meta(membership) {
	case mTransitionFeatureMembership:
		kind, _ := n.graph.Lexical(membership, rdf.SysML+pKind)
		return kind == "effect"
	case mParameterMembership:
		return false
	}
	return n.memberOwner[member.Value] == transition && n.meta(member) != mSuccession && !n.transitionLink(member)
}

// restatementsBefore counts the Memberships listed ahead of member that restate a member its owner
// declares (`first a;`), each taking a place and adding no member; an alias is a sibling itself.
func (n *normalizer) restatementsBefore(member rdf.Term) int {
	owner, owned := n.memberOwner[member.Value]
	if !owned {
		return 0
	}
	own := n.memberMembership[member.Value]
	if n.meta(own) == mSubaction && n.memberOwner[own.Value] == owner {
		own = n.memberMembership[own.Value]
	}
	count := 0
	for _, membership := range n.graph.Objects(owner, rdf.SysML+pOwnedRelationship) {
		if membership == own {
			return count
		}
		if n.meta(membership) != mMembership || n.aliasMembership(membership) {
			continue
		}
		if restated := firstIRI(n.graph, membership, pMemberElement); n.memberOwner[restated.Value] == owner {
			count++
		}
	}
	return 0
}

// placeUnderControlNodes restates the qualified name of every member of a named `if`, `while` or
// `for` action as the address naming.Table gives it: under the statement, the usage's one member.
func (n *normalizer) placeUnderControlNodes() error {
	graph := n.graph
	nodes := n.namedControlNodes()
	if err := n.dropNamesThroughUnnamedControlNodes(); err != nil {
		return err
	}
	if len(nodes) == 0 {
		return nil
	}
	placed := map[rdf.Term]string{}
	for _, subject := range graph.Subjects() {
		address, ok := statedAddress(graph, subject)
		if !ok || graph.HasProperty(subject, rdf.OpenSysML+xPositionalName) {
			continue
		}
		address, moved, err := n.addressUnderControlNodes(subject, address, nodes)
		if err != nil {
			return err
		}
		if moved {
			placed[subject] = address
		}
	}
	if len(placed) == 0 {
		return nil
	}
	graph.RewriteTriples(func(triple *rdf.Triple) bool {
		address, ok := placed[triple.Subject]
		if !ok || !isAddressPredicate(triple.Predicate.Value) {
			return true
		}
		if triple.Predicate.Value != rdf.SysML+pQualifiedName {
			return false
		}
		triple.Predicate, triple.Object = rdf.OpenSysMLTerm(xPositionalName), rdf.String(address)
		return true
	})
	return nil
}

// namedControlNodes is the stated address of every named `if`, `while` or `for` action.
func (n *normalizer) namedControlNodes() map[string]string {
	graph := n.graph
	nodes := map[string]string{}
	for _, subject := range graph.Subjects() {
		if m := n.meta(subject); m != mIfAction && m != mWhileLoop && m != mForLoop {
			continue
		}
		if _, declared := statedName(graph, subject); !declared {
			continue
		}
		if address, ok := statedAddress(graph, subject); ok {
			nodes[subject.Value] = address
		}
	}
	return nodes
}

// addressUnderControlNodes is address with the statement of every named control node that
// owns subject inserted after the node's own address, and whether one was.
func (n *normalizer) addressUnderControlNodes(subject rdf.Term, address string, nodes map[string]string) (string, bool, error) {
	moved := false
	// Ancestors run innermost first, so each insertion leaves the shorter prefixes in place.
	walked := map[string]bool{subject.Value: true}
	member := subject
	for owner, owned := n.memberOwner[subject.Value]; owned; owner, owned = n.memberOwner[owner.Value] {
		if walked[owner.Value] {
			return "", false, n.ownershipCycle(owner)
		}
		walked[owner.Value] = true
		if prefix, ok := nodes[owner.Value]; ok && strings.HasPrefix(address, prefix+"::") {
			statement := naming.Positional(prefix, 0)
			if branch, ok := n.branchIndex(owner, member); ok {
				// A declared branch of an `if` is the one member of its `then` or `else` place.
				statement = naming.Positional(statement, branch)
			}
			address = statement + address[len(prefix):]
			moved = true
		}
		member = owner
	}
	return address, moved, nil
}

// dropNamesThroughUnnamedControlNodes leaves the qualified name stated through an undeclared `if`,
// `while` or `for` action to be derived: its effective name (`elseClause`) is no naming.Table address.
func (n *normalizer) dropNamesThroughUnnamedControlNodes() error {
	graph := n.graph
	unnamed := func(subject rdf.Term) bool {
		if m := n.meta(subject); m != mIfAction && m != mWhileLoop && m != mForLoop {
			return false
		}
		_, declared := statedName(graph, subject)
		return !declared
	}
	derived := map[rdf.Term]bool{}
	for _, subject := range graph.Subjects() {
		if !graph.HasProperty(subject, rdf.SysML+pQualifiedName) {
			continue
		}
		walked := map[string]bool{}
		for member, owned := subject, true; owned; member, owned = n.memberOwner[member.Value] {
			if walked[member.Value] {
				return n.ownershipCycle(member)
			}
			walked[member.Value] = true
			if unnamed(member) {
				derived[subject] = true
				break
			}
		}
	}
	if len(derived) == 0 {
		return nil
	}
	graph.RewriteTriples(func(triple *rdf.Triple) bool {
		return !derived[triple.Subject] || triple.Predicate.Value != rdf.SysML+pQualifiedName
	})
	return nil
}

// branchIndex is the place of member among the branches of the `if` owning it: 0 for the one after
// the condition, 1 for the `else`; a member that is no branch has none.
func (n *normalizer) branchIndex(conditional, member rdf.Term) (int, bool) {
	if n.meta(conditional) != mIfAction {
		return 0, false
	}
	parameters := controlParameters(n.graph, n.meta, conditional)
	if len(parameters) < 2 {
		return 0, false
	}
	i := slices.Index(parameters[1:], member)
	return i, i >= 0
}

// ownershipCycle refuses a document whose memberships make an element its own owner, naming the
// elements of the cycle from member in owner order.
func (n *normalizer) ownershipCycle(member rdf.Term) error {
	cycle := []string{"<" + member.Value + ">"}
	for owner := n.memberOwner[member.Value]; owner != member; owner = n.memberOwner[owner.Value] {
		cycle = append(cycle, "<"+owner.Value+">")
	}
	return &UnsupportedError{
		What: fmt.Sprintf("the ownership of %s", cycle[0]),
		Note: fmt.Sprintf("its owners form a cycle (%s), where no element is among its own owners", strings.Join(append(cycle, cycle[0]), " owned by ")),
	}
}

// transitionLink reports the nameless ReferenceUsage a transition owns last through a plain
// FeatureMembership (transitionLinkMember): no member its body writes, so it takes no place or address.
func (n *normalizer) transitionLink(member rdf.Term) bool {
	owner, owned := n.memberOwner[member.Value]
	if !owned || n.meta(owner) != mTransition || n.meta(member) != mReferenceUsage ||
		n.meta(n.memberMembership[member.Value]) != mFeatureMembership {
		return false
	}
	for _, stated := range []string{pDeclaredName, pDeclaredShortName, pOwnedRelationship, pDirection} {
		if n.graph.HasProperty(member, rdf.SysML+stated) {
			return false
		}
	}
	members := n.ownerMembers[owner.Value]
	return members[len(members)-1] == member
}

// stateQualifiedNames writes nameOf onto every element it names.
func (n *normalizer) stateQualifiedNames() {
	graph, meta, memberOwner, nodeMember, membershipSubject := n.graph, n.meta, n.memberOwner, n.nodeMember, n.membershipSubject
	for _, subject := range graph.Subjects() {
		m := meta(subject)
		if membershipSubject[subject.Value] || nodeMember[subject.Value] && expressionMetaclasses[m] {
			continue
		}
		if statesAddress(graph, subject) || graph.BoolValue(subject, rdf.OpenSysML+xIsLoopBody) {
			continue
		}
		if n.transitionLink(subject) {
			continue
		}
		_, owned := memberOwner[subject.Value]
		if m == "" || expressionMetaclasses[m] && !(m == mMembership && owned) {
			continue
		}
		if !owned && relationshipLike(m) && hasOwner(graph, subject) {
			// A relationship with an owner is implied by that owner.
			continue
		}
		if !owned {
			if _, named := statedName(graph, subject); !named {
				continue
			}
		}
		stateAddress(graph.Add, subject, n.nameOf(subject))
	}
}

// derivePerformExpressions writes a perform's action — the type its head is
// typed by — back as the expression the `perform` statement names.
func (n *normalizer) derivePerformExpressions() {
	graph := n.graph
	for _, subject := range graph.Subjects() {
		if n.meta(subject) != mPerform || graph.HasProperty(subject, rdf.OpenSysML+xExpression) {
			continue
		}
		// A state's `entry action e : A` and a transition's `do action f : A`
		// are performed actions too, written as usage heads after the keyword.
		ms := firstIRI(graph, subject, pOwningRelationship, pOwningMembership)
		if m := n.meta(ms); m == mSubaction || m == mTransitionFeatureMembership {
			n.statePerformedKeyword(subject, ms, m)
			continue
		}
		for _, target := range graph.Objects(subject, rdf.SysML+"type") {
			// A type the graph holds is spelled from the typing, as the mapping's own graph has it.
			if !target.IsIRI() {
				graph.Add(subject, rdf.OpenSysMLTerm(xExpression), target)
			}
		}
	}
}

// deriveTerminateTargets writes the expression a terminate action owns through a plain
// membership back as the occurrence its `terminate` names.
func (n *normalizer) deriveTerminateTargets() {
	graph := n.graph
	for _, subject := range graph.Subjects() {
		if n.meta(subject) != mTerminate || graph.HasProperty(subject, rdf.OpenSysML+xExpression) {
			continue
		}
		for _, membership := range graph.Objects(subject, rdf.SysML+pOwnedRelationship) {
			if n.meta(membership) != mOwningMembership {
				continue
			}
			if target := firstIRI(graph, membership, pOwnedMemberElement, pMemberElement); expressionMetaclasses[n.meta(target)] {
				graph.Add(subject, rdf.OpenSysMLTerm(xExpression), target)
				break
			}
		}
	}
}

// statePerformedKeyword restates a subaction membership's kind as the
// declared keyword of the unnamed performed action it owns.
func (n *normalizer) statePerformedKeyword(subject, ms rdf.Term, m string) {
	graph := n.graph
	if graph.HasProperty(subject, rdf.SysML+pDeclaredName) || !graph.HasProperty(subject, rdf.SysML+pReferences) {
		return
	}
	if kind, ok := graph.Lexical(ms, rdf.SysML+pKind); ok && m == mSubaction {
		graph.Add(subject, rdf.OpenSysMLTerm(xDeclaredKeyword), rdf.String(kind))
	}
}

// markImplicitKinds flags the toolkit ReferenceUsages that print no keyword:
// ReferenceUsage is the kindless member metaclass — `ref` states the kind when
// the keyword is written, and the compact form records no keyword for it. A
// return membership states `return`, not a usage kind.
func (n *normalizer) markImplicitKinds() {
	graph, meta := n.graph, n.meta
	for _, subject := range graph.Subjects() {
		if meta(subject) != "ReferenceUsage" {
			continue
		}
		membership := firstIRI(graph, subject, pOwningMembership, pOwningRelationship)
		if mm := meta(membership); mm != "" && mm != "FeatureMembership" &&
			mm != "OwningMembership" && mm != mReturnParameterMembership {
			continue
		}
		if !graph.HasProperty(subject, rdf.OpenSysML+xDeclaredKeyword) {
			graph.Add(subject, rdf.OpenSysMLTerm(xImplicitKind), rdf.Bool(true))
		}
	}
}

// onlyAssignmentOperands reports whether an assignment owns nothing but the parameters and the
// target expression its head writes.
func (n *normalizer) onlyAssignmentOperands(subject rdf.Term) bool {
	for _, membership := range n.graph.Objects(subject, rdf.SysML+pOwnedRelationship) {
		member := firstIRI(n.graph, membership, pOwnedRelatedElement, pMemberElement)
		switch m := n.meta(membership); {
		case assignmentParameter(mAssignment, m, n.meta(member)):
		case m == mOwningMembership && ontology.IsAncestorOrSelf(n.meta(member), mExpression):
		case m == mMembership && !n.graph.HasProperty(membership, rdf.SysML+pMemberName) &&
			!n.graph.HasProperty(membership, rdf.SysML+pMemberShortName):
		case m == mOwningMembership && n.meta(member) == mFeature:
		default:
			return false
		}
	}
	return true
}

// deriveAssignmentOperands links an AssignmentActionUsage stating neither operand to the two its
// members hold: the expression it owns for the target, and the value of its value parameter.
func deriveAssignmentOperands(graph *rdf.Graph, meta func(rdf.Term) string) {
	for _, subject := range graph.Subjects() {
		if meta(subject) != mAssignment || graph.HasProperty(subject, rdf.OpenSysML+xTarget) ||
			graph.HasProperty(subject, rdf.OpenSysML+xAssignedValue) {
			continue
		}
		targets, bases, values := assignmentOperands(graph, meta, subject)
		// Anything but one of each is no assignment this mapping wrote: the decoder refuses it.
		if len(targets) == 1 && len(values) == 1 && len(bases) <= 1 {
			// The assignment form (SysML.xtext AssignmentNode) spells the keyword.
			graph.Add(subject, rdf.OpenSysMLTerm(xDeclaredKeyword), rdf.String("assign"))
			graph.Add(subject, rdf.OpenSysMLTerm(xTarget), targets[0])
			graph.Add(subject, rdf.OpenSysMLTerm(xAssignedValue), values[0])
			if len(bases) == 1 {
				graph.Add(subject, rdf.OpenSysMLTerm(xTargetBase), bases[0])
			}
		}
	}
}

// assignmentOperands collects what the members of an assignment hold: the features it may
// target, the bases of a target chain, and the values it may assign.
func assignmentOperands(graph *rdf.Graph, meta func(rdf.Term) string, subject rdf.Term) (targets, bases, values []rdf.Term) {
	for _, membership := range graph.Objects(subject, rdf.SysML+pOwnedRelationship) {
		member := firstIRI(graph, membership, pOwnedRelatedElement, pMemberElement)
		switch meta(membership) {
		case mMembership:
			// A Membership stating a name is an alias the body declares, not the feature written.
			if !graph.HasProperty(membership, rdf.SysML+pMemberName) && !graph.HasProperty(membership, rdf.SysML+pMemberShortName) {
				targets = append(targets, membership)
			}
		case mOwningMembership:
			if meta(member) == mFeature || ontology.IsAncestorOrSelf(meta(member), mExpression) {
				targets = append(targets, member)
			}
		case mParameterMembership:
			// A named parameter is one the body declares, not an operand of the head.
			if graph.HasProperty(member, rdf.SysML+pDeclaredName) {
				continue
			}
			held, nests := parameterValues(graph, meta, member)
			if nests {
				bases = append(bases, held...)
			} else {
				values = append(values, held...)
			}
		}
	}
	return targets, bases, values
}

// parameterValues is the values a parameter owns, and whether it nests a feature: the target
// parameter nests the feature assigned, so the value it owns is the chain's base.
func parameterValues(graph *rdf.Graph, meta func(rdf.Term) string, parameter rdf.Term) (values []rdf.Term, nests bool) {
	for _, owned := range graph.Objects(parameter, rdf.SysML+pOwnedRelationship) {
		switch meta(owned) {
		case mFeatureMembership:
			nests = true
		case mFeatureValue:
			if value := firstIRI(graph, owned, pValue, pOwnedRelatedElement); value.Value != "" {
				values = append(values, value)
			}
		}
	}
	return values, nests
}

// deriveTransitionHeads states a TransitionUsage's collapsed head from the
// structure SysML v2 1.0 § 8.3.18.9 gives it: the source Membership, the trigger
// AcceptActionUsage, and the SuccessionAsUsage whose second end names the target.
func deriveTransitionHeads(graph *rdf.Graph, meta func(rdf.Term) string) {
	d := &transitionHeadDeriver{graph: graph, meta: meta, chains: chainOwnerIndex(graph, meta)}
	for _, subject := range graph.Subjects() {
		if meta(subject) == mTransition {
			d.derive(subject)
		}
	}
}

// transitionHeadDeriver reads the members a transition owns back into its head.
type transitionHeadDeriver struct {
	graph  *rdf.Graph
	meta   func(rdf.Term) string
	chains map[string][]rdf.Term
}

// tail is the feature a chain's last link names; any other term is itself.
func (d *transitionHeadDeriver) tail(term rdf.Term) rdf.Term {
	if !term.IsIRI() || d.meta(term) != mFeature {
		return term
	}
	links, err := chainLinksOf(d.graph, d.meta, d.chains, term)
	if err != nil || len(links) == 0 {
		links = d.graph.Objects(term, rdf.SysML+pChainingFeature)
	}
	if len(links) == 0 {
		return term
	}
	return links[len(links)-1]
}

// stateEnd adds end as the transition's property unless the head, or its
// feature form, already states one.
func (d *transitionHeadDeriver) stateEnd(transition rdf.Term, property, featureProperty string, end rdf.Term) {
	if !d.graph.HasProperty(transition, rdf.SysML+property) && !d.graph.HasProperty(transition, rdf.SysML+featureProperty) {
		d.graph.Add(transition, rdf.SysMLTerm(property), end)
	}
}

// derive states the head of one transition from the members it owns.
func (d *transitionHeadDeriver) derive(subject rdf.Term) {
	for i, ms := range d.graph.Objects(subject, rdf.SysML+pOwnedRelationship) {
		member := firstIRI(d.graph, ms, pMemberElement, pOwnedMemberElement, pOwnedRelatedElement)
		if member.Value == "" {
			continue
		}
		// The first member a transition owns may be its FeatureChainMember
		// owning the chain of `first a.b`: the source is the chain's last
		// link, and the chain is no body member.
		if i == 0 && d.meta(ms) == mOwningMembership && d.tail(member) != member {
			d.stateEnd(subject, pSource, pSourceFeature, d.tail(member))
			continue
		}
		switch d.meta(ms) {
		case mMembership:
			d.stateEnd(subject, pSource, pSourceFeature, member)
		case mTransitionFeatureMembership:
			// The trigger AcceptActionUsage is read by the decoder itself.
			if kind, _ := d.graph.Lexical(ms, rdf.SysML+pKind); kind == "effect" {
				d.graph.Add(subject, rdf.OpenSysMLTerm(xEffectMember), member)
				d.graph.Add(subject, rdf.OpenSysMLTerm(xHasEffect), rdf.Bool(true))
			}
		case mOwningMembership:
			d.deriveBodyMember(subject, member)
		}
	}
}

// deriveBodyMember reads an owned member as the succession naming the target,
// or else as a member of the transition's body.
func (d *transitionHeadDeriver) deriveBodyMember(subject, member rdf.Term) {
	if d.meta(member) == mSuccession {
		ends := successionEndReferents(d.graph, d.meta, member)
		if len(ends) == 2 && ends[1].feature.Value != "" {
			d.stateEnd(subject, pTarget, pTargetFeature, d.tail(ends[1].feature))
		}
		return
	}
	d.graph.Add(subject, rdf.OpenSysMLTerm(xBodyMember), member)
	d.graph.Add(subject, rdf.OpenSysMLTerm(xHasBody), rdf.Bool(true))
}

// endReferent is what a succession end refers to, and how: through a written
// ReferenceSubsetting, an implied one (a derivation, not a written end), or a collapsed edge alone.
type endReferent struct {
	feature          rdf.Term
	written, implied bool
}

// successionEndReferents is what each end feature a succession owns through
// EndFeatureMembership refers to, in order; an end that refers to nothing is empty.
func successionEndReferents(graph *rdf.Graph, meta func(rdf.Term) string, succession rdf.Term) []endReferent {
	var out []endReferent
	for _, ms := range graph.Objects(succession, rdf.SysML+pOwnedRelationship) {
		if meta(ms) != mEndFeatureMembership {
			continue
		}
		end := firstIRI(graph, ms, pMemberElement, pOwnedMemberElement, pOwnedRelatedElement)
		if end.Value == "" {
			continue
		}
		referent := endReferent{feature: firstObject(graph, end, pReferences)}
		for _, rel := range graph.Objects(end, rdf.SysML+pOwnedRelationship) {
			if meta(rel) != mReferenceSubsetting {
				continue
			}
			implied := graph.BoolValue(rel, rdf.SysML+pIsImplied)
			referent = endReferent{
				feature: firstObject(graph, rel, pReferencedFeature, pTarget),
				written: !implied,
				implied: implied,
			}
			if referent.written {
				break
			}
		}
		out = append(out, referent)
	}
	return out
}

// dropStatedDefaults removes triples the sparse form
// writes where this mapping writes nothing: a stated default reads identically
// to an absent one, and a printed keyword would declare it twice.
func dropStatedDefaults(graph *rdf.Graph, meta func(rdf.Term) string, elementForm bool, chainIndex map[string][]rdf.Term) (*rdf.Graph, error) {
	if !elementForm {
		// Only the element form states defaults and implied restatements; a
		// graph minted to this mapping means every triple it writes.
		return graph, nil
	}
	d, err := newDefaultDropper(graph, meta, chainIndex)
	if err != nil {
		return nil, err
	}
	var unresolvedTriples []rdf.Triple
	chained, named := map[rdf.Triple]bool{}, map[rdf.Triple]bool{}
	graph.RewriteTriples(func(triple *rdf.Triple) bool {
		if d.dropped(triple.Subject.Value) || d.ownsDroppedMember(triple.Subject) {
			return false
		}
		object, keep := triple.Object, true
		if object.IsIRI() {
			var unresolvedName string
			object, unresolvedName, keep = d.iriObject(*triple)
			if keep && !object.IsIRI() {
				chained[rdf.Triple{Subject: triple.Subject, Predicate: rdf.AnnotationJSONTerm(rdf.LocalName(triple.Predicate.Value))}] = true
			}
			if keep && unresolvedName != "" {
				named[rdf.Triple{Subject: triple.Subject, Predicate: rdf.AnnotationJSONTerm(rdf.LocalName(triple.Predicate.Value))}] = true
				unresolvedTriples = append(unresolvedTriples, rdf.Triple{
					Subject: triple.Subject, Predicate: triple.Predicate,
					Object: writtenReference(unresolvedName),
				})
				return false
			}
		}
		if keep && !object.IsIRI() {
			object, keep = d.literalObject(*triple, object)
		}
		if !keep {
			return false
		}
		triple.Object = object
		return true
	})
	if len(chained) > 0 {
		// The typed triples now write a chain where the collection's annotation names its last
		// feature: they keep the order, and the annotation would only disagree with them.
		graph.RewriteTriples(func(triple *rdf.Triple) bool {
			return !chained[rdf.Triple{Subject: triple.Subject, Predicate: triple.Predicate}]
		})
	}
	if len(named) > 0 {
		// The typed triples now write a name where the collection's annotation references the id
		// that name minted: the annotation writes the name too, at the place it orders it.
		graph.RewriteTriples(func(triple *rdf.Triple) bool {
			if named[rdf.Triple{Subject: triple.Subject, Predicate: triple.Predicate}] {
				triple.Object = d.namedCollection(triple.Object)
			}
			return true
		})
	}
	for _, triple := range unresolvedTriples {
		graph.AddTriple(triple)
	}
	for member, name := range d.unresolvedRef {
		graph.Add(rdf.IRI(member), rdf.SysMLTerm(pMemberElement), rdf.String(name))
	}
	return graph, nil
}

// namedCollection is a collection annotation with every member referencing the id an unresolved
// name minted written as that name.
func (d *defaultDropper) namedCollection(annotation rdf.Term) rdf.Term {
	members, err := rdf.ParseCollectionJSON(annotation.Value)
	if err != nil {
		return annotation
	}
	spelled := make([]string, 0, len(members))
	for _, member := range members {
		if name := d.unresolvedID[member.ID[strings.LastIndex(member.ID, ":")+1:]]; member.ID != "" && name != "" {
			member = rdf.CollectionMember{Literal: writtenReference(name)}
		}
		text, err := member.JSON()
		if err != nil {
			return annotation
		}
		spelled = append(spelled, text)
	}
	return rdf.String("[" + strings.Join(spelled, ",") + "]")
}

var (
	// The element collections the mapping reads members from.
	memberCollections = map[string]bool{
		"member": true, "ownedMember": true, "ownedElement": true,
		"ownedFeature": true, "input": true, "output": true,
	}
	// A membership's generic relationship ends restate its member ends; when
	// the member is an expression part they would reference a node.
	membershipEnds = map[string]bool{
		"source": true, "target": true, "relatedElement": true,
	}
	// The collapsed head properties a minted relationship restates.
	collapsedProps = map[string]bool{
		"type": true, "specializes": true, "subsets": true,
		"redefines": true, "references": true,
	}
	// The structural ends an element owns and is owned through: a chain
	// segment stays an element to these, a written name to everything else.
	structuralProps = map[string]bool{
		pOwningRelatedElement: true, pOwner: true, pOwningNamespace: true,
		pOwningRelationship: true, pOwningMembership: true, pOwnedRelationship: true,
		pOwnedRelatedElement: true, "relatedElement": true, pMemberElement: true,
		pOwnedMemberElement: true, pMembershipOwningNamespace: true,
		"owningFeatureMembership": true, "owningFeature": true,
	}
	// The properties whose literal objects are a reference written as a name;
	// each is canonicalized so writing it back quotes it once.
	referenceNameProps = map[string]bool{
		pMemberElement: true, "referent": true, pTargetFeature: true,
		pFunction: true, pClient: true, pSupplier: true, pSource: true,
		pTarget: true, "relatedElement": true, "importedNamespace": true,
		"type": true, "specializes": true, "subsets": true,
		"redefines": true, "references": true,
	}
)

// derivedCollections reports the derived collections the full form restates
// over owned structure: the owned relationships state them, so the derived
// list cannot contradict them.
func derivedCollections(local string) bool {
	switch local {
	case pChainingFeature, "relatedFeature", "relatedType", "associationEnd", "connectorEnd":
		return true
	}
	return local == pArgument || local == "definition" || strings.HasSuffix(local, "Definition")
}

// defaultDropper indexes what the element form restates or derives, so the
// copy can tell a statement from a restatement triple by triple.
type defaultDropper struct {
	graph              *rdf.Graph
	meta               func(rdf.Term) string
	membershipOwned    map[string]bool
	nodeOwned          map[string]bool
	membershipSubjects map[string]bool
	backed             map[string]map[string]bool
	featured           map[string]map[string]bool
	chainIndex         map[string][]rdf.Term
	featureOwner       map[string]rdf.Term
	featureOwningType  map[string]rdf.Term
	unresolvedRef      map[string]string
	unresolvedID       map[string]string
	unresolvedTR       map[string]bool
	chainSegment       map[string]string
	unresolvedOwner    map[string]bool
	memberOwnerOf      map[string]string
	implied            map[string]bool
}

func newDefaultDropper(graph *rdf.Graph, meta func(rdf.Term) string, chainIndex map[string][]rdf.Term) (*defaultDropper, error) {
	unresolvedID, unresolvedTR := unresolvedNames(graph, meta)
	chainSegment, err := chainSegmentsIn(graph, meta, chainIndex, unresolvedID)
	if err != nil {
		return nil, err
	}
	unresolvedRef := unresolvedRefsIn(graph, meta)
	backed, featured := backedIn(graph, meta, newPortDefinitionIndex(graph, meta, graph.Subjects()))
	featureOwner, featureOwningType := featureOwnersIn(graph, meta)
	return &defaultDropper{
		graph:              graph,
		meta:               meta,
		membershipOwned:    membershipOwnedIn(graph, meta),
		nodeOwned:          nodeOwnedIn(graph, meta),
		membershipSubjects: membershipSubjectsIn(graph, meta),
		backed:             backed,
		featured:           featured,
		chainIndex:         chainIndex,
		featureOwner:       featureOwner,
		featureOwningType:  featureOwningType,
		unresolvedRef:      unresolvedRef,
		unresolvedID:       unresolvedID,
		unresolvedTR:       unresolvedTR,
		chainSegment:       chainSegment,
		unresolvedOwner:    unresolvedOwnersIn(graph, unresolvedRef),
		memberOwnerOf:      memberOwnersIn(graph, meta),
		implied:            impliedIn(graph),
	}, nil
}

// dropped reports whether every triple of the subject is dropped: an element
// a membership owns, an implied one, or an unresolved-name annotation.
func (d *defaultDropper) dropped(v string) bool {
	subject := rdf.IRI(v)
	if d.implied[v] && d.membershipSubjects[v] {
		return false
	}
	if d.implied[v] && d.meta(subject) == mReferenceSubsetting {
		referencing := firstIRI(d.graph, subject, pReferencingFeature, pOwningFeature, pOwningRelatedElement, pOwner)
		if d.meta(referencing) == mReferenceUsage &&
			!d.graph.HasProperty(referencing, rdf.SysML+pReferences) {
			return d.membershipOwned[v] || d.unresolvedTR[v]
		}
	}
	if d.implied[v] && d.meta(subject) == mRedefinition {
		referencing := firstIRI(d.graph, subject, pOwningRelatedElement, pOwner)
		membership := firstIRI(d.graph, referencing, pOwningMembership, pOwningRelationship)
		owner := firstIRI(d.graph, membership, pOwningRelatedElement, pOwner)
		if d.meta(referencing) == mReferenceUsage &&
			d.meta(membership) == mParameterMembership &&
			d.meta(owner) == mTransition {
			return d.membershipOwned[v] || d.unresolvedTR[v]
		}
	}
	if d.implied[v] && d.meta(subject) == mRedefinition &&
		d.meta(firstIRI(d.graph, subject, pOwningRelatedElement, pOwner)) == mFlowEnd {
		return d.membershipOwned[v] || d.unresolvedTR[v]
	}
	return d.membershipOwned[v] || d.implied[v] || d.unresolvedTR[v]
}

// ownsDroppedMember reports a membership existing only to own an artifact the
// copy drops; a member the name restore already handled stays literal.
func (d *defaultDropper) ownsDroppedMember(subject rdf.Term) bool {
	if !d.membershipSubjects[subject.Value] {
		return false
	}
	member := firstIRI(d.graph, subject, pMemberElement, pOwnedMemberElement)
	return member.Value != "" && d.unresolvedTR[member.Value]
}

// impliedIncluded reports whether subject, an element of an external writer's
// element form, states Element::isImpliedIncluded as that form's elements do.
func (d *defaultDropper) impliedIncluded(subject rdf.Term) bool {
	return d.graph.HasProperty(subject, rdf.SysML+pIsImpliedIncluded)
}

// iriObject is the object an IRI-valued triple is copied with — a chain
// segment becomes the chain's text — the name an unresolved reference was
// written as, and whether the triple is kept at all.
func (d *defaultDropper) iriObject(triple rdf.Triple) (object rdf.Term, unresolvedName string, keep bool) {
	object = triple.Object
	local := rdf.LocalName(triple.Predicate.Value)
	flowEndReference := local == pReferencedFeature && d.meta(triple.Subject) == mReferenceSubsetting &&
		d.meta(firstIRI(d.graph, triple.Subject, pReferencingFeature, pOwningRelatedElement, pOwner)) == mFlowEnd
	if text, segment := d.chainSegment[object.Value]; segment && !structuralProps[local] && !flowEndReference {
		object = rdf.TypedLiteral(text, rdf.OpenSysML+dtExpression)
	}
	// A reference the writer could not resolve becomes the name it wrote,
	// once the derived edges restating it are dropped.
	if tail := object.Value[strings.LastIndex(object.Value, ":")+1:]; d.unresolvedID[tail] != "" && d.meta(object) == "" {
		unresolvedName = d.unresolvedID[tail]
	}
	if _, unresolved := d.unresolvedRef[triple.Subject.Value]; unresolved && local == pMemberElement {
		return object, unresolvedName, false
	}
	if d.dropsRestatedEnd(triple.Subject, local, object) {
		return object, unresolvedName, false
	}
	if d.unresolvedOwner[triple.Subject.Value] && d.meta(object) == "" && unresolvedName == "" {
		switch local {
		case "referent", pTargetFeature, pFunction:
			return object, unresolvedName, false
		}
	}
	if d.dropsDerivedEdge(triple.Subject, local, object) {
		return object, unresolvedName, false
	}
	return object, unresolvedName, true
}

// dropsRestatedEnd reports an IRI edge that restates ownership or a member end
// the copy already carries.
func (d *defaultDropper) dropsRestatedEnd(subject rdf.Term, local string, object rdf.Term) bool {
	membership := d.membershipSubjects[subject.Value]
	switch {
	case (d.nodeOwned[object.Value] || d.dropped(object.Value)) &&
		(memberCollections[local] || membership && membershipEnds[local]):
		return true
	case membership && membershipEnds[local]:
		// A membership's generic ends restate its member ends; a member an
		// expression owns by node is not among them.
		return true
	case (local == pSource || local == pTarget) && ontology.IsAncestorOrSelf(d.meta(subject), "Succession") && !flowMetaclasses[d.meta(subject)]:
		// A succession's source and target tell an end written with a name that reaches its element
		// from one whose name the body states another way, so they stay.
		return false
	case membershipEnds[local] && relationshipLike(d.meta(subject)) && d.meta(subject) != "ReferenceSubsetting":
		// A relationship's generic ends restate its member ends, the client
		// and supplier it owns by name aside.
		return true
	case local == pAnnotatedElement && d.memberOwnerOf[subject.Value] == object.Value:
		// An annotating member's annotated element is its owner, restated:
		// the compact form states ownership alone.
		return true
	case d.nodeOwned[subject.Value] && (local == pOwningNamespace || local == pOwner):
		// A node's namespace is its owning membership's, which the full
		// form also states directly.
		return true
	}
	return false
}

// dropsDerivedEdge reports a derived head property or argument list no
// declared relationship backs.
func (d *defaultDropper) dropsDerivedEdge(subject rdf.Term, local string, object rdf.Term) bool {
	switch local {
	case "featuringType":
		// A featuring type no TypeFeaturing declares is a statement unless the graph derives it.
		return d.meta(subject) != mTypeFeaturing && !d.featured[subject.Value][object.Value] &&
			d.impliedIncluded(subject) && d.derivesFeaturingType(subject, object)
	case "type", "specializes", "subsets", "redefines", "references":
		return !relationshipEndHolder(d.meta(subject)) && !d.backed[subject.Value][object.Value] && d.impliedIncluded(subject)
	case pArgument:
		// The argument list is derived from the parameters the expression
		// owns; the owned structure is what is stated.
		return d.impliedIncluded(subject) && ownsParameterMembership(d.graph, d.meta, subject)
	}
	return false
}

// literalObject is the object a literal-valued triple is copied with, and
// whether it is kept at all.
func (d *defaultDropper) literalObject(triple rdf.Triple, object rdf.Term) (rdf.Term, bool) {
	local := rdf.LocalName(triple.Predicate.Value)
	json := strings.HasPrefix(triple.Predicate.Value, rdf.AnnotationJSON)
	if json && (memberCollections[local] || membershipEnds[local] ||
		derivedCollections(local) && d.impliedIncluded(triple.Subject) ||
		collapsedProps[local] && !relationshipEndHolder(d.meta(triple.Subject)) && d.impliedIncluded(triple.Subject)) {
		// A collection restated under json: agrees with the typed triples
		// only while none is dropped; the derived list is dropped whole instead.
		return object, false
	}
	if json && local == "featuringType" {
		return d.statedFeaturingTypes(triple.Subject, object)
	}
	if referenceNameProps[local] && object.Datatype() != rdf.OpenSysML+dtExpression && !json {
		object = rdf.String(canonicalName(object.Value))
	}
	if !json {
		switch local {
		case pQualifiedName:
			object = rdf.String(naming.Escaped(mappingQualifiedNameFromSpec(object.Value)))
		case xMappingQualifiedName, xPositionalName:
			object = rdf.String(plainQualifiedName(object.Value))
		}
	}
	return object, !d.dropsLiteral(triple.Subject, local, object)
}

// derivesFeaturingType reports a featuring type the feature has without stating it (KerML
// 8.3.3.3.4): its owning type, one its owner or its first chaining feature is featured by, or
// the one default of a connector.
func (d *defaultDropper) derivesFeaturingType(subject, object rdf.Term) bool {
	graph := d.graph
	if d.ownedBy(subject, object) {
		return true
	}
	featuredBy := func(feature rdf.Term) bool {
		return d.featured[feature.Value][object.Value] ||
			slices.Contains(graph.Objects(feature, rdf.SysML+"featuringType"), object)
	}
	sources := d.ownersOf(subject)
	if links, err := chainLinksOf(graph, d.meta, d.chainIndex, subject); err == nil && len(links) > 0 {
		sources = append(sources, links[0])
	}
	return slices.ContainsFunc(sources, featuredBy) || d.connectorDefault(subject, object)
}

// connectorDefault reports the one featuring type a connector has by default: no type owns it,
// no clause features it, it states no other, and it is the one type its ends share.
func (d *defaultDropper) connectorDefault(subject, object rdf.Term) bool {
	if len(d.featured[subject.Value]) != 0 || len(d.owningTypesOf(subject)) != 0 ||
		len(d.graph.Objects(subject, rdf.SysML+"featuringType")) != 1 {
		return false
	}
	related := d.graph.Objects(subject, rdf.SysML+pRelatedFeature)
	if len(related) == 0 {
		return false
	}
	shared := d.typesFeaturing(related[0])
	for _, feature := range related[1:] {
		of := d.typesFeaturing(feature)
		for t := range shared {
			if !of[t] {
				delete(shared, t)
			}
		}
	}
	return len(shared) == 1 && shared[object.Value]
}

// typesFeaturing is every type a feature is featured by: its owning type, the ones it states
// and the ones its TypeFeaturings declare.
func (d *defaultDropper) typesFeaturing(feature rdf.Term) map[string]bool {
	types := map[string]bool{}
	for _, t := range append(d.owningTypesOf(feature), d.graph.Objects(feature, rdf.SysML+"featuringType")...) {
		types[t.Value] = true
	}
	for t := range d.featured[feature.Value] {
		types[t] = true
	}
	return types
}

// ownersOf is what owns a feature: its stated owner and the owner of its owning membership.
func (d *defaultDropper) ownersOf(feature rdf.Term) []rdf.Term {
	owners := d.graph.Objects(feature, rdf.SysML+pOwner)
	if owner, ok := d.featureOwner[feature.Value]; ok {
		owners = append(owners, owner)
	}
	return owners
}

// owningTypesOf is the type that owns a feature through a FeatureMembership: the owning type
// it states, and the owner of its membership where that is a FeatureMembership.
func (d *defaultDropper) owningTypesOf(feature rdf.Term) []rdf.Term {
	types := d.graph.Objects(feature, rdf.SysML+pOwningType)
	if owner, ok := d.featureOwningType[feature.Value]; ok {
		types = append(types, owner)
	}
	return types
}

// ownedBy reports whether a type is a feature's owning type; a `member` feature has none.
func (d *defaultDropper) ownedBy(feature, t rdf.Term) bool {
	return slices.Contains(d.owningTypesOf(feature), t)
}

// featureOwnersIn is member -> owner for every owning membership, read from the ends a sparse
// graph states as indexMemberships reads them, and the same for the FeatureMemberships alone.
func featureOwnersIn(graph *rdf.Graph, meta func(rdf.Term) string) (owners, owningTypes map[string]rdf.Term) {
	owners, owningTypes = map[string]rdf.Term{}, map[string]rdf.Term{}
	for _, subject := range graph.Subjects() {
		m := meta(subject)
		if !owningMembershipLike(m) {
			continue
		}
		owner := firstIRI(graph, subject, pMembershipOwningNamespace, pOwningRelatedElement, pOwner)
		member := firstIRI(graph, subject, pMemberElement, pOwnedMemberElement, pOwnedMemberFeature,
			pOwnedVariantUsage, pOwnedResultExpression, pOwnedMemberParameter, pOwnedRelatedElement)
		if owner.Value == "" || member.Value == "" {
			continue
		}
		owners[member.Value] = owner
		if ontology.IsAncestorOrSelf(m, "FeatureMembership") {
			owningTypes[member.Value] = owner
		}
	}
	return owners, owningTypes
}

// statedFeaturingTypes is a featuringType list less the derived members its typed triples are
// dropped for, in the order it states, and whether any member is left to state.
func (d *defaultDropper) statedFeaturingTypes(subject, list rdf.Term) (rdf.Term, bool) {
	derived := map[string]bool{}
	for _, object := range d.graph.Objects(subject, rdf.SysML+"featuringType") {
		if !d.dropsDerivedEdge(subject, "featuringType", object) {
			continue
		}
		if spelled, err := rdf.ValueJSON(subject, object); err == nil {
			derived[spelled] = true
		}
	}
	members, err := rdf.ParseCollectionJSON(list.Value)
	if len(derived) == 0 || err != nil {
		// Nothing is dropped, or the list is malformed and is refused where it is reconciled.
		return list, true
	}
	var stated []string
	for _, member := range members {
		spelled, err := member.JSON()
		if err != nil {
			return list, true
		}
		if !derived[spelled] {
			stated = append(stated, spelled)
		}
	}
	return rdf.String("[" + strings.Join(stated, ",") + "]"), len(stated) > 0
}

// dropsLiteral reports a literal that states a default or a derivable value.
func (d *defaultDropper) dropsLiteral(subject rdf.Term, local string, object rdf.Term) bool {
	graph, meta := d.graph, d.meta
	addressed := local == pQualifiedName || local == xMappingQualifiedName
	switch {
	case addressed && d.impliedIncluded(subject) &&
		!graph.HasProperty(subject, rdf.SysML+pDeclaredName) &&
		!graph.HasProperty(subject, rdf.SysML+pDeclaredShortName):
		// The full form derives a qualified name for the unnamed too;
		// the compact form leaves the name to be derived.
		return true
	case addressed && underSubaction(graph, meta, subject):
		// This mapping positions a subaction's action under its
		// membership (`S::@0::ops`); the full form's name skips it.
		return true
	case local == pElementID && strings.HasSuffix(subject.Value, object.Value):
		// An elementId identical to the IRI's id is derivable.
		return true
	case local == "isReference" && object.Value == "true" && d.impliedIncluded(subject):
		// A derived reference usage writes no `ref` of its own.
		return true
	case (local == "mayTimeVary" || local == "isVariable") && object.Value == "true" &&
		(d.impliedIncluded(subject) || ontology.IsAncestorOrSelf(d.meta(subject), "Feature")):
		// A usage's isVariable is its derived mayTimeVary, and a `var` keyword is
		// carried by its prefix: the flag is stated, never a keyword's source.
		return true
	case local == "isConstant" && object.Value == "true" &&
		graph.BoolValue(subject, rdf.SysML+"isEnd") && d.impliedIncluded(subject):
		// KerML Feature: `isEnd and isVariable implies isConstant`, so a
		// variable end is constant without the keyword.
		return true
	case local == pVisibility && object.Value == "public":
		// Public is the visibility a member writes nothing for.
		return true
	}
	return false
}

// membershipOwnedIn is every element owned by a membership — an annotation of
// the membership, or an implied-include membership nested under one — which is
// no member of the model; the compact form writes it as the memberElement
// literal alone.
func membershipOwnedIn(graph *rdf.Graph, meta func(rdf.Term) string) map[string]bool {
	membershipOwned := map[string]bool{}
	for _, subject := range graph.Subjects() {
		owner := firstIRI(graph, subject, pOwningRelatedElement, pOwner, pMembershipOwningNamespace, pOwningNamespace)
		if owner.Value == "" {
			if ms := firstIRI(graph, subject, pOwningRelationship, pOwningMembership); ms.Value != "" {
				owner = firstIRI(graph, ms, pOwningRelatedElement, pOwner, pMembershipOwningNamespace)
			}
		}
		if m := meta(owner); m != "" && (strings.HasSuffix(m, "Membership") || strings.HasSuffix(m, "Import")) {
			membershipOwned[subject.Value] = true
		}
	}
	return membershipOwned
}

// nodeOwnedIn is every expression part the collections a derived property
// lists count — a MultiplicityRange or a bound is part of its owner's
// structure, not a member — as a member of the element collections the
// mapping reads.
func nodeOwnedIn(graph *rdf.Graph, meta func(rdf.Term) string) map[string]bool {
	nodeOwned := map[string]bool{}
	for _, subject := range graph.Subjects() {
		m := meta(subject)
		if m == "" || !(owningMembershipLike(m) || strings.HasSuffix(m, "Membership") || strings.HasSuffix(m, "Import")) {
			continue
		}
		member := firstIRI(graph, subject, pMemberElement, pOwnedMemberElement, pOwnedRelatedElement)
		if member.Value == "" {
			continue
		}
		owner := firstIRI(graph, subject, pOwningRelatedElement, pOwner, pMembershipOwningNamespace)
		if expressionMetaclasses[meta(member)] || m == mFeatureValue ||
			(m == mParameterMembership || m == mReturnParameterMembership) && expressionMetaclasses[meta(owner)] {
			nodeOwned[member.Value] = true
		}
	}
	return nodeOwned
}

// membershipSubjectsIn is every membership and import.
func membershipSubjectsIn(graph *rdf.Graph, meta func(rdf.Term) string) map[string]bool {
	membershipSubjects := map[string]bool{}
	for _, subject := range graph.Subjects() {
		m := meta(subject)
		if m != "" && (owningMembershipLike(m) || strings.HasSuffix(m, "Membership") || strings.HasSuffix(m, "Import")) {
			membershipSubjects[subject.Value] = true
		}
	}
	return membershipSubjects
}

// backedIn is owner -> target for every declared relationship: the full form
// restates each as a derived property on its owner; only an edge a minted
// relationship element carries is a statement. A derived edge unbacked by one
// is dropped — the toolkit marks the elements it derives these for with
// isImpliedIncluded. featured is the same for the TypeFeaturings alone.
func backedIn(graph *rdf.Graph, meta func(rdf.Term) string, portDefinitions portDefinitionIndex) (backed, featured map[string]map[string]bool) {
	backed, featured = map[string]map[string]bool{}, map[string]map[string]bool{}
	state := func(edges map[string]map[string]bool, owner, object string) {
		if edges[owner] == nil {
			edges[owner] = map[string]bool{}
		}
		edges[owner][object] = true
	}
	for _, subject := range graph.Subjects() {
		m := meta(subject)
		if m == "" || !relationshipLike(m) {
			continue
		}
		if graph.BoolValue(subject, rdf.SysML+pIsImplied) {
			// An implied element restates a derivation its owner did not
			// declare; it backs no collapsed statement either.
			continue
		}
		owner := firstIRI(graph, subject, pOwningRelatedElement, pOwner)
		if owner.Value == "" {
			continue
		}
		for _, end := range relationshipTargetEnds {
			for _, object := range graph.Objects(subject, rdf.SysML+end) {
				if m == mConjugatedPortTyping && object.IsIRI() {
					// The head writes `~P`; the derived type `~P` is not what it states.
					object = portDefinitions.original(graph, meta, subject, object)
				}
				state(backed, owner.Value, object.Value)
				if m == mTypeFeaturing {
					state(featured, owner.Value, object.Value)
				}
			}
		}
	}
	return backed, featured
}

// unresolvedRefsIn is member -> name for every memberElement the compact form
// wrote as a `{"@ref"}` name the full form resolved to a library IRI and
// annotated with the name it could not resolve; the name is what the member states.
func unresolvedRefsIn(graph *rdf.Graph, meta func(rdf.Term) string) map[string]string {
	unresolvedRef := map[string]string{}
	for _, subject := range graph.Subjects() {
		if meta(subject) != "TextualRepresentation" {
			continue
		}
		language, _ := graph.Lexical(subject, rdf.SysML+"language")
		body, hasBody := graph.Lexical(subject, rdf.SysML+"body")
		if language != unresolvedReferenceLanguage || !hasBody {
			continue
		}
		owner := firstIRI(graph, subject, "representedElement", "annotatedElement", pOwner)
		if owner.Value != "" {
			unresolvedRef[owner.Value] = canonicalName(body)
		}
	}
	return unresolvedRef
}

// chainSegmentsIn is the text of every unnamed Feature a relationship relates
// as a feature chain's segment: `a.b.c` is the chain of features its
// FeatureChaining elements name, so a reference to it is written as that
// chain's text, not as the element.
func chainSegmentsIn(graph *rdf.Graph, meta func(rdf.Term) string, chainIndex map[string][]rdf.Term, unresolvedID map[string]string) (map[string]string, error) {
	chainSegment := map[string]string{}
	for _, subject := range graph.Subjects() {
		text, ok, err := chainTextIn(graph, meta, chainIndex, unresolvedID, subject)
		if err != nil {
			return nil, err
		}
		if ok {
			chainSegment[subject.Value] = text
		}
	}
	// The element owning an unresolved membership is annotated the same way
	// through its derived referent properties.
	return chainSegment, nil
}

// unresolvedOwnersIn is every element owning an unresolved membership, which is
// annotated the same way through its derived referent properties.
func unresolvedOwnersIn(graph *rdf.Graph, unresolvedRef map[string]string) map[string]bool {
	unresolvedOwner := map[string]bool{}
	for member := range unresolvedRef {
		if owner := firstIRI(graph, rdf.IRI(member), pOwningRelatedElement, pOwner); owner.Value != "" {
			unresolvedOwner[owner.Value] = true
		}
	}
	// memberOwnerOf is the element a membership-owned member belongs to.
	return unresolvedOwner
}

// memberOwnersIn is member -> the element a membership-owned member belongs to.
func memberOwnersIn(graph *rdf.Graph, meta func(rdf.Term) string) map[string]string {
	memberOwnerOf := map[string]string{}
	for _, subject := range graph.Subjects() {
		m := meta(subject)
		if m == "" || !(owningMembershipLike(m) || strings.HasSuffix(m, "Membership") || strings.HasSuffix(m, "Import")) {
			continue
		}
		member := firstIRI(graph, subject, pMemberElement, pOwnedMemberElement, pOwnedRelatedElement)
		owner := firstIRI(graph, subject, pOwningRelatedElement, pOwner, pMembershipOwningNamespace)
		if member.Value != "" && owner.Value != "" {
			memberOwnerOf[member.Value] = owner.Value
		}
	}
	return memberOwnerOf
}

// impliedIn is every implied element, which restates a derivation rather than
// stating one: the extra specialization a minted element does not declare is
// dropped whole.
func impliedIn(graph *rdf.Graph) map[string]bool {
	implied := map[string]bool{}
	for _, triple := range graph.Triples() {
		if rdf.LocalName(triple.Predicate.Value) == "isImplied" &&
			!triple.Object.IsIRI() && triple.Object.Value == "true" {
			implied[triple.Subject.Value] = true
		}
	}
	return implied
}

// ownsParameterMembership reports whether subject owns a ParameterMembership.
func ownsParameterMembership(graph *rdf.Graph, meta func(rdf.Term) string, subject rdf.Term) bool {
	for _, rel := range graph.Objects(subject, rdf.SysML+pOwnedRelationship) {
		if meta(rel) == mParameterMembership {
			return true
		}
	}
	return false
}

// writtenReference is the literal for a reference written as name: a qualified
// name stays a name, a feature chain is expression text so it is not re-quoted.
func writtenReference(name string) rdf.Term {
	if _, ok := source.QualifiedNameSegments(name); ok {
		return rdf.String(name)
	}
	return rdf.TypedLiteral(name, rdf.OpenSysML+dtExpression)
}

// unresolvedNames indexes the references the writer could not resolve: the
// uuid5(OID, "unresolved:"+name) id the full form mints -> the name written, and
// the TextualRepresentation elements carrying those names.
func unresolvedNames(graph *rdf.Graph, meta func(rdf.Term) string) (map[string]string, map[string]bool) {
	unresolvedID := map[string]string{}
	unresolvedTR := map[string]bool{}
	for _, subject := range graph.Subjects() {
		if meta(subject) != "TextualRepresentation" {
			continue
		}
		language, _ := graph.Lexical(subject, rdf.SysML+"language")
		body, hasBody := graph.Lexical(subject, rdf.SysML+"body")
		if language != unresolvedReferenceLanguage || !hasBody {
			continue
		}
		unresolvedID[identity.UnresolvedElementID(body)] = canonicalName(body)
		unresolvedTR[subject.Value] = true
	}
	return unresolvedID, unresolvedTR
}

// plainQualifiedName spells the identity form of a qualified name; a bare `@` segment is
// an address segment already, which a name beginning with `@` is only when quoted.
func plainQualifiedName(name string) string {
	segments := naming.Segments(name)
	for i, segment := range segments {
		if strings.HasPrefix(segment, "@") {
			continue
		}
		segments[i] = naming.Segment(identityName(segment))
	}
	return strings.Join(segments, "::")
}

// canonicalName returns a written qualified name in its canonical spelling:
// segments split on `::` outside quotes, each requoted and escaped again.
func canonicalName(name string) string {
	segments, ok := source.QualifiedNameSegments(name)
	if !ok {
		return name
	}
	return source.QualifiedNameOf(segments)
}

// underSubaction reports whether a StateSubactionMembership owns subject or
// one of the elements it is nested in.
func underSubaction(graph *rdf.Graph, meta func(rdf.Term) string, subject rdf.Term) bool {
	for seen := map[string]bool{}; subject.IsIRI() && !seen[subject.Value]; {
		seen[subject.Value] = true
		ms := firstIRI(graph, subject, pOwningRelationship)
		if meta(ms) == mSubaction {
			return true
		}
		subject = firstIRI(graph, ms, pOwningRelatedElement, pOwner)
	}
	return false
}

// bareSubactionMembership reports the writer's shape for a bare `entry;`: the StateSubactionMembership's id is
// minted from the anonymous empty action's (`<action>_om`), which takes the membership's position.
func bareSubactionMembership(graph *rdf.Graph, membership, member rdf.Term) bool {
	ms, ok := graph.Lexical(membership, rdf.SysML+pElementID)
	id, has := graph.Lexical(member, rdf.SysML+pElementID)
	return ok && has && ms == id+rdf.OwningMembershipSuffix
}

// bareSubaction reports a StateSubactionMembership of the bare `entry;` shape.
func (n *normalizer) bareSubaction(subject rdf.Term) bool {
	if n.meta(subject) != mSubaction {
		return false
	}
	member := firstIRI(n.graph, subject, pOwnedMemberElement, pMemberElement)
	return member.IsIRI() && bareSubactionMembership(n.graph, subject, member)
}
