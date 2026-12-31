package semantics

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// featureInheritance derives the features of one kind that types own or inherit, by the
// inheritedMemberships and removeRedefinedFeatures of KerML 1.1 §8.3.3.1.10.
type featureInheritance struct {
	m *Model
	// ofKind reports whether a feature is of the kind.
	ofKind func(*symbols.Symbol) bool
	// overridden answers, of the features a general has, those one a type owns redefines unstated.
	overridden func([]*symbols.Symbol) []*symbols.Symbol

	held    map[*symbols.Symbol]*featuresHeld
	reached map[*symbols.Symbol]map[*symbols.Symbol]bool
}

// featuresHeld is what one type has of the kind.
type featuresHeld struct {
	// members are those it owns, then those it inherits.
	members []*symbols.Symbol
	// redefined are those its generals pass on that it does not inherit.
	redefined []*symbols.Symbol
	// implied are those of its generals that one it owns redefines unstated.
	implied []*symbols.Symbol
	// passed are its non-private members, features of another kind that redefine one included.
	passed []*symbols.Symbol
}

func (m *Model) featuresHeldBy(sym *symbols.Symbol, ofKind func(*symbols.Symbol) bool, overridden func([]*symbols.Symbol) []*symbols.Symbol) *featuresHeld {
	w := &featureInheritance{
		m: m, ofKind: ofKind, overridden: overridden,
		held:    map[*symbols.Symbol]*featuresHeld{},
		reached: map[*symbols.Symbol]map[*symbols.Symbol]bool{},
	}
	return w.of(sym)
}

// foundIn returns those of features that name lookup finds in sym. Lookup also loses one that a
// feature hidden on the way redefines, which KerML 1.1 §8.3.3.1.10 can leave sym through another general.
func (m *Model) foundIn(sym *symbols.Symbol, features []*symbols.Symbol) []*symbols.Symbol {
	masked := m.redefinitionMask(sym, true)
	return slices.DeleteFunc(slices.Clone(features), func(feature *symbols.Symbol) bool { return m.maskedBy(masked, feature) })
}

func (w *featureInheritance) of(sym *symbols.Symbol) *featuresHeld {
	if held, ok := w.held[sym]; ok {
		return held
	}
	held := &featuresHeld{}
	w.held[sym] = held // a specialization cycle adds nothing
	owned, redefining := w.ownedBy(sym)
	inheritable := w.inheritableBy(sym, held, len(owned) > 0)
	// targets are the features those sym owns redefine directly.
	targets := map[*symbols.Symbol]bool{}
	for _, feature := range slices.Concat(owned, redefining) {
		for _, target := range w.directlyRedefinedBy(feature) {
			targets[target] = true
		}
	}
	redefined := map[*symbols.Symbol]bool{}
	if len(inheritable) > 1 {
		for _, feature := range inheritable {
			for target := range w.redefinedBy(feature) {
				redefined[target] = true
			}
		}
	}

	held.members = slices.Clone(owned)
	for _, feature := range owned {
		if Inheritable(feature) {
			held.passed = append(held.passed, feature)
		}
	}
	for _, feature := range inheritable {
		removed := redefined[feature] || targets[feature] ||
			w.reaches(feature, func(target *symbols.Symbol) bool { return targets[target] })
		if !removed {
			held.passed = append(held.passed, feature)
		}
		switch {
		case !w.ofKind(feature):
		case removed:
			held.redefined = append(held.redefined, feature)
		default:
			held.members = append(held.members, feature)
		}
	}
	for _, feature := range redefining {
		if Inheritable(feature) && !w.ofKind(feature) && w.reaches(feature, w.ofKind) {
			held.passed = append(held.passed, feature)
		}
	}
	return held
}

// ownedBy returns the members sym declares that are of the kind, and those that redefine a feature.
func (w *featureInheritance) ownedBy(sym *symbols.Symbol) (owned, redefining []*symbols.Symbol) {
	if sym.Scope == nil {
		return nil, nil
	}
	for _, member := range declaredMembers(sym.Scope) {
		if w.ofKind(member) {
			owned = append(owned, member)
		}
		if len(w.m.AllRedefinedFeatures(member)) > 0 || len(w.m.implicitParameterCounterparts(member)) > 0 {
			redefining = append(redefining, member)
		}
	}
	return owned, redefining
}

// inheritableBy returns what sym's generals pass to it, each once, and when sym owns a feature of the
// kind records in held the features its generals' members imply it overrides.
func (w *featureInheritance) inheritableBy(sym *symbols.Symbol, held *featuresHeld, owns bool) []*symbols.Symbol {
	var inheritable []*symbols.Symbol
	listed := map[*symbols.Symbol]bool{}
	for _, general := range w.m.DirectMemberSources(sym) {
		from := w.of(general)
		for _, feature := range from.passed {
			if !listed[feature] {
				listed[feature] = true
				inheritable = append(inheritable, feature)
			}
		}
		if owns {
			held.implied = append(held.implied, w.overridden(from.members)...)
		}
	}
	return inheritable
}

// directlyRedefinedBy returns the features feature redefines, stated or implied: by position, only those at
// its own position among what a general owns (KerML 1.1 §8.3.3.3.4 checkFeatureParameterRedefinition).
func (w *featureInheritance) directlyRedefinedBy(feature *symbols.Symbol) []*symbols.Symbol {
	owner := w.m.ownerOf(feature)
	redefined := w.m.writtenRedefinedFeatures(feature)
	if w.ofKind(feature) && owner != nil {
		return slices.Concat(redefined, w.of(owner).implied)
	}
	generals := w.m.DirectMemberSources(owner)
	position := func(param *symbols.Symbol) int {
		owned := w.m.parametersOf(w.m.ownerOf(param)).positional
		return slices.IndexFunc(owned, func(p parameter) bool { return p.sym == param })
	}
	positional := w.m.implicitParameterCounterparts(feature)
	for _, target := range positional {
		if slices.Contains(generals, w.m.ownerOf(target)) && position(target) == position(feature) {
			redefined = append(redefined, target)
		}
	}
	for _, target := range w.m.ImpliedRedefinitions(feature) {
		if !slices.Contains(positional, target) {
			redefined = append(redefined, target)
		}
	}
	return redefined
}

// redefinedBy returns the features feature redefines, directly or indirectly, stated or implied.
func (w *featureInheritance) redefinedBy(feature *symbols.Symbol) map[*symbols.Symbol]bool {
	if reached, ok := w.reached[feature]; ok {
		return reached
	}
	reached := map[*symbols.Symbol]bool{}
	pending := []*symbols.Symbol{feature}
	for i := 0; i < len(pending); i++ {
		for _, target := range w.directlyRedefinedBy(pending[i]) {
			if target != nil && target != feature && !reached[target] {
				reached[target] = true
				pending = append(pending, target)
			}
		}
	}
	w.reached[feature] = reached
	return reached
}

// reaches reports whether feature redefines, directly or indirectly, one that is a target.
func (w *featureInheritance) reaches(feature *symbols.Symbol, isTarget func(*symbols.Symbol) bool) bool {
	for target := range w.redefinedBy(feature) {
		if isTarget(target) {
			return true
		}
	}
	return false
}
