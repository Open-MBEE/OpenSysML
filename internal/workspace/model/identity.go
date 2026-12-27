package model

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// IdentityOf returns the identity side-table entry of a declaration of the named
// document, a bundled library file included; ok is false when it has no
// qualified name or is not indexed there.
func (w *Workspace) IdentityOf(name string, sym *symbols.Symbol) (*identity.Info, bool) {
	if sym == nil || sym.Decl == nil {
		return nil, false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	// The annotation model is keyed by the index's symbol for the same AST node.
	// A library document is parsed afresh from the bytes the index read, so its
	// symbols share the index's spans rather than its nodes.
	same := func(candidate *symbols.Symbol) bool { return candidate.Decl == sym.Decl }
	idx := w.index
	if library, ok := w.libraryNameLocked(name); ok {
		name = library
		same = func(candidate *symbols.Symbol) bool { return candidate.DeclSpan == sym.DeclSpan }
		// A bundled file a version displaced keeps its identity in the library it came from.
		if _, displaced := w.displaced[library]; displaced {
			idx, _ = w.libraryAlone()
		}
	}
	root := idx.DocumentRoot(name)
	// The declaration at the symbol's span is reached without walking the
	// document; one it does not settle is looked for among all of them.
	indexed := walkedDeclarationAt(root, sym.DeclSpan)
	if indexed == nil || indexed.Name != sym.Name || !same(indexed) {
		indexed = nil
		root.WalkDeclarations(func(candidate *symbols.Symbol) {
			if indexed == nil && candidate.Name == sym.Name && same(candidate) {
				indexed = candidate
			}
		})
	}
	if indexed == nil {
		return nil, false
	}
	if idx != w.index {
		resolver, sem := w.resolverOver(idx)
		return identity.Of(sem, resolver, indexed)
	}
	var info *identity.Info
	var ok bool
	w.queryLocked(name, func(resolver *resolve.Resolver, sem *semantics.Model) {
		info, ok = identity.Of(sem, resolver, indexed)
	})
	return info, ok
}

// walkedDeclarationAt is the declaration WalkDeclarations visits whose span is
// span, reached through the declarations that cover it; nil where they miss it.
func walkedDeclarationAt(scope *symbols.Scope, span source.Span) *symbols.Symbol {
	var found *symbols.Symbol
	scope.ForEachMember(func(sym *symbols.Symbol) bool {
		if sym == nil || sym.Kind == symbols.SymbolAlias || sym.DocName != scope.DocName() {
			return true
		}
		if sym.DeclSpan == span {
			found = sym
		} else if sym.Scope != nil && sym.DeclSpan.Offset <= span.Offset && span.End() <= sym.DeclSpan.End() {
			found = walkedDeclarationAt(sym.Scope, span)
		}
		return found == nil
	})
	return found
}
