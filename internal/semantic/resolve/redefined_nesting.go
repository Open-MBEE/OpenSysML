package resolve

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// endRedefinitionLookup is the part of the semantic model that reports the ends
// a connector or association end implicitly redefines, which a specializing
// association's ends never spell out (KerML 8.4.4.6).
type endRedefinitionLookup interface {
	ImplicitEndRedefinitions(sym *symbols.Symbol) []*symbols.Symbol
	ImplicitRoleRedefinitions(sym *symbols.Symbol) []*symbols.Symbol
}

// nestedInRedefined resolves name among the features nested, at any depth, under
// a feature that an enclosing feature redefines (KerML 8.3.4.4). Reached only
// once ordinary lookup fails, so it shadows nothing.
func (r *Resolver) nestedInRedefined(scope *symbols.Scope, name string, hide *refFilter) (*symbols.Symbol, bool) {
	sym, _, ok := r.nestedInRedefinedOf(scope, name, hide)
	return sym, ok
}

// nestedInRedefinedOf is nestedInRedefined, with the feature the name was found a member of.
func (r *Resolver) nestedInRedefinedOf(scope *symbols.Scope, name string, hide *refFilter) (*symbols.Symbol, *symbols.Symbol, bool) {
	if name == "" {
		return nil, nil, false
	}
	for s := scope; s != nil; s = s.Parent() {
		owner := s.Owner()
		if owner == nil || !isFeature(owner) {
			continue
		}
		for _, redefined := range r.redefinedFeatures(owner) {
			if sym, in, ok := r.nestedMember(redefined, name, hide); ok {
				return sym, in, true
			}
		}
	}
	return nil, nil, false
}

// redefinedFeatures returns the features sym redefines, explicitly, implicitly
// in a metadata body, or as an association or connector end.
func (r *Resolver) redefinedFeatures(sym *symbols.Symbol) []*symbols.Symbol {
	r.EnterDoc(sym.DocName)
	defer r.LeaveDoc()
	if cached, done := r.redefined[sym]; done {
		return cached
	}
	journalNew(r, r.redefined, sym, sym.Decl)
	r.redefined[sym] = nil
	var out []*symbols.Symbol
	if sym.Recorded() {
		// A record carries the clauses' targets; a case role's positional ones are derived.
		out = r.recordedElements(sym.Facts.Redefines)
		if model, ok := r.model.(endRedefinitionLookup); ok && IsCaseRole(sym) {
			out = appendOthers(out, sym, model.ImplicitRoleRedefinitions(sym))
		}
		r.redefined[sym] = out
		return out
	}
	out = r.explicitRedefinitions(sym)
	if model, ok := r.model.(endRedefinitionLookup); ok {
		out = appendOthers(out, sym, model.ImplicitEndRedefinitions(sym))
		out = appendOthers(out, sym, model.ImplicitRoleRedefinitions(sym))
	}
	if usage, ok := sym.Decl.(*ast.Usage); ok {
		if owner := r.MetadataBodyOwner(sym.OwnerScope); owner != nil {
			if target := symbols.MetadataBodyTarget(r.model, owner, usage.Ident); target != nil &&
				target != sym {
				out = append(out, target)
			}
		}
	}
	r.redefined[sym] = out
	return out
}

// appendOthers appends the features of more that are not sym itself.
func appendOthers(out []*symbols.Symbol, sym *symbols.Symbol, more []*symbols.Symbol) []*symbols.Symbol {
	for _, f := range more {
		if f != nil && f != sym {
			out = append(out, f)
		}
	}
	return out
}

// explicitRedefinitions returns the features the `:>>` clauses of sym's
// declaration resolve to.
func (r *Resolver) explicitRedefinitions(sym *symbols.Symbol) []*symbols.Symbol {
	var out []*symbols.Symbol
	for _, rel := range redefinesRelationships(sym.Decl) {
		if found, ok := r.ResolveRedefinitionTarget(sym.OwnerScope, sym.Decl, rel.Target); ok && found != sym {
			out = append(out, found)
		}
	}
	return out
}

// nestedMember resolves name among the features nested under sym, at any depth,
// skipping what hide covers.
func (r *Resolver) nestedMember(sym *symbols.Symbol, name string, hide *refFilter) (*symbols.Symbol, *symbols.Symbol, bool) {
	seen := map[*symbols.Symbol]bool{}
	queue := []*symbols.Symbol{sym}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur == nil || seen[cur] {
			continue
		}
		seen[cur] = true
		if member, ok := r.lookupMember(cur, name, hide); ok && !hide.hides(member) {
			return member, cur, true
		}
		var members []*symbols.Symbol
		if cur.Scope != nil {
			members = append(members, cur.Scope.Members()...)
		}
		if r.idx != nil {
			members = append(members, r.idx.LookupDirectChildren(r.indexedNameOf(cur))...)
		}
		for _, member := range members {
			if member.Name == name && !hide.hides(member) {
				return member, cur, true
			}
			queue = append(queue, member)
		}
	}
	return nil, nil, false
}

// redefinesRelationships returns decl's explicit redefinitions.
func redefinesRelationships(decl ast.Node) []*ast.Relationship {
	var rels []*ast.Relationship
	if oc, ok := ast.OwnedConstraintOf(decl); ok {
		rels = oc.Relationships
	} else {
		switch d := decl.(type) {
		case *ast.Usage:
			rels = d.Relationships
		case *ast.Definition:
			rels = d.Relationships
		case *ast.CrossFeatureMember:
			rels = d.Relationships
		case *ast.SubjectMember:
			rels = d.Relationships
		default:
			return nil
		}
	}
	var out []*ast.Relationship
	for _, rel := range rels {
		if rel != nil && rel.Kind == ast.RelRedefines {
			out = append(out, rel)
		}
	}
	return out
}

// isFeature reports whether sym declares a feature rather than a type, from its
// tree or, when it is recorded, its recorded node kind; only a feature redefines.
func isFeature(sym *symbols.Symbol) bool {
	if sym.Recorded() {
		switch sym.Facts.Node {
		case symbols.NodeUsage, symbols.NodeSubject, symbols.NodeCrossFeature, symbols.NodeAssume, symbols.NodeRequire:
			return true
		}
		return false
	}
	return isFeatureDecl(sym.Decl)
}

// isFeatureDecl reports whether decl declares a feature rather than a type.
func isFeatureDecl(decl ast.Node) bool {
	if _, ok := ast.OwnedConstraintOf(decl); ok {
		return true
	}
	switch decl.(type) {
	case *ast.Usage, *ast.SubjectMember, *ast.CrossFeatureMember:
		return true
	}
	return false
}
