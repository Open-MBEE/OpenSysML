package resolve

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/suggest"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// walkQualified resolves a qualified name segment-by-segment, storing each
// segment's resolved symbol in the resolver's side table.
// hide, when set, makes the bindings of a reference subsetting's own borrowed
// name invisible to the first segment's lookup.
func (r *Resolver) walkQualified(scope *symbols.Scope, qn *ast.QualifiedName, hide *refFilter) resolution {
	if len(qn.Parts) == 0 {
		return resolution{}
	}

	// Single-segment qualified names (like type references) should use full
	// unqualified lookup (including imports), not just outward scope lookup.
	// Fall back to normal qualified lookup if scope is nil.
	if len(qn.Parts) == 1 && !qn.Global && scope != nil {
		res := r.walkUnqualifiedReading(scope, qn.Parts[0].Text, hide, r.startedFor == qn)
		if res.ok {
			res.sym = r.resolvedPart(qn, 0, res.sym)
		}
		if !res.ok || r.AliasNamesNothing(res.sym) {
			r.unresolved(scope, qn)
			return resolution{}
		}
		return res
	}

	// Resolve the first segment. A non-global name first searches the enclosing
	// scope chain; a global ($::) name starts at the document root. When the
	// local scope tree has no match, fall back to the global qualified-name
	// index so top-level names declared in other documents resolve.
	//
	// For non-global names, use import-aware unqualified lookup so that
	// multi-segment names like TrafficLightColor::green can resolve the first
	// segment via wildcard imports (e.g., import Def1::*).
	first := qn.Parts[0].Text
	var cur *symbols.Symbol
	if qn.Global {
		cur = r.lookupInRoot(scope, first)
	} else {
		// Use import-aware lookup for first segment of multi-part names
		cur = r.leadingSegment(scope, qn, hide)
	}
	if cur == nil {
		cur = r.lookupGlobalTop(scope, first)
	}
	if cur == nil {
		r.unresolvedNamespace(scope, qn, first)
		return resolution{}
	}
	cur = r.resolvedPart(qn, 0, cur)

	return r.walkQualifiedTail(scope, qn, cur, 1, hide)
}

// leadingSegment resolves the first segment of qn, a name of several segments,
// from scope; that of an import's own target is memoized (importLeads).
func (r *Resolver) leadingSegment(scope *symbols.Scope, qn *ast.QualifiedName, hide *refFilter) *symbols.Symbol {
	imp := r.leadOf
	// An import's target is read with nothing hidden but what it names itself.
	plain := hide == nil || *hide == refFilter{namingTarget: qn}
	remember := imp != nil && imp.Imported == qn && plain && r.inCondition == 0
	if lead, done := r.importLeads[imp]; done && remember {
		r.Depend(lead.DocName)
		return lead
	}
	res := r.walkUnqualifiedHiding(scope, qn.Parts[0].Text, hide.forLeadingSegment())
	if res.sym != nil && remember && !r.leadPassed {
		journalNew(r, r.importLeads, imp, imp)
		r.importLeads[imp] = res.sym
	}
	return res.sym
}

// walkQualifiedTail resolves qn's segments from start beneath cur, each hiding
// what hide covers among the members it reaches. Several members under the
// last segment are ambiguous unless an invocation calls them.
func (r *Resolver) walkQualifiedTail(scope *symbols.Scope, qn *ast.QualifiedName, cur *symbols.Symbol, start int, hide *refFilter) resolution {
	hide = hide.forTail()
	last := len(qn.Parts) - 1
	var featuringOwner *symbols.Symbol
	for i := start; i <= last; i++ {
		var all []*symbols.Symbol
		var ok bool
		all, ok = r.qualifiedSegment(scope, qn, cur, i, hide, &featuringOwner)
		if !ok {
			return resolution{}
		}
		if i == last && r.startedFor == qn {
			if all = r.membersReadingMarkers(cur, all, qn.Parts[i].Text, hide); len(all) == 0 {
				r.unresolvedMember(scope, qn, cur, i)
				return resolution{}
			}
		}
		if len(all) > 1 && !(i == last && r.invocationNames[qn]) {
			r.ambiguous(qn, len(all))
			return resolution{}
		}
		cur = r.resolvedPart(qn, i, all[0])
		if r.AliasNamesNothing(cur) {
			r.unresolved(scope, qn)
			return resolution{}
		}
	}
	return resolution{sym: cur, ok: true, featuringOwner: featuringOwner}
}

// qualifiedSegment returns the members of cur that qn's segment i names, in
// lookup order, or reports the name unresolved when the segment reaches none.
func (r *Resolver) qualifiedSegment(scope *symbols.Scope, qn *ast.QualifiedName, cur *symbols.Symbol, i int, hide *refFilter, featuringOwner **symbols.Symbol) ([]*symbols.Symbol, bool) {
	all := r.membersNamedWithFeaturing(scope, cur, qn.Parts[i].Text, qn.Global, hide, featuringOwner)
	if len(all) == 0 {
		r.unresolvedMember(scope, qn, cur, i)
		return nil, false
	}
	return all, true
}

// membersNamed returns the members of cur a segment spelled name reaches from
// scope (global: a `$::`-rooted name), less those hide covers, in lookup
// order; it records nothing.
func (r *Resolver) membersNamed(scope *symbols.Scope, cur *symbols.Symbol, name string, global bool, hide *refFilter) []*symbols.Symbol {
	return r.membersNamedWithFeaturing(scope, cur, name, global, hide, nil)
}

func (r *Resolver) membersNamedWithFeaturing(scope *symbols.Scope, cur *symbols.Symbol, name string, global bool, hide *refFilter, featuringOwner **symbols.Symbol) []*symbols.Symbol {
	if featuringOwner != nil {
		*featuringOwner = nil
	}
	from := r.ReferringNamespaceFQN(scope)
	all := r.ownMembersNamed(scope, cur, name, hide)

	// If local lookup fails (or no scope), look the segment up under the FQN
	// walked so far. This handles cases like ScalarValues::Real where
	// ScalarValues is a package from stdlib that was indexed with full FQNs
	// but doesn't have a populated Scope, at any nesting depth.
	memberFQN := r.registeredFQN(cur) + "::" + name
	if len(all) == 0 && r.idx != nil {
		if visible, settled := r.registeredMembersNamed(scope, cur, name, memberFQN, from, global, hide); settled {
			return visible
		}
	}

	// The name exists under cur but only because a private import surfaced it
	// there: it is invisible from here (KerML 8.2.3.3), and the member search
	// below reaches cached symbols by a route that does not know that.
	if len(all) == 0 && r.idx != nil && r.idx.HiddenFrom(memberFQN, r.memberLookupOrigin(cur, from)) {
		return nil
	}

	// A segment may name a member the current symbol inherits rather than
	// declares: `engine::'4cylEngine'` reaches the variants of the type
	// `engine` is typed by.
	if len(all) == 0 {
		if sym, ok := r.memberNamedThrough(scope, cur, name, hide); ok {
			all = []*symbols.Symbol{sym}
		}
	}

	// A member another general still passes on, past a redefinition on one path, is named as a
	// chain reads it, where no other route names one.
	if len(all) == 0 && r.model != nil && cur.Kind != symbols.SymbolPackage {
		if passed, ok := r.passedOnMembersNamed(cur, name, hide, featuringOwner); ok {
			return passed
		}
	}
	return all
}

// ownMembersNamed returns the members named name that cur declares, else the one it
// inherits, else the one its imports surface to scope, less those hide covers.
func (r *Resolver) ownMembersNamed(scope *symbols.Scope, cur *symbols.Symbol, name string, hide *refFilter) []*symbols.Symbol {
	var all []*symbols.Symbol

	// Try local scope lookup first if available. A segment names a member of
	// the namespace the walk has reached, so it reaches only the visible ones.
	if cur.Scope != nil {
		all = hide.without(r.namedThroughNamespaces(r.LocalBindings(cur.Scope, name)))
	}

	// A feature cur's notation implies is its member under the name of the library feature it
	// redefines, in place of that feature (KerML 8.3.3.3.4, 8.3.3.1.10).
	if len(all) == 0 {
		if member, ok := r.impliedMember(cur, name, hide); ok {
			all = []*symbols.Symbol{member}
		}
	}

	// A member cur inherits hides one its imports surface (KerML 8.3.3.1.4);
	// what cur's features redefine is not inherited (KerML 8.3.3.3.6).
	if len(all) == 0 {
		if sym, ok := r.lookupContributedMember(cur, name, hide); ok &&
			visibleAsInheritedMember(cur, sym) && r.namedThroughNamespace(sym) {
			if sym, ok = r.inheritedAsFrom(cur, sym, hide); ok {
				all = []*symbols.Symbol{sym}
			}
		}
	}

	if len(all) == 0 && cur.Scope != nil {
		if sym, ok := r.lookupImportedMember(cur, cur.Scope, scope, name, r.allVisible > 0); ok && !hide.hides(sym) {
			all = []*symbols.Symbol{sym}
		}
	}
	return all
}

// impliedMember is the feature the notation of owner implies under name, the library feature it
// redefines giving it that name (KerML 8.3.3.3.4), unless hide covers it.
func (r *Resolver) impliedMember(owner *symbols.Symbol, name string, hide *refFilter) (*symbols.Symbol, bool) {
	if owner == nil || owner.Kind == symbols.SymbolPackage {
		return nil, false
	}
	implied, ok := r.model.(impliedMemberLookuper)
	if !ok {
		return nil, false
	}
	member := implied.ImpliedMemberNamed(owner, name)
	return member, member != nil && !hide.hides(member)
}

// registeredMembersNamed reads the index for memberFQN, the segment name under cur: settled, the members hide
// leaves visible, none when all the name reaches are filtered out; unsettled, another route may still name one.
func (r *Resolver) registeredMembersNamed(scope *symbols.Scope, cur *symbols.Symbol, name, memberFQN, from string, global bool, hide *refFilter) (visible []*symbols.Symbol, settled bool) {
	origin := r.memberLookupOrigin(cur, from)
	found := spelled(r.idx.LookupQualifiedFrom(memberFQN, origin), name)
	if !global {
		found = r.notConflatedWith(cur, found)
	}
	// A loaded namespace replacing a library's does not read what the library imported.
	found = r.idx.WithoutLibraryImports(cur, memberFQN, found)
	candidates := r.withoutHiddenImports(cur.Scope, name, r.namedUnder(r.registeredFQN(cur),
		r.admittedUnder(r.documentOf(scope), origin, memberFQN, found)))
	switch visible := hide.without(candidates); {
	case len(visible) > 0:
		return visible, true
	case len(candidates) > 0:
		// Only what the reference must not see is declared here; a general may
		// still contribute the name.
	case len(found) > 0:
		// Every candidate the name reaches is filtered out, so it is not a member of the
		// namespace it appears under (KerML 8.2.4) and no other route may recover it.
		return nil, true
	}
	return nil, false
}

// memberNamedThrough is the member cur inherits under name, read through the imports
// of cur visible to a reference from scope.
func (r *Resolver) memberNamedThrough(scope *symbols.Scope, cur *symbols.Symbol, name string, hide *refFilter) (*symbols.Symbol, bool) {
	// An import of cur surfaces the name only to a reference it is visible to.
	visible := func(imp *ast.Import) bool {
		return r.allVisible > 0 || r.importVisibleFrom(cur, scope, imp)
	}
	sym, ok := r.lookupMemberThrough(cur, name, hide, visible)
	if !ok || !r.namedThroughNamespace(sym) || hide.hides(sym) {
		return nil, false
	}
	return r.inheritedAsFrom(cur, sym, hide)
}

// passedOnMembersNamed answers the parameter an action node's notation states under
// name, else the feature a general of cur still passes on under it.
func (r *Resolver) passedOnMembersNamed(cur *symbols.Symbol, name string, hide *refFilter, featuringOwner **symbols.Symbol) ([]*symbols.Symbol, bool) {
	// A parameter an action node's notation states is the member, in place of the one it redefines.
	if stated, ok := r.model.(interface {
		NodeParameterNamed(*symbols.Symbol, string) *symbols.Symbol
	}); ok {
		if parameter := stated.NodeParameterNamed(cur, name); parameter != nil {
			return hide.without([]*symbols.Symbol{parameter}), true
		}
	}
	if sym, ok := r.soleReadMember(cur, name); ok && sym.IsFeature() && !hide.hides(sym) && visibleAsInheritedMember(cur, sym) &&
		r.namedThroughNamespace(sym) && sym.OwnerScope != nil && slices.Contains(r.GeneralsClosure(cur), sym.OwnerScope.Owner()) {
		owner := sym.OwnerScope.Owner()
		if supers, ok := r.model.(supertypeClosureProvider); featuringOwner != nil && ok && !symbols.SameElement(cur, owner) &&
			!slices.ContainsFunc(supers.AllSupertypes(cur), func(general *symbols.Symbol) bool {
				return symbols.SameElement(general, owner)
			}) {
			*featuringOwner = owner
		}
		return []*symbols.Symbol{sym}, true
	}
	return nil, false
}

// spelled keeps the index entries name, one segment, may name (symbols.Spells).
func spelled(cands []*symbols.Symbol, name string) []*symbols.Symbol {
	misread := func(sym *symbols.Symbol) bool { return sym != nil && !symbols.Spells(sym, name) }
	if !slices.ContainsFunc(cands, misread) {
		return cands
	}
	return slices.DeleteFunc(slices.Clone(cands), misread)
}

// notConflatedWith drops candidates another namespace of cur's name, or of its qualified name's spelling, owns:
// only the members of the one the walk resolved continue it (KerML 8.2.3.5). A `$::`-rooted name is exempt.
func (r *Resolver) notConflatedWith(cur *symbols.Symbol, cands []*symbols.Symbol) []*symbols.Symbol {
	if cur == nil || cur.Scope == nil {
		return cands
	}
	kept := make([]*symbols.Symbol, 0, len(cands))
	for _, sym := range cands {
		if sym != nil && sym.OwnerScope != nil {
			if owner := sym.OwnerScope.Owner(); owner != nil && owner != cur &&
				(owner.Name == cur.Name || r.registeredFQN(owner) == r.registeredFQN(cur)) {
				continue
			}
		}
		kept = append(kept, sym)
	}
	return kept
}

// registeredFQN is the name a symbol's own members are indexed under: the path
// the index walks for a parsed symbol, and the already-qualified name a symbol
// restored from a cache record carries.
func (r *Resolver) registeredFQN(sym *symbols.Symbol) string {
	if r.idx == nil || sym == nil {
		return ""
	}
	if fqn := r.idx.GetFQN(sym); fqn != "" {
		return fqn
	}
	return sym.Name
}

// ReferringNamespaceFQN returns the fully-qualified name of the namespace a
// reference made in scope belongs to, or "" for one made outside any namespace.
// It is the context a qualified lookup is answered in: a name a private wildcard
// import brought into a namespace is a member of it but visible only from
// within (KerML 8.2.3.3), so `Mid::Hidden` resolves inside Mid and nowhere else.
func (r *Resolver) ReferringNamespaceFQN(scope *symbols.Scope) string {
	if r.idx == nil {
		return ""
	}
	for s := scope; s != nil; s = s.Parent() {
		if owner := s.Owner(); owner != nil && owner.Named() {
			return r.idx.GetFQN(owner)
		}
	}
	return ""
}

// lookupInRoot finds a name in the document root scope reachable from scope.
func (r *Resolver) lookupInRoot(scope *symbols.Scope, name string) *symbols.Symbol {
	root := rootOf(scope)
	if root == nil {
		return nil
	}
	sym, _ := root.LookupLocal(name)
	return sym
}

// lookupGlobalTop finds a top-level (single-segment FQN) symbol in the global
// index. Resolution there is single-valued (KerML 8.2.3.5), so two root
// namespaces of one name make the first the answer, not an error: only a
// Namespace's own members must be distinguishable, and the global namespace is
// not one.
func (r *Resolver) lookupGlobalTop(scope *symbols.Scope, name string) *symbols.Symbol {
	// A name reached here may be one a filtered import surfaced at a document's
	// root, so the conditions of the routes registering it decide it here too.
	syms := r.globalCandidates(scope, name)
	if len(syms) == 0 {
		return nil
	}
	return syms[0]
}

// rootOf returns the topmost ancestor of scope (the document root), or nil.
func rootOf(scope *symbols.Scope) *symbols.Scope {
	if scope == nil {
		return nil
	}
	for scope.Parent() != nil {
		scope = scope.Parent()
	}
	return scope
}

// unresolved records an unresolved-reference diagnostic, offering the spellings
// a simple name may have meant. A qualified name already says where to look, so
// only an unqualified one is second-guessed.
func (r *Resolver) unresolved(scope *symbols.Scope, qn *ast.QualifiedName) {
	delete(r.ambiguities, qn)
	if r.quiet > 0 {
		// Nothing is reported, and the hint would resolve the imports around qn
		// in turn, each unresolved one asking for its own hint.
		return
	}
	msg := unresolvedReferencePrefix + qnText(qn)
	var fixes []diag.Fix
	if len(qn.Parts) == 1 && !qn.Global && !r.Unhinted {
		name := qn.Parts[0].Text
		msg = r.unresolvedMessage(scope, name, qn)
		fixes = r.unresolvedFixes(scope, name, qn)
	}
	r.reportQualified(qn, Diagnostic{
		Span:    qn.Span(),
		Message: msg,
		Code:    CodeUnresolved,
		Fixes:   fixes,
	})
}

// unresolvedMember records an unresolved-reference diagnostic for a qualified
// name whose segment i names no member of cur, offering the members it is the
// unquoted start of: `T::SA` may mean `T::'SA-506'`.
func (r *Resolver) unresolvedMember(scope *symbols.Scope, qn *ast.QualifiedName, cur *symbols.Symbol, i int) {
	delete(r.ambiguities, qn)
	r.reportQualified(qn, Diagnostic{
		Span:    qn.Span(),
		Message: unresolvedReferencePrefix + r.UnresolvedMember(scope, qn, cur, i),
		Code:    CodeUnresolved,
	})
}

// unresolvedNamespace records an unresolved-reference diagnostic for a
// qualified name whose qualifying namespace ns is not loaded at all. When
// exactly one importable declaration answers to the first segment, the
// diagnostic says so — a reference into a library the name was not imported
// from — with fixes writing it qualified or importing its package; otherwise
// it names elements of the same simple name found elsewhere, which is what a
// reference into a library the workspace does not have looks like. The
// qualified spelling is offered only when its whole path resolves.
func (r *Resolver) unresolvedNamespace(scope *symbols.Scope, qn *ast.QualifiedName, ns string) {
	if !qn.Global && len(qn.Parts) > 1 {
		s := r.suggestionFor(scope, ns, qn)
		if cand, ok := r.importCandidate(s.spellings, ns); ok && r.candidatePathResolves(scope, qn, cand) {
			rest := qnText(&ast.QualifiedName{Parts: qn.Parts[1:]})
			msg := fmt.Sprintf("unresolved reference: %s — %q is not visible here; did you mean %s? To use the bare name, import its package: %s",
				qnText(qn), ns, cand+"::"+rest, importStatement(cand))
			written := suggest.Notation(cand)
			fixes := []diag.Fix{{
				Title: "Change " + titled(ns) + " to " + titled(written),
				Edits: []diag.Edit{diag.Replace(qn.Parts[0].Span, written)},
			}}
			if fix, ok := r.importFix(scope, ns, cand); ok {
				fixes = append(fixes, fix)
			}
			r.reportQualified(qn, Diagnostic{Span: qn.Span(), Message: msg, Code: CodeUnresolved, Fixes: fixes})
			return
		}
	}
	msg := "unresolved reference: " + qnText(qn)
	if r.idx != nil && len(qn.Parts) > 1 {
		last := qn.Parts[len(qn.Parts)-1].Text
		if cands := r.idx.DeclaredFQNsEndingIn(last, 3); len(cands) > 0 {
			msg += fmt.Sprintf(" (no namespace %q is loaded; %q is declared as %s)",
				ns, last, strings.Join(cands, ", "))
		}
	}
	r.reportQualified(qn, Diagnostic{Span: qn.Span(), Message: msg, Code: CodeUnresolved})
}

// candidatePathResolves reports whether qn rewritten to start at cand names
// an element, mirroring walkQualifiedTail — aliases followed, ambiguity
// refused — so only a path the rewritten name would actually resolve is
// offered.
func (r *Resolver) candidatePathResolves(scope *symbols.Scope, qn *ast.QualifiedName, cand string) bool {
	first := r.idx.Declaring(cand)
	if first == nil || r.AliasNamesNothing(first) {
		return false
	}
	cur := r.AliasedElement(first)
	last := len(qn.Parts) - 1
	for i := 1; i <= last; i++ {
		all := r.membersNamed(scope, cur, qn.Parts[i].Text, false, nil)
		if len(all) == 0 || (len(all) > 1 && !(i == last && r.invocationNames[qn])) {
			return false
		}
		if r.AliasNamesNothing(all[0]) {
			return false
		}
		cur = r.AliasedElement(all[0])
	}
	return true
}

// ambiguous records an ambiguity diagnostic reporting the number of matches.
func (r *Resolver) ambiguous(qn *ast.QualifiedName, n int) {
	journalNew(r, r.ambiguities, qn, qn)
	r.ambiguities[qn] = n
	r.reportQualified(qn, Diagnostic{
		Span:    qn.Span(),
		Message: fmt.Sprintf("ambiguous reference: %s (%d candidates)", qnText(qn), n),
		Code:    CodeAmbiguous,
	})
}

func (r *Resolver) reportQualified(qn *ast.QualifiedName, d Diagnostic) {
	if r.quiet == 0 {
		if r.reportedQualified[qn] {
			return
		}
		journalNew(r, r.reportedQualified, qn, qn)
		r.reportedQualified[qn] = true
	}
	r.report(d)
}
