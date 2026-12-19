package export

// The normative relationship elements the mapping materializes beside the
// collapsed head properties: the FeatureTyping, Subsetting and friends the
// abstract syntax owns for every `: T`, `:>` and `:>>` a head states, the
// Memberships an expression's referent is related through, and the
// MultiplicityRange bounds are held by. The collapsed properties stay; these
// elements are additional, and the decoder verifies they agree rather than
// choosing between them.

import (
	"cmp"
	"fmt"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

// Metaclasses of the materialized relationship elements.
const (
	mFeatureTyping                     = "FeatureTyping"
	mSubclassification                 = "Subclassification"
	mSubsetting                        = "Subsetting"
	mSpecialization                    = "Specialization"
	mRedefinition                      = "Redefinition"
	mCrossSubsetting                   = "CrossSubsetting"
	mUnioning                          = "Unioning"
	mIntersecting                      = "Intersecting"
	mDifferencing                      = "Differencing"
	mDisjoining                        = "Disjoining"
	mFeatureInverting                  = "FeatureInverting"
	mTypeFeaturing                     = "TypeFeaturing"
	mFlow                              = "Flow"
	mFlowUsage                         = "FlowUsage"
	mSuccessionFlow                    = "SuccessionFlow"
	mSuccessionFlowUsage               = "SuccessionFlowUsage"
	mFlowEnd                           = "FlowEnd"
	mPayloadFeature                    = "PayloadFeature"
	mMultiplicityRange                 = "MultiplicityRange"
	mMembership                        = "Membership"
	mConjugatedPortDefinition          = "ConjugatedPortDefinition"
	mConjugatedPortTyping              = "ConjugatedPortTyping"
	mPortConjugation                   = "PortConjugation"
	mRequirementConstraintMembership   = "RequirementConstraintMembership"
	mSubjectMembership                 = "SubjectMembership"
	mActorMembership                   = "ActorMembership"
	mStakeholderMembership             = "StakeholderMembership"
	mObjectiveMembership               = "ObjectiveMembership"
	mElementFilterMembership           = "ElementFilterMembership"
	mViewRenderingMembership           = "ViewRenderingMembership"
	mFramedConcernMembership           = "FramedConcernMembership"
	mRequirementVerificationMembership = "RequirementVerificationMembership"
	mConstraintUsage                   = "ConstraintUsage"
	mReferenceUsage                    = "ReferenceUsage"
	mUsage                             = "Usage"
	pMultiplicity                      = "multiplicity"
	pCondition                         = "condition"
	pConjugatedPortDefinition          = "conjugatedPortDefinition"
	pPortDefinition                    = "portDefinition"
	pOwnedPortConjugator               = "ownedPortConjugator"
	pOwnedSubjectParameter             = "ownedSubjectParameter"
	pOwnedConstraint                   = "ownedConstraint"
	pOwnedRendering                    = "ownedRendering"
	pOwnedConcern                      = "ownedConcern"
	pOwnedRequirement                  = "ownedRequirement"
	pKind                              = "kind"
	pTransitionFeature                 = "transitionFeature"
	pEffectAction                      = "effectAction"
	pGuardExpression                   = "guardExpression"
	pTriggerAction                     = "triggerAction"
	pPayloadParameter                  = "payloadParameter"
	pLoopVariable                      = "loopVariable"
	pPayloadArgument                   = "payloadArgument"
	pReceiverArgument                  = "receiverArgument"
	pSenderArgument                    = "senderArgument"
	pConjugatedType                    = "conjugatedType"
	pOriginalType                      = "originalType"
	pOriginalPortDefinition            = "originalPortDefinition"
)

// materializeNormative emits the first-class relationship elements the
// collapsed head properties stand for, after every member is encoded so the
// collapsed triples are all present. It runs over the subjects existing when
// it starts: the elements it mints state `type`-family properties of their
// own, which are not collapsed properties to materialize.
func (e *encoder) materializeNormative() {
	subjects := e.graph.Subjects()
	for _, subject := range subjects {
		// A node in the expression namespace is addressed by position, so an
		// expression node's collapsed head properties stay collapsed; a feature
		// an expression body declares owns its relationships as any feature does.
		if strings.HasPrefix(subject.Value, rdf.Expression) && !e.bodyDeclarationNode(subject) {
			continue
		}
		e.materializeRelationships(subject)
	}
}

// bodyDeclarationNode reports whether an expression-namespace node is a
// feature an expression body declares rather than a node of an expression tree.
func (e *encoder) bodyDeclarationNode(subject rdf.Term) bool {
	metaclass := e.metaclassOf(subject)
	return !expressionMetaclasses[metaclass] && ontology.IsAncestorOrSelf(metaclass, mFeature)
}

// normativeRelationship is one collapsed property's materialization: the
// metaclass and id suffix of the element minted per target, the properties
// pointing at the element and at each target, and the owned-* properties the
// element gains on its owner.
type normativeRelationship struct {
	metaclass  string
	suffix     string
	sourceEnds []string
	targetEnds []string
	ownedProps []string
}

// declarationHead records one declaration head as the notation spelled it:
// its clauses with their source offsets, and how many owned relationships the
// element stated ahead of the head (its prefix metadata). The relationship
// elements the head's clauses materialize are owned in that order, ahead of
// the FeatureValue and the body, as ownedRelationship is ordered (KerML
// 8.3.2.1.2) and the notation adds an owned relationship as it parses each
// clause (KerML 8.2.1, SysML 8.2: `ownedRelationship += …`).
type declarationHead struct {
	anchor int
	items  []headItem
	// chainings are the FeatureChainings each `chains` clause states, clause by clause.
	chainings [][]rdf.Term
}

// headItem is one head clause: a specialization clause by its kind and the
// object of its collapsed property, or the multiplicity by its OwningMembership.
type headItem struct {
	kind         ast.RelationshipKind
	element      rdf.Term
	offset       int
	multiplicity bool
}

// materializedKinds are the collapsed head properties materializeRelationships
// emits relationship elements for, in the order a head no notation spelled
// states them.
var materializedKinds = []ast.RelationshipKind{
	ast.RelTyping, ast.RelSpecializes, ast.RelSubsets, ast.RelRedefines, ast.RelReferences, ast.RelCrosses,
	ast.RelUnions, ast.RelIntersects, ast.RelDifferences, ast.RelDisjoint, ast.RelInverseOf, ast.RelFeaturedBy,
	ast.RelAnnotates,
}

// materializeRelationships emits one relationship element per target of each
// collapsed head property subject states, in the order the notation spelled
// the clauses, and seats them with the multiplicity's membership where the
// head stands in ownedRelationship.
func (e *encoder) materializeRelationships(subject rdf.Term) {
	// A membership is no feature: its collapsed head properties stay collapsed,
	// as an expression node's do.
	if ontology.IsAncestorOrSelf(e.metaclassOf(subject), "Membership") {
		return
	}
	targets, position := e.pendingRelationships(subject)
	emitted := make([]bool, len(targets))
	var block []rdf.Term
	emit := func(at int) {
		if emitted[at] {
			return
		}
		emitted[at] = true
		p := targets[at]
		spec, ok := e.relationshipSpec(subject, p.kind, p.count, p.index)
		if !ok {
			return
		}
		if p.kind == ast.RelTyping && e.graph.BoolValue(subject, rdf.OpenSysML+xConjugatedTyping) {
			block = append(block, e.emitConjugatedPortTyping(subject, p.target, spec))
			return
		}
		relation := e.emitRelationship(subject, p.target, spec)
		if e.headClauseAmbiguous(subject, p.kind, p.target) {
			e.graph.Add(relation, e.sysx(xHeadClause), rdf.String(relationshipSyntax[p.kind]))
		}
		block = append(block, relation)
	}
	head := e.heads[subject]
	if head != nil {
		chained := 0
		for _, item := range head.spelled() {
			if item.multiplicity {
				block = append(block, item.element)
				continue
			}
			if item.kind == ast.RelChains && chained < len(head.chainings) {
				block = append(block, head.chainings[chained]...)
				chained++
				continue
			}
			if at, ok := pendingAt(item, position); ok {
				emit(at)
			}
		}
	}
	for at := range targets {
		emit(at)
	}
	if head != nil {
		e.seatHead(subject, head.anchor, block)
	}
}

// pendingRelationship is one target of a collapsed head property awaiting its
// relationship element: the clause kind and the target's place among that kind's.
type pendingRelationship struct {
	kind   ast.RelationshipKind
	target rdf.Term
	count  int
	index  int
}

// pendingRelationships lists the relationships every collapsed head property of subject
// awaits, kind by kind, with the positions each head item's clauses take among them in order.
func (e *encoder) pendingRelationships(subject rdf.Term) (targets []pendingRelationship, position map[headItem][]int) {
	position = map[headItem][]int{}
	for _, kind := range materializedKinds {
		if kind == ast.RelAnnotates {
			// Each `about` entry is its own Annotation, a repeated name included (KerML
			// 8.3.2.3.2); the collapsed annotatedElement states each target once.
			items := e.aboutItems(subject)
			for i, item := range items {
				position[item] = append(position[item], len(targets))
				targets = append(targets, pendingRelationship{kind, item.element, len(items), i})
			}
			continue
		}
		if kind == ast.RelFeaturedBy && ontology.IsAncestorOrSelf(e.metaclassOf(subject), mTypeFeaturing) {
			// A TypeFeaturing's featuringType is its own end, not a `featured by` clause.
			continue
		}
		// A clause repeating a target (`: T, T`) is a relationship of its own, which the
		// collapsed property cannot state: it follows the property's targets, in head order.
		objects := e.graph.Objects(subject, rdf.SysML+relationshipProperty[kind])
		repeats := e.repeatedTargets(subject, kind)
		count := len(objects) + len(repeats)
		for i, target := range slices.Concat(objects, repeats) {
			key := headItem{kind: kind, element: target}
			position[key] = append(position[key], len(targets))
			targets = append(targets, pendingRelationship{kind, target, count, i})
		}
	}
	return targets, position
}

// repeatedTargets are the targets subject's head spelled again under kind, once per
// clause after the first naming the target, in head order.
func (e *encoder) repeatedTargets(subject rdf.Term, kind ast.RelationshipKind) []rdf.Term {
	head := e.heads[subject]
	if head == nil {
		return nil
	}
	var repeats []rdf.Term
	seen := map[rdf.Term]bool{}
	for _, item := range head.spelled() {
		if item.multiplicity || item.kind != kind {
			continue
		}
		if seen[item.element] {
			repeats = append(repeats, item.element)
		}
		seen[item.element] = true
	}
	return repeats
}

// pendingAt takes the next pending relationship a spelled head item names: an `about`
// entry by the item itself, a specialization clause by its kind and object.
func pendingAt(item headItem, position map[headItem][]int) (int, bool) {
	key := item
	if item.kind != ast.RelAnnotates {
		key = headItem{kind: item.kind, element: item.element}
	}
	if len(position[key]) == 0 {
		return 0, false
	}
	at := position[key][0]
	position[key] = position[key][1:]
	return at, true
}

// aboutItems are the `about` entries an annotating element's head spelled, in
// order, one per name; a head nothing spelled states each collapsed
// annotatedElement target once. An Annotation's own annotatedElement is its end.
func (e *encoder) aboutItems(subject rdf.Term) []headItem {
	if !ontology.IsAncestorOrSelf(e.metaclassOf(subject), "AnnotatingElement") {
		return nil
	}
	var items []headItem
	if head := e.heads[subject]; head != nil {
		for _, item := range head.spelled() {
			if item.kind == ast.RelAnnotates {
				items = append(items, item)
			}
		}
	}
	if len(items) > 0 {
		return items
	}
	for _, target := range e.graph.Objects(subject, rdf.SysML+pAnnotatedElement) {
		items = append(items, headItem{kind: ast.RelAnnotates, element: target, offset: -1})
	}
	return items
}

// headClauseAmbiguous reports whether subject states target under another
// clause kind that materializes as the same relationship class as kind.
func (e *encoder) headClauseAmbiguous(subject rdf.Term, kind ast.RelationshipKind, target rdf.Term) bool {
	for _, other := range headClauseSiblings[kind] {
		if slices.Contains(e.graph.Objects(subject, rdf.SysML+relationshipProperty[other]), target) {
			return true
		}
	}
	return false
}

// headClauseSiblings are the clause kinds a feature materializes as one
// relationship class: specializes and subsets as Subsetting, references and an
// end form's subsets as ReferenceSubsetting.
var headClauseSiblings = map[ast.RelationshipKind][]ast.RelationshipKind{
	ast.RelSpecializes: {ast.RelSubsets},
	ast.RelSubsets:     {ast.RelSpecializes, ast.RelReferences},
	ast.RelReferences:  {ast.RelSubsets},
}

// spelled is the head's clauses in the order the notation spelled them; a
// clause nothing spelled follows them in the order it was stated.
func (h *declarationHead) spelled() []headItem {
	items := slices.Clone(h.items)
	slices.SortStableFunc(items, func(a, b headItem) int {
		switch {
		case a.offset < 0 || b.offset < 0:
			return cmp.Compare(b.offset, a.offset)
		default:
			return cmp.Compare(a.offset, b.offset)
		}
	})
	return items
}

// seatHead restates subject's ownedRelationship with the head's block of
// elements at anchor: what was owned ahead of the head stays ahead, and the
// FeatureValue, the body and whatever else follows keeps its order after it.
func (e *encoder) seatHead(subject rdf.Term, anchor int, block []rdf.Term) {
	objects := e.graph.Objects(subject, rdf.SysML+pOwnedRelationship)
	if anchor > len(objects) {
		anchor = len(objects)
	}
	seated := make(map[rdf.Term]bool, len(block))
	for _, element := range block {
		seated[element] = true
	}
	order := make([]rdf.Term, 0, len(objects))
	order = append(order, objects[:anchor]...)
	for _, element := range block {
		if slices.Contains(objects, element) {
			order = append(order, element)
		}
	}
	for _, element := range objects[anchor:] {
		if !seated[element] {
			order = append(order, element)
		}
	}
	if !slices.Equal(order, objects) {
		e.graph.ReorderObjects(subject, rdf.SysML+pOwnedRelationship, order)
	}
}

// relationshipSpec picks the materialization of one collapsed property on subject: the
// relationship class a target takes depends on what the element is.
func (e *encoder) relationshipSpec(subject rdf.Term, kind ast.RelationshipKind, count, i int) (normativeRelationship, bool) {
	metaclass := e.metaclassOf(subject)
	classifier := isClassifier(metaclass)
	suffix := relationshipSuffix(kind, classifier, count, i)
	switch kind {
	case ast.RelTyping:
		return normativeRelationship{mFeatureTyping, suffix,
			[]string{"typedFeature", pOwningFeature, pSpecific, pSource, pOwningRelatedElement},
			[]string{"type", pGeneral, pTarget},
			[]string{"ownedTyping", pOwnedSpecialization, pOwnedRelationship}}, true
	case ast.RelSpecializes:
		switch {
		case classifier:
			return normativeRelationship{mSubclassification, suffix,
				[]string{"subclassifier", "owningClassifier", pSpecific, pSource, pOwningRelatedElement},
				[]string{"superclassifier", pGeneral, pTarget},
				[]string{"ownedSubclassification", pOwnedSpecialization, pOwnedRelationship}}, true
		case ontology.IsAncestorOrSelf(metaclass, mFeature):
			// A feature's specializes materializes as a Subsetting like its
			// subsets, under a distinct suffix so the two kinds never merge.
			return normativeRelationship{mSubsetting, suffix,
				[]string{pSubsettingFeature, pOwningFeature, pSpecific, pSource, pOwningRelatedElement},
				[]string{pSubsettedFeature, pGeneral, pTarget},
				[]string{pOwnedSubsetting, pOwnedSpecialization, pOwnedRelationship}}, true
		default:
			return normativeRelationship{mSpecialization, suffix,
				[]string{pSpecific, pOwningType, pSource, pOwningRelatedElement},
				[]string{pGeneral, pTarget},
				[]string{pOwnedSpecialization, pOwnedRelationship}}, true
		}
	case ast.RelSubsets:
		return normativeRelationship{mSubsetting, suffix,
			[]string{pSubsettingFeature, pOwningFeature, pSpecific, pSource, pOwningRelatedElement},
			[]string{pSubsettedFeature, pGeneral, pTarget},
			[]string{pOwnedSubsetting, pOwnedSpecialization, pOwnedRelationship}}, true
	case ast.RelRedefines:
		return normativeRelationship{mRedefinition, suffix,
			[]string{"redefiningFeature", pSubsettingFeature, pOwningFeature, pSpecific, pSource, pOwningRelatedElement},
			[]string{"redefinedFeature", pSubsettedFeature, pGeneral, pTarget},
			[]string{"ownedRedefinition", pOwnedSubsetting, pOwnedSpecialization, pOwnedRelationship}}, true
	case ast.RelReferences:
		return referenceSubsettingSpec(suffix), true
	case ast.RelCrosses:
		// `crosses` names the feature an end's cross feature subsets through the
		// CrossSubsetting the end owns (KerML 8.3.3.3.2, 8.2.4.3.1 Crosses).
		return normativeRelationship{mCrossSubsetting, suffix,
			[]string{"crossingFeature", pSubsettingFeature, pOwningFeature, pSpecific, pSource, pOwningRelatedElement},
			[]string{"crossedFeature", pSubsettedFeature, pGeneral, pTarget},
			[]string{"ownedCrossSubsetting", pOwnedSubsetting, pOwnedSpecialization, pOwnedRelationship}}, true
	case ast.RelUnions:
		return typeOperandSpec(mUnioning, suffix, "typeUnioned", "unioningType", "ownedUnioning"), true
	case ast.RelIntersects:
		return typeOperandSpec(mIntersecting, suffix, "typeIntersected", "intersectingType", "ownedIntersecting"), true
	case ast.RelDifferences:
		return typeOperandSpec(mDifferencing, suffix, "typeDifferenced", "differencingType", "ownedDifferencing"), true
	case ast.RelDisjoint:
		return ownedEndSpec(mDisjoining, suffix, "typeDisjoined", pOwningType, "disjoiningType", "ownedDisjoining"), true
	case ast.RelInverseOf:
		return ownedEndSpec(mFeatureInverting, suffix, "featureInverted", pOwningFeature, "invertingFeature", "ownedFeatureInverting"), true
	case ast.RelFeaturedBy:
		return ownedEndSpec(mTypeFeaturing, suffix, "featureOfType", "owningFeatureOfType", "featuringType", "ownedTypeFeaturing"), true
	case ast.RelAnnotates:
		// An `about` names an element the annotating element annotates through an
		// Annotation it owns (KerML 8.3.2.3.2 AnnotatingElement::ownedAnnotatingRelationship).
		return normativeRelationship{mAnnotation, suffix,
			[]string{pAnnotatingElement, pOwningAnnotatingElement, pSource, pOwningRelatedElement},
			[]string{pAnnotatedElement, pTarget},
			[]string{pOwnedAnnotatingRelationship, pOwnedRelationship}}, true
	}
	return normativeRelationship{}, false
}

// isClassifier reports whether a metaclass is a Classifier, whose `specializes` is a
// Subclassification: the one test the writer and the identity reader share.
func isClassifier(metaclass string) bool {
	return ontology.IsAncestorOrSelf(metaclass, mClassifier)
}

// relationshipSuffix names the relationship element materialized for the i-th of count
// targets of a head clause of kind, after its owner's id: the one rule the writer and the
// identity reader (writtenRelationships) share. Empty for a kind no element is made for.
func relationshipSuffix(kind ast.RelationshipKind, classifier bool, count, i int) string {
	index := fmt.Sprintf("%d", i)
	switch kind {
	case ast.RelTyping:
		return "_ft" + index
	case ast.RelAnnotates:
		return AnnotationSuffix + index
	case ast.RelSpecializes:
		if classifier {
			return "_sc" + index
		}
		return "_sp" + index
	case ast.RelSubsets:
		return "_ss" + index
	case ast.RelRedefines:
		return "_rd" + index
	case ast.RelReferences:
		return referenceSubsettingSuffix(count, i)
	case ast.RelCrosses:
		return crossSubsettingSuffix(count, i)
	case ast.RelUnions:
		return "_un" + index
	case ast.RelIntersects:
		return "_is" + index
	case ast.RelDifferences:
		return "_df" + index
	case ast.RelDisjoint:
		return "_dj" + index
	case ast.RelInverseOf:
		return "_iv" + index
	case ast.RelFeaturedBy:
		return "_tf" + index
	}
	return ""
}

// referenceSubsettingSuffix is `_rs` for a single ReferenceSubsetting and `_rs<i>` when
// several share the suffix.
func referenceSubsettingSuffix(count, i int) string {
	if count > 1 {
		return fmt.Sprintf("_rs%d", i)
	}
	return "_rs"
}

// crossSubsettingSuffix is `_cs` for the one CrossSubsetting a feature owns
// (KerML 8.3.3.3.4 validateFeatureOwnedCrossSubsetting) and `_cs<i>` when a head states several.
func crossSubsettingSuffix(count, i int) string {
	if count > 1 {
		return fmt.Sprintf("_cs%d", i)
	}
	return "_cs"
}

// typeOperandSpec is the materialization of one operand of a type's `unions`,
// `intersects` or `differences`: the relationship the type owns per operand (KerML 8.2.4.1.1 UnioningPart).
func typeOperandSpec(metaclass, suffix, source, target, owned string) normativeRelationship {
	return normativeRelationship{metaclass, suffix,
		[]string{source, pSource, pOwningRelatedElement},
		[]string{target, pTarget},
		[]string{owned, pOwnedRelationship}}
}

// ownedEndSpec is the materialization of one target of `disjoint from`, `inverse of` or
// `featured by`: the relationship the declared element owns, naming it as source and as owner.
func ownedEndSpec(metaclass, suffix, source, owner, target, owned string) normativeRelationship {
	return normativeRelationship{metaclass, suffix,
		[]string{source, owner, pSource, pOwningRelatedElement},
		[]string{target, pTarget},
		[]string{owned, pOwnedRelationship}}
}

// referenceSubsettingSpec is the materialization of a `references` target: a
// ReferenceSubsetting per target, under suffix.
func referenceSubsettingSpec(suffix string) normativeRelationship {
	return normativeRelationship{mReferenceSubsetting, suffix,
		[]string{pReferencingFeature, pSubsettingFeature, pOwningFeature, pSpecific, pSource, pOwningRelatedElement},
		[]string{pReferencedFeature, pSubsettedFeature, pGeneral, pTarget},
		[]string{pOwnedReferenceSubsetting, pOwnedSubsetting, pOwnedSpecialization, pOwnedRelationship}}
}

// emitConjugatedPortTyping materializes `: ~P` as a ConjugatedPortTyping typing by P's
// ConjugatedPortDefinition with portDefinition P (SysML v2 § 8.3.12); an external P is named `~P`.
func (e *encoder) emitConjugatedPortTyping(subject, target rdf.Term, spec normativeRelationship) rdf.Term {
	spec.metaclass = mConjugatedPortTyping
	spec.targetEnds = append([]string{pConjugatedPortDefinition}, spec.targetEnds...)
	conjugated, original := rdf.String("~"+target.Value), target
	if target.IsIRI() {
		conjugated = target
		if stated, ok := e.conjugateOriginals[target.Value]; ok {
			original = stated
		} else {
			conjugated = e.ids.minted(rdf.RelationshipIRI(target, "_conjugated"), target, "_conjugated")
		}
	}
	relation := e.emitRelationship(subject, conjugated, spec)
	e.graph.Add(relation, e.sysml(pPortDefinition), original)
	return relation
}

// emitRelationship mints the relationship element between subject and target
// and wires its ends, its identity and its owner's owned-* properties.
func (e *encoder) emitRelationship(subject, target rdf.Term, spec normativeRelationship) rdf.Term {
	relation := e.ids.minted(rdf.RelationshipIRI(subject, spec.suffix), subject, spec.suffix)
	e.emitRelationshipAt(subject, target, spec, relation)
	return relation
}

// emitRelationshipAt is emitRelationship with the relationship element's IRI
// already minted: a chain's FeatureChaining is an expression node.
func (e *encoder) emitRelationshipAt(subject, target rdf.Term, spec normativeRelationship, relation rdf.Term) {
	if prior, taken := e.claim(relation.Value, "the "+spec.metaclass+" of "+relation.Value); taken && e.idErr == nil {
		e.idErr = &UnsupportedError{
			What: fmt.Sprintf("the %s <%s>", spec.metaclass, relation.Value),
			Note: fmt.Sprintf("its id lands on the same IRI as %s, and merging two elements into one subject would be a different model", prior),
		}
	}
	e.typed(relation, spec.metaclass)
	e.graph.Add(relation, e.sysml(pElementID), rdf.String(rdf.LocalName(relation.Value)))
	for _, property := range spec.sourceEnds {
		e.graph.Add(relation, e.sysml(property), subject)
	}
	for _, property := range spec.targetEnds {
		e.graph.Add(relation, e.sysml(property), target)
	}
	// The subject owns the relationship directly: it is the owningRelatedElement, and the
	// relationship has no owner (KerML 8.3.2.1 deriveElementOwner).
	e.graph.Add(relation, e.sysml(pOwningRelatedElement), subject)
	e.graph.Add(relation, e.sysml(pRelatedElement), subject)
	e.graph.Add(relation, e.sysml(pRelatedElement), target)
	for _, property := range spec.ownedProps {
		e.graph.Add(subject, e.sysml(property), relation)
	}
	// A chain feature a head relationship targets is that relationship's
	// owned chain (OwnedRedefinition/OwnedSubsetting/OwnedReferenceSubsetting).
	if e.isChainFeature(target) && !e.graph.HasProperty(target, rdf.SysML+pOwningRelationship) {
		e.graph.Add(relation, e.sysml(pOwnedRelatedElement), target)
		e.graph.Add(target, e.sysml(pOwningRelationship), relation)
		e.graph.Add(target, e.sysml(pOwner), subject)
	}
}

// isChainFeature reports whether term is a feature chain: an unnamed Feature
// owning FeatureChaining links or stating the derived chainingFeature list.
func (e *encoder) isChainFeature(term rdf.Term) bool {
	return e.metaclassOf(term) == mFeature &&
		(e.graph.HasProperty(term, rdf.SysML+pChainingFeature) || e.hasFeatureChaining(term))
}

// hasFeatureChaining reports whether subject owns a FeatureChaining element.
func (e *encoder) hasFeatureChaining(subject rdf.Term) bool {
	for _, rel := range e.graph.Objects(subject, rdf.SysML+pOwnedRelationship) {
		if e.metaclassOf(rel) == mFeatureChaining {
			return true
		}
	}
	return false
}

// featureChainings relates a chain feature to its ordered links: one
// FeatureChaining per link, beside the derived chainingFeature list.
func (e *encoder) featureChainings(chain rdf.Term, links []rdf.Term) {
	e.chainings(chain, links, func(position string) rdf.Term {
		return e.ids.mintedNode(rdf.ExpressionIRI(chain, position), chain, position)
	})
}

// declaredChainings is featureChainings for a declared feature's `chains` clauses, whose
// FeatureChainings are elements it owns as it owns its other relationships.
func (e *encoder) declaredChainings(feature rdf.Term, links []rdf.Term) []rdf.Term {
	return e.chainings(feature, links, func(position string) rdf.Term {
		suffix := rdf.ExpressionNodeID("", position)
		return e.ids.minted(rdf.RelationshipIRI(feature, suffix), feature, suffix)
	})
}

func (e *encoder) chainings(chain rdf.Term, links []rdf.Term, mint func(position string) rdf.Term) []rdf.Term {
	spec := normativeRelationship{
		metaclass:  mFeatureChaining,
		sourceEnds: []string{"featureChained", pSource, pOwningRelatedElement},
		targetEnds: []string{pChainingFeature, pTarget},
		ownedProps: []string{"ownedFeatureChaining", pOwnedRelationship},
	}
	relations := make([]rdf.Term, 0, len(links))
	for i, link := range links {
		relation := mint(fmt.Sprintf("fc%d", i))
		e.emitRelationshipAt(chain, link, spec, relation)
		e.graph.Add(chain, e.sysml(pChainingFeature), link)
		relations = append(relations, relation)
	}
	return relations
}

// conjugateSegment addresses an unnamed implied conjugate under its owner.
const conjugateSegment = "@conjugated"

// conjugatedPortDefinition emits a port definition's implied conjugate and its
// PortConjugation; it declares no name, `~P` being its derived name (SysML 8.3.12.2 effectiveName).
func (e *encoder) conjugatedPortDefinition(subject rdf.Term, fqn string, n *ast.Definition) {
	conjugated := e.ids.minted(rdf.RelationshipIRI(subject, "_conjugated"), subject, "_conjugated")
	membership := e.ids.minted(rdf.OwningMembershipIRIOf(conjugated), conjugated, rdf.OwningMembershipSuffix)
	conjugation := e.ids.minted(rdf.RelationshipIRI(conjugated, "_pc"), conjugated, "_pc")
	for _, c := range []struct{ iri, standsFor string }{
		{conjugated.Value, "the conjugated port definition of " + rdf.LocalName(subject.Value)},
		{membership.Value, "the owning membership of the conjugated port definition"},
		{conjugation.Value, "the port conjugation of " + rdf.LocalName(subject.Value)},
	} {
		if prior, taken := e.claim(c.iri, c.standsFor); taken && e.idErr == nil {
			e.idErr = &UnsupportedError{
				What: c.standsFor,
				Note: fmt.Sprintf("its id lands on the same IRI as %s, and merging two elements into one subject would be a different model", prior),
			}
		}
	}
	e.typed(conjugated, mConjugatedPortDefinition)
	e.graph.Add(conjugated, e.sysml(pElementID), rdf.String(rdf.LocalName(conjugated.Value)))
	address := fqn + "::" + conjugateSegment
	named := n.Ident.HasName()
	name := ""
	if named {
		name = "~" + n.Ident.Name
		address = fqn + "::" + identity.EscapeName(name)
	}
	stateAddress(e.graph.Add, conjugated, address)
	e.emitMembershipCore(membership, conjugated, subject, mOwningMembership, true)
	if named {
		e.graph.Add(membership, e.sysml(pMemberName), rdf.String(name))
	}
	e.graph.Add(subject, e.sysml(pOwnedRelationship), membership)
	e.graph.Add(subject, e.sysml(pOwnedMember), conjugated)
	e.graph.Add(subject, e.sysml(pOwnedMembership), membership)
	e.graph.Add(subject, e.sysml(pConjugatedPortDefinition), conjugated)
	// The PortConjugation is a relationship the conjugated definition owns
	// directly, as Conjugation is owned by the conjugated type (KerML).
	e.typed(conjugation, mPortConjugation)
	e.graph.Add(conjugation, e.sysml(pElementID), rdf.String(rdf.LocalName(conjugation.Value)))
	e.graph.Add(conjugation, e.sysml(pConjugatedType), conjugated)
	e.graph.Add(conjugation, e.sysml(pOriginalType), subject)
	e.graph.Add(conjugation, e.sysml(pOriginalPortDefinition), subject)
	e.graph.Add(conjugation, e.sysml(pOwningRelatedElement), conjugated)
	e.graph.Add(conjugation, e.sysml(pRelatedElement), conjugated)
	e.graph.Add(conjugation, e.sysml(pRelatedElement), subject)
	e.graph.Add(conjugation, e.sysml(pSource), conjugated)
	e.graph.Add(conjugation, e.sysml(pTarget), subject)
	e.graph.Add(conjugated, e.sysml(pOwnedRelationship), conjugation)
	e.graph.Add(conjugated, e.sysml(pOwnedPortConjugator), conjugation)
}

// subjectParameter emits the `by` subject of a satisfy usage: an unnamed
// ReferenceUsage owned through a SubjectMembership whose FeatureValue is a
// FeatureReferenceExpression of the subject — the shape `subject = <expr>`
// has, since a satisfy's `by` is the subject it evaluates the requirement for.
func (e *encoder) subjectParameter(subject rdf.Term, owner string, ownerSym *symbols.Symbol, rel *ast.Relationship) error {
	target := rel.Target
	usage := e.ids.minted(rdf.RelationshipIRI(subject, rdf.SubjectParameterSuffix), subject, rdf.SubjectParameterSuffix)
	membership := e.ids.minted(rdf.OwningMembershipIRIOf(usage), usage, rdf.OwningMembershipSuffix)
	for _, c := range []struct{ iri, standsFor string }{
		{usage.Value, "the subject parameter of " + rdf.LocalName(subject.Value)},
		{membership.Value, "the subject membership of " + rdf.LocalName(subject.Value)},
	} {
		if prior, taken := e.claim(c.iri, c.standsFor); taken && e.idErr == nil {
			e.idErr = &UnsupportedError{
				What: c.standsFor,
				Note: fmt.Sprintf("its id lands on the same IRI as %s, and merging two elements into one subject would be a different model", prior),
			}
		}
	}
	e.typed(usage, mReferenceUsage)
	e.graph.Add(usage, e.sysml(pElementID), rdf.String(rdf.LocalName(usage.Value)))
	stateAddress(e.graph.Add, usage, owner+"::_subject")
	// The subject is a referential usage owned by the satisfy usage, an Occurrence.
	if e.ids.model.UsageMayTimeVaryUnder(ownerSym) {
		e.flags(usage, []boolProperty{{"isVariable", true}, {"mayTimeVary", true}})
	}
	e.emitMembershipCore(membership, usage, subject, mSubjectMembership, true)
	e.subjectMemberNames(usage, membership, ownerSym, rel)
	e.graph.Add(membership, e.sysml(pOwnedSubjectParameter), usage)
	e.graph.Add(membership, e.sysml(pOwnedMemberParameter), usage)
	e.graph.Add(membership, e.sysml(pOwnedMemberFeature), usage)
	e.graph.Add(membership, e.sysml(pOwningType), subject)
	e.graph.Add(subject, e.sysml(pOwnedRelationship), membership)
	e.graph.Add(subject, e.sysml(pOwnedMember), usage)
	e.graph.Add(subject, e.sysml(pOwnedMembership), membership)
	if chain, ok := target.(*ast.FeatureChainExpr); ok {
		return e.subjectFeatureChainValue(usage, target, chain)
	}
	return e.featureValue(usage, owner, target, false, false)
}

func (e *encoder) subjectFeatureChainValue(usage rdf.Term, target ast.Node, chainExpr *ast.FeatureChainExpr) error {
	expression := e.ids.mintedNode(rdf.ExpressionIRI(usage, "value"), usage, "value")
	e.graph.Add(usage, e.sysml(pValue), expression)
	e.graph.Add(expression, e.sysx(xSourceText), rdf.String(e.text(target)))
	e.graph.Add(expression, e.sysml(pElementID), rdf.String(rdf.LocalName(expression.Value)))
	e.typed(expression, mFeatureReference)

	var links []rdf.Term
	for _, segment := range featureChainSegments(chainExpr) {
		links = append(links, e.chainLinkReferences(segment)...)
	}
	e.referentChain(expression, links)
	e.resultParameter(expression)
	return e.expressionOwnership(expression, usage, mFeatureValue)
}

// subjectMemberNames states the SubjectMembership's memberName and memberShortName: the effective
// names of the subject parameter the `by` clause rel declares (RequirementCheck::subj, redefined).
func (e *encoder) subjectMemberNames(usage, membership rdf.Term, ownerSym *symbols.Symbol, rel *ast.Relationship) {
	if ownerSym == nil {
		return
	}
	owned, _ := e.ids.model.SubjectsOf(ownerSym)
	for _, subject := range owned {
		if subject.Decl != ast.Node(rel) {
			continue
		}
		// The nameless subject is named by the parameter it redefines (KerML 1.1 §8.3.3.3.4
		// Feature::namingFeature): derived, so stated by sysml:name alone.
		if name := e.ids.model.EffectiveNameOf(subject); name != "" {
			e.graph.Add(usage, e.sysml(pName), rdf.String(name))
			e.graph.Add(membership, e.sysml(pMemberName), rdf.String(name))
		}
		if short := e.ids.model.EffectiveShortNameOf(subject); short != "" {
			e.graph.Add(membership, e.sysml(pMemberShortName), rdf.String(short))
		}
		return
	}
}

// subjectParameters emits a subject parameter per `by` target the head states
// (SysML.xtext SatisfyRequirementUsage `subject`); the collapsed `subject`
// property the relationships pass wrote stays beside it.
func (e *encoder) subjectParameters(subject rdf.Term, owner string, ownerSym *symbols.Symbol, rels []*ast.Relationship) error {
	for _, rel := range rels {
		if rel == nil || rel.Kind != ast.RelSubject || rel.Target == nil {
			continue
		}
		if err := e.subjectParameter(subject, owner, ownerSym, rel); err != nil {
			return err
		}
	}
	return nil
}

// chainLinkReferences are the features one link of a feature chain names: one per dotted segment.
func (e *encoder) chainLinkReferences(link *ast.QualifiedName) []rdf.Term {
	if qualifiedNameHasChain(link) {
		return e.qualifiedChainReferences(link)
	}
	return []rdf.Term{e.reference(link)}
}

// referentChain emits the chain Feature a FeatureReferenceExpression owns at `referent`,
// chaining links in order.
func (e *encoder) referentChain(expression rdf.Term, links []rdf.Term) {
	chain := e.ids.mintedNode(rdf.ExpressionIRI(expression, "referent"), expression, "referent")
	e.typed(chain, mFeature)
	e.graph.Add(chain, e.sysml(pElementID), rdf.String(rdf.LocalName(chain.Value)))
	e.featureChainings(chain, links)
	membership := e.ids.minted(rdf.OwningMembershipIRIOf(chain), chain, rdf.OwningMembershipSuffix)
	e.emitMembershipCore(membership, chain, expression, mOwningMembership, true)
	e.graph.Add(expression, e.sysml(pOwnedRelationship), membership)
	e.graph.Add(expression, e.sysml(pOwnedMembership), membership)
	e.graph.Add(expression, e.sysml(pReferent), chain)
}
