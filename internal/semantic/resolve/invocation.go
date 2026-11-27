package resolve

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// ResolveInvocationName resolves a called name as ResolveQualified does, except that several
// declarations under a qualified name denote the first: overload selection picks the one run.
// Hiding is in force as for any name (KerML 7.2.5.4): a name two imports bring as distinct
// functions is no member, so the call is unresolved there.
func (r *Resolver) ResolveInvocationName(scope *symbols.Scope, qn *ast.QualifiedName) (*symbols.Symbol, bool) {
	if qn == nil {
		return nil, false
	}
	journalNew(r, r.invocationNames, qn, qn)
	r.invocationNames[qn] = true
	journalNew(r, r.invocationScopes, qn, qn)
	r.invocationScopes[qn] = scope
	return r.resolveQualified(scope, qn, nil)
}

// InvocationScope is the scope the walk read the called name qn in — a feature value's
// declaring scope, a body's own — so a later selection among what qn denotes starts there.
func (r *Resolver) InvocationScope(qn *ast.QualifiedName) (*symbols.Scope, bool) {
	scope, ok := r.invocationScopes[qn]
	return scope, ok && scope != nil
}

// InvocationCandidates returns every declaration a called name may denote from scope, in
// lookup order (ResolveInvocationName reaches the first), an alias standing for its target;
// library functions need an import.
func (r *Resolver) InvocationCandidates(scope *symbols.Scope, qn *ast.QualifiedName) []*symbols.Symbol {
	if qn == nil || len(qn.Parts) == 0 {
		return nil
	}
	journalNew(r, r.invocationNames, qn, qn)
	r.invocationNames[qn] = true
	if len(qn.Parts) != 1 || qn.Global || scope == nil {
		var out []*symbols.Symbol
		r.aside(func() { out = r.qualifiedCandidates(scope, qn) })
		return out
	}
	var out []*symbols.Symbol
	r.aside(func() { out = r.unqualifiedCandidates(scope, qn.Parts[0].Text) })
	return out
}

// qualifiedCandidates resolves qn as an invocation name and widens the last
// segment to every member it names under its qualifier, or at the root for `$::f`.
func (r *Resolver) qualifiedCandidates(scope *symbols.Scope, qn *ast.QualifiedName) []*symbols.Symbol {
	sym, ok := r.resolveQualified(scope, qn, nil)
	if !ok || sym == nil {
		return nil
	}
	out := []*symbols.Symbol{sym}
	last := len(qn.Parts) - 1
	if last == 0 {
		return r.appendNamed(out, r.rootCandidates(scope, qn.Parts[0].Text))
	}
	parts := r.parts[qn]
	if len(parts) <= last || parts[last-1] == nil {
		return out
	}
	qualifier := parts[last-1]
	all, ok := r.qualifiedSegment(scope, qn, qualifier, last, nil)
	if !ok {
		return out
	}
	return r.appendNamed(out, append(all, r.surfacedMembers(qualifier, scope, qn.Parts[last].Text)...))
}

// appendNamed appends each of found, an alias standing for its target, skipping aliases of nothing.
func (r *Resolver) appendNamed(out, found []*symbols.Symbol) []*symbols.Symbol {
	for _, sym := range found {
		if !r.AliasNamesNothing(sym) {
			out = appendSymbol(out, sym)
		}
	}
	return out
}

// rootCandidates returns every top-level declaration name denotes from scope: the
// document root's own, then those of the global index.
func (r *Resolver) rootCandidates(scope *symbols.Scope, name string) []*symbols.Symbol {
	var out []*symbols.Symbol
	if root := rootOf(scope); root != nil {
		out, _ = r.localBindingCandidates(root, name)
	}
	for _, sym := range r.globalCandidates(scope, name) {
		out = appendSymbol(out, sym)
	}
	return out
}

// globalCandidates returns every top-level declaration of name the global index
// admits from scope, in index order (lookupGlobalTop's first), except that from
// a workspace document its own documents' declarations come before a bundled
// library's: a root package shadows a library package of its name from every
// workspace document, as it does from its own, while the library's documents
// keep resolving among themselves.
func (r *Resolver) globalCandidates(scope *symbols.Scope, name string) []*symbols.Symbol {
	if r.idx == nil {
		return nil
	}
	doc := r.documentOf(scope)
	cands := r.withoutHiddenImports(rootOf(scope), name,
		r.admittedUnder(doc, r.ReferringNamespaceFQN(scope), name, r.idx.LookupQualified(name)))
	if r.idx.IsLibraryDocument(doc) {
		return cands
	}
	return r.workspaceDeclaredFirst(cands)
}

// workspaceDeclaredFirst orders the candidates declared by the workspace's own
// documents before those a bundled library document declares, keeping each
// group's order. The slice is left alone when nothing moves.
func (r *Resolver) workspaceDeclaredFirst(cands []*symbols.Symbol) []*symbols.Symbol {
	var library []*symbols.Symbol
	var own []*symbols.Symbol
	for i, sym := range cands {
		if sym == nil || !r.idx.IsLibraryDocument(sym.DocName) {
			if library != nil {
				own = append(own, sym)
			}
			continue
		}
		if library == nil {
			own = append(make([]*symbols.Symbol, 0, len(cands)), cands[:i]...)
		}
		library = append(library, sym)
	}
	if library == nil || len(own) == 0 {
		return cands
	}
	return append(own, library...)
}

// surfacedMembers returns every member name reaches in cur in the category
// qualifiedSegment binds it in — its generals, else its imports — and none when cur owns one.
func (r *Resolver) surfacedMembers(cur *symbols.Symbol, from *symbols.Scope, name string) []*symbols.Symbol {
	if cur == nil {
		return nil
	}
	if len(r.namedThroughNamespaces(r.LocalBindings(cur.Scope, name))) > 0 {
		return nil
	}
	var out []*symbols.Symbol
	if all, ok := r.model.(contributedMembersLookuper); ok {
		for _, found := range all.LookupContributedMembers(cur, name) {
			if visibleAsInheritedMember(cur, found) && r.namedThroughNamespace(found) {
				out = appendSymbol(out, found)
			}
		}
	}
	if len(out) > 0 || cur.Scope == nil {
		return out
	}
	for _, imp := range r.scopeImports(cur.Scope) {
		if r.importStack[imp] || r.resolvingImports[imp] ||
			!r.importPrefixAvailable(cur.Scope, imp, name) || !r.importVisibleFrom(cur, from, imp) {
			continue
		}
		r.importStack[imp] = true
		for _, found := range r.importMatchesAll(cur.Scope, imp, name) {
			if r.namedThroughNamespace(found) {
				out = appendSymbol(out, found)
			}
		}
		delete(r.importStack, imp)
	}
	return out
}

// unqualifiedCandidates walks the scopes as walkUnqualifiedHiding does, stopping at the
// first step that binds name, whose owned members and imports yield every match.
func (r *Resolver) unqualifiedCandidates(scope *symbols.Scope, name string) []*symbols.Symbol {
	one := func(sym *symbols.Symbol, ok bool) ([]*symbols.Symbol, bool) {
		if !ok || sym == nil {
			return nil, false
		}
		if r.AliasNamesNothing(sym) {
			return nil, true
		}
		return []*symbols.Symbol{sym}, true
	}
	var importer *symbols.Scope
	var imported []*symbols.Symbol
	for s := scope; s != nil; s = s.Parent() {
		if out, ok := r.localBindingCandidates(s, name); ok {
			return out
		}
		if out, ok := one(r.acceptPayload(s, name)); ok {
			return out
		}
		if out, ok := one(r.implicitlyNamedMember(s, name, nil)); ok {
			return out
		}
		if out, ok := r.visibleMemberCandidates(r.scopeOwner(s), name); ok {
			return out
		}
		// The scopes around the first were searched from it, imports included.
		if s != scope {
			if s == importer {
				return imported
			}
			continue
		}
		if out := r.importedCandidates(s, name, true); len(out) > 0 {
			return out
		}
		// A loop's condition is the loop's own expression: the body's imports do not reach it.
		for fromGuard, enclosing := s.GuardView(), s.Parent(); enclosing != nil; fromGuard, enclosing = enclosing.GuardView(), enclosing.Parent() {
			if out, ok := r.localBindingCandidates(enclosing, name); ok {
				return out
			}
			if out, ok := one(r.acceptPayload(enclosing, name)); ok {
				return out
			}
			if imported = r.importedCandidates(enclosing, name, !fromGuard); len(imported) > 0 {
				importer = enclosing
				break
			}
		}
	}
	if root := rootOf(scope); root != nil {
		if out, ok := r.localBindingCandidates(root, name); ok {
			return out
		}
	}
	if out, ok := one(r.nestedInRedefined(scope, name, nil)); ok {
		return out
	}
	return r.namingSomething(r.globalCandidates(scope, name))
}

// importedCandidates is importedName over every match the imports of scope yield.
func (r *Resolver) importedCandidates(scope *symbols.Scope, name string, own bool) []*symbols.Symbol {
	if out := r.namingSomething(r.inheritedImportCandidates(scope, name)); len(out) > 0 || !own {
		return out
	}
	return r.importMatches(scope, name)
}

// localBindingCandidates is localBinding over every owned member of scope binding name
// (localBinding's first), and reports whether that step binds name at all.
func (r *Resolver) localBindingCandidates(scope *symbols.Scope, name string) ([]*symbols.Symbol, bool) {
	first, ok := r.localBinding(scope, name, nil)
	if !ok {
		return nil, false
	}
	if r.AliasNamesNothing(first) {
		return nil, true
	}
	out := []*symbols.Symbol{first}
	for _, sym := range r.LocalBindings(scope, name) {
		if !r.AliasNamesNothing(sym) {
			out = appendSymbol(out, sym)
		}
	}
	return out, true
}

// visibleMemberCandidates is visibleMember with every import of sym's scope
// contributing, and reports whether that step binds name at all.
func (r *Resolver) visibleMemberCandidates(sym *symbols.Symbol, name string) ([]*symbols.Symbol, bool) {
	if r.model == nil || sym == nil {
		return nil, false
	}
	admits := func(found *symbols.Symbol) (*symbols.Symbol, bool) {
		if !visibleAsInheritedMember(sym, found) {
			return nil, false
		}
		return r.inheritedAs(sym, found)
	}
	if found, ok := r.model.LookupMember(sym, name); ok {
		if found, ok = admits(found); !ok {
			return nil, false
		}
		if r.AliasNamesNothing(found) {
			return nil, true
		}
		out := []*symbols.Symbol{found}
		// Each general type contributes its own declaration of a name sym does not declare.
		if all, ok := r.model.(contributedMembersLookuper); ok && !declaresLocally(sym, found, name) {
			for _, other := range all.LookupContributedMembers(sym, name) {
				if other, ok := admits(other); ok && !r.AliasNamesNothing(other) {
					out = appendSymbol(out, other)
				}
			}
		}
		return out, true
	}
	if sym.Scope == nil {
		return nil, false
	}
	var out []*symbols.Symbol
	for _, imp := range r.scopeImports(sym.Scope) {
		if r.resolvingImports[imp] || !r.importPrefixAvailable(sym.Scope, imp, name) {
			continue
		}
		for _, found := range r.importMatchesAll(sym.Scope, imp, name) {
			if found, ok := admits(found); ok && !r.AliasNamesNothing(found) {
				out = appendSymbol(out, found)
			}
		}
	}
	return out, len(out) > 0
}

// contributedMembersLookuper is the member lookup that can list the declaration
// each of a type's generals contributes under one name; *semantics.Model implements it.
type contributedMembersLookuper interface {
	LookupContributedMembers(sym *symbols.Symbol, name string) []*symbols.Symbol
}

// declaresLocally reports whether found is the member sym itself declares under name.
func declaresLocally(sym, found *symbols.Symbol, name string) bool {
	if sym.Scope == nil {
		return false
	}
	local, ok := sym.Scope.LookupLocal(name)
	return ok && local == found
}

// importMatches returns the declarations named name surfaced by the imports
// declared directly in scope, in import order.
func (r *Resolver) importMatches(scope *symbols.Scope, name string) []*symbols.Symbol {
	var out []*symbols.Symbol
	for _, imp := range r.scopeImports(scope) {
		if r.resolvingImports[imp] || !r.importPrefixAvailable(scope, imp, name) {
			continue
		}
		for _, sym := range r.importMatchesAll(scope, imp, name) {
			if !r.AliasNamesNothing(sym) {
				out = appendSymbol(out, sym)
			}
		}
	}
	return out
}

// namingSomething drops the aliases of syms that name nothing.
func (r *Resolver) namingSomething(syms []*symbols.Symbol) []*symbols.Symbol {
	var out []*symbols.Symbol
	for _, sym := range syms {
		if !r.AliasNamesNothing(sym) {
			out = appendSymbol(out, sym)
		}
	}
	return out
}

// appendSymbol appends sym to out unless it is already there.
func appendSymbol(out []*symbols.Symbol, sym *symbols.Symbol) []*symbols.Symbol {
	for _, seen := range out {
		if seen == sym {
			return out
		}
	}
	return append(out, sym)
}
