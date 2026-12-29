package export

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/metamodel"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

// APIJSONOptions configures diagnostics collected while writing API JSON.
type APIJSONOptions struct {
	Library    *Library
	Omitted    func(APIJSONOmission)
	Diagnostic func(string)
	// IncludeLibraryStubs writes ownerless library elements for legacy readers.
	IncludeLibraryStubs bool
	// LibraryReferences receives the names of referenced standard-library elements.
	LibraryReferences func([]APIJSONLibraryReference)
	// InheritedMembers completes the derived families that repeat inherited members
	// on every Namespace and Type (apiJSONInheritedFamilies); off, an element carries its owned structure.
	InheritedMembers bool
	// Projection writes only the elements the caller names. Nil or empty writes the whole model.
	Projection *APIJSONProjection
	// ProjectionGraph supplies names missing from a document-filtered graph;
	// the output graph still decides which selected subjects are emitted.
	ProjectionGraph *rdf.Graph
	// Interchange writes each element as the normative SysML.json requires (KerML 10.4.1, 10.4.5):
	// see apiJSONElementWriter.interchangeElement. It implies InheritedMembers.
	Interchange bool
	// skipsCompleted reports the completed derived properties of a metaclass the caller drops,
	// which are then never evaluated. Nil evaluates them all.
	skipsCompleted func(metaclass, property string) bool
}

const (
	apiJSONMappingPropertyOrderKey = "sysx:mappingPropertyOrder"
	apiJSONMappingQualifiedNameKey = "sysx:mappingQualifiedName"
	apiJSONMappingValuesKey        = "sysx:mappingValues"
)

// APIJSONOmission describes a property value an element object omits: an
// object property whose target could not be resolved, or a completed derived
// property the metamodel evaluator could not derive for that subject.
type APIJSONOmission struct {
	Subject   string
	Metaclass string
	Property  string
	Reason    metamodel.Reason
}

// WriteAPIJSON serializes a graph as the SysML v2 API's element form: a JSON
// array of objects carrying "@type", "@id" and the metamodel properties as
// keys, with collection values in annotation order.
func WriteAPIJSON(graph *rdf.Graph) ([]byte, error) {
	return WriteAPIJSONWithOptions(graph, APIJSONOptions{})
}

// WriteAPIJSONWithOptions writes API JSON and reports unresolved object
// properties through options.
func WriteAPIJSONWithOptions(graph *rdf.Graph, options APIJSONOptions) ([]byte, error) {
	var out bytes.Buffer
	if err := WriteAPIJSONTo(&out, graph, options); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// WriteAPIJSONTo writes API JSON to out one element at a time, so the array is
// never held whole: each object is encoded indented into one buffer and written.
func WriteAPIJSONTo(out io.Writer, graph *rdf.Graph, options APIJSONOptions) error {
	var indented bytes.Buffer
	w := apiJSONWriter{buf: &indented, enc: json.NewEncoder(&indented)}
	written := 0
	err := apiJSONEachElement(graph, options, func(element apiJSONObject) error {
		indented.Reset()
		indented.WriteString(",\n  ")
		if written == 0 {
			indented.Reset()
			indented.WriteString("[\n  ")
		}
		if err := w.indented(element, 1); err != nil {
			return err
		}
		written++
		_, err := out.Write(indented.Bytes())
		return err
	})
	if err != nil {
		return err
	}
	closing := "\n]\n"
	if written == 0 {
		closing = "[]\n"
	}
	_, err = io.WriteString(out, closing)
	return err
}

// apiJSONElements builds the element object of every subject of the graph,
// once its collections are settled and the root Namespace wraps it.
func apiJSONElements(graph *rdf.Graph) ([]apiJSONObject, error) {
	return apiJSONElementsWithOptions(graph, APIJSONOptions{})
}

func apiJSONElementsWithOptions(graph *rdf.Graph, options APIJSONOptions) ([]apiJSONObject, error) {
	var elements []apiJSONObject
	err := apiJSONEachElement(graph, options, func(element apiJSONObject) error {
		elements = append(elements, element)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if elements == nil {
		elements = []apiJSONObject{}
	}
	return elements, nil
}

// libraryStubsOfOneType states each library stub of several rdf:types as the most specific of
// them, the metaclass the notation reader takes it for; one with no such type is left as it is.
func libraryStubsOfOneType(graph *rdf.Graph) *rdf.Graph {
	specific := map[rdf.Term]string{}
	for _, subject := range graph.SubjectsView() {
		types := graph.ObjectsView(subject, rdf.RDFType)
		if len(types) < 2 || !LibraryReference(graph, subject) {
			continue
		}
		classes := make([]string, len(types))
		for i, class := range types {
			classes[i] = class.Value
		}
		if class, ok := ontology.MostSpecific(classes); ok {
			specific[subject] = class
		}
	}
	if len(specific) == 0 {
		return graph
	}
	triples := make([]rdf.Triple, 0, graph.Len())
	for _, triple := range graph.Triples() {
		class, stub := specific[triple.Subject]
		if stub && triple.Predicate.Value == rdf.RDFType && triple.Object.Value != class {
			continue
		}
		triples = append(triples, triple)
	}
	return rdf.NewGraphOf(triples, graph.Prefixes)
}

// apiJSONSettledWriter settles a graph for the element writer and returns both:
// the collections the writer reads and the indexes it derives names with.
func apiJSONSettledWriter(graph *rdf.Graph, options APIJSONOptions) (*rdf.Graph, *apiJSONElementWriter, error) {
	if options.Interchange {
		named, ends := namedExpressionMembers(graph), namesRelationshipEnd(graph)
		if len(named) > 0 || ends {
			settled, writer, err := apiJSONSettle(graph, options)
			if err != nil {
				return nil, nil, err
			}
			if len(named) > 0 {
				graph = withResolvedExpressionMembers(graph, settled, writer.nameIndex, named)
			}
			if ends {
				graph = withResolvedRelationshipEnds(graph, settled, writer.nameIndex)
			}
		}
		graph = withUnresolvedReferenceCarriers(graph)
	}
	return apiJSONSettle(graph, options)
}

// apiJSONSettle settles graph as it stands and builds the element writer over it.
func apiJSONSettle(graph *rdf.Graph, options APIJSONOptions) (*rdf.Graph, *apiJSONElementWriter, error) {
	wrapped, err := withRootNamespace(libraryStubsOfOneType(graph))
	if err != nil {
		return nil, nil, err
	}
	settled, err := rdf.ReconcileCollectionsWithPolicy(wrapped, func(subject rdf.Term, key string) bool {
		metaclass := apiJSONOntologyMetaclass(strings.TrimPrefix(wrapped.Type(subject), rdf.SysML))
		property, ok := ontology.PropertyOf(metaclass, key)
		return ok && property.Nonunique
	})
	if err != nil {
		return nil, nil, err
	}
	index := newAPIJSONWriteIndexWithLibrary(settled, options.Library)
	evaluation := newAPIJSONEvaluationWithIndex(index)
	mappingNames := newAPIJSONMappingNameIndex(index)
	nameIndex := newAPIJSONNameIndex(settled, index)
	writer := &apiJSONElementWriter{
		graph:              settled,
		evaluation:         evaluation,
		mappingNames:       mappingNames,
		nameIndex:          nameIndex,
		comparisonCache:    &apiJSONTermCache{},
		propertyOrderGraph: wrapped,
		options:            options,
		scratch:            &apiJSONWriteScratch{},
	}
	return settled, writer, nil
}

// apiJSONEachElement hands visit the element object of every subject in order;
// the object is visit's to keep, and nothing here holds it afterwards.
func apiJSONEachElement(graph *rdf.Graph, options APIJSONOptions, visit func(apiJSONObject) error) error {
	if options.Interchange {
		options.InheritedMembers = true
	}
	settled, writer, err := apiJSONSettledWriter(graph, options)
	if err != nil {
		return err
	}
	subjects := settled.SubjectsView()
	var referenced map[string]bool
	if options.LibraryReferences != nil {
		referenced = map[string]bool{}
	}
	projection, err := apiJSONProjectionOf(settled, writer, options)
	if err != nil {
		return err
	}
	var reached map[string]bool
	if options.IncludeLibraryStubs && !options.InheritedMembers {
		if reached, err = apiJSONOwnedStubIDs(settled, subjects, *writer); err != nil {
			return err
		}
	}
	for _, subject := range subjects {
		if projection != nil && !projection.Matches(subject) {
			continue
		}
		element, written, err := apiJSONWrittenElement(settled, writer, options, reached, subject)
		if err != nil {
			return err
		}
		if !written {
			continue
		}
		if referenced != nil {
			apiJSONNoteReferencedIDs(referenced, element)
		}
		if err := visit(element); err != nil {
			return err
		}
	}
	if referenced != nil {
		refs, err := apiJSONLibraryReferences(settled, referenced, options.Library)
		if err != nil {
			return err
		}
		options.LibraryReferences(refs)
	}
	return nil
}

// apiJSONProjectionOf indexes the projection options ask for, nil when they ask for none. It
// projects over written names: the full graph supplies names a document filter omitted, and
// the output graph limits which subjects are written.
func apiJSONProjectionOf(settled *rdf.Graph, writer *apiJSONElementWriter, options APIJSONOptions) (*apiJSONProjectionIndex, error) {
	if options.Projection.Empty() {
		return nil, nil
	}
	projectionGraph, projectionWriter := settled, writer
	if options.ProjectionGraph != nil {
		var err error
		projectionGraph, projectionWriter, err = apiJSONSettledWriter(options.ProjectionGraph, options)
		if err != nil {
			return nil, err
		}
	}
	return newAPIJSONProjectionIndex(projectionGraph, projectionWriter, options.Projection)
}

// apiJSONWrittenElement is the element form of subject, and whether the output states it;
// reached, when set, is the library stubs the model's own elements reach.
func apiJSONWrittenElement(settled *rdf.Graph, writer *apiJSONElementWriter, options APIJSONOptions, reached map[string]bool, subject rdf.Term) (apiJSONObject, bool, error) {
	// The element form holds the model's own elements only. A library element stays a bare
	// reference unless nothing else names it: no bundled id, and no table receiving its name.
	library := LibraryReference(settled, subject)
	if library && !options.IncludeLibraryStubs && (options.LibraryReferences != nil || bundledLibraryID(subject, options.Library)) {
		return nil, false, nil
	}
	if id, _ := rdf.SubjectID(subject); library && reached != nil && !reached[id] {
		return nil, false, nil
	}
	// A note is source layout, not an element of the model the interchange form states.
	if options.Interchange && settled.Type(subject) == rdf.OpenSysML+mNote {
		return nil, false, nil
	}
	element, err := writer.element(subject)
	if err != nil {
		return nil, false, err
	}
	if library {
		// Legacy stubs carry stated properties, not metamodel defaults; a stub typed
		// IndividualDefinition/IndividualUsage states isIndividual by that type.
		_, legacyIndividual := legacyMetaclasses[rdf.LocalName(settled.Type(subject))]
		element = slices.DeleteFunc(element, func(member apiJSONMember) bool {
			if member.key == "@id" || member.key == "@type" || (legacyIndividual && member.key == "isIndividual") {
				return false
			}
			return !settled.HasProperty(subject, rdf.SysML+member.key)
		})
	}
	if library && options.Interchange && !options.IncludeLibraryStubs {
		element = interchangeLibraryStub(settled.Type(subject), element)
	}
	return element, true, nil
}

// apiJSONWriter writes element objects into one buffer, compact or indented. Strings keep
// the HTML escaping (`>` as \u003e) the output has always had.
type apiJSONWriter struct {
	buf *bytes.Buffer
	enc *json.Encoder
}

func (w apiJSONWriter) object(o apiJSONObject) error {
	w.buf.WriteByte('{')
	for i, member := range o {
		if i > 0 {
			w.buf.WriteByte(',')
		}
		if err := w.value(member.key); err != nil {
			return err
		}
		w.buf.WriteByte(':')
		if err := w.value(member.value); err != nil {
			return fmt.Errorf("%s: %w", member.key, err)
		}
	}
	w.buf.WriteByte('}')
	return nil
}

// apiJSONIndent is one level of the written form's indentation.
const apiJSONIndent = "  "

// indented encodes v laid out as json.Indent lays its compact form out at depth
// levels: the element form's objects and arrays as written, the rest through Indent.
func (w apiJSONWriter) indented(v any, depth int) error {
	switch v := v.(type) {
	case apiJSONObject:
		if len(v) == 0 {
			w.buf.WriteString("{}")
			return nil
		}
		w.buf.WriteByte('{')
		for i, member := range v {
			if i > 0 {
				w.buf.WriteByte(',')
			}
			w.line(depth + 1)
			if err := w.text(member.key); err != nil {
				return err
			}
			w.buf.WriteString(": ")
			if err := w.indented(member.value, depth+1); err != nil {
				return fmt.Errorf("%s: %w", member.key, err)
			}
		}
		w.line(depth)
		w.buf.WriteByte('}')
		return nil
	case APIJSONReference:
		w.buf.WriteByte('{')
		w.line(depth + 1)
		w.buf.WriteString(`"@id": `)
		if err := w.text(v.ID); err != nil {
			return err
		}
		w.line(depth)
		w.buf.WriteByte('}')
		return nil
	case []any:
		if v == nil {
			break
		}
		if len(v) == 0 {
			w.buf.WriteString("[]")
			return nil
		}
		w.buf.WriteByte('[')
		for i, item := range v {
			if i > 0 {
				w.buf.WriteByte(',')
			}
			w.line(depth + 1)
			if err := w.indented(item, depth+1); err != nil {
				return err
			}
		}
		w.line(depth)
		w.buf.WriteByte(']')
		return nil
	}
	start := w.buf.Len()
	if err := w.value(v); err != nil {
		return err
	}
	encoded := w.buf.Bytes()[start:]
	if len(encoded) == 0 || (encoded[0] != '{' && encoded[0] != '[') {
		return nil
	}
	compact := bytes.Clone(encoded)
	w.buf.Truncate(start)
	return json.Indent(w.buf, compact, strings.Repeat(apiJSONIndent, depth), apiJSONIndent)
}

// line starts a line at depth levels of indentation.
func (w apiJSONWriter) line(depth int) {
	w.buf.WriteByte('\n')
	for range depth {
		w.buf.WriteString(apiJSONIndent)
	}
}

// value encodes v in place, dropping the newline Encode ends each value with.
func (w apiJSONWriter) value(v any) error {
	if _, unresolved := v.(apiJSONNameReference); unresolved {
		return fmt.Errorf("unresolved object-property name reached the JSON encoder")
	}
	if text, ok := v.(string); ok {
		return w.text(text)
	}
	if err := w.enc.Encode(v); err != nil {
		return err
	}
	w.buf.Truncate(w.buf.Len() - 1)
	return nil
}

// text encodes a string, one the encoder would not rewrite without asking it.
func (w apiJSONWriter) text(text string) error {
	if !apiJSONPlainString(text) {
		if err := w.enc.Encode(text); err != nil {
			return err
		}
		w.buf.Truncate(w.buf.Len() - 1)
		return nil
	}
	w.buf.WriteByte('"')
	w.buf.WriteString(text)
	w.buf.WriteByte('"')
	return nil
}

// apiJSONPlainString reports whether the encoder would write text between quotes
// as it stands: printable ASCII with nothing JSON or the HTML escaping rewrites.
func apiJSONPlainString(text string) bool {
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case c < ' ' || c > '~', c == '"', c == '\\', c == '<', c == '>', c == '&':
			return false
		}
	}
	return true
}

// apiJSONMember is one key-value pair of an element object, order preserved.
type apiJSONMember struct {
	key   string
	value any
}

// apiJSONObject is a JSON object that marshals its members in order.
type apiJSONObject []apiJSONMember

func (o apiJSONObject) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, member := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		key, err := json.Marshal(member.key)
		if err != nil {
			return nil, err
		}
		value, err := json.Marshal(member.value)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", member.key, err)
		}
		b.Write(key)
		b.WriteByte(':')
		b.Write(value)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// APIJSONReference is the {"@id": <id>} spelling of a reference value.
type APIJSONReference struct {
	ID string `json:"@id"`
}

// apiJSONNameReference marks an object-property literal that names a target.
type apiJSONNameReference struct {
	name string
}

type apiJSONMappingNameIndex struct {
	subjectSlots map[string]int
	names        []string
	hasName      []bool
}

func newAPIJSONMappingNameIndex(graphIndex *apiJSONGraphIndex) *apiJSONMappingNameIndex {
	graph := graphIndex.graph
	defaults := mappingQualifiedNamesWithContext(graph, newMappingQualifiedNameContext(graph, graphIndex))
	index := &apiJSONMappingNameIndex{
		subjectSlots: graphIndex.slots,
		names:        make([]string, len(graphIndex.subjects)),
		hasName:      make([]bool, len(graphIndex.subjects)),
	}
	for position, subject := range graphIndex.subjects {
		id, ok := rdf.SubjectID(subject)
		if !ok {
			continue
		}
		name, ok := defaults[id]
		if ok {
			index.names[position] = name
			index.hasName[position] = true
		}
	}
	return index
}

func (index *apiJSONMappingNameIndex) name(subject rdf.Term) (string, bool) {
	position, ok := index.subjectSlots[subject.Value]
	if !ok || position >= len(index.names) || !index.hasName[position] {
		return "", false
	}
	return index.names[position], true
}

// apiJSONElement builds the element object for one subject: "@type", "@id",
// then each property in statement order.
func apiJSONElement(graph *rdf.Graph, subject rdf.Term) (apiJSONObject, error) {
	index := newAPIJSONWriteIndex(graph)
	return apiJSONElementWithEvaluationOptions(
		graph, subject, newAPIJSONEvaluationWithIndex(index), newAPIJSONMappingNameIndex(index),
		newAPIJSONNameIndex(graph, index), &apiJSONTermCache{}, APIJSONOptions{},
	)
}

func apiJSONElementWithEvaluationOptions(
	graph *rdf.Graph,
	subject rdf.Term,
	evaluation *apiJSONEvaluation,
	mappingNames *apiJSONMappingNameIndex,
	nameIndex *apiJSONNameIndex,
	comparisonCache *apiJSONTermCache,
	options APIJSONOptions,
) (apiJSONObject, error) {
	writer := &apiJSONElementWriter{
		graph:              graph,
		evaluation:         evaluation,
		mappingNames:       mappingNames,
		nameIndex:          nameIndex,
		comparisonCache:    comparisonCache,
		propertyOrderGraph: graph,
		options:            options,
		scratch:            &apiJSONWriteScratch{},
	}
	return writer.element(subject)
}

// apiJSONElementWriter writes the element objects of one graph: the indexes
// and caches every subject shares, and the graph whose property order is kept.
type apiJSONElementWriter struct {
	graph              *rdf.Graph
	evaluation         *apiJSONEvaluation
	mappingNames       *apiJSONMappingNameIndex
	nameIndex          *apiJSONNameIndex
	comparisonCache    *apiJSONTermCache
	derivedLibraryIDs  map[apiJSONLibraryElementKey]string
	propertyOrderGraph *rdf.Graph
	options            APIJSONOptions
	scratch            *apiJSONWriteScratch
}

// apiJSONMetaclassNames resolves the metaclass names an element is written with:
// the ontology metaclass, the @type on the element, and the type for absence checks.
func apiJSONMetaclassNames(graph *rdf.Graph, subject, typ rdf.Term) (string, string, rdf.Term) {
	var metaclass string
	if strings.HasPrefix(typ.Value, rdf.SysML) {
		metaclass = strings.TrimPrefix(typ.Value, rdf.SysML)
	}
	typeName := apiJSONType(typ)
	if standard, legacy := legacyMetaclasses[metaclass]; legacy {
		metaclass, typeName = standard, standard
	}
	absenceType := typ
	if _, legacy := legacyKerMLTypeMetaclasses[metaclass]; legacy {
		keyword, _ := graph.Lexical(subject, rdf.OpenSysML+xDeclaredKeyword)
		metaclass = legacyKerMLTypeMetaclass(metaclass, keyword)
		typeName, absenceType = metaclass, rdf.SysMLTerm(metaclass)
	}
	return metaclass, typeName, absenceType
}

// writtenQualifiedName is the qualifiedName the writer emits, derived by the
// metamodel evaluator; it is the name a projection by qualified name matches.
func (w *apiJSONElementWriter) writtenQualifiedName(subject rdf.Term) (string, error) {
	if w.evaluation == nil || w.evaluation.evaluator == nil || w.evaluation.structure == nil {
		return "", nil
	}
	element, ok := w.evaluation.structure.element(subject)
	if !ok {
		return "", nil
	}
	value, supported := w.evaluation.evaluator.PropertyReadOnlyUncached(element, "Element", "qualifiedName")
	if !supported {
		return "", nil
	}
	switch value.Kind {
	case metamodel.NullValue:
		return "", nil
	case metamodel.StringValue:
		return value.String, nil
	default:
		return "", fmt.Errorf("qualifiedName has unsupported evaluator value kind %d", value.Kind)
	}
}

func (w *apiJSONElementWriter) element(subject rdf.Term) (apiJSONObject, error) {
	types := w.graph.ObjectsView(subject, rdf.RDFType)
	if len(types) != 1 {
		return nil, &UnsupportedError{
			What: fmt.Sprintf("the subject <%s>", subject.Value),
			Note: fmt.Sprintf("it has %d rdf:type statements, and an API element object carries exactly one \"@type\"", len(types)),
		}
	}
	id, ok := rdf.SubjectID(subject)
	if !ok {
		return nil, &UnsupportedError{
			What: fmt.Sprintf("the subject <%s>", subject.Value),
			Note: "its IRI is in neither the element nor the expression namespace, so it has no \"@id\"",
		}
	}
	if !strings.HasPrefix(types[0].Value, rdf.SysML) && !strings.HasPrefix(types[0].Value, rdf.OpenSysML) {
		return nil, &UnsupportedError{
			What: fmt.Sprintf("the rdf:type %s of <%s>", types[0], subject.Value),
			Note: "an element's metaclass is a sysml: or sysx: term",
		}
	}
	metaclass, typeName, absenceType := apiJSONMetaclassNames(w.graph, subject, types[0])
	_, legacyIndividual := legacyMetaclasses[rdf.LocalName(types[0].Value)]
	predicates := w.graph.PredicatesView(subject)
	element := make(apiJSONObject, 0, len(predicates)+5)
	element = append(element,
		apiJSONMember{key: "@type", value: typeName},
		apiJSONMember{key: "@id", value: id},
	)
	var mappingValues apiJSONObject
	mappingValuesPosition := -1
	derivedName, err := w.writtenQualifiedName(subject)
	if err != nil {
		return nil, err
	}
	var specName any
	if derivedName != "" {
		specName = derivedName
	}
	mappingName, hasMappingName, err := apiJSONMappingQualifiedName(w.graph, subject, w.mappingNames, specName)
	if err != nil {
		return nil, err
	}
	mappingNameEmitted := false
	qualifiedNameInGraph := false
	for _, predicate := range predicates {
		switch {
		case predicate == rdf.RDFType:
			continue
		case rdf.IsAnnotationJSON(predicate):
			// The collection is written at its sysml: key, as the array the
			// annotation states; the annotation itself is no key of its own.
			continue
		case strings.HasPrefix(predicate, rdf.SysML):
			key := strings.TrimPrefix(predicate, rdf.SysML)
			if key == "qualifiedName" {
				qualifiedNameInGraph = true
				if specName != nil {
					element = append(element, apiJSONMember{key: key, value: specName})
				}
				if hasMappingName {
					element = append(element, apiJSONMember{key: apiJSONMappingQualifiedNameKey, value: mappingName})
					mappingNameEmitted = true
				}
				continue
			}
			property, propertyKnown := ontology.PropertyOf(apiJSONOntologyMetaclass(metaclass), key)
			objectProperty := propertyKnown && property.Kind == ontology.ObjectProperty
			value, err := apiJSONSysMLValue(
				w.graph, subject, predicate, key, metaclass, property, propertyKnown, objectProperty, w.nameIndex,
				w.comparisonCache,
			)
			if err != nil {
				return nil, err
			}
			value, keep := apiJSONResolveUnresolvedProperty(
				w.graph, w.nameIndex, subject, metaclass, key, value, w.options,
			)
			if derived, ok := w.derivedOverStated(subject, metaclass, key); ok {
				value, keep = derived, true
			}
			comparison, err := apiJSONPropertyValuesEqual(
				w.graph, w.nameIndex, subject, predicate, key, metaclass, value, keep, w.comparisonCache,
			)
			if err != nil {
				return nil, err
			}
			if !comparison.equal {
				mapped, err := apiJSONMappingValuesForProperty(
					w.graph, w.nameIndex, subject, predicate, key, comparison.members, comparison.hasAnnotation,
				)
				if err != nil {
					return nil, fmt.Errorf("sysml:%s of <%s>: %w", key, subject.Value, err)
				}
				mappingValues = append(mappingValues, apiJSONMember{key: key, value: mapped})
				if keep {
					element = append(element, apiJSONMember{key: key, value: value})
				} else if mappingValuesPosition < 0 {
					mappingValuesPosition = len(element)
				}
				continue
			}
			if keep {
				element = append(element, apiJSONMember{key: key, value: value})
			}
		case apiJSONReservedPredicate(predicate):
			continue
		case predicate == rdf.OpenSysML+xMappingQualifiedName:
			// Written beside qualifiedName, wherever it is not the default.
			continue
		case strings.HasPrefix(predicate, rdf.OpenSysML):
			key := "sysx:" + strings.TrimPrefix(predicate, rdf.OpenSysML)
			objects := w.graph.ObjectsView(subject, predicate)
			value, err := apiJSONValues(subject, "", objects, false)
			if err != nil {
				return nil, err
			}
			element = append(element, apiJSONMember{key: key, value: value})
		default:
			return nil, &UnsupportedError{
				What: fmt.Sprintf("the predicate <%s> of <%s>", predicate, subject.Value),
				Note: "only the sysml: and sysx: vocabularies have API element keys",
			}
		}
	}
	if specName != nil && !qualifiedNameInGraph {
		element = append(element, apiJSONMember{key: "qualifiedName", value: specName})
	}
	if hasMappingName && !mappingNameEmitted {
		element = append(element, apiJSONMember{key: apiJSONMappingQualifiedNameKey, value: mappingName})
	}
	if legacyIndividual {
		element = apiJSONWithMember(element, apiJSONMember{key: "isIndividual", value: true})
	}
	element = w.completeDerived(subject, metaclass, element)
	if len(mappingValues) > 0 {
		member := apiJSONMember{key: apiJSONMappingValuesKey, value: mappingValues}
		if mappingValuesPosition < 0 {
			element = append(element, member)
		} else {
			element = append(element, apiJSONMember{})
			copy(element[mappingValuesPosition+1:], element[mappingValuesPosition:])
			element[mappingValuesPosition] = member
		}
	}
	element = appendAPIJSONOwnedAbsencesWithScratch(w.graph, subject, element, absenceType, w.scratch)
	if apiJSONRootSubject(w.graph, subject) && !apiJSONExternalForm(w.graph, w.scratch) {
		element = append(element, apiJSONMember{key: apiJSONStatedDefaultsKey, value: true})
	}
	graphOrder := apiJSONGraphPropertyOrder(w.propertyOrderGraph, subject)
	graphOrder = apiJSONGraphPropertyOrderWithFallback(
		graphOrder, apiJSONGraphPropertyOrder(w.graph, subject),
	)
	if len(graphOrder) > 0 && apiJSONHasPropertyOrderSidecar(element, w.graph, subject) {
		naturalOrder, sidecarOnly := apiJSONNaturalPropertyOrderWithScratch(
			w.graph, subject, element, graphOrder, w.scratch,
		)
		if apiJSONHasMisplacedSidecarProperty(graphOrder, naturalOrder, sidecarOnly) {
			element = append(element, apiJSONMember{
				key:   apiJSONMappingPropertyOrderKey,
				value: graphOrder,
			})
		}
	}
	if w.options.Interchange {
		element = w.interchangeElement(subject, metaclass, element)
	}
	return element, nil
}

func apiJSONHasPropertyOrderSidecar(element apiJSONObject, graph *rdf.Graph, subject rdf.Term) bool {
	for _, member := range element {
		switch member.key {
		case "qualifiedName", apiJSONMappingQualifiedNameKey, apiJSONMappingValuesKey:
			return true
		}
	}
	return hasAddress(graph, subject)
}

func apiJSONGraphPropertyOrder(graph *rdf.Graph, subject rdf.Term) []string {
	predicates := graph.PredicatesView(subject)
	order := make([]string, 0, len(predicates))
	for _, predicate := range predicates {
		if predicate == rdf.RDFType || rdf.IsAnnotationJSON(predicate) {
			continue
		}
		// A name's address holds one place, the qualifiedName beside it.
		if predicate == rdf.OpenSysML+xMappingQualifiedName && graph.HasProperty(subject, rdf.SysML+pQualifiedName) {
			continue
		}
		switch {
		case strings.HasPrefix(predicate, rdf.SysML):
			order = append(order, strings.TrimPrefix(predicate, rdf.SysML))
		case strings.HasPrefix(predicate, rdf.OpenSysML):
			order = append(order, "sysx:"+strings.TrimPrefix(predicate, rdf.OpenSysML))
		}
	}
	return order
}

func apiJSONNaturalPropertyOrder(graph *rdf.Graph, subject rdf.Term, element apiJSONObject) ([]string, []string) {
	return apiJSONNaturalPropertyOrderWithOrder(
		graph, subject, element, apiJSONGraphPropertyOrder(graph, subject),
	)
}

type apiJSONWriteScratch struct {
	absences            apiJSONObject
	externalForm        *bool
	memberProperties    map[string]bool
	emitted             map[string]bool
	graphProperties     map[string]bool
	seen                map[string]bool
	order               []string
	sidecarOnly         []string
	filtered            []string
	filteredSidecarOnly []string
}

func apiJSONNaturalPropertyOrderWithOrder(
	graph *rdf.Graph,
	subject rdf.Term,
	element apiJSONObject,
	graphOrder []string,
) ([]string, []string) {
	return apiJSONNaturalPropertyOrderWithScratch(
		graph, subject, element, graphOrder, &apiJSONWriteScratch{},
	)
}

func apiJSONNaturalPropertyOrderWithScratch(
	graph *rdf.Graph,
	subject rdf.Term,
	element apiJSONObject,
	graphOrder []string,
	scratch *apiJSONWriteScratch,
) ([]string, []string) {
	if scratch == nil {
		scratch = &apiJSONWriteScratch{}
	}
	if scratch.memberProperties == nil {
		scratch.memberProperties = make(map[string]bool, len(element))
	} else {
		clear(scratch.memberProperties)
	}
	if scratch.emitted == nil {
		scratch.emitted = make(map[string]bool, len(element))
	} else {
		clear(scratch.emitted)
	}
	if scratch.graphProperties == nil {
		scratch.graphProperties = make(map[string]bool, len(graphOrder))
	} else {
		clear(scratch.graphProperties)
	}
	if scratch.seen == nil {
		scratch.seen = make(map[string]bool, len(graphOrder))
	} else {
		clear(scratch.seen)
	}
	order := scratch.order[:0]
	sidecarOnly := scratch.sidecarOnly[:0]
	filtered := scratch.filtered[:0]
	filteredSidecarOnly := scratch.filteredSidecarOnly[:0]
	mappingQualifiedNameIndex := -1
	hasQualifiedName := false
	for i, member := range element {
		switch member.key {
		case "@type", "@id", apiJSONMappingValuesKey, apiJSONMappingPropertyOrderKey:
		case apiJSONMappingQualifiedNameKey:
			if mappingQualifiedNameIndex < 0 {
				mappingQualifiedNameIndex = i
			}
		case "qualifiedName":
			hasQualifiedName = true
			scratch.memberProperties[member.key] = true
		default:
			scratch.memberProperties[member.key] = true
		}
	}

	for _, member := range element {
		switch member.key {
		case "@type", "@id", apiJSONMappingPropertyOrderKey, apiJSONMappingQualifiedNameKey:
			continue
		case apiJSONMappingValuesKey:
			values, ok := member.value.(apiJSONObject)
			if !ok {
				continue
			}
			for _, value := range values {
				if scratch.memberProperties[value.key] || scratch.emitted[value.key] {
					continue
				}
				order = append(order, value.key)
				scratch.emitted[value.key] = true
				sidecarOnly = append(sidecarOnly, value.key)
			}
		default:
			if scratch.emitted[member.key] {
				continue
			}
			order = append(order, member.key)
			scratch.emitted[member.key] = true
		}
	}

	if !hasQualifiedName && mappingQualifiedNameIndex >= 0 {
		insertAt := len(order)
		positioned := false
		for i := mappingQualifiedNameIndex + 1; i < len(element); i++ {
			predicate, ok := apiJSONQualifiedNameMemberPredicate(element[i].key)
			if !ok || !graph.HasProperty(subject, predicate) {
				continue
			}
			insertAt = slices.Index(order, element[i].key)
			if insertAt < 0 {
				continue
			}
			positioned = true
			break
		}
		if !positioned {
			for i := mappingQualifiedNameIndex - 1; i >= 0; i-- {
				predicate, ok := apiJSONQualifiedNameMemberPredicate(element[i].key)
				if !ok || !graph.HasProperty(subject, predicate) {
					continue
				}
				insertAt = slices.Index(order, element[i].key) + 1
				positioned = true
				break
			}
		}
		if !positioned {
			insertAt = 0
		}
		if insertAt < 0 {
			insertAt = len(order)
		}
		order = append(order, "")
		copy(order[insertAt+1:], order[insertAt:])
		order[insertAt] = "qualifiedName"
	} else if !hasQualifiedName && hasAddress(graph, subject) {
		order = append(order, "")
		copy(order[1:], order[:len(order)-1])
		order[0] = "qualifiedName"
	}

	if hasQualifiedName || mappingQualifiedNameIndex >= 0 ||
		hasAddress(graph, subject) {
		sidecarOnly = append(sidecarOnly, "qualifiedName")
	}

	for _, property := range graphOrder {
		scratch.graphProperties[property] = true
	}
	for _, property := range order {
		if scratch.graphProperties[property] && !scratch.seen[property] {
			filtered = append(filtered, property)
			scratch.seen[property] = true
		}
	}
	for _, property := range sidecarOnly {
		if scratch.graphProperties[property] {
			filteredSidecarOnly = append(filteredSidecarOnly, property)
		}
	}
	scratch.order = order
	scratch.sidecarOnly = sidecarOnly
	scratch.filtered = filtered
	scratch.filteredSidecarOnly = filteredSidecarOnly
	return filtered, filteredSidecarOnly
}

func apiJSONGraphPropertyOrderWithFallback(order, fallback []string) []string {
	if len(order) == len(fallback) {
		equal := true
		for i := range order {
			if order[i] != fallback[i] {
				equal = false
				break
			}
		}
		if equal {
			return order
		}
	}
	inOrder := make(map[string]bool, len(order))
	for _, property := range order {
		inOrder[property] = true
	}
	before := make(map[string][]string)
	var trailing []string
	var pending []string
	for _, property := range fallback {
		if !inOrder[property] {
			pending = append(pending, property)
			continue
		}
		if len(pending) > 0 {
			before[property] = append(before[property], pending...)
			pending = nil
		}
	}
	trailing = append(trailing, pending...)
	combined := make([]string, 0, len(order)+len(trailing))
	for _, property := range order {
		combined = append(combined, before[property]...)
		combined = append(combined, property)
	}
	return append(combined, trailing...)
}

func apiJSONHasMisplacedSidecarProperty(graphOrder, naturalOrder, sidecarOnly []string) bool {
	for _, property := range sidecarOnly {
		graphPosition := slices.Index(graphOrder, property)
		if graphPosition < 0 {
			continue
		}
		naturalPosition := slices.Index(naturalOrder, property)
		if naturalPosition < 0 {
			return true
		}
		for otherGraphPosition, other := range graphOrder {
			if other == property {
				continue
			}
			otherNaturalPosition := slices.Index(naturalOrder, other)
			if otherNaturalPosition < 0 ||
				(graphPosition < otherGraphPosition) != (naturalPosition < otherNaturalPosition) {
				return true
			}
		}
	}
	return false
}

type apiJSONPropertyComparison struct {
	equal         bool
	members       []rdf.CollectionMember
	hasAnnotation bool
}

type apiJSONPropertyComparisonState struct {
	subject    rdf.Term
	predicate  string
	key        string
	metaclass  string
	objects    []rdf.Term
	members    []rdf.CollectionMember
	exactCount int
	position   int
	equal      bool
	nameIndex  *apiJSONNameIndex
	cache      *apiJSONTermCache
}

func (state *apiJSONPropertyComparisonState) compareTerm(term rdf.Term) error {
	exact, err := state.exactTermAt(state.position)
	if err != nil {
		return err
	}
	state.equal = state.equal && exact.Equal(term)
	state.position++
	return nil
}

func (state *apiJSONPropertyComparisonState) compareReference(id string) error {
	exact, err := state.exactTermAt(state.position)
	if err != nil {
		return err
	}
	if target, ok := state.nameIndex.subjectsByID[id]; ok {
		state.equal = state.equal && exact.Equal(target)
	} else {
		state.equal = state.equal && exact.IsIRI() && rdf.ReferenceID(state.subject, exact) == id
	}
	state.position++
	return nil
}

func (state *apiJSONPropertyComparisonState) exactTermAt(position int) (rdf.Term, error) {
	if position >= state.exactCount {
		state.equal = false
		return rdf.Term{}, nil
	}
	exact := rdf.Term{}
	if state.members == nil {
		exact = state.objects[position]
	} else if member := state.members[position]; member.ID != "" {
		exact = rdf.ReferenceIRI(state.subject, member.ID)
		if candidate, ok := state.nameIndex.subjectsByID[member.ID]; ok {
			exact = candidate
		}
	} else {
		found := false
		for _, object := range state.objects {
			matches, err := apiJSONCollectionMemberMatches(state.subject, object, member)
			if err != nil {
				return rdf.Term{}, err
			}
			if matches {
				exact = object
				found = true
				break
			}
		}
		if !found {
			return rdf.Term{}, &UnsupportedError{
				What: fmt.Sprintf("the annotation json member %s of <%s>", member.Literal, state.subject.Value),
				Note: "it states no triple of the collection",
			}
		}
	}
	return exact, nil
}

func (state *apiJSONPropertyComparisonState) compareValue(value any) error {
	switch v := value.(type) {
	case APIJSONReference:
		return state.compareReference(v.ID)
	case apiJSONNameReference:
		return state.compareTerm(rdf.String(v.name))
	case []any:
		for _, member := range v {
			if err := state.compareValue(member); err != nil {
				return err
			}
		}
	case nil:
		return nil
	default:
		term, err := apiJSONScalarOf(
			state.subject, rdf.IRI(state.predicate), state.key, value, state.nameIndex.expressionIDs, state.cache,
		)
		if err != nil {
			return err
		}
		return state.compareTerm(term)
	}
	return nil
}

func apiJSONPropertyValuesEqual(
	graph *rdf.Graph,
	nameIndex *apiJSONNameIndex,
	subject rdf.Term,
	predicate, key, metaclass string,
	value any,
	keep bool,
	cache *apiJSONTermCache,
) (apiJSONPropertyComparison, error) {
	objects := graph.ObjectsView(subject, predicate)
	var members []rdf.CollectionMember
	hasAnnotation := false
	if annotation, ok := graph.Object(subject, rdf.AnnotationJSON+key); ok && annotation.IsLiteral() {
		var err error
		members, err = cache.collectionMembers(graph, subject, key)
		if err != nil {
			return apiJSONPropertyComparison{}, err
		}
		hasAnnotation = true
	}
	exactCount := len(objects)
	if hasAnnotation {
		exactCount = len(members)
	}
	state := apiJSONPropertyComparisonState{
		subject:    subject,
		predicate:  predicate,
		key:        key,
		metaclass:  metaclass,
		objects:    objects,
		members:    members,
		exactCount: exactCount,
		equal:      true,
		nameIndex:  nameIndex,
		cache:      cache,
	}
	if keep && value != nil {
		if err := state.compareValue(value); err != nil {
			return apiJSONPropertyComparison{}, fmt.Errorf("cannot read back %s.%s: %w", metaclass, key, err)
		}
	}
	return apiJSONPropertyComparison{
		equal:         state.equal && state.position == exactCount,
		members:       members,
		hasAnnotation: hasAnnotation,
	}, nil
}

func apiJSONCollectionMemberMatches(
	subject, object rdf.Term,
	member rdf.CollectionMember,
) (bool, error) {
	if member.ID != "" {
		return object.IsIRI() && rdf.ReferenceID(subject, object) == member.ID, nil
	}
	if object.IsIRI() {
		return false, nil
	}
	literal := member.Literal
	switch object.Datatype() {
	case rdf.XSD + "boolean":
		if literal.Datatype() != rdf.XSD+"boolean" {
			return false, nil
		}
		objectValue := object.Value == "true" || object.Value == "1"
		if objectValue {
			return literal.Value == "true" || literal.Value == "1", nil
		}
		return literal.Value == "false" || literal.Value == "0", nil
	case rdf.XSD + "integer", rdf.XSD + "decimal", rdf.XSD + "double", rdf.XSD + "float":
		if !apiJSONNumericDatatype(literal.Datatype()) {
			return false, nil
		}
		return object.Value == literal.Value, nil
	default:
		if apiJSONNumericDatatype(literal.Datatype()) || literal.Datatype() == rdf.XSD+"boolean" {
			return false, nil
		}
		return object.Value == literal.Value, nil
	}
}

func apiJSONNumericDatatype(datatype string) bool {
	switch datatype {
	case rdf.XSD + "integer", rdf.XSD + "decimal", rdf.XSD + "double", rdf.XSD + "float":
		return true
	default:
		return false
	}
}

func apiJSONMappingValuesForProperty(
	graph *rdf.Graph,
	nameIndex *apiJSONNameIndex,
	subject rdf.Term,
	predicate, key string,
	members []rdf.CollectionMember,
	hasAnnotation bool,
) ([]any, error) {
	objects := graph.ObjectsView(subject, predicate)
	if !hasAnnotation {
		values := make([]any, 0, len(objects))
		for _, term := range objects {
			value, err := apiJSONMappingValueForTerm(subject, term)
			if err != nil {
				return nil, err
			}
			values = append(values, value)
		}
		return values, nil
	}
	values := make([]any, 0, len(members))
	for _, member := range members {
		var term rdf.Term
		if member.ID != "" {
			term = rdf.ReferenceIRI(subject, member.ID)
			if candidate, ok := nameIndex.subjectsByID[member.ID]; ok {
				term = candidate
			}
		} else {
			found := false
			for _, object := range objects {
				matches, err := apiJSONCollectionMemberMatches(subject, object, member)
				if err != nil {
					return nil, err
				}
				if matches {
					term = object
					found = true
					break
				}
			}
			if !found {
				return nil, &UnsupportedError{
					What: fmt.Sprintf("the annotation json member %s of <%s>", member.Literal, subject.Value),
					Note: "it states no triple of the collection",
				}
			}
		}
		value, err := apiJSONMappingValueForTerm(subject, term)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, nil
}

func apiJSONMappingValueForTerm(subject, term rdf.Term) (any, error) {
	if term.IsIRI() {
		id := rdf.ReferenceID(subject, term)
		if id == "" {
			return nil, fmt.Errorf("reference %s has no API id", term)
		}
		return APIJSONReference{ID: id}, nil
	}
	if term.IsLiteral() {
		return term.Value, nil
	}
	return nil, fmt.Errorf("unsupported graph object %s", term)
}

func apiJSONMappingQualifiedName(
	graph *rdf.Graph,
	subject rdf.Term,
	defaults *apiJSONMappingNameIndex,
	specName any,
) (any, bool, error) {
	objects := graph.ObjectsView(subject, rdf.SysML+pQualifiedName)
	if len(objects) > 1 {
		return nil, false, fmt.Errorf("subject <%s> has %d sysml:qualifiedName values", subject.Value, len(objects))
	}
	stated := graph.ObjectsView(subject, rdf.OpenSysML+xMappingQualifiedName)
	if len(stated) > 1 {
		return nil, false, fmt.Errorf("subject <%s> has %d sysx:mappingQualifiedName values", subject.Value, len(stated))
	}
	if len(objects) == 1 || len(stated) == 1 {
		if len(objects) == 1 && !objects[0].IsLiteral() {
			return nil, false, fmt.Errorf("subject <%s> has a non-literal sysml:qualifiedName", subject.Value)
		}
		if len(stated) == 1 && !stated[0].IsLiteral() {
			return nil, false, fmt.Errorf("subject <%s> has a non-literal sysx:mappingQualifiedName", subject.Value)
		}
		_, ok := rdf.SubjectID(subject)
		if !ok {
			return nil, false, fmt.Errorf("subject <%s> has no API element id", subject.Value)
		}
		graphName, _ := statedAddress(graph, subject)
		if defaultName, hasDefault := defaults.name(subject); hasDefault && defaultName == graphName {
			if specName, hasSpecName := specName.(string); !hasSpecName || specName == graphName {
				return nil, false, nil
			}
		}
		if graph.BoolValue(subject, rdf.SysML+"isLibraryElement") && specName == graphName {
			return nil, false, nil
		}
		return graphName, true, nil
	}
	return nil, false, nil
}

// collectionObject is the triple a collection member states: the object whose
// JSON spelling matches, so its datatype decides the scalar the member emits.
func collectionObject(subject rdf.Term, objects []rdf.Term, member rdf.CollectionMember) (rdf.Term, error) {
	spelling, err := member.JSON()
	if err != nil {
		return rdf.Term{}, err
	}
	for _, object := range objects {
		if have, err := rdf.ValueJSON(subject, object); err == nil && have == spelling {
			return object, nil
		}
	}
	return rdf.Term{}, &UnsupportedError{
		What: fmt.Sprintf("the annotation json member %s of <%s>", spelling, subject.Value),
		Note: "it states no triple of the collection",
	}
}

// apiJSONType is the "@type" spelling of a metaclass IRI: the bare name in
// the sysml: vocabulary, the sysx: CURIE in the extension namespace.
// apiJSONWithMember states member on element, in place of the key's earlier value.
func apiJSONWithMember(element apiJSONObject, member apiJSONMember) apiJSONObject {
	for i := range element {
		if element[i].key == member.key {
			element[i] = member
			return element
		}
	}
	return append(element, member)
}

func apiJSONType(typ rdf.Term) string {
	if strings.HasPrefix(typ.Value, rdf.OpenSysML) {
		return "sysx:" + strings.TrimPrefix(typ.Value, rdf.OpenSysML)
	}
	return strings.TrimPrefix(typ.Value, rdf.SysML)
}

// apiJSONSettledCollection reads a collection's members from its typed triples, which state them in the
// annotation's order (see rdf.Graph.MarkCollectionsSettled), not from the annotation's JSON spelling the same.
func apiJSONSettledCollection(subject rdf.Term, key string, objects []rdf.Term, objectProperty bool) (any, error) {
	values := make([]any, 0, len(objects))
	for _, object := range objects {
		if object.IsIRI() {
			values = append(values, APIJSONReference{ID: rdf.ReferenceID(subject, object)})
			continue
		}
		value, err := apiJSONScalar(subject, key, object, objectProperty)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, nil
}

// apiJSONAnnotatedCollection reads a collection's members in the order its json:
// annotation states them: a reference its {"@id"}, a literal its triple's scalar.
func apiJSONAnnotatedCollection(graph *rdf.Graph, cache *apiJSONTermCache, subject rdf.Term, key string, annotation rdf.Term, objects []rdf.Term, objectProperty bool) (any, error) {
	if !annotation.IsLiteral() {
		return nil, &UnsupportedError{
			What: fmt.Sprintf("the annotation json:%s of <%s>", key, subject.Value),
			Note: fmt.Sprintf("its object %s is not the JSON literal a collection is stated by", annotation),
		}
	}
	members, err := cache.collectionMembers(graph, subject, key)
	if err != nil {
		return nil, &UnsupportedError{
			What: fmt.Sprintf("the annotation json:%s of <%s>", key, subject.Value),
			Note: err.Error(),
		}
	}
	values := make([]any, 0, len(members))
	for _, member := range members {
		if member.ID != "" {
			values = append(values, APIJSONReference{ID: member.ID})
			continue
		}
		object, err := collectionObject(subject, objects, member)
		if err != nil {
			return nil, err
		}
		value, err := apiJSONScalar(subject, key, object, objectProperty)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, nil
}

// apiJSONSysMLValue is the value a sysml: key carries: the collection its
// json: annotation states, an array when the metamodel declares the property
// multi-valued, or its single object as a scalar.
func apiJSONSysMLValue(
	graph *rdf.Graph,
	subject rdf.Term,
	predicate, key, metaclass string,
	property ontology.Property,
	propertyKnown, objectProperty bool,
	nameIndex *apiJSONNameIndex,
	cache *apiJSONTermCache,
) (any, error) {
	if key == "chainingFeature" {
		ordered := apiJSONOrderedFeatureChain(graph, nameIndex, subject)
		if len(ordered) > 0 {
			value, err := apiJSONValues(subject, key, ordered, objectProperty)
			if _, list := value.([]any); err == nil && !list && propertyKnown && property.Many {
				// A one-link chain is still the list Feature::chainingFeature is.
				value = []any{value}
			}
			return value, err
		}
	}
	objects := graph.ObjectsView(subject, predicate)
	nonunique := propertyKnown && property.Nonunique
	if _, ok := graph.Object(subject, rdf.AnnotationJSON+key); ok && graph.CollectionsSettled() && !nonunique {
		return apiJSONSettledCollection(subject, key, objects, objectProperty)
	}
	if annotation, ok := graph.Object(subject, rdf.AnnotationJSON+key); ok {
		return apiJSONAnnotatedCollection(graph, cache, subject, key, annotation, objects, objectProperty)
	}
	// An unbounded property is always an array, in triple order; a sysx:
	// element has no metaclass, so the name's declarations must agree, and one
	// they disagree on is refused rather than written as either form.
	many := false
	if metaclass != "" {
		many = propertyKnown && property.Many
	} else {
		agreed := false
		many, agreed = ontology.ManyAgreed(key)
		if !agreed && len(ontology.LookupProperty(key)) > 0 {
			return nil, &UnsupportedError{
				What: fmt.Sprintf("sysml:%s of <%s>", key, subject.Value),
				Note: "the element has no metaclass and the metaclasses declaring the property disagree on whether it is multi-valued, so neither an array nor a scalar is its stated form",
			}
		}
	}
	if many {
		values := make([]any, 0, len(objects))
		for _, object := range objects {
			value, err := apiJSONScalar(subject, key, object, objectProperty)
			if err != nil {
				return nil, err
			}
			values = append(values, value)
		}
		return values, nil
	}
	if len(objects) > 1 {
		return nil, &UnsupportedError{
			What: fmt.Sprintf("sysml:%s of <%s>", key, subject.Value),
			Note: "a sysml: collection states its members in the json: annotation, which is absent",
		}
	}
	return apiJSONValues(subject, key, objects, objectProperty)
}

func apiJSONResolveUnresolvedProperty(
	graph *rdf.Graph,
	nameIndex *apiJSONNameIndex,
	subject rdf.Term,
	metaclass, key string,
	value any,
	options APIJSONOptions,
) (any, bool) {
	value, names := apiJSONResolveNameReference(graph, nameIndex, subject, key, value)
	if len(names) == 0 {
		return value, true
	}
	property, known := ontology.PropertyOf(apiJSONOntologyMetaclass(metaclass), key)
	subjectID, _ := rdf.SubjectID(subject)
	if options.Omitted != nil || options.Diagnostic != nil {
		for _, name := range names {
			omission := APIJSONOmission{
				Subject:   subjectID,
				Metaclass: metaclass,
				Property:  key,
				Reason: metamodel.Reason{
					Category: metamodel.ReasonUnresolvedReference,
					Detail:   name,
				},
			}
			if options.Omitted != nil {
				options.Omitted(omission)
			}
			if options.Diagnostic != nil {
				options.Diagnostic(fmt.Sprintf("unresolved API JSON reference %s.%s: %s", metaclass, key, name))
			}
		}
	}
	if known && property.Kind == ontology.ObjectProperty && property.Many {
		return nil, false
	}
	if known && property.Kind == ontology.ObjectProperty {
		return nil, property.Lower == 0
	}
	return nil, false
}

// apiJSONValues spells a property's objects as the key's value: one object a
// scalar, several an array. The key classifies expression text; sysx: keys
// pass "".
func apiJSONValues(subject rdf.Term, key string, objects []rdf.Term, objectProperty bool) (any, error) {
	if len(objects) == 1 {
		return apiJSONScalar(subject, key, objects[0], objectProperty)
	}
	values := make([]any, 0, len(objects))
	for _, object := range objects {
		value, err := apiJSONScalar(subject, key, object, objectProperty)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, nil
}

// apiJSONScalar is the JSON spelling of one object: an IRI a {"@id": …}
// reference, a plain literal on an object property a name to resolve, a boolean
// or number its JSON primitive, anything else a string. A literal the reader
// would restore in another datatype is refused: the element form carries no
// datatype to spell it in.
func apiJSONScalar(subject rdf.Term, key string, object rdf.Term, objectProperty bool) (any, error) {
	if object.IsIRI() {
		return APIJSONReference{ID: rdf.ReferenceID(subject, object)}, nil
	}
	if object.Lang() != "" {
		return nil, &UnsupportedError{
			What: fmt.Sprintf("the language-tagged literal %s of <%s>", object, subject.Value),
			Note: "the API element form has no language tags",
		}
	}
	refuse := func(note string) error {
		return &UnsupportedError{
			What: fmt.Sprintf("the literal %s of <%s>", object, subject.Value),
			Note: note,
		}
	}
	retyped := "the API element form carries no datatype, and the reader would read " +
		"this value back as " + apiJSONRestoredType(object)
	unspellable := "its lexical form is not the JSON spelling the reader restores it from"
	switch object.Datatype() {
	case rdf.XSD + "boolean":
		if object.Value != "true" && object.Value != "false" {
			return nil, refuse(unspellable)
		}
		return object.Value == "true", nil
	case rdf.XSD + "integer":
		if !apiJSONInteger.MatchString(object.Value) {
			return nil, refuse(unspellable)
		}
		return json.Number(object.Value), nil
	case rdf.XSD + "decimal", rdf.XSD + "double":
		number := json.Number(apiJSONRealLexical(object.Value))
		if _, err := json.Marshal(number); err != nil {
			return nil, refuse(unspellable)
		}
		if realDatatype(object.Value) != object.Datatype() {
			return nil, refuse(retyped)
		}
		return number, nil
	case "":
		if objectProperty {
			return apiJSONNameReference{name: object.Value}, nil
		}
		return object.Value, nil
	case rdf.OpenSysML + dtExpression:
		if !apiJSONIsExpressionText(key, object.Value) {
			return nil, refuse(retyped)
		}
		return object.Value, nil
	}
	return nil, refuse(retyped)
}

// apiJSONRestoredType names the datatype apiJSONScalarOf would give a
// literal's JSON spelling, for the refusal note.
func apiJSONRestoredType(object rdf.Term) string {
	switch {
	case object.Datatype() == rdf.XSD+"boolean":
		return rdf.XSD + "boolean"
	case object.Datatype() == rdf.XSD+"integer", slices.Contains(integerLiterals, object.Datatype()):
		return rdf.XSD + "integer"
	case slices.Contains(realLiterals, object.Datatype()):
		return realDatatype(object.Value)
	}
	return "a plain literal"
}

// apiJSONRealLexical respells an XSD real's lexical form as a JSON number
// without changing its value: a fraction needs a digit on both sides of the
// point and no '+' sign. Lexicals like INF and NaN stay unspellable.
func apiJSONRealLexical(lexical string) string {
	lexical = strings.TrimPrefix(lexical, "+")
	switch {
	case strings.HasPrefix(lexical, "-."):
		lexical = "-0" + lexical[1:]
	case strings.HasPrefix(lexical, "."):
		lexical = "0" + lexical
	}
	if i := strings.IndexAny(lexical, "eE"); i >= 0 {
		mantissa := lexical[:i]
		if strings.HasSuffix(mantissa, ".") {
			mantissa += "0"
		}
		return mantissa + lexical[i:]
	}
	if strings.HasSuffix(lexical, ".") {
		return lexical + "0"
	}
	return lexical
}

// apiJSONOwnedStubIDs are the library stubs the owned structure reaches: the ones the model's
// own elements reference, and what those stubs state in turn.
func apiJSONOwnedStubIDs(graph *rdf.Graph, subjects []rdf.Term, writer apiJSONElementWriter) (map[string]bool, error) {
	writer.options.Omitted, writer.options.Diagnostic, writer.options.skipsCompleted = nil, nil, nil
	reached := map[string]bool{}
	for _, subject := range subjects {
		if LibraryReference(graph, subject) {
			continue
		}
		element, err := writer.element(subject)
		if err != nil {
			return nil, err
		}
		apiJSONNoteReferencedIDs(reached, element)
	}
	pending := slices.Collect(maps.Keys(reached))
	for len(pending) > 0 {
		stub := rdf.ElementIRIForID(pending[len(pending)-1])
		pending = pending[:len(pending)-1]
		if !LibraryReference(graph, stub) {
			continue
		}
		for _, predicate := range graph.PredicatesView(stub) {
			for _, object := range graph.ObjectsView(stub, predicate) {
				if id, ok := rdf.SubjectID(object); ok && object.IsIRI() && !reached[id] {
					reached[id] = true
					pending = append(pending, id)
				}
			}
		}
	}
	return reached, nil
}
