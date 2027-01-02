package export

import (
	"cmp"
	"errors"
	"fmt"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

// sysmlPrefix qualifies a SysML vocabulary property as a diagnostic names it.
const sysmlPrefix = "sysml:"

// annotationMetaclasses are the elements whose notation is a comment body,
// which terminates the declaration by itself.
var annotationMetaclasses = map[string]bool{
	"Comment":               true,
	"Documentation":         true,
	"TextualRepresentation": true,
}

// element is one subject of the graph, read into the shape the printer needs.
type element struct {
	iri         string
	metaclass   string
	memberIndex int
	// indexStated marks a sysx:memberIndex the graph carries; positional marks
	// an index taken instead from a positional qualifiedName (`Owner::@3`), the
	// place the encoder named the member by.
	indexStated bool
	positional  bool
	// afterDone marks a `then done;`: its final node takes the place before it and is no element,
	// unless a member written ahead answers to that name.
	afterDone bool
	// trailing marks a result expression the graph gives no index: it follows
	// every indexed member, as the grammar has it.
	trailing bool
	// address is the name the graph states for the element, which its id derives
	// from; qname differs from it under a root seatDocumentRoots names.
	address string
	// qname is the element's sysml:qualifiedName: the mutable label a
	// reference is written back as. Identity is the element id, not the name.
	// An element stating none is named by its position, as the encoder names it.
	qname string
	// elementID is the element's sysml:elementId — its identity, which an
	// ElementId annotation may have declared independently of the name.
	elementID string
	// declaredID marks an id that came from an explicit ElementId annotation,
	// which the notation must state again: it may equal the derived id.
	declaredID bool
	// declaredAbout marks that annotation as an `about`-form one, written beside the element and not in its body.
	declaredAbout bool
	// local marks a declaration inside an expression body: no member of a
	// namespace, so it has no qualified name and its id is its position.
	local bool
	// library marks a standard library element the graph refers to by its
	// normative id without defining it; qname is the name the norm fixes.
	library bool
	// ProjectRef provenance of a scope root, written back as an annotation.
	projectID, branch, org string
	// scope is the qualified name of the namespace this element is declared
	// in, which is what a reference written inside it is relative to.
	scope    string
	owner    *element
	children []*element
	// prefix is written ahead of the declaration, for a member a succession
	// attached itself to (`then send Show(x) to screen;`).
	prefix string
	// membershipKeyword is the notation a Membership member is written with
	// (`alias`, `first`, `done`), fixed once every element is known.
	membershipKeyword string
	// implied marks a materialized relationship element: accepted and verified
	// against the collapsed property it restates, but never written, since the
	// notation states the collapsed form.
	implied bool
	// inExpression marks a member an expression body declares: the expression
	// writes it, so it is no member of the declaration holding the expression.
	inExpression bool
	// expressions holds the notation of each expression-valued property, keyed
	// by predicate, resolved from the expression graph the property points at.
	expressions map[string]string
}

// ToSysML converts an RDF graph back into SysML v2 source text. An element
// comes back as its sysx:sourceText, byte for byte, while that still states
// what the graph states, and in canonical notation otherwise.
//
// A subject whose metaclass this mapping does not know, or which lacks the
// properties needed to rebuild its declaration, is reported as an
// UnsupportedError: a converted file that dropped an element would be worse
// than a failed conversion.
func ToSysML(graph *rdf.Graph) ([]byte, error) {
	return ToSysMLWarn(graph, nil)
}

// ToSysMLWarn converts a graph to notation and reports non-fatal resolutions.
func ToSysMLWarn(graph *rdf.Graph, warn func(string)) ([]byte, error) {
	return ToSysMLWithLibrary(graph, warn, nil)
}

// ToSysMLWithLibrary reads graph references over a library snapshot.
func ToSysMLWithLibrary(graph *rdf.Graph, warn func(string), library *Library) ([]byte, error) {
	return toSysML(graph, warn, false, library)
}

// APIJSONToSysML reads an API element document and converts its owned graph.
func APIJSONToSysML(data []byte, warn func(string)) ([]byte, error) {
	return APIJSONToSysMLWithLibrary(data, warn, nil)
}

// APIJSONToSysMLWithLibrary reads an API element document over a library snapshot.
func APIJSONToSysMLWithLibrary(data []byte, warn func(string), library *Library) ([]byte, error) {
	notation, _, err := APIJSONToNotationWithLibrary(data, warn, library)
	return notation, err
}

// APIJSONToNotationWithLibrary is ToNotationWithLibrary over an API element
// document: the graph it reads is its own, so it is converted in place, not copied.
func APIJSONToNotationWithLibrary(data []byte, warn func(string), library *Library) (notation []byte, language string, err error) {
	graph, err := ReadAPIJSONWithLibrary(data, library)
	if err != nil {
		return nil, "", &APIJSONReadError{err: err}
	}
	return toNotation(graph, warn, true, library)
}

// ToNotation converts a graph to notation as ToSysMLWarn does, and names the grammar the notation
// is written in, "sysml" or "kerml": the one the graph records, else the one it reads as.
func ToNotation(graph *rdf.Graph, warn func(string)) (notation []byte, language string, err error) {
	return ToNotationWithLibrary(graph, warn, nil)
}

// ToNotationWithLibrary reads graph references over a library snapshot and names the grammar.
func ToNotationWithLibrary(graph *rdf.Graph, warn func(string), library *Library) (notation []byte, language string, err error) {
	return toNotation(graph, warn, false, library)
}

func toSysML(graph *rdf.Graph, warn func(string), owned bool, library *Library) ([]byte, error) {
	notation, _, err := toNotation(graph, warn, owned, library)
	return notation, err
}

func toNotation(graph *rdf.Graph, warn func(string), owned bool, library *Library) ([]byte, string, error) {
	text, language, err := spellChecked(graph, warn, owned, library)
	if language == "" {
		language = "sysml"
	}
	return text, language, err
}

// spellChecked is the notation of graph and the grammar it records or reads as; "" is a buffer read as SysML.
func spellChecked(graph *rdf.Graph, warn func(string), owned bool, library *Library) ([]byte, string, error) {
	if graph == nil || graph.Len() == 0 {
		return nil, "", &UnsupportedError{What: "an empty graph", Note: "nothing to convert"}
	}
	if !owned {
		graph = rdf.NewGraphOf(slices.Clone(graph.Triples()), graph.Prefixes)
	}
	if err := checkExtensionNamespace(graph); err != nil {
		return nil, "", err
	}
	if err := checkSupersededPredicates(graph); err != nil {
		return nil, "", err
	}
	if err := checkRemovedNotation(graph); err != nil {
		return nil, "", err
	}
	metaclasses, err := checkTypes(graph)
	if err != nil {
		return nil, "", err
	}
	if err := checkImpliedIncluded(graph); err != nil {
		return nil, "", err
	}
	if includesImplied(graph) {
		// The notation has no form for an implied relationship: the model is read as written without them.
		if err := dropIncludedImplied(graph); err != nil {
			return nil, "", err
		}
		if warn != nil {
			warn(ImpliedOmittedNotice)
		}
		if metaclasses, err = checkTypes(graph); err != nil {
			return nil, "", err
		}
	}
	// A graph in the normative element form — the toolkit's interchange JSON —
	// mints what this mapping collapses; complete it with the collapsed
	// properties and qualified names the decoder reads before anything else.
	documentEnds := documentEndsOf(graph, metaclasses)
	namesOmitted := omitsDerivedNames(graph)
	graph, statedNames, err := deriveNormativeGraph(graph, metaclasses)
	if err != nil {
		return nil, "", err
	}
	upgradeEarlierGraph(graph, metaclasses)
	graph.Compact()
	graph, err = rdf.ReconcileCollectionsWithPolicy(graph, func(subject rdf.Term, key string) bool {
		metaclass := strings.TrimPrefix(graph.Type(subject), rdf.SysML)
		property, ok := ontology.PropertyOf(metaclass, key)
		return ok && property.Nonunique
	})
	if err != nil {
		var malformed *rdf.AnnotationError
		if errors.As(err, &malformed) {
			return nil, "", &UnsupportedError{What: fmt.Sprintf("the annotation json:%s of <%s>", malformed.Key, malformed.Subject), Note: malformed.Note}
		}
		return nil, "", err
	}
	if err := checkLiterals(graph, metaclasses); err != nil {
		return nil, "", err
	}
	if err := checkCardinality(graph); err != nil {
		return nil, "", err
	}
	if err := checkValueFlags(graph); err != nil {
		return nil, "", err
	}
	graph.Compact()
	warned := map[string]bool{}
	report := func(message string) {
		if warn != nil && !warned[message] {
			warned[message] = true
			warn(message)
		}
	}
	text, language, unrecorded, err := spellNotation(graph, metaclasses, statedNames, documentEnds, namesOmitted, report, "", library)
	if unrecorded && err == nil {
		// A rendering with no reference to check was never read back, so it is read here: SysML
		// is only what the graph is written as when the notation parses as SysML.
		if _, _, ok := readNotation(convertedName+".sysml", text); !ok {
			err = &UnsupportedError{
				What:     "the graph",
				Note:     "it records no language, and the notation written for it parses neither as SysML nor as KerML\n" + string(text),
				unparsed: true,
			}
		}
	}
	var unparsed *UnsupportedError
	if errors.As(err, &unparsed) && (unrecorded && unparsed.unparsed || unparsed.kermlOnly) {
		// Notation no grammar is recorded for, which does not read as SysML or holds what only
		// KerML writes, is KerML if it reads as that; a graph recording SysML is refused again.
		kerml, _, _, kermlErr := spellNotation(graph, metaclasses, statedNames, documentEnds, namesOmitted, report, "kerml", library)
		if kermlErr == nil {
			return kerml, "kerml", nil
		}
		var again *UnsupportedError
		if unparsed.kermlOnly && !(errors.As(kermlErr, &again) && again.kermlOnly) {
			// What only KerML writes is refused for what KerML cannot write of it.
			return nil, "", kermlErr
		}
	}
	return text, language, err
}

// spellNotation renders graph in the grammar it records, else in the one named, and reports
// that grammar ("" for a buffer read with no extension) and whether the graph records none. Each fully qualified reference is then shortened while it still resolves.
func spellNotation(
	graph *rdf.Graph, metaclasses map[rdf.Term]string, statedNames map[string]bool, documentEnds map[string]documentEnds, namesOmitted bool, report func(string), language string, library *Library,
) (notation []byte, written string, unrecorded bool, err error) {
	first := newDecoder(graph, metaclasses, statedNames, nil, report, library)
	first.unrecordedLanguage = language
	first.documentEnds, first.namesOmitted = documentEnds, namesOmitted
	text, roots, err := first.notation()
	if err != nil {
		return nil, "", false, err
	}
	name, ok := first.candidateName(roots)
	if !ok {
		name = convertedName
	}
	unrecorded = name == convertedName && language == ""
	written = strings.TrimPrefix(strings.TrimPrefix(name, convertedName), ".")
	names, _, err := chooseNames(name, first.library, text, first.wanted, nil, library)
	if err != nil {
		return nil, "", unrecorded, err
	}
	for {
		d := newDecoder(graph, metaclasses, statedNames, names, report, library)
		d.unrecordedLanguage = language
		d.documentEnds, d.namesOmitted = documentEnds, namesOmitted
		if text, _, err = d.notation(); err != nil {
			return nil, "", unrecorded, err
		}
		revised, changed, err := chooseNames(name, d.library, text, d.wanted, names, library)
		if err != nil {
			return nil, "", unrecorded, err
		}
		if !changed {
			return text, written, unrecorded, nil
		}
		names = revised
	}
}

func newDecoder(graph *rdf.Graph, metaclasses map[rdf.Term]string, statedNames map[string]bool, names *nameChoices, warn func(string), library *Library) *decoder {
	subjects := graph.Subjects()
	meta := func(term rdf.Term) string { return rdf.LocalName(metaclasses[term]) }
	d := &decoder{
		statedNames:          statedNames,
		graph:                graph,
		metaclasses:          metaclasses,
		warn:                 warn,
		byIRI:                map[string]*element{},
		byID:                 map[string]*element{},
		dupID:                map[string]bool{},
		memberships:          map[string]membership{},
		owningMembership:     map[string]membership{},
		nodeMemberships:      map[string]membership{},
		nodeMembership:       map[string]bool{},
		expressionNodes:      map[string]bool{},
		featureValues:        featureValueIndex(graph, metaclasses, subjects),
		portDefinitions:      newPortDefinitionIndex(graph, meta, subjects),
		referenceSubsettings: referenceSubsettingIndex(graph, meta, subjects),
		prefixed:             map[*element]bool{},
		names:                names,
		wanted:               newWanted(),
		demoted:              map[*element]bool{},
		demotedExpr:          map[string]bool{},
		folded:               map[*element]*element{},
		librarySnapshot:      library,
		libraryCatalog:       library.orShared().catalog,
		libraryRefs:          map[string]*element{},
		importedMemberships:  map[string]*identity.LibraryElement{},
		ambiguousImports:     map[string]bool{},
	}
	d.indexImportedMemberships(subjects)
	return d
}

// notation writes the graph and returns its roots with the text.
func (d *decoder) notation() ([]byte, []*element, error) {
	roots, err := d.build()
	if err != nil {
		return nil, nil, err
	}
	d.library = libraryDocument(roots, d.librarySnapshot)
	d.nl = d.newline()
	text, err := d.render(roots)
	if err != nil {
		return nil, nil, err
	}
	d.wantSuccessions()
	d.wantReferenceNames()
	return []byte(text), roots, nil
}

// wantReferenceNames records the usages that declare no name and take the name of the feature they reference
// (`perform b;`), for chooseNames to check that their notation reads back under that name.
func (d *decoder) wantReferenceNames() {
	for _, el := range d.byIRI {
		subject := rdf.IRI(el.iri)
		if el.owner == nil || d.graph.BoolValue(subject, rdf.SysML+pIsEnd) ||
			d.graph.HasProperty(subject, rdf.SysML+pDeclaredName) || d.graph.HasProperty(subject, rdf.SysML+pDeclaredShortName) {
			continue
		}
		name, ok := d.nameOf(el, rdf.SysML+pName)
		owner := d.writtenQName(el.owner)
		// A feature written in its owner's head (a flow's payload) is no member its body declares.
		if !ok || name == "" || positionalName(owner) || !slices.Contains(d.bodyChildren(el.owner), el) {
			continue
		}
		for _, relationship := range d.graph.ObjectsView(subject, rdf.SysML+pOwnedRelationship) {
			if d.metaclass(relationship) != mReferenceSubsetting || d.graph.BoolValue(relationship, rdf.SysML+pIsImplied) {
				continue
			}
			// The reference is spelled by the feature's declared name, which names the usage unless the
			// usage took the feature's short name.
			referenced, _ := d.graph.Object(relationship, rdf.SysML+pReferencedFeature)
			spelled, ok := d.graph.Lexical(referenced, rdf.SysML+pDeclaredName)
			if target, err := d.referencedElement(referenced.Value); !ok && err == nil {
				// A feature that declares no name is spelled by the name the reader gives it.
				segments := naming.Segments(d.spelledName(target))
				last := segments[len(segments)-1]
				spelled, ok = name, !naming.PositionalSegment(last)
				if ok && last != naming.Segment(name) {
					spelled = last
				}
			}
			if ok && spelled != name {
				d.wanted.named[owner+"::"+naming.Segment(name)] = true
			}
			break
		}
	}
}

// documentEnds is what an element-form document states of a connector's ends that the graph normalized
// from it no longer tells apart.
type documentEnds struct {
	// twice holds a relatedFeature collection that lists one feature as both of its two members.
	twice bool
	// unrelated holds, for the source and the target, a derived feature stated with no element related
	// by that end: the writer states one so where the name written for the end reaches more than one element.
	unrelated [2]bool
	// besideUndeclared holds the feature such an end references where the other end names nothing declared: the
	// one element the document then lists is this end's unless a `first` of the body states its name.
	besideUndeclared [2]rdf.Term
	// noRelatedFeature, noRelatedElement and noElement hold the derived collections the document leaves out:
	// relatedFeature, relatedElement, and the source and the target.
	noRelatedFeature, noRelatedElement bool
	noElement                          [2]bool
	// relatedElement holds the elements the document's relatedElement lists.
	relatedElement []rdf.Term
	// sourceMember holds a succession the document itself states the member it sequences from for.
	sourceMember bool
	// otherUndeclared reports that the other end of each names nothing declared.
	otherUndeclared [2]bool
	// mapping reports a graph of this mapping's own form, which names an end that relates no element by a literal.
	mapping bool
}

// documentEndsOf returns what a graph states of the ends of its successions and flows, before it is normalized.
func documentEndsOf(graph *rdf.Graph, metaclasses map[rdf.Term]string) map[string]documentEnds {
	stated := map[string]documentEnds{}
	var owners map[rdf.Term]rdf.Term
	elementForm := externalElementForm(graph)
	lists := func(subject rdf.Term, ends *documentEnds) {
		ends.noRelatedFeature = !graph.HasProperty(subject, rdf.SysML+pRelatedFeature) && !graph.HasProperty(subject, rdf.AnnotationJSON+pRelatedFeature)
		ends.noRelatedElement = !graph.HasProperty(subject, rdf.SysML+pRelatedElement) && !graph.HasProperty(subject, rdf.AnnotationJSON+pRelatedElement)
		ends.relatedElement = slices.Clone(graph.ObjectsView(subject, rdf.SysML+pRelatedElement))
	}
	for subject, class := range metaclasses {
		switch rdf.LocalName(class) {
		case mSuccession:
		case mFlow, mFlowUsage, mSuccessionFlow, mSuccessionFlowUsage:
			// A flow's ends are read from the related collections alone.
			var ends documentEnds
			lists(subject, &ends)
			stated[subject.Value] = ends
			continue
		default:
			continue
		}
		var ends documentEnds
		if listed, ok := graph.Object(subject, rdf.AnnotationJSON+pRelatedFeature); ok && listed.IsLiteral() {
			members, err := rdf.ParseCollectionJSON(listed.Value)
			ends.twice = err == nil && len(members) == 2 && members[0].ID != "" && members[0].ID == members[1].ID
		}
		// A document that leaves the derived `source` and `target` out states a feature for both ends; the
		// writer relates no element by an end only where the other end names nothing at all.
		var feature, element [2]bool
		for i, pair := range [][2]string{{pSourceFeature, pSource}, {pTargetFeature, pTarget}} {
			feature[i] = firstIRI(graph, subject, pair[0]).Value != ""
			element[i] = graph.HasProperty(subject, rdf.SysML+pair[1])
		}
		// The document shows such an end by listing fewer than two related elements (or features) where the
		// ends name two of its elements, one of them another body's member; one that lists neither does not show it.
		related, listed := listedCount(graph, subject, pRelatedElement)
		if !listed {
			related, listed = listedCount(graph, subject, pRelatedFeature)
		}
		_, references := endReferences(graph, metaclasses, subject)
		for i, referenced := range references {
			// This mapping's own graph names an end that relates no element by a literal, never by an element.
			if !elementForm || element[i] || element[1-i] || feature[1-i] || listed && related >= 2 || referenced == references[1-i] {
				continue
			}
			if metaclasses[references[1-i]] == "" {
				ends.besideUndeclared[i] = referenced
			}
			if owners == nil {
				owners = memberOwners(graph, metaclasses)
			}
			owner, owned := owners[referenced]
			ends.unrelated[i] = owned && owner != owners[subject] && listed
		}
		lists(subject, &ends)
		ends.sourceMember = graph.HasProperty(subject, rdf.OpenSysML+xSourceMember)
		ends.noElement = [2]bool{!element[0], !element[1]}
		ends.mapping = !elementForm
		ends.otherUndeclared = [2]bool{references[1].Value != "" && metaclasses[references[1]] == "", references[0].Value != "" && metaclasses[references[0]] == ""}
		stated[subject.Value] = ends
	}
	return stated
}

// memberOwners holds the owner of every owned member.
func memberOwners(graph *rdf.Graph, metaclasses map[rdf.Term]string) map[rdf.Term]rdf.Term {
	owners := map[rdf.Term]rdf.Term{}
	for membership := range metaclasses {
		member := firstIRI(graph, membership, pOwnedMemberElement, pOwnedRelatedElement)
		owner := firstIRI(graph, membership, pMembershipOwningNamespace, pOwningRelatedElement)
		if member.Value != "" && owner.Value != "" {
			owners[member] = owner
		}
	}
	return owners
}

// endReferences holds the source end and the target end of a succession and the features they reference.
func endReferences(graph *rdf.Graph, metaclasses map[rdf.Term]string, succession rdf.Term) (ends, referenced [2]rdf.Term) {
	at := 0
	for _, membership := range graph.ObjectsView(succession, rdf.SysML+pOwnedRelationship) {
		if rdf.LocalName(metaclasses[membership]) != mEndFeatureMembership || at == len(referenced) {
			continue
		}
		ends[at] = firstIRI(graph, membership, pOwnedMemberElement, pOwnedRelatedElement)
		for _, relationship := range graph.ObjectsView(ends[at], rdf.SysML+pOwnedRelationship) {
			if rdf.LocalName(metaclasses[relationship]) == mReferenceSubsetting {
				referenced[at] = firstIRI(graph, relationship, pReferencedFeature, pSubsettedFeature, pGeneral)
			}
		}
		at++
	}
	return ends, referenced
}

// listedCount is how many members a succession's document lists for a collection, and whether it lists any.
func listedCount(graph *rdf.Graph, subject rdf.Term, property string) (int, bool) {
	if listed, ok := graph.Object(subject, rdf.AnnotationJSON+property); ok && listed.IsLiteral() {
		if members, err := rdf.ParseCollectionJSON(listed.Value); err == nil {
			return len(members), true
		}
	}
	count := len(graph.ObjectsView(subject, rdf.SysML+property))
	return count, count > 0
}

// omitsDerivedNames reports an element-form graph none of whose elements states a name it does not declare.
func omitsDerivedNames(graph *rdf.Graph) bool {
	if !externalElementForm(graph) {
		return false
	}
	return !slices.ContainsFunc(graph.SubjectsView(), func(subject rdf.Term) bool {
		return graph.HasProperty(subject, rdf.SysML+pName) && !graph.HasProperty(subject, rdf.SysML+pDeclaredName)
	})
}

// wantSuccessions records what the graph states of the ends of the successions each body owns, in the
// order it owns them, for chooseNames to check against the successions its notation reads back as.
func (d *decoder) wantSuccessions() {
	at := make(map[*element]int, len(d.written))
	for _, w := range d.written {
		at[w.el] = w.where.start
	}
	for _, owner := range d.byIRI {
		var owned []wantedSuccession
		successions := slices.DeleteFunc(slices.Clone(owner.children), func(el *element) bool { return el.metaclass != mSuccession })
		// The notation read back owns them in the order they are written, where each is written as a member.
		placed := !slices.ContainsFunc(successions, func(el *element) bool { _, ok := at[el]; return !ok })
		if placed {
			slices.SortStableFunc(successions, func(a, b *element) int { return cmp.Compare(at[a], at[b]) })
		} else if positionalName(d.writtenQName(owner)) {
			continue
		}
		for _, el := range successions {
			subject := rdf.IRI(el.iri)
			want := wantedSuccession{related: -1}
			for i, property := range []string{pSourceFeature, pTargetFeature} {
				end := firstIRI(d.graph, subject, property)
				if end.Value == "" {
					continue
				}
				if target, err := d.referencedElement(end.Value); err == nil {
					*[]*string{&want.source, &want.target}[i] = target.qname
				}
			}
			// A body owned through a member named by its place has only its successions' ends compared.
			if d.graph.HasProperty(subject, rdf.SysML+pRelatedFeature) && !positionalName(d.writtenQName(owner)) {
				want.related = len(d.graph.ObjectsView(subject, rdf.SysML+pRelatedFeature))
			}
			stated := d.documentEnds[el.iri]
			want.twice, want.unresolved = stated.twice, stated.unrelated
			for i, referenced := range stated.besideUndeclared {
				if referenced.Value == "" {
					continue
				}
				if _, beside := d.namedByAnyStart(el, referenced); !beside {
					want.unresolved[i] = false
				}
				want.undecided[i] = want.unresolved[i]
			}
			owned = append(owned, want)
		}
		if name := d.writtenQName(owner); len(owned) > 0 {
			d.wanted.successions[name] = owned
		}
	}
}

// checkExtensionNamespace refuses a graph written with the pre-rename extension
// namespace. Its properties would otherwise read as absent and the elements they
// describe would be written back without them.
func checkExtensionNamespace(graph *rdf.Graph) error {
	for _, triple := range graph.Triples() {
		for _, term := range []rdf.Term{triple.Subject, triple.Predicate, triple.Object} {
			if term.Kind() == rdf.TermIRI && strings.HasPrefix(term.Value, rdf.LegacyExtension) {
				return legacyNamespaceError(term.Value)
			}
		}
		if strings.HasPrefix(triple.Object.Datatype(), rdf.LegacyExtension) {
			return legacyNamespaceError(triple.Object.Datatype())
		}
	}
	return nil
}

func legacyNamespaceError(iri string) error {
	return &UnsupportedError{
		What: fmt.Sprintf("the term <%s>", iri),
		Note: fmt.Sprintf("it is in the pre-rename extension namespace %s, which this version does not read; convert the model from source again to write %s", rdf.LegacyExtension, rdf.OpenSysML),
	}
}

// supersededPredicates are properties an earlier version wrote for metadata
// annotations and portions, each with the term that carries the same fact now.
var supersededPredicates = map[string]string{
	rdf.OpenSysML + "prefixMetadata": "an owned sysml:MetadataUsage with sysx:declaredKeyword \"#\"",
	rdf.SysML + "annotates":          sysmlPrefix + pAnnotatedElement,
	rdf.SysML + "isSnapshot":         sysmlPrefix + pPortionKind + " \"snapshot\"",
	rdf.SysML + "isTimeslice":        sysmlPrefix + pPortionKind + " \"timeslice\"",
}

// checkSupersededPredicates refuses a graph stating a fact with a predicate
// this version no longer reads, which would otherwise be dropped.
func checkSupersededPredicates(graph *rdf.Graph) error {
	for _, triple := range graph.Triples() {
		now, superseded := supersededPredicates[triple.Predicate.Value]
		if !superseded || triple.Predicate.Kind() != rdf.TermIRI {
			continue
		}
		return &UnsupportedError{
			What: fmt.Sprintf("the property <%s> of <%s>", triple.Predicate.Value, triple.Subject.Value),
			Note: fmt.Sprintf("an earlier version wrote this fact this way; it is now %s, which this version reads, so convert the model from source again", now),
		}
	}
	return nil
}

// removedDeferNote says what a graph recording the removed `defer <event>;`
// extension is to be written as instead.
const removedDeferNote = "it records the OpenSysML `defer <event>;` extension, which was removed; " +
	"SysML v2 has no deferral notation, so model the deferred signal in source with an ordered buffer " +
	"(`item deferred : Sig[*] ordered;`), a do action whose accept loop keeps each occurrence while the " +
	"state is active, and an exit action that sends each kept occurrence to self " +
	"(docs/reference/sysml-v1-migration.md, Deferred signals), then convert the model again"

// checkRemovedNotation refuses a graph carrying the terms an earlier mapping
// wrote for notation the language no longer has — a sysx:DeferMember or a
// sysx:deferredEvent — which would otherwise be dropped or refused as a
// metaclass with no notation, neither of which tells the reader what to do.
func checkRemovedNotation(graph *rdf.Graph) error {
	for _, triple := range graph.Triples() {
		switch {
		case triple.Predicate.Value == rdf.RDFType && triple.Object.IsIRI() && triple.Object.Value == rdf.OpenSysML+mDeferMember:
			return &UnsupportedError{
				What: fmt.Sprintf("the element <%s> of type sysx:%s", triple.Subject.Value, mDeferMember),
				Note: removedDeferNote,
			}
		case triple.Predicate.Kind() == rdf.TermIRI && triple.Predicate.Value == rdf.OpenSysML+xDeferredEvent:
			return &UnsupportedError{
				What: fmt.Sprintf("the property sysx:%s of <%s>", xDeferredEvent, triple.Subject.Value),
				Note: removedDeferNote,
			}
		}
	}
	return nil
}

// checkTypes settles the one metaclass each subject is written as, keyed by
// subject. An rdf:type that is no term of the SysML vocabulary or of this
// mapping's extension is refused: a class of another vocabulary names no
// metaclass, whatever its local name. A subject stating several classes is
// the one of them that is a subclass of every other; rdf:type statements are
// unordered, so the classes are gathered before any is judged.
func checkTypes(graph *rdf.Graph) (map[rdf.Term]string, error) {
	stated := map[rdf.Term][]string{}
	var subjects []rdf.Term
	for _, triple := range graph.Triples() {
		if triple.Predicate.Value != rdf.RDFType {
			continue
		}
		class := triple.Object
		if !class.IsIRI() || !isVocabularyTerm(class.Value) {
			return nil, &UnsupportedError{
				What: fmt.Sprintf("the subject <%s>", triple.Subject.Value),
				Note: fmt.Sprintf("its rdf:type %s is not a class of the SysML vocabulary (%s) or of this mapping's extension (%s), so it names no metaclass to write", class.String(), rdf.SysML, rdf.OpenSysML),
			}
		}
		if _, seen := stated[triple.Subject]; !seen {
			subjects = append(subjects, triple.Subject)
		}
		stated[triple.Subject] = append(stated[triple.Subject], class.Value)
	}
	metaclasses := make(map[rdf.Term]string, len(stated))
	for _, subject := range subjects {
		class, ok := ontology.MostSpecific(stated[subject])
		if !ok {
			return nil, &UnsupportedError{
				What: fmt.Sprintf("the subject <%s>", subject.Value),
				Note: fmt.Sprintf("its rdf:types %s include none that is a subclass of all the others, so they name no single metaclass to write", classList(stated[subject])),
			}
		}
		metaclasses[subject] = class
	}
	return metaclasses, nil
}

// metaclass returns the local name of the class subject is written as, or ""
// when it states none.
func (d *decoder) metaclass(subject rdf.Term) string {
	return rdf.LocalName(d.metaclasses[subject])
}

// isVocabularyTerm reports whether iri is a namespace this mapping reads followed
// by a bare local name, so that the name the decoder classifies by is the term.
func isVocabularyTerm(iri string) bool {
	local := rdf.LocalName(iri)
	return local != "" && (iri == rdf.SysML+local || iri == rdf.OpenSysML+local)
}

// checkLiterals refuses a literal whose datatype its property does not take
// ("3"^^xsd:integer as a name) or whose text is outside it ("false"^^xsd:int).
func checkLiterals(graph *rdf.Graph, metaclasses map[rdf.Term]string) error {
	for _, triple := range graph.Triples() {
		object := triple.Object
		if !object.IsLiteral() || !mappingPredicate(triple.Predicate.Value) {
			continue
		}
		if object.Lang() != "" {
			return literalError(triple, "a language-tagged literal is an rdf:langString, and no property this mapping reads takes one")
		}
		allowed := literalDatatypes(rdf.LocalName(metaclasses[triple.Subject]), triple.Predicate.Value)
		if !slices.Contains(allowed, object.Datatype()) {
			return literalError(triple, fmt.Sprintf("%s takes %s", curie(triple.Predicate.Value), datatypeList(allowed)))
		}
		if !inLexicalSpace(object.Datatype(), object.Value) {
			return literalError(triple, fmt.Sprintf("%q is not in the lexical space of %s", object.Value, curie(object.Datatype())))
		}
		if object.Datatype() == rdf.XSD+"int" {
			if _, err := strconv.ParseInt(object.Value, 10, 32); err != nil {
				return literalError(triple, fmt.Sprintf("%q is outside the value space of xsd:int, -2147483648 to 2147483647", object.Value))
			}
		}
		if isIndexProperty(triple.Predicate.Value) {
			if n, err := strconv.ParseInt(object.Value, 10, strconv.IntSize); err != nil || n < 0 {
				return literalError(triple, fmt.Sprintf("an index is a position counted from 0 up to %d, and %s is not one this tool can order by", math.MaxInt, object.Value))
			}
		}
	}
	return nil
}

// multiValuedProperties are the sysx: properties the decoder reads every value
// of. Every other sysx: property is read once, so a second value is dropped.
var multiValuedProperties = map[string]bool{
	xBodyMember:     true,
	xBodyParameter:  true,
	xEffectMember:   true,
	xNote:           true,
	xRelatedFeature: true,
}

// singleValued reports a property the decoder reads one value of: every sysx:
// property not listed above, the ontology's boolean `is…` flags and its portion kind.
func singleValued(predicate string) bool {
	name := rdf.LocalName(predicate)
	switch {
	case strings.HasPrefix(predicate, rdf.OpenSysML):
		return !multiValuedProperties[name]
	case strings.HasPrefix(predicate, rdf.SysML):
		return strings.HasPrefix(name, "is") || name == pPortionKind
	}
	return false
}

// checkCardinality refuses a subject stating a single-valued property twice
// with different objects, since only one of them could be written.
func checkCardinality(graph *rdf.Graph) error {
	type statement struct{ subject, predicate rdf.Term }
	first := map[statement]rdf.Term{}
	for _, triple := range graph.Triples() {
		predicate := triple.Predicate.Value
		if !singleValued(predicate) {
			continue
		}
		key := statement{triple.Subject, triple.Predicate}
		if seen, ok := first[key]; !ok {
			first[key] = triple.Object
		} else if seen != triple.Object {
			return &UnsupportedError{
				What: fmt.Sprintf("the subject <%s>", triple.Subject.Value),
				Note: fmt.Sprintf("it states %s twice, as %s and %s, and the property holds one value, so one of them would be dropped",
					curie(predicate), termText(seen), termText(triple.Object)),
			}
		}
	}
	return nil
}

// checkValueFlags refuses sysml:isDefault or sysml:isInitial, whatever its value,
// on a subject with no sysml:value, since the flags spell a feature value's operator.
func checkValueFlags(graph *rdf.Graph) error {
	featureValues := featureValueIndex(graph, nil, graph.Subjects())
	for _, triple := range graph.Triples() {
		predicate := triple.Predicate.Value
		if predicate != rdf.SysML+pIsDefault && predicate != rdf.SysML+pIsInitial {
			continue
		}
		if graph.HasProperty(triple.Subject, rdf.SysML+pValue) ||
			graph.Type(triple.Subject) == rdf.SysML+mFeatureValue {
			continue
		}
		if membership, ok := featureValues[triple.Subject.Value]; ok &&
			graph.HasProperty(membership, rdf.SysML+pValue) {
			continue
		}
		return &UnsupportedError{
			What: fmt.Sprintf("the subject <%s>", triple.Subject.Value),
			Note: fmt.Sprintf("it states %s without a sysml:value, and the flag is the operator of a feature value, so there is nothing to write it on", curie(predicate)),
		}
	}
	return nil
}

// featureValueIndex maps each feature to its typed FeatureValue membership.
func featureValueIndex(graph *rdf.Graph, metaclasses map[rdf.Term]string, subjects []rdf.Term) map[string]rdf.Term {
	index := map[string]rdf.Term{}
	classOf := func(subject rdf.Term) string {
		if metaclasses != nil {
			if metaclass := metaclasses[subject]; metaclass != "" {
				return rdf.LocalName(metaclass)
			}
		}
		return strings.TrimPrefix(graph.Type(subject), rdf.SysML)
	}
	for _, subject := range subjects {
		if classOf(subject) == mFeatureValue {
			for _, feature := range graph.Objects(subject, rdf.SysML+pFeatureWithValue) {
				if feature.IsIRI() {
					index[feature.Value] = subject
				}
			}
		}
		for _, property := range []string{pOwnedMembership, pOwnedRelationship} {
			for _, membership := range graph.Objects(subject, rdf.SysML+property) {
				if membership.IsIRI() && classOf(membership) == mFeatureValue {
					if _, exists := index[subject.Value]; !exists {
						index[subject.Value] = membership
					}
				}
			}
		}
	}
	return index
}

func isIndexProperty(iri string) bool {
	if !strings.HasPrefix(iri, rdf.OpenSysML) {
		return false
	}
	switch rdf.LocalName(iri) {
	case xMemberIndex, xArgumentIndex, xEndIndex, xNoteToken:
		return true
	}
	return false
}

// IsSourceRangeProperty reports whether iri is one of the four integers that
// place a declaration in its document: layout, which reading ignores.
func IsSourceRangeProperty(iri string) bool {
	if !strings.HasPrefix(iri, rdf.OpenSysML) {
		return false
	}
	switch rdf.LocalName(iri) {
	case xSourceLine, xSourceColumn, xSourceEndLine, xSourceEndColumn:
		return true
	}
	return false
}

// termText spells a term as Turtle does, for a diagnostic.
func termText(term rdf.Term) string {
	if term.IsIRI() {
		return "<" + term.Value + ">"
	}
	literal := rdf.String(term.Value).String()
	switch {
	case term.Lang() != "":
		return literal + "@" + term.Lang()
	case term.Datatype() != "":
		return literal + "^^" + curie(term.Datatype())
	}
	return literal
}

// Lexical spaces per XML Schema Part 2 §3.3; owl:real, which defines none,
// takes a finite xsd:double's.
var (
	booleanLexical = regexp.MustCompile(`^(true|false|1|0)$`)
	integerLexical = regexp.MustCompile(`^[+-]?[0-9]+$`)
	decimalLexical = regexp.MustCompile(`^[+-]?([0-9]+(\.[0-9]*)?|\.[0-9]+)$`)
	realLexical    = regexp.MustCompile(`^[+-]?([0-9]+(\.[0-9]*)?|\.[0-9]+)([eE][+-]?[0-9]+)?$`)
	doubleLexical  = regexp.MustCompile(`^([+-]?([0-9]+(\.[0-9]*)?|\.[0-9]+)([eE][+-]?[0-9]+)?|[+-]?INF|NaN)$`)
)

func inLexicalSpace(datatype, value string) bool {
	switch datatype {
	case rdf.XSD + "boolean":
		return booleanLexical.MatchString(value)
	case rdf.XSD + "integer", rdf.XSD + "int":
		return integerLexical.MatchString(value)
	case rdf.XSD + "decimal":
		return decimalLexical.MatchString(value)
	case rdf.OWL + "real":
		return realLexical.MatchString(value)
	case rdf.XSD + "double", rdf.XSD + "float":
		return doubleLexical.MatchString(value)
	}
	return true
}

func literalError(triple rdf.Triple, why string) error {
	return &UnsupportedError{
		What: fmt.Sprintf("the literal %s stated by <%s> %s", termText(triple.Object), triple.Subject.Value, curie(triple.Predicate.Value)),
		Note: why,
	}
}

func mappingPredicate(iri string) bool {
	return strings.HasPrefix(iri, rdf.SysML) || strings.HasPrefix(iri, rdf.OpenSysML)
}

// The datatypes a literal may carry, by what its property holds: "" is a plain
// literal, notation a name or expression text standing in for an element.
var (
	stringLiterals   = []string{"", rdf.XSD + "string"}
	notationLiterals = []string{"", rdf.XSD + "string", rdf.OpenSysML + dtExpression}
	booleanLiterals  = []string{rdf.XSD + "boolean"}
	integerLiterals  = []string{rdf.XSD + "integer", rdf.XSD + "int"}
	realLiterals     = []string{rdf.XSD + "decimal", rdf.OWL + "real", rdf.XSD + "double", rdf.XSD + "float"}
	boundLiterals    = append(append([]string{}, notationLiterals...), integerLiterals...)
)

// literalDatatypes lists the datatypes a literal of the property may carry on a
// subject of the metaclass: the ontology's range where the metaclass declares
// the property, else what this mapping writes there.
func literalDatatypes(metaclass, predicate string) []string {
	name := rdf.LocalName(predicate)
	if strings.HasPrefix(predicate, rdf.SysML) {
		if declared := declaredLiteralDatatypes(metaclass, name); declared != nil {
			return declared
		}
	}
	switch {
	case isIndexProperty(predicate), IsSourceRangeProperty(predicate):
		return integerLiterals
	case strings.HasPrefix(name, "is"), name == xHasBody, name == xStatedDefaults, name == xDeclaredID, name == xDeclaredIDAbout, name == xHasEffect, name == xBracedEffect, name == xConjugatedTyping, name == xSourceMultiplicityBeforeThen,
		name == xNoteOwnLine, name == xNoteTail, name == xNoteTrailing:
		return booleanLiterals
	case strings.HasPrefix(predicate, rdf.SysML) && (name == pLowerBound || name == pUpperBound):
		// A feature's bound is an Expression the notation also states as a bare number.
		return boundLiterals
	case strings.HasPrefix(predicate, rdf.SysML):
		return notationLiterals
	}
	return stringLiterals
}

// declaredLiteralDatatypes reads the ontology's range for a property on the
// metaclass, or on every metaclass declaring it when the subject's class is
// none the ontology knows. A known class that does not declare the property
// carries it as this mapping writes it, so nil is returned for the caller's default.
func declaredLiteralDatatypes(metaclass, name string) []string {
	_, known := ontology.LookupClass(metaclass)
	var allowed []string
	for _, property := range ontology.LookupProperty(name) {
		if known && !ontology.IsAncestorOrSelf(metaclass, property.DefiningClass) {
			continue
		}
		allowed = append(allowed, rangeLiterals(property)...)
	}
	return slices.Compact(slices.Sorted(slices.Values(allowed)))
}

func rangeLiterals(property ontology.Property) []string {
	if property.Kind == ontology.ObjectProperty {
		return notationLiterals
	}
	switch property.Range {
	case rdf.XSD + "boolean":
		return booleanLiterals
	case rdf.XSD + "int":
		return integerLiterals
	case rdf.OWL + "real":
		return realLiterals
	}
	return stringLiterals
}

// datatypeList words the datatypes literalDatatypes lists: a plain literal and
// xsd:string as one.
func datatypeList(datatypes []string) string {
	var names []string
	if slices.Contains(datatypes, "") {
		names = append(names, "a string")
	}
	for _, datatype := range datatypes {
		if datatype != "" && datatype != rdf.XSD+"string" {
			names = append(names, curie(datatype))
		}
	}
	return strings.Join(names, " or ")
}

// curie abbreviates an IRI with the prefix the mapping writes it under.
func curie(iri string) string {
	for _, ns := range [...]struct{ prefix, iri string }{
		{"sysml", rdf.SysML}, {"sysx", rdf.OpenSysML}, {"xsd", rdf.XSD}, {"owl", rdf.OWL},
	} {
		if strings.HasPrefix(iri, ns.iri) {
			return ns.prefix + ":" + strings.TrimPrefix(iri, ns.iri)
		}
	}
	return "<" + iri + ">"
}

// membership is one materialized membership of the graph: the namespace it
// belongs to and the member it owns. A membership is not written back as a
// declaration — the notation states it by nesting the member in its owner — so
// it is read as the ownership edge it stands for rather than as an element.
type membership struct {
	iri    string
	owner  string
	member string
}

type decoder struct {
	graph *rdf.Graph
	// spelledOutTyping is the body member whose typing is written `defined by`, where `:`
	// would read back as the body's shorthand parameter.
	spelledOutTyping string
	// unrecordedLanguage is the grammar a graph recording none is written in; "" is SysML.
	unrecordedLanguage string
	// documentEnds is what the document stated of the ends of its successions before it was normalized.
	documentEnds map[string]documentEnds
	// namesOmitted holds an element-form document that states no derived name, so that an element without
	// one is not thereby unnamed.
	namesOmitted bool
	// statedNames are the subjects whose sysml:qualifiedName the graph itself
	// stated, as against one derived for it; only a stated positional name
	// (`Owner::@3`) places its member.
	statedNames map[string]bool
	// metaclasses is the class each subject is written as, settled by checkTypes.
	metaclasses map[rdf.Term]string
	byIRI       map[string]*element
	// byID keys the subjects on their element id, which is their identity; a
	// scoped graph may repeat an id across scopes, and dupID marks those.
	byID  map[string]*element
	dupID map[string]bool
	// memberships is keyed by membership IRI, and owningMembership by the IRI of
	// the member each one owns.
	memberships      map[string]membership
	owningMembership map[string]membership
	// rootMemberships is the root each membership a document wrapper would mint owns, by its IRI.
	rootMemberships map[string]rdf.Term
	nodeMemberships map[string]membership
	nodeMembership  map[string]bool
	expressionNodes map[string]bool
	// openBodyMembers are the expression-body members being written, by IRI.
	openBodyMembers      map[string]bool
	featureValues        map[string]rdf.Term
	portDefinitions      portDefinitionIndex
	referenceSubsettings map[string][]rdf.Term
	// chainOwned indexes the FeatureChaining elements by the chain feature
	// each names its owningRelatedElement, built on first lookup.
	chainOwned map[string][]rdf.Term
	// parameterOwned indexes the ParameterMembership elements by the namespace
	// each names as its own, built on first lookup.
	parameterOwned map[string][]rdf.Term
	// flowEndOwned is the first sysml:FlowEnd each owner holds by the end's own
	// statement of it; built when a `message` keyword is first checked.
	flowEndOwned map[string]rdf.Term
	// byQName keys the elements' qualified names on their canonical form, built
	// on first lookup.
	byQName map[string]string
	// prefixed marks the elements whose head wrote their `#M` annotations.
	prefixed map[*element]bool
	// names is the spelling chosen for each reference; while nil, references are
	// written fully qualified. wanted notes what was written for chooseNames.
	names  *nameChoices
	wanted *wanted
	// printed and usedExpr are written as source text in this pass and rebuilt
	// canonically; demoted and demotedExpr had their text proved stale earlier.
	// holders answers blame's reverse lookups over graph for one demoteStale pass.
	holders holderIndex
	printed map[*element]bool
	// aboutWritten are the nodes whose identity the body they are a member of states about them.
	aboutWritten map[*element]bool
	rebuilt      map[*element]bool
	demoted      map[*element]bool
	usedExpr     map[string]bool
	demotedExpr  map[string]bool
	// folded maps a succession written as the `then` ahead of its target to
	// that target, whose notation states it.
	folded map[*element]*element
	// implied counts the normative ids this pass left to the library text to
	// derive; explicit, once set, writes them as annotations instead.
	implied  int
	explicit bool
	// library is the bundled library document the graph is a version of, if any;
	// its notation is read in that document's place.
	library         string
	librarySnapshot *Library
	// libraryRefs holds the library elements references reached by normative id.
	libraryRefs         map[string]*element
	libraryCatalog      *identity.Catalog
	importedMemberships map[string]*identity.LibraryElement
	ambiguousImports    map[string]bool
	warn                func(string)
	// written records where each element landed in this pass's notation, the
	// members of one ahead of it.
	written []writing
	// bodyAt records where a rebuilt element's body members landed in its own
	// notation, for its notes to be put back around them.
	bodyAt map[*element]region
	// nl is the line ending rebuilt notation is written with.
	nl string
	// identityHidden caches identityPackageHidden once identityHiddenKnown is set.
	identityHidden, identityHiddenKnown bool
}

// newline is the line ending most of the stored element text uses, as the
// formatter decides it; an expression's text lies inside its element's.
func (d *decoder) newline() string {
	crlf, lf := 0, 0
	for _, subject := range d.graph.Subjects() {
		if d.isExpressionNode(subject) || d.nodeMembership[subject.Value] || d.isNodeMembership(subject) {
			continue
		}
		for _, property := range []string{xSourceText, xSourceTail} {
			if text, ok := d.graph.Lexical(subject, rdf.OpenSysML+property); ok {
				crlf += strings.Count(text, "\r\n")
				lf += strings.Count(text, "\n")
			}
		}
	}
	if crlf > lf-crlf {
		return "\r\n"
	}
	return "\n"
}

// writing is the range of the notation one element was written over.
type writing struct {
	el    *element
	where region
}

// build reads every subject into an element and links it to its owner,
// returning the elements that have no owner in the graph. Memberships are read
// first: they are what tells an owned Expression from an expression node, and
// what owns an element whose graph states ownership from the membership alone.
func (d *decoder) build() ([]*element, error) {
	stubs, err := d.libraryStubs()
	if err != nil {
		return nil, err
	}
	for _, subject := range d.graph.Subjects() {
		if stubs[subject.Value] {
			continue
		}
		if d.isMembership(subject) {
			if err := d.readMembership(subject); err != nil {
				return nil, err
			}
		}
	}
	var order []*element
	for _, subject := range d.graph.Subjects() {
		if d.isNote(subject) {
			if _, ok := d.graph.Lexical(subject, rdf.OpenSysML+xNoteText); !ok {
				return nil, &UnsupportedError{What: fmt.Sprintf("the note <%s>", subject.Value),
					Note: "it states no sysx:noteText, so it cannot be written back"}
			}
			continue
		}
		if stubs[subject.Value] || d.isMembership(subject) || d.isExpressionNode(subject) || d.isFilterPackageNode(subject) {
			// A node of an expression graph belongs to the declaration that holds
			// the expression, not to an element of its own; so does a filter package.
			continue
		}
		el, err := d.readElement(subject)
		if err != nil {
			return nil, err
		}
		order = append(order, el)
	}
	if err := d.checkMembershipEnds(); err != nil {
		return nil, err
	}
	roots, err := d.linkOwners(order)
	if err != nil {
		return nil, err
	}
	for _, el := range order {
		if el.metaclass == mMembership || el.metaclass == mSuccession {
			el.membershipKeyword = d.membershipKeyword(el)
		}
	}
	for _, el := range order {
		if err := d.verifyCovered(el); err != nil {
			return nil, err
		}
	}
	if err := d.verifyNormativeNodes(); err != nil {
		return nil, err
	}
	if err := d.checkStatedMembershipEnds(); err != nil {
		return nil, err
	}
	if err := d.checkStatedImportEnds(); err != nil {
		return nil, err
	}
	if err := d.checkReferences(); err != nil {
		return nil, err
	}
	for _, el := range order {
		// A minted subaction membership takes the position of the one action it owns.
		if el.metaclass == mSubaction && !el.indexStated && !el.positional && len(el.children) == 1 {
			el.memberIndex, el.indexStated, el.positional = el.children[0].memberIndex, el.children[0].indexStated, el.children[0].positional
		}
	}
	d.sortByIndex(roots)
	d.groupByDocument(roots)
	seatDocumentRoots(roots)
	// Placing a member walks up to its root, so a cycle of owners is reported first.
	if err := d.checkReachable(roots, order); err != nil {
		return nil, err
	}
	for _, el := range order {
		d.sortByIndex(el.children)
		d.statedFirstDone(el.children)
	}
	d.nameMembers(roots, "")
	var kept []*element
	for _, el := range roots {
		if !d.transparentRoot(el) {
			kept = append(kept, el)
		}
	}
	return kept, nil
}

// readElement reads a subject's identity into an element and indexes it.
func (d *decoder) readElement(subject rdf.Term) (*element, error) {
	metaclass := d.metaclass(subject)
	if metaclass == "" {
		return nil, &UnsupportedError{
			What: fmt.Sprintf("the subject <%s>", subject.Value),
			Note: "it has no rdf:type, so there is no way to tell what to write",
		}
	}
	el := &element{
		iri:         subject.Value,
		metaclass:   metaclass,
		memberIndex: intOf(d.graph, subject, rdf.OpenSysML+xMemberIndex),
	}
	el.indexStated = d.graph.HasProperty(subject, rdf.OpenSysML+xMemberIndex)
	el.trailing = !el.indexStated && d.isResultExpression(el)
	el.qname, _ = addressOf(d.graph, subject)
	el.address = el.qname
	if !el.indexStated && !el.trailing && d.statedNames[subject.Value] {
		if n, ok := positionalIndex(d.graph, subject); ok {
			el.memberIndex, el.positional = n, true
		}
		if el.positional {
			el.afterDone = d.thenDone(subject)
		}
	}
	// The identity key. An old graph without sysml:elementId is keyed on
	// the encoding of its name, which is what its IRIs carry.
	if id, ok := d.stringOf(el, rdf.SysML+pElementID); ok {
		el.elementID = id
	} else {
		el.elementID = rdf.EncodeElementID(el.qname)
	}
	el.declaredID = d.boolOf(el, rdf.OpenSysML+xDeclaredID)
	el.declaredAbout = d.boolOf(el, rdf.OpenSysML+xDeclaredIDAbout)
	el.projectID, _ = d.stringOf(el, rdf.OpenSysML+xProjectID)
	el.branch, _ = d.stringOf(el, rdf.OpenSysML+xBranch)
	el.org, _ = d.stringOf(el, rdf.OpenSysML+xOrg)
	d.byIRI[el.iri] = el
	if prior, seen := d.byID[el.elementID]; seen && prior != el {
		d.dupID[el.elementID] = true
	} else {
		d.byID[el.elementID] = el
	}
	return el, nil
}

// linkOwners links each element to its owner, returning those with none.
func (d *decoder) linkOwners(order []*element) ([]*element, error) {
	var roots []*element
	for _, el := range order {
		parent, err := d.ownerOf(el)
		if err != nil {
			return nil, err
		}
		if parent != nil && d.transparentRoot(parent) {
			parent = nil
		}
		if parent == nil {
			roots = append(roots, el)
			continue
		}
		el.owner = parent
		parent.children = append(parent.children, el)
		implied, err := d.normativeImplied(el, parent)
		if err != nil {
			return nil, err
		}
		el.implied = implied
		el.inExpression = mappingExpressionBodyMemberSubject(d.graph, rdf.IRI(el.iri))
		if !el.implied && !el.inExpression && mappingExpressionBodyMemberSubject(d.graph, rdf.IRI(parent.iri)) {
			// The expression writes its member's head and body members only.
			return nil, &UnsupportedError{
				What: fmt.Sprintf("the element <%s>", el.iri),
				Note: "a member of an expression's body owns it, and it restates nothing that member's notation writes, so it would be dropped; " + rdfLimitationsNote,
			}
		}
	}
	return roots, nil
}

// transparentRoot reports whether el is a document wrapper no notation
// prints, as the pilot and the toolkit wrap a document's roots in one.
func (d *decoder) transparentRoot(el *element) bool {
	return el.owner == nil && transparentRootSubject(d.graph, rdf.IRI(el.iri))
}

// isMembership reports whether a subject states ownership rather than a
// declaration of its own: an OwningMembership with no qualified name. One with
// a name, such as a state's entry membership, is written as the member it is.
func (d *decoder) isMembership(subject rdf.Term) bool {
	metaclass := d.metaclass(subject)
	// A state's subaction membership is written as its keyword, so it is an element of the tree;
	// so is a `filter` member, whatever form its id takes.
	return metaclass != "" && metaclass != mSubaction && !d.filterMember(subject) && (metaclass == mFeatureValue || metaclass == mParameterMembership ||
		ontology.IsAncestorOrSelf(metaclass, mOwningMembership) || d.prefixAnnotation(subject)) &&
		!hasAddress(d.graph, subject)
}

// filterMember reports whether subject is the membership a `filter` member is, rather than a
// condition of the filter package an `import P::*[…]` owns.
func (d *decoder) filterMember(subject rdf.Term) bool {
	if d.metaclass(subject) != mElementFilterMembership {
		return false
	}
	owner, ok := d.graph.Object(subject, rdf.SysML+pMembershipOwningNamespace)
	if !ok {
		owner, ok = d.graph.Object(subject, rdf.SysML+pOwningRelatedElement)
	}
	return ok && !d.isFilterPackageNode(owner)
}

// prefixAnnotation reports whether subject is the Annotation by which a
// relationship owns its prefix metadata (SysML-textual-bnf PrefixMetadataAnnotation):
// it states ownership as an OwningMembership does, through its related elements.
func (d *decoder) prefixAnnotation(subject rdf.Term) bool {
	if d.metaclass(subject) != mAnnotation {
		return false
	}
	annotating, ok := d.graph.Object(subject, rdf.SysML+pAnnotatingElement)
	if !ok || d.metaclass(annotating) != usageMetaclass[ast.UsageMetadata] {
		return false
	}
	owned, ok := d.graph.Object(subject, rdf.SysML+pOwnedRelatedElement)
	return ok && owned == annotating
}

// isNodeMembership identifies membership objects that own expression parts.
func (d *decoder) isNodeMembership(subject rdf.Term) bool {
	if d.nodeMembership[subject.Value] {
		return true
	}
	metaclass := d.metaclass(subject)
	owner, _, _ := d.agreedObject(subject, "the node membership", "owner",
		pMembershipOwningNamespace, pOwningRelatedElement)
	// A result expression of a calc or constraint body is the element's member;
	// one owned by an expression body node is part of that expression.
	if metaclass == mResultExpressionMembership {
		return d.expressionOwner(owner)
	}
	member, _, _ := d.agreedObject(subject, "the node membership", "member",
		pMemberElement, pOwnedMemberElement, pOwnedMemberFeature, pOwnedMemberParameter, pOwnedRelatedElement, pOwnedResultExpression)
	// The chain an assignment owns as its written target is part of its head (assignmentTargetMember).
	if metaclass == mOwningMembership && d.metaclass(owner) == mAssignment && d.graph.Has(rdf.Triple{Subject: owner, Predicate: rdf.OpenSysMLTerm(xTarget), Object: member}) {
		return true
	}
	if MappingMembershipMemberIsElement(d.graph, subject, member) {
		return false
	}
	// An expression-metaclass member that carries a qualified name is a member
	// element of its own — `in expr keep : T` declares one — not a node.
	if d.isExpressionIRI(member) || expressionMetaclasses[d.metaclass(member)] &&
		!hasAddress(d.graph, member) {
		return true
	}
	// A `message` owns its ends through ParameterMembership
	// (SysML.xtext MessageEventMember): they are parts of the flow's head, not
	// member elements of their own.
	if metaclass == mParameterMembership && d.metaclass(owner) == usageMetaclass[ast.UsageFlow] &&
		d.metaclass(member) == mEventOccurrenceUsage {
		return true
	}
	if metaclass == mFeatureValue {
		return true
	}
	return d.expressionOwner(owner)
}

// isExpressionIRI reports whether a term belongs to the expression namespace.
func (d *decoder) isExpressionIRI(term rdf.Term) bool {
	return term.IsIRI() && strings.HasPrefix(term.Value, rdf.Expression)
}

// definedEndFeature accepts a derived connector property naming a graph-defined
// end; this writer keeps such properties on the feature the end references.
func (d *decoder) definedEndFeature(term rdf.Term) bool {
	return d.isExpressionIRI(term) && d.metaclass(term) != "" &&
		d.graph.BoolValue(term, rdf.SysML+pIsEnd)
}

// expressionOwner reports whether a term can own an expression parameter.
func (d *decoder) expressionOwner(term rdf.Term) bool {
	return d.isExpressionIRI(term) || expressionMetaclasses[d.metaclass(term)] &&
		!hasAddress(d.graph, term)
}

// readMembership records the ownership edge an OwningMembership stands for. Both
// ends are stated twice in the abstract syntax — once under the membership's own
// name for the property and once under the Relationship's — and either spelling
// is accepted, since a graph from another tool may carry only one; spellings
// that disagree, a literal end, or a second membership claiming the member are
// checkStatedMembershipEnds validates the stated ends of every membership, the named ones an alias
// or `first` writes included: readMembership checks only the structural ones it reads.
func (d *decoder) checkStatedMembershipEnds() error {
	if d.names != nil {
		// A later pass re-reads the graph the first pass validated.
		return nil
	}
	for _, subject := range d.graph.SubjectsView() {
		if !(ontology.IsAncestorOrSelf(d.metaclass(subject), mMembership) || d.nodeMembership[subject.Value]) {
			continue
		}
		var stated string
		for _, property := range []string{pSource, pTarget, pRelatedElement} {
			if _, ok := d.graph.Object(subject, rdf.SysML+property); ok {
				stated = property
				break
			}
		}
		if stated == "" {
			continue
		}
		what := fmt.Sprintf("the membership <%s>", subject.Value)
		owner, hasOwner := d.graph.Object(subject, rdf.SysML+pMembershipOwningNamespace)
		if !hasOwner {
			owner, hasOwner = d.graph.Object(subject, rdf.SysML+pOwningRelatedElement)
		}
		member, hasMember := d.graph.Object(subject, rdf.SysML+pMemberElement)
		if !hasOwner || !hasMember {
			continue
		}
		if !member.IsIRI() {
			return &UnsupportedError{
				What: what,
				Note: fmt.Sprintf("its member is the name %q, which no element of the graph answers to, yet it states sysml:%s — an end needs an element", member.Value, stated),
			}
		}
		if err := d.membershipEndsAgree(subject, what, owner, member); err != nil {
			return err
		}
	}
	return nil
}

// membershipEndsAgree refuses a membership whose stated source, target or relatedElement
// is not the owner, the member, or both in that order (KerML 8.3.2.4.3, 8.3.2.1.3).
// checkStatedImportEnds refuses an Import whose stated source or target disagrees with the owner
// and the one imported element its own properties state (KerML 8.3.2.4.2), on the first pass only.
func (d *decoder) checkStatedImportEnds() error {
	if d.names != nil {
		return nil
	}
	for _, subject := range d.graph.SubjectsView() {
		if !ontology.IsAncestorOrSelf(d.metaclass(subject), mImport) {
			continue
		}
		owner, hasOwner := d.graph.Object(subject, rdf.SysML+pImportOwningNamespace)
		if !hasOwner {
			owner, hasOwner = d.graph.Object(subject, rdf.SysML+pOwningRelatedElement)
		}
		imported := append(d.graph.Objects(subject, rdf.SysML+pImportedNamespace),
			d.graph.Objects(subject, rdf.SysML+pImportedMembership)...)
		// A name the graph has not resolved, or two imported elements, is for the import's own reading.
		want := map[string]rdf.Term{}
		if hasOwner && owner.IsIRI() {
			want[pSource] = owner
		}
		if len(imported) == 1 && imported[0].IsIRI() {
			want[pTarget] = imported[0]
		}
		roles := map[string]string{pSource: "importOwningNamespace", pTarget: "imported namespace or membership"}
		for _, property := range []string{pSource, pTarget} {
			stated := d.graph.Objects(subject, rdf.SysML+property)
			end, ok := want[property]
			if len(stated) == 0 || !ok || slices.Equal(stated, []rdf.Term{end}) {
				continue
			}
			return &UnsupportedError{
				What: fmt.Sprintf("the import <%s>", subject.Value),
				Note: fmt.Sprintf("its sysml:%s is %s, but its %s is <%s>, which an import's ends restate", property, termsText(stated), roles[property], end.Value),
			}
		}
	}
	return nil
}

func (d *decoder) membershipEndsAgree(subject rdf.Term, what string, owner, member rdf.Term) error {
	// A namespace aliasing itself has one related element: the triples are a set.
	related := []rdf.Term{owner, member}
	if owner == member {
		related = related[:1]
	}
	want := map[string][]rdf.Term{pSource: {owner}, pTarget: {member}, pRelatedElement: related}
	for _, property := range []string{pSource, pTarget, pRelatedElement} {
		stated := d.graph.Objects(subject, rdf.SysML+property)
		if len(stated) == 0 {
			continue
		}
		if !slices.Equal(stated, want[property]) {
			return &UnsupportedError{
				What: what,
				Note: fmt.Sprintf("its sysml:%s is %s, but a membership's ends are its owning namespace <%s> and its member <%s>, which its ownership edges state", property, termsText(stated), owner.Value, member.Value),
			}
		}
	}
	return nil
}

func termsText(terms []rdf.Term) string {
	parts := make([]string, 0, len(terms))
	for _, term := range terms {
		if term.IsIRI() {
			parts = append(parts, "<"+term.Value+">")
		} else {
			parts = append(parts, fmt.Sprintf("%q", term.Value))
		}
	}
	return strings.Join(parts, ", ")
}

// refused, since each would drop an edge.
func (d *decoder) readMembership(subject rdf.Term) error {
	what := fmt.Sprintf("the membership <%s>", subject.Value)
	owner, hasOwner, err := d.agreedObject(subject, what, "owning namespace", pMembershipOwningNamespace, pOwningRelatedElement)
	if err != nil {
		return err
	}
	member, hasMember, err := d.agreedObject(subject, what, "member", pMemberElement, pOwnedMemberElement, pOwnedMemberFeature, pOwnedVariantUsage, pOwnedResultExpression, pOwnedRelatedElement)
	if err != nil {
		return err
	}
	if !hasOwner || !hasMember {
		return &UnsupportedError{
			What: fmt.Sprintf("the membership <%s>", subject.Value),
			Note: "a membership states the namespace it belongs to in sysml:membershipOwningNamespace and the element it owns in sysml:memberElement, and this one states one of them or neither",
		}
	}
	if d.prefixAnnotation(subject) {
		// A prefix annotates the relationship that owns it; one naming another
		// element would be written as that owner's prefix and change meaning.
		for _, annotated := range d.graph.Objects(subject, rdf.SysML+pAnnotatedElement) {
			if annotated != owner {
				return &UnsupportedError{
					What: fmt.Sprintf("the annotation <%s>", subject.Value),
					Note: fmt.Sprintf("it annotates <%s> but is owned by <%s>, and a `#` prefix annotates the element it is written on", annotated.Value, owner.Value),
				}
			}
		}
	}
	if err := d.membershipEndsAgree(subject, what, owner, member); err != nil {
		return err
	}
	m := membership{iri: subject.Value, owner: owner.Value, member: member.Value}
	if d.isNodeMembership(subject) {
		d.nodeMemberships[m.member] = m
		d.nodeMembership[m.iri] = true
		return nil
	}
	if other, claimed := d.owningMembership[m.member]; claimed && other.iri != m.iri {
		return &UnsupportedError{
			What: fmt.Sprintf("the membership <%s>", subject.Value),
			Note: fmt.Sprintf("it and <%s> both own <%s>, and an element has one owning membership, so one of them would be dropped", other.iri, m.member),
		}
	}
	d.memberships[m.iri] = m
	d.owningMembership[m.member] = m
	return nil
}

// agreedObject returns the one object the subject, described by what, states
// under any of properties — spellings of the single-valued end named end — or
// an error when they differ or one is a literal.
func (d *decoder) agreedObject(subject rdf.Term, what, end string, properties ...string) (rdf.Term, bool, error) {
	var agreed rdf.Term
	found := false
	for _, property := range properties {
		for _, object := range d.graph.Objects(subject, rdf.SysML+property) {
			switch {
			case !object.IsIRI():
				return rdf.Term{}, false, &UnsupportedError{
					What: what,
					Note: fmt.Sprintf("its %s is the literal %s, and its %s is an element in the graph", curie(rdf.SysML+property), rdf.String(object.Value).String(), end),
				}
			case !found:
				agreed, found = object, true
			case object != agreed:
				return rdf.Term{}, false, &UnsupportedError{
					What: what,
					Note: fmt.Sprintf("it states both <%s> and <%s> as its %s, and every spelling of that end (%s) must name the one element, or one of them is dropped",
						agreed.Value, object.Value, end, curieList(properties)),
				}
			}
		}
	}
	return agreed, found, nil
}

func curieList(properties []string) string {
	curies := make([]string, len(properties))
	for i, property := range properties {
		curies[i] = curie(rdf.SysML + property)
	}
	return strings.Join(curies, ", ")
}

func classList(iris []string) string {
	curies := make([]string, len(iris))
	for i, iri := range iris {
		curies[i] = curie(iri)
	}
	return strings.Join(curies, ", ")
}

// ownerOf returns the element that owns el, or nil when it is a root, reading
// the element's owning membership, the membership's claim, or a bare owner
// triple; spellings that disagree are refused rather than one dropped.
// ownership resolves a usage's owning membership and owner, from the membership
// side when the graph states the edge there alone.
func (d *decoder) ownership(subject rdf.Term) (rdf.Term, rdf.Term) {
	if m, owned := d.owningMembership[subject.Value]; owned {
		return rdf.IRI(m.iri), rdf.IRI(m.owner)
	}
	return graphOwnership(d.graph)(subject)
}

func (d *decoder) ownerOf(el *element) (*element, error) {
	subject, what := rdf.IRI(el.iri), fmt.Sprintf("the element <%s>", el.iri)
	relationship, hasRelationship, err := d.agreedObject(subject, what, "owning relationship", pOwningMembership, pOwningRelationship)
	if err != nil {
		return nil, err
	}
	owner, hasOwner, err := d.agreedObject(subject, what, "owner", pOwningRelatedElement, pOwningNamespace, pOwner)
	if err != nil {
		return nil, err
	}
	ownerIRI := ""
	m, owned := d.owningMembership[el.iri]
	if !owned {
		m, owned = d.nodeMemberships[el.iri]
	}
	switch {
	case hasRelationship:
		// The owning relationship is either a membership standing between the
		// element and its owner, or the owner itself when a relationship owns
		// the element directly, as a state owns its entry action.
		if owned && m.iri != relationship.Value {
			return nil, &UnsupportedError{
				What: what,
				Note: fmt.Sprintf("it states <%s> as its owning relationship while the membership <%s> owns it, and following one would drop the other", relationship.Value, m.iri),
			}
		}
		if owned {
			ownerIRI = m.owner
		} else if _, element := d.byIRI[relationship.Value]; element {
			// A subaction membership is an element of the tree; the action it owns is written under it.
			ownerIRI = relationship.Value
		} else if m, known := d.memberships[relationship.Value]; known {
			ownerIRI = m.owner
		} else {
			ownerIRI = relationship.Value
		}
	case owned:
		ownerIRI = m.owner
	case hasOwner:
		// A relationship a namespace declares — an import, a dependency, a
		// membership — states the element that owns it rather than a membership.
		ownerIRI = owner.Value
	default:
		return nil, nil
	}
	if hasOwner && owner.Value != ownerIRI && !d.ownerDerivedThrough(owner, ownerIRI) {
		return nil, &UnsupportedError{
			What: what,
			Note: fmt.Sprintf("it states <%s> as its owner while its owning relationship puts it under <%s>, and following one would drop the other", owner.Value, ownerIRI),
		}
	}
	parentIRI := ownerIRI
	seenOwners := map[string]bool{}
	for !seenOwners[parentIRI] {
		seenOwners[parentIRI] = true
		if _, known := d.byIRI[parentIRI]; known {
			break
		}
		nodeOwner, node := d.nodeMemberships[parentIRI]
		if !node {
			break
		}
		parentIRI = nodeOwner.owner
	}
	parent, known := d.byIRI[parentIRI]
	if !known {
		return nil, &UnsupportedError{
			What: fmt.Sprintf("the element <%s>", el.iri),
			Note: fmt.Sprintf("its owning namespace <%s> is not in the graph", parentIRI),
		}
	}
	return parent, nil
}

// ownerDerivedThrough reports whether owner is what KerML derives for an
// element a relationship owns directly: the relationship's own owning element.
func (d *decoder) ownerDerivedThrough(owner rdf.Term, relationship string) bool {
	if _, membership := d.memberships[relationship]; membership {
		return false
	}
	through := firstIRI(d.graph, rdf.IRI(relationship), pOwningRelatedElement, pOwner)
	return through.Value != "" && through == owner
}

// referenceProperties are the predicates whose IRI objects reference elements,
// which must be graph subjects carrying sysml:qualifiedName.
var referenceProperties = func() map[string]bool {
	set := map[string]bool{
		rdf.SysML + pOwningNamespace:   true,
		rdf.SysML + pOwner:             true,
		rdf.SysML + pOwnedMember:       true,
		rdf.SysML + pSourceFeature:     true,
		rdf.SysML + pTargetFeature:     true,
		rdf.SysML + pSource:            true,
		rdf.SysML + pTarget:            true,
		rdf.SysML + pClient:            true,
		rdf.SysML + pSupplier:          true,
		rdf.SysML + pAliasFor:          true,
		rdf.SysML + pMemberElement:     true,
		rdf.SysML + pAnnotatedElement:  true,
		rdf.SysML + pReferencedFeature: true,
		// The ends a succession reaches by position, which are elements of the
		// graph rather than names a reference could be written from.
		rdf.OpenSysML + xSourceMember: true,
		rdf.OpenSysML + xTargetMember: true,
	}
	for _, property := range relationshipProperty {
		set[rdf.SysML+property] = true
	}
	return set
}()

// endChainOwner recognizes the owner of the anonymous chain in an end's
// ReferenceSubsetting. The connector spells the path through the part usage.
func (d *decoder) endChainOwner(triple rdf.Triple) (bool, error) {
	if triple.Predicate.Value != rdf.SysML+pOwner || d.byIRI[triple.Object.Value] == nil ||
		!d.graph.BoolValue(triple.Object, rdf.SysML+pIsEnd) {
		return false, nil
	}
	subsetting, end := d.ownership(triple.Subject)
	if end != triple.Object || d.metaclass(subsetting) != mReferenceSubsetting ||
		!slices.Contains(d.graph.Objects(end, rdf.SysML+pOwnedRelationship), subsetting) ||
		firstIRI(d.graph, subsetting, pReferencedFeature) != triple.Subject {
		return false, nil
	}
	if chain, err := d.chainFeatureTerm(triple.Subject); err != nil || !chain {
		return false, err
	}
	for _, owned := range d.graph.Objects(end, rdf.SysML+pOwnedReferenceSubsetting) {
		if owned != subsetting {
			return false, &UnsupportedError{
				What: fmt.Sprintf("the connector end <%s>", end.Value),
				Note: fmt.Sprintf("its sysml:ownedReferenceSubsetting is %s while the chain belongs to <%s>", owned, subsetting.Value),
			}
		}
	}
	what := fmt.Sprintf("the reference subsetting <%s>", subsetting.Value)
	referencing, stated, err := d.agreedObject(subsetting, what, "referencing feature",
		pReferencingFeature, pSubsettingFeature, pSpecific, pSource, pOwningFeature, pOwningType, pOwningRelatedElement)
	if err != nil || stated && referencing != end {
		return false, err
	}
	target, _, err := d.agreedObject(subsetting, what, "referenced feature",
		pReferencedFeature, pSubsettedFeature, pGeneral, pTarget, pOwnedRelatedElement)
	if err != nil || target != triple.Subject {
		return false, err
	}
	for _, related := range d.graph.Objects(subsetting, rdf.SysML+pRelatedElement) {
		if related != end && related != target {
			return false, &UnsupportedError{
				What: what,
				Note: fmt.Sprintf("it relates %s in addition to its referencing and referenced features", related),
			}
		}
	}
	return true, nil
}

// checkReferences refuses a graph whose element references cannot be named
// from the graph itself, which would otherwise be written back mis-named.
func (d *decoder) checkReferences() error {
	var usedChainOwner bool
	var misplacedSelector string
	for _, triple := range d.graph.Triples() {
		if triple.Predicate.Value == rdf.OpenSysML+xEndElement && !d.graph.BoolValue(triple.Subject, rdf.SysML+pIsEnd) {
			misplacedSelector = triple.Subject.Value
		}
		if triple.Object.Kind() != rdf.TermIRI || !referenceProperties[triple.Predicate.Value] {
			continue
		}
		if d.isFilterPackageNode(triple.Object) || d.isFilterPackageNode(triple.Subject) {
			// A filter package is written as its import's filter, not named.
			continue
		}
		if ownershipPredicates[triple.Predicate.Value] &&
			(d.isExpressionNode(triple.Subject) || d.nodeMembership[triple.Subject.Value] ||
				d.isExpressionIRI(triple.Object)) {
			// An ownership edge to a minted node — a connector end — owns an
			// artifact the writer spelled, not a name to write back.
			continue
		}
		if ownershipPredicates[triple.Predicate.Value] && d.ownedConnectorEnd(triple) {
			// A connector owns its ends whatever identifiers the graph mints: the head writes them.
			continue
		}
		// Only a Membership written as a member — an alias, a `first` — names
		// its member; a materialized one is an ownership edge, checked as such.
		if triple.Predicate.Value == rdf.SysML+pMemberElement &&
			(d.isMembership(triple.Subject) || d.nodeMembership[triple.Subject.Value] ||
				d.isExpressionNode(triple.Object) || d.isExpressionIRI(triple.Object)) {
			continue
		}
		if d.isExpressionNode(triple.Subject) && d.isExpressionNode(triple.Object) {
			// A relationship inside an expression graph ends on its own nodes.
			continue
		}
		isChain, err := d.chainFeatureTerm(triple.Object)
		if err != nil {
			return err
		}
		if isChain {
			// A chain is written as its `a.b.c` text wherever it is reached.
			continue
		}
		if d.derivedConnectorFeature(triple) && d.definedEndFeature(triple.Object) {
			// A derived connector property may name a defined end feature, which
			// carries sysx:endElement when indexed, instead of a named element.
			continue
		}
		if d.metaclass(triple.Subject) == mReferenceSubsetting &&
			(triple.Predicate.Value == rdf.SysML+pSource ||
				triple.Predicate.Value == rdf.SysML+pTarget) {
			continue
		}
		if d.metaclass(triple.Subject) == mReferenceSubsetting && d.graph.BoolValue(triple.Object, rdf.SysML+pIsEnd) &&
			slices.Contains(d.graph.Objects(triple.Object, rdf.SysML+pOwnedRelationship), triple.Subject) {
			// An end's ReferenceSubsetting restates the end that owns it, which the connector's head writes.
			continue
		}
		// An import's ends restate its owner and what it imports, which may be a library namespace.
		if ontology.IsAncestorOrSelf(d.metaclass(triple.Subject), mImport) &&
			(triple.Predicate.Value == rdf.SysML+pSource || triple.Predicate.Value == rdf.SysML+pTarget) {
			continue
		}
		// A membership's ends restate its owner and member, which its ownership edges already check.
		if (ontology.IsAncestorOrSelf(d.metaclass(triple.Subject), mMembership) || d.nodeMembership[triple.Subject.Value]) &&
			(triple.Predicate.Value == rdf.SysML+pSource || triple.Predicate.Value == rdf.SysML+pTarget ||
				triple.Predicate.Value == rdf.SysML+pRelatedElement) {
			continue
		}
		if _, _, stated := d.statedMessageEvent(triple.Object); stated {
			continue
		}
		if _, implied := d.impliedMemberName(triple.Object); implied {
			// Its owner's notation implies it: a reference names it under that owner.
			continue
		}
		if _, err := d.referencedElement(triple.Object.Value); err != nil {
			if owned, ownerErr := d.endChainOwner(triple); ownerErr != nil {
				return ownerErr
			} else if !owned {
				return err
			}
			usedChainOwner = true
		}
	}
	if usedChainOwner && misplacedSelector != "" {
		return &UnsupportedError{
			What: fmt.Sprintf("the element <%s>", misplacedSelector),
			Note: "it states sysx:endElement but only a connector end can carry a selector",
		}
	}
	return nil
}

// statedMessageEvent is the message owning term and the name term is known by, empty where it redefines
// nothing, where term is a `from` or `to` event a message states: it declares no name, so a reference
// names it under its message.
func (d *decoder) statedMessageEvent(term rdf.Term) (message rdf.Term, name string, ok bool) {
	if !term.IsIRI() || d.metaclass(term) != mEventOccurrenceUsage {
		return rdf.Term{}, "", false
	}
	membership, owner := d.ownership(term)
	if !messageParameterEnd(d.metaclass(owner), d.metaclass(membership), mEventOccurrenceUsage) {
		return rdf.Term{}, "", false
	}
	name, _ = d.graph.Lexical(term, rdf.SysML+pName)
	return owner, name, true
}

// libraryMessageEventNames are the names of the events of Flows::Message, by the place of a `from` and a
// `to` event: a message's event redefining nothing is named by the one at its place (resolve.resolveRedefinition).
var libraryMessageEventNames = [...]string{"sourceEvent", "targetEvent"}

// messageReadsEvent reports whether the library name of place, written in message, reads back to the unnamed
// event as resolve.preferRedefining chooses; a general that is no message is not known to offer nothing.
func (d *decoder) messageReadsEvent(message *element, event rdf.Term, place int) (bool, error) {
	if message == nil || message.metaclass != usageMetaclass[ast.UsageFlow] {
		return false, nil
	}
	lookup := &messageLookup{
		d:           d,
		parameters:  map[*element][]rdf.Term{},
		inheritable: map[*element][]rdf.Term{message: nil},
	}
	var chosen rdf.Term
	library := false
	for _, general := range d.messageGeneralElements(message) {
		if general == nil {
			return false, nil
		}
		offered := lookup.offers(general, place)
		switch {
		case offered.Value == "":
			library = library || (chosen.Value == "" && !lookup.hidesLibraryEvent(general, place, map[*element]bool{}))
		case library:
			if lookup.stated(offered) == "" || lookup.redefinesLibraryEvent(offered, place) {
				chosen, library = offered, false
			}
		case chosen.Value == "" || lookup.redefines(offered, chosen):
			chosen = offered
		}
	}
	return !library && chosen == event, lookup.err
}

// messageLookup reads what the flows and messages of a graph pass on as the reader derives it from notation
// (semantics.MessageGeneralEvent), each flow once: a flow being read answers a query for itself with nothing.
type messageLookup struct {
	d           *decoder
	parameters  map[*element][]rdf.Term
	inheritable map[*element][]rdf.Term
	err         error
}

// offers is what a general offers under the library name of place: the first it passes on that bears the
// name, or is an event at place with no name.
func (l *messageLookup) offers(general *element, place int) rdf.Term {
	name := libraryMessageEventNames[place]
	for _, feature := range l.passedOn(general) {
		stated := l.stated(feature)
		// A private member is not inherited, so the name does not reach it.
		if el := l.d.byIRI[feature.Value]; stated == name && (el == nil || l.d.visibility(el) != "private") {
			return feature
		}
		if stated != "" {
			continue
		}
		if owner := l.owner(feature); owner != nil && slices.Index(l.ends(owner), feature) == place {
			return feature
		}
	}
	return rdf.Term{}
}

// libraryEvent reports whether term is the event of Flows::Message at place.
func (l *messageLookup) libraryEvent(term rdf.Term, place int) bool {
	name, _ := l.d.graph.Lexical(term, rdf.SysML+pQualifiedName)
	return name == "Flows::Message::"+libraryMessageEventNames[place]
}

// redefinesLibraryEvent reports whether feature redefines the event of Flows::Message at place, directly
// or through others.
func (l *messageLookup) redefinesLibraryEvent(feature rdf.Term, place int) bool {
	seen := map[rdf.Term]bool{feature: true}
	pending := []rdf.Term{feature}
	for i := 0; i < len(pending); i++ {
		for _, next := range l.redefined(pending[i]) {
			if l.libraryEvent(next, place) {
				return true
			}
			if !seen[next] {
				seen[next] = true
				pending = append(pending, next)
			}
		}
	}
	return false
}

// hidesLibraryEvent reports whether a member of the flow or message in, or of a general of it, redefines the
// event of Flows::Message at place, so that the name no longer reaches that event through in.
func (l *messageLookup) hidesLibraryEvent(in *element, place int, seen map[*element]bool) bool {
	if seen[in] {
		return false
	}
	seen[in] = true
	for _, child := range in.children {
		if l.redefinesLibraryEvent(rdf.IRI(child.iri), place) {
			return true
		}
	}
	for _, general := range l.d.messageGeneralElements(in) {
		if general != nil && l.hidesLibraryEvent(general, place, seen) {
			return true
		}
	}
	return false
}

// stated is the name the graph gives feature, as declared where it says so.
func (l *messageLookup) stated(feature rdf.Term) string {
	if declared, ok := l.d.graph.Lexical(feature, rdf.SysML+pDeclaredName); ok {
		return declared
	}
	name, _ := l.d.graph.Lexical(feature, rdf.SysML+pName)
	return name
}

// passedOn are the parameters the flow or message in passes on, each once: its own, then those of its
// generals in the order written, each followed down first, less the ones its own redefine (KerML 8.3.3.1.10).
func (l *messageLookup) passedOn(in *element) []rdf.Term {
	if features, ok := l.inheritable[in]; ok {
		return features
	}
	l.inheritable[in] = nil
	own := l.owned(in)
	var masked []rdf.Term
	for _, parameter := range own {
		masked = append(masked, l.redefined(parameter)...)
	}
	features := slices.Clone(own)
	// A member declared under a library event's name that is no parameter bears the name here all the same.
	// One that is no parameter still hides what it redefines.
	for _, child := range in.children {
		term := rdf.IRI(child.iri)
		if slices.Contains(features, term) {
			continue
		}
		masked = append(masked, l.redefined(term)...)
		if name := l.stated(term); slices.Contains(libraryMessageEventNames[:], name) {
			features = append(features, term)
		}
	}
	for _, general := range l.d.messageGeneralElements(in) {
		if general == nil {
			continue
		}
		for _, feature := range l.passedOn(general) {
			if !slices.Contains(features, feature) && !slices.Contains(masked, feature) {
				features = append(features, feature)
			}
		}
	}
	l.inheritable[in] = features
	return features
}

// positional are the parameters of the flow or message in by position (KerML 7.4.7.2): the ones it owns, then
// those of each general no owned one replaces, one redefining an earlier general's taking that one's place.
func (l *messageLookup) positional(in *element) []rdf.Term {
	if parameters, ok := l.parameters[in]; ok {
		return parameters
	}
	l.parameters[in] = nil
	owned := l.owned(in)
	out := slices.Clone(owned)
	var restated []rdf.Term
	for _, parameter := range owned {
		restated = append(restated, l.redefined(parameter)...)
	}
	for _, general := range l.d.messageGeneralElements(in) {
		if general == nil {
			continue
		}
		for _, parameter := range l.positional(general) {
			claimed := slices.Contains(restated, parameter) || slices.Contains(out, parameter) ||
				slices.ContainsFunc(out, func(p rdf.Term) bool { return l.redefines(p, parameter) }) ||
				slices.ContainsFunc(restated, func(r rdf.Term) bool { return l.redefines(parameter, r) })
			if claimed {
				continue
			}
			if i := slices.IndexFunc(out[len(owned):], func(p rdf.Term) bool { return l.redefines(parameter, p) }); i >= 0 {
				out[len(owned)+i] = parameter
				out = slices.DeleteFunc(out, func(p rdf.Term) bool { return p != parameter && l.redefines(parameter, p) })
				continue
			}
			out = append(out, parameter)
		}
	}
	l.parameters[in] = out
	return out
}

// owned are the parameters a flow or message states: its `from` and `to` events, then those of its body.
func (l *messageLookup) owned(in *element) []rdf.Term {
	out := slices.Clone(l.ends(in))
	for _, child := range in.children {
		term := rdf.IRI(child.iri)
		if _, directed := l.d.graph.Lexical(term, rdf.SysML+pDirection); directed && !slices.Contains(out, term) {
			out = append(out, term)
		}
	}
	return out
}

// ends are the `from` and `to` events of a message, keeping the first failure to order them.
func (l *messageLookup) ends(in *element) []rdf.Term {
	ends, err := l.d.messageEnds(in)
	if err != nil && l.err == nil {
		l.err = err
	}
	return ends
}

// owner is the flow or message of the graph that owns feature, or nil.
func (l *messageLookup) owner(feature rdf.Term) *element {
	_, owner := l.d.ownership(feature)
	return l.d.byIRI[owner.Value]
}

// redefined is what a parameter redefines directly: as the graph states, and the parameter at its position
// in each general of its flow or message, of its direction unless it is a `from` or `to` event.
func (l *messageLookup) redefined(parameter rdf.Term) []rdf.Term {
	out := l.d.graph.Objects(parameter, rdf.SysML+relationshipProperty[ast.RelRedefines])
	owner := l.owner(parameter)
	if owner == nil {
		return out
	}
	position := slices.Index(l.owned(owner), parameter)
	if position < 0 {
		return out
	}
	event := slices.Contains(l.ends(owner), parameter)
	direction, _ := l.d.graph.Lexical(parameter, rdf.SysML+pDirection)
	for _, general := range l.d.messageGeneralElements(owner) {
		if general == nil {
			continue
		}
		parameters := l.positional(general)
		if position >= len(parameters) {
			continue
		}
		target := parameters[position]
		if !event {
			// A body parameter takes the place of one of its direction, or as an `in` one of an event.
			targetOwner := l.owner(target)
			if targetOwner != nil && slices.Contains(l.ends(targetOwner), target) {
				if direction != "in" {
					continue
				}
			} else if theirs, _ := l.d.graph.Lexical(target, rdf.SysML+pDirection); theirs != direction {
				continue
			}
		}
		if target != parameter && !slices.Contains(out, target) {
			out = append(out, target)
		}
	}
	return out
}

// redefines reports whether feature redefines target, directly or through others.
func (l *messageLookup) redefines(feature, target rdf.Term) bool {
	seen := map[rdf.Term]bool{feature: true}
	pending := []rdf.Term{feature}
	for i := 0; i < len(pending); i++ {
		for _, next := range l.redefined(pending[i]) {
			if next == target {
				return true
			}
			if !seen[next] {
				seen[next] = true
				pending = append(pending, next)
			}
		}
	}
	return false
}

// messageGeneralElements are the generals the message or flow el states, in the order of its head: the flow
// usages and definitions of the graph it is typed by, subsets or redefines, and nil for any other general.
func (d *decoder) messageGeneralElements(el *element) []*element {
	subject := rdf.IRI(el.iri)
	var terms []rdf.Term
	for _, owned := range d.graph.Objects(subject, rdf.SysML+pOwnedRelationship) {
		switch metaclass := d.metaclass(owned); metaclass {
		case mSubsetting, mRedefinition, mFeatureTyping, mReferenceSubsetting, mSubclassification, mSpecialization:
			for _, property := range headClauseTargets[metaclass] {
				if general, ok := d.graph.Object(owned, rdf.SysML+property); ok {
					terms = append(terms, general)
					break
				}
			}
		}
	}
	// What the collapsed properties state besides, in the order a head is written in.
	for _, kind := range relationshipOrder {
		switch kind {
		case ast.RelTyping, ast.RelSpecializes, ast.RelSubsets, ast.RelRedefines, ast.RelReferences:
			terms = append(terms, d.graph.Objects(subject, rdf.SysML+relationshipProperty[kind])...)
		}
	}
	var out []*element
	for _, term := range terms {
		general := d.byIRI[term.Value]
		if general != nil && general.metaclass != usageMetaclass[ast.UsageFlow] && general.metaclass != definitionMetaclass[ast.DefFlow] {
			general = nil
		}
		if !slices.Contains(out, general) {
			out = append(out, general)
		}
	}
	return out
}

// chainFeatureTerm reports whether term is a chain feature of the graph: an
// unnamed Feature stating chainingFeature links or owning FeatureChainings.
func (d *decoder) chainFeatureTerm(term rdf.Term) (bool, error) {
	if !term.IsIRI() || d.metaclass(term) != mFeature || d.graph.HasProperty(term, rdf.SysML+pDeclaredName) {
		return false, nil
	}
	if d.graph.HasProperty(term, rdf.SysML+pChainingFeature) {
		return true, nil
	}
	links, err := d.chainLinks(term)
	if err != nil {
		return false, err
	}
	return len(links) > 0, nil
}

// chainLinks is the ordered link list the FeatureChaining elements a chain
// feature owns state, indexed over the graph on first use.
func (d *decoder) chainLinks(chain rdf.Term) ([]rdf.Term, error) {
	if d.chainOwned == nil {
		d.chainOwned = chainOwnerIndex(d.graph, d.metaclass)
	}
	return chainLinksOf(d.graph, d.metaclass, d.chainOwned, chain)
}

// chainSegments is the ordered link list of a chain feature: the
// FeatureChaining links where they exist, else the derived list.
func (d *decoder) chainSegments(chain rdf.Term) ([]rdf.Term, error) {
	links, err := d.chainLinks(chain)
	if err != nil {
		return nil, err
	}
	if len(links) > 0 {
		// The ordered FeatureChaining elements carry the chain; a repeated
		// link the derived chainingFeature list cannot state survives here.
		return links, nil
	}
	return d.graph.Objects(chain, rdf.SysML+pChainingFeature), nil
}

// referencedElement resolves a referenced IRI to the graph subject whose
// sysml:qualifiedName names it: by IRI first, then by the element id the IRI
// ends in, then as the normative id of a standard library element. An id
// neither defines is a dangling reference.
func (d *decoder) referencedElement(iri string) (*element, error) {
	target, ok := d.byIRI[iri]
	if !ok {
		id := rdf.LocalName(iri)
		target, ok = d.byID[id]
		if !ok {
			if lib, found := d.libraryElement(iri, id); found {
				return lib, nil
			}
		}
		if !ok || d.dupID[id] {
			return nil, &UnsupportedError{
				What: fmt.Sprintf("the reference <%s>", iri),
				Note: fmt.Sprintf("the graph defines no element with id %q, so there is no sysml:qualifiedName to write its name back from", id),
			}
		}
	}
	if !hasAddress(d.graph, rdf.IRI(target.iri)) {
		if d.transparentRoot(target) {
			// The document wrapper names nothing; a reference to it is
			// resolved without a spelling.
			return target, nil
		}
		if mappingExpressionBodyMemberSubject(d.graph, rdf.IRI(target.iri)) {
			return target, nil
		}
		if d.boolOf(target, rdf.OpenSysML+xIsLoopBody) {
			// A loop's body names nothing: what it owns is addressed under the loop.
			return target, nil
		}
		if d.statementPart(rdf.IRI(target.iri)) {
			// A flow's end and an assignment's parameter name nothing: the statement writes them.
			return target, nil
		}
		if d.transitionHeadPart(target) {
			// What a transition's head implies names nothing: the transition writes it.
			return target, nil
		}
		if _, alias := d.aliasName(target); alias {
			// An alias is named by the name it gives its member (nameMembers), which
			// `import P::Alias` reads.
			return target, nil
		}
		return nil, &UnsupportedError{
			What: fmt.Sprintf("the element <%s>", target.iri),
			Note: "it is referenced but carries no sysml:qualifiedName, which is where a reference's name is read from",
		}
	}
	return target, nil
}

// transitionHeadPart reports an element a transition's head implies, or one nested in such an
// element: its link, its succession and that succession's ends.
func (d *decoder) transitionHeadPart(el *element) bool {
	for ; el != nil && el.owner != nil; el = el.owner {
		if el.implied && el.owner.metaclass == mTransition {
			return true
		}
	}
	return false
}

// libraryStubs finds references into the bundled library, not declarations.
func (d *decoder) libraryStubs() (map[string]bool, error) {
	stubs := map[string]bool{}
	for _, subject := range d.graph.Subjects() {
		if !LibraryReference(d.graph, subject) {
			continue
		}
		id := rdf.LocalName(subject.Value)
		if stated, ok := d.graph.Lexical(subject, rdf.SysML+pElementID); ok {
			id = stated
		}
		if members := d.graph.Objects(subject, rdf.SysML+pMemberElement); len(members) > 0 {
			catalog := d.libraryCatalog
			owned, ok := catalog.OwningMembership(id)
			member := members[0]
			if alias, found := d.librarySnapshot.orShared().anonymous.AliasMembership(id); !ok && found {
				target, resolved := d.librarySnapshot.orShared().aliasTarget(alias)
				if !resolved || len(members) != 1 || !member.IsIRI() || rdf.LocalName(member.Value) != target.ID {
					return nil, &UnsupportedError{
						What: fmt.Sprintf("the library membership <%s>", subject.Value),
						Note: fmt.Sprintf("its id is that of the alias membership %s, and its memberElement is not the element the alias names", alias.Path),
					}
				}
				stubs[subject.Value] = true
				continue
			}
			memberName, memberNameKind, hasMemberName := d.librarySubjectName(member)
			if !ok && len(members) == 1 && member.IsIRI() && hasMemberName {
				if candidate, found := catalog.ElementNamed(memberName); found && d.libraryMetaclassCompatible(member, candidate) {
					owned, ok = candidate, true
					if d.warn != nil {
						d.warn(fmt.Sprintf("the library membership <%s> has id %q, which the bundled standard library does not have; resolved by its %s %s to the owning membership with id %q",
							subject.Value, id, memberNameKind, memberName, candidate.OwningMembershipID))
					}
				}
			}
			if anonymous, found := d.librarySnapshot.orShared().anonymous.OwningMembership(id); !ok && found {
				if len(members) != 1 || !member.IsIRI() || rdf.LocalName(member.Value) != anonymous.ID {
					return nil, &UnsupportedError{
						What: fmt.Sprintf("the library membership <%s>", subject.Value),
						Note: fmt.Sprintf("its id is that of the owning membership of %s, and its memberElement is not that library member", anonymous.Path),
					}
				}
				stubs[subject.Value] = true
				continue
			}
			if !ok {
				note := fmt.Sprintf("it is marked sysml:isLibraryElement, but the bundled standard library has no owning membership with id %q", id)
				if hasMemberName {
					note += fmt.Sprintf(" or member %s %s", memberNameKind, memberName)
				}
				return nil, &UnsupportedError{
					What: fmt.Sprintf("the library membership <%s>", subject.Value),
					Note: note,
				}
			}
			memberID := rdf.LocalName(member.Value)
			if stated, ok := d.graph.Lexical(member, rdf.SysML+pElementID); ok {
				memberID = stated
			}
			memberMatches := memberID == owned.ID
			if !memberMatches && hasMemberName {
				if candidate, found := catalog.ElementNamed(memberName); found {
					memberMatches = candidate.ID == owned.ID && d.libraryMetaclassCompatible(member, candidate)
				}
			}
			if len(members) != 1 || !member.IsIRI() || !d.graph.BoolValue(member, rdf.SysML+pIsLibraryElement) || !memberMatches {
				return nil, &UnsupportedError{
					What: fmt.Sprintf("the library membership <%s>", subject.Value),
					Note: fmt.Sprintf("the bundled standard library gives id %q to the owning membership of %s (id %q), and its memberElement is not that library element", id, owned.FQN, owned.ID),
				}
			}
			stubs[subject.Value] = true
			continue
		}
		lib, ok := d.libraryElement(subject.Value, id)
		if anonymous, found := d.librarySnapshot.orShared().anonymous.Element(id); !ok && found {
			if stated, has := d.graph.Lexical(subject, rdf.OpenSysML+xLibraryPath); has && stated != anonymous.Path {
				return nil, &UnsupportedError{
					What: fmt.Sprintf("the library element <%s>", subject.Value),
					Note: fmt.Sprintf("the graph names it %s, but the bundled standard library gives id %q to %s", stated, id, anonymous.Path),
				}
			}
			stubs[subject.Value] = true
			continue
		}
		if !ok {
			note := fmt.Sprintf("it is marked sysml:isLibraryElement, but the bundled standard library has no element with id %q", id)
			if name, kind, stated := d.librarySubjectName(subject); stated {
				note += fmt.Sprintf(" or the stated %s %s", kind, name)
			}
			return nil, &UnsupportedError{
				What: fmt.Sprintf("the library element <%s>", subject.Value),
				Note: note,
			}
		}
		if stated, ok := addressOf(d.graph, subject); ok && stated != lib.qname {
			return nil, &UnsupportedError{
				What: fmt.Sprintf("the library element <%s>", subject.Value),
				Note: fmt.Sprintf("the graph names it %s, but the bundled standard library gives id %q to %s", stated, id, lib.qname),
			}
		}
		stubs[subject.Value] = true
	}
	return stubs, nil
}

// libraryElement is the standard library element whose normative id a reference
// names, if the norm fixes id for one; the graph need not define it.
func (d *decoder) libraryElement(iri, id string) (*element, bool) {
	if el, ok := d.libraryRefs[iri]; ok {
		return el, true
	}
	lib, by, name, ok := d.resolveLibraryElement(iri, id)
	if !ok {
		return nil, false
	}
	if by != "" && d.warn != nil {
		d.warn(fmt.Sprintf("the library element <%s> has id %q, which the bundled standard library does not have; resolved by its %s %s to the element with id %q",
			iri, id, by, name, lib.ID))
	}
	el := &element{iri: iri, qname: lib.FQN, elementID: lib.ID, library: true}
	if lib.Symbol != nil {
		el.metaclass = declaredMetaclass(lib.Symbol.Decl, kermlSymbol(lib.Symbol))
	}
	if i := strings.LastIndex(lib.FQN, "::"); i >= 0 {
		el.scope = lib.FQN[:i]
	}
	d.libraryRefs[iri] = el
	return el, true
}

func (d *decoder) resolveLibraryElement(iri, id string) (*identity.LibraryElement, string, string, bool) {
	if d.libraryCatalog == nil {
		return nil, "", "", false
	}
	if lib, ok := d.libraryCatalog.Element(id); ok {
		return lib, "", "", d.libraryMetaclassCompatible(rdf.IRI(iri), lib)
	}
	subject := rdf.IRI(iri)
	if name, by, stated := d.librarySubjectName(subject); stated {
		if name == "" {
			return nil, "", "", false
		}
		lib, ok := d.libraryCatalog.ElementNamed(name)
		if !ok {
			lib, ok = d.libraryCatalog.RootNamed(name)
		}
		if !ok || !d.libraryMetaclassCompatible(subject, lib) {
			return nil, "", "", false
		}
		return lib, by, name, true
	}
	if lib, ok := d.importedMembershipTarget(iri); ok {
		return lib, "qualified name", lib.FQN, true
	}
	return nil, "", "", false
}

func (d *decoder) librarySubjectName(subject rdf.Term) (string, string, bool) {
	if name, ok := addressOf(d.graph, subject); ok {
		return name, "qualified name", true
	}
	var names []string
	seen := map[string]bool{}
	for current := subject; current.IsIRI(); {
		if seen[current.Value] {
			return "", "", false
		}
		seen[current.Value] = true
		if name, ok := addressOf(d.graph, current); ok {
			return name + qualifiedNameSuffix(names), "name and owners", len(names) > 0
		}
		name, ok := d.graph.Lexical(current, rdf.SysML+pDeclaredName)
		if !ok || name == "" {
			return "", "", false
		}
		names = append([]string{name}, names...)
		current = d.libraryOwner(current)
	}
	if len(names) == 0 {
		return "", "", false
	}
	return strings.Join(names, "::"), "name and owners", true
}

func qualifiedNameSuffix(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return "::" + strings.Join(names, "::")
}

func (d *decoder) libraryOwner(subject rdf.Term) rdf.Term {
	if owner := firstIRI(d.graph, subject, pOwner, pOwningRelatedElement, pMembershipOwningNamespace, "owningNamespace"); owner.Value != "" {
		return owner
	}
	if relationship := firstIRI(d.graph, subject, pOwningRelationship); relationship.Value != "" {
		return firstIRI(d.graph, relationship, pMembershipOwningNamespace, pOwningRelatedElement, pOwner)
	}
	return rdf.Term{}
}

func (d *decoder) libraryMetaclassCompatible(subject rdf.Term, lib *identity.LibraryElement) bool {
	stated := d.metaclass(subject)
	if stated == "" {
		return true
	}
	if lib.Symbol == nil {
		return false
	}
	// A release through 0.12 typed a KerML type of the library by a name the metamodel lacks.
	if meant, legacy := legacyKerMLTypeMetaclasses[stated]; legacy {
		stated = meant
	}
	for _, expected := range []string{d.librarySnapshot.orShared().stubMetaclass(lib.Symbol), declaredMetaclass(lib.Symbol.Decl, kermlSymbol(lib.Symbol))} {
		if expected != "" && ontology.IsAncestorOrSelf(stated, expected) {
			return true
		}
	}
	return false
}

func (d *decoder) importedMembershipTarget(iri string) (*identity.LibraryElement, bool) {
	if d.ambiguousImports[iri] {
		return nil, false
	}
	target, ok := d.importedMemberships[iri]
	return target, ok
}

func (d *decoder) indexImportedMemberships(subjects []rdf.Term) {
	for _, subject := range subjects {
		if d.metaclass(subject) != mMembershipImport {
			continue
		}
		membership, ok := d.graph.Object(subject, rdf.SysML+pImportedMembership)
		if !ok || !membership.IsIRI() {
			continue
		}
		imported, ok := d.graph.Object(subject, rdf.SysML+pImportedElement)
		if !ok || !imported.IsIRI() {
			continue
		}
		candidate, ok := d.libraryCatalog.Element(rdf.LocalName(imported.Value))
		if !ok || !d.libraryMetaclassCompatible(imported, candidate) {
			continue
		}
		if previous := d.importedMemberships[membership.Value]; previous != nil && previous.ID != candidate.ID {
			delete(d.importedMemberships, membership.Value)
			d.ambiguousImports[membership.Value] = true
			continue
		}
		if !d.ambiguousImports[membership.Value] {
			d.importedMemberships[membership.Value] = candidate
		}
	}
}

// checkMembershipEnds refuses a membership whose end is no element of the graph:
// the member would be left out of the output and the edge lost with it.
func (d *decoder) checkMembershipEnds() error {
	for _, subject := range d.graph.Subjects() {
		m, ok := d.memberships[subject.Value]
		if !ok {
			continue
		}
		for _, end := range []struct{ name, iri string }{{"owning namespace", m.owner}, {"member", m.member}} {
			if _, known := d.byIRI[end.iri]; !known {
				return &UnsupportedError{
					What: fmt.Sprintf("the membership <%s>", m.iri),
					Note: fmt.Sprintf("its %s <%s> is not an element of the graph, so the membership would be dropped", end.name, end.iri),
				}
			}
		}
	}
	return nil
}

// checkReachable reports an element that no root owns, which happens when
// ownership forms a cycle. Printing walks down from the roots, so such an
// element would be left out of the output without this check.
func (d *decoder) checkReachable(roots, all []*element) error {
	seen := make(map[string]bool, len(all))
	var walk func(el *element)
	walk = func(el *element) {
		if seen[el.iri] {
			return
		}
		seen[el.iri] = true
		for _, child := range el.children {
			walk(child)
		}
	}
	for _, root := range roots {
		walk(root)
	}
	for _, el := range all {
		if !seen[el.iri] {
			return &UnsupportedError{
				What: fmt.Sprintf("the element <%s>", el.iri),
				Note: "no root owns it, so its sysml:owningNamespace chain forms a cycle",
			}
		}
	}
	return nil
}

// groupByDocument keeps each document's roots together (sysx:sourceDocument), documents in the order
// of their first roots: positions are per document, so sorting by them alone interleaves the roots.
func (d *decoder) groupByDocument(roots []*element) {
	rank := map[string]int{}
	for _, root := range roots {
		document, _ := d.graph.Lexical(rdf.IRI(root.iri), rdf.OpenSysML+xSourceDocument)
		if _, seen := rank[document]; !seen {
			rank[document] = len(rank)
		}
	}
	if len(rank) < 2 {
		return
	}
	sort.SliceStable(roots, func(i, j int) bool {
		a, _ := d.graph.Lexical(rdf.IRI(roots[i].iri), rdf.OpenSysML+xSourceDocument)
		b, _ := d.graph.Lexical(rdf.IRI(roots[j].iri), rdf.OpenSysML+xSourceDocument)
		return rank[a] < rank[b]
	})
}

// seatDocumentRoots renames each root addressed under its document (naming.DocumentSegment), and the
// elements under it, by its position among the roots written, as one document reads it back.
func seatDocumentRoots(roots []*element) {
	for i, root := range roots {
		if document, _, under := naming.CutSegment(root.qname); under && naming.IsDocumentSegment(document) {
			reseat(root, len(root.qname), naming.Positional("", i))
		}
	}
}

// reseat replaces the first prefix bytes of the name of el, and of every element under it, with seat.
func reseat(el *element, prefix int, seat string) {
	if len(el.qname) >= prefix {
		el.qname = seat + el.qname[prefix:]
	}
	for _, child := range el.children {
		reseat(child, prefix, seat)
	}
}

// nameMembers scopes each member in its owner and names one the graph leaves
// unnamed as the encoder names it when the notation is read back, so that a
// reference it writes is keyed as it reads: an alias by the name it gives its
// member, unless an earlier sibling took it, and any other by its position.
func (d *decoder) nameMembers(members []*element, owner string) {
	taken := map[string]bool{}
	// absorbed counts the final nodes the `then done;`s written so far name, which take a place each
	// and are no element of the graph; the id a later member derives from its place tells of them.
	absorbed := 0
	for i, el := range members {
		el.scope = owner
		if el.qname == "" {
			// A stated index is the place, whatever relationships that are no members sort ahead.
			place := i
			if el.indexStated {
				place = el.memberIndex
			}
			place += absorbed
			if at, stated := d.statedPlace(el, place); stated {
				absorbed += at - place
				place = at
			}
			el.qname = naming.Positional(owner, place)
			if name, named := d.aliasName(el); named {
				if q := naming.Qualify(owner, naming.Name{Text: name, Named: true}, place); !taken[q] {
					el.qname = q
				}
			}
		}
		taken[el.qname] = true
		d.nameMembers(el.children, el.qname)
	}
}

// aliasName is the name an alias gives its member, else the short name.
func (d *decoder) aliasName(el *element) (string, bool) {
	if el.metaclass != mMembership {
		return "", false
	}
	if name, ok := d.stringOf(el, rdf.SysML+pMemberName); ok {
		return name, true
	}
	return d.stringOf(el, rdf.SysML+pMemberShortName)
}

// sortByIndex orders members by sysx:memberIndex, a result expression stated
// without one after them all; members alike in both keep the graph's order.
// Where no member states an index, the ones named by their position take it,
// and the others fill the remaining places in the graph's order: a store that
// keeps no order on ownedRelationship would otherwise drift the positional names.
func (d *decoder) sortByIndex(elements []*element) {
	stated := false
	for _, el := range elements {
		stated = stated || el.indexStated
	}
	if !stated {
		d.seatPositional(elements)
		return
	}
	sort.SliceStable(elements, func(i, j int) bool {
		a, b := elements[i], elements[j]
		if a.trailing != b.trailing {
			return b.trailing
		}
		return a.memberIndex < b.memberIndex
	})
}

// statedFirstDone writes `first done;` for the final node's Membership that a later `then done;` names;
// the place the succession's identity states tells it from a `done;`.
func (d *decoder) statedFirstDone(members []*element) {
	var stated *element
	place := 0
	for _, el := range members {
		if el.trailing {
			break
		}
		if el.implied {
			// A relationship the head states is no member of the body and takes no place in it.
			continue
		}
		at, positional := d.statedPlace(el, place)
		switch {
		case el.metaclass == mMembership && el.membershipKeyword == "done" && stated == nil:
			stated = el
		case stated != nil && d.thenDone(rdf.IRI(el.iri)):
			// Only a `then done;` reaching the feature the member names tells how the member was written.
			if firstIRI(d.graph, rdf.IRI(el.iri), pTargetFeature) != firstIRI(d.graph, rdf.IRI(stated.iri), pMemberElement) {
				return
			}
			if positional && at == place {
				stated.membershipKeyword = "first"
			}
			return
		}
		if positional {
			place = at
		}
		place++
	}
}

// statedPlace is the place among its owner's members that el's identity states: the `@n` of its
// qualified name, or the place its derived element id encodes.
func (d *decoder) statedPlace(el *element, place int) (int, bool) {
	if d.statedNames[el.iri] {
		return positionalIndex(d.graph, rdf.IRI(el.iri))
	}
	if el.owner == nil || el.owner.address == "" {
		return 0, false
	}
	root := d.rootOf(el).address
	if root == "" {
		return 0, false
	}
	pkg := identity.NamespaceOf(rdf.Element + rdf.EncodeElementID(root))
	for _, at := range []int{place, place + 1} {
		if el.iri == rdf.ElementIRIForID(identity.DerivedID(pkg, rdf.EncodeElementID(el.owner.address+"::@"+strconv.Itoa(at)))).Value {
			return at, true
		}
	}
	return 0, false
}

// seatPositional places each positionally named member at its stated index among the non-trailing
// members and the final nodes a `then done;` absorbs, the rest keeping their order, in place.
func (d *decoder) seatPositional(elements []*element) {
	var leading, trailing []*element
	for _, el := range elements {
		if el.trailing {
			trailing = append(trailing, el)
		} else {
			leading = append(leading, el)
		}
	}
	absorbed := map[int]bool{}
	for i, el := range leading {
		if el.afterDone && el.memberIndex > 0 && !slices.ContainsFunc(leading[:i], d.answersToDone) {
			absorbed[el.memberIndex-1] = true
		}
	}
	places := len(leading) + len(absorbed)
	seats := map[int]*element{}
	unseated := make([]*element, 0, len(leading))
	for _, el := range leading {
		if el.positional && el.memberIndex < places && !absorbed[el.memberIndex] {
			if _, taken := seats[el.memberIndex]; !taken {
				seats[el.memberIndex] = el
				continue
			}
		}
		unseated = append(unseated, el)
	}
	at := 0
	for place := 0; place < places; place++ {
		el, seated := seats[place]
		switch {
		case absorbed[place]:
			continue
		case seated:
		case len(unseated) > 0:
			el, unseated = unseated[0], unseated[1:]
		default:
			continue
		}
		elements[at] = el
		at++
	}
	copy(elements[len(leading):], trailing)
}

// print writes one element and, recursively, its members, recording where in
// the notation it was written.
func (d *decoder) print(b *strings.Builder, el *element, depth int) error {
	start := b.Len()
	notes := d.notesWritten(el)
	if len(notes) == 0 {
		err := d.printElement(b, el, depth)
		d.written = append(d.written, writing{el, region{start, b.Len()}})
		return err
	}
	// An element with notes is written apart, so they can be put back into a
	// rebuilt notation; verbatim text holds them already.
	var seg strings.Builder
	from := len(d.written)
	delete(d.bodyAt, el)
	err := d.printElement(&seg, el, depth)
	text := seg.String()
	var ins []insertion
	if err == nil && !d.printed[el] {
		body, hasBody := d.bodyAt[el]
		text, ins = withNotes(text, notes, body, hasBody, strings.Repeat("    ", depth), d.nl)
	}
	for i := from; i < len(d.written); i++ {
		w := &d.written[i]
		w.where = region{start + relocate(w.where.start, ins, true), start + relocate(w.where.end, ins, false)}
	}
	b.WriteString(text)
	d.written = append(d.written, writing{el, region{start, b.Len()}})
	return err
}

func (d *decoder) printElement(b *strings.Builder, el *element, depth int) error {
	indent := strings.Repeat("    ", depth)
	lead := indent + el.prefix
	if text, ok := d.verbatim(el); ok {
		return d.printVerbatim(b, el, text, depth)
	}
	d.rebuilt[el] = true
	handled, err := d.printBehavior(b, el, lead, depth)
	if err != nil {
		return err
	}
	if handled {
		// The behavioral writer prints a whole declaration with no place for `member`.
		if d.typeFeatureMember(el) {
			return d.typeFeatureUnwritable(el, "its notation is written whole by the behavioral mapping")
		}
		return d.unwrittenPrefix(el)
	}
	head, err := d.head(el)
	if err != nil {
		return err
	}
	if annotationMetaclasses[el.metaclass] {
		head = strings.ReplaceAll(head, "\n", d.nl+indent)
	}
	b.WriteString(lead + head)
	if err := d.unwrittenPrefix(el); err != nil {
		return err
	}
	if annotationMetaclasses[el.metaclass] || d.isResultExpression(el) || d.isTrailingCondition(el) {
		// A comment, doc or rep declaration ends with its comment body, and a
		// result expression or trailing condition is bare: none takes a terminator.
		b.WriteString(d.nl)
		return nil
	}
	children, err := d.bodyMembers(el)
	if err != nil {
		return err
	}
	// `parallel` marks a state's substates orthogonal, and only a body may
	// follow it, so a parallel state with none has no notation.
	parallel := d.boolOf(el, rdf.SysML+"isParallel")
	annotations, err := d.bodyAnnotations(el, children)
	if err != nil {
		return err
	}
	if len(children) == 0 && len(annotations) == 0 && !d.boolOf(el, rdf.OpenSysML+xHasBody) {
		if parallel {
			return d.missing(el, "sysx:"+xHasBody, "a parallel state states its regions in a body")
		}
		b.WriteString(";" + d.nl)
		return nil
	}
	if parallel {
		b.WriteString(" parallel")
	}
	b.WriteString(" {" + d.nl)
	body := region{start: b.Len()}
	for _, annotation := range annotations {
		b.WriteString(indent + "    " + annotation + d.nl)
	}
	for _, child := range children {
		if err := d.print(b, child, depth+1); err != nil {
			return err
		}
	}
	body.end = b.Len()
	d.bodyAt[el] = body
	b.WriteString(indent + "}" + d.nl)
	return nil
}

// printVerbatim writes an element as the source text recorded for it, and the members and
// tail of a body recorded apart from its head.
func (d *decoder) printVerbatim(b *strings.Builder, el *element, text string, depth int) error {
	indent := strings.Repeat("    ", depth)
	// The text writes the `#` prefixes itself, so they are only checked here;
	// one disagreeing with the graph demotes the text like any other triple.
	if _, err := d.prefixWords(el); err != nil {
		return err
	}
	// The member's lines as written, members, notes and prefix included.
	b.WriteString(text)
	d.printed[el] = true
	// The members carry their own text; the tail closes the body after them.
	if tail, ok := d.graph.Lexical(rdf.IRI(el.iri), rdf.OpenSysML+xSourceTail); ok {
		children, err := d.bodyMembers(el)
		if err != nil {
			return err
		}
		// The text is the head alone, so a member written from the graph has its identity stated here.
		var rebuilt []*element
		for _, child := range children {
			if _, ok := d.verbatim(child); !ok {
				rebuilt = append(rebuilt, child)
			}
		}
		about, err := d.memberNodeAnnotations(rebuilt, children)
		if err != nil {
			return err
		}
		for _, line := range about {
			b.WriteString(indent + "    " + line + d.nl)
		}
		for _, child := range children {
			if err := d.print(b, child, depth+1); err != nil {
				return err
			}
		}
		b.WriteString(tail)
	}
	return nil
}

// bodyAnnotations is the annotation lines an element's body opens with: its own identity,
// its members' and that of the features its head declares.
func (d *decoder) bodyAnnotations(el *element, children []*element) ([]string, error) {
	annotations := d.identityAnnotations(el)
	about, err := d.memberNodeAnnotations(children, children)
	if err != nil {
		return nil, err
	}
	annotations = append(annotations, about...)
	if cross := d.ownedCrossFeature(el); cross != nil {
		about, err := d.headFeatureAnnotations(cross, "cross feature")
		if err != nil {
			return nil, err
		}
		annotations = append(annotations, about...)
	}
	if payload := d.flowPayload(el); payload != nil {
		about, err := d.headFeatureAnnotations(payload, "payload")
		if err != nil {
			return nil, err
		}
		annotations = append(annotations, about...)
	}
	return annotations, nil
}

// bodyMembers lists the members written in an element's body, in order: a `#`
// prefix and an accept parameter are written into its head, and a succession
// stating no source of its own folds into the member it introduces as `then`.
func (d *decoder) bodyMembers(el *element) ([]*element, error) {
	children := d.bodyChildren(el)
	if accept := d.acceptParam(el); accept != nil {
		receivers := []*element{accept}
		if el.metaclass == mAcceptAction {
			// The receiver parameter is the head's `via`, written there.
			receivers = append(receivers, d.receiverParams(el, accept)...)
		}
		children = slices.DeleteFunc(children, func(child *element) bool { return slices.Contains(receivers, child) })
	}
	if el.metaclass == mSend {
		// A send's argument parameters are the payload, `via` and `to` its head writes.
		params := d.sendArgumentParams(el)
		children = slices.DeleteFunc(children, func(child *element) bool { return slices.Contains(params, child) })
	}
	return d.positionalSuccessions(children)
}

// identityAnnotation is one identity annotation the graph states: the metadata
// type it is declared with and the fields of its body.
type identityAnnotation struct {
	metaclass, fields string
}

// inline writes the annotation in the body of the element it identifies.
func (a identityAnnotation) inline() string {
	return "@" + a.metaclass + " { " + a.fields + " }"
}

// about writes the annotation in the body of the owner of the element it
// identifies, naming the element as that body looks it up.
func (a identityAnnotation) about(name string) string {
	return "metadata : " + a.metaclass + " about " + name + " { " + a.fields + " }"
}

// identityAnnotations re-materializes the identity the graph states as the
// annotations the notation declares it with, written in the element's body:
// none where the body the element is a member of states its identity `about` it.
func (d *decoder) identityAnnotations(el *element) []string {
	if d.aboutWritten[el] {
		return nil
	}
	var out []string
	for _, a := range d.identityOf(el) {
		out = append(out, a.inline())
	}
	return out
}

// headFeatureAnnotations writes the identity of a feature written in its
// owner's head, which has no place for it — an end's cross feature, a flow's
// payload — as `about` annotations in the owner's body, naming it by its name
// or, failing that, its short name. what names the feature in a refusal.
func (d *decoder) headFeatureAnnotations(feature *element, what string) ([]string, error) {
	out, named := d.aboutAnnotations(feature)
	if !named {
		return nil, &UnsupportedError{
			What: fmt.Sprintf("the %s <%s>", what, feature.iri),
			Note: "its identity is annotated `about` it in the body of the element whose head writes it, and it declares no name for the annotation to say",
		}
	}
	return out, nil
}

// bodilessNodes names the action nodes whose notation takes no body of their own, as a refusal says them.
var bodilessNodes = map[string]string{mIfAction: "if action", mWhileLoop: "loop", mForLoop: "loop"}

// memberNodeAnnotations writes `about` it the identity of each member node taking no body of its own, named assignment or
// send, and named member whose id the graph says was declared so, for the head of the body the siblings are the members of.
func (d *decoder) memberNodeAnnotations(members, siblings []*element) ([]string, error) {
	var out []string
	for _, member := range members {
		if member.metaclass == mTransition {
			about, err := d.effectAnnotations(member, siblings)
			if err != nil {
				return nil, err
			}
			out = append(out, about...)
		}
		member = d.performedBy(member)
		form, bodiless := bodilessNodes[member.metaclass]
		if !bodiless && member.metaclass != mSend && member.metaclass != mAssignment && !member.declaredAbout {
			continue
		}
		// A name an earlier sibling says is that sibling's: the member states its identity itself, or has no notation.
		if d.nameSaidEarlier(member, siblings) {
			continue
		}
		about, named := d.aboutAnnotations(member)
		if !named && !bodiless {
			continue
		}
		if !named {
			return nil, d.behaviorUnannotatable(member, form)
		}
		if len(about) > 0 {
			d.aboutWritten[member] = true
			out = append(out, about...)
		}
	}
	return out, nil
}

// performedBy is the one action a state's subaction membership owns, which its keyword is written ahead of, and
// any other member itself.
func (d *decoder) performedBy(member *element) *element {
	if member.metaclass == mSubaction && len(member.children) == 1 {
		return member.children[0]
	}
	return member
}

// nameSaidEarlier reports whether a sibling ahead of member declares the name an `about` annotation
// would say for it, as its name or short name: the annotation would then be about that sibling.
func (d *decoder) nameSaidEarlier(member *element, siblings []*element) bool {
	name, ok := d.aboutName(member)
	if !ok {
		return false
	}
	for _, other := range siblings {
		other = d.performedBy(other)
		if other == member {
			return false
		}
		for _, property := range []string{rdf.SysML + pDeclaredName, rdf.SysML + pDeclaredShortName} {
			if said, named := d.nameOf(other, property); named && nameText(said) == name {
				return true
			}
		}
	}
	return false
}

// effectAnnotations writes `about` it the identity of each effect of a named transition whose id the
// graph says was declared so, by the name the transition gives it; a name an earlier sibling says is that
// sibling's, and the effects of such a transition state their identity themselves.
func (d *decoder) effectAnnotations(transition *element, siblings []*element) ([]string, error) {
	owner, ok := d.aboutName(transition)
	if !ok || d.nameSaidEarlier(transition, siblings) {
		return nil, nil
	}
	effect, _, _, _, err := d.transitionMembers(transition)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, member := range effect {
		name, named := d.aboutName(member)
		if !named || !member.declaredAbout || d.nameSaidEarlier(member, effect) {
			continue
		}
		for _, a := range d.identityOf(member) {
			d.aboutWritten[member] = true
			out = append(out, a.about(owner+"::"+name))
		}
	}
	return out, nil
}

// identityStatedByOwner refuses a node taking no body of its own whose identity no enclosing body states.
func (d *decoder) identityStatedByOwner(el *element, form string) error {
	if len(d.identityOf(el)) > 0 && !d.aboutWritten[el] {
		return d.behaviorUnannotatable(el, form)
	}
	return nil
}

// aboutAnnotations writes an element's identity as `about` annotations naming it by its name or,
// failing that, its short name; named is false where it has an identity to state and neither name.
func (d *decoder) aboutAnnotations(el *element) (out []string, named bool) {
	identity := d.identityOf(el)
	if len(identity) == 0 {
		return nil, true
	}
	name, ok := d.aboutName(el)
	if !ok {
		return nil, false
	}
	for _, a := range identity {
		out = append(out, a.about(name))
	}
	return out, true
}

// aboutName is the name an `about` annotation says an element by: its name or, failing that, its short name, or
// the name it inherits where its id was declared `about` it, which then named it so.
func (d *decoder) aboutName(el *element) (string, bool) {
	name, ok := d.nameOf(el, rdf.SysML+pDeclaredName)
	if !ok {
		name, ok = d.nameOf(el, rdf.SysML+pDeclaredShortName)
	}
	if !ok && el.declaredAbout {
		name, ok = d.nameOf(el, rdf.SysML+pName)
	}
	return nameText(name), ok
}

// identityOf is the identity the notation must declare: a ProjectRef on a scope root,
// and an ElementId where the id is explicit or not derived; a library's normative id is implied.
func (d *decoder) identityOf(el *element) []identityAnnotation {
	var out []identityAnnotation
	if el.projectID != "" || el.branch != "" || el.org != "" {
		var fields []string
		for _, f := range []struct{ name, value string }{
			{"projectId", el.projectID}, {"branch", el.branch}, {"org", el.org},
		} {
			if f.value != "" {
				fields = append(fields, fmt.Sprintf("%s = %s;", f.name, source.StringText(f.value)))
			}
		}
		out = append(out, identityAnnotation{d.identityMetaclass(identity.ProjectRefFQN), strings.Join(fields, " ")})
	}
	if el.declaredID || (!el.local && el.elementID != "" && el.elementID != rdf.EncodeElementID(el.address) &&
		!d.modeDerivedUUID(el.elementID, el.address, d.rootOf(el).address) && !d.subactionMembershipID(el)) {
		if !d.explicit && normativeSubject(el.elementID, el.qname, d.librarySnapshot) {
			d.implied++
			return out
		}
		out = append(out, identityAnnotation{d.identityMetaclass(identity.ElementIdFQN), fmt.Sprintf("id = %s;", source.StringText(el.elementID))})
	}
	return out
}

// identityMetaclass spells an identity metadata definition as an annotation's type: from the
// root namespace where the graph names something else as its library package is named.
func (d *decoder) identityMetaclass(fqn string) string {
	if d.identityPackageHidden() {
		return "$::" + fqn
	}
	return fqn
}

// identityPackageNames are the properties stating a name an element is looked up by.
var identityPackageNames = map[string]bool{
	rdf.SysML + pDeclaredName: true, rdf.SysML + pDeclaredShortName: true,
	rdf.SysML + pName: true, rdf.SysML + "shortName": true,
	rdf.SysML + pMemberName: true, rdf.SysML + pMemberShortName: true,
}

// identityPackageHidden reports whether any subject but the library package and its membership bears
// that package's name: one in scope of an annotation would be read as its type's first segment.
func (d *decoder) identityPackageHidden() bool {
	if d.identityHiddenKnown {
		return d.identityHidden
	}
	d.identityHiddenKnown = true
	pkg, _, _ := strings.Cut(identity.ElementIdFQN, "::")
	for _, t := range d.graph.Triples() {
		if !identityPackageNames[t.Predicate.Value] || t.Object.Value != pkg {
			continue
		}
		id, _ := d.graph.Lexical(t.Subject, rdf.SysML+pElementID)
		qname, _ := d.graph.Lexical(t.Subject, rdf.SysML+pQualifiedName)
		if !normativeSubject(id, qname, d.librarySnapshot) {
			d.identityHidden = true
			break
		}
	}
	return d.identityHidden
}

// modeDerivedUUID reports whether id is the elementId the uuid id form derives
// for qname: uuid5(NamespaceURL, the root's element IRI) for the root itself
// and uuid5(pkg, the qualified-name-derived id) under it — so an id that form
// minted stays implied, and only a differing one is declared.
func (d *decoder) modeDerivedUUID(id, qname, root string) bool {
	if qname == "" || root == "" {
		return false
	}
	pkg := identity.NamespaceOf(rdf.Element + rdf.EncodeElementID(root))
	expected := pkg
	if qname != root {
		expected = identity.DerivedID(pkg, rdf.EncodeElementID(qname))
	}
	return id == expected
}

// subactionMembershipID reports a StateSubactionMembership whose id derives from the one action it owns —
// the writer's shape for a bare `entry;` — so its position implies it and no annotation states it.
func (d *decoder) subactionMembershipID(el *element) bool {
	if el.metaclass != mSubaction || len(el.children) != 1 {
		return false
	}
	action := el.children[0]
	if el.elementID == action.elementID+rdf.OwningMembershipSuffix {
		return true
	}
	root := d.rootOf(action).address
	if action.qname == "" || root == "" {
		return false
	}
	pkg := identity.NamespaceOf(rdf.Element + rdf.EncodeElementID(root))
	return el.elementID == identity.DerivedID(pkg, rdf.EncodeElementID(action.address)+rdf.OwningMembershipSuffix)
}

// rootOf is the document root el sits under: the outermost element of its ownership chain, less a
// transparent toolkit Namespace wrapper. A quoted name may carry ::, so the name cannot split it out.
func (d *decoder) rootOf(el *element) *element {
	root := el
	for root.owner != nil {
		root = root.owner
	}
	if !d.transparentRoot(root) || el == root {
		return root
	}
	for el.owner != root {
		el = el.owner
	}
	return el
}

// head builds the declaration text up to the body or terminator, with the
// `member` of a KerML TypeFeatureMember ahead of it where the membership states one.
func (d *decoder) head(el *element) (string, error) {
	head, err := d.declarationHead(el)
	if err != nil || !d.typeFeatureMember(el) {
		return head, err
	}
	return d.memberPrefixed(el, head)
}

// featuresUndeclaredIn202407 are the SysML Feature metaclasses the 202407 metamodel
// table did not declare, so an earlier mapping never owned them as features.
var featuresUndeclaredIn202407 = map[string]bool{
	"ConstructorExpression": true, "FlowEnd": true, "FlowUsage": true, "IndexExpression": true,
	"InstantiationExpression": true, "PayloadFeature": true, "SuccessionFlowUsage": true,
	"TerminateActionUsage": true,
}

// typeFeatureMember reports whether a type owns el, a feature, through a plain
// OwningMembership rather than a FeatureMembership (KerML.xtext TypeFeatureMember).
func (d *decoder) typeFeatureMember(el *element) bool {
	if el.owner == nil || el.metaclass == usageMetaclass[ast.UsageMetadata] ||
		!ontology.IsAncestorOrSelf(el.metaclass, mFeature) || !isType(el.owner.metaclass) {
		return false
	}
	// A variant is flagged as one whatever its membership is typed; an end's
	// cross feature is written in the end's head (ownedCrossFeature).
	if d.boolOf(el, rdf.SysML+"isVariant") || d.enumeratedValue(el) || d.ownedCrossFeature(el.owner) == el {
		return false
	}
	// A mapping predating these metaclasses owned them through a plain
	// OwningMembership; SysML has no `member`, so that shape is a plain feature.
	if !d.kerml(el) && featuresUndeclaredIn202407[el.metaclass] {
		return false
	}
	m, owned := d.owningMembership[el.iri]
	return owned && d.metaclass(rdf.IRI(m.iri)) == mOwningMembership
}

// memberPrefixed writes `member` between a head's visibility and its declaration
// (KerML.xtext TypeFeatureMember); SysML has no such keyword, so a SysML root refuses.
func (d *decoder) memberPrefixed(el *element, head string) (string, error) {
	if !d.kerml(el) {
		err := d.typeFeatureUnwritable(el, "SysML has no `member` keyword, and writing it as a feature of the type would be a different model")
		err.kermlOnly = true
		return "", err
	}
	visibility := d.visibility(el)
	if visibility == "" {
		return "member " + head, nil
	}
	rest, ok := strings.CutPrefix(head, visibility+" ")
	if !ok {
		return "", d.typeFeatureUnwritable(el, "its head does not open with the visibility `member` follows")
	}
	return visibility + " member " + rest, nil
}

// typeFeatureUnwritable refuses a feature its type owns through a plain
// OwningMembership that the notation cannot state as such.
func (d *decoder) typeFeatureUnwritable(el *element, why string) *UnsupportedError {
	return &UnsupportedError{
		What: fmt.Sprintf("the feature <%s>", el.iri),
		Note: fmt.Sprintf("its type owns it through a plain sysml:OwningMembership, which KerML writes `member`, but %s", why),
	}
}

// declarationHead builds the declaration text up to the body or terminator.
func (d *decoder) declarationHead(el *element) (string, error) {
	if d.isResultExpression(el) {
		return d.expressionNodeText(rdf.IRI(el.iri), el)
	}
	if expressionMetaclasses[el.metaclass] && el.owner != nil && d.constraintMemberOwner(el.owner) {
		// A condition before the result is a body member the notation closes
		// with `;`; its head is the condition's expression.
		if m, owned := d.owningMembership[el.iri]; owned && d.metaclass(rdf.IRI(m.iri)) == mFeatureMembership {
			return d.expressionNodeText(rdf.IRI(el.iri), el)
		}
	}
	switch el.metaclass {
	case mPackage, mLibraryPackage, mNamespace:
		return d.namespaceHead(el)
	case mNamespaceImport, mMembershipImport, mNamespaceExpose, mMembershipExpose, mImport:
		return d.importHead(el)
	case mAlias, mMembership:
		switch d.membershipKeyword(el) {
		case "alias":
			return d.aliasHead(el)
		case "done":
			return "done", nil
		}
		return d.initialNodeHead(el)
	case "Dependency":
		return d.dependencyHead(el)
	case "Specialization", "FeatureTyping", "Subsetting", "Redefinition",
		"FeatureInverting", "TypeFeaturing", "Conjugation", "Disjoining":
		return d.relationshipElementHead(el)
	case "Comment":
		return d.commentHead(el)
	case "Documentation":
		return d.documentationHead(el)
	case "TextualRepresentation":
		return d.representationHead(el)
	case mMultiplicity, mMultiplicityClass, mMultiplicityRange:
		return d.multiplicityHead(el)
	case mFilter:
		condition, ok := d.stringOf(el, rdf.OpenSysML+xFilter)
		if !ok {
			return "", d.missing(el, "sysx:"+xFilter, "a filter is its condition")
		}
		return "filter " + condition, nil
	case mElementFilterMembership:
		condition, ok := d.stringOf(el, rdf.SysML+pCondition)
		if !ok {
			return "", d.missing(el, sysmlPrefix+pCondition, "a filter is its condition")
		}
		return "filter " + condition, nil
	case mConstraint:
		// A bare condition states no keyword of its own; it asserts implicitly.
		keyword, _ := d.stringOf(el, rdf.OpenSysML+xDeclaredKeyword)
		return d.conditionHead(el, keyword)
	case mAssume:
		return d.conditionHead(el, "assume")
	case mRequire:
		return d.conditionHead(el, "require")
	}
	// Every form of a metadata usage is typed by its one definition
	// (SysML.xtext MetadataUsageDeclaration), whichever keyword writes it.
	if el.metaclass == usageMetaclass[ast.UsageMetadata] {
		if _, err := d.metadataDefinition(el); err != nil {
			return "", err
		}
		keyword, err := d.metadataKeyword(el)
		if err != nil {
			return "", err
		}
		switch keyword {
		case "@":
			return d.metadataHead(el)
		case "#":
			// A `#` prefix is written into its owner's head, so one reaching
			// here has no declaration to prefix.
			return "", &UnsupportedError{
				What: fmt.Sprintf("the prefix annotation <%s>", el.iri),
				Note: "a prefix is written ahead of the declaration that owns it, and this one is owned by no declaration",
			}
		}
	}
	// A succession carrying its ends as references is the one the parser builds
	// for a succession, written back as `succession first <source> then <target>;`.
	// sequences the two members it names wherever they are declared, so the
	// order survives the round trip. A `succession` declaration whose head was
	// kept verbatim never reaches here — print() writes its source text.
	// A `succession` declaration that states the form its ends are written in
	// is a head that binds ends, not an edge between two members. The
	// keyword-less `first a then b` owns its ends too, and is written by its
	// source and target once they agree with them.
	if el.metaclass == mSuccession && (!d.statesEnds(el) || d.positionalSuccession(el) || d.initialNode(el)) {
		return d.successionHead(el)
	}
	// A control node, statement, state or region: the behavioral half of the
	// mapping writes the ones whose notation is a head and a terminator.
	if head, handled, err := d.behaviorHead(el); handled {
		return head, err
	}
	// A KerML type declaration has no `def`: it is written in the usage form the parser
	// reads, unless the graph records the `def` of the definition sharing its metaclass.
	if kind, ok := kermlTypeMetaclassUsage[el.metaclass]; ok && !d.defForm(el) {
		return d.usageHead(el, kind)
	}
	if kind, ok := metaclassDefinition[el.metaclass]; ok {
		return d.definitionHead(el, kind)
	}
	// A member whose form lives on its membership — a `require`/`assume`
	// constraint, a constraint body's `assert` — is written by it.
	if head, handled, err := d.normativeMemberHead(el); handled {
		return head, err
	}
	// The parameter an actor, stakeholder, subject or objective member declares
	// is a usage whose kind is the membership that owns it.
	if kind, ok := d.membershipUsageKind(el); ok {
		return d.usageHead(el, kind)
	}
	if kind, ok := metaclassUsage[el.metaclass]; ok {
		return d.usageHead(el, kind)
	}
	return "", &UnsupportedError{
		What: fmt.Sprintf("the element <%s> of type sysml:%s", el.iri, el.metaclass),
		Note: "this metaclass has no SysML notation in the conversion mapping",
	}
}

func (d *decoder) namespaceHead(el *element) (string, error) {
	var words []string
	if keyword := d.visibility(el); keyword != "" {
		words = append(words, keyword)
	}
	if el.metaclass == mPackage || el.metaclass == mLibraryPackage {
		// A LibraryPackage's isStandard, or an older graph's sysx: flags on a Package.
		if d.boolOf(el, rdf.SysML+pIsStandard) || d.boolOf(el, rdf.OpenSysML+"isStandardLibraryPackage") {
			words = append(words, "standard")
		}
		if el.metaclass == mLibraryPackage || d.boolOf(el, rdf.OpenSysML+"isLibraryPackage") {
			words = append(words, "library")
		}
		prefixes, err := d.prefixWords(el)
		if err != nil {
			return "", err
		}
		words = append(words, prefixes...)
		words = append(words, "package")
	} else {
		prefixes, err := d.prefixWords(el)
		if err != nil {
			return "", err
		}
		words = append(words, prefixes...)
		words = append(words, "namespace")
	}
	words = append(words, d.identWords(el)...)
	return strings.Join(words, " "), nil
}

func (d *decoder) definitionHead(el *element, kind ast.DefinitionKind) (string, error) {
	var words []string
	if keyword := d.visibility(el); keyword != "" {
		words = append(words, keyword)
	}
	// A variation is always abstract, so the notation has no `abstract` on it
	// (SysML v2 §7.6.7); the enumeration grammar has neither prefix.
	if d.boolOf(el, rdf.SysML+"isAbstract") && !d.boolOf(el, rdf.SysML+"isVariation") && kind != ast.DefEnumeration {
		words = append(words, "abstract")
	}
	if d.boolOf(el, rdf.SysML+"isVariation") && kind != ast.DefEnumeration {
		words = append(words, "variation")
	}
	keyword := strings.TrimSuffix(d.keywordOr(el, definitionKeyword(kind)), defFormSuffix)
	if el.metaclass == mClassifier {
		keyword = "classifier"
	}
	// `individual def` states isIndividual by its kind keyword; writing the
	// modifier as well would declare it twice (SysML.xtext OccurrenceDefinitionPrefix).
	if d.boolOf(el, rdf.SysML+"isIndividual") && keyword != "individual" {
		words = append(words, "individual")
	}
	if d.boolOf(el, rdf.SysML+"isConstant") {
		words = append(words, constantKeyword(d.kerml(el)))
	}
	if d.boolOf(el, rdf.SysML+"isEvent") {
		words = append(words, "event")
	}
	// Prefix metadata ends the definition prefix, ahead of the kind keyword
	// (SysML.xtext DefinitionPrefix `BasicDefinitionPrefix? DefinitionExtensionKeyword*`).
	prefixes, err := d.prefixWords(el)
	if err != nil {
		return "", err
	}
	words = append(words, prefixes...)
	words = append(words, keyword)
	if d.declaredAll(el) {
		words = append(words, "all")
	}
	// Every definition kind but `metaclass` shares its keyword with a usage
	// form, and is told apart from it by `def`.
	if kind != ast.DefMetaclass && (keyword != "classifier" || d.defForm(el)) {
		words = append(words, "def")
	}
	words = append(words, d.identWords(el)...)
	relationships, err := d.relationshipWords(el, "")
	if err != nil {
		return "", err
	}
	words = append(words, relationships...)
	return strings.Join(words, " "), nil
}

// defForm reports whether the graph records el as written with `def`, which the metaclass
// a `class def` shares with the def-less `class` does not say.
func (d *decoder) defForm(el *element) bool {
	written, _ := d.stringOf(el, rdf.OpenSysML+xDeclaredKeyword)
	_, definition := metaclassDefinition[el.metaclass]
	return definition && strings.HasSuffix(written, defFormSuffix)
}

// enumeratedValue reports whether el is an enumerated value: an enumeration
// usage owned by an enumeration definition, a variant by that ownership alone.
func (d *decoder) enumeratedValue(el *element) bool {
	return el.metaclass == usageMetaclass[ast.UsageEnumeration] &&
		el.owner != nil && el.owner.metaclass == definitionMetaclass[ast.DefEnumeration]
}

func (d *decoder) usageHead(el *element, kind ast.UsageKind) (string, error) {
	canonicalKeyword := usageKeyword(kind)
	if el.metaclass == mInvariant && !d.kerml(el) {
		// SysML reads `inv` as a ConstraintUsage, so only KerML writes an Invariant.
		return "", &UnsupportedError{
			What:      fmt.Sprintf("the invariant <%s>", el.iri),
			Note:      "SysML has no notation for a sysml:Invariant: its `inv` declares a constraint usage, which would be a different model",
			kermlOnly: true,
		}
	}
	if written, ok := kermlTypeKeyword[el.metaclass]; ok {
		canonicalKeyword = written
	}
	return d.usageHeadAs(el, kind, d.keywordOr(el, canonicalKeyword))
}

// usageHeadAs writes the head of a usage declared with the given kind keyword.
func (d *decoder) usageHeadAs(el *element, kind ast.UsageKind, keyword string) (string, error) {
	h := &usageHeadWriter{d: d, el: el, kind: kind, keyword: keyword}
	for _, step := range []func() error{
		h.ends, h.leadingWords, h.kindKeyword, h.names, h.modifiers, h.declaredPrefix, h.qualifier, h.kindWords, h.satisfied, h.included, h.referenceWords, h.multiplicity, h.accepted, h.relationshipWords,
	} {
		if err := step(); err != nil {
			return "", err
		}
	}
	closed, err := h.endWords()
	if err != nil {
		return "", err
	}
	if closed {
		// The `= value` of a binding is one of its ends, already written.
		return strings.Join(h.words, " "), nil
	}
	return h.closing()
}

// usageHeadWriter writes the head of one usage, a part at a time in the order the notation states them.
type usageHeadWriter struct {
	d       *decoder
	el      *element
	kind    ast.UsageKind
	keyword string
	// endForm is the form the head writes its ends in, where hasEnds.
	endForm string
	hasEnds bool
	words   []string
	// isResult marks a result parameter, declared with `return`.
	isResult     bool
	identWords   []string
	implicitName string
	// variantReference marks a VariantReference, variantName the name it is written by.
	variantReference bool
	variantName      string
	references       []string
	prefixes         []string
	prefix           string
	hasPrefix        bool
	negated          bool
	asserted         bool
	// keywordAt and declaredAt index the kind keyword and the first word after what declares nothing.
	keywordAt, declaredAt int
	// skip is the relationships the head has written outside its clauses.
	skip           []ast.RelationshipKind
	satisfySubject string
	referenced     bool
	// multPart is the multiplicity still to place, typedPart the one the typing clause takes.
	multPart, typedPart string
	typed               []string
	relationships       []string
}

// ends settles the form the head writes its ends in.
func (h *usageHeadWriter) ends() error {
	d, el := h.d, h.el
	// A head that binds ends is written from the form it states; one relating
	// ends without a form is refused rather than written back without them.
	h.endForm, h.hasEnds = d.stringOf(el, rdf.OpenSysML+xEndForm)
	// A satisfy head names the requirement it subsets bare rather than through
	// a relatedFeature end, so its form states no ends.
	if h.endForm == formSatisfy {
		h.hasEnds = false
	}
	if !h.hasEnds && d.statesEnds(el) {
		if inferred := d.inferredEndForm(el); inferred != "" {
			h.endForm, h.hasEnds = inferred, true
		}
		if !h.hasEnds {
			return d.missing(el, "sysx:"+xEndForm,
				"the ends it relates are written in the form the head states")
		}
	}
	return nil
}

// leadingWords writes the visibility, `abstract` and the direction a head opens with.
func (h *usageHeadWriter) leadingWords() error {
	d, el := h.d, h.el
	var err error
	if visibility := d.visibility(el); visibility != "" {
		h.words = append(h.words, visibility)
	}
	if d.boolOf(el, rdf.SysML+"isAbstract") && !d.boolOf(el, rdf.SysML+"isVariation") {
		h.words = append(h.words, "abstract")
	}
	// A result parameter is declared with `return`, which carries its out
	// direction: writing both would not parse.
	h.isResult, err = d.returnMember(el)
	if err != nil {
		return err
	}
	if h.isResult {
		h.words = append(h.words, "return")
	} else if direction, ok := d.stringOf(el, rdf.SysML+pDirection); ok && !d.parameterMember(el) {
		// A parameter member's `in` is its default: `subject v` reads it back
		// without the word, which only an explicit direction earns.
		h.words = append(h.words, direction)
	}
	return nil
}

// ownedFlowEnd is a sysml:FlowEnd the flow owns: one of the ends its head writes, one of its owned
// features, or one only the end's own side states (Type::ownedFeature is derived, KerML 8.3.3.1.10).
func (d *decoder) ownedFlowEnd(el *element) (rdf.Term, bool) {
	// The ends' own error surfaces where the head writes them.
	owned, _ := d.standardEndFeatures(el)
	for _, property := range []string{pOwnedFeature, pOwnedEndFeature, pOwnedMember, pFlowEnd} {
		owned = append(owned, d.graph.Objects(rdf.IRI(el.iri), rdf.SysML+property)...)
	}
	for _, feature := range owned {
		if d.metaclass(feature) == mFlowEnd {
			return feature, true
		}
	}
	if d.flowEndOwned == nil {
		d.flowEndOwned = map[string]rdf.Term{}
		for _, subject := range d.graph.Subjects() {
			if d.metaclass(subject) != mFlowEnd {
				continue
			}
			owner := firstIRI(d.graph, subject, pOwner, pOwningType, pOwningNamespace).Value
			if m, stated := d.owningMembership[subject.Value]; stated {
				owner = m.owner
			} else if m, stated := d.nodeMemberships[subject.Value]; stated {
				// An end the head writes is owned through a node membership (isNodeMembership).
				owner = m.owner
			}
			if _, seen := d.flowEndOwned[owner]; !seen {
				d.flowEndOwned[owner] = subject
			}
		}
	}
	end, found := d.flowEndOwned[el.iri]
	return end, found
}

// kindKeyword settles the kind keyword where the element says more than the graph recorded.
func (h *usageHeadWriter) kindKeyword() error {
	d, el, kind := h.d, h.el, h.kind
	// A `message` is the flow whose ends are event occurrences it owns as
	// parameters; their metaclass says `message` where the graph states none.
	if kind == ast.UsageFlow && h.keyword == usageKeyword(kind) {
		// The ends' own error surfaces where the head writes them.
		if ends, err := d.messageEnds(el); err == nil && len(ends) > 0 {
			h.keyword = "message"
		}
	}
	if kind == ast.UsageFlow && h.keyword == "message" {
		if end, owned := d.ownedFlowEnd(el); owned {
			return &UnsupportedError{
				What: fmt.Sprintf("the `message` declaration <%s>", el.iri),
				Note: fmt.Sprintf("its sysx:%s is \"message\" and it owns the sysml:FlowEnd <%s>, which only a `flow` states: a message relates events (SysML v2 8.2.2.16 MessageEventMember), so neither keyword writes the graph back", xDeclaredKeyword, end.Value),
			}
		}
		// `message` states the abstractness itself (SysML v2 8.2.2.16).
		h.words = slices.DeleteFunc(h.words, func(word string) bool { return word == "abstract" })
	}
	// The RequirementUsage a RequirementVerificationMembership owns is spelled
	// `verify`, whether or not the graph recorded the keyword.
	if h.keyword == usageKeyword(ast.UsageSatisfy) && d.verifiedRequirement(el) {
		h.keyword = "verify"
	}
	// An accept written without the `action` keyword its kind states carries
	// `accept` as the keyword it was written with; the shorthand writes it.
	if h.keyword == "accept" {
		h.keyword = ""
	}
	// A reference usage owned by a metadata usage is a metadata body member
	// (`text = "…"`, SysML.xtext MetadataBodyUsage); a kind keyword has no
	// notation there even when the graph states none as implicit.
	metadataBody := d.metadataBodyMember(el)
	if metadataBody {
		h.keyword = ""
	}
	return nil
}

// names settles the names the head declares and the features it refers to.
func (h *usageHeadWriter) names() error {
	d, el := h.d, h.el
	var err error
	h.identWords = d.identWords(el)
	// A metadata body's `name = …` member is written bare: its name is the
	// feature its implicit Redefinition targets, no declared name and no `:>>`
	// (SysML.xtext MetadataBodyUsage). Without the flag an older graph's
	// declared name keeps the `name = …` shape it always had.
	if d.boolOf(el, rdf.OpenSysML+xImplicitRedefinition) {
		if h.implicitName, err = d.implicitRedefinitionName(el); err != nil {
			return err
		}
		if h.implicitName != "" {
			h.identWords = append(h.identWords, h.implicitName)
		}
	}
	// An unnamed variant ReferenceUsage that references a feature is a
	// VariantReference (SysML-textual-bnf :343-345), written `variant x;` with
	// no kind keyword of its own, whether or not the graph records `variant`.
	referenceTerms := d.graph.Objects(rdf.IRI(el.iri), rdf.SysML+relationshipProperty[ast.RelReferences])
	h.variantReference = el.metaclass == mReferenceUsage && d.boolOf(el, rdf.SysML+"isVariant") &&
		len(h.identWords) == 0 && len(referenceTerms) > 0
	if h.variantReference {
		h.keyword = "variant"
		if h.variantName, err = d.variantName(el, referenceTerms); err != nil {
			return err
		}
	}
	if h.variantName == "" {
		if h.references, err = d.referenceList(el, rdf.SysML+relationshipProperty[ast.RelReferences]); err != nil {
			return err
		}
	}
	if el.metaclass == mPerform && len(h.identWords) == 0 && len(h.references) > 0 && d.effectMembership(el) &&
		!d.graph.HasProperty(rdf.IRI(el.iri), rdf.OpenSysML+xDeclaredKeyword) {
		// A transition's `do act` names the action performed (SysML.xtext TransitionPerformActionUsage).
		h.keyword = ""
	}
	if h.variantReference && h.variantName == "" {
		// Written as its reference, a variant's one-segment name would read
		// back as `variant x;` naming itself: the reference is qualified.
		if h.references, err = d.qualifiedReferences(el, referenceTerms, h.references); err != nil {
			return err
		}
	}
	return nil
}

// modifiers writes the usage prefix ahead of the kind keyword.
func (h *usageHeadWriter) modifiers() error {
	d, el := h.d, h.el
	portion, err := d.portionKind(el)
	if err != nil {
		return err
	}
	event := d.boolOf(el, rdf.SysML+"isEvent") || el.metaclass == mEventOccurrenceUsage
	// A `snapshot`, `timeslice`, `event` or `assert` keyword states a typed
	// fact; a spelling the typing contradicts is refused, not respelled.
	if err := d.keywordTyped(el, h.keyword, portion, event); err != nil {
		return err
	}
	kerml := d.kerml(el)
	isPortion, err := d.portionPrefix(el, kerml, portion)
	if err != nil {
		return err
	}
	// `variant` is a member keyword: the usage prefix it carries follows it
	// (`variant ref x;`), so as the head's keyword it is written with the
	// modifiers, ahead of them, rather than after them in the keyword's place.
	isVariant := d.boolOf(el, rdf.SysML+"isVariant") && !d.enumeratedValue(el)
	variantFirst := h.keyword == "variant" && isVariant
	isEnd := d.boolOf(el, rdf.SysML+"isEnd")
	compositeByDefault := usageCompositeByDefault(d.graph, d.metaclass, d.ownership, rdf.IRI(el.iri),
		d.graph.HasProperty(rdf.IRI(el.iri), rdf.SysML+pDirection), isEnd)
	// Usage::isReference is derived as not isComposite, so a usage stated
	// non-composite where its kind is composite was written `ref`.
	ref := (d.boolOf(el, rdf.SysML+"isReference") || !kerml && d.statedFalse(el, "isComposite") && compositeByDefault) && !h.variantReference
	// A usage composite by its kind (SysML.xtext BasicUsagePrefix spells no
	// `composite`) states the flag without a word, unless `ref` beside it
	// would deny it; a feature writes the word back.
	compositeWord := d.boolOf(el, rdf.SysML+"isComposite") && !isPortion && (!compositeByDefault || ref)
	for _, flag := range []struct {
		word string
		set  bool
	}{
		{"variation", d.boolOf(el, rdf.SysML+"isVariation")},
		// An enumerated value is a variant by what it is, not by a keyword
		// (SysML.xtext EnumerationUsageMember); its isVariant writes nothing back.
		{"variant", isVariant},
		{"derived", d.boolOf(el, rdf.SysML+"isDerived")},
		// `portion` is composite and stands in for `composite`
		// (KerML.xtext BasicFeaturePrefix `isComposite ?= 'composite' | isPortion ?= 'portion'`).
		{"portion", isPortion},
		{"composite", kerml && compositeWord},
		{constantKeyword(kerml), d.boolOf(el, rdf.SysML+"isConstant") && !d.derivedConstantEnd(el)},
		// `ref` closes the basic prefix, ahead of the occurrence words
		// (SysML.xtext BasicUsagePrefix, OccurrenceUsagePrefix); an end's follows `end`.
		{"ref", ref && !isEnd},
		{"individual", d.boolOf(el, rdf.SysML+"isIndividual")},
		{"snapshot", portion == "snapshot"},
		{"timeslice", portion == "timeslice"},
		{"event", event},
		{"end", isEnd},
		{"ref", ref && isEnd},
		// SysML has no `composite` of its own; this grammar reads one closing the prefix, after `ref`.
		{"composite", !kerml && compositeWord},
	} {
		// A keyword such as `snapshot` is both a modifier and a kind keyword;
		// writing it here as well as below would declare it twice.
		if flag.word == h.keyword && !variantFirst {
			continue
		}
		if flag.set {
			h.words = append(h.words, flag.word)
		}
		// The cross feature an end owns is written right after `end`
		// (SysML.xtext EndUsagePrefix `'end' OwnedCrossFeatureMember?`).
		if flag.word == "end" {
			if err := h.crossFeature(); err != nil {
				return err
			}
		}
	}
	if variantFirst {
		h.keyword = ""
	}
	return nil
}

// crossFeature writes the cross feature an end owns.
func (h *usageHeadWriter) crossFeature() error {
	cross := h.d.ownedCrossFeature(h.el)
	if cross == nil {
		return nil
	}
	crossWords, err := h.d.crossFeatureWords(cross)
	if err != nil {
		return err
	}
	h.words = append(h.words, crossWords...)
	return nil
}

// declaredPrefix settles the prefix annotations and the keyword qualifying the kind keyword.
func (h *usageHeadWriter) declaredPrefix() error {
	d, el := h.d, h.el
	var err error
	// Prefix metadata ends the usage prefix, ahead of the kind keyword
	// (SysML.xtext UsagePrefix `UnextendedUsagePrefix UsageExtensionKeyword*`);
	// a subject, actor, stakeholder or objective takes it after its keyword
	// instead (SubjectUsage, ActorUsage, StakeholderUsage, ObjectiveRequirementUsage).
	h.prefixes, err = d.prefixWords(el)
	if err != nil {
		return err
	}
	// A prefix qualifies the kind keyword after it, and the `not` of
	// `assert not constraint c` negates the declaration that prefix introduces.
	// Negation on its own has no notation, so it is reported rather than dropped.
	h.prefix, h.hasPrefix = d.stringOf(el, rdf.OpenSysML+xDeclaredPrefix)
	if el.metaclass == mSuccessionFlowUsage && !h.hasPrefix {
		// A SuccessionFlowUsage is the `succession` its metaclass states.
		h.prefix, h.hasPrefix = "succession", true
	}
	h.negated = d.boolOf(el, rdf.SysML+"isNegated")
	if el.metaclass == mAssertConstraintUsage {
		// An asserted constraint's metaclass is its `assert`, which prefixes
		// `constraint` or, written as the keyword itself, stands in for it.
		if h.hasPrefix && h.prefix != "assert" {
			return &UnsupportedError{
				What: fmt.Sprintf("the asserted constraint <%s>", el.iri),
				Note: fmt.Sprintf("its sysx:%s %q is not the `assert` its metaclass states", xDeclaredPrefix, h.prefix),
			}
		}
		h.prefix, h.hasPrefix = "assert", true
		// `assert <ref>` only names a constraint; members, a `not` or a declared
		// name make it an `assert constraint` declaration (SysML v2 7.20.3).
		bodied := h.negated
		for _, child := range el.children {
			bodied = bodied || !child.implied
		}
		if len(h.identWords) == 0 && len(h.references) > 0 && !bodied {
			h.keyword = "assert"
		}
		if h.keyword == "assert" {
			if len(h.identWords) > 0 {
				return &UnsupportedError{
					What: fmt.Sprintf("the `assert` declaration <%s>", el.iri),
					Note: "it declares a name (sysml:declaredName), which `assert` written as the kind keyword cannot: the name after it is the constraint it refers to, so the notation would come back as a reference to a different element; a declaration is written `assert constraint <name>`",
				}
			}
			h.keyword, h.asserted = "", true
		}
	}
	return nil
}

// qualifier writes the qualifying prefix a qualified usage's metaclass states.
func (h *usageHeadWriter) qualifier() error {
	d, el := h.d, h.el
	// The qualifier a qualified usage's metaclass states prefixes the kind
	// keyword of a declaration (`perform action pa`) and is the whole keyword
	// of a reference (`perform a.b`); a recorded prefix spelling another is refused.
	if qualifier, qualified := usageQualifier[el.metaclass]; qualified &&
		el.metaclass != mAssertConstraintUsage && el.metaclass != mSatisfyRequirementUsage &&
		!d.underActionMembership(el) {
		if h.hasPrefix && h.prefix != qualifier {
			return &UnsupportedError{
				What: fmt.Sprintf("the `%s` declaration <%s>", qualifier, el.iri),
				Note: fmt.Sprintf("its sysx:%s %q is not the `%s` its metaclass %s states", xDeclaredPrefix, h.prefix, qualifier, el.metaclass),
			}
		}
		if len(h.identWords) > 0 {
			h.prefix, h.hasPrefix = qualifier, true
			if rest, cut := strings.CutPrefix(h.keyword, qualifier+" "); cut {
				h.keyword = rest
			}
		} else if len(h.references) > 0 {
			h.keyword = qualifier
		}
	}
	switch {
	case h.hasPrefix:
		// `#M assert not constraint c` ends the occurrence prefix ahead of the
		// qualifying keyword (SysML.xtext AssertConstraintUsage, PerformActionUsage);
		// `assume #M constraint c` takes it after (RequirementConstraintUsage).
		if !annotationsFollowPrefix[h.prefix] {
			h.words = append(h.words, h.prefixes...)
			h.prefixes = nil
		}
		h.words = append(h.words, h.prefix)
		if h.negated {
			h.words = append(h.words, "not")
		}
	case h.negated && h.keyword != "inv":
		return d.missing(el, "sysx:"+xDeclaredPrefix, "the `not` of a negated declaration qualifies the prefix keyword it follows")
	}
	return nil
}

// kindWords writes the kind keyword and the words that qualify it.
func (h *usageHeadWriter) kindWords() error {
	d, el, kind := h.d, h.el, h.kind
	h.keywordAt = len(h.words)
	switch kind {
	case ast.UsageSubject, ast.UsageActor, ast.UsageStakeholder, ast.UsageObjective:
		if h.keyword == "" && len(h.prefixes) > 0 {
			return d.missing(el, "sysx:"+xDeclaredKeyword, "a prefix annotation on a "+usageKeyword(kind)+" follows its keyword")
		}
		h.words = append(h.words, h.keyword)
		h.words = append(h.words, h.prefixes...)
	default:
		h.words = append(h.words, h.prefixes...)
		h.keywordAt = len(h.words)
		if h.keyword != "" {
			h.words = append(h.words, h.keyword)
		}
		// `inv false c { … }` negates an invariant after its keyword (KerML.xtext Invariant).
		if h.negated && !h.hasPrefix && h.keyword == "inv" {
			h.words = append(h.words, "false")
		}
	}
	// `chain` qualifies the kind keyword it follows, unlike the modifiers above.
	if d.boolOf(el, rdf.SysML+"isChain") {
		h.words = append(h.words, "chain")
	}
	// `all` is not a declaration: the ends follow it bare or after the verb
	// (KerML.xtext SuccessionDeclaration `isSufficient ?= 'all' 'first'?`).
	h.declaredAt = h.keywordAt + 1
	if d.declaredAll(el) {
		h.words = append(h.words, "all")
		h.declaredAt++
	}
	return nil
}

// satisfied writes the requirement a satisfy or verify names and the noun a member declaration spells.
func (h *usageHeadWriter) satisfied() error {
	d, el, kind := h.d, h.el, h.kind
	// A `render`/`frame` reference writes its target as a bare name; without one the
	// member declares a usage, spelling out the kind keyword (SysML.xtext
	// ViewRenderingUsage, FramedConcernUsage) even when it declares no name.
	if h.implicitName != "" {
		h.skip = append(h.skip, ast.RelRedefines)
	}
	if h.endForm == formEquals {
		// The bound feature is an end of the binding, written by the ends
		// notation rather than as a `references` clause.
		h.skip = append(h.skip, ast.RelReferences)
	}
	// A satisfy or verify stating a `references` writes that requirement bare after the keyword,
	// whether or not sysx:endForm records it; without one it declares a requirement of its own.
	var satisfyTargets []string
	// The `by` subject follows the specializations written after the reference.
	if h.endForm == formSatisfy || el.metaclass == mSatisfyRequirementUsage || d.verifiedReference(el) {
		var err error
		satisfyTargets, err = d.referenceList(el, rdf.SysML+relationshipProperty[ast.RelReferences])
		if err != nil {
			return err
		}
	}
	switch {
	case h.endForm == formSatisfy || len(satisfyTargets) > 0 && len(h.identWords) == 0:
		if len(satisfyTargets) == 0 {
			return d.missing(el, sysmlPrefix+relationshipProperty[ast.RelReferences],
				"a satisfy head names the requirement it satisfies")
		}
		h.words = append(h.words, strings.Join(satisfyTargets, ", "))
		h.skip = append(h.skip, ast.RelReferences)
		subjects, err := d.referenceList(el, rdf.SysML+relationshipProperty[ast.RelSubject])
		if err != nil {
			return err
		}
		if len(subjects) > 1 {
			return &UnsupportedError{
				What: fmt.Sprintf("the satisfy usage <%s>", el.iri),
				Note: "its subject parameter states more than one `by` reference",
			}
		}
		if len(subjects) == 1 {
			h.satisfySubject = subjects[0]
			h.skip = append(h.skip, ast.RelSubject)
		}
	case kind == ast.UsageSatisfy:
		h.words = append(h.words, "requirement")
	}
	if noun := memberDeclarationKeyword(kind); noun != "" {
		targets, err := d.referenceList(el, rdf.SysML+relationshipProperty[ast.RelReferences])
		if err != nil {
			return err
		}
		if len(targets) > 0 {
			h.words = append(h.words, strings.Join(targets, ", "))
			h.skip = append(h.skip, ast.RelReferences)
		} else {
			h.words = append(h.words, noun)
		}
	}
	return nil
}

// included writes the use case an `include` states.
func (h *usageHeadWriter) included() error {
	d, el := h.d, h.el
	// `include` states the use case a case performs: `include <ref>;` names an
	// existing one, `include use case <name> : T` declares one that includes T
	// (SysML.xtext PerformedUseCaseUsage). Both carry the inclusion as a
	// relationship, which the keyword itself writes.
	included, err := d.referenceList(el, rdf.SysML+relationshipProperty[ast.RelIncludes])
	if err != nil {
		return err
	}
	// An unnamed inclusion may arrive as a reference subsetting instead (the
	// collapsed form an API element document spells); it is the same use case.
	includeByReference := false
	if len(included) == 0 && el.metaclass == mIncludeUseCaseUsage && len(h.identWords) == 0 {
		included, includeByReference = h.references, true
	}
	if len(included) > 0 {
		h.skip = append(h.skip, ast.RelIncludes)
		if includeByReference {
			h.skip = append(h.skip, ast.RelReferences)
		}
		if len(d.identWords(el)) == 0 {
			// `include <ref>;` has no kind keyword; a typing by the included case is
			// derived from it, any other is stated (`include n : U;`).
			h.words = append(h.words[:h.keywordAt:h.keywordAt], "include", strings.Join(included, ", "))
			typed, err := d.referenceList(el, rdf.SysML+relationshipProperty[ast.RelTyping])
			if err != nil {
				return err
			}
			if len(typed) == 0 || slices.Equal(typed, included) {
				h.skip = append(h.skip, ast.RelTyping)
			}
		} else if !h.hasPrefix || h.prefix != "include" {
			h.words = append(h.words[:h.keywordAt:h.keywordAt], append([]string{"include"}, h.words[h.keywordAt:]...)...)
		}
	}
	return nil
}

// referenceWords writes the feature a referencing head names in place of a declared name.
func (h *usageHeadWriter) referenceWords() error {
	d, el, kind := h.d, h.el, h.kind
	// A `perform` or a state's `entry`/`do`/`exit` names the action it performs,
	// declaring no name of its own (SysML.xtext PerformActionUsageDeclaration),
	// as `event m.start` and `assert c` name an occurrence or a constraint.
	effectReference := h.keyword == "" && el.metaclass == mPerform && len(h.references) > 0 && d.effectMembership(el)
	referencing := referenceMemberKeyword(h.keyword) || h.keyword == "event" || h.asserted || h.variantReference || effectReference
	if referencing && len(h.identWords) > 0 {
		// `event e;` names the `e` it refers to; a declared `e` spells its kind
		// keyword out (`event occurrence e;`), which the graph does not state.
		return &UnsupportedError{
			What: fmt.Sprintf("the `%s` declaration <%s>", h.keyword, el.iri),
			Note: fmt.Sprintf("it declares a name (sysml:declaredName), which `%s` written as the kind keyword cannot: `%s <name>` names the feature it refers to, and a declaration is written `%s %s <name>`, so the notation would come back as a reference to a different element", h.keyword, h.keyword, h.keyword, usageKeyword(kind)),
		}
	}
	if referencing && len(h.identWords) == 0 && len(h.references) == 0 && h.variantName == "" {
		// With neither, `perform;` would come back as a feature named `perform`.
		written := h.keyword
		if h.asserted {
			written = "assert"
		}
		return &UnsupportedError{
			What: fmt.Sprintf("the `%s` declaration <%s>", written, el.iri),
			Note: fmt.Sprintf("it neither declares a name nor names the feature it refers to (sysml:references), the two shapes `%s` is written in, so the notation cannot be rebuilt from the graph", written),
		}
	}
	h.referenced = referencing && len(h.identWords) == 0
	if h.referenced {
		if h.variantName != "" {
			h.words = append(h.words, h.variantName)
		} else {
			h.words = append(h.words, strings.Join(h.references, ", "))
		}
		h.skip = append(h.skip, ast.RelReferences)
		// A qualified usage's redefinition follows the reference as `:>>`
		// (SysML.xtext PerformActionUsageDeclaration & co.); `event` spells it.
		if usageQualifier[el.metaclass] != "" {
			redefined, err := d.clauseNames(el, ast.RelRedefines)
			if err != nil {
				return err
			}
			if len(redefined) > 0 {
				h.words = append(h.words, ":>>", strings.Join(redefined, ", "))
				h.skip = append(h.skip, ast.RelRedefines)
			}
		}
	}
	return nil
}

// multiplicity places the multiplicity part and writes the declared names.
func (h *usageHeadWriter) multiplicity() error {
	d, el := h.d, h.el
	var err error
	// The multiplicity part (`[1] ordered nonunique`) qualifies the type it
	// follows, so it goes with the typing clause and ahead of any further
	// specialization; with no type it follows the name (`x[2] redefines y`) or
	// the reference (`event m.start[1] redefines e`), and with neither it closes
	// the head (`:>> y[2]`).
	h.multPart = d.multiplicityPart(el)
	h.typed, err = d.typingNames(el)
	if err != nil {
		return err
	}
	placed, leads := d.multiplicityPlacement(el)
	// The multiplicity follows the name or the reference when it leads the
	// clauses, and otherwise only when no owned relationship or typing places it.
	inline := leads || (!placed && len(h.typed) == 0)
	switch {
	case inline && len(h.identWords) > 0 && h.multPart != "":
		h.identWords[len(h.identWords)-1] += h.multPart
		h.multPart = ""
	case inline && h.referenced && h.multPart != "":
		h.words[len(h.words)-1] += h.multPart
		h.multPart = ""
	case placed || len(h.typed) > 0:
		h.typedPart, h.multPart = h.multPart, ""
	}
	h.words = append(h.words, h.identWords...)
	return nil
}

// accepted writes the payload and receiver of the accept shorthand.
func (h *usageHeadWriter) accepted() error {
	d, el := h.d, h.el
	// The accept shorthand writes its parameter into the head, ahead of the
	// `via` clause the parent's relationships supply.
	accept := d.acceptParam(el)
	if accept == nil {
		return nil
	}
	// The head writes the payload's declaration alone (SysML.xtext
	// PayloadParameter has no body), so members of its own cannot be
	// written there, and dropping them would change the model.
	if len(d.bodyChildren(accept)) > 0 {
		return &UnsupportedError{
			What: fmt.Sprintf("the accept action <%s>", el.iri),
			Note: fmt.Sprintf("its payload <%s> owns members, and the accept notation writes a payload's declaration alone", accept.iri),
		}
	}
	acceptWords, err := d.payloadWords(accept)
	if err != nil {
		return err
	}
	// The node's own declaration precedes `accept` (SysML.xtext
	// AcceptNodeDeclaration); after the payload it would read as the payload's.
	own, err := d.relationshipWords(el, h.typedPart, append(slices.Clone(h.skip), ast.RelVia)...)
	if err != nil {
		return err
	}
	h.words = append(h.words, own...)
	if h.multPart != "" {
		h.words = append(h.words, strings.TrimSpace(h.multPart))
	}
	h.typedPart, h.multPart = "", ""
	for _, kind := range relationshipOrder {
		if kind != ast.RelVia {
			h.skip = append(h.skip, kind)
		}
	}
	h.words = append(h.words, "accept")
	h.words = append(h.words, acceptWords...)
	if el.metaclass != mAcceptAction {
		return nil
	}
	return h.acceptedVia(accept)
}

// acceptedVia writes the `via p` of an accept: the receiver parameter an AcceptActionUsage
// names as its receiverArgument, or the sysml:via an earlier mapping wrote.
func (h *usageHeadWriter) acceptedVia(accept *element) error {
	d, el := h.d, h.el
	via, err := d.triggerReceiver(el, el, accept)
	if err != nil {
		return err
	}
	// A sysml:via stated beside the receiver parameter must name the
	// same port, as for a trigger, or the graph is refused rather
	// than one of them dropped.
	if d.graph.HasProperty(rdf.IRI(el.iri), rdf.SysML+relationshipProperty[ast.RelVia]) {
		stated, err := d.referenceText(el, rdf.SysML+relationshipProperty[ast.RelVia])
		if err != nil {
			return err
		}
		if !d.sameNames(el, []string{stated}, []string{via}) {
			return &UnsupportedError{
				What: fmt.Sprintf("the accept action <%s>", el.iri),
				Note: fmt.Sprintf("its sysml:via states %q while its receiver parameter states %q, and writing one would drop the other", stated, via),
			}
		}
	}
	if via != "" {
		h.words = append(h.words, "via", via)
		h.skip = append(h.skip, ast.RelVia)
	}
	return nil
}

// relationshipWords writes the specialization clauses the earlier parts left.
func (h *usageHeadWriter) relationshipWords() error {
	d, el, kind := h.d, h.el, h.kind
	var err error
	// `metadata M about x;` writes its typing bare (SysML.xtext MetadataUsageDeclaration).
	if kind == ast.UsageMetadata && len(h.identWords) == 0 && len(h.typed) == 1 {
		h.words = append(h.words, h.typed[0]+h.typedPart)
		h.typedPart = ""
		h.skip = append(h.skip, ast.RelTyping)
	}
	if h.isResult && el.metaclass == mReferenceUsage {
		subsets, err := d.clauseNames(el, ast.RelSubsets)
		if err != nil {
			return err
		}
		if len(subsets) > 0 {
			h.words = append(h.words, ":>", strings.Join(subsets, ", "))
			h.skip = append(h.skip, ast.RelSubsets)
		}
	}
	h.relationships, err = d.relationshipWords(el, h.typedPart, h.skip...)
	if err != nil {
		return err
	}
	h.words = append(h.words, h.relationships...)
	if h.satisfySubject != "" {
		h.words = append(h.words, "by", h.satisfySubject)
	}
	return nil
}

// endWords writes the ends a head relates, and reports whether they close it.
func (h *usageHeadWriter) endWords() (bool, error) {
	d, el := h.d, h.el
	if h.hasEnds {
		// A connector's own multiplicity is its declaration, written ahead of
		// the ends; after them it would read as the last end's.
		declared := h.multPart != "" || len(h.words) > h.declaredAt
		if declared && h.keywordAt < len(h.words) && h.words[h.keywordAt] == "bind" {
			// SysML's `bind` shorthand declares nothing; `bind [1] a = b` gives the
			// first end the `[1]`, so the declaration takes the `binding … bind` form.
			h.words[h.keywordAt] = "binding"
		}
		if _, verbed := d.stringOf(el, rdf.OpenSysML+xEndVerb); !verbed && !declared && h.keywordAt < len(h.words) && !d.kerml(el) {
			// SysML writes ends that follow no declaration after the verb alone:
			// `connect a to b`, never `connection a to b` (SysML.xtext ConnectionUsage).
			if verb, ok := undeclaredEndVerb[h.words[h.keywordAt]]; ok {
				h.words[h.keywordAt] = verb
			}
		}
		if !declared && h.keywordAt < len(h.words) && h.words[h.keywordAt] == "succession" && !d.kerml(el) && !d.endsOwnMultiplicity(el) {
			// The keyword declares a usage whose ends each own a Multiplicity; `first a then b` alone owns none.
			h.words = slices.Delete(h.words, h.keywordAt, h.keywordAt+1)
		}
		ends, err := d.endWords(el, h.endForm, declared)
		if err != nil {
			return false, err
		}
		if h.multPart != "" {
			h.words = append(h.words, strings.TrimSpace(h.multPart))
			h.multPart = ""
		}
		h.words = append(h.words, ends)
		// The `= value` of a binding is one of its ends, already written above.
		if h.endForm == formEquals {
			return true, nil
		}
	}
	return false, nil
}

// closing joins the head and writes what follows its declaration.
func (h *usageHeadWriter) closing() (string, error) {
	d, el := h.d, h.el
	head := strings.Join(h.words, " ") + h.multPart
	// A terminate action usage closes its head with `terminate` (SysML.xtext TerminateActionUsage).
	if el.metaclass == mTerminate {
		head += " terminate"
		if target, ok := d.stringOf(el, rdf.OpenSysML+xExpression); ok {
			head += " " + target
		}
	}
	value, hasValue := d.stringOf(el, rdf.SysML+pValue)
	// An assignment stating no sysx:assignedValue is an older graph's, whose value is the operand after `:=`.
	if _, assigned := d.stringOf(el, rdf.OpenSysML+xAssignedValue); el.metaclass == mAssignment && !assigned {
		hasValue = false
	}
	if hasValue {
		head += " " + d.valueOperator(el) + " " + value
	}
	// A flow stating no ends still writes its payload after its declaration
	// (SysML-textual-bnf FlowDeclaration, MessageDeclaration: `of` follows the
	// value part); one with ends wrote it among them.
	if !h.hasEnds && flowMetaclasses[el.metaclass] {
		payload, err := d.payloadText(el)
		if err != nil {
			return "", err
		}
		if payload != "" {
			head += " of " + payload
		}
	}
	return head, nil
}

// valueOperator is the operator a feature value was written with, rebuilt from
// its isDefault and isInitial flags: `=`, `:=`, `default =` or `default :=`.
func (d *decoder) valueOperator(el *element) string {
	op := "="
	if d.boolOf(el, rdf.SysML+pIsInitial) {
		op = ":="
	}
	if d.boolOf(el, rdf.SysML+pIsDefault) {
		return "default " + op
	}
	return op
}

// conditionHead rebuilds a condition member from its properties: an inline
// condition (`assert x > 0`), the constraint it states (`require R`), or the
// constraint it declares (`assume constraint c : C default = v`, or a nested
// `constraint { … }`).
func (d *decoder) conditionHead(el *element, keyword string) (string, error) {
	var words []string
	if keyword != "" {
		words = append(words, keyword)
	}
	if d.boolOf(el, rdf.SysML+"isNegated") {
		words = append(words, "not")
	}
	// Prefix metadata follows the member keyword and introduces a constraint
	// declaration: `assume #goal constraint c` (RequirementConstraintUsage).
	prefixes, err := d.prefixWords(el)
	if err != nil {
		return "", err
	}
	if len(prefixes) > 0 && keyword == "" {
		return "", d.missing(el, "sysx:"+xDeclaredKeyword, "a prefix annotation on a condition follows its keyword")
	}
	words = append(words, prefixes...)
	references, err := d.referenceList(el, rdf.SysML+relationshipProperty[ast.RelReferences])
	if err != nil {
		return "", err
	}
	var skip []ast.RelationshipKind
	// The declaration form states its keyword; a graph written before it did
	// is one only where a body follows and nothing is referenced.
	hasBody := d.boolOf(el, rdf.OpenSysML+xHasBody)
	declared := hasBody && len(references) == 0
	if el.metaclass == mAssume || el.metaclass == mRequire || el.metaclass == mConstraintUsage {
		if written, ok := d.stringOf(el, rdf.OpenSysML+xDeclaredKeyword); ok {
			if written != "constraint" {
				return "", &UnsupportedError{
					What: fmt.Sprintf("the condition member <%s>", el.iri),
					Note: fmt.Sprintf("its sysx:%s %q is not a form of a %s member, which declares a `constraint` or states one bare", xDeclaredKeyword, written, keyword),
				}
			}
			declared = true
		}
	}
	switch condition, ok := d.stringOf(el, rdf.OpenSysML+xCondition); {
	case ok:
		if len(prefixes) > 0 {
			return "", d.unprefixedCondition(el, "an inline condition")
		}
		if err := d.inlineConditionOnly(el, keyword, declared, references, hasBody); err != nil {
			return "", err
		}
		words = append(words, condition)
		return strings.Join(words, " "), nil
	case declared:
		// The nested-constraint form spells out the kind it declares, so the
		// braces that follow are read as a constraint body rather than a name.
		words = append(words, "constraint")
		words = append(words, d.identWords(el)...)
	case len(references) > 0:
		if len(prefixes) > 0 {
			return "", d.unprefixedCondition(el, "a constraint reference")
		}
		// The constraint the member states comes first; any further `::>` it
		// declares follows with the other specializations.
		words = append(words, references[0])
		if rest := references[1:]; len(rest) > 0 {
			words = append(words, relationshipSyntax[ast.RelReferences], strings.Join(rest, ", "))
		}
		skip = append(skip, ast.RelReferences)
	default:
		return "", d.missing(el, "sysx:"+xCondition, "a condition member states a condition")
	}
	// The constraint usage's own head — specializations, then `[1]`, then
	// `= value` — in the order the requirement member parser reads it.
	relationships, err := d.relationshipWords(el, "", skip...)
	if err != nil {
		return "", err
	}
	words = append(words, relationships...)
	head := strings.Join(words, " ") + d.multiplicityText(el)
	if value, ok := d.stringOf(el, rdf.SysML+pValue); ok {
		head += " " + d.valueOperator(el) + " " + value
	}
	return head, nil
}

// inlineConditionOnly refuses an inline condition that also carries facts of
// the declaration or reference forms, which writing the condition alone would drop.
func (d *decoder) inlineConditionOnly(el *element, keyword string, declared bool, references []string, hasBody bool) error {
	var extra []string
	if declared {
		extra = append(extra, "declares a `constraint`")
	}
	if hasBody || len(d.bodyChildren(el)) > 0 {
		extra = append(extra, "has a body")
	}
	if len(references) > 0 {
		extra = append(extra, "states a constraint through sysml:"+relationshipProperty[ast.RelReferences])
	}
	if len(d.identWords(el)) > 0 {
		extra = append(extra, "declares a name")
	}
	if relationships, err := d.relationshipWords(el, ""); err != nil {
		return err
	} else if len(relationships) > 0 {
		extra = append(extra, "declares specializations")
	}
	if d.multiplicityText(el) != "" {
		extra = append(extra, "declares a multiplicity")
	}
	if _, ok := d.stringOf(el, rdf.SysML+pValue); ok {
		extra = append(extra, "has a value")
	}
	if len(extra) == 0 {
		return nil
	}
	form := "condition"
	if keyword != "" {
		form = keyword
	}
	return &UnsupportedError{
		What: fmt.Sprintf("the condition member <%s>", el.iri),
		Note: fmt.Sprintf("it states an inline condition (sysx:%s) and also %s; a %s member is written in one form, and writing the condition alone would drop the rest", xCondition, strings.Join(extra, ", "), form),
	}
}

// unprefixedCondition reports a prefix annotation on a condition member whose
// form has no prefix position; only a constraint declaration takes one.
func (d *decoder) unprefixedCondition(el *element, form string) error {
	return &UnsupportedError{
		What: fmt.Sprintf("the condition member <%s>", el.iri),
		Note: fmt.Sprintf("a prefix annotation qualifies a constraint declaration (`assume #M constraint c`), and this member states %s, which has no position for one", form),
	}
}

// isResultExpression reports whether el is the result expression of a body:
// the Expression a ResultExpressionMembership owns, written back bare.
func (d *decoder) isResultExpression(el *element) bool {
	m, owned := d.owningMembership[el.iri]
	return owned && d.metaclass(rdf.IRI(m.iri)) == mResultExpressionMembership
}

// isTrailingCondition reports whether el is the keyword-less condition closing its body,
// written bare as its result expression: a lone name with `;` would declare a feature.
func (d *decoder) isTrailingCondition(el *element) bool {
	if el.metaclass != mConstraint || el.owner == nil {
		return false
	}
	if _, ok := d.stringOf(el, rdf.OpenSysML+xCondition); !ok {
		return false
	}
	if _, ok := d.stringOf(el, rdf.OpenSysML+xDeclaredKeyword); ok {
		return false
	}
	members := d.bodyChildren(el.owner)
	return len(members) > 0 && members[len(members)-1] == el
}

// acceptParam returns the synthetic parameter of an accept shorthand, whose
// notation belongs in its parent's declaration head: the parameter flagged
// sysml:isAccept, else the one an AcceptActionUsage names as its
// sysml:payloadParameter, which is how a graph stating the metamodel alone
// marks it.
func (d *decoder) acceptParam(el *element) *element {
	for _, child := range el.children {
		if d.boolOf(child, rdf.SysML+"isAccept") {
			return child
		}
	}
	if el.metaclass != mAcceptAction {
		return nil
	}
	for _, stated := range d.graph.Objects(rdf.IRI(el.iri), rdf.SysML+pPayloadParameter) {
		for _, child := range el.children {
			if child.iri == stated.Value {
				return child
			}
		}
	}
	return nil
}

// payloadWords writes the payload parameter an accept declares, after `accept`.
func (d *decoder) payloadWords(accept *element) ([]string, error) {
	words := d.identWords(accept)
	// The payload's multiplicity part follows its typing (SysML v2 8.2.2.16 PayloadFeatureSpecializationPart).
	part := d.multiplicityPart(accept)
	typed, err := d.typingNames(accept)
	if err != nil {
		return nil, err
	}
	placed, _ := d.multiplicityPlacement(accept)
	relationships, err := d.relationshipWords(accept, part)
	if err != nil {
		return nil, err
	}
	words = append(words, relationships...)
	// With no typing to follow and no membership placing it, the part ends the specializations.
	if !placed && len(typed) == 0 && part != "" && len(relationships) > 0 {
		words = append(words, strings.TrimSpace(part))
	}
	// A trigger (`when`/`at`/`after` …) is what the payload accepts, written
	// in place of a type rather than as a value clause.
	if trigger, ok := d.stringOf(accept, rdf.SysML+pValue); ok {
		words = append(words, trigger)
	}
	return words, nil
}

// missing reports a graph element that cannot be written back as notation
// because a property its declaration is built from is absent.
func (d *decoder) missing(el *element, property, why string) error {
	return &UnsupportedError{
		What: fmt.Sprintf("the element <%s>", el.iri),
		Note: fmt.Sprintf("it has no %s, and %s, so no valid declaration can be written for it", property, why),
	}
}

func (d *decoder) importHead(el *element) (string, error) {
	var words []string
	// An expose is always protected and always imports all (SysML v2 8.3.26.2),
	// so its keyword states both: writing them as well does not parse. An older
	// graph states an expose as a flag on an abstract sysml:Import.
	expose := el.metaclass == mNamespaceExpose || el.metaclass == mMembershipExpose || d.boolOf(el, rdf.OpenSysML+xExpose)
	if keyword := d.visibility(el); keyword != "" && !expose {
		words = append(words, keyword)
	}
	if expose {
		words = append(words, "expose")
	} else {
		words = append(words, "import")
		if d.boolOf(el, rdf.SysML+pIsImportAll) {
			words = append(words, "all")
		}
	}
	// A filter package's import is the one whose target and recursion the
	// notation writes; the outer import imports the package.
	target := el
	if pkg, ok := d.filterPackageOf(rdf.IRI(el.iri)); ok {
		inner, _, err := d.filterPackageParts(el, pkg)
		if err != nil {
			return "", err
		}
		probe := *el
		probe.iri, probe.metaclass = inner.Value, d.metaclass(inner)
		target = &probe
	}
	imported, err := d.importedName(target)
	if err != nil {
		return "", err
	}
	if imported == "" {
		property := pImportedNamespace
		if target.metaclass == mMembershipImport || target.metaclass == mMembershipExpose {
			property = pImportedMembership
		}
		return "", d.missing(target, sysmlPrefix+property, "an import names the namespace or membership it imports")
	}
	// `P::*::**` imports the members of P recursively; `P::**` imports P itself
	// and, recursively, its members. An older graph states the kind of an
	// abstract sysml:Import as a flag.
	if target.metaclass == mNamespaceImport || target.metaclass == mNamespaceExpose || d.boolOf(target, rdf.OpenSysML+"isNamespaceImport") {
		imported += "::*"
	}
	if d.boolOf(target, rdf.SysML+pIsRecursive) || d.boolOf(target, rdf.OpenSysML+pIsRecursive) {
		imported += "::**"
	}
	filter, err := d.importFilter(el)
	if err != nil {
		return "", err
	}
	if filter != "" {
		imported += "[" + filter + "]"
	}
	words = append(words, imported)
	return strings.Join(words, " "), nil
}

// filterPackageOf is the unnamed Package an import owns and imports — the
// filter package `import X::*[c]` stands for — or nothing.
func (d *decoder) filterPackageOf(subject rdf.Term) (rdf.Term, bool) {
	pkg, ok := d.graph.Object(subject, rdf.SysML+pImportedNamespace)
	if !ok || d.metaclass(pkg) != mPackage || hasAddress(d.graph, pkg) {
		return rdf.Term{}, false
	}
	owner, ok := d.graph.Object(pkg, rdf.SysML+pOwningRelationship)
	return pkg, ok && owner == subject
}

// isFilterPackageNode tells a filter package, or the import it owns, which the
// import that owns the package writes as its own target and filter.
func (d *decoder) isFilterPackageNode(subject rdf.Term) bool {
	if d.metaclass(subject) == mPackage {
		owner, ok := d.graph.Object(subject, rdf.SysML+pOwningRelationship)
		if !ok || !ontology.IsAncestorOrSelf(d.metaclass(owner), mImport) {
			return false
		}
		_, ok = d.filterPackageOf(owner)
		return ok
	}
	if ontology.IsAncestorOrSelf(d.metaclass(subject), mImport) {
		if owner, ok := d.graph.Object(subject, rdf.SysML+pImportOwningNamespace); ok {
			return d.isFilterPackageNode(owner)
		}
	}
	return false
}

// filterPackageParts is the import a filter package owns and its filter conditions in the
// order written, refusing a package without exactly one import and a condition.
func (d *decoder) filterPackageParts(el *element, pkg rdf.Term) (rdf.Term, []rdf.Term, error) {
	var imports, memberships []rdf.Term
	conditions := map[rdf.Term]rdf.Term{}
	for _, rel := range d.graph.Objects(pkg, rdf.SysML+pOwnedRelationship) {
		switch metaclass := d.metaclass(rel); {
		case ontology.IsAncestorOrSelf(metaclass, mImport):
			imports = append(imports, rel)
		case metaclass == mElementFilterMembership:
			condition, ok := d.graph.Object(rel, rdf.SysML+pCondition)
			if !ok {
				if condition, ok = d.graph.Object(rel, rdf.SysML+pMemberElement); !ok {
					return rdf.Term{}, nil, d.missing(&element{iri: rel.Value}, sysmlPrefix+pCondition, "an element filter states the condition it filters by")
				}
			}
			memberships = append(memberships, rel)
			conditions[rel] = condition
		}
	}
	if len(imports) != 1 || len(memberships) == 0 {
		return rdf.Term{}, nil, &UnsupportedError{
			What: fmt.Sprintf("the import <%s>", el.iri),
			Note: fmt.Sprintf("its filter package owns %d imports and %d element filters, and `import X::*[c]` writes one import and a filter for each bracket", len(imports), len(memberships)),
		}
	}
	ordered := make([]rdf.Term, len(memberships))
	if !slices.ContainsFunc(memberships, func(membership rdf.Term) bool {
		return d.graph.HasProperty(membership, rdf.OpenSysML+xMemberIndex)
	}) {
		// A graph that states no index (the interchange form) lists them in ownedRelationship order.
		for i, membership := range memberships {
			ordered[i] = conditions[membership]
		}
		return imports[0], ordered, nil
	}
	for _, membership := range memberships {
		index := intOf(d.graph, membership, rdf.OpenSysML+xMemberIndex)
		if index < 0 || index >= len(ordered) || ordered[index].Value != "" {
			return rdf.Term{}, nil, &UnsupportedError{
				What: fmt.Sprintf("the import <%s>", el.iri),
				Note: "its filter package's element filters do not state the order they are written in",
			}
		}
		ordered[index] = conditions[membership]
	}
	return imports[0], ordered, nil
}

// importFilter is the filters an import writes in brackets, its filter package's conditions;
// a lone one agrees with the collapsed sysx:filter where a graph states it too.
func (d *decoder) importFilter(el *element) (string, error) {
	collapsed, hasCollapsed := d.stringOf(el, rdf.OpenSysML+xFilter)
	pkg, ok := d.filterPackageOf(rdf.IRI(el.iri))
	if !ok {
		return collapsed, nil
	}
	_, conditions, err := d.filterPackageParts(el, pkg)
	if err != nil {
		return "", err
	}
	texts := make([]string, len(conditions))
	for i, condition := range conditions {
		if texts[i], err = d.expressionOperand(condition, el, bindConditional); err != nil {
			return "", err
		}
	}
	text := strings.Join(texts, "][")
	if hasCollapsed && collapsed != text {
		return "", &UnsupportedError{
			What: fmt.Sprintf("the import <%s>", el.iri),
			Note: fmt.Sprintf("its sysx:filter %q and its filter package's condition %q disagree, so it is not clear which to write", collapsed, text),
		}
	}
	return text, nil
}

// importedName is the name an import writes: a namespace import's namespace, a
// membership import's membership — the member it owns, an alias, or the name
// as written — and, from an older graph, the namespace an abstract import states.
func (d *decoder) importedName(el *element) (string, error) {
	subject := rdf.IRI(el.iri)
	memberships := d.graph.Objects(subject, rdf.SysML+pImportedMembership)
	namespaces := d.graph.Objects(subject, rdf.SysML+pImportedNamespace)
	if len(memberships)+len(namespaces) > 1 {
		return "", &UnsupportedError{
			What: fmt.Sprintf("the import <%s>", el.iri),
			Note: fmt.Sprintf("an import names one element, and it states %d across %s, so all but one would be dropped",
				len(memberships)+len(namespaces), curieList([]string{pImportedMembership, pImportedNamespace})),
		}
	}
	// A concrete import class fixes which property names its target; the wrong
	// one would be written with the other kind's syntax and import a different set.
	namespaceClass := el.metaclass == mNamespaceImport || el.metaclass == mNamespaceExpose
	membershipClass := el.metaclass == mMembershipImport || el.metaclass == mMembershipExpose
	if (namespaceClass && len(memberships) > 0) || (membershipClass && len(namespaces) > 0) {
		stated, wanted := pImportedMembership, pImportedNamespace
		if membershipClass {
			stated, wanted = pImportedNamespace, pImportedMembership
		}
		return "", &UnsupportedError{
			What: fmt.Sprintf("the import <%s>", el.iri),
			Note: fmt.Sprintf("a %s names its target with %s%s, and it states %s%s instead, so writing it as either kind would import a different set",
				sysmlPrefix+el.metaclass, sysmlPrefix, wanted, sysmlPrefix, stated),
		}
	}
	if len(memberships) == 0 {
		if membershipClass {
			elements := d.graph.Objects(subject, rdf.SysML+pImportedElement)
			if len(elements) > 1 {
				return "", &UnsupportedError{
					What: fmt.Sprintf("the import <%s>", el.iri),
					Note: fmt.Sprintf("a membership import names one element, and it states %d %s%s values", len(elements), sysmlPrefix, pImportedElement),
				}
			}
			if len(elements) == 1 {
				return d.referenceName(elements[0], el)
			}
			return "", nil
		}
		return d.referenceText(el, rdf.SysML+pImportedNamespace)
	}
	term := memberships[0]
	if term.IsLiteral() {
		return d.referenceName(term, el)
	}
	if m, ok := d.memberships[term.Value]; ok {
		return d.referenceName(rdf.IRI(m.member), el)
	}
	if root, ok := d.rootOfMembership(term); ok {
		return d.referenceName(root, el)
	}
	if lib, ok := d.libraryCatalog.OwningMembership(rdf.LocalName(term.Value)); ok {
		return d.referenceName(rdf.ElementIRIForID(lib.ID), el)
	}
	// A library alias is imported under the name its Membership gives the member.
	if alias, ok := d.librarySnapshot.orShared().anonymous.AliasMembership(rdf.LocalName(term.Value)); ok {
		return d.referenceName(rdf.String(alias.Owner.FQN+"::"+alias.Symbol.Name), el)
	}
	return d.referenceName(term, el)
}

// rootOfMembership is the root a membership of its document's root Namespace owns. The graph leaves
// that membership out, so its id is the one the wrapper mints for the root (rootWrappers).
func (d *decoder) rootOfMembership(membership rdf.Term) (rdf.Term, bool) {
	if d.rootMemberships == nil {
		d.rootMemberships = map[string]rdf.Term{}
		roots := unownedElements(d.graph)
		sort.SliceStable(roots, func(i, j int) bool {
			return intOf(d.graph, roots[i], rdf.OpenSysML+xMemberIndex) < intOf(d.graph, roots[j], rdf.OpenSysML+xMemberIndex)
		})
		for _, w := range rootWrappers(d.graph, roots) {
			for i, root := range w.roots {
				if w.memberships[i].Value != "" {
					d.rootMemberships[w.memberships[i].Value] = root
				}
			}
		}
	}
	root, ok := d.rootMemberships[membership.Value]
	return root, ok
}

func (d *decoder) aliasHead(el *element) (string, error) {
	var words []string
	if keyword := d.visibility(el); keyword != "" {
		words = append(words, keyword)
	}
	words = append(words, "alias")
	// A Membership names its member (KerML.xtext AliasMember); an older graph
	// declared the alias's own name.
	if short, ok := d.nameOf(el, rdf.SysML+pMemberShortName); ok {
		words = append(words, "<"+nameText(short)+">")
	}
	if name, ok := d.nameOf(el, rdf.SysML+pMemberName); ok {
		words = append(words, nameText(name))
	}
	words = append(words, d.identWords(el)...)
	forName, err := d.referenceText(el, rdf.SysML+pMemberElement)
	if err != nil {
		return "", err
	}
	if forName == "" {
		if forName, err = d.referenceText(el, rdf.SysML+pAliasFor); err != nil {
			return "", err
		}
	}
	if forName == "" {
		return "", d.missing(el, sysmlPrefix+pMemberElement, "an alias names the element it stands for")
	}
	words = append(words, "for", forName)
	return strings.Join(words, " "), nil
}

func (d *decoder) dependencyHead(el *element) (string, error) {
	var words []string
	if keyword := d.visibility(el); keyword != "" {
		words = append(words, keyword)
	}
	prefixes, err := d.prefixWords(el)
	if err != nil {
		return "", err
	}
	words = append(words, prefixes...)
	words = append(words, "dependency")
	words = append(words, d.identWords(el)...)
	clients, err := d.referenceList(el, rdf.SysML+pClient)
	if err != nil {
		return "", err
	}
	suppliers, err := d.referenceList(el, rdf.SysML+pSupplier)
	if err != nil {
		return "", err
	}
	if len(clients) == 0 {
		return "", d.missing(el, sysmlPrefix+pClient, "a dependency runs from at least one client")
	}
	if len(suppliers) == 0 {
		return "", d.missing(el, sysmlPrefix+pSupplier, "a dependency runs to at least one supplier")
	}
	// `from` is what separates the clients from a name: without it, the first
	// client would be read as the dependency's own name.
	words = append(words, "from", strings.Join(clients, ", "))
	words = append(words, "to", strings.Join(suppliers, ", "))
	return strings.Join(words, " "), nil
}

// relationshipElementHead rebuilds a keyword-first relationship member from its
// ordered ends: `specialization Gen subtype A specializes B`.
func (d *decoder) relationshipElementHead(el *element) (string, error) {
	keyword, stated := d.stringOf(el, rdf.OpenSysML+xDeclaredKeyword)
	if !stated {
		// A graph without the mapping's own keys states the form by its metaclass alone.
		keyword = relationshipMemberKeyword[el.metaclass]
	}
	form, ok := relationshipMemberSyntax[keyword]
	if !ok {
		return "", &UnsupportedError{What: fmt.Sprintf("the relationship keyword %q of %s", keyword, el.iri)}
	}
	if err := d.relationshipHasTarget(el, form.target); err != nil {
		return "", err
	}
	source, err := d.relationshipEndName(el, form.source)
	if err != nil {
		return "", err
	}
	target, err := d.relationshipEndName(el, form.target)
	if err != nil {
		return "", err
	}
	var words []string
	if keyword := d.visibility(el); keyword != "" {
		words = append(words, keyword)
	}
	prefix, ok := d.stringOf(el, rdf.OpenSysML+xDeclaredPrefix)
	if !ok && !stated && keyword != "featuring" && len(d.identWords(el)) > 0 {
		// Only the prefix keyword gives such a relationship a place for its own name.
		prefix, ok = relationshipMemberPrefix[keyword], true
	}
	if ok {
		words = append(words, prefix)
		words = append(words, d.identWords(el)...)
		words = append(words, keyword)
	} else {
		words = append(words, keyword)
		words = append(words, d.identWords(el)...)
	}
	if keyword == "featuring" {
		// `featuring of f by T` names the relationship before its featured end.
		if len(d.identWords(el)) > 0 {
			words = append(words, "of")
		}
		return strings.Join(append(words, source, "by", target), " "), nil
	}
	return strings.Join(append(words, source, form.separator, target), " "), nil
}

// declaredAll reports the `all` of a declaration: the flag this mapping states for it, else, in a
// graph of the metamodel alone, the isSufficient the keyword notates. A connection definition is
// sufficient whatever is written (SysML v2.1 8.3.13.3), so its flag notates nothing.
func (d *decoder) declaredAll(el *element) bool {
	if d.graph.HasProperty(rdf.IRI(el.iri), rdf.SysML+"isAll") {
		return d.boolOf(el, rdf.SysML+"isAll")
	}
	return d.boolOf(el, rdf.SysML+"isSufficient") && !ontology.IsAncestorOrSelf(el.metaclass, "ConnectionDefinition")
}

// relationshipHasTarget refuses a relationship element that names no target end. The
// writer leaves the end out when the name written for it resolved to nothing, and a
// graph has no place for a name that is not an element.
func (d *decoder) relationshipHasTarget(el *element, target string) error {
	if d.graph.HasProperty(rdf.IRI(el.iri), rdf.SysML+target) {
		return nil
	}
	return &UnsupportedError{
		What: fmt.Sprintf("the %s <%s>", el.metaclass, el.iri),
		Note: fmt.Sprintf("it states no sysml:%s: the element it relates to is not in the graph, as when the name written for it resolved to nothing, so the declaration cannot be written without dropping it", target),
	}
}

// relationshipEndName reads one end of a relationship element, which the
// notation always writes.
func (d *decoder) relationshipEndName(el *element, property string) (string, error) {
	names, err := d.referenceList(el, rdf.SysML+property)
	if err != nil {
		return "", err
	}
	if len(names) != 1 {
		return "", d.missing(el, sysmlPrefix+property, "a relationship relates exactly one element at each end")
	}
	return names[0], nil
}

func (d *decoder) commentHead(el *element) (string, error) {
	// The keyword is what makes this a declared element rather than lexical
	// trivia, so it is written even when nothing identifies the comment.
	words := []string{"comment"}
	words = append(words, d.identWords(el)...)
	about, err := d.aboutList(el)
	if err != nil {
		return "", err
	}
	if len(about) > 0 {
		words = append(words, "about", strings.Join(about, ", "))
	}
	words = append(words, d.localeWords(el)...)
	return d.withBody(el, words)
}

func (d *decoder) documentationHead(el *element) (string, error) {
	words := []string{"doc"}
	words = append(words, d.identWords(el)...)
	words = append(words, d.localeWords(el)...)
	return d.withBody(el, words)
}

// withBody ends an annotation head with the REGULAR_COMMENT that reads back as
// its sysml:body; its later lines are indented where the head is printed.
func (d *decoder) withBody(el *element, words []string) (string, error) {
	body, _ := d.stringOf(el, rdf.SysML+pBody)
	comment, ok := source.CommentText(body, "")
	if !ok {
		return "", &UnsupportedError{
			What: fmt.Sprintf("the element <%s>", el.iri),
			Note: "its sysml:body holds `*/` or a carriage return, which no comment body can carry",
		}
	}
	return strings.Join(words, " ") + " " + comment, nil
}

func (d *decoder) representationHead(el *element) (string, error) {
	words := []string{"rep"}
	words = append(words, d.identWords(el)...)
	language, ok := d.stringOf(el, rdf.SysML+pLanguage)
	if !ok {
		return "", d.missing(el, sysmlPrefix+pLanguage, "a textual representation states the language it is written in")
	}
	words = append(words, "language", source.StringText(language))
	return d.withBody(el, words)
}

func (d *decoder) multiplicityHead(el *element) (string, error) {
	words := []string{"multiplicity"}
	words = append(words, d.identWords(el)...)
	if mult := d.multiplicityText(el); mult != "" {
		words = append(words, mult)
	}
	// A MultiplicitySubset states its bounds by subsetting instead of a range.
	subsets, err := d.referenceText(el, rdf.SysML+relationshipProperty[ast.RelSubsets])
	if err != nil {
		return "", err
	}
	if subsets != "" {
		words = append(words, "subsets", subsets)
	}
	return strings.Join(words, " "), nil
}

// A comment or doc declaration whose head carries a locale needs the `locale`
// keyword written back out.
func (d *decoder) localeWords(el *element) []string {
	locale, ok := d.stringOf(el, rdf.SysML+pLocale)
	if !ok {
		return nil
	}
	return []string{"locale", source.StringText(locale)}
}

// keywordOr returns the kind keyword the author wrote, falling back to the
// canonical one when the graph does not record a synonym.
func (d *decoder) keywordOr(el *element, canonical string) string {
	if written, ok := d.stringOf(el, rdf.OpenSysML+xDeclaredKeyword); ok && written != "" {
		return written
	}
	// A declaration that wrote no kind keyword takes its kind from its owner; an end written after
	// its cross feature states one, which is what parts the two (SysML.xtext EndUsagePrefix).
	if d.boolOf(el, rdf.OpenSysML+xImplicitKind) {
		if d.ownedCrossFeature(el) == nil {
			return ""
		}
		if el.metaclass == keywordMetaclass["ref"] {
			return "ref"
		}
	}
	return canonical
}

// implicitRedefinitionName is the name a metadata body's `name = …` member
// writes: the name of the one feature its implicit Redefinition targets, or
// "" when the member redefines none or several — which the notation cannot
// write bare, so the `:>>` form stays.
func (d *decoder) implicitRedefinitionName(el *element) (string, error) {
	terms := d.graph.Objects(rdf.IRI(el.iri), rdf.SysML+relationshipProperty[ast.RelRedefines])
	if len(terms) != 1 {
		return "", nil
	}
	if terms[0].IsLiteral() {
		segments, ok := source.QualifiedNameSegments(terms[0].Value)
		if !ok {
			segments = strings.Split(terms[0].Value, "::")
		}
		return nameText(segments[len(segments)-1]), nil
	}
	_, name, err := d.namedMember(terms[0])
	if err != nil {
		return "", err
	}
	return nameText(name), nil
}

// qualifiedReferences respells, in more than one segment, each written
// reference among el's terms whose element the graph links, and wants every
// later spelling of it qualified too.
func (d *decoder) qualifiedReferences(el *element, terms []rdf.Term, written []string) ([]string, error) {
	if len(terms) != len(written) {
		return written, nil
	}
	out := slices.Clone(written)
	for i, term := range terms {
		if term.IsLiteral() {
			continue
		}
		if isChain, err := d.chainFeatureTerm(term); err != nil {
			return nil, err
		} else if isChain {
			continue
		}
		target, err := d.referencedElement(term.Value)
		if err != nil {
			return nil, err
		}
		key := nameKey{member: d.writtenQName(el), target: target.qname}
		ref, ok := d.wanted.references[key]
		if !ok {
			continue
		}
		ref.qualifiedOnly = true
		if spellings := qualifiedSpellings([]string{ref.written}); len(spellings) == 0 {
			if qualified := qualifiedSpellings(referenceSpellings(ref.qualified)); len(qualified) > 0 {
				ref.written = qualified[0]
				out[i] = qualifiedNameText(ref.written)
			}
		}
		d.wanted.references[key] = ref
	}
	return out, nil
}

// literalVariantName writes a variant whose reference the graph keeps as a
// name it does not link (an unresolved `variant x;`): a single name only for
// the variant that answers to it, since `variant x;` is read as that variant.
// A qualified name is written as the reference form; any other single name is
// refused, as no notation states it.
func (d *decoder) literalVariantName(el *element, term rdf.Term) (string, error) {
	segments := naming.Segments(term.Value)
	if len(segments) != 1 {
		return "", nil
	}
	name := identityName(segments[0])
	if lastName(d.writtenQName(el)) == name {
		return nameText(name), nil
	}
	return "", &UnsupportedError{
		What: fmt.Sprintf("the variant <%s>", el.iri),
		Note: fmt.Sprintf("it references the name %q, which the graph links to no element: `variant %s;` would be a variant named %s, which it is not, and a single name has no reference form", term.Value, term.Value, term.Value),
	}
}

// lastName is the decoded name of a qualified name's last segment, so a
// quoted `'a::b'` compares as the one name it is.
func lastName(qname string) string {
	segments := naming.Segments(qname)
	return identityName(segments[len(segments)-1])
}

// variantName is the name a VariantReference is written by, `variant x;`: the
// name of the one feature it references, when that is also the name the
// variant answers to; the check that x reaches that feature from the variation
// is wanted of the rendering. Empty when the reference is written instead
// (`variant P::x;`, `variant a.b;`).
func (d *decoder) variantName(el *element, terms []rdf.Term) (string, error) {
	if len(terms) != 1 {
		return "", nil
	}
	if terms[0].IsLiteral() {
		return d.literalVariantName(el, terms[0])
	}
	if isChain, err := d.chainFeatureTerm(terms[0]); err != nil || isChain {
		return "", err
	}
	target, name, err := d.namedMember(terms[0])
	if err != nil {
		return "", err
	}
	qname := d.writtenQName(el)
	if lastName(qname) != name {
		return "", nil
	}
	d.wanted.variants[qname] = target.qname
	return nameText(name), nil
}

// metadataBodyMember reports whether el is a `text = "…"` line inside a
// metadata body: a ReferenceUsage owned through a FeatureMembership under a
// MetadataUsage, declaring no kind keyword of its own.
func (d *decoder) metadataBodyMember(el *element) bool {
	if el.metaclass != "ReferenceUsage" {
		return false
	}
	subject := rdf.IRI(el.iri)
	if d.graph.HasProperty(subject, rdf.OpenSysML+xDeclaredKeyword) {
		return false
	}
	membership := firstIRI(d.graph, subject, pOwningMembership, pOwningRelationship)
	if membership.IsLiteral() {
		return false
	}
	if d.metaclass(membership) != "FeatureMembership" {
		return false
	}
	owner := firstIRI(d.graph, rdf.IRI(membership.Value), pMembershipOwningNamespace, pOwningRelatedElement, pOwner)
	if owner.IsLiteral() {
		return false
	}
	return d.metaclass(owner) == "MetadataUsage"
}

// underActionMembership reports whether a membership that supplies the
// keyword owns el — a state's subaction or a transition's effect — where the
// metaclass's own qualifier does not apply (`do action f`, not `perform f`).
// A legacy graph owns a transition's effect through a plain FeatureMembership;
// a state's ordinary members keep their qualifier, perform included.
func (d *decoder) underActionMembership(el *element) bool {
	ms := firstIRI(d.graph, rdf.IRI(el.iri), pOwningMembership, pOwningRelationship)
	m := d.metaclass(ms)
	if m == mSubaction || m == mTransitionFeatureMembership {
		return true
	}
	if m != "FeatureMembership" {
		return false
	}
	owner := firstIRI(d.graph, rdf.IRI(ms.Value), pMembershipOwningNamespace, pOwningRelatedElement, pOwner)
	return d.metaclass(owner) == mTransition
}

// keywordTyped checks that a keyword the graph types agrees with its typing:
// the portion kind, the event typing or the AssertConstraintUsage metaclass.
func (d *decoder) keywordTyped(el *element, keyword, portion string, event bool) error {
	var stated, expected string
	first, _, _ := strings.Cut(keyword, " ")
	switch first {
	case "snapshot", "timeslice":
		if portion == keyword {
			return nil
		}
		stated, expected = sysmlPrefix+pPortionKind+" "+strconv.Quote(portion), strconv.Quote(keyword)
		if portion == "" {
			stated = "no " + sysmlPrefix + pPortionKind
		}
	case "event":
		if event {
			return nil
		}
		stated, expected = "the metaclass "+el.metaclass, mEventOccurrenceUsage
	case "perform", "exhibit", "include", "assert", "satisfy":
		if usageQualifier[el.metaclass] == first {
			return nil
		}
		stated, expected = "the metaclass "+el.metaclass, qualifierMetaclass[first]
	default:
		return nil
	}
	return &UnsupportedError{
		What: fmt.Sprintf("the `%s` declaration <%s>", keyword, el.iri),
		Note: fmt.Sprintf("it has %s, not the %s its keyword states, so the notation cannot be rebuilt without declaring something else", stated, expected),
	}
}

// kerml reports whether el is written under KerML's grammar: the one its root
// records, else the library document's, else SysML — as candidateName reads it.
func (d *decoder) kerml(el *element) bool {
	root := el
	for root.owner != nil {
		root = root.owner
	}
	language, ok := d.stringOf(root, rdf.OpenSysML+xSourceLanguage)
	if _, hasText := d.graph.Lexical(rdf.IRI(root.iri), rdf.OpenSysML+xSourceText); !ok && !hasText {
		language = d.libraryLanguage()
	}
	return language == "kerml"
}

// derivedConstantEnd reports an end stated to vary in time: its isConstant is derived
// (SysML v2.1 §8.2.2.6.1), so the notation carries no `constant` keyword for it.
func (d *decoder) derivedConstantEnd(el *element) bool {
	return d.boolOf(el, rdf.SysML+"isEnd") && d.boolOf(el, rdf.SysML+"mayTimeVary")
}

// constantKeyword spells isConstant for the grammar: KerML.xtext FeaturePrefix
// `isConstant ?= 'const'`, SysML.xtext RefPrefix `isConstant ?= 'constant'`.
func constantKeyword(kerml bool) string {
	if kerml {
		return "const"
	}
	return "constant"
}

// typedByKeyword spells a typing where `:` cannot: KerML.xtext TypedBy `'typed' 'by'`,
// SysML.xtext DefinedByKeyword `'defined' 'by'`.
func typedByKeyword(kerml bool) string {
	if kerml {
		return "typed by"
	}
	return "defined by"
}

// portionPrefix reports whether isPortion is written as KerML's `portion`; SysML has no
// such prefix, so there the flag is carried by a portion kind and refused without one.
func (d *decoder) portionPrefix(el *element, kerml bool, portion string) (bool, error) {
	if !d.boolOf(el, rdf.SysML+"isPortion") {
		return false, nil
	}
	switch {
	case kerml && !d.boolOf(el, rdf.SysML+"isComposite"):
		return false, &UnsupportedError{
			What: fmt.Sprintf("the portion <%s>", el.iri),
			Note: "it has sysml:isPortion without sysml:isComposite, and a portion is composite (KerML Feature::isPortion), so `portion` would declare more than the graph states",
		}
	case kerml:
		return true, nil
	case portion != "":
		return false, nil
	}
	return false, &UnsupportedError{
		What: fmt.Sprintf("the portion <%s>", el.iri),
		Note: "it has sysml:isPortion and no sysml:" + pPortionKind + ", and SysML declares a portion only as `snapshot` or `timeslice`, so no valid declaration can be written for it",
	}
}

// portionKind reads the portion a usage is declared as, `snapshot` or
// `timeslice`; any other value has no notation and is refused.
func (d *decoder) portionKind(el *element) (string, error) {
	portion, ok := d.stringOf(el, rdf.SysML+pPortionKind)
	if !ok {
		return "", nil
	}
	switch portion {
	case "snapshot", "timeslice":
		return portion, nil
	}
	return "", &UnsupportedError{
		What: fmt.Sprintf("the portion kind %q of <%s>", portion, el.iri),
		Note: sysmlPrefix + pPortionKind + " is `snapshot` or `timeslice`, the two portions the notation declares",
	}
}

func (d *decoder) identWords(el *element) []string {
	var words []string
	if short, ok := d.nameOf(el, rdf.SysML+pDeclaredShortName); ok {
		words = append(words, "<"+nameText(short)+">")
	}
	if name, ok := d.nameOf(el, rdf.SysML+pDeclaredName); ok {
		words = append(words, nameText(name))
	}
	return words
}

// writtenQName is the qualified name the notation written for el gives it back:
// its graph name, unless its head states no name — no declared name and no
// implicit metadata-body name — when the rendering's anonymous index names it,
// as the name the member's position reads it as.
func (d *decoder) writtenQName(el *element) string {
	if el.owner != nil && el.owner.metaclass == mAcceptAction &&
		d.transitionFeatureKind(el.owner) == "trigger" &&
		el.owner.owner != nil && el.owner.owner.metaclass == mTransition {
		return d.writtenQName(el.owner.owner)
	}
	// An accept node's receiver parameter is the `via` its head writes, so a
	// name its value spells is written from the node.
	if el.owner != nil && el.owner.metaclass == mAcceptAction && d.transitionFeatureKind(el.owner) != "trigger" &&
		slices.Contains(d.receiverParams(el.owner, d.acceptParam(el.owner)), el) {
		return d.writtenQName(el.owner)
	}
	// A send's parameters are its head's arguments, so a name their values spell
	// is written from the send.
	if el.owner != nil && el.owner.metaclass == mSend && slices.Contains(d.parameterChildren(el.owner), el) {
		return d.writtenQName(el.owner)
	}
	// A `for` loop's collection parameter is the sequence its head writes after `in`, so a name
	// its value spells is written from the loop.
	if el.owner != nil && el.owner.metaclass == mForLoop && el.metaclass == mReferenceUsage &&
		!slices.Contains(d.graph.Objects(rdf.IRI(el.owner.iri), rdf.SysML+pLoopVariable), rdf.IRI(el.iri)) {
		return d.writtenQName(el.owner)
	}
	if el.owner != nil && el.owner.owner != nil && d.isNodeMembership(rdf.IRI(el.owner.iri)) {
		if name, ok := d.nameOf(el, rdf.SysML+pDeclaredName); ok {
			return d.writtenQName(el.owner.owner) + "::" + naming.Segment(name)
		}
	}
	q := el.qname
	i := strings.LastIndex(q, "::")
	if i < 0 || strings.HasPrefix(q[i+len("::"):], "@") {
		return q
	}
	if !d.metadataBodyMember(el) || d.boolOf(el, rdf.OpenSysML+xImplicitRedefinition) {
		return q
	}
	if _, declared := d.nameOf(el, rdf.SysML+pDeclaredName); declared {
		return q
	}
	return q[:i] + "::@" + strconv.Itoa(d.memberPlace(el))
}

// memberPlace is the place of a member among its owner's: the index the graph states for it,
// else the one it is seated at (sortByIndex).
func (d *decoder) memberPlace(el *element) int {
	if el.indexStated || el.owner == nil {
		return el.memberIndex
	}
	return max(slices.Index(el.owner.children, el), 0)
}

// nameText writes a name as the notation spells it: the graph carries the name
// itself, so one that is no basic name is quoted and escaped (KerML §8.2.2).
func nameText(name string) string { return source.NameText(name) }

// qualifiedNameText writes a qualified name segment by segment, since each
// segment is a name of its own and is quoted on its own.
func qualifiedNameText(qname string) string {
	global := strings.HasPrefix(qname, "$::")
	if global {
		qname = strings.TrimPrefix(qname, "$::")
	}
	segments := naming.Segments(qname)
	for i, segment := range segments {
		segments[i] = nameText(identityName(segment))
	}
	out := strings.Join(segments, "::")
	if global {
		return "$::" + out
	}
	return out
}

// metadataKeyword reads the keyword a metadata usage was written with: `#` for
// a prefix ahead of a declaration, `@` for a member of its own, and none for
// `metadata`. Any other keyword is refused rather than read as one of those;
// a repeated one is refused by checkCardinality before decoding starts.
func (d *decoder) metadataKeyword(el *element) (string, error) {
	keyword, ok := d.graph.Object(rdf.IRI(el.iri), rdf.OpenSysML+xDeclaredKeyword)
	if !ok {
		return d.derivedMetadataKeyword(el), nil
	}
	switch keyword := keyword.Value; keyword {
	case "#", "@":
		return keyword, nil
	default:
		return "", &UnsupportedError{
			What: fmt.Sprintf("the element <%s>", el.iri),
			Note: fmt.Sprintf("its sysx:%s %q is not a metadata form; a metadata usage is written as `metadata`, `@` or `#`", xDeclaredKeyword, keyword),
		}
	}
}

// derivedMetadataKeyword gives the sigil a foreign graph's metadata usage is
// written with when it states none: `#` for the first owned relationship of a
// relationship owner (a prefix ahead of its declaration), `@` for one owning
// members of its own (an annotating `@X { … }` member), else none.
func (d *decoder) derivedMetadataKeyword(el *element) string {
	subject := rdf.IRI(el.iri)
	membership := firstIRI(d.graph, subject, pOwningMembership, pOwningRelationship)
	if membership.IsLiteral() {
		return ""
	}
	owner := firstIRI(d.graph, rdf.IRI(membership.Value), pMembershipOwningNamespace, pOwningRelatedElement, pOwner)
	if owner.IsLiteral() {
		return ""
	}
	// A metadata usage a relationship owns is a `#` prefix ahead of the
	// declaration: a `dependency { metadata M; }` body is not valid notation.
	if isRelationship(d.metaclass(owner)) {
		return "#"
	}
	// An `@X { … }` annotating member annotates its owner, so it states no
	// `about`; one that does is a `metadata` member naming its subjects.
	if len(d.graph.Objects(subject, rdf.SysML+pAnnotatedElement)) > 0 {
		return ""
	}
	for _, owned := range d.graph.Objects(subject, rdf.SysML+pOwnedRelationship) {
		if owned.IsLiteral() {
			continue
		}
		if owningMembershipLike(d.metaclass(owned)) || strings.HasSuffix(d.metaclass(owned), "Membership") {
			return "@"
		}
	}
	return ""
}

// metadataSigil reports the sigil a metadata usage was written with, or none
// for a `metadata` member and for a keyword its head will refuse.
func (d *decoder) metadataSigil(el *element) string {
	if el.metaclass != usageMetaclass[ast.UsageMetadata] {
		return ""
	}
	keyword, err := d.metadataKeyword(el)
	if err != nil {
		return ""
	}
	return keyword
}

// annotationsFollowPrefix lists the qualifying keywords written ahead of the
// `#M` annotations they own (RequirementConstraintUsage, KerML FeaturePrefix).
var annotationsFollowPrefix = map[string]bool{
	"assume":  true,
	"require": true,
	"var":     true,
}

// prefixWords writes the `#M` annotations a declaration owns as prefixes, which
// are written into its head rather than its body.
func (d *decoder) prefixWords(el *element) ([]string, error) {
	d.prefixed[el] = true
	var words []string
	for _, child := range el.children {
		if child.metaclass != usageMetaclass[ast.UsageMetadata] {
			continue
		}
		// A head kept as source text prints no members, so a keyword the
		// member form would refuse is refused here rather than dropped.
		keyword, err := d.metadataKeyword(child)
		if err != nil {
			return nil, err
		}
		if keyword != "#" {
			continue
		}
		definition, err := d.metadataDefinition(child)
		if err != nil {
			return nil, err
		}
		typed, err := d.referenceName(definition, child)
		if err != nil {
			return nil, err
		}
		// A prefix is spelled as its type alone (SysML.xtext PrefixMetadataUsage). It annotates
		// the declaration it is written ahead of, which a graph may restate.
		about := 0
		for _, annotated := range d.graph.Objects(rdf.IRI(child.iri), rdf.SysML+pAnnotatedElement) {
			if annotated != rdf.IRI(el.iri) {
				about++
			}
		}
		if len(d.identWords(child)) > 0 || about > 0 || len(d.bodyChildren(child)) > 0 || d.boolOf(child, rdf.OpenSysML+xHasBody) {
			return nil, &UnsupportedError{
				What: fmt.Sprintf("the prefix annotation <%s>", child.iri),
				Note: "a prefix names only its metadata definition; a name, an about clause or a body is written by the `@` member form",
			}
		}
		words = append(words, "#"+typed)
	}
	return words, nil
}

// unwrittenPrefix reports a `#M` annotation on an element whose head has no
// place for one, so that it is refused rather than dropped.
func (d *decoder) unwrittenPrefix(el *element) error {
	if d.prefixed[el] {
		return nil
	}
	for _, child := range el.children {
		if d.metadataSigil(child) == "#" {
			return &UnsupportedError{
				What: fmt.Sprintf("the prefix annotation <%s>", child.iri),
				Note: fmt.Sprintf("it prefixes a sysml:%s, whose notation takes no prefix annotation", el.metaclass),
			}
		}
	}
	return nil
}

// bodyChildren returns the members written in an element's body: every child
// but the prefix annotations and the cross feature its head writes.
func (d *decoder) bodyChildren(el *element) []*element {
	cross := d.ownedCrossFeature(el)
	// A flow's payload is written in its head, after `of`; any other payload
	// feature stays a child, which has no notation and is refused.
	payload := d.flowPayload(el)
	var out []*element
	for _, child := range el.children {
		headEnd := child.metaclass == mFlowEnd && d.headEnd(child, el)
		if child != cross && child != payload && !headEnd && !child.implied && !child.inExpression && d.metadataSigil(child) != "#" {
			out = append(out, child)
		}
	}
	return out
}

// ownedCrossFeature is the keywordless feature an end owns through a plain OwningMembership,
// written in its head (KerML.xtext OwnedCrossingFeature); a keyworded one is a body `member`.
func (d *decoder) ownedCrossFeature(el *element) *element {
	if !d.boolOf(el, rdf.SysML+pIsEnd) || !ontology.IsAncestorOrSelf(el.metaclass, mFeature) {
		return nil
	}
	for _, child := range el.children {
		if child.metaclass != crossFeatureMetaclass(d.kerml(el)) || d.graph.HasProperty(rdf.IRI(child.iri), rdf.OpenSysML+xDeclaredKeyword) {
			continue
		}
		if m, owned := d.owningMembership[child.iri]; owned && d.metaclass(rdf.IRI(m.iri)) == mOwningMembership {
			return child
		}
	}
	return nil
}

// crossFeatureWords writes an end's cross feature after `end`, its typing by keyword since `:` there is
// the end's own; its identity goes in the end's body (headFeatureAnnotations), and it has no body.
func (d *decoder) crossFeatureWords(cross *element) ([]string, error) {
	if len(d.bodyChildren(cross)) > 0 || d.boolOf(cross, rdf.OpenSysML+xHasBody) {
		return nil, &UnsupportedError{
			What: fmt.Sprintf("the cross feature <%s>", cross.iri),
			Note: "it is written in the head of the end that owns it, which has no place for a body",
		}
	}
	words := d.identWords(cross)
	mult := d.multiplicityText(cross)
	switch {
	case len(words) > 0:
		words[len(words)-1] += mult
	case mult != "":
		words = append(words, mult)
	}
	if d.boolOf(cross, rdf.SysML+"isOrdered") {
		words = append(words, "ordered")
	}
	if d.nonunique(cross) {
		words = append(words, "nonunique")
	}
	if len(words) == 0 {
		return nil, &UnsupportedError{
			What: fmt.Sprintf("the cross feature <%s>", cross.iri),
			Note: "it declares neither a name nor a multiplicity part, and one or the other introduces a cross feature ahead of its end",
		}
	}
	prefix, err := d.crossFeaturePrefixWords(cross)
	if err != nil {
		return nil, err
	}
	words = append(prefix, words...)
	typed, err := d.referenceList(cross, rdf.SysML+relationshipProperty[ast.RelTyping])
	if err != nil {
		return nil, err
	}
	if len(typed) > 0 {
		words = append(words, typedByKeyword(d.kerml(cross)), strings.Join(typed, ", "))
	}
	relationships, err := d.relationshipWords(cross, "", ast.RelTyping)
	if err != nil {
		return nil, err
	}
	return append(words, relationships...), nil
}

// crossFeaturePrefixWords writes the prefix a cross feature owns ahead of its name
// (KerML.xtext OwnedCrossingFeature BasicFeaturePrefix, SysML.xtext BasicUsagePrefix),
// its flags spelled in the grammar of its root as a usage head's are.
func (d *decoder) crossFeaturePrefixWords(cross *element) ([]string, error) {
	kerml := d.kerml(cross)
	isPortion, err := d.portionPrefix(cross, kerml, "")
	if err != nil {
		return nil, err
	}
	var words []string
	if direction, ok := d.stringOf(cross, rdf.SysML+pDirection); ok {
		words = append(words, direction)
	}
	for _, flag := range []struct {
		keyword string
		set     bool
	}{
		{"derived", d.boolOf(cross, rdf.SysML+"isDerived")},
		{"abstract", d.boolOf(cross, rdf.SysML+"isAbstract")},
		{"variation", d.boolOf(cross, rdf.SysML+"isVariation")},
		{"portion", isPortion},
		{"composite", d.boolOf(cross, rdf.SysML+"isComposite") && !isPortion},
	} {
		if flag.set {
			words = append(words, flag.keyword)
		}
	}
	if prefix, ok := d.stringOf(cross, rdf.OpenSysML+xDeclaredPrefix); ok {
		words = append(words, prefix)
	}
	for _, flag := range []struct {
		keyword string
		set     bool
	}{
		{constantKeyword(kerml), d.boolOf(cross, rdf.SysML+"isConstant") && !d.derivedConstantEnd(cross)},
		{"ref", d.boolOf(cross, rdf.SysML+"isReference")},
	} {
		if flag.set {
			words = append(words, flag.keyword)
		}
	}
	return words, nil
}

// metadataHead writes a metadata usage member: `@M`, `@ m : M`, with the
// elements it is about (SysML.xtext MetadataUsage).
func (d *decoder) metadataHead(el *element) (string, error) {
	definition, err := d.metadataDefinition(el)
	if err != nil {
		return "", err
	}
	typed, err := d.referenceName(definition, el)
	if err != nil {
		return "", err
	}
	head := "@" + typed
	if ident := d.identWords(el); len(ident) > 0 {
		head = "@ " + strings.Join(ident, " ") + " : " + typed
	}
	if keyword := d.visibility(el); keyword != "" {
		head = keyword + " " + head
	}
	about, err := d.aboutList(el)
	if err != nil {
		return "", err
	}
	if len(about) > 0 {
		head += " about " + strings.Join(about, ", ")
	}
	return head, nil
}

// metadataDefinition is the one metadata definition a metadata usage applies;
// a usage typed by none, by several, or by an element of another metaclass has
// no notation and is refused. A literal type is a name the graph does not
// define, so its metaclass cannot be checked; it must at least be a name.
func (d *decoder) metadataDefinition(el *element) (rdf.Term, error) {
	types := d.graph.Objects(rdf.IRI(el.iri), rdf.SysML+relationshipProperty[ast.RelTyping])
	switch len(types) {
	case 1:
		if types[0].IsLiteral() {
			why := notAName(types[0])
			if types[0].Datatype() == rdf.OpenSysML+dtExpression {
				why = "it is an expression, not a name"
			}
			if why != "" {
				return rdf.Term{}, &UnsupportedError{
					What: fmt.Sprintf("the element <%s>", el.iri),
					Note: fmt.Sprintf("its %s %s: %s, and a metadata usage names the one metadata definition it applies", sysmlPrefix+relationshipProperty[ast.RelTyping], types[0], why),
				}
			}
			return types[0], nil
		}
		target, err := d.referencedElement(types[0].Value)
		if err != nil {
			return rdf.Term{}, err
		}
		if target.metaclass != definitionMetaclass[ast.DefMetadata] && target.metaclass != definitionMetaclass[ast.DefMetaclass] {
			return rdf.Term{}, &UnsupportedError{
				What: fmt.Sprintf("the element <%s>", el.iri),
				Note: fmt.Sprintf("its %s <%s> is a sysml:%s, and a metadata usage names the one metadata definition it applies", sysmlPrefix+relationshipProperty[ast.RelTyping], target.iri, target.metaclass),
			}
		}
		return types[0], nil
	case 0:
		return rdf.Term{}, d.missing(el, sysmlPrefix+relationshipProperty[ast.RelTyping], "a metadata usage names the one metadata definition it applies")
	}
	return rdf.Term{}, &UnsupportedError{
		What: fmt.Sprintf("the element <%s>", el.iri),
		Note: fmt.Sprintf("it has %d %s, and a metadata usage names the one metadata definition it applies, so no valid declaration can be written for it", len(types), sysmlPrefix+relationshipProperty[ast.RelTyping]),
	}
}

// visibility reads the visibility a member was declared with, which the abstract
// syntax states on the membership rather than on the member — except on an
// import, which has a visibility of its own.
func (d *decoder) visibility(el *element) string {
	keyword, ok := d.stringOf(el, rdf.SysML+pVisibility)
	if !ok {
		if m, owned := d.owningMembership[el.iri]; owned {
			keyword, ok = d.graph.Lexical(rdf.IRI(m.iri), rdf.SysML+pVisibility)
		}
	}
	if !ok || keyword == "" {
		return ""
	}
	return visibilityKeyword(visibilityOf(keyword))
}

// relationshipWords renders the typing and specialization clauses of a
// declaration head in the order the head was spelled, which the relationship
// elements el owns state in ownedRelationship order, and in relationshipOrder
// for clauses no owned relationship places. multPart, when given, is the
// multiplicity part, written where the multiplicity's membership stands among
// those relationships, else with the typing clause.
// typingNames spells the types el is typed by; a ConjugatedPortTyping's as `~P`
// (SysML v2 8.3.12.3), P being the port definition the stated conjugate conjugates.
// The `~` belongs to that typing alone: elsewhere the conjugate keeps its qualified name.
func (d *decoder) typingNames(el *element) ([]string, error) {
	if !d.boolOf(el, rdf.OpenSysML+xConjugatedTyping) {
		return d.referenceList(el, rdf.SysML+relationshipProperty[ast.RelTyping])
	}
	var out []string
	for _, term := range d.graph.Objects(rdf.IRI(el.iri), rdf.SysML+relationshipProperty[ast.RelTyping]) {
		if original := d.portDefinitions.original(d.graph, d.metaclass, rdf.Term{}, term); original.IsIRI() && original != term {
			term = original
		} else if segments, ok := source.QualifiedNameSegments(term.Value); ok && !term.IsIRI() {
			// A conjugate nothing declares is carried as the `~P` written for it, P qualified or not.
			segments[0] = strings.TrimPrefix(segments[0], "~")
			term = rdf.String(source.QualifiedNameOf(segments))
		}
		name, err := d.referenceName(term, el)
		if err != nil {
			return nil, err
		}
		if !strings.HasPrefix(name, "~") {
			name = "~" + name
		}
		out = append(out, name)
	}
	return out, nil
}

// chainsNames spells the `chains` clause of el: from the FeatureChainings el owns, each link
// by the shortest name reaching it, else as the text the graph states for the clause.
func (d *decoder) chainsNames(el *element) ([]string, error) {
	links, err := d.chainLinks(rdf.IRI(el.iri))
	if err != nil {
		return nil, err
	}
	// A link the writer could not resolve is a literal holding its name; the links before it are
	// still spelled by what they reach, so a nearer feature of the same name takes none of them.
	if len(links) == 0 || !links[0].IsIRI() || slices.ContainsFunc(links, func(link rdf.Term) bool {
		if _, named := source.QualifiedNameSegments(link.Value); !link.IsIRI() {
			return !named
		}
		return d.byIRI[link.Value] == nil
	}) {
		return d.referenceList(el, rdf.SysML+relationshipProperty[ast.RelChains])
	}
	parts, err := d.segmentsText(links, "", el)
	if err != nil {
		return nil, err
	}
	// An unresolved qualified name opens its own clause: as a dotted link it would also be
	// read outward through the enclosing namespaces (KerML 7.2.5) and could bind there.
	clauses := []string{parts[0]}
	for i := 1; i < len(parts); i++ {
		if segments, _ := source.QualifiedNameSegments(links[i].Value); links[i].IsLiteral() && len(segments) > 1 {
			clauses = append(clauses, parts[i])
			continue
		}
		clauses[len(clauses)-1] += "." + parts[i]
	}
	return clauses, nil
}

func (d *decoder) relationshipWords(el *element, multPart string, skip ...ast.RelationshipKind) ([]string, error) {
	targets := map[ast.RelationshipKind][]string{}
	for _, kind := range relationshipOrder {
		if slices.Contains(skip, kind) {
			continue
		}
		var names []string
		var err error
		if kind == ast.RelTyping {
			names, err = d.typingNames(el)
		} else if kind == ast.RelChains {
			names, err = d.chainsNames(el)
		} else {
			names, err = d.referenceList(el, rdf.SysML+relationshipProperty[kind])
		}
		if err != nil {
			return nil, err
		}
		targets[kind] = names
	}
	spelled := d.spelledHead(el)
	placed := slices.ContainsFunc(spelled, func(c headClause) bool { return c.multiplicity })
	written := map[headClause]bool{}
	var words []string
	clause := func(kind ast.RelationshipKind, names []string) {
		if kind == ast.RelChains {
			// `chains` takes one chain, not a list (KerML 8.2.4.3.1 ChainingPart).
			for _, name := range names {
				words = append(words, relationshipSyntax[kind], name)
			}
			return
		}
		text := strings.Join(names, ", ")
		// A multiplicity no membership places follows the first typing clause.
		if kind == ast.RelTyping && !placed {
			text += multPart
			placed = true
		}
		syntax := relationshipSyntax[kind]
		if kind == ast.RelTyping && el.iri == d.spelledOutTyping {
			syntax = typedByKeyword(d.kerml(el))
		}
		words = append(words, syntax, text)
	}
	for i := 0; i < len(spelled); i++ {
		c := spelled[i]
		if c.multiplicity {
			if multPart == "" {
				continue
			}
			if len(words) == 0 {
				words = append(words, strings.TrimSpace(multPart))
			} else {
				words[len(words)-1] += multPart
			}
			continue
		}
		if c.index >= len(targets[c.kind]) {
			continue
		}
		// Consecutive clauses of one kind are one list (`:> a, b`).
		var names []string
		for ; i < len(spelled) && spelled[i].kind == c.kind && !spelled[i].multiplicity; i++ {
			if spelled[i].index < len(targets[c.kind]) {
				names = append(names, targets[c.kind][spelled[i].index])
				written[spelled[i]] = true
			}
		}
		i--
		clause(c.kind, names)
	}
	for _, kind := range relationshipOrder {
		var names []string
		for index, name := range targets[kind] {
			if !written[headClause{kind: kind, index: index}] {
				names = append(names, name)
			}
		}
		if len(names) > 0 {
			clause(kind, names)
		}
	}
	return words, nil
}

// multiplicityPlacement reports whether el's owned relationships place its
// multiplicity among the head's clauses, for relationshipWords to write there,
// and whether it leads them (`p[*] ordered : Fuel`), where it follows the name.
func (d *decoder) multiplicityPlacement(el *element) (placed, leads bool) {
	spelled := d.spelledHead(el)
	placed = slices.ContainsFunc(spelled, func(c headClause) bool { return c.multiplicity })
	return placed, placed && spelled[0].multiplicity
}

// headClause is one clause of a declaration head as the graph places it: the
// kind and position of a collapsed property's target, or the multiplicity.
type headClause struct {
	kind         ast.RelationshipKind
	index        int
	multiplicity bool
}

// headClauseKinds are the collapsed properties a materialized relationship element may state, by
// its metaclass; a Subsetting is a feature's `subsets` or its `specializes`, told apart by the target.
var headClauseKinds = map[string][]ast.RelationshipKind{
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
}

// headClauseTargets are the properties that state a relationship element's
// target, by its metaclass, the specific end first: a graph that states no
// derived `target` or `general` still names the end its own way.
var headClauseTargets = map[string][]string{
	mFeatureTyping:        {"type", pGeneral, pTarget},
	mConjugatedPortTyping: {pConjugatedPortDefinition, pPortDefinition},
	mSubclassification:    {"superclassifier", pGeneral, pTarget},
	mSpecialization:       {pGeneral, pTarget},
	mSubsetting:           {pSubsettedFeature, pGeneral, pTarget},
	mRedefinition:         {"redefinedFeature", pSubsettedFeature, pGeneral, pTarget},
	mReferenceSubsetting:  {pReferencedFeature, pSubsettedFeature, pGeneral, pTarget},
	mCrossSubsetting:      {"crossedFeature", pSubsettedFeature, pGeneral, pTarget},
	mUnioning:             {"unioningType", pTarget},
	mIntersecting:         {"intersectingType", pTarget},
	mDifferencing:         {"differencingType", pTarget},
	mDisjoining:           {"disjoiningType", pTarget},
	mFeatureInverting:     {"invertingFeature", pTarget},
	mTypeFeaturing:        {"featuringType", pTarget},
}

// spelledHead reads the order el's head was spelled from what el owns in
// ownedRelationship order: each relationship element as the clause of the
// collapsed property whose target it relates, and the multiplicity range's
// membership as the multiplicity. A graph stating the collapsed properties
// alone yields none.
func (d *decoder) spelledHead(el *element) []headClause {
	subject := rdf.IRI(el.iri)
	objects := map[ast.RelationshipKind][]rdf.Term{}
	for _, kind := range relationshipOrder {
		objects[kind] = d.graph.Objects(subject, rdf.SysML+relationshipProperty[kind])
	}
	taken := map[headClause]bool{}
	var clauses []headClause
	for _, owned := range d.graph.Objects(subject, rdf.SysML+pOwnedRelationship) {
		metaclass := d.metaclass(owned)
		if metaclass == mOwningMembership {
			if member, ok := d.graph.Object(owned, rdf.SysML+pMemberElement); ok && d.metaclass(member) == mMultiplicityRange {
				clauses = append(clauses, headClause{multiplicity: true})
			}
			continue
		}
		// The FeatureChainings of a `chains` clause stand where the clause was spelled.
		if metaclass == mFeatureChaining {
			if clause := (headClause{kind: ast.RelChains}); !taken[clause] {
				taken[clause] = true
				clauses = append(clauses, clause)
			}
			continue
		}
		free, repeated := d.headClauseCandidates(owned, metaclass, objects, taken)
		if clause, ok := d.headClauseOf(owned, free, repeated); ok {
			taken[clause] = true
			clauses = append(clauses, clause)
		}
	}
	return clauses
}

// headClauseCandidates is the clauses of the head that state a target of the owned
// relationship: the first untaken one of each kind, and the taken ones passed on the way.
func (d *decoder) headClauseCandidates(owned rdf.Term, metaclass string, objects map[ast.RelationshipKind][]rdf.Term, taken map[headClause]bool) (free, repeated []headClause) {
	// A ConjugatedPortTyping relates both its conjugate and the original
	// it is of; the head states whichever of the two the writer stated.
	var targets []rdf.Term
	for _, property := range headClauseTargets[metaclass] {
		if end, ok := d.graph.Object(owned, rdf.SysML+property); ok {
			targets = append(targets, end)
		}
	}
	if len(targets) == 0 {
		return nil, nil
	}
	for _, kind := range headClauseKinds[metaclass] {
		for index, object := range objects[kind] {
			clause := headClause{kind: kind, index: index}
			if !slices.Contains(targets, object) {
				continue
			}
			if taken[clause] {
				repeated = append(repeated, clause)
				continue
			}
			free = append(free, clause)
			break
		}
	}
	return free, repeated
}

// headClauseOf picks the clause a relationship element states: the one its keyword names, else
// a free clause before a repeated one (`: T, T`), each in the kinds' fixed order.
func (d *decoder) headClauseOf(owned rdf.Term, free, repeated []headClause) (headClause, bool) {
	if keyword, ok := d.graph.Object(owned, rdf.OpenSysML+xHeadClause); ok {
		for _, clause := range slices.Concat(free, repeated) {
			if relationshipSyntax[clause.kind] == keyword.Value {
				return clause, true
			}
		}
	}
	for _, candidates := range [][]headClause{free, repeated} {
		for _, kind := range relationshipOrder {
			for _, clause := range candidates {
				if clause.kind == kind {
					return clause, true
				}
			}
		}
		if len(candidates) > 0 {
			return candidates[0], true
		}
	}
	return headClause{}, false
}

// clauseNames are the names el's head states for kind as its relationship elements order
// them, a repeated one (`:> a, a`) as often as they state it.
func (d *decoder) clauseNames(el *element, kind ast.RelationshipKind) ([]string, error) {
	names, err := d.referenceList(el, rdf.SysML+relationshipProperty[kind])
	if err != nil {
		return nil, err
	}
	var out []string
	written := make([]bool, len(names))
	for _, clause := range d.spelledHead(el) {
		if !clause.multiplicity && clause.kind == kind && clause.index < len(names) {
			out = append(out, names[clause.index])
			written[clause.index] = true
		}
	}
	for index, name := range names {
		if !written[index] {
			out = append(out, name)
		}
	}
	return out, nil
}

func (d *decoder) multiplicityText(el *element) string {
	lower, hasLower := d.stringOf(el, rdf.SysML+pLowerBound)
	upper, hasUpper := d.stringOf(el, rdf.SysML+pUpperBound)
	return multiplicityNotation(lower, upper, hasLower, hasUpper)
}

// multiplicityPart writes the MultiplicityPart el states: its bounds, then `ordered` and `nonunique`.
func (d *decoder) multiplicityPart(el *element) string {
	part := d.multiplicityText(el)
	if d.boolOf(el, rdf.SysML+"isOrdered") {
		part += " ordered"
	}
	if d.nonunique(el) {
		part += " nonunique"
	}
	return part
}

// statesMultiplicityPart reports whether el states any of a MultiplicityPart:
// bounds, `ordered` or `nonunique`.
func (d *decoder) statesMultiplicityPart(el *element) bool {
	return d.multiplicityText(el) != "" || d.boolOf(el, rdf.SysML+"isOrdered") || d.nonunique(el)
}

// multiplicityNotation writes the bounds a subject states, or "" for none.
func multiplicityNotation(lower, upper string, hasLower, hasUpper bool) string {
	switch {
	case hasLower && hasUpper:
		return "[" + lower + ".." + upper + "]"
	case hasUpper:
		return "[" + upper + "]"
	case hasLower:
		return "[" + lower + "..*]"
	}
	return ""
}

// boundText renders the bound expression a node states under property, if any.
func (d *decoder) boundText(node rdf.Term, property string, in *element) (string, bool, error) {
	bound, ok := d.graph.Object(node, property)
	if !ok {
		return "", false, nil
	}
	text, err := d.expressionNodeText(bound, in)
	return text, err == nil, err
}

// referenceText renders a single reference property: an element IRI becomes the
// qualified name it encodes, a literal is the name as written.
func (d *decoder) referenceText(el *element, property string) (string, error) {
	list, err := d.referenceList(el, property)
	if err != nil {
		return "", err
	}
	if len(list) == 0 && property == rdf.SysML+pReferences {
		target, ok, err := d.standardEndTarget(rdf.IRI(el.iri), el)
		if err != nil {
			return "", err
		}
		if ok {
			return d.referenceName(target, el)
		}
	}
	if len(list) == 0 {
		return "", nil
	}
	return list[0], nil
}

// aboutList is an annotating element's `about` clause: one name per Annotation
// it owns, in their order (`about x, x` owns two), or the collapsed
// annotatedElement's targets when a graph states no Annotation elements.
func (d *decoder) aboutList(el *element) ([]string, error) {
	var out []string
	consumed := d.reservedNames(el)
	for _, child := range el.children {
		if !child.implied || child.metaclass != mAnnotation {
			continue
		}
		for _, term := range d.graph.Objects(rdf.IRI(child.iri), rdf.SysML+pAnnotatedElement) {
			name, err := d.referenceName(d.statedForm(el, term, consumed), el)
			if err != nil {
				return nil, err
			}
			out = append(out, name)
		}
	}
	if len(out) > 0 {
		return out, nil
	}
	return d.referenceList(el, rdf.SysML+pAnnotatedElement)
}

// reservedNames holds, for each annotated element with one written name to its own, that
// name — so an element with a choice of names does not take the only one another has.
func (d *decoder) reservedNames(el *element) map[string]string {
	written, byIRI := d.annotatedForms(el)
	reserved := map[string]string{}
	for _, child := range el.children {
		if !child.implied || child.metaclass != mAnnotation {
			continue
		}
		for _, target := range d.graph.Objects(rdf.IRI(child.iri), rdf.SysML+pAnnotatedElement) {
			if !target.IsIRI() || byIRI[target.Value] {
				continue
			}
			var candidates []string
			for _, name := range d.declaredNamesOf(target.Value) {
				if written[name] {
					candidates = append(candidates, name)
				}
			}
			if len(candidates) == 1 {
				if by, taken := reserved[candidates[0]]; !taken || by == target.Value {
					reserved[candidates[0]] = target.Value
				}
			}
		}
	}
	return reserved
}

// annotatedForms splits the annotatedElement objects an owner states into the
// names it wrote and the elements it names by IRI.
func (d *decoder) annotatedForms(el *element) (written, byIRI map[string]bool) {
	written, byIRI = map[string]bool{}, map[string]bool{}
	for _, object := range d.graph.Objects(rdf.IRI(el.iri), rdf.SysML+pAnnotatedElement) {
		if object.IsIRI() {
			byIRI[object.Value] = true
		} else {
			written[object.Value] = true
		}
	}
	return written, byIRI
}

// declaredNamesOf lists the declared name, then the declared short name, of the element at iri.
func (d *decoder) declaredNamesOf(iri string) []string {
	var names []string
	for _, property := range []string{pDeclaredName, pDeclaredShortName} {
		for _, name := range d.graph.Objects(rdf.IRI(iri), rdf.SysML+property) {
			names = append(names, name.Value)
		}
	}
	return names
}

// statedForm is the owner's own statement of an Annotation's target: the IRI when the owner
// states it, else the name the owner wrote — one written name per distinct element it names.
func (d *decoder) statedForm(el *element, target rdf.Term, consumed map[string]string) rdf.Term {
	if !target.IsIRI() {
		return target
	}
	stated := d.graph.Objects(rdf.IRI(el.iri), rdf.SysML+pAnnotatedElement)
	for _, object := range stated {
		if object.Value == target.Value {
			return target
		}
	}
	names := d.declaredNamesOf(target.Value)
	// A name not yet written for any element first; then one this element already holds.
	for pass := 0; pass < 2; pass++ {
		for _, name := range names {
			for _, object := range stated {
				if object.IsIRI() || object.Value != name {
					continue
				}
				if by, taken := consumed[object.Value]; !taken || (pass == 1 && by == target.Value) {
					consumed[object.Value] = target.Value
					return object
				}
			}
		}
	}
	return target
}

func (d *decoder) referenceList(el *element, property string) ([]string, error) {
	var out []string
	for _, term := range d.graph.Objects(rdf.IRI(el.iri), property) {
		name, err := d.referenceName(term, el)
		if err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	if len(out) == 0 && property == rdf.SysML+pReferences &&
		d.boolOf(el, rdf.SysML+"isEnd") {
		target, ok, err := d.standardEndTarget(rdf.IRI(el.iri), el)
		if err != nil {
			return nil, err
		}
		if ok {
			name, err := d.referenceName(target, el)
			if err != nil {
				return nil, err
			}
			out = append(out, name)
		}
	}
	return out, nil
}

// referenceName renders a reference term for the declaration of el: a literal
// as written (refused unless it is a name), an IRI as the spelling that
// resolves to its element there.
func (d *decoder) referenceName(term rdf.Term, el *element) (string, error) {
	if term.IsLiteral() {
		if term.Datatype() == rdf.OpenSysML+dtExpression {
			return term.Value, nil
		}
		if why := notAName(term); why != "" {
			return "", &UnsupportedError{
				What: fmt.Sprintf("the reference %s", term),
				Note: why + ", and a reference the graph does not define is carried as the plain name to write",
			}
		}
		return qualifiedNameText(term.Value), nil
	}
	if name, ok := d.bodyLocalName(term); ok {
		return nameText(name), nil
	}
	isChain, err := d.chainFeatureTerm(term)
	if err != nil {
		return "", err
	}
	if isChain {
		parts, err := d.standardChainText(term, el)
		if err != nil {
			return "", err
		}
		return strings.Join(parts, "."), nil
	}
	if message, name, ok := d.statedMessageEvent(term); ok {
		// The event is a member of no namespace the rendering can check a spelling against.
		owner, err := d.referencedElement(message.Value)
		if err != nil {
			return "", err
		}
		if name == "" {
			ends, err := d.messageEnds(owner)
			if err != nil {
				return "", err
			}
			i := slices.Index(ends, term)
			if i < 0 || i >= len(libraryMessageEventNames) {
				return "", &UnsupportedError{
					What: fmt.Sprintf("the reference <%s>", term.Value),
					Note: "the message event it names has no name and no place among its message's events to be named by",
				}
			}
			reads, err := d.messageReadsEvent(el.owner, term, i)
			if err != nil {
				return "", err
			}
			if !reads {
				return "", &UnsupportedError{
					What: fmt.Sprintf("the reference <%s>", term.Value),
					Note: fmt.Sprintf("the message event it names has no name, and `%s` written where <%s> is declared is not known to read back to it: another general may offer that name first", libraryMessageEventNames[i], el.iri),
				}
			}
			return libraryMessageEventNames[i], nil
		}
		spelled := d.spelledName(owner)
		written := d.unshadowedName(spelled, referenceScope(spelled, owner.qname, el.qname, el.scope))
		return qualifiedNameText(written) + "::" + nameText(name), nil
	}
	if name, ok := d.impliedMemberName(term); ok {
		// Its owner declares it under no name of its own: it is the owner's member of that name,
		// written as far as no nearer namespace declares the name for another element.
		return d.impliedReferenceName(term, name, el)
	}
	target, err := d.referencedElement(term.Value)
	if err != nil {
		return "", err
	}
	spelled := d.spelledName(target)
	if short, ok := d.redefinedByShortName(el, term, target); ok {
		segments := naming.Segments(spelled)
		segments[len(segments)-1] = naming.Segment(short)
		spelled = strings.Join(segments, "::")
	}
	key := nameKey{member: d.writtenQName(el), target: target.qname}
	scope := referenceScope(spelled, target.qname, el.qname, el.scope)
	written, selected := spelled, false
	if d.names != nil {
		var choice string
		if choice, selected = d.names.references[key]; selected {
			written = choice
		} else {
			written = relativeName(spelled, scope)
		}
	} else if scope != el.scope {
		written = relativeName(spelled, scope)
	}
	// A member of the body a succession is written in is reached by its own name there.
	if segments := naming.Segments(written); el.metaclass == mSuccession && target.owner == el.owner && target != el &&
		!selected && len(segments) > 1 {
		written = segments[len(segments)-1]
	}
	// A member declaring no name is written by the name it takes from what it redefines or performs.
	if segments := naming.Segments(written); !el.implied && target != el && strings.HasPrefix(segments[len(segments)-1], "@") {
		name, named := d.nameOf(target, rdf.SysML+pName)
		if !named {
			return "", &UnsupportedError{
				What: fmt.Sprintf("the reference to <%s> from %s", term.Value, el.qname),
				Note: "the element it names states no name, so the notation has no name to write for it",
			}
		}
		segments[len(segments)-1] = naming.Segment(name)
		if target.owner == el.owner {
			segments = segments[len(segments)-1:]
		}
		written = strings.Join(segments, "::")
	}
	// An implied element is never written, so a reference inside it is no
	// spelling a rendering could check.
	if !el.implied && !el.inExpression {
		d.wanted.references[key] = wantedReference{
			qualified: spelled,
			written:   written,
			count:     d.wanted.references[key].count + 1,
		}
	}
	return qualifiedNameText(written), nil
}

// redefinedByShortName is target's short name where el, declaring no name, redefines target and is
// named by that short name: written by target's own name, the redefinition would name el otherwise.
func (d *decoder) redefinedByShortName(el *element, term rdf.Term, target *element) (string, bool) {
	subject := rdf.IRI(el.iri)
	if !slices.Contains(d.graph.Objects(subject, rdf.SysML+"redefines"), term) {
		return "", false
	}
	for _, property := range []string{pDeclaredName, pDeclaredShortName} {
		if _, declared := d.nameOf(el, rdf.SysML+property); declared {
			return "", false
		}
	}
	stated, ok := d.nameOf(el, rdf.SysML+pName)
	if !ok {
		return "", false
	}
	if name, ok := d.effectiveName(target); !ok || name == stated {
		return "", false
	}
	short, ok := d.nameOf(target, rdf.SysML+pDeclaredShortName)
	if target.library {
		short, ok = "", false
		if lib, found := d.libraryCatalog.ElementNamed(target.qname); found && lib.Symbol != nil && lib.Symbol.HasShortName() {
			short, ok = lib.Symbol.ShortName, true
		}
	}
	return short, ok && short == stated
}

// unshadowedName is the shortest spelling of qname relative to scope whose first segment no namespace
// nearer to scope declares for another element, so the name written there still reaches qname.
func (d *decoder) unshadowedName(qname, scope string) string {
	parts := naming.Segments(qname)
	scopeParts := naming.Segments(scope)
	for n := len(naming.Segments(qname)) - len(naming.Segments(relativeName(qname, scope))); n > 0; n-- {
		shadowed := false
		for i := len(scopeParts); i > n && !shadowed; i-- {
			_, shadowed = d.declaredName(strings.Join(append(slices.Clone(scopeParts[:i]), parts[n]), "::"))
		}
		if !shadowed {
			return strings.Join(parts[n:], "::")
		}
	}
	return qname
}

// bodyLocalName is the declared name of a feature an expression body declares,
// which a reference inside the body names without a qualified name.
func (d *decoder) bodyLocalName(term rdf.Term) (string, bool) {
	name, ok := d.graph.Object(term, rdf.SysML+pDeclaredName)
	if !ok || !name.IsLiteral() || expressionMetaclasses[d.metaclass(term)] || !d.isExpressionNode(term) {
		return "", false
	}
	return name.Value, true
}

// impliedReferenceName writes the member named name its owner's notation implies as el reads it:
// through its owner as far as no nearer namespace declares the name for another element.
func (d *decoder) impliedReferenceName(term rdf.Term, name string, el *element) (string, error) {
	_, ownerTerm := d.ownership(term)
	owner, err := d.referencedElement(ownerTerm.Value)
	if err != nil {
		return "", err
	}
	spelled := d.spelledName(owner)
	scope := referenceScope(spelled, owner.qname, el.qname, el.scope)
	if el == owner && owner.metaclass == mTransition {
		// A transition's guard is read inside the transition; a flow's ends are read outside it.
		scope = spelled
	}
	return qualifiedNameText(d.unshadowedName(spelled+"::"+naming.Segment(name), scope)), nil
}

// localName is the name a chain segment is written by alone: a feature its body declares, or one
// the notation of its owner implies.
func (d *decoder) localName(term rdf.Term) (string, bool) {
	if name, ok := d.bodyLocalName(term); ok {
		return name, true
	}
	return d.impliedMemberName(term)
}

// impliedMemberName is the name of a feature its owner's notation implies rather than declares (a
// flow's end, a transition's link), which sysml:name alone states.
func (d *decoder) impliedMemberName(term rdf.Term) (string, bool) {
	if !term.IsIRI() {
		return "", false
	}
	if _, declared := d.graph.Object(term, rdf.SysML+pDeclaredName); declared {
		return "", false
	}
	name, ok := d.graph.Object(term, rdf.SysML+pName)
	if !ok || !name.IsLiteral() || name.Value == "" {
		return "", false
	}
	if el, ok := d.byIRI[term.Value]; ok {
		return name.Value, el.metaclass == mFlowEnd || el.implied && el.owner != nil && el.owner.metaclass == mTransition
	}
	return name.Value, d.metaclass(term) == mFlowEnd || d.flowEndFeature(term)
}

// flowEndFeature reports whether term is the feature a flow end owns, which redefines the feature
// the end names and is read after the end by that name (`f.source.fuelOut`).
func (d *decoder) flowEndFeature(term rdf.Term) bool {
	owner, ok := d.graph.Object(term, rdf.SysML+pOwner)
	return ok && d.metaclass(owner) == mFlowEnd
}

// memberName renders a chain segment or `first` start, looked up in its operand
// or body: a literal as written, an IRI as its element's own name.
func (d *decoder) memberName(term rdf.Term) (string, *element, error) {
	if term.IsLiteral() {
		return qualifiedNameText(term.Value), nil, nil
	}
	target, name, err := d.namedMember(term)
	if err != nil {
		return "", nil, err
	}
	return nameText(name), target, nil
}

// namedMember is the element an IRI names and the name it is looked up by.
func (d *decoder) namedMember(term rdf.Term) (*element, string, error) {
	target, err := d.referencedElement(term.Value)
	if err != nil {
		return nil, "", err
	}
	name, ok := d.referableName(target)
	if !ok {
		return nil, "", &UnsupportedError{
			What: fmt.Sprintf("the element <%s>", target.iri),
			Note: "a feature chain or `first` names it, but it declares no name or short name and takes none from a feature it references or redefines",
		}
	}
	return target, name, nil
}

// spelledName is el's qualified name as notation states it: an unnamed usage's
// segment is the name it answers to, and a membership holding its member (rather
// than standing as a usage, as a subject does) has no segment of its own.
func (d *decoder) spelledName(el *element) string {
	segments := naming.Segments(el.qname)
	spelled := make([]string, 0, len(segments))
	for i, cur := len(segments)-1, el; i >= 0; i-- {
		segment := segments[i]
		name := identityName(segment)
		if cur != nil && cur != el && len(naming.Segments(cur.qname)) <= i && strings.HasPrefix(el.qname, cur.qname+"::") {
			// The statement a named conditional or loop node is written as has a
			// place in the name and no element: the node is cur, one segment up.
			spelled = append(spelled, segment)
			continue
		}
		if cur != nil && naming.PositionalSegment(segment) {
			effective, ok := d.referableName(cur)
			if ok && effective != name {
				segment = naming.Segment(effective)
			} else if ontology.IsAncestorOrSelf(cur.metaclass, mOwningMembership) {
				cur = cur.owner
				continue
			}
		} else {
			segment = naming.Segment(name)
		}
		spelled = append(spelled, segment)
		if cur != nil {
			cur = cur.owner
		}
	}
	slices.Reverse(spelled)
	return strings.Join(spelled, "::")
}

// referableName is a name a reference finds el by: the one it answers to, else the one an unnamed
// payload or objective derives from the library feature it redefines, which only sysml:name states,
// else its short name.
func (d *decoder) referableName(el *element) (string, bool) {
	if name, ok := d.effectiveName(el); ok {
		return name, true
	}
	if el.metaclass == mPayloadFeature || d.graph.Type(rdf.IRI(d.owningMembership[el.iri].iri)) == rdf.SysML+mObjectiveMembership {
		if name, ok := d.nameOf(el, rdf.SysML+pName); ok {
			return name, true
		}
	}
	return d.nameOf(el, rdf.SysML+pDeclaredShortName)
}

// effectiveName is the name el answers to: its declared name, else the one its
// naming feature supplies, as answersTo picks it.
func (d *decoder) effectiveName(el *element) (string, bool) {
	seen := map[string]bool{}
	for !seen[el.iri] {
		seen[el.iri] = true
		if el.library {
			segments := naming.Segments(el.qname)
			return identityName(segments[len(segments)-1]), true
		}
		if name, ok := d.nameOf(el, rdf.SysML+pDeclaredName); ok {
			return name, true
		}
		// A transition's `do` statement answers to its role, `effect`, as the symbol
		// table addresses it; its action declares no name of its own.
		if d.transitionFeatureKind(el) == "effect" {
			return "effect", true
		}
		naming, ok := d.namingFeature(el)
		if !ok {
			return "", false
		}
		if naming.IsLiteral() {
			return literalTargetName(naming)
		}
		isChain, err := d.chainFeatureTerm(naming)
		if err != nil {
			return "", false
		}
		if isChain {
			parts, err := d.standardChainText(naming, el)
			if err != nil || len(parts) == 0 {
				return "", false
			}
			return parts[len(parts)-1], true
		}
		next, err := d.referencedElement(naming.Value)
		if err != nil {
			return "", false
		}
		el = next
	}
	return "", false
}

// namingFeature is the feature an unnamed usage takes its name from: the one it
// references, else the first it redefines unless that is a chain (ast.NamingFeature).
func (d *decoder) namingFeature(el *element) (rdf.Term, bool) {
	if _, usage := metaclassUsage[el.metaclass]; !usage {
		return rdf.Term{}, false
	}
	subject := rdf.IRI(el.iri)
	if refs := d.graph.Objects(subject, rdf.SysML+relationshipProperty[ast.RelReferences]); len(refs) > 0 {
		return refs[0], true
	}
	redefs := d.graph.Objects(subject, rdf.SysML+relationshipProperty[ast.RelRedefines])
	if len(redefs) == 0 || ast.IsFeatureChain(literalTarget(redefs[0])) {
		return rdf.Term{}, false
	}
	if isChain, err := d.chainFeatureTerm(redefs[0]); err != nil || isChain {
		return rdf.Term{}, false
	}
	return redefs[0], true
}

// relativeName strips from qname the longest prefix of scope it is declared
// under, the textual approximation for a reference the resolver does not read.
func relativeName(qname, scope string) string {
	qnameParts := naming.Segments(qname)
	scopeParts := naming.Segments(scope)
	for n := len(scopeParts); n > 0; n-- {
		if len(qnameParts) > n && slices.Equal(qnameParts[:n], scopeParts[:n]) {
			return strings.Join(qnameParts[n:], "::")
		}
	}
	return qname
}

func referenceScope(spelled, target, member, owner string) string {
	relativeParts := naming.Segments(relativeName(spelled, owner))
	hasPosition := false
	for _, part := range relativeParts {
		if naming.PositionalSegment(part) {
			hasPosition = true
			break
		}
	}
	if !hasPosition {
		return owner
	}
	targetParts := naming.Segments(target)
	memberParts := naming.Segments(member)
	if len(targetParts) > len(memberParts) && slices.Equal(targetParts[:len(memberParts)], memberParts) {
		return member
	}
	return owner
}

// notAName says why a string literal cannot be written as a qualified name —
// one whose every segment fits between unrestricted-name quotes. Its datatype
// and tag are checked by checkLiterals before decoding starts.
func notAName(term rdf.Term) string {
	if term.Value == "" {
		return "it is empty"
	}
	for _, segment := range naming.Segments(strings.TrimPrefix(term.Value, "$::")) {
		// A segment written `''` is the empty name; one with no text is none.
		if segment == "" {
			return "it has an empty name segment"
		}
		segment = identityName(segment)
		switch {
		case strings.ContainsAny(segment, "\n\r"):
			return "it has a name segment holding a line break"
		case (len(segment)-len(strings.TrimRight(segment, `\`)))%2 == 1:
			return "it has a name segment ending in a backslash"
		}
	}
	return ""
}

// literalTargetName is the name a usage takes from a naming feature the graph
// keeps as text: the last segment of a name, or of the member a chain reaches.
func literalTargetName(term rdf.Term) (string, bool) {
	if term.Datatype() != rdf.OpenSysML+dtExpression {
		return lastName(term.Value), true
	}
	name, _ := ast.TargetName(literalTarget(term))
	return name, name != ""
}

// literalTarget parses a relationship target the graph keeps as expression text.
func literalTarget(term rdf.Term) ast.Node {
	if !term.IsLiteral() || term.Datatype() != rdf.OpenSysML+dtExpression {
		return nil
	}
	return parser.New(source.New("<naming>", []byte(term.Value))).ParseExpression()
}

func (d *decoder) stringOf(el *element, property string) (string, bool) {
	if text, ok := el.expressions[property]; ok {
		return text, text != ""
	}
	value, ok := d.graph.Lexical(rdf.IRI(el.iri), property)
	if !ok || value == "" {
		return "", false
	}
	return value, true
}

// nameOf is the name el states under property, the empty unrestricted name
// included (KerML §8.2.2.3): stating it is what tells it from no name.
func (d *decoder) nameOf(el *element, property string) (string, bool) {
	if text, ok := el.expressions[property]; ok {
		return text, text != ""
	}
	return d.graph.Lexical(rdf.IRI(el.iri), property)
}

// statedFalse reports a boolean the graph states as false, as against one it
// leaves unstated.
func (d *decoder) statedFalse(el *element, local string) bool {
	value, ok := d.graph.Lexical(rdf.IRI(el.iri), rdf.SysML+local)
	return ok && (value == "false" || value == "0")
}

func (d *decoder) boolOf(el *element, property string) bool {
	subject := rdf.IRI(el.iri)
	if d.graph.BoolValue(subject, property) {
		return true
	}
	if property != rdf.SysML+pIsDefault && property != rdf.SysML+pIsInitial {
		return false
	}
	if value, ok := d.featureValues[subject.Value]; ok {
		return d.graph.BoolValue(value, property)
	}
	return false
}

// nonunique reads `nonunique` from Feature::isUnique false, or from the
// isNonunique an earlier mapping wrote for it.
func (d *decoder) nonunique(el *element) bool {
	if unique, stated := d.graph.Lexical(rdf.IRI(el.iri), rdf.SysML+pIsUnique); stated {
		return unique == "false" || unique == "0"
	}
	return d.boolOf(el, rdf.SysML+"isNonunique")
}

// declaresUsage reports whether el is a usage declaration rather than a body
// statement of the same metaclass: every declaration states sysx:hasBody.
func (d *decoder) declaresUsage(el *element) bool {
	_, ok := d.graph.Lexical(rdf.IRI(el.iri), rdf.OpenSysML+xHasBody)
	return ok
}

func intOf(g *rdf.Graph, subject rdf.Term, property string) int {
	value, ok := g.Lexical(subject, property)
	if !ok {
		return 0
	}
	n, err := strconv.Atoi(value)
	if err != nil {
		return 0
	}
	return n
}

// thenDone reports a `then` reaching a `done`, read off the normalized graph as normalizer.thenDone reads it.
func (d *decoder) thenDone(subject rdf.Term) bool {
	form, _ := d.graph.Lexical(subject, rdf.OpenSysML+xEndForm)
	name, _ := d.graph.Lexical(firstIRI(d.graph, subject, pTargetFeature), rdf.SysML+pDeclaredName)
	return form == formThen && name == ast.DoneFeature && ontology.IsAncestorOrSelf(d.metaclass(subject), "Succession")
}

// answersToDone is normalizer.answersToDone over the elements read: a member a later `then done;` names.
func (d *decoder) answersToDone(el *element) bool {
	term, _ := d.answersTo(el)
	subject := rdf.IRI(el.iri)
	named := d.graph.HasProperty(subject, rdf.SysML+pDeclaredName) || d.graph.HasProperty(subject, rdf.SysML+pDeclaredShortName)
	if verb, _ := d.stringOf(el, rdf.OpenSysML+xEndVerb); el.metaclass == mSuccession && verb == "first" && !named {
		term, _ = d.successionEnd(el, 0)
	}
	name, named := d.graph.Lexical(term, rdf.SysML+pDeclaredName)
	if !named {
		name, _ = d.graph.Lexical(term, rdf.SysML+pDeclaredShortName)
	}
	return name == ast.DoneFeature || !term.IsIRI() && term.Value == ast.DoneFeature
}
