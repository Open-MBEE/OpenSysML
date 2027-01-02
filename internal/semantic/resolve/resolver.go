package resolve

import (
	"math"
	"reflect"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/suggest"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// MemberLookup interface abstracts semantic model for inheritance-aware member resolution.
// Implemented by *semantics.Model.
type MemberLookup interface {
	// LookupMember searches for a member by name in sym's scope and inherited scopes.
	LookupMember(sym *symbols.Symbol, name string) (*symbols.Symbol, bool)
	// LookupContributedMember searches the inherited scopes only, skipping
	// what sym itself declares.
	LookupContributedMember(sym *symbols.Symbol, name string) (*symbols.Symbol, bool)
}

// supertypeProvider is the part of the semantic model that reports the features
// a declaration specializes, including the ones it redefines implicitly. A
// nameless parameter takes its name from the parameter it redefines, which only
// the model can match (KerML 7.3.4.5). *semantics.Model implements it.
type supertypeProvider interface {
	DirectSupertypes(sym *symbols.Symbol) []*symbols.Symbol
}

// endRedefinitionProvider is the part of the semantic model that reports whether an end of a
// type redefines a feature, by clause or by position. *semantics.Model implements it.
type endRedefinitionProvider interface {
	RedefinedByAnEnd(typ, feature *symbols.Symbol) bool
}

// supertypeClosureProvider is a supertypeProvider that also memoizes the
// transitive closure of those edges, breadth first; *semantics.Model is one.
type supertypeClosureProvider interface {
	AllSupertypes(sym *symbols.Symbol) []*symbols.Symbol
}

// invocationResultProvider is the part of the semantic model that reports the
// result parameter of a function or expression, inherited ones included, and
// whether calling a declaration evaluates one. *semantics.Model implements it.
type invocationResultProvider interface {
	ResultParameterOf(sym *symbols.Symbol) *symbols.Symbol
	Evaluates(sym *symbols.Symbol) bool
}

// metaclassProvider is the part of the semantic model that classifies an
// element by its library metaclass and decides conformance. *semantics.Model implements it.
type metaclassProvider interface {
	MetaclassOf(sym *symbols.Symbol) *symbols.Symbol
	Conforms(a, b *symbols.Symbol) bool
}

// maskChecker is the part of the semantic model that reports redefinition
// masking: which of a type's inheritable members it does not inherit because
// one of its features redefines them. *semantics.Model implements it.
// shortNamer knows the naming feature of a feature loaded from a library
// snapshot (KerML Feature::namingFeature); *semantics.Model is one.
type shortNamer interface {
	NamingFeatureOf(sym *symbols.Symbol) *symbols.Symbol
}

// impliedMemberLookuper answers the feature a type's notation implies under a name.
type impliedMemberLookuper interface {
	ImpliedMemberNamed(owner *symbols.Symbol, name string) *symbols.Symbol
}

type maskChecker interface {
	InheritanceMasked(sym, candidate *symbols.Symbol) bool
	InheritanceMaskedRedefining(sym, candidate *symbols.Symbol) bool
	InheritanceMaskedDeclaring(sym, declaring, candidate *symbols.Symbol) bool
	OwnDirectlyRedefined(sym, candidate *symbols.Symbol) bool
	NamingRedefiner(sym, masked *symbols.Symbol) *symbols.Symbol
	NamingRedefinerRedefining(sym, masked *symbols.Symbol) *symbols.Symbol
	OwnRedefinitionMasked(sym, candidate *symbols.Symbol) bool
	OwnNamingRedefiner(sym, masked *symbols.Symbol) *symbols.Symbol
}

// messageBaseLookuper is the part of the semantic model that names the library
// message a flow or message usage is one of whatever it declares.
// *semantics.Model implements it.
type messageBaseLookuper interface {
	MessageKindBases(sym *symbols.Symbol) []*symbols.Symbol
	FlowOwnsNoEnds(sym *symbols.Symbol) bool
	MessageGeneralEvent(sym, general *symbols.Symbol, name string) *symbols.Symbol
	MessageParameterRedefines(parameter, general *symbols.Symbol) bool
	MessageLibraryEvent(sym, event *symbols.Symbol) bool
	MessageGeneralParameter(sym *symbols.Symbol, name string) *symbols.Symbol
}

// elementFilterChecker is the part of the semantic model that decides an element
// filter: whether the element an import would surface is selected by the
// condition restricting it (KerML 8.2.4). A condition classifies a candidate by
// the metadata annotating it, which only the model knows.
// *semantics.Model implements it.
type elementFilterChecker interface {
	SatisfiesElementFilter(f symbols.ElementFilter, cand *symbols.Symbol) bool
}

// resolution is a memoized lookup outcome.
type resolution struct {
	sym *symbols.Symbol
	ok  bool
	// unfiltered marks a main-memo answer read with no filter, which the reference's own
	// site, reading under its filter, does not take and replaces.
	unfiltered bool
}

type featureChainKey struct {
	scope *symbols.Scope
	node  *ast.FeatureChainExpr
}

// modeMemoKey keys a lookup made in a non-default resolution mode: a filter
// condition's own names bypass the namespace's filters, and an `import all` or
// expose target reaches every membership. Such an answer is memoized apart from
// the ordinary one, which must never inherit it.
type modeMemoKey struct {
	at          ast.Node
	condition   bool
	allVisible  bool
	hide        ast.Node
	prefix      bool
	borrowedOut bool
}

// importVisit is one search of an import edge for a name: see Resolver.importVisits.
type importVisit struct {
	target, from *symbols.Scope
	name         string
	all          bool
}

// filteredMemoKey keys an answer read under a filter that is not qn's own site's:
// it holds for the declaration hidden, and never enters the main memo.
type filteredMemoKey struct {
	qn   *ast.QualifiedName
	decl ast.Node
}

// Resolver performs lazy name resolution over a symbol index, memoizing results
// keyed by the reference AST node and collecting diagnostics.
type Resolver struct {
	idx *symbols.Index
	// hidingInherited marks the scopes whose inherited names are being gathered.
	hidingInherited map[*symbols.Scope]bool
	memo            map[ast.Node]resolution
	modeMemo        map[modeMemoKey]resolution
	filtered        map[filteredMemoKey]resolution
	// resolving holds the depth (see enter) of each lookup on the stack, so a
	// re-entrant query of the same name fails instead of recursing.
	resolving map[ast.Node]int
	// generalizing is the generalization relationships whose targets are being
	// resolved, so a chain through the specializing feature itself does not recurse.
	generalizing map[*ast.Relationship]struct{}
	// featuring holds the depth of each featured-member lookup (featuredMember)
	// on the stack, whose scope walk may resolve the very chain that began it.
	featuring map[featuredKey]int
	// redefining holds the depth of each redefinition target being resolved,
	// whose generals are found by resolving the targets of other redefinitions.
	redefining map[*ast.QualifiedName]int
	// frames holds, per lookup on the stack, the shallowest depth a guard has
	// cut a query short for since the lookup began (see leave).
	frames []int
	// featureChains are resolved per scope because a chain's leading operand
	// can resolve differently in different document scopes.
	featureChains map[featureChainKey]resolution
	parts         map[*ast.QualifiedName][]*symbols.Symbol
	// aliasNames are the alias memberships a segment's name went through, kept
	// beside parts: the segment reaches the aliased element, and a consumer that
	// asks about the name written (a rename) needs the alias too.
	aliasNames map[*ast.QualifiedName][]*symbols.Symbol
	// endpoints are the vertices transition endpoints resolve to, memoized per
	// name node: lowering consumes what this tier resolved (see ResolveEndpoint).
	endpoints map[*ast.QualifiedName]resolution
	// initials are the body members `first x` names, memoized per node: a name
	// no member of the body answers to is a label the node declares.
	initials map[*ast.InitialNode]*symbols.Symbol
	// imports are the import declarations of a namespace-bearing node, found once
	// and kept: see (*Resolver).importsOf.
	imports          map[ast.Node][]*ast.Import
	importStack      map[*ast.Import]bool
	resolvingImports map[*ast.Import]bool
	// importVisits are the import searches that found nothing in the lookup in
	// progress (issue #633), each with its cuts; importDepth is the nesting.
	importVisits map[importVisit][][]*symbols.Scope
	importDepth  int
	// importPath is the excluded set of KerML 8.3.2.4.5, the namespaces being
	// read; importHits and importSeen record cuts and entries (routeDepsSince).
	importPath []*symbols.Scope
	// plainRead is set while the read in progress is over a plain region (plainRegion).
	plainRead bool
	// plainWork is the storage plainRegion works in, nil while a call holds it.
	plainWork *plainRegionReader
	// importNames names the leading scopes of importPath as the index does.
	importNames []string
	importHits  []*symbols.Scope
	importSeen  []*symbols.Scope
	importMarks int
	// enumMembers memoizes each import edge's members within one enumeration (issue
	// #633), per route; enumKept/enumResults keep uncut ones across enumerations, journaled.
	enumMembers map[enumEdge][]keptMembers
	enumDepth   int
	enumKept    map[enumEdge]keptMembers
	enumResults map[enumResult]keptMembers
	enumCut     int
	Diagnostics []Diagnostic
	// Unhinted leaves the suggestions out of unresolved-reference diagnostics, for a caller that reads none.
	Unhinted bool
	// quiet is nonzero while a lookup is made on behalf of a semantic query
	// rather than a reference in the document being resolved.
	quiet int
	// inCondition is nonzero while a filter condition's own names are resolved,
	// which the condition does not filter.
	inCondition int
	// columnChains is nonzero while a Column's expression argument resolves:
	// a chain there may be a member path on the row, not a document reference.
	columnChains int
	// elsewhere is nonzero while names are read in scopes their reader chose (see Elsewhere).
	elsewhere int
	// readElsewhere is what each name read under Elsewhere last read, for the
	// readers of its segments until the outermost Elsewhere returns.
	readElsewhere map[*ast.QualifiedName]Reading
	// allVisible is nonzero while the target of an `import all` (or of an
	// expose) is resolved, which reaches every membership, not the visible ones.
	allVisible int
	// trial is the name a ProbeReading is reading, whose segment records a
	// failed probe keeps: the reader wants what each segment reached.
	trial *ast.QualifiedName
	// nsFilters are the `filter` members of a namespace, extracted once per scope.
	nsFilters map[*symbols.Scope][]symbols.ElementFilter
	// viewFilters memoizes the conditions a view inherits from the views it
	// specializes; viewFiltersInProgress cuts the re-entrant query short.
	viewFilters           map[*symbols.Scope][]symbols.ElementFilter
	viewFiltersInProgress map[*symbols.Scope]bool
	// payloads are the accept-node payloads a scope's body shares, collected
	// once per scope: see (*Resolver).acceptPayload.
	payloads map[*symbols.Scope]map[string]*symbols.Symbol
	// implicitParams are the anonymous members of a scope that may be named by
	// an implicit redefinition, collected once per scope: see implicitParameters.
	implicitParams map[*symbols.Scope][]*symbols.Symbol
	// derivedNamed are the members of a scope that take their names from a
	// naming feature and declare no short name, whose effective short name is
	// therefore that feature's.
	derivedNamed map[*symbols.Scope][]*symbols.Symbol
	// importTargets are the namespaces imports resolved to, one per import.
	// Only a hit is kept (a miss may only mean sibling imports were suspended),
	// and never one found while a filter condition resolves (InCondition);
	// the OMG pilot likewise resolves an import's target once, as a linked
	// cross-reference. Without it, resolving each of n sibling imports searched
	// the others' unresolved targets in every order (issue #636).
	importTargets map[*ast.Import]resolution
	// importLeads are what the first segments of imports' targets name, kept as
	// importTargets are; leadOf is the import whose target is being resolved.
	importLeads map[*ast.Import]*symbols.Symbol
	leadOf      *ast.Import
	// startedFor is the reference being resolved that reads a `first x;` start marker as the
	// member it starts at: an alias target or a redefinition target (resolveStarted).
	startedFor *ast.QualifiedName
	// leadPassed holds once the leading segment of leadOf's target was looked
	// up past another import that is resolving and may yet bind it.
	leadPassed bool
	// passedTargets holds the targets so read, until no import is resolving.
	passedTargets map[*ast.Import]*symbols.Symbol
	// collisions memoizes, per namespace, what its imports bring and the
	// memberships hidden among them: see (*Resolver).importedCollisions.
	// colliding marks the namespaces whose collisions are being computed.
	collisions map[*symbols.Scope]*importCollisions
	colliding  map[*symbols.Scope]bool
	// cycle is the cycle of imports being settled, nil outside one: see (*Resolver).settleCycle.
	cycle *importCycle
	// shared is the collisions memo the batch this resolver analyzes for
	// shares, nil outside one; captures are the read captures open for the
	// computations it may settle into shared (see SharedCollisions).
	shared   *SharedCollisions
	captures []*readCapture
	// below memoizes hidesBelow: whether a namespace or one its imports
	// re-export from hides any imported membership.
	below map[*symbols.Scope]bool
	// bringing marks the namespaces one importBrings search has asked, so a
	// cycle of re-exports is asked once per search.
	bringing map[*symbols.Scope]bool
	// provisional holds, while collisions are being computed, those of the
	// namespaces met on the way that could not be settled: each is computed
	// once per outermost computation and dropped when it ends, or computed
	// again once an import it passed over as pending has resolved.
	provisional map[*symbols.Scope]provisionalCollisions
	// belowCut holds the namespaces whose hidesBelow walk a collision
	// computation in progress cut; dropped, like provisional, when it ends.
	belowCut map[*symbols.Scope]bool
	// collisionCut is set when a collision computation met one in progress,
	// so what it computed is not memoized.
	collisionCut bool
	// redefined memoizes the features a declaration redefines, explicitly or as
	// an end: see (*Resolver).redefinedFeatures.
	redefined map[*symbols.Symbol][]*symbols.Symbol
	// bodyOwners memoizes the metadata definition owning an annotation body
	// scope the document pass has not stamped: see (*Resolver).scopeOwner.
	bodyOwners map[*symbols.Scope]*symbols.Symbol
	// effNames memoizes whether a feature named by a redefinition binds that
	// name: see (*Resolver).BindsName.
	effNames map[*symbols.Symbol]bool
	// shortNames memoizes the short name a feature derives from its naming
	// feature, owned by the feature's document; shortNaming is the outermost
	// derivation under way: see derivedShortName.
	shortNames  map[*symbols.Symbol]string
	shortNaming *shortNaming
	model       MemberLookup // Optional *semantics.Model for inheritance-aware member lookup
	// naming holds the features whose effective names are being computed, each
	// at the depth of its lookup, for cycle detection.
	naming map[*symbols.Symbol]int
	// waiting holds the naming answers a guard cut short, under the depth of
	// the lookup each waits on: see waitingNames.
	waiting map[int]*waitingNames
	// inheritedImports are the declarations whose supertypes' imports are being
	// searched, so a specialization cycle ends the walk.
	inheritedImports map[*symbols.Symbol]bool
	// constraintRefs are the requirements referenced by the require/assume
	// members whose bodies are being walked, innermost last: such a body may
	// redefine a feature of the requirement it references by plain name.
	constraintRefs []constraintRef
	// aliasTargets memoizes the canonical target of each alias. A separate
	// resolving set makes cycles fail without recursing indefinitely.
	// aliasLed is set when the import target last read missed for an alias whose
	// own target is not yet known (importTargetOf).
	aliasLed       bool
	aliasTargets   map[*symbols.Symbol]resolution
	resolvingAlias map[*symbols.Symbol]bool
	// passing is set while InDocument runs a document's analysis; redirected counts the quiet
	// lookups under way that read another document's reference for it.
	passing    bool
	redirected int
	// missedAside are those lookups that failed once the document's own names are resolved, kept
	// until its analysis ends so its later passes read an alias of theirs as naming nothing.
	missedAside map[*ast.QualifiedName]bool
	// aliasMisses are the aliases that missed for now, cutMisses those waiting
	// on a lookup, by its depth: see suspend, resume and leave.
	aliasMisses map[*symbols.Symbol]aliasMiss
	cutMisses   map[int][]*symbols.Symbol
	// suggestions are the spellings an unresolvable name may have meant, kept
	// per name and scope; names is the index's name table they are looked up in.
	// suggesting holds the suggestions being scored, so scoring one cannot
	// recurse into scoring itself.
	suggestions map[suggestKey]suggestion
	names       *suggest.Table
	suggesting  map[suggestKey]bool
	// probing holds the member hints being computed, for the same reason.
	probing map[memberKey]bool
	// document is the document ResolveDocument is resolving, so a reference
	// reached in another one is not reported against it (see foreignScope).
	document          string
	reportedQualified map[*ast.QualifiedName]bool
	// ambiguities are the candidate counts of the qualified names that failed
	// by naming several elements, so a consumer can tell that apart from none.
	ambiguities map[*ast.QualifiedName]int
	// readings are the answers to qualified names read in a chosen scope, kept
	// apart from the written name's memo: see ReadQualified.
	readings map[readingKey]Reading
	// valuesInProgress are the usages whose value expression is being read for
	// the type it names, so a value naming its own feature ends the walk.
	valuesInProgress map[*ast.Usage]bool
	// invocationNames are the names invocations call, whose last segment may
	// denote several declarations: see ResolveInvocationName.
	invocationNames map[*ast.QualifiedName]bool
	// invocationScopes are the scopes the called names were read in, for a reader
	// selecting among what a name denotes from its call site after the walk.
	invocationScopes map[*ast.QualifiedName]*symbols.Scope
	// stack are the frames in progress, innermost last; cur is the innermost
	// document frame, which reads and dependencies are recorded on (frames.go).
	stack      []*frame
	cur        *frame
	scratching int
	// owners are the documents' frames once Track was called, nil before;
	// dependents[d] are the documents whose frames depend on d's.
	owners     map[string]*frame
	dependents map[string]map[string]bool
}

// memoSizeExempt are the Resolver's map fields MemoSize leaves out: the guards
// held only while a walk is in progress, and the document frame bookkeeping.
var memoSizeExempt = map[string]bool{
	"resolving": true, "featuring": true, "redefining": true, "importStack": true,
	"resolvingImports": true, "importVisits": true, "viewFiltersInProgress": true,
	"colliding": true, "naming": true, "resolvingAlias": true, "missedAside": true, "aliasMisses": true, "cutMisses": true, "suggesting": true,
	"probing": true, "valuesInProgress": true, "owners": true, "dependents": true,
}

// MemoSize is the number of entries this resolver retains across walks: every
// map it holds but the exempt ones, so a table added later is counted too.
func (r *Resolver) MemoSize() int {
	size := 0
	fields := reflect.ValueOf(r).Elem()
	for i := range fields.NumField() {
		if field := fields.Field(i); field.Kind() == reflect.Map && !memoSizeExempt[fields.Type().Field(i).Name] {
			size += field.Len()
		}
	}
	return size
}

// New creates a resolver over the given index.
func New(idx *symbols.Index) *Resolver {
	return &Resolver{
		idx:                   idx,
		memo:                  map[ast.Node]resolution{},
		modeMemo:              map[modeMemoKey]resolution{},
		filtered:              map[filteredMemoKey]resolution{},
		resolving:             map[ast.Node]int{},
		generalizing:          map[*ast.Relationship]struct{}{},
		redefining:            map[*ast.QualifiedName]int{},
		featureChains:         map[featureChainKey]resolution{},
		parts:                 map[*ast.QualifiedName][]*symbols.Symbol{},
		aliasNames:            map[*ast.QualifiedName][]*symbols.Symbol{},
		endpoints:             map[*ast.QualifiedName]resolution{},
		initials:              map[*ast.InitialNode]*symbols.Symbol{},
		imports:               map[ast.Node][]*ast.Import{},
		importStack:           map[*ast.Import]bool{},
		enumMembers:           map[enumEdge][]keptMembers{},
		enumKept:              map[enumEdge]keptMembers{},
		enumResults:           map[enumResult]keptMembers{},
		resolvingImports:      map[*ast.Import]bool{},
		naming:                map[*symbols.Symbol]int{},
		waiting:               map[int]*waitingNames{},
		valuesInProgress:      map[*ast.Usage]bool{},
		nsFilters:             map[*symbols.Scope][]symbols.ElementFilter{},
		viewFilters:           map[*symbols.Scope][]symbols.ElementFilter{},
		viewFiltersInProgress: map[*symbols.Scope]bool{},
		payloads:              map[*symbols.Scope]map[string]*symbols.Symbol{},
		implicitParams:        map[*symbols.Scope][]*symbols.Symbol{},
		derivedNamed:          map[*symbols.Scope][]*symbols.Symbol{},
		importTargets:         map[*ast.Import]resolution{},
		importLeads:           map[*ast.Import]*symbols.Symbol{},
		passedTargets:         map[*ast.Import]*symbols.Symbol{},
		collisions:            map[*symbols.Scope]*importCollisions{},
		colliding:             map[*symbols.Scope]bool{},
		below:                 map[*symbols.Scope]bool{},
		bringing:              map[*symbols.Scope]bool{},
		importVisits:          map[importVisit][][]*symbols.Scope{},
		redefined:             map[*symbols.Symbol][]*symbols.Symbol{},
		bodyOwners:            map[*symbols.Scope]*symbols.Symbol{},
		effNames:              map[*symbols.Symbol]bool{},
		shortNames:            map[*symbols.Symbol]string{},

		suggestions: map[suggestKey]suggestion{},
		suggesting:  map[suggestKey]bool{},
		probing:     map[memberKey]bool{},

		inheritedImports:  map[*symbols.Symbol]bool{},
		aliasTargets:      map[*symbols.Symbol]resolution{},
		resolvingAlias:    map[*symbols.Symbol]bool{},
		missedAside:       map[*ast.QualifiedName]bool{},
		aliasMisses:       map[*symbols.Symbol]aliasMiss{},
		cutMisses:         map[int][]*symbols.Symbol{},
		reportedQualified: map[*ast.QualifiedName]bool{},
		invocationNames:   map[*ast.QualifiedName]bool{},
		invocationScopes:  map[*ast.QualifiedName]*symbols.Scope{},
		ambiguities:       map[*ast.QualifiedName]int{},
		readings:          map[readingKey]Reading{},
	}
}

// recordPart stores the symbol a single segment of a qualified name resolves to.
// Per-segment results are kept here rather than on the AST, which stays
// immutable after parsing so that concurrent readers may share it.
func (r *Resolver) recordPart(qn *ast.QualifiedName, i int, sym *symbols.Symbol) {
	r.resolvedPart(qn, i, sym)
}

// resolvedPart records what segment i of qn named and returns the element it
// reaches: a name bound by an alias reaches the aliased element (see
// AliasedElement), and the alias itself is kept in aliasNames.
func (r *Resolver) resolvedPart(qn *ast.QualifiedName, i int, sym *symbols.Symbol) *symbols.Symbol {
	element := r.AliasedElement(sym)
	if qn == nil || i < 0 || i >= len(qn.Parts) {
		return element
	}
	// A walk's own record is the newer answer to the readers of qn's segments.
	delete(r.readElsewhere, qn)
	syms, ok := r.parts[qn]
	if !ok {
		syms = make([]*symbols.Symbol, len(qn.Parts))
		journalNew(r, r.parts, qn, qn)
		r.parts[qn] = syms
	}
	syms[i] = element
	aliases, ok := r.aliasNames[qn]
	if element != sym && !ok {
		aliases, ok = make([]*symbols.Symbol, len(qn.Parts)), true
		journalNew(r, r.aliasNames, qn, qn)
		r.aliasNames[qn] = aliases
	}
	if ok {
		// A walk reaching no alias drops the one an earlier walk went through.
		aliases[i] = nil
		if element != sym {
			aliases[i] = sym
		}
	}
	return element
}

// whereWritten runs f outside Elsewhere: a declaration's own names (an import's target,
// an alias's, a document's) are read where they are written, whoever's lookup reaches them.
func (r *Resolver) whereWritten(f func()) {
	defer func(outer int) { r.elsewhere = outer }(r.elsewhere)
	r.elsewhere = 0
	f()
}

// segments returns what each segment of qn reached and the alias memberships it was written
// as: those of qn's last read under Elsewhere, else those the written name holds.
func (r *Resolver) segments(qn *ast.QualifiedName) (parts, aliases []*symbols.Symbol) {
	if rd, read := r.readElsewhere[qn]; read && r.elsewhere > 0 {
		return rd.parts, rd.aliases
	}
	return r.parts[qn], r.aliasNames[qn]
}

// PartSymbol returns the symbol the i-th segment of qn resolved to during a
// previous resolution by this resolver. Callers that need intermediate
// resolutions of a qualified name (a hover over `A::B` in `A::B::C`, say) read
// them here.
func (r *Resolver) PartSymbol(qn *ast.QualifiedName, i int) (*symbols.Symbol, bool) {
	syms, _ := r.segments(qn)
	if i < 0 || i >= len(syms) || syms[i] == nil {
		return nil, false
	}
	return syms[i], true
}

// EndSymbol returns what the edge end qn resolved to: the vertex a transition
// end was judged as, or otherwise its last segment's symbol.
func (r *Resolver) EndSymbol(qn *ast.QualifiedName) (*symbols.Symbol, bool) {
	if res, done := r.endpoints[qn]; done {
		return res.sym, res.ok
	}
	return r.PartSymbol(qn, len(qn.Parts)-1)
}

// resolveInitial binds `first x` to the member of the body x names, if any:
// lowering starts the flow there instead of at the node (see lower). A name no
// declared member bears reaches an inherited one, so `first start` links the
// start the owner inherits; a member of an enclosing body is not a start.
func (r *Resolver) resolveInitial(scope *symbols.Scope, n *ast.InitialNode) {
	if !n.Named() {
		return
	}
	sym, ok := memberPastLabels(scope, n.Name())
	if !ok {
		sym, ok = r.inheritedMember(scope.Owner(), n.Name())
	}
	if ok {
		journalNew(r, r.initials, n, n)
		r.initials[n] = sym
	}
}

// memberPastLabels is the member of scope that name reaches past the labels
// initial nodes declare; false where only a label bears it.
func memberPastLabels(scope *symbols.Scope, name string) (*symbols.Symbol, bool) {
	var members []*symbols.Symbol
	for _, sym := range scope.LookupLocalAll(name) {
		if _, label := sym.Decl.(*ast.InitialNode); label || symbols.IsFirstMarker(sym) {
			continue
		}
		members = append(members, sym)
	}
	if len(members) == 0 {
		return nil, false
	}
	return symbols.PreferDeclared(members)[0], true
}

// InitialSymbol returns the member the initial node's name resolved to: the
// one a start marker binds to, or the source a succession's `first` refers
// to; false where the name is a label the node itself declares.
func (r *Resolver) InitialSymbol(n *ast.InitialNode) (*symbols.Symbol, bool) {
	if sym, ok := r.initials[n]; ok {
		return sym, true
	}
	if n.First == nil {
		return nil, false
	}
	return r.EndSymbol(n.First)
}

// ResolveInitial is InitialSymbol for a start marker reached before the walk
// resolved its body: the marker is bound on demand in the scope that owns it.
func (r *Resolver) ResolveInitial(scope *symbols.Scope, n *ast.InitialNode) (*symbols.Symbol, bool) {
	if sym, ok := r.initials[n]; ok {
		return sym, true
	}
	if scope == nil || n.Successor != nil {
		return nil, false
	}
	r.resolveInitial(scope, n)
	sym, ok := r.initials[n]
	return sym, ok
}

// ResolveInitialMember is the member a `first name;` marker of scope's body binds to
// (see resolveInitial), for a recorded marker that kept no declaration.
func (r *Resolver) ResolveInitialMember(scope *symbols.Scope, name string) (*symbols.Symbol, bool) {
	if scope == nil || name == "" {
		return nil, false
	}
	if sym, ok := memberPastLabels(scope, name); ok {
		return sym, true
	}
	// An inherited start marker bearing the name is a label too, not the start.
	if sym, ok := r.inheritedMember(scope.Owner(), name); ok && !symbols.IsFirstMarker(sym) {
		return sym, true
	}
	return nil, false
}

// PartAlias returns the alias membership the i-th segment of qn was written as,
// where the name it wrote is an alias of the element PartSymbol reports.
func (r *Resolver) PartAlias(qn *ast.QualifiedName, i int) (*symbols.Symbol, bool) {
	_, aliases := r.segments(qn)
	if i < 0 || i >= len(aliases) || aliases[i] == nil {
		return nil, false
	}
	return aliases[i], true
}

// PartName returns the symbol whose name the i-th segment of qn wrote: the alias
// membership when it was written as an alias name, else the element it reached.
func (r *Resolver) PartName(qn *ast.QualifiedName, i int) (*symbols.Symbol, bool) {
	if alias, ok := r.PartAlias(qn, i); ok {
		return alias, true
	}
	return r.PartSymbol(qn, i)
}

// Index returns the symbol index this resolver operates over.
func (r *Resolver) Index() *symbols.Index {
	return r.idx
}

// lookupMember resolves name as a member of sym — declared by it or inherited
// from what it specializes or is typed by — from the semantic model when one
// is attached, else from the relationships sym declares, where a member hide
// covers does not stop the walk short of what a general offers.
func (r *Resolver) lookupMember(sym *symbols.Symbol, name string, hide *refFilter) (*symbols.Symbol, bool) {
	return r.lookupMemberThrough(sym, name, hide, nil)
}

// lookupMemberThrough is lookupMember reading only the imports of sym that
// visible admits, every one when it is nil.
func (r *Resolver) lookupMemberThrough(sym *symbols.Symbol, name string, hide *refFilter, visible func(*ast.Import) bool) (*symbols.Symbol, bool) {
	found, ok, _ := r.memberThrough(sym, name, hide, visible)
	return found, ok
}

// memberThrough is lookupMemberThrough, reporting as well whether it read every
// import of sym for name and none held it.
func (r *Resolver) memberThrough(sym *symbols.Symbol, name string, hide *refFilter, visible func(*ast.Import) bool) (*symbols.Symbol, bool, bool) {
	if sym == nil {
		return nil, false, false
	}
	if r.model == nil {
		found, ok := r.featureOf(sym, name, newFeatureWalk(hide))
		return found, ok, false
	}
	if found, ok := r.model.LookupMember(sym, name); ok {
		return found, true, false
	}
	if sym.Scope == nil {
		return nil, false, false
	}
	for _, imp := range r.scopeImports(sym.Scope) {
		if r.resolvingImports[imp] || (visible != nil && !visible(imp)) {
			continue
		}
		if !r.importPrefixAvailable(sym.Scope, imp, name) {
			continue
		}
		if found, ok := r.matchImport(sym.Scope, imp, name); ok {
			return found, true, false
		}
	}
	return nil, false, visible == nil
}

// inheritedMember resolves name as a member sym inherits, or the feature of sym
// named by redefining that member (KerML 8.3.3.1.10).
func (r *Resolver) inheritedMember(sym *symbols.Symbol, name string) (*symbols.Symbol, bool) {
	found, ok := r.lookupContributedMember(sym, name, nil)
	if !ok || !visibleAsInheritedMember(sym, found) {
		return nil, false
	}
	return r.inheritedAs(sym, found)
}

// lookupContributedMember resolves name as a member sym inherits or
// reference-subsets, ignoring the members sym declares itself and those hide
// covers: the first source contributing one the reference may see answers.
func (r *Resolver) lookupContributedMember(sym *symbols.Symbol, name string, hide *refFilter) (*symbols.Symbol, bool) {
	if found := r.contributedMembers(sym, name, hide); len(found) > 0 {
		return found[0], true
	}
	return nil, false
}

// contributedMembers returns, in source order, every member lookupContributedMember may answer with.
func (r *Resolver) contributedMembers(sym *symbols.Symbol, name string, hide *refFilter) []*symbols.Symbol {
	if r.model == nil || sym == nil {
		return nil
	}
	all, ok := r.model.(contributedMembersLookuper)
	if hide == nil || !ok {
		if found, ok := r.model.LookupContributedMember(sym, name); ok && !hide.hides(found) {
			return []*symbols.Symbol{found}
		}
		return nil
	}
	return hide.without(all.LookupContributedMembers(sym, name))
}

// SetModel attaches a semantic model for inheritance-aware member resolution.
// Must be called before resolving feature chains if inherited members are needed.
// settledProvider is a model that knows when the answers it gives — the
// element filters it evaluates — are partial, its `about` index being built.
type settledProvider interface {
	AboutBuilding() bool
}

// settled reports whether an enumeration read now may be kept: not while the
// model's answers to its filters are partial.
func (r *Resolver) settled() bool {
	model, ok := r.model.(settledProvider)
	return !ok || !model.AboutBuilding()
}

func (r *Resolver) SetModel(model MemberLookup) {
	r.model = model
	clear(r.enumKept)
	clear(r.enumResults)
}

// ResolveQualified resolves a qualified-name reference against the given scope.
// scope may be nil to resolve purely from the global index / document root.
// Later tasks implement the walk; this skeleton reports unresolved.
func (r *Resolver) ResolveQualified(scope *symbols.Scope, qn *ast.QualifiedName) (*symbols.Symbol, bool) {
	return r.resolveQualified(scope, qn, nil)
}

// Enter begins a lookup that memoizes its answer and returns its depth, which
// the guard protecting it passes to CutShort. A nil resolver has no lookups to
// cut short, so its every answer is settled.
func (r *Resolver) Enter() int {
	if r == nil {
		return 1
	}
	r.frames = append(r.frames, math.MaxInt)
	return len(r.frames)
}

// aliasMiss is an alias that missed for now: until is the depth of the lookup
// it waits on, if any, and named whether its own target reference resolved.
type aliasMiss struct {
	until int
	named bool
}

// Leave ends the innermost lookup and reports whether its answer is settled: no
// guard cut a query short for a lookup outside it, so it saw every member.
func (r *Resolver) Leave() bool {
	return r.leave(false)
}

// leaveWaiting is Leave reporting the depth of the lookup an unsettled answer
// waits on, and zero for a settled one.
func (r *Resolver) leaveWaiting() int {
	depth := len(r.frames)
	cut := r.frames[depth-1]
	if r.leave(false) {
		return 0
	}
	return cut
}

// missAlias records that sym missed for now.
func (r *Resolver) missAlias(sym *symbols.Symbol, miss aliasMiss) {
	r.aliasMisses[sym] = miss
	if miss.until > 0 {
		r.cutMisses[miss.until] = append(r.cutMisses[miss.until], sym)
	}
}

// forgetAliasMisses has every alias that missed for now read afresh.
func (r *Resolver) forgetAliasMisses() {
	clear(r.aliasMisses)
	clear(r.cutMisses)
}

// leave is Leave for a lookup that found nothing when nothing is set, which
// settles the aliases that missed waiting on it.
func (r *Resolver) leave(nothing bool) bool {
	if r == nil {
		return true
	}
	depth := len(r.frames)
	cut := r.frames[depth-1]
	r.frames = r.frames[:depth-1]
	if depth > 1 && cut < r.frames[depth-2] {
		r.frames[depth-2] = cut
	}
	delete(r.waiting, depth)
	missed := r.cutMisses[depth]
	delete(r.cutMisses, depth)
	for _, sym := range missed {
		miss := r.aliasMisses[sym]
		switch {
		case cut < depth:
			r.missAlias(sym, aliasMiss{until: cut, named: miss.named})
		case !nothing || !miss.named:
			delete(r.aliasMisses, sym)
		case len(r.resolvingImports) > 0:
			r.aliasMisses[sym] = aliasMiss{named: true}
		default:
			delete(r.aliasMisses, sym)
			journalNew(r, r.aliasTargets, sym, sym.Decl)
			r.aliasTargets[sym] = resolution{}
		}
	}
	return cut >= depth
}

// CutShort records that a guard cut a query short for the lookup at depth.
func (r *Resolver) CutShort(depth int) {
	if r == nil {
		return
	}
	if top := len(r.frames) - 1; top >= 0 && depth < r.frames[top] {
		r.frames[top] = depth
	}
}

// resolveQualified is ResolveQualified with an optional filter hiding the
// bindings a reference subsetting's own borrowed name contributes.
func (r *Resolver) resolveQualified(scope *symbols.Scope, qn *ast.QualifiedName, hide *refFilter) (*symbols.Symbol, bool) {
	if qn == nil {
		return nil, false
	}
	r.EnterDoc(symbols.DocNameOf(scope))
	defer r.LeaveDoc()
	if r.foreignScope(scope) {
		var sym *symbols.Symbol
		var ok bool
		r.redirected++
		r.aside(func() { sym, ok = r.resolveQualified(scope, qn, hide) })
		r.redirected--
		return sym, ok
	}
	// A filter that skips the naming target or the borrowed name is the one qn's own
	// site resolves it under, so its answer is qn's and replaces an unfiltered one.
	cacheMain := hide == nil || hide.skipNamingTarget || hide.skipBorrowedName
	if r.elsewhere > 0 && hide != nil {
		// A filter belongs to the declaration that writes qn, so scope is where qn is written.
		var sym *symbols.Symbol
		var ok bool
		r.whereWritten(func() { sym, ok = r.resolveQualified(scope, qn, hide) })
		return sym, ok
	}
	if r.elsewhere > 0 {
		rd := r.ReadQualified(scope, qn)
		r.readElsewhere[qn] = rd
		return r.found(rd.resolution())
	}
	if res, done := r.memoizedQualified(qn, hide, cacheMain); done {
		return r.found(res)
	}
	mode, keyed := r.modeKey(qn, hide)
	if keyed {
		if res, done := r.modeMemo[mode]; done {
			return r.found(res)
		}
	}
	if depth := r.resolving[qn]; depth != 0 {
		r.CutShort(depth)
		return nil, false
	}
	res, settled := r.readQualifiedPastAlias(scope, qn, hide)
	if !settled || (r.leadPassed && r.leadOf.Imported == qn) {
		return r.found(res)
	}
	// A failure met during a semantic query is not memoized: the reference it
	// belongs to must still report when its own document is resolved.
	if keyed && (res.ok || r.quiet == 0) {
		journalNew(r, r.modeMemo, mode, qn)
		r.modeMemo[mode] = res
	}
	if (res.ok || r.quiet == 0) && r.allVisible == 0 {
		r.memoizeQualified(qn, hide, cacheMain, res)
	} else if !res.ok && cacheMain && hide == nil && r.allVisible == 0 && r.pastOwnNames() {
		r.missedAside[qn] = true
	}
	return r.found(res)
}

// pastOwnNames reports that the lookup under way is another document's reference, read for the
// analysis of one whose own names are resolved already.
func (r *Resolver) pastOwnNames() bool {
	return r.passing && r.document == "" && r.redirected > 0 && r.quiet == r.redirected
}

// filteredKey keys the memo of a qualified name read under a filter the main memo does not serve.
func filteredKey(qn *ast.QualifiedName, hide *refFilter) filteredMemoKey {
	return filteredMemoKey{qn: qn, decl: hide.decl}
}

// memoizedQualified is the settled answer for qn under hide, when one is kept.
func (r *Resolver) memoizedQualified(qn *ast.QualifiedName, hide *refFilter, cacheMain bool) (resolution, bool) {
	if cacheMain {
		if r.elsewhere > 0 {
			return resolution{}, false
		}
		res, done := r.memo[qn]
		if !done && hide == nil && r.missedAside[qn] {
			return resolution{}, true
		}
		return res, done && (hide == nil || !res.unfiltered)
	}
	res, done := r.filtered[filteredKey(qn, hide)]
	return res, done
}

// memoizeQualified keeps the settled answer for qn under hide.
func (r *Resolver) memoizeQualified(qn *ast.QualifiedName, hide *refFilter, cacheMain bool, res resolution) {
	if cacheMain {
		if res.ok || hide == nil {
			res.unfiltered = hide == nil
			r.memoize(qn, res)
		}
		return
	}
	key := filteredKey(qn, hide)
	journalNew(r, r.filtered, key, qn)
	r.filtered[key] = res
}

// readQualifiedPastAlias walks qn from scope; settled reports that the answer holds beyond this read. A reference
// through an alias waits for the alias's own target, read here only when no lookup it may wait on is under way.
func (r *Resolver) readQualifiedPastAlias(scope *symbols.Scope, qn *ast.QualifiedName, hide *refFilter) (res resolution, settled bool) {
	read := func() (resolution, bool) {
		r.resolving[qn] = r.Enter()
		// A feature that took its name from qn is never what qn names.
		res := r.walkQualified(scope, qn, hide.hiding(qn))
		delete(r.resolving, qn)
		// An alias standing for itself until its target is known answers this read only.
		pending := r.aliasPending(res.sym)
		return res, r.leave(!res.ok || r.aliasMissed(res.sym)) && !pending
	}
	res, settled = read()
	alias := res.sym
	if !r.aliasUnread(alias) {
		return res, settled
	}
	switch {
	case len(r.frames) > 0 || len(r.resolvingImports) > 0:
		settled = false
	case !r.resolvingAlias[alias]:
		r.resolvingAlias[alias] = true
		if end, _ := r.recordedAliasEnd(alias); end != nil && alias.Recorded() {
			r.AliasTarget(end)
		} else {
			r.AliasTarget(alias)
		}
		delete(r.resolvingAlias, alias)
		res, settled = read()
		settled = settled && !r.aliasUnread(res.sym)
	}
	return res, settled
}

// ResolveName resolves a single-segment (unqualified) reference from the given
// scope. The at node keys the memo table.
func (r *Resolver) ResolveName(scope *symbols.Scope, name string, at ast.Node) (*symbols.Symbol, bool) {
	r.EnterDoc(symbols.DocNameOf(scope))
	defer r.LeaveDoc()
	if r.foreignScope(scope) {
		var sym *symbols.Symbol
		var ok bool
		r.aside(func() { sym, ok = r.ResolveName(scope, name, at) })
		return sym, ok
	}
	if at != nil && r.elsewhere == 0 {
		if res, done := r.memo[at]; done {
			return r.found(res)
		}
	}
	mode, keyed := r.modeKey(at, nil)
	if keyed {
		if res, done := r.modeMemo[mode]; done {
			return r.found(res)
		}
	}
	r.Enter()
	res := r.walkUnqualified(scope, name)
	settled := r.Leave()
	res.sym = r.AliasedElement(res.sym)
	if r.AliasNamesNothing(res.sym) {
		res = resolution{}
	}
	// A result found with the boundary lifted for an enclosing `import all` is
	// not what this reference resolves to in general, so it is not memoized.
	if keyed && (res.ok || r.quiet == 0) && settled {
		journalNew(r, r.modeMemo, mode, at)
		r.modeMemo[mode] = res
	}
	if (res.ok || r.quiet == 0) && r.allVisible == 0 && settled {
		r.memoize(at, res)
	}
	// A quiet lookup reports nothing, so the hint and the fixes are not worked out for it.
	if !res.ok && r.quiet == 0 {
		r.report(Diagnostic{
			Span:    spanOf(at),
			Message: r.unresolvedMessage(scope, name, at),
			Code:    CodeUnresolved,
			Fixes:   r.unresolvedFixes(scope, name, at),
		})
	}
	return r.found(res)
}

// report records a diagnostic, unless the lookup that produced it was made for
// a semantic query rather than for a reference in this document (see aside).
func (r *Resolver) report(d Diagnostic) {
	if r.quiet > 0 {
		return
	}
	r.Diagnostics = append(r.Diagnostics, d)
}

// foreignScope reports whether scope belongs to a document other than the one
// being resolved, so a reference read there is that document's to report.
func (r *Resolver) foreignScope(scope *symbols.Scope) bool {
	if r.quiet > 0 || scope == nil {
		return false
	}
	analyzing := r.analyzing()
	if analyzing == "" {
		return false
	}
	doc := r.documentOf(scope)
	return doc != "" && doc != analyzing
}

// analyzing is the document whose references are being resolved for report:
// the one ResolveDocument is walking, else the one InDocument is running for.
func (r *Resolver) analyzing() string {
	if r.document != "" {
		return r.document
	}
	if len(r.stack) > 0 && !r.stack[0].scratch() {
		return r.stack[0].doc
	}
	return ""
}

// aside runs a lookup made for a semantic query, whose diagnostics belong to
// the document declaring what it reached, not to the one being resolved.
func (r *Resolver) aside(f func()) {
	r.quiet++
	defer func() { r.quiet-- }()
	r.freshImportVisits(f)
}

// freshImportVisits runs f as a lookup of its own: neither the searches the
// enclosing imported-member lookup made nor the namespaces it excludes bear on it.
func (r *Resolver) freshImportVisits(f func()) {
	if r.importDepth == 0 && len(r.importPath) == 0 && r.importMarks == 0 {
		f()
		return
	}
	visits, depth := r.importVisits, r.importDepth
	path, hits, seen, marks := r.importPath, r.importHits, r.importSeen, r.importMarks
	names, plain := r.importNames, r.plainRead
	r.importNames, r.plainRead = nil, false
	r.importVisits, r.importDepth = map[importVisit][][]*symbols.Scope{}, 0
	r.importPath, r.importHits, r.importSeen, r.importMarks = nil, nil, nil, 0
	defer func() {
		r.importVisits, r.importDepth = visits, depth
		r.importPath, r.importHits, r.importSeen, r.importMarks = path, hits, seen, marks
		r.importNames, r.plainRead = names, plain
	}()
	f()
}

// inAllVisible runs f with every membership of a namespace reachable through
// it, as an `import all` and an expose resolve their target (KerML 8.2.3.5.2,
// SysML v2 8.3.26.2).
func (r *Resolver) inAllVisible(f func()) {
	r.allVisible++
	defer func() { r.allVisible-- }()
	f()
}

// outsideAllVisible runs f with the boundary reinstated, for a lookup made
// while an enclosing `import all` resolves its own target.
func (r *Resolver) outsideAllVisible(f func()) {
	saved := r.allVisible
	r.allVisible = 0
	defer func() { r.allVisible = saved }()
	f()
}

// probe runs a trial reading of qn, reported by f as resolved or not. Its
// diagnostics are suppressed, and the per-segment resolutions it records are
// kept only where it resolved: a reading not adopted leaves nothing behind for a
// caller to read back — unless qn is itself the name a ProbeReading reads.
func (r *Resolver) probe(qn *ast.QualifiedName, f func() bool) bool {
	saved := r.saveSegments(qn)
	resolved := false
	r.aside(func() { resolved = f() })
	if !resolved && qn != r.trial {
		r.restoreSegments(qn, saved)
	}
	return resolved
}

// segmentRecords are the per-segment records a walk of a qualified name leaves
// behind, copied so a later walk cannot alter them.
type segmentRecords struct {
	parts, aliases       []*symbols.Symbol
	hadParts, hadAliases bool
	ambiguity            int
	hadAmbiguity         bool
	elsewhere            Reading
	hadElsewhere         bool
}

// saveSegments copies the records qn holds, for restoreSegments to put back.
func (r *Resolver) saveSegments(qn *ast.QualifiedName) segmentRecords {
	var saved segmentRecords
	if parts, had := r.parts[qn]; had {
		saved.parts, saved.hadParts = append([]*symbols.Symbol(nil), parts...), true
	}
	if aliases, had := r.aliasNames[qn]; had {
		saved.aliases, saved.hadAliases = append([]*symbols.Symbol(nil), aliases...), true
	}
	saved.ambiguity, saved.hadAmbiguity = r.ambiguities[qn]
	saved.elsewhere, saved.hadElsewhere = r.readElsewhere[qn]
	return saved
}

// restoreSegments puts back the records qn held when saved was taken.
func (r *Resolver) restoreSegments(qn *ast.QualifiedName, saved segmentRecords) {
	r.clearSegments(qn)
	if saved.hadParts {
		journalNew(r, r.parts, qn, qn)
		r.parts[qn] = saved.parts
	}
	if saved.hadAliases {
		journalNew(r, r.aliasNames, qn, qn)
		r.aliasNames[qn] = saved.aliases
	}
	if saved.hadAmbiguity {
		journalNew(r, r.ambiguities, qn, qn)
		r.ambiguities[qn] = saved.ambiguity
	}
	if saved.hadElsewhere && r.readElsewhere != nil {
		r.readElsewhere[qn] = saved.elsewhere
	}
}

// clearSegments drops the records qn holds, so a walk records it afresh.
func (r *Resolver) clearSegments(qn *ast.QualifiedName) {
	delete(r.parts, qn)
	delete(r.aliasNames, qn)
	delete(r.ambiguities, qn)
	delete(r.readElsewhere, qn)
}

// modeKey keys a lookup made in a non-default mode, reporting false when the
// mode is the ordinary one, whose answers the main memo already keeps.
func (r *Resolver) modeKey(at ast.Node, hide *refFilter) (modeMemoKey, bool) {
	if at == nil || (r.inCondition == 0 && r.allVisible == 0) {
		return modeMemoKey{}, false
	}
	k := modeMemoKey{at: at, condition: r.inCondition > 0, allVisible: r.allVisible > 0}
	if hide != nil {
		k.hide, k.prefix, k.borrowedOut = hide.decl, hide.skipNamingTarget, hide.skipBorrowedName
	}
	return k, true
}

// memoize remembers a reference's resolution, except one reached while a filter
// condition's names were resolved: those lookups are unfiltered (see
// InCondition), and an ordinary reference must not inherit an unjudged answer.
func (r *Resolver) memoize(at ast.Node, res resolution) {
	if at == nil || r.inCondition > 0 || r.elsewhere > 0 {
		return
	}
	journalNew(r, r.memo, at, at)
	r.memo[at] = res
}

// memoizeFeatureChain caches a settled chain result unless condition or quiet
// rules forbid it.
func (r *Resolver) memoizeFeatureChain(scope *symbols.Scope, fc *ast.FeatureChainExpr, res resolution, settled bool) {
	if fc == nil || !settled || r.inCondition > 0 || (!res.ok && r.quiet > 0) {
		return
	}
	key := featureChainKey{scope: scope, node: fc}
	journalNew(r, r.featureChains, key, fc)
	r.featureChains[key] = res
}

// Elsewhere runs f reading names in scopes its caller chose, not those they are written in: its
// reads neither take nor leave the one answer a written name keeps (KerML §8.2.3.5.4).
func (r *Resolver) Elsewhere(f func()) {
	if r.elsewhere == 0 {
		// One reached through whereWritten inside another gives the outer's reads back.
		defer func(outer map[*ast.QualifiedName]Reading) { r.readElsewhere = outer }(r.readElsewhere)
		r.readElsewhere = map[*ast.QualifiedName]Reading{}
	}
	r.elsewhere++
	defer func() { r.elsewhere-- }()
	f()
}

// InCondition runs the resolution of a filter condition's own names, which its
// namespace's filters do not restrict: a condition naming a metadata type the
// namespace imports would otherwise be filtered by itself (KerML 8.2.4).
// Nothing resolved meanwhile is memoized, so the bypass reaches no other lookup.
func (r *Resolver) InCondition(f func()) {
	r.inCondition++
	defer func() { r.inCondition-- }()
	r.freshImportVisits(f)
}

func spanOf(n ast.Node) source.Span {
	if n == nil {
		return source.Span{}
	}
	return n.Span()
}

// qnText renders a qualified name for diagnostics (segments joined by "::",
// "$::" prefix when global).
func qnText(qn *ast.QualifiedName) string {
	s := qn.Text()
	if qn.Global {
		s = "$::" + s
	}
	return s
}

// ResolveSegments is ResolveQualified of the qualified name segments spell.
func (r *Resolver) ResolveSegments(scope *symbols.Scope, segments ...string) (*symbols.Symbol, bool) {
	return r.ResolveQualified(scope, ast.QualifiedNameOf(segments...))
}
