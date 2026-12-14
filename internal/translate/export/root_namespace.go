package export

import (
	"slices"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

// RootNamespaceSuffix ends the id of the unnamed Namespace that owns a
// document's top-level elements in the API element form. An encoded id never
// ends in a lone '_', so the id collides with no element's or membership's.
const RootNamespaceSuffix = "_ns"

const mNamespace = "Namespace"

// withRootNamespace returns graph wrapped the way the pilot serializes a
// document (KerML 1.0 § 8.3.2.4.5 Namespace): an unnamed, unowned Namespace whose
// OwningMemberships own every element the graph leaves unowned. A model of
// several documents gets one per document (sysx:sourceDocument), as each text
// is a RootNamespace of its own. A graph that already carries such a root is
// returned as it is.
func withRootNamespace(graph *rdf.Graph) (*rdf.Graph, error) {
	roots := unownedElements(graph)
	sort.SliceStable(roots, func(i, j int) bool {
		return intOf(graph, roots[i], rdf.OpenSysML+xMemberIndex) < intOf(graph, roots[j], rdf.OpenSysML+xMemberIndex)
	})
	if len(roots) == 0 {
		return graph, nil
	}
	for _, root := range roots {
		if transparentRootSubject(graph, root) {
			return graph, nil
		}
	}
	wrappers := rootWrappers(graph, roots)
	// The wrapped graph is the source's triples with the wrappers' inserted, so
	// it is assembled as a list and never rebuilds a set of the source's triples.
	// Each triple keeps the place it first takes, as adding them one by one to a
	// graph would: an inserted triple the source states later is skipped there,
	// and one the source stated earlier is not inserted again. Every inserted
	// triple is about a namespace, a membership or a root, so only the source
	// triples about those are remembered.
	triples := make([]rdf.Triple, 0, graph.Len()+8*len(roots)+8*len(wrappers))
	var additions []rdf.Triple
	placed := map[rdf.Triple]bool{}
	wrapperSubjects := map[rdf.Term]bool{}
	type rootPlace struct {
		namespace, membership rdf.Term
	}
	owned := map[string]rootPlace{}
	// A top-level import the namespace owns directly, whose owned elements take the namespace as owner.
	direct := map[rdf.Term]rdf.Term{}
	for _, w := range wrappers {
		wrapperSubjects[w.namespace] = true
		for i, root := range w.roots {
			wrapperSubjects[root] = true
			wrapperSubjects[w.memberships[i]] = true
			if w.memberships[i].Value == "" {
				direct[root] = w.namespace
				continue
			}
			owned[root.Value] = rootPlace{w.namespace, w.memberships[i]}
		}
	}
	add := func(subject, predicate, object rdf.Term) {
		t := rdf.Triple{Subject: subject, Predicate: predicate, Object: object}
		if placed[t] {
			return
		}
		placed[t] = true
		triples = append(triples, t)
		additions = append(additions, t)
	}
	sysml := rdf.SysMLTerm
	// In a graph written with implied relationships included, every element states the flag (KerML 8.3.2.1).
	implied := includesImplied(graph)
	included := func(subject rdf.Term) {
		if !implied {
			return
		}
		add(subject, sysml(pIsImpliedIncluded), rdf.Bool(true))
		add(subject, rdf.OpenSysMLTerm(xStatedDefaults), rdf.Bool(true))
	}
	for _, w := range wrappers {
		add(w.namespace, rdf.IRI(rdf.RDFType), sysml(mNamespace))
		add(w.namespace, sysml(pElementID), rdf.String(rdf.LocalName(w.namespace.Value)))
		included(w.namespace)
		for i, root := range w.roots {
			membership := w.memberships[i]
			if membership.Value == "" {
				add(w.namespace, sysml(pOwnedRelationship), root)
				add(w.namespace, sysml(pOwnedImport), root)
				continue
			}
			add(w.namespace, sysml(pOwnedRelationship), membership)
			add(w.namespace, sysml(pOwnedMembership), membership)
			add(w.namespace, sysml(pOwnedMember), root)
		}
		for i, root := range w.roots {
			membership := w.memberships[i]
			if membership.Value == "" {
				// The namespace owns a top-level import directly, as any namespace owns its imports
				// (encoder.owningMembership): the import states no owner (KerML 8.3.2.1 deriveElementOwner).
				add(root, sysml(pOwningRelatedElement), w.namespace)
				add(root, sysml(pImportOwningNamespace), w.namespace)
				add(root, sysml(pOwningNamespace), w.namespace)
				add(root, sysml(pSource), w.namespace)
				continue
			}
			add(membership, rdf.IRI(rdf.RDFType), sysml(mOwningMembership))
			add(membership, sysml(pElementID), rdf.String(rdf.LocalName(membership.Value)))
			included(membership)
			add(membership, sysml(pMemberElement), root)
			add(membership, sysml(pOwnedMemberElement), root)
			add(membership, sysml(pOwnedRelatedElement), root)
			add(membership, sysml(pOwningRelatedElement), w.namespace)
			add(membership, sysml(pMembershipOwningNamespace), w.namespace)
			add(membership, sysml(pSource), w.namespace)
			add(membership, sysml(pTarget), root)
			add(membership, sysml(pRelatedElement), w.namespace)
			add(membership, sysml(pRelatedElement), root)
			if name, ok := graph.Lexical(root, rdf.SysML+pDeclaredName); ok {
				add(membership, sysml(pMemberName), rdf.String(name))
			}
			if short, ok := graph.Lexical(root, rdf.SysML+pDeclaredShortName); ok {
				add(membership, sysml(pMemberShortName), rdf.String(short))
			}
		}
	}
	for _, triple := range graph.Triples() {
		if wrapperSubjects[triple.Subject] {
			if placed[triple] {
				continue
			}
			placed[triple] = true
		}
		// An older graph names a top-level import as the owner of what it owns, which the namespace is.
		if _, ok := direct[triple.Object]; ok && triple.Predicate == sysml(pOwner) {
			continue
		}
		triples = append(triples, triple)
		if namespace, ok := direct[triple.Object]; ok && triple.Predicate == sysml(pOwningRelationship) {
			add(triple.Subject, sysml(pOwner), namespace)
		}
		if place, ok := owned[triple.Subject.Value]; ok {
			delete(owned, triple.Subject.Value)
			add(triple.Subject, sysml(pOwner), place.namespace)
			add(triple.Subject, sysml(pOwningNamespace), place.namespace)
			add(triple.Subject, sysml(pOwningRelationship), place.membership)
			add(triple.Subject, sysml(pOwningMembership), place.membership)
		}
	}
	for _, w := range wrappers {
		if len(w.roots) < 2 {
			continue
		}
		for _, c := range []struct {
			key     string
			members []rdf.Term
		}{{pOwnedRelationship, w.ownedRelationships()}, {pOwnedMembership, w.owningMemberships()}, {pOwnedMember, w.members()}} {
			text, err := rdf.CollectionJSON(w.namespace, c.members)
			if err != nil {
				return nil, err
			}
			add(w.namespace, rdf.AnnotationJSONTerm(c.key), rdf.String(text))
		}
	}
	out := rdf.NewGraphOfWithIndexOverlay(triples, graph.Prefixes, graph, additions)
	// The wrappers annotate their collections from the members they add, in order.
	if graph.CollectionsSettled() {
		out.MarkCollectionsSettled()
	}
	return out, nil
}

// rootWrapper is the root Namespace of one document and the memberships by which it owns that document's
// roots; a top-level import, which the namespace owns directly, has the zero term.
type rootWrapper struct {
	namespace   rdf.Term
	roots       []rdf.Term
	memberships []rdf.Term
}

// ownedRelationships is what the namespace owns, in the roots' order: the
// membership of each member, and each import itself.
func (w rootWrapper) ownedRelationships() []rdf.Term {
	owned := make([]rdf.Term, len(w.roots))
	for i, root := range w.roots {
		if owned[i] = w.memberships[i]; owned[i].Value == "" {
			owned[i] = root
		}
	}
	return owned
}

func (w rootWrapper) owningMemberships() []rdf.Term {
	return slices.DeleteFunc(slices.Clone(w.memberships), func(membership rdf.Term) bool { return membership.Value == "" })
}

// members is the roots the namespace owns through a membership.
func (w rootWrapper) members() []rdf.Term {
	var members []rdf.Term
	for i, root := range w.roots {
		if w.memberships[i].Value != "" {
			members = append(members, root)
		}
	}
	return members
}

// rootImport reports whether a root is an import, which its namespace owns with no membership between.
func rootImport(graph *rdf.Graph, root rdf.Term) bool {
	return ontology.IsAncestorOrSelf(strings.TrimPrefix(graph.Type(root), rdf.SysML), "Import")
}

// rootWrappers groups the roots by the document each names, in the order the
// documents' first roots come, and mints each group's namespace and memberships
// from one minter, so no document's ids repeat another's.
func rootWrappers(graph *rdf.Graph, roots []rdf.Term) []rootWrapper {
	var order []string
	byDocument := map[string][]rdf.Term{}
	for _, root := range roots {
		document, _ := graph.Lexical(root, rdf.OpenSysML+xSourceDocument)
		if _, seen := byDocument[document]; !seen {
			order = append(order, document)
		}
		byDocument[document] = append(byDocument[document], root)
	}
	wrappers := make([]rootWrapper, 0, len(order))
	mint := &subjectMinter{graph: graph, taken: map[string]bool{}}
	for _, document := range order {
		group := byDocument[document]
		namespace, memberships := rootNamespaceIDs(mint, group)
		wrappers = append(wrappers, rootWrapper{namespace: namespace, roots: group, memberships: memberships})
	}
	return wrappers
}

// withoutRootNamespace strips the wrapper withRootNamespace adds, so a graph
// read from the element form matches one the encoder builds from notation.
func withoutRootNamespace(graph *rdf.Graph) *rdf.Graph {
	dropped := map[string]bool{}
	droppedMemberIndexes := map[string]bool{}
	// memberOf is the member each dropped membership owns: its own back-links go,
	// a reference another element states (an import's target) stays, as Turtle keeps it.
	memberOf := map[string]string{}
	var indexes []rootIndex
	subjects := graph.Subjects()
	for _, subject := range subjects {
		if !transparentRootSubject(graph, subject) {
			continue
		}
		dropped[subject.Value] = true
		restated, dropIndexes := rootMemberIndexes(graph, rootNamespaceMembers(graph, subject), subjects)
		indexes = append(indexes, restated...)
		if dropIndexes {
			for _, index := range restated {
				droppedMemberIndexes[index.member.Value] = true
			}
		}
		for _, membership := range graph.Objects(subject, rdf.SysML+pOwnedRelationship) {
			if graph.Type(membership) == rdf.SysML+mOwningMembership {
				dropped[membership.Value] = true
				if member, ok := graph.Object(membership, rdf.SysML+pMemberElement); ok {
					memberOf[membership.Value] = member.Value
				}
			}
		}
	}
	if len(dropped) == 0 {
		return graph
	}
	graph.RewriteTriples(func(triple *rdf.Triple) bool {
		if dropped[triple.Subject.Value] {
			return false
		}
		if dropped[triple.Object.Value] && triple.Object.IsIRI() {
			member, owned := memberOf[triple.Object.Value]
			return owned && member != triple.Subject.Value
		}
		return !(droppedMemberIndexes[triple.Subject.Value] && triple.Predicate.Value == rdf.OpenSysML+xMemberIndex)
	})
	for _, index := range indexes {
		graph.Add(index.member, rdf.OpenSysMLTerm(xMemberIndex), rdf.Int(index.index))
	}
	renameRootMemberships(graph, memberOf)
	return graph
}

// renameRootMemberships points each reference to a dropped root membership at the id the wrapper
// mints for its member, which is the one a reader finds the root by (decoder.rootOfMembership).
func renameRootMemberships(graph *rdf.Graph, memberOf map[string]string) {
	roots := unownedElements(graph)
	sort.SliceStable(roots, func(i, j int) bool {
		return intOf(graph, roots[i], rdf.OpenSysML+xMemberIndex) < intOf(graph, roots[j], rdf.OpenSysML+xMemberIndex)
	})
	minted := map[string]rdf.Term{}
	for _, w := range rootWrappers(graph, roots) {
		for i, root := range w.roots {
			if w.memberships[i].Value != "" {
				minted[root.Value] = w.memberships[i]
			}
		}
	}
	renamed := map[string]rdf.Term{}
	for membership, member := range memberOf {
		if id, ok := minted[member]; ok && id.Value != membership {
			renamed[membership] = id
		}
	}
	if len(renamed) == 0 {
		return
	}
	graph.RewriteTriples(func(triple *rdf.Triple) bool {
		switch {
		case triple.Object.IsIRI():
			if id, ok := renamed[triple.Object.Value]; ok {
				triple.Object = id
			}
		case rdf.IsAnnotationJSON(triple.Predicate.Value):
			if text, ok := renamedCollection(triple.Subject, triple.Object.Value, renamed); ok {
				triple.Object = rdf.String(text)
			}
		}
		return true
	})
}

// renamedCollection is a collection annotation of subject with its renamed members under their
// new ids, and whether it has any; an annotation that does not parse is left for its reader to refuse.
func renamedCollection(subject rdf.Term, text string, renamed map[string]rdf.Term) (string, bool) {
	members, err := rdf.ParseCollectionJSON(text)
	if err != nil {
		return "", false
	}
	values := make([]rdf.Term, len(members))
	changed := false
	for i, member := range members {
		if member.ID == "" {
			values[i] = member.Literal
			continue
		}
		values[i] = rdf.ReferenceIRI(subject, member.ID)
		if id, ok := renamed[values[i].Value]; ok {
			values[i], changed = id, true
		}
	}
	if !changed {
		return "", false
	}
	out, err := rdf.CollectionJSON(subject, values)
	return out, err == nil
}

type rootIndex struct {
	member rdf.Term
	index  int
}

// rootMemberIndexes is the member index each root member takes once the
// wrapper's order is dropped, and whether the indexes the members state are
// replaced: none when the members all state one, or state none and appear in
// the wrapper's order already.
func rootMemberIndexes(graph *rdf.Graph, members, subjects []rdf.Term) ([]rootIndex, bool) {
	indexed := 0
	listed := make(map[string]bool, len(members))
	for _, member := range members {
		listed[member.Value] = true
		if graph.HasProperty(member, rdf.OpenSysML+xMemberIndex) {
			indexed++
		}
	}
	switch {
	case indexed == len(members):
		return nil, false
	case indexed > 0:
		return rootIndexesOf(members), true
	case inSubjectOrder(subjects, members, listed):
		return nil, false
	}
	return rootIndexesOf(members), false
}

func rootIndexesOf(members []rdf.Term) []rootIndex {
	indexes := make([]rootIndex, 0, len(members))
	for i, member := range members {
		indexes = append(indexes, rootIndex{member: member, index: i})
	}
	return indexes
}

// inSubjectOrder reports whether the graph lists the members as subjects in
// the given order.
func inSubjectOrder(subjects, members []rdf.Term, listed map[string]bool) bool {
	var subjectOrder []rdf.Term
	for _, candidate := range subjects {
		if listed[candidate.Value] {
			subjectOrder = append(subjectOrder, candidate)
		}
	}
	if len(subjectOrder) != len(members) {
		return false
	}
	for i := range subjectOrder {
		if subjectOrder[i] != members[i] {
			return false
		}
	}
	return true
}

func rootNamespaceMembers(graph *rdf.Graph, namespace rdf.Term) []rdf.Term {
	var members []rdf.Term
	seen := map[string]bool{}
	appendMember := func(related rdf.Term) {
		member := related
		if graph.Type(related) == rdf.SysML+mOwningMembership {
			member = firstIRI(graph, related, pMemberElement, pOwnedMemberElement)
		}
		if !member.IsIRI() || member.Value == "" || seen[member.Value] {
			return
		}
		seen[member.Value] = true
		members = append(members, member)
	}
	for _, property := range []string{pOwnedRelationship, pOwnedMembership, pOwnedMember} {
		for _, related := range graph.Objects(namespace, rdf.SysML+property) {
			appendMember(related)
		}
	}
	return members
}

// transparentRootSubject reports whether subject is a document wrapper no
// notation prints: an unnamed, unowned Namespace with no qualified name or body,
// unlike a top-level `namespace { … }` the encoder names `@0` and gives a body.
func transparentRootSubject(graph *rdf.Graph, subject rdf.Term) bool {
	return graph.Type(subject) == rdf.SysML+mNamespace &&
		!graph.HasProperty(subject, rdf.SysML+pOwner) &&
		!graph.HasProperty(subject, rdf.SysML+pOwningRelationship) &&
		!graph.HasProperty(subject, rdf.SysML+pDeclaredName) &&
		!graph.HasProperty(subject, rdf.SysML+pDeclaredShortName) &&
		!hasAddress(graph, subject) &&
		!graph.HasProperty(subject, rdf.OpenSysML+xHasBody)
}

// unownedElements lists the elements of the element namespace no element owns,
// in subject order: a document's top-level packages and members.
func unownedElements(graph *rdf.Graph) []rdf.Term {
	var roots []rdf.Term
	for _, subject := range graph.Subjects() {
		if !strings.HasPrefix(subject.Value, rdf.Element) || !strings.HasPrefix(graph.Type(subject), rdf.SysML) {
			continue
		}
		// A library element the graph names is owned in the library, not
		// here: the document's namespace does not take it.
		if hasOwner(graph, subject) || LibraryReference(graph, subject) {
			continue
		}
		roots = append(roots, subject)
	}
	return roots
}

// LibraryReference reports whether subject names a library element the graph
// references rather than declares: it has no owner or owned relationships.
func LibraryReference(graph *rdf.Graph, subject rdf.Term) bool {
	return graph.BoolValue(subject, rdf.SysML+pIsLibraryElement) && !hasOwner(graph, subject) &&
		!graph.HasProperty(subject, rdf.SysML+pMembershipOwningNamespace) &&
		!graph.HasProperty(subject, rdf.SysML+pOwnedRelationship)
}

func hasOwner(graph *rdf.Graph, subject rdf.Term) bool {
	return graph.HasProperty(subject, rdf.SysML+pOwner) ||
		graph.HasProperty(subject, rdf.SysML+pOwningRelationship) ||
		graph.HasProperty(subject, rdf.SysML+pOwningRelatedElement)
}

// rootNamespaceIDs mints the root Namespace and its memberships the way the
// graph's own ids are spelled: suffixes on the qualified-name ids, or uuid5
// under the first root's namespace when the ids are uuids (see IDUUID).
// A suffix repeats until it names an id neither the graph holds nor the minter
// has handed out, since a top-level name may itself end in `_ns` or `_om`, and
// another document's wrapper may have taken the candidate already.
func rootNamespaceIDs(mint *subjectMinter, roots []rdf.Term) (rdf.Term, []rdf.Term) {
	graph := mint.graph
	memberships := make([]rdf.Term, len(roots))
	first := roots[0]
	if !uuidForm(graph, first) {
		namespace := mint.free(func(suffix string) rdf.Term { return rdf.IRI(first.Value + suffix) }, RootNamespaceSuffix)
		for i, root := range roots {
			if rootImport(graph, root) {
				continue
			}
			memberships[i] = mint.free(func(suffix string) rdf.Term { return rdf.IRI(root.Value + suffix) }, rdf.OwningMembershipSuffix)
		}
		return namespace, memberships
	}
	namespace := mint.free(func(suffix string) rdf.Term {
		return rdf.ReferenceIRI(first, identity.DerivedID(rootPackageNamespace(graph, first), rootLocalID(graph, first)+suffix))
	}, RootNamespaceSuffix)
	for i, root := range roots {
		if rootImport(graph, root) {
			continue
		}
		pkg := rootPackageNamespace(graph, root)
		memberships[i] = mint.free(func(suffix string) rdf.Term {
			return rdf.ReferenceIRI(root, identity.DerivedID(pkg, rootLocalID(graph, root)+suffix))
		}, rdf.OwningMembershipSuffix)
	}
	return namespace, memberships
}

// subjectMinter hands out ids that are neither subjects of the graph nor
// already minted.
type subjectMinter struct {
	graph *rdf.Graph
	taken map[string]bool
}

// free returns the candidate for the fewest repetitions of suffix that is still unused.
func (m *subjectMinter) free(candidate func(suffix string) rdf.Term, suffix string) rdf.Term {
	for n := 1; ; n++ {
		term := candidate(strings.Repeat(suffix, n))
		if !m.taken[term.Value] && len(m.graph.Predicates(term)) == 0 {
			m.taken[term.Value] = true
			return term
		}
	}
}

// uuidForm reports whether a root's id is a uuid rather than its encoded name.
func uuidForm(graph *rdf.Graph, root rdf.Term) bool {
	id := rdf.LocalName(root.Value)
	if len(id) != 36 {
		return false
	}
	for i, c := range id {
		switch {
		case i == 8 || i == 13 || i == 18 || i == 23:
			if c != '-' {
				return false
			}
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f':
		default:
			return false
		}
	}
	return true
}

// rootLocalID is the qualified-name-derived id a root carries in the
// qualified form, the name the uuid form hashes.
func rootLocalID(graph *rdf.Graph, root rdf.Term) string {
	if name, ok := addressOf(graph, root); ok {
		return rdf.EncodeElementID(name)
	}
	if name, ok := graph.Lexical(root, rdf.SysML+pDeclaredName); ok {
		return rdf.EncodeElementID(name)
	}
	return rdf.LocalName(root.Value)
}

// rootPackageNamespace is the uuid namespace a root's derived ids hash under:
// uuid5 of the root's qualified-form IRI, scope qualifier included.
func rootPackageNamespace(graph *rdf.Graph, root rdf.Term) string {
	return identity.NamespaceOf(rdf.ReferenceIRI(root, rootLocalID(graph, root)).Value)
}
