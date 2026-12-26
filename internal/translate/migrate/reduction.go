package migrate

import (
	"maps"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// reduction is a unit as the library reduces it to a scale over base units, from
// which what v2 makes of a product, a quotient or a power of quantities is told.
type reduction struct {
	known bool
	term  semantics.UnitTerm
	// spelt is the units as the expression combines them, for a refusal:
	// "kg·m/s^2"; "" for a number in no unit.
	spelt string
	// ones is the power each unit of dimension one (rad, percent) is left in,
	// which v2 keeps named where the rest cancels.
	ones map[string]int
}

// plainReduction is the reduction of a number in no unit.
var plainReduction = reduction{known: true, term: semantics.UnitTerm{Scale: semantics.UnitScale(1)}}

// reductionOf is the reduction of the library unit spelled unit, `SI::kg`.
func (m *migration) reductionOf(unit string) reduction {
	if unit == "" {
		return reduction{}
	}
	if cached, ok := m.reductions[unit]; ok {
		return cached
	}
	if m.reductions == nil {
		m.reductions = map[string]reduction{}
	}
	result := reduction{}
	if i := strings.LastIndex(unit, "::"); i >= 0 {
		// A body may state the unit by its name, `SI::kilogram`, where the migrator writes `SI::kg`.
		if sym := m.unitNamed(strings.Trim(unit[i+2:], "'")); sym != nil && (unitSpelling(sym) == unit || symbols.FQNOf(sym) == unit) {
			if term, ok := m.librarySem().UnitTermOf(sym); ok {
				result = reduction{known: true, term: term, spelt: strings.Trim(unit[i+2:], "'")}
				if term.Dimensionless() {
					result.ones = map[string]int{unitSpelling(sym): 1}
				}
			}
		}
	}
	m.reductions[unit] = result
	return result
}

// combined is r times other raised to sign: the product for 1, the quotient for -1.
func (r reduction) combined(other reduction, sign float64) reduction {
	if !r.known || !other.known {
		return reduction{}
	}
	term := r.term.Times(other.term)
	if sign < 0 {
		term = r.term.DividedBy(other.term)
	}
	spelt := other.spelt
	if strings.ContainsAny(spelt, "·/") {
		spelt = "(" + spelt + ")"
	}
	switch {
	case other.spelt == "":
		spelt = r.spelt
	case sign < 0 && r.spelt == "":
		spelt = "1/" + spelt
	case sign < 0:
		spelt = r.spelt + "/" + spelt
	case r.spelt != "":
		spelt = r.spelt + "·" + spelt
	}
	return reduction{known: true, term: term, spelt: spelt, ones: named(term, powers(r.ones, 1, other.ones, int(sign)))}
}

// raised is r to a whole power.
func (r reduction) raised(exponent int) reduction {
	if !r.known {
		return reduction{}
	}
	spelt := r.spelt
	if strings.ContainsAny(spelt, "·/^") {
		spelt = "(" + spelt + ")"
	}
	if spelt != "" {
		spelt += "^" + strconv.Itoa(exponent)
	}
	term := r.term.Pow(float64(exponent))
	return reduction{known: true, term: term, spelt: spelt, ones: named(term, powers(r.ones, exponent, nil, 0))}
}

// decided reports whether r is known down to the unit v2 names: a number in no
// unit made of units of dimension one may be one in `rad**2`.
func (r reduction) decided() bool {
	return r.known && !(len(r.ones) != 0 && r.term.Dimensionless())
}

// named is the powers v2 keeps named in a value of term: of a number in no base
// unit only those all over or all under, `rad·sr`, a ratio `rad/sr` being a plain number.
func named(term semantics.UnitTerm, ones map[string]int) map[string]int {
	if !term.Dimensionless() {
		return ones
	}
	over, under := false, false
	for _, n := range ones {
		over, under = over || n > 0, under || n < 0
	}
	if over && under {
		return map[string]int{}
	}
	return ones
}

// powers is the powers in a, each times by, with those in b, each times with; none left at 0.
func powers(a map[string]int, by int, b map[string]int, with int) map[string]int {
	out := map[string]int{}
	for unit, n := range a {
		out[unit] += n * by
	}
	for unit, n := range b {
		out[unit] += n * with
	}
	maps.DeleteFunc(out, func(_ string, n int) bool { return n == 0 })
	return out
}

// sameDimension reports whether r and other are over the same base units.
func (r reduction) sameDimension(other reduction) bool {
	return r.term.Commensurable(other.term)
}

// same reports whether a number in r is the same number in other.
func (r reduction) same(other reduction) bool {
	return r.term.Same(other.term)
}

// shown names what r comes to for a refusal.
func (r reduction) shown() string {
	if r.spelt == "" {
		return "a number in no unit"
	}
	return r.spelt
}
