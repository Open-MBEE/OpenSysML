package export

// Reading back the materialized relationship elements: they are accepted,
// verified against the collapsed properties they restate, and left out of the
// notation, which writes the collapsed form the head states. A first-class
// element disagreeing with the collapsed property beside it is refused, since
// printing the collapsed form would silently pick one of the two.

import (
	"fmt"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"slices"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

// collapsedTargets are the target ends of a relationship element as the owner's
// collapsed property states them: a ConjugatedPortTyping's conjugate, or P in an older graph.
func (d *decoder) collapsedTargets(el *element) []rdf.Term {
	var targets []rdf.Term
	for _, property := range relationshipTargetEnds {
		for _, object := range d.graph.Objects(rdf.IRI(el.iri), rdf.SysML+property) {
			if el.metaclass == mConjugatedPortTyping {
				if !object.IsIRI() {
					object = rdf.String(strings.TrimPrefix(object.Value, "~"))
				} else if !d.ownerStatesType(el, object) {
					object = d.portDefinitions.original(d.graph, d.metaclass, rdf.IRI(el.iri), object)
				}
			}
			targets = append(targets, object)
		}
	}
	return targets
}

// ownerStatesType reports whether the owner of the typing el states object
// as its collapsed type.
func (d *decoder) ownerStatesType(el *element, object rdf.Term) bool {
	owner := firstIRI(d.graph, rdf.IRI(el.iri), pOwningRelatedElement, pOwner)
	if owner.Value == "" {
		return false
	}
	return slices.Contains(d.graph.Objects(owner, rdf.SysML+relationshipProperty[ast.RelTyping]), object)
}

// impliedRelationshipMetaclasses are the relationship elements materialized
// beside the collapsed head properties: minted without a qualified name, owned
// by the element they restate an end of, and carrying no membership of their
// own. A keyword-first relationship member of the same metaclass has all three.
var impliedRelationshipMetaclasses = map[string]bool{
	mFeatureTyping:        true,
	mConjugatedPortTyping: true,
	mSubclassification:    true,
	mSubsetting:           true,
	mSpecialization:       true,
	mRedefinition:         true,
	mReferenceSubsetting:  true,
	mCrossSubsetting:      true,
	mUnioning:             true,
	mIntersecting:         true,
	mDifferencing:         true,
	mDisjoining:           true,
	mFeatureInverting:     true,
	mTypeFeaturing:        true,
	mAnnotation:           true,
}

// DerivedSatellite reports whether metaclass is one the encoder derives from
// its side tables rather than a declaration — the materialized relationship
// elements, a conjugated port definition and its conjugation, a multiplicity
// range, or the membership relating an expression to its referent. A member
// element of such a metaclass carries a qualified name and stays addressable.
func DerivedSatellite(metaclass string) bool {
	return derivedSatelliteMetaclasses[metaclass]
}

var derivedSatelliteMetaclasses = map[string]bool{
	mFeatureTyping:            true,
	mConjugatedPortTyping:     true,
	mSubclassification:        true,
	mSubsetting:               true,
	mSpecialization:           true,
	mRedefinition:             true,
	mReferenceSubsetting:      true,
	mCrossSubsetting:          true,
	mUnioning:                 true,
	mIntersecting:             true,
	mDifferencing:             true,
	mDisjoining:               true,
	mFeatureInverting:         true,
	mTypeFeaturing:            true,
	mPortConjugation:          true,
	mConjugatedPortDefinition: true,
	mMultiplicityRange:        true,
	mMembership:               true,
	// The Annotation a dependency owns its prefix metadata through, derived
	// from that metadata usage's id plus AnnotationSuffix.
	mAnnotation: true,
}

// relationshipSourceEnds are the properties of a materialized relationship
// element that name its source end: the element it is owned by.
var relationshipSourceEnds = []string{
	"typedFeature", "subclassifier", pSubsettingFeature, "redefiningFeature",
	pReferencingFeature, pSpecific, pSource, pOwningFeature, "owningClassifier",
	pOwningType, pOwningRelatedElement,
	"crossingFeature", "typeUnioned", "typeIntersected", "typeDifferenced",
	"typeDisjoined", "featureInverted", "featureOfType",
}

// relationshipTargetEnds are the properties naming the relationship's target.
var relationshipTargetEnds = []string{
	"type", "superclassifier", pSubsettedFeature, pReferencedFeature,
	"redefinedFeature", pGeneral, pTarget,
	"crossedFeature", "unioningType", "intersectingType", "differencingType",
	"disjoiningType", "invertingFeature", "featuringType",
}

// normativeImplied reports whether el is one of the materialized elements a
// decoder reads back rather than prints, and verifies it agrees with the
// collapsed statement beside it: the target set its ends name is the set the
// head's collapsed properties state, a conjugated definition is the `~` of its
// owner, and a satisfy's subject parameter is the `by` the head states.
func (d *decoder) normativeImplied(el, parent *element) (bool, error) {
	ownedByParent := func() bool {
		return parent != nil
	}
	switch {
	case impliedRelationshipMetaclasses[el.metaclass]:
		if !ownedByParent() || hasAddress(d.graph, rdf.IRI(el.iri)) ||
			d.graph.HasProperty(rdf.IRI(el.iri), rdf.OpenSysML+xDeclaredKeyword) ||
			d.prefixAnnotation(rdf.IRI(el.iri)) {
			return false, nil
		}
		if _, owned := d.owningMembership[el.iri]; owned {
			return false, nil
		}
		return d.impliedRelationship(el, parent)
	case el.metaclass == mFeatureChaining:
		// A link of the chain its owner's `chains` clause states; one with no clause to
		// restate is not written.
		return parent != nil && d.graph.HasProperty(rdf.IRI(parent.iri), rdf.SysML+relationshipProperty[ast.RelChains]), nil
	case el.metaclass == mPortConjugation:
		if parent == nil || parent.metaclass != mConjugatedPortDefinition {
			return false, nil
		}
		if hasAddress(d.graph, rdf.IRI(el.iri)) {
			return false, nil
		}
		return true, nil
	case el.metaclass == mConjugatedPortDefinition:
		if parent == nil || parent.metaclass != "PortDefinition" {
			return false, nil
		}
		return true, d.verifyConjugated(el, parent)
	case parent != nil && parent.metaclass == mTransition:
		return d.transitionImplied(el, parent)
	case parent != nil && parent.metaclass == mFlowEnd:
		return d.flowFeatureImplied(el, parent)
	case d.headEnd(el, parent):
		return true, nil
	case el.metaclass == mReferenceUsage:
		// The subject parameter of a satisfy head: a ReferenceUsage its
		// SubjectMembership owns, whose value is a reference to the `by`
		// target the owner's collapsed subject states.
		m, owned := d.owningMembership[el.iri]
		if !owned || parent == nil || d.metaclass(rdf.IRI(m.iri)) != mSubjectMembership {
			return false, nil
		}
		subjects := d.graph.Objects(rdf.IRI(parent.iri), rdf.SysML+relationshipProperty[ast.RelSubject])
		if len(subjects) == 0 {
			return false, nil
		}
		return true, d.verifySubjectParameter(el, parent, subjects)
	}
	return false, nil
}

// impliedRelationship classifies a candidate materialized relationship
// element. When none of its target ends is a target the parent's collapsed
// properties state, it is an element another graph declared this way rather
// than a restatement, and it is read as an ordinary element — errors it earns
// surface where the element would, after the members before it. When it
// restates collapsed targets, it is implied, and any end disagreeing with the
// owner or naming a target the collapsed form never states is refused: the
// notation would otherwise pick one of the two statements.
func (d *decoder) impliedRelationship(el, parent *element) (bool, error) {
	r := d.impliedEnds(el, parent)
	if err := d.typingConjugationAgrees(r); err != nil {
		return false, err
	}
	if len(r.actual) == 0 {
		// An element with no ends cannot be checked against a literal target.
		return r.literal, nil
	}
	matched := r.matched()
	if matched == 0 {
		implied, decided, err := d.unmatchedRelationship(r)
		if decided || err != nil {
			return implied, err
		}
	}
	if matched != len(r.actual) {
		return false, &UnsupportedError{
			What: r.what,
			Note: fmt.Sprintf("it names <%s>, which the collapsed properties of <%s> never state, and writing the collapsed form would drop it", strings.Join(r.unstated(), ">, <"), parent.iri),
		}
	}
	return true, d.sourceEndsAgree(r)
}

// typingConjugationAgrees refuses a typing element that disagrees with the owner's
// sysx:conjugatedTyping about `~P`; the flag qualifies the typing alone, not its subsets.
func (d *decoder) typingConjugationAgrees(r *impliedEnds) error {
	if !slices.Contains(collapsedKindsOf[r.el.metaclass], ast.RelTyping) || len(r.stated) == 0 {
		return nil
	}
	conjugated := r.el.metaclass == mConjugatedPortTyping
	if conjugated == d.graph.BoolValue(rdf.IRI(r.parent.iri), rdf.OpenSysML+xConjugatedTyping) {
		return nil
	}
	return &UnsupportedError{
		What: r.what,
		Note: fmt.Sprintf("it and sysx:conjugatedTyping on <%s> disagree about whether the type is written `~P`, and writing the collapsed form would pick one of the two", r.parent.iri),
	}
}

// impliedEnds is what a candidate materialized relationship element
// states against its parent's collapsed properties: the targets the parent
// states (and whether any is a literal), and the ends the element names.
type impliedEnds struct {
	d          *decoder
	el, parent *element
	what       string
	stated     map[string]bool
	literal    bool
	actual     map[string]bool
	actualIRI  map[string]bool
}

func (d *decoder) impliedEnds(el, parent *element) *impliedEnds {
	r := &impliedEnds{
		d: d, el: el, parent: parent,
		what:      fmt.Sprintf("the %s <%s>", el.metaclass, el.iri),
		stated:    map[string]bool{},
		actual:    map[string]bool{},
		actualIRI: map[string]bool{},
	}
	for _, kind := range collapsedKindsOf[el.metaclass] {
		for _, object := range d.graph.Objects(rdf.IRI(parent.iri), rdf.SysML+relationshipProperty[kind]) {
			r.stated[object.Value] = true
			if !object.IsIRI() {
				r.literal = true
			}
		}
	}
	for _, object := range d.collapsedTargets(el) {
		r.actual[object.Value] = true
		r.actualIRI[object.Value] = object.IsIRI()
	}
	return r
}

// restates reports whether the parent states the end, by IRI or — an IRI end
// matching a literal collapsed target — through its declared name.
func (r *impliedEnds) restates(value string) bool {
	if r.stated[value] {
		return true
	}
	for _, property := range []string{pDeclaredName, pDeclaredShortName} {
		for _, name := range r.d.graph.Objects(rdf.IRI(value), rdf.SysML+property) {
			if r.stated[name.Value] {
				return true
			}
		}
	}
	return false
}

func (r *impliedEnds) matched() int {
	matched := 0
	for value := range r.actual {
		if r.restates(value) {
			matched++
		}
	}
	return matched
}

// unstated is the ends the parent's collapsed properties never state, sorted.
func (r *impliedEnds) unstated() []string {
	var targets []string
	for value := range r.actual {
		if !r.stated[value] {
			targets = append(targets, value)
		}
	}
	sort.Strings(targets)
	return targets
}

// unmatchedRelationship decides an element none of whose ends the parent
// states: a foreign element (false), one vacuously implied (true), or one
// whose ends the parent states under other kinds (an error). It leaves the
// decision open when a named end can still be checked against a literal.
func (d *decoder) unmatchedRelationship(r *impliedEnds) (implied, decided bool, err error) {
	// A metadata usage's typing has its own check over the collapsed property.
	if r.parent.metaclass == usageMetaclass[ast.UsageMetadata] {
		return r.literal, true, nil
	}
	if moved := d.misassignedTargets(r); len(moved) > 0 {
		return false, true, &UnsupportedError{
			What: r.what,
			Note: fmt.Sprintf("it names <%s>, which the collapsed properties of <%s> state under a different relationship kind, and writing them would move the targets across kinds", strings.Join(moved, ">, <"), r.parent.iri),
		}
	}
	// Restating none of the IRI targets, it is a foreign element.
	if !r.literal {
		return false, true, nil
	}
	// An unmatched named end is refused; an end the graph names nothing for
	// (a legacy graph's bare uuid) cannot be checked and stays vacuous.
	if !r.checkable() {
		return true, true, nil
	}
	return false, false, nil
}

// misassignedTargets is the element's ends, sorted, when every one is a
// target the parent states under a relationship kind other than the element's.
func (d *decoder) misassignedTargets(r *impliedEnds) []string {
	other := map[string]bool{}
	for _, kind := range []ast.RelationshipKind{
		ast.RelTyping, ast.RelSpecializes, ast.RelSubsets, ast.RelRedefines, ast.RelReferences,
	} {
		if slices.Contains(collapsedKindsOf[r.el.metaclass], kind) {
			continue
		}
		for _, object := range d.graph.Objects(rdf.IRI(r.parent.iri), rdf.SysML+relationshipProperty[kind]) {
			other[object.Value] = true
		}
	}
	var moved []string
	for value := range r.actual {
		if !other[value] {
			return nil
		}
		moved = append(moved, value)
	}
	sort.Strings(moved)
	return moved
}

// checkable reports an unmatched end that can be checked: a literal end, or
// an IRI end the graph names.
func (r *impliedEnds) checkable() bool {
	for value := range r.actual {
		if r.restates(value) {
			continue
		}
		if !r.actualIRI[value] {
			return true
		}
		for _, property := range []string{rdf.SysML + pDeclaredName, rdf.SysML + pDeclaredShortName,
			rdf.SysML + pQualifiedName, rdf.OpenSysML + xMappingQualifiedName, rdf.OpenSysML + xPositionalName} {
			if r.d.graph.HasProperty(rdf.IRI(value), property) {
				return true
			}
		}
	}
	return false
}

// sourceEndsAgree refuses a source end naming anything but the owner.
func (d *decoder) sourceEndsAgree(r *impliedEnds) error {
	for _, property := range relationshipSourceEnds {
		for _, object := range d.graph.Objects(rdf.IRI(r.el.iri), rdf.SysML+property) {
			if object.Value != r.parent.iri {
				return &UnsupportedError{
					What: r.what,
					Note: fmt.Sprintf("its %s is <%s> while its owner is <%s>, and writing the owner's collapsed form would pick one of the two", curie(rdf.SysML+property), object.Value, r.parent.iri),
				}
			}
		}
	}
	return nil
}

// verifyCovered checks the other half of the agreement: once a head carries
// materialized relationship elements, every target its collapsed properties
// state is the target of one of them — a covered set that leaves targets out
// is a conflict the collapsed write would decide silently. A head stating no
// materialized elements, as a graph from before their introduction does,
// needs no coverage.
func (d *decoder) verifyCovered(owner *element) error {
	if owner.implied {
		return nil
	}
	if err := d.verifyAnnotations(owner); err != nil {
		return err
	}
	if !d.materializes(owner) {
		return nil
	}
	stated := d.statedIRITargets(owner)
	if owner.metaclass == usageMetaclass[ast.UsageMetadata] {
		// A metadata usage's typing is ruled by its own check, which reads the
		// collapsed property directly; its `about` is covered here.
		stated = map[ast.RelationshipKind]map[string]bool{ast.RelAnnotates: stated[ast.RelAnnotates]}
	}
	if !d.materializesAnnotations(owner) {
		// A graph from before Annotation elements states its `about` collapsed alone.
		delete(stated, ast.RelAnnotates)
	}
	for _, child := range owner.children {
		if child.implied && impliedRelationshipMetaclasses[child.metaclass] {
			d.coverTargets(child, stated)
		}
	}
	uncovered := map[string]bool{}
	for _, targets := range stated {
		for value := range targets {
			uncovered[value] = true
		}
	}
	if len(uncovered) == 0 {
		return nil
	}
	missing := make([]string, 0, len(uncovered))
	for value := range uncovered {
		missing = append(missing, value)
	}
	sort.Strings(missing)
	for i, value := range missing {
		missing[i] = d.statedLabel(value)
	}
	return &UnsupportedError{
		What: fmt.Sprintf("the collapsed properties of <%s>", owner.iri),
		Note: fmt.Sprintf("they state %s, which no materialized relationship element carries, so writing them would assert a relationship the elements deny", strings.Join(missing, ", ")),
	}
}

// statedLabel names a stated target in a refusal: by its qualified name when it declares a
// name, else by its IRI.
func (d *decoder) statedLabel(iri string) string {
	if el := d.byIRI[iri]; el != nil && el.qname != "" && len(d.declaredNamesOf(iri)) > 0 {
		return el.qname
	}
	return "<" + iri + ">"
}

// verifyAnnotations is the converse half for an annotating element's Annotations: each
// element one annotates is one the owner's collapsed `annotatedElement` states, by IRI or
// declared name, else the about clause would silently keep one statement and drop the other.
func (d *decoder) verifyAnnotations(owner *element) error {
	if !ontology.IsAncestorOrSelf(owner.metaclass, "AnnotatingElement") {
		return nil
	}
	for _, child := range owner.children {
		if child.metaclass != mAnnotation || d.prefixAnnotation(rdf.IRI(child.iri)) {
			continue
		}
		if _, owned := d.owningMembership[child.iri]; owned {
			continue
		}
		r := d.impliedEnds(child, owner)
		for value, isIRI := range r.actualIRI {
			if !isIRI || r.restates(value) {
				continue
			}
			return &UnsupportedError{
				What: r.what,
				Note: fmt.Sprintf("it annotates <%s>, which the collapsed annotatedElement of <%s> does not state, so writing the about clause would keep one statement and drop the other", value, owner.iri),
			}
		}
	}
	return nil
}

// materializes reports whether the owner carries an implied relationship element.
func (d *decoder) materializes(owner *element) bool {
	for _, child := range owner.children {
		if child.implied && impliedRelationshipMetaclasses[child.metaclass] {
			return true
		}
	}
	return false
}

// materializesAnnotations reports whether the owner carries an Annotation element.
func (d *decoder) materializesAnnotations(owner *element) bool {
	for _, child := range owner.children {
		if child.implied && child.metaclass == mAnnotation {
			return true
		}
	}
	return false
}

// statedIRITargets is, per relationship kind, the IRI targets the owner's
// collapsed properties state; a literal edge names its target, so no element
// covers it.
func (d *decoder) statedIRITargets(owner *element) map[ast.RelationshipKind]map[string]bool {
	stated := map[ast.RelationshipKind]map[string]bool{}
	kinds := []ast.RelationshipKind{ast.RelTyping, ast.RelSpecializes, ast.RelSubsets, ast.RelRedefines, ast.RelReferences}
	if ontology.IsAncestorOrSelf(owner.metaclass, "AnnotatingElement") {
		kinds = append(kinds, ast.RelAnnotates)
	}
	// A graph from before these elements states the clause collapsed alone; an owner
	// stating one of a class states one per target of its clause.
	for _, child := range owner.children {
		if !child.implied {
			continue
		}
		switch child.metaclass {
		case mCrossSubsetting, mUnioning, mIntersecting, mDifferencing, mDisjoining, mFeatureInverting, mTypeFeaturing:
			if kind := collapsedKindsOf[child.metaclass][0]; !slices.Contains(kinds, kind) {
				kinds = append(kinds, kind)
			}
		}
	}
	for _, kind := range kinds {
		for _, object := range d.graph.Objects(rdf.IRI(owner.iri), rdf.SysML+relationshipProperty[kind]) {
			if !object.IsIRI() {
				continue
			}
			if stated[kind] == nil {
				stated[kind] = map[string]bool{}
			}
			stated[kind][object.Value] = true
		}
	}
	return stated
}

// coverTargets consumes the stated targets the child's ends cover. A child
// whose metaclass maps to more than one kind covers a target under one kind
// only: the first kind still stating it consumes it.
func (d *decoder) coverTargets(child *element, stated map[ast.RelationshipKind]map[string]bool) {
	targets := map[string]bool{}
	for _, object := range d.collapsedTargets(child) {
		targets[object.Value] = true
	}
	for _, kind := range collapsedKindsOf[child.metaclass] {
		for value := range targets {
			if stated[kind][value] {
				delete(stated[kind], value)
				delete(targets, value)
			}
		}
	}
}

// parameterMember: el is owned through a subject, actor or stakeholder membership, whose `in` is the default never
// spelled out; a bare ParameterMembership or an ObjectiveMembership (a FeatureMembership) states a direction explicitly.
func (d *decoder) parameterMember(el *element) bool {
	if m, owned := d.owningMembership[el.iri]; owned && (el.metaclass == usageMetaclass[ast.UsageAction] || el.metaclass == mIfAction) &&
		d.metaclass(rdf.IRI(m.iri)) == mParameterMembership && el.owner != nil {
		// A loop's written body (`loop action a { … }`) is its parameter, as is the `if` after `else`;
		// an action parameter of any other owner is written with its direction.
		switch el.owner.metaclass {
		case mWhileLoop, mForLoop, mIfAction:
			return true
		}
	}
	kind, ok := d.parameterMembershipKind(el)
	return ok && kind != ast.UsageObjective
}

// verifyConjugated checks the conjugate states no declared name (SysML 8.3.12.2), or an older graph's `~` of its original's.
func (d *decoder) verifyConjugated(el, parent *element) error {
	expectedName := ""
	if original, ok := d.nameOf(parent, rdf.SysML+pDeclaredName); ok {
		expectedName = "~" + original
	} else if parent.qname != "" {
		segments := naming.Segments(parent.qname)
		last := segments[len(segments)-1]
		if !naming.PositionalSegment(last) {
			expectedName = "~" + identityName(last)
		}
	}
	statedNames := d.graph.Objects(rdf.IRI(el.iri), rdf.SysML+pDeclaredName)
	nameValues := make([]string, len(statedNames))
	for i, value := range statedNames {
		nameValues[i] = value.Value
	}
	if len(statedNames) > 0 && (len(statedNames) != 1 || expectedName == "" ||
		!statedNames[0].IsLiteral() || statedNames[0].Value != expectedName) {
		return &UnsupportedError{
			What: fmt.Sprintf("the conjugated port definition <%s>", el.iri),
			Note: fmt.Sprintf("its declaredName is %q where the original permits no value or the legacy value %q", strings.Join(nameValues, ", "), expectedName),
		}
	}
	short, hasShort := d.nameOf(parent, rdf.SysML+pDeclaredShortName)
	expectedShort := ""
	if hasShort {
		expectedShort = "~" + short
	}
	statedShorts := d.graph.Objects(rdf.IRI(el.iri), rdf.SysML+pDeclaredShortName)
	if len(statedShorts) > 0 && (len(statedShorts) != 1 || expectedShort == "" ||
		!statedShorts[0].IsLiteral() || statedShorts[0].Value != expectedShort) {
		found := make([]string, len(statedShorts))
		for i, value := range statedShorts {
			found[i] = value.Value
		}
		return &UnsupportedError{
			What: fmt.Sprintf("the conjugated port definition <%s>", el.iri),
			Note: fmt.Sprintf("its declaredShortName is %q where the original permits no value or the legacy value %q", strings.Join(found, ", "), expectedShort),
		}
	}
	return nil
}

// verifySubjectParameter checks a satisfy's subject parameter: its value is a
// FeatureReferenceExpression of one of the `by` targets the head states.
func (d *decoder) verifySubjectParameter(el, parent *element, subjects []rdf.Term) error {
	what := fmt.Sprintf("the subject parameter <%s>", el.iri)
	iris := false
	for _, subject := range subjects {
		iris = iris || subject.IsIRI()
	}
	if !iris {
		return nil
	}
	referents := false
	for _, object := range d.graph.Objects(rdf.IRI(el.iri), rdf.SysML+pValue) {
		for _, property := range []string{pReferent, pTargetFeature} {
			for _, referent := range d.graph.Objects(object, rdf.SysML+property) {
				referents = true
				matched := false
				for _, subject := range subjects {
					matched = matched || referent == subject
				}
				if !matched {
					return &UnsupportedError{
						What: what,
						Note: fmt.Sprintf("its value refers to <%s> while the satisfy head states <%s>, and writing `by` would pick one of the two", referent.Value, subjects[0].Value),
					}
				}
			}
		}
	}
	if referents {
		return nil
	}
	return &UnsupportedError{
		What: what,
		Note: "it values no feature reference, so the `by` the satisfy head states cannot be verified against it",
	}
}

// membershipUsageKind is the usage kind a member's metaclass does not state
// but its owning membership does: the parameter an actor, stakeholder,
// subject or objective member declares, or a `render`/`frame` member's usage.
func (d *decoder) membershipUsageKind(el *element) (ast.UsageKind, bool) {
	if kind, ok := d.parameterMembershipKind(el); ok {
		return kind, true
	}
	m, owned := d.owningMembership[el.iri]
	if !owned {
		return 0, false
	}
	switch d.metaclass(rdf.IRI(m.iri)) {
	case mViewRenderingMembership:
		return ast.UsageViewRendering, true
	case mFramedConcernMembership:
		return ast.UsageFramedConcern, true
	case mRequirementVerificationMembership:
		// `verify r;`, which the notation spells as a satisfy usage.
		return ast.UsageSatisfy, true
	}
	return 0, false
}

// verifiedRequirement reports whether el is the RequirementUsage of a `verify`
// member: the one a RequirementVerificationMembership owns.
func (d *decoder) verifiedRequirement(el *element) bool {
	m, owned := d.owningMembership[el.iri]
	return owned && d.metaclass(rdf.IRI(m.iri)) == mRequirementVerificationMembership
}

// verifiedReference reports whether el is a `verify` member written as a
// reference: its subsetting is the OwnedReferenceSubsetting of
// RequirementVerificationUsage, where a declaration's `:>` is a Subsetting.
func (d *decoder) verifiedReference(el *element) bool {
	if !d.verifiedRequirement(el) {
		return false
	}
	// ownedReferenceSubsetting is derived: the toolkit's compact form states
	// only the ownedRelationship it is one of.
	for _, property := range []string{pOwnedReferenceSubsetting, pOwnedRelationship} {
		for _, relationship := range d.graph.Objects(rdf.IRI(el.iri), rdf.SysML+property) {
			if d.metaclass(relationship) == mReferenceSubsetting {
				return true
			}
		}
	}
	return false
}

// parameterMembershipKind is the kind of the parameter a subject, actor,
// stakeholder or objective membership owns.
func (d *decoder) parameterMembershipKind(el *element) (ast.UsageKind, bool) {
	m, owned := d.owningMembership[el.iri]
	if !owned {
		return 0, false
	}
	switch d.metaclass(rdf.IRI(m.iri)) {
	case mSubjectMembership:
		return ast.UsageSubject, true
	case mActorMembership:
		return ast.UsageActor, true
	case mStakeholderMembership:
		return ast.UsageStakeholder, true
	case mObjectiveMembership:
		return ast.UsageObjective, true
	}
	return 0, false
}

// returnMember reports whether el is the result parameter a
// ReturnParameterMembership owns, which is written `return`; a graph whose
// sysml:isResult contradicts a parameter membership's metaclass is refused.
// Older graphs own the result through a plain FeatureMembership, which says nothing.
func (d *decoder) returnMember(el *element) (bool, error) {
	m, owned := d.owningMembership[el.iri]
	var mclass string
	if owned {
		mclass = d.metaclass(rdf.IRI(m.iri))
	}
	normative := mclass == mReturnParameterMembership
	parameterKind := normative || mclass == mParameterMembership
	collapsed, stated := d.graph.Object(rdf.IRI(el.iri), rdf.SysML+"isResult")
	if stated && parameterKind && normative != (collapsed.Value == "true") {
		return false, &UnsupportedError{
			What: fmt.Sprintf("the member <%s>", el.iri),
			Note: "its sysml:isResult and the metaclass of its owning membership disagree about whether it is a `return` parameter",
		}
	}
	return normative || collapsed.Value == "true", nil
}

// normativeMemberHead reads the member forms whose kind lives on the owning
// membership or the owner: a `require`/`assume` member's ConstraintUsage under
// a RequirementConstraintMembership, and a constraint body's `assert`/`assume`
// member, which is an AssertConstraintUsage declaring or stating a constraint.
func (d *decoder) normativeMemberHead(el *element) (string, bool, error) {
	m, owned := d.owningMembership[el.iri]
	if !owned {
		return "", false, nil
	}
	mclass := d.metaclass(rdf.IRI(m.iri))
	switch {
	case el.metaclass == mConstraintUsage && mclass == mRequirementConstraintMembership:
		kind, _ := d.graph.Lexical(rdf.IRI(m.iri), rdf.SysML+pKind)
		keyword := "require"
		if kind == "assumption" {
			keyword = "assume"
		}
		head, err := d.conditionHead(el, keyword)
		return head, true, err
	case el.metaclass == mAssertConstraintUsage && d.constraintMemberOwner(el.owner):
		// A referenced assertion with a multiplicity part (`assert c [1] :> d;`,
		// `assert c : C ordered;`) places it among its specializations, which
		// the usage head writes and a condition's head does not.
		if _, condition := d.stringOf(el, rdf.OpenSysML+xCondition); !condition && d.statesMultiplicityPart(el) &&
			len(d.graph.Objects(rdf.IRI(el.iri), rdf.SysML+relationshipProperty[ast.RelReferences])) > 0 {
			return "", false, nil
		}
		keyword := "assert"
		if written, ok := d.stringOf(el, rdf.OpenSysML+xDeclaredKeyword); ok {
			keyword = written
		}
		head, err := d.conditionHead(el, keyword)
		return head, true, err
	}
	return "", false, nil
}

// constraintMemberOwner reports whether el's owner is a constraint body, which
// is where an AssertConstraintUsage is a condition member rather than a usage
// declared `assert`.
func (d *decoder) constraintMemberOwner(owner *element) bool {
	if owner == nil {
		return false
	}
	switch owner.metaclass {
	case "ConstraintDefinition", "Predicate", "BooleanExpression", mInvariant:
		return true
	}
	return owner.metaclass == mConstraintUsage || owner.metaclass == mAssertConstraintUsage
}

// verifyNormativeNodes checks the minted nodes no element owns: a Membership
// between an expression and its referent states the same target the
// expression's referent property does, and a MultiplicityRange's bounds are
// the collapsed bounds its feature states.
func (d *decoder) verifyNormativeNodes() error {
	for _, subject := range d.graph.Subjects() {
		switch d.metaclass(subject) {
		case mMembership:
			if err := d.verifyReferentMembership(subject); err != nil {
				return err
			}
		case mMultiplicityRange:
			if err := d.verifyMultiplicityRange(subject); err != nil {
				return err
			}
		default:
			if err := d.verifyChainFeature(subject); err != nil {
				return err
			}
			if err := d.verifyNodeRelationship(subject); err != nil {
				return err
			}
		}
	}
	return nil
}

// verifyChainFeature checks a chain feature stating both shapes — owned
// FeatureChainings and the derived chainingFeature list — agrees with itself.
func (d *decoder) verifyChainFeature(subject rdf.Term) error {
	stated := d.graph.Objects(subject, rdf.SysML+pChainingFeature)
	owned, err := d.chainLinks(subject)
	if err != nil {
		return err
	}
	if len(stated) == 0 || len(owned) == 0 {
		return nil
	}
	// The derived list holds each link once, in first-occurrence order: a
	// repeated link the ordered FeatureChaining elements still carry.
	distinct := make([]rdf.Term, 0, len(owned))
	seen := map[rdf.Term]bool{}
	for _, link := range owned {
		if !seen[link] {
			seen[link] = true
			distinct = append(distinct, link)
		}
	}
	if !slices.Equal(stated, distinct) {
		return &UnsupportedError{
			What: fmt.Sprintf("the chain feature <%s>", subject.Value),
			Note: "its sysml:chainingFeature list and the sysml:chainingFeature of the FeatureChaining elements it owns disagree",
		}
	}
	return nil
}

// verifyNodeRelationship checks a relationship element a node owns, such as
// the FeatureTyping of a body parameter, restates a target the node's
// collapsed property states, and that every collapsed target is restated.
func (d *decoder) verifyNodeRelationship(subject rdf.Term) error {
	// A chain feature's segments are read as the chain's text, not as a derivation.
	if !d.nodeRelationship(subject) || d.metaclass(subject) == mFeatureChaining {
		return nil
	}
	owner := firstIRI(d.graph, subject, pOwningRelatedElement, pOwner)
	// A connector end's reference subsetting is checked where the end is read.
	if d.graph.BoolValue(owner, rdf.SysML+pIsEnd) {
		return nil
	}
	node := &element{iri: owner.Value, metaclass: d.metaclass(owner)}
	el := &element{iri: subject.Value, metaclass: d.metaclass(subject)}
	if _, err := d.impliedRelationship(el, node); err != nil {
		return err
	}
	for _, sibling := range d.graph.Objects(owner, rdf.SysML+pOwnedRelationship) {
		if d.nodeRelationship(sibling) {
			node.children = append(node.children, &element{iri: sibling.Value, metaclass: d.metaclass(sibling), implied: true})
		}
	}
	return d.verifyCovered(node)
}

// verifyReferentMembership checks a referent Membership: owned by the
// expression it relates, its member is the expression's referent or target
// feature.
func (d *decoder) verifyReferentMembership(subject rdf.Term) error {
	if !d.isExpressionIRI(subject) {
		return nil
	}
	member, ok := d.graph.Object(subject, rdf.SysML+pMemberElement)
	if !ok {
		return nil
	}
	owner, ok := d.graph.Object(subject, rdf.SysML+pOwningRelatedElement)
	if !ok {
		return &UnsupportedError{
			What: fmt.Sprintf("the membership <%s>", subject.Value),
			Note: "it owns no element, so the expression it relates cannot be told",
		}
	}
	// A transition's FeatureChainMember names its source state, the member
	// sysml:source restates.
	if d.metaclass(owner) == mTransition {
		source, ok := d.graph.Object(owner, rdf.SysML+pSource)
		if !ok || source == member || !source.IsIRI() {
			return nil
		}
		return &UnsupportedError{
			What: fmt.Sprintf("the membership <%s>", subject.Value),
			Note: fmt.Sprintf("its member is <%s>, and the transition <%s> it names the source of states sysml:source <%s>; the notation writes the source once, so writing one would drop the other", member.Value, owner.Value, source.Value),
		}
	}
	stated := false
	for _, property := range []string{pReferent, pTargetFeature, pFunction, pReferencedElement, pInstantiatedType} {
		objects := d.graph.Objects(owner, rdf.SysML+property)
		stated = stated || len(objects) > 0
		for _, object := range objects {
			if object == member {
				return nil
			}
		}
		for _, object := range objects {
			if !object.IsIRI() {
				// A member is always an element, so a literal edge states no
				// member for this membership to carry: it is foreign, and the
				// verifier leaves it rather than refusing what it cannot check.
				return nil
			}
		}
	}
	if !stated {
		// The membership alone states the referent: the normative-only form.
		return nil
	}
	return &UnsupportedError{
		What: fmt.Sprintf("the membership <%s>", subject.Value),
		Note: fmt.Sprintf("its member is <%s>, which the expression <%s> states no referent, target feature, function, referenced element or instantiated type for, and the two statements cannot both hold", member.Value, owner.Value),
	}
}

// verifyMultiplicityRange checks a MultiplicityRange's bounds are the ones its
// feature's collapsed bounds state.
func (d *decoder) verifyMultiplicityRange(subject rdf.Term) error {
	if !d.isExpressionIRI(subject) {
		return nil
	}
	// The range is owned through its membership; the feature the bounds are
	// collapsed on is the membership's owner.
	owner, ok := d.rangeOwner(subject)
	if !ok {
		return nil
	}
	for _, property := range []string{pLowerBound, pUpperBound} {
		collapsed := map[string]bool{}
		for _, bound := range d.graph.Objects(owner, rdf.SysML+property) {
			collapsed[bound.Value] = true
		}
		carried := map[string]bool{}
		for _, bound := range d.graph.Objects(subject, rdf.SysML+property) {
			carried[bound.Value] = true
			if !collapsed[bound.Value] {
				return &UnsupportedError{
					What: fmt.Sprintf("the multiplicity range <%s>", subject.Value),
					Note: fmt.Sprintf("its %s is <%s>, which <%s> states no such bound for, and writing the collapsed bound would drop it", curie(rdf.SysML+property), bound.Value, owner.Value),
				}
			}
		}
		for _, bound := range d.graph.Objects(owner, rdf.SysML+property) {
			if !carried[bound.Value] {
				return &UnsupportedError{
					What: fmt.Sprintf("the multiplicity range <%s>", subject.Value),
					Note: fmt.Sprintf("<%s> states %s <%s> it does not carry, and writing the collapsed bound would assert one it denies", owner.Value, curie(rdf.SysML+property), bound.Value),
				}
			}
		}
	}
	return nil
}

// rangeOwner is the element a multiplicity range is owned by, through the
// owning membership recorded for it.
func (d *decoder) rangeOwner(subject rdf.Term) (rdf.Term, bool) {
	m, ok := d.nodeMemberships[subject.Value]
	if !ok {
		return rdf.Term{}, false
	}
	return rdf.IRI(m.owner), true
}

// sameEndpoint reports whether a transition's collapsed endpoint and the one
// its structure states agree. A head that is itself a chain names that chain,
// so the structure must state the same links; a head that is a feature is what
// a structural chain (`first a.b`, `then b.c`) reaches, its last link.
func (d *decoder) sameEndpoint(head, structural rdf.Term) (bool, error) {
	headLinks, err := d.chainLinksOrSelf(head)
	if err != nil {
		return false, err
	}
	links, err := d.chainLinksOrSelf(structural)
	if err != nil {
		return false, err
	}
	if len(headLinks) > 1 {
		return slices.Equal(headLinks, links), nil
	}
	return headLinks[0] == links[len(links)-1], nil
}

// chainLinksOrSelf is the ordered links of a chain feature, or term alone
// when it is no chain.
func (d *decoder) chainLinksOrSelf(term rdf.Term) ([]rdf.Term, error) {
	if !term.IsIRI() {
		return []rdf.Term{term}, nil
	}
	isChain, err := d.chainFeatureTerm(term)
	if err != nil || !isChain {
		return []rdf.Term{term}, err
	}
	links, err := d.chainSegments(term)
	if err != nil || len(links) == 0 {
		return []rdf.Term{term}, err
	}
	return links, nil
}

// headEnd reports whether an end owned through EndFeatureMembership is written
// in the connector or flow head.
func (d *decoder) headEnd(el, parent *element) bool {
	if parent == nil || !d.boolOf(el, rdf.SysML+pIsEnd) {
		return false
	}
	m, owned := d.owningMembership[el.iri]
	if !owned || d.metaclass(rdf.IRI(m.iri)) != mEndFeatureMembership {
		return false
	}
	if el.metaclass == mFlowEnd {
		switch parent.metaclass {
		case mFlow, mFlowUsage, mSuccessionFlow, mSuccessionFlowUsage:
			return true
		}
	}
	return ontology.IsAncestorOrSelf(parent.metaclass, "Connector") &&
		(!d.graph.HasProperty(rdf.IRI(el.iri), rdf.SysML+pDeclaredName) || d.namedHeadEnd(el, parent))
}

// namedHeadEnd reports a SysML end stating only what `connect l ::> a to …` writes: a name, the
// feature it references and bounds. A body `end` is owned by a plain FeatureMembership instead.
func (d *decoder) namedHeadEnd(el, parent *element) bool {
	subject := rdf.IRI(el.iri)
	if el.metaclass != mReferenceUsage || d.kerml(parent) || d.graph.HasProperty(subject, rdf.SysML+pDeclaredShortName) {
		return false
	}
	references := 0
	for _, relation := range d.graph.Objects(subject, rdf.SysML+pOwnedRelationship) {
		switch d.metaclass(relation) {
		case mReferenceSubsetting:
			references++
		case mOwningMembership:
			member := firstIRI(d.graph, relation, pOwnedMemberElement, pMemberElement)
			if m := d.metaclass(member); m != mMultiplicityClass && m != mMultiplicityRange {
				return false
			}
		default:
			return false
		}
	}
	return references == 1
}

// transitionImplied classifies a child of a TransitionUsage against the head
// the transition states (SysML v2 1.0 § 8.3.18.9): the source Membership, the
// payload parameter, the trigger AcceptActionUsage, and the SuccessionAsUsage
// whose second end refers to the target are implied when they agree with the
// head, refused when they contradict it, and ordinary members otherwise.
func (d *decoder) transitionImplied(el, parent *element) (bool, error) {
	subject := rdf.IRI(el.iri)
	m, owned := d.owningMembership[el.iri]
	owning := ""
	if owned {
		owning = d.metaclass(rdf.IRI(m.iri))
	}
	agree := func(property string, stated rdf.Term, role string) (bool, error) {
		return d.transitionHeadAgrees(el, parent, property, stated, role)
	}
	switch {
	case el.metaclass == mMembership && !owned:
		source := firstIRI(d.graph, subject, pMemberElement, pTarget)
		if source.Value == "" || hasAddress(d.graph, subject) {
			return false, nil
		}
		return agree(pSource, source, "source")
	case el.metaclass == mFeature && owning == mOwningMembership:
		// `first a.b`: the FeatureChainMember owns the chain it names.
		if isChain, err := d.chainFeatureTerm(subject); err != nil || !isChain {
			return false, err
		}
		return agree(pSource, subject, "source")
	case el.metaclass == mReferenceUsage &&
		(owning == mParameterMembership || owning == mFeatureMembership):
		direction, stated := d.stringOf(el, rdf.SysML+pDirection)
		if (direction != "in" && stated) || d.graph.HasProperty(subject, rdf.SysML+pDeclaredName) ||
			d.graph.HasProperty(subject, rdf.SysML+pDeclaredShortName) {
			return false, nil
		}
		if len(d.graph.Objects(subject, rdf.SysML+pOwnedRelationship)) == 0 {
			// A bare one a FeatureMembership owns is the transitionLink the conversion writes last (transitionLinkMember),
			// by its minted id, or, in uuid form, by having no place among the body's members as a written `ref;` has.
			linked := d.linked(parent, xBodyMember)[el.iri] || d.linked(parent, xEffectMember)[el.iri]
			return owning == mParameterMembership || (!stated && !linked && (strings.HasSuffix(el.iri, transitionLinkSuffix) ||
				(!d.graph.HasProperty(subject, rdf.OpenSysML+xMemberIndex) && !hasAddress(d.graph, subject)))), nil
		}
		if parent == nil || parent.metaclass != mTransition {
			return false, nil
		}
		if len(d.graph.Objects(subject, rdf.SysML+pOwnedAnnotation)) > 0 {
			return false, nil
		}
		hasRedefinition, matchesTransitionSource := false, false
		for _, relation := range d.graph.Objects(subject, rdf.SysML+pOwnedRelationship) {
			relationMeta := d.metaclass(relation)
			if relationMeta == mRedefinition {
				if !d.graph.BoolValue(relation, rdf.SysML+pIsImplied) {
					return false, nil
				}
				hasRedefinition = true
				target := firstIRI(d.graph, relation, "redefinedFeature", pSubsettedFeature, pGeneral, pTarget)
				if target.Value != "" {
					feature, err := d.referencedElement(target.Value)
					if err != nil {
						return false, err
					}
					matchesTransitionSource = matchesTransitionSource ||
						feature.qname == qualifiedText(libraryTransitionLinkSource)
				}
				continue
			}
			if !d.graph.BoolValue(relation, rdf.SysML+pIsImplied) &&
				!impliedRelationshipMetaclasses[relationMeta] {
				return false, nil
			}
		}
		if hasRedefinition {
			return matchesTransitionSource, nil
		}
		if owning != mParameterMembership {
			return false, nil
		}
		name, ok := d.stringOf(el, rdf.SysML+pName)
		if !ok || name != "transitionLinkSource" {
			return false, nil
		}
		return d.graph.HasProperty(rdf.IRI(parent.iri), rdf.SysML+pSource) ||
			d.graph.HasProperty(rdf.IRI(parent.iri), rdf.SysML+pSourceFeature), nil
	case el.metaclass == mAcceptAction && owning == mTransitionFeatureMembership:
		kind, _ := d.graph.Lexical(rdf.IRI(m.iri), rdf.SysML+pKind)
		if kind != "trigger" {
			return false, nil
		}
		// The structure states the trigger; a sysx:trigger stated beside it is
		// compared where the head is written.
		return true, nil
	case el.metaclass == mSuccession && owning == mOwningMembership:
		ends := successionEndReferents(d.graph, d.metaclass, subject)
		if len(ends) != 2 || ends[1].feature.Value == "" {
			return false, nil
		}
		if ends[0].feature.Value != "" {
			if ok, err := agree(pSource, ends[0].feature, "source"); err != nil || !ok {
				return false, err
			}
		}
		return agree(pTarget, ends[1].feature, "target")
	}
	return false, nil
}

// transitionHeadAgrees tells whether the head of the transition parent states
// stated as its property, refusing a head that names another endpoint.
func (d *decoder) transitionHeadAgrees(el, parent *element, property string, stated rdf.Term, role string) (bool, error) {
	head, hasHead, err := d.transitionObject(parent, property)
	if err != nil || !hasHead {
		return false, err
	}
	same, err := d.sameEndpoint(head, stated)
	if err != nil {
		return false, err
	}
	if !same {
		return false, &UnsupportedError{
			What: fmt.Sprintf("the transition <%s>", parent.iri),
			Note: fmt.Sprintf("its head states <%s> as its %s while its owned %s refers to <%s>, and writing one would drop the other", head.Value, role, el.metaclass, stated.Value),
		}
	}
	return true, nil
}
