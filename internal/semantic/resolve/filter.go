package resolve

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// Element filters (KerML 8.2.4, SysML v2 7.4.4) restrict which imported
// elements a namespace surfaces, never its declared ones. They are applied
// where a lookup enumerates the candidates an import surfaced, since only the
// semantic model can judge a condition (docs/project/spec-compliance.md).

// importAdmitsInto returns the test an element an import surfaces has to pass:
// the import's own filter clause (`import P::*[@Safety]`) and the `filter`
// members of the namespace declaring the import, which restrict every
// membership it imports — including a `filter` beside the `expose` lines of a
// view. When the import is inherited into the view owning into, what it exposes
// has to satisfy the conditions of that view and its supertypes as well.
func (r *Resolver) importAdmitsInto(into, scope *symbols.Scope, imp *ast.Import) func(*symbols.Symbol) bool {
	filters := r.namespaceFilters(scope)
	if imp.IsExpose {
		filters = appendConditions(filters, r.inheritedViewConditions(scope))
		if into != scope && isViewSymbol(into.Owner()) {
			filters = appendConditions(filters, r.namespaceFilters(into))
			filters = appendConditions(filters, r.inheritedViewConditions(into))
		}
	}
	if imp.FilterExpr != nil {
		filters = append(append([]symbols.ElementFilter{}, filters...), symbols.ElementFilter{
			Expr:  imp.FilterExpr,
			Scope: scope,
			Span:  imp.FilterExpr.Span(),
		})
	}
	if len(filters) == 0 {
		return func(*symbols.Symbol) bool { return true }
	}
	return func(sym *symbols.Symbol) bool { return r.admits(filters, sym) }
}

// appendConditions adds the conditions of more that filters do not state yet,
// copying filters before the first addition since callers memoize it.
func appendConditions(filters, more []symbols.ElementFilter) []symbols.ElementFilter {
	for _, f := range more {
		if !statesCondition(filters, f) {
			filters = append(append([]symbols.ElementFilter{}, filters...), f)
		}
	}
	return filters
}

// namespaceFilters are the conditions the namespace owning scope declares,
// extracted once per scope because every import lookup consults them.
func (r *Resolver) namespaceFilters(scope *symbols.Scope) []symbols.ElementFilter {
	if scope == nil {
		return nil
	}
	r.EnterDoc(symbols.DocNameOf(scope))
	defer r.LeaveDoc()
	if filters, ok := r.nsFilters[scope]; ok {
		return filters
	}
	filters := symbols.NamespaceFiltersIn(scope)
	// A namespace can be declared by more than one document, and a filter any of
	// its declarations states restricts every membership it imports — the same
	// conditions the index gates its re-exports with.
	if fqn := r.namespaceFQNOf(scope); fqn != "" {
		for _, f := range r.idx.NamespaceFiltersOf(fqn) {
			if !statesCondition(filters, f) {
				filters = append(filters, f)
			}
		}
	}
	journalNew(r, r.nsFilters, scope, scope.Node())
	r.nsFilters[scope] = filters
	return filters
}

// inheritedViewConditions are the `filter` members of the views the view owning
// scope specializes or is typed by: what a view exposes has to satisfy the
// conditions of its definition too (SysML v2 7.24.2).
func (r *Resolver) inheritedViewConditions(scope *symbols.Scope) []symbols.ElementFilter {
	if scope == nil || !isViewSymbol(scope.Owner()) {
		return nil
	}
	r.EnterDoc(symbols.DocNameOf(scope))
	defer r.LeaveDoc()
	if filters, ok := r.viewFilters[scope]; ok {
		return filters
	}
	supers, ok := r.model.(supertypeProvider)
	if !ok || r.viewFiltersInProgress[scope] {
		return nil
	}
	// Resolving the view's type looks through its own exposes, which asks again.
	r.viewFiltersInProgress[scope] = true
	defer delete(r.viewFiltersInProgress, scope)

	var filters []symbols.ElementFilter
	seen := map[*symbols.Symbol]bool{scope.Owner(): true}
	queue := supers.DirectSupertypes(scope.Owner())
	for len(queue) > 0 {
		super := queue[0]
		queue = queue[1:]
		if super == nil || seen[super] || !isViewSymbol(super) {
			continue
		}
		seen[super] = true
		for _, f := range r.viewOwnConditions(super) {
			if !statesCondition(filters, f) {
				filters = append(filters, f)
			}
		}
		queue = append(queue, supers.DirectSupertypes(super)...)
	}
	journalNew(r, r.viewFilters, scope, scope.Node())
	r.viewFilters[scope] = filters
	return filters
}

// viewOwnConditions are the `filter` members view declares: read from its scope
// when it has one, else from the index a restored library populates.
func (r *Resolver) viewOwnConditions(view *symbols.Symbol) []symbols.ElementFilter {
	if view.Scope != nil {
		return r.namespaceFilters(view.Scope)
	}
	if r.idx == nil {
		return nil
	}
	if fqn := r.idx.GetFQN(view); fqn != "" {
		return r.idx.NamespaceFiltersOf(fqn)
	}
	return nil
}

// isViewSymbol reports whether sym declares a view definition or usage.
func isViewSymbol(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	switch sym.Kind {
	case symbols.SymbolViewUsage, symbols.SymbolViewDef:
		return true
	}
	switch decl := sym.Decl.(type) {
	case *ast.Definition:
		return decl.Kind == ast.DefView
	case *ast.Usage:
		return decl.Kind == ast.UsageView
	}
	return false
}

// namespaceFQNOf is the indexed name of the namespace owning scope, or "" for a
// root or unnamed one, whose filters no other declaration shares.
func (r *Resolver) namespaceFQNOf(scope *symbols.Scope) string {
	if r.idx == nil || scope.Owner() == nil || !scope.Owner().Named() {
		return ""
	}
	return r.idx.GetFQN(scope.Owner())
}

// statesCondition reports whether filters already hold f's condition, which the
// namespace's own declaration and the index both answer for.
func statesCondition(filters []symbols.ElementFilter, f symbols.ElementFilter) bool {
	return slices.ContainsFunc(filters, func(have symbols.ElementFilter) bool {
		return have.Same(f) || (have.Expr != nil && have.Expr == f.Expr)
	})
}

// documentOf names the document scope belongs to, which decides the routes to a
// root-level name: each document's root namespace is its own.
func (r *Resolver) documentOf(scope *symbols.Scope) string {
	if r.idx == nil {
		return ""
	}
	if doc := r.idx.DocumentOfRoot(rootOf(scope)); doc != "" {
		return doc
	}
	// A document builds its own scope tree for the editor, which the index does
	// not hold, so identify it by the document name stamped on its symbols.
	return symbols.DocNameOf(scope)
}

// admitsUnderName reports whether cand is reachable under the name fqn from the
// namespace from: a route re-exporting it has to reach a lookup made there
// (symbols.Index.ReexportVisible) and one route's conditions all have to hold
// (symbols.Index.ReexportGates).
func (r *Resolver) admitsUnderName(doc, from, fqn string, cand *symbols.Symbol) bool {
	if r.idx == nil {
		return true
	}
	if !r.idx.ReexportVisible(doc, fqn, cand) {
		return false
	}
	routed, admitted := r.idx.EachReexportGate(doc, fqn, cand, from, r.excludedNamespaces(), func(route []symbols.ElementFilter) bool {
		return r.admits(route, cand)
	})
	return !routed || admitted
}

// admittedUnder keeps the candidates a lookup of the name fqn may reach, i.e.
// the ones the conditions gating that name select (see admitsUnderName).
func (r *Resolver) admittedUnder(doc, from, fqn string, cands []*symbols.Symbol) []*symbols.Symbol {
	kept := cands
	for i, sym := range cands {
		if r.admitsUnderName(doc, from, fqn, sym) {
			continue
		}
		// Copy on first rejection, so an unfiltered lookup keeps its slice.
		kept = make([]*symbols.Symbol, 0, len(cands))
		kept = append(kept, cands[:i]...)
		for _, s := range cands[i+1:] {
			if r.admitsUnderName(doc, from, fqn, s) {
				kept = append(kept, s)
			}
		}
		return kept
	}
	return kept
}

// AdmittedChildrenOf keeps the members of the namespace fqn that a lookup made
// in scope can reach, so an enumeration of a namespace (completion) offers only
// names resolution then admits.
func (r *Resolver) AdmittedChildrenOf(scope *symbols.Scope, fqn string, children []*symbols.Symbol) []*symbols.Symbol {
	if fqn == "" || len(children) == 0 {
		return children
	}
	doc, from := r.documentOf(scope), r.ReferringNamespaceFQN(scope)
	// An imported membership the namespace hides is no member of it (KerML
	// 7.2.5.4), though the index still holds the name under it.
	var hiding []*symbols.Scope
	if r.idx != nil {
		for _, ns := range symbols.PreferDeclared(r.idx.LookupQualifiedFrom(fqn, "")) {
			if ns != nil && ns.Scope != nil {
				hiding = append(hiding, ns.Scope)
			}
		}
	}
	kept := make([]*symbols.Symbol, 0, len(children))
	for _, sym := range children {
		// A qualified name reaches only the namespace's visible memberships.
		if !r.namedAsMemberOf(fqn, sym) {
			continue
		}
		if !r.admitsUnderName(doc, from, fqn+"::"+localNameOf(sym), sym) {
			continue
		}
		hidden := false
		for _, ns := range hiding {
			if len(r.withoutHiddenImports(ns, localNameOf(sym), []*symbols.Symbol{sym})) == 0 {
				hidden = true
				break
			}
		}
		if !hidden {
			kept = append(kept, sym)
		}
	}
	return kept
}

// LeftToLookupIn returns what a lookup made in scope reads under the names of the
// namespace ns the index left to name lookup, for an enumeration of ns to offer
// beside the children the index registers.
func (r *Resolver) LeftToLookupIn(scope *symbols.Scope, ns *symbols.Symbol) []*symbols.Symbol {
	if r.idx == nil || ns == nil {
		return nil
	}
	var out []*symbols.Symbol
	for _, name := range r.namesLeftToLookup(ns) {
		for _, sym := range r.MembersNamedIn(scope, ns, name) {
			out = appendSymbol(out, sym)
		}
	}
	return out
}

// MembersNamedIn returns the members of the namespace ns a lookup made in scope reads
// under name, an alias as itself; it records and reports nothing.
func (r *Resolver) MembersNamedIn(scope *symbols.Scope, ns *symbols.Symbol, name string) []*symbols.Symbol {
	if ns == nil {
		return nil
	}
	var out []*symbols.Symbol
	r.aside(func() { out = r.membersNamed(scope, ns, name, false, nil) })
	return out
}

// namesLeftToLookup lists the names below ns only name lookup reads: those the index
// holds candidates for, and of what the index registers nothing for, those a named
// import of ns brings, and where a recursive import or one of
// an inheritable namespace reaches ns, those any import brings.
func (r *Resolver) namesLeftToLookup(ns *symbols.Symbol) []string {
	fqn := r.idx.GetFQN(ns)
	names := r.idx.NamesLeftToLookup(fqn)
	if ns.Scope == nil {
		return names
	}
	reached := r.idx.ReachesRecursiveImport(fqn) || r.idx.ReachesInheritedTarget(fqn)
	for _, imp := range ns.Scope.Imports() {
		if !reached && imp.Kind != ast.ImportMembership {
			continue
		}
		r.aside(func() {
			for _, sym := range r.importedMembersInto(ns.Scope, ns.Scope, imp, false) {
				if name := localNameOf(sym); name != "" && !slices.Contains(names, name) {
					names = append(names, name)
				}
			}
		})
	}
	return names
}

// LeftToLookup returns what a qualified reference from outside the namespace ns reads
// under name there, for a reader of the index alone where the index left it to this.
func (r *Resolver) LeftToLookup(ns *symbols.Symbol, name string) []*symbols.Symbol {
	if r.idx == nil || ns == nil {
		return nil
	}
	var out []*symbols.Symbol
	r.aside(func() { out = r.membersNamed(nil, ns, name, false, nil) })
	return out
}

// AdmittedTopLevel keeps the root-level names a lookup made in doc reaches, so
// an enumeration of them (completion) offers only names resolution then admits:
// a name another document's import borrowed, or one this document's import
// filter rejects, is no member of this document's root namespace.
func (r *Resolver) AdmittedTopLevel(doc string, bindings []symbols.RootBinding) []*symbols.Symbol {
	var root *symbols.Scope
	if r.idx != nil {
		root = r.idx.DocumentRoot(doc)
	}
	kept := make([]*symbols.Symbol, 0, len(bindings))
	for _, b := range bindings {
		if r.admitsUnderName(doc, "", b.Name, b.Sym) && len(r.withoutHiddenImports(root, b.Name, []*symbols.Symbol{b.Sym})) == 1 {
			kept = append(kept, b.Sym)
		}
	}
	return kept
}

// ImportedElements enumerates the elements imp surfaces into scope, with the
// same admission a lookup through imp makes: the import's filter clause and the
// `filter` members of the declaring namespace (see importAdmitsInto).
// A membership scope hides (KerML 7.2.5.4) is left out: an import brings
// nothing under a name another import of scope brings a distinct element under.
func (r *Resolver) ImportedElements(scope *symbols.Scope, imp *ast.Import) []*symbols.Symbol {
	return r.withoutHiddenMembers(scope, r.importedMembersInto(scope, scope, imp, false), true)
}

// ImportedMemberships is ImportedElements with the unnamed members and the aliases
// imp surfaces: every membership it brings into scope, named or not.
func (r *Resolver) ImportedMemberships(scope *symbols.Scope, imp *ast.Import) []*symbols.Symbol {
	return r.withoutHiddenMembers(scope, r.importedMembersInto(scope, scope, imp, true), true)
}

// ImportedElementsInto enumerates the elements imp, declared in scope, surfaces
// into the namespace owning into, which inherits it: an inherited `expose` is
// admitted against the inheriting view's conditions too (see importAdmitsInto).
func (r *Resolver) ImportedElementsInto(into, scope *symbols.Scope, imp *ast.Import) []*symbols.Symbol {
	return r.importedMembersInto(into, scope, imp, false)
}

// ImportedMembersInto enumerates the named and unnamed members imp surfaces
// into into, applying the same visibility and filter admission as a lookup.
func (r *Resolver) ImportedMembersInto(into, scope *symbols.Scope, imp *ast.Import) []*symbols.Symbol {
	return r.importedMembersInto(into, scope, imp, true)
}

// enumEdge is an import edge an enumeration traversed, with the member kinds asked of it.
type enumEdge struct {
	imp     *ast.Import
	unnamed bool
}

// enumResult is an enumeration asked for: imp of scope surfacing into into (nil
// for the members before any filter), with the member kinds asked of it.
// keptMembers is an enumeration kept across enumerations with what it read,
// replayed into a later reader's frame so an edit of a document read drops it.
type keptMembers struct {
	members []*symbols.Symbol
	reads   *readCapture
	route   routeDeps
}

type enumResult struct {
	into, scope *symbols.Scope
	imp         *ast.Import
	unnamed     bool
}

func (r *Resolver) importedMembersInto(into, scope *symbols.Scope, imp *ast.Import, includeUnnamed bool) []*symbols.Symbol {
	if into == nil {
		into = scope
	}
	return r.importedMembersAdmitting(into, scope, imp, includeUnnamed, func() func(*symbols.Symbol) bool {
		return r.importAdmitsInto(into, scope, imp)
	})
}

// ImportedMembersUnfiltered enumerates the members imp reaches before any
// element filter is applied — what a filter had to choose from — the unnamed
// ones too when asked, as ImportedMembersInto lists them.
func (r *Resolver) ImportedMembersUnfiltered(scope *symbols.Scope, imp *ast.Import, includeUnnamed bool) []*symbols.Symbol {
	return r.importedMembersAdmitting(nil, scope, imp, includeUnnamed, func() func(*symbols.Symbol) bool {
		return func(*symbols.Symbol) bool { return true }
	})
}

// importedMembersAdmitting enumerates what imp surfaces into into (nil before
// any filter), admitting members as the predicate admission builds once the
// target is known; the result is kept for the next enumeration asking the same.
func (r *Resolver) importedMembersAdmitting(into, scope *symbols.Scope, imp *ast.Import, includeUnnamed bool, admission func() func(*symbols.Symbol) bool) []*symbols.Symbol {
	if scope == nil || imp == nil || imp.Imported == nil || len(imp.Imported.Parts) == 0 {
		return nil
	}
	key := enumResult{into: into, scope: scope, imp: imp, unnamed: includeUnnamed}
	if kept, done := r.enumResults[key]; done && r.inCondition == 0 && r.routeHolds(kept.route, true) {
		kept.reads.replay(r)
		r.replayRoute(kept.route)
		return kept.members
	}
	r.enumDepth++
	defer func() {
		r.enumDepth--
		if r.enumDepth == 0 {
			clear(r.enumMembers)
		}
	}()
	cut := r.enumCut
	undecided := r.collisionCut
	r.collisionCut = false
	mark := r.markRoute()
	var members []*symbols.Symbol
	reads := r.capturing(func() {
		r.reading(scope, func() {
			members = r.enumerateImported(scope, imp, includeUnnamed, admission)
		})
	})
	// An answer cut at a namespace the route excludes is that route's alone, as is
	// one read past a namespace whose hidden imports were still being computed.
	route := r.routeDepsSince(mark, scope)
	decided := !r.collisionCut
	r.collisionCut = undecided || r.collisionCut
	if decided && r.enumCut == cut && len(route.cut) == 0 && len(r.resolvingImports) == 0 && r.inCondition == 0 && r.settled() {
		journalNew(r, r.enumResults, key, imp)
		r.enumResults[key] = keptMembers{members: members, reads: reads, route: route}
	}
	return members
}

// enumerateImported lists what imp of scope brings, scope's namespace excluded.
func (r *Resolver) enumerateImported(scope *symbols.Scope, imp *ast.Import, includeUnnamed bool, admission func() func(*symbols.Symbol) bool) []*symbols.Symbol {
	target, ok := r.resolveImportTarget(scope, imp)
	if !ok || target == nil {
		return nil
	}
	// What an alias whose target is not yet known brings answers this read only.
	if r.aliasPending(target) {
		r.enumCut++
	}
	admit := admission()
	out := newElementList()
	if imp.Kind == ast.ImportMembership {
		// `import P::x` surfaces x itself; the recursive form adds its subtree.
		// An import of an alias imports that membership, so the name it surfaces
		// is the alias's own (KerML §8.2.3.2).
		named := target
		if alias, ok := r.PartAlias(imp.Imported, len(imp.Imported.Parts)-1); ok {
			named = alias
		}
		if admit(target) {
			out.add(named)
		}
		// A recursive import of an excluded namespace is of the membership alone (KerML 8.3.2.4.6).
		if imp.IsRecursive && !r.entersNamespace(target.Scope) {
			return out.elems
		}
	} else {
		// An import of an excluded namespace brings nothing (KerML 8.3.2.4.6).
		if !r.entersNamespace(target.Scope) {
			return nil
		}
		r.appendNamespaceMembers(out, target, imp, admit, includeUnnamed)
	}
	if imp.IsRecursive {
		r.appendSubtree(out, target, imp, admit, map[symbols.ElementKey]bool{}, includeUnnamed)
	}
	return out.elems
}

// appendNamespaceMembers adds the members of target a namespace import surfaces.
func (r *Resolver) appendNamespaceMembers(out *elementList, target *symbols.Symbol, imp *ast.Import, admit func(*symbols.Symbol) bool, includeUnnamed bool) {
	for _, sym := range r.namespaceChildren(target, imp, includeUnnamed) {
		if admit(sym) {
			out.add(sym)
		}
	}
}

// namespaceChildren lists the memberships of target imp takes (KerML 8.3.2.4.5): the declared ones,
// then the ones only the index holds for a wildcard import or a restored library. Filters are not applied.
func (r *Resolver) namespaceChildren(target *symbols.Symbol, imp *ast.Import, includeUnnamed bool) []*symbols.Symbol {
	children := newElementList()
	// Only an imported membership can be hidden (KerML 7.2.5.4): a namespace
	// whose reachable members are all its own has no collisions to compute.
	imported := r.declaredChildren(target, imp, includeUnnamed, children)
	if r.idx == nil {
		return r.withoutHiddenMembers(target.Scope, r.withoutOwnedNames(target.Scope, children.elems, imported), imported)
	}
	prefix := r.indexedNameOf(target)
	from := importOrigin(imp, prefix)
	for _, sym := range r.idx.LookupDirectChildrenFrom(prefix, from) {
		if !r.admitsUnderName("", from, prefix+"::"+localNameOf(sym), sym) || !r.importSurfaces(imp, prefix, sym) {
			continue
		}
		// An entry re-exported under target through a namespace that hides it is
		// no member of target (see withoutHiddenImports).
		if r.reexportedUnder(prefix, sym) {
			if r.hiddenOnRoute(target.Scope, sym) {
				continue
			}
			imported = true
		}
		children.add(sym)
	}
	return r.withoutHiddenMembers(target.Scope, r.withoutOwnedNames(target.Scope, children.elems, imported), imported)
}

// withoutOwnedNames drops from syms, the members of scope's namespace, what an import
// brought under a name a member the namespace owns bears: that member hides it (KerML 7.2.5.4).
func (r *Resolver) withoutOwnedNames(scope *symbols.Scope, syms []*symbols.Symbol, imported bool) []*symbols.Symbol {
	if scope == nil || !imported {
		return syms
	}
	owned := r.ownedNames(scope)
	if len(owned) == 0 {
		return syms
	}
	out := syms[:0:0]
	for _, sym := range syms {
		names, n := r.memberNames(sym)
		if sym.OwnerScope == scope || !slices.ContainsFunc(names[:n], func(name string) bool { return slices.Contains(owned, name) }) {
			out = append(out, sym)
		}
	}
	return out
}

// declaredChildren adds the members target declares that imp takes and what its imports bring in —
// each by its own `all`, private ones only under imp's (KerML 8.3.2.4.5) — reporting whether any did.
func (r *Resolver) declaredChildren(target *symbols.Symbol, imp *ast.Import, includeUnnamed bool, children *elementList) bool {
	if target.Scope == nil {
		return false
	}
	owned := func(sym *symbols.Symbol) bool {
		if visibleThroughImport(imp, sym) {
			children.add(sym)
		}
		return true
	}
	if includeUnnamed {
		target.Scope.ForEachMember(owned)
	} else {
		for _, sym := range target.Scope.Members() {
			owned(sym)
		}
	}
	imported := false
	r.reading(target.Scope, func() {
		for _, childImp := range r.scopeImports(target.Scope) {
			if !importAllowsPrivate(imp) && !r.importVisibleFrom(target, nil, childImp) {
				continue
			}
			if r.importStack[childImp] {
				r.enumCut++
				continue
			}
			members := r.edgeMembers(target.Scope, childImp, includeUnnamed)
			for _, sym := range members {
				children.add(sym)
			}
			imported = imported || len(members) > 0
		}
	})
	return imported
}

// edgeMembers lists what childImp of scope brings on the route in progress,
// from the enumeration's memo or the kept answers where one holds on it.
func (r *Resolver) edgeMembers(scope *symbols.Scope, childImp *ast.Import, includeUnnamed bool) []*symbols.Symbol {
	edge := enumEdge{imp: childImp, unnamed: includeUnnamed}
	for _, kept := range r.enumMembers[edge] {
		if r.routeHolds(kept.route, true) {
			r.replayRoute(kept.route)
			return kept.members
		}
	}
	if kept, had := r.enumKept[edge]; had && r.inCondition == 0 && r.routeHolds(kept.route, true) {
		kept.reads.replay(r)
		r.replayRoute(kept.route)
		return kept.members
	}
	cut := r.enumCut
	undecided := r.collisionCut
	r.collisionCut = false
	mark := r.markRoute()
	var members []*symbols.Symbol
	r.importStack[childImp] = true
	reads := r.capturing(func() {
		members = r.importedMembersInto(scope, scope, childImp, includeUnnamed)
	})
	delete(r.importStack, childImp)
	route := r.routeDepsSince(mark, scope)
	decided := !r.collisionCut
	r.collisionCut = undecided || r.collisionCut
	// An answer cut at an import in progress, or read past a namespace whose hidden
	// imports were still being computed, is this read's alone.
	if r.enumCut != cut || !decided {
		return members
	}
	r.enumMembers[edge] = append(r.enumMembers[edge], keptMembers{members: members, route: route})
	if len(route.cut) == 0 && len(r.resolvingImports) == 0 && r.inCondition == 0 && r.settled() {
		journalNew(r, r.enumKept, edge, childImp)
		r.enumKept[edge] = keptMembers{members: members, reads: reads, route: route}
	}
	return members
}

// reexportedUnder reports whether the index entry sym under prefix is a
// re-export: an element declared elsewhere that a wildcard import registered there.
func (r *Resolver) reexportedUnder(prefix string, sym *symbols.Symbol) bool {
	if r.idx == nil {
		return false
	}
	return !symbols.FQNIs(sym, prefix, localNameOf(sym))
}

// indexedNameOf is the qualified name the index keys target's children under. A
// symbol declared in a document carries its local name, so the nesting has to
// come from the index.
func (r *Resolver) indexedNameOf(target *symbols.Symbol) string {
	if r.idx == nil {
		return target.Name
	}
	if fqn := r.idx.GetFQN(target); fqn != "" {
		return fqn
	}
	return target.Name
}

// withoutHiddenMembers drops the imported memberships scope hides (KerML
// 7.2.5.4): they are no members of it, so no import of it re-exports them.
// imported reports whether syms holds any membership an import brought; when
// none does there is nothing to hide, and scope's collisions are left uncomputed.
func (r *Resolver) withoutHiddenMembers(scope *symbols.Scope, syms []*symbols.Symbol, imported bool) []*symbols.Symbol {
	if scope == nil || !imported || len(r.importedCollisions(scope).hidden) == 0 {
		return syms
	}
	out := syms[:0:0]
	for _, sym := range syms {
		if !r.hiddenImportMember(scope, sym) {
			out = append(out, sym)
		}
	}
	return out
}

// appendSubtree adds the descendants of target a recursive import surfaces. The
// walk descends through the members the import can see, as the lookup does: a
// namespace it cannot surface hides its own contents too (see eachSubtreeMatch).
func (r *Resolver) appendSubtree(out *elementList, target *symbols.Symbol, imp *ast.Import, admit func(*symbols.Symbol) bool, seen map[symbols.ElementKey]bool, includeUnnamed bool) {
	if target == nil || (target.Scope != nil && target.Scope.BodyLocal()) {
		return
	}
	key := symbols.KeyOf(target)
	if seen[key] {
		return
	}
	seen[key] = true
	children := r.namespaceChildren(target, imp, includeUnnamed)
	for _, sym := range children {
		if admit(sym) {
			out.add(sym)
		}
	}
	// The owned namespaces are read with this one excluded (KerML 8.3.2.4.5).
	r.reading(target.Scope, func() {
		for _, sym := range children {
			if r.ownsMember(target, sym) {
				r.appendSubtree(out, sym, imp, admit, seen, includeUnnamed)
			}
		}
	})
}

// ownsMember reports whether target declares sym: a recursive import descends
// its target's owned namespaces, not the ones imported there (KerML 8.3.2.4.5).
func (r *Resolver) ownsMember(target, sym *symbols.Symbol) bool {
	if target.Scope != nil && sym.OwnerScope == target.Scope {
		return true
	}
	return r.idx != nil && r.idx.DeclaredIn(r.indexedNameOf(target), sym)
}

// ViewExposureConditions returns the view's own and inherited filters and the
// filter clauses on each expose those views state.
func (r *Resolver) ViewExposureConditions(view *symbols.Symbol) []symbols.ElementFilter {
	conditions, exposes := r.ViewExposureFilters(view)
	for _, filter := range exposes {
		if !statesCondition(conditions, filter) {
			conditions = append(conditions, filter)
		}
	}
	return conditions
}

// ViewExposureFilters returns the filters of the view's and its supertypes'
// bodies, and apart from them the filter clause of each of their exposes.
func (r *Resolver) ViewExposureFilters(view *symbols.Symbol) (conditions, exposes []symbols.ElementFilter) {
	if view == nil || !isViewSymbol(view) {
		return nil, nil
	}
	conditions = append([]symbols.ElementFilter{}, r.viewOwnConditions(view)...)
	conditions = appendConditions(conditions, r.inheritedViewConditions(view.Scope))
	expose := func(of *symbols.Symbol) {
		for _, imp := range exposesInView(of.Decl) {
			exposes = appendExposeFilter(exposes, of.Scope, imp)
		}
	}
	if provider, ok := r.model.(supertypeProvider); ok {
		seen := map[*symbols.Symbol]bool{view: true}
		queue := provider.DirectSupertypes(view)
		for len(queue) != 0 {
			super := queue[0]
			queue = queue[1:]
			if super == nil || seen[super] || !isViewSymbol(super) {
				continue
			}
			seen[super] = true
			conditions = appendConditions(conditions, r.viewOwnConditions(super))
			expose(super)
			queue = append(queue, provider.DirectSupertypes(super)...)
		}
	}
	expose(view)
	return conditions, exposes
}

func appendExposeFilter(conditions []symbols.ElementFilter, scope *symbols.Scope, imp *ast.Import) []symbols.ElementFilter {
	if imp == nil || imp.FilterExpr == nil {
		return conditions
	}
	filter := symbols.ElementFilter{Expr: imp.FilterExpr, Scope: scope, Span: imp.FilterExpr.Span()}
	if statesCondition(conditions, filter) {
		return conditions
	}
	return append(conditions, filter)
}

// exposesInView returns the exposes a view usage owns: no other body admits one
// (SysML v2 8.3.26.2 validateExposeOwningNamespace).
func exposesInView(decl ast.Node) []*ast.Import {
	usage, ok := decl.(*ast.Usage)
	if !ok {
		return nil
	}
	var out []*ast.Import
	for _, member := range usage.Members {
		if imp, ok := member.(*ast.Import); ok && imp.IsExpose {
			out = append(out, imp)
		}
	}
	return out
}

// elementList collects elements in the order they were surfaced, once each,
// identified by declaration: a member reached through both its scope and the
// index is one element, and the scope's symbol is kept since it is reached first.
type elementList struct {
	elems []*symbols.Symbol
	seen  map[symbols.ElementKey]bool
}

func newElementList() *elementList {
	return &elementList{seen: map[symbols.ElementKey]bool{}}
}

func (l *elementList) add(sym *symbols.Symbol) {
	if sym == nil {
		return
	}
	key := symbols.KeyOf(sym)
	if l.seen[key] {
		return
	}
	l.seen[key] = true
	l.elems = append(l.elems, sym)
}

// localNameOf is the last segment of sym's name, i.e. the name it is a member under.
func localNameOf(sym *symbols.Symbol) string {
	return symbols.MemberName(sym)
}

// admits reports whether cand satisfies every one of filters. A condition the
// model cannot judge keeps the candidate, so an unevaluable filter never
// silently hides model content; the filter pass reports it.
func (r *Resolver) admits(filters []symbols.ElementFilter, cand *symbols.Symbol) bool {
	if len(filters) == 0 || cand == nil {
		return true
	}
	// A condition's own names are resolved unfiltered, or the condition would
	// filter itself: judging a candidate compiles the condition, which cannot
	// resolve a name whose resolution is what asked.
	if r.inCondition > 0 {
		return true
	}
	judge, ok := r.model.(elementFilterChecker)
	if !ok {
		return true
	}
	admitted := true
	// Evaluating a condition reaches declarations of other documents, which this
	// document does not report on.
	r.aside(func() {
		for _, f := range filters {
			if f.IsZero() {
				continue
			}
			if !judge.SatisfiesElementFilter(f, cand) {
				admitted = false
				return
			}
		}
	})
	return admitted
}

// ImportedBeside reports an element another import of the namespace sym is
// imported into, along scope's lookup path, brings under name and that sym
// read as name would be indistinguishable from: both would be hidden there
// (KerML 7.2.5.4). Nothing where sym is not imported, where the namespace owns
// the name, or where every other is sym itself (an alias of it) or another metaclass.
func (r *Resolver) ImportedBeside(scope *symbols.Scope, name string, sym *symbols.Symbol) (*symbols.Symbol, bool) {
	for s := scope; s != nil; s = s.Parent() {
		var brought bool
		var others []*symbols.Symbol
		for _, imp := range r.scopeImports(s) {
			for _, m := range r.importedMembersInto(s, s, imp, false) {
				if !m.Named() || r.idx.Library(m) || !contributesName(m) || !r.BindsName(m) {
					continue
				}
				if symbols.SameElement(m, sym) {
					brought = true
				} else if names, n := r.memberNames(m); slices.Contains(names[:n], name) {
					others = append(others, m)
				}
			}
		}
		if !brought {
			continue
		}
		if r.ownsName(s, name) {
			return nil, false
		}
		if dup := r.duplicatesOf(sym, others); len(dup) > 0 {
			return dup[0], true
		}
		return nil, false
	}
	return nil, false
}
