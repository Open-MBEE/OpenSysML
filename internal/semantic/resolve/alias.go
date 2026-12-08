package resolve

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// AliasedElement is the element a name bound to sym reaches: an alias names an
// existing element rather than being one (KerML 8.2.3.2). An alias whose target
// is unresolvable stays itself, so its own diagnostic still fires.
func (r *Resolver) AliasedElement(sym *symbols.Symbol) *symbols.Symbol {
	if sym == nil || sym.Kind != symbols.SymbolAlias {
		return sym
	}
	if target, ok := r.ResolveAliasTarget(sym); ok && target != nil {
		return target
	}
	return sym
}

// AliasNamesNothing reports whether the name an alias binds reaches no element,
// because the alias's own target reference is unresolved (KerML 8.2.3.2). A
// cyclic alias is excluded: its target reference does name an element. A
// record holds the target the reference named, zero when it named none.
func (r *Resolver) AliasNamesNothing(sym *symbols.Symbol) bool {
	if sym == nil || sym.Kind != symbols.SymbolAlias {
		return false
	}
	if sym.Recorded() {
		return sym.Facts.Alias.IsZero()
	}
	al, ok := sym.Decl.(*ast.Alias)
	if !ok || al.For == nil {
		return false
	}
	res, done := r.memo[al.For]
	return done && !res.ok
}

// ResolveAliasTarget follows an alias symbol to its ultimate non-alias target.
// Non-alias symbols resolve to themselves. Cycles yield (nil, false).
func (r *Resolver) ResolveAliasTarget(sym *symbols.Symbol) (*symbols.Symbol, bool) {
	if sym == nil {
		return nil, false
	}
	r.EnterDoc(sym.DocName)
	defer r.LeaveDoc()
	if cached, ok := r.aliasTargets[sym]; ok {
		return cached.sym, cached.ok
	}
	if _, missed := r.aliasMisses[sym]; missed || r.resolvingAlias[sym] {
		return nil, false
	}
	r.resolvingAlias[sym] = true
	defer delete(r.resolvingAlias, sym)

	depth := r.Enter()
	target, named := r.resolveAliasTarget(sym)
	cut := r.frames[depth-1]
	settled := r.Leave()
	ok := target != nil
	// A miss while an import's target is read, or cut short for a lookup under
	// way, may only mean that one was suspended: it answers until that one ends.
	switch {
	case ok || (settled && len(r.resolvingImports) == 0):
		journalNew(r, r.aliasTargets, sym, sym.Decl)
		r.aliasTargets[sym] = resolution{sym: target, ok: ok}
	case settled:
		r.missAlias(sym, aliasMiss{named: named})
	default:
		r.missAlias(sym, aliasMiss{until: cut, named: named})
	}
	return target, ok
}

// resolveAliasTarget walks the aliases from sym to the element they name, nil
// when there is none; named reports that sym's own target reference resolved.
func (r *Resolver) resolveAliasTarget(sym *symbols.Symbol) (target *symbols.Symbol, named bool) {
	seen := map[*symbols.Symbol]bool{}
	cur := sym
	for cur != nil {
		if cur.Kind != symbols.SymbolAlias {
			return cur, true
		}
		if seen[cur] {
			return nil, true
		}
		seen[cur] = true

		next, ok := r.AliasTarget(cur)
		if !ok {
			return nil, cur != sym
		}
		// An alias already followed answers for the rest, a miss as long as it waits.
		if next != nil && next.Kind == symbols.SymbolAlias {
			if cached, known := r.aliasTargets[next]; known {
				return cached.sym, true
			}
			if miss, missed := r.aliasMisses[next]; missed && (miss.until > 0 || len(r.resolvingImports) > 0) {
				if miss.until > 0 {
					r.CutShort(miss.until)
				}
				return nil, true
			}
		}
		cur = next
	}
	return nil, false
}

// AliasTarget resolves one alias's own target — an alias itself when the
// alias names one — by the qualified name resolved from the alias's scope; ok
// is false when the name resolves to nothing.
func (r *Resolver) AliasTarget(sym *symbols.Symbol) (*symbols.Symbol, bool) {
	if sym.Recorded() {
		target := r.idx.Element(sym.Facts.Alias)
		return target, target != nil
	}
	al, ok := sym.Decl.(*ast.Alias)
	if !ok || al.For == nil {
		return nil, false
	}
	return r.resolveAliasFor(aliasScope(sym), al.For)
}

// resolveAliasFor resolves the target reference an alias declares, read from scope. A `first x;`
// start marker bears the name of the member it starts at and is no member of that name, so a
// target naming one reads that member as the namespace named has it, and names nothing where
// that namespace has none.
func (r *Resolver) resolveAliasFor(scope *symbols.Scope, qn *ast.QualifiedName) (*symbols.Symbol, bool) {
	defer func(outer *ast.QualifiedName) { r.aliasFor = outer }(r.aliasFor)
	r.aliasFor = qn
	return r.ResolveQualified(scope, qn)
}

// namespaceReached is the namespace qn, resolved from scope, reached found as a member of:
// what its segment before the last names, or for a single name the enclosing owner holding found.
func (r *Resolver) namespaceReached(scope *symbols.Scope, qn *ast.QualifiedName, found *symbols.Symbol) *symbols.Symbol {
	if last := len(qn.Parts) - 1; last > 0 {
		ns, _ := r.PartSymbol(qn, last-1)
		return ns
	}
	for s := scope; s != nil; s = s.Parent() {
		owner := r.scopeOwner(s)
		if member, ok := r.lookupMember(owner, qn.Parts[0].Text, nil); ok && member == found {
			return owner
		}
	}
	return nil
}

// aliasScope returns the scope in which an alias's target should be resolved:
// the alias symbol's enclosing scope (where it was declared). Leaf symbols
// (such as aliases) carry their enclosing scope in OwnerScope; Scope is the
// child scope a declaration owns and is nil for leaves.
func aliasScope(sym *symbols.Symbol) *symbols.Scope {
	return sym.OwnerScope
}
