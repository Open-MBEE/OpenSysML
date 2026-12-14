package semantics

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// Member is one member of a type as KerML Type::member reports it: the symbol,
// whether sym inherits it rather than declares it, and the type whose owned
// member it is (sym itself for an own member).
type Member struct {
	Symbol    *symbols.Symbol
	Inherited bool
	Source    *symbols.Symbol
}

// Members returns sym's members with their provenance (KerML 8.3.3.1 Type::member): its own in
// membership order, a `#M` prefix leading them, then the inherited ones in MemberSources order.
func (m *Model) Members(sym *symbols.Symbol) []Member {
	if sym == nil {
		return nil
	}
	named := m.MembersOf(sym)
	// One table holds both what MembersOf names and what is already listed.
	const isNamed, isListed = 1, 2
	state := make(map[*symbols.Symbol]uint8, len(named))
	for _, s := range named {
		state[s] = isNamed
	}
	out := make([]Member, 0, len(named))
	mask := m.redefinitionMask(sym, true)
	collect := func(source *symbols.Symbol, inherited bool) {
		scope := source.Scope
		if scope == nil {
			return
		}
		var anonymous map[*symbols.Symbol]bool
		scope.ForEachAnonymousMember(func(s *symbols.Symbol) bool {
			if anonymous == nil {
				anonymous = make(map[*symbols.Symbol]bool)
			}
			anonymous[s] = true
			return true
		})
		forEachMemberPrefixFirst(scope, func(s *symbols.Symbol) bool {
			of := state[s]
			if s.Kind == symbols.SymbolAlias || of&isListed != 0 || ownedThroughAnnotation(source, s) ||
				(of&isNamed == 0 && !(s.Kind == symbols.SymbolDocumentation && !s.Named()) && !anonymous[s]) ||
				(inherited && (m.maskedBy(mask, s) || !Inheritable(s))) {
				return true
			}
			state[s] = of | isListed
			out = append(out, Member{Symbol: s, Inherited: inherited, Source: source})
			return true
		})
	}
	collect(sym, false)
	for _, src := range m.MemberSources(sym) {
		collect(src, true)
	}
	// A named member MembersOf reports from a scope no source owns — a
	// cached library symbol without a scope — is still a member.
	for _, s := range named {
		if state[s]&isListed != 0 || !Inheritable(s) {
			continue
		}
		state[s] |= isListed
		// A feature the notation implies is owned by the type it is implied for, which may declare it in no scope.
		source := m.ownerOf(s)
		out = append(out, Member{Symbol: s, Inherited: source != sym, Source: source})
	}
	return out
}

// Inheritable reports whether a member may be inherited by what specializes
// its owner: every membership but a private one (KerML 8.3.3.1
// Type::inheritableMemberships; a private member is visible only inside the
// namespace declaring it, 8.2.3.5).
func Inheritable(member *symbols.Symbol) bool {
	return member != nil && member.Visibility != ast.VisibilityPrivate
}
