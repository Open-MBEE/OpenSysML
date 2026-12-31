package export

import (
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/metamodel"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

var apiJSONInterchangePropertiesByMetaclass sync.Map

// apiJSONInterchangeProperties lists every property the metamodel gives a metaclass,
// each as its most specific declaration, in name order.
func apiJSONInterchangeProperties(metaclass string) []ontology.Property {
	if cached, ok := apiJSONInterchangePropertiesByMetaclass.Load(metaclass); ok {
		return cached.([]ontology.Property)
	}
	var properties []ontology.Property
	seen := map[string]bool{}
	for _, declared := range ontology.Properties() {
		if seen[declared.Name] {
			continue
		}
		seen[declared.Name] = true
		if property, ok := apiJSONNormativeProperty(metaclass, declared.Name); ok {
			properties = append(properties, property)
		}
	}
	slices.SortFunc(properties, func(a, b ontology.Property) int {
		if a.Name < b.Name {
			return -1
		}
		if a.Name > b.Name {
			return 1
		}
		return 0
	})
	cached, _ := apiJSONInterchangePropertiesByMetaclass.LoadOrStore(metaclass, properties)
	return cached.([]ontology.Property)
}

// apiJSONNormativeProperty is ontology.PropertyOf without InvocationExpression::operand, which
// the pilot's metamodel declares and the normative SysML.json does not.
func apiJSONNormativeProperty(metaclass, name string) (ontology.Property, bool) {
	property, ok := ontology.PropertyOf(metaclass, name)
	if ok && property.DefiningClass == "InvocationExpression" && property.Name == "operand" {
		return ontology.Property{}, false
	}
	return property, ok
}

// interchangeElement makes element the object the normative schema describes for
// metaclass: only the metaclass's properties, and every derived one stated, an empty
// one as [] or null. A derived property the evaluator declines stays absent.
func (w *apiJSONElementWriter) interchangeElement(subject rdf.Term, metaclass string, element apiJSONObject) apiJSONObject {
	if _, known := ontology.LookupClass(metaclass); !known {
		// The form writes no note, so an element the mapping types itself must not reference one.
		return slices.DeleteFunc(element, func(member apiJSONMember) bool { return member.key == "sysx:"+xNote })
	}
	element = slices.DeleteFunc(element, func(member apiJSONMember) bool {
		if member.key == "@id" || member.key == "@type" {
			return false
		}
		_, declared := apiJSONNormativeProperty(metaclass, member.key)
		return !declared
	})
	semanticElement, evaluated := w.completionElement(subject, metaclass)
	if membership := firstIRI(w.graph, subject, pOwningMembership); evaluated && membership.Value != "" &&
		firstIRI(w.graph, subject, pOwner) == membership {
		// The graph states an `entry` action's owner as the membership it is written through; the
		// schema's owner is the element that membership belongs to, which the rule derives.
		element = slices.DeleteFunc(element, func(member apiJSONMember) bool { return member.key == pOwner })
	}
	var redefined []apiJSONMetaclassCompletion
	for _, completion := range apiJSONCompletedPropertiesOf(metaclass) {
		if completion.redefinedBy != "" {
			redefined = append(redefined, completion)
		}
	}
	for _, property := range apiJSONInterchangeProperties(metaclass) {
		if apiJSONHasMember(element, property.Name) ||
			slices.ContainsFunc(redefined, func(c apiJSONMetaclassCompletion) bool { return c.name == property.Name }) {
			continue
		}
		// A property the graph owns is stated by the graph or not at all.
		if !(property.Derived || interchangeRelationshipEnd(property)) || !evaluated {
			continue
		}
		// Beside an end stated by a name that resolves to nothing, the other end is not completed.
		if interchangeRelationshipEnd(property) && w.evaluation.structure.namesUndeclaredElement(subject) {
			continue
		}
		if value, ok := w.interchangeDerived(subject, metaclass, semanticElement, property); ok {
			element = append(element, apiJSONMember{key: property.Name, value: value})
		}
	}
	for _, completion := range redefined {
		if apiJSONHasMember(element, completion.name) {
			continue
		}
		for _, member := range element {
			if member.key == completion.redefinedBy {
				element = append(element, apiJSONMember{key: completion.name, value: member.value})
				break
			}
		}
	}
	return w.interchangeRedefinitions(metaclass, element)
}

var apiJSONInterchangeRedefinitionGroupsByMetaclass sync.Map

// interchangeRedefinitionGroups is a metaclass's redefinition groups, computed once per metaclass.
func interchangeRedefinitionGroups(metaclass string) [][]ontology.Property {
	if groups, ok := apiJSONInterchangeRedefinitionGroupsByMetaclass.Load(metaclass); ok {
		return groups.([][]ontology.Property)
	}
	groups, _ := apiJSONInterchangeRedefinitionGroupsByMetaclass.LoadOrStore(metaclass, apiJSONOwnedAbsenceRedefinitionGroups(metaclass))
	return groups.([][]ontology.Property)
}

// interchangeRedefinitions states a left-out owned property with the value of the one it redefines
// or is redefined by (KerML 10.4.5), as a requirement's reqId is its declaredShortName.
func (w *apiJSONElementWriter) interchangeRedefinitions(metaclass string, element apiJSONObject) apiJSONObject {
	for _, group := range interchangeRedefinitionGroups(metaclass) {
		var stated ontology.Property
		var value any
		for _, property := range group {
			if member := apiJSONMemberValue(element, property.Name); member != nil && value == nil {
				stated, value = property, member
			}
		}
		if value == nil {
			continue
		}
		for _, property := range group {
			// A relationship's source and target are completed above, where an unresolved name holds them back.
			if property.Many != stated.Many || interchangeRelationshipEnd(property) || apiJSONHasMember(element, property.Name) {
				continue
			}
			if _, declared := apiJSONNormativeProperty(metaclass, property.Name); declared {
				element = append(element, apiJSONMember{key: property.Name, value: value})
			}
		}
	}
	return element
}

// interchangeRelationshipEnd reports Relationship::source or ::target, which a relationship's own
// end properties redefine or subset (KerML 8.3.2.1.3), so the ends the graph states determine it.
func interchangeRelationshipEnd(property ontology.Property) bool {
	return property.DefiningClass == "Relationship" && (property.Name == pSource || property.Name == pTarget)
}

// interchangeLibraryStub states every property the schema gives a kept library stub's metaclass: its
// name from its qualified name, a derived one by its rule, a boolean at its default, the rest empty.
func interchangeLibraryStub(typ string, element apiJSONObject) apiJSONObject {
	metaclass := strings.TrimPrefix(typ, rdf.SysML)
	var name any
	if qualified, ok := apiJSONMemberValue(element, pQualifiedName).(string); ok {
		if segments, ok := source.QualifiedNameSegments(qualified); ok && len(segments) > 0 {
			name = segments[len(segments)-1]
		}
	}
	stated := func(key string) (bool, bool) {
		value, ok := apiJSONMemberValue(element, key).(bool)
		return value, ok
	}
	// SysML 8.3.6.4: a usage is referential exactly when not composite, and varies exactly when it may time vary.
	composite, compositeStated := stated("isComposite")
	if reference, ok := stated("isReference"); ok && !compositeStated {
		composite = !reference
	}
	usage := ontology.IsAncestorOrSelf(metaclass, "Usage")
	variable, _ := stated("isVariable")
	varies, _ := stated("mayTimeVary")
	variable = variable || varies || apiJSONMemberValue(element, "sysx:declaredPrefix") == "var"
	for _, property := range apiJSONInterchangeProperties(metaclass) {
		if apiJSONHasMember(element, property.Name) {
			continue
		}
		value := interchangeEmpty(property)
		switch id, _ := apiJSONMemberValue(element, "@id").(string); {
		case property.Name == "isReference":
			value = !composite
		case property.Name == "isComposite":
			value = composite
		case usage && (property.Name == "isVariable" || property.Name == "mayTimeVary"):
			value = variable
		case property.Name == "isConjugated":
			// KerML 8.3.3.1.10: a type is conjugated when it owns a conjugator, as a conjugated port definition must.
			value = apiJSONMemberValue(element, "ownedConjugator") != nil ||
				ontology.IsAncestorOrSelf(metaclass, "ConjugatedPortDefinition")
		case property.Name == "featureTarget" && id != "":
			// KerML 8.3.3.3.4 deriveFeatureFeatureTarget: the last chaining feature, else the feature itself.
			value = APIJSONReference{ID: id}
			if chain := reflect.ValueOf(apiJSONMemberValue(element, "chainingFeature")); chain.Kind() == reflect.Slice && chain.Len() > 0 {
				value = chain.Index(chain.Len() - 1).Interface()
			}
		case property.Name == "isModelLevelEvaluable" && property.DefiningClass == "Expression":
			// KerML 8.3.4.8: a literal, null or metadata access expression is model-level evaluable.
			value = slices.ContainsFunc([]string{"LiteralExpression", "NullExpression", "MetadataAccessExpression"},
				func(ancestor string) bool { return ontology.IsAncestorOrSelf(metaclass, ancestor) })
		case property.Name == pDeclaredName || property.Name == "name":
			value = name
		case property.Range == rdf.XSD+"boolean":
			// A derived or graph-stated flag has no stated default; any other takes its own.
			value = property.HasDefault && property.Default == "true"
			if implied, ok := apiJSONStatedBoolean(property, element); ok {
				value = implied
			}
		}
		element = append(element, apiJSONMember{key: property.Name, value: value})
	}
	return element
}

// interchangeEmpty spells a property that has no value: [] when multi-valued, else null.
func interchangeEmpty(property ontology.Property) any {
	if property.Many {
		return []any{}
	}
	return nil
}

// interchangeDerived evaluates a derived property of subject and spells it with its
// multiplicity; it reports false, and the omission, when the evaluator declines.
func (w *apiJSONElementWriter) interchangeDerived(
	subject rdf.Term, metaclass string, semanticElement metamodel.Element, property ontology.Property,
) (any, bool) {
	evaluator := w.evaluation.evaluator
	value, supported := evaluator.PropertyReadOnlyUncached(semanticElement, property.DefiningClass, property.Name)
	if !supported {
		reason, explained := evaluator.Explain(semanticElement, property.DefiningClass, property.Name)
		if !explained {
			reason = metamodel.Reason{Category: metamodel.ReasonNoRule, Detail: property.QualifiedName()}
		}
		w.completionOmitted(subject, metaclass, property.Name, reason)
		return nil, false
	}
	if derivedValueEmpty(value) {
		return interchangeEmpty(property), true
	}
	spelled, ok := w.derivedJSONValue(value)
	if !ok {
		w.completionOmitted(subject, metaclass, property.Name, metamodel.Reason{
			Category: metamodel.ReasonUnrepresentedElement, Detail: property.QualifiedName(),
		})
		return nil, false
	}
	values, sequence := spelled.([]any)
	switch {
	case property.Many && !sequence:
		return []any{spelled}, true
	case !property.Many && sequence && len(values) == 1:
		return values[0], true
	case !property.Many && sequence:
		w.completionOmitted(subject, metaclass, property.Name, metamodel.Reason{
			Category: metamodel.ReasonIncompleteStructure, Detail: property.QualifiedName() + " is single-valued",
		})
		return nil, false
	}
	return spelled, true
}

// unresolvedReferenceLanguage marks the TextualRepresentation whose body is the name a relationship
// states for an element the writer could not resolve.
const unresolvedReferenceLanguage = "x-sysmlv2-unresolved-reference"

// namedExpressionMembers are the Memberships an expression owns whose memberElement is stated
// as a name alone: the element the expression reads, which the notation did not link.
func namedExpressionMembers(graph *rdf.Graph) map[rdf.Term]rdf.Term {
	var named map[rdf.Term]rdf.Term
	for _, triple := range graph.Triples() {
		if triple.Predicate.Value != rdf.SysML+pMemberElement || triple.Object.IsIRI() || !triple.Subject.IsIRI() ||
			graph.Type(triple.Subject) != rdf.SysML+mMembership {
			continue
		}
		owner, ok := graph.Object(triple.Subject, rdf.SysML+pOwningRelatedElement)
		if !ok || !strings.HasPrefix(owner.Value, rdf.Expression) {
			continue
		}
		if named == nil {
			named = map[rdf.Term]rdf.Term{}
		}
		named[triple.Subject] = owner
	}
	return named
}

// withResolvedExpressionMembers links each named member of an expression to the element of the
// graph the writer resolves that name to from the expression, as it does the referent, target feature or
// function the expression derives from that member (KerML 8.3.4.8.4
// deriveFeatureReferenceExpressionReferent): one document then states one element for both. A
// name the writer cannot resolve stays a name.
func withResolvedExpressionMembers(graph, settled *rdf.Graph, index *apiJSONNameIndex, named map[rdf.Term]rdf.Term) *rdf.Graph {
	triples := make([]rdf.Triple, 0, graph.Len())
	// unlinked is expression -> the names its members state that the graph declares no element for.
	unlinked := map[rdf.Term][]string{}
	for _, triple := range graph.Triples() {
		owner, member := named[triple.Subject]
		if !member || triple.Predicate.Value != rdf.SysML+pMemberElement || triple.Object.IsIRI() {
			triples = append(triples, triple)
			continue
		}
		target := apiJSONGraphResolveName(settled, index, owner, triple.Object.Value)
		if id, identified := rdf.SubjectID(target); !identified || id == "" || graph.Type(target) == "" {
			unlinked[owner] = append(unlinked[owner], triple.Object.Value)
			triples = append(triples, triple)
			continue
		}
		for _, end := range []struct {
			property string
			object   rdf.Term
		}{{pMemberElement, target}, {pSource, owner}, {pTarget, target}, {pRelatedElement, owner}, {pRelatedElement, target}} {
			triples = append(triples, rdf.Triple{Subject: triple.Subject, Predicate: rdf.IRI(rdf.SysML + end.property), Object: end.object})
		}
	}
	// The property an expression derives from such a member names what the member does: the id the
	// name mints, not an element of the library that happens to share the name.
	for i, triple := range triples {
		if names := unlinked[triple.Subject]; !triple.Object.IsIRI() && slices.Contains(names, triple.Object.Value) &&
			strings.HasPrefix(triple.Predicate.Value, rdf.SysML) && expressionMemberProperties[rdf.LocalName(triple.Predicate.Value)] {
			triples[i].Object = rdf.ReferenceIRI(triple.Subject, identity.UnresolvedElementID(triple.Object.Value))
		}
	}
	return rdf.NewGraphOf(triples, graph.Prefixes)
}

// expressionMemberProperties are the properties an expression derives from the member it names.
var expressionMemberProperties = map[string]bool{
	pReferent: true, pTargetFeature: true, pFunction: true, pReferencedElement: true, pInstantiatedType: true,
}

// unresolvedTargetEnd is the property by which a relationship of a metaclass names its target,
// for the relationships whose target a declaration's head or an import writes as a name.
var unresolvedTargetEnd = map[string]string{
	mFeatureTyping:        "type",
	mSubclassification:    "superclassifier",
	mSpecialization:       pGeneral,
	mSubsetting:           pSubsettedFeature,
	mRedefinition:         "redefinedFeature",
	mReferenceSubsetting:  pReferencedFeature,
	mNamespaceImport:      "importedNamespace",
	mMembershipImport:     pImportedMembership,
	mNamespaceExpose:      "importedNamespace",
	mMembershipExpose:     pImportedMembership,
	mDisjoining:           "disjoiningType",
	mFeatureInverting:     "featureInverted",
	mTypeFeaturing:        "featuringType",
	"Conjugation":         "originalType",
	mUnioning:             "unioningType",
	mIntersecting:         "intersectingType",
	mDifferencing:         "differencingType",
	mDependency:           "supplier",
	mConjugatedPortTyping: pConjugatedPortDefinition,
}

// unresolvedSourceEnd is the property by which a relationship of a metaclass names its source,
// for the relationships a keyword-first member writes both ends of as names.
var unresolvedSourceEnd = map[string]string{
	mFeatureTyping:    "typedFeature",
	mSpecialization:   pSpecific,
	mSubsetting:       pSubsettingFeature,
	mRedefinition:     "redefiningFeature",
	mDisjoining:       "typeDisjoined",
	mFeatureInverting: "invertingFeature",
	mTypeFeaturing:    "featureOfType",
	"Conjugation":     "conjugatedType",
	mDependency:       "client",
}

// unresolvedEndRole is the end a property names a relationship of the subject's metaclass by,
// source or target, and whether it names one at all.
func unresolvedEndRole(graph *rdf.Graph, triple rdf.Triple) (string, bool) {
	metaclass := strings.TrimPrefix(graph.Type(triple.Subject), rdf.SysML)
	if end, ok := unresolvedTargetEnd[metaclass]; ok && triple.Predicate.Value == rdf.SysML+end {
		return pTarget, true
	}
	if end, ok := unresolvedSourceEnd[metaclass]; ok && triple.Predicate.Value == rdf.SysML+end {
		return pSource, true
	}
	return "", false
}

// unresolvedRestatedEnds are the properties that restate the target a relationship names.
var unresolvedRestatedEnds = map[string]bool{
	"type": true, pGeneral: true, pSpecific: true, pSource: true, pTarget: true, pSubsettedFeature: true, pSubsettingFeature: true,
	pRelatedElement: true, "importedElement": true,
}

// namesRelationshipEnd reports whether a relationship of graph states an end as a name alone.
func namesRelationshipEnd(graph *rdf.Graph) bool {
	return slices.ContainsFunc(graph.Triples(), func(triple rdf.Triple) bool {
		_, relates := unresolvedEndRole(graph, triple)
		return relates && !triple.Object.IsIRI() && triple.Subject.IsIRI()
	})
}

// withResolvedRelationshipEnds writes the end a relationship states as a name alone as the element
// that name resolves to from the relationship, where it resolves: a graph another tool wrote may
// state by name what its imports make visible. A name that does not resolve stays the name.
func withResolvedRelationshipEnds(graph, settled *rdf.Graph, index *apiJSONNameIndex) *rdf.Graph {
	// resolved is relationship -> the names of its ends that resolve.
	resolved := map[rdf.Term]map[string]bool{}
	resolve := func(subject rdf.Term, key, name string) (rdf.Term, bool) {
		target := apiJSONResolveEndName(settled, index, subject, key, name)
		_, ok := apiJSONTermReferenceID(subject, target)
		return target, ok
	}
	for _, triple := range graph.Triples() {
		if _, relates := unresolvedEndRole(graph, triple); !relates || triple.Object.IsIRI() || !triple.Subject.IsIRI() {
			continue
		}
		if _, ok := resolve(triple.Subject, rdf.LocalName(triple.Predicate.Value), triple.Object.Value); !ok {
			continue
		}
		if resolved[triple.Subject] == nil {
			resolved[triple.Subject] = map[string]bool{}
		}
		resolved[triple.Subject][triple.Object.Value] = true
	}
	if len(resolved) == 0 {
		return graph
	}
	// Each property is resolved for itself: the same name is one element as the member a membership
	// import imports and another as the membership it imports.
	triples := make([]rdf.Triple, 0, graph.Len())
	for _, triple := range graph.Triples() {
		names, key := resolved[triple.Subject], rdf.LocalName(triple.Predicate.Value)
		switch {
		case len(names) == 0 || triple.Object.IsIRI():
		case rdf.IsAnnotationJSON(triple.Predicate.Value):
			for _, name := range slices.Sorted(maps.Keys(names)) {
				if target, ok := resolve(triple.Subject, key, name); ok {
					triple.Object = referenceCollection(triple.Subject, triple.Object, name, target)
				}
			}
		case strings.HasPrefix(triple.Predicate.Value, rdf.SysML):
			_, end := unresolvedEndRole(graph, triple)
			if names[triple.Object.Value] && (end || unresolvedRestatedEnds[key]) {
				if target, ok := resolve(triple.Subject, key, triple.Object.Value); ok {
					triple.Object = target
				}
			}
		}
		triples = append(triples, triple)
	}
	return rdf.NewGraphOf(triples, graph.Prefixes)
}

// unresolvedCollection is a collection annotation of subject with the member stating name alone
// written as the reference that name mints, as the triples the annotation orders are.
func unresolvedCollection(subject, annotation rdf.Term, name string) rdf.Term {
	return referenceCollection(subject, annotation, name, rdf.ReferenceIRI(subject, identity.UnresolvedElementID(name)))
}

// referenceCollection is a collection annotation of subject with the member stating name alone
// written as reference.
func referenceCollection(subject, annotation rdf.Term, name string, reference rdf.Term) rdf.Term {
	members, err := rdf.ParseCollectionJSON(annotation.Value)
	if err != nil {
		return annotation
	}
	spelled := make([]string, 0, len(members))
	changed := false
	for _, member := range members {
		if member.ID == "" && member.Literal.Value == name {
			member, changed = rdf.CollectionMember{ID: rdf.ReferenceID(subject, reference)}, true
		}
		text, err := member.JSON()
		if err != nil {
			return annotation
		}
		spelled = append(spelled, text)
	}
	if !changed {
		return annotation
	}
	return rdf.String("[" + strings.Join(spelled, ",") + "]")
}

// statedOrder is the values subject states for predicate in the order its collection annotation
// records, which the triples themselves do not keep; the triples' order where no annotation orders
// exactly those values.
func statedOrder(graph *rdf.Graph, subject rdf.Term, predicate string) []rdf.Term {
	objects := graph.ObjectsView(subject, predicate)
	annotation, ok := graph.Lexical(subject, rdf.AnnotationJSON+rdf.LocalName(predicate))
	if !ok {
		return objects
	}
	members, err := rdf.ParseCollectionJSON(annotation)
	if err != nil || len(members) != len(objects) {
		return objects
	}
	ordered := make([]rdf.Term, 0, len(members))
	for _, member := range members {
		at := slices.IndexFunc(objects, func(object rdf.Term) bool {
			if member.ID != "" {
				return object.IsIRI() && rdf.ReferenceID(subject, object) == member.ID
			}
			return !object.IsIRI() && object.Value == member.Literal.Value
		})
		if at < 0 || slices.Contains(ordered, objects[at]) {
			return objects
		}
		ordered = append(ordered, objects[at])
	}
	return ordered
}

// withUnresolvedReferenceCarriers writes every memberElement, chainingFeature or relationship target
// stated as a name alone as a reference to the id that name mints, the name in a
// TextualRepresentation its relationship owns.
func withUnresolvedReferenceCarriers(graph *rdf.Graph) *rdf.Graph {
	named := func(triple rdf.Triple) bool {
		if triple.Object.IsIRI() || !triple.Subject.IsIRI() {
			return false
		}
		switch triple.Predicate.Value {
		case rdf.SysML + pMemberElement:
			return true
		case rdf.SysML + pChainingFeature:
			return graph.Type(triple.Subject) == rdf.SysML+mFeatureChaining
		}
		_, relates := unresolvedEndRole(graph, triple)
		return relates
	}
	if !slices.ContainsFunc(graph.Triples(), named) {
		return graph
	}
	// carried is relationship -> the names its ends state; its other properties restate them.
	carried := map[rdf.Term][]string{}
	for _, triple := range graph.Triples() {
		if named(triple) && !slices.Contains(carried[triple.Subject], triple.Object.Value) {
			carried[triple.Subject] = append(carried[triple.Subject], triple.Object.Value)
		}
	}
	minted := map[rdf.Term]map[string]bool{}
	// restated holds each relationship's end property whose elements are stated as its source or target.
	restated := map[rdf.Triple]bool{}
	// related holds, for each relationship stating no related element, the ends restated by role:
	// its related elements are its sources and then its targets, whichever the graph states first.
	related, relating := map[rdf.Term]map[string][]rdf.Term{}, []rdf.Term(nil)
	triples := make([]rdf.Triple, 0, graph.Len())
	add := func(subject rdf.Term, property string, object rdf.Term) {
		triples = append(triples, rdf.Triple{Subject: subject, Predicate: rdf.IRI(rdf.SysML + property), Object: object})
	}
	for _, triple := range graph.Triples() {
		id, identified := rdf.SubjectID(triple.Subject)
		if !named(triple) || !identified {
			names := carried[triple.Subject]
			if identified && !triple.Object.IsIRI() && slices.Contains(names, triple.Object.Value) &&
				unresolvedRestatedEnds[rdf.LocalName(triple.Predicate.Value)] && strings.HasPrefix(triple.Predicate.Value, rdf.SysML) {
				triple.Object = rdf.ReferenceIRI(triple.Subject, identity.UnresolvedElementID(triple.Object.Value))
			} else if identified && rdf.IsAnnotationJSON(triple.Predicate.Value) {
				for _, name := range names {
					triple.Object = unresolvedCollection(triple.Subject, triple.Object, name)
				}
			}
			triples = append(triples, triple)
			continue
		}
		owner, name := triple.Subject, triple.Object.Value
		reference := rdf.ReferenceIRI(owner, identity.UnresolvedElementID(name))
		add(owner, rdf.LocalName(triple.Predicate.Value), reference)
		// The relationship's end is the element it names, resolved or not: its target unless it is
		// the source a keyword-first member names.
		role, relates := unresolvedEndRole(graph, triple)
		if !relates {
			role = pTarget
		}
		if end := (rdf.Triple{Subject: owner, Predicate: triple.Predicate}); !graph.HasProperty(owner, rdf.SysML+role) && !restated[end] {
			// Every element the end names is one, those the graph resolves beside those it names alone.
			restated[end] = true
			for _, object := range statedOrder(graph, owner, triple.Predicate.Value) {
				if !object.IsIRI() {
					object = rdf.ReferenceIRI(owner, identity.UnresolvedElementID(object.Value))
				}
				add(owner, role, object)
				if !graph.HasProperty(owner, rdf.SysML+pRelatedElement) {
					if related[owner] == nil {
						related[owner], relating = map[string][]rdf.Term{}, append(relating, owner)
					}
					related[owner][role] = append(related[owner][role], object)
				}
			}
		}
		if minted[owner] == nil {
			minted[owner] = map[string]bool{}
		}
		if minted[owner][name] {
			continue
		}
		minted[owner][name] = true
		// The relationship's id need not be a uuid, so the carrier's ids derive under the space it names,
		// one carrier for each name the relationship states.
		space, key := identity.NamespaceOf(id), "unresolved-reference"
		if at := slices.Index(carried[owner], name); at > 0 {
			key += "-" + strconv.Itoa(at)
		}
		text := rdf.ReferenceIRI(owner, identity.DerivedID(space, key))
		owning := rdf.ReferenceIRI(owner, identity.DerivedID(space, key+"-membership"))
		triples = append(triples,
			rdf.Triple{Subject: text, Predicate: rdf.IRI(rdf.RDFType), Object: rdf.IRI(rdf.SysML + "TextualRepresentation")},
			rdf.Triple{Subject: owning, Predicate: rdf.IRI(rdf.RDFType), Object: rdf.IRI(rdf.SysML + mOwningMembership)})
		// Each states what a membership and its member do, so the schema asks nothing more of them.
		for _, element := range []rdf.Term{text, owning} {
			add(element, pElementID, rdf.String(rdf.LocalName(element.Value)))
			if graph.HasProperty(owner, rdf.SysML+pIsImpliedIncluded) {
				add(element, pIsImpliedIncluded, rdf.Bool(false))
			}
		}
		add(text, "language", rdf.String(unresolvedReferenceLanguage))
		add(text, "body", rdf.String(name))
		add(text, "representedElement", owner)
		add(text, pAnnotatedElement, owner)
		add(text, pOwningRelationship, owning)
		add(owning, pIsImplied, rdf.Bool(false))
		add(owning, pOwningRelatedElement, owner)
		add(owning, pMembershipOwningNamespace, owner)
		add(owning, pOwnedRelatedElement, text)
		add(owning, pMemberElement, text)
		add(owning, pSource, owner)
		add(owning, pTarget, text)
		add(owner, "ownedRelationship", owning)
	}
	for _, owner := range relating {
		for _, role := range []string{pSource, pTarget} {
			for _, object := range related[owner][role] {
				add(owner, pRelatedElement, object)
			}
		}
	}
	return rdf.NewGraphOf(triples, graph.Prefixes)
}
