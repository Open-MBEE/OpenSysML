package reposync

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// Kind classifies one entry of a change set.
type Kind string

const (
	// KindCreate is an element the repository does not have yet.
	KindCreate Kind = "create"
	// KindUpdate is an element both sides have, with differing properties.
	KindUpdate Kind = "update"
	// KindDelete is an element only the repository has. Applying it needs
	// explicit confirmation; the diff reports it either way.
	KindDelete Kind = "delete"
	// KindConflict is a disagreement the sync must not resolve on its own.
	KindConflict Kind = "conflict"
)

// ConflictKind says what a conflict entry disagrees about.
type ConflictKind string

const (
	// ConflictMissingID: the annotation names an id the repository branch no
	// longer has.
	ConflictMissingID ConflictKind = "missing-id"
	// ConflictRepositoryChanged: the repository element changed since the
	// last-seen commit, so writing over it would lose someone else's change.
	ConflictRepositoryChanged ConflictKind = "repository-changed"
	// ConflictDerivedID: the edit reaches the element through another project's
	// view, and its id derives from its name, so a rename would replace it.
	ConflictDerivedID ConflictKind = "derived-id"
	// ConflictVariantSelection: the model and the repository branch select
	// different variants, so the edit was made under another configuration.
	ConflictVariantSelection ConflictKind = "variant-selection"
	// ConflictViewExit: the edit takes the element out of every view that shows
	// it, and the options did not confirm that.
	ConflictViewExit ConflictKind = "view-exit"
)

// PropertyDelta is one property whose values differ between the two sides.
type PropertyDelta struct {
	Property   string
	Local      []string
	Repository []string
}

// Change is one entry of a change set, keyed by the subject's effective id.
type Change struct {
	Kind          Kind
	ID            string // effective id: the subject IRI's local name
	Subject       string // full subject IRI
	QualifiedName string
	Metaclass     string
	Declared      bool   // the id was declared by an @ElementId annotation
	Normative     bool   // the id is the one the norm fixes for a standard-library element
	MintedID      string // UUID minted for an unannotated create, when minting is on
	Deltas        []PropertyDelta
	Conflict      ConflictKind
	Detail        string // what a refused write-through disagrees about, for the report
	// RequiresConfirmation marks a delete the options did not confirm.
	RequiresConfirmation bool
	// Content is the element as the local graph states it, in the repository's
	// representation: what a create or an update writes. Nil for a delete.
	Content []rdf.Triple
}

// UncarriedProperty is a property of the local graph the repository has no
// place for: left out of the comparison, since no apply could ever settle it.
type UncarriedProperty struct {
	Property string // rendered as in a delta
	Triples  int
}

// ChangeSet is what a diff produced for one project scope.
type ChangeSet struct {
	Scope     Scope
	Changes   []Change
	Uncarried []UncarriedProperty

	satellites map[rdf.Term]rdf.Term // of the local graph, when it mints
}

// Carrier is what a repository can hold of a graph; both sides compare
// under it, so a successful apply leaves nothing to diff.
type Carrier interface {
	// Carry maps a triple onto the form the repository stores: ok false when it
	// has no place for the predicate, err when it cannot represent the value.
	Carry(triple rdf.Triple) (carried rdf.Triple, ok bool, err error)
	// Holds reports whether the repository has a metaclass for subjects of the
	// class (an rdf:type IRI); a subject of one it has none for is no element of it.
	Holds(class string) bool
}

// UnheldReferenceError refuses a diff: a carried property references a subject the
// repository has no metaclass for — left out it would dangle, sent it would be refused.
type UnheldReferenceError struct {
	Subject  string // the referenced subject, by qualified name or id
	Class    string // its class, rendered as the uncarried report renders it
	Referrer string // the element whose property references it
	Property string
}

func (e *UnheldReferenceError) Error() string {
	return fmt.Sprintf("%s is a %s, which the repository has no metaclass for, and %s references it through %s: the repository can hold neither the element nor a reference to it, so the model cannot be synced while it states one",
		e.Subject, e.Class, e.Referrer, e.Property)
}

// AmbiguousMetaclassError refuses a diff: a subject states more than one class
// the repository holds, and the repository stores an element under one metaclass.
type AmbiguousMetaclassError struct {
	Subject string
	Classes []string
}

func (e *AmbiguousMetaclassError) Error() string {
	return fmt.Sprintf("%s states the classes %s, and the repository holds an element under one SysML metaclass only",
		e.Subject, strings.Join(e.Classes, " and "))
}

// Options steer a diff. Deletes and id minting are explicit opt-ins; neither
// ever happens silently.
type Options struct {
	// Base is the repository graph at the last-seen commit. With it, an element
	// the repository changed since then surfaces as a conflict rather than
	// being written over, and a declared id the branch never had is a create
	// rather than a missing-id conflict.
	Base *rdf.Graph
	// ConfirmDeletes confirms repository-side deletes; off, the diff still
	// reports them but Appliable refuses.
	ConfirmDeletes bool
	// MintIDs mints a UUID for each unannotated element being created, so the
	// repository can address it stably.
	MintIDs bool
	// NewID overrides the UUID source, for deterministic tests.
	NewID func() (string, error)
	// Representation is the repository's; nil compares the graphs as written.
	Representation Carrier
}

// Diff compares the local graph against the repository graph of the same
// project scope and returns the change set keyed by effective element id.
func Diff(local, repository *rdf.Graph, opts Options) (*ChangeSet, error) {
	scope, err := GraphScope(local)
	if err != nil {
		return nil, err
	}
	repoScope, err := GraphScope(repository)
	if err != nil {
		return nil, fmt.Errorf("repository graph: %w", err)
	}
	if !scope.IsZero() && !repoScope.IsZero() {
		if !scope.sameProject(repoScope) {
			return nil, fmt.Errorf("the model is scoped to %s but the repository graph carries %s", scope, repoScope)
		}
		if scope.Branch != "" && repoScope.Branch != "" && scope.Branch != repoScope.Branch {
			return nil, fmt.Errorf("%w: the model names branch %q, the repository graph branch %q", ErrTwoBranches, scope.Branch, repoScope.Branch)
		}
	}

	newID := opts.NewID
	if newID == nil {
		newID = MintUUID
	}

	localView, uncarried, err := viewOf(local, opts.Representation)
	if err != nil {
		return nil, err
	}
	repoView, _, err := viewOf(repository, opts.Representation)
	if err != nil {
		return nil, fmt.Errorf("repository graph: %w", err)
	}
	var baseView map[string]*subjectView
	if opts.Base != nil {
		baseScope, err := GraphScope(opts.Base)
		if err != nil {
			return nil, fmt.Errorf("baseline graph: %w", err)
		}
		// The baseline is checked against the effective scope: the model's,
		// or the repository's when the model is unbound.
		against := scope
		if against.IsZero() {
			against = repoScope
		}
		if !against.IsZero() && !baseScope.IsZero() {
			if !against.sameProject(baseScope) {
				return nil, fmt.Errorf("the sync is scoped to %s but the baseline graph carries %s", against, baseScope)
			}
			if against.Branch != "" && baseScope.Branch != "" && against.Branch != baseScope.Branch {
				return nil, fmt.Errorf("%w: the sync names branch %q, the baseline graph branch %q", ErrTwoBranches, against.Branch, baseScope.Branch)
			}
		}
		baseView, _, err = viewOf(opts.Base, opts.Representation)
		if err != nil {
			return nil, fmt.Errorf("baseline graph: %w", err)
		}
	}

	set := &ChangeSet{Scope: scope, Uncarried: uncarried}
	for _, id := range sortedIDs(localView, repoView) {
		at, inLocal := localView[id]
		was, inRepo := repoView[id]
		base, inBase := baseView[id]
		switch {
		case inLocal && inRepo:
			deltas := propertyDeltas(at, was)
			if len(deltas) == 0 {
				continue
			}
			change := Change{Kind: KindUpdate, Deltas: deltas, Content: at.content}
			if opts.Base != nil {
				switch {
				case !inBase:
					// Both sides added the id since the last-seen graph:
					// writing over the repository's copy would lose it.
					change = Change{Kind: KindConflict, Conflict: ConflictRepositoryChanged, Deltas: deltas}
				case len(propertyDeltas(was, base)) > 0:
					change = Change{Kind: KindConflict, Conflict: ConflictRepositoryChanged, Deltas: deltas}
				}
			}
			set.add(change, at)
		case inLocal:
			change := Change{Kind: KindCreate, Content: at.content}
			switch {
			case inBase:
				// The last-seen graph had it and the repository dropped it:
				// re-creating would undo someone else's deletion.
				change = Change{Kind: KindConflict, Conflict: ConflictRepositoryChanged}
			case at.declared && len(repoView) > 0 && opts.Base == nil:
				// A declared id the branch does not have was either dropped
				// there — a conflict — or never pushed. Only the last-seen
				// graph can tell the two apart; absent it, never guess.
				change = Change{Kind: KindConflict, Conflict: ConflictMissingID}
			}
			if change.Kind == KindCreate && opts.MintIDs && !at.declared && at.mintable {
				minted, err := newID()
				if err != nil {
					return nil, fmt.Errorf("mint an id for %s: %w", at.name(), err)
				}
				change.MintedID = minted
			}
			set.add(change, at)
		default:
			change := Change{Kind: KindDelete, RequiresConfirmation: !opts.ConfirmDeletes}
			if opts.Base != nil {
				switch {
				case !inBase:
					// The repository added it since the last-seen commit:
					// deleting would erase someone else's addition.
					change = Change{Kind: KindConflict, Conflict: ConflictRepositoryChanged}
				case len(propertyDeltas(was, base)) > 0:
					// The repository changed it since the last-seen commit.
					change = Change{Kind: KindConflict, Conflict: ConflictRepositoryChanged}
				}
			}
			set.add(change, was)
		}
	}
	if opts.MintIDs {
		set.satellites = satellitesOf(local)
	}
	return set, nil
}

// add fills a change's identity fields from the subject view and appends it.
func (cs *ChangeSet) add(change Change, view *subjectView) {
	change.ID = view.id
	change.Subject = view.subject
	change.QualifiedName = view.qualifiedName
	change.Metaclass = view.metaclass
	change.Declared = view.declared
	change.Normative = view.normative
	cs.Changes = append(cs.Changes, change)
}

// Refuse turns the entry for an element into a conflict, or adds one when the
// set does not change that element itself. An entry already refused stands.
func (cs *ChangeSet) Refuse(refusal Change) {
	refusal.Kind = KindConflict
	at, found := slices.BinarySearchFunc(cs.Changes, refusal.ID, func(change Change, id string) int { return strings.Compare(change.ID, id) })
	if !found {
		cs.Changes = slices.Insert(cs.Changes, at, refusal)
		return
	}
	change := &cs.Changes[at]
	if change.Kind == KindConflict {
		return
	}
	change.Kind, change.Conflict, change.Detail = KindConflict, refusal.Conflict, refusal.Detail
	change.RequiresConfirmation, change.Content, change.MintedID = false, nil, ""
}

// ViewExits counts the conflicts a view-exit confirmation would settle.
func (cs *ChangeSet) ViewExits() int {
	n := 0
	for _, change := range cs.Changes {
		if change.Conflict == ConflictViewExit {
			n++
		}
	}
	return n
}

// Conflicts counts the entries the sync refuses to resolve on its own.
func (cs *ChangeSet) Conflicts() int { return cs.count(KindConflict) }

// UnconfirmedDeletes counts the deletes the options did not confirm.
func (cs *ChangeSet) UnconfirmedDeletes() int {
	n := 0
	for _, change := range cs.Changes {
		if change.Kind == KindDelete && change.RequiresConfirmation {
			n++
		}
	}
	return n
}

func (cs *ChangeSet) count(kind Kind) int {
	n := 0
	for _, change := range cs.Changes {
		if change.Kind == kind {
			n++
		}
	}
	return n
}

// NotAppliableError refuses an apply: the set holds conflicts, unconfirmed
// deletes, or both, and a person has to decide them first.
type NotAppliableError struct {
	Conflicts          int
	UnconfirmedDeletes int
	ViewExits          int // the Conflicts that only take an element out of its views
}

func (e *NotAppliableError) Error() string {
	var reasons []string
	if conflicts := e.Conflicts - e.ViewExits; conflicts > 0 {
		reasons = append(reasons, fmt.Sprintf("%d conflict(s) must be resolved", conflicts))
	}
	if e.ViewExits > 0 {
		reasons = append(reasons, fmt.Sprintf("%d element(s) leaving every view that shows them need explicit confirmation", e.ViewExits))
	}
	if e.UnconfirmedDeletes > 0 {
		reasons = append(reasons, fmt.Sprintf("%d delete(s) need explicit confirmation", e.UnconfirmedDeletes))
	}
	return strings.Join(reasons, " and ") + " before this change set can be applied"
}

// Appliable reports whether the set can be applied as computed: conflicts and
// unconfirmed deletes refuse an apply, as a *NotAppliableError, until a person
// decides them.
func (cs *ChangeSet) Appliable() error {
	conflicts, unconfirmed := cs.Conflicts(), cs.UnconfirmedDeletes()
	if conflicts == 0 && unconfirmed == 0 {
		return nil
	}
	return &NotAppliableError{Conflicts: conflicts, UnconfirmedDeletes: unconfirmed, ViewExits: cs.ViewExits()}
}

// Mints returns the minted ids of a change set, keyed by the derived id each
// one replaces.
func (cs *ChangeSet) Mints() map[string]string {
	mints := map[string]string{}
	for _, change := range cs.Changes {
		if change.MintedID != "" {
			mints[change.ID] = change.MintedID
		}
	}
	return mints
}

// Minted is an IRI of the local graph as the set writes it, on the id it mints
// for the element or for the one the node's id derives from.
func (cs *ChangeSet) Minted(term rdf.Term) rdf.Term { return cs.minter().term(term) }

func (cs *ChangeSet) minter() minter {
	return minter{mints: cs.Mints(), satellites: cs.satellites}
}

// subjectView is one subject reduced to what the comparison needs: its
// identity and its property values, provenance and identity markers excluded.
type subjectView struct {
	subject       string // full IRI
	id            string // effective id: the IRI's local name
	qualifiedName string
	metaclass     string
	classes       []string // every class stated, metaclass being the last
	declared      bool
	// implied marks a node its owner's declaration implies: see impliedNode.
	implied bool
	// normative marks the id the norm fixes for a standard-library element:
	// implied by the name, so neither declared nor minted for.
	normative bool
	// mintable marks an element proper: memberships and expression nodes
	// derive their ids and are never minted for.
	mintable bool
	props    map[string][]string
	// content is the subject's type and carried content triples: what an
	// apply writes for it.
	content []rdf.Triple
}

// name names the subject for messages: its qualified name when it has one.
func (v *subjectView) name() string {
	if v.qualifiedName != "" {
		return v.qualifiedName
	}
	return v.id
}

// Predicates that carry identity or provenance rather than element content:
// they decide how subjects are keyed and scoped, not what an element says.
func identityPredicate(iri string) bool {
	return iri == predProjectID || iri == predBranch || iri == predOrg ||
		iri == rdf.OpenSysML+"declaredId" || iri == rdf.OpenSysML+"declaredIdAbout"
}

// viewOf indexes a graph by effective element id, reducing each subject to the
// view the comparison works on. The full IRI — scope-qualified or not — only
// carries the id; two subjects sharing one id in one graph is an error. It also
// tallies the properties the representation has no place for; a collection's
// JSON annotation restates typed triples and is reconciled, not tallied.
func viewOf(g *rdf.Graph, rep Carrier) (map[string]*subjectView, []UncarriedProperty, error) {
	g, err := rdf.ReconcileCollections(g)
	if err != nil {
		return nil, nil, err
	}
	views := map[string]*subjectView{}
	uncarried := map[string]int{}
	library, unheld := subjectRoles(g, rep)
	for _, triple := range g.Triples() {
		if !triple.Subject.IsIRI() || library[triple.Subject.Value] {
			continue
		}
		if class, ok := unheld[triple.Subject.Value]; ok {
			uncarried[class]++
			continue
		}
		id := rdf.LocalName(triple.Subject.Value)
		view := views[id]
		if view != nil && view.subject != triple.Subject.Value {
			return nil, nil, fmt.Errorf("two subjects carry the effective id %q: %s and %s", id, view.subject, triple.Subject.Value)
		}
		if view == nil {
			view = &subjectView{
				subject: triple.Subject.Value,
				id:      id,
				props:   map[string][]string{},
			}
			views[id] = view
		}
		if triple.Predicate.Value == rdf.RDFType {
			if rep != nil && triple.Object.IsIRI() && !rep.Holds(triple.Object.Value) {
				uncarried[triple.Object.Value]++
				continue
			}
			view.metaclass = rdf.LocalName(triple.Object.Value)
			view.classes = append(view.classes, view.metaclass)
			view.content = append(view.content, triple)
			continue
		}
		if identityPredicate(triple.Predicate.Value) || rdf.IsAnnotationJSON(triple.Predicate.Value) {
			continue
		}
		carried, ok, err := carriedContent(rep, view, triple)
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			uncarried[triple.Predicate.Value]++
			continue
		}
		triple = carried
		view.content = append(view.content, triple)
		// Keyed by full predicate IRI so same-named properties from
		// different namespaces never conflate.
		view.props[triple.Predicate.Value] = append(view.props[triple.Predicate.Value], objectValue(triple.Object))
	}
	if err := settleViews(g, views, rep); err != nil {
		return nil, nil, err
	}
	if err := unheldReference(g, views, unheld); err != nil {
		return nil, nil, err
	}
	var left []UncarriedProperty
	for _, iri := range slices.Sorted(maps.Keys(uncarried)) {
		left = append(left, UncarriedProperty{Property: propertyLabel(iri), Triples: uncarried[iri]})
	}
	return views, left, nil
}

// subjectRoles marks the subjects the comparison leaves out: references into the
// standard library, and subjects of a class the representation holds none of.
func subjectRoles(g *rdf.Graph, rep Carrier) (library map[string]bool, unheld map[string]string) {
	// A library element the graph names (isLibraryElement) is a reference into the
	// standard library, not an element of the model: a repository never creates, changes or deletes it.
	library = map[string]bool{}
	// A subject of a class the repository has no metaclass for (a note, a sysx:
	// behavioral node) is left out as layout properties are, tallied under its class.
	unheld = map[string]string{}
	for _, subject := range g.Subjects() {
		if export.LibraryReference(g, subject) {
			library[subject.Value] = true
		}
		if class, ok := unheldClass(g, subject, rep); ok {
			unheld[subject.Value] = class
		}
	}
	return library, unheld
}

// carriedContent maps a content triple onto the form the representation stores;
// ok is false when it has no place for the predicate. A nil representation carries all.
func carriedContent(rep Carrier, view *subjectView, triple rdf.Triple) (carried rdf.Triple, ok bool, err error) {
	if rep == nil {
		return triple, true, nil
	}
	carried, ok, err = rep.Carry(triple)
	if err != nil {
		return triple, false, fmt.Errorf("%s %s: %w", view.name(), propertyLabel(triple.Predicate.Value), err)
	}
	return carried, ok, nil
}

// settleViews settles each indexed view in id order: its sorted values, name, identity
// and mintability. Two classes under a representation is an error, the first such subject's.
func settleViews(g *rdf.Graph, views map[string]*subjectView, rep Carrier) error {
	satellites := satellitesOf(g)
	for _, id := range slices.Sorted(maps.Keys(views)) {
		view := views[id]
		for _, values := range view.props {
			sort.Strings(values)
		}
		view.qualifiedName, _ = export.NamedAddress(g, rdf.IRI(view.subject))
		if rep != nil && len(view.classes) > 1 {
			return &AmbiguousMetaclassError{Subject: view.name(), Classes: view.classes}
		}
		view.normative = export.NormativeSubject(view.id, view.qualifiedName)
		view.implied = impliedNode(g, satellites, rdf.IRI(view.subject))
		view.declared = declaredID(g, view)
		view.mintable = mintable(view)
	}
	return nil
}

// unheldClass reports the class a subject is tallied under when the
// representation holds none of its classes; a subject stating one it holds stays.
func unheldClass(g *rdf.Graph, subject rdf.Term, rep Carrier) (string, bool) {
	if rep == nil {
		return "", false
	}
	classes := g.ObjectsView(subject, rdf.RDFType)
	for _, class := range classes {
		if !class.IsIRI() || rep.Holds(class.Value) {
			return "", false
		}
	}
	if len(classes) == 0 {
		return "", false
	}
	return classes[0].Value, true
}

// unheldReference finds the first carried property, in id order, that references a
// subject the repository has no metaclass for: left out, it would dangle.
func unheldReference(g *rdf.Graph, views map[string]*subjectView, unheld map[string]string) error {
	if len(unheld) == 0 {
		return nil
	}
	for _, id := range slices.Sorted(maps.Keys(views)) {
		view := views[id]
		for _, triple := range view.content {
			if triple.Predicate.Value == rdf.RDFType || !triple.Object.IsIRI() {
				continue
			}
			class, ok := unheld[triple.Object.Value]
			if !ok {
				continue
			}
			subject := rdf.LocalName(triple.Object.Value)
			if name, ok := export.NamedAddress(g, triple.Object); ok && name != "" {
				subject = name
			}
			return &UnheldReferenceError{
				Subject:  subject,
				Class:    propertyLabel(class),
				Referrer: view.name(),
				Property: propertyLabel(triple.Predicate.Value),
			}
		}
	}
	return nil
}

// impliedNode reports whether only its owner's declaration implies subject, under no declared name: a
// port definition's conjugate, the subject a `satisfy … by` binds.
func impliedNode(g *rdf.Graph, satellites map[rdf.Term]rdf.Term, subject rdf.Term) bool {
	return satellites[subject].Value != "" &&
		!g.HasProperty(subject, rdf.SysML+"declaredName") && !g.HasProperty(subject, rdf.SysML+"declaredShortName")
}

// declaredID mirrors the RDF reader: an annotation declared an id marked declaredId, or one that neither
// the qualified name, the owner of an implied node nor the norm gives.
func declaredID(g *rdf.Graph, view *subjectView) bool {
	if g.BoolValue(rdf.IRI(view.subject), rdf.OpenSysML+"declaredId") {
		return true
	}
	if !view.mintableIRI() || view.qualifiedName == "" || view.normative || view.implied {
		return false
	}
	return view.id != rdf.EncodeElementID(view.qualifiedName)
}

// mintableIRI reports whether the subject lives in the element namespace,
// where an element proper's id can be declared or minted.
func (v *subjectView) mintableIRI() bool {
	return strings.HasPrefix(v.subject, rdf.Element)
}

// mintable reports whether the subject is an element proper (by rdf:type, which
// an id cannot fake) whose id the norm does not fix.
func mintable(view *subjectView) bool {
	if !view.mintableIRI() || view.normative || view.implied {
		return false
	}
	if view.metaclass == "OwningMembership" || view.metaclass == "FeatureMembership" {
		return false
	}
	// An unnamed satellite the encoder derives from a side table — the
	// materialized relationship elements, a conjugated definition — is
	// owned by the element it restates and notation can never address it.
	if view.qualifiedName == "" && export.DerivedSatellite(view.metaclass) {
		return false
	}
	// An anonymous annotating element (a bare `/* … */`, a `doc` body) has no name an about-form
	// annotation can address, so an id minted for it could never be written back to the notation.
	if view.qualifiedName == "" {
		switch view.metaclass {
		case "Comment", "Documentation", "TextualRepresentation":
			return false
		}
	}
	// A `#Tag` prefix is a metadata usage the notation writes as a bare name,
	// with no body to declare an id in (SysML-textual-bnf PrefixMetadataUsage),
	// so an id minted for it would be lost on the next export, and with it the
	// ids of the membership or annotation derived from it.
	if view.metaclass == "MetadataUsage" && slices.Contains(view.props[rdf.OpenSysML+"declaredKeyword"], `"#"`) {
		return false
	}
	return true
}

// propertyDeltas lists the properties whose value sets differ between two
// views of one subject, the metaclass included as a pseudo-property.
func propertyDeltas(local, repository *subjectView) []PropertyDelta {
	var deltas []PropertyDelta
	if local.metaclass != repository.metaclass {
		deltas = append(deltas, PropertyDelta{
			Property:   "rdf:type",
			Local:      []string{local.metaclass},
			Repository: []string{repository.metaclass},
		})
	}
	names := map[string]bool{}
	for name := range local.props {
		names[name] = true
	}
	for name := range repository.props {
		names[name] = true
	}
	sorted := make([]string, 0, len(names))
	for name := range names {
		sorted = append(sorted, name)
	}
	sort.Strings(sorted)
	for _, name := range sorted {
		at, was := local.props[name], repository.props[name]
		if !equalValues(at, was) {
			deltas = append(deltas, PropertyDelta{Property: propertyLabel(name), Local: at, Repository: was})
		}
	}
	return deltas
}

// propertyLabel renders a predicate IRI for the report: the bare name for the
// SysML vocabulary, the full IRI for anything else.
func propertyLabel(iri string) string {
	if name, ok := strings.CutPrefix(iri, rdf.SysML); ok {
		return name
	}
	return iri
}

// objectValue reduces an object term for comparison: a model-internal IRI
// compares by its effective id, so scoped and unscoped spellings of one
// reference are equal; literals and external IRIs compare as written.
func objectValue(term rdf.Term) string {
	if term.IsIRI() && (strings.HasPrefix(term.Value, rdf.Element) || strings.HasPrefix(term.Value, rdf.Expression)) {
		return rdf.LocalName(term.Value)
	}
	return term.String()
}

func equalValues(a, b []string) bool {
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

// sortedIDs returns the union of both views' effective ids in a stable order,
// so the change set is deterministic.
func sortedIDs(local, repository map[string]*subjectView) []string {
	seen := map[string]bool{}
	for id := range local {
		seen[id] = true
	}
	for id := range repository {
		seen[id] = true
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}
