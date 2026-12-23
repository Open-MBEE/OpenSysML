package semantics

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// DisjoiningTypes returns the resolved targets of sym's `disjoint from` clauses,
// the types asserted to share no instances with sym (KerML 1.1 §7.3.2.5, §8.3.3.1.4).
func (m *Model) DisjoiningTypes(sym *symbols.Symbol) []*symbols.Symbol {
	return m.composedOperands(sym, ast.RelDisjoint)
}

// Disjoint reports whether a and b provably share no instances by a declared or
// inherited disjoining (KerML 1.1 §7.3.2.5, §7.3.2.4) or a union of such types (§7.3.2.3).
func (m *Model) Disjoint(a, b *symbols.Symbol) bool {
	return m.disjoint(a, b, &unionDisjoinings{})
}

// unionDisjoinings is what one Disjoint has read of unions: whether each union is disjoint from the type it
// was judged against, so a union shared along many paths is read once. cyclic is set once a union was met
// while being read: a false found after that may rest on it and is not kept.
type unionDisjoinings struct {
	read   map[[2]*symbols.Symbol]unionDisjoining
	cyclic bool
}

type unionDisjoining uint8

const (
	unionUnread unionDisjoining = iota
	unionReading
	unionJoint
	unionDisjoint
)

func (m *Model) disjoint(a, b *symbols.Symbol, unioning *unionDisjoinings) bool {
	if a == nil || b == nil || symbols.SameElement(a, b) {
		return false
	}
	return m.declaredDisjoint(a, b) || m.declaredDisjoint(b, a) ||
		m.unionDisjoint(a, b, unioning) || m.unionDisjoint(b, a, unioning)
}

// declaredDisjoint reports whether a, or a type it specializes, declares itself
// disjoint from a type b lies within.
func (m *Model) declaredDisjoint(a, b *symbols.Symbol) bool {
	for _, t := range m.selfAndSupertypes(a) {
		for _, d := range m.DisjoiningTypes(t) {
			if m.within(b, d, nil) {
				return true
			}
		}
	}
	return false
}

// within reports whether b conforms to d or lies within a unioning type of d
// (KerML 1.1 §7.3.2.3); seen holds the unions already read, so one shared along many paths is read once.
func (m *Model) within(b, d *symbols.Symbol, seen map[*symbols.Symbol]bool) bool {
	if m.Conforms(b, d) {
		return true
	}
	unions := m.UnioningTypes(d)
	if len(unions) == 0 || seen[d] {
		return false
	}
	if seen == nil {
		seen = make(map[*symbols.Symbol]bool)
	}
	seen[d] = true
	for _, u := range unions {
		if m.within(b, u, seen) {
			return true
		}
	}
	return false
}

// unionDisjoint reports whether a, or a type it specializes, is the union of types
// all disjoint from b (KerML 1.1 §7.3.2.3); a union met while it is being read establishes nothing.
func (m *Model) unionDisjoint(a, b *symbols.Symbol, unioning *unionDisjoinings) bool {
	for _, t := range m.selfAndSupertypes(a) {
		unions := m.UnioningTypes(t)
		if len(unions) == 0 {
			continue
		}
		key := [2]*symbols.Symbol{t, b}
		switch unioning.read[key] {
		case unionDisjoint:
			return true
		case unionJoint:
			continue
		case unionReading:
			unioning.cyclic = true
			continue
		}
		if unioning.read == nil {
			unioning.read = make(map[[2]*symbols.Symbol]unionDisjoining)
		}
		unioning.read[key] = unionReading
		if !slices.ContainsFunc(unions, func(u *symbols.Symbol) bool { return !m.disjoint(u, b, unioning) }) {
			unioning.read[key] = unionDisjoint
			return true
		}
		if unioning.cyclic {
			delete(unioning.read, key)
		} else {
			unioning.read[key] = unionJoint
		}
	}
	return false
}

func (m *Model) selfAndSupertypes(sym *symbols.Symbol) []*symbols.Symbol {
	return append([]*symbols.Symbol{sym}, m.AllSupertypes(sym)...)
}
