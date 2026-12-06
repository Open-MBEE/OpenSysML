package semantics

import (
	"fmt"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// UnitSystem is the policy computed quantities are reported by: none keeps the
// unit each operation gives, a named system re-expresses every result in its units.
type UnitSystem string

const (
	// UnitSystemNone leaves a result in the unit its operation gives it.
	UnitSystemNone UnitSystem = ""
	// UnitSystemSI reports a result in the coherent SI unit of its dimension.
	UnitSystemSI UnitSystem = "si"
	// UnitSystemUSCustomary reports a result in the US customary unit preferred
	// for its quantity kind, else in the coherent SI unit.
	UnitSystemUSCustomary UnitSystem = "us-customary"
)

// UnitSystems lists the systems a run may select, in the order they are documented.
func UnitSystems() []UnitSystem {
	return []UnitSystem{UnitSystemSI, UnitSystemUSCustomary}
}

// ParseUnitSystem reads a unit system by its exact name; the empty name is no system.
func ParseUnitSystem(name string) (UnitSystem, error) {
	system := UnitSystem(name)
	if system == UnitSystemNone {
		return UnitSystemNone, nil
	}
	for _, known := range UnitSystems() {
		if system == known {
			return system, nil
		}
	}
	return UnitSystemNone, fmt.Errorf("unknown unit system %q: expected %s or %s", name, UnitSystemSI, UnitSystemUSCustomary)
}

// usCustomaryPreferredUnits is the unit US customary results are reported in, one
// per quantity kind; a kind with no entry falls back to its coherent SI unit.
var usCustomaryPreferredUnits = []string{
	"USCustomaryUnits::ft",
	"USCustomaryUnits::lb",
	"USCustomaryUnits::lbf",
	"USCustomaryUnits::°R",
	"USCustomaryUnits::ft²",
	"USCustomaryUnits::ft³",
	"USCustomaryUnits::ft/s",
	"USCustomaryUnits::ft/s²",
	"USCustomaryUnits::ft⋅lbf",
	"USCustomaryUnits::lbf⋅ft",
	"USCustomaryUnits::ft⋅lbf/s",
	"USCustomaryUnits::lbf/in²",
	"USCustomaryUnits::lb/ft³",
	"USCustomaryUnits::ft³/s",
	"USCustomaryUnits::lb/s",
	"USCustomaryUnits::lbf⋅s/ft²",
}

// QuantityInSystem is a computed quantity as the system reports it: in the unit the system
// prefers, the declared type deciding between units of one dimension, else the coherent SI
// unit. A quantity no operation computed, and one already in a unit of that scale, is returned as given.
func (m *Model) QuantityInSystem(q Quantity, system UnitSystem, declared *symbols.Symbol) (Quantity, error) {
	if m == nil || system == UnitSystemNone || !q.Computed {
		return q, nil
	}
	target, ok := m.systemUnitOf(q.Unit, system, declared)
	if !ok || target.Term.Same(q.Unit.Term) {
		return q, nil
	}
	target.Product.Identity = q.Unit.Product.Identity
	converted, err := ConvertQuantity(q, target)
	if err != nil {
		return Quantity{}, err
	}
	converted.Object, converted.Computed = q.Object, true
	return converted, nil
}

// systemUnitOf is the unit a system reports a unit's dimension in: its preferred unit, else
// the coherent SI unit, of the kind the declared type or the unit itself names.
func (m *Model) systemUnitOf(unit Unit, system UnitSystem, declared *symbols.Symbol) (Unit, bool) {
	admits := m.unitsOfKind(unit, declared)
	if system == UnitSystemUSCustomary {
		if preferred, ok := m.usCustomaryUnitOf(unit, admits); ok {
			return preferred, true
		}
	}
	return m.coherentUnitAmong(unit, admits, true)
}

// unitsOfKind admits the units measuring what a result measures: those the declared type
// restricts it to, else those declared by a unit definition the result's own named unit is one of (`J` and
// `'ft⋅lbf'` are EnergyUnits). The base-unit spelling a bare product gets names no kind.
func (m *Model) unitsOfKind(unit Unit, declared *symbols.Symbol) func(*symbols.Symbol) bool {
	if m.namesUnitKind(declared) {
		return func(sym *symbols.Symbol) bool { return m.measuredBy(sym, declared) }
	}
	any := func(*symbols.Symbol) bool { return true }
	if unit.Composed() || len(unit.Product.Powers) == 0 || unit.Product.Powers[0].Unit == nil {
		return any
	}
	named := unit.Product.Powers[0].Unit
	if bare, ok := m.coherentUnitOf(unit, nil, false); ok && len(bare.Product.Powers) == 1 && bare.Product.Powers[0].Unit == named {
		return any
	}
	kinds := m.unitKindsOf(named)
	return func(sym *symbols.Symbol) bool {
		return slices.ContainsFunc(m.unitTypesOf(sym), func(typ *symbols.Symbol) bool { return slices.Contains(kinds, typ) })
	}
}

// unitKindsOf lists the unit definitions a unit is one of: those it is declared by and the
// concrete ones they specialize (a unit typed by `attribute def SurveyUnit :> LengthUnit` is a LengthUnit).
func (m *Model) unitKindsOf(unit *symbols.Symbol) []*symbols.Symbol {
	kinds := m.unitTypesOf(unit)
	for _, typ := range m.unitTypesOf(unit) {
		for _, super := range m.AllSupertypes(typ) {
			if m.isUnitDefinition(super) && !symbols.IsAbstract(super) && !slices.Contains(kinds, super) {
				kinds = append(kinds, super)
			}
		}
	}
	return kinds
}

// isUnitDefinition reports whether an attribute definition specializes what every scalar
// quantity's measurement reference is typed by.
func (m *Model) isUnitDefinition(typ *symbols.Symbol) bool {
	any, ok := m.LookupMember(m.libSymbol(fqnScalarQuantityValue), memberMRef)
	if !ok || typ.Kind != symbols.SymbolAttributeDef {
		return false
	}
	for _, unrestricted := range m.unitTypesOf(any) {
		if typ != unrestricted && m.Conforms(typ, unrestricted) {
			return true
		}
	}
	return false
}

// namesUnitKind reports whether a declared type narrows its measurement reference below
// what every scalar quantity's is typed by; `attribute def Q :> ScalarQuantityValue` does not.
func (m *Model) namesUnitKind(declared *symbols.Symbol) bool {
	types := m.admittedUnitTypes(declared)
	if any, ok := m.LookupMember(m.libSymbol(fqnScalarQuantityValue), memberMRef); ok {
		unrestricted := m.unitTypesOf(any)
		types = slices.DeleteFunc(types, func(typ *symbols.Symbol) bool { return slices.Contains(unrestricted, typ) })
	}
	return len(types) > 0
}

// usCustomaryUnitOf is the preferred US customary unit commensurable with unit among those
// admits keeps; none when the candidates measure different kinds.
func (m *Model) usCustomaryUnitOf(unit Unit, admits func(*symbols.Symbol) bool) (Unit, bool) {
	if len(unit.Product.Powers) == 0 || unit.Term.Dimensionless() {
		return Unit{}, false
	}
	for _, power := range unit.Product.Powers {
		if power.DimensionOne || power.Unit == nil {
			return Unit{}, false
		}
	}
	var candidates []coherentUnit
	var terms []UnitTerm
	for _, fqn := range usCustomaryPreferredUnits {
		sym := m.libSymbol(fqn)
		if sym == nil || !admits(sym) {
			continue
		}
		term, err := m.UnitTermOf(sym)
		if err != nil || !term.Commensurable(unit.Term) {
			continue
		}
		candidates = append(candidates, coherentUnit{sym: sym})
		terms = append(terms, term)
	}
	if len(candidates) == 0 || !m.shareUnitType(candidates) {
		return Unit{}, false
	}
	product := NamedUnitProduct(candidates[0].sym, qualifiedUnitName(candidates[0].sym), false)
	return Unit{Text: product.String(), Product: product, Term: terms[0]}, true
}
