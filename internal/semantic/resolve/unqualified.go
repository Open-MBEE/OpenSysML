package resolve

import (
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// walkUnqualified searches the scope and its ancestors for a local match or an
// imported match, then falls back to the document root and finally the global index.
func (r *Resolver) walkUnqualified(scope *symbols.Scope, name string) resolution {
	return r.walkUnqualifiedHiding(scope, name, nil)
}

// LookupName resolves an unqualified reference from scope the way a written one
// resolves — the enclosing scope chain, inherited members, imports, then the
// global index — but records no diagnostic when it finds nothing.
//
// It is what an evaluator asks: the names it looks up are not all references the
// source wrote down (a value bound at run time is looked up the same way), and a
// miss is for the evaluator to report against the value it was reading.
func (r *Resolver) LookupName(scope *symbols.Scope, name string) (*symbols.Symbol, bool) {
	res := r.walkUnqualified(scope, name)
	return res.sym, res.ok
}

// walkUnqualifiedHiding is walkUnqualified with the bindings hide covers made
// invisible. Only those bindings are hidden: each scope's inherited members and
// imports are still consulted, so a perform statement's borrowed name does not
// hide the action its owner inherits from its type.
func (r *Resolver) walkUnqualifiedHiding(scope *symbols.Scope, name string, hide *refFilter) resolution {
	return r.walkUnqualifiedReading(scope, name, hide, false)
}

// walkUnqualifiedReading is walkUnqualifiedHiding which, with started, reads a start marker as the
// member it starts at as the namespace bearing it has it; one that has none does not bind the name.
func (r *Resolver) walkUnqualifiedReading(scope *symbols.Scope, name string, hide *refFilter, started bool) resolution {
	// Each namespace answers with all its memberships, inherited and imported ones
	// too, before the one around it is asked (KerML 8.2.3.5.4).
	for s := scope; s != nil; s = s.Parent() {
		if sym, ok := r.unqualifiedIn(s, name, hide, started); ok {
			return resolution{sym: sym, ok: true}
		}
	}
	if root := rootOf(scope); root != nil {
		if sym, ok := r.localBinding(root, name, hide); ok {
			if sym, ok = r.readStarted(nil, sym, started); ok {
				return resolution{sym: sym, ok: true}
			}
		}
	}
	if sym, ok := r.nestedInRedefinedReading(scope, name, hide, started); ok {
		return resolution{sym: sym, ok: true}
	}
	// Final fallback: check global index (cross-document top-level names)
	if sym := r.lookupGlobalTop(scope, name); sym != nil && !hide.hides(sym) {
		if sym, ok := r.readStarted(nil, sym, started); ok {
			return resolution{sym: sym, ok: true}
		}
	}
	return resolution{}
}

// readStarted is sym as walkUnqualifiedReading reads it: itself, or with started the
// member a start marker starts at as ns has it.
func (r *Resolver) readStarted(ns, sym *symbols.Symbol, started bool) (*symbols.Symbol, bool) {
	if !started {
		return sym, true
	}
	return r.startedMember(ns, sym, nil)
}

// unqualifiedIn is what the namespace of s answers for name with all its memberships:
// its own, then inherited, then imported.
func (r *Resolver) unqualifiedIn(s *symbols.Scope, name string, hide *refFilter, started bool) (*symbols.Symbol, bool) {
	// marked: a start marker answered for name where s has no member it starts at.
	marked := false
	if sym, ok := r.localBinding(s, name, hide); ok {
		if sym, ok = r.readStarted(r.scopeOwner(s), sym, started); ok {
			return sym, true
		}
		marked = true
	}

	// An accept's payload and an implicitly named parameter are features, never a marker.
	if sym, ok := r.acceptPayload(s, name); ok && !hide.hides(sym) {
		return sym, true
	}

	if sym, ok := r.implicitlyNamedMember(s, name, hide); ok {
		return sym, true
	}

	owner := r.scopeOwner(s)
	// A feature the notation of owner implies is its member in place of the library feature
	// that names it (KerML 8.3.3.1.10), so the name read inside owner is that feature.
	if owner != nil && owner.Scope == s {
		if sym, ok := r.impliedMember(owner, name, hide); ok {
			return sym, true
		}
	}
	sym, ok, missed := r.visibleMemberReading(owner, name, hide)
	if ok {
		if sym, ok = r.readStarted(owner, sym, started); ok {
			return sym, true
		}
		marked = true
	}
	if marked {
		if sym, ok := r.memberBesideMarker(owner, name, hide); ok {
			return sym, true
		}
	}
	// Only the imports of s itself were read: an owner may hold another namespace.
	missed = missed && owner != nil && owner.Scope == s

	if sym, ok := r.importedName(s, name, hide, missed); ok {
		if sym, ok = r.readStarted(nil, sym, started); ok {
			return sym, true
		}
	}
	return nil, false
}

// memberReadingMarker is sym, which ns answered for name, as an alias or a subsetting target reads
// it: a start marker is the member it starts at as ns has it, and one that starts at nothing ns has
// binds no name there, so the member another source of ns contributes under name answers instead.
// With outside, the name was read through ns from outside it, which names only a visible member.
func (r *Resolver) memberReadingMarker(ns, sym *symbols.Symbol, name string, hide *refFilter, outside bool) (*symbols.Symbol, bool) {
	if !symbols.IsFirstMarker(sym) {
		return sym, sym != nil
	}
	if started, ok := r.startedMember(ns, sym, hide); ok {
		return started, true
	}
	beside, ok := r.memberBesideMarker(ns, name, hide)
	if !ok || (outside && !r.namedThroughNamespace(beside)) {
		return nil, false
	}
	return beside, true
}

// memberBesideMarker is the member owner inherits under name from another source than the start
// marker that answered for it.
func (r *Resolver) memberBesideMarker(owner *symbols.Symbol, name string, hide *refFilter) (*symbols.Symbol, bool) {
	all, ok := r.model.(contributedMembersLookuper)
	if !ok || owner == nil {
		return nil, false
	}
	for _, found := range hide.without(all.LookupContributedMembers(owner, name)) {
		if !visibleAsInheritedMember(owner, found) {
			continue
		}
		if symbols.IsFirstMarker(found) {
			found, ok = r.startedMember(owner, found, nil)
		} else {
			found, ok = r.inheritedAsFrom(owner, found, hide)
		}
		if ok {
			return found, true
		}
	}
	return nil, false
}

// importedName finds name among the imports scope inherits, then its own.
// With missed, its own were just read for name and none held it.
func (r *Resolver) importedName(scope *symbols.Scope, name string, hide *refFilter, missed bool) (*symbols.Symbol, bool) {
	if sym, ok := r.lookupInheritedImports(scope, name); ok && !hide.hides(sym) {
		return sym, true
	}
	if sym, ok := r.lookupImports(scope, name, missed); ok && !hide.hides(sym) {
		return sym, true
	}
	return nil, false
}

// localBinding is lookupLocal less the members that bind no name of their own.
func (r *Resolver) localBinding(scope *symbols.Scope, name string, hide *refFilter) (*symbols.Symbol, bool) {
	if sym, ok := hide.lookupLocal(scope, name); ok && r.BindsName(sym) {
		return sym, true
	}
	if short := r.shortNamedMembers(scope, name, hide); len(short) > 0 {
		return short[0], true
	}
	return nil, false
}

// LocalBindings returns the members scope declares under name that bind it,
// declared names first.
func (r *Resolver) LocalBindings(scope *symbols.Scope, name string) []*symbols.Symbol {
	if scope == nil {
		return nil
	}
	all := symbols.PreferDeclared(scope.LookupLocalAll(name))
	out := make([]*symbols.Symbol, 0, len(all))
	for _, sym := range all {
		if r.BindsName(sym) {
			out = append(out, sym)
		}
	}
	if len(out) == 0 {
		out = append(out, r.shortNamedMembers(scope, name, nil)...)
	}
	return out
}

// shortNamedMembers returns the members of scope that answer to name as the short
// name they take from their naming feature, which the scope does not register.
func (r *Resolver) shortNamedMembers(scope *symbols.Scope, name string, hide *refFilter) []*symbols.Symbol {
	if scope == nil || name == "" {
		return nil
	}
	members := r.derivedNamedMembers(scope)
	if len(members) == 0 {
		return nil
	}
	// A derived short name ultimately comes from a declared or recorded short name.
	if r.idx != nil && !r.idx.ShortNamed(name) {
		return nil
	}
	var out []*symbols.Symbol
	for _, sym := range members {
		if !hide.hides(sym) && r.derivedShortName(sym) == name {
			out = append(out, sym)
		}
	}
	return out
}

// shortNameOf is the short name sym is referable by: declared, or derived.
func (r *Resolver) shortNameOf(sym *symbols.Symbol) string {
	if sym == nil || sym.ShortName != "" {
		return symbolShortName(sym)
	}
	return r.derivedShortName(sym)
}

// shortNamed is shortNameOf with whether sym has a short name at all, which
// tells a declared empty one from none.
func (r *Resolver) shortNamed(sym *symbols.Symbol) (string, bool) {
	if sym == nil {
		return "", false
	}
	if sym.HasShortName() {
		return sym.ShortName, true
	}
	short := r.derivedShortName(sym)
	return short, short != ""
}

func symbolShortName(sym *symbols.Symbol) string {
	if sym == nil {
		return ""
	}
	return sym.ShortName
}

// shortNaming is one outermost derivation of a derived short name with the
// derivations nested in it, which ask the same scopes for their siblings' names.
type shortNaming struct {
	derived   map[*symbols.Symbol]string // every short name this derivation settled on
	guarded   map[*symbols.Symbol]bool   // features asked for while their naming was under way
	hits      int                        // answers that may not hold: a guard's, or one reused unmemoized
	dependent []*symbols.Symbol          // complete derivations that met such an answer
}

// namingMode is a feature named in one resolution mode: a filter condition and
// an `import all` resolve unfiltered, so what they derive is theirs alone.
type namingMode struct {
	sym                   *symbols.Symbol
	condition, allVisible bool
}

// waitingNames are the naming answers a guard cut short for one enclosing
// lookup: each holds while that lookup is under way and is dropped as it ends.
// Unkept, every namespace walked under the lookup derived its siblings' names
// anew, each walking the others': factorial in the views exposing one package.
type waitingNames struct {
	binds  map[namingMode]bool
	shorts map[namingMode]string
}

func (r *Resolver) namingMode(sym *symbols.Symbol) namingMode {
	return namingMode{sym: sym, condition: r.inCondition > 0, allVisible: r.allVisible > 0}
}

// waitingOn returns the answers waiting on the lookup at depth.
func (r *Resolver) waitingOn(depth int) *waitingNames {
	w := r.waiting[depth]
	if w == nil {
		w = &waitingNames{binds: map[namingMode]bool{}, shorts: map[namingMode]string{}}
		r.waiting[depth] = w
	}
	return w
}

// waitingBinds is the answer BindsName gave for mode under a lookup still under
// way, which the caller's lookup then waits on as that answer did.
func (r *Resolver) waitingBinds(mode namingMode) (named, ok bool) {
	for depth, w := range r.waiting {
		if named, ok = w.binds[mode]; ok {
			r.CutShort(depth)
			return named, true
		}
	}
	return false, false
}

// waitingShortName is waitingBinds for derivedShortName.
func (r *Resolver) waitingShortName(mode namingMode) (short string, ok bool) {
	for depth, w := range r.waiting {
		if short, ok = w.shorts[mode]; ok {
			r.CutShort(depth)
			return short, true
		}
	}
	return "", false
}

// derivedShortName is the short name sym takes from its naming feature (KerML
// 8.3.3.3 effectiveShortName): none past a declared name or a naming under way.
// Memoized, as deriving each sibling anew per sibling was exponential in them.
func (r *Resolver) derivedShortName(sym *symbols.Symbol) string {
	if sym == nil {
		return ""
	}
	if sym.Naming == symbols.NamedByDeclaration || sym.ShortName != "" {
		return sym.ShortName
	}
	// A filter condition and an `import all` resolve unfiltered (see memoize),
	// so what they derive is theirs alone.
	ordinary := r.inCondition == 0 && r.allVisible == 0
	run := r.shortNaming
	if ordinary {
		// Deriving the name reads sym's document (see namingFeatureOf), whose
		// frame owns the memo, so a reader of the memo depends on it the same.
		if short, done := r.shortNames[sym]; done {
			r.Depend(sym.DocName)
			return short
		}
		if run != nil {
			if short, done := run.derived[sym]; done {
				run.hits++
				r.Depend(sym.DocName)
				return short
			}
		}
	}
	mode := r.namingMode(sym)
	if short, waits := r.waitingShortName(mode); waits {
		return short
	}
	if r.naming[sym] != 0 {
		if run != nil {
			run.guarded[sym] = true
			run.hits++
		}
		return ""
	}
	outermost := run == nil
	if outermost {
		run = &shortNaming{derived: map[*symbols.Symbol]string{}, guarded: map[*symbols.Symbol]bool{}}
		r.shortNaming = run
	}
	hits := run.hits
	r.naming[sym] = r.Enter()
	next := r.namingFeatureOf(sym)
	short := r.derivedShortName(next)
	delete(r.naming, sym)
	// A settled lookup that finds no naming feature is final too: re-deriving it
	// per sibling lookup re-ran the failed lookup each time.
	waits := r.leaveWaiting()
	complete := waits == 0
	if !complete {
		r.waitingOn(waits).shorts[mode] = short
	}
	if ordinary {
		run.derived[sym] = short
		switch {
		case complete && run.hits == hits:
			r.memoShortName(sym, short)
		case complete:
			run.dependent = append(run.dependent, sym)
		}
	}
	if outermost {
		r.shortNaming = nil
		if run.truthful() {
			for _, dep := range run.dependent {
				r.memoShortName(dep, run.derived[dep])
			}
		}
	}
	return short
}

// truthful reports whether every feature asked for while its naming was under
// way has, as it answered, no short name, so the answers that depended on it hold.
func (run *shortNaming) truthful() bool {
	for sym := range run.guarded {
		if short, done := run.derived[sym]; !done || short != "" {
			return false
		}
	}
	return true
}

// memoShortName records sym's derived short name under the frame of sym's
// document, which read what the derivation read and is dropped with it.
func (r *Resolver) memoShortName(sym *symbols.Symbol, short string) {
	r.EnterDoc(sym.DocName)
	defer r.LeaveDoc()
	journalNew(r, r.shortNames, sym, sym.Decl)
	r.shortNames[sym] = short
}

// namingFeatureOf resolves the feature sym takes its name from as BindsName
// does: the one referenced or first redefined, through aliases; a chain names none.
func (r *Resolver) namingFeatureOf(sym *symbols.Symbol) *symbols.Symbol {
	if sym.Recorded() {
		model, ok := r.model.(shortNamer)
		if !ok {
			return nil
		}
		return model.NamingFeatureOf(sym)
	}
	target := sym.NamingTarget
	if target == nil || ast.IsFeatureChain(target) {
		return nil
	}
	r.EnterDoc(sym.DocName)
	defer r.LeaveDoc()
	var found *symbols.Symbol
	r.aside(func() {
		if sym.Naming == symbols.NamedByReference {
			found, _ = r.resolveTarget(sym.OwnerScope, target, referenceFilter(sym.Decl, target))
		} else {
			found, _ = r.ResolveRedefinitionTarget(sym.OwnerScope, sym.Decl, target)
		}
	})
	if alias, isAlias := r.ResolveAliasTarget(found); isAlias {
		found = alias
	}
	if found == nil || found == sym || !found.IsFeature() {
		return nil
	}
	return found
}

// derivedNamedMembers returns the members of scope named after a naming feature
// that declare no short name, collected once per scope like implicitParameters.
func (r *Resolver) derivedNamedMembers(scope *symbols.Scope) []*symbols.Symbol {
	r.EnterDoc(symbols.DocNameOf(scope))
	defer r.LeaveDoc()
	members, done := r.derivedNamed[scope]
	if done {
		return members
	}
	scope.ForEachMember(func(sym *symbols.Symbol) bool {
		if sym.Naming != symbols.NamedByDeclaration && sym.ShortName == "" {
			members = append(members, sym)
		}
		return true
	})
	journalNew(r, r.derivedNamed, scope, scope.Node())
	r.derivedNamed[scope] = members
	return members
}

// LocalBinding returns the first of LocalBindings.
func (r *Resolver) LocalBinding(scope *symbols.Scope, name string) (*symbols.Symbol, bool) {
	if all := r.LocalBindings(scope, name); len(all) > 0 {
		return all[0], true
	}
	return nil, false
}

// BindsName reports whether sym binds the name it is registered under. A
// feature with no declared name takes the name of the feature it redefines or
// references, so it binds none when that target resolves to nothing, or to no
// feature (KerML 7.3.4.5).
func (r *Resolver) BindsName(sym *symbols.Symbol) bool {
	if r == nil || sym == nil || sym.Naming == symbols.NamedByDeclaration {
		return true
	}
	if sym.Recorded() {
		return !sym.Facts.Modifiers.Has(symbols.ModNamesNothing)
	}
	r.EnterDoc(sym.DocName)
	defer r.LeaveDoc()
	if named, done := r.effNames[sym]; done {
		return named
	}
	if r.naming[sym] != 0 {
		return true
	}
	mode := r.namingMode(sym)
	if named, waits := r.waitingBinds(mode); waits {
		return named
	}
	r.naming[sym] = r.Enter()
	defer delete(r.naming, sym)
	named := true
	r.aside(func() {
		if sym.Naming == symbols.NamedByReference {
			named = r.referencesFeature(sym.OwnerScope, sym.Decl, sym.NamingTarget)
		} else {
			named = r.namesVisibleFeature(sym.OwnerScope, sym.Decl, sym.NamingTarget)
		}
	})
	// A lookup cut short by a guard answered for an enclosing one, not for good.
	if waits := r.leaveWaiting(); waits == 0 {
		journalNew(r, r.effNames, sym, sym.Decl)
		r.effNames[sym] = named
	} else {
		r.waitingOn(waits).binds[mode] = named
	}
	return named
}

// referencesFeature reports whether the reference subsetting target owned by
// decl names a feature: a definition or nothing at all names no feature.
func (r *Resolver) referencesFeature(scope *symbols.Scope, decl, target ast.Node) bool {
	if target == nil {
		return true
	}
	found, ok := r.resolveTarget(scope, target, referenceFilter(decl, target))
	if !ok {
		return false
	}
	if alias, isAlias := r.ResolveAliasTarget(found); isAlias {
		found = alias
	}
	return found.IsFeature()
}

// namesVisibleFeature reports whether a redefinition target owned by decl names
// a feature the redefinition can see, chain segments included (KerML 8.2.3.5).
func (r *Resolver) namesVisibleFeature(scope *symbols.Scope, decl, target ast.Node) bool {
	if _, chain := target.(*ast.FeatureChainExpr); !chain && ast.AsQualifiedName(target) == nil {
		return true
	}
	_, resolved := r.ResolveRedefinitionTarget(scope, decl, target)
	return resolved
}

// visibleMember resolves name as a member of sym, skipping what hide covers, so
// that a feature which borrowed a name does not mask the one it took it from.
func (r *Resolver) visibleMember(sym *symbols.Symbol, name string, hide *refFilter) (*symbols.Symbol, bool) {
	found, ok, _ := r.visibleMemberReading(sym, name, hide)
	return found, ok
}

// visibleMemberReading is visibleMember, reporting as well whether it read
// every import of sym for name and none held it.
func (r *Resolver) visibleMemberReading(sym *symbols.Symbol, name string, hide *refFilter) (*symbols.Symbol, bool, bool) {
	// What a feature of sym redefines, sym does not inherit, so no name of it
	// resolves here (KerML 8.3.3.3.6); only a redefinition of it is exempt.
	admits := func(found *symbols.Symbol) (*symbols.Symbol, bool) {
		if !visibleAsInheritedMember(sym, found) {
			return nil, false
		}
		return r.inheritedAsFrom(sym, found, hide)
	}
	if hide.contributedOnly() {
		// The owner's own declarations are the local bindings already filtered
		// by the caller, so only contributed ones remain.
		// The first source may hold a feature a later one redefines; that one is the member.
		for _, found := range r.contributedMembers(sym, name, hide) {
			if found, ok := admits(found); ok {
				return found, true, false
			}
		}
		return nil, false, false
	}
	found, ok, missed := r.memberThrough(sym, name, hide, nil)
	if !ok {
		return nil, false, missed
	}
	if found, ok = admits(found); !ok {
		return nil, false, false
	}
	if !hide.hides(found) {
		return found, true, false
	}
	found, ok = r.lookupContributedMember(sym, name, hide)
	if !ok {
		return nil, false, false
	}
	found, ok = admits(found)
	return found, ok, false
}

// implicitlyNamedMember returns the anonymous member of scope that binds name by
// implicitly redefining a parameter so called (KerML 7.3.4.5, SysML 7.6.5):
// `action shoot : Shoot { in item; }` binds `image`. That target is known only
// to the semantic model, hence the binding here and not when scopes are built.
func (r *Resolver) implicitlyNamedMember(scope *symbols.Scope, name string, hide *refFilter) (*symbols.Symbol, bool) {
	if scope == nil || name == "" || !scope.HasAnonymousMembers() {
		return nil, false
	}
	model, ok := r.model.(supertypeProvider)
	if !ok {
		return nil, false
	}
	var found *symbols.Symbol
	for _, sym := range r.implicitParameters(scope) {
		if r.naming[sym] != 0 || hide.hides(sym) {
			continue
		}
		r.naming[sym] = r.Enter()
		var redefined *symbols.Symbol
		count := 0
		for _, sup := range model.DirectSupertypes(sym) {
			if isParameter(sup) {
				redefined = sup
				count++
			}
		}
		delete(r.naming, sym)
		r.Leave()
		// One redefinition names the feature; several need not agree on a
		// name, so the feature stays anonymous (KerML 7.3.4.5).
		if count == 1 && symbols.MemberName(redefined) == name {
			found = sym
			break
		}
	}
	return found, found != nil
}

// implicitParameters returns the anonymous members of scope that
// impliesNamingFeature admits, collected once per scope: the test is syntactic,
// and a scope holding many anonymous connections or assertions would otherwise
// be rescanned by every name resolved through it.
func (r *Resolver) implicitParameters(scope *symbols.Scope) []*symbols.Symbol {
	r.EnterDoc(symbols.DocNameOf(scope))
	defer r.LeaveDoc()
	params, done := r.implicitParams[scope]
	if done {
		return params
	}
	scope.ForEachAnonymousMember(func(sym *symbols.Symbol) bool {
		if impliesNamingFeature(sym) {
			params = append(params, sym)
		}
		return true
	})
	journalNew(r, r.implicitParams, scope, scope.Node())
	r.implicitParams[scope] = params
	return params
}

// impliesNamingFeature reports whether sym is a nameless parameter whose naming
// feature is implicit: any declared relationship other than a typing would have
// named it, or ruled it out, when scopes were built.
func impliesNamingFeature(sym *symbols.Symbol) bool {
	if rel, ok := sym.Decl.(*ast.Relationship); ok {
		// A satisfy usage's `by` subject redefines the requirement's subject.
		return rel.Kind == ast.RelSubject
	}
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok || !isParameter(sym) {
		return false
	}
	for _, rel := range usage.Relationships {
		if rel != nil && rel.Kind != ast.RelTyping {
			return false
		}
	}
	return true
}

// isParameter reports whether sym is declared as a directed feature or a
// result, the features an implicit redefinition matches (SysML 7.6.5).
func isParameter(sym *symbols.Symbol) bool {
	if sym.Recorded() {
		return sym.Facts.Modifiers.Has(symbols.ModParameter) || sym.Facts.Node == symbols.NodeSubject
	}
	switch d := sym.Decl.(type) {
	case *ast.SubjectMember:
		// A subject is its requirement's or case's first parameter (SysML 7.19.1).
		return true
	case *ast.Usage:
		return d.Direction != ast.DirNone || d.IsResult
	}
	return false
}

// lookupImports checks every import declared directly in scope for a member
// matching name. With missed they were just read for it and none held it, so
// only the imports being resolved are passed over.
func (r *Resolver) lookupImports(scope *symbols.Scope, name string, missed bool) (*symbols.Symbol, bool) {
	for _, imp := range r.scopeImports(scope) {
		if r.resolvingImports[imp] {
			r.passOver(imp, name)
			continue
		}
		if missed || !r.importPrefixAvailable(scope, imp, name) {
			continue
		}
		if sym, ok := r.matchImport(scope, imp, name); ok {
			return sym, true
		}
	}
	return nil, false
}

// uncutVisit is the record of an import search that found nothing and was cut
// at no excluded namespace. It is shared, so it is never appended to in place.
var uncutVisit = [][]*symbols.Scope{nil}

// lookupImportedMember resolves a segment surfaced by the namespace being
// traversed, including a public membership import.
func (r *Resolver) lookupImportedMember(target *symbols.Symbol, targetScope, from *symbols.Scope, name string, all bool) (*symbols.Symbol, bool) {
	visit := importVisit{target: targetScope, from: from, name: name, all: all}
	for _, cut := range r.importVisits[visit] {
		if deps := (routeDeps{cut: cut}); r.routeHolds(deps, false) {
			r.replayRoute(deps)
			return nil, false
		}
	}
	r.importDepth++
	defer func() {
		r.importDepth--
		if r.importDepth == 0 {
			clear(r.importVisits)
		}
	}()
	mark := r.markRoute()
	var found *symbols.Symbol
	r.reading(targetScope, func() {
		for _, imp := range r.scopeImports(targetScope) {
			if r.importStack[imp] {
				continue
			}
			if !r.importPrefixAvailable(targetScope, imp, name) {
				continue
			}
			if !all && !r.importVisibleFrom(target, from, imp) {
				continue
			}
			// An expose inherited by specialization is judged by the inheriting view too.
			into := targetScope
			if imp.IsExpose && from != nil && r.specializes(from.Owner(), target) {
				into = from
			}
			r.importStack[imp] = true
			sym, ok := r.matchImportInto(into, targetScope, imp, name)
			delete(r.importStack, imp)
			if ok {
				found = sym
				return
			}
		}
	})
	cut := r.routeCutsSince(mark, nil)
	if found == nil {
		if len(cut) == 0 {
			// A miss cut nowhere holds on every route, so it stands for the visit.
			r.importVisits[visit] = uncutVisit
		} else {
			r.importVisits[visit] = append(r.importVisits[visit], cut)
		}
		return nil, false
	}
	return found, true
}

func (r *Resolver) importVisibleFrom(target *symbols.Symbol, from *symbols.Scope, imp *ast.Import) bool {
	if imp.Visibility == ast.VisibilityProtected {
		var owner *symbols.Symbol
		if from != nil {
			owner = from.Owner()
		}
		return inheritedThroughSpecialization(imp) && r.specializes(owner, target)
	}
	if imp.Visibility != ast.VisibilityPrivate && !imp.IsExpose {
		return true
	}
	targetFQN := r.registeredFQN(target)
	fromFQN := r.ReferringNamespaceFQN(from)
	return targetFQN != "" && strings.HasPrefix(fromFQN, targetFQN) &&
		(len(fromFQN) == len(targetFQN) || strings.HasPrefix(fromFQN[len(targetFQN):], "::"))
}

// scopeImports returns the imports the namespace owning scope declares: a
// recorded scope holds them itself, a parsed one reads its node.
func (r *Resolver) scopeImports(scope *symbols.Scope) []*ast.Import {
	if scope == nil {
		return nil
	}
	if scope.Recorded() {
		return scope.Imports()
	}
	return r.importsOf(scope.Node())
}

// importsOf is importsOf memoized: the tree is immutable once parsed, and every
// reference in a namespace looks its name up against that namespace's imports.
func (r *Resolver) importsOf(node ast.Node) []*ast.Import {
	if node == nil {
		return nil
	}
	if imports, ok := r.imports[node]; ok {
		return imports
	}
	imports := importsOf(node)
	journalNew(r, r.imports, node, node)
	r.imports[node] = imports
	return imports
}

// importsOf returns the *ast.Import declarations directly in a namespace-bearing
// node. In KerML an Import is a Relationship owned by any Namespace, and a
// definition or usage body is itself a Namespace, so imports declared inside a
// definition/usage body apply to that body's scope (and, through the ordinary
// parent-scope walk, to every scope nested within it).
func importsOf(node ast.Node) []*ast.Import {
	var members []ast.Node
	switch n := node.(type) {
	case *ast.Package:
		members = n.Members
	case *ast.Namespace:
		members = n.Members
	case *ast.RootNamespace:
		members = n.Members
	case *ast.Definition:
		members = n.Members
	case *ast.Usage:
		members = n.Members
	case *ast.WhileLoopActionNode:
		members = n.Body
	case *ast.IfBranchNode:
		members = n.Body
	default:
		return nil
	}
	var out []*ast.Import
	for _, m := range members {
		if imp, ok := m.(*ast.Import); ok {
			out = append(out, imp)
		}
	}
	return out
}

// matchImport tries to satisfy name through a single import declaration.
//
// An element the import's filter clause rejects, or one rejected by a `filter`
// member of the namespace declaring the import, is not brought in at all — so a
// name only such an element bears does not resolve through this import
// (KerML 8.2.4, SysML v2 7.4.4). A rejected element does not end the search
// either: another element of the same name elsewhere in an imported subtree may
// be admitted.
func (r *Resolver) matchImport(scope *symbols.Scope, imp *ast.Import, name string) (*symbols.Symbol, bool) {
	return r.matchImportInto(scope, scope, imp, name)
}

// matchImportInto is matchImport for an import inherited into the namespace
// owning into, whose conditions an inherited expose has to satisfy as well.
func (r *Resolver) matchImportInto(into, scope *symbols.Scope, imp *ast.Import, name string) (*symbols.Symbol, bool) {
	var found *symbols.Symbol
	r.eachImportMatch(into, scope, imp, name, func(sym *symbols.Symbol) bool {
		found = sym
		return false
	})
	return found, found != nil
}

// importMatchesAll is matchImport collecting every element the import surfaces
// under name, in the order matchImport would find them, without duplicates.
func (r *Resolver) importMatchesAll(scope *symbols.Scope, imp *ast.Import, name string) []*symbols.Symbol {
	return r.importMatchesAllInto(scope, scope, imp, name)
}

// importMatchesAllInto is importMatchesAll for an import inherited into the
// namespace owning into (see matchImportInto).
func (r *Resolver) importMatchesAllInto(into, scope *symbols.Scope, imp *ast.Import, name string) []*symbols.Symbol {
	var out []*symbols.Symbol
	r.eachImportMatch(into, scope, imp, name, func(sym *symbols.Symbol) bool {
		out = appendSymbol(out, sym)
		return true
	})
	return out
}

// eachImportMatch calls yield with each element imp surfaces under name until
// yield returns false.
func (r *Resolver) eachImportMatch(into, scope *symbols.Scope, imp *ast.Import, name string, yield func(*symbols.Symbol) bool) {
	r.reading(scope, func() { r.eachMatchOfImport(into, scope, imp, name, yield) })
}

// eachMatchOfImport is eachImportMatch with the importing namespace excluded.
func (r *Resolver) eachMatchOfImport(into, scope *symbols.Scope, imp *ast.Import, name string, yield func(*symbols.Symbol) bool) {
	if imp.Imported == nil || len(imp.Imported.Parts) == 0 {
		return
	}
	if r.resolvingImports[imp] {
		return
	}
	target, ok := r.importTargetOf(scope, imp)
	if !ok || r.leadsInCycle(imp, name) {
		return
	}
	// A membership the import brings under a name another import of scope
	// also brings a distinct element under is hidden (KerML 7.2.5.4).
	admitted := r.importAdmitsInto(into, scope, imp)
	admit := func(sym *symbols.Symbol) bool {
		return admitted(sym) && !r.hiddenImport(scope, name, sym)
	}
	if imp.Kind == ast.ImportMembership {
		r.eachMatchOfMembershipImport(target, imp, name, admit, yield)
		return
	}
	// An import of an excluded namespace brings nothing (KerML 8.3.2.4.6).
	if !r.entersNamespace(target.Scope) {
		return
	}
	// An owned member of the target hides what its imports bring under its name
	// (KerML 7.2.5.4), visible through this import or not.
	owned, more := r.eachOwnedMatchOfImport(target, imp, name, admit, yield)
	if !more {
		return
	}
	if !owned && (!r.eachImportedMatchOfImport(target, scope, imp, name, admit, yield) || !r.eachIndexedMatchOfImport(target, imp, name, admit, yield)) {
		return
	}
	if owned && !r.eachReimportedMatchOfImport(target, scope, imp, name, admit, yield) {
		return
	}
	if imp.IsRecursive {
		r.eachSubtreeMatch(target, name, imp, admit, yield)
	}
}

// eachMatchOfMembershipImport yields what a membership import of target surfaces under name. A
// membership import names a membership: `import P::Car` where Car is an alias imports that name,
// so the alias is what it surfaces.
func (r *Resolver) eachMatchOfMembershipImport(target *symbols.Symbol, imp *ast.Import, name string, admit, yield func(*symbols.Symbol) bool) {
	if alias, isAlias := r.PartAlias(imp.Imported, len(imp.Imported.Parts)-1); isAlias {
		target = alias
	}
	// The imported member is visible by its own name.
	if (symbols.MemberName(target) == name || r.shortNameOf(target) == name) && admit(target) {
		if !yield(target) {
			return
		}
	}
	// A recursive import of an excluded namespace is of the membership alone (KerML 8.3.2.4.6).
	if imp.IsRecursive && r.entersNamespace(target.Scope) {
		r.eachSubtreeMatch(target, name, imp, admit, yield)
	}
}

// eachOwnedMatchOfImport yields the members the target's scope declares that a namespace import
// surfaces under name. It reports whether the scope declares a member of that name, surfaced
// or not, and false for more once yield stops the iteration.
func (r *Resolver) eachOwnedMatchOfImport(target *symbols.Symbol, imp *ast.Import, name string, admit, yield func(*symbols.Symbol) bool) (owned, more bool) {
	if target.Scope == nil {
		return false, true
	}
	for _, sym := range symbols.PreferDeclared(target.Scope.LookupLocalAll(name)) {
		owned = owned || r.declaresName(sym)
		if visibleThroughImport(imp, sym) && admit(sym) && !yield(sym) {
			return owned, false
		}
	}
	for _, sym := range r.shortNamedMembers(target.Scope, name, nil) {
		owned = owned || r.declaresName(sym)
		if visibleThroughImport(imp, sym) && admit(sym) && !yield(sym) {
			return owned, false
		}
	}
	return owned, true
}

// declaresName reports whether sym, a member its namespace declares, is one of the
// distinguishable members whose names hide an import's (as ownsName counts them).
func (r *Resolver) declaresName(sym *symbols.Symbol) bool {
	return contributesName(sym) && r.BindsName(sym)
}

// eachImportedMatchOfImport yields what the target's own imports bring it under name that a
// namespace import surfaces; it reports false once yield stops the iteration.
func (r *Resolver) eachImportedMatchOfImport(
	target *symbols.Symbol, scope *symbols.Scope, imp *ast.Import, name string, admit, yield func(*symbols.Symbol) bool,
) bool {
	if target.Scope == nil {
		return true
	}
	if sym, ok := r.lookupImportedMember(target, target.Scope, importReader(imp, scope), name, importAllowsPrivate(imp)); ok && admit(sym) {
		if !yield(sym) {
			return false
		}
	}
	return true
}

// eachReimportedMatchOfImport yields a member the target declares under name that this import does
// not surface but an import of the target brings on: the same element, visible by that import.
func (r *Resolver) eachReimportedMatchOfImport(
	target *symbols.Symbol, scope *symbols.Scope, imp *ast.Import, name string, admit, yield func(*symbols.Symbol) bool,
) bool {
	if target.Scope == nil {
		return true
	}
	var hidden []*symbols.Symbol
	for _, sym := range target.Scope.LookupLocalAll(name) {
		if !visibleThroughImport(imp, sym) {
			hidden = append(hidden, sym)
		}
	}
	if len(hidden) == 0 {
		return true
	}
	own := func(sym *symbols.Symbol) bool { return slices.Contains(hidden, sym) && admit(sym) }
	return r.eachImportedMatchOfImport(target, scope, imp, name, own, yield)
}

// eachIndexedMatchOfImport yields the symbols the index registers under the target that a namespace
// import re-exports under name (wildcard imports populate the index, not the scope); it reports
// false once yield stops the iteration.
func (r *Resolver) eachIndexedMatchOfImport(target *symbols.Symbol, imp *ast.Import, name string, admit, yield func(*symbols.Symbol) bool) bool {
	if r.idx == nil {
		return true
	}
	// A name only a private import surfaced under the target is a member of
	// it but not a visible one, so a wildcard import does not re-export it
	// (KerML 8.2.3.3) — unless this is an `import all`, which takes the
	// target's private memberships too.
	targetFQN := r.registeredFQN(target)
	from := importOrigin(imp, targetFQN)
	children := r.idx.LookupDirectChildrenNamedFrom(targetFQN, from, name)
	// The import names one namespace, so a same-named other namespace's
	// members registered under the same path are not what it surfaces.
	children = r.notConflatedWith(target, children)
	// An entry re-exported under the target through a namespace that hides
	// it is no member of the target, so the import does not bring it on.
	children = r.withoutHiddenReexports(target.Scope, targetFQN, name, children)
	for _, sym := range children {
		// The target may itself have surfaced the name through an import of
		// its own, filtered by its `filter` members: what it re-exports
		// onward is what those select.
		if !r.admitsUnderName("", from, targetFQN+"::"+name, sym) {
			continue
		}
		if r.importSurfaces(imp, targetFQN, sym) && admit(sym) {
			if !yield(sym) {
				return false
			}
		}
	}
	return true
}

// importTargetOf resolves what imp, declared in scope, names. Resolved aside:
// a miss may only mean sibling imports were suspended for cycle safety, so it
// is neither memoized nor reported as unresolved. A hit is memoized
// (importTargets), except while a filter condition's own names resolve: that
// lookup is unfiltered, and its answers reach nothing else (InCondition).
func (r *Resolver) importTargetOf(scope *symbols.Scope, imp *ast.Import) (*symbols.Symbol, bool) {
	remember := r.inCondition == 0
	if res, done := r.importTargets[imp]; done && remember {
		if res.sym != nil {
			r.Depend(res.sym.DocName)
		}
		return res.sym, res.ok
	}
	if imp.Imported == nil {
		return nil, false
	}
	if target, done := r.passedTargets[imp]; done && remember {
		r.Depend(target.DocName)
		return target, true
	}
	var target *symbols.Symbol
	var ok, passed bool
	r.aliasLed = false
	r.suspend(imp)
	// The target is read on its own, apart from the lookup that needs it.
	r.aside(func() { target, passed, ok = r.importName(scope, imp.Imported, imp) })
	r.resume(imp)
	if ok && target != nil && imp.Kind == ast.ImportNamespace {
		// A namespace import reads the members of the element its target names.
		// An alias whose own target is still resolving names none yet.
		// Its target is read aside too: a miss past a suspended import is not its answer.
		r.aside(func() { target = r.AliasedElement(target) })
		if target.Kind == symbols.SymbolAlias {
			r.aliasLed = r.aliasPending(target)
			return nil, false
		}
	}
	switch {
	case !ok || !remember || r.aliasPending(target):
	case !passed:
		journalNew(r, r.importTargets, imp, imp)
		r.importTargets[imp] = resolution{sym: target, ok: true}
	case len(r.resolvingImports) != 0:
		r.passedTargets[imp] = target
	}
	return target, ok
}

// suspend begins the read of imp's target: imp surfaces no member until resume.
// An alias that missed under the imports read so far may resolve under these.
func (r *Resolver) suspend(imp *ast.Import) {
	r.resolvingImports[imp] = true
	r.forgetAliasMisses()
}

// resume ends the read of imp's target that suspend began. A target read past a
// suspended import stands only until the outermost of them has resolved.
func (r *Resolver) resume(imp *ast.Import) {
	delete(r.resolvingImports, imp)
	r.forgetAliasMisses()
	if len(r.resolvingImports) == 0 {
		clear(r.passedTargets)
	}
}

// leadsInCycle reports whether name leads both the import whose target is
// resolving and imp, whose own target was read past a suspended import: neither binds it.
func (r *Resolver) leadsInCycle(imp *ast.Import, name string) bool {
	lead := r.leadOf
	if lead == nil || lead == imp || !r.resolvingImports[lead] {
		return false
	}
	if _, passed := r.passedTargets[imp]; !passed {
		return false
	}
	return lead.Imported != nil && len(lead.Imported.Parts) > 0 &&
		lead.Imported.Parts[0].Text == name && imp.Imported.Parts[0].Text == name
}

// passOver notes that a lookup of name skipped imp, whose target is resolving,
// when name leads the target of another import, beside imp or nested below it.
func (r *Resolver) passOver(imp *ast.Import, name string) {
	lead := r.leadOf
	if lead == nil || lead == imp {
		return
	}
	if lead.Imported == nil || len(lead.Imported.Parts) == 0 || lead.Imported.Parts[0].Text != name {
		return
	}
	// Only another element of that name could be what imp binds it to.
	if r.importMayName(imp, name) && r.idx.NamesSeveral(name) {
		r.leadPassed = true
	}
}

// importMayName reports whether imp could bring name: a membership import names
// only its last segment or the target's short name.
func (r *Resolver) importMayName(imp *ast.Import, name string) bool {
	if imp.Kind != ast.ImportMembership || imp.IsRecursive || imp.Imported == nil || len(imp.Imported.Parts) == 0 {
		return true
	}
	last := imp.Imported.Parts[len(imp.Imported.Parts)-1].Text
	return last == name || r.idx == nil || r.idx.ShortNamed(name) || r.idx.ShortNamed(last)
}

// aliasPending reports whether sym is an alias standing for itself that is not
// yet known to name nothing: its target was read while this import was suspended.
func (r *Resolver) aliasPending(sym *symbols.Symbol) bool {
	if sym == nil || sym.Kind != symbols.SymbolAlias {
		return false
	}
	_, known := r.aliasTargets[sym]
	return !known
}

// aliasUnread reports whether sym is an alias whose own target reference has
// no answer yet, so whether it names nothing (AliasNamesNothing) is not known.
func (r *Resolver) aliasUnread(sym *symbols.Symbol) bool {
	if sym == nil || sym.Kind != symbols.SymbolAlias {
		return false
	}
	if sym.Recorded() {
		end, named := r.recordedAliasEnd(sym)
		return r.foreignAlias(sym) && !named || end != nil && r.aliasUnread(end)
	}
	al, ok := sym.Decl.(*ast.Alias)
	if !ok || al.For == nil {
		return false
	}
	_, read := r.aliasTargetRead(sym, al)
	return !read
}

// aliasMissed reports whether sym is an alias standing for itself that named
// nothing when its target was last read.
func (r *Resolver) aliasMissed(sym *symbols.Symbol) bool {
	if sym == nil || sym.Kind != symbols.SymbolAlias {
		return false
	}
	if _, missed := r.aliasMisses[sym]; missed {
		return true
	}
	target, known := r.aliasTargets[sym]
	return known && !target.ok
}

// importPrefixAvailable reports whether imp can surface name from scope: a
// membership import names only its last segment or the target's short name, and
// a prefix unbound while sibling imports resolve cannot name the target.
func (r *Resolver) importPrefixAvailable(scope *symbols.Scope, imp *ast.Import, name string) bool {
	if !r.importMayName(imp, name) {
		return false
	}
	if len(r.resolvingImports) == 0 || imp.Imported == nil || len(imp.Imported.Parts) == 0 {
		return true
	}
	// During recursive import resolution, avoid re-entering a path with no independent prefix binding.
	prefix := imp.Imported.Parts[0].Text
	if prefix == name {
		return true
	}
	for s := scope; s != nil; s = s.Parent() {
		if _, ok := s.LookupLocal(prefix); ok {
			return true
		}
	}
	if r.idx != nil && len(spelled(r.idx.LookupQualifiedFrom(prefix, ""), prefix)) > 0 {
		return true
	}
	return false
}

// eachSubtreeMatch yields each element named name in the target namespace and its visible
// descendants, nested re-exports included, until yield returns false.
func (r *Resolver) eachSubtreeMatch(target *symbols.Symbol, name string, imp *ast.Import, admit, yield func(*symbols.Symbol) bool) {
	out := newElementList()
	r.appendSubtree(out, target, imp, admit, map[symbols.ElementKey]bool{}, false)
	for _, sym := range out.elems {
		if (localNameOf(sym) == name || r.shortNameOf(sym) == name) && !yield(sym) {
			return
		}
	}
}

// LookupNameExcluding resolves name from scope as LookupName does, with decl's
// own binding hidden: what the name resolves to where decl does not declare it.
func (r *Resolver) LookupNameExcluding(scope *symbols.Scope, name string, decl ast.Node) (*symbols.Symbol, bool) {
	res := r.walkUnqualifiedHiding(scope, name, &refFilter{decl: decl})
	return res.sym, res.ok
}
