package resolve

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// ResolveGlobal resolves a qualified name as a reference at the root reads it (KerML 8.2.3.5), each
// segment through the visible memberships of the one before; quiet, and nothing memoized under it.
func (r *Resolver) ResolveGlobal(segments []string) []*symbols.Symbol {
	var elements []*symbols.Symbol
	r.Query("", func() {
		r.aside(func() {
			for _, sym := range r.globalMembers(segments) {
				if element := r.startMarkerMember(r.AliasedElement(sym)); element != nil && !r.AliasNamesNothing(element) &&
					!slices.Contains(elements, element) {
					elements = append(elements, element)
				}
			}
		})
	})
	return elements
}

// startMarkerMember is the member the name of a `first x;` start marker reaches, which the marker is a
// Membership of (SysML.xtext InitialNodeMember), nil when it reaches none; any other symbol is itself.
func (r *Resolver) startMarkerMember(sym *symbols.Symbol) *symbols.Symbol {
	if !symbols.IsFirstMarker(sym) {
		return sym
	}
	var member *symbols.Symbol
	if node, ok := sym.Decl.(*ast.InitialNode); ok {
		member, _ = r.ResolveInitial(sym.OwnerScope, node)
	} else {
		member, _ = r.ResolveInitialMember(sym.OwnerScope, sym.Name)
	}
	return member
}

// ResolveGlobalMembers is ResolveGlobal with an alias in the last segment
// answered as the alias membership rather than the element it names.
func (r *Resolver) ResolveGlobalMembers(segments []string) []*symbols.Symbol {
	var found []*symbols.Symbol
	r.Query("", func() {
		r.aside(func() {
			for _, sym := range r.globalMembers(segments) {
				if member := r.startMarkerMember(sym); member != nil && !slices.Contains(found, member) {
					found = append(found, member)
				}
			}
		})
	})
	return found
}

func (r *Resolver) globalMembers(segments []string) []*symbols.Symbol {
	if len(segments) == 0 || segments[0] == "" {
		return nil
	}
	all := r.globalCandidates(nil, segments[0])
	if len(segments) > 1 && len(all) > 1 {
		all = all[:1]
	}
	for _, name := range segments[1:] {
		if name == "" || len(all) != 1 {
			return nil
		}
		cur := r.AliasedElement(all[0])
		if r.AliasNamesNothing(cur) {
			return nil
		}
		all = r.membersNamed(nil, cur, name, false, nil)
	}
	return all
}
