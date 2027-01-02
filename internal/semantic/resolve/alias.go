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
		if r.foreignAlias(sym) {
			return false
		}
		end, named := r.recordedAliasEnd(sym)
		return !named || end != nil && r.AliasNamesNothing(end)
	}
	al, ok := sym.Decl.(*ast.Alias)
	if !ok || al.For == nil {
		return false
	}
	failed, read := r.aliasTargetRead(sym, al)
	return read && failed
}

// recordedAliasEnd follows the recorded alias sym through the recorded aliases it names to the alias
// read from source they end in, nil where they end in none; named is false where one names nothing.
func (r *Resolver) recordedAliasEnd(sym *symbols.Symbol) (end *symbols.Symbol, named bool) {
	seen := map[*symbols.Symbol]bool{}
	for cur := sym; ; {
		if cur.Kind != symbols.SymbolAlias || seen[cur] {
			return nil, true
		}
		if !cur.Recorded() {
			return cur, true
		}
		seen[cur] = true
		if cur = r.idx.Element(cur.Facts.Alias); cur == nil {
			return nil, false
		}
	}
}

// aliasTargetRead answers whether the alias sym's target reference failed, once it is read. Another
// document's alias never reads as failed: that failure is its own document's to report.
func (r *Resolver) aliasTargetRead(sym *symbols.Symbol, al *ast.Alias) (failed, read bool) {
	res, done := r.memo[al.For]
	if r.foreignAlias(sym) {
		return false, done && res.ok
	}
	if !done && r.missedAside[al.For] {
		return true, true
	}
	return done && !res.ok, done
}

// foreignAlias reports whether sym is declared outside the document whose names are being resolved.
func (r *Resolver) foreignAlias(sym *symbols.Symbol) bool {
	return r.document != "" && sym.DocName != "" && sym.DocName != r.document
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
	if miss, missed := r.aliasMisses[sym]; missed {
		if miss.until > 0 {
			r.CutShort(miss.until)
		}
		return nil, false
	}
	if r.resolvingAlias[sym] {
		return nil, false
	}
	r.resolvingAlias[sym] = true
	defer delete(r.resolvingAlias, sym)

	depth := r.Enter()
	target, named := r.resolveAliasTarget(sym)
	cut := r.frames[depth-1]
	settled := r.Leave()
	ok := target != nil
	// A cut-short answer is provisional; a miss may also be waiting on an import.
	switch {
	case settled && (ok || len(r.resolvingImports) == 0):
		journalNew(r, r.aliasTargets, sym, sym.Decl)
		r.aliasTargets[sym] = resolution{sym: target, ok: ok}
	case settled:
		r.missAlias(sym, aliasMiss{named: named})
	case !ok:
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
func (r *Resolver) resolveAliasFor(scope *symbols.Scope, qn *ast.QualifiedName) (sym *symbols.Symbol, ok bool) {
	r.whereWritten(func() { sym, ok = r.resolveStarted(scope, qn, nil) })
	return sym, ok
}

// resolveStarted is resolveQualified reading a start marker as the member it starts at, as the
// namespace the name was found in has it; where that namespace has none the search goes on.
func (r *Resolver) resolveStarted(scope *symbols.Scope, qn *ast.QualifiedName, hide *refFilter) (*symbols.Symbol, bool) {
	defer func(outer *ast.QualifiedName) { r.startedFor = outer }(r.startedFor)
	r.startedFor = qn
	return r.resolveQualified(scope, qn, hide)
}

// aliasScope returns the scope in which an alias's target should be resolved:
// the alias symbol's enclosing scope (where it was declared). Leaf symbols
// (such as aliases) carry their enclosing scope in OwnerScope; Scope is the
// child scope a declaration owns and is nil for leaves.
func aliasScope(sym *symbols.Symbol) *symbols.Scope {
	return sym.OwnerScope
}
