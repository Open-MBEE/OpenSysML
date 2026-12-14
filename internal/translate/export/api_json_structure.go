package export

import (
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/metamodel"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// apiJSONGraphAspectPrefix starts the aspect that names a subject by its position in the graph.
const apiJSONGraphAspectPrefix = "graph:"

type apiJSONGraphStructure struct {
	graph                       *rdf.Graph
	index                       *apiJSONGraphIndex
	elements                    []metamodel.Element
	byID                        map[string][]int
	ownedRelationshipsByEnd     [][]rdf.Term
	owningRelationshipByOwned   [][]rdf.Term
	owningMembershipByMember    [][]rdf.Term
	owningRelatedByRelationship [][]rdf.Term
	metaclassByPosition         []apiJSONMetaclass
	ownedRelationshipsCache     []*apiJSONOwnedRelationships
	annotationsOnce             sync.Once
	annotationsByAnnotated      map[int][]metamodel.Element
	annotationsByLibrary        map[*symbols.Symbol][]metamodel.Element
	annotationsOutside          bool
	annotationsComplete         bool
	featuringsOnce              sync.Once
	featuringsByFeature         map[int][]metamodel.Element
	featuringsOutside           bool
	featuringsComplete          bool
	catalogOnce                 sync.Once
	catalog                     *identity.Catalog
}

// apiJSONOwnedRelationships memoizes an element's owned relationships, which
// every owned collection the evaluator derives starts from.
type apiJSONOwnedRelationships struct {
	relationships []metamodel.Element
	ok            bool
}

// libraryCatalog is the catalog of normative library ids, built once per structure.
func (s *apiJSONGraphStructure) libraryCatalog() *identity.Catalog {
	s.catalogOnce.Do(func() {
		s.catalog = identity.LibraryCatalogWithOpenSysML(libs.SharedBase())
	})
	return s.catalog
}

// Annotations lists the Annotation relationships whose annotatedElement is element, in
// graph order; nothing is answered when an annotation's annotated element is not placed.
func (s *apiJSONGraphStructure) Annotations(element metamodel.Element) ([]metamodel.Element, bool) {
	position, placed := s.position(element)
	if !placed && element.Symbol == nil {
		return nil, false
	}
	s.annotationsOnce.Do(s.indexAnnotations)
	if !s.annotationsComplete {
		return nil, false
	}
	if !placed {
		// A library element the evaluator reached through the library, not the graph.
		return s.annotationsByLibrary[element.Symbol], !s.annotationsOutside
	}
	if s.annotationsOutside && LibraryReference(s.graph, s.index.subjects[position]) {
		return nil, false
	}
	return s.annotationsByAnnotated[position], true
}

func (s *apiJSONGraphStructure) indexAnnotations() {
	s.annotationsByAnnotated = make(map[int][]metamodel.Element)
	s.annotationsByLibrary = make(map[*symbols.Symbol][]metamodel.Element)
	for _, subject := range s.index.subjects {
		class, ok := s.metaclass(subject)
		if !ok || !s.Specializes(class, "Annotation") {
			continue
		}
		annotation, ok := s.element(subject)
		if !ok {
			return
		}
		for _, object := range s.graph.ObjectsView(subject, apiJSONSysMLPredicate("annotatedElement")) {
			if object.IsLiteral() {
				// A name the graph does not resolve is no element of the graph, so the
				// annotation is about an element outside it.
				s.annotationsOutside = true
				continue
			}
			target, ok := s.element(object)
			if !ok {
				return
			}
			position, ok := s.position(target)
			if !ok {
				return
			}
			s.annotationsByAnnotated[position] = append(s.annotationsByAnnotated[position], annotation)
			if symbol, ok := s.LibrarySymbol(target); ok {
				s.annotationsByLibrary[symbol] = append(s.annotationsByLibrary[symbol], annotation)
			}
		}
	}
	s.annotationsComplete = true
}

// StandaloneTypeFeaturings lists the TypeFeaturing relationships that feature element without
// being owned by it, in graph order; nothing is answered when a featured feature is not placed.
func (s *apiJSONGraphStructure) StandaloneTypeFeaturings(element metamodel.Element) ([]metamodel.Element, bool) {
	position, placed := s.position(element)
	s.featuringsOnce.Do(s.indexStandaloneTypeFeaturings)
	if !s.featuringsComplete {
		return nil, false
	}
	if !placed {
		// A library element reached through the library: a declaration naming one by a name
		// the graph does not resolve may feature it.
		return nil, !s.featuringsOutside
	}
	return s.featuringsByFeature[position], true
}

func (s *apiJSONGraphStructure) indexStandaloneTypeFeaturings() {
	s.featuringsByFeature = make(map[int][]metamodel.Element)
	for _, subject := range s.index.subjects {
		class, ok := s.metaclass(subject)
		if !ok || !s.Specializes(class, "TypeFeaturing") {
			continue
		}
		featuring, ok := s.element(subject)
		if !ok {
			return
		}
		owners := s.graph.ObjectsView(subject, apiJSONSysMLPredicate("owningFeatureOfType"))
		for _, object := range s.graph.ObjectsView(subject, apiJSONSysMLPredicate("featureOfType")) {
			if object.IsLiteral() {
				// A name the graph does not resolve is a feature outside it.
				s.featuringsOutside = true
				continue
			}
			if slices.Contains(owners, object) {
				continue
			}
			feature, ok := s.element(object)
			if !ok {
				// A feature another document declares is not written, so only an element
				// outside the graph can be the one featured.
				s.featuringsOutside = true
				continue
			}
			position, ok := s.position(feature)
			if !ok {
				return
			}
			s.featuringsByFeature[position] = append(s.featuringsByFeature[position], featuring)
		}
	}
	s.featuringsComplete = true
}

// LibraryMember is the library symbol whose membership a library reference names: the member
// an owning membership owns, or the alias a Membership is.
func (s *apiJSONGraphStructure) LibraryMember(membership metamodel.Element) (*symbols.Symbol, bool) {
	subject, ok := s.subject(membership)
	if !ok || !LibraryReference(s.graph, subject) {
		return nil, false
	}
	id, ok := rdf.SubjectID(subject)
	if !ok {
		return nil, false
	}
	if library, ok := s.libraryCatalog().OwningMembership(id); ok && library != nil && library.Symbol != nil {
		return library.Symbol, true
	}
	// An alias is the Membership itself, which an import of it imports (KerML 8.2.3.5).
	if alias, ok := sharedLibraryIndex().anonymous.AliasMembership(id); ok {
		return alias.Symbol, true
	}
	return nil, false
}

// LibrarySymbol resolves a library reference the graph states by id to the library symbol.
func (s *apiJSONGraphStructure) LibrarySymbol(element metamodel.Element) (*symbols.Symbol, bool) {
	subject, ok := s.subject(element)
	if !ok || !LibraryReference(s.graph, subject) {
		return nil, false
	}
	id, ok := rdf.SubjectID(subject)
	if !ok {
		return nil, false
	}
	library, ok := s.libraryCatalog().Element(id)
	if !ok || library == nil || library.Symbol == nil {
		return nil, false
	}
	return library.Symbol, true
}

type apiJSONEvaluation struct {
	structure *apiJSONGraphStructure
	evaluator *metamodel.Evaluator
	model     *semantics.Model
}

func newAPIJSONEvaluation(graph *rdf.Graph) *apiJSONEvaluation {
	return newAPIJSONEvaluationWithIndex(newAPIJSONWriteIndex(graph))
}

func newAPIJSONEvaluationWithIndex(index *apiJSONGraphIndex) *apiJSONEvaluation {
	structure := newAPIJSONGraphStructure(index)
	resolver := resolve.New(libs.SharedBase())
	model := semantics.NewModel(resolver)
	if includesImplied(index.graph) {
		// The library features the graph only names are then typed through what their kinds imply too.
		model.IncludeImpliedRelationships()
	}
	return &apiJSONEvaluation{
		structure: structure,
		evaluator: metamodel.New(resolver, model, metamodel.Options{Structure: structure}),
		model:     model,
	}
}

func apiJSONEvaluationGraph(graph *rdf.Graph) *rdf.Graph {
	if graph == nil {
		return nil
	}
	catalog := identity.LibraryCatalogWithOpenSysML(libs.SharedBase())
	subjects := make(map[string]bool, len(graph.SubjectsView()))
	for _, subject := range graph.SubjectsView() {
		subjects[subject.Value] = true
	}
	libraryReferences := make(map[string]*identity.LibraryElement)
	for _, triple := range graph.Triples() {
		if !triple.Object.IsIRI() || subjects[triple.Object.Value] {
			continue
		}
		id, ok := rdf.SubjectID(triple.Object)
		if !ok {
			continue
		}
		library, ok := catalog.Element(id)
		if !ok || library.Symbol == nil {
			continue
		}
		libraryReferences[triple.Object.Value] = library
	}
	if len(libraryReferences) == 0 {
		return graph
	}
	additions := make([]rdf.Triple, 0, len(libraryReferences)*5)
	add := func(subject, predicate, object rdf.Term) {
		additions = append(additions, rdf.Triple{Subject: subject, Predicate: predicate, Object: object})
	}
	for subjectValue, library := range libraryReferences {
		subject := rdf.IRI(subjectValue)
		id, ok := rdf.SubjectID(subject)
		if !ok {
			continue
		}
		metaclass := declaredMetaclass(library.Symbol.Decl, kermlSymbol(library.Symbol))
		if metaclass == "" {
			continue
		}
		add(subject, rdf.IRI(rdf.RDFType), rdf.SysMLTerm(metaclass))
		add(subject, rdf.SysMLTerm("elementId"), rdf.String(id))
		add(subject, rdf.SysMLTerm("isLibraryElement"), rdf.Bool(true))
		if library.Symbol.Named() {
			add(subject, rdf.SysMLTerm("declaredName"), rdf.String(library.Symbol.Name))
		}
		if library.FQN != "" {
			stateAddress(add, subject, library.FQN)
		}
	}
	triples := make([]rdf.Triple, 0, graph.Len()+len(additions))
	triples = append(triples, graph.Triples()...)
	triples = append(triples, additions...)
	return rdf.NewGraphOfWithIndexOverlay(triples, graph.Prefixes, graph, additions)
}

func newAPIJSONGraphStructure(index *apiJSONGraphIndex) *apiJSONGraphStructure {
	s := &apiJSONGraphStructure{
		graph: index.graph,
		index: index,
		byID:  make(map[string][]int),
	}
	graph := index.graph
	if graph == nil {
		return s
	}
	subjects := index.subjects
	for _, subject := range subjects {
		typ := graph.Type(subject)
		if _, ok := index.metaclasses[typ]; !ok {
			class, ok := s.typeMetaclass(typ)
			index.metaclasses[typ] = apiJSONMetaclass{class, ok}
		}
	}
	s.elements = make([]metamodel.Element, len(subjects))
	s.metaclassByPosition = make([]apiJSONMetaclass, len(subjects))
	s.ownedRelationshipsCache = make([]*apiJSONOwnedRelationships, len(subjects))
	s.ownedRelationshipsByEnd = make([][]rdf.Term, len(subjects))
	s.owningRelationshipByOwned = make([][]rdf.Term, len(subjects))
	s.owningMembershipByMember = make([][]rdf.Term, len(subjects))
	s.owningRelatedByRelationship = make([][]rdf.Term, len(subjects))
	for position, subject := range subjects {
		s.placeElement(position, subject)
	}
	for _, subject := range subjects {
		s.indexOwnership(subject)
	}
	return s
}

// placeElement makes the element at position stand for subject and files the
// position under the subject's id.
func (s *apiJSONGraphStructure) placeElement(position int, subject rdf.Term) {
	class, ok := s.metaclass(subject)
	s.metaclassByPosition[position] = apiJSONMetaclass{class, ok}
	if ok {
		aspect := apiJSONGraphAspectPrefix + strconv.Itoa(position)
		element := metamodel.Element{Aspect: aspect}
		if ontology.IsAncestorOrSelf(class, "Membership") {
			element = metamodel.MembershipElement(metamodel.Membership{Aspect: aspect})
		}
		s.elements[position] = element
	}
	if id, ok := rdf.SubjectID(subject); ok {
		s.byID[id] = append(s.byID[id], position)
	}
}

// indexOwnership files subject under its related elements: a relationship under
// its ends, a membership under its member and namespace, and under owned relationships.
func (s *apiJSONGraphStructure) indexOwnership(subject rdf.Term) {
	if _, ok := s.element(subject); !ok {
		return
	}
	graph := s.graph
	class, _ := s.metaclass(subject)
	if ontology.IsAncestorOrSelf(class, "Relationship") {
		for _, owner := range graph.ObjectsView(subject, rdf.SysML+"owningRelatedElement") {
			s.appendSubjectRelated(&s.ownedRelationshipsByEnd, owner, subject)
		}
		for _, member := range graph.ObjectsView(subject, rdf.SysML+"ownedRelatedElement") {
			s.appendSubjectRelated(&s.owningRelationshipByOwned, member, subject)
		}
	}
	if ontology.IsAncestorOrSelf(class, "Membership") {
		property, declared := ontology.PropertyOf(class, "memberElement")
		if declared && !property.Derived {
			for _, member := range graph.ObjectsView(subject, rdf.SysML+"memberElement") {
				s.appendSubjectRelated(&s.owningMembershipByMember, member, subject)
			}
		}
		for _, namespace := range graph.ObjectsView(subject, rdf.SysML+"membershipOwningNamespace") {
			s.appendSubjectRelated(&s.ownedRelationshipsByEnd, namespace, subject)
			s.appendSubjectRelated(&s.owningRelatedByRelationship, subject, namespace)
		}
	}
	for _, relationship := range graph.ObjectsView(subject, rdf.SysML+"ownedRelationship") {
		s.appendSubjectRelated(&s.owningRelatedByRelationship, relationship, subject)
	}
}

func (s *apiJSONGraphStructure) appendSubjectRelated(index *[][]rdf.Term, subject, related rdf.Term) {
	position, ok := s.index.slots[subject.Value]
	if ok {
		(*index)[position] = append((*index)[position], related)
	}
}

func (s *apiJSONGraphStructure) metaclass(subject rdf.Term) (string, bool) {
	if s.graph == nil {
		return "", false
	}
	typ := s.graph.Type(subject)
	if cached, ok := s.index.metaclasses[typ]; ok {
		return cached.class, cached.ok
	}
	return s.typeMetaclass(typ)
}

func (s *apiJSONGraphStructure) typeMetaclass(typ string) (string, bool) {
	if typ == "" {
		return "", false
	}
	if class := apiJSONOwnedAbsenceMetaclassInGraph(s.graph, typ); class != "" {
		return class, true
	}
	if strings.HasPrefix(typ, rdf.OpenSysML) && rdf.LocalName(typ) != mNote {
		// A note is a node of the element whose lines hold it, not an element.
		return metamodel.ExtensionMetaclassPrefix + strings.TrimPrefix(typ, rdf.OpenSysML), true
	}
	return "", false
}

func (s *apiJSONGraphStructure) subject(element metamodel.Element) (rdf.Term, bool) {
	position, ok := s.position(element)
	if !ok {
		return rdf.Term{}, false
	}
	return s.index.subjects[position], true
}

// position is the graph position an element's aspect names, when the element
// placed there is this one.
func (s *apiJSONGraphStructure) position(element metamodel.Element) (int, bool) {
	aspect := element.Aspect
	if element.IsMembership {
		aspect = element.Membership.Aspect
	}
	if !strings.HasPrefix(aspect, apiJSONGraphAspectPrefix) {
		return 0, false
	}
	position, err := strconv.Atoi(strings.TrimPrefix(aspect, apiJSONGraphAspectPrefix))
	if err != nil || position < 0 || position >= len(s.elements) || s.elements[position].Key() != element.Key() {
		return 0, false
	}
	return position, true
}

func (s *apiJSONGraphStructure) element(subject rdf.Term) (metamodel.Element, bool) {
	position, ok := s.index.slots[subject.Value]
	if !ok {
		return metamodel.Element{}, false
	}
	element := s.elements[position]
	if element.Aspect == "" && element.Membership.Aspect == "" {
		return metamodel.Element{}, false
	}
	return element, true
}

func (s *apiJSONGraphStructure) relatedBySubject(index [][]rdf.Term, subject rdf.Term) []rdf.Term {
	position, ok := s.index.slots[subject.Value]
	if !ok {
		return nil
	}
	return index[position]
}

func (s *apiJSONGraphStructure) Metaclass(element metamodel.Element) (string, bool) {
	position, ok := s.position(element)
	if !ok {
		return "", false
	}
	cached := s.metaclassByPosition[position]
	return cached.class, cached.ok
}

func (s *apiJSONGraphStructure) DerivedName(element metamodel.Element) (string, bool) {
	subject, ok := s.subject(element)
	if !ok {
		return "", false
	}
	return s.graph.Lexical(subject, rdf.SysML+"name")
}

func (*apiJSONGraphStructure) Specializes(sub, super string) bool {
	return ontology.IsAncestorOrSelf(sub, super)
}

func (s *apiJSONGraphStructure) OwnedRelationships(element metamodel.Element) ([]metamodel.Element, bool) {
	position, ok := s.position(element)
	if !ok {
		return nil, false
	}
	if cached := s.ownedRelationshipsCache[position]; cached != nil {
		return cached.relationships, cached.ok
	}
	relationships, ok := s.computeOwnedRelationships(s.index.subjects[position])
	s.ownedRelationshipsCache[position] = &apiJSONOwnedRelationships{relationships: relationships, ok: ok}
	return relationships, ok
}

func (s *apiJSONGraphStructure) computeOwnedRelationships(subject rdf.Term) ([]metamodel.Element, bool) {
	if LibraryReference(s.graph, subject) {
		return nil, false
	}
	terms := append([]rdf.Term(nil), s.graph.ObjectsView(subject, rdf.SysML+"ownedRelationship")...)
	terms = append(terms, s.relatedBySubject(s.ownedRelationshipsByEnd, subject)...)
	if len(terms) == 0 {
		class, known := s.metaclass(subject)
		definition, declared := ontology.PropertyOf(class, "ownedRelationship")
		_, annotated := s.graph.Object(subject, rdf.AnnotationJSON+"ownedRelationship")
		if (!known || !declared || definition.Derived) && !annotated {
			return nil, false
		}
	}
	seen := make(map[string]bool, len(terms))
	relationships := make([]metamodel.Element, 0, len(terms))
	for _, term := range terms {
		if seen[term.Value] {
			continue
		}
		seen[term.Value] = true
		relationship, ok := s.element(term)
		if !ok {
			return nil, false
		}
		relationships = append(relationships, relationship)
	}
	return relationships, true
}

func (s *apiJSONGraphStructure) OwningRelationship(element metamodel.Element) (metamodel.Element, bool, bool) {
	subject, ok := s.subject(element)
	if !ok || LibraryReference(s.graph, subject) {
		return metamodel.Element{}, false, false
	}
	if relationship, present, known := s.relatedOne(subject, "owningRelationship"); !known || present {
		return relationship, present, known
	}
	relationships := s.relatedBySubject(s.owningRelationshipByOwned, subject)
	if len(relationships) == 0 {
		relationships = s.relatedBySubject(s.owningMembershipByMember, subject)
	}
	if len(relationships) == 0 {
		return metamodel.Element{}, false, true
	}
	if len(relationships) != 1 {
		return metamodel.Element{}, false, false
	}
	relationship, ok := s.element(relationships[0])
	return relationship, ok, ok
}

func (s *apiJSONGraphStructure) OwnedRelatedElements(element metamodel.Element) ([]metamodel.Element, bool) {
	subject, ok := s.subject(element)
	if !ok || LibraryReference(s.graph, subject) {
		return nil, false
	}
	related, known := s.related(subject, "ownedRelatedElement")
	if !known || len(related) > 0 {
		return related, known
	}
	class, _ := s.metaclass(subject)
	if !ontology.IsAncestorOrSelf(class, "OwningMembership") {
		return related, true
	}
	related, known = s.related(subject, "memberElement")
	if known && len(related) > 0 {
		return related, true
	}
	return s.related(subject, "ownedMemberElement")
}

func (s *apiJSONGraphStructure) OwningRelatedElement(element metamodel.Element) (metamodel.Element, bool, bool) {
	subject, ok := s.subject(element)
	if !ok || LibraryReference(s.graph, subject) {
		return metamodel.Element{}, false, false
	}
	if related, present, known := s.relatedOne(subject, "owningRelatedElement"); !known || present {
		return related, present, known
	}
	class, _ := s.metaclass(subject)
	property := ""
	switch {
	case ontology.IsAncestorOrSelf(class, "Membership"):
		property = "membershipOwningNamespace"
	case class == "FeatureChaining":
		property = "owner"
	case class == "Annotation":
		property = "annotatedElement"
	}
	if property != "" {
		if related, present, known := s.relatedOne(subject, property); !known || present {
			return related, present, known
		}
	}
	owners := s.relatedBySubject(s.owningRelatedByRelationship, subject)
	if len(owners) == 0 {
		return metamodel.Element{}, false, true
	}
	if len(owners) != 1 {
		return metamodel.Element{}, false, false
	}
	owner, ok := s.element(owners[0])
	return owner, ok, ok
}

func (s *apiJSONGraphStructure) RelatedElements(element metamodel.Element, property string) ([]metamodel.Element, bool) {
	subject, ok := s.subject(element)
	if !ok || LibraryReference(s.graph, subject) {
		return nil, false
	}
	class, ok := s.metaclass(subject)
	if !ok || strings.HasPrefix(class, metamodel.ExtensionMetaclassPrefix) {
		return nil, false
	}
	definition, ok := ontology.PropertyOf(class, property)
	if !ok || definition.Kind != ontology.ObjectProperty {
		return nil, false
	}
	return s.related(subject, property)
}

func (s *apiJSONGraphStructure) related(subject rdf.Term, property string) ([]metamodel.Element, bool) {
	if annotation, ok := s.graph.Object(subject, rdf.AnnotationJSON+property); ok {
		if !annotation.IsLiteral() {
			return nil, false
		}
		members, err := rdf.ParseCollectionJSON(annotation.Value)
		if err != nil {
			return nil, false
		}
		values := make([]metamodel.Element, 0, len(members))
		for _, member := range members {
			if member.ID == "" {
				return nil, false
			}
			targets := s.byID[member.ID]
			if len(targets) != 1 {
				ref := rdf.ReferenceIRI(subject, member.ID)
				if element, ok := s.element(ref); ok {
					values = append(values, element)
					continue
				}
				return nil, false
			}
			element, ok := s.element(s.index.subjects[targets[0]])
			if !ok {
				return nil, false
			}
			values = append(values, element)
		}
		return values, true
	}
	objects := s.graph.ObjectsView(subject, apiJSONSysMLPredicate(property))
	values := make([]metamodel.Element, 0, len(objects))
	for _, object := range objects {
		if s.namedAlone(subject, object) {
			continue
		}
		element, ok := s.element(object)
		if !ok {
			return nil, false
		}
		values = append(values, element)
	}
	return values, true
}

func (s *apiJSONGraphStructure) relatedOne(subject rdf.Term, property string) (metamodel.Element, bool, bool) {
	objects := s.graph.ObjectsView(subject, apiJSONSysMLPredicate(property))
	if len(objects) == 0 {
		return metamodel.Element{}, false, true
	}
	if len(objects) != 1 {
		return metamodel.Element{}, false, false
	}
	element, ok := s.element(objects[0])
	return element, ok, ok
}

func (s *apiJSONGraphStructure) Attribute(element metamodel.Element, property string) (metamodel.Value, bool) {
	subject, ok := s.subject(element)
	if !ok {
		return metamodel.Value{}, false
	}
	class, ok := s.metaclass(subject)
	if !ok || strings.HasPrefix(class, metamodel.ExtensionMetaclassPrefix) {
		return metamodel.Value{}, false
	}
	graphProperty := apiJSONGraphAttributeName(property)
	definition, ok := ontology.PropertyOf(class, graphProperty)
	if !ok || definition.Kind != ontology.DatatypeProperty {
		return metamodel.Value{}, false
	}
	objects := s.graph.ObjectsView(subject, apiJSONSysMLPredicate(graphProperty))
	if len(objects) == 0 {
		if definition.HasDefault && !definition.Many {
			return apiJSONGraphAttributeDefault(definition), true
		}
		if definition.Lower > 0 {
			return metamodel.Value{}, false
		}
		if definition.Many {
			return metamodel.Value{Kind: metamodel.SequenceValue, Values: []metamodel.Value{}, Success: true}, true
		}
		return metamodel.Value{Kind: metamodel.NullValue, Success: true}, true
	}
	if len(objects) == 1 {
		return apiJSONGraphAttributeValue(objects[0])
	}
	values := make([]metamodel.Value, 0, len(objects))
	for _, object := range objects {
		value, ok := apiJSONGraphAttributeValue(object)
		if !ok {
			return metamodel.Value{}, false
		}
		values = append(values, value)
	}
	return metamodel.Value{Kind: metamodel.SequenceValue, Values: values, Success: true}, true
}

// apiJSONGraphAttributeDefault is the metamodel default an unstated attribute
// takes (KerML 8.3.2.4.3 Membership::visibility = public, Import = private).
func apiJSONGraphAttributeDefault(definition ontology.Property) metamodel.Value {
	if definition.Range == rdf.XSD+"boolean" {
		return metamodel.Value{Kind: metamodel.BooleanValue, Boolean: definition.Default == "true", Success: true}
	}
	return metamodel.Value{Kind: metamodel.StringValue, String: definition.Default, Success: true}
}

func apiJSONGraphAttributeValue(object rdf.Term) (metamodel.Value, bool) {
	if object.Kind() == rdf.TermIRI {
		return metamodel.Value{}, false
	}
	switch object.Datatype() {
	case rdf.XSD + "boolean":
		return metamodel.Value{Kind: metamodel.BooleanValue, Boolean: object.Value == "true" || object.Value == "1", Success: true}, true
	case rdf.XSD + "integer", rdf.XSD + "int", rdf.XSD + "long", rdf.XSD + "short", rdf.XSD + "byte":
		value, err := strconv.ParseInt(object.Value, 10, 64)
		if err != nil {
			return metamodel.Value{}, false
		}
		return metamodel.Value{Kind: metamodel.IntegerValue, Integer: value, Success: true}, true
	case rdf.XSD + "double", rdf.XSD + "float", rdf.XSD + "decimal":
		value, err := strconv.ParseFloat(object.Value, 64)
		if err != nil {
			return metamodel.Value{}, false
		}
		return metamodel.Value{Kind: metamodel.RealValue, Real: value, Success: true}, true
	default:
		return metamodel.Value{Kind: metamodel.StringValue, String: object.Value, Success: true}, true
	}
}

// apiJSONSysMLPredicates maps each ontology property name to its graph
// predicate, so a structure read does not build the IRI per call.
var apiJSONSysMLPredicates = sync.OnceValue(func() map[string]string {
	predicates := make(map[string]string)
	for _, property := range ontology.Properties() {
		predicates[property.Name] = rdf.SysML + property.Name
	}
	return predicates
})

func apiJSONSysMLPredicate(name string) string {
	if predicate, ok := apiJSONSysMLPredicates()[name]; ok {
		return predicate
	}
	return rdf.SysML + name
}

func (s *apiJSONGraphStructure) StatedAttribute(element metamodel.Element, property string) (metamodel.Value, bool) {
	subject, ok := s.subject(element)
	if !ok || !s.graph.HasProperty(subject, apiJSONSysMLPredicate(apiJSONGraphAttributeName(property))) {
		return metamodel.Value{}, false
	}
	return s.Attribute(element, property)
}

func apiJSONGraphAttributeName(property string) string {
	switch property {
	case "name":
		return "declaredName"
	case "shortName":
		return "declaredShortName"
	default:
		return property
	}
}

func (s *apiJSONGraphStructure) StatedRelatedElements(element metamodel.Element, property string) ([]metamodel.Element, bool) {
	subject, ok := s.subject(element)
	if !ok {
		return nil, false
	}
	class, ok := s.metaclass(subject)
	if !ok || strings.HasPrefix(class, metamodel.ExtensionMetaclassPrefix) {
		return nil, false
	}
	definition, ok := ontology.PropertyOf(class, property)
	if !ok || definition.Kind != ontology.ObjectProperty || definition.Derived {
		return nil, false
	}
	if !s.graph.HasProperty(subject, apiJSONSysMLPredicate(property)) {
		return nil, false
	}
	return s.related(subject, property)
}

func (s *apiJSONGraphStructure) HasStatedRelatedElement(element metamodel.Element, property string) bool {
	subject, ok := s.subject(element)
	if !ok {
		return false
	}
	class, ok := s.metaclass(subject)
	if !ok || strings.HasPrefix(class, metamodel.ExtensionMetaclassPrefix) {
		return false
	}
	definition, ok := ontology.PropertyOf(class, property)
	return ok && definition.Kind == ontology.ObjectProperty && !definition.Derived &&
		slices.ContainsFunc(s.graph.ObjectsView(subject, apiJSONSysMLPredicate(property)), func(object rdf.Term) bool {
			return !s.namedAlone(subject, object)
		})
}

func (s *apiJSONGraphStructure) HasUnresolvedRelatedElement(element metamodel.Element, property string) bool {
	subject, ok := s.subject(element)
	if !ok {
		return false
	}
	class, _ := s.metaclass(subject)
	// The conversion writes a specialization's name it could not resolve as a literal in the element's place.
	named := ontology.IsAncestorOrSelf(class, "Specialization")
	for _, object := range s.graph.ObjectsView(subject, apiJSONSysMLPredicate(property)) {
		if !object.IsIRI() {
			if named {
				return true
			}
			continue
		}
		if s.namedAlone(subject, object) {
			continue
		}
		if _, ok := s.element(object); !ok {
			return true
		}
	}
	return false
}

// namedAlone reports a reference the interchange form minted for a name subject states alone,
// which names no element to resolve: the derivations leave it out as they do the name.
func (s *apiJSONGraphStructure) namedAlone(subject, object rdf.Term) bool {
	for _, membership := range s.graph.ObjectsView(subject, apiJSONSysMLPredicate("ownedRelationship")) {
		for _, text := range s.graph.ObjectsView(membership, apiJSONSysMLPredicate(pOwnedRelatedElement)) {
			language, _ := s.graph.Lexical(text, rdf.SysML+"language")
			body, _ := s.graph.Lexical(text, rdf.SysML+"body")
			if language == unresolvedReferenceLanguage &&
				object == rdf.ReferenceIRI(subject, identity.UnresolvedElementID(body)) {
				return true
			}
		}
	}
	return false
}

// ElementIdentity is a graph subject's id, or the normative id of a library element the semantic
// model supplies, so a member the graph references and the same member inherited count once.
func (s *apiJSONGraphStructure) ElementIdentity(element metamodel.Element) (string, bool) {
	if subject, ok := s.subject(element); ok {
		return rdf.SubjectID(subject)
	}
	if element.IsMembership || element.Symbol == nil {
		return "", false
	}
	library, ok := s.libraryCatalog().ElementForSymbol(element.Symbol)
	if !ok || library == nil || library.ID == "" {
		return "", false
	}
	return library.ID, true
}

func (s *apiJSONGraphStructure) QualifiedName(element metamodel.Element) (string, bool) {
	subject, ok := s.subject(element)
	if !ok || !LibraryReference(s.graph, subject) {
		return "", false
	}
	address, ok := addressOf(s.graph, subject)
	// Element::qualifiedName spells each segment as an escapedName (KerML 8.3.2.1.2).
	return naming.Escaped(address), ok
}
