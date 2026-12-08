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

// membersReadingMarkers is found, the members of cur that name reaches, with each `first x;` start
// marker read as an alias or a subsetting target reads it (memberReadingMarker).
func (r *Resolver) membersReadingMarkers(cur *symbols.Symbol, found []*symbols.Symbol, name string, hide *refFilter) []*symbols.Symbol {
	if !slices.ContainsFunc(found, symbols.IsFirstMarker) {
		return found
	}
	var members []*symbols.Symbol
	for _, sym := range found {
		if sym, ok := r.memberReadingMarker(cur, sym, name, hide, true); ok && !slices.Contains(members, sym) {
			members = append(members, sym)
		}
	}
	return members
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
	return r.startedMemberPast(cur, sym, hide, nil)
}

// startedMemberPast is startedMember with the markers already followed: a marker repeating the
// one its owner inherits starts where that one does, as its owner has that member.
func (r *Resolver) startedMemberPast(cur, sym *symbols.Symbol, hide *refFilter, past []*symbols.Symbol) (*symbols.Symbol, bool) {
	if !symbols.IsFirstMarker(sym) {
		return sym, sym != nil
	}
	if slices.Contains(past, sym) {
		return nil, false
	}
	marker := sym
	sym, ok := r.markerTarget(marker)
	if ok && symbols.IsFirstMarker(sym) {
		sym, ok = r.startedMemberPast(marker.OwnerScope.Owner(), sym, hide, append(past, marker))
	}
	if ok && sym != nil && cur != nil && sym.OwnerScope != cur.Scope {
		sym, ok = r.inheritedAsFrom(cur, sym, hide)
	}
	return sym, ok && sym != nil
}

// markerTarget is what the name of a `first x;` start marker reaches in the body owning it: a
// member of the body, else what the owner inherits, which is a general's marker where one bears it.
func (r *Resolver) markerTarget(marker *symbols.Symbol) (*symbols.Symbol, bool) {
	if node, isNode := marker.Decl.(*ast.InitialNode); isNode {
		return r.ResolveInitial(marker.OwnerScope, node)
	}
	if marker.OwnerScope == nil || marker.Name == "" {
		return nil, false
	}
	if sym, ok := memberPastLabels(marker.OwnerScope, marker.Name); ok {
		return sym, true
	}
	return r.inheritedMember(marker.OwnerScope.Owner(), marker.Name)
}
