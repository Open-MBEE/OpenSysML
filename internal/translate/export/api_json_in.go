package export

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

// ReadAPIJSON parses the SysML v2 API's element form — a JSON array of element
// objects, or a single element object — into the same graph ParseTurtle yields:
// the "@type" and "@id" of each object and each metamodel key in document
// order. It is the inverse of WriteAPIJSON, so a graph it builds writes the
// same elements back; the unnamed root Namespace a document wraps its
// top-level elements in is dropped, as the Turtle form does not carry it.
func ReadAPIJSON(data []byte) (*rdf.Graph, error) {
	return ReadAPIJSONWithLibrary(data, nil)
}

// ReadAPIJSONWithLibrary resolves references in the supplied library snapshot.
func ReadAPIJSONWithLibrary(data []byte, library *Library) (*rdf.Graph, error) {
	var references []APIJSONLibraryReference
	expanded, err := expandAPIJSONCompact(data, &references)
	if err != nil {
		return nil, err
	}
	data = expanded
	plan, err := apiJSONExpressionIDs(data, library)
	if err != nil {
		return nil, err
	}
	// The graph is rebuilt below: the plan lets go of each stage of it, and of
	// each collection once it is written, so no stage outlives the next.
	graph := plan.graph
	plan.graph = nil
	expressions := newAPIJSONExpressionTerms(plan.expressionIDs)
	graph.RewriteTriplesUnread(func(triple *rdf.Triple) bool {
		if _, synthetic := plan.syntheticRootIndexes[*triple]; synthetic {
			return false
		}
		triple.Subject = expressions.of(triple.Subject)
		triple.Object = expressions.of(triple.Object)
		return true
	})
	graph = apiJSONGraphWithQualifiedNames(graph, plan.objects, plan.qualifiedNames, len(plan.annotations))
	for index := range plan.annotations {
		annotation := plan.annotations[index]
		plan.annotations[index].members = nil
		annotation.subject = expressions.of(annotation.subject)
		for i := range annotation.members {
			annotation.members[i] = expressions.of(annotation.members[i])
		}
		text, err := rdf.CollectionJSON(annotation.subject, annotation.members)
		if err != nil {
			return nil, err
		}
		graph.Add(annotation.subject, rdf.AnnotationJSONTerm(annotation.key), rdf.String(text))
	}
	if len(plan.expressionIDs) > 0 {
		graph.Prefixes[rdf.ExpressionPrefix] = rdf.Expression
	}
	if err := addAPIJSONLibraryReferences(graph, references, library); err != nil {
		return nil, err
	}
	addReferencedLibraryStubs(graph, plan.completedReferences, library)
	return withoutRootNamespace(graph), nil
}

// apiJSONExpressionTerms names the expression nodes of a document by their
// expression IRIs, each IRI built once however often the node is referenced.
type apiJSONExpressionTerms struct {
	ids   map[string]bool
	terms map[string]rdf.Term
}

func newAPIJSONExpressionTerms(ids map[string]bool) *apiJSONExpressionTerms {
	return &apiJSONExpressionTerms{ids: ids, terms: make(map[string]rdf.Term, len(ids))}
}

// of is term, or the expression IRI of the node it references.
func (expressions *apiJSONExpressionTerms) of(term rdf.Term) rdf.Term {
	id, ok := rdf.SubjectID(term)
	if !ok || !expressions.ids[id] {
		return term
	}
	expression, ok := expressions.terms[id]
	if !ok {
		expression = rdf.IRI(rdf.Expression + id)
		expressions.terms[id] = expression
	}
	return expression
}

type apiJSONQualifiedNamePosition struct {
	subject   rdf.Term
	predicate string
}

func apiJSONGraphWithQualifiedNames(
	graph *rdf.Graph,
	objects []apiJSONElementData,
	names map[string]string,
	more int,
) *rdf.Graph {
	if len(names) == 0 {
		return graph
	}
	before := make(map[apiJSONQualifiedNamePosition]string)
	after := make(map[apiJSONQualifiedNamePosition]string)
	afterType := make(map[rdf.Term]string)
	for _, object := range objects {
		name := names[object.id]
		if name == "" {
			continue
		}
		subject := rdf.ReferenceIRI(rdf.Term{}, object.id)
		if hasAddress(graph, subject) {
			continue
		}
		if qualifiedNameIndex := slices.Index(object.mappingPropertyOrder, "qualifiedName"); qualifiedNameIndex >= 0 {
			positioned := false
			for i := qualifiedNameIndex + 1; i < len(object.mappingPropertyOrder); i++ {
				predicate, ok := apiJSONQualifiedNameMemberPredicate(object.mappingPropertyOrder[i])
				if ok && graph.HasProperty(subject, predicate) {
					before[apiJSONQualifiedNamePosition{subject, predicate}] = name
					positioned = true
					break
				}
			}
			if !positioned {
				for i := qualifiedNameIndex - 1; i >= 0; i-- {
					predicate, ok := apiJSONQualifiedNameMemberPredicate(object.mappingPropertyOrder[i])
					if ok && graph.HasProperty(subject, predicate) {
						after[apiJSONQualifiedNamePosition{subject, predicate}] = name
						positioned = true
						break
					}
				}
			}
			if !positioned {
				afterType[subject] = name
			}
			continue
		}
		qualifiedNameIndex := -1
		for i, key := range object.keys {
			if key == apiJSONMappingQualifiedNameKey {
				qualifiedNameIndex = i
				break
			}
			if qualifiedNameIndex < 0 && key == "qualifiedName" {
				qualifiedNameIndex = i
			}
		}
		if qualifiedNameIndex < 0 && object.typ == "ReferenceUsage" &&
			graph.HasProperty(subject, rdf.SysML+"elementId") {
			for i, key := range object.keys {
				if key == apiJSONMappingValuesKey || key == apiJSONMappingQualifiedNameKey ||
					strings.HasPrefix(key, "@") {
					continue
				}
				if key == "elementId" {
					qualifiedNameIndex = i
				}
				break
			}
		}
		if qualifiedNameIndex >= 0 {
			positioned := false
			for i := qualifiedNameIndex + 1; i < len(object.keys); i++ {
				predicate, ok := apiJSONQualifiedNameMemberPredicate(object.keys[i])
				if ok && graph.HasProperty(subject, predicate) {
					before[apiJSONQualifiedNamePosition{subject, predicate}] = name
					positioned = true
					break
				}
			}
			if !positioned {
				for i := qualifiedNameIndex - 1; i >= 0; i-- {
					predicate, ok := apiJSONQualifiedNameMemberPredicate(object.keys[i])
					if ok && graph.HasProperty(subject, predicate) {
						after[apiJSONQualifiedNamePosition{subject, predicate}] = name
						positioned = true
						break
					}
				}
			}
			if positioned {
				continue
			}
		}
		afterType[subject] = name
	}
	// The addresses are few and the graph large, so they are stated into its own
	// storage (rdf.Graph.Inserting), not into a copy of it.
	triples := graph.Triples()
	var addresses []rdf.Insertion
	stated := make(map[rdf.Triple]bool)
	at := 0
	add := func(subject, predicate, object rdf.Term) {
		triple := rdf.Triple{Subject: subject, Predicate: predicate, Object: object}
		if stated[triple] || graph.Has(triple) {
			return
		}
		stated[triple] = true
		addresses = append(addresses, rdf.Insertion{Before: at, Triple: triple})
	}
	emitted := make(map[apiJSONQualifiedNamePosition]bool)
	for i, triple := range triples {
		position := apiJSONQualifiedNamePosition{triple.Subject, triple.Predicate.Value}
		at = i
		if name, ok := before[position]; ok && !emitted[position] {
			stateAddress(add, triple.Subject, name)
			emitted[position] = true
		}
		at = i + 1
		if name, ok := afterType[triple.Subject]; ok && triple.Predicate.Value == rdf.RDFType {
			stateAddress(add, triple.Subject, name)
			delete(afterType, triple.Subject)
		}
		if name, ok := after[position]; ok &&
			(i+1 == len(triples) || triples[i+1].Subject != triple.Subject || triples[i+1].Predicate.Value != triple.Predicate.Value) {
			stateAddress(add, triple.Subject, name)
		}
	}
	return graph.Inserting(addresses, more)
}

func apiJSONQualifiedNameMemberPredicate(key string) (string, bool) {
	switch {
	case strings.HasPrefix(key, "sysx:"):
		return rdf.OpenSysML + strings.TrimPrefix(key, "sysx:"), true
	case strings.HasPrefix(key, "sysml:"):
		return rdf.SysML + strings.TrimPrefix(key, "sysml:"), true
	case strings.HasPrefix(key, "@"), strings.Contains(key, ":"):
		return "", false
	default:
		return rdf.SysML + key, true
	}
}

func expandAPIJSONCompact(data []byte, references *[]APIJSONLibraryReference) ([]byte, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return data, nil
	}
	var shape map[string]json.RawMessage
	if err := json.Unmarshal(data, &shape); err != nil {
		return data, nil
	}
	var format string
	if err := json.Unmarshal(shape["format"], &format); err != nil || format != CompactAPIJSONFormat {
		return data, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil, fmt.Errorf("cannot read the compact API element document")
	}
	document := apiJSONCompactDocument{seen: map[string]bool{}}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, fmt.Errorf("cannot read the compact API element document: %w", err)
		}
		key, ok := token.(string)
		if !ok || document.seen[key] {
			return nil, fmt.Errorf("compact API element document has an invalid or duplicate key %v", token)
		}
		document.seen[key] = true
		if err := document.readField(key, decoder, references); err != nil {
			return nil, err
		}
	}
	if _, err := decoder.Token(); err != nil {
		return nil, fmt.Errorf("cannot read compact API element document: %w", err)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, fmt.Errorf("compact API element document holds trailing JSON values")
	}
	return document.expand()
}

// apiJSONCompactDocument is a compact API element document as its fields are read.
type apiJSONCompactDocument struct {
	ids              []string
	elementCount     int
	elementIDsAreIDs bool
	referenceKeys    []string
	elements         []apiJSONObject
	seen             map[string]bool
}

// readField decodes the value of the document field key; the library
// references go to references.
func (document *apiJSONCompactDocument) readField(key string, decoder *json.Decoder, references *[]APIJSONLibraryReference) error {
	switch key {
	case "format":
		var got string
		if err := decoder.Decode(&got); err != nil || got != CompactAPIJSONFormat {
			return fmt.Errorf("compact API element document has an invalid format")
		}
	case "ids":
		if err := decoder.Decode(&document.ids); err != nil {
			return fmt.Errorf("cannot read compact API id table: %w", err)
		}
	case "elementCount":
		if err := decoder.Decode(&document.elementCount); err != nil {
			return fmt.Errorf("cannot read compact API element count: %w", err)
		}
	case "elementIdsAreIds":
		if err := decoder.Decode(&document.elementIDsAreIDs); err != nil {
			return fmt.Errorf("cannot read compact API element id marker: %w", err)
		}
	case "referenceKeys":
		if err := decoder.Decode(&document.referenceKeys); err != nil {
			return fmt.Errorf("cannot read compact API reference keys: %w", err)
		}
	case "libraryReferences":
		var err error
		*references, err = readAPIJSONLibraryReferences(decoder)
		if err != nil {
			return err
		}
	case "elements":
		var err error
		document.elements, err = apiJSONCompactElementsOf(decoder)
		if err != nil {
			return err
		}
	default:
		return fmt.Errorf("compact API element document has unknown key %q", key)
	}
	return nil
}

// apiJSONCompactElementsOf reads the array of compact element objects.
func apiJSONCompactElementsOf(decoder *json.Decoder) ([]apiJSONObject, error) {
	token, err := decoder.Token()
	if err != nil || token != json.Delim('[') {
		return nil, fmt.Errorf("compact API elements must be an array")
	}
	var elements []apiJSONObject
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil || token != json.Delim('{') {
			return nil, fmt.Errorf("compact API elements must be objects")
		}
		element, err := apiJSONCompactObjectOf(decoder)
		if err != nil {
			return nil, err
		}
		elements = append(elements, element)
	}
	if _, err := decoder.Token(); err != nil {
		return nil, fmt.Errorf("cannot read compact API element array: %w", err)
	}
	return elements, nil
}

// expand checks the document and writes its elements as the standard API
// element array, each element given its id from the id table.
func (document *apiJSONCompactDocument) expand() ([]byte, error) {
	seen, ids, elements := document.seen, document.ids, document.elements
	if !seen["format"] || !seen["ids"] || !seen["elementCount"] || !seen["referenceKeys"] || !seen["elements"] {
		return nil, fmt.Errorf("compact API element document is missing a required field")
	}
	if document.elementCount < 0 || document.elementCount != len(elements) || document.elementCount > len(ids) {
		return nil, fmt.Errorf("compact API element document has %d elements, %d element objects, and %d ids",
			document.elementCount, len(elements), len(ids))
	}
	bareReferences := make(map[string]bool, len(document.referenceKeys))
	for _, key := range document.referenceKeys {
		bareReferences[key] = true
	}
	expandedElements := make([]apiJSONObject, len(elements))
	for i, compactElement := range elements {
		for _, member := range compactElement {
			if member.key == "@id" {
				return nil, fmt.Errorf("compact element %d carries an @id instead of using the id table", i)
			}
			if document.elementIDsAreIDs && member.key == "elementId" {
				return nil, fmt.Errorf("compact element %d carries elementId with elementIdsAreIds set", i)
			}
		}
		element := make(apiJSONObject, 0, len(compactElement)+2)
		for _, member := range compactElement {
			value, err := expandAPIJSONCompactValue(member.value, bareReferences[member.key], ids)
			if err != nil {
				return nil, fmt.Errorf("compact element %d property %q: %w", i, member.key, err)
			}
			element = append(element, apiJSONMember{key: member.key, value: value})
		}
		element = append(element, apiJSONMember{key: "@id", value: ids[i]})
		if document.elementIDsAreIDs {
			element = append(element, apiJSONMember{key: "elementId", value: ids[i]})
		}
		expandedElements[i] = element
	}
	expanded, err := json.Marshal(expandedElements)
	if err != nil {
		return nil, fmt.Errorf("cannot expand the compact API element document: %w", err)
	}
	return expanded, nil
}

func apiJSONCompactObjectOf(decoder *json.Decoder) (apiJSONObject, error) {
	var object apiJSONObject
	seen := map[string]bool{}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, fmt.Errorf("cannot read compact API element: %w", err)
		}
		key, ok := token.(string)
		if !ok || seen[key] {
			return nil, fmt.Errorf("compact API element has an invalid or duplicate key %v", token)
		}
		seen[key] = true
		if key == apiJSONMappingValuesKey {
			// The overrides are written in their stated order, which a map would lose.
			if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
				return nil, fmt.Errorf("compact API property %q must be an object", key)
			}
			values, err := apiJSONCompactObjectOf(decoder)
			if err != nil {
				return nil, err
			}
			object = append(object, apiJSONMember{key: key, value: values})
			continue
		}
		var value any
		if err := decoder.Decode(&value); err != nil {
			return nil, fmt.Errorf("cannot read compact API property %q: %w", key, err)
		}
		object = append(object, apiJSONMember{key: key, value: value})
	}
	if _, err := decoder.Token(); err != nil {
		return nil, fmt.Errorf("cannot read compact API element object: %w", err)
	}
	return object, nil
}

func expandAPIJSONCompactValue(value any, bareReference bool, ids []string) (any, error) {
	switch value := value.(type) {
	case json.Number:
		if !bareReference {
			return value, nil
		}
		id, err := expandAPIJSONCompactReference(value, ids)
		if err != nil {
			return nil, err
		}
		return map[string]any{"@id": id}, nil
	case []any:
		expanded := make([]any, len(value))
		for i, member := range value {
			item, err := expandAPIJSONCompactValue(member, bareReference, ids)
			if err != nil {
				return nil, err
			}
			expanded[i] = item
		}
		return expanded, nil
	case apiJSONObject:
		expanded := make(apiJSONObject, len(value))
		for i, member := range value {
			item, err := expandAPIJSONCompactValue(member.value, false, ids)
			if err != nil {
				return nil, err
			}
			expanded[i] = apiJSONMember{key: member.key, value: item}
		}
		return expanded, nil
	case map[string]any:
		if id, ok := value["@id"].(json.Number); ok {
			if len(value) != 1 {
				return nil, fmt.Errorf("a compact API reference object holds only @id, not also %q", siblingKey(value))
			}
			expandedID, err := expandAPIJSONCompactReference(id, ids)
			if err != nil {
				return nil, err
			}
			return map[string]any{"@id": expandedID}, nil
		}
		expanded := make(map[string]any, len(value))
		for key, member := range value {
			item, err := expandAPIJSONCompactValue(member, false, ids)
			if err != nil {
				return nil, err
			}
			expanded[key] = item
		}
		return expanded, nil
	}
	return value, nil
}

func expandAPIJSONCompactReference(handle json.Number, ids []string) (string, error) {
	index, err := handle.Int64()
	if err != nil || index < 0 || index >= int64(len(ids)) {
		return "", fmt.Errorf("reference handle %q is outside the %d-entry id table", handle, len(ids))
	}
	return ids[index], nil
}

// APIJSONReadError reports a failure to parse an API element document.
type APIJSONReadError struct {
	err error
}

func (e *APIJSONReadError) Error() string {
	if e == nil || e.err == nil {
		return "cannot read the API element document"
	}
	return e.err.Error()
}

func (e *APIJSONReadError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.err
}

// apiJSONElementData is what the reader keeps of one element object: its identity
// and property keys, never the property values (apiJSONElementValues).
type apiJSONElementData struct {
	id                   string
	typ                  string
	expression           bool
	keys                 []string
	indexMember          string
	indexOwner           string
	mappingQualifiedName string
	mappingValuesOrder   []string
	mappingPropertyOrder []string
	specQualifiedName    string
	hasSpecQualifiedName bool
	toolkitForm          bool
	statedDefaults       bool
	explicitDefaults     map[string]bool
	completedProperties  map[string]bool
}

// apiJSONElementValues is one element object as it is read: what the reader
// keeps of it and the values of its properties, members[i] under keys[i].
type apiJSONElementValues struct {
	apiJSONElementData
	members       []apiJSONMember
	mappingValues map[string][]any
}

// add appends a property of the element in written order.
func (object *apiJSONElementValues) add(member apiJSONMember) {
	object.keys = append(object.keys, member.key)
	object.members = append(object.members, member)
}

// statements is how many triples the element can come to state: its type, its address,
// each value outside the completed properties and the annotation of each collection.
// A null states none, and the graph keeps this room for as long as it is held.
func (object *apiJSONElementValues) statements() int {
	count := 2
	for _, member := range object.members {
		if object.completedProperties[member.key] || member.value == nil {
			continue
		}
		if values, ok := member.value.([]any); ok {
			count += len(values)
			if len(values) >= 2 {
				count++
			}
		} else {
			count++
		}
	}
	for _, values := range object.mappingValues {
		count += len(values)
	}
	return count
}

var apiJSONInteger = regexp.MustCompile(`^-?[0-9]+$`)

type apiJSONImportPlan struct {
	graph                *rdf.Graph
	objects              []apiJSONElementData
	completedReferences  map[string]bool
	expressionIDs        map[string]bool
	qualifiedNames       map[string]string
	syntheticRootIndexes map[rdf.Triple]struct{}
	annotations          []apiJSONAnnotation
}

// apiJSONExpressionIDs classifies expression nodes and resolves mapping names
// before the imported graph is finalized.
func apiJSONExpressionIDs(data []byte, library *Library) (*apiJSONImportPlan, error) {
	var objects []apiJSONElementData
	completedReferences := map[string]bool{}
	statements := 0
	if err := apiJSONElementsOf(data, func(object *apiJSONElementValues) error {
		apiJSONCompletedReferenceIDs(completedReferences, object)
		statements += object.statements()
		objects = append(objects, object.apiJSONElementData)
		return nil
	}); err != nil {
		return nil, err
	}
	mappingNames := make(map[string]string)
	specNames := make(map[string]string)
	toolkitForm := false
	statedDefaults := apiJSONStatedDefaults(objects)
	for _, object := range objects {
		if object.mappingQualifiedName != "" {
			mappingNames[object.id] = object.mappingQualifiedName
		}
		if object.hasSpecQualifiedName {
			specNames[object.id] = object.specQualifiedName
		}
		toolkitForm = toolkitForm || (object.toolkitForm && !statedDefaults)
	}
	graph, syntheticRootIndexes, annotations, graphIndex, err := apiJSONMappingGraph(data, objects, statements, statedDefaults)
	if err != nil {
		return nil, err
	}
	mappingGraph := apiJSONEvaluationGraph(graph, library)
	mappingContext := newMappingQualifiedNameContext(mappingGraph, graphIndex)
	reconstructedNames := mappingQualifiedNamesWithContext(mappingGraph, mappingContext)
	index, err := newAPIJSONIndex(objects)
	if err != nil {
		return nil, err
	}
	index.classifyExpressions(objects, graph, mappingContext.elementSubjects, reconstructedNames, mappingNames, specNames)
	qualifiedNames := make(map[string]string, len(reconstructedNames)+len(mappingNames))
	if toolkitForm {
		qualifiedNames = make(map[string]string)
		for _, object := range objects {
			if name := mappingNames[object.id]; name != "" {
				qualifiedNames[object.id] = name
				continue
			}
			if name := specNames[object.id]; name != "" {
				qualifiedNames[object.id] = name
			}
		}
	} else {
		for _, object := range objects {
			if name := mappingNames[object.id]; name != "" {
				qualifiedNames[object.id] = name
				continue
			}
			subject := rdf.ReferenceIRI(rdf.Term{}, object.id)
			if mappingContext.qualifiedNameOwners[subject.Value].hasOwner {
				if name := reconstructedNames[object.id]; name != "" {
					qualifiedNames[object.id] = name
				}
				continue
			}
			if mappingContext.elementSubjects[subject.Value] {
				if name := specNames[object.id]; name != "" {
					qualifiedNames[object.id] = name
				}
			}
		}
	}
	return &apiJSONImportPlan{
		graph:                graph,
		objects:              objects,
		completedReferences:  completedReferences,
		expressionIDs:        index.expressionIDs,
		qualifiedNames:       qualifiedNames,
		syntheticRootIndexes: syntheticRootIndexes,
		annotations:          annotations,
	}, nil
}

// apiJSONMappingGraph reads data a second time, writing each element's triples as
// it is read into a graph sized once for the statements the first reading counted.
func apiJSONMappingGraph(data []byte, objects []apiJSONElementData, statements int, statedDefaults bool) (*rdf.Graph, map[rdf.Triple]struct{}, []apiJSONAnnotation, *apiJSONGraphIndex, error) {
	builder := rdf.NewGraphBuilder(statements)
	cache := newAPIJSONTermCache()
	var annotations []apiJSONAnnotation
	if err := apiJSONElementsOf(data, func(object *apiJSONElementValues) error {
		return apiJSONMappingObjectTriples(builder, cache, object, statedDefaults, &annotations)
	}); err != nil {
		return nil, nil, nil, nil, err
	}
	graph := builder.Build()
	graph = apiJSONGraphWithPropertyOrder(graph, objects)
	graphIndex := newAPIJSONGraphIndex(graph, nil)
	syntheticRootIndexes := apiJSONSyntheticRootIndexes(graph, graphIndex, objects)
	return graph, syntheticRootIndexes, annotations, graphIndex, nil
}

// apiJSONMappingEmitter writes one mapping element's triples: its members as
// stated, and each mappingValues override once, where the members put it.
type apiJSONMappingEmitter struct {
	builder          *rdf.GraphBuilder
	cache            *apiJSONTermCache
	annotations      *[]apiJSONAnnotation
	object           *apiJSONElementValues
	subject          rdf.Term
	typ              rdf.Term
	metaclass        string
	statedDefaults   bool
	memberProperties map[string]bool
	emitted          map[string]bool
}

// apiJSONMappingObjectTriples adds object's type and property triples to builder.
func apiJSONMappingObjectTriples(builder *rdf.GraphBuilder, cache *apiJSONTermCache, object *apiJSONElementValues, statedDefaults bool, annotations *[]apiJSONAnnotation) error {
	subject := rdf.ReferenceIRI(rdf.Term{}, object.id)
	metaclass := strings.TrimPrefix(
		strings.TrimPrefix(strings.TrimPrefix(object.typ, "sysx:"), "sysml:"),
		rdf.SysML,
	)
	typ, err := cache.typeIRI(object.typ)
	if err != nil {
		return fmt.Errorf("element %q: %w", object.id, err)
	}
	builder.Add(subject, rdf.IRI(rdf.RDFType), typ)
	emitter := &apiJSONMappingEmitter{
		builder:          builder,
		cache:            cache,
		annotations:      annotations,
		object:           object,
		subject:          subject,
		typ:              typ,
		metaclass:        metaclass,
		statedDefaults:   statedDefaults,
		memberProperties: make(map[string]bool, len(object.members)),
		emitted:          make(map[string]bool, len(object.mappingValues)),
	}
	for _, member := range object.members {
		if member.key != apiJSONMappingQualifiedNameKey && member.key != apiJSONMappingValuesKey {
			emitter.memberProperties[member.key] = true
		}
	}
	if err := apiJSONCheckCompletedProperties(&object.apiJSONElementData, metaclass); err != nil {
		return err
	}
	for _, member := range object.members {
		if err := emitter.member(member); err != nil {
			return err
		}
	}
	return emitter.remainingMappingValues()
}

// member writes one member: the mappingValues member writes the overrides in
// stated order, an overridden member its override, an implied default nothing.
func (emitter *apiJSONMappingEmitter) member(member apiJSONMember) error {
	object := emitter.object
	switch member.key {
	case apiJSONMappingQualifiedNameKey:
		return nil
	case apiJSONMappingValuesKey:
		return emitter.orderedMappingValues()
	}
	if _, overridden := object.mappingValues[member.key]; overridden {
		return emitter.mappingValues(member.key)
	}
	if member.key == "qualifiedName" {
		return nil
	}
	if emitter.statedDefaults && !object.explicitDefaults[member.key] &&
		apiJSONImpliedBoolean(emitter.typ, member, object.members) {
		return nil
	}
	// A derived property the writer completed states no triple; the graph derives it again.
	if object.completedProperties[member.key] {
		return nil
	}
	predicate, sysmlKey, err := emitter.cache.predicate(member.key)
	if err != nil {
		return fmt.Errorf("element %q: %w", object.id, err)
	}
	if err := apiJSONTriples(emitter.builder, apiJSONProperty{
		subject:   emitter.subject,
		predicate: predicate,
		sysmlKey:  sysmlKey,
		metaclass: emitter.metaclass,
	}, member.value, nil, emitter.cache, emitter.annotations); err != nil {
		return fmt.Errorf("element %q: %w", object.id, err)
	}
	if emitter.statedDefaults && member.key == pIsImpliedIncluded {
		// The document's marker follows the flag into the graph, which is
		// otherwise taken for an external writer's element form.
		emitter.builder.Add(emitter.subject, rdf.OpenSysMLTerm(xStatedDefaults), rdf.Bool(true))
	}
	return nil
}

// orderedMappingValues writes the overrides in their stated order, except those
// a member of the element places or an earlier pass wrote.
func (emitter *apiJSONMappingEmitter) orderedMappingValues() error {
	for _, property := range emitter.object.mappingValuesOrder {
		if emitter.memberProperties[property] || emitter.emitted[property] {
			continue
		}
		if err := emitter.mappingValues(property); err != nil {
			return err
		}
	}
	return nil
}

// remainingMappingValues writes the overrides no member placed, in name order.
func (emitter *apiJSONMappingEmitter) remainingMappingValues() error {
	properties := make([]string, 0, len(emitter.object.mappingValues))
	for property := range emitter.object.mappingValues {
		properties = append(properties, property)
	}
	sort.Strings(properties)
	for _, property := range properties {
		if emitter.emitted[property] {
			continue
		}
		if err := emitter.mappingValues(property); err != nil {
			return err
		}
	}
	return nil
}

// mappingValues writes the override of property and records it as written.
func (emitter *apiJSONMappingEmitter) mappingValues(property string) error {
	object := emitter.object
	predicate, sysmlKey, err := emitter.cache.predicate(property)
	if err != nil {
		return fmt.Errorf("element %q mappingValues: %w", object.id, err)
	}
	if err := apiJSONTriples(emitter.builder, apiJSONProperty{
		subject:       emitter.subject,
		predicate:     predicate,
		sysmlKey:      sysmlKey,
		mappingValues: true,
		metaclass:     emitter.metaclass,
	}, object.mappingValues[property], nil, emitter.cache, emitter.annotations); err != nil {
		return fmt.Errorf("element %q mappingValues.%s: %w", object.id, property, err)
	}
	emitter.emitted[property] = true
	return nil
}

// apiJSONSyntheticRootIndexes gives every root element without a member index
// one in document order, and returns the triples it added.
func apiJSONSyntheticRootIndexes(graph *rdf.Graph, graphIndex *apiJSONGraphIndex, objects []apiJSONElementData) map[rdf.Triple]struct{} {
	syntheticRootIndexes := make(map[rdf.Triple]struct{})
	rootIndex := 0
	for _, object := range objects {
		subject := rdf.ReferenceIRI(rdf.Term{}, object.id)
		if graph.BoolValue(subject, rdf.SysML+"isLibraryElement") ||
			mappingHasOwnerFact(graph, subject) {
			continue
		}
		if _, hasOwner := mappingQualifiedNameOwner(graph, subject, graphIndex.incomingMemberships, make(map[string]bool)); hasOwner {
			continue
		}
		if mappingTypeConforms(graph, subject, "Namespace") &&
			!graph.HasProperty(subject, rdf.SysML+pDeclaredName) &&
			graph.HasProperty(subject, rdf.SysML+pOwnedRelationship) {
			continue
		}
		if mappingExpressionType(graph, subject) {
			continue
		}
		if !graph.HasProperty(subject, rdf.OpenSysML+"memberIndex") &&
			!mappingTypeConforms(graph, subject, "Relationship") {
			triple := rdf.Triple{
				Subject:   subject,
				Predicate: rdf.OpenSysMLTerm("memberIndex"),
				Object:    rdf.Int(rootIndex),
			}
			graph.AddTriple(triple)
			syntheticRootIndexes[triple] = struct{}{}
		}
		rootIndex++
	}
	return syntheticRootIndexes
}

func apiJSONGraphWithPropertyOrder(graph *rdf.Graph, objects []apiJSONElementData) *rdf.Graph {
	orders := make(map[string]map[string]int)
	for _, object := range objects {
		if len(object.mappingPropertyOrder) == 0 {
			continue
		}
		ranks := make(map[string]int, len(object.mappingPropertyOrder))
		for i, key := range object.mappingPropertyOrder {
			predicate, _, err := apiJSONPredicate(key)
			if err != nil {
				continue
			}
			ranks[predicate.Value] = i
		}
		orders[object.id] = ranks
	}
	if len(orders) == 0 {
		return graph
	}

	builder := rdf.NewGraphBuilder(len(graph.Triples()))
	for prefix, namespace := range graph.Prefixes {
		builder.SetPrefix(prefix, namespace)
	}
	triples := graph.Triples()
	for i := 0; i < len(triples); {
		j := i + 1
		for j < len(triples) && triples[j].Subject == triples[i].Subject {
			j++
		}
		id, _ := rdf.SubjectID(triples[i].Subject)
		ranks := orders[id]
		type predicateGroup struct {
			predicate string
			triples   []rdf.Triple
		}
		groups := make([]predicateGroup, 0, j-i)
		groupIndexes := make(map[string]int, j-i)
		for _, triple := range triples[i:j] {
			predicate := triple.Predicate.Value
			index, ok := groupIndexes[predicate]
			if !ok {
				index = len(groups)
				groupIndexes[predicate] = index
				groups = append(groups, predicateGroup{predicate: predicate})
			}
			groups[index].triples = append(groups[index].triples, triple)
		}
		if ranks != nil {
			sort.SliceStable(groups, func(left, right int) bool {
				leftPredicate := groups[left].predicate
				rightPredicate := groups[right].predicate
				if leftPredicate == rdf.RDFType {
					return rightPredicate != rdf.RDFType
				}
				if rightPredicate == rdf.RDFType {
					return false
				}
				leftRank, leftListed := ranks[leftPredicate]
				rightRank, rightListed := ranks[rightPredicate]
				if leftListed != rightListed {
					return leftListed
				}
				return leftListed && leftRank < rightRank
			})
		}
		for _, group := range groups {
			for _, triple := range group.triples {
				builder.AddTriple(triple)
			}
		}
		i = j
	}
	return builder.Build()
}

// apiJSONElementsOf visits each element object in either supported document
// shape, rejecting trailing JSON values.
func apiJSONElementsOf(data []byte, visit func(*apiJSONElementValues) error) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	start, err := dec.Token()
	if err != nil {
		return fmt.Errorf("cannot read the API element document: %w", err)
	}
	switch start {
	case json.Delim('['):
		for dec.More() {
			if token, err := dec.Token(); err != nil || token != json.Delim('{') {
				return fmt.Errorf("an API element array holds element objects, not %v", token)
			}
			object, err := apiJSONObjectOf(dec)
			if err != nil {
				return err
			}
			if err := visit(&object); err != nil {
				return err
			}
		}
		if _, err := dec.Token(); err != nil {
			return fmt.Errorf("cannot read the API element array: %w", err)
		}
	case json.Delim('{'):
		object, err := apiJSONObjectOf(dec)
		if err != nil {
			return err
		}
		if err := visit(&object); err != nil {
			return err
		}
	default:
		return fmt.Errorf("an API element document is an array of element objects or a single object, not %v", start)
	}
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("the API element document holds more than one JSON value")
	}
	return nil
}

// apiJSONIndex is what classifying the expression namespace reads across the
// document: every id and its metaclass, the owner and membership metaclass of
// each node a membership states as its member, the owner of each
// relationship, and the ids classified so far.
type apiJSONIndex struct {
	ids               map[string]bool
	types             map[string]string
	nodeOwner         map[string]string
	nodeOwnerMeta     map[string]string
	relationshipOwner map[string]string
	expressionIDs     map[string]bool
}

func newAPIJSONIndex(objects []apiJSONElementData) (*apiJSONIndex, error) {
	index := &apiJSONIndex{
		ids:               map[string]bool{},
		types:             map[string]string{},
		nodeOwner:         map[string]string{},
		nodeOwnerMeta:     map[string]string{},
		relationshipOwner: map[string]string{},
		expressionIDs:     map[string]bool{},
	}
	subjects := map[string]string{}
	for _, object := range objects {
		if err := apiJSONIdentity(object); err != nil {
			return nil, err
		}
		if index.ids[object.id] {
			return nil, fmt.Errorf("the id %q names two element objects", object.id)
		}
		index.ids[object.id] = true
		index.types[object.id] = object.typ
		resolved := rdf.ReferenceIRI(rdf.Term{}, object.id).Value
		if earlier, seen := subjects[resolved]; seen {
			return nil, fmt.Errorf("the ids %q and %q name the same element", earlier, object.id)
		}
		subjects[resolved] = object.id
	}
	// Opaque ids such as UUIDs carry no parent, so the membership that states
	// the node as its member stands in.
	for _, object := range objects {
		member, owner := object.indexMember, object.indexOwner
		if owner != "" && isRelationship(object.typ) {
			index.relationshipOwner[object.id] = owner
		}
		if member != "" && owner != "" && nodeMembershipMetaclass(object.typ) {
			index.nodeOwner[member] = owner
			index.nodeOwnerMeta[member] = object.typ
		}
	}
	return index, nil
}

// apiJSONIdentity checks an element object's "@id" and "@type".
func apiJSONIdentity(object apiJSONElementData) error {
	switch {
	case object.id == "":
		return fmt.Errorf("an element object needs a non-empty string \"@id\"")
	case strings.HasPrefix(object.id, ":"):
		return fmt.Errorf("the id %q has an empty scope qualifier; an element's own id names its scope or none", object.id)
	case object.typ == "":
		return fmt.Errorf("element %q needs a string \"@type\"", object.id)
	}
	return apiJSONNameable("id", object.id)
}

// apiJSONNameable refuses text an IRI cannot hold, so an id, type or key read
// from a document names one term and cannot spell further Turtle.
func apiJSONNameable(what, text string) error {
	if r, forbidden := rdf.IRIForbidden(text); forbidden {
		return fmt.Errorf("the %s %q holds %q, which an IRI cannot; an id, a \"@type\" and a key are free of spaces, controls and <>\"{}|^`\\", what, text, r)
	}
	return nil
}

// classifyExpressions propagates expression classification from parent nodes,
// including when a child appears before its parent in the document.
func (index *apiJSONIndex) classifyExpressions(
	objects []apiJSONElementData,
	graph *rdf.Graph,
	mappingElements map[string]bool,
	reconstructedNames, mappingNames, specNames map[string]string,
) {
	mappingElement := make([]bool, len(objects))
	dependents := make(map[string][]int, len(objects))
	for i := range objects {
		object := &objects[i]
		subject := rdf.ReferenceIRI(rdf.Term{}, object.id)
		isMappingElement := mappingElements[subject.Value]
		hasMappingFacts := mappingHasIdentity(graph, subject) ||
			mappingHasOwnerFact(graph, subject) ||
			mappingNames[object.id] != ""
		isMembership := mappingTypeConforms(graph, subject, "Membership")
		_, hasSpecName := specNames[object.id]
		mappingElement[i] = isMappingElement && !isMembership && hasMappingFacts
		if !isMembership && (mappingNames[object.id] != "" ||
			(hasSpecName && reconstructedNames[object.id] == "" && !mappingHasOwnerFact(graph, subject))) {
			mappingElement[i] = true
		}

		if base, membership := strings.CutSuffix(object.id, rdf.OwningMembershipSuffix); membership {
			dependents[base] = append(dependents[base], i)
		}
		if owner, ok := rdf.ExpressionNodeOwner(object.id, func(prefix string) bool { return index.ids[prefix] }); ok {
			dependents[owner] = append(dependents[owner], i)
		}
		if owner := index.nodeOwner[object.id]; owner != "" {
			dependents[owner] = append(dependents[owner], i)
		}
		if owner := index.relationshipOwner[object.id]; owner != "" {
			dependents[owner] = append(dependents[owner], i)
		}
	}

	queue := make([]int, 0, len(objects))
	queued := make([]bool, len(objects))
	for i := range objects {
		if mappingElement[i] || !index.expression(&objects[i]) {
			continue
		}
		objects[i].expression = true
		index.expressionIDs[objects[i].id] = true
		queue = append(queue, i)
		queued[i] = true
	}
	for head := 0; head < len(queue); head++ {
		parent := queue[head]
		for _, child := range dependents[objects[parent].id] {
			if queued[child] || mappingElement[child] || !index.expression(&objects[child]) {
				continue
			}
			objects[child].expression = true
			index.expressionIDs[objects[child].id] = true
			queue = append(queue, child)
			queued[child] = true
		}
	}
}

// expression reports whether the object is classified an expression node by
// what is classified so far.
func (index *apiJSONIndex) expression(object *apiJSONElementData) bool {
	if object.typ == "sysx:"+mNote {
		// A note is a node of the element whose lines hold it, never an element.
		return true
	}
	ids, types, expressionIDs := index.ids, index.types, index.expressionIDs
	if base, isMembership := strings.CutSuffix(object.id, rdf.OwningMembershipSuffix); isMembership {
		return ids[base] && expressionIDs[base]
	}
	if owner, ok := rdf.ExpressionNodeOwner(object.id, func(prefix string) bool { return ids[prefix] }); ok {
		return expressionIDs[owner] || isExpressionRoot(object.typ) || expressionMetaclasses[types[owner]] ||
			messageParameterEnd(types[index.nodeOwner[object.id]], index.nodeOwnerMeta[object.id], object.typ)
	}
	if object.typ != mMembership && expressionMetaclasses[object.typ] {
		// A Membership carries a referent element, not an owned node;
		// only an owning membership marks one a node.
		return true
	}
	if owner := index.nodeOwner[object.id]; owner != "" {
		return expressionIDs[owner] || expressionMetaclasses[types[owner]] ||
			messageParameterEnd(types[owner], index.nodeOwnerMeta[object.id], object.typ) ||
			assignmentParameter(types[owner], index.nodeOwnerMeta[object.id], object.typ)
	}
	if owner := index.relationshipOwner[object.id]; owner != "" && expressionIDs[owner] {
		// A referent Membership is a node; other owned relationships are
		// nodes only while their id derives from the node's (qualified form).
		return object.typ == mMembership || strings.HasPrefix(object.id, owner+"_")
	}
	return false
}

// messageParameterEnd reports whether an element is a `message` end: an
// EventOccurrenceUsage a FlowUsage owns through a ParameterMembership
// (SysML.xtext MessageEventMember), a part of the flow's head. A declared
// `event occurrence` usage is never a node — its owner is a namespace, not a
// FlowUsage, so the metaclass alone decides nothing here.
func messageParameterEnd(ownerType, membershipType, memberType string) bool {
	return flowMetaclasses[ownerType] && membershipType == mParameterMembership && memberType == mEventOccurrenceUsage
}

// assignmentParameter reports whether an element is a ReferenceUsage an assignment owns through a
// ParameterMembership (SysML.xtext TargetParameterMember): a part of the statement, never a body member.
func assignmentParameter(ownerType, membershipType, memberType string) bool {
	return ownerType == mAssignment && membershipType == mParameterMembership && memberType == mReferenceUsage
}

// nodeMembershipMetaclass reports whether an element of this metaclass can
// own an expression node as its member: a membership family class or a
// feature value.
func nodeMembershipMetaclass(metaclass string) bool {
	return metaclass != mMembership && (metaclass == mFeatureValue || strings.HasSuffix(metaclass, "Membership"))
}

// membershipMemberProperty reports whether a property names the member a
// membership owns.
func membershipMemberProperty(key string) bool {
	switch key {
	case "memberElement", "ownedMemberElement", "ownedMemberFeature", "ownedMemberParameter",
		"ownedMember", "ownedRelatedElement", "ownedResultExpression", "member", "memberFeature":
		return true
	}
	return false
}

// membershipOwnerProperty reports whether a property names the element a
// membership sits under.
func membershipOwnerProperty(key string) bool {
	switch key {
	case "owningRelatedElement", "membershipOwningNamespace", "owner", "featureWithValue":
		return true
	}
	return false
}

// memberReference reads the id of an {"@id": "…"} member value.
func memberReference(value any) (string, bool) {
	object, ok := value.(map[string]any)
	if !ok {
		return "", false
	}
	id, ok := object["@id"].(string)
	return id, ok
}

// apiJSONObjectOf reads one '{...}' from the decoder — its '{' already consumed
// — returning "@type"/"@id" extracted and the other members in written order.
func apiJSONObjectOf(dec *json.Decoder) (apiJSONElementValues, error) {
	var object apiJSONElementValues
	seen := map[string]bool{}
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return object, err
		}
		key, ok := token.(string)
		if !ok {
			return object, fmt.Errorf("an element object's member key is a string, not %v", token)
		}
		if seen[key] {
			return object, fmt.Errorf("element object states %q twice", key)
		}
		seen[key] = true
		if key == apiJSONMappingValuesKey {
			object.mappingValues, object.mappingValuesOrder, err = apiJSONMappingValuesOf(dec)
			if err != nil {
				return object, err
			}
			object.add(apiJSONMember{key: key})
			continue
		}
		value, err := apiJSONValueOf(dec)
		if err != nil {
			return object, fmt.Errorf("%s: %w", key, err)
		}
		if key == apiJSONMappingPropertyOrderKey {
			object.mappingPropertyOrder, err = apiJSONMappingPropertyOrderOf(value)
			if err != nil {
				return object, fmt.Errorf("%s: %w", key, err)
			}
			continue
		}
		if key == apiJSONStatedDefaultsKey {
			if object.statedDefaults, ok = value.(bool); !ok {
				return object, fmt.Errorf("%s is a boolean, not %v", key, value)
			}
			continue
		}
		if key == apiJSONExplicitDefaultsKey || key == apiJSONCompletedPropertiesKey {
			names, ok := value.([]any)
			if !ok {
				return object, fmt.Errorf("%s is an array of property names, not %v", key, value)
			}
			named := make(map[string]bool, len(names))
			for _, name := range names {
				text, ok := name.(string)
				if !ok {
					return object, fmt.Errorf("%s names a property with a string, not %v", key, name)
				}
				named[text] = true
			}
			if key == apiJSONExplicitDefaultsKey {
				object.explicitDefaults = named
			} else {
				object.completedProperties = named
			}
			continue
		}
		switch {
		case key == "@type":
			text, ok := value.(string)
			if !ok {
				return object, fmt.Errorf("\"@type\" is a string, not %v", value)
			}
			object.typ = text
		case key == "@id":
			text, ok := value.(string)
			if !ok {
				return object, fmt.Errorf("\"@id\" is a string, not %v", value)
			}
			object.id = text
		case strings.HasPrefix(key, "@"):
			return object, fmt.Errorf("the key %q is not a keyword this document carries", key)
		default:
			switch key {
			case "qualifiedName":
				if name, ok := value.(string); ok && name != "" {
					object.specQualifiedName = mappingQualifiedNameFromSpec(name)
					object.hasSpecQualifiedName = true
				}
			case apiJSONMappingQualifiedNameKey, "sysx:" + xPositionalName:
				// Either key is the element's address in this mapping.
				if name, ok := value.(string); ok && name != "" {
					object.mappingQualifiedName = name
				}
			case pIsImpliedIncluded:
				// An external writer's element form states this flag and carries
				// no marker; the mapping's own documents carry the marker.
				object.toolkitForm = true
			}
			if id, ok := memberReference(value); ok {
				if membershipMemberProperty(key) {
					object.indexMember = id
				}
				if membershipOwnerProperty(key) {
					object.indexOwner = id
				}
			}
			object.add(apiJSONMember{key: key, value: value})
		}
	}
	if _, err := dec.Token(); err != nil {
		return object, err
	}
	return object, nil
}

func apiJSONMappingPropertyOrderOf(value any) ([]string, error) {
	values, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("must be an array")
	}
	order := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for i, value := range values {
		key, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("property %d is not a string", i)
		}
		if key == "" || strings.HasPrefix(key, "@") {
			return nil, fmt.Errorf("property %d has invalid name %q", i, key)
		}
		if seen[key] {
			return nil, fmt.Errorf("property %q occurs more than once", key)
		}
		if _, _, err := apiJSONPredicate(key); err != nil {
			return nil, fmt.Errorf("property %d: %w", i, err)
		}
		seen[key] = true
		order = append(order, key)
	}
	return order, nil
}

func apiJSONMappingValuesOf(dec *json.Decoder) (map[string][]any, []string, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, nil, err
	}
	if token != json.Delim('{') {
		return nil, nil, fmt.Errorf("\"sysx:mappingValues\" must be a non-empty property map")
	}
	values := make(map[string][]any)
	var order []string
	for dec.More() {
		propertyToken, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		property, ok := propertyToken.(string)
		if !ok {
			return nil, nil, fmt.Errorf("\"sysx:mappingValues\" property key is a string, not %v", propertyToken)
		}
		if _, seen := values[property]; seen {
			return nil, nil, fmt.Errorf("\"sysx:mappingValues\" states property %q twice", property)
		}
		if property == "" || strings.Contains(property, ":") {
			return nil, nil, fmt.Errorf("\"sysx:mappingValues\" has invalid property %q", property)
		}
		value, err := apiJSONValueOf(dec)
		if err != nil {
			return nil, nil, err
		}
		list, ok := value.([]any)
		if !ok || len(list) == 0 {
			return nil, nil, fmt.Errorf("\"sysx:mappingValues\" property %q must be a non-empty array", property)
		}
		for _, item := range list {
			switch item := item.(type) {
			case string:
				values[property] = append(values[property], item)
			case map[string]any:
				if len(item) != 1 {
					return nil, nil, fmt.Errorf("\"sysx:mappingValues\" property %q has an invalid object value", property)
				}
				id, ok := item["@id"].(string)
				if !ok || id == "" {
					return nil, nil, fmt.Errorf("\"sysx:mappingValues\" property %q must use a non-empty @id", property)
				}
				values[property] = append(values[property], item)
			default:
				return nil, nil, fmt.Errorf("\"sysx:mappingValues\" property %q values must be strings or @id objects", property)
			}
		}
		order = append(order, property)
	}
	if _, err := dec.Token(); err != nil {
		return nil, nil, err
	}
	if len(values) == 0 {
		return nil, nil, fmt.Errorf("\"sysx:mappingValues\" must be a non-empty property map")
	}
	return values, order, nil
}

// apiJSONValueOf reads one value from the decoder — the same shapes a whole
// document would decode to — refusing a repeated key in any object it builds.
func apiJSONValueOf(dec *json.Decoder) (any, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		object := map[string]any{}
		for dec.More() {
			keyToken, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, fmt.Errorf("an object member key is a string, not %v", keyToken)
			}
			if _, seen := object[key]; seen {
				return nil, fmt.Errorf("object states %q twice", key)
			}
			value, err := apiJSONValueOf(dec)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", key, err)
			}
			object[key] = value
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		return object, nil
	case json.Delim('['):
		array := []any{}
		for dec.More() {
			value, err := apiJSONValueOf(dec)
			if err != nil {
				return nil, err
			}
			array = append(array, value)
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		return array, nil
	}
	return token, nil
}

// apiJSONTypeIRI maps a "@type" to its metaclass IRI: a bare name is a sysml:
// class, the sysx: CURIE an extension class; anything else cannot be named.
func apiJSONTypeIRI(typ string) (rdf.Term, error) {
	if err := apiJSONNameable("\"@type\"", typ); err != nil {
		return rdf.Term{}, err
	}
	if name, ok := strings.CutPrefix(typ, "sysx:"); ok {
		if name == "" {
			return rdf.Term{}, fmt.Errorf("the \"@type\" %q has no metaclass name", typ)
		}
		return rdf.OpenSysMLTerm(name), nil
	}
	if strings.Contains(typ, ":") {
		return rdf.Term{}, fmt.Errorf("the \"@type\" %q carries a prefix this mapping does not know", typ)
	}
	return rdf.SysMLTerm(typ), nil
}

// apiJSONPredicate maps a member key to its predicate IRI, reporting the sysml:
// local name for the collection annotation it may carry.
func apiJSONPredicate(key string) (rdf.Term, string, error) {
	if err := apiJSONNameable("key", key); err != nil {
		return rdf.Term{}, "", err
	}
	if name, ok := strings.CutPrefix(key, "sysx:"); ok {
		if name == "" {
			return rdf.Term{}, "", fmt.Errorf("the key %q has no property name", key)
		}
		return rdf.OpenSysMLTerm(name), "", nil
	}
	if strings.Contains(key, ":") {
		return rdf.Term{}, "", fmt.Errorf("the key %q carries a prefix this mapping does not know", key)
	}
	return rdf.SysMLTerm(key), key, nil
}

type apiJSONPredicateValue struct {
	term rdf.Term
	key  string
}

type apiJSONReferenceKey struct {
	scope string
	id    string
}

type apiJSONTermCache struct {
	types       map[string]rdf.Term
	predicates  map[string]apiJSONPredicateValue
	references  map[apiJSONReferenceKey]rdf.Term
	literals    map[string]string
	collections map[apiJSONCollectionKey][]rdf.CollectionMember
}

type apiJSONCollectionKey struct {
	subject rdf.Term
	key     string
}

func newAPIJSONTermCache() *apiJSONTermCache {
	return &apiJSONTermCache{
		types:       map[string]rdf.Term{},
		predicates:  map[string]apiJSONPredicateValue{},
		references:  map[apiJSONReferenceKey]rdf.Term{},
		literals:    map[string]string{},
		collections: map[apiJSONCollectionKey][]rdf.CollectionMember{},
	}
}

func (cache *apiJSONTermCache) collectionMembers(
	graph *rdf.Graph,
	subject rdf.Term,
	key string,
) ([]rdf.CollectionMember, error) {
	if cache.collections == nil {
		cache.collections = make(map[apiJSONCollectionKey][]rdf.CollectionMember)
	}
	cacheKey := apiJSONCollectionKey{subject: subject, key: key}
	if members, ok := cache.collections[cacheKey]; ok {
		return members, nil
	}
	annotation, ok := graph.Object(subject, rdf.AnnotationJSON+key)
	if !ok || !annotation.IsLiteral() {
		return nil, nil
	}
	members, err := rdf.ParseCollectionJSON(annotation.Value)
	if err != nil {
		return nil, err
	}
	cache.collections[cacheKey] = members
	return members, nil
}

func (cache *apiJSONTermCache) literal(value string) string {
	if cache.literals == nil {
		return value
	}
	if stored, ok := cache.literals[value]; ok {
		return stored
	}
	cache.literals[value] = value
	return value
}

func (cache *apiJSONTermCache) typeIRI(typ string) (rdf.Term, error) {
	if term, ok := cache.types[typ]; ok {
		return term, nil
	}
	term, err := apiJSONTypeIRI(typ)
	if err == nil {
		cache.types[typ] = term
	}
	return term, err
}

func (cache *apiJSONTermCache) predicate(key string) (rdf.Term, string, error) {
	if value, ok := cache.predicates[key]; ok {
		return value.term, value.key, nil
	}
	term, local, err := apiJSONPredicate(key)
	if err == nil {
		cache.predicates[key] = apiJSONPredicateValue{term: term, key: local}
	}
	return term, local, err
}

// referenceTarget resolves one JSON id or unresolved name to its graph term.
func (cache *apiJSONTermCache) referenceTarget(subject rdf.Term, object map[string]any, expressionIDs map[string]bool) (rdf.Term, error) {
	if len(object) == 1 {
		if id, ok := object["@id"].(string); ok && id != "" {
			key := apiJSONReferenceKey{id: id}
			if !strings.Contains(id, ":") {
				if owner, ok := rdf.SubjectID(subject); ok {
					key.scope, _, _ = strings.Cut(owner, ":")
				}
			}
			if target, ok := cache.references[key]; ok {
				return target, nil
			}
			if err := apiJSONNameable("reference id", id); err != nil {
				return rdf.Term{}, err
			}
			if strings.HasPrefix(id, rdf.Expression) || strings.HasPrefix(id, rdf.Element) {
				// A service that hands a reference back as the IRI itself names
				// the element the IRI does.
				target := rdf.IRI(id)
				cache.references[key] = target
				return target, nil
			}
			target := rdf.ReferenceIRI(subject, id)
			if targetID, ok := rdf.SubjectID(target); ok && expressionIDs[targetID] {
				target = rdf.IRI(rdf.Expression + targetID)
			}
			cache.references[key] = target
			return target, nil
		}
		if name, ok := object["@ref"].(string); ok && name != "" {
			return rdf.String(cache.literal(name)), nil
		}
	}
	return rdf.Term{}, fmt.Errorf("an object value is a reference {\"@id\": <id>} or {\"@ref\": <name>}")
}

// apiJSONAnnotation is a collection awaiting its json: literal: the members
// a sysml: array stated, settled once every triple stands.
type apiJSONAnnotation struct {
	subject rdf.Term
	key     string
	members []rdf.Term
}

// apiJSONTriples states one property of an element object as graph triples.
// apiJSONProperty is one property of an element object: the element, the
// predicate the property maps to and the sysml: key it was served under.
type apiJSONProperty struct {
	subject, predicate rdf.Term
	sysmlKey           string
	metaclass          string
	mappingValues      bool
}

func apiJSONTriples(graph *rdf.GraphBuilder, p apiJSONProperty, value any, expressionIDs map[string]bool, cache *apiJSONTermCache, annotations *[]apiJSONAnnotation) error {
	subject, predicate := p.subject, p.predicate
	switch v := value.(type) {
	case nil:
		// The API serves absent properties as null; nothing to state.
		return nil
	case map[string]any:
		target, err := cache.referenceTarget(subject, v, expressionIDs)
		if err != nil {
			return err
		}
		graph.Add(subject, predicate, target)
		return nil
	case []any:
		return apiJSONCollection(graph, p, v, expressionIDs, cache, annotations)
	default:
		object, err := apiJSONPropertyScalar(p, value, expressionIDs, cache)
		if err != nil {
			return err
		}
		graph.Add(subject, predicate, object)
		return nil
	}
}

// apiJSONCollection states an array member: one triple per value, recording
// a collection of at least two on a sysml: key for its json: annotation.
func apiJSONCollection(graph *rdf.GraphBuilder, p apiJSONProperty, values []any, expressionIDs map[string]bool, cache *apiJSONTermCache, annotations *[]apiJSONAnnotation) error {
	subject, predicate, sysmlKey := p.subject, p.predicate, p.sysmlKey
	if len(values) == 0 {
		return nil
	}
	members := make([]rdf.Term, 0, len(values))
	for _, value := range values {
		member, err := apiJSONPropertyScalar(p, value, expressionIDs, cache)
		if err != nil {
			return err
		}
		members = append(members, member)
	}
	name := sysmlKey
	if name == "" {
		name = rdf.LocalName(predicate.Value)
	}
	seen := make(map[rdf.Term]struct{}, len(members))
	repeatable, asked := false, false
	for _, member := range members {
		if _, repeated := seen[member]; repeated {
			if !asked {
				property, known := ontology.PropertyOf(p.metaclass, name)
				repeatable, asked = known && property.Nonunique, true
			}
			// A derived {nonunique} list repeats a member the triples hold once.
			if !repeatable {
				return fmt.Errorf("the array on %s of <%s> repeats the member %s", name, subject.Value, member)
			}
		}
		seen[member] = struct{}{}
		graph.Add(subject, predicate, member)
	}
	// Like AnnotateCollections, only a collection of two or more is annotated.
	if sysmlKey != "" && len(members) >= 2 {
		*annotations = append(*annotations, apiJSONAnnotation{subject: subject, key: sysmlKey, members: members})
	}
	return nil
}

func apiJSONPropertyScalar(
	p apiJSONProperty,
	value any,
	expressionIDs map[string]bool,
	cache *apiJSONTermCache,
) (rdf.Term, error) {
	if p.mappingValues {
		if text, ok := value.(string); ok {
			if property, known := ontology.PropertyOf(p.metaclass, p.sysmlKey); known &&
				property.Kind == ontology.DatatypeProperty {
				switch property.Range {
				case rdf.XSD + "boolean", rdf.XSD + "byte", rdf.XSD + "short",
					rdf.XSD + "int", rdf.XSD + "long", rdf.XSD + "integer":
					return rdf.TypedLiteral(text, property.Range), nil
				case rdf.XSD + "decimal", "http://www.w3.org/2002/07/owl#real":
					return rdf.TypedLiteral(text, rdf.XSD+"decimal"), nil
				}
			}
			return rdf.String(text), nil
		}
	}
	// JSON has one number type, so a real that happens to be whole (899.0) reaches a
	// reader that lacks the stated text as 899.
	if number, ok := value.(json.Number); ok && apiJSONInteger.MatchString(number.String()) {
		if property, known := ontology.PropertyOf(p.metaclass, p.sysmlKey); known &&
			property.Kind == ontology.DatatypeProperty &&
			(property.Range == rdf.XSD+"decimal" || property.Range == "http://www.w3.org/2002/07/owl#real") {
			return rdf.TypedLiteral(cache.literal(number.String()), rdf.XSD+"decimal"), nil
		}
	}
	return apiJSONScalarOf(p.subject, p.predicate, p.sysmlKey, value, expressionIDs, cache)
}

// apiJSONScalarOf turns one JSON value into the term a triple holds: a
// reference object an IRI, a bool or number its typed literal, a string a plain
// literal — or the expression text a reference-valued property carries.
func apiJSONScalarOf(subject, predicate rdf.Term, sysmlKey string, value any, expressionIDs map[string]bool, cache *apiJSONTermCache) (rdf.Term, error) {
	switch v := value.(type) {
	case bool:
		return rdf.Bool(v), nil
	case json.Number:
		lexical := cache.literal(v.String())
		if apiJSONInteger.MatchString(lexical) {
			return rdf.TypedLiteral(lexical, rdf.XSD+"integer"), nil
		}
		return exactRealLiteral(lexical)
	case string:
		v = cache.literal(v)
		if apiJSONIsExpressionText(sysmlKey, v) {
			return rdf.TypedLiteral(v, rdf.OpenSysML+dtExpression), nil
		}
		return rdf.String(v), nil
	case map[string]any:
		return cache.referenceTarget(subject, v, expressionIDs)
	case nil:
		return rdf.Term{}, fmt.Errorf("a collection member cannot be null")
	case []any:
		return rdf.Term{}, fmt.Errorf("a collection member cannot be an array")
	}
	return rdf.Term{}, fmt.Errorf("a member cannot be %v", value)
}

// apiJSONIsExpressionText says whether a string on a sysml: key is expression
// text, as the encoder decided it: only a target on an expression-capable
// property that does not parse as a name is the text it was written as.
func apiJSONIsExpressionText(key, text string) bool {
	if !apiJSONExpressionKeys[key] {
		return false
	}
	p := parser.New(source.New("<naming>", []byte(text)))
	switch p.ParseExpression().(type) {
	case *ast.FeatureReference, *ast.QualifiedName:
		return false
	}
	return true
}

// apiJSONExpressionKeys is the set of sysml: properties the encoder writes
// expression text on when a target is not a name: the head-relationship
// targets, the relationship-element ends and the reference subsetting's
// target. Every other string is a name literal, quoted in the notation.
var apiJSONExpressionKeys = func() map[string]bool {
	keys := map[string]bool{}
	for _, property := range relationshipProperty {
		keys[property] = true
	}
	for _, form := range relationshipElementForm {
		keys[form.source] = true
		keys[form.target] = true
	}
	keys[conjugationForm.source] = true
	keys[conjugationForm.target] = true
	for _, property := range []string{pReferencedFeature, pSubsettedFeature, pGeneral, pTarget, pRelatedElement} {
		keys[property] = true
	}
	return keys
}()

// apiJSONStatedDefaults reports whether the document was written by this
// mapping with every non-derived boolean stated (apiJSONStatedDefaultsKey).
func apiJSONStatedDefaults(objects []apiJSONElementData) bool {
	for _, object := range objects {
		if object.statedDefaults {
			return true
		}
	}
	return false
}

// siblingKey names the first key, in sorted order, an object holds beside @id.
func siblingKey(object map[string]any) string {
	keys := make([]string, 0, len(object))
	for key := range object {
		if key != "@id" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys[0]
}
