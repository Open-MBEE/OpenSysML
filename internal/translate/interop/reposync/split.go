package reposync

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// Part is one project's share of a graph, spelled as that project's own
// branch holds it: ids unqualified, and the project's roots owned by nothing.
type Part struct {
	Scope Scope
	Graph *rdf.Graph
	// Subjects maps each of the project's elements, as Graph spells it, to its
	// IRI in the graph that was split.
	Subjects map[rdf.Term]rdf.Term
	// References are the elements of other projects the part names, by the bare
	// IRI it names each under.
	References map[rdf.Term]Reference
}

// Reference is an element of another project: its project and its IRI in the
// model's graph.
type Reference struct {
	Scope   Scope
	Subject rdf.Term
}

// UnscopedElementError refuses a split: a graph of several projects holds an
// element no ProjectRef encloses, so no project owns a write to it.
type UnscopedElementError struct {
	Element string // the topmost such element, by qualified name or id
}

func (e *UnscopedElementError) Error() string {
	return fmt.Sprintf("%s belongs to no project, and the model holds more than one: enclose it in a namespace annotated with @IdentityMetadata::ProjectRef", e.Element)
}

// CapturedReferenceError refuses a split: a project references another
// project's element by an id it also gives an element of its own.
type CapturedReferenceError struct {
	Scope    Scope  // the referencing project
	Referrer string // the element holding the reference
	ID       string
}

func (e *CapturedReferenceError) Error() string {
	return fmt.Sprintf("%s in %s references another project's element %q, an id %s also uses itself: a branch holds references by id alone, so this one would name the wrong element",
		e.Referrer, e.Scope, e.ID, e.Scope)
}

// AmbiguousReferenceError reports a project whose references name two elements
// of other projects by one id.
type AmbiguousReferenceError struct {
	Scope    Scope  // the referencing project
	Referrer string // the element holding the later reference
	ID       string
}

func (e *AmbiguousReferenceError) Error() string {
	return fmt.Sprintf("%s in %s references %q, an id two other projects %s references both use: a branch holds references by id alone, so the two could not be told apart",
		e.Referrer, e.Scope, e.ID, e.Scope)
}

// ownerPredicates lead from an element to what owns it, in the forms the mapping writes;
// owningRelationship leads to the relationship, whose own owner is the element's.
var ownerPredicates = []string{
	rdf.SysML + "owner",
	rdf.SysML + "owningRelatedElement",
	rdf.SysML + "membershipOwningNamespace",
	rdf.SysML + "owningNamespace",
	rdf.SysML + "owningMembership",
	rdf.SysML + "owningRelationship",
}

// IsOwnerPredicate reports whether a predicate leads to a subject's owner.
func IsOwnerPredicate(iri string) bool { return slices.Contains(ownerPredicates, iri) }

// OwnerOf is the element or relationship that owns subject in the graph; the
// zero term when the graph states none.
func OwnerOf(graph *rdf.Graph, subject rdf.Term) rdf.Term {
	for _, predicate := range ownerPredicates {
		if owner, ok := graph.Object(subject, predicate); ok && owner.IsIRI() {
			return owner
		}
	}
	return rdf.Term{}
}

// Owners finds what owns each subject of a graph, counting an expression node
// or a note the mapping gives no owner as owned by what references it.
type Owners struct {
	graph     *rdf.Graph
	referrers map[rdf.Term]rdf.Term // of such nodes, filled on first use
}

// NewOwners reads ownership from a graph that is not changed afterwards.
func NewOwners(graph *rdf.Graph) *Owners { return &Owners{graph: graph} }

// Of is subject's owner, the zero term when it has none.
func (o *Owners) Of(subject rdf.Term) rdf.Term {
	if owner := OwnerOf(o.graph, subject); owner.Value != "" || !strings.HasPrefix(subject.Value, rdf.Expression) {
		return owner
	}
	if o.referrers == nil {
		o.referrers = map[rdf.Term]rdf.Term{}
		for _, triple := range o.graph.Triples() {
			if _, seen := o.referrers[triple.Object]; !seen && triple.Subject != triple.Object && strings.HasPrefix(triple.Object.Value, rdf.Expression) {
				o.referrers[triple.Object] = triple.Subject
			}
		}
	}
	return o.referrers[subject]
}

// Split divides a graph by enclosing ProjectRef into one graph per project, in
// scope order. A graph of one project, or of none, is its own single part.
func Split(g *rdf.Graph) ([]Part, error) {
	roots := map[rdf.Term]Scope{}
	branches := map[Scope]string{}
	for _, subject := range g.Subjects() {
		at := scopeAt(g, subject)
		if at.IsZero() {
			continue
		}
		project := Scope{Org: at.Org, ProjectID: at.ProjectID}
		if branch, seen := branches[project]; seen && branch != at.Branch {
			return nil, fmt.Errorf("%w: the graph names both branch %q and branch %q of %s", ErrTwoBranches, branch, at.Branch, project)
		}
		branches[project] = at.Branch
		roots[subject] = at
	}
	if len(branches) < 2 {
		scope, err := GraphScope(g)
		if err != nil {
			return nil, err
		}
		subjects := map[rdf.Term]rdf.Term{}
		for _, subject := range g.Subjects() {
			subjects[subject] = subject
		}
		return []Part{{Scope: scope, Graph: g, Subjects: subjects}}, nil
	}
	g, err := rdf.ReconcileCollections(g)
	if err != nil {
		return nil, err
	}
	s := &splitter{graph: g, owners: NewOwners(g), roots: roots, dropped: map[rdf.Term]rdf.Term{}, homes: map[rdf.Term]home{}, bare: map[rdf.Term]rdf.Term{},
		references: map[Scope]map[rdf.Term]Reference{}}
	return s.parts()
}

// scopeAt is the ProjectRef binding a subject states itself.
func scopeAt(g *rdf.Graph, subject rdf.Term) Scope {
	projectID, _ := g.Lexical(subject, predProjectID)
	branch, _ := g.Lexical(subject, predBranch)
	org, _ := g.Lexical(subject, predOrg)
	return Scope{Org: org, ProjectID: projectID, Branch: branch}
}

// home is where a subject belongs: its project and the scope root enclosing it.
type home struct {
	scope Scope
	root  rdf.Term
}

type splitter struct {
	graph  *rdf.Graph
	owners *Owners
	roots  map[rdf.Term]Scope
	// dropped are the memberships tying a project's root to another project's
	// namespace, each to that root: neither branch holds them.
	dropped map[rdf.Term]rdf.Term
	homes   map[rdf.Term]home
	bare    map[rdf.Term]rdf.Term
	held    map[Scope]map[rdf.Term]bool // each project's elements by bare IRI, filled on first use
	// references are the elements of other projects each project names, by bare IRI.
	references map[Scope]map[rdf.Term]Reference
}

// enclosed lists the roots standing in their own project already: a package
// repeating the ProjectRef around it.
func (s *splitter) enclosed() []rdf.Term {
	var enclosed []rdf.Term
	for root, scope := range s.roots {
		seen := map[rdf.Term]bool{root: true}
		for current := s.owners.Of(root); current.Value != "" && !seen[current]; current = s.owners.Of(current) {
			seen[current] = true
			if around, ok := s.roots[current]; ok {
				if around == scope {
					enclosed = append(enclosed, root)
				}
				break
			}
		}
	}
	return enclosed
}

func (s *splitter) parts() ([]Part, error) {
	for _, root := range s.enclosed() {
		delete(s.roots, root)
	}
	s.dropRootMemberships()
	library, err := s.libraryReferences()
	if err != nil {
		return nil, err
	}
	graphs := map[Scope]*rdf.Graph{}
	for _, scope := range s.roots {
		graphs[scope] = rdf.NewGraph()
	}
	referenced, err := s.fillGraphs(graphs, library)
	if err != nil {
		return nil, err
	}
	subjects := map[Scope]map[rdf.Term]rdf.Term{}
	for subject, at := range s.homes {
		if subjects[at.scope] == nil {
			subjects[at.scope] = map[rdf.Term]rdf.Term{}
		}
		subjects[at.scope][s.bareTerm(subject)] = subject
	}
	parts := make([]Part, 0, len(graphs))
	for scope, graph := range graphs {
		for _, triple := range s.graph.Triples() {
			if referenced[scope][triple.Subject] && !rdf.IsAnnotationJSON(triple.Predicate.Value) {
				graph.AddTriple(triple)
			}
		}
		if err := rdf.AnnotateCollections(graph); err != nil {
			return nil, err
		}
		parts = append(parts, Part{Scope: scope, Graph: graph, Subjects: subjects[scope], References: s.references[scope]})
	}
	slices.SortFunc(parts, func(a, b Part) int { return a.Scope.compare(b.Scope) })
	return parts, nil
}

// dropRootMemberships records the membership that owns each scope root as dropped.
func (s *splitter) dropRootMemberships() {
	for root := range s.roots {
		for _, predicate := range []string{"owningMembership", "owningRelationship"} {
			if membership, ok := s.graph.Object(root, rdf.SysML+predicate); ok {
				s.dropped[membership] = root
			}
		}
	}
}

// libraryReferences settles the home of every kept subject and returns those that are library references.
func (s *splitter) libraryReferences() (map[rdf.Term]bool, error) {
	library := map[rdf.Term]bool{}
	for _, subject := range s.graph.Subjects() {
		switch {
		case !subject.IsIRI() || s.dropped[subject].Value != "":
		case export.LibraryReference(s.graph, subject):
			library[subject] = true
		default:
			if _, err := s.homeOf(subject); err != nil {
				return nil, err
			}
		}
	}
	return library, nil
}

// fillGraphs adds each kept triple to its scope's graph and returns the library subjects each scope references.
func (s *splitter) fillGraphs(graphs map[Scope]*rdf.Graph, library map[rdf.Term]bool) (map[Scope]map[rdf.Term]bool, error) {
	referenced := map[Scope]map[rdf.Term]bool{}
	for _, triple := range s.graph.Triples() {
		at, held := s.homes[triple.Subject]
		if !held || s.severed(triple, at) {
			continue
		}
		if err := s.checkReference(triple, at); err != nil {
			return nil, err
		}
		if library[triple.Object] {
			if referenced[at.scope] == nil {
				referenced[at.scope] = map[rdf.Term]bool{}
			}
			referenced[at.scope][triple.Object] = true
		}
		local := s.localized(triple, at)
		if triple.Predicate.Value == rdf.OpenSysML+"mappingQualifiedName" && naming.Escaped(local.Object.Value) == local.Object.Value {
			continue // stated only for a name that needs quotes, which the outer one did
		}
		graphs[at.scope].AddTriple(local)
	}
	return referenced, nil
}

func (s Scope) compare(other Scope) int {
	return cmp.Or(cmp.Compare(s.Org, other.Org), cmp.Compare(s.ProjectID, other.ProjectID), cmp.Compare(s.Branch, other.Branch))
}

// homeOf walks a subject's owners to the nearest scope root.
func (s *splitter) homeOf(subject rdf.Term) (home, error) {
	var chain []rdf.Term
	seen := map[rdf.Term]bool{}
	current := subject
	for {
		if at, ok := s.homes[current]; ok {
			return s.settle(chain, at), nil
		}
		if scope, ok := s.roots[current]; ok {
			return s.settle(append(chain, current), home{scope: scope, root: current}), nil
		}
		seen[current] = true
		chain = append(chain, current)
		next := s.owners.Of(current)
		if next.Value == "" || seen[next] {
			name := s.nameOf(current)
			if address, _ := export.NamedAddress(s.graph, current); address == "" {
				name = "the " + rdf.LocalName(s.graph.Type(current)) + " " + name
			}
			return home{}, &UnscopedElementError{Element: name}
		}
		current = next
	}
}

func (s *splitter) settle(chain []rdf.Term, at home) home {
	for _, subject := range chain {
		s.homes[subject] = at
	}
	return at
}

func (s *splitter) nameOf(subject rdf.Term) string {
	if name, ok := export.NamedAddress(s.graph, subject); ok && name != "" {
		return name
	}
	return rdf.LocalName(subject.Value)
}

// severed reports a triple neither branch holds: a scope root's tie to its owner, a namespace's to
// a project nested in it, and collection annotations, restated once the collections are cut.
func (s *splitter) severed(triple rdf.Triple, at home) bool {
	if rdf.IsAnnotationJSON(triple.Predicate.Value) {
		return true
	}
	if _, isRoot := s.roots[triple.Subject]; isRoot && (IsOwnerPredicate(triple.Predicate.Value) || triple.Predicate.Value == rdf.SysML+"owningType") {
		return true
	}
	root := triple.Object
	if of, ok := s.dropped[root]; ok {
		root = of
	}
	if _, isRoot := s.roots[root]; !isRoot {
		return false
	}
	return OwnerOf(s.graph, root) == triple.Subject && containment(triple.Predicate.Value)
}

// containment reports a property through which a namespace lists its members,
// the owned ones and the derived collections that repeat them.
func containment(iri string) bool {
	name, ok := strings.CutPrefix(iri, rdf.SysML)
	if !ok {
		return false
	}
	if strings.HasPrefix(name, "owned") || strings.HasPrefix(name, "nested") {
		return true
	}
	switch name {
	case "member", "membership", "feature", "featureMembership", "directedFeature", "input", "output",
		"endFeature", "parameter", "usage", "directedUsage", "variant", "variantMembership":
		return true
	}
	return false
}

// rootOf is the project root a term is the owning membership of: one dropped,
// or for a root owned by nothing one an import names though no subject states it.
func (s *splitter) rootOf(term rdf.Term) (rdf.Term, bool) {
	if root, ok := s.dropped[term]; ok {
		return root, true
	}
	id, ok := strings.CutSuffix(term.Value, rdf.OwningMembershipSuffix)
	if !ok || s.graph.Type(term) != "" {
		return rdf.Term{}, false
	}
	_, ok = s.roots[rdf.IRI(id)]
	return rdf.IRI(id), ok
}

// homeFor is a term's home, a root's membership having the root's.
func (s *splitter) homeFor(term rdf.Term) (home, bool) {
	if root, ok := s.rootOf(term); ok {
		term = root
	}
	at, ok := s.homes[term]
	return at, ok
}

// checkReference records a reference out of a project, refusing one whose bare id also names an
// element the project itself holds, or another it references.
func (s *splitter) checkReference(triple rdf.Triple, at home) error {
	target, ok := s.homeFor(triple.Object)
	if !ok || target.scope == at.scope {
		return nil
	}
	bare := s.bareTerm(triple.Object)
	id := rdf.LocalName(bare.Value)
	for _, namespace := range []string{rdf.Element, rdf.Expression} {
		spelled := rdf.IRI(namespace + id)
		if s.holds(at.scope, spelled) {
			return &CapturedReferenceError{Scope: at.scope, Referrer: s.nameOf(triple.Subject), ID: id}
		}
		if other, seen := s.references[at.scope][spelled]; seen && other.Subject != triple.Object {
			return &AmbiguousReferenceError{Scope: at.scope, Referrer: s.nameOf(triple.Subject), ID: id}
		}
	}
	if s.references[at.scope] == nil {
		s.references[at.scope] = map[rdf.Term]Reference{}
	}
	s.references[at.scope][bare] = Reference{Scope: target.scope, Subject: triple.Object}
	return nil
}

// holds reports whether a project holds an element under a bare IRI.
func (s *splitter) holds(scope Scope, bare rdf.Term) bool {
	if s.held == nil {
		s.held = map[Scope]map[rdf.Term]bool{}
		for subject, at := range s.homes {
			if s.held[at.scope] == nil {
				s.held[at.scope] = map[rdf.Term]bool{}
			}
			s.held[at.scope][s.bareTerm(subject)] = true
		}
	}
	return s.held[scope][bare]
}

// localized spells a triple as its project's own branch does.
func (s *splitter) localized(triple rdf.Triple, at home) rdf.Triple {
	out := rdf.Triple{Subject: s.bareTerm(triple.Subject), Predicate: triple.Predicate, Object: s.bareTerm(triple.Object)}
	switch triple.Predicate.Value {
	case rdf.SysML + "elementId":
		out.Object = rdf.String(rdf.LocalName(out.Subject.Value))
	case rdf.SysML + "qualifiedName":
		out.Object = rdf.String(strings.TrimPrefix(triple.Object.Value, naming.Escaped(s.outerName(at.root))+"::"))
	case rdf.OpenSysML + "positionalName", rdf.OpenSysML + "mappingQualifiedName":
		out.Object = rdf.String(strings.TrimPrefix(triple.Object.Value, s.outerName(at.root)+"::"))
	}
	return out
}

// bareTerm is an element or expression IRI without its project qualifier, a
// derived id under a nested root re-derived from the name it has there.
func (s *splitter) bareTerm(term rdf.Term) rdf.Term {
	if !term.IsIRI() {
		return term
	}
	if bare, ok := s.bare[term]; ok {
		return bare
	}
	at, held := s.homeFor(term)
	if !held {
		return term
	}
	id := rdf.LocalName(term.Value)
	if outer := s.outerName(at.root); outer != "" && !s.declaredPrefix(term, id, at.root) {
		id = strings.TrimPrefix(id, rdf.EncodeElementID(outer+"::"))
	}
	bare := rdf.IRI(rdf.Element + id)
	if strings.HasPrefix(term.Value, rdf.Expression) {
		bare = rdf.IRI(rdf.Expression + id)
	}
	s.bare[term] = bare
	return bare
}

// outerName is the name of what owns a nested scope root, empty for a root the
// document holds at its top.
func (s *splitter) outerName(root rdf.Term) string {
	owner := OwnerOf(s.graph, root)
	if owner.Value == "" {
		return ""
	}
	name, _ := export.NamedAddress(s.graph, owner)
	return name
}

// declaredPrefix reports whether an id is, or derives from, one an ElementId
// annotation declares on the subject or an owner of it up to its scope root.
func (s *splitter) declaredPrefix(subject rdf.Term, id string, root rdf.Term) bool {
	if of, ok := s.rootOf(subject); ok {
		subject = of
	}
	seen := map[rdf.Term]bool{}
	for current := subject; current.Value != "" && !seen[current]; current = s.owners.Of(current) {
		seen[current] = true
		if s.graph.BoolValue(current, rdf.OpenSysML+"declaredId") && strings.HasPrefix(id, rdf.LocalName(current.Value)) {
			return true
		}
		if current == root {
			break
		}
	}
	return false
}
