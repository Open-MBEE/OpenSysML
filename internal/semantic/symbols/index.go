package symbols

import (
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// fqnSeparator joins the segments of a fully-qualified name.
const fqnSeparator = "::"

// fqnEntry records one symbol registered under a fully-qualified name.
type fqnEntry struct {
	fqn string
	sym *Symbol
}

// reexportKey is one re-export registration: a fully-qualified name and the
// symbol a wildcard import made reachable under it.
type reexportKey struct {
	fqn string
	sym *Symbol
}

// Index aggregates symbol information across all documents in a workspace.
// It owns each document's root scope and a global map from fully-qualified
// name to the symbol(s) declared under it. Per-document contributions are
// tracked so a document can be removed or re-added without leaving stale
// entries — the names it declared and the ones its wildcard imports surfaced
// alike.
//
// Each table is a layer (see layer.go): an index built with NewOverlay reads
// through to a frozen index's tables and writes only its own entries, so the
// standard library is indexed once and shared by every model rather than
// re-indexed per model.
type Index struct {
	// base is the frozen index this one reads through to, and frozen bars this
	// one from being written: a shared base must not change under the indexes
	// built over it.
	base       *Index
	frozen     bool
	generation *indexGeneration
	// members memoizes direct-children and ShortNamed answers; a pointer, so
	// the views Recording makes share one cache under one lock.
	members *memberCache

	// derived memoizes values computed from a frozen index (see Derived).
	derived *derivedMemo

	docRoots      *layer[string, *Scope]      // document name -> root scope
	docOfRoot     *layer[*Scope, string]      // root scope -> document name
	docKinds      *layer[string, source.Kind] // document name -> explicit language
	gathered      *layer[string, *GatheredRelationships]
	fqn           *layer[string, []*Symbol]  // fully-qualified name -> symbols
	contributions *layer[string, []fqnEntry] // document name -> entries it added

	// wildcardMeta holds the wildcard imports of a namespace per document that
	// declares it, so removing a document stops its imports from being expanded
	// while the ones another document states through the same namespace survive.
	wildcardMeta *layer[string, map[string][]WildcardImport] // package FQN -> doc -> its wildcard imports
	wildcardDocs *layer[string, map[string]bool]             // doc -> namespaces with its wildcard imports

	// reexported marks the (FQN, symbol) pairs that a wildcard import made
	// visible rather than the namespace declaring them, so a lookup can prefer
	// the declared member. hidden is the subset a *private* import surfaced,
	// which a further wildcard import must not carry on. Both are derived from
	// reexportDocs and kept alongside it for the lookup path.
	reexported *layer[string, symbolSet]
	hidden     *layer[string, symbolSet]

	// reexportDocs attributes each re-export to every document whose wildcard
	// imports surface it, recording whether that document surfaces it publicly and
	// the element-filter conditions its imports impose; docReexports is the
	// per-document inverse. Two documents importing the same namespace surface the
	// same names, so removal drops one document's claim and keeps the registration
	// while another document still makes it.
	//
	// This is deliberately not folded into contributions: that is an append-only
	// slice per document, and a re-export has to be found by (FQN, symbol) to
	// drop one document's claim, or purged across all documents at once.
	//
	// A claims map and the claims in it are never written once installed: a
	// write installs a new map, so a registration noted before it (noteBefore)
	// keeps reading what it read without copying.
	reexportDocs *layer[reexportKey, map[string]*reexportClaim]
	docReexports *layer[string, map[reexportKey]bool]

	// declaredAt maps a symbol to the FQN its declaration gives it, which is the
	// only key its own members are registered under: a re-export registers the
	// symbol elsewhere but never copies its subtree.
	declaredAt *layer[*Symbol, string]

	// children maps a namespace's FQN to the keys registered directly under it,
	// so enumerating a wildcard import's members costs its members rather than a
	// scan of every name in the workspace.
	children *layer[string, []string]

	// bySegment maps a last name segment to the sorted qualified names ending in
	// it, so suggesting a candidate for an unresolved reference costs its matches
	// rather than a scan of every name the library declares. Names registered
	// since the last settleSegments wait in pendingSegments and are merged in
	// one pass per segment, so a document's registrations cost the segment's
	// size once rather than once per name.
	bySegment       *layer[string, []string]
	pendingSegments map[string][]string

	// dirtyNS records how each namespace's direct members changed since the last
	// expansion, and lastTargets what each importer's imports resolved to when it
	// was last expanded — the routes its re-exports came by. Together they bound an
	// expansion to the importers a change can reach instead of the whole workspace.
	//
	// dirtyNS is not layered: a frozen base has settled, so an index over it
	// starts with nothing dirty and records only what its own documents changed.
	dirtyNS     map[string]nsChange
	lastTargets *layer[string, []resolvedImport]
	// unnamed holds, while importersToRefresh reads an index nothing changes, the
	// names namesByLookup found unbound from outside their namespaces.
	unnamed map[namedIn]bool
	// lookup holds, over the same reading, what the imports left to name lookup may bring.
	lookup *targetLookup
	// looking holds, while an importer resolves an import, what the reading it keeps read.
	looking *lookReads
	// leftToLookup holds, while every importer is derived afresh, the imports whose
	// targets were left to name lookup: they stay so, which lets the derivation settle.
	leftToLookup map[namedIn]bool
	// boundAfresh holds, over the same derivation, the target each import was bound to.
	boundAfresh map[namedIn]string

	// cyclic maps a namespace to the ones it is on a cycle of wildcard imports
	// with, itself included, in name order.
	cyclic *layer[string, []string]
	// nsOrder levels the namespaces so that none reads one above it. Like noted
	// it is replaced, never written, so an overlay shares its base's.
	nsOrder map[string]int
	// noted is the import graph the cycles were last recorded from: each importer
	// with the namespaces its imports read.
	noted map[string][]string
	// readers is noted reversed: each namespace with the importers reading it.
	readers map[string][]string
	// expanded holds the importers expanded, or left without imports, since the
	// cycles were last recorded.
	expanded map[string]*expansionReads

	// libraryDocs names the documents that hold bundled library content rather
	// than the workspace's own, with the tier and text digest of each, and
	// librarySyms the symbols they declare, so a consumer can tell a library name
	// from one the user wrote and the frame from the libraries with semantics of
	// their own. Both are dropped with the document.
	libraryDocs *layer[string, LibraryDocument]
	librarySyms *layer[*Symbol, LibraryTier]

	// libraryIdentity memoizes LibraryIdentity as of the generation it was taken
	// at; a frozen index takes it once, when it freezes, and is not written after.
	libraryIdentity libraryIdentityMemo

	// nsFilters holds the element-filter conditions a namespace declares per
	// document that declares it, alongside wildcardMeta and for the same reason:
	// they restrict the memberships that namespace's imports bring in, so they are
	// read on every expansion of it.
	nsFilters  *layer[string, map[string][]ElementFilter]
	filterDocs *layer[string, map[string]bool]

	// aboutUsages caches, per document and computed at Freeze, the metadata
	// usages with an `about` clause the document declares, so a model over a
	// shared frozen index reads them instead of walking its scope trees.
	aboutUsages map[string][]*Symbol
	// positional holds, for a frozen library, the positional name of each declaration no qualified
	// identity names; nil when none were recorded, and whoever asks derives them.
	positional map[*Symbol]string

	// changes accumulates what writes changed since TakeChanges, once tracked,
	// and reads is told what each read is about (see changes.go).
	changes *Changes
	// changesBefore is how each name changes records was registered before
	// its first write since the last TakeChanges (noteBefore).
	changesBefore map[string]registration
	reads         ReadRecorder
	observed      IndexObserver
	segmentUses   SegmentUses
	// registeredOnly marks the view name lookup reads on behalf of LookupQualified,
	// which answers with registered names alone.
	registeredOnly bool
}

// reexportClaim is one document's claim on a re-export: whether its imports
// surface the name publicly, and the element-filter conditions they impose on
// it. Conditions are recorded rather than applied here — judging a candidate
// needs the semantic model, which the index has no access to — and are read back
// by the resolver, which evaluates them (see ReexportGates).
//
// A name can be surfaced by more than one import, so the conditions are held per
// route: the element is a member if *any* route admits it, which is what makes an
// unfiltered import of the same namespace re-export it regardless of another
// route's filter. A zero-length route is one no filter restricts.
//
// Holding the routes with the claim that produced them is what keeps them exact:
// dropping a document's claim drops its routes, so a surviving document's filter
// is not defeated by a route that no longer exists.
type reexportClaim struct {
	public bool
	routes []gateRoute
	// hops are the imports that surfaced the name, each naming the namespace it
	// read: what a lookup excluding namespaces walks (see openRoutes).
	hops []importHop
}

// importHop is one import that surfaced a name: the namespace it read the name
// from, whether it reads that one's private memberships, and what it adds.
type importHop struct {
	from    string
	private bool
	all     bool
	filters []ElementFilter
}

// gateRoute is one route a name reached a namespace by: the conditions it
// imposes, and whether the import that made it was private, which keeps the
// route out of a lookup made from outside that namespace (KerML 8.2.3.3) —
// a private unfiltered import must not defeat a public filtered one.
type gateRoute struct {
	private bool
	filters []ElementFilter
	// via names the namespaces the route does not continue into (KerML 8.3.2.4.5):
	// those on a cycle with its holder that declare the name or held it privately.
	via []string
}

// nsChange is what happened to a namespace's direct members since the last
// expansion. Gaining members can only add re-exports downstream; losing one, or
// having one hidden again, can invalidate them.
type nsChange struct {
	gained bool
	lost   bool
	// replaced marks a root namespace a loaded declaration began or ceased to replace a library's under.
	replaced bool
}

type directChildrenKey struct {
	prefix        string
	allowsPrivate bool
}

// WildcardImport is one `import X::*` declaration: its target's raw name, whether it is
// visible only inside (private or protected), and its filter (`[@Safety]`), zero when unfiltered.
type WildcardImport struct {
	Target  string
	Private bool
	All     bool // `import all`: the target's private memberships too
	Filter  ElementFilter
}

// NewIndex creates an empty index.
func NewIndex() *Index {
	gen := &indexGeneration{}
	return &Index{
		generation:    gen,
		members:       newMemberCache(),
		docRoots:      newLayer[string, *Scope](gen),
		docOfRoot:     newLayer[*Scope, string](gen),
		docKinds:      newLayer[string, source.Kind](gen),
		gathered:      newLayer[string, *GatheredRelationships](gen),
		fqn:           newLayer[string, []*Symbol](gen),
		contributions: newLayer[string, []fqnEntry](gen),
		wildcardMeta:  newLayer[string, map[string][]WildcardImport](gen),
		wildcardDocs:  newLayer[string, map[string]bool](gen),
		reexported:    newLayer[string, symbolSet](gen),
		hidden:        newLayer[string, symbolSet](gen),
		reexportDocs:  newLayer[reexportKey, map[string]*reexportClaim](gen),
		docReexports:  newLayer[string, map[reexportKey]bool](gen),
		declaredAt:    newLayer[*Symbol, string](gen),
		children:      newLayer[string, []string](gen),
		bySegment:     newLayer[string, []string](gen),
		dirtyNS:       make(map[string]nsChange),
		lastTargets:   newLayer[string, []resolvedImport](gen),
		cyclic:        newLayer[string, []string](gen),
		libraryDocs:   newLayer[string, LibraryDocument](gen),
		librarySyms:   newLayer[*Symbol, LibraryTier](gen),
		nsFilters:     newLayer[string, map[string][]ElementFilter](gen),
		filterDocs:    newLayer[string, map[string]bool](gen),
	}
}

// Freeze settles the index's wildcard imports and bars it from further writes,
// after which NewOverlay may build indexes over it. Freezing what holds the
// standard library is what lets every model share one copy of it.
func (idx *Index) Freeze() {
	if idx.frozen {
		return
	}
	idx.ExpandWildcardImports()
	idx.aboutUsages = make(map[string][]*Symbol)
	for _, name := range idx.docRoots.keys() {
		if usages := aboutUsagesIn(idx.docRoots.at(name)); len(usages) > 0 {
			idx.aboutUsages[name] = usages
		}
	}
	idx.takeLibraryIdentity()
	idx.derived = &derivedMemo{}
	idx.frozen = true
}

// FrozenAboutUsages returns the `about` metadata usages the named document
// declares, read from the cache its frozen index built, and whether the cache
// covers the document: false for one still writable, whose tree the caller
// must walk instead.
func (idx *Index) FrozenAboutUsages(name string) ([]*Symbol, bool) {
	if idx.frozen {
		return idx.aboutUsages[name], true
	}
	if idx.base != nil && !idx.docRoots.owns(name) {
		if _, visible := idx.docRoots.get(name); visible {
			return idx.base.aboutUsages[name], true
		}
	}
	return nil, false
}

// aboutUsagesIn walks a scope tree — anonymous members included — collecting
// every metadata usage that states what it annotates with an `about` clause.
func aboutUsagesIn(root *Scope) []*Symbol {
	var out []*Symbol
	collectAboutUsages(root, make(map[*Symbol]bool), &out)
	return out
}

func collectAboutUsages(scope *Scope, seen map[*Symbol]bool, out *[]*Symbol) {
	if scope == nil {
		return
	}
	scope.ForEachMember(func(sym *Symbol) bool {
		if sym == nil || seen[sym] {
			return true
		}
		seen[sym] = true
		if sym.Kind == SymbolMetadataUsage && AnnotatesOthers(sym.Decl) {
			*out = append(*out, sym)
		}
		collectAboutUsages(sym.Scope, seen, out)
		return true
	})
}

// AnnotatesOthers reports whether a metadata usage states what it annotates
// (`metadata m about p;`, `@M about p;`), rather than annotating its owner.
func AnnotatesOthers(decl ast.Node) bool { return len(MetadataAboutRefs(decl)) > 0 }

// MetadataAboutRefs is the names a metadata usage's `about` clause states, in
// either spelling of the usage; nil for any other declaration.
func MetadataAboutRefs(decl ast.Node) []*ast.QualifiedName {
	switch d := decl.(type) {
	case *ast.PrefixMetadata:
		return d.About
	case *ast.Usage:
		if d.Kind != ast.UsageMetadata {
			return nil
		}
		var out []*ast.QualifiedName
		for _, rel := range d.Relationships {
			if rel == nil || rel.Kind != ast.RelAnnotates {
				continue
			}
			if qn, ok := rel.Target.(*ast.QualifiedName); ok {
				out = append(out, qn)
			}
		}
		return out
	default:
		return nil
	}
}

type derivedValue struct {
	once  sync.Once
	value any
}

type derivedMemo struct{ values sync.Map }

// Frozen reports whether the index has been frozen.
func (idx *Index) Frozen() bool { return idx.frozen }

// FrozenDocument reports whether a scope tree is shared read-only by models.
func (idx *Index) FrozenDocument(name string) bool {
	return idx.frozen || (idx.base != nil && !idx.docRoots.owns(name) && idx.base.DocumentRoot(name) != nil)
}

// Derived returns build's value for key, computed once per frozen index and
// released with it; on an index still writable it calls build every time.
func (idx *Index) Derived(key any, build func() any) any {
	if !idx.frozen || idx.derived == nil {
		return build()
	}
	value, ok := idx.derived.values.Load(key)
	if !ok {
		value, _ = idx.derived.values.LoadOrStore(key, &derivedValue{})
	}
	cached := value.(*derivedValue)
	cached.once.Do(func() { cached.value = build() })
	return cached.value
}

// RecordPositional keeps names as the positional names of a frozen index's declarations, for its snapshot.
func (idx *Index) RecordPositional(names map[*Symbol]string) {
	if idx.frozen && idx.base == nil {
		idx.positional = names
	}
}

// RecordedPositional is the positional names recorded on the frozen index idx is or reads through to.
func (idx *Index) RecordedPositional() (map[*Symbol]string, bool) {
	if idx != nil && !idx.frozen {
		idx = idx.base
	}
	if idx == nil || idx.positional == nil {
		return nil, false
	}
	return idx.positional, true
}

// Generation counts the writes the index has taken; a value read from it is
// current while Generation is unchanged.
func (idx *Index) Generation() uint64 { return idx.generation.get() }

// Base is the frozen index an overlay reads through to, nil for an index that
// stands alone. Two overlays over one base share its documents and symbols.
func (idx *Index) Base() *Index { return idx.base }

// NewOverlay returns an index holding everything base holds, whose own writes
// are its own: documents it adds, the re-exports their imports surface and the
// ones they invalidate are visible in it alone, and base is left untouched. It
// panics if base is not frozen, since an index cannot read through to a table
// still being written.
func NewOverlay(base *Index) *Index {
	if base == nil || !base.frozen {
		panic("symbols: NewOverlay needs a frozen base index")
	}
	if base.base != nil {
		panic("symbols: NewOverlay cannot stack over an overlay")
	}
	gen := &indexGeneration{}
	return &Index{
		base:          base,
		generation:    gen,
		members:       newMemberCache(),
		docRoots:      overLayer(base.docRoots, gen),
		docOfRoot:     overLayer(base.docOfRoot, gen),
		docKinds:      overLayer(base.docKinds, gen),
		gathered:      overLayer(base.gathered, gen),
		fqn:           overLayer(base.fqn, gen),
		contributions: overLayer(base.contributions, gen),
		wildcardMeta:  overLayer(base.wildcardMeta, gen),
		wildcardDocs:  overLayer(base.wildcardDocs, gen),
		reexported:    overLayer(base.reexported, gen),
		hidden:        overLayer(base.hidden, gen),
		reexportDocs:  overLayer(base.reexportDocs, gen),
		docReexports:  overLayer(base.docReexports, gen),
		declaredAt:    overLayer(base.declaredAt, gen),
		children:      overLayer(base.children, gen),
		bySegment:     overLayer(base.bySegment, gen),
		dirtyNS:       make(map[string]nsChange),
		lastTargets:   overLayer(base.lastTargets, gen),
		cyclic:        overLayer(base.cyclic, gen),
		nsOrder:       base.nsOrder,
		noted:         base.noted,
		readers:       base.readers,
		libraryDocs:   overLayer(base.libraryDocs, gen),
		librarySyms:   overLayer(base.librarySyms, gen),
		nsFilters:     overLayer(base.nsFilters, gen),
		filterDocs:    overLayer(base.filterDocs, gen),
	}
}

// mustBeWritable stops a write to a frozen index: the indexes built over it read
// its tables, so a change to one of them would be a change to all of them.
func (idx *Index) mustBeWritable(op string) {
	if idx.frozen {
		panic("symbols: " + op + " on a frozen index")
	}
}

// AddDocument builds the scope tree for root and records its symbols under
// their fully-qualified names. Re-adding the same document name first removes
// the document's previous contributions, so the index stays exact.
//
// The names the document's wildcard imports surface are added by
// ExpandWildcardImports, which the caller runs once the documents it wants
// indexed are in: adding a document cannot know whether the target of an import
// it states is still to come.
func (idx *Index) AddDocument(name string, root *ast.RootNamespace) {
	idx.addDocument(name, root, nil, source.KindOf(name), false)
}

// AddDocumentScope is AddDocument over a scope tree already built for root, so
// the index and its caller share one tree: a symbol found through either is the same.
func (idx *Index) AddDocumentScope(name string, root *ast.RootNamespace, rs *Scope) {
	idx.addDocument(name, root, rs, source.KindOf(name), false)
}

// AddDocumentScopeWithKind adds an existing scope tree and records its explicit language.
func (idx *Index) AddDocumentScopeWithKind(name string, root *ast.RootNamespace, rs *Scope, kind source.Kind) {
	idx.addDocument(name, root, rs, kind, true)
}

// AddDocumentWithKind builds the scope tree for root and records its explicit
// language, which is needed when the document name does not carry an extension.
func (idx *Index) AddDocumentWithKind(name string, root *ast.RootNamespace, kind source.Kind) {
	idx.addDocument(name, root, nil, kind, true)
}

func (idx *Index) addDocument(name string, root *ast.RootNamespace, rs *Scope, kind source.Kind, explicitKind bool) {
	idx.mustBeWritable("AddDocument")
	// The caller expands once the documents are in; nothing is read in between.
	idx.removeDocument(name, false)
	idx.changedDoc(name)
	if rs == nil {
		rs = Build(root)
	}
	SetDocName(rs, name)
	idx.docRoots.set(name, rs)
	if explicitKind {
		idx.docKinds.set(name, kind)
	}
	idx.docOfRoot.set(rs, name)
	idx.indexScope(name, rs, "")

	// Extract wildcard imports and filters from the root namespace itself
	// (root is not a symbol, so indexScope won't process its members)
	if wildcards := wildcardImportsIn(rs); len(wildcards) > 0 {
		idx.setWildcardImports("", name, wildcards)
	}
	idx.SetNamespaceFilters("", name, NamespaceFiltersIn(rs))
}

// AddRecordedDocument installs a document from its interface record: the
// tree-less scope tree BuildRecorded made, indexed as a parsed one is, and the
// relationships its record gathered from its body. The caller expands wildcard
// imports afterwards, as after AddDocument.
func (idx *Index) AddRecordedDocument(name string, kind source.Kind, rs *Scope, gathered *GatheredRelationships) {
	idx.addDocument(name, nil, rs, kind, true)
	if !gathered.Empty() {
		idx.gathered.set(name, gathered)
	}
}

// setWildcardImports records the wildcard imports doc states through the
// namespace registered under pkgFQN, and marks that namespace for expansion.
func (idx *Index) setWildcardImports(pkgFQN, doc string, imports []WildcardImport) {
	writableMap(idx.wildcardMeta, pkgFQN)[doc] = imports
	writableMap(idx.wildcardDocs, doc)[pkgFQN] = true
	idx.importSetChanged(pkgFQN)
}

// importSetChanged marks the namespace under pkgFQN for expansion because the imports
// stated through it changed. What its other imports name may have changed with them,
// so what an earlier expansion derived is dropped rather than added to.
func (idx *Index) importSetChanged(pkgFQN string) {
	if _, expanded := idx.lastTargets.get(pkgFQN); expanded {
		idx.purgeReexportsUnder(pkgFQN)
	}
	idx.lastTargets.del(pkgFQN)
	idx.changedNamespace(pkgFQN)
}

// ExpandWildcardImports adds re-exported symbols for every package with a
// wildcard import like `import ISQMechanics::*`, making the target's members
// visible through the importing package's FQN. Call it after the documents to
// index are in; AddDocument and AddRecords do not expand on their own, while
// RemoveDocument does, so the index a removal leaves is the one a fresh build
// over the remaining documents would produce.
//
// Imports chain — KerML imports Kernel::*, which imports Core::*, which imports
// Root::* — so a single pass would only propagate one level and its result
// would depend on the order the importing packages happened to be visited in.
// Passes therefore repeat until nothing new is re-exported, over the importers
// in name order, which makes the outcome independent of both map iteration
// order and of whether a document was parsed or restored from cache.
//
// A pass touches only the importers a change since the last expansion can
// reach: one whose imports changed, one whose import now resolves to a different
// namespace, and one importing a namespace whose members changed. Calling it
// when nothing changed costs one resolution of each import and registers
// nothing, so a caller that expands after every edit pays for the edit rather
// than for the workspace.
//
// An importer whose imports no longer support what it re-exported has those
// re-exports dropped before the pass derives again, since a re-export can be
// reached by more than one route and a cycle of imports would otherwise let one
// support itself. Dropping propagates: it takes members from a namespace, which
// is a change the importers of *that* namespace see on the next pass.
func (idx *Index) ExpandWildcardImports() {
	idx.mustBeWritable("ExpandWildcardImports")
	defer idx.settleSegments()
	// A route names the namespaces on a cycle with its holder, so the importers
	// whose cycle moved are derived again once the expansion has settled.
	for settles := 0; ; settles++ {
		idx.expandToFixpoint()
		if settles == expansionRounds || !idx.settleImportCycles() {
			return
		}
	}
}

// expandToFixpoint expands until no importer is left to bring up to date.
func (idx *Index) expandToFixpoint() {
	for round := 0; round < expansionRounds; round++ {
		if !idx.expandRound(false) {
			return
		}
	}
	// A change whose re-derivation keeps invalidating itself would not settle.
	// Deriving every importer from an empty re-export state is the computation a
	// fresh build performs: it only ever adds, so it settles.
	idx.purgeAllReexports()
	idx.leftToLookup, idx.boundAfresh = map[namedIn]bool{}, map[namedIn]string{}
	defer func() { idx.leftToLookup, idx.boundAfresh = nil, nil }()
	for idx.expandRound(true) {
	}
}

// expansionRounds bounds the incremental purge-and-derive rounds before
// expansion falls back to deriving every importer from scratch. Reaching it
// costs a full re-derivation and changes nothing about the result.
const expansionRounds = 16

// expandRound brings the importers a change can have reached up to date and
// reports whether it changed anything. With deriveOnly set it never drops a
// re-export, which is what a build from an empty re-export state needs.
func (idx *Index) expandRound(deriveOnly bool) bool {
	changed := idx.dirtyNS
	idx.dirtyNS = make(map[string]nsChange)
	purge, derive, now := idx.importersToRefresh(changed, deriveOnly)
	if len(purge) == 0 && len(derive) == 0 {
		return false
	}
	// Every purge lands before any derivation, so that an importer deriving from
	// another cannot copy re-exports that are about to be dropped.
	for _, pkgFQN := range purge {
		idx.purgeReexportsUnder(pkgFQN)
	}
	// An importer is derived against what its imports name now: derived against none,
	// an import led by an alias another one brought would name another target each round.
	for pkgFQN, targets := range now {
		idx.lastTargets.set(pkgFQN, targets)
	}
	for _, pkgFQN := range derive {
		idx.expandImporter(pkgFQN)
	}
	return true
}

// importersToRefresh splits the importers a change can have reached into the
// ones whose re-exports no longer follow from their imports, and the ones to
// derive — the former plus those importing a namespace that gained members. Both
// are in name order, so the outcome does not depend on map iteration order. now
// holds what the imports of a purged or never expanded importer resolve to.
func (idx *Index) importersToRefresh(changed map[string]nsChange, deriveOnly bool) (purge, derive []string, now map[string][]resolvedImport) {
	pkgFQNs := idx.wildcardMeta.keys()
	sort.Strings(pkgFQNs)
	// One reading serves every importer unless a recorder keeps what each reads.
	// Under an idle recorder it keeps only what no importer's own imports decide.
	perImporter := idx.reads != nil
	if !idx.readsKept() {
		idx.lookup = &targetLookup{leaving: map[string]bool{}}
		if !perImporter {
			idx.unnamed = map[namedIn]bool{}
		}
		defer func() { idx.unnamed, idx.lookup = nil, nil }()
	}

	library := idx.libraryTargetsHeld()
	now = map[string][]resolvedImport{}
	for _, pkgFQN := range pkgFQNs {
		named, held := library[pkgFQN]
		if !held {
			if perImporter && idx.lookup != nil {
				idx.lookup.forgetImporter()
			}
			named = idx.resolveImports(pkgFQN)
		}
		last, expanded := idx.lastTargets.get(pkgFQN)
		if !expanded {
			derive = append(derive, pkgFQN)
			now[pkgFQN] = named
			continue
		}
		// It is stale when an import names another namespace than it did, or when a
		// namespace it read members from — then or now — lost some.
		stale := !sameImports(last, named) ||
			lostMembers(changed, last) || lostMembers(changed, named) ||
			replacedRoot(changed, last) || replacedRoot(changed, named)
		if stale {
			if !deriveOnly {
				purge = append(purge, pkgFQN)
				now[pkgFQN] = named
			}
			derive = append(derive, pkgFQN)
			continue
		}
		for _, imp := range named {
			if imp.fqn != "" && changed[imp.fqn].gained {
				derive = append(derive, pkgFQN)
				break
			}
		}
	}
	return purge, derive, now
}

// statedImport is one wildcard import as declared: the document stating it, its
// unresolved target text, its declared visibility, and whether it is `import all`.
type statedImport struct {
	doc     string
	target  string
	private bool
	all     bool
	filter  ElementFilter
}

// resolvedImport is one wildcard import paired with the FQN its target resolves
// to ("" when the target is unknown or ambiguous).
type resolvedImport struct {
	doc     string
	fqn     string
	private bool
	all     bool
}

// imports returns every wildcard import stated through pkgFQN, over the
// documents in name order so the result does not depend on map iteration order.
func (idx *Index) imports(pkgFQN string) []statedImport {
	byDoc := idx.wildcardMeta.at(pkgFQN)
	docs := make([]string, 0, len(byDoc))
	for doc := range byDoc {
		docs = append(docs, doc)
	}
	sort.Strings(docs)

	var out []statedImport
	for _, doc := range docs {
		for _, imp := range byDoc[doc] {
			out = append(out, statedImport{doc: doc, target: imp.Target, private: imp.Private, all: imp.All, filter: imp.Filter})
		}
	}
	return out
}

// importsIn is imports, listed once per reading.
func (idx *Index) importsIn(pkgFQN string, look *targetLookup) []statedImport {
	stated, ok := look.imports[pkgFQN]
	if !ok {
		stated = idx.imports(pkgFQN)
		if look.imports == nil {
			look.imports = map[string][]statedImport{}
		}
		look.imports[pkgFQN] = stated
	}
	return stated
}

// resolveImports pairs each import stated through pkgFQN with the FQN its target
// resolves to against the index as it stands.
func (idx *Index) resolveImports(pkgFQN string) []resolvedImport {
	stated := idx.imports(pkgFQN)
	out := make([]resolvedImport, len(stated))
	look := idx.lookup
	if look == nil {
		look = &targetLookup{leaving: map[string]bool{}}
	}
	for i, imp := range stated {
		out[i] = resolvedImport{
			doc:     imp.doc,
			fqn:     idx.wildcardTarget(pkgFQN, imp.target, imp.all, look),
			private: imp.private,
			all:     imp.all,
		}
	}
	return out
}

// replacedRoot reports whether an import reads a namespace at or below a root namespace
// whose replacement of a library's changed, so what the import brings did too.
func replacedRoot(changed map[string]nsChange, imports []resolvedImport) bool {
	for _, imp := range imports {
		if root, _, _ := strings.Cut(imp.fqn, fqnSeparator); imp.fqn != "" && changed[root].replaced {
			return true
		}
	}
	return false
}

// lostMembers reports whether any namespace these imports name lost a member,
// or had one hidden again, since the last expansion. An unresolved import names
// none: "" is the document root, which no import reads from.
func lostMembers(changed map[string]nsChange, imports []resolvedImport) bool {
	for _, imp := range imports {
		if imp.fqn != "" && changed[imp.fqn].lost {
			return true
		}
	}
	return false
}

// sameImports reports whether two resolutions of a namespace's imports agree, so
// an expansion can tell that an import now names a different namespace, or none.
func sameImports(a, b []resolvedImport) bool {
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

// expansionReads is what an importer read since the import cycles were recorded.
type expansionReads struct {
	read []string
	// dropped is set once its re-exports were dropped, and anew when a re-export
	// may have gone by itself: what it reads is then listed from its re-exports.
	dropped, anew bool
}

// noteExpanded returns the record of what importer read since the cycles were
// recorded, which marks it to be recorded again.
func (idx *Index) noteExpanded(importer string) *expansionReads {
	if idx.expanded == nil {
		idx.expanded = make(map[string]*expansionReads)
	}
	reads := idx.expanded[importer]
	if reads == nil {
		reads = &expansionReads{}
		idx.expanded[importer] = reads
	}
	return reads
}

// expandImporter re-exports the visible members of every namespace pkgFQN's
// imports name, attributing each to the document whose import surfaced it.
//
// Each target is resolved as its import is reached, not up front: an import can
// name what an earlier one in the same namespace brought in, as P's
// `import Shared::*` names the P::Shared that its `import Outer::*` re-exported.
func (idx *Index) expandImporter(pkgFQN string) {
	stated := idx.imports(pkgFQN)
	cycle := idx.cyclic.at(pkgFQN)
	reads := idx.noteExpanded(pkgFQN)
	// A re-export changes what a reading answers, but not the imports a namespace states.
	names, imports := map[statedAt]*statedNames{}, map[string][]statedImport{pkgFQN: stated}
	var look *targetLookup
	for _, imp := range stated {
		// One reading serves the imports until a re-export moves what it read.
		if look == nil {
			look = &targetLookup{leaving: map[string]bool{}, stated: names, imports: imports, reads: newLookReads()}
		}
		idx.looking = look.reads
		targetFQN := idx.wildcardTarget(pkgFQN, imp.target, imp.all, look)
		idx.looking = nil
		if targetFQN == "" {
			continue // target not found or ambiguous
		}
		if targetFQN == pkgFQN {
			continue // the importing namespace is excluded from its own imports (KerML 8.3.2.4.6)
		}
		// The conditions this import adds: its own filter clause, and the `filter`
		// members of the namespace it imports into, which restrict that namespace's
		// imported memberships (KerML 8.2.4). They gate the re-export rather than
		// suppressing it, because whether a candidate satisfies them is a question
		// only the semantic model can answer.
		gate := nonZeroFilters(append([]ElementFilter{imp.filter}, idx.namespaceFiltersGating(pkgFQN, imp.doc)...))
		// One slice serves every claim this import makes: a claim never writes it.
		hop := []importHop{{from: targetFQN, private: imp.private, all: imp.all, filters: gate}}
		reads.read = append(reads.read, targetFQN)
		direct := []gateRoute{{filters: gate, via: viaOnCycle(cycle, nil, targetFQN, true)}}
		for _, child := range idx.importedChildren(targetFQN, imp.all) {
			// Extract child's primary name
			childName := MemberName(child)
			moved := idx.reexportGated(joinFQN(pkgFQN, childName), child, imp.doc, hop,
				idx.routesOnward(pkgFQN, cycle, direct, takenName{targetFQN, childName, child}, gate, imp.all)) &&
				look != nil && look.reads.read(joinFQN(pkgFQN, childName))

			// Also re-export under short name if different from primary name
			if child.HasShortName() && child.ShortName != childName {
				moved = (idx.reexportGated(joinFQN(pkgFQN, child.ShortName), child, imp.doc, hop,
					idx.routesOnward(pkgFQN, cycle, direct, takenName{targetFQN, child.ShortName, child}, gate, imp.all)) &&
					look != nil && look.reads.read(joinFQN(pkgFQN, child.ShortName))) || moved
			}
			if moved {
				look = nil
			}
		}
	}
	idx.lastTargets.set(pkgFQN, idx.resolveImports(pkgFQN))
}

// resolveWildcardTarget resolves a wildcard import target name to the
// fully-qualified name it names. Handles both absolute references
// (ISQMechanics) and references relative to the importing package (Systems
// within SysML). Returns "" if the target is unknown or ambiguous.
//
// The answer is the FQN the target was declared under, not the matched symbol's
// Name: a symbol built from a parsed document carries only its local name,
// while one restored from a cache record carries its fully-qualified one.
//
// A relative target is searched from the importing package outward through its
// enclosing packages before the global namespace, as KerML 8.2.3.5 resolves a
// name: KerML::Core's `import Root::*` names its sibling KerML::Root.
func (idx *Index) resolveWildcardTarget(pkgFQN, targetText string, all bool) string {
	return idx.wildcardTarget(pkgFQN, targetText, all, &targetLookup{leaving: map[string]bool{}})
}

// wildcardTarget is resolveWildcardTarget, keeping in leaving what leavesToLookup
// answers: one map serves every import read against the same index state.
func (idx *Index) wildcardTarget(pkgFQN, targetText string, all bool, look *targetLookup) string {
	stated := namedIn{pkgFQN, targetText}
	if idx.leftToLookup == nil {
		return idx.seekWildcardTarget(stated, all, look)
	}
	if idx.leftToLookup[stated] {
		return ""
	}
	// While every importer is derived afresh an import keeps the target it was bound
	// to: one that would move is left to name lookup, which lets the derivation settle.
	fqn := idx.seekWildcardTarget(stated, all, look)
	if bound := idx.boundAfresh[stated]; bound != "" && bound != fqn {
		idx.leftToLookup[stated] = true
		return ""
	}
	if fqn != "" {
		idx.boundAfresh[stated] = fqn
	}
	return fqn
}

// seekWildcardTarget resolves the target of the wildcard import stated against the
// index as it stands.
func (idx *Index) seekWildcardTarget(stated namedIn, all bool, look *targetLookup) string {
	first, rest, qualified := strings.Cut(stated.name, "::")
	seek := wildcardSeek{
		stated: stated, first: first, rest: rest, qualified: qualified, all: all, look: look,
		walk: lookupWalk{name: first, importer: stated.fqn, target: stated.name, seen: look.unseen(), look: look},
	}
	defer look.recycle(seek.walk.seen)
	for prefix := stated.fqn; prefix != ""; {
		if fqn, settled := idx.seekWildcardTargetIn(&seek, prefix); settled {
			return fqn
		}
		i := lastSeparator(prefix)
		if i < 0 {
			break
		}
		prefix = prefix[:i]
	}
	idx.noteUnnamed(&seek.walk)

	// Global namespace
	idx.readName(first)
	if fqn, ok := idx.wildcardTargetAt(first); ok {
		if !qualified {
			return fqn
		}
		return idx.memberTarget(fqn, rest, all, look)
	}

	// Target not found or ambiguous
	return ""
}

// wildcardSeek is one seekWildcardTarget: the import stated, its target's first
// segment and the rest, and the walk its reads are noted on.
type wildcardSeek struct {
	stated      namedIn
	first, rest string
	qualified   bool
	all         bool
	look        *targetLookup
	walk        lookupWalk
}

// leaveToLookup leaves the import stated to name lookup while importers are derived afresh.
func (idx *Index) leaveToLookup(stated namedIn) string {
	if idx.leftToLookup != nil {
		idx.leftToLookup[stated] = true
	}
	return ""
}

// boundBesideIn is boundBeside for the first segment of s read in prefix.
func (idx *Index) boundBesideIn(s *wildcardSeek, prefix string) (fqn string, found, known bool) {
	return idx.boundBeside(s.stated.fqn, s.stated.name, prefix, s.first, s.look)
}

// seekWildcardTargetIn reads the target's first segment in the namespace prefix.
// Unsettled, the segment is sought in the enclosing namespace.
func (idx *Index) seekWildcardTargetIn(s *wildcardSeek, prefix string) (fqn string, settled bool) {
	key := prefix + "::" + s.first
	idx.readName(prefix)
	idx.readName(key)
	// A member the namespace owns is found before any import of its name.
	owned := idx.declaresUnder(key)
	switch {
	case owned:
	case idx.mayInherit(prefix):
		// What the namespace inherits is the semantic model's to answer.
		return idx.leaveToLookup(s.stated), true
	case idx.namesByLookup(prefix, key, true, &s.walk):
		return idx.seekNamedByLookup(s, prefix)
	case idx.leavesToLookup(prefix, s.look):
		return idx.seekBesideLeft(s, prefix)
	}
	// The nearest namespace binding the first segment binds the target. Past a
	// segment a wildcard import brought, the rest is left to name lookup too.
	if fqn, ok := idx.wildcardTargetAt(key); ok {
		return idx.seekPastBound(s, prefix, key, fqn, owned)
	}
	return idx.seekAmongReexported(s, prefix, key)
}

// seekNamedByLookup binds the segment as name lookup reads it in prefix, when the index can tell.
func (idx *Index) seekNamedByLookup(s *wildcardSeek, prefix string) (string, bool) {
	fqn, found, known := idx.boundBesideIn(s, prefix)
	switch {
	case found && s.qualified:
		return idx.memberTarget(fqn, s.rest, s.all, s.look), true
	case found:
		return fqn, true
	case known:
		// Nothing bears it here, or what does hides each other: it is sought further out.
		return "", false
	}
	return idx.leaveToLookup(s.stated), true
}

// seekBesideLeft reads the segment in a namespace with an import left to name lookup, which binds no other
// import's first segment by itself: the segment is the one namespace name lookup reads there, when the index can tell.
func (idx *Index) seekBesideLeft(s *wildcardSeek, prefix string) (string, bool) {
	brings := idx.leftBrings(prefix, s.first, s.look)
	fqn, found, known := idx.boundBesideIn(s, prefix)
	switch {
	case found:
		if !brings {
			idx.noteUnnamed(&s.walk)
		}
		if s.qualified {
			fqn = idx.memberTarget(fqn, s.rest, s.all, s.look)
		}
	case known && !brings:
		// None or several bear it here: it is sought further out.
		return "", false
	}
	if fqn == "" {
		idx.leaveToLookup(s.stated)
	}
	return fqn, true
}

// seekPastBound answers the target whose first segment the namespace prefix binds to fqn.
func (idx *Index) seekPastBound(s *wildcardSeek, prefix, key, fqn string, owned bool) (string, bool) {
	// Whether a filtered import brings the segment is the semantic model's to
	// answer, so the target is left to name lookup.
	if !owned && idx.conditional(key) {
		return idx.leaveToLookup(s.stated), true
	}
	idx.noteUnnamed(&s.walk)
	switch {
	case !s.qualified:
		return fqn, true
	case owned:
		return idx.memberTarget(fqn, s.rest, s.all, s.look), true
	}
	// Past a segment a wildcard import brought, the rest is read as name lookup
	// reads the segment here, when the index can tell.
	fqn, found, known := idx.boundBesideIn(s, prefix)
	switch {
	case found:
		return idx.memberTarget(fqn, s.rest, s.all, s.look), true
	case !known:
		return "", true
	}
	return "", false
}

// seekAmongReexported answers, of several the namespace's wildcard imports brought
// under key, the one name lookup reads there.
func (idx *Index) seekAmongReexported(s *wildcardSeek, prefix, key string) (string, bool) {
	if len(idx.reexported.at(key)) <= 1 {
		return "", false
	}
	fqn, found, _ := idx.boundBesideIn(s, prefix)
	if !found {
		return "", false
	}
	idx.noteUnnamed(&s.walk)
	if s.qualified {
		fqn = idx.memberTarget(fqn, s.rest, s.all, s.look)
	}
	return fqn, true
}

// anyClaim reports whether fn holds for a claim among docs.
func anyClaim(docs map[string]*reexportClaim, fn func(*reexportClaim) bool) bool {
	for _, c := range docs {
		if fn(c) {
			return true
		}
	}
	return false
}

// unconditional reports whether a route of the claim carries no element-filter condition.
func (c *reexportClaim) unconditional() bool {
	return slices.ContainsFunc(c.routes, func(route gateRoute) bool {
		return !slices.ContainsFunc(route.filters, func(f ElementFilter) bool { return !f.IsZero() })
	})
}

// conditional reports whether every route to a re-export under key carries an
// element-filter condition, so that none makes it a member there unconditionally.
func (idx *Index) conditional(key string) bool {
	reexported := idx.reexported.at(key)
	for _, sym := range idx.fqn.at(key) {
		if !reexported.has(sym) {
			return false
		}
		for _, claim := range idx.reexportDocs.at(reexportKey{fqn: key, sym: sym}) {
			if claim.unconditional() {
				return false
			}
		}
	}
	return true
}

// leavesToLookup reports whether the namespace under fqn states a wildcard import
// left to name lookup (see leftBy), which may then bring any name.
func (idx *Index) leavesToLookup(fqn string, look *targetLookup) bool {
	leaving := look.leaving
	if left, done := leaving[fqn]; done {
		return left
	}
	leaving[fqn] = false
	// Many documents may state the same import: it is asked about once.
	asked := map[string]bool{}
	for _, imports := range idx.wildcardMeta.at(fqn) {
		for _, imp := range imports {
			if asked[imp.Target] {
				continue
			}
			asked[imp.Target] = true
			if idx.leftBy(fqn, imp.Target, look) {
				leaving[fqn] = true
				return true
			}
		}
	}
	return false
}

// leftBy reports whether a namespace on the way out from fqn binds the first segment
// of target, a wildcard import fqn states, by a named import or an alias, or may inherit it.
func (idx *Index) leftBy(fqn, target string, look *targetLookup) bool {
	stated := namedIn{fqn, target}
	if left, ok := look.left[stated]; ok {
		return left
	}
	outer := look.passed
	look.passed = 0
	left := idx.seekLeftBy(fqn, target, look)
	// An answer that passed over what is pending holds only while it is.
	if look.passed == 0 {
		if look.left == nil {
			look.left = map[namedIn]bool{}
		}
		look.left[stated] = left
	}
	look.passed |= outer
	return left
}

// seekLeftBy answers leftBy against the index as it stands.
func (idx *Index) seekLeftBy(fqn, target string, look *targetLookup) bool {
	first, _, _ := strings.Cut(target, "::")
	walk := lookupWalk{name: first, importer: fqn, target: target, seen: look.unseen(), look: look}
	defer look.recycle(walk.seen)
	for prefix := fqn; prefix != ""; {
		key := prefix + "::" + first
		idx.readName(prefix)
		idx.readName(key)
		if idx.declaresUnder(key) {
			break
		}
		if idx.mayInherit(prefix) || idx.namesByLookup(prefix, key, true, &walk) || (prefix != fqn && idx.leftBrings(prefix, first, look)) {
			return true
		}
		if _, ok := idx.wildcardTargetAt(key); ok {
			break
		}
		i := lastSeparator(prefix)
		if i < 0 {
			break
		}
		prefix = prefix[:i]
	}
	idx.noteUnnamed(&walk)
	return false
}

// memberTarget resolves path, the rest of a wildcard import's target, under fqn: to "" when
// a segment is not one member declared or re-exported there that the import sees (all: every one).
func (idx *Index) memberTarget(fqn, path string, all bool, look *targetLookup) string {
	for more := true; more && fqn != ""; {
		var name string
		name, path, more = strings.Cut(path, "::")
		key := fqn + "::" + name
		idx.readName(key)
		if idx.namesByLookup(fqn, key, all, &lookupWalk{name: name, look: look}) {
			// A named import or an alias binds the segment: to what name lookup reads there.
			members, known := idx.membersByLookup(fqn, name, all, nil, look)
			if !known || len(members) != 1 {
				return ""
			}
			fqn = members[0]
			continue
		}
		if fqn, _ = idx.wildcardTargetAt(key); !all && !idx.namedFromOutside(key) {
			return ""
		}
	}
	return fqn
}

// mayInherit reports whether a namespace declared under fqn is no package: it may
// inherit a member, which name lookup finds before what is owned further out (KerML 8.2.3.5.4).
func (idx *Index) mayInherit(fqn string) bool {
	imported := idx.reexported.at(fqn)
	return slices.ContainsFunc(idx.fqn.at(fqn), func(sym *Symbol) bool {
		return !imported.has(sym) && sym.Kind != SymbolPackage && sym.Kind != SymbolAlias
	})
}

// declaresUnder reports whether a member its namespace owns, not an alias or an
// import, is registered under key.
func (idx *Index) declaresUnder(key string) bool {
	imported := idx.reexported.at(key)
	for _, sym := range idx.fqn.at(key) {
		if !imported.has(sym) && sym.Kind != SymbolAlias {
			return true
		}
	}
	return false
}

// namedFromOutside reports whether key is named from outside its namespace: no
// private declaration bears it, nor only what a private import brought.
func (idx *Index) namedFromOutside(key string) bool {
	imported, hidden := idx.reexported.at(key), idx.hiddenAt(key)
	kept, owned := false, false
	replaced := idx.rootReplaced(key)
	for _, sym := range idx.fqn.at(key) {
		switch {
		case replaced && imported.has(sym) && idx.bundled(sym) && !idx.loadedClaim(key, sym):
			// What the replaced library alone brought there is not read, as for a wildcard target.
		case hidden.has(sym):
			kept = true
		case imported.has(sym):
		case !VisibleOutside(sym.Visibility):
			return false
		default:
			owned = true
		}
	}
	// A member the namespace owns is read before what an import brought under its name.
	return owned || !kept
}

// lookupWalk is one search for the namespaces binding name by an `import A::name;`
// or an alias, which only name lookup follows (KerML 8.2.3.5.4); seen bound it not.
type lookupWalk struct {
	name string
	seen map[string]bool
	// look is the reading the walk is part of.
	look *targetLookup
	// importer states the import being resolved as target: what that import
	// itself brought binds nothing for it (skipped).
	importer, target string
	skipped          bool
	// aliases keeps whether an alias called name is registered at all: 1 yes, -1 no.
	aliases int8
}

// statedNames is what the imports a namespace states may bind by themselves: the
// last segments of its named imports and of its recursive ones.
type statedNames struct {
	named, recursive map[string]bool
}

// statedNames reads the imports stated by the namespace under fqn, those visible
// outside it unless inside is set, once per reading: many documents may declare it.
func (idx *Index) statedNames(fqn string, inside bool, look *targetLookup) *statedNames {
	at := statedAt{fqn, inside}
	if stated, ok := look.stated[at]; ok {
		return stated
	}
	stated := &statedNames{}
	reexported := idx.reexported.at(fqn)
	for _, sym := range idx.fqn.at(fqn) {
		if sym.Scope == nil || reexported.has(sym) {
			continue
		}
		for _, imp := range sym.Scope.Imports() {
			if (!inside && !VisibleOutside(imp.Visibility)) || imp.Imported == nil || len(imp.Imported.Parts) == 0 {
				continue
			}
			last := imp.Imported.Parts[len(imp.Imported.Parts)-1].Text
			switch {
			case imp.IsRecursive:
				if stated.recursive == nil {
					stated.recursive = map[string]bool{}
				}
				stated.recursive[last] = true
			case imp.Kind == ast.ImportMembership:
				if stated.named == nil {
					stated.named = map[string]bool{}
				}
				stated.named[last] = true
			}
		}
	}
	if look.stated == nil {
		look.stated = map[statedAt]*statedNames{}
	}
	look.stated[at] = stated
	return stated
}

// mayBind reports whether an import among stated may bind name by itself (see mayName),
// answered once per reading.
func (idx *Index) mayBind(stated *statedNames, name string, look *targetLookup) bool {
	if stated.named[name] {
		return true
	}
	if len(stated.named) == 0 && len(stated.recursive) == 0 {
		return false
	}
	at := bindingOf{stated, name}
	if binds, ok := look.binds[at]; ok {
		return binds
	}
	binds := idx.reachedBelow(stated, name, look) || idx.namedByShort(stated, name)
	if look.binds == nil {
		look.binds = map[bindingOf]bool{}
	}
	look.binds[at] = binds
	return binds
}

// reachedBelow reports whether a recursive import among stated may reach an element
// called name: namedUnder of one of them, read for all of them at once.
func (idx *Index) reachedBelow(stated *statedNames, name string, look *targetLookup) bool {
	if len(stated.recursive) == 0 {
		return false
	}
	renames, ok := look.renames[stated]
	if !ok {
		for last := range stated.recursive {
			if renames = idx.renamed(last); renames {
				break
			}
		}
		if look.renames == nil {
			look.renames = map[*statedNames]bool{}
		}
		look.renames[stated] = renames
	}
	if renames {
		return true
	}
	idx.readSegment(name)
	above := func(member string) bool {
		// Every run of segments short of the last is a namespace the member lies below.
		var seps [8]int
		at := seps[:0]
		for i := 0; i+1 < len(member); i++ {
			if member[i] == ':' && member[i+1] == ':' {
				at = append(at, i)
			}
		}
		for i := -1; i < len(at); i++ {
			from := 0
			if i >= 0 {
				from = at[i] + 2
			}
			for _, to := range at[i+1:] {
				if to > from && stated.recursive[member[from:to]] {
					return true
				}
			}
		}
		return false
	}
	return idx.anySegmentName(name, above)
}

// namedByShort reports whether a named import among stated may bind name as the second
// name of the element it is written for.
func (idx *Index) namedByShort(stated *statedNames, name string) bool {
	if len(stated.named) == 0 {
		return false
	}
	idx.readSegmentFor(name, alternateName)
	short := func(fqn string) bool {
		return slices.ContainsFunc(idx.fqn.at(fqn), func(sym *Symbol) bool {
			_, ok := shortNamed(sym)
			return ok
		})
	}
	// bySegment omits root-level names.
	if !idx.anySegmentName(name, short) && !short(name) {
		return false
	}
	for last := range stated.named {
		if idx.namedBoth(last, name) {
			return true
		}
	}
	return false
}

// aliased reports whether some namespace may hold an alias called walk.name.
func (walk *lookupWalk) aliased(idx *Index) bool {
	if walk.aliases == 0 {
		walk.aliases = -1
		idx.readSegmentFor(walk.name, alternateName)
		if idx.anySegmentName(walk.name, func(fqn string) bool {
			return slices.ContainsFunc(idx.fqn.at(fqn), func(sym *Symbol) bool { return sym.Kind == SymbolAlias })
		}) {
			walk.aliases = 1
		}
	}
	return walk.aliases > 0
}

// readTarget is a namespace the imports stated through another as target resolved to.
type readTarget struct {
	fqn, target string
	private     bool
}

// readTargets lists the namespaces the wildcard imports stated through the one under
// fqn resolved to when it was last expanded, each once for the target stating it.
func (idx *Index) readTargets(fqn string, look *targetLookup) []readTarget {
	if targets, ok := look.resolved[fqn]; ok {
		return targets
	}
	var targets []readTarget
	resolved := idx.lastTargets.at(fqn)
	if len(resolved) != 0 {
		stated, listed := idx.importsIn(fqn, look), map[readTarget]bool{}
		for i, imp := range resolved {
			if imp.fqn == "" {
				continue
			}
			one := readTarget{fqn: imp.fqn, private: imp.private}
			if i < len(stated) {
				one.target = stated[i].target
			}
			if !listed[one] {
				listed[one] = true
				targets = append(targets, one)
			}
		}
	}
	if look.resolved == nil {
		look.resolved = map[string][]readTarget{}
	}
	look.resolved[fqn] = targets
	return targets
}

// namedIn is a name sought in the namespace declared under fqn.
type namedIn struct{ fqn, name string }

// namesByLookup reports whether the namespace under fqn, where key is its member
// walk.name, binds that name for name lookup only: from inside, or through a wildcard import.
// An empty key stands for a member that is no alias.
func (idx *Index) namesByLookup(fqn, key string, inside bool, walk *lookupWalk) bool {
	if !inside && (walk.seen[fqn] || idx.unnamed[namedIn{fqn, walk.name}]) {
		return false
	}
	if walk.seen == nil {
		walk.seen = map[string]bool{}
	}
	walk.seen[fqn] = true
	idx.readName(fqn)
	if idx.mayBind(idx.statedNames(fqn, inside, walk.look), walk.name, walk.look) {
		return true
	}
	if key != "" {
		idx.readName(key)
		reexported := idx.reexported.at(key)
		for _, sym := range idx.fqn.at(key) {
			if sym.Kind == SymbolAlias && !reexported.has(sym) && (inside || VisibleOutside(sym.Visibility)) {
				return true
			}
		}
	}
	own := inside && fqn == walk.importer
	for _, imp := range idx.readTargets(fqn, walk.look) {
		if (!inside && imp.private) || walk.seen[imp.fqn] || idx.unnamed[namedIn{imp.fqn, walk.name}] {
			continue
		}
		// What the import being resolved itself brought binds nothing for it.
		if own && imp.target == walk.target {
			walk.skipped = true
			continue
		}
		member := ""
		if walk.aliased(idx) {
			member = imp.fqn + "::" + walk.name
		}
		if idx.namesByLookup(imp.fqn, member, false, walk) {
			return true
		}
	}
	return false
}

// noteUnnamed keeps, while unnamed is collected, that no namespace walk saw binds its name.
func (idx *Index) noteUnnamed(walk *lookupWalk) {
	if idx.unnamed == nil {
		return
	}
	for fqn := range walk.seen {
		if walk.skipped && fqn == walk.importer {
			continue
		}
		idx.unnamed[namedIn{fqn, walk.name}] = true
	}
}

// wildcardTargetAt reports the FQN a wildcard import reads its members from
// when key names exactly one namespace, and whether it does.
//
// A namespace declared under key holds its members there, and shadows anything
// a wildcard import also re-exported under that name (SI::min is SI's minute).
// Either way the answer is the FQN the symbol was declared under, the only key
// its members are registered under: neither a re-export nor the short-name entry
// of `package <USCU> USCustomaryUnits` copies its subtree.
func (idx *Index) wildcardTargetAt(key string) (string, bool) {
	imported := idx.reexported.at(key)
	owned, reexports := 0, 0
	var soleOwned, soleImported *Symbol
	// A library's namespace under a root a loaded declaration replaces is not read, as for a reference:
	// the root key names, by a short name too, or the one the namespace is declared under.
	replaced := idx.rootReplaced(key)
	for _, sym := range idx.fqn.at(key) {
		if declared, ok := idx.declaredAt.get(sym); idx.bundled(sym) && ((replaced && !imported.has(sym)) || (ok && idx.rootReplaced(declared))) {
			continue
		}
		if imported.has(sym) {
			// One a loaded document brought under the replaced root is that root's to pass on.
			if replaced && idx.bundled(sym) && !idx.loadedClaim(key, sym) {
				continue
			}
			reexports++
			soleImported = sym
			continue
		}
		owned++
		soleOwned = sym
	}
	switch {
	case owned == 1:
		if declared, ok := idx.declaredAt.get(soleOwned); ok {
			return declared, true
		}
		return key, true
	case owned == 0 && reexports == 1:
		declared, ok := idx.declaredAt.get(soleImported)
		return declared, ok
	default:
		return "", false // unknown, or ambiguous between namespaces
	}
}

// register records sym under fqn, linking fqn to its parent namespace — the
// document root "" included, so a file-level import's re-exports can be dropped.
func (idx *Index) register(fqn string, sym *Symbol) {
	idx.link(fqn, sym)
	parent, _ := splitFQN(fqn)
	idx.markGained(parent)
	idx.markReplaced(fqn, sym)
}

// link is register without noting the change to the parent namespace, for a
// caller that records it itself. Over a frozen library the symbols under a name
// are kept in declaration order; the library itself keeps the order its
// snapshot pins.
func (idx *Index) link(fqn string, sym *Symbol) {
	idx.noteBefore(fqn)
	if idx.base != nil {
		insertSymbol(idx.fqn, fqn, sym)
	} else {
		appendSlice(idx.fqn, fqn, sym)
	}
	idx.changedName(fqn)
	parent, last := splitFQN(fqn)
	insertSorted(idx.children, parent, fqn)
	if parent != "" {
		if idx.pendingSegments == nil {
			idx.pendingSegments = map[string][]string{}
		}
		idx.pendingSegments[last] = append(idx.pendingSegments[last], fqn)
	}
}

// settleSegments merges the names registered since the last call into
// bySegment, each segment's in one pass over its sorted names: at the end of
// an expansion, so a batch of documents costs each segment once, and before
// any read or removal of a segment's names. A settled index is left untouched,
// so concurrent readers of one share it without writing.
func (idx *Index) settleSegments() {
	if idx.pendingSegments == nil {
		return
	}
	for last, names := range idx.pendingSegments {
		have := idx.bySegment.at(last)
		if merged := mergeSorted(have, names); len(merged) != len(have) {
			idx.bySegment.set(last, merged)
		}
	}
	idx.pendingSegments = nil
}

// segmentNames is the sorted qualified names ending in the segment name, with
// every registration so far merged in.
func (idx *Index) segmentNames(name string) []string {
	idx.settleSegments()
	return idx.bySegment.at(name)
}

// anySegmentName reports whether fn holds for a qualified name ending in the segment
// name, without merging in the registrations still pending.
func (idx *Index) anySegmentName(name string, fn func(string) bool) bool {
	return slices.ContainsFunc(idx.bySegment.at(name), fn) || slices.ContainsFunc(idx.pendingSegments[name], fn)
}

// unregister drops fqn once no symbol is registered under it.
func (idx *Index) unregister(fqn string) {
	parent, _ := splitFQN(fqn)
	if _, ok := idx.children.get(parent); !ok {
		return
	}
	if kids := removeSorted(idx.children, parent, fqn); len(kids) == 0 {
		idx.children.del(parent)
	}
}

// unregisterSegment forgets fqn under its last name segment, once nothing is
// registered under it.
func (idx *Index) unregisterSegment(fqn string) {
	parent, last := splitFQN(fqn)
	if parent == "" {
		return
	}
	idx.settleSegments()
	if _, ok := idx.bySegment.get(last); !ok {
		return
	}
	if names := removeSorted(idx.bySegment, last, fqn); len(names) == 0 {
		idx.bySegment.del(last)
	}
}

// deregister drops sym from the symbols registered under fqn, forgetting fqn
// entirely once it names nothing. It leaves declaredAt alone: only the symbol's
// own declaration owns that entry.
func (idx *Index) deregister(fqn string, sym *Symbol) {
	idx.noteBefore(fqn)
	idx.changedName(fqn)
	syms := writableSlice(idx.fqn, fqn)
	for i, s := range syms {
		if s == sym {
			syms = append(syms[:i], syms[i+1:]...)
			break
		}
	}
	if len(syms) == 0 {
		idx.fqn.del(fqn)
		idx.reexported.del(fqn)
		idx.hidden.del(fqn)
		idx.unregister(fqn)
		idx.unregisterSegment(fqn)
	} else {
		idx.fqn.set(fqn, syms)
		clearMark(idx.reexported, fqn, sym)
		clearMark(idx.hidden, fqn, sym)
	}
	parent, _ := splitFQN(fqn)
	idx.markLost(parent)
	idx.markReplaced(fqn, sym)
}

// markGained and markLost record how a namespace's direct members changed, which
// is what the next expansion reads to find the importers a change reached.
func (idx *Index) markGained(ns string) {
	change := idx.dirtyNS[ns]
	change.gained = true
	idx.dirtyNS[ns] = change
}

func (idx *Index) markLost(ns string) {
	change := idx.dirtyNS[ns]
	change.lost = true
	idx.dirtyNS[ns] = change
}

// splitFQN separates fqn into its owning namespace and the name within it.
func splitFQN(fqn string) (parent, name string) {
	i := lastSeparator(fqn)
	if i < 0 {
		return "", fqn
	}
	return fqn[:i], fqn[i+2:]
}

// lastSeparator returns the index of the last "::" in fqn, or -1. It is on the
// path of every re-export, where strings.LastIndex's general search costs.
func lastSeparator(fqn string) int {
	for i := len(fqn) - 2; i >= 0; i-- {
		if fqn[i] == ':' && fqn[i+1] == ':' {
			return i
		}
	}
	return -1
}

func (idx *Index) hasFQN(fqn string, sym *Symbol) bool {
	for _, s := range idx.fqn.at(fqn) {
		if s == sym {
			return true
		}
	}
	return false
}

// RemoveDocument drops all of the named document's contributions from the
// global index and forgets its root scope: the names it declared, the wildcard
// imports it stated, and the re-exports those imports surfaced. A re-export a
// surviving document also surfaces stays, as does the declaredAt entry a
// surviving declaration owns.
//
// Removal re-expands what it invalidated before returning, so the index it
// leaves is the one a fresh build over the remaining documents produces — a
// caller does not have to know that removing a document can break a chain of
// imports (A imports B imports C) or make an ambiguous import target resolvable.
// Unknown names are a no-op.
//
// An index built over a frozen base may remove one of the base's documents too:
// the removal is recorded in the overlay, which stops answering for what the
// document contributed while the base keeps it for every other index over it.
func (idx *Index) RemoveDocument(name string) {
	idx.removeDocument(name, true)
}

// removeDocument is RemoveDocument, re-expanding only when asked: a replacement
// takes the old document out and expands once the new one is in.
func (idx *Index) removeDocument(name string, expand bool) {
	idx.mustBeWritable("RemoveDocument")
	if !idx.knows(name) {
		return
	}
	idx.changedDoc(name)

	library := idx.libraryDocs.at(name).Tier.Library()
	for _, e := range idx.contributions.at(name) {
		if idx.declaredAt.at(e.sym) == e.fqn {
			idx.declaredAt.del(e.sym)
			if library {
				idx.librarySyms.del(e.sym)
			}
		}
		idx.deregister(e.fqn, e.sym)
	}
	idx.libraryDocs.del(name)
	idx.docKinds.del(name)
	idx.gathered.del(name)
	idx.contributions.del(name)
	if root, ok := idx.docRoots.get(name); ok {
		idx.docOfRoot.del(root)
	}
	idx.docRoots.del(name)

	for pkgFQN := range idx.wildcardDocs.at(name) {
		byDoc := writableMap(idx.wildcardMeta, pkgFQN)
		delete(byDoc, name)
		if len(byDoc) == 0 {
			idx.wildcardMeta.del(pkgFQN)
		}
		idx.importSetChanged(pkgFQN)
		idx.noteExpanded(pkgFQN).anew = true
	}
	idx.wildcardDocs.del(name)

	for key := range idx.docReexports.at(name) {
		idx.dropClaim(key, name)
	}
	idx.docReexports.del(name)
	idx.dropNamespaceFilters(name)

	if expand {
		idx.ExpandWildcardImports()
	}
}

// MarkLibrary records that the named document holds bundled library content,
// not the workspace's own, of no stated tier. Call it after the document is
// added: adding a document removes its previous contributions, and the mark
// with them. Only what the document declares is marked, not the names it
// re-exports.
func (idx *Index) MarkLibrary(name string) {
	idx.MarkLibraryTier(name, TierLibrary)
}

// MarkLibraryTier records that the named document holds bundled library content
// of the given tier and unstated text; TierNone unmarks it. See MarkLibrary for
// when to call it.
func (idx *Index) MarkLibraryTier(name string, tier LibraryTier) {
	idx.MarkLibraryDocument(name, LibraryDocument{Tier: tier})
}

// MarkLibraryDocument records that the named document holds the described
// bundled library content; a document of TierNone is unmarked. See MarkLibrary
// for when to call it.
func (idx *Index) MarkLibraryDocument(name string, doc LibraryDocument) {
	idx.mustBeWritable("MarkLibraryDocument")
	idx.changedDoc(name)
	if doc.Tier == TierNone {
		idx.libraryDocs.del(name)
	} else {
		idx.libraryDocs.set(name, doc)
	}
	for _, e := range idx.contributions.at(name) {
		if idx.declaredAt.at(e.sym) != e.fqn {
			continue
		}
		if doc.Tier == TierNone {
			idx.librarySyms.del(e.sym)
		} else {
			idx.librarySyms.set(e.sym, doc.Tier)
		}
	}
}

// LibraryIdentity digests the library content the index holds — every library
// document's language, tier and text, whatever name holds it — so two indexes that
// agree on it declare the same library. It is unknown while a library document
// states no text digest.
func (idx *Index) LibraryIdentity() (string, bool) {
	if !idx.frozen && (!idx.libraryIdentity.taken || idx.libraryIdentity.gen != idx.generation.get()) {
		idx.takeLibraryIdentity()
	}
	return idx.libraryIdentity.value, idx.libraryIdentity.known
}

// libraryIdentityMemo is LibraryIdentity as of the index generation it was taken at.
type libraryIdentityMemo struct {
	taken bool
	gen   uint64
	value string
	known bool
}

func (idx *Index) takeLibraryIdentity() {
	docs := make(map[string]LibraryDocument)
	for _, name := range idx.libraryDocs.keys() {
		docs[name] = idx.libraryDocs.at(name)
	}
	idx.libraryIdentity.value, idx.libraryIdentity.known = libraryIdentityOf(docs, idx.DocumentKind)
	idx.libraryIdentity.gen = idx.generation.get()
	idx.libraryIdentity.taken = true
}

// HasLibrary reports whether the index holds any bundled library document.
func (idx *Index) HasLibrary() bool {
	return len(idx.libraryDocs.keys()) > 0
}

// Library reports whether sym is declared by bundled library content.
func (idx *Index) Library(sym *Symbol) bool {
	return idx.LibraryTier(sym).Library()
}

// LibraryTier reports the tier of the bundled library content that declares
// sym, TierNone for a symbol the workspace declares.
func (idx *Index) LibraryTier(sym *Symbol) LibraryTier {
	if sym == nil {
		return TierNone
	}
	if tier := idx.librarySyms.at(sym); tier != TierNone || sym.Named() {
		return tier
	}
	// An unnamed member contributes no name, so its tier is its document's.
	return idx.libraryDocs.at(sym.DocName).Tier
}

// DocumentLibraryTier reports the tier the named document was marked with,
// TierNone for a workspace document.
func (idx *Index) DocumentLibraryTier(name string) LibraryTier {
	return idx.libraryDocs.at(name).Tier
}

// LibraryDocumentOf reports what the named document was marked as holding, a
// LibraryDocument of TierNone for a workspace document.
func (idx *Index) LibraryDocumentOf(name string) LibraryDocument {
	return idx.libraryDocs.at(name)
}

// LibraryDocumentByDigest finds the bundled library document whose text has
// the given digest (see TextDigest): the document a byte-identical text is.
func (idx *Index) LibraryDocumentByDigest(digest string) (string, LibraryDocument, bool) {
	if digest == "" {
		return "", LibraryDocument{}, false
	}
	for _, name := range idx.libraryDocs.keys() {
		if doc := idx.libraryDocs.at(name); doc.Digest == digest {
			return name, doc, true
		}
	}
	return "", LibraryDocument{}, false
}

// IsLibraryDocument reports whether the named document holds bundled library
// content (see MarkLibrary).
func (idx *Index) IsLibraryDocument(name string) bool {
	return idx.DocumentLibraryTier(name).Library()
}

// knows reports whether the index holds anything for the named document.
func (idx *Index) knows(name string) bool {
	if _, ok := idx.contributions.get(name); ok {
		return true
	}
	if _, ok := idx.docRoots.get(name); ok {
		return true
	}
	if _, ok := idx.docReexports.get(name); ok {
		return true
	}
	return len(idx.wildcardDocs.at(name)) != 0 || len(idx.filterDocs.at(name)) != 0
}

// purgeAllReexports drops every re-export in the index, leaving the names the
// documents declare.
func (idx *Index) purgeAllReexports() {
	for _, key := range idx.reexportDocs.keys() {
		idx.purgeReexport(key)
	}
	for _, importer := range idx.lastTargets.keys() {
		idx.noteExpanded(importer).anew = true
	}
	idx.lastTargets.clear()
}

// purgeReexportsUnder drops every re-export registered directly under pkgFQN,
// whichever documents claim it. What the surviving documents' imports still
// support is re-derived by the following expansion.
func (idx *Index) purgeReexportsUnder(pkgFQN string) {
	reads := idx.noteExpanded(pkgFQN)
	reads.read, reads.dropped = nil, true
	for _, fqn := range idx.childKeys(pkgFQN) {
		for _, sym := range idx.reexportedAt(fqn) {
			idx.purgeReexport(reexportKey{fqn: fqn, sym: sym})
		}
	}
}

// reexportedAt returns the symbols a wildcard import surfaced under fqn. The
// copy lets callers deregister while they iterate.
func (idx *Index) reexportedAt(fqn string) []*Symbol {
	return slices.Clone(idx.reexported.at(fqn))
}

// viaOnCycle keeps of via, and of source when the name was held privately there,
// the namespaces on cycle: only those can be read again from the importer.
func viaOnCycle(cycle, via []string, source string, held bool) []string {
	if len(cycle) == 0 {
		return nil
	}
	var kept []string
	for _, ns := range via {
		if _, on := slices.BinarySearch(cycle, ns); on {
			kept = append(kept, ns)
		}
	}
	if _, on := slices.BinarySearch(cycle, source); held && on {
		kept = append(kept, source)
	}
	return kept
}

// takenName is a symbol an import takes: the namespace it is taken from and the name it has there.
type takenName struct {
	source, name string
	sym          *Symbol
}

// routesOnward returns the routes by which an import into importer, gated by
// gate, takes sourceFQN::name: its own, or each route that surfaced it continued.
func (idx *Index) routesOnward(importer string, cycle []string, direct []gateRoute, taken takenName, gate []ElementFilter, all bool) []gateRoute {
	sourceFQN, name, sym := taken.source, taken.name, taken.sym
	if idx.declaredExactly(sym, sourceFQN, name) {
		return direct // declared there, never borrowed into it
	}
	claims := idx.reexportDocs.at(reexportKey{fqn: joinFQN(sourceFQN, name), sym: sym})
	if len(claims) == 0 {
		return direct
	}
	// A library's imports into a root namespace a loaded declaration replaces are not followed.
	if idx.rootReplaced(sourceFQN) {
		claims = maps.Clone(claims)
		maps.DeleteFunc(claims, func(doc string, _ *reexportClaim) bool { return !idx.loadedDocument(doc) })
	}
	// The importing namespace is outside the one it imports from, so only that
	// one's public routes reach it, unless it is an `import all`.
	var out []gateRoute
	onward := func(routes []gateRoute) {
		for _, route := range routes {
			// A route that came through importer does not continue into it:
			// importer is excluded while its imports are read (KerML 8.3.2.4.5).
			if (route.private && !all) || slices.Contains(route.via, importer) {
				continue
			}
			filters := route.filters
			if len(gate) > 0 {
				filters = addFilters(filters, gate)
			}
			out = append(out, gateRoute{filters: filters, via: viaOnCycle(cycle, route.via, sourceFQN, route.private)})
		}
	}
	if len(claims) == 1 {
		for _, claim := range claims {
			if len(gate) == 0 && passesOnUnchanged(claim.routes) {
				return claim.routes // shared, as a claim's routes are never written
			}
			onward(claim.routes)
		}
		return out
	}
	for _, claimant := range sortedKeys(claims) {
		onward(claims[claimant].routes)
	}
	return out
}

// passesOnUnchanged reports whether every route is public and came through no
// namespace, so that an unfiltered import continues each exactly as it is.
func passesOnUnchanged(routes []gateRoute) bool {
	for _, route := range routes {
		if route.private || len(route.via) > 0 {
			return false
		}
	}
	return true
}

// sortedKeys lists the keys of m in order.
func sortedKeys[V any](m map[string]V) []string {
	if len(m) == 1 {
		for key := range m {
			return []string{key}
		}
	}
	return slices.Sorted(maps.Keys(m))
}

// declaredExactly reports whether sym's declaration registered it as
// prefix::name, in which case no re-export claim exists under that key.
func (idx *Index) declaredExactly(sym *Symbol, prefix, name string) bool {
	declared, ok := idx.declaredAt.get(sym)
	if !ok {
		return false
	}
	if prefix == "" {
		return declared == name
	}
	return len(declared) == len(prefix)+2+len(name) &&
		declared[:len(prefix)] == prefix &&
		declared[len(prefix):len(prefix)+2] == "::" &&
		declared[len(prefix)+2:] == name
}

// addFilters composes two routes' conditions, dropping one the route already
// carries: conditions apply conjunctively, so repeating one adds nothing — and a
// cycle of filtered imports would otherwise compose forever.
func addFilters(route, add []ElementFilter) []ElementFilter {
	out := append([]ElementFilter{}, route...)
	for _, f := range add {
		if !hasFilter(out, f) {
			out = append(out, f)
		}
	}
	return out
}

// hasFilter reports whether a route already carries the condition f.
func hasFilter(route []ElementFilter, f ElementFilter) bool {
	for _, have := range route {
		if have.Same(f) {
			return true
		}
	}
	return false
}

// filtersSubsume reports whether a route conditioned by a admits everything one
// conditioned by b does, which holds when a's conditions are a subset of b's.
func filtersSubsume(a, b []ElementFilter) bool {
	for _, f := range a {
		if !hasFilter(b, f) {
			return false
		}
	}
	return true
}

// viaWithin reports whether every namespace route a came through is one b came
// through too, so that a continues wherever b does.
func viaWithin(a, b []string) bool {
	for _, ns := range a {
		if !slices.Contains(b, ns) {
			return false
		}
	}
	return true
}

// reexportGated is reexport, additionally recording the element-filter
// conditions the routes that surfaced the name impose on it. Routes accumulate:
// a name is a member of the importing namespace when any one of them admits it,
// so an unfiltered import re-exports it whatever another route filters out. It
// reports whether what a target lookup reads of the name moved (see claimReexport).
func (idx *Index) reexportGated(fqn string, sym *Symbol, doc string, hop []importHop, gates []gateRoute) (read bool) {
	if len(gates) == 0 {
		return false // no route reaches the importing namespace
	}
	if !idx.reexport(fqn, sym) {
		return false // the namespace declares it; nothing was borrowed
	}
	widened, read := idx.claimReexport(reexportKey{fqn: fqn, sym: sym}, doc, hop, gates)
	if widened {
		idx.changedName(fqn)
	}
	// A namespace importing this one onward copied the narrower routes, so a
	// widened claim has to reach it too (see routesOnward).
	if parent, _ := splitFQN(fqn); widened && parent != "" {
		idx.markGained(parent)
	}
	return read
}

// record adds a route to the claim, unless one of the same visibility already
// admits at least as much — an unconditional route makes the conditional ones
// beside it redundant, and re-expanding an importer records nothing new. Keeping
// only the routes no other subsumes also bounds the set, which is what lets a
// cycle of filtered imports settle. It reports whether the claim now admits more
// than it did. The routes are replaced, not written in place: a claim installed
// in the index may share them (see claimReexport).
func (c *reexportClaim) record(route gateRoute) bool {
	for _, have := range c.routes {
		if have.private == route.private && filtersSubsume(have.filters, route.filters) && viaWithin(have.via, route.via) {
			return false
		}
	}
	kept := make([]gateRoute, 0, len(c.routes)+1)
	for _, have := range c.routes {
		if have.private != route.private || !filtersSubsume(route.filters, have.filters) || !viaWithin(route.via, have.via) {
			kept = append(kept, have)
		}
	}
	c.routes = append(kept, route)
	return true
}

// ReexportGates returns the element-filter conditions the name fqn is subject to
// when it reaches a lookup as sym, one entry per route that surfaced it: the
// conditions of the import that surfaced it along that route plus the importing
// namespace's own `filter` members. A name a namespace declares itself has no
// route and so no conditions.
//
// The resolver reads them and evaluates them against its semantic model, and
// admits the element when any route's conditions all hold: a candidate every
// route rejects is not a member of the namespace it appears under, so no route
// to it resolves (KerML 8.2.4).
// A private import's route only answers a lookup made from within the importing
// namespace, which from names ("" for one made from anywhere else).
func (idx *Index) ReexportGates(doc, fqn string, sym *Symbol, from string) [][]ElementFilter {
	idx.readName(fqn)
	claims := idx.reexportDocs.at(reexportKey{fqn: fqn, sym: sym})
	parent, _ := splitFQN(fqn)
	if parent == "" {
		// Each document owns its root namespace alone, so only the routes of the
		// document looking the name up gate it — and they are its own.
		return claims[doc].gateRoutes(true)
	}
	inside := withinNamespace(from, parent)
	if len(claims) == 1 {
		for _, claim := range claims {
			return claim.gateRoutes(inside)
		}
	}
	var out [][]ElementFilter
	for _, claim := range claims {
		out = append(out, claim.gateRoutes(inside)...)
	}
	return out
}

// EachReexportGate visits the routes of ReexportGates through no namespace in
// excluded (KerML 8.3.2.4.5) until visit accepts one, reporting both outcomes.
func (idx *Index) EachReexportGate(doc, fqn string, sym *Symbol, from string, excluded []string, visit func(filters []ElementFilter) bool) (routed, accepted bool) {
	idx.readName(fqn)
	claims := idx.reexportDocs.at(reexportKey{fqn: fqn, sym: sym})
	parent, name := splitFQN(fqn)
	inside := parent == "" || withinNamespace(from, parent)
	if parent == "" {
		// Each document owns its root namespace alone (see ReexportGates).
		claims = map[string]*reexportClaim{doc: claims[doc]}
	}
	if idx.mayReach(parent, excluded) {
		for _, claim := range claims {
			routed = routed || claim.routed(inside)
		}
		if !routed {
			return false, false
		}
		walk := routeWalk{idx: idx, name: name, sym: sym, excluded: excluded, path: []string{parent}}
		routes, spread := walk.spread(claims, inside)
		if !spread {
			routes = walk.through(claims, inside)
		}
		for _, filters := range routes {
			if visit(filters) {
				return true, true
			}
		}
		return true, false
	}
	for _, claim := range claims {
		r, a := claim.eachGateRoute(inside, visit)
		routed = routed || r
		if a {
			return true, true
		}
	}
	return routed, false
}

// ReexportVisible reports whether a lookup made in doc reaches sym under the
// name fqn. A root-level name a wildcard import surfaced is a member of the
// importing document's own root namespace, so it is not visible in another
// document (KerML 8.2.3.3); a name under a namespace is visible wherever that
// namespace is.
func (idx *Index) ReexportVisible(doc, fqn string, sym *Symbol) bool {
	if parent, _ := splitFQN(fqn); parent != "" {
		return true
	}
	idx.readName(fqn)
	if !idx.reexported.at(fqn).has(sym) {
		return true // declared under this name rather than borrowed
	}
	return idx.reexportDocs.at(reexportKey{fqn: fqn, sym: sym})[doc] != nil
}

// gateRoutes returns the conditions of the routes a claim recorded that a lookup
// may take, and none for an absent claim or one no route of which the lookup may take.
func (c *reexportClaim) gateRoutes(private bool) [][]ElementFilter {
	if c == nil {
		return nil
	}
	var out [][]ElementFilter
	for i := range c.routes {
		if c.takes(i, private) {
			out = append(out, c.routes[i].filters)
		}
	}
	return out
}

// takes reports whether a lookup takes route i: one it may see that no other
// such route subsumes.
func (c *reexportClaim) takes(i int, private bool) bool {
	route := &c.routes[i]
	if route.private && !private {
		return false
	}
	for j := range c.routes {
		other := &c.routes[j]
		if j == i || other.private != route.private || !filtersSubsume(other.filters, route.filters) {
			continue
		}
		if j < i || !filtersSubsume(route.filters, other.filters) {
			return false
		}
	}
	return true
}

// routed reports whether the claim holds a route a lookup may see.
func (c *reexportClaim) routed(private bool) bool {
	return c != nil && slices.ContainsFunc(c.routes, func(route gateRoute) bool {
		return private || !route.private
	})
}

// eachGateRoute is gateRoutes as a walk: visit sees each route's conditions
// until it answers true.
func (c *reexportClaim) eachGateRoute(private bool, visit func(filters []ElementFilter) bool) (routed, accepted bool) {
	if c == nil {
		return false, false
	}
	for i, route := range c.routes {
		if route.private && !private {
			continue
		}
		routed = true
		if !c.takes(i, private) {
			continue
		}
		if visit(route.filters) {
			return true, true
		}
	}
	return routed, false
}

// same reports whether two hops are the same import of the same namespace.
func (h importHop) same(other importHop) bool {
	return h.from == other.from && h.private == other.private && h.all == other.all &&
		filtersSubsume(h.filters, other.filters) && filtersSubsume(other.filters, h.filters)
}

// routeWalk reads a name through the imports that surfaced it as KerML 8.3.2.4.5
// does: no route enters a namespace in excluded or on path, the ones being read.
type routeWalk struct {
	idx      *Index
	name     string
	sym      *Symbol
	excluded []string
	path     []string
	// settled holds the reads no namespace on the path cut and the namespaces
	// each entered (collected in entered): it holds on a path through none.
	settled map[walkStep]walkAnswer
	entered []string
}

type walkAnswer struct {
	routes  [][]ElementFilter
	entered []string
}

// walkStep is a namespace read with or without its private memberships.
type walkStep struct {
	ns  string
	all bool
}

// through returns the conditions of each route the claims' hops open, none
// subsumed by another.
func (w *routeWalk) through(claims map[string]*reexportClaim, private bool) [][]ElementFilter {
	routes, _ := w.hops(claims, private)
	return routes
}

// spread is through without a path, for when no namespace reached is read with
// its private memberships: a route coming back to one then admits no more.
func (w *routeWalk) spread(claims map[string]*reexportClaim, private bool) (routes [][]ElementFilter, ok bool) {
	first, ok := w.open(claims, private)
	if !ok {
		return nil, false
	}
	held := make(map[string][][]ElementFilter)
	from := make(map[string][]importHop)
	var order []string
	for work := slices.Clone(first); len(work) > 0; {
		ns := work[len(work)-1].from
		work = work[:len(work)-1]
		if _, seen := from[ns]; seen {
			continue
		}
		fqn := joinFQN(ns, w.name)
		w.idx.readName(fqn)
		order = append(order, ns)
		if w.idx.declaredExactly(w.sym, ns, w.name) || !w.idx.reexported.at(fqn).has(w.sym) {
			from[ns], held[ns] = nil, [][]ElementFilter{nil}
			continue
		}
		hops, ok := w.open(w.idx.reexportDocs.at(reexportKey{fqn: fqn, sym: w.sym}), false)
		if !ok {
			return nil, false
		}
		from[ns] = hops
		work = append(work, hops...)
	}
	for changed := true; changed; {
		changed = false
		for _, ns := range slices.Backward(order) { // the namespaces read from come later
			var gained bool
			held[ns], gained = takeRoutes(held, held[ns], from[ns])
			changed = changed || gained
		}
	}
	routes, _ = takeRoutes(held, nil, first)
	return routes, true
}

// open lists the hops a read of the claims follows, false at an `import all`.
func (w *routeWalk) open(claims map[string]*reexportClaim, private bool) (hops []importHop, ok bool) {
	for _, doc := range sortedKeys(claims) {
		if claims[doc] == nil {
			continue
		}
		for _, hop := range claims[doc].hops {
			if (hop.private && !private) || slices.Contains(w.excluded, hop.from) || w.reading(hop.from) {
				continue
			}
			if hop.all {
				return nil, false
			}
			hops = append(hops, hop)
		}
	}
	return hops, true
}

// takeRoutes adds to routes what the hops bring from the routes held per namespace, reporting whether it admits more.
func takeRoutes(held map[string][][]ElementFilter, routes [][]ElementFilter, hops []importHop) ([][]ElementFilter, bool) {
	gained := false
	for _, hop := range hops {
		for _, filters := range held[hop.from] {
			filters = addFilters(filters, hop.filters)
			if !slices.ContainsFunc(routes, func(have []ElementFilter) bool { return filtersSubsume(have, filters) }) {
				routes, gained = addRoute(routes, filters), true
			}
		}
	}
	return routes, gained
}

// hops is through, also reporting where on the path the outermost namespace
// that cut a route stands, past its end when none did.
func (w *routeWalk) hops(claims map[string]*reexportClaim, private bool) (routes [][]ElementFilter, cut int) {
	cut = len(w.path)
	for _, doc := range sortedKeys(claims) {
		claim := claims[doc]
		if claim == nil {
			continue
		}
		for _, hop := range claim.hops {
			if (hop.private && !private) || slices.Contains(w.excluded, hop.from) {
				continue
			}
			if at := slices.Index(w.path, hop.from); at >= 0 {
				cut = min(cut, at)
				continue
			}
			onward, cutAt := w.read(hop.from, hop.all)
			cut = min(cut, cutAt)
			for _, filters := range onward {
				routes = addRoute(routes, addFilters(filters, hop.filters))
			}
		}
	}
	return routes, cut
}

// read returns the routes by which the namespace ns holds the name, read with
// its private memberships when all is set.
func (w *routeWalk) read(ns string, all bool) (routes [][]ElementFilter, cut int) {
	fqn := joinFQN(ns, w.name)
	w.idx.readName(fqn)
	if w.idx.declaredExactly(w.sym, ns, w.name) || !w.idx.reexported.at(fqn).has(w.sym) {
		return [][]ElementFilter{nil}, len(w.path) + 1 // declared there
	}
	step := walkStep{ns: ns, all: all}
	if answer, ok := w.settled[step]; ok && !slices.ContainsFunc(answer.entered, w.reading) {
		w.entered = append(w.entered, answer.entered...)
		return answer.routes, len(w.path) + 1
	}
	at, mark := len(w.path), len(w.entered)
	w.path, w.entered = append(w.path, ns), append(w.entered, ns)
	routes, cut = w.hops(w.idx.reexportDocs.at(reexportKey{fqn: fqn, sym: w.sym}), all)
	w.path = w.path[:at]
	if cut < at {
		return routes, cut // cut at a namespace this read came through: this path's alone
	}
	if w.settled == nil {
		w.settled = make(map[walkStep]walkAnswer)
	}
	w.settled[step] = walkAnswer{routes: routes, entered: slices.Compact(slices.Sorted(slices.Values(w.entered[mark:])))}
	return routes, len(w.path) + 1
}

// reading reports whether the walk is reading the namespace ns.
func (w *routeWalk) reading(ns string) bool {
	return slices.Contains(w.path, ns)
}

// addRoute adds a route's conditions unless one held admits as much, dropping
// the ones it makes redundant.
func addRoute(routes [][]ElementFilter, filters []ElementFilter) [][]ElementFilter {
	for _, have := range routes {
		if filtersSubsume(have, filters) {
			return routes
		}
	}
	kept := routes[:0:0]
	for _, have := range routes {
		if !filtersSubsume(filters, have) {
			kept = append(kept, have)
		}
	}
	return append(kept, filters)
}

// nonZeroFilters drops the absent conditions of an unfiltered import.
func nonZeroFilters(filters []ElementFilter) []ElementFilter {
	var out []ElementFilter
	for _, f := range filters {
		if !f.IsZero() {
			out = append(out, f)
		}
	}
	return out
}

// reexport registers sym under fqn as a re-export and reports whether it is
// one, which it is not when the namespace declares sym there itself.
func (idx *Index) reexport(fqn string, sym *Symbol) bool {
	if idx.hasFQN(fqn, sym) {
		return idx.reexported.at(fqn).has(sym) // else declared here, not borrowed
	}
	idx.link(fqn, sym) // claimReexport notes the gain
	return true
}

// claimReexport records that doc's wildcard import surfaces the re-export key,
// publicly or not and by the given routes, and updates the marks a lookup reads.
// A name is exported when any import that surfaced it was public, so a public
// claim clears the hidden mark a private one left. It reports whether the routes
// now admit more than they did, and whether what a target lookup reads of the name moved.
//
// The claims on key are replaced rather than written: the map and the claims in
// it may be what a registration noted before this write reads (noteBefore).
func (idx *Index) claimReexport(key reexportKey, doc string, hops []importHop, gates []gateRoute) (widened, read bool) {
	hop := hops[0]
	public := !hop.private
	idx.noteBefore(key.fqn)
	docs := idx.reexportDocs.at(key)
	have, claimed := docs[doc]
	var claim reexportClaim // copied to the heap only once it is known to change
	if claimed {
		claim = *have
	}
	upgraded := !claimed || (public && !claim.public)
	claim.public = claim.public || public
	for _, gate := range gates {
		widened = claim.record(gateRoute{private: !public, filters: gate.filters, via: gate.via}) || widened
	}
	hopped := !slices.ContainsFunc(claim.hops, hop.same)
	if hopped && len(claim.hops) == 0 {
		claim.hops = hops
	} else if hopped {
		claim.hops = append(claim.hops[:len(claim.hops):len(claim.hops)], hop)
	}
	if !upgraded && !widened && !hopped {
		return false, false // nothing new
	}
	// A lookup reads of the claims whether the name is re-exported, hidden and conditional.
	shown := func(c *reexportClaim) bool { return c.public }
	read = len(docs) == 0 || (claim.public && !anyClaim(docs, shown)) ||
		(claim.unconditional() && !anyClaim(docs, (*reexportClaim).unconditional))
	next := make(map[string]*reexportClaim, len(docs)+1)
	for other, c := range docs {
		next[other] = c
	}
	stored := claim
	next[doc] = &stored
	idx.reexportDocs.set(key, next)
	if hopped && !upgraded {
		idx.changedName(key.fqn) // a lookup excluding namespaces walks the hops
	}
	if upgraded {
		idx.changedName(key.fqn)
		writableMap(idx.docReexports, doc)[key] = true
		idx.applyReexportMarks(key, next)
		parent, _ := splitFQN(key.fqn)
		idx.markGained(parent) // a public claim can un-hide it, which exports it onward
	}
	return widened, read
}

// dropClaim forgets doc's claim on a re-export, deregistering the name once no
// document surfaces it any more and re-hiding it when only private imports
// remain. The surviving claims go into a new map (see claimReexport).
func (idx *Index) dropClaim(key reexportKey, doc string) {
	docs := idx.reexportDocs.at(key)
	if _, claimed := docs[doc]; !claimed {
		return
	}
	idx.noteBefore(key.fqn)
	idx.changedName(key.fqn)
	if len(docs) == 1 {
		idx.reexportDocs.del(key)
		idx.deregister(key.fqn, key.sym)
		return
	}
	kept := make(map[string]*reexportClaim, len(docs)-1)
	for other, c := range docs {
		if other != doc { // the routes this document recorded go with its claim
			kept[other] = c
		}
	}
	idx.reexportDocs.set(key, kept)
	idx.applyReexportMarks(key, kept)
	parent, _ := splitFQN(key.fqn)
	idx.markLost(parent) // only private imports may remain, hiding it again
}

// purgeReexport drops a re-export outright, along with every document's claim
// on it.
func (idx *Index) purgeReexport(key reexportKey) {
	idx.noteBefore(key.fqn)
	for doc := range idx.reexportDocs.at(key) {
		claimed := writableMap(idx.docReexports, doc)
		delete(claimed, key)
		if len(claimed) == 0 {
			idx.docReexports.del(doc)
		}
	}
	idx.reexportDocs.del(key)
	idx.deregister(key.fqn, key.sym)
}

// applyReexportMarks brings the reexported and hidden marks in line with docs,
// the claims on key: a claimed name is re-exported, and hidden while every
// document that surfaced it did so with a private import (KerML 8.2.3.3).
func (idx *Index) applyReexportMarks(key reexportKey, docs map[string]*reexportClaim) {
	idx.noteBefore(key.fqn)
	if len(docs) == 0 {
		clearMark(idx.reexported, key.fqn, key.sym)
		clearMark(idx.hidden, key.fqn, key.sym)
		return
	}
	setMark(idx.reexported, key.fqn, key.sym)
	for _, claim := range docs {
		if claim.public {
			clearMark(idx.hidden, key.fqn, key.sym)
			return
		}
	}
	setMark(idx.hidden, key.fqn, key.sym)
}

// symbolSet is the few symbols marked under one name; a linear scan of it beats
// a map for the one or two entries it holds.
type symbolSet []*Symbol

func (s symbolSet) has(sym *Symbol) bool {
	return slices.Contains(s, sym)
}

func setMark(marks *layer[string, symbolSet], fqn string, sym *Symbol) {
	if owned, ok := marks.own[fqn]; ok {
		if !owned.has(sym) {
			marks.gen.bump()
			marks.own[fqn] = append(owned, sym)
		}
		return
	}
	shared, _ := marks.below(fqn)
	if shared.has(sym) {
		return
	}
	out := make(symbolSet, len(shared), len(shared)+1)
	copy(out, shared)
	marks.set(fqn, append(out, sym))
}

func clearMark(marks *layer[string, symbolSet], fqn string, sym *Symbol) {
	i := slices.Index(marks.at(fqn), sym)
	if i < 0 {
		return
	}
	at := slices.Delete(writableSlice(marks, fqn), i, i+1)
	if len(at) == 0 {
		marks.del(fqn)
		return
	}
	marks.set(fqn, at)
}

// indexScope walks a scope, recording each distinct symbol under its FQN and
// recursing into child scopes. prefix is the FQN of the owning scope ("" at
// the document root). Every recorded (fqn, symbol) pair is also tracked as a
// contribution of the named document.
func (idx *Index) indexScope(doc string, scope *Scope, prefix string) {
	idx.indexMembers(doc, scope, prefix, false)
}

// indexMembers is indexScope told whether scope is nested: the members of a
// root package with the empty name are qualified by that name, not root members.
func (idx *Index) indexMembers(doc string, scope *Scope, prefix string, nested bool) {
	join := joinFQN
	if nested {
		join = func(prefix, name string) string { return prefix + fqnSeparator + name }
	}
	type member struct {
		sym        *Symbol
		fqn, short string
		hasShort   bool
	}
	seen := make(map[*Symbol]bool, len(scope.syms))
	members := make([]member, 0, len(scope.syms))
	names := make([]string, 0, len(scope.syms))
	for _, sym := range scope.syms {
		if seen[sym] {
			continue // symbol registered under both short and primary key
		}
		seen[sym] = true
		m := member{sym: sym, fqn: join(prefix, sym.Name)}
		names = appendChildOf(names, prefix, m.fqn)
		if shortName, ok := shortNamed(sym); ok && shortName != sym.Name {
			m.short, m.hasShort = join(prefix, shortName), true
			names = appendChildOf(names, prefix, m.short)
		}
		members = append(members, m)
	}
	// A merge names the scope's members under prefix; link then finds each
	// present, where inserting them one at a time shifted the slice per member.
	idx.linkChildren(prefix, names)
	for _, m := range members {
		sym, fqn := m.sym, m.fqn
		idx.register(fqn, sym)
		idx.declaredAt.set(sym, fqn)
		idx.addContribution(doc, fqnEntry{fqn: fqn, sym: sym})

		// Also index under short name FQN if different
		if m.hasShort {
			idx.register(m.short, sym)
			idx.addContribution(doc, fqnEntry{fqn: m.short, sym: sym})
		}

		// Extract wildcard imports and filters from packages/namespaces
		if sym.Kind == SymbolPackage || sym.Kind == SymbolNamespace {
			if wildcards := wildcardImportsIn(sym.Scope); len(wildcards) > 0 {
				idx.setWildcardImports(fqn, doc, wildcards)
			}
			idx.SetNamespaceFilters(fqn, doc, NamespaceFiltersIn(sym.Scope))
		}

		if sym.Scope != nil {
			idx.indexMembers(doc, sym.Scope, fqn, true)
		}
	}
}

// appendChildOf appends fqn where link files it under parent: a name holding the
// separator is filed under what precedes its last one.
func appendChildOf(names []string, parent, fqn string) []string {
	if under, _ := splitFQN(fqn); under != parent {
		return names
	}
	return append(names, fqn)
}

// linkChildren merges names, all directly under parent, into its sorted children.
// Names no more than the children there are left to link: a merge copies them all.
func (idx *Index) linkChildren(parent string, names []string) {
	have := idx.children.at(parent)
	if len(names) <= len(have) {
		return
	}
	if merged := mergeSorted(have, names); len(merged) != len(have) {
		idx.children.set(parent, merged)
	}
}

// addContribution records that doc registered a symbol under a name.
func (idx *Index) addContribution(doc string, e fqnEntry) {
	idx.contributions.set(doc, append(writableSlice(idx.contributions, doc), e))
}

// joinFQN joins a prefix and a name with "::".
func joinFQN(prefix, name string) string {
	if prefix == "" {
		return name
	}
	return prefix + "::" + name
}

// wildcardImportsIn extracts the wildcard imports the namespace owning scope
// states: the raw qualified name text (e.g. "ISQBase") and declared visibility
// of each `import <name>::*` statement.
func wildcardImportsIn(scope *Scope) []WildcardImport {
	var out []WildcardImport
	for _, imp := range scope.Imports() {
		if imp.Kind != ast.ImportNamespace || imp.Imported == nil {
			continue
		}
		wi := WildcardImport{
			Target:  imp.Imported.Text(),
			Private: !VisibleOutside(imp.Visibility),
			All:     imp.IsAll,
		}
		if imp.FilterExpr != nil {
			wi.Filter = ElementFilter{Expr: imp.FilterExpr, Scope: scope, Span: imp.FilterExpr.Span()}
		}
		out = append(out, wi)
	}
	return out
}

// LookupQualified returns the symbols a qualified reference from outside the
// naming namespace reaches under the exact fully-qualified name. A namespace's
// own member shadows one of the same name that a wildcard import re-exported
// through it, as in SI::min, which is SI's minute and not the imported min
// function, and a name only a *private* import surfaced is not reachable at all:
// it is a member of the namespace, but not a visible one (KerML 8.2.3.3).
//
// A wildcard import whose target the index left to name lookup may bring an element
// under the name too, whether or not the index registers one there: the answer is
// then what the registered name lookup reads, which walks the import itself and
// hides a name two imports bring different elements under. So it is for a name
// registered only through imports past an element filter, which name lookup evaluates.
func (idx *Index) LookupQualified(fqn string) []*Symbol {
	syms := idx.LookupQualifiedFrom(fqn, "")
	// A recorder and a view of registered names are told of those only, which what
	// name lookup reads is not.
	if idx.reads != nil || idx.registeredOnly {
		return syms
	}
	// The namespace's own member shadows whatever an import brings under the name,
	// unless a workspace namespace of the same name replaces the library's.
	if imported := idx.reexported.at(fqn); !idx.replacesLibrary(fqn, syms) &&
		slices.ContainsFunc(syms, func(sym *Symbol) bool { return !imported.has(sym) }) {
		return syms
	}
	generation := idx.generation.get()
	if read, ok := idx.members.pastIndexAt(generation, fqn); ok {
		return read
	}
	read, asked := idx.readPastIndex(fqn, syms)
	// Only what name lookup found is kept: a name nothing is under costs no entry.
	if asked && len(read) != 0 {
		idx.members.setPastIndex(generation, fqn, read)
	}
	return read
}

// readPastIndex returns what a name reads as past the index: what name lookup reads
// where the index does not decide the name, which asked reports, else syms.
func (idx *Index) readPastIndex(fqn string, syms []*Symbol) (read []*Symbol, asked bool) {
	if read, ok := idx.replacedByWorkspace(fqn, syms); ok {
		return read, true
	}
	if read, ok := idx.leftToNameLookup(fqn); ok {
		return read, true
	}
	if read, ok := idx.pastFilterByNameLookup(fqn, syms); ok {
		return read, true
	}
	if read, ok := idx.pastUnfollowedImportByNameLookup(fqn); ok {
		return read, true
	}
	return syms, false
}

// LookupQualifiedFrom is LookupQualified as seen from the namespace named by
// fromFQN. A private import is visible inside the namespace that declares it and
// inside everything nested in it, so a reference made from there — including the
// target of an alias the namespace declares — still reaches a privately imported
// name that the same lookup from anywhere else does not (KerML 8.2.3.3).
//
// fromFQN is the FQN of the referring namespace; "" means "from outside", which
// is what an ordinary qualified reference elsewhere in the workspace gets.
func (idx *Index) LookupQualifiedFrom(fqn, fromFQN string) []*Symbol {
	idx.readName(fqn)
	syms := idx.fqn.at(fqn)
	imported := idx.reexported.at(fqn)
	if len(imported) == 0 {
		return syms
	}
	hidden := idx.hiddenAt(fqn)
	// A root-level name belongs to the importing document's own root namespace, so
	// a private import of it is answered per document by ReexportVisible, not here.
	if len(hidden) > 0 && namespaceOf(fqn) != "" && !withinNamespace(fromFQN, namespaceOf(fqn)) {
		visible := make([]*Symbol, 0, len(syms))
		for _, sym := range syms {
			if !hidden.has(sym) {
				visible = append(visible, sym)
			}
		}
		syms = visible
	}
	owned := make([]*Symbol, 0, len(syms))
	for _, sym := range syms {
		if !imported.has(sym) {
			owned = append(owned, sym)
		}
	}
	if len(owned) == 0 {
		return syms
	}
	return owned
}

// Declaring returns the symbol fqn declares, and nil when fqn only re-exports a
// declaration made elsewhere. The lookup is made from fqn itself, so a private
// member is visible where it is declared.
func (idx *Index) Declaring(fqn string) *Symbol {
	for _, sym := range idx.LookupQualifiedFrom(fqn, fqn) {
		if sym != nil && HasFQN(sym, fqn) {
			return sym
		}
	}
	return nil
}

// HiddenFrom reports whether every symbol registered under fqn is one only a
// private import surfaced there, seen from the namespace fromFQN. It is the
// reason LookupQualifiedFrom found nothing, so a caller that falls back to
// another lookup route — the qualified walk's inheritance-aware member search,
// which reaches cached symbols through LookupDirectChildren — asks here first
// and stops, rather than resurfacing a name KerML 8.2.3.3 hides.
func (idx *Index) HiddenFrom(fqn, fromFQN string) bool {
	idx.readName(fqn)
	hidden := idx.hiddenAt(fqn)
	if len(hidden) == 0 || withinNamespace(fromFQN, namespaceOf(fqn)) {
		return false
	}
	for _, sym := range idx.fqn.at(fqn) {
		if !hidden.has(sym) {
			return false
		}
	}
	return true
}

// namespaceOf returns the FQN of the namespace a qualified name names a member
// of: "A::B::C" -> "A::B", and "" for a top-level name.
func namespaceOf(fqn string) string {
	i := lastSeparator(fqn)
	if i < 0 {
		return ""
	}
	return fqn[:i]
}

// withinNamespace reports whether a reference made from the namespace fromFQN
// sees ns's private memberships, which it does when it *is* ns or is nested
// inside it. A reference from outside any namespace ("") never does, and neither
// does one from a namespace that merely shares a name prefix ("A::BC" is not in
// "A::B").
func withinNamespace(fromFQN, ns string) bool {
	if fromFQN == "" {
		return false
	}
	if ns == "" {
		return false
	}
	if fromFQN == ns {
		return true
	}
	return len(fromFQN) > len(ns)+2 && fromFQN[:len(ns)] == ns && fromFQN[len(ns):len(ns)+2] == "::"
}

// FQNs returns every fully-qualified name registered in the index, sorted.
func (idx *Index) FQNs() []string {
	idx.readAllNames()
	out := idx.fqn.keys()
	sort.Strings(out)
	return out
}

// Registered calls fn with every registered fully-qualified name and the
// symbols under it, in name order.
func (idx *Index) Registered(fn func(fqn string, syms []*Symbol)) {
	for _, fqn := range idx.FQNs() {
		fn(fqn, idx.fqn.at(fqn))
	}
}

// RegisteredUnder returns every symbol registered under fqn, re-exports
// included, or nil when the index registers nothing there.
func (idx *Index) RegisteredUnder(fqn string) []*Symbol {
	idx.readName(fqn)
	return idx.fqn.at(fqn)
}

// ShortNamed reports whether a registered membership can carry name as a short name.
// A short name identical to the long name or standing alone counts too.
func (idx *Index) ShortNamed(name string) bool {
	if name == "" {
		return false
	}
	idx.readSegmentFor(name, alternateName)
	generation := idx.generation.get()
	if v, ok := cachedAt(idx, generation, func() (bool, bool) {
		v, ok := idx.members.shortNamed[name]
		return v, ok
	}); ok {
		return v
	}
	v := idx.shortNamedScan(name)
	idx.members.mu.Lock()
	if idx.generation.get() == generation {
		idx.members.shortNamed[name] = v
	}
	idx.members.mu.Unlock()
	return v
}

func (idx *Index) shortNamedScan(name string) bool {
	shortRegistered := func(fqn string) bool {
		for _, sym := range idx.fqn.at(fqn) {
			if shortNameCandidate(sym, name) {
				return true
			}
		}
		return false
	}
	for _, fqn := range idx.segmentNames(name) {
		if shortRegistered(fqn) {
			return true
		}
	}
	// bySegment omits root-level names, so a short name at the root is found
	// under the fqn equal to name itself.
	return shortRegistered(name)
}

// NamesSeveral reports whether name may name more than one element: several are
// registered under it as a last segment, or one may carry it as a short name.
func (idx *Index) NamesSeveral(name string) bool {
	idx.observeSegment(name, multipleNames)
	if idx.segmentUses != nil {
		idx.segmentUses[name] |= multipleNames
	}
	if idx.ShortNamed(name) {
		return true
	}
	var only *Symbol
	several := func(fqn string) bool {
		for _, sym := range idx.fqn.at(fqn) {
			if only != nil && sym != only {
				return true
			}
			only = sym
		}
		return false
	}
	return slices.ContainsFunc(idx.segmentNames(name), several) || several(name)
}

// shortNameCandidate includes alternate registrations and explicit short names.
func shortNameCandidate(sym *Symbol, name string) bool {
	if sym == nil {
		return false
	}
	short, ok := shortNamed(sym)
	return MemberName(sym) != name || (ok && short == name)
}

// LookupUniqueCandidates returns the distinct elements LookupUnique chooses among —
// registered under name exactly, else under every FQN ending in it — none or several telling why it failed.
func (idx *Index) LookupUniqueCandidates(name string) []*Symbol {
	segments := SegmentsOf(name)
	key := strings.Join(segments, fqnSeparator)
	if matches := idx.readingAs(key, segments); len(matches) == 1 {
		return matches
	}
	var out []*Symbol
	for _, fqn := range idx.fqnsEndingInKey(key) {
		for _, candidate := range idx.readingAs(fqn, segments) {
			if !slices.ContainsFunc(out, func(o *Symbol) bool { return SameElement(o, candidate) }) {
				out = append(out, candidate)
			}
		}
	}
	return out
}

// fqnsEndingInKey returns the registered names that are key or end in it after a
// separator, sorted, read off the names sharing a last segment.
func (idx *Index) fqnsEndingInKey(key string) []string {
	idx.readAllNames()
	// A name ending in "::"+key is filed under the segment that suffix ends in,
	// which is not key's own where key starts with a colon.
	_, last := splitFQN(fqnSeparator + key)
	idx.readSegment(last)
	var out []string
	for _, fqn := range idx.segmentNames(last) {
		if fqn == key || strings.HasSuffix(fqn, fqnSeparator+key) {
			out = append(out, fqn)
		}
	}
	// bySegment omits the names with no parent: key at the root, and key in a
	// root namespace of the empty name.
	for _, fqn := range []string{key, fqnSeparator + key} {
		if at, found := slices.BinarySearch(out, fqn); !found && len(idx.fqn.at(fqn)) != 0 {
			out = slices.Insert(out, at, fqn)
		}
	}
	return out
}

// readingAs is LookupQualified(fqn) less the symbols segments do not name: once a
// name holding `::` is involved, fqn's boundaries are checked against them name by name.
func (idx *Index) readingAs(fqn string, segments []string) []*Symbol {
	syms := idx.LookupQualifiedFrom(fqn, "")
	// A root namespace the workspace declares replaces the library's of its name, as for an import.
	if read, ok := idx.replacedByWorkspace(fqn, syms); ok {
		syms = read
	}
	return slices.DeleteFunc(slices.Clone(syms), func(sym *Symbol) bool {
		return (holdsSeparator(segments) || holdsSeparator(NameChain(sym))) && !idx.keyReadsAs(fqn, sym, segments)
	})
}

// keyReadsAs reports whether the registered fqn, naming sym, ends in segments at
// those boundaries: the last is a name of sym, the rest a registered namespace reading as the rest.
func (idx *Index) keyReadsAs(fqn string, sym *Symbol, segments []string) bool {
	if len(segments) == 0 {
		return true
	}
	last := segments[len(segments)-1]
	if sym.Name != last && sym.ShortName != last {
		return false
	}
	prefix := strings.TrimSuffix(fqn, last)
	if prefix == "" {
		return len(segments) == 1
	}
	prefix, ok := strings.CutSuffix(prefix, fqnSeparator)
	if !ok {
		return false
	}
	// A symbol declared under a namespace of this spelling is read through its own owner,
	// or through another namespace of the spelling that name lookup finds it in by an import.
	owner := sym.Owner()
	owned := owner != nil && idx.declaredAt.at(owner) == prefix
	return slices.ContainsFunc(idx.LookupQualifiedFrom(prefix, ""), func(namespace *Symbol) bool {
		return (!owned || namespace == owner || idx.importedInto(namespace, last, sym)) &&
			idx.keyReadsAs(prefix, namespace, segments[:len(segments)-1])
	})
}

func holdsSeparator(names []string) bool {
	return slices.ContainsFunc(names, func(name string) bool { return strings.Contains(name, fqnSeparator) })
}

// LookupUnique resolves a name that is either fully qualified or unique over
// the model by its last segments; nil when it names nothing or several elements.
func (idx *Index) LookupUnique(name string) *Symbol {
	if candidates := idx.LookupUniqueCandidates(name); len(candidates) == 1 {
		return candidates[0]
	}
	return nil
}

// FQNsEndingIn returns up to limit registered fully-qualified names whose last
// segment is name, in name order. Used to suggest a candidate for a reference
// whose qualifying namespace is not loaded.
func (idx *Index) FQNsEndingIn(name string, limit int) []string {
	idx.readAllNames()
	if name == "" || limit <= 0 {
		return nil
	}
	idx.readSegment(name)
	out := idx.segmentNames(name)
	if len(out) > limit {
		out = out[:limit]
	}
	return slices.Clone(out)
}

// DeclaredFQNsEndingIn is FQNsEndingIn kept to the namespaces that declare the
// symbol, by its name or short name, leaving out what an import only re-exports.
func (idx *Index) DeclaredFQNsEndingIn(name string, limit int) []string {
	idx.readAllNames()
	if name == "" || limit <= 0 {
		return nil
	}
	idx.readSegment(name)
	var out []string
	for _, fqn := range idx.segmentNames(name) {
		prefix, _ := splitFQN(fqn)
		for _, sym := range idx.fqn.at(fqn) {
			if declared, ok := idx.declaredAt.get(sym); ok {
				if owner, _ := splitFQN(declared); owner == prefix {
					out = append(out, fqn)
					break
				}
			}
		}
		if len(out) == limit {
			break
		}
	}
	return out
}

// WildcardImportsOf returns the wildcard-import targets recorded for the
// namespace registered under fqn ("" for a document root), over the documents
// declaring it in name order.
func (idx *Index) WildcardImportsOf(fqn string) []WildcardImport {
	idx.readNamespace(fqn)
	byDoc := idx.wildcardMeta.at(fqn)
	if len(byDoc) == 0 {
		return nil
	}
	docs := make([]string, 0, len(byDoc))
	for doc := range byDoc {
		docs = append(docs, doc)
	}
	sort.Strings(docs)
	var out []WildcardImport
	for _, doc := range docs {
		out = append(out, byDoc[doc]...)
	}
	return out
}

// OutsideImport is an import another document states through a namespace, with the declaration
// stating it and the name of the namespace it reads: "" when it names none, or more than one.
type OutsideImport struct {
	Import *ast.Import
	From   *Scope
	Target string
}

// ImportsStatedOutside returns the imports that the declarations of the namespace registered under fqn
// state in documents other than doc, which a scope of doc does not hold.
func (idx *Index) ImportsStatedOutside(fqn, doc string) []OutsideImport {
	idx.readName(fqn)
	idx.readNamespace(fqn)
	reexported := idx.reexported.at(fqn)
	var out []OutsideImport
	for _, sym := range idx.fqn.at(fqn) {
		if sym.Scope == nil || reexported.has(sym) || DocNameOf(sym.Scope) == doc {
			continue
		}
		for _, imp := range sym.Scope.Imports() {
			stated := OutsideImport{Import: imp, From: sym.Scope}
			if imp.Kind == ast.ImportNamespace && imp.Imported != nil {
				target := imp.Imported.Text()
				stated.Target = idx.resolveWildcardTarget(fqn, target, imp.IsAll)
			}
			out = append(out, stated)
		}
	}
	return out
}

// NamespaceAt is the scope of the one declaration registered under fqn, or nil.
func (idx *Index) NamespaceAt(fqn string) *Scope {
	idx.readName(fqn)
	reexported := idx.reexported.at(fqn)
	var only *Scope
	for _, sym := range idx.fqn.at(fqn) {
		if reexported.has(sym) {
			continue
		}
		if only != nil || sym.Scope == nil {
			return nil
		}
		only = sym.Scope
	}
	return only
}

// importedChildren returns the memberships of prefix a wildcard import of it takes (KerML 8.3.2.4.5
// visibleMemberships): all under `import all`, else its public ones and those its public imports brought.
// A member prefix declares hides what an import brought under its name (KerML 7.2.5.4).
func (idx *Index) importedChildren(prefix string, all bool) []*Symbol {
	var children []*Symbol
	if all {
		children = idx.LookupDirectChildren(prefix)
	} else {
		children = idx.LookupDirectChildrenFrom(prefix, "")
	}
	children = idx.withoutReplaced(prefix, children, all)
	// Which children prefix declares, asked once each: the rest an import brought.
	declared := make([]bool, len(children))
	owns := 0
	for i, child := range children {
		if idx.DeclaredIn(prefix, child) {
			declared[i] = true
			owns++
		}
	}
	if owns == 0 || (all && owns == len(children)) {
		return children
	}
	var owned map[string]bool
	if owns < len(children) {
		owned = make(map[string]bool, owns)
		for i, child := range children {
			if declared[i] {
				owned[MemberName(child)] = true
				if child.HasShortName() {
					owned[child.ShortName] = true
				}
			}
		}
	}
	out := make([]*Symbol, 0, len(children))
	for i, child := range children {
		switch {
		case declared[i]:
			if all || VisibleOutside(child.Visibility) {
				out = append(out, child)
			}
		case !owned[MemberName(child)] && !(child.HasShortName() && owned[child.ShortName]):
			out = append(out, child)
		}
	}
	return out
}

// MemberName is the name sym is a member under. A symbol of a document bears it whole, a
// quoted name with `::` in it too; one restored without its scope may bear a qualified name.
func MemberName(sym *Symbol) string {
	if sym.OwnerScope != nil {
		return sym.Name
	}
	return LastSegment(sym.Name)
}

// Spells reports whether name, one segment as written, may be the name sym is a member under:
// the index records a name holding `::` and a path of that spelling alike, which this tells apart.
func Spells(sym *Symbol, name string) bool {
	own := MemberName(sym)
	return own == name || sym.ShortName == name || !strings.Contains(own, "::") && !strings.Contains(name, "::")
}

// DeclaredIn reports whether the namespace registered under prefix declares
// sym, as opposed to holding it as a membership an import brought in.
func (idx *Index) DeclaredIn(prefix string, sym *Symbol) bool {
	declared, ok := idx.declaredAt.get(sym)
	if !ok {
		return false
	}
	parent, _ := splitFQN(declared)
	return parent == prefix
}

// childKeys returns the keys registered directly under prefix, in name order.
// The copy lets callers deregister while they iterate.
func (idx *Index) childKeys(prefix string) []string {
	kids := idx.children.at(prefix)
	if len(kids) == 0 {
		return nil
	}
	return slices.Clone(kids)
}

// LookupDirectChildren returns all symbols whose FQN is exactly prefix::name
// (direct children of the given prefix). This supports wildcard imports from
// packages that don't have populated Scopes.
func (idx *Index) LookupDirectChildren(prefix string) []*Symbol {
	if prefix == "" {
		return nil // a document root's members are reached through its scope
	}
	return idx.lookupDirectChildren(directChildrenKey{
		prefix:        prefix,
		allowsPrivate: true,
	})
}

func (idx *Index) lookupDirectChildren(key directChildrenKey) []*Symbol {
	idx.readNamespace(key.prefix)
	generation := idx.generation.get()
	if out, ok := cachedAt(idx, generation, func() ([]*Symbol, bool) {
		out, ok := idx.members.children[key]
		return out, ok
	}); ok {
		return out
	}

	var out []*Symbol
	keys := idx.childKeys(key.prefix)
	seen := make(map[*Symbol]bool, len(keys))
	for _, fqn := range keys {
		hidden := idx.hiddenAt(fqn)
		for _, sym := range idx.fqn.at(fqn) {
			if seen[sym] || (!key.allowsPrivate && hidden.has(sym)) {
				continue
			}
			seen[sym] = true
			out = append(out, sym)
		}
	}
	idx.members.mu.Lock()
	if idx.generation.get() == generation {
		idx.members.children[key] = out
	}
	idx.members.mu.Unlock()
	return out
}

// cachedAt reads a direct-children cache through get under the read lock while
// current for generation; a stale or empty cache takes the write lock and resets.
func cachedAt[V any](idx *Index, generation uint64, get func() (V, bool)) (V, bool) {
	m := idx.members
	m.mu.RLock()
	current := m.generation == generation
	v, ok := get()
	m.mu.RUnlock()
	if current && ok {
		return v, true
	}
	m.mu.Lock()
	m.resetLocked(generation)
	v, ok = get()
	m.mu.Unlock()
	return v, ok
}

// memberCache memoizes an index's direct-children, ShortNamed and namedBoth answers as of
// one index generation; views made by Recording share their index's.
type memberCache struct {
	mu         sync.RWMutex
	generation uint64
	children   map[directChildrenKey][]*Symbol
	byName     map[directChildrenKey]map[string][]*Symbol
	shortNamed map[string]bool
	namedBoth  map[[2]string]bool
	// candidates is nil until a reader of the index alone asks for a name.
	candidates *candidateNames
	// lookup is nil until such a reader asks for a name the candidates hold.
	lookup *sharedNameLookup
	// pastIndex memoizes what such a reader reads a name no namespace owns as.
	pastIndex map[string][]*Symbol
}

func newMemberCache() *memberCache {
	return &memberCache{
		children:   make(map[directChildrenKey][]*Symbol),
		byName:     make(map[directChildrenKey]map[string][]*Symbol),
		shortNamed: make(map[string]bool),
		namedBoth:  make(map[[2]string]bool),
	}
}

// resetLocked drops every memoized answer when the index has changed since
// they were filled. Callers hold mu.
func (m *memberCache) resetLocked(generation uint64) {
	if m.generation != generation {
		m.children = make(map[directChildrenKey][]*Symbol)
		m.byName = make(map[directChildrenKey]map[string][]*Symbol)
		m.shortNamed = make(map[string]bool)
		m.namedBoth = make(map[[2]string]bool)
		m.candidates, m.lookup, m.pastIndex = nil, nil, nil
		m.generation = generation
	}
}

// pastIndexCap bounds the reads past the index a generation keeps: at the cap the
// kept reads are dropped, so names a caller makes up cannot grow them without end.
const pastIndexCap = 4096

// pastIndexAt is the memoized read of fqn past the index as of generation, if any.
func (m *memberCache) pastIndexAt(generation uint64, fqn string) (read []*Symbol, ok bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.generation != generation {
		return nil, false
	}
	read, ok = m.pastIndex[fqn]
	return read, ok
}

// setPastIndex memoizes the read of fqn past the index as of generation.
func (m *memberCache) setPastIndex(generation uint64, fqn string, read []*Symbol) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.resetLocked(generation)
	if m.pastIndex == nil || len(m.pastIndex) >= pastIndexCap {
		m.pastIndex = make(map[string][]*Symbol)
	}
	m.pastIndex[fqn] = read
}

// namedBothAt is the memoized namedBoth answer for key as of generation, if any.
func (m *memberCache) namedBothAt(generation uint64, key [2]string) (v, ok bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.generation != generation {
		return false, false
	}
	v, ok = m.namedBoth[key]
	return v, ok
}

// LookupDirectChildrenNamed returns the direct children of prefix whose leaf
// name or short name is name, in LookupDirectChildren order, without a scan.
func (idx *Index) LookupDirectChildrenNamed(prefix, name string) []*Symbol {
	if prefix == "" || name == "" {
		return nil
	}
	return idx.lookupDirectChildrenNamed(directChildrenKey{
		prefix:        prefix,
		allowsPrivate: true,
	}, name)
}

// LookupDirectChildrenNamedFrom is LookupDirectChildrenNamed with the visibility
// of LookupDirectChildrenFrom, as seen from fromFQN ("" meaning from outside).
func (idx *Index) LookupDirectChildrenNamedFrom(prefix, fromFQN, name string) []*Symbol {
	if prefix == "" || name == "" {
		return nil
	}
	return idx.lookupDirectChildrenNamed(directChildrenKey{
		prefix:        prefix,
		allowsPrivate: withinNamespace(fromFQN, prefix),
	}, name)
}

func (idx *Index) lookupDirectChildrenNamed(key directChildrenKey, name string) []*Symbol {
	idx.readNamespace(key.prefix)
	generation := idx.generation.get()
	byName, ok := cachedAt(idx, generation, func() (map[string][]*Symbol, bool) {
		byName, ok := idx.members.byName[key]
		return byName, ok
	})
	if ok {
		return byName[name]
	}

	children := idx.lookupDirectChildren(key)
	byName = make(map[string][]*Symbol, len(children))
	for _, sym := range children {
		leaf := MemberName(sym)
		byName[leaf] = append(byName[leaf], sym)
		if sym.HasShortName() && sym.ShortName != leaf {
			byName[sym.ShortName] = append(byName[sym.ShortName], sym)
		}
	}
	idx.members.mu.Lock()
	if idx.generation.get() == generation && idx.members.generation == generation {
		idx.members.byName[key] = byName
	}
	idx.members.mu.Unlock()
	return byName[name]
}

// SegmentsOf reads a qualified name as the notation spells it into its names,
// `'x::y'` one and `x::y` two, quotes dropped and escapes decoded as the parser decodes them.
func SegmentsOf(name string) []string {
	if segments, ok := source.QualifiedNameSegments(name); ok {
		return segments
	}
	return strings.Split(name, fqnSeparator)
}

// LastSegment is the simple name a "::"-qualified name ends in, or name itself.
func LastSegment(name string) string {
	if i := lastSeparator(name); i >= 0 {
		return name[i+2:]
	}
	return name
}

// RootBinding is a name registered at the index root and the symbol it names.
type RootBinding struct {
	Name string
	Sym  *Symbol
}

// TopLevelBindings returns the names registered at the root of the index as seen
// from doc ("" meaning from outside every document) and the symbol each names:
// the library's top-level packages and every document's top-level declarations,
// less the names only another document's private import surfaced (KerML
// 8.2.3.3). A caller gating those names by their element filters needs the name,
// since a borrowed symbol's own name is not the root name it appears under.
func (idx *Index) TopLevelBindings(doc string) []RootBinding {
	idx.readNamespace("")
	claimed := idx.docReexports.at(doc)
	var out []RootBinding
	seen := make(map[*Symbol]bool)
	for _, fqn := range idx.childKeys("") {
		hidden := idx.hidden.at(fqn)
		for _, sym := range idx.fqn.at(fqn) {
			if seen[sym] {
				continue
			}
			if hidden.has(sym) && !claimed[reexportKey{fqn: fqn, sym: sym}] {
				continue // only some other document's private import surfaced it
			}
			seen[sym] = true
			out = append(out, RootBinding{Name: fqn, Sym: sym})
		}
	}
	return out
}

// LookupDirectChildrenFrom is LookupDirectChildren as seen from the namespace
// named by fromFQN ("" meaning from outside): children that only prefix's own
// private imports brought in are dropped (KerML 8.2.3.3).
func (idx *Index) LookupDirectChildrenFrom(prefix, fromFQN string) []*Symbol {
	if prefix == "" {
		return nil // a document root's members are reached through its scope
	}
	return idx.lookupDirectChildren(directChildrenKey{
		prefix:        prefix,
		allowsPrivate: withinNamespace(fromFQN, prefix),
	})
}

// GetFQN returns the fully-qualified name for a symbol by walking its owner scope chain.
// Returns the local name if the symbol has no owner scope (root-level symbol).
func (idx *Index) GetFQN(sym *Symbol) string {
	return FQNOf(sym)
}

// FQNIs reports whether FQNOf(sym) is parent::leaf, comparing the owner scope
// chain against parent segment by segment without building the name.
func FQNIs(sym *Symbol, parent, leaf string) bool {
	if sym == nil || sym.Name != leaf {
		return false
	}
	rest := parent
	scope := sym.OwnerScope
	for scope != nil && scope.Owner() != nil {
		owner := scope.Owner()
		if owner.Named() {
			if rest == owner.Name {
				rest = ""
			} else if strings.HasSuffix(rest, fqnSeparator+owner.Name) {
				rest = rest[:len(rest)-len(owner.Name)-len(fqnSeparator)]
			} else {
				return false
			}
		}
		scope = owner.OwnerScope
	}
	return rest == ""
}

// FQNOf returns a symbol's fully-qualified name from its owner scope chain, so
// a caller holding a symbol but no index can still name it. An unnamed owner
// contributes no segment: a part nested in an anonymous part of Mid is Mid::inner.
func FQNOf(sym *Symbol) string {
	if sym == nil {
		return ""
	}

	// Collect the scope chain from the symbol up to the root, leaf first. A
	// nesting deeper than the array is rare, so it grows on the heap only then.
	var buf [16]string
	parts := buf[:0]
	parts = append(parts, sym.Name)
	size := len(sym.Name)
	scope := sym.OwnerScope
	for scope != nil && scope.Owner() != nil {
		owner := scope.Owner()
		if owner.Named() {
			parts = append(parts, owner.Name)
			size += len(owner.Name) + len(fqnSeparator)
		}
		scope = owner.OwnerScope
	}

	if len(parts) == 1 {
		return parts[0]
	}
	var out strings.Builder
	out.Grow(size)
	for i := len(parts) - 1; i >= 0; i-- {
		if i != len(parts)-1 {
			out.WriteString(fqnSeparator)
		}
		out.WriteString(parts[i])
	}
	return out.String()
}

// NameChain is the names FQNOf joins, outermost first: a symbol's own name
// after those of its named owners. Kept apart, they tell `'x::y'` from `x::y`.
func NameChain(sym *Symbol) []string {
	if sym == nil {
		return nil
	}
	names := []string{sym.Name}
	for scope := sym.OwnerScope; scope != nil && scope.Owner() != nil; scope = scope.Owner().OwnerScope {
		if owner := scope.Owner(); owner.Named() {
			names = append(names, owner.Name)
		}
	}
	slices.Reverse(names)
	return names
}

// HasFQN reports whether fqn is a fully-qualified name of sym, without building
// one: the last segment is sym's name or its short name (`SI::km` names
// kilometre), and the rest is compared against the owner chain from the end,
// skipping unnamed owners as FQNOf does.
func HasFQN(sym *Symbol, fqn string) bool {
	if sym == nil {
		return fqn == ""
	}
	if hasFQNAs(sym, fqn, sym.Name) {
		return true
	}
	short, ok := shortNamed(sym)
	return ok && short != sym.Name && hasFQNAs(sym, fqn, short)
}

// ShortNamed reports whether fqn reaches sym by its short name rather than its
// name: `SI::min` reaches the minute, which `SI::minute` names.
func ShortNamed(sym *Symbol, fqn string) bool {
	return sym != nil && !hasFQNAs(sym, fqn, sym.Name)
}

// shortNamed is sym's short name and whether it has one: as recorded, else as
// its declaration spells it.
func shortNamed(sym *Symbol) (string, bool) {
	if sym.HasShortName() {
		return sym.ShortName, true
	}
	id, _ := DeclIdent(sym.Decl)
	return id.ShortName, id.HasShortName()
}

// hasFQNAs is HasFQN with sym's last segment taken to be name.
func hasFQNAs(sym *Symbol, fqn, name string) bool {
	rest, scope := fqn, sym.OwnerScope
	for {
		if !strings.HasSuffix(rest, name) {
			return false
		}
		rest = rest[:len(rest)-len(name)]
		owner := namedOwner(scope)
		if owner == nil {
			return rest == ""
		}
		if !strings.HasSuffix(rest, fqnSeparator) {
			return false
		}
		rest = rest[:len(rest)-len(fqnSeparator)]
		name, scope = owner.Name, owner.OwnerScope
	}
}

// namedOwner returns the nearest named symbol owning scope or an ancestor of
// it, or nil at the document root.
func namedOwner(scope *Scope) *Symbol {
	for scope != nil && scope.Owner() != nil {
		if owner := scope.Owner(); owner.Named() {
			return owner
		}
		scope = scope.Owner().OwnerScope
	}
	return nil
}

// DocumentOfRoot returns the name of the document whose root scope this is, or
// "" for any other scope.
func (idx *Index) DocumentOfRoot(scope *Scope) string {
	idx.readDocument(idx.docOfRoot.at(scope))
	return idx.docOfRoot.at(scope)
}

// DocumentRoot returns the root scope for the named document, or nil.
func (idx *Index) DocumentRoot(name string) *Scope {
	idx.readDocument(name)
	return idx.docRoots.at(name)
}

// Documents returns the names of every document with a root scope, bundled
// library content included, sorted for deterministic iteration.
func (idx *Index) Documents() []string {
	idx.readAllNames()
	out := append([]string(nil), idx.docRoots.keys()...)
	sort.Strings(out)
	return out
}

// WorkspaceDocuments returns the names of the documents holding workspace
// content — every document with a root scope that is not marked as bundled
// library content — sorted for deterministic iteration.
func (idx *Index) WorkspaceDocuments() []string {
	idx.readAllNames()
	var out []string
	for _, name := range idx.docRoots.keys() {
		if !idx.libraryDocs.at(name).Tier.Library() {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// DocumentKind returns a document's recorded language, or infers it from its
// name when the document was added without an explicit language.
func (idx *Index) DocumentKind(name string) source.Kind {
	idx.readDocument(name)
	if kind, ok := idx.docKinds.get(name); ok {
		return kind
	}
	return source.KindOf(name)
}

// NewIndexFromDoc builds an Index containing a single document.
func NewIndexFromDoc(name string, root *ast.RootNamespace) *Index {
	idx := NewIndex()
	idx.AddDocument(name, root)
	return idx
}

// QualifiedIdentity is the qualified name identifying sym alone, "" when an
// owner or sym is unnamed or the name resolves to more than one symbol.
func (idx *Index) QualifiedIdentity(sym *Symbol) string {
	if idx == nil || sym == nil {
		return ""
	}
	// A start marker is registered under the name of the member it starts at, which is that member's identity.
	if !sym.Named() || IsFirstMarker(sym) {
		return ""
	}
	for scope := sym.OwnerScope; scope != nil && scope.Owner() != nil; scope = scope.Owner().OwnerScope {
		if !scope.Owner().Named() {
			return ""
		}
	}
	fqn := idx.GetFQN(sym)
	if !slices.Contains(idx.LookupQualifiedFrom(fqn, ""), sym) {
		return ""
	}
	return fqn
}
