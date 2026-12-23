package semantics

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// ReferencedFeature returns the feature sym reference-subsets: the target of
// the single `references` / `::>` edge its declaration may carry (KerML
// 8.3.3.3.9, "A Feature can have at most one ownedReferenceSubsetting"), or
// nil when it has none or the target does not resolve.
//
// The `perform` and `event` shorthands declare that edge without the keyword:
// `perform providePower.generateTorque` is a perform action usage whose
// performed action is related to it by reference subsetting (SysML 7.17.6).
//
// The result is memoized. Resolution of the target runs member lookup, which
// consults this relation in turn, so a symbol already being resolved yields nil
// rather than recursing.
func (m *Model) ReferencedFeature(sym *symbols.Symbol) *symbols.Symbol {
	if sym == nil {
		return nil
	}
	defer m.own(sym).LeaveDoc()
	if cached, ok := m.referenced[sym]; ok {
		return cached
	}
	if m.resolvingRef[sym] {
		return nil
	}
	m.resolvingRef[sym] = true
	defer delete(m.resolvingRef, sym)

	var out *symbols.Symbol
	if sym.Recorded() {
		if !sym.Facts.References.IsZero() {
			out = m.recordedElement(sym.Facts.References)
		}
	} else if node := referenceSubsettingTarget(sym); node != nil {
		if target, ok := m.resolver.ResolveReferenceTarget(referenceScope(sym), sym.Decl, node); ok && target != sym {
			out = target
		}
	} else if u, isUsage := sym.Decl.(*ast.Usage); isUsage && u.IsVariantReference() && sym.Named() {
		// A bare `variant X` is a VariantReference (SysML.xtext:642): a
		// reference usage subsetting the like-named feature visible outside.
		if named, ok := m.resolver.LookupNameExcluding(sym.OwnerScope, sym.Name, sym.Decl); ok && named != sym {
			out = named
		}
	}
	// A result computed while another symbol's reference is in flight saw a
	// truncated member view (that symbol's own reference was hidden), so it is
	// provisional and must not be cached.
	if len(m.resolvingRef) == 1 {
		journal(m, m.referenced, sym, sym.Decl)
		m.referenced[sym] = out
	}
	return out
}

// shorthandReference is the feature sym reference-subsets by being stated as its name alone, with no
// clause: a referenced constraint (`require r;`) or a bare `variant x;` (SysML.xtext OwnedReference).
func (m *Model) shorthandReference(sym *symbols.Symbol) *symbols.Symbol {
	if sym.Recorded() {
		return nil
	}
	usage, isUsage := sym.Decl.(*ast.Usage)
	if ast.ConstraintReferenceOf(sym.Decl) == nil && !(isUsage && usage.IsVariantReference() && usage.ReferenceSubsetting() == nil) {
		return nil
	}
	return m.ReferencedFeature(sym)
}

// ReferencedFeatureChain is the features sym's reference subsetting names and the node writing them:
// the chaining features of a chain (`x.p`, KerML 8.3.3.3.2), outermost first, else the one feature.
func (m *Model) ReferencedFeatureChain(sym *symbols.Symbol) ([]*symbols.Symbol, ast.Node) {
	if m == nil || sym == nil {
		return nil, nil
	}
	if _, minted := symbols.ImpliedConnectorEndIndex(sym); minted {
		return m.mintedEndReference(sym)
	}
	var written ast.Node
	if !sym.Recorded() {
		written = referenceSubsettingTarget(sym)
	}
	if _, chained := written.(*ast.FeatureChainExpr); chained {
		return m.attachmentPath(referenceScope(sym), written), written
	}
	if target := m.ReferencedFeature(sym); target != nil {
		return []*symbols.Symbol{target}, written
	}
	return nil, written
}

// mintedEndReference is ReferencedFeatureChain for an end a flow or a succession mints: what precedes the last
// feature a flow end names (SysML.xtext FlowEndSubsetting), the feature a succession end relates, written or implied.
func (m *Model) mintedEndReference(end *symbols.Symbol) ([]*symbols.Symbol, ast.Node) {
	if flow, usage, i := flowEndOwner(end); flow != nil {
		chained, ok := ast.EndTarget(flowEndNode(usage, i)).(*ast.FeatureChainExpr)
		if !ok {
			return nil, nil
		}
		return m.attachmentPath(flow.OwnerScope, chained.Operand), chained.Operand
	}
	i, _ := symbols.ImpliedSuccessionEndIndex(end)
	target, stated := m.successionEndReference(end)
	var written ast.Node
	if decl, ok := symbols.ImpliedDeclOf(end); ok && stated {
		edge, then := decl.Of.(*ast.SuccessionEdge)
		// The name of a member a `then` declares in place (`then action b;`) is no reference written.
		if name := successionEndNames(decl.Of)[i]; name != nil && !(then && edge.TargetImplied) {
			written = name
			if succession := end.OwnerScope.Owner(); nameHasChain(name) && succession != nil {
				// A chained end (`then cell.warmStart;`) references each feature of the chain, outermost first.
				return m.qualifiedSuccessionPath(succession.OwnerScope, name), written
			}
		}
	}
	if target == nil {
		return nil, written
	}
	return []*symbols.Symbol{target}, written
}

// referenceSubsettingTarget returns the node naming the feature sym
// reference-subsets, or nil when it has no such clause. A connector end carries
// that clause outside its relationship list when it is written with the
// `references` keyword, so it is asked for its own.
func referenceSubsettingTarget(sym *symbols.Symbol) ast.Node {
	if target := MessageEndReference(sym); target != nil {
		return target
	}
	switch decl := sym.Decl.(type) {
	case *ast.ConnectorEnd:
		return decl.AttachedTarget()
	case *ast.Usage:
		if rel := decl.ReferenceSubsetting(); rel != nil {
			return rel.Target
		}
		return nil
	}
	if ref := ast.ConstraintReferenceOf(sym.Decl); ref != nil {
		return ref
	}
	for _, rel := range RelationshipsOf(sym) {
		if rel != nil && rel.Kind.ReferenceSubsets() && rel.Target != nil {
			return rel.Target
		}
	}
	return nil
}

// referenceScope returns the scope sym's reference-subsetting target is written
// in. A connector end is a member of the connector, but what it attaches to is a
// feature of the connector's owner, so it resolves one scope out — the same
// scope the document walk uses (resolve/document.go).
func referenceScope(sym *symbols.Symbol) *symbols.Scope {
	if sym.Expr != nil && sym.Expr.Role == symbols.ExpressionConnectorEnd {
		// A transition succession's end is synthesized with the scope its target
		// is written in: the transition's owner's (SysML.xtext TransitionSuccession).
		return sym.OwnerScope
	}
	if sym.Kind == symbols.SymbolConnectorEnd && sym.OwnerScope != nil {
		return sym.OwnerScope.Parent()
	}
	return sym.OwnerScope
}

// attachesEnd reports whether sym is a connector end, written (`connect a to b`),
// whose target is what it reference-subsets.
func attachesEnd(sym *symbols.Symbol) bool {
	_, ok := sym.Decl.(*ast.ConnectorEnd)
	return ok
}

// MemberSources returns the symbols whose scopes contribute members to sym, in
// deterministic breadth-first order and excluding sym itself: what sym
// specializes (DirectSupertypes) and what it reference-subsets
// (ReferencedFeature), transitively.
//
// Reference subsetting is a kind of subsetting, and subsetting is a kind of
// specialization (KerML 8.3.3.3.9), so a referencing feature inherits the
// referenced feature's features: `perform action takePhoto references
// takePicture` makes takePicture's members reachable as `takePhoto.focus`.
// It is kept out of DirectSupertypes because that relation also drives
// conformance and implicit typing, which this implementation does not yet
// derive from reference subsetting — see docs/project/spec-compliance.md.
func (m *Model) MemberSources(sym *symbols.Symbol) []*symbols.Symbol {
	if sym == nil {
		return nil
	}
	defer m.own(sym).LeaveDoc()
	if cached, ok := m.memberSources[sym]; ok {
		return cached
	}

	var order []*symbols.Symbol
	visited := map[*symbols.Symbol]bool{sym: true}
	queue := slices.Clone(m.contributors(sym))
	provisional := m.supersUnstable(sym)
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur == nil || visited[cur] {
			continue
		}
		visited[cur] = true
		order = append(order, cur)
		queue = append(queue, m.contributors(cur)...)
		provisional = provisional || m.supersUnstable(cur)
	}
	// An answer computed while a reference target is being resolved, or while a
	// supertype query it depends on is itself unresolved, is provisional: those
	// guards report fewer sources than the finished model has, so it is not cached.
	if len(m.resolvingRef) == 0 && !provisional {
		journal(m, m.memberSources, sym, sym.Decl)
		m.memberSources[sym] = order
	}
	return order
}

// SpecializesThroughReferences reports whether t specializes f once reference
// subsetting counts as the subsetting it is (KerML 8.3.3.3.9), as featuring does.
func (m *Model) SpecializesThroughReferences(t, f *symbols.Symbol) bool {
	if t == nil || f == nil {
		return false
	}
	if t == f || m.Conforms(t, f) {
		return true
	}
	for _, src := range m.MemberSources(t) {
		if src == f || m.Conforms(src, f) {
			return true
		}
	}
	return false
}

// lookupSources is MemberSources in name-lookup order: each contributor and
// everything it inherits before the next contributor, as a name search through
// generals visits them (KerML 8.2.3.5.2). A source reached by several paths is
// listed once, under the first.
func (m *Model) lookupSources(sym *symbols.Symbol) []*symbols.Symbol {
	if sym == nil {
		return nil
	}
	defer m.own(sym).LeaveDoc()
	if cached, ok := m.lookupOrder[sym]; ok {
		return cached
	}

	var order []*symbols.Symbol
	visited := map[*symbols.Symbol]bool{sym: true}
	provisional := false
	var walk func(cur *symbols.Symbol)
	walk = func(cur *symbols.Symbol) {
		nexts := m.contributors(cur)
		// Read after the derivation, as MemberSources does: it is what finds cur's supertypes cut short.
		provisional = provisional || m.supersUnstable(cur)
		for _, next := range nexts {
			if next == nil || visited[next] {
				continue
			}
			visited[next] = true
			order = append(order, next)
			walk(next)
		}
	}
	walk(sym)
	if len(m.resolvingRef) == 0 && !provisional {
		journal(m, m.lookupOrder, sym, sym.Decl)
		m.lookupOrder[sym] = order
	}
	return order
}

// MemberSourcesStable reports whether the last MemberSources answer for sym was
// complete and memoized, so a caller may memoize what it derived from it.
func (m *Model) MemberSourcesStable(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	if m.resolver != nil {
		if target, ok := m.resolver.ResolveAliasTarget(sym); ok {
			sym = target
		}
	}
	_, ok := m.memberSources[sym]
	return ok
}

// DirectMemberSources returns the symbols that contribute members to sym in one
// step, deduplicated: the edges MemberSources takes the closure of. A caller
// enumerating names needs the steps, not the closure, to tell which types a
// derivation traversed (KerML 8.2.3.5, inheritedMemberships' excluded types).
func (m *Model) DirectMemberSources(sym *symbols.Symbol) []*symbols.Symbol {
	if sym == nil {
		return nil
	}
	seen := map[*symbols.Symbol]bool{sym: true}
	var out []*symbols.Symbol
	for _, src := range m.contributors(sym) {
		if src == nil || seen[src] {
			continue
		}
		seen[src] = true
		out = append(out, src)
	}
	return out
}

// contributors returns the direct member-contributing neighbours of sym: its
// supertypes, the implied base usage of its kind among them, then the feature
// it reference-subsets.
func (m *Model) contributors(sym *symbols.Symbol) []*symbols.Symbol {
	defer m.own(sym).LeaveDoc()
	if cached, ok := m.contributed[sym]; ok {
		return cached
	}
	out := m.collectContributors(sym)
	// Memoized under the condition MemberSources memoizes its closure: no reference
	// mid-resolution and sym's own supertypes settled.
	if len(m.resolvingRef) == 0 && !m.supersUnstable(sym) {
		journal(m, m.contributed, sym, sym.Decl)
		m.contributed[sym] = out
	}
	return out
}

func (m *Model) collectContributors(sym *symbols.Symbol) []*symbols.Symbol {
	supers := m.DirectSupertypes(sym)
	out := make([]*symbols.Symbol, 0, len(supers)+1)
	out = append(out, supers...)
	if ref := m.ReferencedFeature(sym); ref != nil {
		out = append(out, ref)
	}
	return out
}
