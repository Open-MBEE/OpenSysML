package semantics

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// FeatureValueGeneral returns the result of sym's value expression, which sym specializes when it
// declares no specialization or direction (KerML 8.3.3.3.4 checkFeatureValuationSpecialization).
func (m *Model) FeatureValueGeneral(sym *symbols.Symbol) *symbols.Symbol {
	if m == nil || sym == nil || m.resolver == nil || !sym.IsFeature() {
		return nil
	}
	defer m.own(sym).LeaveDoc()
	if cached, ok := m.valueGenerals[sym]; ok {
		return cached
	}
	if sym.Recorded() {
		var out *symbols.Symbol
		if !sym.Facts.ValueGeneral.IsZero() {
			out = m.recordedElement(sym.Facts.ValueGeneral)
		}
		journal(m, m.valueGenerals, sym, sym.Decl)
		m.valueGenerals[sym] = out
		return out
	}
	if !m.valuationImplied(sym) {
		return nil
	}
	m.resolver.Enter()
	out := m.resolver.FeatureValueGeneral(sym)
	if out == sym {
		out = nil
	}
	if m.resolver.Leave() {
		journal(m, m.valueGenerals, sym, sym.Decl)
		m.valueGenerals[sym] = out
	}
	return out
}

// generalsOutsideTyping returns the generals sym's declaration does not state, its kind's and its
// feature value's: its declared types, which the value is validated against (KerML 8.4.4.11), pass over them.
func (m *Model) generalsOutsideTyping(sym *symbols.Symbol) []*symbols.Symbol {
	bases := m.ImplicitGenerals(sym)
	general := m.FeatureValueGeneral(sym)
	if general == nil {
		return bases
	}
	return append(bases[:len(bases):len(bases)], general)
}

// valuationImplied reports whether nothing sym is, beyond what its declaration writes, keeps it from
// specializing its value's result (KerML 8.3.3.3.4 checkFeatureValuationSpecialization).
func (m *Model) valuationImplied(sym *symbols.Symbol) bool {
	// A subject, actor or stakeholder is directed without writing so.
	if dir, _ := ReflectiveDirection(sym); dir != ast.DirNone {
		return false
	}
	// A metadata body's `name = …` owns the Redefinition of the feature it names, which is not implied.
	return !m.RestatesMetadataBodyFeature(sym)
}

// valueBodyMembers are the public members of the `{ … }` sym is valued with, which sym inherits by
// specializing its value's result, that result specializing the body (KerML 8.3.3.3.4, 8.3.4.8.5).
func (m *Model) valueBodyMembers(sym *symbols.Symbol) []*symbols.Symbol {
	if m.resolver == nil || sym == nil || !m.valuationImplied(sym) {
		return nil
	}
	return m.resolver.ValueBodyMembers(sym)
}

// valueBodyMember is the one of valueBodyMembers(sym) that name binds.
func (m *Model) valueBodyMember(sym *symbols.Symbol, name string) (*symbols.Symbol, bool) {
	if m.resolver == nil || sym == nil || !m.valuationImplied(sym) {
		return nil, false
	}
	return m.resolver.ValueBodyMember(sym, name)
}

// specializesValueBody reports whether body is the `{ … }` sym is valued with and inherits from.
func (m *Model) specializesValueBody(sym, body *symbols.Symbol) bool {
	if body == nil || body.Expr == nil {
		return false
	}
	members := m.valueBodyMembers(sym)
	return len(members) > 0 && symbols.SameElement(m.ownerOf(members[0]), body)
}
