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
				if element := r.AliasedElement(sym); !r.AliasNamesNothing(element) && !slices.Contains(elements, element) {
					elements = append(elements, element)
				}
			}
		})
	})
	return elements
}

// ResolveGlobalMembers is ResolveGlobal with an alias in the last segment
// answered as the alias membership rather than the element it names.
func (r *Resolver) ResolveGlobalMembers(segments []string) []*symbols.Symbol {
	var found []*symbols.Symbol
	r.Query("", func() {
		r.aside(func() {
			found = r.globalMembers(segments)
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
		all = r.startMarkerMembers(cur, r.membersNamed(nil, cur, name, false, nil), nil)
	}
	return all
}

// startMarkerMembers is found, the members of cur a name reaches, with each `first x;` start marker
// replaced by the member it starts at as cur has it (startedMember).
func (r *Resolver) startMarkerMembers(cur *symbols.Symbol, found []*symbols.Symbol, hide *refFilter) []*symbols.Symbol {
	if !slices.ContainsFunc(found, symbols.IsFirstMarker) {
		return found
	}
	var members []*symbols.Symbol
	for _, sym := range found {
		if sym, ok := r.startedMember(cur, sym, hide); ok && !slices.Contains(members, sym) {
			members = append(members, sym)
		}
	}
	return members
}

// StartedMember is sym, or for a `first x;` start marker the member it starts at as cur has it:
// the marker is a Membership of that member (SysML.xtext InitialNodeMember), no member of its name.
func (r *Resolver) StartedMember(cur, sym *symbols.Symbol) (*symbols.Symbol, bool) {
	return r.startedMember(cur, sym, nil)
}

func (r *Resolver) startedMember(cur, sym *symbols.Symbol, hide *refFilter) (*symbols.Symbol, bool) {
	if !symbols.IsFirstMarker(sym) {
		return sym, sym != nil
	}
	var ok bool
	if node, isNode := sym.Decl.(*ast.InitialNode); isNode {
		sym, ok = r.ResolveInitial(sym.OwnerScope, node)
	} else {
		sym, ok = r.ResolveInitialMember(sym.OwnerScope, sym.Name)
	}
	if ok && sym != nil && cur != nil && sym.OwnerScope != cur.Scope {
		sym, ok = r.inheritedAsFrom(cur, sym, hide)
	}
	return sym, ok && sym != nil
}
