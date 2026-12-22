package symbols

import "slices"

// OverlayChanges compares the overlay's writes with the frozen index below it.
func (idx *Index) OverlayChanges() Changes {
	out := newChanges()
	if idx.base == nil {
		return *out
	}
	name := func(fqn string) {
		if out.Names[fqn] || registrationOf(idx.base, fqn).same(registrationOf(idx, fqn)) {
			return
		}
		out.Names[fqn] = true
		parent, _ := splitFQN(fqn)
		out.Namespaces[parent] = true
	}
	for fqn := range idx.fqn.own {
		name(fqn)
	}
	for fqn := range idx.fqn.dead {
		name(fqn)
	}
	for doc := range idx.docRoots.own {
		out.Docs[doc] = true
	}
	for doc := range idx.docRoots.dead {
		out.Docs[doc] = true
	}
	out.Spellings = len(out.Names) != 0
	return *out
}

// Changes is what a run of writes to an index changed, at the granularity a ReadRecorder
// records reads at: names, namespaces and documents. Reads meeting none saw nothing move.
type Changes struct {
	Names      map[string]bool
	Namespaces map[string]bool
	Docs       map[string]bool
	// Spellings reports that the set of names the index registers changed: a
	// name came or went, or is spelled otherwise. A name registered again under
	// the same spelling leaves it unset, whatever symbol it now names.
	Spellings bool
}

// Empty reports whether nothing changed.
func (c Changes) Empty() bool {
	return len(c.Names) == 0 && len(c.Namespaces) == 0 && len(c.Docs) == 0 && !c.Spellings
}

// Registered reports whether the index's own tables changed: every write to
// them records a namespace or a document, so names alone are a caller's.
func (c Changes) Registered() bool {
	return len(c.Namespaces) > 0 || len(c.Docs) > 0
}

func newChanges() *Changes {
	return &Changes{Names: map[string]bool{}, Namespaces: map[string]bool{}, Docs: map[string]bool{}}
}

// TrackChanges starts recording what writes to the index change, for
// TakeChanges to hand out. An index that is never asked records nothing.
func (idx *Index) TrackChanges() {
	if idx.changes == nil {
		idx.changes = newChanges()
	}
}

// TakeChanges returns what changed since the last call and starts over. A
// name registered again exactly as it was (the same symbols, re-exported and
// hidden alike, claimed by the same documents on the same routes) is left
// out: a document replaced by one declaring the same names re-registers every
// re-export its wildcard imports surface, and none of them reads differently.
func (idx *Index) TakeChanges() Changes {
	if idx.changes == nil {
		return Changes{}
	}
	out := *idx.changes
	for fqn := range out.Names {
		before, noted := idx.changesBefore[fqn]
		now := registrationOf(idx, fqn)
		if !noted || before.spelling(fqn) != now.spelling(fqn) {
			out.Spellings = true
		}
		if noted && before.same(now) {
			delete(out.Names, fqn)
		}
	}
	idx.changes = newChanges()
	idx.changesBefore = nil
	return out
}

// noteBefore keeps how fqn was registered before the first write to it since
// the last TakeChanges, for TakeChanges to tell a name that changed from one
// registered again as it was. Callers note before they write.
func (idx *Index) noteBefore(fqn string) {
	if idx.changes == nil {
		return
	}
	if _, noted := idx.changesBefore[fqn]; noted {
		return
	}
	if idx.changesBefore == nil {
		idx.changesBefore = map[string]registration{}
	}
	idx.changesBefore[fqn] = registrationOf(idx, fqn)
}

// registration is everything a lookup of a name reads from the index's
// tables: the symbols registered under it, in order, each with its re-export
// and hidden marks and the claims and routes that surfaced it. It holds the
// symbols themselves, so one dropped since cannot have its address reused by
// a new symbol that would then compare equal to it. The claims are the index's
// own maps, not copies: a write replaces a claims map rather than changing it
// (see Index.reexportDocs), so the one noted stays as it was read.
type registration []registeredSymbol

type registeredSymbol struct {
	sym                *Symbol
	reexported, hidden bool
	claims             map[string]*reexportClaim
}

func registrationOf(idx *Index, fqn string) registration {
	syms := idx.fqn.at(fqn)
	if len(syms) == 0 {
		return nil
	}
	reexported, _ := idx.reexported.get(fqn)
	hidden, _ := idx.hidden.get(fqn)
	out := make(registration, len(syms))
	for i, sym := range syms {
		out[i] = registeredSymbol{
			sym:        sym,
			reexported: reexported.has(sym),
			hidden:     hidden.has(sym),
			claims:     idx.reexportDocs.at(reexportKey{fqn: fqn, sym: sym}),
		}
	}
	return out
}

// spelling is the simple name a registration is filed under (SpelledName), ""
// when nothing is registered there.
func (r registration) spelling(fqn string) string {
	if len(r) == 0 {
		return ""
	}
	syms := make([]*Symbol, len(r))
	for i, entry := range r {
		syms[i] = entry.sym
	}
	return SpelledName(fqn, syms)
}

// SpelledName is the name fqn registers a declaration under, which a
// suggestion table files it by: the name of the first of syms registered under
// fqn as its own — the declared name, which may hold `::` of its own, or the
// short name when fqn ends in that — else fqn's last segment.
func SpelledName(fqn string, syms []*Symbol) string {
	for _, sym := range syms {
		if sym == nil || !HasFQN(sym, fqn) {
			continue
		}
		if sym.Named() && hasFQNAs(sym, fqn, sym.Name) {
			return sym.Name
		}
		if short, ok := shortNamed(sym); ok {
			return short
		}
		break
	}
	return LastSegment(fqn)
}

// same reports whether two registrations read alike: the same symbols, by
// identity, so a declaration parsed again is a change, with the same marks,
// claims and routes, a route's filters compared by the expression and scope
// they were written with.
func (r registration) same(other registration) bool {
	if len(r) != len(other) {
		return false
	}
	for i, a := range r {
		b := other[i]
		if a.sym != b.sym || a.reexported != b.reexported || a.hidden != b.hidden || len(a.claims) != len(b.claims) {
			return false
		}
		for doc, claim := range a.claims {
			them, ok := b.claims[doc]
			if !ok || !claim.same(them) {
				return false
			}
		}
	}
	return true
}

// same reports whether two claims surface a name the same way: equal visibility, hops and routes.
func (c *reexportClaim) same(them *reexportClaim) bool {
	if c.public != them.public || len(c.routes) != len(them.routes) {
		return false
	}
	if !slices.EqualFunc(c.hops, them.hops, importHop.same) {
		return false
	}
	for k, route := range c.routes {
		if !route.same(them.routes[k]) {
			return false
		}
	}
	return true
}

// same reports whether two routes pass the same imports under the same filters, a filter compared
// by its expression and scope.
func (route gateRoute) same(theirs gateRoute) bool {
	if route.private != theirs.private || len(route.filters) != len(theirs.filters) || !slices.Equal(route.via, theirs.via) {
		return false
	}
	for f, filter := range route.filters {
		if filter.Expr != theirs.filters[f].Expr || filter.Scope != theirs.filters[f].Scope {
			return false
		}
	}
	return true
}

func (idx *Index) changedName(fqn string) {
	if idx.changes == nil {
		return
	}
	idx.changes.Names[fqn] = true
	parent, _ := splitFQN(fqn)
	idx.changes.Namespaces[parent] = true
}

func (idx *Index) changedNamespace(fqn string) {
	if idx.changes == nil {
		return
	}
	idx.changes.Namespaces[fqn] = true
}

func (idx *Index) changedDoc(name string) {
	if idx.changes == nil {
		return
	}
	idx.changes.Docs[name] = true
}

// A ReadRecorder is told what an index read is about — a name looked up, a namespace
// enumerated or its children read, a document's root or kind, the whole table.
type ReadRecorder interface {
	ReadName(fqn string)
	ReadNamespace(fqn string)
	ReadDocument(name string)
	ReadAllNames()
	ReadSegment(name string)
}

// An IdleReadRecorder is a ReadRecorder that can tell it keeps nothing of what
// it is told now, as a resolver does between the analyses it records for.
type IdleReadRecorder interface {
	ReadRecorder
	Idle() bool
}

// readsKept reports whether a recorder keeps what the index reads now.
func (idx *Index) readsKept() bool {
	if idx.reads == nil {
		return false
	}
	idle, ok := idx.reads.(IdleReadRecorder)
	return !ok || !idle.Idle()
}

// SetReadRecorder installs the recorder the index's reads report to, or none.
func (idx *Index) SetReadRecorder(r ReadRecorder) {
	idx.reads = r
}

// Recording returns a view of the index whose reads report to r: the same
// tables, caches and change log as idx, so a batch worker reading the index
// beside others records what its analysis read without one recorder for all.
// The view is for reading only; a write to it is a write to idx.
func (idx *Index) Recording(r ReadRecorder) *Index {
	view := *idx
	view.reads = r
	return &view
}

// IndexObserver records reads without steering the lookup policy.
type IndexObserver interface {
	ReadName(string)
	ReadNamespace(string)
	ReadDocument(string)
	ReadAllNames()
	ReadSegmentUse(string, SegmentUse)
	ReadElement(*Symbol)
}

// Observing returns a read-only view without changing the lookup policy.
func (idx *Index) Observing(r IndexObserver) *Index {
	view := *idx
	view.members = newMemberCache()
	view.observed = r
	return &view
}

func (idx *Index) readName(fqn string) {
	if idx.observed != nil {
		idx.observed.ReadName(fqn)
	}
	if idx.looking != nil {
		idx.looking.names[fqn] = true
	}
	if idx.reads != nil {
		idx.reads.ReadName(fqn)
	}
}

func (idx *Index) readNamespace(fqn string) {
	if idx.observed != nil {
		idx.observed.ReadNamespace(fqn)
	}
	if idx.looking != nil {
		idx.looking.namespaces[fqn] = true
	}
	if idx.reads != nil {
		idx.reads.ReadNamespace(fqn)
	}
}

func (idx *Index) readDocument(name string) {
	if idx.observed != nil {
		idx.observed.ReadDocument(name)
	}
	if idx.reads != nil {
		idx.reads.ReadDocument(name)
	}
}

func (idx *Index) readAllNames() {
	if idx.observed != nil {
		idx.observed.ReadAllNames()
	}
	if idx.looking != nil {
		idx.looking.all = true
	}
	if idx.reads != nil {
		idx.reads.ReadAllNames()
	}
}

// SegmentUses distinguishes tests for alternate names from searches that
// depend on every declaration with a given suffix.
type SegmentUses map[string]SegmentUse

// SegmentUse describes what an index read needs from a registered suffix.
type SegmentUse uint8

const (
	alternateName SegmentUse = 1 << iota
	multipleNames
	anyDeclaration
)

// RecordingSegmentUses makes a view for a single sequential analysis.
// Resolver recording views share its observations.
func (idx *Index) RecordingSegmentUses(uses SegmentUses) *Index {
	view := *idx
	view.segmentUses = uses
	return &view
}

// UnaffectedByAddition checks one new registration in a disjoint namespace.
// An ordinary declaration cannot introduce a short name or alias.
func (uses SegmentUses) UnaffectedByAddition(base, current *Index, fqn string) bool {
	name := LastSegment(fqn)
	use := uses[name]
	if use == 0 || use&anyDeclaration != 0 {
		return false
	}
	if use&multipleNames != 0 && base.NamesSeveral(name) != current.NamesSeveral(name) {
		return false
	}
	for _, sym := range current.RegisteredUnder(fqn) {
		if _, short := shortNamed(sym); short || sym.Kind == SymbolAlias || MemberName(sym) != name {
			return false
		}
	}
	return true
}

func (idx *Index) readSegment(name string) {
	idx.readSegmentFor(name, anyDeclaration)
}

func (idx *Index) observeSegment(name string, use SegmentUse) {
	if idx.observed != nil {
		idx.observed.ReadSegmentUse(name, use)
	}
}

func (idx *Index) readSegmentFor(name string, use SegmentUse) {
	idx.observeSegment(name, use)
	if idx.segmentUses != nil {
		idx.segmentUses[name] |= use
	}
	if idx.looking != nil {
		idx.looking.segments[name] = true
	}
	if idx.reads != nil {
		idx.reads.ReadSegment(name)
	}
}

// lookReads is what the target lookups of one reading read of the index: a write
// to none of it leaves what the reading keeps standing.
type lookReads struct {
	names, namespaces, segments map[string]bool
	all                         bool
}

func newLookReads() *lookReads {
	return &lookReads{names: map[string]bool{}, namespaces: map[string]bool{}, segments: map[string]bool{}}
}

// read reports whether the name registered under fqn was read: by itself, with the
// members of its namespace, or among the names ending in its last segment.
func (r *lookReads) read(fqn string) bool {
	parent, last := splitFQN(fqn)
	return r.all || r.names[fqn] || r.namespaces[parent] || r.segments[last]
}
